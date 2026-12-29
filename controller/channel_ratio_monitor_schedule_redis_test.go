package controller

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func healthyScheduleWindow(at int64, firstTokenMs, tps float64) service.ChannelMonitorRedisRouteHealthWindow {
	samples := make([]service.ChannelMonitorRedisRouteHealthSample, 2)
	for i := range samples {
		samples[i] = service.ChannelMonitorRedisRouteHealthSample{
			EventID: fmt.Sprintf("success-%d", i), EventSequence: uint64(i + 1), OccurredAt: at,
			Source: model.ChannelMonitorEventSourceBusiness, Outcome: model.ChannelMonitorEventOutcomeSuccess,
			SchedulingEligible: true, RequestDispatched: true, FirstTokenMs: &firstTokenMs, TPS: &tps,
		}
	}
	return service.ChannelMonitorRedisRouteHealthWindow{Samples: samples}
}

func TestRedisAdaptiveRefreshQueuesReplayWhileFullScheduleRuns(t *testing.T) {
	setupChannelMonitorControllerTestDB(t)
	useChannelMonitorOptionMap(t, map[string]string{
		channelMonitorSmartScheduleEnabledOption: "true",
		channelMonitorSmartScheduleGroupPoliciesOption: channelSmartScheduleTestGroupPoliciesJSON(
			t,
			channelSmartScheduleTestGroupPolicy(
				"vip",
				channelMonitorSmartScheduleStrategyRatio,
				false,
				channelMonitorSmartScheduleApplyPriorityWeight,
				[]string{"model-a"},
				2,
				80,
				30,
			),
		),
	})
	activeKey := channelMonitorSmartScheduleTaskType
	require.NoError(t, model.DB.Create(&model.SystemTask{
		TaskID:    "redis-runtime-full-schedule",
		Type:      channelMonitorSmartScheduleTaskType,
		Status:    model.SystemTaskStatusRunning,
		ActiveKey: &activeKey,
		LockedBy:  "test-runner",
	}).Error)

	channelSmartScheduleAdaptiveRefreshQueue.Lock()
	channelSmartScheduleAdaptiveRefreshQueue.running = true
	channelSmartScheduleAdaptiveRefreshQueue.pending = make(map[channelSmartScheduleAdaptiveRefreshEvent]struct{})
	channelSmartScheduleAdaptiveRefreshQueue.Unlock()
	t.Cleanup(func() {
		channelSmartScheduleAdaptiveRefreshQueue.Lock()
		channelSmartScheduleAdaptiveRefreshQueue.running = false
		channelSmartScheduleAdaptiveRefreshQueue.pending = make(map[channelSmartScheduleAdaptiveRefreshEvent]struct{})
		channelSmartScheduleAdaptiveRefreshQueue.Unlock()
	})

	require.NoError(t, refreshChannelSmartScheduleRedisAdaptiveRoute(
		context.Background(), 1702, "model-a", common.GetTimestamp(), 101,
	))
	channelSmartScheduleAdaptiveRefreshQueue.Lock()
	defer channelSmartScheduleAdaptiveRefreshQueue.Unlock()
	assert.Contains(t, channelSmartScheduleAdaptiveRefreshQueue.pending, channelSmartScheduleAdaptiveRefreshEvent{
		database: model.DB, channelId: 1702, modelName: "model-a",
	})
}

func TestSmartScheduleRuntimeSkipsExpiredReplayButRetriesMissingLiveWindow(t *testing.T) {
	setupChannelMonitorControllerTestDB(t)
	now := common.GetTimestamp()
	event := model.NewChannelMonitorEvent(17, model.ChannelMonitorEventSourceBusiness, model.ChannelMonitorEventOutcomeFailure, now-2*86400)
	event.ModelName = "model-a"
	event.EventSequence = 1
	event.SchedulingEligible, event.RequestDispatched = true, true
	require.NoError(t, applyChannelSmartScheduleRedisRuntimeEffects(t.Context(), []model.ChannelMonitorEvent{event}))
	live := event
	live.EventSequence, live.OccurredAt = 2, now
	require.ErrorIs(t, applyChannelSmartScheduleRedisRuntimeEffects(t.Context(), []model.ChannelMonitorEvent{event, live}), service.ErrChannelMonitorRedisRouteHealthUnavailable)
}

