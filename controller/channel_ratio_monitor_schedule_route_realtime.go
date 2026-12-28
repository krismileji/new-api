package controller

import (
	"context"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
)

type channelSmartScheduleRealtimeRouteMetrics struct {
	recentTraffic       *channelSmartScheduleRecentTraffic
	performance         *model.ChannelMonitorRoutePerformanceMetric
	businessPerformance *model.ChannelMonitorRoutePerformanceMetric
	stability           *model.ChannelMonitorRouteStabilityMetric
	sampleItem          channelSmartScheduleSampleItem
	scorePerformance    channelSmartScheduleWindowScoreMetric
	scoreStability      channelSmartScheduleWindowScoreMetric
	adaptiveEvents      []model.ChannelMonitorEvent
	adaptiveMetric      model.ChannelSmartScheduleAdaptiveHealthMetric
	snapshot            service.ChannelMonitorRedisRouteHealthSnapshot
}

type channelSmartScheduleMetricCoverageResponse struct {
	AggregationEnabled            bool  `json:"aggregation_enabled"`
	AggregatedFrom                int64 `json:"aggregated_from"`
	AggregatedThrough             int64 `json:"aggregated_through"`
	PerformanceWindowStart        int64 `json:"performance_window_start"`
	StabilityWindowStart          int64 `json:"stability_window_start"`
	PerformanceWindowComplete     bool  `json:"performance_window_complete"`
	StabilityWindowComplete       bool  `json:"stability_window_complete"`
	ConfiguredRetentionDays       int   `json:"configured_retention_days"`
	RequiredRetentionMinutes      int   `json:"required_retention_minutes"`
	ConfiguredRetentionSufficient bool  `json:"configured_retention_sufficient"`
	RealtimeRetentionMinutes      int   `json:"realtime_retention_minutes"`
	RealtimeSampleLimit           int   `json:"realtime_sample_limit"`
	SampleLimitTruncated          bool  `json:"sample_limit_truncated"`
	SampleLimitCutoffAt           int64 `json:"sample_limit_cutoff_at"`
}

func channelSmartScheduleRealtimeRouteMetricView(
	ctx context.Context,
	route model.ChannelSmartScheduleRoute,
	policy channelSmartSchedulePolicy,
	performanceStart int64,
	generatedAt int64,
) (channelSmartScheduleRealtimeRouteMetrics, error) {
	routeStabilityStart := generatedAt - int64(policy.StabilityWindowMinutes*60)
	if route.State.StabilityState == model.ChannelSmartScheduleStabilityProbing &&
		route.State.StabilitySince > routeStabilityStart {
		routeStabilityStart = route.State.StabilitySince
	}
	adaptiveWindowStart := generatedAt - int64(policy.AdaptiveSamplingWindowSeconds)
	events, snapshot, err := channelSmartScheduleRealtimeEvents(
		ctx, route.ChannelId, route.Model, min(performanceStart, routeStabilityStart, adaptiveWindowStart),
		route.SharedSamples.ObservationSince, 0,
	)
	if err != nil {
		return channelSmartScheduleRealtimeRouteMetrics{}, err
	}
	return channelSmartScheduleRealtimeRouteMetricViewFromEvents(
		route, policy, performanceStart, generatedAt, events, snapshot,
	), nil
}

