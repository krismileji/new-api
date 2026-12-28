package model

import (
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestSmartScheduleAffinityPinsLogicalGroupButReselectsPhysicalMember(t *testing.T) {
	db := setupChannelSmartScheduleRouteTestDB(t)
	useChannelSmartScheduleTrafficPolicy(t, true, `[{"group":"vip","models":["model-a"]}]`)
	useDatabaseChannelSelection(t)
	t.Setenv(ChannelLogicalGroupGlobalEnableEnv, "true")
	require.NoError(t, db.AutoMigrate(&ChannelLogicalGroup{}, &ChannelLogicalGroupMember{}))
	group := &ChannelLogicalGroup{Name: "亲和逻辑组"}
	require.NoError(t, db.Create(group).Error)
	priority := int64(100)
	require.NoError(t, db.Create(&[]Channel{
		{Id: 1701, Name: "cached-key", Status: common.ChannelStatusEnabled, LogicalChannelID: &group.Id},
		{Id: 1702, Name: "weighted-key", Status: common.ChannelStatusEnabled, LogicalChannelID: &group.Id},
	}).Error)
	require.NoError(t, db.Create(&[]ChannelLogicalGroupMember{
		{LogicalGroupID: group.Id, ChannelID: 1701, Weight: 0, AddressFingerprint: strings.Repeat("d", 64)},
		{LogicalGroupID: group.Id, ChannelID: 1702, Weight: 100, AddressFingerprint: strings.Repeat("d", 64)},
	}).Error)
	require.NoError(t, db.Create(&[]Ability{
		{ChannelId: 1701, Group: "vip", Model: "model-a", Enabled: true, Priority: &priority, Weight: 100},
		{ChannelId: 1702, Group: "vip", Model: "model-a", Enabled: true, Priority: &priority, Weight: 100},
	}).Error)
	require.NoError(t, db.Create(&[]ChannelSmartScheduleRouteState{
		{ChannelId: 1701, GroupName: "vip", ModelName: "model-a", ParticipationSet: true},
		{ChannelId: 1702, GroupName: "vip", ModelName: "model-a", ParticipationSet: true},
	}).Error)

	selected, err := SelectChannelSmartScheduleAffinityMember(
		"vip", "model-a", 1701, "/v1/chat/completions",
	)
	require.NoError(t, err)
	require.NotNil(t, selected)
	assert.Equal(t, 1702, selected.Id, "亲和只固定逻辑候选，实际 Key 仍按成员 weight 选择")
}

func TestSmartScheduleAffinityKeepsHealthyBackupUnlessPrimaryIsPinned(t *testing.T) {
	db := setupChannelSmartScheduleRouteTestDB(t)
	useDatabaseChannelSelection(t)
	useChannelSmartScheduleTrafficPolicy(t, true, `[{"group":"vip","models":["model-a"]}]`)
	highPriority := int64(100)
	lowPriority := int64(80)
	require.NoError(t, db.Create(&[]Channel{
		{Id: 1711, Name: "primary", Status: common.ChannelStatusEnabled},
		{Id: 1712, Name: "backup", Status: common.ChannelStatusEnabled},
	}).Error)
	require.NoError(t, db.Create(&[]Ability{
		{ChannelId: 1711, Group: "vip", Model: "model-a", Enabled: true, Priority: &highPriority, Weight: 100},
		{ChannelId: 1712, Group: "vip", Model: "model-a", Enabled: true, Priority: &lowPriority, Weight: 100},
	}).Error)
	require.NoError(t, db.Create(&[]ChannelSmartScheduleRouteState{
		{ChannelId: 1711, GroupName: "vip", ModelName: "model-a", ParticipationSet: true},
		{ChannelId: 1712, GroupName: "vip", ModelName: "model-a", ParticipationSet: true},
	}).Error)

	assert.Equal(t, ChannelSmartScheduleAffinityEligible, ChannelSmartScheduleAffinityEligibility("vip", "model-a", 1711, "/v1/chat/completions"))
	assert.Equal(t, ChannelSmartScheduleAffinityEligible, ChannelSmartScheduleAffinityEligibility("vip", "model-a", 1712, "/v1/chat/completions"))

	_, err := SaveChannelSmartScheduleRoutePrimary(1711, "vip", "model-a", ChannelSmartScheduleRoutePrimaryOptions{DurationMinutes: -1})
	require.NoError(t, err)
	assert.Equal(t, ChannelSmartScheduleAffinityTemporarilyUnavailable, ChannelSmartScheduleAffinityEligibility("vip", "model-a", 1712, ""))
	assert.Equal(t, ChannelSmartScheduleAffinityEligible, ChannelSmartScheduleAffinityEligibility("vip", "model-a", 1712, "",
		ChannelSelectionOptions{ExcludedChannelIds: []int{1711}}))
	_, err = SaveChannelSmartScheduleRoutePrimary(1711, "vip", "model-a", ChannelSmartScheduleRoutePrimaryOptions{})
	require.NoError(t, err)

	require.NoError(t, db.Model(&Ability{}).
		Where(&Ability{ChannelId: 1711, Group: "vip", Model: "model-a"}).
		Updates(map[string]any{"priority": 0, "weight": 0}).Error)
	assert.Equal(t, ChannelSmartScheduleAffinityTemporarilyUnavailable, ChannelSmartScheduleAffinityEligibility("vip", "model-a", 1711, "/v1/chat/completions"))
	assert.Equal(t, ChannelSmartScheduleAffinityEligible, ChannelSmartScheduleAffinityEligibility("vip", "model-a", 1712, "/v1/chat/completions"))
}

func TestChannelSmartScheduleAffinityPreservesHTTPBindingWhenWebSocketIsUnsupported(t *testing.T) {
	t.Cleanup(initCol)
	db := setupChannelSmartScheduleRouteTestDB(t)
	initCol()
	useChannelSmartScheduleTrafficPolicy(t, true, `[{"group":"vip","models":["model-a"]}]`)
	t.Setenv(ChannelLogicalGroupGlobalEnableEnv, "false")
	ch := &Channel{Id: 1721, Type: constant.ChannelTypeOpenAI, Name: "http-only", Status: common.ChannelStatusEnabled}
	require.NoError(t, db.Create(ch).Error)
	abilities := []*Ability{
		{ChannelId: ch.Id, Group: "unconfigured", Model: "model-a", Enabled: true, Weight: 100},
		{ChannelId: ch.Id, Group: "vip", Model: "model-a", Enabled: true, Weight: 100},
	}
	require.NoError(t, db.Create(&abilities).Error)
	states := []ChannelSmartScheduleRouteState{{ChannelId: ch.Id, GroupName: "vip", ModelName: "model-a", ParticipationSet: true}}
	require.NoError(t, db.Create(&states).Error)
	originalCache, originalChannels, originalRoutes := common.MemoryCacheEnabled, channelsIDM, channelSmartScheduleRouteCache
	t.Cleanup(func() {
		common.MemoryCacheEnabled, channelsIDM, channelSmartScheduleRouteCache = originalCache, originalChannels, originalRoutes
	})
	channelsIDM = map[int]*Channel{ch.Id: ch}
	channelSmartScheduleRouteCache = buildChannelSmartScheduleRouteCacheFromStates(abilities, channelsIDM, states)
	ws := ChannelSelectionOptions{Filters: []dto.ChannelFilter{{Kind: dto.FilterResponsesWebSocket}}}
	for _, cached := range []bool{false, true} {
		common.MemoryCacheEnabled = cached
		for _, group := range []string{"unconfigured", "vip"} {
			_, status, err := SelectChannelSmartScheduleAffinity(group, "model-a", ch.Id, "/v1/responses", nil, ws)
			require.ErrorIs(t, err, ErrLogicalChannelSelectionNoAvailableMembers)
			assert.Equal(t, ChannelSmartScheduleAffinityTemporarilyUnavailable, status, "cache=%t group=%s", cached, group)
			selected, status, err := SelectChannelSmartScheduleAffinity(group, "model-a", ch.Id, "/v1/responses", nil, ChannelSelectionOptions{})
			require.NoError(t, err)
			require.NotNil(t, selected)
			assert.Equal(t, ch.Id, selected.Id)
			assert.Equal(t, ChannelSmartScheduleAffinityEligible, status)
		}
		assert.Equal(t, ChannelSmartScheduleAffinityInvalid,
			ChannelSmartScheduleAffinityEligibility("unconfigured", "missing", ch.Id, "/v1/responses", ws))
	}
}

func TestChannelSmartScheduleAffinityEligibilityIgnoresExcludedOnlyPool(t *testing.T) {
	db := setupChannelSmartScheduleRouteTestDB(t)
	originalMemoryCacheEnabled := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = false
	t.Cleanup(func() { common.MemoryCacheEnabled = originalMemoryCacheEnabled })

	highPriority := int64(100)
	lowPriority := int64(80)
	require.NoError(t, db.Create(&[]Channel{
		{Id: 1722, Name: "primary", Status: common.ChannelStatusEnabled},
		{Id: 1723, Name: "excluded backup", Status: common.ChannelStatusEnabled},
	}).Error)
	require.NoError(t, db.Create(&[]Ability{
		{ChannelId: 1722, Group: "vip", Model: "model-a", Enabled: true, Priority: &highPriority, Weight: 100},
		{ChannelId: 1723, Group: "vip", Model: "model-a", Enabled: true, Priority: &lowPriority, Weight: 100},
	}).Error)
	require.NoError(t, db.Create(&ChannelSmartScheduleRouteState{
		ChannelId: 1723, GroupName: "vip", ModelName: "model-a",
		ParticipationSet: true, Excluded: true,
	}).Error)

	assert.Equal(t, ChannelSmartScheduleAffinityEligible,
		ChannelSmartScheduleAffinityEligibility("vip", "model-a", 1723, "/v1/chat/completions"))
}

func TestChannelSmartScheduleAffinityEligibilityUsesActivePoolCacheWithoutDatabaseRead(t *testing.T) {
	db := setupChannelSmartScheduleRouteTestDB(t)
	useChannelSmartScheduleTrafficPolicy(t, true, `[{"group":"vip","models":["model-a"]}]`)
	originalMemoryCacheEnabled := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = true
	channelSyncLock.Lock()
	originalGroupCache := group2model2channels
	originalChannelCache := channelsIDM
	originalAdvancedCustomCache := channel2advancedCustomConfig
	originalRouteCache := channelSmartScheduleRouteCache
	channelSyncLock.Unlock()
	t.Cleanup(func() {
		common.MemoryCacheEnabled = originalMemoryCacheEnabled
		channelSyncLock.Lock()
		group2model2channels = originalGroupCache
		channelsIDM = originalChannelCache
		channel2advancedCustomConfig = originalAdvancedCustomCache
		channelSmartScheduleRouteCache = originalRouteCache
		channelSyncLock.Unlock()
	})

	highPriority := int64(100)
	lowPriority := int64(80)
	require.NoError(t, db.Create(&[]Channel{
		{Id: 1724, Name: "cached primary", Status: common.ChannelStatusEnabled, Group: "vip", Models: "model-a"},
		{Id: 1725, Name: "cached backup", Status: common.ChannelStatusEnabled, Group: "vip", Models: "model-a"},
	}).Error)
	require.NoError(t, db.Create(&[]Ability{
		{ChannelId: 1724, Group: "vip", Model: "model-a", Enabled: true, Priority: &highPriority, Weight: 100},
		{ChannelId: 1725, Group: "vip", Model: "model-a", Enabled: true, Priority: &lowPriority, Weight: 100},
	}).Error)
	require.NoError(t, db.Create(&[]ChannelSmartScheduleRouteState{
		{ChannelId: 1724, GroupName: "vip", ModelName: "model-a", ParticipationSet: true},
		{ChannelId: 1725, GroupName: "vip", ModelName: "model-a", ParticipationSet: true},
	}).Error)
	InitChannelCache()

	queryCount := 0
	callbackName := "test:count_affinity_hot_path_queries"
	require.NoError(t, db.Callback().Query().Before("gorm:query").Register(callbackName, func(tx *gorm.DB) {
		queryCount++
	}))
	t.Cleanup(func() { _ = db.Callback().Query().Remove(callbackName) })

	assert.Equal(t, ChannelSmartScheduleAffinityEligible,
		ChannelSmartScheduleAffinityEligibility("vip", "model-a", 1724, "/v1/chat/completions"))
	assert.Equal(t, ChannelSmartScheduleAffinityEligible,
		ChannelSmartScheduleAffinityEligibility("vip", "model-a", 1725, "/v1/chat/completions"))
	assert.Zero(t, queryCount)
}

func TestRefreshChannelSmartScheduleRoutePoolCachePublishesOnlyChangedPool(t *testing.T) {
	db := setupChannelSmartScheduleRouteTestDB(t)
	useChannelSmartScheduleTrafficPolicy(t, true, `[{"group":"vip","models":["model-a"]}]`)
	originalMemoryCacheEnabled := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = true
	channelSyncLock.Lock()
	originalGroupCache := group2model2channels
	originalChannelCache := channelsIDM
	originalAdvancedCustomCache := channel2advancedCustomConfig
	originalRouteCache := channelSmartScheduleRouteCache
	channelSyncLock.Unlock()
	t.Cleanup(func() {
		common.MemoryCacheEnabled = originalMemoryCacheEnabled
		channelSyncLock.Lock()
		group2model2channels = originalGroupCache
		channelsIDM = originalChannelCache
		channel2advancedCustomConfig = originalAdvancedCustomCache
		channelSmartScheduleRouteCache = originalRouteCache
		channelSyncLock.Unlock()
	})

	highPriority := int64(100)
	lowPriority := int64(20)
	require.NoError(t, db.Create(&[]Channel{
		{Id: 1733, Name: "pool primary", Status: common.ChannelStatusEnabled, Group: "vip", Models: "model-a"},
		{Id: 1734, Name: "pool backup", Status: common.ChannelStatusEnabled, Group: "vip", Models: "model-a"},
		{Id: 1735, Name: "unrelated", Status: common.ChannelStatusEnabled, Group: "other", Models: "model-b"},
	}).Error)
	require.NoError(t, db.Create(&[]Ability{
		{ChannelId: 1733, Group: "vip", Model: "model-a", Enabled: true, Priority: &highPriority, Weight: 100},
		{ChannelId: 1734, Group: "vip", Model: "model-a", Enabled: true, Priority: &lowPriority, Weight: 100},
		{ChannelId: 1735, Group: "other", Model: "model-b", Enabled: true, Priority: &highPriority, Weight: 100},
	}).Error)
	require.NoError(t, db.Create(&[]ChannelSmartScheduleRouteState{
		{ChannelId: 1733, GroupName: "vip", ModelName: "model-a", ParticipationSet: true},
		{ChannelId: 1734, GroupName: "vip", ModelName: "model-a", ParticipationSet: true},
	}).Error)
	InitChannelCache()
	assert.Equal(t, ChannelSmartScheduleAffinityEligible,
		ChannelSmartScheduleAffinityEligibility("vip", "model-a", 1734, "/v1/chat/completions"))
	channelSyncLock.RLock()
	unrelatedBefore := append([]channelSmartScheduleCachedRoute(nil), channelSmartScheduleRouteCache["other"]["model-b"]...)
	channelSyncLock.RUnlock()

	require.NoError(t, db.Model(&Ability{}).
		Where(&Ability{ChannelId: 1734, Group: "vip", Model: "model-a"}).
		Updates(map[string]any{"priority": highPriority, "weight": 100}).Error)
	require.NoError(t, db.Model(&ChannelSmartScheduleRouteState{}).
		Where("channel_id = ? AND group_name = ? AND model_name = ?", 1734, "vip", "model-a").
		Updates(map[string]any{
			"temporary_traffic_kind":        ChannelSmartScheduleTemporaryTrafficAdaptive,
			"exploration_max_prompt_tokens": 100,
		}).Error)
	require.NoError(t, RefreshChannelSmartScheduleRoutePoolCache("vip", "model-a"))

	assert.Equal(t, ChannelSmartScheduleAffinityTemporarilyUnavailable,
		ChannelSmartScheduleAffinityEligibility("vip", "model-a", 1734, "/v1/chat/completions"))
	channelSyncLock.RLock()
	assert.Equal(t, unrelatedBefore, channelSmartScheduleRouteCache["other"]["model-b"])
	channelSyncLock.RUnlock()
}

func TestSmartScheduleAffinityNeverBindsTemporaryTraffic(t *testing.T) {
	useSmartScheduleRoutingConsistencyFixture(t)
	for _, tc := range []struct {
		name, stability, traffic string
		retry                    bool
	}{
		{name: "exploration", traffic: ChannelSmartScheduleTemporaryTrafficExploration, retry: true},
		{name: "adaptive", traffic: ChannelSmartScheduleTemporaryTrafficAdaptive, retry: true},
		{name: "trial", stability: ChannelSmartScheduleStabilityProbing, retry: true},
		{name: "all degraded", stability: ChannelSmartScheduleStabilityDegraded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			channelSmartScheduleRouteCache["vip"]["model-a"] = []channelSmartScheduleCachedRoute{{
				channelId: 9451, participates: true, weight: 100, stabilityState: tc.stability, temporaryTrafficKind: tc.traffic,
				stabilityReleaseMaxPromptTokens: 100, explorationMaxPromptTokens: 100,
			}}
			var decision ChannelRoutingDecision
			options := ChannelSelectionOptions{ObserveRouting: func(d ChannelRoutingDecision) { decision = d }}
			selected, err := GetRandomSatisfiedChannel("vip", "model-a", 0, nil, options)
			require.NoError(t, err)
			require.NotNil(t, selected)
			assert.Equal(t, 9451, selected.Id)
			assert.True(t, decision.SkipAffinityBinding)
			assert.Equal(t, ChannelSmartScheduleAffinityTemporarilyUnavailable, ChannelSmartScheduleAffinityEligibility("vip", "model-a", 9451, ""))
			eligible, temporary := ChannelSmartScheduleSameChannelRetryEligibility("vip", "model-a", 9451, "", options)
			assert.Equal(t, tc.retry, eligible)
			assert.Equal(t, tc.retry, temporary)
			options.EstimatedPromptTokens = 101
			eligible, _ = ChannelSmartScheduleSameChannelRetryEligibility("vip", "model-a", 9451, "", options)
			assert.False(t, eligible)
		})
	}
}