func TestRedisRuntimeEffectPositionUsesHighestSequenceEventTime(t *testing.T) {
	effectAt, sequence, err := channelSmartScheduleRedisRuntimeEffectPosition([]model.ChannelMonitorEvent{
		{EventId: "later-time", EventSequence: 10, OccurredAt: 200},
		{EventId: "higher-sequence", EventSequence: 11, OccurredAt: 150},
	})
	require.NoError(t, err)
	assert.Equal(t, int64(150), effectAt)
	assert.Equal(t, int64(11), sequence)
}

func TestRedisRuntimeFailuresUseEventSequenceAsPrimaryOrder(t *testing.T) {
	rateLimitedStatus := http.StatusTooManyRequests
	failureStatus := http.StatusBadGateway
	rateLimited, failures := channelSmartScheduleRedisRuntimeFailures([]model.ChannelMonitorEvent{
		{
			EventId: "rate-limited-later-time", EventSequence: 10, OccurredAt: 300, ModelName: "model-a",
			Source: model.ChannelMonitorEventSourceBusiness, Outcome: model.ChannelMonitorEventOutcomeFailure,
			RuntimeProtectionEligible: true, RequestDispatched: true, StatusCode: &rateLimitedStatus,
		},
		{
			EventId: "rate-limited-higher-sequence", EventSequence: 11, OccurredAt: 100, ModelName: "model-a",
			Source: model.ChannelMonitorEventSourceBusiness, Outcome: model.ChannelMonitorEventOutcomeFailure,
			RuntimeProtectionEligible: true, RequestDispatched: true, StatusCode: &rateLimitedStatus,
		},
		{
			EventId: "rate-limited-modified", EventSequence: 12, OccurredAt: 101, ModelName: "model-a@thinking:on",
			Source: model.ChannelMonitorEventSourceBusiness, Outcome: model.ChannelMonitorEventOutcomeFailure,
			RuntimeProtectionEligible: true, RequestDispatched: true, StatusCode: &rateLimitedStatus,
		},
		{
			EventId: "failure-later-time", EventSequence: 20, OccurredAt: 300,
			Source: model.ChannelMonitorEventSourceBusiness, Outcome: model.ChannelMonitorEventOutcomeFailure,
			RuntimeProtectionEligible: true, RequestDispatched: true, StatusCode: &failureStatus,
		},
		{
			EventId: "failure-higher-sequence", EventSequence: 21, OccurredAt: 100,
			Source: model.ChannelMonitorEventSourceBusiness, Outcome: model.ChannelMonitorEventOutcomeFailure,
			RuntimeProtectionEligible: true, RequestDispatched: true, StatusCode: &failureStatus,
		},
	})
	require.Len(t, rateLimited, 2)
	require.Len(t, failures, 2)
	assert.Equal(t, uint64(11), rateLimited[0].EventSequence)
	assert.Equal(t, int64(100), rateLimited[0].OccurredAt)
	assert.Equal(t, "model-a@thinking:on", rateLimited[1].ModelName)
	assert.Equal(t, uint64(20), failures[0].EventSequence)
	assert.Equal(t, uint64(21), failures[1].EventSequence)
	assert.Equal(t, int64(100), failures[1].OccurredAt)
}

