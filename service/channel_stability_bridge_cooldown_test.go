package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStabilityBridgeIsScopedToSelectedPool(t *testing.T) {
	const exact = "gemini-2.5-pro-thinking-2048"
	const other = "gemini-2.5-pro-thinking-4096"
	const wildcard = "gemini-2.5-pro-thinking-*"
	useChannelRateLimitCooldownRedis(t)
	setChannelRateLimitCooldownControlRevision(t, "pools")
	until := common.GetTimestamp() + 90
	ok, err := StartChannelGroupStabilityBridgeCooldownUntilIfControlRevision(t.Context(), 71, exact, "vip", until, "pools", 1)
	require.NoError(t, err)
	require.True(t, ok)
	resetChannelRateLimitCooldownLocalState()
	syncChannelRateLimitCooldownsFromRedis(t.Context(), common.RDB)
	for name, expected := range map[string]int64{exact: until, other: 0, wildcard: 0} {
		assert.Equal(t, expected, ChannelRateLimitCooldownUntilMatchingForGroup(71, name, "vip"), name)
		shared, err := ChannelRateLimitCooldownUntilMatchingFromRedisForGroup(t.Context(), 71, name, "vip")
		require.NoError(t, err)
		assert.Equal(t, expected, shared, name)
	}
	routes := []model.ChannelSmartScheduleRoute{{Group: "vip", Model: exact}, {Group: "vip", Model: wildcard}}
	snapshot := LoadChannelRateLimitMonitorSnapshot(t.Context())
	assert.Equal(t, []int{71}, snapshot.CooldownExclusions(routes)[model.ChannelSmartSchedulePoolKey{Group: "vip", Model: exact}])
	assert.Empty(t, snapshot.CooldownExclusions(routes)[model.ChannelSmartSchedulePoolKey{Group: "vip", Model: wildcard}])
	exclusions := channelCooldownsForRequest("vip", other, common.GetTimestamp())
	assert.Empty(t, exclusions.shared)
	assert.Empty(t, exclusions.byPool)

	ok, err = StartChannelGroupStabilityBridgeCooldownUntilIfControlRevision(t.Context(), 72, wildcard, "vip", until, "pools", 2)
	require.NoError(t, err)
	require.True(t, ok)
	exclusions = channelCooldownsForRequest("vip", exact, common.GetTimestamp())
	assert.Empty(t, exclusions.shared)
	assert.Equal(t, []int{71}, exclusions.byPool[exact])
	assert.Equal(t, []int{72}, exclusions.byPool[wildcard])

	// A real 429 still applies to all budget variants.
	require.True(t, StartChannelRateLimitCooldownIfControlRevision(71, exact, 30, "pools"))
	assert.Positive(t, ChannelRateLimitCooldownUntilMatching(71, other))
	assert.Equal(t, []int{71}, channelCooldownsForRequest("vip", other, common.GetTimestamp()).shared)
}