func channelSmartScheduleRealtimeRouteMetricViews(
	ctx context.Context,
	routes []model.ChannelSmartScheduleRoute,
	policyByGroup map[string]channelSmartSchedulePolicy,
	performanceStart int64,
	generatedAt int64,
) (map[channelSmartScheduleRouteKey]channelSmartScheduleRealtimeRouteMetrics, error) {
	views := make(map[channelSmartScheduleRouteKey]channelSmartScheduleRealtimeRouteMetrics, len(routes))
	if len(routes) == 0 {
		return views, nil
	}
	redisRoutes := make([]service.ChannelMonitorRedisRouteHealthRouteKey, 0, len(routes))
	// One channel/model window can feed several groups with different
	// observation boundaries. Decode it once for the widest requested range.
	starts := make(map[service.ChannelMonitorRedisRouteHealthRouteKey]int64)
	routesByWindow := make(map[service.ChannelMonitorRedisRouteHealthRouteKey][]int)
	for i, route := range routes {
		key, valid := service.NewChannelMonitorRedisRouteHealthRouteKey(route.ChannelId, route.Model)
		if !valid {
			continue
		}
		routesByWindow[key] = append(routesByWindow[key], i)
		policy := policyByGroup[route.Group]
		start := min(performanceStart, generatedAt-int64(policy.StabilityWindowMinutes*60), generatedAt-int64(policy.AdaptiveSamplingWindowSeconds))
		start = max(start, route.SharedSamples.ObservationSince)
		if previous, exists := starts[key]; exists {
			starts[key] = min(previous, start)
		} else {
			starts[key] = start
			redisRoutes = append(redisRoutes, key)
		}
	}

	projection, err := service.NewChannelMonitorRedisRouteHealthProjection()
	if err != nil {
		return nil, err
	}
	err = projection.VisitDashboardWindows(ctx, redisRoutes, generatedAt, func(
		key service.ChannelMonitorRedisRouteHealthRouteKey, window service.ChannelMonitorRedisRouteHealthWindow,
	) {
		members := routesByWindow[key]
		windowRoutes := make([]model.ChannelSmartScheduleRoute, 0, len(members))
		for _, index := range members {
			windowRoutes = append(windowRoutes, routes[index])
		}
		traffic := channelSmartScheduleRecentTrafficByRoute(windowRoutes, service.ChannelMonitorRedisRouteHealthWindowBatch{
			Windows: map[service.ChannelMonitorRedisRouteHealthRouteKey]service.ChannelMonitorRedisRouteHealthWindow{key: window},
		}, generatedAt)
		eventsByModel := make(map[string][]model.ChannelMonitorEvent)
		for _, route := range windowRoutes {
			events, exists := eventsByModel[route.Model]
			if !exists {
				events = channelSmartScheduleRedisWindowEvents(window, key.ChannelID, route.Model, starts[key], 0, 0, 0)
				eventsByModel[route.Model] = events
			}
			policy := policyByGroup[route.Group]
			routeKey := channelSmartScheduleRouteKey{channelId: route.ChannelId, group: route.Group, model: route.Model}
			view := channelSmartScheduleRealtimeRouteMetricViewFromEvents(route, policy, performanceStart, generatedAt,
				channelSmartScheduleEventsForWindow(events, route.SharedSamples.ObservationSince, 0), window.Snapshot)
			view.recentTraffic = traffic[routeKey]
			views[routeKey] = view
		}
	})
	// Each channel is read separately. A cooldown or recovery can change the
	// first-choice layer between two published snapshots. Apply the latest
	// observed transition across the entire pool, in selection order.
	startsByPool := make(map[channelSmartScheduleRoutePoolKey]int64)
	for key, view := range views {
		if view.recentTraffic == nil || view.recentTraffic.current == nil {
			continue
		}
		pool := channelSmartScheduleRoutePoolKey{key.group, key.model}
		startsByPool[pool] = max(startsByPool[pool], view.recentTraffic.current.startMs)
	}
	for key, view := range views {
		if view.recentTraffic == nil || view.recentTraffic.current == nil {
			continue
		}
		view.recentTraffic.current.summarize(startsByPool[channelSmartScheduleRoutePoolKey{key.group, key.model}])
	}
	return views, err
}

type channelSmartScheduleCurrentTraffic struct {
	FirstCount  int   `json:"first_count"`
	WindowStart int64 `json:"window_start"`
	Complete    bool  `json:"complete"`

	distribution  string
	startMs       int64
	coverageStart int64
	selected      []int64
}