func TestChannelSmartScheduleRedisEjectionUsesDistinctRequestsAtEachFailure(t *testing.T) {
	for _, tc := range []struct {
		name      string
		outcomes  string
		threshold int
		percent   float64
		reason    string
	}{
		{"one failure in a quiet pool", "F", 5, 10, ""},
		{"below the rate minimum", "SSSSSSSSF", 5, 10, ""},
		{"same second success after rate threshold", "SSSSSSSSSFS", 5, 10, "窗口失败率"},
		{"consecutive before later success and failure", "SFFSF", 2, 100, "连续失败"},
		{"retries of one request", "FRRRR", 2, 10, ""},
		{"recovered request no longer counts as failed", "FRRCSSSSSSSSF", 5, 20, ""},
		{"recovery resets streak", "FCF", 2, 100, ""},
		{"two independent failures", "FRF", 2, 100, "连续失败"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := setupChannelMonitorControllerTestDB(t)
			policy := channelSmartScheduleTestGroupPolicy("vip", channelMonitorSmartScheduleStrategySmart,
				true, channelMonitorSmartScheduleApplyPriorityWeight, []string{"model-a"}, 3, 90, 30)
			policy.BurstFailureWindowSeconds, policy.BurstFailureThreshold = nil, nil
			policy.BurstFailureWindowMinutes = common.GetPointer(1)
			policy.BurstFailureWindowRequests = common.GetPointer(100)
			policy.BurstFailureThresholdPercent = &tc.percent
			policy.ConsecutiveFailureThreshold = &tc.threshold
			policy.AdaptiveSamplingEnabled = common.GetPointer(false)
			useChannelMonitorOptionMap(t, map[string]string{
				channelMonitorSmartScheduleEnabledOption:       "true",
				channelMonitorSmartScheduleGroupPoliciesOption: channelSmartScheduleTestGroupPoliciesJSON(t, policy),
			})
			priority, weight := int64(80), uint(50)
			require.NoError(t, db.Create(&model.Channel{Id: 1511, Name: "test", Status: common.ChannelStatusEnabled,
				Group: "vip", Models: "model-a", Priority: &priority, Weight: &weight}).Error)
			require.NoError(t, db.Create(&model.Ability{ChannelId: 1511, Group: "vip", Model: "model-a",
				Enabled: true, Priority: &priority, Weight: weight}).Error)
			state := model.ChannelSmartScheduleRouteState{ChannelId: 1511, GroupName: "vip", ModelName: "model-a",
				ParticipationSet: true, Revision: 1, BaseRank: 1, BasePriority: priority, BaseWeight: weight}
			require.NoError(t, db.Create(&state).Error)
			now := common.GetTimestamp() - 2
			require.NoError(t, common.RDB.Set(t.Context(), service.ChannelMonitorRedisRouteProjectionPrefix+"health:started_at:v2", now-300, 0).Err())
			var events []model.ChannelMonitorEvent
			var requestID string
			// S/F start requests. R/C are a retry failure or recovery of the previous request.
			for index, outcome := range tc.outcomes {
				event := model.NewChannelMonitorEvent(1511, model.ChannelMonitorEventSourceBusiness, model.ChannelMonitorEventOutcomeSuccess, now)
				event.ModelName = "model-a"
				event.EventSequence = uint64(index + 1)
				event.RequestDispatched = true
				event.IsRetryAttempt = outcome == 'R' || outcome == 'C'
				if !event.IsRetryAttempt {
					requestID = fmt.Sprintf("request-%d", index)
				}
				event.RequestId = requestID
				if outcome == 'F' || outcome == 'R' {
					event.RuntimeProtectionEligible = true
					event.Outcome = model.ChannelMonitorEventOutcomeFailure
					event.StatusCode = common.GetPointer(http.StatusBadGateway)
				}
				events = append(events, event)
			}
			projection, err := service.NewChannelMonitorRedisRouteHealthProjectionForClient(common.RDB)
			require.NoError(t, err)
			require.NoError(t, projection.HandleChannelMonitorEvents(t.Context(), events))
			require.NoError(t, applyChannelSmartScheduleRedisRuntimeEffects(t.Context(), events))
			var actual model.ChannelSmartScheduleRouteState
			require.NoError(t, db.First(&actual, state.Id).Error)
			if tc.reason == "" {
				assert.Empty(t, actual.StabilityState)
				return
			}
			assert.Equal(t, model.ChannelSmartScheduleStabilityDegraded, actual.StabilityState)
			assert.Contains(t, actual.LastScheduleError, tc.reason)
			if tc.reason == "连续失败" {
				assert.NotContains(t, actual.LastScheduleError, "窗口失败率达到保护阈值")
			}
		})
	}
}