func TestChannelSmartScheduleAffinityEligibilityKeepsStableAffinityForLargeRequest(t *testing.T) {
	db := setupChannelSmartScheduleRouteTestDB(t)
	useChannelSmartScheduleTrafficPolicy(t, true, `[{"group":"vip","models":["model-a"]}]`)
	originalMemoryCacheEnabled := common.MemoryCacheEnabled
	channelSyncLock.Lock()
	originalRouteCache := channelSmartScheduleRouteCache
	originalChannelsIDM := channelsIDM
	channelSyncLock.Unlock()
	common.MemoryCacheEnabled = true
	t.Cleanup(func() {
		common.MemoryCacheEnabled = originalMemoryCacheEnabled
		channelSyncLock.Lock()
		channelSmartScheduleRouteCache = originalRouteCache
		channelsIDM = originalChannelsIDM
		channelSyncLock.Unlock()
	})

	explorationPriority := int64(100)
	stablePriority := int64(80)
	require.NoError(t, db.Create(&[]Channel{
		{Id: 1726, Name: "exploration", Status: common.ChannelStatusEnabled, Group: "vip", Models: "model-a"},
		{Id: 1727, Name: "stable", Status: common.ChannelStatusEnabled, Group: "vip", Models: "model-a"},
	}).Error)
	require.NoError(t, db.Create(&[]Ability{
		{ChannelId: 1726, Group: "vip", Model: "model-a", Enabled: true, Priority: &explorationPriority, Weight: 100},
		{ChannelId: 1727, Group: "vip", Model: "model-a", Enabled: true, Priority: &stablePriority, Weight: 100},
	}).Error)
	require.NoError(t, db.Create(&[]ChannelSmartScheduleRouteState{
		{ChannelId: 1726, GroupName: "vip", ModelName: "model-a", ParticipationSet: true,
			TemporaryTrafficKind:       ChannelSmartScheduleTemporaryTrafficExploration,
			ExplorationMaxPromptTokens: 100},
		{ChannelId: 1727, GroupName: "vip", ModelName: "model-a", ParticipationSet: true},
	}).Error)
	InitChannelCache()

	largeRequest := ChannelSelectionOptions{EstimatedPromptTokens: 101}
	assert.Equal(t, ChannelSmartScheduleAffinityEligible,
		ChannelSmartScheduleAffinityEligibility("vip", "model-a", 1727, "/v1/chat/completions", largeRequest))
	assert.Equal(t, ChannelSmartScheduleAffinityTemporarilyUnavailable,
		ChannelSmartScheduleAffinityEligibility("vip", "model-a", 1726, "/v1/chat/completions", largeRequest))
}

