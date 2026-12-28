package service

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/cachex"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/samber/hot"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUnavailableAffinityBindingOnlyBlocksExplicitStrictMode(t *testing.T) {
	db := setupChannelSelectAutoGroupsTest(t)
	createChannelSelectAutoGroupsChannel(t, db, 2291, "default", "legacy-affinity-model")
	model.InitChannelCache()
	setting := operation_setting.GetChannelAffinitySetting()
	previous := *setting
	t.Cleanup(func() { *setting = previous })

	for _, mode := range []string{"", "strict"} {
		t.Run("mode="+mode, func(t *testing.T) {
			rule := operation_setting.ChannelAffinityRule{
				Name: t.Name(), ModelRegex: []string{"^legacy-affinity-model$"},
				KeySources:  []operation_setting.ChannelAffinityKeySource{{Type: "request_header", Key: "X-Session"}},
				SessionMode: mode, SkipRetryOnFailure: true, IncludeRuleName: true,
			}
			setting.Enabled = true
			setting.Rules = []operation_setting.ChannelAffinityRule{rule}
			key := buildChannelAffinityCacheKeySuffix(rule, "legacy-affinity-model", "default", t.Name())
			cache := getChannelAffinityCache()
			require.NoError(t, cache.SetWithTTL(key, cachex.VersionedID{ID: 999999}, time.Minute))
			t.Cleanup(func() { _, err := cache.DeleteMany([]string{key}); assert.NoError(t, err) })
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
			ctx.Request.Header.Set("X-Session", t.Name())
			selected, group, selectionErr := SelectChannelForRequest(ctx, "legacy-affinity-model", &RetryParam{
				Ctx: ctx, TokenGroup: "default", ModelName: "legacy-affinity-model", RequestPath: ctx.Request.URL.Path,
			})
			if mode == "strict" {
				require.NotNil(t, selectionErr)
				assert.Equal(t, "strict_session_binding_unavailable", selectionErr.Message)
				assert.Nil(t, selected)
				return
			}
			require.Nil(t, selectionErr)
			require.NotNil(t, selected)
			assert.Equal(t, 2291, selected.Id)
			assert.Equal(t, "default", group)
		})
	}
}

func setupFixedOrderSessionAffinity(t *testing.T, primaryState string) *operation_setting.ChannelAffinitySetting {
	t.Helper()
	db := setupLogicalAffinityCooldownTest(t)
	common.OptionMapRWMutex.Lock()
	common.OptionMap[model.ChannelMonitorSmartScheduleGroupPoliciesOption] = `[{
		"group":"vip","models":["model-a"],"stability_enabled":true,"immediate_ejection_enabled":true,
		"fixed_order":{"mode":"manual","channel_ids":[2292,2293,2294]}
	}]`
	common.OptionMapRWMutex.Unlock()
	for _, id := range []int{2292, 2293, 2294} {
		createChannelSelectAutoGroupsChannel(t, db, id, "vip", "model-a")
	}
	// The automatic priority would keep sending new sessions to the backup.
	require.NoError(t, db.Model(&model.Ability{}).Where("channel_id = ?", 2293).Update("priority", 10).Error)
	require.NoError(t, db.Create(&[]model.ChannelSmartScheduleRouteState{
		{ChannelId: 2292, GroupName: "vip", ModelName: "model-a", ParticipationSet: true, StabilityState: primaryState},
		{ChannelId: 2293, GroupName: "vip", ModelName: "model-a", ParticipationSet: true},
		{ChannelId: 2294, GroupName: "vip", ModelName: "model-a", ParticipationSet: true, StabilityState: model.ChannelSmartScheduleStabilityDegraded},
	}).Error)
	setting := operation_setting.GetChannelAffinitySetting()
	previous := *setting
	t.Cleanup(func() { *setting = previous })
	setting.Enabled = true
	return setting
}