func TestChannelSmartScheduleRedisProtectsOnlyMatchedLogicalModel(t *testing.T) {
	db, _ := setupChannelSmartScheduleLogicalProbeTest(t, nil)
	const exact = "gemini-2.5-pro-thinking-2048"
	const wildcard = "gemini-2.5-pro-thinking-*"
	models := []string{exact, wildcard}
	policy := channelSmartScheduleTestGroupPolicy("vip", channelMonitorSmartScheduleStrategyRatio,
		true, channelMonitorSmartScheduleApplyPriorityWeight, models, 3, 90, 30)
	policy.ConsecutiveFailureThreshold = common.GetPointer(2)
	useChannelMonitorOptionMap(t, map[string]string{
		channelMonitorSmartScheduleEnabledOption:           "true",
		channelMonitorSmartScheduleGroupPoliciesOption:     channelSmartScheduleTestGroupPoliciesJSON(t, policy),
		channelMonitorSmartScheduleRateLimitCooldownOption: "0",
	})
	for _, name := range models {
		require.NoError(t, db.Create(&model.Ability{ChannelId: 1442, Group: "vip", Model: name,
			Enabled: true, Priority: common.GetPointer(int64(80)), Weight: 50}).Error)
		require.NoError(t, db.Create(&model.ChannelSmartScheduleRouteState{
			ChannelId: 1442, GroupName: "vip", ModelName: name, ParticipationSet: true, Revision: 1,
		}).Error)
	}
	now := common.GetTimestamp()
	projection, err := service.NewChannelMonitorRedisRouteHealthProjectionForClient(common.RDB)
	require.NoError(t, err)
	var events []model.ChannelMonitorEvent
	for i, name := range []string{exact, wildcard, exact} {
		event := model.NewChannelMonitorEvent(1442, model.ChannelMonitorEventSourceBusiness, model.ChannelMonitorEventOutcomeFailure, now)
		event.ModelName = exact
		event.Routing = &model.ChannelRoutingDecision{Model: name, Group: "vip", Source: "smart_schedule"}
		event.EventSequence, event.RequestId = uint64(i+1), fmt.Sprintf("request-%d", i)
		event.RequestDispatched, event.RuntimeProtectionEligible = true, true
		event.StatusCode = common.GetPointer(http.StatusServiceUnavailable)
		events = append(events, event)
	}
	require.NoError(t, projection.HandleChannelMonitorEvents(t.Context(), events))
	require.NoError(t, applyChannelSmartScheduleRedisRuntimeEffects(t.Context(), events))
	for _, name := range models {
		routes, err := model.GetChannelSmartScheduleRoutePool("vip", name)
		require.NoError(t, err)
		routes, err = model.CoalesceChannelSmartScheduleSchedulingRoutes(routes, "")
		require.NoError(t, err)
		require.Len(t, routes, 1)
		state := routes[0].State
		if name == exact {
			assert.Equal(t, model.ChannelSmartScheduleStabilityDegraded, state.StabilityState)
			assert.Equal(t, int64(2), state.RollingStabilitySampleCount)
		} else {
			assert.Empty(t, state.StabilityState)
			assert.Equal(t, int64(1), state.RollingStabilitySampleCount)
		}
	}
}

func TestRedisAdaptiveRefreshPropagatesCooldownReadError(t *testing.T) {
	db := setupChannelMonitorControllerTestDB(t)
	priority := int64(10)
	weight := uint(1000)
	require.NoError(t, db.Create(&model.Channel{
		Id: 1701, Name: "redis cooldown read", Status: common.ChannelStatusEnabled,
		Group: "vip", Models: "model-a", Priority: &priority, Weight: &weight,
	}).Error)
	require.NoError(t, db.Create(&model.Ability{
		ChannelId: 1701, Group: "vip", Model: "model-a", Enabled: true,
		Priority: &priority, Weight: weight,
	}).Error)
	require.NoError(t, db.Create(&model.ChannelSmartScheduleRouteState{
		ChannelId: 1701, GroupName: "vip", ModelName: "model-a",
		ParticipationSet: true, Revision: 1, BaseRank: 1,
		BasePriority: priority, BaseWeight: weight,
	}).Error)
	policy := channelSmartScheduleTestGroupPolicy(
		"vip", channelMonitorSmartScheduleStrategyRatio, false,
		channelMonitorSmartScheduleApplyPriorityWeight, []string{"model-a"}, 2, 80, 30,
	).policy()
	readErr := errors.New("redis cooldown read failed")
	windowCalled := false
	conflict, err := refreshChannelSmartScheduleAdaptivePoolWithWindowReader(
		context.Background(),
		channelSmartScheduleRoutePoolKey{group: "vip", model: "model-a"},
		policy,
		"revision",
		model.DB,
		func(context.Context, int, string) (service.ChannelMonitorRedisRouteHealthWindow, bool, error) {
			windowCalled = true
			return service.ChannelMonitorRedisRouteHealthWindow{}, false, nil
		},
		func(_ context.Context, _ int, modelName, group string) (int64, error) {
			assert.Equal(t, "model-a", modelName)
			assert.Equal(t, "vip", group)
			return 0, readErr
		},
		common.GetTimestamp(),
		1,
	)
	assert.ErrorIs(t, err, readErr)
	assert.False(t, conflict)
	assert.False(t, windowCalled)
}