func TestChannelSmartScheduleAffinityEligibilityDefersLimitedStabilityReleaseForLargeRequest(t *testing.T) {
	db := setupChannelSmartScheduleRouteTestDB(t)
	useChannelSmartScheduleTrafficPolicy(t, true, `[{"group":"vip","models":["model-a"]}]`)
	originalMemoryCacheEnabled := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = true
	t.Cleanup(func() {
		common.MemoryCacheEnabled = originalMemoryCacheEnabled
	})

	releasePriority := int64(100)
	stablePriority := int64(80)
	require.NoError(t, db.Create(&[]Channel{
		{Id: 1728, Name: "release", Status: common.ChannelStatusEnabled, Group: "vip", Models: "model-a"},
		{Id: 1729, Name: "stable", Status: common.ChannelStatusEnabled, Group: "vip", Models: "model-a"},
	}).Error)
	require.NoError(t, db.Create(&[]Ability{
		{ChannelId: 1728, Group: "vip", Model: "model-a", Enabled: true, Priority: &releasePriority, Weight: 100},
		{ChannelId: 1729, Group: "vip", Model: "model-a", Enabled: true, Priority: &stablePriority, Weight: 100},
	}).Error)
	require.NoError(t, db.Create(&[]ChannelSmartScheduleRouteState{
		{ChannelId: 1728, GroupName: "vip", ModelName: "model-a", ParticipationSet: true,
			StabilityState:                  ChannelSmartScheduleStabilityProbing,
			StabilityReleaseMaxPromptTokens: 100},
		{ChannelId: 1729, GroupName: "vip", ModelName: "model-a", ParticipationSet: true},
	}).Error)
	InitChannelCache()

	largeRequest := ChannelSelectionOptions{EstimatedPromptTokens: 101}
	assert.Equal(t, ChannelSmartScheduleAffinityEligible,
		ChannelSmartScheduleAffinityEligibility("vip", "model-a", 1729, "/v1/chat/completions", largeRequest))
	assert.Equal(t, ChannelSmartScheduleAffinityTemporarilyUnavailable,
		ChannelSmartScheduleAffinityEligibility("vip", "model-a", 1728, "/v1/chat/completions", largeRequest))
}