func TestFixedOrderPreservesHealthySessionAffinity(t *testing.T) {
	setting := setupFixedOrderSessionAffinity(t, "")
	cache := getChannelAffinityCache()
	for _, cached := range []bool{false, true} {
		common.MemoryCacheEnabled = cached
		if cached {
			model.InitChannelCache()
		}
		for _, tc := range []struct {
			mode        string
			bound, want int
		}{
			{"prefer", 0, 2292},
			{"strict", 0, 2292},
			{"prefer", 2293, 2293},
			{"strict", 2293, 2293},
			{"prefer", 2294, 2292},
			{"strict", 2294, 0},
		} {
			t.Run(fmt.Sprintf("cache=%t/%s/bound=%d", cached, tc.mode, tc.bound), func(t *testing.T) {
				rule := operation_setting.ChannelAffinityRule{
					Name: t.Name(), ModelRegex: []string{"^model-a$"},
					KeySources:  []operation_setting.ChannelAffinityKeySource{{Type: "request_header", Key: "X-Session"}},
					SessionMode: tc.mode, IncludeRuleName: true,
				}
				setting.Rules = []operation_setting.ChannelAffinityRule{rule}
				if tc.bound != 0 {
					key := buildChannelAffinityCacheKeySuffix(rule, "model-a", "vip", t.Name())
					require.NoError(t, cache.SetWithTTL(key, cachex.VersionedID{ID: tc.bound}, time.Minute))
					t.Cleanup(func() { _, err := cache.DeleteMany([]string{key}); assert.NoError(t, err) })
				}
				ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
				ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
				ctx.Request.Header.Set("X-Session", t.Name())
				selected, group, selectionErr := SelectChannelForRequest(ctx, "model-a", &RetryParam{
					Ctx: ctx, TokenGroup: "vip", ModelName: "model-a", RequestPath: ctx.Request.URL.Path,
				})
				if tc.want == 0 {
					require.NotNil(t, selectionErr)
					assert.Equal(t, http.StatusServiceUnavailable, selectionErr.StatusCode)
					assert.Equal(t, "strict_session_binding_unavailable", selectionErr.Message)
					assert.Nil(t, selected)
					return
				}
				require.Nil(t, selectionErr)
				require.NotNil(t, selected)
				assert.Equal(t, tc.want, selected.Id)
				assert.Equal(t, "vip", group)
			})
		}
	}
}

func TestFixedOrderProtectedSelectionsDoNotBindSession(t *testing.T) {
	setting := setupFixedOrderSessionAffinity(t, model.ChannelSmartScheduleStabilityProbing)
	const trial, healthy, degraded = 2292, 2293, 2294
	for _, cached := range []bool{false, true} {
		common.MemoryCacheEnabled = cached
		if cached {
			model.InitChannelCache()
		}
		for _, tc := range []struct {
			name, mode                string
			first, retry, wantBinding int
			switchOnSuccess           bool
			reselected, websocket     bool
		}{
			{name: "trial", mode: "strict", first: trial, switchOnSuccess: true},
			{name: "degraded fallback", mode: "strict", first: degraded, switchOnSuccess: true},
			{name: "warm session retries on trial", mode: "prefer", first: healthy, retry: trial, wantBinding: healthy, switchOnSuccess: true},
			{name: "trial retries on healthy channel", mode: "prefer", first: trial, retry: healthy, wantBinding: healthy, switchOnSuccess: true},
			{name: "original trial cannot bind", mode: "prefer", first: trial, retry: healthy},
			{name: "saturated trial reselected before dispatch", mode: "prefer", first: trial, retry: healthy, reselected: true},
			{name: "websocket locks trial on retry", mode: "prefer", first: healthy, retry: trial, websocket: true, wantBinding: healthy},
		} {
			t.Run(fmt.Sprintf("cache=%t/%s", cached, tc.name), func(t *testing.T) {
				setting.SwitchOnSuccess = tc.switchOnSuccess
				setting.Rules = []operation_setting.ChannelAffinityRule{{
					Name: t.Name(), ModelRegex: []string{"^model-a$"},
					KeySources:  []operation_setting.ChannelAffinityKeySource{{Type: "request_header", Key: "X-Session"}},
					SessionMode: tc.mode, IncludeRuleName: true,
				}}
				ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
				ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
				ctx.Request.Header.Set("X-Session", t.Name())
				t.Cleanup(func() { ClearCurrentChannelAffinityCache(ctx) })
				if tc.first == healthy {
					_, found := GetPreferredChannelByAffinity(ctx, "model-a", "vip")
					require.False(t, found)
					RecordChannelAffinity(ctx, healthy)
				}
				param := &RetryParam{Ctx: ctx, TokenGroup: "vip", ModelName: "model-a", RequestPath: ctx.Request.URL.Path}
				for attempt, id := range []int{tc.first, tc.retry} {
					if id == 0 {
						break
					}
					// Force each attempt's eligible pool without relying on the trial percentage.
					param.SetRetry(attempt)
					param.IsRetry = attempt > 0 && !tc.reselected
					param.SelectionOptions = ChannelSelectionOptionsForRequest(ctx, 0)
					for _, other := range []int{trial, healthy, degraded} {
						if other != id {
							param.SelectionOptions.ExcludedChannelIds = append(param.SelectionOptions.ExcludedChannelIds, other)
						}
					}
					selected, _, selectionErr := SelectChannelForRequest(ctx, "model-a", param)
					require.Nil(t, selectionErr)
					require.NotNil(t, selected)
					require.Equal(t, id, selected.Id)
					ctx.Set("channel_id", selected.Id)
					if attempt == 0 && tc.reselected {
						continue
					}
					BeginChannelMonitorPerformanceAttempt(ctx, time.Now())
				}
				if tc.websocket {
					RecordChannelAffinity(ctx, tc.retry)
				} else {
					RecordChannelAffinity(ctx, tc.first)
				}
				next, _ := gin.CreateTestContext(httptest.NewRecorder())
				next.Request = ctx.Request
				bound, found := GetPreferredChannelByAffinity(next, "model-a", "vip")
				assert.Equal(t, tc.wantBinding != 0, found)
				assert.Equal(t, tc.wantBinding, bound)
				selected, _, selectionErr := SelectChannelForRequest(next, "model-a", &RetryParam{
					Ctx: next, TokenGroup: "vip", ModelName: "model-a", RequestPath: next.Request.URL.Path,
					SelectionOptions: model.ChannelSelectionOptions{ExcludedChannelIds: []int{trial}},
				})
				require.Nil(t, selectionErr)
				require.NotNil(t, selected)
				assert.Equal(t, healthy, selected.Id)
			})
		}
	}
}