func TestRedisRuntimeWindowDoesNotReadFutureSequenceSamples(t *testing.T) {
	window := service.ChannelMonitorRedisRouteHealthWindow{
		Snapshot: service.ChannelMonitorRedisRouteHealthSnapshot{CoverageStart: 100},
		Samples: []service.ChannelMonitorRedisRouteHealthSample{
			{
				EventID: "first", EventSequence: 10, OccurredAt: 110,
				Source: model.ChannelMonitorEventSourceBusiness, Outcome: model.ChannelMonitorEventOutcomeSuccess,
				RequestDispatched: true, SchedulingEligible: true,
			},
			{
				EventID: "batch", EventSequence: 11, OccurredAt: 120,
				Source: model.ChannelMonitorEventSourceBusiness, Outcome: model.ChannelMonitorEventOutcomeFailure,
				RequestDispatched: true, SchedulingEligible: true,
			},
			{
				EventID: "future", EventSequence: 12, OccurredAt: 121,
				Source: model.ChannelMonitorEventSourceBusiness, Outcome: model.ChannelMonitorEventOutcomeSuccess,
				RequestDispatched: true, SchedulingEligible: true,
			},
		},
	}

	events := channelSmartScheduleRedisWindowEvents(window, 7, "model-a", 100, 0, 10, 11)
	require.Len(t, events, 2)
	assert.Equal(t, []uint64{10, 11}, []uint64{events[0].EventSequence, events[1].EventSequence})
}

func TestAdaptiveRefreshUsesIndependentWindowsAndReadsNewSamplesNextRound(t *testing.T) {
	setupChannelMonitorControllerTestDB(t)
	now := common.GetTimestamp()
	projection, err := service.NewChannelMonitorRedisRouteHealthProjectionForClient(common.RDB)
	require.NoError(t, err)
	route := model.ChannelSmartScheduleRoute{Model: "model-a", LogicalMemberIds: []int{7, 8, 9}}
	route.SharedSamples.ObservationSince = now - 60
	policy := channelSmartSchedulePolicy{AdaptiveSamplingWindowRequests: 1}
	windows := channelSmartScheduleMetricWindows{
		adaptiveStart: now - 10, performanceStart: now - 90, stabilityStart: now - 20,
	}
	samples := []struct {
		channelID int
		at        int64
		outcome   model.ChannelMonitorEventOutcome
	}{
		{7, now - 61, model.ChannelMonitorEventOutcomeFailure},
		{7, now - 60, model.ChannelMonitorEventOutcomeSuccess},
		{7, now - 20, model.ChannelMonitorEventOutcomeFailure},
		{7, now - 5, model.ChannelMonitorEventOutcomeFailure},
		{7, now - 4, model.ChannelMonitorEventOutcomeSuccess},
		{8, now - 3, model.ChannelMonitorEventOutcomeSuccess},
		{8, now - 2, model.ChannelMonitorEventOutcomeFailure},
		{7, now - 1, model.ChannelMonitorEventOutcomeFailure},
	}
	events := make([]model.ChannelMonitorEvent, len(samples))
	for i, sample := range samples {
		events[i] = model.NewChannelMonitorEvent(sample.channelID, model.ChannelMonitorEventSourceBusiness, sample.outcome, sample.at)
		events[i].ModelName = route.Model
		events[i].EventSequence = uint64(i + 1)
		events[i].RequestDispatched = true
	}
	require.NoError(t, projection.Write(t.Context(), events[:7]))

	// The seventh event is already projected, but was not yet visible at sequence 6.
	first, err := readChannelSmartScheduleRefreshMetrics(t.Context(), route, windows, &policy, service.GetChannelMonitorRedisRouteHealthWindow, 6)
	require.NoError(t, err)
	assert.Equal(t, int64(2), first.adaptive.RequestCount, "one latest sample from each active member")
	assert.Zero(t, first.adaptive.FailureCount)
	assert.Equal(t, int64(5), first.performance.RequestCount, "observation start limits the performance window")
	assert.Equal(t, int64(4), first.stability.RequestCount)
	assert.Equal(t, int64(2), first.stability.StabilityFailureCount)

	// Queued refreshes cap the shared sample set after merging members.
	queued, err := readChannelSmartScheduleRefreshMetrics(t.Context(), route, windows, &policy, nil, 0)
	require.NoError(t, err)
	assert.Equal(t, int64(1), queued.adaptive.RequestCount)
	assert.Equal(t, int64(1), queued.adaptive.FailureCount)
	assert.Equal(t, int64(6), queued.performance.RequestCount)

	require.NoError(t, projection.Write(t.Context(), events[7:]))
	second, err := readChannelSmartScheduleRefreshMetrics(t.Context(), route, windows, &policy, service.GetChannelMonitorRedisRouteHealthWindow, 8)
	require.NoError(t, err)
	assert.Equal(t, int64(2), second.adaptive.FailureCount)
	assert.Equal(t, int64(7), second.performance.RequestCount)
	assert.Equal(t, int64(6), second.stability.RequestCount)

	// An unavailable member contributes nothing, but a failed read must reject partial scores.
	require.NoError(t, common.RDB.Set(t.Context(), service.ChannelMonitorRedisRouteHealthWindowKey(9, route.Model), "wrong type", 0).Err())
	_, err = readChannelSmartScheduleRefreshMetrics(t.Context(), route, windows, &policy, service.GetChannelMonitorRedisRouteHealthWindow, 8)
	assert.Error(t, err)
}