func TestChannelSmartScheduleAffinityEligibilitySkipsDisabledHigherPriority(t *testing.T) {
	db := setupChannelSmartScheduleRouteTestDB(t)
	highPriority := int64(100)
	lowPriority := int64(80)
	require.NoError(t, db.Create(&[]Channel{
		{Id: 1731, Name: "disabled-primary", Status: common.ChannelStatusManuallyDisabled},
		{Id: 1732, Name: "enabled-backup", Status: common.ChannelStatusEnabled},
	}).Error)
	require.NoError(t, db.Create(&[]Ability{
		{ChannelId: 1731, Group: "vip", Model: "model-a", Enabled: true, Priority: &highPriority, Weight: 100},
		{ChannelId: 1732, Group: "vip", Model: "model-a", Enabled: true, Priority: &lowPriority, Weight: 100},
	}).Error)
	require.NoError(t, db.Create(&ChannelSmartScheduleRouteState{
		ChannelId: 1732, GroupName: "vip", ModelName: "model-a", ParticipationSet: true,
	}).Error)

	assert.Equal(t, ChannelSmartScheduleAffinityEligible, ChannelSmartScheduleAffinityEligibility("vip", "model-a", 1732, "/v1/chat/completions"))
}

func TestChannelSmartScheduleAffinityEligibilityPrefersExactParameterizedPool(t *testing.T) {
	db := setupChannelSmartScheduleRouteTestDB(t)
	useChannelSmartScheduleTrafficPolicy(t, true, `[{"group":"vip","models":["gemini-2.5-pro-thinking-2048","gemini-2.5-pro-thinking-*"]}]`)
	const exactModel = "gemini-2.5-pro-thinking-2048"
	const wildcardModel = "gemini-2.5-pro-thinking-*"
	priority := int64(100)
	require.NoError(t, db.Create(&[]Channel{
		{Id: 1741, Name: "exact", Status: common.ChannelStatusEnabled},
		{Id: 1742, Name: "wildcard", Status: common.ChannelStatusEnabled},
	}).Error)
	require.NoError(t, db.Create(&[]Ability{
		{ChannelId: 1741, Group: "vip", Model: exactModel, Enabled: true, Priority: &priority, Weight: 100},
		{ChannelId: 1742, Group: "vip", Model: wildcardModel, Enabled: true, Priority: &priority, Weight: 100},
	}).Error)
	// A wildcard pool can be managed independently. It must not make a request
	// with an exact configured route use the wildcard pool's affinity rules.
	require.NoError(t, db.Create(&[]ChannelSmartScheduleRouteState{
		{ChannelId: 1741, GroupName: "vip", ModelName: exactModel, ParticipationSet: true},
		{ChannelId: 1742, GroupName: "vip", ModelName: wildcardModel, ParticipationSet: true},
	}).Error)

	assert.Equal(t, ChannelSmartScheduleAffinityEligible,
		ChannelSmartScheduleAffinityEligibility("vip", exactModel, 1741, "/v1/chat/completions"))
	assert.Equal(t, ChannelSmartScheduleAffinityInvalid,
		ChannelSmartScheduleAffinityEligibility("vip", exactModel, 1742, "/v1/chat/completions"))
}