func TestClearSessionAffinityRemovesOnlyMatchingBindingsAndVersions(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	previous := getChannelAffinityCache()
	setting := operation_setting.GetChannelAffinitySetting()
	original := *setting
	t.Cleanup(func() {
		channelAffinityCache = previous
		*setting = original
		require.NoError(t, client.Close())
	})
	cache := cachex.NewVersionedIDCache(cachex.HybridCacheConfig[cachex.VersionedID]{
		Namespace: cachex.Namespace(channelAffinityCacheNamespace), Redis: client,
	})
	channelAffinityCache = cache
	legacy := cachex.NewHybridCache[int](cachex.HybridCacheConfig[int]{
		Namespace: cachex.Namespace(channelAffinityCacheNamespace), Redis: client, RedisCodec: cachex.IntCodec{},
	})
	rule := operation_setting.ChannelAffinityRule{Name: "trace*?[*]", IncludeRuleName: true}
	other := operation_setting.ChannelAffinityRule{Name: "trace-ab*", IncludeRuleName: true}
	setting.Rules = []operation_setting.ChannelAffinityRule{rule, other}
	key := buildChannelAffinityCacheKeySuffix(rule, "model-a", "vip", "current")
	otherKey := buildChannelAffinityCacheKeySuffix(other, "model-a", "vip", "other")
	old := cachex.VersionedID{ID: 2293, Version: common.GetUUID(), GroupID: 9800}
	for _, name := range []string{key, otherKey, rule.Name + "-more:preserved"} {
		changed, err := cache.CompareAndSwap(name, cachex.VersionedID{}, old, time.Minute)
		require.NoError(t, err)
		require.True(t, changed)
	}
	require.NoError(t, legacy.SetWithTTL(rule.Name+":legacy", old.ID, time.Minute))
	deleted, err := ClearChannelAffinityCacheByRuleName(rule.Name)
	require.NoError(t, err)
	assert.Equal(t, 2, deleted, "one current and one legacy binding")
	assert.Len(t, server.Keys(), 4, "two unrelated bindings and their versions remain")
	kept, found, err := cache.Get(otherKey)
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, old, kept)

	// The old writer only sets the integer. It must not revive a stale
	// revision if it reuses the same channel after administrative clearing.
	require.NoError(t, legacy.SetWithTTL(key, old.ID, time.Minute))
	rebound, found, err := cache.Get(key)
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, cachex.VersionedID{ID: old.ID}, rebound)
	changed, err := cache.CompareAndSwap(key, old, cachex.VersionedID{}, 0)
	require.NoError(t, err)
	assert.False(t, changed)
	assert.Equal(t, 3, ClearChannelAffinityCacheAll())
	assert.Empty(t, server.Keys())

	// An older client can delete just the ID between SCAN and deletion.
	// Clear its metadata without counting a binding that no longer exists.
	changed, err = cache.CompareAndSwap(key, cachex.VersionedID{}, old, time.Minute)
	require.NoError(t, err)
	require.True(t, changed)
	_, err = legacy.DeleteMany([]string{key})
	require.NoError(t, err)
	result, err := cache.DeleteMany([]string{key, cache.FullKey(key)})
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{cache.FullKey(key): false}, result)
	assert.Empty(t, server.Keys())
}

