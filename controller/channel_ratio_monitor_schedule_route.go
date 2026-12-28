package controller

import (
	"context"
	"fmt"
	"math"
	"slices"
	"sort"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

type channelSmartScheduleRouteKey struct {
	channelId int
	group     string
	model     string
}

type channelSmartScheduleRoutePoolKey struct {
	group string
	model string
}

type channelSmartScheduleModelKey struct {
	channelId int
	model     string
}

type channelSmartScheduleRouteDirectAction struct {
	key             channelSmartScheduleRouteKey
	currentPriority int64
	currentWeight   uint
	targetPriority  int64
	targetWeight    uint
	status          string
	message         string
}

func channelSmartScheduleSetPerformanceMetric(
	performance *channelSmartSchedulePerformance,
	metric model.ChannelMonitorRoutePerformanceMetric,
) *channelSmartSchedulePerformance {
	if performance == nil {
		performance = &channelSmartSchedulePerformance{}
	}
	performance.SampleGroupCount = max(performance.SampleGroupCount, metric.GroupCount)
	performance.FirstTokenSampleCount = metric.FirstTokenSampleCount
	performance.FirstTokenDurationSampleCount = metric.FirstTokenDurationSampleCount
	performance.TPSSampleCount = metric.TPSSampleCount
	performance.AverageFirstTokenMs = metric.AverageFirstTokenMs
	performance.WinsorizedAverageFirstTokenMs = metric.WinsorizedAverageFirstTokenMs
	performance.FirstTokenP50Ms = metric.FirstTokenP50Ms
	performance.FirstTokenP95Ms = metric.FirstTokenP95Ms
	performance.FirstTokenDurationBuckets = append(
		[]model.ChannelMonitorDurationBucket(nil), metric.FirstTokenDurationBuckets...,
	)
	performance.AverageTPS = metric.AverageTPS
	performance.LastUsedTime = metric.LastUsedTime
	return performance
}

func channelSmartScheduleStabilityDescription(performance *channelSmartSchedulePerformance) string {
	if performance == nil || performance.Stability == nil || performance.StabilitySampleCount <= 0 {
		return "稳定性统计不可用"
	}
	successRate := 0.0
	if performance.StabilitySampleCount > 0 {
		successRate = float64(performance.StabilitySuccessCount) / float64(performance.StabilitySampleCount) * 100
	}
	averageRetryFailureMs := 0.0
	if performance.StabilityRetryFailureCount > 0 {
		averageRetryFailureMs = performance.StabilityRetryFailureDurationTotalMs /
			float64(performance.StabilityRetryFailureCount)
	}
	description := fmt.Sprintf(
		"稳定性得分 %.1f%%，原始成功率 %.1f%%，最终失败 %d 次、重试失败 %d 次（平均 %.0f ms）",
		*performance.Stability*100,
		successRate,
		performance.StabilityFinalFailureCount,
		performance.StabilityRetryFailureCount,
		averageRetryFailureMs,
	)
	if performance.JitterAvailable && performance.JitterThresholdMs != nil {
		p50Ms := 0.0
		if performance.FirstTokenP50Ms != nil {
			p50Ms = *performance.FirstTokenP50Ms
		}
		p95Ms := 0.0
		if performance.FirstTokenP95Ms != nil {
			p95Ms = *performance.FirstTokenP95Ms
		}
		description += fmt.Sprintf(
			"；首字 P50 %.0f ms、P95 %.0f ms、固定慢阈值 %.0f ms、慢成功 %d/%d（容忍 %d，处罚 %.0f）",
			p50Ms,
			p95Ms,
			*performance.JitterThresholdMs,
			performance.JitterSlowCount,
			performance.JitterSampleCount,
			performance.JitterAllowedCount,
			performance.JitterPenalty,
		)
	}
	return description
}

func channelSmartScheduleSetStabilityMetric(
	performance *channelSmartSchedulePerformance,
	metric model.ChannelMonitorRouteStabilityMetric,
) *channelSmartSchedulePerformance {
	if performance == nil {
		performance = &channelSmartSchedulePerformance{}
	}
	performance.SampleGroupCount = max(performance.SampleGroupCount, metric.GroupCount)
	performance.Stability = nil
	performance.StabilitySampleCount = 0
	performance.StabilitySuccessCount = metric.SuccessCount
	performance.StabilityFailureCount = metric.FailureCount
	performance.StabilityFinalFailureCount = metric.FinalFailureCount
	performance.StabilityRetryFailureCount = metric.RetryFailureCount
	performance.StabilityRetryFailureDurationTotalMs = metric.AverageRetryFailureDurationMs * float64(metric.RetryFailureCount)
	performance.StabilityFailureDurationBuckets = append(
		[]model.ChannelMonitorFailureDurationBucket(nil), metric.RetryFailureDurationBuckets...,
	)
	return performance
}

func channelSmartScheduleMergeAdaptiveHealthMetric(
	production model.ChannelSmartScheduleAdaptiveHealthMetric,
	samples model.ChannelSmartScheduleAdaptiveHealthMetric,
) model.ChannelSmartScheduleAdaptiveHealthMetric {
	production.RequestCount += samples.RequestCount
	production.FailureCount += samples.FailureCount
	production.SlowRequestCount += samples.SlowRequestCount
	production.HealthyRequestCount += samples.HealthyRequestCount
	production.FirstTokenCount += samples.FirstTokenCount
	production.FirstTokenTotalMs += samples.FirstTokenTotalMs
	productionHasWeightedTPS := production.TPSOutputTokens > 0 && production.TPSGenerationDurationMs > 0
	samplesHaveWeightedTPS := samples.TPSOutputTokens > 0 && samples.TPSGenerationDurationMs > 0
	switch {
	case productionHasWeightedTPS && samplesHaveWeightedTPS:
		production.TPSSampleCount += samples.TPSSampleCount
		production.TPSOutputTokens += samples.TPSOutputTokens
		production.TPSGenerationDurationMs += samples.TPSGenerationDurationMs
	case samplesHaveWeightedTPS:
		production.TPSSampleCount = samples.TPSSampleCount
		production.TPSTotal = 0
		production.TPSOutputTokens = samples.TPSOutputTokens
		production.TPSGenerationDurationMs = samples.TPSGenerationDurationMs
	case !productionHasWeightedTPS:
		production.TPSSampleCount += samples.TPSSampleCount
		production.TPSTotal += samples.TPSTotal
	}
	production.LatencyPressure += samples.LatencyPressure
	production.LastUsedTime = max(production.LastUsedTime, samples.LastUsedTime)
	production.StabilitySuccessCount += samples.StabilitySuccessCount
	production.StabilityFailureCount += samples.StabilityFailureCount
	production.StabilityFinalFailureCount += samples.StabilityFinalFailureCount
	production.StabilityRetryFailureCount += samples.StabilityRetryFailureCount
	production.RetryFailureDurationTotalMs += samples.RetryFailureDurationTotalMs
	production.RetryFailureDurationBuckets = append(
		production.RetryFailureDurationBuckets,
		samples.RetryFailureDurationBuckets...,
	)
	production.FirstTokenDurationBuckets = append(
		production.FirstTokenDurationBuckets,
		samples.FirstTokenDurationBuckets...,
	)
	return production
}

func channelSmartScheduleRemainingAdaptiveWindowRequests(limit int, used int64) int {
	if limit <= 0 {
		return 0
	}
	if used <= 0 {
		return limit
	}
	if used >= int64(limit) {
		return 0
	}
	return limit - int(used)
}

func channelSmartScheduleClonePerformance(
	performance *channelSmartSchedulePerformance,
) *channelSmartSchedulePerformance {
	if performance == nil {
		return nil
	}
	cloned := *performance
	cloned.FirstTokenDurationBuckets = append(
		[]model.ChannelMonitorDurationBucket(nil), performance.FirstTokenDurationBuckets...,
	)
	cloned.StabilityFailureDurationBuckets = append(
		[]model.ChannelMonitorFailureDurationBucket(nil), performance.StabilityFailureDurationBuckets...,
	)
	return &cloned
}

func channelSmartScheduleCombineWindowPerformance(
	business *channelSmartSchedulePerformance,
	stability *channelSmartSchedulePerformance,
) *channelSmartSchedulePerformance {
	if business == nil && stability == nil {
		return nil
	}
	combined := channelSmartScheduleClonePerformance(business)
	if combined == nil {
		combined = &channelSmartSchedulePerformance{}
	}
	if stability == nil {
		return combined
	}
	combined.SampleGroupCount = max(combined.SampleGroupCount, stability.SampleGroupCount)
	combined.StabilitySampleCount = stability.StabilitySampleCount
	combined.Stability = stability.Stability
	combined.StabilitySuccessCount = stability.StabilitySuccessCount
	combined.StabilityFailureCount = stability.StabilityFailureCount
	combined.StabilityFinalFailureCount = stability.StabilityFinalFailureCount
	combined.StabilityRetryFailureCount = stability.StabilityRetryFailureCount
	combined.StabilityRetryFailureDurationTotalMs = stability.StabilityRetryFailureDurationTotalMs
	combined.StabilityFailureDurationBuckets = append(
		[]model.ChannelMonitorFailureDurationBucket(nil),
		stability.StabilityFailureDurationBuckets...,
	)
	combined.FirstTokenDurationSampleCount = stability.FirstTokenDurationSampleCount
	combined.FirstTokenP50Ms = stability.FirstTokenP50Ms
	combined.FirstTokenP95Ms = stability.FirstTokenP95Ms
	combined.FirstTokenDurationBuckets = append(
		[]model.ChannelMonitorDurationBucket(nil),
		stability.FirstTokenDurationBuckets...,
	)
	return combined
}

func channelSmartScheduleApplyJitterMeasurement(
	performance *channelSmartSchedulePerformance,
	policy channelSmartSchedulePolicy,
) {
	if performance == nil {
		return
	}
	performance.FirstTokenDurationSampleCount, performance.FirstTokenP50Ms, performance.FirstTokenP95Ms,
		performance.WinsorizedAverageFirstTokenMs = model.SummarizeChannelMonitorDurationBuckets(
		performance.FirstTokenDurationBuckets,
	)
	if performance.FirstTokenDurationSampleCount < int64(policy.MinSamples) {
		return
	}
	measurement := channelSmartScheduleMeasureJitter(
		performance.FirstTokenDurationBuckets,
		policy.MinSamples,
		policy,
	)
	performance.JitterAvailable = measurement.Available
	if measurement.Available {
		thresholdMs := measurement.ThresholdMs
		performance.JitterThresholdMs = &thresholdMs
	}
	performance.JitterSampleCount = measurement.SampleCount
	performance.JitterSlowCount = measurement.SlowCount
	performance.JitterAllowedCount = measurement.AllowedCount
	performance.JitterPenalty = measurement.Penalty
	if measurement.Available {
		performance.Stability = channelSmartScheduleApplyJitterPenalty(
			performance.Stability,
			performance.StabilitySampleCount,
			measurement.Penalty,
		)
	}
}

func runChannelSmartScheduleByRouteOnce(
	ctx context.Context,
	reportProgress func(processed, total int),
	forceReset bool,
	settings channelMonitorSettings,
	result channelSmartScheduleTaskResult,
) (channelSmartScheduleTaskResult, error) {
	if err := model.InitializeChannelSmartScheduleRouteStates(); err != nil {
		return result, err
	}
	manualRoutingChanged, err := model.ClearExpiredChannelSmartScheduleRoutePrimaries(common.GetTimestamp())
	if err != nil {
		return result, err
	}
	cacheDirty := manualRoutingChanged
	defer func() {
		if cacheDirty {
			model.InitChannelCache()
		}
	}()
	controlRevision, err := model.GetChannelSmartScheduleControlRevision()
	if err != nil {
		return result, err
	}
	routes, err := model.GetChannelSmartScheduleRoutesForScheduling(ctx)
	if err != nil {
		return result, err
	}
	policyByGroup := make(map[string]channelSmartSchedulePolicy, len(settings.SmartScheduleGroupPolicies))
	for _, groupPolicy := range settings.SmartScheduleGroupPolicies {
		policyByGroup[groupPolicy.Group] = groupPolicy.policy()
	}
	selectedRoutes := make([]model.ChannelSmartScheduleRoute, 0, len(routes))
	for _, route := range routes {
		policy, configured := policyByGroup[route.Group]
		if !configured {
			continue
		}
		if len(policy.Models) > 0 && !slices.Contains(policy.Models, route.Model) {
			continue
		}
		selectedRoutes = append(selectedRoutes, route)
	}
	physicalSelectedRoutes := append([]model.ChannelSmartScheduleRoute(nil), selectedRoutes...)
	physicalRouteByKey := make(map[channelSmartScheduleRouteKey]model.ChannelSmartScheduleRoute, len(physicalSelectedRoutes))
	for _, route := range physicalSelectedRoutes {
		physicalRouteByKey[channelSmartScheduleRouteKey{channelId: route.ChannelId, group: route.Group, model: route.Model}] = route
	}
	selectedRoutes, err = model.CoalesceChannelSmartScheduleSchedulingRoutes(selectedRoutes, controlRevision)
	if err != nil {
		return result, err
	}
	result.Total = len(selectedRoutes)
	if result.Total == 0 {
		reportProgress(0, 0)
		return result, nil
	}
	economicSnapshot, err := model.GetChannelSmartScheduleEconomicSnapshotForRefresh(ctx)
	if err != nil {
		return result, err
	}
	monitorByChannel := make(map[int]model.ChannelRatioMonitor, len(economicSnapshot.Monitors))
	for _, monitor := range economicSnapshot.Monitors {
		monitorByChannel[monitor.ChannelId] = monitor
	}
	groupRatios := economicSnapshot.GroupRatios
	economicRevision := economicSnapshot.Revision

	now := common.GetTimestamp()
	performanceStart := now - int64(settings.SmartSchedulePerformanceWindowMinutes*60)

	poolCandidates := make(map[channelSmartScheduleRoutePoolKey][]channelSmartScheduleCandidate)
	poolRoutes := make(map[channelSmartScheduleRoutePoolKey][]model.ChannelSmartScheduleRoute)
	for _, route := range physicalSelectedRoutes {
		poolKey := channelSmartScheduleRoutePoolKey{group: route.Group, model: route.Model}
		poolRoutes[poolKey] = append(poolRoutes[poolKey], route)
	}
	routeKeyByPoolChannel := make(map[channelSmartScheduleRoutePoolKey]map[int]channelSmartScheduleRouteKey)
	directActions := make([]channelSmartScheduleRouteDirectAction, 0)
	statusUpdates := make([]model.ChannelSmartScheduleRouteResultUpdate, 0, len(selectedRoutes))
	scoreDetailsByRoute := make(map[channelSmartScheduleRouteKey]*model.ChannelSmartScheduleScoreDetails, len(selectedRoutes))
	routeByKey := make(map[channelSmartScheduleRouteKey]model.ChannelSmartScheduleRoute, len(selectedRoutes))
	for _, route := range selectedRoutes {
		policy := policyByGroup[route.Group]
		poolKey := channelSmartScheduleRoutePoolKey{group: route.Group, model: route.Model}
		// Keep scoring the automatic baseline for fallback and for switching
		// back. Suspend legacy pins in this planning copy only.
		if policy.fixedOrder(route.Model) != nil {
			route.State.ManualPrimaryUntil = 0
			route.State.ManualPrimaryAllowStabilityDegrade = false
		}
		manualPrimary := route.State.ManualPrimaryUntil > now
		key := channelSmartScheduleRouteKey{channelId: route.ChannelId, group: route.Group, model: route.Model}
		monitor, monitorAvailable := monitorByChannel[route.ChannelId]
		groupRatio, groupRatioAvailable := groupRatios[route.Group]
		economics := channelSmartScheduleClassifyEconomics(
			monitor,
			monitorAvailable,
			groupRatio,
			groupRatioAvailable,
		)
		routeStabilityWindowStart := now - int64(policy.StabilityWindowMinutes*60)
		if route.State.StabilityState == model.ChannelSmartScheduleStabilityProbing &&
			route.State.StabilitySince > routeStabilityWindowStart {
			routeStabilityWindowStart = route.State.StabilitySince
		}
		adaptiveWindowStart := now - int64(policy.AdaptiveSamplingWindowSeconds)
		readWindowStart := min(adaptiveWindowStart, performanceStart, routeStabilityWindowStart)
		routeEvents, scoreSnapshot, err := channelSmartScheduleSchedulingRouteRealtimeEvents(
			ctx, route, readWindowStart, route.SharedSamples.ObservationSince, 0,
		)
		if err != nil {
			return result, fmt.Errorf("读取渠道 %d 模型 %s 的 Redis 健康窗口失败: %w", route.ChannelId, route.Model, err)
		}
		adaptiveHealthMetric := channelSmartScheduleRealtimeAdaptiveMetricFromEvents(
			channelSmartScheduleEventsForWindow(
				routeEvents, adaptiveWindowStart, policy.AdaptiveSamplingWindowRequests,
			),
			policy.AdaptiveSamplingFirstTokenWarningSeconds,
			policy.AdaptiveSamplingFirstTokenCriticalSeconds,
			policy.FirstTokenContext,
		)
		performanceMetric := channelSmartScheduleRealtimeAdaptiveMetricFromEvents(
			channelSmartScheduleEventsForWindow(routeEvents, performanceStart, 0),
			policy.AdaptiveSamplingFirstTokenWarningSeconds,
			policy.AdaptiveSamplingFirstTokenCriticalSeconds,
			policy.FirstTokenContext,
		)
		stabilityMetric := channelSmartScheduleRealtimeAdaptiveMetricFromEvents(
			channelSmartScheduleEventsForWindow(routeEvents, routeStabilityWindowStart, 0),
			policy.AdaptiveSamplingFirstTokenWarningSeconds,
			policy.AdaptiveSamplingFirstTokenCriticalSeconds,
			policy.FirstTokenContext,
		)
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
		routeStabilityAvailable := stabilityMetric.RequestCount > 0
		routeByKey[key] = route
		scoreDetailsByRoute[key] = channelSmartScheduleNewScoreDetails(
			channelSmartScheduleCandidate{
				ChannelId: route.ChannelId, ManualPrimary: manualPrimary,
				Ratio: economics.CostRatio, CostRatio: economics.CostRatio,
				GroupRatio: economics.GroupRatio, GrossMargin: economics.GrossMargin,
				EconomicRole: economics.EconomicRole,
			},
			policy.Strategy, policy.StabilityEnabled, policy.ApplyMode, policy.MinSamples,
			forceReset, policy.Scoring,
		)
		channelSmartScheduleAttachRealtimeWindow(scoreDetailsByRoute[key], scoreSnapshot)
		currentPriority := route.Priority
		currentWeight := route.Weight
		if route.State.TemporaryTrafficKind != "" && route.State.BaseRank > 0 {
			currentPriority = route.State.BasePriority
			currentWeight = route.State.BaseWeight
		}
		if forceReset && route.ChannelStatus == common.ChannelStatusEnabled && route.Enabled &&
			route.State.Participates() && !route.TrafficPaused(now) && route.State.StabilityState == "" {
			currentPriority = channelMonitorSmartScheduleBaselinePriority
			currentWeight = channelMonitorSmartScheduleMinWeight
		}
		if route.ChannelStatus != common.ChannelStatusEnabled || !route.Enabled ||
			!route.State.Participates() || route.TrafficPaused(now) {
			reason := "该分组和模型路由未参与智能调度"
			if route.ChannelStatus != common.ChannelStatusEnabled {
				reason = "渠道已禁用，未参与本次调度"
			} else if !route.Enabled {
				reason = "该分组和模型路由已禁用，未参与本次调度"
			} else if route.TrafficPaused(now) {
				reason = "该渠道在此分组和模型的路由流量暂停中，未参与本次调度"
			}
			result.Skipped++
			channelSmartScheduleSetAdjustmentReason(scoreDetailsByRoute[key], reason)
			result.recordAdjustment(channelSmartScheduleTaskAdjustment{
				ChannelId: route.ChannelId, ChannelName: route.ChannelName,
				Group: route.Group, Model: route.Model,
				Action:      channelSmartScheduleAdjustmentSkipped,
				OldPriority: route.Priority, NewPriority: route.Priority,
				OldWeight: route.Weight, NewWeight: route.Weight,
				ScoreDetails:                       scoreDetailsByRoute[key],
				Reason:                             reason,
				ManualPrimary:                      manualPrimary,
				ManualPrimaryUntil:                 route.State.ManualPrimaryUntil,
				ManualPrimaryAllowStabilityDegrade: route.State.ManualPrimaryAllowStabilityDegrade,
			})
			continue
		}
		runtimeProtectionActive := route.State.RuntimeProtectionUntil > now
		if runtimeProtectionActive {
			reason := fmt.Sprintf(
				"运行时稳定性保护中，保留上一轮优先级和权重，保护至 %s",
				time.Unix(route.State.RuntimeProtectionUntil, 0).Format("2006-01-02 15:04:05"),
			)
			result.Skipped++
			channelSmartScheduleSetAdjustmentReason(scoreDetailsByRoute[key], reason)
			result.recordAdjustment(channelSmartScheduleTaskAdjustment{
				ChannelId: route.ChannelId, ChannelName: route.ChannelName,
				Group: route.Group, Model: route.Model,
				Action:      channelSmartScheduleAdjustmentSkipped,
				OldPriority: route.Priority, NewPriority: route.Priority,
				OldWeight: route.Weight, NewWeight: route.Weight,
				ScoreDetails:                       scoreDetailsByRoute[key],
				Reason:                             reason,
				ManualPrimary:                      manualPrimary,
				ManualPrimaryUntil:                 route.State.ManualPrimaryUntil,
				ManualPrimaryAllowStabilityDegrade: route.State.ManualPrimaryAllowStabilityDegrade,
			})
			continue
		}
		// The physical expiry timer cannot see the versioned logical state.
		// A quiet, degraded group has no recent samples until it is released.
		if route.LogicalChannelId > 0 && policy.StabilityEnabled && settings.SmartScheduleControlRevision == controlRevision &&
			route.State.StabilityState == model.ChannelSmartScheduleStabilityDegraded &&
			route.State.StabilityUntil > 0 && route.State.StabilityUntil <= now {
			eligible := slices.ContainsFunc(route.LogicalMemberIds, func(id int) bool {
				member := physicalRouteByKey[channelSmartScheduleRouteKey{channelId: id, group: route.Group, model: route.Model}]
				return member.ChannelStatus == common.ChannelStatusEnabled && member.Enabled && member.State.Participates() &&
					!member.TrafficPaused(now) && member.State.RuntimeProtectionUntil <= now
			})
			if eligible {
				statusUpdates = append(statusUpdates, channelSmartScheduleRouteStatusUpdate(
					key, model.ChannelSmartScheduleStatusSucceeded, "逻辑组稳定性冷却已到期，进入小流量试放",
					nil, 0, model.ChannelSmartScheduleStabilityReleaseWeight, now,
					&model.ChannelSmartScheduleStabilityUpdate{
						State: model.ChannelSmartScheduleStabilityProbing, ReleaseMaxPromptTokens: policy.StabilityReleaseMaxPromptTokens,
					},
				))
				continue
			}
		}
		if route.State.StabilityState != "" && (!policy.StabilityEnabled || !routeStabilityAvailable) {
			directActions = append(directActions, channelSmartScheduleRouteDirectAction{
				key: key, currentPriority: currentPriority, currentWeight: currentWeight,
				targetPriority: currentPriority, targetWeight: currentWeight,
				status:  model.ChannelSmartScheduleStatusSkipped,
				message: "稳定性保护未启用或统计不可用，保持当前安全状态",
			})
			continue
		}

		switch route.State.StabilityState {
		case model.ChannelSmartScheduleStabilityDegraded:
			message := "稳定性降级中，等待独立计时器进入试放"
			if route.State.StabilityUntil > now {
				message = fmt.Sprintf("稳定性降级中，将于 %s 后试放",
					time.Unix(route.State.StabilityUntil, 0).Format("2006-01-02 15:04:05"))
			}
			directActions = append(directActions, channelSmartScheduleRouteDirectAction{
				key: key, currentPriority: currentPriority, currentWeight: currentWeight,
				targetPriority: currentPriority,
				targetWeight:   currentWeight,
				status:         model.ChannelSmartScheduleStatusSkipped,
				message:        message,
			})
			continue
		case model.ChannelSmartScheduleStabilityProbing, "":
		default:
			directActions = append(directActions, channelSmartScheduleRouteDirectAction{
				key: key, currentPriority: currentPriority, currentWeight: currentWeight,
				targetPriority: currentPriority, targetWeight: currentWeight,
				status:  model.ChannelSmartScheduleStatusSkipped,
				message: "稳定性调度状态无效，保持当前安全状态",
			})
			continue
		}

		health := channelSmartScheduleEvaluateHealth(route.State, adaptiveHealthMetric, policy)
		candidate := channelSmartScheduleCandidate{
			ChannelId: route.ChannelId, CurrentPriority: currentPriority, CurrentWeight: currentWeight,
			StabilityAvailable: routeStabilityAvailable, ManualPrimary: manualPrimary,
			HealthState: health.State, HealthPressure: health.Pressure,
			HealthErrorPressure: health.ErrorPressure, HealthLatencyPressure: health.LatencyPressure,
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
			Ratio:                                 economics.CostRatio, CostRatio: economics.CostRatio,
			GroupRatio: economics.GroupRatio, GrossMargin: economics.GrossMargin,
			EconomicRole: economics.EconomicRole,
		}
		candidate.FirstTokenContextAdjusted = performanceMetric.ContextAdjusted
		candidate.SampleGroupCount = performance.SampleGroupCount
		candidate.FirstTokenMs = performance.AverageFirstTokenMs
		if policy.JitterEnabled && performance.WinsorizedAverageFirstTokenMs != nil {
			candidate.FirstTokenMs = performance.WinsorizedAverageFirstTokenMs
		}
		candidate.TPS = performance.AverageTPS
		candidate.FirstTokenSampleCount = performance.FirstTokenSampleCount
		candidate.TPSSampleCount = performance.TPSSampleCount
		candidate.Stability = performance.Stability
		candidate.StabilitySampleCount = performance.StabilitySampleCount
		candidate.SampleDebt = channelSmartScheduleCandidateSampleDebt(
			candidate, policy.Strategy, policy.StabilityEnabled, policy.Scoring, policy.MinSamples,
		)
		scoreDetailsByRoute[key] = channelSmartScheduleNewScoreDetails(
			candidate, policy.Strategy, policy.StabilityEnabled, policy.ApplyMode,
			policy.MinSamples, forceReset, policy.Scoring,
		)
		channelSmartScheduleAttachRealtimeWindow(scoreDetailsByRoute[key], scoreSnapshot)

		if route.State.StabilityState == model.ChannelSmartScheduleStabilityProbing {
			directActions = append(directActions, channelSmartScheduleRouteDirectAction{
				key: key, currentPriority: currentPriority, currentWeight: currentWeight,
				targetPriority: currentPriority, targetWeight: currentWeight,
				status:  model.ChannelSmartScheduleStatusSkipped,
				message: "稳定性试放中，恢复仅由实际请求、手动测试或定时探测结果触发",
			})
			continue
		}

		scoreDetailsByRoute[key] = channelSmartScheduleNewScoreDetails(
			candidate, policy.Strategy, policy.StabilityEnabled, policy.ApplyMode,
			policy.MinSamples, forceReset, policy.Scoring,
		)
		channelSmartScheduleAttachRealtimeWindow(scoreDetailsByRoute[key], scoreSnapshot)
		candidate.PreviousBaseRank = route.State.BaseRank
		poolCandidates[poolKey] = append(poolCandidates[poolKey], candidate)
		if routeKeyByPoolChannel[poolKey] == nil {
			routeKeyByPoolChannel[poolKey] = make(map[int]channelSmartScheduleRouteKey)
		}
		routeKeyByPoolChannel[poolKey][route.ChannelId] = key
	}

	fixedChannelByPool := make(map[channelSmartScheduleRoutePoolKey]int)
	fixedPriorityByPool := make(map[channelSmartScheduleRoutePoolKey]int64)
	fixedPriorityBlockedByPool := make(map[channelSmartScheduleRoutePoolKey]bool)
	for poolKey, routes := range poolRoutes {
		if policyByGroup[poolKey.group].fixedOrder(poolKey.model) != nil {
			continue
		}
		fixedChannelId := 0
		fixedTargetPriority := int64(1)
		for _, route := range routes {
			if route.State.ManualPrimaryUntil > now &&
				route.State.Participates() && route.ChannelStatus == common.ChannelStatusEnabled &&
				route.Enabled && !route.TrafficPaused(now) {
				fixedChannelId = route.ChannelId
				fixedTargetPriority = max(
					fixedTargetPriority,
					route.Priority,
					route.State.LastSchedulePriority,
					route.State.StabilitySavedPriority,
				)
				break
			}
		}
		if fixedChannelId == 0 {
			continue
		}
		for _, route := range routes {
			if route.ChannelId == fixedChannelId || route.ChannelStatus != common.ChannelStatusEnabled ||
				!route.Enabled || !route.State.Participates() || route.TrafficPaused(now) {
				continue
			}
			if route.Priority == math.MaxInt64 {
				fixedPriorityBlockedByPool[poolKey] = true
				break
			}
			fixedTargetPriority = max(fixedTargetPriority, route.Priority+1)
		}
		fixedChannelByPool[poolKey] = fixedChannelId
		fixedPriorityByPool[poolKey] = fixedTargetPriority
	}
	for poolKey, candidates := range poolCandidates {
		policy := policyByGroup[poolKey.group]
		fixedChannelId := fixedChannelByPool[poolKey]
		fixedTargetPriority := fixedPriorityByPool[poolKey]
		for index := range candidates {
			if candidates[index].ChannelId != fixedChannelId {
				continue
			}
			candidates[index].ManualTargetPriority = fixedTargetPriority
			if policy.ApplyMode == channelMonitorSmartScheduleApplyWeight {
				candidates[index].CurrentPriority = fixedTargetPriority
			}
			break
		}
		if fixedChannelId > 0 && fixedPriorityBlockedByPool[poolKey] {
			failure := fmt.Errorf("池内存在最大优先级路由，无法把固定主渠道提升到更高优先级")
			for _, candidate := range candidates {
				key := routeKeyByPoolChannel[poolKey][candidate.ChannelId]
				route := routeByKey[key]
				message := result.recordFailure(
					candidate.ChannelId, route.ChannelName, poolKey.group, poolKey.model, "plan", failure,
				)
				result.recordAdjustment(channelSmartScheduleTaskAdjustment{
					ChannelId: candidate.ChannelId, ChannelName: route.ChannelName,
					Group: poolKey.group, Model: poolKey.model,
					Action: channelSmartScheduleAdjustmentFailed, Reason: message, FailureStage: "plan",
					OldPriority: route.Priority, NewPriority: route.Priority,
					OldWeight: route.Weight, NewWeight: route.Weight,
					PreviousEffectiveTime:     route.State.LastScheduleTime,
					PreviousEffectivePriority: route.State.LastSchedulePriority,
					PreviousEffectiveWeight:   route.State.LastScheduleWeight,
				})
			}
			continue
		}
		plan := planChannelSmartScheduleWithScoring(
			candidates, policy.Strategy, policy.StabilityEnabled,
			policy.ApplyMode, policy.MinSamples, forceReset, policy.Scoring,
		)
		if policy.AdaptiveSamplingEnabled && policy.fixedOrder(poolKey.model) == nil {
			channelSmartScheduleApplySwitchConfirmation(&plan, candidates, policy, forceReset)
		}
		result.Planned += len(plan.Items)
		for _, candidate := range candidates {
			reason, skipped := plan.Skipped[candidate.ChannelId]
			if !skipped {
				continue
			}
			key := routeKeyByPoolChannel[poolKey][candidate.ChannelId]
			scoreDetailsByRoute[key] = plan.Details[candidate.ChannelId]
			update := channelSmartScheduleRouteStatusUpdate(
				key, model.ChannelSmartScheduleStatusSkipped, reason, nil,
				candidate.CurrentPriority, candidate.CurrentWeight, now, nil,
			)
			statusUpdates = append(statusUpdates, update)
		}
		for _, item := range plan.Items {
			key := routeKeyByPoolChannel[poolKey][item.ChannelId]
			scoreDetailsByRoute[key] = item.ScoreDetails
			var score *float64
			if item.Scored {
				value := item.Score
				score = &value
			}
			message := ""
			if policy.fixedOrder(poolKey.model) != nil {
				message = "按手动顺序选路，自动评分仅用于展示和名单外兜底"
			} else if route := routeByKey[key]; route.State.ManualPrimaryUntil > now {
				message = "管理员已永久固定为主渠道"
				if route.State.ManualPrimaryUntil < common.ChannelMonitorSmartSchedulePermanentUntil {
					message = fmt.Sprintf("管理员已固定为主渠道，固定至 %s",
						time.Unix(route.State.ManualPrimaryUntil, 0).Format("2006-01-02 15:04:05"))
				}
			}
			update := channelSmartScheduleRouteStatusUpdate(
				key, model.ChannelSmartScheduleStatusSucceeded, message, score,
				item.TargetPriority, item.TargetWeight, now, nil,
			)
			if policy.ApplyMode == channelMonitorSmartScheduleApplyPriorityWeight {
				update.RoutingSnapshot = &model.ChannelSmartScheduleRoutingSnapshotUpdate{
					BaseRank: item.BaseRank, BasePriority: item.BasePriority, BaseWeight: item.BaseWeight,
				}
			}
			statusUpdates = append(statusUpdates, update)
		}
	}
	for _, action := range directActions {
		update := channelSmartScheduleRouteStatusUpdate(
			action.key, action.status, action.message, nil, action.targetPriority,
			action.targetWeight, now, nil,
		)
		statusUpdates = append(statusUpdates, update)
	}
	for index := range statusUpdates {
		key := channelSmartScheduleRouteKey{
			channelId: statusUpdates[index].ChannelId,
			group:     statusUpdates[index].Group,
			model:     statusUpdates[index].Model,
		}
		statusUpdates[index].ScoreDetails = scoreDetailsByRoute[key]
		if statusUpdates[index].ScoreDetails != nil && statusUpdates[index].Error != "" {
			channelSmartScheduleSetAdjustmentReason(statusUpdates[index].ScoreDetails, statusUpdates[index].Error)
		}
	}
	logicalProjectedUpdates := make([]model.ChannelSmartScheduleRouteResultUpdate, 0, len(statusUpdates))
	for _, update := range statusUpdates {
		key := channelSmartScheduleRouteKey{channelId: update.ChannelId, group: update.Group, model: update.Model}
		route := routeByKey[key]
		if route.LogicalChannelId <= 0 {
			logicalProjectedUpdates = append(logicalProjectedUpdates, update)
			continue
		}
		for _, memberChannelId := range route.LogicalMemberIds {
			memberKey := channelSmartScheduleRouteKey{channelId: memberChannelId, group: update.Group, model: update.Model}
			if _, exists := physicalRouteByKey[memberKey]; !exists {
				return result, fmt.Errorf("逻辑渠道组成员 %d 缺少智能调度物理路由", memberChannelId)
			}
			projected := update
			projected.ChannelId = memberChannelId
			projected.LogicalChannelId = route.LogicalChannelId
			projected.LogicalRevision = route.LogicalRevision
			projected.ExpectedLogicalStateRevision = route.State.Revision
			projected.LogicalProjectionOnly = memberChannelId != route.ChannelId
			logicalProjectedUpdates = append(logicalProjectedUpdates, projected)
		}
	}
	statusUpdates = logicalProjectedUpdates

	processed := result.Skipped
	updatesByPool := make(map[channelSmartScheduleRoutePoolKey][]model.ChannelSmartScheduleRouteResultUpdate)
	updatesByKey := make(map[channelSmartScheduleRouteKey]struct{}, len(statusUpdates))
	for _, update := range statusUpdates {
		key := channelSmartScheduleRouteKey{channelId: update.ChannelId, group: update.Group, model: update.Model}
		route := physicalRouteByKey[key]
		update.PoolGuard = true
		update.ExpectedRevision = route.State.Revision
		update.ExpectedControlRevision = controlRevision
		update.ExpectedEconomicRevision = economicRevision
		update.ExpectedParticipationSet = route.State.ParticipationSet
		update.ExpectedExcluded = route.State.Excluded
		update.ExpectedAbilityEnabled = route.Enabled
		update.ExpectedChannelStatus = route.ChannelStatus
		update.ExpectedPriority = route.Priority
		update.ExpectedWeight = route.Weight
		runtimeOverlayActive := route.State.TemporaryTrafficKind != "" ||
			route.State.StabilityState != "" || route.State.RuntimeProtectionUntil > now ||
			route.State.ManualPrimaryUntil > now ||
			(route.State.BaseRank > 0 &&
				(route.Priority != route.State.BasePriority || route.Weight != route.State.BaseWeight))
		update.ApplyPriorityWeight = !runtimeOverlayActive &&
			(update.Priority != route.Priority || update.Weight != route.Weight)
		if update.ScoreDetails != nil && update.ScoreDetails.Decision.AdjustmentReason == "" {
			if runtimeOverlayActive && update.RoutingSnapshot != nil {
				channelSmartScheduleSetAdjustmentReason(
					update.ScoreDetails,
					"已更新基础优先级和权重，保留当前运行时覆盖并等待池级软刷新重放",
				)
			} else {
				channelSmartScheduleSetAdjustmentReason(update.ScoreDetails, channelSmartScheduleScoredAdjustmentReason(
					update.Score, update.Priority != route.Priority, update.Weight != route.Weight,
				))
			}
		}
		poolKey := channelSmartScheduleRoutePoolKey{group: update.Group, model: update.Model}
		updatesByPool[poolKey] = append(updatesByPool[poolKey], update)
		updatesByKey[key] = struct{}{}
	}
	for poolKey := range updatesByPool {
		for _, route := range poolRoutes[poolKey] {
			key := channelSmartScheduleRouteKey{channelId: route.ChannelId, group: route.Group, model: route.Model}
			if _, exists := updatesByKey[key]; exists {
				continue
			}
			updatesByPool[poolKey] = append(updatesByPool[poolKey], model.ChannelSmartScheduleRouteResultUpdate{
				ChannelId: route.ChannelId, Group: route.Group, Model: route.Model,
				Priority: route.Priority, Weight: route.Weight,
				PoolGuard: true, ObservationOnly: true,
				ExpectedRevision: route.State.Revision, ExpectedControlRevision: controlRevision,
				ExpectedEconomicRevision: economicRevision,
				ExpectedParticipationSet: route.State.ParticipationSet,
				ExpectedExcluded:         route.State.Excluded,
				ExpectedAbilityEnabled:   route.Enabled,
				ExpectedChannelStatus:    route.ChannelStatus,
				ExpectedPriority:         route.Priority, ExpectedWeight: route.Weight,
			})
		}
	}
	poolOrder := make([]channelSmartScheduleRoutePoolKey, 0, len(updatesByPool))
	for poolKey := range updatesByPool {
		poolOrder = append(poolOrder, poolKey)
	}
	sort.Slice(poolOrder, func(i int, j int) bool {
		if poolOrder[i].group != poolOrder[j].group {
			return poolOrder[i].group < poolOrder[j].group
		}
		return poolOrder[i].model < poolOrder[j].model
	})
	rescheduleRequired := false
	for _, poolKey := range poolOrder {
		select {
		case <-ctx.Done():
			return result, ctx.Err()
		default:
		}
		updates := updatesByPool[poolKey]
		sort.Slice(updates, func(i int, j int) bool { return updates[i].ChannelId < updates[j].ChannelId })
		outcomes, applyErr := model.ApplyChannelSmartScheduleRouteResults(updates)
		poolConflict := false
		poolConflictReason := ""
		for _, outcome := range outcomes {
			if outcome.ConflictReason != "" {
				poolConflict = true
				poolConflictReason = outcome.ConflictReason
				break
			}
		}
		if applyErr == nil {
			if len(outcomes) != len(updates) {
				poolConflict = true
				poolConflictReason = fmt.Sprintf("整池应用结果不完整（提交 %d 条，返回 %d 条），请检查服务日志", len(updates), len(outcomes))
			}
			for _, outcome := range outcomes {
				poolConflict = poolConflict || !outcome.Applied
				if !outcome.Applied && poolConflictReason == "" {
					poolConflictReason = outcome.ConflictReason
				}
			}
			if poolConflict && poolConflictReason == "" {
				poolConflictReason = "路由快照与当前配置不一致，整池保留上一轮结果；请刷新后重试并检查服务日志"
			}
		}
		rescheduleRequired = rescheduleRequired || poolConflict
		if applyErr == nil && !poolConflict {
			// Even unchanged routing writes a new state revision and schedule
			// result. Publish those inputs after the complete run as well.
			cacheDirty = true
			enqueueChannelSmartScheduleAdaptivePoolRefresh(poolKey.group, poolKey.model)
		}
		for index, update := range updates {
			if update.ObservationOnly || update.LogicalProjectionOnly {
				continue
			}
			key := channelSmartScheduleRouteKey{channelId: update.ChannelId, group: update.Group, model: update.Model}
			route := routeByKey[key]
			adjustment := channelSmartScheduleTaskAdjustment{
				ChannelId: update.ChannelId, ChannelName: route.ChannelName,
				Group: update.Group, Model: update.Model,
				OldPriority: route.Priority, NewPriority: update.Priority,
				OldWeight: route.Weight, NewWeight: update.Weight,
				Score: update.Score, ScoreDetails: update.ScoreDetails, Reason: update.Error,
				ManualPrimary:                      route.State.ManualPrimaryUntil > now,
				ManualPrimaryUntil:                 route.State.ManualPrimaryUntil,
				ManualPrimaryAllowStabilityDegrade: route.State.ManualPrimaryAllowStabilityDegrade,
				PreviousEffectiveTime:              route.State.LastScheduleTime,
				PreviousEffectivePriority:          route.State.LastSchedulePriority,
				PreviousEffectiveWeight:            route.State.LastScheduleWeight,
			}
			if applyErr != nil && !poolConflict {
				adjustment.Action = channelSmartScheduleAdjustmentFailed
				adjustment.FailureStage = "write"
				adjustment.Reason = result.recordFailure(
					update.ChannelId, route.ChannelName, update.Group, update.Model, adjustment.FailureStage, applyErr,
				)
			} else if poolConflict {
				adjustment.Action = channelSmartScheduleAdjustmentFailed
				adjustment.FailureStage = "configuration_conflict"
				adjustment.Reason = result.recordFailure(
					update.ChannelId, route.ChannelName, update.Group, update.Model, adjustment.FailureStage,
					fmt.Errorf("%s", poolConflictReason),
				)
			} else {
				if outcomes[index].RoutingChanged ||
					channelSmartScheduleRouteResultChangesTrafficState(route.State, update) {
					result.Updated++
					cacheDirty = cacheDirty || outcomes[index].RoutingChanged
					adjustment.Action = channelSmartScheduleAdjustmentUpdated
				} else if update.Status == model.ChannelSmartScheduleStatusSkipped {
					result.Skipped++
					adjustment.Action = channelSmartScheduleAdjustmentSkipped
				} else {
					result.Unchanged++
					adjustment.Action = channelSmartScheduleAdjustmentUnchanged
				}
			}
			if adjustment.Reason == "" {
				adjustment.Reason = channelSmartScheduleScoredAdjustmentReason(
					adjustment.Score,
					adjustment.OldPriority != adjustment.NewPriority,
					adjustment.OldWeight != adjustment.NewWeight,
				)
			}
			if adjustment.ScoreDetails != nil {
				channelSmartScheduleSetAdjustmentReason(adjustment.ScoreDetails, adjustment.Reason)
			}
			result.recordAdjustment(adjustment)
			processed++
			reportProgress(processed, result.Total)
		}
	}
	reportProgress(result.Total, result.Total)
	result.retryRequired = rescheduleRequired
	if result.Failed > 0 {
		if len(result.Failures) > 0 {
			return result, fmt.Errorf("%d 条智能调度路由未能应用，失败池已保留上一轮结果；首个失败原因：%s", result.Failed, result.Failures[0].Error)
		}
		return result, fmt.Errorf("%d 条智能调度路由未能应用，失败池已保留上一轮结果", result.Failed)
	}
	return result, nil
}

func channelSmartScheduleRouteResultChangesTrafficState(
	state model.ChannelSmartScheduleRouteState,
	update model.ChannelSmartScheduleRouteResultUpdate,
) bool {
	if stability := update.Stability; stability != nil &&
		(stability.State != state.StabilityState ||
			(stability.State != "" && stability.Until != state.StabilityUntil)) {
		return true
	}
	if update.RuntimeProtectionUntil != nil &&
		*update.RuntimeProtectionUntil != state.RuntimeProtectionUntil {
		return true
	}
	if snapshot := update.RoutingSnapshot; snapshot != nil {
		if !update.AdaptiveOverlayOnly &&
			(snapshot.BaseRank != state.BaseRank || snapshot.BasePriority != state.BasePriority ||
				snapshot.BaseWeight != state.BaseWeight) {
			return true
		}
		if update.AdaptiveOverlayOnly &&
			(snapshot.TemporaryTrafficKind != state.TemporaryTrafficKind ||
				snapshot.TemporaryTrafficSince != state.TemporaryTrafficSince ||
				snapshot.TemporaryTrafficTargetPercent != state.TemporaryTrafficTargetPercent ||
				snapshot.ExplorationMaxPromptTokens != state.ExplorationMaxPromptTokens) {
			return true
		}
	}
	if update.AdaptiveHealthSet &&
		(update.AdaptiveHealthState != state.AdaptiveHealthState ||
			math.Abs(update.AdaptiveHealthPressure-state.AdaptiveHealthPressure) > channelMonitorRatioEpsilon ||
			math.Abs(update.AdaptiveHealthFirstTokenWarningRequestPercent-state.AdaptiveHealthFirstTokenWarningRequestPercent) > channelMonitorRatioEpsilon ||
			update.AdaptiveHealthSampleCount != state.AdaptiveHealthSampleCount ||
			update.AdaptiveHealthLastSampleAt != state.AdaptiveHealthLastSampleAt) {
		return true
	}
	return false
}

func channelSmartScheduleScoredAdjustmentReason(score *float64, priorityChanged bool, weightChanged bool) string {
	scoreDescription := "根据智能调度评分"
	if score != nil {
		scoreDescription = fmt.Sprintf("根据智能调度评分 %.4f", *score)
	}
	switch {
	case priorityChanged && weightChanged:
		return scoreDescription + "，在同一分组和模型调度池中调整优先级和权重"
	case priorityChanged:
		return scoreDescription + "，在同一分组和模型调度池中调整优先级"
	case weightChanged:
		return scoreDescription + "，在同一分组和模型调度池中调整权重"
	default:
		return scoreDescription + "，计算后优先级和权重已是目标值，无需调整"
	}
}

func channelSmartScheduleRouteStatusUpdate(
	key channelSmartScheduleRouteKey,
	status string,
	message string,
	score *float64,
	priority int64,
	weight uint,
	updatedTime int64,
	stability *model.ChannelSmartScheduleStabilityUpdate,
) model.ChannelSmartScheduleRouteResultUpdate {
	return model.ChannelSmartScheduleRouteResultUpdate{
		ChannelId: key.channelId, Group: key.group, Model: key.model,
		Status: status, Error: message, Score: score, Priority: priority,
		Weight: weight, Time: updatedTime, Stability: stability,
	}
}

func channelSmartScheduleAttachHealthUpdate(
	update *model.ChannelSmartScheduleRouteResultUpdate,
	health channelSmartScheduleHealthUpdate,
) {
	if update == nil {
		return
	}
	update.AdaptiveHealthSet = true
	update.AdaptiveHealthState = health.State
	update.AdaptiveHealthPressure = health.Pressure
	update.AdaptiveHealthFirstTokenWarningRequestPercent = health.FirstTokenWarningRequestPercent
	update.AdaptiveHealthSampleCount = health.SampleCount
	update.AdaptiveHealthLastSampleAt = health.LastSampleAt
}