func TestChannelSmartScheduleAffinityEligibilityRejectsNonparticipatingRouteWhenEnabled(t *testing.T) {
	db := setupChannelSmartScheduleRouteTestDB(t)
	useChannelSmartScheduleTrafficPolicy(t, true, `[{"group":"vip","models":["model-a"]}]`)
	priority := int64(100)
	require.NoError(t, db.Create(&[]Channel{
		{Id: 1743, Name: "未参与亲和", Status: common.ChannelStatusEnabled},
		{Id: 1744, Name: "参与亲和", Status: common.ChannelStatusEnabled},
	}).Error)
	require.NoError(t, db.Create(&[]Ability{
		{ChannelId: 1743, Group: "vip", Model: "model-a", Enabled: true, Priority: &priority, Weight: 100},
		{ChannelId: 1744, Group: "vip", Model: "model-a", Enabled: true, Priority: &priority, Weight: 100},
	}).Error)
	require.NoError(t, db.Create(&ChannelSmartScheduleRouteState{
		ChannelId: 1744, GroupName: "vip", ModelName: "model-a", ParticipationSet: true,
	}).Error)

	assert.Equal(t, ChannelSmartScheduleAffinityInvalid,
		ChannelSmartScheduleAffinityEligibility("vip", "model-a", 1743, "/v1/chat/completions"))
	assert.Equal(t, ChannelSmartScheduleAffinityEligible,
		ChannelSmartScheduleAffinityEligibility("vip", "model-a", 1744, "/v1/chat/completions"))
}