func TestChannelStabilityBridgeIsScopedToGroup(t *testing.T) {
	const (
		first    = "业务|一:VIP"
		second   = "业务|二:VIP"
		exact    = "gemini-2.5-pro-thinking-2048"
		other    = "gemini-2.5-pro-thinking-4096"
		wildcard = "gemini-2.5-pro-thinking-*"
	)
	useChannelRateLimitCooldownRedis(t)
	setChannelRateLimitCooldownControlRevision(t, "groups")
	ctx := t.Context()
	now := common.GetTimestamp()
	assertUntil := func(group, name string, want int64) {
		t.Helper()
		assert.Equal(t, want, ChannelRateLimitCooldownUntilMatchingForGroup(71, name, group), "%s/%s", group, name)
		shared, err := ChannelRateLimitCooldownUntilMatchingFromRedisForGroup(ctx, 71, name, group)
		require.NoError(t, err)
		assert.Equal(t, want, shared, "%s/%s", group, name)
	}

	ok, err := StartChannelGroupStabilityBridgeCooldownUntilIfControlRevision(ctx, 71, exact, first, now+90, "groups", 20)
	require.NoError(t, err)
	require.True(t, ok)
	// A previous gateway version may still have an unscoped bridge in Redis.
	require.NoError(t, common.RDB.ZAdd(ctx, channelRateLimitCooldownRedisKey,
		&redis.Z{Member: "stability:71|" + exact, Score: float64(now + 120)},
	).Err())
	resetChannelRateLimitCooldownLocalState()
	syncChannelRateLimitCooldownsFromRedis(ctx, common.RDB)
	assertUntil(first, exact, now+90)
	assertUntil(first, wildcard, 0)
	assertUntil(second, exact, 0)
	assertUntil("", exact, 0)
	exclusions := LoadChannelRateLimitMonitorSnapshot(ctx).CooldownExclusions([]model.ChannelSmartScheduleRoute{
		{Group: first, Model: exact}, {Group: second, Model: exact},
	})
	assert.Equal(t, []int{71}, exclusions[model.ChannelSmartSchedulePoolKey{Group: first, Model: exact}])
	assert.Empty(t, exclusions[model.ChannelSmartSchedulePoolKey{Group: second, Model: exact}])
	a := applyChannelRateLimitCooldownsForGroup(first, exact, model.ChannelSelectionOptions{})
	b := applyChannelRateLimitCooldownsForGroup(second, exact, model.ChannelSelectionOptions{})
	assert.Equal(t, map[string][]int{exact: {71}}, a.PoolCooldowns)
	assert.Empty(t, a.ExcludedChannelIds)
	assert.Empty(t, b.PoolCooldowns)
	assert.Empty(t, b.ExcludedChannelIds)

	// The same event sequence in another group has its own deadline.
	ok, err = StartChannelGroupStabilityBridgeCooldownUntilIfControlRevision(ctx, 71, exact, second, now+60, "groups", 20)
	require.NoError(t, err)
	require.True(t, ok)
	ok, err = StartChannelRateLimitCooldownUntilIfControlRevision(ctx, 71, exact, now+30, "groups", 19)
	require.NoError(t, err)
	require.True(t, ok)
	resetChannelRateLimitCooldownLocalState()
	syncChannelRateLimitCooldownsFromRedis(ctx, common.RDB)
	for group, deadline := range map[string]int64{first: now + 90, second: now + 60} {
		assertUntil(group, exact, deadline)
		assertUntil(group, other, now+30)
		options := applyChannelRateLimitCooldownsForGroup(group, other, model.ChannelSelectionOptions{})
		assert.Equal(t, []int{71}, options.ExcludedChannelIds)
	}

	// A manual pause covers the physical route, clearing bridges for both groups.
	_, err = UpdateChannelRateLimitBypass(ctx, 71, wildcard, 60)
	require.NoError(t, err)
	t.Cleanup(ClearChannelRateLimitBypasses)
	ok, err = StartChannelGroupStabilityBridgeCooldownUntilIfControlRevision(ctx, 71, exact, second, now+120, "groups", 21)
	require.NoError(t, err)
	assert.False(t, ok)
	_, err = UpdateChannelRateLimitBypass(ctx, 71, wildcard, 0)
	require.NoError(t, err)
	resetChannelRateLimitCooldownLocalState()
	syncChannelRateLimitCooldownsFromRedis(ctx, common.RDB)
	assertUntil(first, exact, 0)
	assertUntil(second, exact, 0)
	assert.Zero(t, ChannelRateLimitCooldownUntilMatching(71, other))
}