func (current *channelSmartScheduleCurrentTraffic) summarize(startMs int64) {
	current.WindowStart = startMs / 1000
	current.Complete = current.coverageStart > 0 && current.coverageStart <= current.WindowStart
	for _, selected := range current.selected {
		if selected >= startMs {
			current.FirstCount++
		}
	}
	current.selected = nil
}

type channelSmartScheduleRecentTraffic struct {
	FirstCount    int   `json:"first_count"`
	RetryCount    int   `json:"retry_count"`
	LastRequestAt int64 `json:"last_request_at"`
	Complete      bool  `json:"complete"`
	current       *channelSmartScheduleCurrentTraffic
}

// Health windows are shared across groups and normalized model names. Count
// a dispatched business attempt once, before scoring filters remove e.g. 429s.
func channelSmartScheduleRecentTrafficByRoute(
	routes []model.ChannelSmartScheduleRoute,
	batch service.ChannelMonitorRedisRouteHealthWindowBatch,
	now int64,
) map[channelSmartScheduleRouteKey]*channelSmartScheduleRecentTraffic {
	start := now - 5*60
	traffic := make(map[channelSmartScheduleRouteKey]*channelSmartScheduleRecentTraffic, len(routes))
	for _, route := range routes {
		windowKey, valid := service.NewChannelMonitorRedisRouteHealthRouteKey(route.ChannelId, route.Model)
		if !valid {
			continue
		}
		snapshot := batch.Windows[windowKey].Snapshot
		key := channelSmartScheduleRouteKey{channelId: route.ChannelId, group: route.Group, model: route.Model}
		traffic[key] = &channelSmartScheduleRecentTraffic{
			Complete: max(batch.ProjectionStartedAt, snapshot.ProjectionStartedAt) > 0 &&
				max(batch.CoverageStart, snapshot.CoverageStart) <= start,
		}
		if window := route.TrafficWindow; window.Distribution != "" {
			current := &channelSmartScheduleCurrentTraffic{
				distribution: window.Distribution,
				startMs:      max(start*1000, window.SinceMs),
			}
			if max(batch.ProjectionStartedAt, snapshot.ProjectionStartedAt) > 0 {
				current.coverageStart = max(batch.CoverageStart, snapshot.CoverageStart)
			}
			traffic[key].current = current
		}
	}
	for windowKey, window := range batch.Windows {
		for i := range window.Samples {
			sample := &window.Samples[i]
			if sample.OccurredAt < start || sample.OccurredAt > now ||
				sample.Source != model.ChannelMonitorEventSourceBusiness ||
				!sample.RequestDispatched || sample.FinalRetrySummary {
				continue
			}
			key := channelSmartScheduleRouteKey{channelId: windowKey.ChannelID, group: sample.GroupName, model: sample.RequestModel}
			decision := sample.Routing
			if matched := decision.MatchedPoolModel(); matched != "" {
				// The actual matched pool takes precedence over the requested model.
				key.model = matched
				if decision.Group != "" {
					key.group = decision.Group
				}
			} else if traffic[key] == nil {
				key.model = ratio_setting.RoutingMatchModelName(sample.RequestModel)
			}
			counts := traffic[key]
			if counts == nil {
				continue
			}
			retry := sample.IsRetryAttempt || decision != nil && (decision.Retry || decision.AttemptNumber > 1)
			if sample.OccurredAt > start {
				if retry {
					counts.RetryCount++
				} else {
					counts.FirstCount++
				}
				counts.LastRequestAt = max(counts.LastRequestAt, sample.OccurredAt)
			}
			current := counts.current
			if current == nil || retry || decision == nil || decision.SelectedAtMs <= start*1000 ||
				decision.SelectedAtMs < current.startMs || decision.SelectedAtMs/1000 > sample.OccurredAt {
				continue
			}
			if decision.Distribution != "" && decision.Distribution != current.distribution {
				current.startMs = decision.SelectedAtMs + 1
				continue
			}
			current.selected = append(current.selected, decision.SelectedAtMs)
		}
	}
	return traffic
}