func TestRedisRuntimeWindowExcludesClientErrorsFromSmartScheduleSamples(t *testing.T) {
	status400 := http.StatusBadRequest
	status401 := http.StatusUnauthorized
	status429 := http.StatusTooManyRequests
	status500 := http.StatusInternalServerError
	window := service.ChannelMonitorRedisRouteHealthWindow{
		Snapshot: service.ChannelMonitorRedisRouteHealthSnapshot{CoverageStart: 100},
		Samples: []service.ChannelMonitorRedisRouteHealthSample{
			{EventID: "success", EventSequence: 1, OccurredAt: 101,
				Source: model.ChannelMonitorEventSourceBusiness, Outcome: model.ChannelMonitorEventOutcomeSuccess,
				RequestDispatched: true, SchedulingEligible: true},
			{EventID: "bad-request", EventSequence: 2, OccurredAt: 102,
				Source: model.ChannelMonitorEventSourceBusiness, Outcome: model.ChannelMonitorEventOutcomeFailure,
				RequestDispatched: true, SchedulingEligible: true, StatusCode: &status400},
			{EventID: "unauthorized", EventSequence: 3, OccurredAt: 103,
				Source: model.ChannelMonitorEventSourceBusiness, Outcome: model.ChannelMonitorEventOutcomeFailure,
				RequestDispatched: true, SchedulingEligible: true, StatusCode: &status401},
			{EventID: "rate-limited", EventSequence: 4, OccurredAt: 104,
				Source: model.ChannelMonitorEventSourceBusiness, Outcome: model.ChannelMonitorEventOutcomeFailure,
				RequestDispatched: true, SchedulingEligible: true, StatusCode: &status429},
			{EventID: "server-error", EventSequence: 5, OccurredAt: 105,
				Source: model.ChannelMonitorEventSourceBusiness, Outcome: model.ChannelMonitorEventOutcomeFailure,
				RequestDispatched: true, SchedulingEligible: true, StatusCode: &status500},
		},
	}

	events := channelSmartScheduleRedisWindowEvents(window, 7, "model-a", 100, 0, 10, 0)
	require.Len(t, events, 2)
	require.Equal(t, []string{"success", "server-error"}, []string{events[0].EventId, events[1].EventId})
	metric := channelSmartScheduleRealtimeAdaptiveMetricFromEvents(events, 5, 10)
	assert.Equal(t, int64(2), metric.RequestCount)
	assert.Equal(t, int64(1), metric.StabilitySuccessCount)
	assert.Equal(t, int64(1), metric.StabilityFailureCount)
	score, sampleCount := channelSmartScheduleStabilityScore(
		metric.StabilitySuccessCount,
		metric.StabilityFailureCount,
		metric.StabilityFinalFailureCount,
		metric.RetryFailureDurationBuckets,
		channelSmartSchedulePolicy{FastFailurePenaltyPercent: 100},
	)
	require.NotNil(t, score)
	assert.Equal(t, int64(2), sampleCount)
	assert.InDelta(t, 0.5, *score, 1e-9)
}