func TestChannelStabilityBridgeAutoAffinityUsesActualGroup(t *testing.T) {
	db := setupLogicalAffinityCooldownTest(t)
	configureRequestAutoGroupsTest(t)
	setChannelRateLimitCooldownControlRevision(t, "affinity")
	require.NoError(t, db.Create(&model.Channel{
		Id: 6, Name: "shared", Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled,
		Group: "vip,default", Models: "model-a",
	}).Error)
	for _, group := range []string{"vip", "default"} {
		require.NoError(t, db.Create(&model.Ability{
			ChannelId: 6, Group: group, Model: "model-a", Enabled: true, Priority: common.GetPointer(int64(3)), Weight: 100,
		}).Error)
		require.NoError(t, db.Create(&model.ChannelSmartScheduleRouteState{
			ChannelId: 6, GroupName: group, ModelName: "model-a", ParticipationSet: true,
		}).Error)
	}
	ok, err := StartChannelGroupStabilityBridgeCooldownUntilIfControlRevision(
		t.Context(), 6, "model-a", "vip", common.GetTimestamp()+90, "affinity", 0,
	)
	require.NoError(t, err)
	require.True(t, ok)
	ctx := newRequestAutoGroupsContext()
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	common.SetContextKey(ctx, constant.ContextKeyUserGroup, "default")
	common.SetContextKey(ctx, constant.ContextKeyTokenAutoGroups, []string{"vip", "default"})
	selected, group, _ := selectSessionAffinity(ctx, "model-a", "auto", 6, model.ChannelSelectionOptions{})
	require.NotNil(t, selected)
	assert.Equal(t, 6, selected.Id)
	assert.Equal(t, "default", group)
	assert.Equal(t, "default", common.GetContextKeyString(ctx, constant.ContextKeyAutoGroup))
}

func TestChannelStabilityBridgePreservesCooldownSources(t *testing.T) {
	for _, storage := range []string{"local", "redis"} {
		t.Run(storage, func(t *testing.T) {
			if storage == "redis" {
				useChannelRateLimitCooldownRedis(t)
			} else {
				originalRedis := common.RedisEnabled
				common.RedisEnabled = false
				t.Cleanup(func() { common.RedisEnabled = originalRedis })
				ClearChannelRateLimitCooldowns()
				t.Cleanup(ClearChannelRateLimitCooldowns)
			}
			setChannelRateLimitCooldownControlRevision(t, "cooldown-sources")
			ctx := context.Background()
			now := common.GetTimestamp()
			bridgeUntil := now + 90
			accepted, err := StartChannelGroupStabilityBridgeCooldownUntilIfControlRevision(
				ctx, 71, "model-a", "vip", bridgeUntil, "cooldown-sources", 0,
			)
			require.NoError(t, err)
			require.True(t, accepted)
			assert.Equal(t, []int{71}, applyChannelRateLimitCooldownsForGroup(
				"vip", "model-a", model.ChannelSelectionOptions{},
			).ExcludedChannelIds)
			for _, routeModel := range []string{"model-a", "model-*"} {
				assert.Equal(t, bridgeUntil, ChannelRateLimitCooldownUntilMatchingForGroup(71, routeModel, "vip"))
				assert.Zero(t, ChannelRateLimitCooldownUntilMatching(71, routeModel))
				if storage == "redis" {
					sharedUntil, readErr := ChannelRateLimitCooldownUntilMatchingFromRedisForGroup(ctx, 71, routeModel, "vip")
					require.NoError(t, readErr)
					assert.Equal(t, bridgeUntil, sharedUntil)
				}
			}

			// A real 429 can overlap with a longer stability bridge without inheriting its deadline.
			require.True(t, StartChannelRateLimitCooldownIfControlRevision(71, "model-a", 30, "cooldown-sources"))
			rateLimitUntil := ChannelRateLimitCooldownUntilMatching(71, "model-a")
			assert.Greater(t, rateLimitUntil, now)
			assert.Less(t, rateLimitUntil, bridgeUntil)
			accepted, err = StartChannelGroupStabilityBridgeCooldownUntilIfControlRevision(
				ctx, 71, "model-a", "vip", bridgeUntil+30, "cooldown-sources", 0,
			)
			require.NoError(t, err)
			require.True(t, accepted)
			assert.Equal(t, rateLimitUntil, ChannelRateLimitCooldownUntilMatching(71, "model-a"))

			if storage == "redis" {
				// Restore the process cache solely from shared Redis, as another gateway instance would.
				resetChannelRateLimitCooldownLocalState()
				syncChannelRateLimitCooldownsFromRedis(ctx, common.RDB)
			}
			for _, routeModel := range []string{"model-a", "model-*"} {
				assert.Equal(t, bridgeUntil+30, ChannelRateLimitCooldownUntilMatchingForGroup(71, routeModel, "vip"))
				assert.Equal(t, rateLimitUntil, ChannelRateLimitCooldownUntilMatching(71, routeModel))
			}

			// A pause must clear both sources and prevent either from being restored by a late event.
			_, err = UpdateChannelRateLimitBypass(ctx, 71, "model-*", 60)
			require.NoError(t, err)
			t.Cleanup(ClearChannelRateLimitBypasses)
			accepted, err = StartChannelGroupStabilityBridgeCooldownUntilIfControlRevision(
				ctx, 71, "model-a", "vip", bridgeUntil+60, "cooldown-sources", 0,
			)
			require.NoError(t, err)
			assert.False(t, accepted)
			assert.False(t, StartChannelRateLimitCooldownIfControlRevision(71, "model-a", 30, "cooldown-sources"))
			_, err = UpdateChannelRateLimitBypass(ctx, 71, "model-*", 0)
			require.NoError(t, err)
			if storage == "redis" {
				resetChannelRateLimitCooldownLocalState()
				syncChannelRateLimitCooldownsFromRedis(ctx, common.RDB)
			}
			assert.Zero(t, ChannelRateLimitCooldownUntilMatchingForGroup(71, "model-a", "vip"))
			assert.Zero(t, ChannelRateLimitCooldownUntilMatching(71, "model-*"))
		})
	}
}