// A logical candidate uses business-only samples if any of its members
// triggers context correction. Keep probe totals separate until the merge.
type channelSmartScheduleWindowScoreMetric struct {
	business model.ChannelSmartScheduleAdaptiveHealthMetric
	probes   model.ChannelSmartScheduleAdaptiveHealthMetric
}

func (metric *channelSmartScheduleWindowScoreMetric) merge(other channelSmartScheduleWindowScoreMetric) {
	adjusted := metric.business.ContextAdjusted || other.business.ContextAdjusted
	metric.business = channelSmartScheduleMergeAdaptiveHealthMetric(metric.business, other.business)
	metric.business.ContextAdjusted = adjusted
	if !adjusted {
		metric.probes = channelSmartScheduleMergeAdaptiveHealthMetric(metric.probes, other.probes)
	}
}

func (metric channelSmartScheduleWindowScoreMetric) combined() model.ChannelSmartScheduleAdaptiveHealthMetric {
	if metric.business.ContextAdjusted || metric.probes.RequestCount == 0 {
		return metric.business
	}
	return channelSmartScheduleMergeAdaptiveHealthMetric(metric.business, metric.probes)
}

func channelSmartScheduleWindowScoreMetrics(
	business, probes []model.ChannelMonitorEvent,
	policy channelSmartSchedulePolicy,
) channelSmartScheduleWindowScoreMetric {
	metric := channelSmartScheduleWindowScoreMetric{}
	if len(business) > 0 {
		metric.business = channelSmartScheduleRealtimeAdaptiveMetricFromEvents(
			business, policy.AdaptiveSamplingFirstTokenWarningSeconds, policy.AdaptiveSamplingFirstTokenCriticalSeconds, policy.FirstTokenContext,
		)
	}
	if !metric.business.ContextAdjusted && len(probes) > 0 {
		metric.probes = channelSmartScheduleRealtimeAdaptiveMetricFromEvents(
			probes, policy.AdaptiveSamplingFirstTokenWarningSeconds, policy.AdaptiveSamplingFirstTokenCriticalSeconds,
		)
	}
	return metric
}

