package controller

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	taskdto "github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRelayFastFailureRetryBudgetDoesNotConsumeOrdinaryRetry(t *testing.T) {
	policy := channelSmartScheduleTestGroupPolicy(
		"vip", channelMonitorSmartScheduleStrategySmart, true,
		channelMonitorSmartScheduleApplyPriorityWeight, []string{"model-a"}, 5, 80, 30,
	)
	count := 2
	delayMs := 750
	policy.FastFailureSameChannelRetryCount = &count
	policy.FastFailureRetryDelayMs = &delayMs
	budget := &relayFastFailureRetryBudget{
		loaded:   true,
		enabled:  true,
		policies: smartScheduleGroupPolicies{policy},
	}

	decision, delay := budget.decide(
		"vip", "model-a", 7, time.Second, true, false, http.StatusBadGateway,
	)
	assert.Equal(t, relayRetryFastFailureSameChannel, decision)
	assert.Equal(t, 750*time.Millisecond, delay)
	decision, delay = budget.decide(
		"vip", "model-a", 7, 500*time.Millisecond, true, false, http.StatusBadGateway,
	)
	assert.Equal(t, relayRetryFastFailureSameChannel, decision)
	assert.Equal(t, 750*time.Millisecond, delay)
	decision, delay = budget.decide(
		"vip", "model-a", 7, 500*time.Millisecond, true, false, http.StatusBadGateway,
	)
	assert.Equal(t, relayRetryNone, decision)
	assert.Zero(t, delay)

	decision, delay = budget.decide(
		"vip", "model-a", 7, 500*time.Millisecond, true, true, http.StatusBadGateway,
	)
	assert.Equal(t, relayRetryOrdinary, decision)
	assert.Zero(t, delay)
	decision, delay = budget.decide(
		"vip", "model-a", 7, 500*time.Millisecond, true, false, http.StatusBadGateway,
	)
	assert.Equal(t, relayRetryFastFailureSameChannel, decision)
	assert.Equal(t, 750*time.Millisecond, delay)
}

func TestRelaySlowFailureRetry(t *testing.T) {
	policy := channelSmartScheduleTestGroupPolicy("vip", channelMonitorSmartScheduleStrategySmart, false,
		channelMonitorSmartScheduleApplyPriorityWeight, []string{"model-a"}, 5, 80, 30)
	policy.FastFailureSeconds = common.GetPointer(3.0)
	policy.FastFailureSameChannelRetryCount = common.GetPointer(0)
	policy.SlowFailureSameChannelRetryCount = common.GetPointer(1)
	policy.SlowFailureRetryDelayMs = common.GetPointer(1000)
	policy.SlowFailureRetryMaxSeconds = common.GetPointer(120)
	policy.SlowFailureRetryStatusCodes = &[]int{502, 503}
	for _, tc := range []struct {
		name     string
		duration time.Duration
		status   int
		want     relayRetryDecision
	}{
		{"fast boundary stays fast", 3 * time.Second, 502, relayRetryNone},
		{"past fast boundary", 3*time.Second + 1, 503, relayRetrySlowFailureSameChannel},
		{"upstream queue rejection", 40 * time.Second, 502, relayRetrySlowFailureSameChannel},
		{"unlisted status", 40 * time.Second, 500, relayRetryNone},
		{"rate limit disabled separately", 40 * time.Second, 429, relayRetryNone},
		{"delay reaches deadline", 119 * time.Second, 502, relayRetryNone},
	} {
		t.Run(tc.name, func(t *testing.T) {
			budget := relayFastFailureRetryBudget{loaded: true, enabled: true, policies: smartScheduleGroupPolicies{policy}, firstAttemptAt: time.Now().Add(-tc.duration)}
			decision, delay := budget.decide("vip", "model-a", 7, tc.duration, true, false, tc.status)
			require.Equal(t, tc.want, decision)
			if tc.want == relayRetrySlowFailureSameChannel {
				assert.Equal(t, time.Second, delay)
				decision, _ = budget.decide("vip", "model-a", 7, tc.duration, true, true, tc.status)
				assert.Equal(t, relayRetryOrdinary, decision)
			} else {
				assert.Zero(t, delay)
			}
		})
	}
	t.Run("only the selected model pool enables slow retry", func(t *testing.T) {
		ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
		ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
		observe := service.ChannelSelectionOptionsForRequest(ctx, 0).ObserveRouting
		budget := relayFastFailureRetryBudget{ctx: ctx, loaded: true, enabled: true, policies: smartScheduleGroupPolicies{policy}, firstAttemptAt: time.Now().Add(-40 * time.Second)}
		observe(model.ChannelRoutingDecision{Source: "smart_schedule", Group: "vip", Model: "model-a@high", ChannelID: 7})
		decision, _ := budget.decide("vip", "model-a@high", 7, 40*time.Second, true, false, 502)
		assert.Equal(t, relayRetryNone, decision)
		observe(model.ChannelRoutingDecision{Source: "smart_schedule", Group: "vip", Model: "model-a", ChannelID: 7})
		decision, _ = budget.decide("vip", "model-a@high", 7, 40*time.Second, true, false, 502)
		assert.Equal(t, relayRetrySlowFailureSameChannel, decision)
	})
	policy.FastFailureSameChannelRetryCount = common.GetPointer(2)
	policy.SlowFailureRetryStatusCodes = &[]int{500}
	budget := relayFastFailureRetryBudget{loaded: true, enabled: true, policies: smartScheduleGroupPolicies{policy}, rateLimitRetryCount: 1}
	budget.beginAttempt()
	for _, tc := range []struct {
		duration time.Duration
		status   int
		want     relayRetryDecision
	}{
		{time.Second, 502, relayRetryFastFailureSameChannel},
		{10 * time.Second, 502, relayRetryNone},
		{10 * time.Second, 500, relayRetrySlowFailureSameChannel},
		{10 * time.Second, 429, relayRetryFastFailureSameChannel},
		{time.Second, 502, relayRetryNone},
	} {
		decision, _ := budget.decide("vip", "model-a", 7, tc.duration, true, false, tc.status)
		require.Equal(t, tc.want, decision)
	}
	// Ordinary fallback resets per-channel attempts, never the request clock.
	budget.firstAttemptAt = time.Now().Add(-120 * time.Second)
	decision, _ := budget.decide("vip", "model-a", 7, 40*time.Second, true, true, 500)
	require.Equal(t, relayRetryOrdinary, decision)
	decision, _ = budget.decide("vip", "model-a", 8, 40*time.Second, true, false, 500)
	assert.Equal(t, relayRetryNone, decision)
}

