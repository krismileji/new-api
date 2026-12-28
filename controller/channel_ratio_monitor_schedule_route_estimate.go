package controller

import (
	"fmt"
	"slices"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
)

// Use the published logical identity. A cooling member can still have a
// different routing candidate ID from the rest of its group.
func channelSmartScheduleWindowMembers(
	responses []channelSmartScheduleRouteResponse,
	policyByGroup map[string]channelSmartSchedulePolicy,
	now int64,
) [][]int {
	type logicalRouteKey struct {
		id, revision int64
		group, model string
	}
	logicalIndexes := make(map[logicalRouteKey]int)
	members := make([][]int, 0, len(responses))
	for index := range responses {
		route := &responses[index]
		state := route.EffectiveState
		if state == nil {
			state = &route.State
		}
		policy, configured := policyByGroup[route.Group]
		if !configured || (len(policy.Models) > 0 && !slices.Contains(policy.Models, route.Model)) ||
			route.ChannelStatus != common.ChannelStatusEnabled || !route.Enabled ||
			!state.Participates() || route.TrafficPausedUntil > now ||
			state.RuntimeProtectionUntil > now || state.StabilityState != "" {
			continue
		}
		if route.LogicalChannelId <= 0 {
			members = append(members, []int{index})
			continue
		}
		key := logicalRouteKey{route.LogicalChannelId, route.LogicalRevision, route.Group, route.Model}
		slot, found := logicalIndexes[key]
		if !found {
			logicalIndexes[key] = len(members)
			members = append(members, []int{index})
			continue
		}
		members[slot] = append(members[slot], index)
		if route.RoutingCandidateChannelId == route.ChannelId &&
			(route.RateLimitCoolingDown == nil || !*route.RateLimitCoolingDown) {
			last := len(members[slot]) - 1
			members[slot][0], members[slot][last] = index, members[slot][0]
		}
	}
	return members
}