func TestChannelStabilityBridgeRedisEventsDoNotSuppress429Events(t *testing.T) {
	useChannelRateLimitCooldownRedis(t)
	setChannelRateLimitCooldownControlRevision(t, "cooldown-event-sources")
	ctx := context.Background()
	now := common.GetTimestamp()
	accepted, err := StartChannelGroupStabilityBridgeCooldownUntilIfControlRevision(
		ctx, 72, "model-a", "vip", now+90, "cooldown-event-sources", 20,
	)
	require.NoError(t, err)
	require.True(t, accepted)
	// Replaying an earlier 429 must still preserve its own deadline and event order.
	accepted, err = StartChannelRateLimitCooldownUntilIfControlRevision(
		ctx, 72, "model-a", now+30, "cooldown-event-sources", 19,
	)
	require.NoError(t, err)
	require.True(t, accepted)
	assert.Equal(t, now+30, ChannelRateLimitCooldownUntilMatching(72, "model-a"))
	accepted, err = StartChannelGroupStabilityBridgeCooldownUntilIfControlRevision(
		ctx, 72, "model-a", "vip", now+120, "cooldown-event-sources", 20,
	)
	require.NoError(t, err)
	require.True(t, accepted)
	assert.Equal(t, now+90, ChannelRateLimitCooldownUntilMatchingForGroup(72, "model-a", "vip"))
	assert.Equal(t, now+30, ChannelRateLimitCooldownUntilMatching(72, "model-a"))

	result, err := ClearChannelRateLimitCooldownRoute(ctx, 72, "model-*")
	require.NoError(t, err)
	assert.True(t, result.Changed)
	resetChannelRateLimitCooldownLocalState()
	syncChannelRateLimitCooldownsFromRedis(ctx, common.RDB)
	assert.Zero(t, ChannelRateLimitCooldownUntilMatchingForGroup(72, "model-a", "vip"))
	assert.Zero(t, ChannelRateLimitCooldownUntilMatching(72, "model-*"))
}