func TestClearSessionAffinityIsolatesColonRulesAndAmbiguousLegacyKeys(t *testing.T) {
	previous := getChannelAffinityCache()
	setting := operation_setting.GetChannelAffinitySetting()
	original := *setting
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() {
		channelAffinityCache = previous
		*setting = original
		require.NoError(t, client.Close())
	})
	plain := operation_setting.ChannelAffinityRule{
		Name: "trace", IncludeRuleName: true, ModelRegex: []string{"^model-a$"},
		KeySources: []operation_setting.ChannelAffinityKeySource{{Type: "context_string", Key: "trace"}},
	}
	nested := plain
	nested.Name = "trace:backup"
	nested.ModelRegex = []string{"^model-b$"}
	setting.Enabled = true
	setting.Rules = []operation_setting.ChannelAffinityRule{plain, nested}

	for _, backend := range []string{"memory", "redis"} {
		t.Run(backend, func(t *testing.T) {
			cache := cachex.NewVersionedIDCache(cachex.HybridCacheConfig[cachex.VersionedID]{
				Namespace: cachex.Namespace(channelAffinityCacheNamespace), Redis: client,
				RedisEnabled: func() bool { return backend == "redis" },
				Memory: func() *hot.HotCache[string, cachex.VersionedID] {
					return hot.NewHotCache[string, cachex.VersionedID](hot.LRU, 8).Build()
				},
			})
			channelAffinityCache = cache
			// The old format could represent either of the two requests below.
			require.NoError(t, cache.SetWithTTL("trace:backup:current", cachex.VersionedID{ID: 11}, time.Minute))
			require.NoError(t, cache.SetWithTTL("trace:ordinary", cachex.VersionedID{ID: 12}, time.Minute))
			for _, tc := range []struct {
				model, value string
				id           int
			}{
				{"model-a", "backup:current", 21},
				{"model-b", "current", 22},
			} {
				ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
				ctx.Set("trace", tc.value)
				_, found := GetPreferredChannelByAffinity(ctx, tc.model, "vip")
				require.False(t, found, "neither rule should reuse the ambiguous legacy ID")
				key, _, matched := getChannelAffinityContext(ctx)
				require.True(t, matched)
				next := cachex.VersionedID{ID: tc.id, Version: common.GetUUID()}
				changed, err := cache.CompareAndSwap(key, cachex.VersionedID{}, next, time.Minute)
				require.NoError(t, err)
				require.True(t, changed)
				id, found := GetPreferredChannelByAffinity(ctx, tc.model, "vip")
				require.True(t, found)
				assert.Equal(t, tc.id, id)
			}
			stats := GetChannelAffinityCacheStats()
			assert.Equal(t, 4, stats.Total)
			assert.Equal(t, 1, stats.Unknown)
			assert.Equal(t, map[string]int{plain.Name: 2, nested.Name: 1}, stats.ByRuleName)
			deleted, err := ClearChannelAffinityCacheByRuleName(plain.Name)
			require.NoError(t, err)
			assert.Equal(t, 2, deleted)
			assert.Equal(t, map[string]int{plain.Name: 0, nested.Name: 1}, GetChannelAffinityCacheStats().ByRuleName)
			deleted, err = ClearChannelAffinityCacheByRuleName(nested.Name)
			require.NoError(t, err)
			assert.Equal(t, 1, deleted)
			legacy, found, err := cache.Get("trace:backup:current")
			require.NoError(t, err)
			require.True(t, found)
			assert.Equal(t, 11, legacy.ID)
			assert.Equal(t, 1, ClearChannelAffinityCacheAll())
			assert.Empty(t, server.Keys(), "no orphaned versions")

			scoped := plain
			scoped.IncludeModelName, scoped.IncludeUsingGroup = true, true
			scoped.ModelRegex = []string{"^gpt-.*$"}
			setting.Rules = []operation_setting.ChannelAffinityRule{scoped, nested}
			t.Cleanup(func() { setting.Rules = []operation_setting.ChannelAffinityRule{plain, nested} })
			require.NoError(t, cache.SetWithTTL("trace:gpt-test:vip:ordinary", cachex.VersionedID{ID: 31}, time.Minute))
			require.NoError(t, cache.SetWithTTL("trace:gpt-test:vip:vip:s1", cachex.VersionedID{ID: 32}, time.Minute))
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			ctx.Set("trace", "ordinary")
			id, found := GetPreferredChannelByAffinity(ctx, "gpt-test", "vip")
			require.True(t, found)
			assert.Equal(t, 31, id)
			for _, tc := range []struct {
				model, group, value string
				id                  int
			}{
				{"gpt-test", "vip", "vip:s1", 41},
				{"gpt-test:vip", "vip", "s1", 42},
				{"gpt-test", "vip:vip", "s1", 43},
			} {
				ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
				ctx.Set("trace", tc.value)
				_, found := GetPreferredChannelByAffinity(ctx, tc.model, tc.group)
				require.False(t, found, "ambiguous legacy and sibling bindings must not be reused")
				RecordChannelAffinity(ctx, tc.id)
				id, found := GetPreferredChannelByAffinity(ctx, tc.model, tc.group)
				require.True(t, found)
				assert.Equal(t, tc.id, id)
			}
			assert.Equal(t, 5, GetChannelAffinityCacheStats().ByRuleName[scoped.Name])
			deleted, err = ClearChannelAffinityCacheByRuleName(scoped.Name)
			require.NoError(t, err)
			assert.Equal(t, 5, deleted)
			assert.Zero(t, GetChannelAffinityCacheStats().Total)
			assert.Empty(t, server.Keys())
		})
	}
}