func channelSmartScheduleApplyCurrentWindowScores(
	responses []channelSmartScheduleRouteResponse,
	policyByGroup map[string]channelSmartSchedulePolicy,
	now int64,
	metricViewsByRoute map[channelSmartScheduleRouteKey]channelSmartScheduleRealtimeRouteMetrics,
) error {
	type scoreWindow struct {
		members  []int
		snapshot service.ChannelMonitorRedisRouteHealthSnapshot
	}
	windows := make(map[channelSmartScheduleRouteKey]scoreWindow)
	candidatesByPool := make(map[channelSmartScheduleRoutePoolKey][]channelSmartScheduleCandidate)
	for _, members := range channelSmartScheduleWindowMembers(responses, policyByGroup, now) {
		route := responses[members[0]]
		if route.EffectiveState != nil {
			route.State = *route.EffectiveState
		}
		policy := policyByGroup[route.Group]
		// A failed event read leaves cost-only pools fully scoreable. Never
		// interpret the missing health window as an empty successful read.
		if metricViewsByRoute == nil && (policy.needsPerformance() || policy.StabilityEnabled) {
			continue
		}
		poolKey := channelSmartScheduleRoutePoolKey{group: route.Group, model: route.Model}
		currentPriority := route.EffectivePriority
		currentWeight := route.EffectiveWeight
		if route.State.TemporaryTrafficKind != "" && route.State.BaseRank > 0 {
			currentPriority = route.State.BasePriority
			currentWeight = route.State.BaseWeight
		}
		window := scoreWindow{members: members}
		var routeEvents []model.ChannelMonitorEvent
		var healthMetric model.ChannelSmartScheduleAdaptiveHealthMetric
		var performanceWindow, stabilityWindow channelSmartScheduleWindowScoreMetric
		unavailable := false
		for _, index := range members {
			id := responses[index].ChannelId
			metric, exists := metricViewsByRoute[channelSmartScheduleRouteKey{channelId: id, group: route.Group, model: route.Model}]
			if !exists && responses[index].MetricsUnavailable {
				unavailable = true
				continue
			}
			if !exists && metricViewsByRoute != nil {
				return fmt.Errorf("渠道 %d 分组 %s 模型 %s 缺少本次请求的指标窗口", id, route.Group, route.Model)
			}
			performanceWindow.merge(metric.scorePerformance)
			stabilityWindow.merge(metric.scoreStability)
			channelSmartScheduleMergeRealtimeSnapshot(&window.snapshot, metric.snapshot)
			if route.LogicalChannelId > 0 {
				routeEvents = append(routeEvents, metric.adaptiveEvents...)
			} else {
				healthMetric = metric.adaptiveMetric
			}
		}
		if unavailable && (policy.needsPerformance() || policy.StabilityEnabled) {
			continue
		}
		if len(routeEvents) > 0 {
			sortChannelSmartScheduleWindowEvents(routeEvents)
			adaptiveWindowStart := now - int64(policy.AdaptiveSamplingWindowSeconds)
			healthMetric = channelSmartScheduleRealtimeAdaptiveMetricFromEvents(
				channelSmartScheduleEventsForWindow(
					routeEvents, adaptiveWindowStart, policy.AdaptiveSamplingWindowRequests,
				),
				policy.AdaptiveSamplingFirstTokenWarningSeconds,
				policy.AdaptiveSamplingFirstTokenCriticalSeconds,
				policy.FirstTokenContext,
			)
		}
		health := channelSmartScheduleEvaluateHealth(route.State, healthMetric, policy)
		performanceMetric := performanceWindow.combined()
		stabilityMetric := stabilityWindow.combined()
		firstTokenMs, tps := channelSmartScheduleRealtimeAverage(performanceMetric)
		performance := &channelSmartSchedulePerformance{
			FirstTokenSampleCount:                int(performanceMetric.FirstTokenCount),
			FirstTokenDurationSampleCount:        performanceMetric.FirstTokenCount,
			TPSSampleCount:                       int(performanceMetric.TPSSampleCount),
			AverageFirstTokenMs:                  firstTokenMs,
			AverageTPS:                           tps,
			LastUsedTime:                         max(performanceMetric.LastUsedTime, stabilityMetric.LastUsedTime),
			StabilitySuccessCount:                stabilityMetric.StabilitySuccessCount,
			StabilityFailureCount:                stabilityMetric.StabilityFailureCount,
			StabilityFinalFailureCount:           stabilityMetric.StabilityFinalFailureCount,
			StabilityRetryFailureCount:           stabilityMetric.StabilityRetryFailureCount,
			StabilityRetryFailureDurationTotalMs: stabilityMetric.RetryFailureDurationTotalMs,
			StabilityFailureDurationBuckets: append(
				[]model.ChannelMonitorFailureDurationBucket(nil),
				stabilityMetric.RetryFailureDurationBuckets...,
			),
			FirstTokenDurationBuckets: append(
				[]model.ChannelMonitorDurationBucket(nil),
				performanceMetric.FirstTokenDurationBuckets...,
			),
		}
		if performanceMetric.RequestCount > 0 || stabilityMetric.RequestCount > 0 {
			performance.SampleGroupCount = 1
		}
		performance.Stability, performance.StabilitySampleCount = channelSmartScheduleStabilityScore(
			performance.StabilitySuccessCount,
			performance.StabilityFailureCount,
			performance.StabilityFinalFailureCount,
			performance.StabilityFailureDurationBuckets,
			policy,
		)
		channelSmartScheduleApplyJitterMeasurement(performance, policy)
		candidate := channelSmartScheduleCandidate{
			ChannelId:                             route.ChannelId,
			CurrentPriority:                       currentPriority,
			CurrentWeight:                         currentWeight,
			Ratio:                                 route.CostRatio,
			CostRatio:                             route.CostRatio,
			GroupRatio:                            route.GroupRatio,
			GrossMargin:                           route.GrossMargin,
			EconomicRole:                          route.EconomicRole,
			ManualPrimary:                         route.State.ManualPrimaryUntil > now && policy.fixedOrder(route.Model) == nil,
			PreviousBaseRank:                      route.State.BaseRank,
			ManualTargetPriority:                  currentPriority,
			HealthState:                           health.State,
			HealthPressure:                        health.Pressure,
			HealthErrorPressure:                   health.ErrorPressure,
			HealthLatencyPressure:                 health.LatencyPressure,
			HealthEvidence:                        health.Evidence,
			HealthSampleCount:                     health.SampleCount,
			HealthLastSampleAt:                    health.LastSampleAt,
			HealthErrorRequestPercent:             health.ErrorRequestPercent,
			HealthRiskRequestPercent:              health.RiskRequestPercent,
			HealthFirstTokenWarningRequestPercent: health.FirstTokenWarningRequestPercent,
			HealthHealthyRequestPercent:           health.HealthyRequestPercent,
			HealthWindowMinutes:                   policy.AdaptiveSamplingWindowMinutes,
			HealthWindowRequests:                  policy.AdaptiveSamplingWindowRequests,
			MinComparableChannels:                 policy.AdaptiveSamplingMinComparableChannels,
			StabilityAvailable:                    stabilityMetric.RequestCount > 0,
			FirstTokenMs:                          performance.AverageFirstTokenMs,
			TPS:                                   performance.AverageTPS,
			FirstTokenSampleCount:                 performance.FirstTokenSampleCount,
			TPSSampleCount:                        performance.TPSSampleCount,
			Stability:                             performance.Stability,
			StabilitySampleCount:                  performance.StabilitySampleCount,
		}
		candidate.FirstTokenContextAdjusted = performanceMetric.ContextAdjusted
		candidate.SampleGroupCount = performance.SampleGroupCount
		if policy.JitterEnabled && performance.WinsorizedAverageFirstTokenMs != nil {
			candidate.FirstTokenMs = performance.WinsorizedAverageFirstTokenMs
		}
		candidate.SampleDebt = channelSmartScheduleCandidateSampleDebt(
			candidate, policy.Strategy, policy.StabilityEnabled, policy.Scoring, policy.MinSamples,
		)
		candidatesByPool[poolKey] = append(candidatesByPool[poolKey], candidate)
		windows[channelSmartScheduleRouteKey{channelId: route.ChannelId, group: route.Group, model: route.Model}] = window
	}

	for poolKey, candidates := range candidatesByPool {
		policy := policyByGroup[poolKey.group]
		plan := planChannelSmartScheduleWithScoring(
			candidates,
			policy.Strategy,
			policy.StabilityEnabled,
			policy.ApplyMode,
			policy.MinSamples,
			false,
			policy.Scoring,
		)
		if policy.AdaptiveSamplingEnabled && policy.fixedOrder(poolKey.model) == nil {
			channelSmartScheduleApplySwitchConfirmation(&plan, candidates, policy, false)
		}
		for channelId, details := range plan.Details {
			if details == nil {
				continue
			}
			window := windows[channelSmartScheduleRouteKey{channelId: channelId, group: poolKey.group, model: poolKey.model}]
			channelSmartScheduleAttachRealtimeWindow(details, window.snapshot)
			for _, index := range window.members {
				responses[index].CurrentWindowScoreDetails = details
				responses[index].CurrentWindowScore = channelSmartScheduleCopyFloat(details.FinalScore)
			}
		}
	}
	return nil
}