func TestGetChannelSmartScheduleRuntimeTemporaryRoutesUsesSelectedRouteModel(t *testing.T) {
	db := setupChannelSmartScheduleRouteTestDB(t)
	const exactModel = "gemini-2.5-pro-thinking-2048"
	const wildcardModel = "gemini-2.5-pro-thinking-*"
	priority := int64(100)
	require.NoError(t, db.Create(&Channel{
		Id: 1751, Name: "runtime route", Status: common.ChannelStatusEnabled,
	}).Error)
	require.NoError(t, db.Create(&[]Ability{
		{ChannelId: 1751, Group: "exact", Model: exactModel, Enabled: true, Priority: &priority, Weight: 100},
		{ChannelId: 1751, Group: "exact", Model: wildcardModel, Enabled: true, Priority: &priority, Weight: 100},
		{ChannelId: 1751, Group: "wildcard", Model: wildcardModel, Enabled: true, Priority: &priority, Weight: 100},
		{ChannelId: 1751, Group: "inactive-exact", Model: exactModel, Enabled: true, Priority: &priority, Weight: 100},
		{ChannelId: 1751, Group: "inactive-exact", Model: wildcardModel, Enabled: true, Priority: &priority, Weight: 100},
	}).Error)
	require.NoError(t, db.Create(&[]ChannelSmartScheduleRouteState{
		{
			ChannelId: 1751, GroupName: "exact", ModelName: exactModel, ParticipationSet: true,
			TemporaryTrafficKind: ChannelSmartScheduleTemporaryTrafficExploration, TemporaryTrafficSince: 101,
		},
		{
			ChannelId: 1751, GroupName: "exact", ModelName: wildcardModel, ParticipationSet: true,
			TemporaryTrafficKind: ChannelSmartScheduleTemporaryTrafficExploration, TemporaryTrafficSince: 102,
		},
		{
			ChannelId: 1751, GroupName: "wildcard", ModelName: wildcardModel, ParticipationSet: true,
			TemporaryTrafficKind: ChannelSmartScheduleTemporaryTrafficExploration, TemporaryTrafficSince: 103,
		},
		{
			ChannelId: 1751, GroupName: "inactive-exact", ModelName: wildcardModel, ParticipationSet: true,
			TemporaryTrafficKind: ChannelSmartScheduleTemporaryTrafficExploration, TemporaryTrafficSince: 104,
		},
	}).Error)

	routes, err := GetChannelSmartScheduleRuntimeTemporaryRoutes(1751, exactModel)
	require.NoError(t, err)
	assert.Equal(t, map[string]ChannelSmartScheduleRuntimeTemporaryRoute{
		"exact":    {ModelName: exactModel, SampleSince: 101},
		"wildcard": {ModelName: wildcardModel, SampleSince: 103},
	}, routes)
}

