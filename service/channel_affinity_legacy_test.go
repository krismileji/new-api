package service

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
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
			require.NoError(t, cache.SetWithTTL(key, 999999, time.Minute))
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
	// Initialize dialect-specific column names for uncached channel selection.
	t.Setenv("LOG_SQL_DSN", "")
	require.NoError(t, model.InitLogDB())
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
					require.NoError(t, cache.SetWithTTL(key, tc.bound, time.Minute))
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