func channelSmartScheduleRealtimeRouteMetricViewFromEvents(
	route model.ChannelSmartScheduleRoute,
	policy channelSmartSchedulePolicy,
	performanceStart int64,
	generatedAt int64,
	events []model.ChannelMonitorEvent,
	snapshot service.ChannelMonitorRedisRouteHealthSnapshot,
) channelSmartScheduleRealtimeRouteMetrics {
	routeStabilityStart := generatedAt - int64(policy.StabilityWindowMinutes*60)
	if route.State.StabilityState == model.ChannelSmartScheduleStabilityProbing &&
		route.State.StabilitySince > routeStabilityStart {
		routeStabilityStart = route.State.StabilitySince
	}
	performanceEvents := channelSmartScheduleEventsForWindow(events, performanceStart, 0)
	// Only the newest adaptive events are needed for a cross-member top-N.
	// Clone the tail so the full window can be released after this callback.
	adaptive := channelSmartScheduleEventsForWindow(events, generatedAt-int64(policy.AdaptiveSamplingWindowSeconds), policy.AdaptiveSamplingWindowRequests)
	view := channelSmartScheduleRealtimeRouteMetrics{snapshot: snapshot}
	if route.LogicalChannelId > 0 {
		view.adaptiveEvents = slices.Clone(adaptive)
	} else {
		view.adaptiveMetric = channelSmartScheduleRealtimeAdaptiveMetricFromEvents(
			adaptive, policy.AdaptiveSamplingFirstTokenWarningSeconds, policy.AdaptiveSamplingFirstTokenCriticalSeconds, policy.FirstTokenContext,
		)
	}
	if metric, available := channelSmartScheduleRealtimePerformanceMetric(
		route, performanceEvents, policy,
	); available {
		view.performance = &metric
	}
	// Most windows are entirely business traffic. Reuse their computed
	// metric and avoid copying the full event history for each group.
	var probes []model.ChannelMonitorEvent
	for i := range events {
		if events[i].Source != model.ChannelMonitorEventSourceBusiness {
			probes = append(probes, events[i])
		}
	}

	business := events
	if len(probes) > 0 {
		business = make([]model.ChannelMonitorEvent, 0, len(events)-len(probes))
		for i := range events {
			if events[i].Source == model.ChannelMonitorEventSourceBusiness {
				business = append(business, events[i])
			}
		}
	}
	performanceSampleEvents := channelSmartScheduleEventsForWindow(probes, performanceStart, 0)
	businessPerformanceEvents := channelSmartScheduleEventsForWindow(business, performanceStart, 0)
	if len(performanceSampleEvents) == 0 {
		view.businessPerformance = view.performance
	} else if len(businessPerformanceEvents) > 0 {
		metric, _ := channelSmartScheduleRealtimePerformanceMetric(route, businessPerformanceEvents, policy)
		view.businessPerformance = &metric
	}

	view.scorePerformance = channelSmartScheduleWindowScoreMetrics(businessPerformanceEvents, performanceSampleEvents, policy)
	scoreStabilityStart := generatedAt - int64(policy.StabilityWindowMinutes*60)
	view.scoreStability = channelSmartScheduleWindowScoreMetrics(
		channelSmartScheduleEventsForWindow(business, scoreStabilityStart, 0),
		channelSmartScheduleEventsForWindow(probes, scoreStabilityStart, 0), policy,
	)
	stabilitySampleEvents := channelSmartScheduleEventsForWindow(probes, routeStabilityStart, 0)
	if policy.StabilityEnabled {
		stabilityEvents := channelSmartScheduleEventsForWindow(events, routeStabilityStart, 0)
		if metric, available := channelSmartScheduleRealtimeStabilityMetric(
			route, stabilityEvents, policy,
		); available {
			view.stability = &metric
		}
	}
	view.sampleItem = channelSmartScheduleSampleItem{
		ChannelId: route.ChannelId,
		Group:     route.Group,
		Model:     route.Model,
		PerformanceWindow: channelSmartScheduleRealtimeSampleState(
			route, performanceStart, performanceSampleEvents,
		),
		StabilityWindow: channelSmartScheduleRealtimeSampleState(
			route, routeStabilityStart, stabilitySampleEvents,
		),
	}
	return view
}