func TestUnavailableSameChannelRetryConsumesOrdinaryRetryBeforeRerouting(t *testing.T) {
	retry := 2
	retryParam := &service.RetryParam{Retry: &retry}
	routing := newRelayRetryRouting()
	routing.sameChannelRetryUnavailable = true
	budget := &relayFastFailureRetryBudget{channelID: 7, used: 3}

	handled, retryAllowed := resolveUnavailableSameChannelRetry(
		routing, retryParam, budget, true,
	)

	require.True(t, handled)
	require.True(t, retryAllowed)
	assert.Equal(t, 3, retryParam.GetRetry())
	assert.False(t, routing.takeSameChannelRetryUnavailable())
	assert.Zero(t, budget.channelID)
	assert.Zero(t, budget.used)
}

func TestUnavailableSameChannelRetryStopsWhenOrdinaryBudgetIsExhausted(t *testing.T) {
	retry := 6
	retryParam := &service.RetryParam{Retry: &retry}
	routing := newRelayRetryRouting()
	routing.sameChannelRetryUnavailable = true

	handled, retryAllowed := resolveUnavailableSameChannelRetry(
		routing, retryParam, &relayFastFailureRetryBudget{}, false,
	)

	require.True(t, handled)
	assert.False(t, retryAllowed)
	assert.Equal(t, 6, retryParam.GetRetry())
}

func TestRelayFastFailureRetryBudgetRequiresMatchingFastFailure(t *testing.T) {
	policy := channelSmartScheduleTestGroupPolicy(
		"vip", channelMonitorSmartScheduleStrategySmart, true,
		channelMonitorSmartScheduleApplyPriorityWeight, []string{"model-a"}, 5, 80, 30,
	)
	count := 1
	policy.FastFailureSameChannelRetryCount = &count

	for _, test := range []struct {
		name      string
		enabled   bool
		group     string
		modelName string
		duration  time.Duration
	}{
		{name: "disabled schedule", enabled: false, group: "vip", modelName: "model-a", duration: time.Millisecond},
		{name: "different group", enabled: true, group: "default", modelName: "model-a", duration: time.Millisecond},
		{name: "different model", enabled: true, group: "vip", modelName: "model-b", duration: time.Millisecond},
		{name: "slow failure", enabled: true, group: "vip", modelName: "model-a", duration: time.Second + time.Millisecond},
	} {
		t.Run(test.name, func(t *testing.T) {
			budget := &relayFastFailureRetryBudget{
				loaded:   true,
				enabled:  test.enabled,
				policies: smartScheduleGroupPolicies{policy},
			}
			decision, delay := budget.decide(
				test.group, test.modelName, 7, test.duration, true, true, http.StatusBadGateway,
			)
			assert.Equal(t, relayRetryOrdinary, decision)
			assert.Zero(t, delay)
		})
	}
}

func TestRelayFastFailureRetryBudgetLoadsPolicyForSelectedAutoGroup(t *testing.T) {
	policy := channelSmartScheduleTestGroupPolicy(
		"vip", channelMonitorSmartScheduleStrategySmart, true,
		channelMonitorSmartScheduleApplyPriorityWeight, []string{"model-a"}, 5, 80, 30,
	)
	count := 1
	policy.FastFailureSameChannelRetryCount = &count
	useChannelMonitorOptionMap(t, map[string]string{
		channelMonitorSmartScheduleEnabledOption:       "true",
		channelMonitorSmartScheduleGroupPoliciesOption: channelSmartScheduleTestGroupPoliciesJSON(t, policy),
	})
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	common.SetContextKey(ctx, constant.ContextKeyAutoGroup, "vip")

	budget := &relayFastFailureRetryBudget{}
	decision, delay := budget.decide(
		relayRetryGroup(ctx, "auto"), "model-a", 7, time.Millisecond, true, false, http.StatusBadGateway,
	)
	assert.Equal(t, relayRetryFastFailureSameChannel, decision)
	assert.Equal(t, time.Second, delay)
}

