package model

import (
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSmartScheduleAutomaticRecoveryTraffic(t *testing.T) {
	rows := useSmartScheduleRoutingConsistencyFixture(t)
	cache := channelSmartScheduleRouteCache["vip"]["model-a"]
	cache[0].weight, cache[1].weight = 70, 30
	cache[2].priority, cache[2].weight = 0, 10
	cache[2].stabilityState, cache[2].stabilityReleaseMaxPromptTokens = ChannelSmartScheduleStabilityProbing, 100
	views, err := GetChannelSmartScheduleRouteRuntimeViewsWithContext(t.Context(), rows)
	require.NoError(t, err)
	a := views[channelSmartScheduleRouteKey(9451, "vip", "model-a")]
	b := views[channelSmartScheduleRouteKey(9452, "vip", "model-a")]
	trial := views[channelSmartScheduleRouteKey(9453, "vip", "model-a")]
	assert.Equal(t, a.Priority, trial.Priority)
	assert.Positive(t, trial.Weight)
	assert.Equal(t, 99*trial.Weight, a.Weight+b.Weight)
	assert.Equal(t, 3*a.Weight, 7*b.Weight)
	windows := buildChannelSmartScheduleTrafficWindows(channelSmartScheduleRouteCache, logicalChannelRuntimeCache, nil, nil, time.Now().UnixMilli())
	assert.Equal(t, trial.TrafficWindow.Distribution, windows["vip"]["model-a"].Distribution)
	assert.Zero(t, cache[2].priority)
	assert.Equal(t, uint(10), cache[2].weight)
	assert.Equal(t, ChannelSmartScheduleAffinityTemporarilyUnavailable, ChannelSmartScheduleAffinityEligibility("vip", "model-a", 9453, ""))

	// Two releases share the same budget. A request over one trial's limit
	// can still use the other, without changing the published distribution.
	cache[1] = cache[2]
	cache[1].channelId, cache[1].stabilityReleaseMaxPromptTokens = 9452, 200
	policy := currentChannelSmartScheduleTrafficPolicy()
	for _, tc := range []struct{ tokens, eligible int }{{100, 3}, {101, 2}, {201, 1}} {
		options := ChannelSelectionOptions{EstimatedPromptTokens: tc.tokens}
		selected := prepareChannelSmartScheduleCachedRoutes(cache, "vip", "model-a", "model-a", "", options, policy, false, true)
		require.Len(t, selected, tc.eligible)
		assert.Equal(t, 9451, selected[0].channelId)
		if tc.eligible > 1 {
			assert.Equal(t, 9452, selected[1].channelId)
			assert.Equal(t, uint(99*(tc.eligible-1))*selected[1].weight, selected[0].weight)
			for _, probe := range selected[1:] {
				assert.Equal(t, selected[0].priority, probe.priority)
				assert.Equal(t, selected[1].weight, probe.weight)
			}
		}
	}

	cache[1] = channelSmartScheduleCachedRoute{channelId: 9452, priority: 100, participates: true}
	assert.Equal(t, ChannelSmartScheduleAffinityTemporarilyUnavailable, ChannelSmartScheduleAffinityEligibility("vip", "model-a", 9452, ""))
	cache[0].weight = 0
	assert.Equal(t, ChannelSmartScheduleAffinityEligible, ChannelSmartScheduleAffinityEligibility("vip", "model-a", 9452, ""))
	cache[0].weight, cache[1].weight = ^uint(0), 1
	assert.Equal(t, ChannelSmartScheduleAffinityEligible, ChannelSmartScheduleAffinityEligibility("vip", "model-a", 9452, ""))
	_, err = GetRandomSatisfiedChannel("vip", "model-a", 0, nil)
	require.NoError(t, err)

	cache[0].manualPrimaryUntil = common.GetTimestamp() + 60
	cache[0].weight, cache[1].priority = 100, 50
	views, err = GetChannelSmartScheduleRouteRuntimeViewsWithContext(t.Context(), rows)
	require.NoError(t, err)
	assert.Less(t, views[channelSmartScheduleRouteKey(9453, "vip", "model-a")].Priority,
		views[channelSmartScheduleRouteKey(9451, "vip", "model-a")].Priority)

	cache[0].manualPrimaryUntil = 0
	cache[1].priority, cache[1].weight, cache[1].stabilityState = 0, 0, ChannelSmartScheduleStabilityDegraded
	retried, err := GetRandomSatisfiedChannel("vip", "model-a", 1, nil)
	require.NoError(t, err)
	require.NotNil(t, retried)
	assert.Equal(t, 9453, retried.Id, "the trial still outranks a degraded route in its retry layer")
}

func TestSmartScheduleMonitorFixedOrderFollowsSelectionAndTrafficWindow(t *testing.T) {
	routes := useSmartScheduleRoutingConsistencyFixture(t)
	useChannelSmartScheduleTrafficPolicy(t, true, `[{"group":"vip","models":["model-a"],"fixed_order":{"mode":"manual","channel_ids":[9453,9452],"allow_fallback":false}}]`)
	original, monitor := channelSmartScheduleLocalSnapshotMetadataCache, channelSmartScheduleMonitorReadCache
	channelSmartScheduleLocalSnapshotMetadataCache = nil
	t.Cleanup(func() {
		channelSmartScheduleLocalSnapshotMetadataCache, channelSmartScheduleMonitorReadCache = original, monitor
	})
	keyA := channelSmartScheduleRouteKey(9453, "vip", "model-a")
	keyB := channelSmartScheduleRouteKey(9452, "vip", "model-a")
	keyOther := channelSmartScheduleRouteKey(9451, "vip", "model-a")
	now := time.Now().UnixMilli()
	routes[0].State.ManualPrimaryUntil = now/1000 + 3600
	channelSmartScheduleRouteCache["vip"]["model-a"][0].manualPrimaryUntil = routes[0].State.ManualPrimaryUntil
	markLocalChannelSmartScheduleRouteSnapshot(now - 1000)
	views, err := GetChannelSmartScheduleRouteRuntimeViewsWithContext(t.Context(), routes)
	require.NoError(t, err)
	require.NotNil(t, views[keyA].FixedOrder)
	require.NotNil(t, views[keyB].FixedOrder)
	require.NotNil(t, views[keyOther].FixedOrder)
	assert.Equal(t, 1, views[keyA].FixedOrder.Rank)
	assert.True(t, views[keyA].FixedOrder.Active)
	assert.Equal(t, 2, views[keyB].FixedOrder.Rank)
	assert.True(t, views[keyB].FixedOrder.Next)
	assert.False(t, views[keyOther].FixedOrder.Eligible)
	require.NotNil(t, views[keyOther].State)
	assert.Zero(t, views[keyOther].State.ManualPrimaryUntil)
	assert.Positive(t, routes[0].State.ManualPrimaryUntil)
	before := views[keyA].TrafficWindow
	require.NotEmpty(t, before.Distribution)

	// A single request changing channel must not move the pool's traffic boundary.
	var decision ChannelRoutingDecision
	options := ChannelSelectionOptions{
		ExcludedChannelIds: []int{9453},
		ObserveRouting:     func(d ChannelRoutingDecision) { decision = d },
	}
	ch, err := GetRandomSatisfiedChannel("vip", "model-a", 0, nil, options)
	require.NoError(t, err)
	require.NotNil(t, ch)
	assert.Equal(t, 9452, ch.Id)
	assert.Equal(t, before.Distribution, decision.Distribution)

	// A different group's protection must not move this pool's primary.
	cooldowns := map[ChannelSmartSchedulePoolKey][]int{{Group: "other", Model: "model-a"}: {9453}}
	views, err = GetChannelSmartScheduleRouteRuntimeViewsWithContext(t.Context(), routes, cooldowns)
	require.NoError(t, err)
	require.NotNil(t, views[keyA].FixedOrder)
	assert.True(t, views[keyA].FixedOrder.Active)
	assert.Equal(t, before.Distribution, views[keyA].TrafficWindow.Distribution)

	// A pool-wide cooldown changes both the prediction and the observed decision.
	options.CooldownChannelIDs = []int{9453}
	_, err = GetRandomSatisfiedChannel("vip", "model-a", 0, nil, options)
	require.NoError(t, err)
	cooldowns[ChannelSmartSchedulePoolKey{Group: "vip", Model: "model-a"}] = options.CooldownChannelIDs
	views, err = GetChannelSmartScheduleRouteRuntimeViewsWithContext(t.Context(), routes, cooldowns)
	require.NoError(t, err)
	assert.False(t, views[keyA].FixedOrder.Eligible)
	assert.NotEmpty(t, views[keyA].FixedOrder.Reason)
	assert.True(t, views[keyB].FixedOrder.Active)
	assert.NotEqual(t, before.Distribution, decision.Distribution)
	assert.Equal(t, views[keyB].TrafficWindow.Distribution, decision.Distribution)

	// Neither an unavailable fixed channel nor an unlisted high-priority route
	// may be advertised when the remaining fixed channel is degraded.
	channelsIDM[9453].Status = common.ChannelStatusManuallyDisabled
	channelSmartScheduleRouteCache["vip"]["model-a"][1].stabilityState = ChannelSmartScheduleStabilityDegraded
	views, err = GetChannelSmartScheduleRouteRuntimeViewsWithContext(t.Context(), routes)
	require.NoError(t, err)
	assert.False(t, views[keyA].FixedOrder.Active)
	assert.Equal(t, 1, views[keyA].FixedOrder.Rank)
	assert.True(t, views[keyB].DegradedFallback)
	assert.True(t, views[keyB].FixedOrder.Active)
	assert.Equal(t, 2, views[keyB].FixedOrder.Rank)
	assert.False(t, views[keyOther].FixedOrder.Eligible)
}

func TestSmartScheduleMonitorFixedOrderFollowsLogicalMemberWeights(t *testing.T) {
	rows := useSmartScheduleRoutingConsistencyFixture(t)
	useChannelSmartScheduleTrafficPolicy(t, true, `[{"group":"vip","models":[],"fixed_order":{"mode":"manual","channel_ids":[9453,9451]}}]`)
	for _, id := range []int{9451, 9452} {
		logicalChannelRuntimeCache.Channels[id] = LogicalChannelIdentity{ChannelID: id, LogicalChannelID: 9450, Revision: 2}
	}
	logicalChannelRuntimeCache.Groups[9450] = LogicalChannelGroupSnapshot{
		LogicalChannelID: 9450, Revision: 2, Status: ChannelLogicalGroupStatusEnabled,
		Members: []LogicalChannelMemberSnapshot{{ChannelID: 9451, Weight: 0}, {ChannelID: 9452, Weight: 3}},
	}
	cache := channelSmartScheduleRouteCache["vip"]["model-a"]
	for _, state := range []string{"", ChannelSmartScheduleStabilityDegraded} {
		cache[2].stabilityState = state
		views, err := GetChannelSmartScheduleRouteRuntimeViewsWithContext(t.Context(), rows)
		require.NoError(t, err)
		zero := views[channelSmartScheduleRouteKey(9451, "vip", "model-a")]
		positive := views[channelSmartScheduleRouteKey(9452, "vip", "model-a")]
		require.NotNil(t, zero.FixedOrder)
		require.NotNil(t, positive.FixedOrder)
		assert.Equal(t, 2, zero.FixedOrder.Rank)
		assert.Equal(t, positive.LogicalChannelId, zero.LogicalChannelId)
		assert.Equal(t, []int{9451, 9452}, zero.LogicalMemberIds)
		assert.False(t, zero.FixedOrder.Eligible)
		assert.False(t, zero.FixedOrder.Active)
		assert.False(t, zero.FixedOrder.Next)
		assert.True(t, positive.FixedOrder.Eligible)
		assert.Equal(t, state != "", positive.FixedOrder.Active)
		assert.Equal(t, state == "", positive.FixedOrder.Next)
	}

	// Filtering out the only positive member leaves an all-zero group.
	views, err := GetChannelSmartScheduleRouteRuntimeViewsWithContext(t.Context(), rows, map[ChannelSmartSchedulePoolKey][]int{
		{Group: "vip", Model: "model-a"}: {9452},
	})
	require.NoError(t, err)
	only := views[channelSmartScheduleRouteKey(9451, "vip", "model-a")].FixedOrder
	require.NotNil(t, only)
	assert.True(t, only.Eligible)
	assert.True(t, only.Active)
}

func TestSmartScheduleMonitorFixedOrderIdentifiesListedMemberAcrossModels(t *testing.T) {
	rows := useSmartScheduleRoutingConsistencyFixture(t)
	useChannelSmartScheduleTrafficPolicy(t, true, `[{
		"group":"vip","models":[],
		"fixed_order":{"mode":"manual","channel_ids":[9451]},
		"model_fixed_orders":{"model-b":{"mode":"manual","channel_ids":[9453]}}
	}]`)
	for _, id := range []int{9451, 9452, 9453} {
		logicalChannelRuntimeCache.Channels[id] = LogicalChannelIdentity{ChannelID: id, LogicalChannelID: 9450, Revision: 2}
	}
	logicalChannelRuntimeCache.Groups[9450] = LogicalChannelGroupSnapshot{
		LogicalChannelID: 9450, Revision: 2, Status: ChannelLogicalGroupStatusEnabled,
		Members: []LogicalChannelMemberSnapshot{{ChannelID: 9451, Weight: 1}, {ChannelID: 9452, Weight: 1}, {ChannelID: 9453, Weight: 1}},
	}
	// The group default is paused. The model override names a disabled
	// member with no route for model-b. Both pools actually serve via 9452.
	cache := channelSmartScheduleRouteCache["vip"]
	cache["model-a"][0].trafficPausedUntil = common.GetTimestamp() + 3600
	channelsIDM[9453].Status = common.ChannelStatusManuallyDisabled
	cache["model-b"] = []channelSmartScheduleCachedRoute{cache["model-a"][1]}
	second := rows[1]
	second.Model, second.State.ModelName = "model-b", "model-b"
	views, err := GetChannelSmartScheduleRouteRuntimeViewsWithContext(t.Context(), append(rows, second))
	require.NoError(t, err)
	cases := []struct {
		model  string
		listed int
	}{{"model-a", 9451}, {"model-b", 9453}}
	for _, tc := range cases {
		view := views[channelSmartScheduleRouteKey(9452, "vip", tc.model)]
		require.NotNil(t, view.FixedOrder)
		assert.True(t, view.FixedOrder.Active)
		assert.Equal(t, 1, view.FixedOrder.Rank)
		assert.Equal(t, []int{9452}, view.LogicalMemberIds)
		data, err := common.Marshal(view.FixedOrder)
		require.NoError(t, err)
		var order struct {
			RankChannelID int `json:"rank_channel_id"`
		}
		require.NoError(t, common.Unmarshal(data, &order))
		assert.Equal(t, tc.listed, order.RankChannelID, tc.model)
	}

	// An unavailable member still identifies its inherited position in the editor.
	cache["model-b"][0].trafficPausedUntil = common.GetTimestamp() + 3600
	cache["model-a"][1].participates = false
	views, err = GetChannelSmartScheduleRouteRuntimeViewsWithContext(t.Context(), append(rows, second))
	require.NoError(t, err)
	for _, tc := range cases {
		view := views[channelSmartScheduleRouteKey(9452, "vip", tc.model)]
		require.NotNil(t, view.FixedOrder)
		assert.False(t, view.FixedOrder.Eligible)
		assert.False(t, view.FixedOrder.Active)
		assert.Zero(t, view.LogicalChannelId)
		assert.Equal(t, int64(9450), view.OrderLogicalChannelId)
		assert.Equal(t, tc.listed, view.FixedOrder.RankChannelID, tc.model)
	}
}

func TestSmartScheduleMonitorFixedOrderKeepsBackupAfterRedisReloadWhenFailbackDisabled(t *testing.T) {
	db, _, _ := setupChannelSmartScheduleRedisSnapshotTest(t)
	useChannelSmartScheduleTrafficPolicy(t, true, `[{"group":"vip","models":["model-a"],"fixed_order":{"mode":"manual","channel_ids":[9701,9702],"auto_failback":false}}]`)
	require.NoError(t, db.Create(&Channel{
		Id: 9702, Name: "备用渠道", Status: common.ChannelStatusEnabled, Group: "vip", Models: "model-a",
	}).Error)
	require.NoError(t, db.Create(&Ability{ChannelId: 9702, Group: "vip", Model: "model-a", Enabled: true, Weight: 100}).Error)
	require.NoError(t, db.Create(&ChannelSmartScheduleRouteState{
		ChannelId: 9702, GroupName: "vip", ModelName: "model-a", ParticipationSet: true,
	}).Error)
	seedChannelSmartScheduleRedisSnapshotTest(t, db) // 9701 is still probing.
	ctx := t.Context()
	require.NoError(t, publishChannelSmartScheduleRouteSnapshot(ctx))
	require.NoError(t, db.Model(&ChannelSmartScheduleRouteState{}).Where("channel_id = ?", 9701).
		Updates(map[string]any{"stability_state": "", "stability_since": 0, "stability_release_max_prompt_tokens": 0}).Error)
	require.NoError(t, publishChannelSmartScheduleRouteSnapshot(ctx))
	routes, err := GetChannelSmartScheduleRoutesWithContext(ctx)
	require.NoError(t, err)
	keyA := channelSmartScheduleRouteKey(9701, "vip", "model-a")
	keyB := channelSmartScheduleRouteKey(9702, "vip", "model-a")
	before, err := GetChannelSmartScheduleRouteRuntimeViewsWithContext(ctx, routes)
	require.NoError(t, err)
	require.NotNil(t, before[keyA].FixedOrder)
	assert.True(t, before[keyA].FixedOrder.Next)
	assert.True(t, before[keyA].FixedOrder.Eligible)
	assert.False(t, before[keyA].FixedOrder.Active)
	assert.Less(t, before[keyA].Priority, before[keyB].Priority)
	require.NotNil(t, before[keyB].FixedOrder)
	require.True(t, before[keyB].FixedOrder.Active)

	// A fresh reader must restore the incumbent even though A has recovered.
	channelSyncLock.Lock()
	channelSmartScheduleTrafficPolicyCache.Store(nil)
	channelSmartScheduleLocalSnapshotMetadataCache = nil
	channelSmartScheduleMonitorReadCache = nil
	channelSmartScheduleRouteCache = nil
	channelSyncLock.Unlock()
	require.NoError(t, loadChannelSmartScheduleRouteSnapshot(ctx))
	after, err := GetChannelSmartScheduleRouteRuntimeViewsWithContext(ctx, routes)
	require.NoError(t, err)
	assert.Equal(t, before[keyA].FixedOrder, after[keyA].FixedOrder)
	assert.Equal(t, before[keyB].FixedOrder, after[keyB].FixedOrder)
	assert.Equal(t, before[keyB].TrafficWindow, after[keyB].TrafficWindow)
	selected, err := GetRandomSatisfiedChannel("vip", "model-a", 0, nil)
	require.NoError(t, err)
	require.NotNil(t, selected)
	assert.Equal(t, 9702, selected.Id)
}

func TestSmartScheduleMonitorFixedOrderPublishesHandoffsAtomically(t *testing.T) {
	db, _, _ := setupChannelSmartScheduleRedisSnapshotTest(t)
	useChannelSmartScheduleTrafficPolicy(t, true, `[{"group":"vip","models":["model-a"],"fixed_order":{"mode":"manual","channel_ids":[9901,9902],"auto_failback":false}}]`)
	for _, id := range []int{9901, 9902} {
		require.NoError(t, db.Create(&Channel{Id: id, Name: "测试渠道", Status: common.ChannelStatusEnabled, Group: "vip", Models: "model-a"}).Error)
		require.NoError(t, db.Create(&Ability{ChannelId: id, Group: "vip", Model: "model-a", Enabled: true, Weight: 100}).Error)
		require.NoError(t, db.Create(&ChannelSmartScheduleRouteState{ChannelId: id, GroupName: "vip", ModelName: "model-a", ParticipationSet: true}).Error)
	}
	InitChannelCache()
	ctx := t.Context()
	require.NoError(t, publishChannelSmartScheduleRouteSnapshot(ctx))
	first, err := GetRandomSatisfiedChannel("vip", "model-a", 0, nil)
	require.NoError(t, err)
	require.NotNil(t, first)
	require.Equal(t, 9901, first.Id)
	t.Run("a discarded publication leaves the live primary unchanged", func(t *testing.T) {
		require.NoError(t, db.Model(&ChannelSmartScheduleRouteState{}).Where("channel_id = ?", 9901).Update("stability_state", ChannelSmartScheduleStabilityDegraded).Error)
		t.Cleanup(func() {
			require.NoError(t, db.Model(&ChannelSmartScheduleRouteState{}).Where("channel_id = ?", 9901).Update("stability_state", "").Error)
		})
		draft, err := buildChannelSmartScheduleRouteSnapshot(ctx)
		require.NoError(t, err)
		// A failed Redis write discards the draft before its revision is published.
		require.False(t, applyChannelSmartScheduleRouteSnapshot(draft))
		selected, err := GetRandomSatisfiedChannel("vip", "model-a", 0, nil)
		require.NoError(t, err)
		require.NotNil(t, selected)
		assert.Equal(t, 9901, selected.Id)
	})
	t.Run("an idle publisher cannot undo a cooldown handoff", func(t *testing.T) {
		// Each node has its own runtime, but both use the same published routes.
		channelSmartScheduleTrafficPolicyCache.Store(nil)
		idle, err := GetRandomSatisfiedChannel("vip", "model-a", 0, nil)
		require.NoError(t, err)
		require.NotNil(t, idle)
		require.Equal(t, 9901, idle.Id)
		idlePolicy := channelSmartScheduleTrafficPolicyCache.Load()
		initial := channelSmartScheduleLocalSnapshotMetadataCache
		channelSmartScheduleTrafficPolicyCache.Store(nil)
		require.NoError(t, publishChannelSmartScheduleRouteSnapshot(ctx))
		cooled, err := GetRandomSatisfiedChannel("vip", "model-a", 0, nil, ChannelSelectionOptions{
			ExcludedChannelIds: []int{9901}, CooldownChannelIDs: []int{9901},
		})
		require.NoError(t, err)
		require.NotNil(t, cooled)
		require.Equal(t, 9902, cooled.Id)
		activePolicy := channelSmartScheduleTrafficPolicyCache.Load()
		activeMetadata := channelSmartScheduleLocalSnapshotMetadataCache
		channelSmartScheduleTrafficPolicyCache.Store(idlePolicy)
		require.NoError(t, publishChannelSmartScheduleRouteSnapshot(ctx))
		channelSmartScheduleTrafficPolicyCache.Store(activePolicy)
		channelSmartScheduleLocalSnapshotMetadataCache = activeMetadata
		require.NoError(t, loadChannelSmartScheduleRouteSnapshot(ctx))
		selected, err := GetRandomSatisfiedChannel("vip", "model-a", 0, nil)
		require.NoError(t, err)
		require.NotNil(t, selected)
		assert.Equal(t, 9902, selected.Id, "cooldown expired, automatic failback disabled")
		assert.True(t, channelSmartScheduleRouteSnapshotNeedsRenewal(time.UnixMilli(channelSmartScheduleLocalSnapshotMetadataCache.GeneratedAt)),
			"the worker must propagate the newer handoff even on an otherwise quiet pool")
		require.NoError(t, publishChannelSmartScheduleRouteSnapshot(ctx))
		assert.False(t, channelSmartScheduleRouteSnapshotNeedsRenewal(time.UnixMilli(channelSmartScheduleLocalSnapshotMetadataCache.GeneratedAt)))

		// The idle node missed this last publication and acquires the writer
		// lease before its next poll. It must preserve the published handoff.
		channelSmartScheduleTrafficPolicyCache.Store(idlePolicy)
		channelSmartScheduleLocalSnapshotMetadataCache = initial
		require.NoError(t, publishChannelSmartScheduleRouteSnapshot(ctx))
		selected, err = GetRandomSatisfiedChannel("vip", "model-a", 0, nil)
		require.NoError(t, err)
		require.NotNil(t, selected)
		assert.Equal(t, 9902, selected.Id)
	})
}

func TestSmartScheduleMonitorFixedOrderKeepsUnlistedFallbackDuringRecovery(t *testing.T) {
	routes := useSmartScheduleRoutingConsistencyFixture(t)
	useChannelSmartScheduleTrafficPolicy(t, true, `[{"group":"vip","models":["model-a"],"fixed_order":{"mode":"manual","channel_ids":[9453]}}]`)
	cache := channelSmartScheduleRouteCache["vip"]["model-a"]
	cache[1].participates = false
	cache[2].stabilityState = ChannelSmartScheduleStabilityProbing
	keyPrimary := channelSmartScheduleRouteKey(9453, "vip", "model-a")
	keyFallback := channelSmartScheduleRouteKey(9451, "vip", "model-a")
	now := time.Now().UnixMilli()
	windows := buildChannelSmartScheduleTrafficWindows(channelSmartScheduleRouteCache, logicalChannelRuntimeCache, nil, nil, now-1000)
	views, err := GetChannelSmartScheduleRouteRuntimeViewsWithContext(t.Context(), routes)
	require.NoError(t, err)
	probe, fallback := views[keyPrimary], views[keyFallback]
	require.NotNil(t, probe.FixedOrder)
	require.NotNil(t, fallback.FixedOrder)
	assert.True(t, probe.FixedOrder.Eligible)
	assert.False(t, probe.FixedOrder.Active)
	assert.True(t, fallback.FixedOrder.Active)
	assert.Zero(t, fallback.FixedOrder.Rank)
	assert.Equal(t, fallback.Priority, probe.Priority)
	assert.Positive(t, probe.Weight)
	assert.Less(t, probe.Weight, fallback.Weight)

	cache[2].stabilityState = ""
	buildChannelSmartScheduleTrafficWindows(channelSmartScheduleRouteCache, logicalChannelRuntimeCache, nil, windows, now)
	views, err = GetChannelSmartScheduleRouteRuntimeViewsWithContext(t.Context(), routes)
	require.NoError(t, err)
	recovered, fallback := views[keyPrimary], views[keyFallback]
	assert.False(t, fallback.FixedOrder.Active)
	assert.True(t, recovered.FixedOrder.Active)
	assert.Greater(t, recovered.Priority, fallback.Priority)
	assert.NotEqual(t, probe.TrafficWindow.Distribution, recovered.TrafficWindow.Distribution)
	bound, err := SelectChannelSmartScheduleAffinityMember("vip", "model-a", 9451, "")
	require.NoError(t, err)
	require.NotNil(t, bound)
	assert.Equal(t, 9451, bound.Id)
}

func TestChannelSmartScheduleRouteRuntimeViewsUsePublishedLogicalCandidate(t *testing.T) {
	t.Setenv(ChannelLogicalGroupGlobalEnableEnv, "true")
	useChannelSmartScheduleTrafficPolicy(t, true, `[{"group":"vip","models":["model-a"]}]`)

	cachedRoutes := map[string]map[string][]channelSmartScheduleCachedRoute{
		"vip": {
			"model-a": {
				{channelId: 9451, priority: 100, weight: 100, participates: true},
				{channelId: 9452, priority: 100, weight: 100, participates: true},
				{channelId: 9453, priority: 50, weight: 100, participates: true},
			},
		},
	}
	logicalID := int64(9450)
	runtime := &LogicalChannelRuntimeSnapshot{
		Channels: map[int]LogicalChannelIdentity{
			9451: {ChannelID: 9451, LogicalChannelID: logicalID, Revision: 2},
			9452: {ChannelID: 9452, LogicalChannelID: logicalID, Revision: 2},
			9453: {ChannelID: 9453, LogicalChannelID: 9453},
		},
		Groups: map[int64]LogicalChannelGroupSnapshot{
			logicalID: {
				LogicalChannelID: logicalID,
				Revision:         2,
				Status:           ChannelLogicalGroupStatusEnabled,
				Members: []LogicalChannelMemberSnapshot{
					{ChannelID: 9451, Weight: 1},
					{ChannelID: 9452, Weight: 3},
				},
			},
		},
	}
	logicalState := ChannelSmartScheduleRouteState{ParticipationSet: true}
	routings := map[channelLogicalSmartScheduleRouteKey]channelLogicalSmartScheduleRouteOverlay{
		{logicalID: logicalID, revision: 2, group: "vip", model: "model-a"}: {
			routing: channelLogicalSmartScheduleRouting{priority: 10, weight: 100},
			state:   logicalState,
		},
	}

	state := func(channelID int) ChannelSmartScheduleRouteState {
		return ChannelSmartScheduleRouteState{
			ChannelId:        channelID,
			GroupName:        "vip",
			ModelName:        "model-a",
			ParticipationSet: true,
		}
	}
	routes := []ChannelSmartScheduleRoute{
		{ChannelId: 9451, Group: "vip", Model: "model-a", Priority: 100, Weight: 100, State: state(9451)},
		{ChannelId: 9452, Group: "vip", Model: "model-a", Priority: 100, Weight: 100, State: state(9452)},
		{ChannelId: 9453, Group: "vip", Model: "model-a", Priority: 50, Weight: 100, State: state(9453)},
	}

	views := make(map[ChannelSmartScheduleRouteKey]ChannelSmartScheduleRouteRuntimeView, len(routes))
	for _, route := range routes {
		state := route.State
		views[channelSmartScheduleRouteKey(route.ChannelId, route.Group, route.Model)] = ChannelSmartScheduleRouteRuntimeView{
			Priority: route.Priority, Weight: route.Weight, CandidateChannelId: route.ChannelId,
			Participates: state.Participates(), State: &state,
		}
	}
	applyChannelSmartScheduleCachedRuntimeViews(views, routes, cachedRoutes, nil, runtime, routings, currentChannelSmartScheduleTrafficPolicy())
	logicalView := views[ChannelSmartScheduleRouteKey{ChannelId: 9451, Group: "vip", Model: "model-a"}]
	assert.Equal(t, int64(10), logicalView.Priority)
	assert.Equal(t, uint(100), logicalView.Weight)
	assert.Equal(t, 9451, logicalView.CandidateChannelId)
	assert.Equal(t, []int{9451, 9452}, logicalView.LogicalMemberIds)
	assert.Equal(t, []uint{1, 3}, logicalView.LogicalMemberWeights)
	assert.Equal(t, int64(50), views[ChannelSmartScheduleRouteKey{ChannelId: 9453, Group: "vip", Model: "model-a"}].Priority)
}
