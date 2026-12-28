package controller

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
)

const maxChannelSmartScheduleRuntimeRequestEvents = 1000
const minChannelSmartScheduleFailureRateRequests = 10

const channelSmartScheduleAdaptiveRefreshDelay = time.Second

type channelSmartScheduleRuntimeRequestEvent struct {
	Timestamp int64
	Failure   bool
}

type channelSmartScheduleRuntimeHealthSnapshot struct {
	ConsecutiveFailures int
	FailureTimes        []int64
	RequestEvents       []channelSmartScheduleRuntimeRequestEvent
	CoverageStart       int64
	WindowComplete      bool
}

type channelSmartScheduleWindowReader func(
	ctx context.Context,
	channelId int,
	modelName string,
) (service.ChannelMonitorRedisRouteHealthWindow, bool, error)

type channelSmartScheduleCooldownReader func(
	ctx context.Context,
	channelId int,
	modelName string,
) (int64, error)

type channelSmartScheduleAdaptiveRefreshEvent struct {
	database  any
	channelId int
	group     string
	modelName string
}

var channelSmartScheduleAdaptiveRefreshQueue = struct {
	sync.Mutex
	pending map[channelSmartScheduleAdaptiveRefreshEvent]struct{}
	running bool
}{
	pending: make(map[channelSmartScheduleAdaptiveRefreshEvent]struct{}),
}

func init() {
	service.RegisterChannelRateLimitCooldownExpiredHandler(
		func(channelId int, modelName string) {
			enqueueChannelSmartScheduleAdaptiveRefresh(channelId, modelName)
		},
	)
}

func channelSmartScheduleRuntimeHealthModelName(modelName string) string {
	return ratio_setting.FormatMatchingModelName(strings.TrimSpace(modelName))
}

func channelSmartScheduleProbeRecoveryRequest(
	channelId int,
	modelName string,
	resultTime int64,
	scheduled bool,
	failureReason string,
) (*model.ChannelSmartScheduleProbeRecoveryRequest, error) {
	settings := getChannelMonitorRuntimeSettings()
	if !settings.SmartScheduleEnabled || channelId <= 0 || strings.TrimSpace(modelName) == "" {
		return nil, nil
	}
	runtimeRoutes, err := model.GetChannelSmartScheduleRuntimeRoutes(channelId, modelName)
	if err != nil {
		return nil, err
	}
	request := &model.ChannelSmartScheduleProbeRecoveryRequest{
		ExpectedControlRevision: settings.SmartScheduleControlRevision,
		FailureReason:           failureReason,
	}
	for _, configured := range settings.SmartScheduleGroupPolicies {
		route, exists := runtimeRoutes[configured.Group]
		if !exists || (route.StabilityState != model.ChannelSmartScheduleStabilityDegraded &&
			route.StabilityState != model.ChannelSmartScheduleStabilityProbing) {
			continue
		}
		policy := configured.policy()
		if !policy.StabilityEnabled ||
			(len(policy.Models) > 0 && !slices.Contains(policy.Models, route.ModelName)) ||
			(scheduled && route.StabilityState == model.ChannelSmartScheduleStabilityDegraded &&
				!policy.DegradedProbeEnabled) {
			continue
		}
		cooldownMinutes := max(policy.CooldownMinutes, 1)
		request.Routes = append(request.Routes, model.ChannelSmartScheduleProbeRecoveryRoute{
			Group:                    configured.Group,
			Model:                    route.ModelName,
			RecoverySuccessThreshold: max(policy.RecoverySuccessThreshold, 1),
			CooldownUntil:            resultTime + int64(cooldownMinutes)*60,
		})
	}
	if len(request.Routes) == 0 {
		return nil, nil
	}
	failureReason = strings.TrimSpace(failureReason)
	if failureReason != "" {
		prefix := "手动测试失败，已清零恢复成功次数并续满稳定性保护"
		if scheduled {
			prefix = "降级期间定时探测失败，已延长稳定性保护"
		}
		request.FailureReason = prefix + "：" + failureReason
	}
	return request, nil
}

func applyChannelSmartScheduleProbeRecoveryResult(
	channelId int,
	modelName string,
	request *model.ChannelSmartScheduleProbeRecoveryRequest,
) {
	if request == nil {
		enqueueChannelSmartScheduleAdaptiveRefresh(channelId, modelName)
		return
	}
	result := request.Result
	if result.RoutingChanged {
		refreshed := true
		seen := make(map[channelSmartScheduleRoutePoolKey]struct{}, len(result.Recovered)+len(result.Renewed))
		keys := append(append([]model.ChannelSmartScheduleRouteKey(nil), result.Recovered...), result.Renewed...)
		for _, key := range keys {
			pool := channelSmartScheduleRoutePoolKey{group: key.Group, model: key.Model}
			if _, exists := seen[pool]; exists {
				continue
			}
			seen[pool] = struct{}{}
			if err := model.RefreshChannelSmartScheduleRoutePoolCache(key.Group, key.Model); err != nil {
				common.SysError("刷新探测恢复路由缓存失败: " + err.Error())
				refreshed = false
			}
		}
		if !refreshed {
			model.InitChannelCache()
		}
	}
	enqueueChannelSmartScheduleAdaptiveRefresh(channelId, modelName)
}

func channelSmartScheduleRuntimeConsecutiveFailures(
	events []channelSmartScheduleRuntimeRequestEvent,
) int {
	count := 0
	for index := len(events) - 1; index >= 0; index-- {
		if !events[index].Failure {
			break
		}
		count++
	}
	return count
}

func channelSmartScheduleRuntimeFailureCount(
	snapshot channelSmartScheduleRuntimeHealthSnapshot,
	now int64,
	windowSeconds int,
) int {
	count, _, _ := channelSmartScheduleRuntimeWindowFailureRate(
		snapshot, now, windowSeconds, maxChannelSmartScheduleRuntimeRequestEvents,
	)
	return count
}

func channelSmartScheduleRuntimeWindowFailureRate(
	snapshot channelSmartScheduleRuntimeHealthSnapshot,
	now int64,
	windowSeconds int,
	maxRequests int,
) (failureCount, requestCount int, events []channelSmartScheduleRuntimeRequestEvent) {
	return channelSmartScheduleRuntimeWindowFailureRateSince(
		snapshot, now, windowSeconds, maxRequests, 0,
	)
}

func channelSmartScheduleRuntimeWindowFailureRateSince(
	snapshot channelSmartScheduleRuntimeHealthSnapshot,
	now int64,
	windowSeconds int,
	maxRequests int,
	observationSince int64,
) (failureCount, requestCount int, events []channelSmartScheduleRuntimeRequestEvent) {
	if windowSeconds <= 0 || maxRequests <= 0 {
		return 0, 0, nil
	}
	allEvents := snapshot.RequestEvents
	if len(allEvents) == 0 && len(snapshot.FailureTimes) > 0 {
		allEvents = make([]channelSmartScheduleRuntimeRequestEvent, 0, len(snapshot.FailureTimes))
		for _, timestamp := range snapshot.FailureTimes {
			allEvents = append(allEvents, channelSmartScheduleRuntimeRequestEvent{
				Timestamp: timestamp,
				Failure:   true,
			})
		}
	}
	cutoff := max(now-int64(windowSeconds), observationSince)
	filtered := make([]channelSmartScheduleRuntimeRequestEvent, 0, len(allEvents))
	for _, event := range allEvents {
		if event.Timestamp >= cutoff && event.Timestamp <= now {
			filtered = append(filtered, event)
		}
	}
	if len(filtered) > maxRequests {
		sort.SliceStable(filtered, func(i, j int) bool {
			return filtered[i].Timestamp < filtered[j].Timestamp
		})
		filtered = filtered[len(filtered)-maxRequests:]
	}
	for _, event := range filtered {
		if event.Failure {
			failureCount++
		}
	}
	return failureCount, len(filtered), filtered
}

func channelSmartScheduleRuntimeWindowFailureThresholdReached(
	snapshot channelSmartScheduleRuntimeHealthSnapshot,
	now int64,
	windowSeconds int,
	maxRequests int,
	thresholdPercent float64,
) (bool, int, int) {
	failureCount, requestCount, _ := channelSmartScheduleRuntimeWindowFailureRate(
		snapshot, now, windowSeconds, maxRequests,
	)
	return channelSmartScheduleFailureRateReached(failureCount, requestCount, maxRequests, thresholdPercent), failureCount, requestCount
}

func channelSmartScheduleFailureRateReached(failures, requests, limit int, threshold float64) bool {
	// A time-complete window can still contain a single failed request.
	return requests > 0 && requests >= min(limit, minChannelSmartScheduleFailureRateRequests) &&
		threshold > 0 && float64(failures)*100 >= float64(requests)*threshold
}

func maxChannelSmartScheduleRuntimeRetentionSeconds() int {
	return maxChannelMonitorSmartScheduleBurstFailureWindowMinutes * 60
}

func getChannelSmartScheduleRuntimeHealth(
	channelId int,
	modelName string,
	now int64,
	_ int,
	_ string,
) channelSmartScheduleRuntimeHealthSnapshot {
	modelName = channelSmartScheduleRuntimeHealthModelName(modelName)
	if channelId <= 0 || modelName == "" {
		return channelSmartScheduleRuntimeHealthSnapshot{}
	}
	if now <= 0 {
		now = common.GetTimestamp()
	}
	window, available, err := service.GetChannelMonitorRedisRouteHealthWindow(context.Background(), channelId, modelName)
	if err != nil {
		common.SysError("读取渠道监控 Redis 运行时健康窗口失败: " + err.Error())
	}
	if err != nil || !available {
		return channelSmartScheduleRuntimeHealthSnapshot{
			CoverageStart: service.ChannelMonitorRedisRouteHealthCoverageStart(),
		}
	}
	return channelSmartScheduleRuntimeHealth(window, now, 0)
}