func TestRelayFastFailureRetryBudgetWithStabilityProtectionDisabled(t *testing.T) {
	for _, test := range []struct {
		name    string
		count   int
		delayMs int
	}{
		{name: "configured retries", count: 2, delayMs: 750},
		{name: "zero disables retries", count: 0, delayMs: 750},
		{name: "zero delay retries immediately", count: 1, delayMs: 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			policy := channelSmartScheduleTestGroupPolicy(
				"vip", channelMonitorSmartScheduleStrategySmart, false,
				channelMonitorSmartScheduleApplyPriorityWeight, []string{"model-a"}, 5, 80, 30,
			)
			fastSeconds, slowSeconds := 15.0, 60.0
			policy.FastFailureSeconds = &fastSeconds
			policy.SlowFailureSeconds = &slowSeconds
			policy.FastFailureSameChannelRetryCount = &test.count
			policy.FastFailureRetryDelayMs = &test.delayMs
			useChannelMonitorOptionMap(t, map[string]string{
				channelMonitorSmartScheduleEnabledOption:       "true",
				channelMonitorSmartScheduleGroupPoliciesOption: channelSmartScheduleTestGroupPoliciesJSON(t, policy),
			})

			budget := &relayFastFailureRetryBudget{}
			for range test.count {
				decision, delay := budget.decide("vip", "model-a", 7, 15*time.Second, true, false, http.StatusBadGateway)
				require.Equal(t, relayRetryFastFailureSameChannel, decision)
				assert.Equal(t, time.Duration(test.delayMs)*time.Millisecond, delay)
			}
			decision, delay := budget.decide("vip", "model-a", 7, time.Second, true, false, http.StatusBadGateway)
			assert.Equal(t, relayRetryNone, decision)
			assert.Zero(t, delay)
		})
	}
}

func TestWaitForRelayFastFailureRetryHonorsCancellationAndZeroDelay(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	budget := relayFastFailureRetryBudget{}
	assert.False(t, budget.waitForSameChannelRetry(ctx, time.Hour))
	assert.False(t, budget.waitForSameChannelRetry(ctx, 0))
	assert.True(t, budget.waitForSameChannelRetry(context.Background(), 0))
}

func TestRelaySlowFailureRetryRequiresUpstreamRejection(t *testing.T) {
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	service.BeginChannelDailyCostAttempt(ctx, 7)
	common.SetContextKey(ctx, service.UpstreamResponseStatusContextKey, 502)
	assert.Zero(t, sameChannelRetryStatus(ctx, 502, true), "no dispatch")
	service.MarkChannelDailyCostRequestDispatched(ctx)
	assert.Equal(t, 502, sameChannelRetryStatus(ctx, 502, true))
	assert.Equal(t, 502, sameChannelRetryStatus(ctx, 503, true), "use the upstream status before channel mapping")
	assert.Zero(t, sameChannelRetryStatus(ctx, 502, false), "locked task")
	common.SetContextKey(ctx, service.UpstreamResponseStatusContextKey, 400)
	assert.Zero(t, sameChannelRetryStatus(ctx, 502, true), "mapping a client error to 502 cannot allow slow replay")
	common.SetContextKey(ctx, service.UpstreamResponseStatusContextKey, 200)
	assert.Zero(t, sameChannelRetryStatus(ctx, 502, true), "accepted but unreadable response")
	resetRelayAttemptResponseState(ctx)
	assert.Zero(t, sameChannelRetryStatus(ctx, 502, true), "local transport error")
}

func TestFastFailureSameChannelRetrySkipsDeterministicChannelConfigurationErrors(t *testing.T) {
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())

	for _, errorCode := range []types.ErrorCode{
		types.ErrorCodeChannelInvalidBaseURL,
		types.ErrorCodeChannelParamOverrideInvalid,
		types.ErrorCodeChannelHeaderOverrideInvalid,
		types.ErrorCodeChannelModelMappedError,
	} {
		apiErr := types.NewErrorWithStatusCode(errors.New("invalid channel configuration"), errorCode, http.StatusBadGateway)
		assert.False(t, isFastFailureSameChannelRetryable(ctx, apiErr), string(errorCode))
	}
}

func TestRelayRateLimitRetryIgnoresDurationButKeepsBudgetAndPolicy(t *testing.T) {
	policy := channelSmartScheduleTestGroupPolicy("vip", channelMonitorSmartScheduleStrategySmart, false, channelMonitorSmartScheduleApplyPriorityWeight, []string{"model-a"}, 5, 80, 30)
	policy.FastFailureSameChannelRetryCount = common.GetPointer(0)
	budget := &relayFastFailureRetryBudget{loaded: true, enabled: true, policies: smartScheduleGroupPolicies{policy}, rateLimitRetryCount: 2, rateLimitRetryDelayMs: 750}
	for range 2 {
		decision, delay := budget.decide("vip", "model-a", 7, time.Minute, true, true, http.StatusTooManyRequests)
		require.Equal(t, relayRetryFastFailureSameChannel, decision)
		assert.Equal(t, 750*time.Millisecond, delay)
	}
	decision, _ := budget.decide("vip", "model-a", 7, time.Minute, true, true, http.StatusTooManyRequests)
	assert.Equal(t, relayRetryOrdinary, decision)
	for _, tc := range []struct {
		name               string
		enabled, retryable bool
		group              string
		count              int
	}{
		{"schedule off", false, true, "vip", 2},
		{"retry forbidden", true, false, "vip", 2},
		{"unmatched group", true, true, "default", 2},
		{"retries disabled", true, true, "vip", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			budget := &relayFastFailureRetryBudget{loaded: true, enabled: tc.enabled, policies: smartScheduleGroupPolicies{policy}, rateLimitRetryCount: tc.count}
			decision, _ := budget.decide(tc.group, "model-a", 7, time.Minute, tc.retryable, false, http.StatusTooManyRequests)
			assert.Equal(t, relayRetryNone, decision)
		})
	}
}

