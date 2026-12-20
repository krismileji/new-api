package controller

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetChannelMonitorSmartScheduleRoutesRefreshesTrafficForRatioPool(t *testing.T) {
	db := setupChannelMonitorControllerTestDB(t)
	policy := channelSmartScheduleTestGroupPolicy("vip", channelMonitorSmartScheduleStrategyRatio, false,
		channelMonitorSmartScheduleApplyWeight, []string{"model-a"}, 1, 90, 30)
	usePersistedChannelMonitorOptions(t, db, map[string]string{
		channelMonitorSmartScheduleEnabledOption:       "true",
		channelMonitorSmartScheduleGroupPoliciesOption: channelSmartScheduleTestGroupPoliciesJSON(t, policy),
	})
	priority := int64(100)
	require.NoError(t, db.Create(&model.Channel{Id: 9481, Name: "traffic", Status: common.ChannelStatusEnabled, Group: "vip", Models: "model-a"}).Error)
	require.NoError(t, db.Create(&model.Ability{ChannelId: 9481, Group: "vip", Model: "model-a", Enabled: true, Priority: &priority, Weight: 100}).Error)
	require.NoError(t, db.Create(&model.ChannelSmartScheduleRouteState{ChannelId: 9481, GroupName: "vip", ModelName: "model-a", ParticipationSet: true}).Error)
	now := common.GetTimestamp()
	require.NoError(t, projectChannelSmartScheduleMetricEventForTest(9481, "vip", "model-a", now-5, false, nil, nil, nil, false))
	var selected model.ChannelRoutingDecision
	channel, err := model.GetRandomSatisfiedChannel("vip", "model-a", 0, nil, model.ChannelSelectionOptions{
		ObserveRouting: func(decision model.ChannelRoutingDecision) { selected = decision },
	})
	require.NoError(t, err)
	require.NotNil(t, channel)
	require.Positive(t, selected.SelectedAtMs)
	require.NotEmpty(t, selected.Distribution)
	event := model.NewChannelMonitorEvent(channel.Id, model.ChannelMonitorEventSourceBusiness, model.ChannelMonitorEventOutcomeSuccess, common.GetTimestamp())
	event.GroupName, event.ModelName, event.RequestDispatched, event.Routing = "vip", "model-a", true, &selected
	require.NoError(t, projectChannelSmartScheduleTestEvent(event))
	for _, testCase := range []struct {
		name        string
		metricsFail bool
		retries     int
	}{
		{name: "first_dispatch"},
		{name: "next_refresh_sees_retry", retries: 1},
		{name: "redis_failure_preserves_routes", metricsFail: true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			c, recorder := newChannelMonitorControllerContext(t, http.MethodGet, "/api/channel_monitor/schedule", nil)
			if testCase.retries > 0 {
				require.NoError(t, projectChannelSmartScheduleMetricEventForTest(9481, "vip", "model-a", now-3, true, nil, nil, nil, true))
			}
			if testCase.metricsFail {
				getChannelMonitorSmartScheduleRoutes(c, func(_ context.Context, _ []model.ChannelSmartScheduleRoute,
					_ map[string]channelSmartSchedulePolicy, _, _ int64,
				) (map[channelSmartScheduleRouteKey]channelSmartScheduleRealtimeRouteMetrics, error) {
					return nil, errors.New("test redis unavailable")
				})
			} else {
				GetChannelMonitorSmartScheduleRoutes(c)
			}
			require.Equal(t, http.StatusOK, recorder.Code)
			var response struct {
				Success bool           `json:"success"`
				Data    map[string]any `json:"data"`
			}
			require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
			assert.True(t, response.Success)
			routes, ok := response.Data["routes"].([]any)
			require.True(t, ok)
			require.Len(t, routes, 1)
			route, ok := routes[0].(map[string]any)
			require.True(t, ok)
			assert.Contains(t, response.Data, "route_snapshot")
			if testCase.metricsFail {
				assert.NotContains(t, route, "recent_traffic")
				assert.NotContains(t, route, "current_traffic")
				assert.Equal(t, "实时请求统计暂不可用", response.Data["metrics_error"])
				assert.Empty(t, response.Data["business_performance_items"])
			} else {
				assert.Empty(t, response.Data["metrics_error"])
				metrics, ok := response.Data["business_performance_items"].([]any)
				require.True(t, ok)
				require.Len(t, metrics, 1)
				metric, ok := metrics[0].(map[string]any)
				require.True(t, ok)
				assert.EqualValues(t, 2+testCase.retries, metric["sample_count"])
				traffic, ok := route["recent_traffic"].(map[string]any)
				require.True(t, ok)
				assert.EqualValues(t, 2, traffic["first_count"])
				assert.EqualValues(t, testCase.retries, traffic["retry_count"])
				current, ok := route["current_traffic"].(map[string]any)
				require.True(t, ok)
				assert.EqualValues(t, 1, current["first_count"])
				assert.NotContains(t, current, "retry_count")
			}
		})
	}
}