// The projection is ordered by timestamp then sequence. Only hard protection
// collapses retries; scoring and attempt statistics retain the original samples.
func channelSmartScheduleRuntimeHealth(
	window service.ChannelMonitorRedisRouteHealthWindow,
	now int64,
	throughSequence uint64,
) channelSmartScheduleRuntimeHealthSnapshot {
	windowStart := now - int64(maxChannelSmartScheduleRuntimeRetentionSeconds())
	runtimeEvents := make([]channelSmartScheduleRuntimeRequestEvent, 0, min(len(window.Samples), maxChannelSmartScheduleRuntimeRequestEvents))
	seen := make(map[string]struct{})
	for i := len(window.Samples) - 1; i >= 0 && len(runtimeEvents) < maxChannelSmartScheduleRuntimeRequestEvents; i-- {
		sample := &window.Samples[i]
		if sample.OccurredAt < windowStart {
			break
		}
		if sample.OccurredAt > now || (throughSequence > 0 && sample.EventSequence > throughSequence) ||
			sample.Source != model.ChannelMonitorEventSourceBusiness || !sample.SchedulingEligible ||
			!sample.RequestDispatched || sample.FinalRetrySummary {
			continue
		}
		if sample.StatusCode != nil && *sample.StatusCode >= http.StatusBadRequest && *sample.StatusCode < http.StatusInternalServerError {
			continue
		}
		failure := sample.Outcome == model.ChannelMonitorEventOutcomeFailure
		if failure && !sample.RuntimeProtectionEligible {
			continue
		}
		if !failure && sample.Outcome != model.ChannelMonitorEventOutcomeSuccess {
			continue
		}
		if key := sample.RequestFingerprint; key != "" {
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
		}
		runtimeEvents = append(runtimeEvents, channelSmartScheduleRuntimeRequestEvent{
			Timestamp: sample.OccurredAt, Failure: failure,
		})
	}
	slices.Reverse(runtimeEvents)
	var failureTimes []int64
	for _, event := range runtimeEvents {
		if event.Failure {
			failureTimes = append(failureTimes, event.Timestamp)
		}
	}
	coverageStart := window.Snapshot.CoverageStart
	return channelSmartScheduleRuntimeHealthSnapshot{
		ConsecutiveFailures: channelSmartScheduleRuntimeConsecutiveFailures(runtimeEvents),
		FailureTimes:        failureTimes,
		RequestEvents:       runtimeEvents,
		CoverageStart:       coverageStart,
		WindowComplete:      coverageStart <= windowStart,
	}
}

func isChannelSmartScheduleRuntimeFailure(err *types.NewAPIError) bool {
	if err == nil || types.IsSkipRetryError(err) || err.StatusCode == http.StatusTooManyRequests {
		return false
	}
	if types.IsChannelError(err) {
		return true
	}
	switch err.StatusCode {
	case 408, 425:
		return true
	default:
		return err.StatusCode >= 500 && err.StatusCode <= 599
	}
}

func isChannelSmartScheduleUpstreamRateLimit(result testResult) bool {
	return result.requestDispatched && result.newAPIError != nil &&
		!types.IsSkipRetryError(result.newAPIError) &&
		result.newAPIError.StatusCode == http.StatusTooManyRequests
}

func protectChannelSmartScheduleRuntimeFailure(
	channelId int,
	modelName string,
	err *types.NewAPIError,
) {
	logChannelSmartScheduleRuntimeEffectError(applyChannelSmartScheduleRuntimeFailureWithSource(
		channelId, modelName, err, false, false, true, nil, true, 0, 0,
	))
}

func protectChannelSmartScheduleScheduledProbeFailure(
	channelId int,
	modelName string,
	err *types.NewAPIError,
) {
	logChannelSmartScheduleRuntimeEffectError(applyChannelSmartScheduleRuntimeFailureWithSource(
		channelId, modelName, err, true, false, true, nil, true, 0, 0,
	))
}

func protectChannelSmartScheduleScheduledProbeFailureAfterRecoveryResult(
	channelId int,
	modelName string,
	err *types.NewAPIError,
) {
	logChannelSmartScheduleRuntimeEffectError(applyChannelSmartScheduleRuntimeFailureWithSource(
		channelId, modelName, err, true, true, true, nil, true, 0, 0,
	))
}

func protectChannelSmartScheduleManualProbeFailureAfterRecoveryResult(
	channelId int,
	modelName string,
	err *types.NewAPIError,
) {
	logChannelSmartScheduleRuntimeEffectError(applyChannelSmartScheduleRuntimeFailureWithSource(
		channelId, modelName, err, false, true, true, nil, true, 0, 0,
	))
}

func logChannelSmartScheduleRuntimeEffectError(err error) {
	if err != nil {
		common.SysError("智能调度运行时副作用失败: " + err.Error())
	}
}