func channelSmartScheduleRealtimePerformanceMetric(
	route model.ChannelSmartScheduleRoute,
	events []model.ChannelMonitorEvent,
	policy channelSmartSchedulePolicy,
) (model.ChannelMonitorRoutePerformanceMetric, bool) {
	if len(events) == 0 {
		return model.ChannelMonitorRoutePerformanceMetric{}, false
	}
	adaptive := channelSmartScheduleRealtimeAdaptiveMetricFromEvents(
		events,
		policy.AdaptiveSamplingFirstTokenWarningSeconds,
		policy.AdaptiveSamplingFirstTokenCriticalSeconds,
	)
	firstTokenMs, tps := channelSmartScheduleRealtimeAverage(adaptive)
	metric := model.ChannelMonitorRoutePerformanceMetric{
		ChannelId:                     route.ChannelId,
		GroupName:                     route.Group,
		ModelName:                     route.Model,
		GroupCount:                    channelSmartScheduleRealtimeGroupCount(events),
		SampleCount:                   len(events),
		FirstTokenSampleCount:         int(adaptive.FirstTokenCount),
		FirstTokenDurationSampleCount: adaptive.FirstTokenCount,
		TPSSampleCount:                int(adaptive.TPSSampleCount),
		AverageFirstTokenMs:           firstTokenMs,
		AverageTPS:                    tps,
		LastUsedTime:                  adaptive.LastUsedTime,
		FirstTokenDurationBuckets: append(
			[]model.ChannelMonitorDurationBucket(nil),
			adaptive.FirstTokenDurationBuckets...,
		),
	}
	metric.FirstTokenDurationSampleCount, metric.FirstTokenP50Ms, metric.FirstTokenP95Ms,
		metric.WinsorizedAverageFirstTokenMs = model.SummarizeChannelMonitorDurationBuckets(
		metric.FirstTokenDurationBuckets,
	)
	for _, event := range events {
		if event.Source != model.ChannelMonitorEventSourceBusiness {
			continue
		}
		inputTokens := int64(0)
		if event.InputTokens != nil {
			inputTokens = *event.InputTokens
		} else if event.PromptTokens != nil {
			inputTokens = *event.PromptTokens
		}
		if inputTokens > 0 {
			metric.CacheSampleCount++
			// Cache utilization is token-weighted and only includes streams;
			// cache hit-rate samples remain request-based.
			if event.IsStream {
				metric.InputTokens += inputTokens
			}
		}
		if event.CacheReadTokens != nil && *event.CacheReadTokens > 0 {
			metric.CacheHitCount++
			if event.IsStream {
				metric.CacheReadTokens += *event.CacheReadTokens
			}
		}
	}
	if metric.CacheSampleCount > 0 {
		metric.CacheHitRate = float64(metric.CacheHitCount) / float64(metric.CacheSampleCount)
	}
	if metric.InputTokens > 0 {
		metric.CacheUtilizationRate = float64(metric.CacheReadTokens) / float64(metric.InputTokens)
	}
	return metric, true
}

func channelSmartScheduleRealtimeStabilityMetric(
	route model.ChannelSmartScheduleRoute,
	events []model.ChannelMonitorEvent,
	policy channelSmartSchedulePolicy,
) (model.ChannelMonitorRouteStabilityMetric, bool) {
	if len(events) == 0 {
		return model.ChannelMonitorRouteStabilityMetric{}, false
	}
	adaptive := channelSmartScheduleRealtimeAdaptiveMetricFromEvents(
		events,
		policy.AdaptiveSamplingFirstTokenWarningSeconds,
		policy.AdaptiveSamplingFirstTokenCriticalSeconds,
		policy.FirstTokenContext,
	)
	performance := &channelSmartSchedulePerformance{
		SampleGroupCount:                     channelSmartScheduleRealtimeGroupCount(events),
		StabilitySuccessCount:                adaptive.StabilitySuccessCount,
		StabilityFailureCount:                adaptive.StabilityFailureCount,
		StabilityFinalFailureCount:           adaptive.StabilityFinalFailureCount,
		StabilityRetryFailureCount:           adaptive.StabilityRetryFailureCount,
		StabilityFailureDurationBuckets:      append([]model.ChannelMonitorFailureDurationBucket(nil), adaptive.RetryFailureDurationBuckets...),
		StabilityRetryFailureDurationTotalMs: adaptive.RetryFailureDurationTotalMs,
		FirstTokenDurationSampleCount:        adaptive.FirstTokenCount,
		FirstTokenDurationBuckets:            append([]model.ChannelMonitorDurationBucket(nil), adaptive.FirstTokenDurationBuckets...),
	}
	performance.Stability, performance.StabilitySampleCount = channelSmartScheduleStabilityScore(
		performance.StabilitySuccessCount,
		performance.StabilityFailureCount,
		performance.StabilityFinalFailureCount,
		performance.StabilityFailureDurationBuckets,
		policy,
	)
	channelSmartScheduleApplyJitterMeasurement(performance, policy)
	if performance.StabilitySampleCount <= 0 {
		return model.ChannelMonitorRouteStabilityMetric{}, false
	}
	metric := model.ChannelMonitorRouteStabilityMetric{
		ChannelId:                   route.ChannelId,
		GroupName:                   route.Group,
		ModelName:                   route.Model,
		GroupCount:                  performance.SampleGroupCount,
		SuccessCount:                performance.StabilitySuccessCount,
		FailureCount:                performance.StabilityFailureCount,
		FinalFailureCount:           performance.StabilityFinalFailureCount,
		RetryFailureCount:           performance.StabilityRetryFailureCount,
		SampleCount:                 performance.StabilitySampleCount,
		RetryFailureDurationBuckets: append([]model.ChannelMonitorFailureDurationBucket(nil), performance.StabilityFailureDurationBuckets...),
		JitterAvailable:             performance.JitterAvailable,
		FirstTokenP50Ms:             performance.FirstTokenP50Ms,
		FirstTokenP95Ms:             performance.FirstTokenP95Ms,
		JitterThresholdMs:           performance.JitterThresholdMs,
		JitterSampleCount:           performance.JitterSampleCount,
		JitterSlowCount:             performance.JitterSlowCount,
		JitterAllowedCount:          performance.JitterAllowedCount,
		JitterPenalty:               performance.JitterPenalty,
		StabilityScore:              performance.Stability,
	}
	metric.SuccessRate = float64(metric.SuccessCount) / float64(metric.SampleCount)
	if metric.RetryFailureCount > 0 {
		metric.AverageRetryFailureDurationMs = performance.StabilityRetryFailureDurationTotalMs /
			float64(metric.RetryFailureCount)
	}
	return metric, true
}