func TestSessionAffinityHandoff(t *testing.T) {
	const primary, backup = 2292, 2293
	setting := setupFixedOrderSessionAffinity(t, "")
	setting.KeepOnChannelDisabled = true
	original := getChannelAffinityCache()
	t.Cleanup(func() { channelAffinityCache = original })
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	shared := cachex.NewVersionedIDCache(cachex.HybridCacheConfig[cachex.VersionedID]{
		Namespace: cachex.Namespace(channelAffinityCacheNamespace), Redis: client,
	})
	t.Run("redis/legacy integer reader and writer", func(t *testing.T) {
		legacy := cachex.NewHybridCache[int](cachex.HybridCacheConfig[int]{
			Namespace: cachex.Namespace(channelAffinityCacheNamespace), Redis: client, RedisCodec: cachex.IntCodec{},
		})
		key := t.Name()
		t.Cleanup(func() { _, err := shared.DeleteMany([]string{key}); assert.NoError(t, err) })
		require.NoError(t, legacy.SetWithTTL(key, primary, time.Minute))
		old, found, err := shared.Get(key)
		require.NoError(t, err)
		require.True(t, found)
		require.Equal(t, primary, old.ID)
		next := cachex.VersionedID{ID: backup, Version: common.GetUUID()}
		changed, err := shared.CompareAndSwap(key, old, next, time.Minute)
		require.NoError(t, err)
		require.True(t, changed)
		id, found, err := legacy.Get(key)
		require.NoError(t, err)
		require.True(t, found)
		require.Equal(t, backup, id)
		require.NoError(t, legacy.SetWithTTL(key, primary, time.Minute))
		changed, err = shared.CompareAndSwap(key, next, cachex.VersionedID{}, 0)
		require.NoError(t, err)
		assert.False(t, changed)
		updated, found, err := shared.Get(key)
		require.NoError(t, err)
		require.True(t, found)
		assert.Equal(t, old, updated)
	})
	for _, store := range []struct {
		name  string
		cache *cachex.VersionedIDCache
	}{{"memory", original}, {"redis", shared}} {
		channelAffinityCache = store.cache
		for _, tc := range []struct {
			name                            string
			strict, switchOff, failedRelay  bool
			primaryFirst, roundTrip, cooled bool
			end                             relaycommon.StreamEndReason
			noEvent                         bool
			want                            int
		}{
			{name: "older request finishes after handoff", want: backup},
			{name: "overlapping first requests", strict: true, want: backup},
			{name: "degraded first request completes first", strict: true, primaryFirst: true, want: backup},
			{name: "429 starts before completion", strict: true, cooled: true, want: backup},
			{name: "two handoffs return to primary", roundTrip: true, want: primary},
			{name: "keep previous binding", switchOff: true, want: primary},
			{name: "stream timed out after HTTP 200", end: relaycommon.StreamEndReasonTimeout, want: primary},
			{name: "EOF before required terminal", end: relaycommon.StreamEndReasonEOF, want: primary},
			{name: "empty stream", end: relaycommon.StreamEndReasonDone, noEvent: true, want: primary},
			{name: "normal DONE marker", end: relaycommon.StreamEndReasonDone, want: backup},
			{name: "relay stopped after HTTP 200", failedRelay: true, want: primary},
		} {
			t.Run(store.name+"/"+tc.name, func(t *testing.T) {
				mode := "prefer"
				if tc.strict {
					mode = "strict"
				}
				setting.SwitchOnSuccess = !tc.switchOff
				rule := operation_setting.ChannelAffinityRule{
					Name: t.Name(), ModelRegex: []string{"^model-a$"}, SessionMode: mode, IncludeRuleName: true,
					KeySources: []operation_setting.ChannelAffinityKeySource{{Type: "request_header", Key: "X-Session"}},
				}
				setting.Rules = []operation_setting.ChannelAffinityRule{rule}
				key := buildChannelAffinityCacheKeySuffix(rule, "model-a", "vip", t.Name())
				t.Cleanup(func() { _, err := store.cache.DeleteMany([]string{key}); assert.NoError(t, err) })
				if !tc.strict {
					require.NoError(t, store.cache.SetWithTTL(key, cachex.VersionedID{ID: primary}, time.Minute))
				}
				selectRequest := func(want int) *gin.Context {
					t.Helper()
					c, _ := gin.CreateTestContext(httptest.NewRecorder())
					c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
					c.Request.Header.Set("X-Session", t.Name())
					ch, group, err := SelectChannelForRequest(c, "model-a", &RetryParam{
						Ctx: c, TokenGroup: "vip", ModelName: "model-a", RequestPath: c.Request.URL.Path,
						SelectionOptions: ChannelSelectionOptionsForRequest(c, 0),
					})
					require.Nil(t, err)
					require.NotNil(t, ch)
					require.Equal(t, want, ch.Id)
					c.Set("channel_id", ch.Id)
					RequestPolicy(c).BeginAttempt(ch, group)
					return c
				}
				changeHealth := func(id int, state string) {
					t.Helper()
					require.NoError(t, model.DB.Model(&model.ChannelSmartScheduleRouteState{}).
						Where("channel_id = ?", id).Update("stability_state", state).Error)
				}
				changeHealth(primary, "")
				older := selectRequest(primary)
				if tc.cooled {
					StartChannelRateLimitCooldown(primary, "model-a", 120)
					t.Cleanup(ClearChannelRateLimitCooldowns)
				} else {
					changeHealth(primary, model.ChannelSmartScheduleStabilityDegraded)
				}
				newer := selectRequest(backup)
				if tc.primaryFirst || tc.cooled {
					MarkRequestPolicySuccess(older, nil)
					RecordChannelAffinity(older, primary)
					_, found, err := store.cache.Get(key)
					require.NoError(t, err)
					require.False(t, found, "a route lost eligibility while the request was in flight")
				}
				if tc.roundTrip {
					// Two requests saw A and took B. One is still in flight
					// when a third request moves the binding from B back to A.
					first := selectRequest(backup)
					MarkRequestPolicySuccess(first, nil)
					RecordChannelAffinity(first, backup)
					changeHealth(primary, "")
					selectRequest(backup)
					changeHealth(backup, model.ChannelSmartScheduleStabilityDegraded)
					back := selectRequest(primary)
					MarkRequestPolicySuccess(back, nil)
					RecordChannelAffinity(back, primary)
					changeHealth(backup, "")
					assert.False(t, ClearCurrentChannelAffinityCache(older))
				}
				if tc.end != "" {
					stream := relaycommon.NewStreamStatus()
					stream.RequireTerminal()
					if tc.noEvent {
						stream.MarkNoEvent("", 0)
					}
					stream.SetEndReason(tc.end, nil)
					MarkRequestPolicySuccess(newer, stream)
				} else if !tc.failedRelay {
					MarkRequestPolicySuccess(newer, nil)
				}
				RecordChannelAffinity(newer, backup)
				bound, found, err := store.cache.Get(key)
				require.NoError(t, err)
				require.True(t, found)
				require.Equal(t, tc.want, bound.ID)
				if tc.want == backup {
					MarkRequestPolicySuccess(older, nil)
					RecordChannelAffinity(older, primary)
					assert.False(t, ClearCurrentChannelAffinityCache(older))
					selectRequest(backup)
					changeHealth(primary, "")
					selectRequest(backup)
				}
			})
		}
	}
}