// protectChannelSmartScheduleRuntimeFailureWithSource protects every
// configured group that exposes the same channel/model route because the
// upstream failure is shared across groups. A scheduled probe failure renews
// an active degraded route immediately instead of waiting for traffic failure
// thresholds that may be shorter than the configured probe interval.
func applyChannelSmartScheduleRuntimeFailureWithSource(
	channelId int,
	modelName string,
	err *types.NewAPIError,
	scheduledProbe bool,
	probeRecoveryHandled bool,
	includeCurrentFailure bool,
	healthOverride *channelSmartScheduleRuntimeHealthSnapshot,
	enqueueAdaptive bool,
	effectAt int64,
	redisEventSequence int64,
) error {
	if err == nil || types.IsSkipRetryError(err) || service.ShouldExcludeErrorFromSmartScheduling(err) {
		return nil
	}
	requestModelName := strings.TrimSpace(modelName)
	now := effectAt
	if now <= 0 {
		now = common.GetTimestamp()
	}
	if err.StatusCode == http.StatusTooManyRequests {
		if service.ChannelRateLimitBypassActive(context.Background(), channelId, requestModelName) {
			return nil
		}
		settings := getChannelMonitorRuntimeSettings()
		cooldownStarted := false
		if channelId > 0 && requestModelName != "" && settings.SmartScheduleEnabled &&
			settings.SmartScheduleRateLimitCooldownSeconds > 0 {
			participatingRoutes, routeErr := model.GetChannelSmartScheduleRuntimeParticipatingRoutes(
				channelId, requestModelName,
			)
			if routeErr != nil {
				return fmt.Errorf("智能调度 429 参与路由读取失败: %w", routeErr)
			}
			for _, configured := range settings.SmartScheduleGroupPolicies {
				routeModelName, participating := participatingRoutes[configured.Group]
				if !participating {
					continue
				}
				policy := configured.policy()
				if len(policy.Models) > 0 {
					matched := false
					for _, configuredModelName := range policy.Models {
						if configuredModelName == routeModelName {
							matched = true
							break
						}
					}
					if !matched {
						continue
					}
				}
				if redisEventSequence > 0 {
					cooldownStarted, routeErr = service.StartChannelRateLimitCooldownUntilIfControlRevision(
						context.Background(),
						channelId,
						requestModelName,
						now+int64(settings.SmartScheduleRateLimitCooldownSeconds),
						settings.SmartScheduleControlRevision,
						redisEventSequence,
					)
					if routeErr != nil {
						return routeErr
					}
				} else {
					cooldownStarted = service.StartChannelRateLimitCooldownIfControlRevision(
						channelId,
						requestModelName,
						settings.SmartScheduleRateLimitCooldownSeconds,
						settings.SmartScheduleControlRevision,
					)
				}
				break
			}
		}
		if cooldownStarted && enqueueAdaptive {
			enqueueChannelSmartScheduleAdaptiveRefresh(channelId, requestModelName)
		}
		return nil
	}
	if channelId <= 0 || !isChannelSmartScheduleRuntimeFailure(err) {
		return nil
	}
	settings := getChannelMonitorRuntimeSettings()
	if !settings.SmartScheduleEnabled || len(settings.SmartScheduleGroupPolicies) == 0 {
		return nil
	}
	if requestModelName == "" {
		return nil
	}
	runtimeRoutes, routeErr := model.GetChannelSmartScheduleRuntimeRoutes(channelId, requestModelName)
	if routeErr != nil {
		return fmt.Errorf("智能调度运行时路由读取失败: %w", routeErr)
	}
	if len(runtimeRoutes) == 0 {
		return nil
	}
	if enqueueAdaptive {
		defer enqueueChannelSmartScheduleAdaptiveRefresh(channelId, requestModelName)
	}
	type matchingPolicyRoute struct {
		configured channelSmartScheduleGroupPolicy
		route      model.ChannelSmartScheduleRuntimeRoute
	}
	matchingPolicies := make([]matchingPolicyRoute, 0, len(settings.SmartScheduleGroupPolicies))
	for _, configured := range settings.SmartScheduleGroupPolicies {
		route, participating := runtimeRoutes[configured.Group]
		if !participating {
			continue
		}
		policy := configured.policy()
		if !policy.StabilityEnabled {
			continue
		}
		if len(policy.Models) > 0 {
			matched := false
			for _, configuredModelName := range policy.Models {
				if configuredModelName == route.ModelName {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		matchingPolicies = append(matchingPolicies, matchingPolicyRoute{
			configured: configured,
			route:      route,
		})
	}
	if len(matchingPolicies) == 0 {
		return nil
	}
	health := channelSmartScheduleRuntimeHealthSnapshot{}
	if healthOverride != nil {
		health = *healthOverride
	} else {
		health = getChannelSmartScheduleRuntimeHealth(
			channelId,
			requestModelName,
			now,
			maxChannelSmartScheduleRuntimeRetentionSeconds(),
			settings.SmartScheduleControlRevision,
		)
	}
	if includeCurrentFailure {
		health.RequestEvents = append(health.RequestEvents, channelSmartScheduleRuntimeRequestEvent{
			Timestamp: now, Failure: true,
		})
		health.ConsecutiveFailures = channelSmartScheduleRuntimeConsecutiveFailures(health.RequestEvents)
	}
	routingChanged := false
	protectionApplied := false
	changedPools := make(map[channelSmartScheduleRoutePoolKey]struct{})
	for _, matched := range matchingPolicies {
		policy := matched.configured.policy()
		windowRequestLimit := policy.BurstFailureWindowRequests
		if policy.BurstFailureThresholdLegacy > 0 {
			windowRequestLimit = maxChannelSmartScheduleRuntimeRequestEvents
		}
		windowReached := false
		failureCount, requestCount, requestEvents := channelSmartScheduleRuntimeWindowFailureRateSince(
			health,
			now,
			policy.BurstFailureWindowSeconds,
			windowRequestLimit,
			matched.route.SampleSince,
		)
		consecutiveFailures := channelSmartScheduleRuntimeConsecutiveFailures(requestEvents)
		windowStart := max(
			now-int64(policy.BurstFailureWindowSeconds),
			matched.route.SampleSince,
		)
		windowComplete := health.CoverageStart <= windowStart ||
			requestCount >= windowRequestLimit
		if policy.BurstFailureThresholdLegacy > 0 {
			windowReached = failureCount >= policy.BurstFailureThresholdLegacy
		} else if windowComplete {
			windowReached = channelSmartScheduleFailureRateReached(
				failureCount, requestCount, windowRequestLimit, policy.BurstFailureThresholdPercent,
			)
		}
		consecutiveReached := consecutiveFailures >= policy.ConsecutiveFailureThreshold
		thresholdReached := policy.ImmediateEjectionEnabled && (consecutiveReached || windowReached)
		probing := matched.route.StabilityState == model.ChannelSmartScheduleStabilityProbing
		temporaryTraffic := matched.route.TemporaryTrafficKind != ""
		degradedProbe := scheduledProbe &&
			matched.route.StabilityState == model.ChannelSmartScheduleStabilityDegraded &&
			policy.StabilityEnabled && policy.DegradedProbeEnabled
		if probeRecoveryHandled &&
			(probing || matched.route.StabilityState == model.ChannelSmartScheduleStabilityDegraded) {
			continue
		}
		if !probing && !degradedProbe && !thresholdReached {
			continue
		}
		failureRatePercent := 0.0
		if requestCount > 0 {
			failureRatePercent = float64(failureCount) / float64(requestCount) * 100
		}
		cooldownMinutes := policy.CooldownMinutes
		if cooldownMinutes <= 0 {
			cooldownMinutes = 1
		}
		reason := "渠道短期稳定性保护已触发"
		if probing {
			reason = "稳定性试放请求失败，已重新进入降级保护"
		} else if degradedProbe {
			reason = "降级期间定时探测失败，已延长稳定性保护"
		} else {
			prefix, action := "渠道", "已进入稳定性保护"
			if temporaryTraffic {
				prefix, action = "临时流量渠道", "已停止临时流量并进入稳定性保护"
			}
			if policy.BurstFailureThresholdLegacy > 0 {
				reason = fmt.Sprintf("%s短期失败达到保护阈值（连续 %d 次，%d 秒内 %d 次），%s",
					prefix, consecutiveFailures, policy.BurstFailureWindowSeconds, failureCount, action)
			} else {
				trigger := "窗口失败率"
				if consecutiveReached && windowReached {
					trigger = "连续失败和窗口失败率"
				} else if consecutiveReached {
					trigger = "连续失败"
				}
				reason = fmt.Sprintf(
					"%s%s达到保护阈值（连续 %d 次，连续阈值 %d 次，最近 %d 分钟内最多 %d 个请求，实际 %d 个中失败 %d 个，失败率 %.1f%%，比例阈值 %.1f%%），%s",
					prefix, trigger, consecutiveFailures, policy.ConsecutiveFailureThreshold, policy.BurstFailureWindowMinutes,
					windowRequestLimit, requestCount, failureCount, failureRatePercent, policy.BurstFailureThresholdPercent, action,
				)
			}
		}
		if message := strings.TrimSpace(err.MaskSensitiveErrorWithStatusCode()); message != "" {
			reason += "：" + message
		}
		var result model.ChannelSmartScheduleRuntimeFailureResult
		var protectErr error
		if redisEventSequence > 0 {
			changedPools[channelSmartScheduleRoutePoolKey{
				group: matched.configured.Group, model: matched.route.ModelName,
			}] = struct{}{}
		}
		if probing || temporaryTraffic {
			if redisEventSequence > 0 {
				result, protectErr = model.ProtectChannelSmartScheduleRouteOnRuntimeFailureFromRedis(
					channelId, matched.configured.Group, matched.route.ModelName,
					now+int64(cooldownMinutes)*60, reason,
					settings.SmartScheduleControlRevision, redisEventSequence,
				)
			} else {
				result, protectErr = model.ProtectChannelSmartScheduleRouteOnRuntimeFailure(
					channelId, matched.configured.Group, matched.route.ModelName,
					now+int64(cooldownMinutes)*60, reason, settings.SmartScheduleControlRevision,
				)
			}
		} else if degradedProbe {
			result, protectErr = model.ProtectChannelSmartScheduleRouteOnRecoveryProbeFailure(
				channelId,
				matched.configured.Group,
				matched.route.ModelName,
				now+int64(cooldownMinutes)*60,
				reason,
				settings.SmartScheduleControlRevision,
			)
		} else {
			if redisEventSequence > 0 {
				result, protectErr = model.ProtectChannelSmartScheduleRouteOnShortTermFailureFromRedis(
					channelId, matched.configured.Group, matched.route.ModelName,
					now+int64(cooldownMinutes)*60, reason,
					settings.SmartScheduleControlRevision, redisEventSequence,
				)
			} else {
				result, protectErr = model.ProtectChannelSmartScheduleRouteOnShortTermFailure(
					channelId, matched.configured.Group, matched.route.ModelName,
					now+int64(cooldownMinutes)*60, reason, settings.SmartScheduleControlRevision,
				)
			}
		}
		if protectErr != nil {
			return fmt.Errorf("智能调度运行时错误保护失败: %w", protectErr)
		}
		protectionApplied = protectionApplied || result.Handled
		routingChanged = routingChanged || result.RoutingChanged
		if result.RoutingChanged {
			changedPools[channelSmartScheduleRoutePoolKey{
				group: matched.configured.Group, model: matched.route.ModelName,
			}] = struct{}{}
		}
	}
	// A zero cooldown setting disables all route-level rate-limit cooldowns,
	// including the short bridge cooldown used after stability protection.
	// The stability protection state itself is still persisted above.
	if protectionApplied && settings.SmartScheduleRateLimitCooldownSeconds > 0 {
		bridgeSeconds := common.SyncFrequency + 5
		if common.SyncFrequency <= 0 {
			bridgeSeconds = 65
		}
		if _, err := service.StartChannelStabilityBridgeCooldownUntilIfControlRevision(
			context.Background(), channelId, requestModelName, now+int64(bridgeSeconds),
			settings.SmartScheduleControlRevision, redisEventSequence,
		); err != nil {
			if redisEventSequence > 0 {
				return err
			}
			common.SysError("启动稳定性同步保护冷却失败: " + err.Error())
		}
	}
	if routingChanged || (redisEventSequence > 0 && len(changedPools) > 0) {
		for pool := range changedPools {
			if err := model.RefreshChannelSmartScheduleRoutePoolCache(pool.group, pool.model); err != nil {
				model.InitChannelCache()
				return fmt.Errorf("刷新运行时保护路由池缓存失败: %w", err)
			}
		}
	}
	return nil
}

func enqueueChannelSmartScheduleAdaptiveRefresh(channelId int, modelName string) {
	modelName = channelSmartScheduleRuntimeHealthModelName(modelName)
	if channelId <= 0 || modelName == "" {
		return
	}
	enqueueChannelSmartScheduleAdaptiveRefreshEvent(channelSmartScheduleAdaptiveRefreshEvent{
		database: model.DB, channelId: channelId, modelName: modelName,
	})
}

func enqueueChannelSmartScheduleAdaptivePoolRefresh(group string, modelName string) {
	group = strings.TrimSpace(group)
	modelName = channelSmartScheduleRuntimeHealthModelName(modelName)
	if group == "" || modelName == "" {
		return
	}
	enqueueChannelSmartScheduleAdaptiveRefreshEvent(channelSmartScheduleAdaptiveRefreshEvent{
		database: model.DB, group: group, modelName: modelName,
	})
}

func enqueueChannelSmartScheduleAdaptiveRefreshEvent(event channelSmartScheduleAdaptiveRefreshEvent) {
	channelSmartScheduleAdaptiveRefreshQueue.Lock()
	channelSmartScheduleAdaptiveRefreshQueue.pending[event] = struct{}{}
	if channelSmartScheduleAdaptiveRefreshQueue.running {
		channelSmartScheduleAdaptiveRefreshQueue.Unlock()
		return
	}
	channelSmartScheduleAdaptiveRefreshQueue.running = true
	channelSmartScheduleAdaptiveRefreshQueue.Unlock()
	go runChannelSmartScheduleAdaptiveRefreshWorker()
}

func runChannelSmartScheduleAdaptiveRefreshWorker() {
	defer func() {
		recovered := recover()
		if recovered == nil {
			return
		}
		common.SysError(fmt.Sprintf("自适应备援刷新异常: %v", recovered))
		channelSmartScheduleAdaptiveRefreshQueue.Lock()
		channelSmartScheduleAdaptiveRefreshQueue.running = false
		restart := len(channelSmartScheduleAdaptiveRefreshQueue.pending) > 0
		if restart {
			channelSmartScheduleAdaptiveRefreshQueue.running = true
		}
		channelSmartScheduleAdaptiveRefreshQueue.Unlock()
		if restart {
			go runChannelSmartScheduleAdaptiveRefreshWorker()
		}
	}()
	for {
		timer := time.NewTimer(channelSmartScheduleAdaptiveRefreshDelay)
		<-timer.C
		channelSmartScheduleAdaptiveRefreshQueue.Lock()
		events := make([]channelSmartScheduleAdaptiveRefreshEvent, 0, len(channelSmartScheduleAdaptiveRefreshQueue.pending))
		for event := range channelSmartScheduleAdaptiveRefreshQueue.pending {
			events = append(events, event)
		}
		channelSmartScheduleAdaptiveRefreshQueue.pending = make(map[channelSmartScheduleAdaptiveRefreshEvent]struct{})
		channelSmartScheduleAdaptiveRefreshQueue.Unlock()
		processChannelSmartScheduleAdaptiveRefreshEventsWithThrottle(events, true)

		channelSmartScheduleAdaptiveRefreshQueue.Lock()
		pending := len(channelSmartScheduleAdaptiveRefreshQueue.pending) > 0
		if !pending {
			channelSmartScheduleAdaptiveRefreshQueue.running = false
			channelSmartScheduleAdaptiveRefreshQueue.Unlock()
			return
		}
		channelSmartScheduleAdaptiveRefreshQueue.Unlock()
	}
}

func processChannelSmartScheduleAdaptiveRefreshEvents(events []channelSmartScheduleAdaptiveRefreshEvent) {
	processChannelSmartScheduleAdaptiveRefreshEventsWithThrottle(events, false)
}

func processChannelSmartScheduleAdaptiveRefreshEventsWithThrottle(
	events []channelSmartScheduleAdaptiveRefreshEvent,
	throttled bool,
) {
	settings := getChannelMonitorRuntimeSettings()
	if !settings.SmartScheduleEnabled || len(events) == 0 {
		return
	}
	fullScheduleRunning, err := model.IsSystemTaskRunning(channelMonitorSmartScheduleTaskType)
	if err != nil {
		common.SysError("自适应备援检查完整调度任务失败: " + err.Error())
	} else if fullScheduleRunning {
		for _, event := range events {
			if event.database == model.DB {
				enqueueChannelSmartScheduleAdaptiveRefreshEvent(event)
			}
		}
		return
	}
	policyByGroup := make(map[string]channelSmartSchedulePolicy, len(settings.SmartScheduleGroupPolicies))
	for _, configured := range settings.SmartScheduleGroupPolicies {
		policyByGroup[configured.Group] = configured.policy()
	}
	sort.Slice(events, func(i int, j int) bool {
		if events[i].group != events[j].group {
			return events[i].group < events[j].group
		}
		if events[i].modelName != events[j].modelName {
			return events[i].modelName < events[j].modelName
		}
		return events[i].channelId < events[j].channelId
	})
	eventsByPool := make(map[channelSmartScheduleRoutePoolKey]map[channelSmartScheduleAdaptiveRefreshEvent]struct{})
	for _, event := range events {
		if event.database != model.DB {
			continue
		}
		if event.group != "" {
			policy, configured := policyByGroup[event.group]
			softRoutingEnabled := policy.ApplyMode == channelMonitorSmartScheduleApplyPriorityWeight &&
				(policy.AdaptiveSamplingEnabled || policy.SampleMode == channelMonitorSmartScheduleSampleTraffic)
			if !configured || (!softRoutingEnabled && !policy.StabilityEnabled) ||
				(len(policy.Models) > 0 && !slices.Contains(policy.Models, event.modelName)) {
				continue
			}
			poolKey := channelSmartScheduleRoutePoolKey{group: event.group, model: event.modelName}
			if eventsByPool[poolKey] == nil {
				eventsByPool[poolKey] = make(map[channelSmartScheduleAdaptiveRefreshEvent]struct{})
			}
			eventsByPool[poolKey][event] = struct{}{}
			continue
		}
		runtimeRoutes, err := model.GetChannelSmartScheduleRuntimeParticipatingRoutes(
			event.channelId, event.modelName,
		)
		if err != nil {
			common.SysError("自适应备援参与路由读取失败: " + err.Error())
			continue
		}
		for group, routeModelName := range runtimeRoutes {
			policy, configured := policyByGroup[group]
			softRoutingEnabled := policy.ApplyMode == channelMonitorSmartScheduleApplyPriorityWeight &&
				(policy.AdaptiveSamplingEnabled || policy.SampleMode == channelMonitorSmartScheduleSampleTraffic)
			if !configured || (!softRoutingEnabled && !policy.StabilityEnabled) ||
				(len(policy.Models) > 0 && !slices.Contains(policy.Models, routeModelName)) {
				continue
			}
			poolKey := channelSmartScheduleRoutePoolKey{group: group, model: routeModelName}
			if eventsByPool[poolKey] == nil {
				eventsByPool[poolKey] = make(map[channelSmartScheduleAdaptiveRefreshEvent]struct{})
			}
			eventsByPool[poolKey][event] = struct{}{}
		}
	}
	poolOrder := make([]channelSmartScheduleRoutePoolKey, 0, len(eventsByPool))
	for poolKey := range eventsByPool {
		poolOrder = append(poolOrder, poolKey)
	}
	sort.Slice(poolOrder, func(i int, j int) bool {
		if poolOrder[i].group != poolOrder[j].group {
			return poolOrder[i].group < poolOrder[j].group
		}
		return poolOrder[i].model < poolOrder[j].model
	})
	for _, poolKey := range poolOrder {
		if throttled && !reserveChannelSmartScheduleAdaptiveRefresh(model.DB, poolKey) {
			continue
		}
		policy := policyByGroup[poolKey.group]
		conflict, err := refreshChannelSmartScheduleAdaptivePool(
			context.Background(), poolKey, policy, settings.SmartScheduleControlRevision, model.DB,
		)
		if err != nil {
			common.SysError("智能调度池级软刷新失败: " + err.Error())
			continue
		}
		if !conflict {
			continue
		}
		for event := range eventsByPool[poolKey] {
			enqueueChannelSmartScheduleAdaptiveRefreshEvent(event)
		}
	}
}

func channelSmartScheduleAdaptiveRouteAvailable(
	route model.ChannelSmartScheduleRoute,
	now int64,
	cooldownUntil int64,
) bool {
	return route.State.Participates() && route.ChannelStatus == common.ChannelStatusEnabled &&
		route.Enabled && !route.TrafficPaused(now) && route.State.StabilityState == "" &&
		route.State.RuntimeProtectionUntil <= now &&
		cooldownUntil <= 0
}

func refreshChannelSmartScheduleAdaptivePool(
	ctx context.Context,
	poolKey channelSmartScheduleRoutePoolKey,
	policy channelSmartSchedulePolicy,
	expectedControlRevision string,
	expectedDatabase any,
) (bool, error) {
	return refreshChannelSmartScheduleAdaptivePoolWithWindowReader(
		ctx,
		poolKey,
		policy,
		expectedControlRevision,
		expectedDatabase,
		nil,
		channelSmartScheduleLocalCooldown,
		0,
		0,
	)
}

func mergeChannelSmartScheduleAdaptiveMetric(
	target *model.ChannelSmartScheduleAdaptiveHealthMetric,
	source model.ChannelSmartScheduleAdaptiveHealthMetric,
) {
	target.ContextAdjusted = target.ContextAdjusted || source.ContextAdjusted
	target.RequestCount += source.RequestCount
	target.FailureCount += source.FailureCount
	target.SlowRequestCount += source.SlowRequestCount
	target.HealthyRequestCount += source.HealthyRequestCount
	target.FirstTokenCount += source.FirstTokenCount
	target.FirstTokenTotalMs += source.FirstTokenTotalMs
	target.TPSSampleCount += source.TPSSampleCount
	target.TPSTotal += source.TPSTotal
	target.TPSOutputTokens += source.TPSOutputTokens
	target.TPSGenerationDurationMs += source.TPSGenerationDurationMs
	target.LatencyPressure += source.LatencyPressure
	target.LastUsedTime = max(target.LastUsedTime, source.LastUsedTime)
	target.StabilitySuccessCount += source.StabilitySuccessCount
	target.StabilityFailureCount += source.StabilityFailureCount
	target.StabilityFinalFailureCount += source.StabilityFinalFailureCount
	target.StabilityRetryFailureCount += source.StabilityRetryFailureCount
	target.RetryFailureDurationTotalMs += source.RetryFailureDurationTotalMs

	failureBuckets := make(map[[2]int64]int64, len(target.RetryFailureDurationBuckets)+len(source.RetryFailureDurationBuckets))
	for _, bucket := range target.RetryFailureDurationBuckets {
		failureBuckets[[2]int64{bucket.LowerBoundMs, bucket.UpperBoundMs}] += bucket.Count
	}
	for _, bucket := range source.RetryFailureDurationBuckets {
		failureBuckets[[2]int64{bucket.LowerBoundMs, bucket.UpperBoundMs}] += bucket.Count
	}
	target.RetryFailureDurationBuckets = target.RetryFailureDurationBuckets[:0]
	for bounds, count := range failureBuckets {
		target.RetryFailureDurationBuckets = append(target.RetryFailureDurationBuckets, model.ChannelMonitorFailureDurationBucket{
			LowerBoundMs: bounds[0], UpperBoundMs: bounds[1], Count: count,
		})
	}
	sort.Slice(target.RetryFailureDurationBuckets, func(i, j int) bool {
		return target.RetryFailureDurationBuckets[i].LowerBoundMs < target.RetryFailureDurationBuckets[j].LowerBoundMs
	})

	durationBuckets := make(map[[2]int64]model.ChannelMonitorDurationBucket, len(target.FirstTokenDurationBuckets)+len(source.FirstTokenDurationBuckets))
	for _, bucket := range append(target.FirstTokenDurationBuckets, source.FirstTokenDurationBuckets...) {
		key := [2]int64{bucket.LowerBoundMs, bucket.UpperBoundMs}
		merged := durationBuckets[key]
		merged.LowerBoundMs = bucket.LowerBoundMs
		merged.UpperBoundMs = bucket.UpperBoundMs
		merged.Count += bucket.Count
		merged.TotalMs += bucket.TotalMs
		durationBuckets[key] = merged
	}
	target.FirstTokenDurationBuckets = target.FirstTokenDurationBuckets[:0]
	for _, bucket := range durationBuckets {
		target.FirstTokenDurationBuckets = append(target.FirstTokenDurationBuckets, bucket)
	}
	sort.Slice(target.FirstTokenDurationBuckets, func(i, j int) bool {
		return target.FirstTokenDurationBuckets[i].LowerBoundMs < target.FirstTokenDurationBuckets[j].LowerBoundMs
	})
}

type channelSmartScheduleRefreshMetrics struct {
	adaptive    model.ChannelSmartScheduleAdaptiveHealthMetric
	performance model.ChannelSmartScheduleAdaptiveHealthMetric
	stability   model.ChannelSmartScheduleAdaptiveHealthMetric
}

type channelSmartScheduleMetricWindows struct {
	adaptiveStart    int64
	performanceStart int64
	stabilityStart   int64
}

func (windows channelSmartScheduleMetricWindows) metrics(
	events []model.ChannelMonitorEvent,
	policy *channelSmartSchedulePolicy,
) channelSmartScheduleRefreshMetrics {
	warning, critical := policy.AdaptiveSamplingFirstTokenWarningSeconds, policy.AdaptiveSamplingFirstTokenCriticalSeconds
	return channelSmartScheduleRefreshMetrics{
		adaptive: channelSmartScheduleRealtimeAdaptiveMetricFromEvents(
			channelSmartScheduleEventsForWindow(events, windows.adaptiveStart, policy.AdaptiveSamplingWindowRequests),
			warning, critical, policy.FirstTokenContext,
		),
		performance: channelSmartScheduleRealtimeAdaptiveMetricFromEvents(
			channelSmartScheduleEventsForWindow(events, windows.performanceStart, 0),
			warning, critical, policy.FirstTokenContext,
		),
		stability: channelSmartScheduleRealtimeAdaptiveMetricFromEvents(
			channelSmartScheduleEventsForWindow(events, windows.stabilityStart, 0),
			warning, critical, policy.FirstTokenContext,
		),
	}
}

func readChannelSmartScheduleRefreshMetrics(
	ctx context.Context,
	route model.ChannelSmartScheduleRoute,
	windows channelSmartScheduleMetricWindows,
	policy *channelSmartSchedulePolicy,
	readWindow channelSmartScheduleWindowReader,
	redisEventSequence int64,
) (channelSmartScheduleRefreshMetrics, error) {
	start := min(windows.adaptiveStart, windows.performanceStart, windows.stabilityStart)
	// Queued refreshes apply the request limit after merging all members.
	if readWindow == nil {
		events, _, err := channelSmartScheduleSchedulingRouteRealtimeEvents(
			ctx, route, start, route.SharedSamples.ObservationSince, 0,
		)
		if err != nil {
			return channelSmartScheduleRefreshMetrics{}, err
		}
		return windows.metrics(events, policy), nil
	}
	// Redis event refreshes limit each member separately. Consume one snapshot
	// per member and discard its samples before moving on to the next.
	memberIDs := route.LogicalMemberIds
	if len(memberIDs) == 0 {
		memberIDs = []int{route.ChannelId}
	}
	var combined channelSmartScheduleRefreshMetrics
	for _, channelID := range memberIDs {
		window, available, err := readWindow(ctx, channelID, route.Model)
		if err != nil {
			return channelSmartScheduleRefreshMetrics{}, err
		}
		if !available {
			continue
		}
		events := channelSmartScheduleRedisWindowEvents(
			window, channelID, route.Model, start, route.SharedSamples.ObservationSince, 0, redisEventSequence,
		)
		metrics := windows.metrics(events, policy)
		mergeChannelSmartScheduleAdaptiveMetric(&combined.adaptive, metrics.adaptive)
		mergeChannelSmartScheduleAdaptiveMetric(&combined.performance, metrics.performance)
		mergeChannelSmartScheduleAdaptiveMetric(&combined.stability, metrics.stability)
	}
	return combined, nil
}

func readChannelSmartScheduleAdaptiveRouteCooldown(
	ctx context.Context,
	route model.ChannelSmartScheduleRoute,
	readCooldown channelSmartScheduleCooldownReader,
) (int64, error) {
	memberIDs := route.LogicalMemberIds
	if len(memberIDs) == 0 {
		memberIDs = []int{route.ChannelId}
	}
	combined := int64(0)
	for index, channelID := range memberIDs {
		cooldownUntil, err := readCooldown(ctx, channelID, route.Model)
		if err != nil {
			return 0, err
		}
		if cooldownUntil <= 0 {
			return 0, nil
		}
		if index == 0 || cooldownUntil < combined {
			combined = cooldownUntil
		}
	}
	return combined, nil
}

func channelSmartScheduleLocalCooldown(
	_ context.Context,
	channelId int,
	modelName string,
) (int64, error) {
	return service.ChannelRateLimitCooldownUntilMatching(channelId, modelName), nil
}

func channelSmartScheduleLocalAdaptiveMetric(
	ctx context.Context,
	channelId int,
	modelName string,
	windowStart int64,
	observationSince int64,
	maxRequests int,
	warningSeconds float64,
	criticalSeconds float64,
) (model.ChannelSmartScheduleAdaptiveHealthMetric, error) {
	metric, _, err := channelSmartScheduleRealtimeAdaptiveMetric(
		ctx,
		channelId,
		modelName,
		windowStart,
		observationSince,
		maxRequests,
		warningSeconds,
		criticalSeconds,
	)
	return metric, err
}

func refreshChannelSmartScheduleAdaptivePoolWithWindowReader(
	ctx context.Context,
	poolKey channelSmartScheduleRoutePoolKey,
	policy channelSmartSchedulePolicy,
	expectedControlRevision string,
	expectedDatabase any,
	readWindow channelSmartScheduleWindowReader,
	readCooldown channelSmartScheduleCooldownReader,
	effectAt int64,
	redisEventSequence int64,
) (bool, error) {
	softRoutingEnabled := policy.ApplyMode == channelMonitorSmartScheduleApplyPriorityWeight &&
		(policy.AdaptiveSamplingEnabled || policy.SampleMode == channelMonitorSmartScheduleSampleTraffic)
	if expectedDatabase != model.DB || readCooldown == nil ||
		(!softRoutingEnabled && !policy.StabilityEnabled) {
		return false, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	unlock, err := lockChannelSmartScheduleAdaptivePool(ctx, expectedDatabase, poolKey)
	if err != nil {
		return false, err
	}
	defer unlock()
	if expectedDatabase != model.DB {
		return false, nil
	}
	routes, err := model.GetChannelSmartScheduleRoutePoolForRefresh(ctx, poolKey.group, poolKey.model)
	if err != nil || len(routes) == 0 {
		return false, err
	}
	physicalRouteByChannel := make(map[int]model.ChannelSmartScheduleRoute, len(routes))
	for _, route := range routes {
		physicalRouteByChannel[route.ChannelId] = route
	}
	routes, err = model.CoalesceChannelSmartScheduleSchedulingRoutes(routes, expectedControlRevision)
	if err != nil {
		return false, err
	}
	channelIDs := make([]int, 0, len(routes))
	for _, route := range routes {
		if route.LogicalChannelId <= 0 && route.State.Id == 0 {
			return false, nil
		}
		channelIDs = append(channelIDs, route.ChannelId)
	}
	economicSnapshot, err := model.GetChannelSmartScheduleEconomicSnapshotForRefresh(ctx, channelIDs...)
	if err != nil {
		return false, err
	}
	monitorByChannel := make(map[int]model.ChannelRatioMonitor, len(economicSnapshot.Monitors))
	for _, monitor := range economicSnapshot.Monitors {
		monitorByChannel[monitor.ChannelId] = monitor
	}
	groupRatio, groupRatioAvailable := economicSnapshot.GroupRatios[poolKey.group]
	for index := range routes {
		monitor, monitorAvailable := monitorByChannel[routes[index].ChannelId]
		economics := channelSmartScheduleClassifyEconomics(
			monitor,
			monitorAvailable,
			groupRatio,
			groupRatioAvailable,
		)
		routes[index].CostRatio = economics.CostRatio
		routes[index].GroupRatio = economics.GroupRatio
		routes[index].GrossMargin = economics.GrossMargin
		routes[index].EconomicRole = economics.EconomicRole
	}
	now := effectAt
	if now <= 0 {
		now = common.GetTimestamp()
	}
	settings := getChannelMonitorRuntimeSettings()
	adaptiveWindowStart := now - int64(policy.AdaptiveSamplingWindowSeconds)
	performanceWindowStart := now - int64(settings.SmartSchedulePerformanceWindowMinutes*60)
	stabilityWindowStart := now - int64(policy.StabilityWindowMinutes*60)
	healthByChannel := make(map[int]channelSmartScheduleHealthUpdate, len(routes))
	metricByChannel := make(map[int]model.ChannelSmartScheduleAdaptiveHealthMetric, len(routes))
	cooldownUntilByChannel := make(map[int]int64, len(routes))
	rollingStabilityByChannel := make(map[int]*channelSmartSchedulePerformance, len(routes))
	stabilityAvailableByChannel := make(map[int]bool, len(routes))
	stateByChannel := make(map[int]model.ChannelSmartScheduleRouteState, len(routes))
	for _, route := range routes {
		stateByChannel[route.ChannelId] = route.State
		cooldownUntil, err := readChannelSmartScheduleAdaptiveRouteCooldown(ctx, route, readCooldown)
		if err != nil {
			return false, err
		}
		cooldownUntilByChannel[route.ChannelId] = cooldownUntil
		if !route.State.Participates() {
			continue
		}
		routeStabilityWindowStart := stabilityWindowStart
		if route.State.StabilityState == model.ChannelSmartScheduleStabilityProbing &&
			route.State.StabilitySince > routeStabilityWindowStart {
			routeStabilityWindowStart = route.State.StabilitySince
		}
		windows := channelSmartScheduleMetricWindows{
			adaptiveStart:    adaptiveWindowStart,
			performanceStart: performanceWindowStart,
			stabilityStart:   routeStabilityWindowStart,
		}
		metrics, err := readChannelSmartScheduleRefreshMetrics(ctx, route, windows, &policy, readWindow, redisEventSequence)
		if err != nil {
			return false, err
		}
		performanceMetric, stabilityMetric := metrics.performance, metrics.stability
		stabilityAvailableByChannel[route.ChannelId] = stabilityMetric.RequestCount > 0
		performanceMetric.RequestCount = stabilityMetric.RequestCount
		performanceMetric.LastUsedTime = max(performanceMetric.LastUsedTime, stabilityMetric.LastUsedTime)
		metricByChannel[route.ChannelId] = performanceMetric
		healthByChannel[route.ChannelId] = channelSmartScheduleEvaluateHealth(route.State, metrics.adaptive, policy)
		rolling := &channelSmartSchedulePerformance{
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
				stabilityMetric.FirstTokenDurationBuckets...,
			),
		}
		for _, bucket := range rolling.FirstTokenDurationBuckets {
			rolling.FirstTokenDurationSampleCount += bucket.Count
		}
		rolling.Stability, rolling.StabilitySampleCount = channelSmartScheduleStabilityScore(
			rolling.StabilitySuccessCount,
			rolling.StabilityFailureCount,
			rolling.StabilityFinalFailureCount,
			rolling.StabilityFailureDurationBuckets,
			policy,
		)
		channelSmartScheduleApplyJitterMeasurement(rolling, policy)
		rollingStabilityByChannel[route.ChannelId] = rolling
	}

	// Ordered pools still need health updates and recovery. Their business
	// traffic never pays for exploration or adaptive sampling.
	fixedOrder := policy.fixedOrder(poolKey.model) != nil
	primaryIndex := -1
	manualPrimaryActive := false
	for index, route := range routes {
		if !fixedOrder && route.State.ManualPrimaryUntil > now && channelSmartScheduleAdaptiveRouteAvailable(
			route, now, cooldownUntilByChannel[route.ChannelId],
		) {
			primaryIndex = index
			manualPrimaryActive = true
			break
		}
	}
	if !fixedOrder && primaryIndex < 0 {
		for index, route := range routes {
			if !channelSmartScheduleAdaptiveRouteAvailable(
				route, now, cooldownUntilByChannel[route.ChannelId],
			) || route.State.BaseRank <= 0 {
				continue
			}
			if primaryIndex < 0 || route.Priority > routes[primaryIndex].Priority ||
				(route.Priority == routes[primaryIndex].Priority && route.Weight > routes[primaryIndex].Weight) ||
				(route.Priority == routes[primaryIndex].Priority && route.Weight == routes[primaryIndex].Weight &&
					(route.State.BaseRank < routes[primaryIndex].State.BaseRank ||
						(route.State.BaseRank == routes[primaryIndex].State.BaseRank &&
							route.ChannelId < routes[primaryIndex].ChannelId))) {
				primaryIndex = index
			}
		}
	}
	selectedChannelId := 0
	selectedKind := ""
	selectedPercent := 0.0
	debtByChannel := make(map[int]int, len(routes))
	backupCandidates := make([]channelSmartScheduleCandidate, 0, len(routes)-1)
	scoringCandidates := make([]channelSmartScheduleCandidate, 0, len(routes))
	candidateByChannel := make(map[int]channelSmartScheduleCandidate, len(routes))
	if primaryIndex >= 0 {
		primaryRoute := routes[primaryIndex]
		primaryHealth := healthByChannel[primaryRoute.ChannelId]
		for _, route := range routes {
			if !channelSmartScheduleAdaptiveRouteAvailable(
				route, now, cooldownUntilByChannel[route.ChannelId],
			) ||
				route.State.BaseRank <= 0 {
				continue
			}
			if route.EconomicRole == channelSmartScheduleEconomicRoleBreakEvenFallback {
				continue
			}
			metric := metricByChannel[route.ChannelId]
			health := healthByChannel[route.ChannelId]
			rolling := rollingStabilityByChannel[route.ChannelId]
			candidate := channelSmartScheduleCandidate{
				ChannelId: route.ChannelId, PreviousBaseRank: route.State.BaseRank,
				Ratio: route.CostRatio, CostRatio: route.CostRatio,
				GroupRatio: route.GroupRatio, GrossMargin: route.GrossMargin,
				EconomicRole:    route.EconomicRole,
				CurrentPriority: route.State.BasePriority, CurrentWeight: route.State.BaseWeight,
				FirstTokenSampleCount: int(metric.FirstTokenCount),
				TPSSampleCount:        int(metric.TPSSampleCount),
				StabilityAvailable:    stabilityAvailableByChannel[route.ChannelId],
				HealthState:           health.State, HealthPressure: health.Pressure,
				HealthErrorPressure:   health.ErrorPressure,
				HealthLatencyPressure: health.LatencyPressure,
				HealthEvidence:        health.Evidence, HealthSampleCount: health.SampleCount,
				HealthLastSampleAt:                    metric.LastUsedTime,
				MinComparableChannels:                 policy.AdaptiveSamplingMinComparableChannels,
				HealthErrorRequestPercent:             health.ErrorRequestPercent,
				HealthRiskRequestPercent:              health.RiskRequestPercent,
				HealthFirstTokenWarningRequestPercent: health.FirstTokenWarningRequestPercent,
				HealthHealthyRequestPercent:           health.HealthyRequestPercent,
				HealthWindowMinutes:                   policy.AdaptiveSamplingWindowMinutes,
				HealthWindowRequests:                  policy.AdaptiveSamplingWindowRequests,
			}
			candidate.FirstTokenContextAdjusted = metric.ContextAdjusted
			if metric.FirstTokenCount > 0 {
				value := metric.FirstTokenTotalMs / float64(metric.FirstTokenCount)
				candidate.FirstTokenMs = &value
				if policy.JitterEnabled {
					_, _, _, winsorized := model.SummarizeChannelMonitorDurationBuckets(
						metric.FirstTokenDurationBuckets,
					)
					if winsorized != nil {
						candidate.FirstTokenMs = winsorized
					}
				}
			}
			_, candidate.TPS = channelSmartScheduleRealtimeAverage(metric)
			if rolling != nil {
				candidate.Stability = rolling.Stability
				candidate.StabilitySampleCount = rolling.StabilitySampleCount
			}
			candidate.SampleDebt = channelSmartScheduleCandidateSampleDebt(
				candidate, policy.Strategy, policy.StabilityEnabled, policy.Scoring, policy.MinSamples,
			)
			debtByChannel[route.ChannelId] = candidate.SampleDebt
			candidateByChannel[route.ChannelId] = candidate
			scoringCandidates = append(scoringCandidates, candidate)
			ratioPriorityCandidate := policy.SampleMode == channelMonitorSmartScheduleSampleTraffic &&
				(policy.Strategy == channelMonitorSmartScheduleStrategyRatio ||
					policy.SamplingOrder == channelMonitorSmartScheduleSamplingOrderRatio) &&
				primaryRoute.CostRatio != nil && candidate.CostRatio != nil &&
				*candidate.CostRatio+channelMonitorRatioEpsilon < *primaryRoute.CostRatio
			if route.ChannelId != primaryRoute.ChannelId &&
				(candidate.SampleDebt > 0 || ratioPriorityCandidate) {
				backupCandidates = append(backupCandidates, candidate)
			}
		}
		if len(backupCandidates) > 0 {
			sort.SliceStable(backupCandidates, func(i int, j int) bool {
				left := backupCandidates[i]
				right := backupCandidates[j]
				if policy.SamplingOrder == channelMonitorSmartScheduleSamplingOrderRatio {
					if (left.CostRatio == nil) != (right.CostRatio == nil) {
						return left.CostRatio != nil
					}
					if left.CostRatio != nil && right.CostRatio != nil &&
						math.Abs(*left.CostRatio-*right.CostRatio) > channelMonitorRatioEpsilon {
						return *left.CostRatio < *right.CostRatio
					}
				} else {
					if left.CurrentPriority != right.CurrentPriority {
						return left.CurrentPriority > right.CurrentPriority
					}
					if left.CurrentWeight != right.CurrentWeight {
						return left.CurrentWeight > right.CurrentWeight
					}
				}
				leftState := stateByChannel[left.ChannelId]
				rightState := stateByChannel[right.ChannelId]
				leftActive := leftState.TemporaryTrafficKind == model.ChannelSmartScheduleTemporaryTrafficExploration ||
					leftState.TemporaryTrafficKind == model.ChannelSmartScheduleTemporaryTrafficAdaptive
				rightActive := rightState.TemporaryTrafficKind == model.ChannelSmartScheduleTemporaryTrafficExploration ||
					rightState.TemporaryTrafficKind == model.ChannelSmartScheduleTemporaryTrafficAdaptive
				if leftActive != rightActive {
					return leftActive
				}
				if left.HealthLastSampleAt != right.HealthLastSampleAt {
					return left.HealthLastSampleAt < right.HealthLastSampleAt
				}
				if leftState.LastSamplingAt != rightState.LastSamplingAt {
					return leftState.LastSamplingAt < rightState.LastSamplingAt
				}
				return left.ChannelId < right.ChannelId
			})
			selected := backupCandidates[0]
			primaryHasPressure := primaryHealth.State != "" &&
				primaryHealth.State != channelSmartScheduleHealthUnknown &&
				primaryHealth.State != channelSmartScheduleHealthHealthy
			if primaryHasPressure && policy.AdaptiveSamplingEnabled {
				primaryCandidate := channelSmartScheduleCandidate{
					ChannelId:   primaryRoute.ChannelId,
					HealthState: primaryHealth.State, HealthPressure: primaryHealth.Pressure,
				}
				budgetCandidates := append([]channelSmartScheduleCandidate{primaryCandidate}, backupCandidates...)
				selectedPercent = channelSmartScheduleAdaptiveSamplingBudget(
					primaryCandidate, budgetCandidates, policy,
				)
				if selected.HealthEvidence && selected.HealthState != channelSmartScheduleHealthHealthy {
					basePercent := max(policy.AdaptiveSamplingBasePercent, 0)
					if policy.SampleMode == channelMonitorSmartScheduleSampleTraffic {
						basePercent = min(basePercent, max(policy.ExplorationTrafficPercent, 0))
					}
					selectedPercent = min(selectedPercent, basePercent)
				}
				if selectedPercent > channelMonitorRatioEpsilon {
					selectedChannelId = selected.ChannelId
					selectedKind = model.ChannelSmartScheduleTemporaryTrafficAdaptive
				}
			}
			if selectedChannelId == 0 && policy.SampleMode == channelMonitorSmartScheduleSampleTraffic {
				selectedChannelId = selected.ChannelId
				selectedKind = model.ChannelSmartScheduleTemporaryTrafficExploration
				selectedPercent = policy.ExplorationTrafficPercent
			}
		}

		normalPrimaryChannelId := primaryRoute.ChannelId
		if !manualPrimaryActive {
			normalization := channelSmartScheduleBuildNormalization(scoringCandidates, policy.MinSamples)
			scoredItems := make([]channelSmartSchedulePlanItem, 0, len(scoringCandidates))
			currentPrimaryScored := false
			for _, candidate := range scoringCandidates {
				if candidate.SampleDebt > 0 || channelSmartScheduleCandidateSkipReasonWithScoring(
					candidate,
					policy.Strategy,
					policy.StabilityEnabled,
					policy.MinSamples,
					policy.Scoring,
				) != "" {
					continue
				}
				score, _, valid := channelSmartScheduleScoreCandidate(
					candidate,
					policy.Strategy,
					policy.StabilityEnabled,
					policy.ApplyMode,
					policy.MinSamples,
					false,
					policy.Scoring,
					normalization,
				)
				if !valid {
					continue
				}
				scoredItems = append(scoredItems, channelSmartSchedulePlanItem{
					ChannelId: candidate.ChannelId, Score: score,
					PreviousBaseRank: candidate.PreviousBaseRank,
				})
				currentPrimaryScored = currentPrimaryScored || candidate.ChannelId == primaryRoute.ChannelId
			}
			minimumComparable := max(policy.AdaptiveSamplingMinComparableChannels, 2)
			if currentPrimaryScored && len(scoredItems) >= minimumComparable {
				normalPrimaryChannelId = channelSmartScheduleConfirmedPrimaryId(
					scoredItems,
					candidateByChannel,
					primaryRoute.ChannelId,
					policy.Scoring.PrimarySwitchThresholdPercent/channelMonitorScorePercentageTotal,
					policy.AdaptiveSamplingSwitchConfirmRequestPercent,
				)
			}
		}
		if normalPrimaryChannelId != primaryRoute.ChannelId &&
			selectedKind == model.ChannelSmartScheduleTemporaryTrafficAdaptive {
			if policy.SampleMode == channelMonitorSmartScheduleSampleTraffic && selectedChannelId > 0 {
				selectedKind = model.ChannelSmartScheduleTemporaryTrafficExploration
				selectedPercent = policy.ExplorationTrafficPercent
			} else {
				selectedChannelId = 0
				selectedKind = ""
				selectedPercent = 0
			}
		}
		primaryIndex = slices.IndexFunc(routes, func(route model.ChannelSmartScheduleRoute) bool {
			return route.ChannelId == normalPrimaryChannelId
		})
	}
	desiredPriority := make(map[int]int64, len(routes))
	desiredWeight := make(map[int]uint, len(routes))
	snapshots := make(map[int]*model.ChannelSmartScheduleRoutingSnapshotUpdate)
	runtimeRecoveryByChannel := make(map[int]bool, len(routes))
	if policy.StabilityEnabled {
		recoveryThreshold := policy.RecoveryStabilityScore / channelMonitorScorePercentageTotal
		for _, route := range routes {
			rolling := rollingStabilityByChannel[route.ChannelId]
			if route.State.StabilityState != model.ChannelSmartScheduleStabilityProbing ||
				!route.State.Participates() || route.ChannelStatus != common.ChannelStatusEnabled ||
				!route.Enabled || rolling == nil || rolling.Stability == nil ||
				rolling.StabilitySampleCount < int64(policy.MinSamples) ||
				*rolling.Stability+channelMonitorRatioEpsilon < recoveryThreshold {
				continue
			}
			runtimeRecoveryByChannel[route.ChannelId] = true
		}
	}
	poolHasTemporaryTraffic := false
	for _, route := range routes {
		poolHasTemporaryTraffic = poolHasTemporaryTraffic ||
			route.State.TemporaryTrafficKind == model.ChannelSmartScheduleTemporaryTrafficExploration ||
			route.State.TemporaryTrafficKind == model.ChannelSmartScheduleTemporaryTrafficAdaptive
	}
	for _, route := range routes {
		desiredPriority[route.ChannelId] = route.Priority
		desiredWeight[route.ChannelId] = route.Weight
		if runtimeRecoveryByChannel[route.ChannelId] {
			restorePriority := route.State.StabilitySavedPriority
			if restorePriority <= channelMonitorSmartScheduleDegradedPriority {
				restorePriority = route.State.BasePriority
			}
			restoreWeight := route.State.StabilitySavedWeight
			if restoreWeight == 0 {
				restoreWeight = route.State.BaseWeight
			}
			restorePriority, restoreWeight = channelSmartScheduleSavedTarget(restorePriority, restoreWeight)
			desiredPriority[route.ChannelId] = restorePriority
			desiredWeight[route.ChannelId] = restoreWeight
			snapshots[route.ChannelId] = &model.ChannelSmartScheduleRoutingSnapshotUpdate{}
			continue
		}
		if !route.State.Participates() || route.State.BaseRank <= 0 ||
			route.State.StabilityState != "" || route.State.RuntimeProtectionUntil > now {
			continue
		}
		if poolHasTemporaryTraffic {
			desiredPriority[route.ChannelId] = route.State.BasePriority
			desiredWeight[route.ChannelId] = route.State.BaseWeight
		}
		if route.State.TemporaryTrafficKind == model.ChannelSmartScheduleTemporaryTrafficExploration ||
			route.State.TemporaryTrafficKind == model.ChannelSmartScheduleTemporaryTrafficAdaptive {
			snapshots[route.ChannelId] = &model.ChannelSmartScheduleRoutingSnapshotUpdate{}
		}
		if !fixedOrder && route.State.ManualPrimaryUntil > now {
			desiredPriority[route.ChannelId] = route.Priority
			desiredWeight[route.ChannelId] = 1000
		}
	}
	if primaryIndex >= 0 && !manualPrimaryActive {
		basePrimaryIndex := -1
		for index, route := range routes {
			if !channelSmartScheduleAdaptiveRouteAvailable(
				route, now, cooldownUntilByChannel[route.ChannelId],
			) || route.State.BaseRank <= 0 ||
				route.EconomicRole == channelSmartScheduleEconomicRoleBreakEvenFallback {
				continue
			}
			if basePrimaryIndex < 0 || route.State.BaseRank < routes[basePrimaryIndex].State.BaseRank ||
				(route.State.BaseRank == routes[basePrimaryIndex].State.BaseRank &&
					route.ChannelId < routes[basePrimaryIndex].ChannelId) {
				basePrimaryIndex = index
			}
		}
		if basePrimaryIndex >= 0 && basePrimaryIndex != primaryIndex {
			basePrimary := routes[basePrimaryIndex]
			runtimePrimary := routes[primaryIndex]
			desiredPriority[runtimePrimary.ChannelId] = basePrimary.State.BasePriority
			desiredWeight[runtimePrimary.ChannelId] = basePrimary.State.BaseWeight
			desiredPriority[basePrimary.ChannelId] = runtimePrimary.State.BasePriority
			desiredWeight[basePrimary.ChannelId] = runtimePrimary.State.BaseWeight
		}
	}
	if selectedChannelId > 0 && primaryIndex >= 0 {
		primaryRoute := routes[primaryIndex]
		highestPriority := int64(math.MinInt64)
		topLayerChannelIds := make([]int, 0, len(routes))
		topLayerWeight := uint64(0)
		for _, route := range routes {
			if route.ChannelId == selectedChannelId || route.ChannelStatus != common.ChannelStatusEnabled ||
				!route.Enabled || route.TrafficPaused(now) || cooldownUntilByChannel[route.ChannelId] > 0 {
				continue
			}
			priority := desiredPriority[route.ChannelId]
			weight := desiredWeight[route.ChannelId]
			if priority > highestPriority {
				highestPriority = priority
				topLayerChannelIds = topLayerChannelIds[:0]
				topLayerWeight = 0
			}
			if priority == highestPriority {
				topLayerChannelIds = append(topLayerChannelIds, route.ChannelId)
				if math.MaxUint64-topLayerWeight >= uint64(weight) {
					topLayerWeight += uint64(weight)
				} else {
					topLayerWeight = math.MaxUint64
				}
			}
		}
		if highestPriority == int64(math.MinInt64) || topLayerWeight == 0 {
			selectedChannelId = 0
			selectedKind = ""
			selectedPercent = 0
		} else {
			temporaryWeight := uint(0)
			uniquePrimary := len(topLayerChannelIds) == 1 &&
				topLayerChannelIds[0] == primaryRoute.ChannelId && primaryRoute.State.Participates()
			if uniquePrimary {
				temporaryWeight = uint(math.Round(
					float64(channelMonitorSmartScheduleTemporaryWeightTotal) * selectedPercent /
						channelMonitorScorePercentageTotal,
				))
				temporaryWeight = min(
					max(temporaryWeight, 1), uint(channelMonitorSmartScheduleTemporaryWeightTotal-1),
				)
			} else {
				exactWeight := float64(topLayerWeight) * selectedPercent /
					(channelMonitorScorePercentageTotal - selectedPercent)
				if !math.IsNaN(exactWeight) && !math.IsInf(exactWeight, 0) && exactWeight >= 1 &&
					exactWeight <= float64(^uint(0)) {
					temporaryWeight = uint(math.Round(exactWeight))
				}
			}
			if temporaryWeight == 0 {
				selectedChannelId = 0
				selectedKind = ""
				selectedPercent = 0
			} else {
				if uniquePrimary {
					desiredWeight[primaryRoute.ChannelId] =
						uint(channelMonitorSmartScheduleTemporaryWeightTotal) - temporaryWeight
				}
				desiredPriority[selectedChannelId] = highestPriority
				desiredWeight[selectedChannelId] = temporaryWeight
				for _, route := range routes {
					if route.ChannelId != selectedChannelId {
						continue
					}
					temporarySince := route.State.TemporaryTrafficSince
					if route.State.TemporaryTrafficKind != selectedKind ||
						temporarySince <= 0 {
						temporarySince = now
					}
					snapshots[selectedChannelId] = &model.ChannelSmartScheduleRoutingSnapshotUpdate{
						TemporaryTrafficKind:          selectedKind,
						TemporaryTrafficSince:         temporarySince,
						TemporaryTrafficTargetPercent: selectedPercent,
						ExplorationMaxPromptTokens:    policy.ExplorationMaxPromptTokens,
					}
					break
				}
			}
		}
	}

	updates := make([]model.ChannelSmartScheduleRouteResultUpdate, 0, len(routes))
	hasChanges := false
	for _, route := range routes {
		health, healthSet := healthByChannel[route.ChannelId]
		healthChanged := healthSet &&
			(health.State != route.State.AdaptiveHealthState ||
				math.Abs(health.Pressure-route.State.AdaptiveHealthPressure) > channelMonitorRatioEpsilon ||
				math.Abs(health.FirstTokenWarningRequestPercent-route.State.AdaptiveHealthFirstTokenWarningRequestPercent) > channelMonitorRatioEpsilon ||
				health.SampleCount != route.State.AdaptiveHealthSampleCount ||
				health.LastSampleAt != route.State.AdaptiveHealthLastSampleAt)
		rolling := rollingStabilityByChannel[route.ChannelId]
		var rollingScore *float64
		rollingSampleCount := int64(0)
		rollingSlowCount := int64(0)
		rollingAllowedSlowCount := int64(0)
		if rolling != nil {
			rollingScore = rolling.Stability
			rollingSampleCount = rolling.StabilitySampleCount
			rollingSlowCount = rolling.JitterSlowCount
			rollingAllowedSlowCount = rolling.JitterAllowedCount
		}
		rollingScoreChanged := (rollingScore == nil) != (route.State.RollingStabilityScore == nil)
		if rollingScore != nil && route.State.RollingStabilityScore != nil {
			rollingScoreChanged = math.Abs(*rollingScore-*route.State.RollingStabilityScore) > channelMonitorRatioEpsilon
		}
		rollingChanged := rollingScoreChanged ||
			rollingSampleCount != route.State.RollingStabilitySampleCount ||
			rollingSlowCount != route.State.RollingStabilitySlowCount ||
			rollingAllowedSlowCount != route.State.RollingStabilityAllowedSlowCount ||
			route.State.RollingStabilityUpdatedAt != now
		lastSamplingAt := route.State.LastSamplingAt
		isSamplingCandidate := route.ChannelId == selectedChannelId
		if isSamplingCandidate && !route.State.SamplingCandidate {
			lastSamplingAt = now
		}
		samplingChanged := route.State.SamplingDebt != debtByChannel[route.ChannelId] ||
			route.State.SamplingCandidate != isSamplingCandidate ||
			route.State.SamplingOrder != policy.SamplingOrder ||
			route.State.LastSamplingAt != lastSamplingAt
		snapshot := snapshots[route.ChannelId]
		snapshotChanged := snapshot != nil &&
			(snapshot.TemporaryTrafficKind != route.State.TemporaryTrafficKind ||
				snapshot.TemporaryTrafficSince != route.State.TemporaryTrafficSince ||
				math.Abs(snapshot.TemporaryTrafficTargetPercent-route.State.TemporaryTrafficTargetPercent) > channelMonitorRatioEpsilon ||
				snapshot.ExplorationMaxPromptTokens != route.State.ExplorationMaxPromptTokens)
		runtimeRecovery := runtimeRecoveryByChannel[route.ChannelId]
		applyPriorityWeight := route.State.Participates() && route.Enabled &&
			route.ChannelStatus == common.ChannelStatusEnabled &&
			(route.State.StabilityState == "" || runtimeRecovery) &&
			route.State.RuntimeProtectionUntil <= now &&
			(desiredPriority[route.ChannelId] != route.Priority || desiredWeight[route.ChannelId] != route.Weight)
		changed := healthChanged || rollingChanged || samplingChanged || snapshotChanged ||
			applyPriorityWeight || runtimeRecovery
		hasChanges = hasChanges || changed
		update := model.ChannelSmartScheduleRouteResultUpdate{
			ChannelId: route.ChannelId, Group: route.Group, Model: route.Model,
			Priority: desiredPriority[route.ChannelId], Weight: desiredWeight[route.ChannelId],
			PoolGuard: true, ObservationOnly: !changed, AdaptiveOverlayOnly: true,
			ExpectedRevision:         route.State.Revision,
			ExpectedControlRevision:  expectedControlRevision,
			ExpectedEconomicRevision: economicSnapshot.Revision,
			ExpectedParticipationSet: route.State.ParticipationSet,
			ExpectedExcluded:         route.State.Excluded,
			ExpectedAbilityEnabled:   route.Enabled,
			ExpectedChannelStatus:    route.ChannelStatus,
			ExpectedPriority:         route.Priority, ExpectedWeight: route.Weight,
			ApplyPriorityWeight:              applyPriorityWeight,
			RoutingSnapshot:                  snapshot,
			RollingStabilitySet:              true,
			RollingStabilityScore:            rollingScore,
			RollingStabilitySampleCount:      rollingSampleCount,
			RollingStabilitySlowCount:        rollingSlowCount,
			RollingStabilityAllowedSlowCount: rollingAllowedSlowCount,
			RollingStabilityUpdatedAt:        now,
			SamplingStateSet:                 true,
			SamplingDebt:                     debtByChannel[route.ChannelId],
			SamplingCandidate:                isSamplingCandidate,
			SamplingOrder:                    policy.SamplingOrder,
			LastSamplingAt:                   lastSamplingAt,
			RedisRuntimeEventSequence:        redisEventSequence,
		}
		if healthSet {
			channelSmartScheduleAttachHealthUpdate(&update, health)
		}
		if runtimeRecovery {
			protectionUntil := int64(0)
			update.RuntimeStabilityRecovery = true
			update.Status = model.ChannelSmartScheduleStatusSucceeded
			update.Error = "滚动稳定性得分达到恢复阈值，已立即解除稳定性试放"
			update.Time = now
			update.Stability = &model.ChannelSmartScheduleStabilityUpdate{}
			update.RuntimeProtectionUntil = &protectionUntil
		}
		updates = append(updates, update)
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if !hasChanges || expectedDatabase != model.DB {
		if redisEventSequence > 0 && expectedDatabase == model.DB {
			// Physical rows alone cannot verify a logical group's overlays.
			if !slices.ContainsFunc(routes, func(route model.ChannelSmartScheduleRoute) bool { return route.LogicalChannelId > 0 }) &&
				model.ChannelSmartSchedulePoolPublished(ctx, poolKey.group, poolKey.model, physicalRouteByChannel) {
				return false, nil
			}
			if err := model.RefreshChannelSmartScheduleRoutePoolCache(poolKey.group, poolKey.model); err != nil {
				model.InitChannelCache()
				return false, fmt.Errorf("刷新 Redis 自适应备援路由缓存失败: %w", err)
			}
		}
		return false, nil
	}
	projectedUpdates := make([]model.ChannelSmartScheduleRouteResultUpdate, 0, len(physicalRouteByChannel))
	for index, route := range routes {
		update := updates[index]
		if route.LogicalChannelId <= 0 {
			projectedUpdates = append(projectedUpdates, update)
			continue
		}
		for _, memberID := range route.LogicalMemberIds {
			physical, exists := physicalRouteByChannel[memberID]
			if !exists {
				return false, model.ErrChannelLogicalGroupRevisionConflict
			}
			projected := update
			projected.ChannelId = memberID
			projected.LogicalChannelId = route.LogicalChannelId
			projected.LogicalRevision = route.LogicalRevision
			projected.ExpectedLogicalStateRevision = route.State.Revision
			projected.LogicalProjectionOnly = memberID != route.ChannelId
			projected.ExpectedRevision = physical.State.Revision
			projected.ExpectedParticipationSet = physical.State.ParticipationSet
			projected.ExpectedExcluded = physical.State.Excluded
			projected.ExpectedAbilityEnabled = physical.Enabled
			projected.ExpectedChannelStatus = physical.ChannelStatus
			projected.ExpectedPriority = physical.Priority
			projected.ExpectedWeight = physical.Weight
			projectedUpdates = append(projectedUpdates, projected)
		}
	}
	updates = projectedUpdates
	sort.Slice(updates, func(i int, j int) bool { return updates[i].ChannelId < updates[j].ChannelId })
	outcomes, err := model.ApplyChannelSmartScheduleRouteResults(updates)
	if err != nil {
		return false, err
	}
	conflict := len(outcomes) != len(updates)
	runtimeRecovered := false
	for _, outcome := range outcomes {
		conflict = conflict || !outcome.Applied
		if outcome.Applied && outcome.ObservationSince > 0 {
			runtimeRecovered = true
		}
	}
	if conflict && redisEventSequence > 0 {
		// Concurrent configuration changes are recoverable. The next attempt
		// reloads current persisted state instead of retrying a stale snapshot.
		reason := "调度写入结果不完整"
		for _, outcome := range outcomes {
			if outcome.ConflictReason != "" {
				reason = outcome.ConflictReason
				break
			}
		}
		return true, fmt.Errorf("%w: 智能调度池级 Redis 软刷新发生配置冲突: group=%s model=%s detail=%s",
			service.ErrChannelMonitorRedisRetryable, poolKey.group, poolKey.model, reason)
	}
	if !conflict {
		if cacheErr := model.RefreshChannelSmartScheduleRoutePoolCache(poolKey.group, poolKey.model); cacheErr != nil {
			model.InitChannelCache()
			if redisEventSequence > 0 {
				return false, fmt.Errorf("刷新 Redis 自适应备援路由缓存失败: %w", cacheErr)
			}
			common.SysError("刷新自适应备援路由缓存失败: " + cacheErr.Error())
		}
	}
	if !conflict && runtimeRecovered {
		enqueueChannelSmartScheduleAdaptivePoolRefresh(poolKey.group, poolKey.model)
	}
	return conflict, nil
}