func channelSmartScheduleRealtimeSampleState(
	route model.ChannelSmartScheduleRoute,
	windowStart int64,
	events []model.ChannelMonitorEvent,
) model.ChannelSmartScheduleModelSampleState {
	state := route.SharedSamples
	state.ChannelId = route.ChannelId
	state.ModelName = route.Model
	state.WindowStart = windowStart
	state.SampleCount = int64(len(events))
	state.SuccessCount = 0
	state.FailureDurationSampleCount = 0
	state.AverageFailureDurationMs = nil
	state.FirstTokenSampleCount = 0
	state.AverageFirstTokenMs = nil
	state.TPSSampleCount = 0
	state.AverageTPS = nil
	state.LastTime = 0
	state.LastSuccess = false
	state.LastError = ""
	state.SamplesJSON = ""
	failureDurationTotalMs := float64(0)
	firstTokenTotalMs := float64(0)
	tPSTotal := float64(0)
	for _, event := range events {
		if event.Outcome == model.ChannelMonitorEventOutcomeSuccess {
			state.SuccessCount++
		}
		if event.Outcome == model.ChannelMonitorEventOutcomeFailure && event.AttemptDurationMs != nil {
			state.FailureDurationSampleCount++
			failureDurationTotalMs += float64(*event.AttemptDurationMs)
		}
		if event.FirstTokenMs != nil {
			state.FirstTokenSampleCount++
			firstTokenTotalMs += *event.FirstTokenMs
		}
		if event.TPS != nil {
			state.TPSSampleCount++
			tPSTotal += *event.TPS
		}
		if event.OccurredAt >= state.LastTime {
			state.LastTime = event.OccurredAt
			state.LastSuccess = event.Outcome == model.ChannelMonitorEventOutcomeSuccess
			state.LastError = strings.TrimSpace(event.ErrorMessage)
		}
	}
	if state.FailureDurationSampleCount > 0 {
		value := failureDurationTotalMs / float64(state.FailureDurationSampleCount)
		state.AverageFailureDurationMs = &value
	}
	if state.FirstTokenSampleCount > 0 {
		value := firstTokenTotalMs / float64(state.FirstTokenSampleCount)
		state.AverageFirstTokenMs = &value
	}
	if state.TPSSampleCount > 0 {
		value := tPSTotal / float64(state.TPSSampleCount)
		state.AverageTPS = &value
	}
	return state
}