func TestSmartScheduleMetricsRetainHealthyRouteOnBrokenWindow(t *testing.T) {
	db := setupChannelMonitorControllerTestDB(t)
	policy := channelSmartScheduleTestGroupPolicy("vip", channelMonitorSmartScheduleStrategyFirstToken, true,
		channelMonitorSmartScheduleApplyWeight, []string{"model-a"}, 1, 90, 30)
	usePersistedChannelMonitorOptions(t, db, map[string]string{
		channelMonitorSmartScheduleEnabledOption:       "true",
		channelMonitorSmartScheduleGroupPoliciesOption: channelSmartScheduleTestGroupPoliciesJSON(t, policy),
	})
	for _, id := range []int{1, 2} {
		require.NoError(t, db.Create(&model.Channel{Id: id, Name: "test", Group: "vip", Models: "model-a", Status: common.ChannelStatusEnabled}).Error)
		require.NoError(t, db.Create(&model.Ability{ChannelId: id, Group: "vip", Model: "model-a", Enabled: true, Weight: 100}).Error)
		require.NoError(t, db.Create(&model.ChannelSmartScheduleRouteState{ChannelId: id, GroupName: "vip", ModelName: "model-a", ParticipationSet: true}).Error)
	}
	firstToken := 123.0
	require.NoError(t, projectChannelSmartScheduleMetricEventForTest(1, "vip", "model-a", common.GetTimestamp()-5, true, &firstToken, nil, nil, false))
	require.NoError(t, common.RDB.Set(t.Context(), service.ChannelMonitorRedisRouteHealthWindowKey(2, "model-a"), "wrong type", 0).Err())
	c, recorder := newChannelMonitorControllerContext(t, http.MethodGet, "/api/channel_monitor/schedule", nil)
	GetChannelMonitorSmartScheduleRoutes(c)
	var response struct {
		Success bool
		Data    struct {
			Routes       []channelSmartScheduleRouteResponse
			MetricsError string                                       `json:"metrics_error"`
			Coverage     channelSmartScheduleMetricCoverageResponse   `json:"metric_coverage"`
			Degraded     bool                                         `json:"realtime_degraded"`
			Available    bool                                         `json:"performance_metrics_available"`
			Performance  []model.ChannelMonitorRoutePerformanceMetric `json:"performance_items"`
			Samples      []channelSmartScheduleSampleItem             `json:"sample_items"`
		}
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	require.True(t, response.Success)
	data := response.Data
	assert.True(t, data.Degraded)
	assert.True(t, data.Available)
	assert.Empty(t, data.MetricsError)
	assert.False(t, data.Coverage.PerformanceWindowComplete)
	assert.False(t, data.Coverage.StabilityWindowComplete)
	require.Len(t, data.Performance, 1)
	assert.Equal(t, 1, data.Performance[0].ChannelId)
	require.Len(t, data.Samples, 1)
	assert.Equal(t, 1, data.Samples[0].ChannelId)
	require.Len(t, data.Routes, 2)
	for _, route := range data.Routes {
		if route.ChannelId == 1 {
			assert.False(t, route.MetricsUnavailable)
			require.NotNil(t, route.RecentTraffic)
			assert.Equal(t, 1, route.RecentTraffic.FirstCount)
		} else {
			assert.True(t, route.MetricsUnavailable)
			assert.Nil(t, route.RecentTraffic)
			assert.Nil(t, route.CurrentWindowScoreDetails)
		}
	}
}

func TestSmartScheduleModifiedModelCountsOnlyMatchedRoute(t *testing.T) {
	setupChannelMonitorControllerTestDB(t)
	const base = "qwen3-max"
	const modified = "qwen3-max@thinking:on@temperature:0.2"
	now := common.GetTimestamp()
	routes := []model.ChannelSmartScheduleRoute{
		{ChannelId: 1, Group: "vip", Model: base},
		{ChannelId: 1, Group: "vip", Model: modified},
	}
	event := model.NewChannelMonitorEvent(1, model.ChannelMonitorEventSourceBusiness, model.ChannelMonitorEventOutcomeSuccess, now-1)
	event.GroupName, event.ModelName = "vip", modified
	event.RequestDispatched, event.SchedulingEligible = true, true
	event.Routing = &model.ChannelRoutingDecision{Source: "smart_schedule", ChannelID: 1, Group: "vip", Model: base}
	require.NoError(t, projectChannelSmartScheduleTestEvent(event))
	views, err := channelSmartScheduleRealtimeRouteMetricViews(t.Context(), routes,
		map[string]channelSmartSchedulePolicy{"vip": {}}, now-600, now)
	require.NoError(t, err)
	matched := views[channelSmartScheduleRouteKey{1, "vip", base}]
	require.NotNil(t, matched.recentTraffic)
	assert.Equal(t, 1, matched.recentTraffic.FirstCount)
	require.NotNil(t, matched.performance)
	assert.Equal(t, 1, matched.performance.SampleCount)
	unused := views[channelSmartScheduleRouteKey{1, "vip", modified}]
	require.NotNil(t, unused.recentTraffic)
	assert.Zero(t, unused.recentTraffic.FirstCount)
	assert.Nil(t, unused.performance)
}

func TestSmartScheduleSharedWindowsKeepPerGroupBoundariesAndWeightedTPS(t *testing.T) {
	setupChannelMonitorControllerTestDB(t)
	now := common.GetTimestamp()
	routes := []model.ChannelSmartScheduleRoute{
		{ChannelId: 1, Group: "short", Model: "model-a"},
		{ChannelId: 1, Group: "long", Model: "model-a"},
	}
	routes[0].SharedSamples.ObservationSince = now - 60
	policies := map[string]channelSmartSchedulePolicy{
		"short": {StabilityWindowMinutes: 1, StabilityEnabled: true},
		"long":  {StabilityWindowMinutes: 5, StabilityEnabled: true},
	}
	for _, tc := range []struct {
		age, tokens int64
		tps         float64
	}{
		{120, 10, 10}, {10, 90, 30},
	} {
		event := model.NewChannelMonitorEvent(1, model.ChannelMonitorEventSourceBusiness, model.ChannelMonitorEventOutcomeSuccess, now-tc.age)
		event.GroupName, event.ModelName = "long", "model-a"
		event.RequestDispatched, event.SchedulingEligible = true, true
		event.CompletionTokens, event.TPS = &tc.tokens, &tc.tps
		require.NoError(t, projectChannelSmartScheduleTestEvent(event))
	}
	probe := model.NewChannelMonitorEvent(1, model.ChannelMonitorEventSourceSmartProbe, model.ChannelMonitorEventOutcomeSuccess, now-90)
	probe.ModelName, probe.RequestDispatched, probe.SchedulingEligible = "model-a", true, true
	require.NoError(t, projectChannelSmartScheduleTestEvent(probe))
	views, err := channelSmartScheduleRealtimeRouteMetricViews(t.Context(), routes, policies, now-300, now)
	require.NoError(t, err)
	for _, tc := range []struct {
		group   string
		samples int64
		tps     float64
	}{
		{"short", 0, 30}, {"long", 1, 25},
	} {
		view := views[channelSmartScheduleRouteKey{1, tc.group, "model-a"}]
		payload, err := common.Marshal(view.sampleItem)
		require.NoError(t, err)
		var item struct {
			Group string `json:"group"`
		}
		require.NoError(t, common.Unmarshal(payload, &item))
		assert.Equal(t, tc.group, item.Group)
		assert.Equal(t, tc.samples, view.sampleItem.StabilityWindow.SampleCount)
		require.NotNil(t, view.businessPerformance)
		require.NotNil(t, view.businessPerformance.AverageTPS)
		assert.Equal(t, tc.tps, *view.businessPerformance.AverageTPS)
	}
}

func TestSmartScheduleClearingProtectionResetsScoresButKeepsBusinessTraffic(t *testing.T) {
	db := setupChannelMonitorControllerTestDB(t)
	common.MemoryCacheEnabled = true
	now := common.GetTimestamp()
	priority := int64(90)
	require.NoError(t, db.Create(&model.Channel{Id: 1, Group: "vip", Models: "model-a", Name: "restored", Status: common.ChannelStatusEnabled, Priority: &priority}).Error)
	require.NoError(t, db.Create(&model.Ability{ChannelId: 1, Group: "vip", Model: "model-a", Enabled: true, Priority: &priority, Weight: 100}).Error)
	require.NoError(t, db.Create(&model.ChannelSmartScheduleRouteState{
		ChannelId: 1, GroupName: "vip", ModelName: "model-a", StabilityState: model.ChannelSmartScheduleStabilityDegraded,
		StabilitySavedWeight: 100, StabilitySavedPriority: 90, ParticipationSet: true,
	}).Error)
	require.NoError(t, projectChannelSmartScheduleMetricEventForTest(1, "vip", "model-a", now-60, false, nil, nil, nil, false))
	cleared, err := model.ClearChannelSmartScheduleRouteStability(1, "vip", "model-a", 90, 100)
	require.NoError(t, err)
	require.True(t, cleared.Cleared)
	model.InitChannelCache()
	require.NoError(t, projectChannelSmartScheduleMetricEventForTest(1, "vip", "model-a", cleared.ObservationSince, true, nil, nil, nil, false))
	ctx := t.Context()
	rows, err := model.GetChannelSmartScheduleRoutesWithContext(ctx)
	require.NoError(t, err)
	routes, _, status, err := model.GetChannelSmartScheduleMonitorRuntimeSnapshot(ctx, rows)
	require.NoError(t, err)
	require.True(t, status.Available)
	views, err := channelSmartScheduleRealtimeRouteMetricViews(ctx, routes,
		map[string]channelSmartSchedulePolicy{"vip": {StabilityWindowMinutes: 5, StabilityEnabled: true}}, now-600, cleared.ObservationSince)
	require.NoError(t, err)
	view := views[channelSmartScheduleRouteKey{1, "vip", "model-a"}]
	require.NotNil(t, view.recentTraffic)
	assert.Equal(t, 2, view.recentTraffic.FirstCount)
	require.NotNil(t, view.performance)
	assert.Equal(t, 1, view.performance.SampleCount)
	require.NotNil(t, view.stability)
	assert.Equal(t, int64(1), view.stability.SuccessCount)
}

func TestGetChannelMonitorSmartScheduleRoutesScoresCostWithoutPerformance(t *testing.T) {
	db := setupChannelMonitorControllerTestDB(t)
	policy := channelSmartScheduleTestGroupPolicy("default", channelMonitorSmartScheduleStrategySmart, false,
		channelMonitorSmartScheduleApplyWeight, []string{"model-a"}, 1, 90, 30)
	policy.Scoring.Smart = channelSmartScheduleMetricPercentages{CostRatioPercent: 100}
	usePersistedChannelMonitorOptions(t, db, map[string]string{
		channelMonitorSmartScheduleEnabledOption:       "true",
		channelMonitorSmartScheduleGroupPoliciesOption: channelSmartScheduleTestGroupPoliciesJSON(t, policy),
		"GroupRatio": `{"default":1}`,
	})
	for i, cost := range []float64{0.1, 0.2} {
		id := i + 1
		require.NoError(t, db.Create(&model.Channel{Id: id, Group: "default", Models: "model-a", Name: "example", Status: common.ChannelStatusEnabled}).Error)
		require.NoError(t, db.Create(&model.Ability{ChannelId: id, Group: "default", Model: "model-a", Enabled: true, Weight: 100}).Error)
		require.NoError(t, db.Create(&model.ChannelRatioMonitor{ChannelId: id, Ratio: cost, UpdatedTime: common.GetTimestamp()}).Error)
		require.NoError(t, db.Create(&model.ChannelSmartScheduleRouteState{ChannelId: id, GroupName: "default", ModelName: "model-a", ParticipationSet: true}).Error)
	}
	for _, unavailable := range []bool{false, true} {
		c, recorder := newChannelMonitorControllerContext(t, http.MethodGet, "/api/channel_monitor/schedule", nil)
		loader := channelSmartScheduleRealtimeRouteMetricViews
		if unavailable {
			loader = func(context.Context, []model.ChannelSmartScheduleRoute, map[string]channelSmartSchedulePolicy, int64, int64) (map[channelSmartScheduleRouteKey]channelSmartScheduleRealtimeRouteMetrics, error) {
				return nil, errors.New("test redis unavailable")
			}
		}
		getChannelMonitorSmartScheduleRoutes(c, loader)
		var response struct {
			Success bool
			Data    struct {
				Routes       []channelSmartScheduleRouteResponse
				MetricsError string `json:"metrics_error"`
			}
		}
		require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
		require.True(t, response.Success)
		require.Len(t, response.Data.Routes, 2)
		assert.Equal(t, unavailable, response.Data.MetricsError != "")
		for index, route := range response.Data.Routes {
			require.NotNil(t, route.CurrentWindowScore)
			assert.Equal(t, []float64{1, 0}[index], *route.CurrentWindowScore)
			require.NotNil(t, route.CurrentWindowScoreDetails)
			assert.Equal(t, 1, route.CurrentWindowScoreDetails.Decision.RawWinnerChannelId)
		}
	}
}

func TestSmartScheduleRecentTrafficSeparatesPoolsAndAttempts(t *testing.T) {
	const now int64 = 1000
	const wildcard = "gpt-4o-gizmo-*"
	const exact = "gpt-4o-gizmo-a"
	routes := []model.ChannelSmartScheduleRoute{
		{ChannelId: 1, Group: "vip", Model: wildcard},
		{ChannelId: 1, Group: "vip", Model: exact},
		{ChannelId: 1, Group: "other", Model: exact},
		{ChannelId: 2, Group: "vip", Model: exact},
	}
	first := service.ChannelMonitorRedisRouteHealthSample{
		Source: model.ChannelMonitorEventSourceBusiness, RequestDispatched: true,
		GroupName: "vip", RequestModel: exact, OccurredAt: now - 299,
	}
	retry, fallback, summary, probe, local, old, future, other := first, first, first, first, first, first, first, first
	retry.IsRetryAttempt, retry.OccurredAt = true, now
	fallback.Routing = &model.ChannelRoutingDecision{Group: "vip", Model: wildcard, Source: "smart_schedule"}
	summary.FinalRetrySummary = true
	probe.Source = model.ChannelMonitorEventSourceManualTest
	local.RequestDispatched = false
	old.OccurredAt, future.OccurredAt = now-301, now+1
	other.GroupName = "other"
	other.Routing = &model.ChannelRoutingDecision{AttemptNumber: 2, Retry: true}
	batch := service.ChannelMonitorRedisRouteHealthWindowBatch{
		CoverageStart: 100, ProjectionStartedAt: 100,
		Windows: map[service.ChannelMonitorRedisRouteHealthRouteKey]service.ChannelMonitorRedisRouteHealthWindow{
			{ChannelID: 1, ModelName: wildcard}: {
				Snapshot: service.ChannelMonitorRedisRouteHealthSnapshot{CoverageStart: now - 120},
				Samples:  []service.ChannelMonitorRedisRouteHealthSample{first, retry, fallback, summary, probe, local, old, future, other},
			},
		},
	}
	traffic := channelSmartScheduleRecentTrafficByRoute(routes, batch, now)
	assert.Equal(t, &channelSmartScheduleRecentTraffic{FirstCount: 1, RetryCount: 1, LastRequestAt: now}, traffic[channelSmartScheduleRouteKey{1, "vip", exact}])
	assert.Equal(t, &channelSmartScheduleRecentTraffic{FirstCount: 1, LastRequestAt: now - 299}, traffic[channelSmartScheduleRouteKey{1, "vip", wildcard}])
	assert.Equal(t, &channelSmartScheduleRecentTraffic{RetryCount: 1, LastRequestAt: now - 299}, traffic[channelSmartScheduleRouteKey{1, "other", exact}])
	assert.Equal(t, &channelSmartScheduleRecentTraffic{Complete: true}, traffic[channelSmartScheduleRouteKey{2, "vip", exact}])
}

func TestSmartScheduleCurrentTrafficUsesSelectionTimeAcrossChannelWindows(t *testing.T) {
	setupChannelMonitorControllerTestDB(t)
	now := common.GetTimestamp()
	changed := (now-100)*1000 + 500
	window := model.ChannelSmartScheduleTrafficWindow{Distribution: "xb", SinceMs: changed}
	routes := []model.ChannelSmartScheduleRoute{
		{ChannelId: 6, Group: "vip", Model: "model-a", TrafficWindow: window},
		{ChannelId: 59, Group: "vip", Model: "model-a", TrafficWindow: window},
	}
	for _, tc := range []struct {
		id           int
		at           int64
		distribution string
		revision     int64
		retry        bool
	}{
		{59, changed - 1, "co-bt", 1, false}, // finished after the change
		{6, changed - 1, "xb", 1, false},     // same allocation in an earlier interval
		{6, changed, "xb", 2, false},
		{6, changed + 8000, "xb", 3, false}, // score-only refresh
		{59, changed + 12000, "xb", 3, true},
		{59, 0, "", 0, false},                 // legacy sample
		{59, changed + 18000, "xb", 4, false}, // request-specific fallback
	} {
		event := model.NewChannelMonitorEvent(tc.id, model.ChannelMonitorEventSourceBusiness, model.ChannelMonitorEventOutcomeSuccess, now-1)
		event.GroupName, event.ModelName = "vip", "model-a"
		event.SchedulingEligible, event.RequestDispatched = true, true
		event.Routing = &model.ChannelRoutingDecision{Source: "smart_schedule", Group: "vip", Model: "model-a",
			SelectedAtMs: tc.at, Distribution: tc.distribution, SnapshotRevision: tc.revision, Retry: tc.retry}
		require.NoError(t, projectChannelSmartScheduleTestEvent(event))
	}
	policies := map[string]channelSmartSchedulePolicy{"vip": {}}
	views, err := channelSmartScheduleRealtimeRouteMetricViews(t.Context(), routes, policies, now-300, now)
	require.NoError(t, err)
	primary := views[channelSmartScheduleRouteKey{6, "vip", "model-a"}].recentTraffic
	backup := views[channelSmartScheduleRouteKey{59, "vip", "model-a"}].recentTraffic
	require.NotNil(t, primary)
	require.NotNil(t, backup)
	require.NotNil(t, primary.current)
	require.NotNil(t, backup.current)
	assert.Equal(t, 3, primary.FirstCount)
	assert.Equal(t, 3, backup.FirstCount)
	assert.Equal(t, 1, backup.RetryCount)
	assert.Equal(t, 2, primary.current.FirstCount)
	assert.Equal(t, 1, backup.current.FirstCount)
	assert.Equal(t, changed/1000, primary.current.WindowStart)
	assert.Equal(t, primary.current.WindowStart, backup.current.WindowStart)

	// A temporary change observed on another channel also bounds the current
	// interval when the original distribution returns before the next refresh.
	event := model.NewChannelMonitorEvent(59, model.ChannelMonitorEventSourceBusiness, model.ChannelMonitorEventOutcomeSuccess, now)
	event.GroupName, event.ModelName, event.RequestDispatched = "vip", "model-a", true
	event.Routing = &model.ChannelRoutingDecision{Group: "vip", Model: "model-a", SelectedAtMs: changed + 15000, Distribution: "co-bt"}
	require.NoError(t, projectChannelSmartScheduleTestEvent(event))
	views, err = channelSmartScheduleRealtimeRouteMetricViews(t.Context(), routes, policies, now-300, now)
	require.NoError(t, err)
	assert.Zero(t, views[channelSmartScheduleRouteKey{6, "vip", "model-a"}].recentTraffic.current.FirstCount)
	assert.Equal(t, 1, views[channelSmartScheduleRouteKey{59, "vip", "model-a"}].recentTraffic.current.FirstCount)
}