func TestGetChannelSmartScheduleRuntimeTemporaryRoutesIncludesFixedPrimaryOnlyWhenDegradeAllowed(t *testing.T) {
	db := setupChannelSmartScheduleRouteTestDB(t)
	priority := int64(101)
	now := common.GetTimestamp()
	require.NoError(t, db.Create(&Channel{
		Id: 1752, Name: "fixed runtime route", Status: common.ChannelStatusEnabled,
	}).Error)
	require.NoError(t, db.Create(&[]Ability{
		{ChannelId: 1752, Group: "allow", Model: "model-a", Enabled: true, Priority: &priority, Weight: 1000},
		{ChannelId: 1752, Group: "strict", Model: "model-a", Enabled: true, Priority: &priority, Weight: 1000},
	}).Error)
	require.NoError(t, db.Create(&[]ChannelSmartScheduleRouteState{
		{
			ChannelId: 1752, GroupName: "allow", ModelName: "model-a", ParticipationSet: true,
			ManualPrimaryUntil: now + 600, ManualPrimaryAllowStabilityDegrade: true,
		},
		{
			ChannelId: 1752, GroupName: "strict", ModelName: "model-a", ParticipationSet: true,
			ManualPrimaryUntil: now + 600, ManualPrimaryAllowStabilityDegrade: false,
		},
	}).Error)

	routes, err := GetChannelSmartScheduleRuntimeTemporaryRoutes(1752, "model-a")
	require.NoError(t, err)
	assert.Equal(t, map[string]ChannelSmartScheduleRuntimeTemporaryRoute{
		"allow": {ModelName: "model-a"},
	}, routes)
}