func channelSmartScheduleRealtimeGroupCount(events []model.ChannelMonitorEvent) int {
	groups := make(map[string]struct{})
	for _, event := range events {
		if group := strings.TrimSpace(event.GroupName); group != "" {
			groups[group] = struct{}{}
		}
	}
	if len(groups) == 0 && len(events) > 0 {
		return 1
	}
	return len(groups)
}

func channelSmartScheduleRealtimeMetricCoverage(
	generatedAt int64,
	settings channelMonitorSettings,
	snapshots []service.ChannelMonitorRedisRouteHealthSnapshot,
) channelSmartScheduleMetricCoverageResponse {
	performanceStart := max(generatedAt-int64(settings.SmartSchedulePerformanceWindowMinutes*60), 0)
	stabilityWindowMinutes := settings.SmartScheduleGroupPolicies.maxStabilityWindowMinutes()
	stabilityStart := max(generatedAt-int64(stabilityWindowMinutes*60), 0)
	coverageStart := service.ChannelMonitorRedisRouteHealthCoverageStart()
	for _, snapshot := range snapshots {
		coverageStart = max(coverageStart, snapshot.CoverageStart)
	}
	coverage := channelSmartScheduleMetricCoverageResponse{
		AggregationEnabled:        true,
		AggregatedFrom:            coverageStart,
		PerformanceWindowStart:    performanceStart,
		StabilityWindowStart:      stabilityStart,
		PerformanceWindowComplete: coverageStart <= performanceStart,
		StabilityWindowComplete:   coverageStart <= stabilityStart,
		ConfiguredRetentionDays:   settings.CostRetentionDays,
		RequiredRetentionMinutes:  max(settings.SmartSchedulePerformanceWindowMinutes, stabilityWindowMinutes),
		ConfiguredRetentionSufficient: settings.SmartScheduleRealtimeRetentionMinutes >=
			max(settings.SmartSchedulePerformanceWindowMinutes, stabilityWindowMinutes),
		RealtimeRetentionMinutes: settings.SmartScheduleRealtimeRetentionMinutes,
		RealtimeSampleLimit:      settings.SmartScheduleRealtimeSampleLimit,
	}
	for _, snapshot := range snapshots {
		coverage.AggregatedThrough = max(coverage.AggregatedThrough, snapshot.DataCutoffAt)
		coverage.SampleLimitTruncated = coverage.SampleLimitTruncated || snapshot.SampleLimitTruncated
		coverage.SampleLimitCutoffAt = max(coverage.SampleLimitCutoffAt, snapshot.SampleLimitCutoffAt)
	}
	return coverage
}

func channelSmartScheduleMergeRealtimeSnapshot(
	target *service.ChannelMonitorRedisRouteHealthSnapshot,
	source service.ChannelMonitorRedisRouteHealthSnapshot,
) {
	if source.WindowStart > 0 && (target.WindowStart == 0 || source.WindowStart < target.WindowStart) {
		target.WindowStart = source.WindowStart
	}
	target.CoverageStart = max(target.CoverageStart, source.CoverageStart)
	target.ProjectionStartedAt = max(target.ProjectionStartedAt, source.ProjectionStartedAt)
	target.RetentionMinutes = max(target.RetentionMinutes, source.RetentionMinutes)
	target.SampleLimit = max(target.SampleLimit, source.SampleLimit)
	target.SampleLimitTruncated = target.SampleLimitTruncated || source.SampleLimitTruncated
	target.SampleLimitCutoffAt = max(target.SampleLimitCutoffAt, source.SampleLimitCutoffAt)
	target.WindowEnd = max(target.WindowEnd, source.WindowEnd)
	target.DataCutoffAt = max(target.DataCutoffAt, source.DataCutoffAt)
	target.ProcessedAt = max(target.ProcessedAt, source.ProcessedAt)
	target.EventWatermark = max(target.EventWatermark, source.EventWatermark)
}