func TestHTTPRateLimitSameCredentialRetry(t *testing.T) {
	dialect, dsn := os.Getenv("TEST_TASK_DB_DIALECT"), ""
	switch dialect {
	case "", "sqlite":
		dialect = "sqlite"
	case "mysql":
		dsn = os.Getenv("TEST_MYSQL_DSN")
		require.NotEmpty(t, dsn)
	case "postgres":
		dsn = os.Getenv("TEST_POSTGRES_DSN")
		require.NotEmpty(t, dsn)
	default:
		t.Fatalf("unsupported test dialect %q", dialect)
	}
	db := modelManagementDB(t, dialect, dsn)
	if dialect == "sqlite" {
		// Serialize the monitor's background writes with fixture cleanup.
		sqlDB, err := db.DB()
		require.NoError(t, err)
		sqlDB.SetMaxOpenConns(1)
	}
	t.Setenv(model.ChannelLogicalGroupGlobalEnableEnv, "true")
	require.NoError(t, db.AutoMigrate(
		&model.ChannelRatioMonitor{}, &model.ChannelSmartScheduleRouteState{}, &model.ChannelGroupMonitorConfig{},
		&model.ChannelDailyCost{}, &model.ChannelDailyAPIKeyCost{}, &model.Token{}, &model.Log{}, &model.Task{},
		&model.ChannelLogicalGroup{}, &model.ChannelLogicalGroupMember{},
	))
	// Save and reload the single global policy, including explicit zero values.
	for _, count := range []int{0, 2} {
		current, err := loadChannelMonitorSettings(context.Background())
		require.NoError(t, err)
		ctx, recorder := newChannelMonitorControllerContext(t, http.MethodPut, "/api/channel_monitor/settings", map[string]any{
			"smart_schedule_rate_limit_same_channel_retry_count": count,
			"smart_schedule_rate_limit_retry_delay_ms":           0,
			"smart_schedule_control_revision":                    current.SmartScheduleControlRevision,
		})
		UpdateChannelMonitorSettings(ctx)
		require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
		stored, err := loadChannelMonitorSettings(context.Background())
		require.NoError(t, err)
		assert.Equal(t, count, stored.SmartScheduleRateLimitRetryCount)
		assert.Zero(t, stored.SmartScheduleRateLimitRetryDelayMs)
	}
	oldRetries, oldErrorLog, oldConsume, oldCount := common.RetryTimes, constant.ErrorLogEnabled, common.LogConsumeEnabled, constant.CountToken
	oldRanges := operation_setting.AutomaticRetryStatusCodeRanges
	oldRatios := ratio_setting.ModelRatio2JSONString()
	oldAffinity := operation_setting.GetChannelAffinitySetting().Enabled
	oldMemory := common.MemoryCacheEnabled
	t.Cleanup(func() {
		common.RetryTimes, constant.ErrorLogEnabled, common.LogConsumeEnabled, constant.CountToken = oldRetries, oldErrorLog, oldConsume, oldCount
		operation_setting.AutomaticRetryStatusCodeRanges = oldRanges
		operation_setting.GetChannelAffinitySetting().Enabled = oldAffinity
		require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(oldRatios))
		common.MemoryCacheEnabled = oldMemory
		model.InitChannelCache()
	})
	constant.ErrorLogEnabled, common.LogConsumeEnabled, constant.CountToken = false, false, false
	setupChannelSmartScheduleNotificationRedis(t)
	oldRedis, oldClient := common.RedisEnabled, common.RDB
	common.RedisEnabled, common.RDB = true, common.RDBMonitorWrite
	t.Cleanup(func() {
		service.StopChannelRateLimitCooldownRedisSync()
		common.RedisEnabled, common.RDB = oldRedis, oldClient
	})
	// Drain the writer in attempt order before checking the monitor events.
	t.Setenv("CHANNEL_MONITOR_EVENT_WRITER_WORKERS", "1")
	writer, err := service.StartChannelMonitorEventWriter()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, writer.Stop(context.Background())) })
	wantProtection := make(map[string][]bool)
	slowRequests := make(map[string]bool)
	operation_setting.GetChannelAffinitySetting().Enabled = false
	operation_setting.AutomaticRetryStatusCodeRanges = []operation_setting.StatusCodeRange{{Start: 429, End: 429}, {Start: 502, End: 503}}
	require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(`{"rate-limit-cache-model":0}`))
	user := model.User{Username: "rate-limit-retry", AffCode: "rate-limit-retry", Quota: 1000000}
	require.NoError(t, db.Create(&user).Error)
	token := model.Token{UserId: user.Id, Key: "rate-limit-test-token", RemainQuota: 1000000}
	require.NoError(t, db.Create(&token).Error)
	for _, cached := range []bool{false, true} {
		for _, tc := range []struct {
			name              string
			failures, retries int
			want              []string
			invalidate        bool
			logical           bool
			limitRPM          bool
			task              bool
			slow              bool
			statusMapping     *string
			noRateLimitRetry  bool
			wantProtection    []bool
		}{
			{name: "recovers in place", failures: 1, want: []string{"Bearer key-a", "Bearer key-a"}, wantProtection: []bool{false}},
			{name: "exhausts same-channel budget", failures: 3, retries: 1, want: []string{"Bearer key-a", "Bearer key-a", "Bearer key-a", "Bearer backup"}, wantProtection: []bool{false, false, true}},
			{name: "ordinary budget exhausted", failures: 3, want: []string{"Bearer key-a", "Bearer key-a", "Bearer key-a"}, wantProtection: []bool{false, false, true}},
			{name: "same-channel retry disabled", noRateLimitRetry: true, failures: 1, want: []string{"Bearer key-a"}, wantProtection: []bool{true}},
			{name: "task returns 502 after 429", task: true, want: []string{"Bearer key-a", "Bearer key-a"}, wantProtection: []bool{false, true}},
			{name: "disabled original key", failures: 1, retries: 1, want: []string{"Bearer key-a", "Bearer backup"}, invalidate: true},
			{name: "logical group keeps original member", failures: 1, want: []string{"Bearer key-a", "Bearer key-a"}, logical: true},
			{name: "RPM full without ordinary budget", failures: 1, want: []string{"Bearer key-a"}, limitRPM: true},
			{name: "RPM full with ordinary budget", failures: 1, retries: 1, want: []string{"Bearer key-a", "Bearer backup"}, limitRPM: true},
			{name: "task RPM full without ordinary budget", want: []string{"Bearer key-a"}, limitRPM: true, task: true},
			{name: "task RPM fallback consumes ordinary budget", retries: 1, want: []string{"Bearer key-a", "Bearer backup"}, limitRPM: true, task: true},
			{name: "slow 502 recovers in place", slow: true, failures: 1, want: []string{"Bearer key-a", "Bearer key-a"}, wantProtection: []bool{true}},
			{name: "slow 502 mapped to 503", slow: true, statusMapping: common.GetPointer(`{"502":503}`), failures: 1, want: []string{"Bearer key-a", "Bearer key-a"}, wantProtection: []bool{true}},
			{name: "slow 502 falls back after exhaustion", slow: true, failures: 2, retries: 1, want: []string{"Bearer key-a", "Bearer key-a", "Bearer backup"}, wantProtection: []bool{true, true}},
			{name: "slow 502 RPM full without ordinary budget", slow: true, failures: 1, limitRPM: true, want: []string{"Bearer key-a"}, wantProtection: []bool{true}},
			{name: "slow 502 RPM full with ordinary budget", slow: true, failures: 1, limitRPM: true, retries: 1, want: []string{"Bearer key-a", "Bearer backup"}, wantProtection: []bool{true}},
			{name: "slow 502 avoids newly cooled channel", slow: true, failures: 1, invalidate: true, retries: 1, want: []string{"Bearer key-a", "Bearer backup"}, wantProtection: []bool{true}},
			{name: "slow task 502 recovers in place", slow: true, task: true, failures: 1, want: []string{"Bearer key-a", "Bearer key-a"}, wantProtection: []bool{true}},
		} {
			t.Run(tc.name+map[bool]string{false: "/database", true: "/cache"}[cached], func(t *testing.T) {
				common.MemoryCacheEnabled = cached
				common.RetryTimes = tc.retries
				policy := channelSmartScheduleTestGroupPolicy("default", channelMonitorSmartScheduleStrategySmart, false, channelMonitorSmartScheduleApplyPriorityWeight, []string{"rate-limit-cache-model"}, 5, 80, 30)
				policy.FastFailureSameChannelRetryCount = common.GetPointer(0)
				if tc.slow {
					// Simulate upstream queuing without sleeping or depending
					// on the host clock resolution of a loopback request.
					previousElapsed := relayAttemptElapsed
					relayAttemptElapsed = func(time.Time) time.Duration { return 40 * time.Second }
					t.Cleanup(func() { relayAttemptElapsed = previousElapsed })
					slowRequests[t.Name()] = true
					policy.FastFailureSeconds = common.GetPointer(3.0)
					policy.SlowFailureSameChannelRetryCount = common.GetPointer(1)
					policy.SlowFailureRetryDelayMs = common.GetPointer(0)
					policy.SlowFailureRetryStatusCodes = &[]int{http.StatusBadGateway}
				}
				retryCount := "2"
				if tc.noRateLimitRetry {
					retryCount = "0"
				}
				useChannelMonitorOptionMap(t, map[string]string{
					channelMonitorSmartScheduleEnabledOption:             "true",
					channelMonitorSmartScheduleGroupPoliciesOption:       channelSmartScheduleTestGroupPoliciesJSON(t, policy),
					channelMonitorSmartScheduleRateLimitRetryCountOption: retryCount,
					channelMonitorSmartScheduleRateLimitRetryDelayOption: "0",
					channelMonitorChannelConcurrencyWaitSecondsOption:    "0",
				})
				service.ClearChannelRateLimitCooldowns()
				t.Cleanup(service.ClearChannelRateLimitCooldowns)
				var channels []model.Channel
				var credentials []string
				upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					credentials = append(credentials, r.Header.Get("Authorization"))
					var body map[string]any
					assert.NoError(t, common.DecodeJson(r.Body, &body))
					assert.Equal(t, "upstream-model", body["model"])
					assert.Equal(t, "existing-cache", body["prompt_cache_key"])
					w.Header().Set("Content-Type", "application/json")
					if len(credentials) <= tc.failures {
						if tc.slow {
							if tc.invalidate {
								service.StartChannelRateLimitCooldown(channels[0].Id, "rate-limit-cache-model", 30)
							}
							w.WriteHeader(http.StatusBadGateway)
							_, err := w.Write([]byte(`{"error":{"message":"bad gateway","type":"server_error"}}`))
							assert.NoError(t, err)
							return
						}
						// A separate request's cooldown must not cancel a pending retry.
						if len(credentials) == 1 && (tc.logical || tc.invalidate || tc.limitRPM) {
							service.StartChannelRateLimitCooldown(channels[0].Id, "rate-limit-cache-model", 30)
							newContext, _ := gin.CreateTestContext(httptest.NewRecorder())
							selected, _, err := service.CacheGetRandomSatisfiedChannel(&service.RetryParam{Ctx: newContext, TokenGroup: "default", ModelName: "rate-limit-cache-model", RequestPath: "/v1/chat/completions"})
							assert.NoError(t, err)
							if assert.NotNil(t, selected) {
								assert.Equal(t, channels[1].Id, selected.Id, "new requests must still avoid the cooled member")
							}
						}
						if tc.invalidate {
							info := channels[0].ChannelInfo
							info.MultiKeyStatusList = map[int]int{0: common.ChannelStatusAutoDisabled}
							encoded, err := common.Marshal(info)
							assert.NoError(t, err)
							assert.NoError(t, db.Model(&model.Channel{}).Where("id = ?", channels[0].Id).Update("channel_info", string(encoded)).Error)
							model.InitChannelCache()
						}
						w.WriteHeader(http.StatusTooManyRequests)
						_, err := w.Write([]byte(`{"error":{"message":"temporarily busy","type":"rate_limit_error"}}`))
						assert.NoError(t, err)
						return
					}
					_, err := w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"recovered"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":1,"total_tokens":4}}`))
					assert.NoError(t, err)
				}))
				defer upstream.Close()
				mapping := `{"rate-limit-cache-model":"upstream-model"}`
				channels = []model.Channel{
					{Name: "original", Type: constant.ChannelTypeOpenAI, Key: "key-a\nkey-b", Status: common.ChannelStatusEnabled, Group: "default", Models: "rate-limit-cache-model", BaseURL: &upstream.URL, AutoBan: common.GetPointer(0), ModelMapping: &mapping, Priority: common.GetPointer(int64(100)), Weight: common.GetPointer(uint(10)), ChannelInfo: model.ChannelInfo{IsMultiKey: true, MultiKeyMode: constant.MultiKeyModePolling}},
					{Name: "backup", Type: constant.ChannelTypeOpenAI, Key: "backup", Status: common.ChannelStatusEnabled, Group: "default", Models: "rate-limit-cache-model", BaseURL: &upstream.URL, AutoBan: common.GetPointer(0), ModelMapping: &mapping, Priority: common.GetPointer(int64(100)), Weight: common.GetPointer(uint(10))},
				}
				if tc.slow {
					channels[0].Key, channels[0].ChannelInfo = "key-a", model.ChannelInfo{}
					channels[0].StatusCodeMapping = tc.statusMapping
				}
				require.NoError(t, db.Create(&channels).Error)
				if tc.limitRPM {
					_, err := service.SaveChannelConcurrencyLimits(t.Context(), channels[0].Id, nil, common.GetPointer(1))
					require.NoError(t, err)
					t.Cleanup(func() {
						require.NoError(t, db.Where("channel_id = ?", channels[0].Id).Delete(&model.ChannelRatioMonitor{}).Error)
					})
				}
				if tc.logical {
					group := model.ChannelLogicalGroup{Name: "rate-limit-retry", Status: model.ChannelLogicalGroupStatusEnabled, Revision: 1}
					require.NoError(t, db.Create(&group).Error)
					for i := range channels {
						channels[i].LogicalChannelID = &group.Id
						require.NoError(t, db.Model(&channels[i]).Update("logical_channel_id", group.Id).Error)
						require.NoError(t, db.Create(&model.ChannelLogicalGroupMember{LogicalGroupID: group.Id, ChannelID: channels[i].Id, Weight: 100, AddressFingerprint: strings.Repeat("a", 64)}).Error)
					}
					t.Cleanup(func() {
						require.NoError(t, db.Where("logical_group_id = ?", group.Id).Delete(&model.ChannelLogicalGroupMember{}).Error)
						require.NoError(t, db.Delete(&group).Error)
					})
				}
				for _, ch := range channels {
					require.NoError(t, ch.AddAbilities(db))
					require.NoError(t, db.Create(&model.ChannelSmartScheduleRouteState{ChannelId: ch.Id, GroupName: "default", ModelName: "rate-limit-cache-model", ParticipationSet: true}).Error)
				}
				t.Cleanup(func() {
					for _, ch := range channels {
						require.NoError(t, db.Where("channel_id = ?", ch.Id).Delete(&model.ChannelSmartScheduleRouteState{}).Error)
						require.NoError(t, db.Where("channel_id = ?", ch.Id).Delete(&model.Ability{}).Error)
						require.NoError(t, db.Delete(&ch).Error)
					}
				})
				model.InitChannelCache()
				t.Cleanup(func() { require.NoError(t, service.FlushChannelDailyCostEvents()) })
				recorder := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(recorder)
				c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"rate-limit-cache-model","prompt_cache_key":"existing-cache","messages":[{"role":"user","content":"hello"}]}`))
				c.Request.Header.Set("Content-Type", "application/json")
				c.Set(common.RequestIdKey, t.Name())
				if tc.wantProtection != nil {
					wantProtection[t.Name()] = tc.wantProtection
				}
				common.SetContextKey(c, constant.ContextKeyUserId, user.Id)
				common.SetContextKey(c, constant.ContextKeyTokenId, token.Id)
				common.SetContextKey(c, constant.ContextKeyTokenKey, token.Key)
				common.SetContextKey(c, constant.ContextKeyUserSetting, dto.UserSetting{BillingPreference: "wallet_only"})
				common.SetContextKey(c, constant.ContextKeyUserGroup, "default")
				common.SetContextKey(c, constant.ContextKeyTokenGroup, "default")
				common.SetContextKey(c, constant.ContextKeyUsingGroup, "default")
				require.Nil(t, middleware.SetupContextForSelectedChannel(c, &channels[0], "rate-limit-cache-model"))
				if tc.task {
					c.Request.URL.Path = "/plugin/submit"
					info := &relaycommon.RelayInfo{
						UserId: user.Id, UsingGroup: "default", TokenGroup: "default", OriginModelName: "rate-limit-cache-model",
						TaskRelayInfo: &relaycommon.TaskRelayInfo{},
					}
					outcome, taskErr := executeTaskSubmissionWith(c, info, func(c *gin.Context, info *relaycommon.RelayInfo) (*relay.TaskSubmitResult, *taskdto.TaskError) {
						info.InitChannelMeta(c)
						service.MarkChannelDailyCostRequestDispatched(c)
						credentials = append(credentials, "Bearer "+info.ApiKey)
						status := http.StatusTooManyRequests
						if tc.slow || len(credentials) > 1 {
							status = http.StatusBadGateway
						}
						if tc.slow && len(credentials) > tc.failures {
							status = http.StatusOK
						}
						common.SetContextKey(c, service.UpstreamResponseStatusContextKey, status)
						if status == http.StatusOK {
							return &relay.TaskSubmitResult{UpstreamTaskID: "recovered", Platform: "plugin"}, nil
						}
						return nil, &taskdto.TaskError{StatusCode: status, Error: errors.New("temporarily busy"), Message: "temporarily busy"}
					})
					if tc.slow {
						require.Nil(t, taskErr)
						require.NotNil(t, outcome)
						assert.Equal(t, channels[0].Id, outcome.Task.ChannelId)
						assert.Equal(t, "recovered", outcome.Task.PrivateData.UpstreamTaskID)
					} else {
						require.NotNil(t, taskErr)
						if len(tc.want) == 1 {
							assert.Equal(t, http.StatusTooManyRequests, taskErr.StatusCode)
						} else {
							assert.Equal(t, http.StatusBadGateway, taskErr.StatusCode)
						}
					}
				} else {
					Relay(c, types.RelayFormatOpenAI)
					if tc.failures < len(tc.want) {
						assert.Equal(t, http.StatusOK, recorder.Code)
						assert.Contains(t, recorder.Body.String(), "recovered")
					} else if tc.slow {
						assert.Equal(t, http.StatusBadGateway, recorder.Code)
					} else {
						assert.Equal(t, http.StatusTooManyRequests, recorder.Code)
					}
				}
				assert.Equal(t, tc.want, credentials, recorder.Body.String())
				if tc.slow {
					events := service.RequestPolicy(c).Events()
					require.GreaterOrEqual(t, len(events), 3)
					assert.Equal(t, "慢失败原渠道重试", events[2].Decision.Reason)
				} else if !tc.task && !tc.invalidate && len(tc.want) > 1 {
					events := service.RequestPolicy(c).Events()
					require.GreaterOrEqual(t, len(events), 3)
					assert.Equal(t, "429 原渠道原 Key 重试", events[2].Decision.Reason)
				}
			})
		}
	}
	require.NoError(t, writer.Stop(t.Context()))
	messages, err := common.RDB.XRange(t.Context(), service.ChannelMonitorRedisEventStream, "-", "+").Result()
	require.NoError(t, err)
	protection := make(map[string][]bool)
	for _, msg := range messages {
		payload, ok := msg.Values[service.ChannelMonitorRedisEventFieldPayload].(string)
		require.True(t, ok)
		event, err := model.UnmarshalChannelMonitorEvent([]byte(payload))
		require.NoError(t, err)
		if wantProtection[event.RequestId] == nil || event.Outcome != model.ChannelMonitorEventOutcomeFailure || !event.RequestDispatched {
			continue
		}
		assert.True(t, event.SchedulingEligible)
		if slowRequests[event.RequestId] {
			require.NotNil(t, event.AttemptDurationMs)
			assert.EqualValues(t, 40_000, *event.AttemptDurationMs)
		}
		protection[event.RequestId] = append(protection[event.RequestId], event.RuntimeProtectionEligible)
	}
	assert.Equal(t, wantProtection, protection)
}

func TestRateLimitRetryWaitsForOriginalCredential(t *testing.T) {
	t.Cleanup(model.InitChannelCache)
	db := setupChannelMonitorControllerTestDB(t)
	useChannelMonitorOptionMap(t, map[string]string{channelMonitorChannelConcurrencyWaitSecondsOption: "1"})
	original := model.Channel{Id: 127, Name: "original", Key: "first", Group: "vip", Models: "model-a", Status: common.ChannelStatusEnabled}
	backup := model.Channel{Id: 128, Name: "backup", Key: "second", Group: "vip", Models: "model-a", Status: common.ChannelStatusEnabled}
	for _, channel := range []*model.Channel{&original, &backup} {
		require.NoError(t, db.Create(channel).Error)
		require.NoError(t, channel.AddAbilities(db))
	}
	common.MemoryCacheEnabled = true
	model.InitChannelCache()
	_, err := service.SaveChannelConcurrencyLimit(t.Context(), original.Id, 1)
	require.NoError(t, err)
	// The backup's shared cooldown worker must run outside the virtual clock.
	require.Zero(t, service.ChannelRateLimitCooldownUntil(backup.Id, "model-a"))
	for _, tc := range []struct {
		name        string
		replace     bool
		expire      bool
		polling     bool
		want        model.Channel
		wantRetries int
	}{
		{name: "capacity returns", want: original},
		{name: "slow retry expires in queue", expire: true, want: backup, wantRetries: 1},
		{name: "slow retry keeps the next polling key after waiting", polling: true, want: original},
		{name: "key replaced while waiting", replace: true, want: backup, wantRetries: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			held, acquired, _, err := service.AcquireChannelConcurrency(t.Context(), original.Id)
			require.NoError(t, err)
			require.True(t, acquired)
			t.Cleanup(held.Release)
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
			retry := &service.RetryParam{Ctx: ctx, TokenGroup: "vip", ModelName: "model-a", RequestPath: ctx.Request.URL.Path, IsRetry: true}
			info := &relaycommon.RelayInfo{OriginModelName: "model-a", TokenGroup: "vip", UsingGroup: "vip"}
			first := original
			if tc.polling {
				first.Key = "first\nnext"
				first.ChannelInfo = model.ChannelInfo{IsMultiKey: true, MultiKeyMode: constant.MultiKeyModePolling}
				model.CacheUpdateChannel(&first)
				t.Cleanup(func() { model.CacheUpdateChannel(&original) })
			}
			require.Nil(t, middleware.SetupContextForSelectedChannel(ctx, &first, retry.ModelName))
			require.Equal(t, "first", common.GetContextKeyString(ctx, constant.ContextKeyChannelKey))
			routing := newRelayRetryRouting()
			routing.retrySameChannel(&original, "vip")
			if tc.expire || tc.polling {
				routing.slowRetryDeadline = time.Now().Add(time.Minute)
			} else {
				routing.keepRateLimitedCredential(ctx)
			}
			channel, channelErr := getChannel(ctx, info, retry, routing)
			require.Nil(t, channelErr)
			if tc.polling {
				require.Equal(t, "next", common.GetContextKeyString(ctx, constant.ContextKeyChannelKey))
			}
			synctest.Test(t, func(t *testing.T) {
				if tc.expire {
					routing.slowRetryDeadline = time.Now().Add(time.Millisecond)
				} else {
					if tc.polling {
						routing.slowRetryDeadline = time.Now().Add(time.Minute)
					}
					go func() {
						synctest.Wait()
						if tc.replace {
							changed := original
							changed.Key = "replacement"
							model.CacheUpdateChannel(&changed)
						}
						held.Release()
					}()
				}
				selected, lease, apiErr := acquireRelayChannelConcurrency(ctx, info, retry, routing, channel, true)
				require.Nil(t, apiErr)
				require.NotNil(t, lease)
				defer lease.Release()
				assert.Equal(t, tc.want.Id, selected.Id)
				if tc.polling {
					assert.Equal(t, "next", common.GetContextKeyString(ctx, constant.ContextKeyChannelKey))
					assert.Equal(t, 1, common.GetContextKeyInt(ctx, constant.ContextKeyChannelMultiKeyIndex))
					assert.True(t, common.GetContextKeyBool(ctx, constant.ContextKeyChannelIsMultiKey))
				} else {
					assert.Equal(t, tc.want.Key, common.GetContextKeyString(ctx, constant.ContextKeyChannelKey))
				}
				assert.Equal(t, tc.wantRetries, retry.GetRetry())
			})
		})
	}
}

func TestRateLimitAndFastFailureDoNotConsumeEachOthersBudget(t *testing.T) {
	policy := channelSmartScheduleTestGroupPolicy("vip", channelMonitorSmartScheduleStrategySmart, false,
		channelMonitorSmartScheduleApplyPriorityWeight, []string{"model-a"}, 5, 80, 30)
	policy.FastFailureSameChannelRetryCount, policy.FastFailureRetryDelayMs = common.GetPointer(1), common.GetPointer(250)
	budget := &relayFastFailureRetryBudget{loaded: true, enabled: true, policies: smartScheduleGroupPolicies{policy}, rateLimitRetryCount: 2, rateLimitRetryDelayMs: 1500}
	for _, tc := range []struct {
		status int
		want   relayRetryDecision
		delay  time.Duration
	}{
		{429, relayRetryFastFailureSameChannel, 1500 * time.Millisecond},
		{502, relayRetryFastFailureSameChannel, 250 * time.Millisecond},
		{502, relayRetryNone, 0},
		{429, relayRetryFastFailureSameChannel, 1500 * time.Millisecond},
		{429, relayRetryNone, 0},
	} {
		decision, delay := budget.decide("vip", "model-a", 7, time.Millisecond, true, false, tc.status)
		assert.Equal(t, tc.want, decision)
		assert.Equal(t, tc.delay, delay)
	}
}

func TestGlobalRateLimitRetrySettingsRejectInvalidUpdates(t *testing.T) {
	setupChannelMonitorControllerTestDB(t)
	for _, fields := range []map[string]any{
		{"smart_schedule_rate_limit_same_channel_retry_count": -1},
		{"smart_schedule_rate_limit_same_channel_retry_count": 11},
		{"smart_schedule_rate_limit_retry_delay_ms": -1},
		{"smart_schedule_rate_limit_retry_delay_ms": 60001},
	} {
		fields["smart_schedule_control_revision"] = ""
		ctx, recorder := newChannelMonitorControllerContext(t, http.MethodPut, "/api/channel_monitor/settings", fields)
		UpdateChannelMonitorSettings(ctx)
		assert.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())
		assert.Contains(t, recorder.Body.String(), "429")
	}
	defaults := channelMonitorSettingsFromOptions(map[string]string{})
	assert.Equal(t, 3, defaults.SmartScheduleRateLimitRetryCount)
	assert.Equal(t, 1000, defaults.SmartScheduleRateLimitRetryDelayMs)
}

func TestGlobalRateLimitRetryAppliesSameValuesAcrossGroups(t *testing.T) {
	first := channelSmartScheduleTestGroupPolicy("vip", channelMonitorSmartScheduleStrategySmart, false,
		channelMonitorSmartScheduleApplyPriorityWeight, []string{"model-a"}, 5, 80, 30)
	second := first
	second.Group = "default"
	first.FastFailureSameChannelRetryCount = common.GetPointer(0)
	second.FastFailureSameChannelRetryCount = common.GetPointer(8)
	useChannelMonitorOptionMap(t, map[string]string{
		channelMonitorSmartScheduleEnabledOption:             "true",
		channelMonitorSmartScheduleGroupPoliciesOption:       channelSmartScheduleTestGroupPoliciesJSON(t, first, second),
		channelMonitorSmartScheduleRateLimitRetryCountOption: "2",
		channelMonitorSmartScheduleRateLimitRetryDelayOption: "750",
	})
	for _, group := range []string{"vip", "default"} {
		budget := &relayFastFailureRetryBudget{}
		for range 2 {
			decision, delay := budget.decide(group, "model-a", 7, time.Minute, true, false, 429)
			assert.Equal(t, relayRetryFastFailureSameChannel, decision)
			assert.Equal(t, 750*time.Millisecond, delay)
		}
		decision, _ := budget.decide(group, "model-a", 7, time.Minute, true, false, 429)
		assert.Equal(t, relayRetryNone, decision)
	}
}
