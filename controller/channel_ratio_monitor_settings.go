package controller

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/channelprobe"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

	"github.com/gin-gonic/gin"
)

const (
	channelMonitorRoundTimeoutOption                           = "ChannelMonitorRoundTimeoutMinutes"
	channelMonitorAutoUpdateIntervalOption                     = "ChannelMonitorAutoUpdateIntervalMinutes"
	channelMonitorAutoUpdateRetryCountOption                   = "ChannelMonitorAutoUpdateRetryCount"
	channelMonitorAutoUpdateRetryDelaySecondsOption            = "ChannelMonitorAutoUpdateRetryDelaySeconds"
	channelMonitorChannelConcurrencyWaitSecondsOption          = "ChannelMonitorChannelConcurrencyWaitSeconds"
	channelMonitorUpstreamRequestTimeoutOption                 = "ChannelMonitorUpstreamRequestTimeoutSeconds"
	channelMonitorAutoUpdateConsecutiveFailureLimitOption      = "ChannelMonitorAutoUpdateConsecutiveFailureLimit"
	channelMonitorSyncFailureAlertThresholdOption              = "ChannelMonitorSyncFailureAlertThreshold"
	channelMonitorAutoDisableOnUpdateFailureOption             = "ChannelMonitorAutoDisableOnUpdateFailure"
	channelMonitorAutoDisableFailureRoundsOption               = "ChannelMonitorAutoDisableFailureRounds"
	channelMonitorAutoEnableOnCostRatioRecoveryOption          = "ChannelMonitorAutoEnableOnCostRatioRecovery"
	channelMonitorAutoEnableOnBalanceRecoveryOption            = "ChannelMonitorAutoEnableOnBalanceRecovery"
	channelMonitorCostRetentionDaysOption                      = "ChannelMonitorCostRetentionDays"
	channelMonitorRouteMetricRetentionDaysOption               = "ChannelMonitorRouteMetricRetentionDays"
	channelMonitorDurationBucketRetentionDaysOption            = "ChannelMonitorDurationBucketRetentionDays"
	channelMonitorDailyMetricRetentionDaysOption               = model.ChannelMonitorDailyMetricRetentionDaysOption
	channelMonitorAPIKeyMetricRetentionDaysOption              = "ChannelMonitorApiKeyMetricRetentionDays"
	channelMonitorExecutionDetailRetentionDaysOption           = "ChannelMonitorExecutionDetailRetentionDays"
	channelMonitorTaskRetentionDaysOption                      = "ChannelMonitorTaskRetentionDays"
	channelMonitorRatioMonitorTaskRetentionDaysOption          = "ChannelMonitorRatioMonitorTaskRetentionDays"
	channelMonitorSmartScheduleTaskRetentionDaysOption         = "ChannelMonitorSmartScheduleTaskRetentionDays"
	channelMonitorSmartScheduleProbeTaskRetentionDaysOption    = "ChannelMonitorSmartScheduleProbeTaskRetentionDays"
	channelMonitorCleanupTaskRetentionDaysOption               = "ChannelMonitorCleanupTaskRetentionDays"
	channelMonitorChannelTestTaskRetentionDaysOption           = "ChannelMonitorChannelTestTaskRetentionDays"
	channelMonitorModelUpdateTaskRetentionDaysOption           = "ChannelMonitorModelUpdateTaskRetentionDays"
	channelMonitorRatioHistoryRetentionDaysOption              = "ChannelMonitorRatioHistoryRetentionDays"
	channelMonitorStatusProbeHistoryRetentionDaysOption        = "ChannelMonitorStatusProbeHistoryRetentionDays"
	channelMonitorGroupMonitorRetentionDaysOption              = "ChannelMonitorGroupMonitorRetentionDays"
	channelMonitorCleanupEnabledOption                         = "ChannelMonitorCleanupEnabled"
	channelMonitorCleanupBatchSizeOption                       = "ChannelMonitorCleanupBatchSize"
	channelMonitorCleanupBudgetSecondsOption                   = "ChannelMonitorCleanupBudgetSeconds"
	channelMonitorCleanupContinuationSecondsOption             = "ChannelMonitorCleanupContinuationSeconds"
	channelMonitorCleanupIntervalMinutesOption                 = "ChannelMonitorCleanupIntervalMinutes"
	channelMonitorEmailNotificationOption                      = "ChannelMonitorEmailNotificationEnabled"
	channelMonitorNotificationEmailOption                      = "ChannelMonitorNotificationEmail"
	channelMonitorEmailNotificationTypesOption                 = "ChannelMonitorEmailNotificationTypes"
	channelMonitorErrorMessageMappingOption                    = service.ErrorMessageMappingOptionKey
	channelMonitorErrorMessageWhitelistOption                  = service.ErrorMessageWhitelistOptionKey
	channelMonitorErrorMessageKeywordsOption                   = service.ErrorMessageKeywordsOptionKey
	channelMonitorRetryExcludeKeywordsOption                   = service.RetryExcludeKeywordsOptionKey
	channelMonitorRetryIncludeKeywordsOption                   = service.RetryIncludeKeywordsOptionKey
	channelMonitorProbeResponseOption                          = channelprobe.OptionKey
	channelMonitorProbeResponseAllowedIPsOption                = channelprobe.AllowedIPsOptionKey
	channelMonitorProbeResponseMatchInputOption                = channelprobe.MatchInputOptionKey
	channelMonitorProbeResponseTextOption                      = channelprobe.ResponseTextOptionKey
	channelMonitorProbeResponseMinDelayMsOption                = channelprobe.MinDelayMsOptionKey
	channelMonitorProbeResponseMaxDelayMsOption                = channelprobe.MaxDelayMsOptionKey
	channelMonitorProbeResponseInputTokensOption               = channelprobe.InputTokensOptionKey
	channelMonitorProbeResponseCacheWriteTokensOption          = channelprobe.CacheWriteTokensOptionKey
	channelMonitorProbeResponseCachedTokensOption              = channelprobe.CachedTokensOptionKey
	channelMonitorProbeResponseOutputTokensOption              = channelprobe.OutputTokensOptionKey
	channelMonitorGroupCoefficientsOption                      = model.ChannelMonitorGroupCoefficientsOption
	channelMonitorChannelOrderOption                           = "ChannelMonitorChannelOrder"
	channelMonitorSmartScheduleEnabledOption                   = "ChannelMonitorSmartScheduleEnabled"
	channelMonitorSmartSchedulePerformanceWindowOption         = model.ChannelMonitorSmartSchedulePerformanceWindowOption
	channelMonitorSmartScheduleRealtimeRetentionOption         = model.ChannelMonitorSmartScheduleRealtimeRetentionOption
	channelMonitorSmartScheduleRealtimeSampleLimitOption       = model.ChannelMonitorSmartScheduleRealtimeSampleLimitOption
	channelMonitorSmartScheduleRateLimitCooldownOption         = "ChannelMonitorSmartScheduleRateLimitCooldownSeconds"
	channelMonitorSmartScheduleRateLimitRetryCountOption       = "ChannelMonitorSmartScheduleRateLimitRetryCount"
	channelMonitorSmartScheduleRateLimitRetryDelayOption       = "ChannelMonitorSmartScheduleRateLimitRetryDelayMs"
	channelMonitorSmartScheduleControlRevisionOption           = model.ChannelSmartScheduleControlRevisionOption
	channelMonitorPolicyActionNone                             = "none"
	channelMonitorPolicyActionUpdateGroupRatio                 = "update_group_ratio"
	channelMonitorPolicyActionDisableChannel                   = "disable_channel"
	channelMonitorPolicyActionRemoveFromGroup                  = "remove_from_group"
	channelMonitorSmartScheduleStrategyRatio                   = "ratio"
	channelMonitorSmartScheduleStrategyFirstToken              = "first_token"
	channelMonitorSmartScheduleStrategyTPS                     = "tps"
	channelMonitorSmartScheduleStrategySmart                   = "smart"
	channelMonitorSmartScheduleApplyWeight                     = "weight"
	channelMonitorSmartScheduleApplyPriorityWeight             = "priority_weight"
	channelMonitorSmartScheduleSampleOff                       = "off"
	channelMonitorSmartScheduleSampleTraffic                   = "traffic"
	channelMonitorSmartScheduleSampleProbe                     = "probe"
	channelMonitorSmartScheduleSamplingOrderPriorityWeight     = "priority_weight"
	channelMonitorSmartScheduleSamplingOrderRatio              = "ratio"
	maxChannelMonitorAutoUpdateIntervalMinutes                 = 525600
	maxChannelMonitorAutoUpdateRetryCount                      = 10
	maxChannelMonitorAutoUpdateRetryDelaySeconds               = 600
	minChannelMonitorChannelConcurrencyWaitSeconds             = 0
	maxChannelMonitorChannelConcurrencyWaitSeconds             = 600
	minChannelMonitorUpstreamRequestTimeoutSeconds             = 1
	maxChannelMonitorUpstreamRequestTimeoutSeconds             = 600
	minChannelMonitorAutoUpdateConsecutiveFailureLimit         = 0
	maxChannelMonitorAutoUpdateConsecutiveFailureLimit         = 100
	minChannelMonitorSyncFailureAlertThreshold                 = 1
	maxChannelMonitorSyncFailureAlertThreshold                 = 100
	maxChannelMonitorAutoDisableFailureRounds                  = 100
	minChannelMonitorCostRetentionDays                         = 1
	maxChannelMonitorCostRetentionDays                         = 3650
	maxChannelMonitorStatusProbeHistoryRetentionDays           = 90
	minChannelMonitorCleanupBatchSize                          = 1
	maxChannelMonitorCleanupBatchSize                          = 10000
	minChannelMonitorCleanupBudgetSeconds                      = 1
	maxChannelMonitorCleanupBudgetSeconds                      = 300
	minChannelMonitorCleanupContinuationSeconds                = 15
	maxChannelMonitorCleanupContinuationSeconds                = 3600
	minChannelMonitorCleanupIntervalMinutes                    = 60
	maxChannelMonitorCleanupIntervalMinutes                    = 10080
	maxChannelMonitorNotificationEmailLength                   = 254
	maxChannelMonitorChannelOrderCount                         = 100000
	maxChannelMonitorSmartScheduleModelLength                  = 255
	maxChannelMonitorSmartScheduleModelCount                   = 100
	maxChannelMonitorSmartScheduleGroupCount                   = 100
	maxChannelMonitorSmartScheduleGroupLength                  = 64
	maxChannelMonitorSmartScheduleMinSamples                   = 100000
	maxChannelMonitorSmartScheduleSuccessRate                  = 100
	maxChannelMonitorSmartScheduleExplorationPercent           = 20
	maxChannelMonitorSmartScheduleWindowMinutes                = model.ChannelMonitorSmartScheduleMaxWindowMinutes
	minChannelMonitorSmartScheduleRealtimeRetentionMinutes     = model.ChannelMonitorSmartScheduleMinRealtimeRetentionMinutes
	maxChannelMonitorSmartScheduleRealtimeRetentionMinutes     = model.ChannelMonitorSmartScheduleMaxRealtimeRetentionMinutes
	minChannelMonitorSmartScheduleRealtimeSampleLimit          = model.ChannelMonitorSmartScheduleMinRealtimeSampleLimit
	maxChannelMonitorSmartScheduleRealtimeSampleLimit          = model.ChannelMonitorSmartScheduleMaxRealtimeSampleLimit
	maxChannelMonitorSmartScheduleRateLimitCooldownSeconds     = 300
	maxChannelMonitorSmartScheduleRateLimitRetryCount          = 10
	maxChannelMonitorSmartScheduleRateLimitRetryDelayMs        = 60_000
	defaultChannelMonitorAutoUpdateRetryCount                  = 3
	defaultChannelMonitorAutoUpdateRetryDelaySeconds           = 0
	defaultChannelMonitorChannelConcurrencyWaitSeconds         = 1
	defaultChannelMonitorUpstreamRequestTimeoutSeconds         = 30
	defaultChannelMonitorAutoUpdateConsecutiveFailureLimit     = 10
	defaultChannelMonitorSyncFailureAlertThreshold             = 3
	defaultChannelMonitorAutoDisableFailureRounds              = 3
	defaultChannelMonitorCostRetentionDays                     = 30
	defaultChannelMonitorRouteMetricRetentionDays              = 30
	defaultChannelMonitorDurationBucketRetentionDays           = 30
	defaultChannelMonitorDailyMetricRetentionDays              = model.ChannelMonitorDailyMetricDefaultRetentionDays
	defaultChannelMonitorAPIKeyMetricRetentionDays             = 7
	defaultChannelMonitorExecutionDetailRetentionDays          = 3
	defaultChannelMonitorTaskRetentionDays                     = 7
	defaultChannelMonitorRatioMonitorTaskRetentionDays         = 7
	defaultChannelMonitorSmartScheduleTaskRetentionDays        = 7
	defaultChannelMonitorSmartScheduleProbeTaskRetentionDays   = 3
	defaultChannelMonitorCleanupTaskRetentionDays              = 7
	defaultChannelMonitorChannelTestTaskRetentionDays          = 7
	defaultChannelMonitorModelUpdateTaskRetentionDays          = 7
	defaultChannelMonitorRatioHistoryRetentionDays             = 365
	defaultChannelMonitorStatusProbeHistoryRetentionDays       = 7
	defaultChannelMonitorGroupMonitorRetentionDays             = 7
	defaultChannelMonitorCleanupEnabled                        = true
	defaultChannelMonitorCleanupBatchSize                      = 1000
	defaultChannelMonitorCleanupBudgetSeconds                  = 10
	defaultChannelMonitorCleanupContinuationSeconds            = 60
	defaultChannelMonitorCleanupIntervalMinutes                = 24 * 60
	defaultChannelMonitorGroupCoefficient                      = 1
	defaultChannelMonitorSmartScheduleProbeInterval            = 1
	defaultChannelMonitorSmartSchedulePerformanceWindowMinutes = model.ChannelMonitorSmartScheduleDefaultPerformanceWindowMinutes
	defaultChannelMonitorSmartScheduleRealtimeRetentionMinutes = model.ChannelMonitorSmartScheduleDefaultRealtimeRetentionMinutes
	defaultChannelMonitorSmartScheduleRealtimeSampleLimit      = model.ChannelMonitorSmartScheduleDefaultRealtimeSampleLimit
	defaultChannelMonitorSmartScheduleRateLimitCooldownSeconds = 30
	defaultChannelMonitorSmartScheduleRateLimitRetryCount      = 3
	defaultChannelMonitorSmartScheduleRateLimitRetryDelayMs    = 1_000
	channelMonitorEmailTypeRatioChange                         = "ratio_change"
	channelMonitorEmailTypeBalanceWarning                      = "balance_warning"
	channelMonitorEmailTypeChannelDisabled                     = "channel_disabled"
	channelMonitorEmailTypeAPIKeyAutoDisabled                  = "api_key_auto_disabled"
	channelMonitorEmailTypeGroupMembershipRemoved              = "group_membership_removed"
	channelMonitorEmailTypeUpstreamSyncFailed                  = "upstream_sync_failed"
	channelMonitorEmailTypeTaskFailed                          = "task_failed"
	channelMonitorEmailTypeSmartScheduleFailed                 = "smart_schedule_failed"
	channelMonitorEmailTypeMonitoringHealth                    = "monitoring_health"
)

var channelMonitorEmailNotificationTypes = []string{
	channelMonitorEmailTypeRatioChange,
	channelMonitorEmailTypeBalanceWarning,
	channelMonitorEmailTypeChannelDisabled,
	channelMonitorEmailTypeAPIKeyAutoDisabled,
	channelMonitorEmailTypeGroupMembershipRemoved,
	channelMonitorEmailTypeUpstreamSyncFailed,
	channelMonitorEmailTypeTaskFailed,
	channelMonitorEmailTypeSmartScheduleFailed,
	channelMonitorEmailTypeMonitoringHealth,
}

func init() {
	service.SetChannelMonitorHealthNotificationConfigProvider(getChannelMonitorEmailConfig)
	service.RegisterTokenAutoDisableNotifier(notifyTokenAutoDisable)
}

// Request-triggered alerts need only the three mail options, not the full
// channel list and scheduling policies.
func getChannelMonitorEmailConfig() service.ChannelMonitorHealthNotificationConfig {
	common.OptionMapRWMutex.RLock()
	enabled := common.OptionMap[channelMonitorEmailNotificationOption]
	receiver := common.OptionMap[channelMonitorNotificationEmailOption]
	types := common.OptionMap[channelMonitorEmailNotificationTypesOption]
	common.OptionMapRWMutex.RUnlock()
	return parseChannelMonitorEmailConfig(enabled, receiver, types)
}

func parseChannelMonitorEmailConfig(enabled, receiver, types string) service.ChannelMonitorHealthNotificationConfig {
	// Invalid settings leave delivery disabled or the address empty.
	active, _ := strconv.ParseBool(enabled)
	address, _ := normalizeChannelMonitorNotificationEmail(receiver)
	return service.ChannelMonitorHealthNotificationConfig{
		Enabled:           active,
		Receiver:          address,
		NotificationTypes: parseChannelMonitorEmailNotificationTypes(types),
	}
}

type channelMonitorSettings struct {
	RoundTimeoutMinutes                   int                        `json:"round_timeout_minutes"`
	AutoUpdateIntervalMinutes             int                        `json:"auto_update_interval_minutes"`
	AutoUpdateRetryCount                  int                        `json:"auto_update_retry_count"`
	AutoUpdateRetryDelaySeconds           int                        `json:"auto_update_retry_delay_seconds"`
	ChannelConcurrencyWaitSeconds         int                        `json:"channel_concurrency_wait_seconds"`
	UpstreamRequestTimeoutSeconds         int                        `json:"upstream_request_timeout_seconds"`
	AutoUpdateConsecutiveFailureLimit     int                        `json:"auto_update_consecutive_failure_limit"`
	SyncFailureAlertThreshold             int                        `json:"sync_failure_alert_threshold"`
	AutoDisableOnUpdateFailure            bool                       `json:"auto_disable_on_update_failure"`
	AutoDisableFailureRounds              int                        `json:"auto_disable_failure_rounds"`
	AutoEnableOnCostRatioRecovery         bool                       `json:"auto_enable_on_cost_ratio_recovery"`
	AutoEnableOnBalanceRecovery           bool                       `json:"auto_enable_on_balance_recovery"`
	CostRetentionDays                     int                        `json:"cost_retention_days"`
	RouteMetricRetentionDays              int                        `json:"route_metric_retention_days"`
	DurationBucketRetentionDays           int                        `json:"duration_bucket_retention_days"`
	EventOutboxRetentionDays              int                        `json:"event_outbox_retention_days"`
	CostOutboxRetentionDays               int                        `json:"cost_outbox_retention_days"`
	QuotaDataRetentionDays                int                        `json:"quota_data_retention_days"`
	AuditLogRetentionDays                 int                        `json:"audit_log_retention_days"`
	SubscriptionPreConsumeRetentionDays   int                        `json:"subscription_pre_consume_retention_days"`
	DailyMetricRetentionDays              int                        `json:"daily_metric_retention_days"`
	APIKeyMetricRetentionDays             int                        `json:"api_key_metric_retention_days"`
	ExecutionDetailRetentionDays          int                        `json:"execution_detail_retention_days"`
	TaskRetentionDays                     int                        `json:"task_retention_days"`
	RatioMonitorTaskRetentionDays         int                        `json:"ratio_monitor_task_retention_days"`
	SmartScheduleTaskRetentionDays        int                        `json:"smart_schedule_task_retention_days"`
	SmartScheduleProbeTaskRetentionDays   int                        `json:"smart_schedule_probe_task_retention_days"`
	CleanupTaskRetentionDays              int                        `json:"cleanup_task_retention_days"`
	ChannelTestTaskRetentionDays          int                        `json:"channel_test_task_retention_days"`
	ModelUpdateTaskRetentionDays          int                        `json:"model_update_task_retention_days"`
	RatioHistoryRetentionDays             int                        `json:"ratio_history_retention_days"`
	StatusProbeHistoryRetentionDays       int                        `json:"status_probe_history_retention_days"`
	GroupMonitorRetentionDays             int                        `json:"group_monitor_retention_days"`
	CleanupEnabled                        bool                       `json:"cleanup_enabled"`
	CleanupBatchSize                      int                        `json:"cleanup_batch_size"`
	CleanupBudgetSeconds                  int                        `json:"cleanup_budget_seconds"`
	CleanupContinuationSeconds            int                        `json:"cleanup_continuation_seconds"`
	CleanupIntervalMinutes                int                        `json:"cleanup_interval_minutes"`
	EmailNotificationEnabled              bool                       `json:"email_notification_enabled"`
	NotificationEmail                     string                     `json:"notification_email"`
	EmailNotificationTypes                []string                   `json:"email_notification_types"`
	ErrorMessageMapping                   string                     `json:"error_message_mapping"`
	ErrorMessageWhitelist                 string                     `json:"error_message_whitelist"`
	ErrorMessageKeywords                  string                     `json:"error_message_keywords"`
	RetryExcludeKeywords                  string                     `json:"retry_exclude_keywords"`
	RetryIncludeKeywords                  string                     `json:"retry_include_keywords"`
	ProbeResponseEnabled                  bool                       `json:"probe_response_enabled"`
	ProbeResponseAllowedIPs               string                     `json:"probe_response_allowed_ips"`
	ProbeResponseMatchInput               string                     `json:"probe_response_match_input"`
	ProbeResponseText                     string                     `json:"probe_response_text"`
	ProbeResponseMinDelayMs               int                        `json:"probe_response_min_delay_ms"`
	ProbeResponseMaxDelayMs               int                        `json:"probe_response_max_delay_ms"`
	ProbeResponseInputTokens              int                        `json:"probe_response_input_tokens"`
	ProbeResponseCacheWriteTokens         int                        `json:"probe_response_cache_write_tokens"`
	ProbeResponseCachedTokens             int                        `json:"probe_response_cached_tokens"`
	ProbeResponseOutputTokens             int                        `json:"probe_response_output_tokens"`
	RelayHeaderTimeoutSeconds             int                        `json:"relay_response_header_timeout_seconds"`
	SmartScheduleEnabled                  bool                       `json:"smart_schedule_enabled"`
	SmartScheduleConfigError              string                     `json:"smart_schedule_config_error"`
	SmartScheduleGroupPolicies            smartScheduleGroupPolicies `json:"smart_schedule_group_policies"`
	SmartSchedulePerformanceWindowMinutes int                        `json:"smart_schedule_performance_window_minutes"`
	SmartScheduleRealtimeRetentionMinutes int                        `json:"smart_schedule_realtime_retention_minutes"`
	SmartScheduleRealtimeSampleLimit      int                        `json:"smart_schedule_realtime_sample_limit"`
	SmartScheduleRateLimitCooldownSeconds int                        `json:"smart_schedule_rate_limit_cooldown_seconds"`
	SmartScheduleRateLimitRetryCount      int                        `json:"smart_schedule_rate_limit_same_channel_retry_count"`
	SmartScheduleRateLimitRetryDelayMs    int                        `json:"smart_schedule_rate_limit_retry_delay_ms"`
	SmartScheduleControlRevision          string                     `json:"smart_schedule_control_revision"`
	SmartScheduleForceResetTaskCreated    *bool                      `json:"smart_schedule_force_reset_task_created,omitempty"`
	SmartScheduleForceResetTaskId         string                     `json:"smart_schedule_force_reset_task_id,omitempty"`
	SmartScheduleForceResetTaskError      string                     `json:"smart_schedule_force_reset_task_error,omitempty"`
	ChannelOrder                          []int                      `json:"-"`
	GroupRatios                           map[string]float64         `json:"-"`
	GroupCoefficients                     map[string]float64         `json:"-"`

	ProbeResponseRules []channelprobe.ResponseRule `json:"probe_response_rules"`
}

type channelMonitorSettingsUpdateRequest struct {
	RoundTimeoutMinutes                   *int                        `json:"round_timeout_minutes"`
	AutoUpdateIntervalMinutes             *int                        `json:"auto_update_interval_minutes"`
	AutoUpdateRetryCount                  *int                        `json:"auto_update_retry_count"`
	AutoUpdateRetryDelaySeconds           *int                        `json:"auto_update_retry_delay_seconds"`
	ChannelConcurrencyWaitSeconds         *int                        `json:"channel_concurrency_wait_seconds"`
	UpstreamRequestTimeoutSeconds         *int                        `json:"upstream_request_timeout_seconds"`
	AutoUpdateConsecutiveFailureLimit     *int                        `json:"auto_update_consecutive_failure_limit"`
	SyncFailureAlertThreshold             *int                        `json:"sync_failure_alert_threshold"`
	AutoDisableOnUpdateFailure            *bool                       `json:"auto_disable_on_update_failure"`
	AutoDisableFailureRounds              *int                        `json:"auto_disable_failure_rounds"`
	AutoEnableOnCostRatioRecovery         *bool                       `json:"auto_enable_on_cost_ratio_recovery"`
	AutoEnableOnBalanceRecovery           *bool                       `json:"auto_enable_on_balance_recovery"`
	CostRetentionDays                     *int                        `json:"cost_retention_days"`
	RouteMetricRetentionDays              *int                        `json:"route_metric_retention_days"`
	DurationBucketRetentionDays           *int                        `json:"duration_bucket_retention_days"`
	EventOutboxRetentionDays              *int                        `json:"event_outbox_retention_days"`
	CostOutboxRetentionDays               *int                        `json:"cost_outbox_retention_days"`
	QuotaDataRetentionDays                *int                        `json:"quota_data_retention_days"`
	AuditLogRetentionDays                 *int                        `json:"audit_log_retention_days"`
	SubscriptionPreConsumeRetentionDays   *int                        `json:"subscription_pre_consume_retention_days"`
	DailyMetricRetentionDays              *int                        `json:"daily_metric_retention_days"`
	APIKeyMetricRetentionDays             *int                        `json:"api_key_metric_retention_days"`
	ExecutionDetailRetentionDays          *int                        `json:"execution_detail_retention_days"`
	TaskRetentionDays                     *int                        `json:"task_retention_days"`
	RatioMonitorTaskRetentionDays         *int                        `json:"ratio_monitor_task_retention_days"`
	SmartScheduleTaskRetentionDays        *int                        `json:"smart_schedule_task_retention_days"`
	SmartScheduleProbeTaskRetentionDays   *int                        `json:"smart_schedule_probe_task_retention_days"`
	CleanupTaskRetentionDays              *int                        `json:"cleanup_task_retention_days"`
	ChannelTestTaskRetentionDays          *int                        `json:"channel_test_task_retention_days"`
	ModelUpdateTaskRetentionDays          *int                        `json:"model_update_task_retention_days"`
	RatioHistoryRetentionDays             *int                        `json:"ratio_history_retention_days"`
	StatusProbeHistoryRetentionDays       *int                        `json:"status_probe_history_retention_days"`
	GroupMonitorRetentionDays             *int                        `json:"group_monitor_retention_days"`
	CleanupEnabled                        *bool                       `json:"cleanup_enabled"`
	CleanupBatchSize                      *int                        `json:"cleanup_batch_size"`
	CleanupBudgetSeconds                  *int                        `json:"cleanup_budget_seconds"`
	CleanupContinuationSeconds            *int                        `json:"cleanup_continuation_seconds"`
	CleanupIntervalMinutes                *int                        `json:"cleanup_interval_minutes"`
	EmailNotificationEnabled              *bool                       `json:"email_notification_enabled"`
	NotificationEmail                     *string                     `json:"notification_email"`
	EmailNotificationTypes                *[]string                   `json:"email_notification_types"`
	ErrorMessageMapping                   *string                     `json:"error_message_mapping"`
	ErrorMessageWhitelist                 *string                     `json:"error_message_whitelist"`
	ErrorMessageKeywords                  *string                     `json:"error_message_keywords"`
	RetryExcludeKeywords                  *string                     `json:"retry_exclude_keywords"`
	RetryIncludeKeywords                  *string                     `json:"retry_include_keywords"`
	ProbeResponseEnabled                  *bool                       `json:"probe_response_enabled"`
	ProbeResponseAllowedIPs               *string                     `json:"probe_response_allowed_ips"`
	ProbeResponseMatchInput               *string                     `json:"probe_response_match_input"`
	ProbeResponseText                     *string                     `json:"probe_response_text"`
	ProbeResponseMinDelayMs               *int                        `json:"probe_response_min_delay_ms"`
	ProbeResponseMaxDelayMs               *int                        `json:"probe_response_max_delay_ms"`
	ProbeResponseInputTokens              *int                        `json:"probe_response_input_tokens"`
	ProbeResponseCacheWriteTokens         *int                        `json:"probe_response_cache_write_tokens"`
	ProbeResponseCachedTokens             *int                        `json:"probe_response_cached_tokens"`
	ProbeResponseOutputTokens             *int                        `json:"probe_response_output_tokens"`
	RelayHeaderTimeoutSeconds             *int                        `json:"relay_response_header_timeout_seconds"`
	SmartScheduleEnabled                  *bool                       `json:"smart_schedule_enabled"`
	SmartScheduleGroupPolicies            *smartScheduleGroupPolicies `json:"smart_schedule_group_policies"`
	SmartSchedulePerformanceWindowMinutes *int                        `json:"smart_schedule_performance_window_minutes"`
	SmartScheduleRealtimeRetentionMinutes *int                        `json:"smart_schedule_realtime_retention_minutes"`
	SmartScheduleRealtimeSampleLimit      *int                        `json:"smart_schedule_realtime_sample_limit"`
	SmartScheduleRateLimitCooldownSeconds *int                        `json:"smart_schedule_rate_limit_cooldown_seconds"`
	SmartScheduleRateLimitRetryCount      *int                        `json:"smart_schedule_rate_limit_same_channel_retry_count"`
	SmartScheduleRateLimitRetryDelayMs    *int                        `json:"smart_schedule_rate_limit_retry_delay_ms"`
	SmartScheduleControlRevision          *string                     `json:"smart_schedule_control_revision"`
	SmartScheduleForceReset               *bool                       `json:"smart_schedule_force_reset"`

	ProbeResponseRules *[]channelprobe.ResponseRule `json:"probe_response_rules"`
}

type channelMonitorOrderUpdateRequest struct {
	ChannelIds *[]int `json:"channel_ids"`
}

func getChannelMonitorSettings() channelMonitorSettings {
	common.OptionMapRWMutex.RLock()
	options := make(map[string]string, len(common.OptionMap))
	for key, value := range common.OptionMap {
		options[key] = value
	}
	common.OptionMapRWMutex.RUnlock()
	return channelMonitorSettingsFromOptions(options)
}

func loadChannelMonitorSettings(ctx context.Context) (channelMonitorSettings, error) {
	if model.DB == nil {
		return channelMonitorSettings{}, errors.New("渠道监控设置数据库未初始化")
	}

	optionKeys := []string{
		channelMonitorRoundTimeoutOption,
		channelMonitorAutoUpdateIntervalOption,
		channelMonitorAutoUpdateRetryCountOption,
		channelMonitorAutoUpdateRetryDelaySecondsOption,
		channelMonitorChannelConcurrencyWaitSecondsOption,
		channelMonitorUpstreamRequestTimeoutOption,
		channelMonitorAutoUpdateConsecutiveFailureLimitOption,
		channelMonitorSyncFailureAlertThresholdOption,
		channelMonitorAutoDisableOnUpdateFailureOption,
		channelMonitorAutoDisableFailureRoundsOption,
		channelMonitorAutoEnableOnCostRatioRecoveryOption,
		channelMonitorAutoEnableOnBalanceRecoveryOption,
		channelMonitorCostRetentionDaysOption,
		channelMonitorRouteMetricRetentionDaysOption,
		channelMonitorDurationBucketRetentionDaysOption,
		model.MonitorEventRetention.Key,
		model.CostEventRetention.Key,
		model.QuotaDataRetention.Key,
		model.AuditLogRetention.Key,
		model.SubscriptionPreConsumeRetention.Key,
		channelMonitorDailyMetricRetentionDaysOption,
		channelMonitorAPIKeyMetricRetentionDaysOption,
		channelMonitorExecutionDetailRetentionDaysOption,
		channelMonitorTaskRetentionDaysOption,
		channelMonitorRatioMonitorTaskRetentionDaysOption,
		channelMonitorSmartScheduleTaskRetentionDaysOption,
		channelMonitorSmartScheduleProbeTaskRetentionDaysOption,
		channelMonitorCleanupTaskRetentionDaysOption,
		channelMonitorChannelTestTaskRetentionDaysOption,
		channelMonitorModelUpdateTaskRetentionDaysOption,
		channelMonitorRatioHistoryRetentionDaysOption,
		channelMonitorStatusProbeHistoryRetentionDaysOption,
		channelMonitorGroupMonitorRetentionDaysOption,
		channelMonitorCleanupEnabledOption,
		channelMonitorCleanupBatchSizeOption,
		channelMonitorCleanupBudgetSecondsOption,
		channelMonitorCleanupContinuationSecondsOption,
		channelMonitorCleanupIntervalMinutesOption,
		channelMonitorEmailNotificationOption,
		channelMonitorNotificationEmailOption,
		channelMonitorEmailNotificationTypesOption,
		channelMonitorErrorMessageMappingOption,
		channelMonitorErrorMessageWhitelistOption,
		channelMonitorErrorMessageKeywordsOption,
		channelMonitorRetryExcludeKeywordsOption,
		channelMonitorRetryIncludeKeywordsOption,
		channelMonitorProbeResponseOption,
		channelMonitorProbeResponseAllowedIPsOption,
		channelMonitorProbeResponseMatchInputOption,
		channelMonitorProbeResponseTextOption,
		channelprobe.RulesOptionKey,
		channelMonitorProbeResponseMinDelayMsOption,
		channelMonitorProbeResponseMaxDelayMsOption,
		channelMonitorProbeResponseInputTokensOption,
		channelMonitorProbeResponseCacheWriteTokensOption,
		channelMonitorProbeResponseCachedTokensOption,
		channelMonitorProbeResponseOutputTokensOption,
		common.RelayResponseHeaderTimeoutOptionKey,
		channelMonitorSmartScheduleEnabledOption,
		channelMonitorSmartScheduleGroupPoliciesOption,
		channelMonitorSmartSchedulePerformanceWindowOption,
		channelMonitorSmartScheduleRealtimeRetentionOption,
		channelMonitorSmartScheduleRealtimeSampleLimitOption,
		channelMonitorSmartScheduleRateLimitCooldownOption,
		channelMonitorSmartScheduleRateLimitRetryCountOption,
		channelMonitorSmartScheduleRateLimitRetryDelayOption,
		channelMonitorSmartScheduleControlRevisionOption,
		channelMonitorChannelOrderOption,
		"GroupRatio",
		channelMonitorGroupCoefficientsOption,
	}
	var storedOptions []model.Option
	if err := model.DB.WithContext(ctx).
		Select(model.QuotedMainKeyColumn(), "value").
		Where(model.QuotedMainKeyColumn()+" IN ?", optionKeys).
		Find(&storedOptions).Error; err != nil {
		return channelMonitorSettings{}, fmt.Errorf("读取渠道监控设置失败: %w", err)
	}
	options := make(map[string]string, len(storedOptions))
	for _, option := range storedOptions {
		options[option.Key] = option.Value
	}
	return channelMonitorSettingsFromOptions(options), nil
}

func parseChannelConcurrencyWaitSeconds(raw string) int {
	seconds, err := strconv.Atoi(raw)
	if err != nil || seconds < minChannelMonitorChannelConcurrencyWaitSeconds || seconds > maxChannelMonitorChannelConcurrencyWaitSeconds {
		return defaultChannelMonitorChannelConcurrencyWaitSeconds
	}
	return seconds
}

func channelMonitorSettingsFromOptions(options map[string]string) channelMonitorSettings {
	retentionDays := func(policy model.RetentionPolicy) int {
		if days, err := policy.Parse(options[policy.Key]); err == nil {
			return days
		}
		return policy.DefaultDays
	}
	rawInterval := options[channelMonitorAutoUpdateIntervalOption]
	rawRetryCount := options[channelMonitorAutoUpdateRetryCountOption]
	rawRetryDelaySeconds := options[channelMonitorAutoUpdateRetryDelaySecondsOption]
	rawChannelConcurrencyWaitSeconds := options[channelMonitorChannelConcurrencyWaitSecondsOption]
	rawUpstreamRequestTimeout := options[channelMonitorUpstreamRequestTimeoutOption]
	rawConsecutiveFailureLimit := options[channelMonitorAutoUpdateConsecutiveFailureLimitOption]
	rawSyncFailureAlertThreshold := options[channelMonitorSyncFailureAlertThresholdOption]
	rawAutoDisableOnUpdateFailure := options[channelMonitorAutoDisableOnUpdateFailureOption]
	rawAutoEnableOnCostRatioRecovery := options[channelMonitorAutoEnableOnCostRatioRecoveryOption]
	rawAutoEnableOnBalanceRecovery := options[channelMonitorAutoEnableOnBalanceRecoveryOption]
	rawCostRetentionDays := options[channelMonitorCostRetentionDaysOption]
	rawRouteMetricRetentionDays := options[channelMonitorRouteMetricRetentionDaysOption]
	rawDurationBucketRetentionDays := options[channelMonitorDurationBucketRetentionDaysOption]
	rawDailyMetricRetentionDays := options[channelMonitorDailyMetricRetentionDaysOption]
	rawAPIKeyMetricRetentionDays := options[channelMonitorAPIKeyMetricRetentionDaysOption]
	rawExecutionDetailRetentionDays := options[channelMonitorExecutionDetailRetentionDaysOption]
	rawTaskRetentionDays := options[channelMonitorTaskRetentionDaysOption]
	rawRatioMonitorTaskRetentionDays := options[channelMonitorRatioMonitorTaskRetentionDaysOption]
	rawSmartScheduleTaskRetentionDays := options[channelMonitorSmartScheduleTaskRetentionDaysOption]
	rawSmartScheduleProbeTaskRetentionDays := options[channelMonitorSmartScheduleProbeTaskRetentionDaysOption]
	rawCleanupTaskRetentionDays := options[channelMonitorCleanupTaskRetentionDaysOption]
	rawChannelTestTaskRetentionDays := options[channelMonitorChannelTestTaskRetentionDaysOption]
	rawModelUpdateTaskRetentionDays := options[channelMonitorModelUpdateTaskRetentionDaysOption]
	rawRatioHistoryRetentionDays := options[channelMonitorRatioHistoryRetentionDaysOption]
	rawStatusProbeHistoryRetentionDays := options[channelMonitorStatusProbeHistoryRetentionDaysOption]
	rawGroupMonitorRetentionDays := options[channelMonitorGroupMonitorRetentionDaysOption]
	rawCleanupEnabled := options[channelMonitorCleanupEnabledOption]
	rawCleanupBatchSize := options[channelMonitorCleanupBatchSizeOption]
	rawCleanupBudgetSeconds := options[channelMonitorCleanupBudgetSecondsOption]
	rawCleanupContinuationSeconds := options[channelMonitorCleanupContinuationSecondsOption]
	rawCleanupIntervalMinutes := options[channelMonitorCleanupIntervalMinutesOption]
	rawEmailNotificationEnabled := options[channelMonitorEmailNotificationOption]
	rawNotificationEmail := options[channelMonitorNotificationEmailOption]
	rawEmailNotificationTypes := options[channelMonitorEmailNotificationTypesOption]
	rawErrorMessageMapping := options[channelMonitorErrorMessageMappingOption]
	rawErrorMessageWhitelist := options[channelMonitorErrorMessageWhitelistOption]
	rawErrorMessageKeywords := options[channelMonitorErrorMessageKeywordsOption]
	rawRetryExcludeKeywords := options[channelMonitorRetryExcludeKeywordsOption]
	rawRetryIncludeKeywords := options[channelMonitorRetryIncludeKeywordsOption]
	rawRelayResponseHeaderTimeout := options[common.RelayResponseHeaderTimeoutOptionKey]
	rawSmartScheduleEnabled := options[channelMonitorSmartScheduleEnabledOption]
	rawSmartScheduleGroupPolicies := options[channelMonitorSmartScheduleGroupPoliciesOption]
	rawSmartSchedulePerformanceWindow := options[channelMonitorSmartSchedulePerformanceWindowOption]
	rawSmartScheduleRealtimeRetention := options[channelMonitorSmartScheduleRealtimeRetentionOption]
	rawSmartScheduleRealtimeSampleLimit := options[channelMonitorSmartScheduleRealtimeSampleLimitOption]
	rawSmartScheduleRateLimitCooldown := options[channelMonitorSmartScheduleRateLimitCooldownOption]
	rawSmartScheduleControlRevision := options[channelMonitorSmartScheduleControlRevisionOption]
	rawChannelOrder := options[channelMonitorChannelOrderOption]
	rawGroupRatios := options["GroupRatio"]
	rawGroupCoefficients := options[channelMonitorGroupCoefficientsOption]

	roundTimeout, err := strconv.Atoi(options[channelMonitorRoundTimeoutOption])
	if err != nil || roundTimeout < 1 || roundTimeout > 1440 {
		roundTimeout = 3
	}
	interval, err := strconv.Atoi(rawInterval)
	if err != nil || interval < 0 || interval > maxChannelMonitorAutoUpdateIntervalMinutes {
		interval = 0
	}
	retryCount, err := strconv.Atoi(rawRetryCount)
	if err != nil || retryCount < 0 || retryCount > maxChannelMonitorAutoUpdateRetryCount {
		retryCount = defaultChannelMonitorAutoUpdateRetryCount
	}
	retryDelaySeconds, err := strconv.Atoi(rawRetryDelaySeconds)
	if err != nil || retryDelaySeconds < 0 || retryDelaySeconds > maxChannelMonitorAutoUpdateRetryDelaySeconds {
		retryDelaySeconds = defaultChannelMonitorAutoUpdateRetryDelaySeconds
	}
	channelConcurrencyWaitSeconds := parseChannelConcurrencyWaitSeconds(rawChannelConcurrencyWaitSeconds)
	upstreamRequestTimeoutSeconds, err := strconv.Atoi(rawUpstreamRequestTimeout)
	if err != nil || upstreamRequestTimeoutSeconds < minChannelMonitorUpstreamRequestTimeoutSeconds ||
		upstreamRequestTimeoutSeconds > maxChannelMonitorUpstreamRequestTimeoutSeconds {
		upstreamRequestTimeoutSeconds = defaultChannelMonitorUpstreamRequestTimeoutSeconds
	}
	consecutiveFailureLimit, err := strconv.Atoi(rawConsecutiveFailureLimit)
	if err != nil || consecutiveFailureLimit < minChannelMonitorAutoUpdateConsecutiveFailureLimit ||
		consecutiveFailureLimit > maxChannelMonitorAutoUpdateConsecutiveFailureLimit {
		consecutiveFailureLimit = defaultChannelMonitorAutoUpdateConsecutiveFailureLimit
	}
	syncFailureAlertThreshold, err := strconv.Atoi(rawSyncFailureAlertThreshold)
	if err != nil || syncFailureAlertThreshold < minChannelMonitorSyncFailureAlertThreshold ||
		syncFailureAlertThreshold > maxChannelMonitorSyncFailureAlertThreshold {
		syncFailureAlertThreshold = defaultChannelMonitorSyncFailureAlertThreshold
	}
	autoDisableOnUpdateFailure, err := strconv.ParseBool(rawAutoDisableOnUpdateFailure)
	if err != nil {
		autoDisableOnUpdateFailure = false
	}
	autoDisableFailureRounds, err := strconv.Atoi(options[channelMonitorAutoDisableFailureRoundsOption])
	if err != nil || autoDisableFailureRounds < 1 || autoDisableFailureRounds > maxChannelMonitorAutoDisableFailureRounds {
		autoDisableFailureRounds = defaultChannelMonitorAutoDisableFailureRounds
	}
	autoEnableOnCostRatioRecovery, err := strconv.ParseBool(rawAutoEnableOnCostRatioRecovery)
	if err != nil {
		autoEnableOnCostRatioRecovery = false
	}
	autoEnableOnBalanceRecovery, err := strconv.ParseBool(rawAutoEnableOnBalanceRecovery)
	if err != nil {
		autoEnableOnBalanceRecovery = false
	}
	costRetentionDays, err := strconv.Atoi(rawCostRetentionDays)
	if err != nil || costRetentionDays < minChannelMonitorCostRetentionDays || costRetentionDays > maxChannelMonitorCostRetentionDays {
		costRetentionDays = defaultChannelMonitorCostRetentionDays
	}
	routeMetricRetentionDays, err := strconv.Atoi(rawRouteMetricRetentionDays)
	if err != nil || routeMetricRetentionDays < minChannelMonitorCostRetentionDays || routeMetricRetentionDays > maxChannelMonitorCostRetentionDays {
		routeMetricRetentionDays = defaultChannelMonitorRouteMetricRetentionDays
	}
	durationBucketRetentionDays, err := strconv.Atoi(rawDurationBucketRetentionDays)
	if err != nil || durationBucketRetentionDays < minChannelMonitorCostRetentionDays || durationBucketRetentionDays > maxChannelMonitorCostRetentionDays {
		durationBucketRetentionDays = defaultChannelMonitorDurationBucketRetentionDays
	}
	dailyMetricRetentionDays, err := strconv.Atoi(rawDailyMetricRetentionDays)
	if err != nil || dailyMetricRetentionDays < model.ChannelMonitorDailyMetricMinRetentionDays || dailyMetricRetentionDays > maxChannelMonitorCostRetentionDays {
		dailyMetricRetentionDays = defaultChannelMonitorDailyMetricRetentionDays
	}
	apiKeyMetricRetentionDays, err := strconv.Atoi(rawAPIKeyMetricRetentionDays)
	if err != nil || apiKeyMetricRetentionDays < minChannelMonitorCostRetentionDays || apiKeyMetricRetentionDays > maxChannelMonitorCostRetentionDays {
		apiKeyMetricRetentionDays = defaultChannelMonitorAPIKeyMetricRetentionDays
	}
	executionDetailRetentionDays, err := strconv.Atoi(rawExecutionDetailRetentionDays)
	if err != nil || executionDetailRetentionDays < minChannelMonitorCostRetentionDays || executionDetailRetentionDays > maxChannelMonitorCostRetentionDays {
		executionDetailRetentionDays = defaultChannelMonitorExecutionDetailRetentionDays
	}
	taskRetentionDays, err := strconv.Atoi(rawTaskRetentionDays)
	if err != nil || taskRetentionDays < minChannelMonitorCostRetentionDays || taskRetentionDays > maxChannelMonitorCostRetentionDays {
		taskRetentionDays = defaultChannelMonitorTaskRetentionDays
	}
	if taskRetentionDays < executionDetailRetentionDays {
		taskRetentionDays = executionDetailRetentionDays
	}
	parseTaskRetentionDays := func(raw string, fallback int) int {
		days, parseErr := strconv.Atoi(raw)
		if parseErr != nil || days < minChannelMonitorCostRetentionDays || days > maxChannelMonitorCostRetentionDays {
			return fallback
		}
		return days
	}
	ratioMonitorTaskRetentionDays := parseTaskRetentionDays(rawRatioMonitorTaskRetentionDays, defaultChannelMonitorRatioMonitorTaskRetentionDays)
	smartScheduleTaskRetentionDays := parseTaskRetentionDays(rawSmartScheduleTaskRetentionDays, defaultChannelMonitorSmartScheduleTaskRetentionDays)
	smartScheduleProbeTaskRetentionDays := parseTaskRetentionDays(rawSmartScheduleProbeTaskRetentionDays, defaultChannelMonitorSmartScheduleProbeTaskRetentionDays)
	cleanupTaskRetentionDays := parseTaskRetentionDays(rawCleanupTaskRetentionDays, defaultChannelMonitorCleanupTaskRetentionDays)
	channelTestTaskRetentionDays := parseTaskRetentionDays(rawChannelTestTaskRetentionDays, defaultChannelMonitorChannelTestTaskRetentionDays)
	modelUpdateTaskRetentionDays := parseTaskRetentionDays(rawModelUpdateTaskRetentionDays, defaultChannelMonitorModelUpdateTaskRetentionDays)
	ratioHistoryRetentionDays, err := strconv.Atoi(rawRatioHistoryRetentionDays)
	if err != nil || ratioHistoryRetentionDays < minChannelMonitorCostRetentionDays || ratioHistoryRetentionDays > maxChannelMonitorCostRetentionDays {
		ratioHistoryRetentionDays = defaultChannelMonitorRatioHistoryRetentionDays
	}
	statusProbeHistoryRetentionDays, err := strconv.Atoi(rawStatusProbeHistoryRetentionDays)
	if err != nil || statusProbeHistoryRetentionDays < minChannelMonitorCostRetentionDays ||
		statusProbeHistoryRetentionDays > maxChannelMonitorStatusProbeHistoryRetentionDays {
		statusProbeHistoryRetentionDays = defaultChannelMonitorStatusProbeHistoryRetentionDays
	}
	groupMonitorRetentionDays, err := strconv.Atoi(rawGroupMonitorRetentionDays)
	if err != nil || groupMonitorRetentionDays < minChannelMonitorCostRetentionDays || groupMonitorRetentionDays > maxChannelMonitorCostRetentionDays {
		groupMonitorRetentionDays = defaultChannelMonitorGroupMonitorRetentionDays
	}
	cleanupEnabled, err := strconv.ParseBool(rawCleanupEnabled)
	if err != nil {
		cleanupEnabled = defaultChannelMonitorCleanupEnabled
	}
	cleanupBatchSize, err := strconv.Atoi(rawCleanupBatchSize)
	if err != nil || cleanupBatchSize < minChannelMonitorCleanupBatchSize || cleanupBatchSize > maxChannelMonitorCleanupBatchSize {
		cleanupBatchSize = defaultChannelMonitorCleanupBatchSize
	}
	cleanupBudgetSeconds, err := strconv.Atoi(rawCleanupBudgetSeconds)
	if err != nil || cleanupBudgetSeconds < minChannelMonitorCleanupBudgetSeconds || cleanupBudgetSeconds > maxChannelMonitorCleanupBudgetSeconds {
		cleanupBudgetSeconds = defaultChannelMonitorCleanupBudgetSeconds
	}
	cleanupContinuationSeconds, err := strconv.Atoi(rawCleanupContinuationSeconds)
	if err != nil || cleanupContinuationSeconds < minChannelMonitorCleanupContinuationSeconds ||
		cleanupContinuationSeconds > maxChannelMonitorCleanupContinuationSeconds {
		cleanupContinuationSeconds = defaultChannelMonitorCleanupContinuationSeconds
	}
	cleanupIntervalMinutes, err := strconv.Atoi(rawCleanupIntervalMinutes)
	if err != nil || cleanupIntervalMinutes < minChannelMonitorCleanupIntervalMinutes ||
		cleanupIntervalMinutes > maxChannelMonitorCleanupIntervalMinutes {
		cleanupIntervalMinutes = defaultChannelMonitorCleanupIntervalMinutes
	}
	email := parseChannelMonitorEmailConfig(rawEmailNotificationEnabled, rawNotificationEmail, rawEmailNotificationTypes)
	probeResponseConfig := channelprobe.ResponseConfigFromOptions(options)
	relayResponseHeaderTimeoutSeconds, err := strconv.Atoi(rawRelayResponseHeaderTimeout)
	if err != nil || relayResponseHeaderTimeoutSeconds < 0 ||
		relayResponseHeaderTimeoutSeconds > common.MaxRelayResponseHeaderTimeoutSeconds {
		relayResponseHeaderTimeoutSeconds = common.DefaultRelayResponseHeaderTimeoutSeconds
	}
	smartScheduleEnabled, err := strconv.ParseBool(rawSmartScheduleEnabled)
	if err != nil {
		smartScheduleEnabled = false
	}
	smartSchedulePerformanceWindow, err := strconv.Atoi(rawSmartSchedulePerformanceWindow)
	if err != nil || !isChannelMonitorSmartScheduleWindowSupported(smartSchedulePerformanceWindow) {
		smartSchedulePerformanceWindow = defaultChannelMonitorSmartSchedulePerformanceWindowMinutes
	}
	smartScheduleRateLimitCooldown, err := strconv.Atoi(rawSmartScheduleRateLimitCooldown)
	if err != nil || smartScheduleRateLimitCooldown < 0 || smartScheduleRateLimitCooldown > maxChannelMonitorSmartScheduleRateLimitCooldownSeconds {
		smartScheduleRateLimitCooldown = defaultChannelMonitorSmartScheduleRateLimitCooldownSeconds
	}
	rateLimitRetryCount, err := strconv.Atoi(options[channelMonitorSmartScheduleRateLimitRetryCountOption])
	if err != nil || rateLimitRetryCount < 0 || rateLimitRetryCount > maxChannelMonitorSmartScheduleRateLimitRetryCount {
		rateLimitRetryCount = defaultChannelMonitorSmartScheduleRateLimitRetryCount
	}
	rateLimitRetryDelay, err := strconv.Atoi(options[channelMonitorSmartScheduleRateLimitRetryDelayOption])
	if err != nil || rateLimitRetryDelay < 0 || rateLimitRetryDelay > maxChannelMonitorSmartScheduleRateLimitRetryDelayMs {
		rateLimitRetryDelay = defaultChannelMonitorSmartScheduleRateLimitRetryDelayMs
	}
	smartSchedulePolicies, smartScheduleConfigErr := parseChannelSmartScheduleGroupPoliciesWithError(rawSmartScheduleGroupPolicies)
	realtimeSettings := model.ChannelMonitorSmartScheduleRealtimeSettingsFromOptions(map[string]string{
		channelMonitorSmartSchedulePerformanceWindowOption:   strconv.Itoa(smartSchedulePerformanceWindow),
		channelMonitorSmartScheduleRealtimeRetentionOption:   rawSmartScheduleRealtimeRetention,
		channelMonitorSmartScheduleRealtimeSampleLimitOption: rawSmartScheduleRealtimeSampleLimit,
		channelMonitorSmartScheduleGroupPoliciesOption:       rawSmartScheduleGroupPolicies,
	})
	if smartScheduleConfigErr == nil && smartScheduleEnabled && len(smartSchedulePolicies) == 0 {
		smartScheduleConfigErr = errors.New("智能调度已启用，但分组调度策略为空")
	}
	smartScheduleConfigError := ""
	if smartScheduleConfigErr != nil {
		smartScheduleEnabled = false
		smartScheduleConfigError = smartScheduleConfigErr.Error()
	}
	settings := channelMonitorSettings{
		RoundTimeoutMinutes:                   roundTimeout,
		AutoUpdateIntervalMinutes:             interval,
		AutoUpdateRetryCount:                  retryCount,
		AutoUpdateRetryDelaySeconds:           retryDelaySeconds,
		ChannelConcurrencyWaitSeconds:         channelConcurrencyWaitSeconds,
		UpstreamRequestTimeoutSeconds:         upstreamRequestTimeoutSeconds,
		AutoUpdateConsecutiveFailureLimit:     consecutiveFailureLimit,
		SyncFailureAlertThreshold:             syncFailureAlertThreshold,
		AutoDisableOnUpdateFailure:            autoDisableOnUpdateFailure,
		AutoDisableFailureRounds:              autoDisableFailureRounds,
		AutoEnableOnCostRatioRecovery:         autoEnableOnCostRatioRecovery,
		AutoEnableOnBalanceRecovery:           autoEnableOnBalanceRecovery,
		CostRetentionDays:                     costRetentionDays,
		RouteMetricRetentionDays:              routeMetricRetentionDays,
		DurationBucketRetentionDays:           durationBucketRetentionDays,
		EventOutboxRetentionDays:              retentionDays(model.MonitorEventRetention),
		CostOutboxRetentionDays:               retentionDays(model.CostEventRetention),
		QuotaDataRetentionDays:                retentionDays(model.QuotaDataRetention),
		AuditLogRetentionDays:                 retentionDays(model.AuditLogRetention),
		SubscriptionPreConsumeRetentionDays:   retentionDays(model.SubscriptionPreConsumeRetention),
		DailyMetricRetentionDays:              dailyMetricRetentionDays,
		APIKeyMetricRetentionDays:             apiKeyMetricRetentionDays,
		ExecutionDetailRetentionDays:          executionDetailRetentionDays,
		TaskRetentionDays:                     taskRetentionDays,
		RatioMonitorTaskRetentionDays:         ratioMonitorTaskRetentionDays,
		SmartScheduleTaskRetentionDays:        smartScheduleTaskRetentionDays,
		SmartScheduleProbeTaskRetentionDays:   smartScheduleProbeTaskRetentionDays,
		CleanupTaskRetentionDays:              cleanupTaskRetentionDays,
		ChannelTestTaskRetentionDays:          channelTestTaskRetentionDays,
		ModelUpdateTaskRetentionDays:          modelUpdateTaskRetentionDays,
		RatioHistoryRetentionDays:             ratioHistoryRetentionDays,
		StatusProbeHistoryRetentionDays:       statusProbeHistoryRetentionDays,
		GroupMonitorRetentionDays:             groupMonitorRetentionDays,
		CleanupEnabled:                        cleanupEnabled,
		CleanupBatchSize:                      cleanupBatchSize,
		CleanupBudgetSeconds:                  cleanupBudgetSeconds,
		CleanupContinuationSeconds:            cleanupContinuationSeconds,
		CleanupIntervalMinutes:                cleanupIntervalMinutes,
		EmailNotificationEnabled:              email.Enabled,
		NotificationEmail:                     email.Receiver,
		EmailNotificationTypes:                email.NotificationTypes,
		ErrorMessageMapping:                   rawErrorMessageMapping,
		ErrorMessageWhitelist:                 rawErrorMessageWhitelist,
		ErrorMessageKeywords:                  rawErrorMessageKeywords,
		RetryExcludeKeywords:                  rawRetryExcludeKeywords,
		RetryIncludeKeywords:                  rawRetryIncludeKeywords,
		ProbeResponseEnabled:                  probeResponseConfig.Enabled,
		ProbeResponseAllowedIPs:               probeResponseConfig.AllowedIPs,
		ProbeResponseMatchInput:               probeResponseConfig.MatchInput,
		ProbeResponseText:                     probeResponseConfig.ResponseText,
		ProbeResponseRules:                    probeResponseConfig.ResponseRules(),
		ProbeResponseMinDelayMs:               probeResponseConfig.MinDelayMs,
		ProbeResponseMaxDelayMs:               probeResponseConfig.MaxDelayMs,
		ProbeResponseInputTokens:              probeResponseConfig.InputTokens,
		ProbeResponseCacheWriteTokens:         probeResponseConfig.CacheWriteTokens,
		ProbeResponseCachedTokens:             probeResponseConfig.CachedTokens,
		ProbeResponseOutputTokens:             probeResponseConfig.OutputTokens,
		RelayHeaderTimeoutSeconds:             relayResponseHeaderTimeoutSeconds,
		SmartScheduleEnabled:                  smartScheduleEnabled,
		SmartScheduleConfigError:              smartScheduleConfigError,
		SmartScheduleGroupPolicies:            smartSchedulePolicies,
		SmartSchedulePerformanceWindowMinutes: smartSchedulePerformanceWindow,
		SmartScheduleRealtimeRetentionMinutes: realtimeSettings.RetentionMinutes,
		SmartScheduleRealtimeSampleLimit:      realtimeSettings.SampleLimit,
		SmartScheduleRateLimitCooldownSeconds: smartScheduleRateLimitCooldown,
		SmartScheduleRateLimitRetryCount:      rateLimitRetryCount,
		SmartScheduleRateLimitRetryDelayMs:    rateLimitRetryDelay,
		SmartScheduleControlRevision:          rawSmartScheduleControlRevision,
	}
	if rawChannelOrder != "" && common.UnmarshalJsonStr(rawChannelOrder, &settings.ChannelOrder) != nil {
		settings.ChannelOrder = nil
	}
	settings.GroupRatios = ratio_setting.GetGroupRatioCopy()
	if rawGroupRatios != "" {
		var storedGroupRatios map[string]float64
		if common.UnmarshalJsonStr(rawGroupRatios, &storedGroupRatios) == nil {
			if storedGroupRatios == nil {
				storedGroupRatios = map[string]float64{}
			}
			settings.GroupRatios = storedGroupRatios
		}
	}
	settings.GroupCoefficients = channelMonitorGroupCoefficientsFromRaw(rawGroupCoefficients)
	return settings
}

func (settings channelMonitorSettings) upstreamRequestTimeout() time.Duration {
	return time.Duration(settings.UpstreamRequestTimeoutSeconds) * time.Second
}

func defaultChannelMonitorEmailNotificationTypes() []string {
	return append([]string(nil), channelMonitorEmailNotificationTypes...)
}

func normalizeChannelMonitorEmailNotificationTypes(values []string) ([]string, error) {
	if len(values) > len(channelMonitorEmailNotificationTypes) {
		return nil, fmt.Errorf("邮件通知类型不能超过 %d 个", len(channelMonitorEmailNotificationTypes))
	}
	selected := make(map[string]struct{}, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		valid := false
		for _, notificationType := range channelMonitorEmailNotificationTypes {
			if value == notificationType {
				valid = true
				break
			}
		}
		if !valid {
			return nil, fmt.Errorf("不支持的邮件通知类型：%s", value)
		}
		selected[value] = struct{}{}
	}
	normalized := make([]string, 0, len(selected))
	for _, notificationType := range channelMonitorEmailNotificationTypes {
		if _, exists := selected[notificationType]; exists {
			normalized = append(normalized, notificationType)
		}
	}
	return normalized, nil
}

func parseChannelMonitorEmailNotificationTypes(raw string) []string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.EqualFold(trimmed, "null") {
		return defaultChannelMonitorEmailNotificationTypes()
	}
	var values []string
	if err := common.UnmarshalJsonStr(raw, &values); err != nil {
		return defaultChannelMonitorEmailNotificationTypes()
	}
	normalized, err := normalizeChannelMonitorEmailNotificationTypes(values)
	if err != nil {
		return defaultChannelMonitorEmailNotificationTypes()
	}
	return normalized
}

func channelMonitorEmailNotificationTypeEnabled(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func normalizeChannelMonitorSmartScheduleModels(models []string, fieldName string) ([]string, error) {
	if len(models) > maxChannelMonitorSmartScheduleModelCount {
		return nil, fmt.Errorf("分组调度%s不能超过 %d 个", fieldName, maxChannelMonitorSmartScheduleModelCount)
	}
	normalizedModels := make([]string, 0, len(models))
	seenModels := make(map[string]struct{}, len(models))
	for _, modelName := range models {
		modelName = strings.TrimSpace(modelName)
		if modelName == "" {
			continue
		}
		if utf8.RuneCountInString(modelName) > maxChannelMonitorSmartScheduleModelLength {
			return nil, fmt.Errorf("分组调度%s中的模型名称不能超过 %d 个字符", fieldName, maxChannelMonitorSmartScheduleModelLength)
		}
		if _, exists := seenModels[modelName]; exists {
			continue
		}
		seenModels[modelName] = struct{}{}
		normalizedModels = append(normalizedModels, modelName)
	}
	return normalizedModels, nil
}

func isChannelMonitorSmartScheduleStrategySupported(strategy string) bool {
	switch strategy {
	case channelMonitorSmartScheduleStrategyRatio,
		channelMonitorSmartScheduleStrategyFirstToken,
		channelMonitorSmartScheduleStrategyTPS,
		channelMonitorSmartScheduleStrategySmart:
		return true
	default:
		return false
	}
}

func isChannelMonitorSmartScheduleApplyModeSupported(mode string) bool {
	switch mode {
	case channelMonitorSmartScheduleApplyWeight,
		channelMonitorSmartScheduleApplyPriorityWeight:
		return true
	default:
		return false
	}
}

func isChannelMonitorSmartScheduleWindowSupported(minutes int) bool {
	return minutes > 0 && minutes <= maxChannelMonitorSmartScheduleWindowMinutes
}

func normalizeChannelMonitorNotificationEmail(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	if utf8.RuneCountInString(value) > maxChannelMonitorNotificationEmailLength {
		return "", fmt.Errorf("通知邮箱不能超过 %d 个字符", maxChannelMonitorNotificationEmailLength)
	}
	address, err := mail.ParseAddress(value)
	if err != nil || address.Name != "" || address.Address != value {
		return "", errors.New("请输入有效的通知邮箱")
	}
	return address.Address, nil
}

func normalizeChannelMonitorPolicyAction(action string) string {
	switch action {
	case channelMonitorPolicyActionUpdateGroupRatio,
		channelMonitorPolicyActionDisableChannel,
		channelMonitorPolicyActionRemoveFromGroup:
		return action
	default:
		return channelMonitorPolicyActionNone
	}
}

func getChannelMonitorGroupCoefficients() map[string]float64 {
	common.OptionMapRWMutex.RLock()
	rawCoefficients := common.OptionMap[channelMonitorGroupCoefficientsOption]
	common.OptionMapRWMutex.RUnlock()
	return channelMonitorGroupCoefficientsFromRaw(rawCoefficients)
}

func channelMonitorGroupCoefficientsFromRaw(rawCoefficients string) map[string]float64 {
	coefficients := make(map[string]float64)
	if rawCoefficients == "" || common.UnmarshalJsonStr(rawCoefficients, &coefficients) != nil {
		return map[string]float64{}
	}
	if coefficients == nil {
		return map[string]float64{}
	}
	for group, coefficient := range coefficients {
		if group == "" || math.IsNaN(coefficient) || math.IsInf(coefficient, 0) || coefficient < 0 || coefficient > maxChannelMonitorRatio {
			delete(coefficients, group)
		}
	}
	return coefficients
}

func getChannelMonitorGroupCoefficient(coefficients map[string]float64, group string) float64 {
	coefficient, exists := coefficients[group]
	if !exists || !validateChannelMonitorRatio(&coefficient) {
		return defaultChannelMonitorGroupCoefficient
	}
	return coefficient
}

func normalizeChannelMonitorChannelOrder(channels []*model.Channel, channelIds []int) []int {
	availableChannelIds := make(map[int]struct{}, len(channels))
	for _, channel := range channels {
		availableChannelIds[channel.Id] = struct{}{}
	}

	orderedChannelIds := make([]int, 0, len(channels))
	seenChannelIds := make(map[int]struct{}, len(channels))
	for _, channelId := range channelIds {
		if _, exists := availableChannelIds[channelId]; !exists {
			continue
		}
		if _, exists := seenChannelIds[channelId]; exists {
			continue
		}
		orderedChannelIds = append(orderedChannelIds, channelId)
		seenChannelIds[channelId] = struct{}{}
	}
	for _, channel := range channels {
		if _, exists := seenChannelIds[channel.Id]; exists {
			continue
		}
		orderedChannelIds = append(orderedChannelIds, channel.Id)
	}
	return orderedChannelIds
}

func getChannelMonitorChannelOrder(channels []*model.Channel) []int {
	common.OptionMapRWMutex.RLock()
	rawChannelOrder := common.OptionMap[channelMonitorChannelOrderOption]
	common.OptionMapRWMutex.RUnlock()

	var channelIds []int
	if rawChannelOrder != "" && common.UnmarshalJsonStr(rawChannelOrder, &channelIds) != nil {
		channelIds = nil
	}
	return normalizeChannelMonitorChannelOrder(channels, channelIds)
}

func UpdateChannelMonitorChannelOrder(c *gin.Context) {
	var request channelMonitorOrderUpdateRequest
	if err := common.DecodeJson(c.Request.Body, &request); err != nil || request.ChannelIds == nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "无效的参数"})
		return
	}
	if len(*request.ChannelIds) > maxChannelMonitorChannelOrderCount {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "渠道排序数量过多"})
		return
	}

	channels, err := model.GetAllChannelsForMonitor()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	availableChannelIds := make(map[int]struct{}, len(channels))
	for _, channel := range channels {
		availableChannelIds[channel.Id] = struct{}{}
	}
	seenChannelIds := make(map[int]struct{}, len(*request.ChannelIds))
	for _, channelId := range *request.ChannelIds {
		if _, exists := availableChannelIds[channelId]; !exists {
			c.JSON(http.StatusBadRequest, gin.H{
				"success": false,
				"message": fmt.Sprintf("渠道 %d 不存在，请刷新后重试", channelId),
			})
			return
		}
		if _, exists := seenChannelIds[channelId]; exists {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "渠道排序中存在重复渠道"})
			return
		}
		seenChannelIds[channelId] = struct{}{}
	}

	channelOrder := normalizeChannelMonitorChannelOrder(channels, *request.ChannelIds)
	channelOrderBytes, err := common.Marshal(channelOrder)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if err := model.UpdateOptionsBulk(map[string]string{
		channelMonitorChannelOrderOption: string(channelOrderBytes),
	}); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"channel_order": channelOrder})
}

func UpdateChannelMonitorSettings(c *gin.Context) {
	var request channelMonitorSettingsUpdateRequest
	if err := common.DecodeJson(c.Request.Body, &request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "无效的参数"})
		return
	}
	if request.RoundTimeoutMinutes == nil && request.AutoUpdateIntervalMinutes == nil &&
		request.AutoUpdateRetryCount == nil &&
		request.AutoUpdateRetryDelaySeconds == nil &&
		request.ChannelConcurrencyWaitSeconds == nil &&
		request.UpstreamRequestTimeoutSeconds == nil &&
		request.AutoUpdateConsecutiveFailureLimit == nil &&
		request.SyncFailureAlertThreshold == nil &&
		request.AutoDisableOnUpdateFailure == nil &&
		request.AutoDisableFailureRounds == nil &&
		request.AutoEnableOnCostRatioRecovery == nil &&
		request.AutoEnableOnBalanceRecovery == nil &&
		request.CostRetentionDays == nil &&
		request.RouteMetricRetentionDays == nil &&
		request.DurationBucketRetentionDays == nil &&
		request.EventOutboxRetentionDays == nil &&
		request.CostOutboxRetentionDays == nil &&
		request.QuotaDataRetentionDays == nil &&
		request.AuditLogRetentionDays == nil &&
		request.SubscriptionPreConsumeRetentionDays == nil &&
		request.DailyMetricRetentionDays == nil &&
		request.APIKeyMetricRetentionDays == nil &&
		request.ExecutionDetailRetentionDays == nil &&
		request.TaskRetentionDays == nil &&
		request.RatioMonitorTaskRetentionDays == nil &&
		request.SmartScheduleTaskRetentionDays == nil &&
		request.SmartScheduleProbeTaskRetentionDays == nil &&
		request.CleanupTaskRetentionDays == nil &&
		request.ChannelTestTaskRetentionDays == nil &&
		request.ModelUpdateTaskRetentionDays == nil &&
		request.RatioHistoryRetentionDays == nil &&
		request.StatusProbeHistoryRetentionDays == nil &&
		request.GroupMonitorRetentionDays == nil &&
		request.CleanupEnabled == nil &&
		request.CleanupBatchSize == nil &&
		request.CleanupBudgetSeconds == nil &&
		request.CleanupContinuationSeconds == nil &&
		request.CleanupIntervalMinutes == nil &&
		request.EmailNotificationEnabled == nil &&
		request.NotificationEmail == nil &&
		request.EmailNotificationTypes == nil &&
		request.ErrorMessageMapping == nil &&
		request.ErrorMessageWhitelist == nil &&
		request.ErrorMessageKeywords == nil &&
		request.RetryExcludeKeywords == nil &&
		request.RetryIncludeKeywords == nil &&
		request.ProbeResponseEnabled == nil &&
		request.ProbeResponseAllowedIPs == nil &&
		request.ProbeResponseMatchInput == nil &&
		request.ProbeResponseText == nil &&
		request.ProbeResponseRules == nil &&
		request.ProbeResponseMinDelayMs == nil &&
		request.ProbeResponseMaxDelayMs == nil &&
		request.ProbeResponseInputTokens == nil &&
		request.ProbeResponseCacheWriteTokens == nil &&
		request.ProbeResponseCachedTokens == nil &&
		request.ProbeResponseOutputTokens == nil &&
		request.RelayHeaderTimeoutSeconds == nil &&
		request.SmartScheduleEnabled == nil &&
		request.SmartScheduleGroupPolicies == nil &&
		request.SmartSchedulePerformanceWindowMinutes == nil &&
		request.SmartScheduleRealtimeRetentionMinutes == nil &&
		request.SmartScheduleRealtimeSampleLimit == nil &&
		request.SmartScheduleRateLimitCooldownSeconds == nil &&
		request.SmartScheduleRateLimitRetryCount == nil &&
		request.SmartScheduleRateLimitRetryDelayMs == nil &&
		request.SmartScheduleForceReset == nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请提供要更新的设置"})
		return
	}
	forceResetSmartSchedule := request.SmartScheduleForceReset != nil && *request.SmartScheduleForceReset
	smartScheduleSettingsChanged := request.SmartScheduleEnabled != nil ||
		request.SmartScheduleGroupPolicies != nil ||
		request.SmartSchedulePerformanceWindowMinutes != nil ||
		request.SmartScheduleRealtimeRetentionMinutes != nil ||
		request.SmartScheduleRealtimeSampleLimit != nil ||
		request.SmartScheduleRateLimitCooldownSeconds != nil ||
		request.SmartScheduleRateLimitRetryCount != nil ||
		request.SmartScheduleRateLimitRetryDelayMs != nil || forceResetSmartSchedule
	if err := validateChannelMonitorRetentionRequest(request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	settings, err := loadChannelMonitorSettings(c.Request.Context())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if smartScheduleSettingsChanged && request.SmartScheduleControlRevision != nil &&
		settings.SmartScheduleControlRevision != *request.SmartScheduleControlRevision {
		if err := model.RefreshChannelSmartScheduleOptions(); err != nil {
			common.ApiError(c, err)
			return
		}
		settings, err = loadChannelMonitorSettings(c.Request.Context())
		if err != nil {
			common.ApiError(c, err)
			return
		}
	}
	values := make(map[string]string, 32)
	if request.ErrorMessageMapping != nil {
		errorMessageMapping := strings.TrimSpace(*request.ErrorMessageMapping)
		if err := service.ValidateErrorMessageMapping(errorMessageMapping); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
			return
		}
		settings.ErrorMessageMapping = errorMessageMapping
		values[channelMonitorErrorMessageMappingOption] = errorMessageMapping
	}
	if request.ErrorMessageWhitelist != nil {
		errorMessageWhitelist := strings.TrimSpace(*request.ErrorMessageWhitelist)
		if err := service.ValidateErrorMessageWhitelist(errorMessageWhitelist); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
			return
		}
		settings.ErrorMessageWhitelist = errorMessageWhitelist
		values[channelMonitorErrorMessageWhitelistOption] = errorMessageWhitelist
	}
	if request.ErrorMessageKeywords != nil {
		errorMessageKeywords := strings.TrimSpace(*request.ErrorMessageKeywords)
		if err := service.ValidateErrorMessageKeywords(errorMessageKeywords); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
			return
		}
		settings.ErrorMessageKeywords = errorMessageKeywords
		values[channelMonitorErrorMessageKeywordsOption] = errorMessageKeywords
	}
	if request.RetryExcludeKeywords != nil {
		keywords := strings.TrimSpace(*request.RetryExcludeKeywords)
		if err := service.ValidateRetryExcludeKeywords(keywords); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
			return
		}
		settings.RetryExcludeKeywords = keywords
		values[channelMonitorRetryExcludeKeywordsOption] = keywords
	}
	if request.RetryIncludeKeywords != nil {
		keywords := strings.TrimSpace(*request.RetryIncludeKeywords)
		if err := service.ValidateRetryIncludeKeywords(keywords); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
			return
		}
		settings.RetryIncludeKeywords = keywords
		values[channelMonitorRetryIncludeKeywordsOption] = keywords
	}
	if request.RoundTimeoutMinutes != nil {
		if *request.RoundTimeoutMinutes < 1 || *request.RoundTimeoutMinutes > 1440 {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "单轮执行超时必须在 1 到 1440 分钟之间"})
			return
		}
		settings.RoundTimeoutMinutes = *request.RoundTimeoutMinutes
		values[channelMonitorRoundTimeoutOption] = strconv.Itoa(settings.RoundTimeoutMinutes)
	}
	if request.AutoUpdateIntervalMinutes != nil && (*request.AutoUpdateIntervalMinutes < 0 ||
		*request.AutoUpdateIntervalMinutes > maxChannelMonitorAutoUpdateIntervalMinutes) {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "自动更新间隔必须在 0 到 525600 分钟之间",
		})
		return
	}
	if request.AutoUpdateIntervalMinutes != nil {
		settings.AutoUpdateIntervalMinutes = *request.AutoUpdateIntervalMinutes
		values[channelMonitorAutoUpdateIntervalOption] = strconv.Itoa(settings.AutoUpdateIntervalMinutes)
	}
	if request.AutoUpdateRetryCount != nil && (*request.AutoUpdateRetryCount < 0 ||
		*request.AutoUpdateRetryCount > maxChannelMonitorAutoUpdateRetryCount) {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "失败重试次数必须在 0 到 10 次之间",
		})
		return
	}
	if request.AutoUpdateRetryCount != nil {
		settings.AutoUpdateRetryCount = *request.AutoUpdateRetryCount
		values[channelMonitorAutoUpdateRetryCountOption] = strconv.Itoa(settings.AutoUpdateRetryCount)
	}
	if request.AutoUpdateRetryDelaySeconds != nil && (*request.AutoUpdateRetryDelaySeconds < 0 ||
		*request.AutoUpdateRetryDelaySeconds > maxChannelMonitorAutoUpdateRetryDelaySeconds) {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "失败重试等待时间必须在 0 到 600 秒之间",
		})
		return
	}
	if request.AutoUpdateRetryDelaySeconds != nil {
		settings.AutoUpdateRetryDelaySeconds = *request.AutoUpdateRetryDelaySeconds
		values[channelMonitorAutoUpdateRetryDelaySecondsOption] = strconv.Itoa(settings.AutoUpdateRetryDelaySeconds)
	}
	if request.ChannelConcurrencyWaitSeconds != nil && (*request.ChannelConcurrencyWaitSeconds < minChannelMonitorChannelConcurrencyWaitSeconds ||
		*request.ChannelConcurrencyWaitSeconds > maxChannelMonitorChannelConcurrencyWaitSeconds) {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "渠道满载等待时间必须在 0 到 600 秒之间",
		})
		return
	}
	if request.ChannelConcurrencyWaitSeconds != nil {
		settings.ChannelConcurrencyWaitSeconds = *request.ChannelConcurrencyWaitSeconds
		values[channelMonitorChannelConcurrencyWaitSecondsOption] = strconv.Itoa(settings.ChannelConcurrencyWaitSeconds)
	}
	if request.UpstreamRequestTimeoutSeconds != nil &&
		(*request.UpstreamRequestTimeoutSeconds < minChannelMonitorUpstreamRequestTimeoutSeconds ||
			*request.UpstreamRequestTimeoutSeconds > maxChannelMonitorUpstreamRequestTimeoutSeconds) {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "上游请求超时时间必须在 1 到 600 秒之间",
		})
		return
	}
	if request.UpstreamRequestTimeoutSeconds != nil {
		settings.UpstreamRequestTimeoutSeconds = *request.UpstreamRequestTimeoutSeconds
		values[channelMonitorUpstreamRequestTimeoutOption] = strconv.Itoa(settings.UpstreamRequestTimeoutSeconds)
	}
	if request.AutoUpdateConsecutiveFailureLimit != nil &&
		(*request.AutoUpdateConsecutiveFailureLimit < minChannelMonitorAutoUpdateConsecutiveFailureLimit ||
			*request.AutoUpdateConsecutiveFailureLimit > maxChannelMonitorAutoUpdateConsecutiveFailureLimit) {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "连续失败停止次数必须在 0 到 100 次之间，0 表示不自动停止",
		})
		return
	}
	if request.AutoUpdateConsecutiveFailureLimit != nil {
		settings.AutoUpdateConsecutiveFailureLimit = *request.AutoUpdateConsecutiveFailureLimit
		values[channelMonitorAutoUpdateConsecutiveFailureLimitOption] = strconv.Itoa(settings.AutoUpdateConsecutiveFailureLimit)
	}
	if request.SyncFailureAlertThreshold != nil {
		if *request.SyncFailureAlertThreshold < minChannelMonitorSyncFailureAlertThreshold ||
			*request.SyncFailureAlertThreshold > maxChannelMonitorSyncFailureAlertThreshold {
			c.JSON(http.StatusBadRequest, gin.H{
				"success": false,
				"message": "同步失败告警次数必须在 1 到 100 次之间",
			})
			return
		}
		settings.SyncFailureAlertThreshold = *request.SyncFailureAlertThreshold
		values[channelMonitorSyncFailureAlertThresholdOption] = strconv.Itoa(settings.SyncFailureAlertThreshold)
	}
	if request.AutoDisableOnUpdateFailure != nil {
		settings.AutoDisableOnUpdateFailure = *request.AutoDisableOnUpdateFailure
		values[channelMonitorAutoDisableOnUpdateFailureOption] = strconv.FormatBool(settings.AutoDisableOnUpdateFailure)
	}
	if request.AutoDisableFailureRounds != nil {
		if *request.AutoDisableFailureRounds < 1 || *request.AutoDisableFailureRounds > maxChannelMonitorAutoDisableFailureRounds {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "自动禁用轮数必须在 1 到 100 轮之间"})
			return
		}
		settings.AutoDisableFailureRounds = *request.AutoDisableFailureRounds
		values[channelMonitorAutoDisableFailureRoundsOption] = strconv.Itoa(settings.AutoDisableFailureRounds)
	}
	if request.AutoEnableOnCostRatioRecovery != nil {
		settings.AutoEnableOnCostRatioRecovery = *request.AutoEnableOnCostRatioRecovery
		values[channelMonitorAutoEnableOnCostRatioRecoveryOption] = strconv.FormatBool(settings.AutoEnableOnCostRatioRecovery)
	}
	if request.AutoEnableOnBalanceRecovery != nil {
		settings.AutoEnableOnBalanceRecovery = *request.AutoEnableOnBalanceRecovery
		values[channelMonitorAutoEnableOnBalanceRecoveryOption] = strconv.FormatBool(settings.AutoEnableOnBalanceRecovery)
	}
	if request.CostRetentionDays != nil && (*request.CostRetentionDays < minChannelMonitorCostRetentionDays ||
		*request.CostRetentionDays > maxChannelMonitorCostRetentionDays) {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "成本数据保留天数必须在 1 到 3650 天之间",
		})
		return
	}
	if request.CostRetentionDays != nil {
		settings.CostRetentionDays = *request.CostRetentionDays
		values[channelMonitorCostRetentionDaysOption] = strconv.Itoa(settings.CostRetentionDays)
	}
	if request.RouteMetricRetentionDays != nil && (*request.RouteMetricRetentionDays < minChannelMonitorCostRetentionDays ||
		*request.RouteMetricRetentionDays > maxChannelMonitorCostRetentionDays) {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "路由分钟指标保留天数必须在 1 到 3650 天之间",
		})
		return
	}
	if request.RouteMetricRetentionDays != nil {
		settings.RouteMetricRetentionDays = *request.RouteMetricRetentionDays
		values[channelMonitorRouteMetricRetentionDaysOption] = strconv.Itoa(settings.RouteMetricRetentionDays)
	}
	if request.DurationBucketRetentionDays != nil && (*request.DurationBucketRetentionDays < minChannelMonitorCostRetentionDays ||
		*request.DurationBucketRetentionDays > maxChannelMonitorCostRetentionDays) {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "延迟分桶保留天数必须在 1 到 3650 天之间",
		})
		return
	}
	if request.EventOutboxRetentionDays != nil {
		values[model.MonitorEventRetention.Key] = strconv.Itoa(*request.EventOutboxRetentionDays)
	}
	if request.CostOutboxRetentionDays != nil {
		values[model.CostEventRetention.Key] = strconv.Itoa(*request.CostOutboxRetentionDays)
	}
	if request.QuotaDataRetentionDays != nil {
		values[model.QuotaDataRetention.Key] = strconv.Itoa(*request.QuotaDataRetentionDays)
	}
	if request.AuditLogRetentionDays != nil {
		values[model.AuditLogRetention.Key] = strconv.Itoa(*request.AuditLogRetentionDays)
	}
	if request.SubscriptionPreConsumeRetentionDays != nil {
		values[model.SubscriptionPreConsumeRetention.Key] = strconv.Itoa(*request.SubscriptionPreConsumeRetentionDays)
	}
	if request.DailyMetricRetentionDays != nil && (*request.DailyMetricRetentionDays < model.ChannelMonitorDailyMetricMinRetentionDays ||
		*request.DailyMetricRetentionDays > maxChannelMonitorCostRetentionDays) {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "业务日统计保留天数必须在 2 到 3650 天之间",
		})
		return
	}
	if request.DurationBucketRetentionDays != nil {
		settings.DurationBucketRetentionDays = *request.DurationBucketRetentionDays
		values[channelMonitorDurationBucketRetentionDaysOption] = strconv.Itoa(settings.DurationBucketRetentionDays)
	}
	if request.DailyMetricRetentionDays != nil {
		settings.DailyMetricRetentionDays = *request.DailyMetricRetentionDays
		values[channelMonitorDailyMetricRetentionDaysOption] = strconv.Itoa(settings.DailyMetricRetentionDays)
	}
	if request.APIKeyMetricRetentionDays != nil && (*request.APIKeyMetricRetentionDays < minChannelMonitorCostRetentionDays ||
		*request.APIKeyMetricRetentionDays > maxChannelMonitorCostRetentionDays) {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "API Key 分钟指标保留天数必须在 1 到 3650 天之间",
		})
		return
	}
	if request.APIKeyMetricRetentionDays != nil {
		settings.APIKeyMetricRetentionDays = *request.APIKeyMetricRetentionDays
		values[channelMonitorAPIKeyMetricRetentionDaysOption] = strconv.Itoa(settings.APIKeyMetricRetentionDays)
	}
	if request.ExecutionDetailRetentionDays != nil && (*request.ExecutionDetailRetentionDays < minChannelMonitorCostRetentionDays ||
		*request.ExecutionDetailRetentionDays > maxChannelMonitorCostRetentionDays) {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "智能调度执行明细保留天数必须在 1 到 3650 天之间",
		})
		return
	}
	if request.ExecutionDetailRetentionDays != nil {
		settings.ExecutionDetailRetentionDays = *request.ExecutionDetailRetentionDays
		values[channelMonitorExecutionDetailRetentionDaysOption] = strconv.Itoa(settings.ExecutionDetailRetentionDays)
	}
	if request.TaskRetentionDays != nil && (*request.TaskRetentionDays < minChannelMonitorCostRetentionDays ||
		*request.TaskRetentionDays > maxChannelMonitorCostRetentionDays) {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "渠道监控任务保留天数必须在 1 到 3650 天之间",
		})
		return
	}
	if request.TaskRetentionDays != nil {
		settings.TaskRetentionDays = *request.TaskRetentionDays
		values[channelMonitorTaskRetentionDaysOption] = strconv.Itoa(settings.TaskRetentionDays)
	}
	setTaskRetention := func(value *int, target *int, option string) {
		if value != nil {
			*target = *value
			values[option] = strconv.Itoa(*target)
		}
	}
	setTaskRetention(request.RatioMonitorTaskRetentionDays, &settings.RatioMonitorTaskRetentionDays, channelMonitorRatioMonitorTaskRetentionDaysOption)
	setTaskRetention(request.SmartScheduleTaskRetentionDays, &settings.SmartScheduleTaskRetentionDays, channelMonitorSmartScheduleTaskRetentionDaysOption)
	setTaskRetention(request.SmartScheduleProbeTaskRetentionDays, &settings.SmartScheduleProbeTaskRetentionDays, channelMonitorSmartScheduleProbeTaskRetentionDaysOption)
	setTaskRetention(request.CleanupTaskRetentionDays, &settings.CleanupTaskRetentionDays, channelMonitorCleanupTaskRetentionDaysOption)
	setTaskRetention(request.ChannelTestTaskRetentionDays, &settings.ChannelTestTaskRetentionDays, channelMonitorChannelTestTaskRetentionDaysOption)
	setTaskRetention(request.ModelUpdateTaskRetentionDays, &settings.ModelUpdateTaskRetentionDays, channelMonitorModelUpdateTaskRetentionDaysOption)
	if request.RatioHistoryRetentionDays != nil && (*request.RatioHistoryRetentionDays < minChannelMonitorCostRetentionDays ||
		*request.RatioHistoryRetentionDays > maxChannelMonitorCostRetentionDays) {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "倍率变更历史保留天数必须在 1 到 3650 天之间",
		})
		return
	}
	if request.RatioHistoryRetentionDays != nil {
		settings.RatioHistoryRetentionDays = *request.RatioHistoryRetentionDays
		values[channelMonitorRatioHistoryRetentionDaysOption] = strconv.Itoa(settings.RatioHistoryRetentionDays)
	}
	if request.StatusProbeHistoryRetentionDays != nil &&
		(*request.StatusProbeHistoryRetentionDays < minChannelMonitorCostRetentionDays ||
			*request.StatusProbeHistoryRetentionDays > maxChannelMonitorStatusProbeHistoryRetentionDays) {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "状态探测执行记录保留天数必须在 1 到 90 天之间",
		})
		return
	}
	if request.StatusProbeHistoryRetentionDays != nil {
		settings.StatusProbeHistoryRetentionDays = *request.StatusProbeHistoryRetentionDays
		values[channelMonitorStatusProbeHistoryRetentionDaysOption] = strconv.Itoa(settings.StatusProbeHistoryRetentionDays)
	}
	if request.GroupMonitorRetentionDays != nil && (*request.GroupMonitorRetentionDays < minChannelMonitorCostRetentionDays ||
		*request.GroupMonitorRetentionDays > maxChannelMonitorCostRetentionDays) {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "分组监控记录保留天数必须在 1 到 3650 天之间",
		})
		return
	}
	if request.GroupMonitorRetentionDays != nil {
		settings.GroupMonitorRetentionDays = *request.GroupMonitorRetentionDays
		values[channelMonitorGroupMonitorRetentionDaysOption] = strconv.Itoa(settings.GroupMonitorRetentionDays)
	}
	if request.CleanupEnabled != nil {
		settings.CleanupEnabled = *request.CleanupEnabled
		values[channelMonitorCleanupEnabledOption] = strconv.FormatBool(settings.CleanupEnabled)
	}
	if request.CleanupBatchSize != nil && (*request.CleanupBatchSize < minChannelMonitorCleanupBatchSize ||
		*request.CleanupBatchSize > maxChannelMonitorCleanupBatchSize) {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "清理批次大小必须在 1 到 10000 条之间",
		})
		return
	}
	if request.CleanupBatchSize != nil {
		settings.CleanupBatchSize = *request.CleanupBatchSize
		values[channelMonitorCleanupBatchSizeOption] = strconv.Itoa(settings.CleanupBatchSize)
	}
	if request.CleanupBudgetSeconds != nil && (*request.CleanupBudgetSeconds < minChannelMonitorCleanupBudgetSeconds ||
		*request.CleanupBudgetSeconds > maxChannelMonitorCleanupBudgetSeconds) {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "单轮清理预算必须在 1 到 300 秒之间",
		})
		return
	}
	if request.CleanupBudgetSeconds != nil {
		settings.CleanupBudgetSeconds = *request.CleanupBudgetSeconds
		values[channelMonitorCleanupBudgetSecondsOption] = strconv.Itoa(settings.CleanupBudgetSeconds)
	}
	if request.CleanupContinuationSeconds != nil &&
		(*request.CleanupContinuationSeconds < minChannelMonitorCleanupContinuationSeconds ||
			*request.CleanupContinuationSeconds > maxChannelMonitorCleanupContinuationSeconds) {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "清理续跑间隔必须在 15 到 3600 秒之间",
		})
		return
	}
	if request.CleanupContinuationSeconds != nil {
		settings.CleanupContinuationSeconds = *request.CleanupContinuationSeconds
		values[channelMonitorCleanupContinuationSecondsOption] = strconv.Itoa(settings.CleanupContinuationSeconds)
	}
	if request.CleanupIntervalMinutes != nil &&
		(*request.CleanupIntervalMinutes < minChannelMonitorCleanupIntervalMinutes ||
			*request.CleanupIntervalMinutes > maxChannelMonitorCleanupIntervalMinutes) {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "清理周期必须在 60 到 10080 分钟之间",
		})
		return
	}
	if request.CleanupIntervalMinutes != nil {
		settings.CleanupIntervalMinutes = *request.CleanupIntervalMinutes
		values[channelMonitorCleanupIntervalMinutesOption] = strconv.Itoa(settings.CleanupIntervalMinutes)
	}
	if settings.TaskRetentionDays < settings.ExecutionDetailRetentionDays {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "监控任务保留天数不能小于调度执行明细保留天数",
		})
		return
	}
	if request.EmailNotificationEnabled != nil {
		settings.EmailNotificationEnabled = *request.EmailNotificationEnabled
		values[channelMonitorEmailNotificationOption] = strconv.FormatBool(settings.EmailNotificationEnabled)
	}
	if request.NotificationEmail != nil {
		notificationEmail, err := normalizeChannelMonitorNotificationEmail(*request.NotificationEmail)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
			return
		}
		settings.NotificationEmail = notificationEmail
		values[channelMonitorNotificationEmailOption] = notificationEmail
	}
	if request.EmailNotificationTypes != nil {
		notificationTypes, err := normalizeChannelMonitorEmailNotificationTypes(*request.EmailNotificationTypes)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
			return
		}
		encoded, err := common.Marshal(notificationTypes)
		if err != nil {
			common.ApiError(c, err)
			return
		}
		settings.EmailNotificationTypes = notificationTypes
		values[channelMonitorEmailNotificationTypesOption] = string(encoded)
	}
	if settings.EmailNotificationEnabled && settings.NotificationEmail == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "开启邮件通知时请填写通知邮箱"})
		return
	}
	if settings.EmailNotificationEnabled && len(settings.EmailNotificationTypes) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "开启邮件通知时请至少选择一种通知类型"})
		return
	}
	probeResponseSettingsChanged := request.ProbeResponseEnabled != nil ||
		request.ProbeResponseAllowedIPs != nil ||
		request.ProbeResponseMatchInput != nil ||
		request.ProbeResponseText != nil ||
		request.ProbeResponseRules != nil ||
		request.ProbeResponseMinDelayMs != nil ||
		request.ProbeResponseMaxDelayMs != nil ||
		request.ProbeResponseInputTokens != nil ||
		request.ProbeResponseCacheWriteTokens != nil ||
		request.ProbeResponseCachedTokens != nil ||
		request.ProbeResponseOutputTokens != nil
	if probeResponseSettingsChanged {
		probeResponseConfig := channelprobe.ResponseConfig{
			Enabled:          settings.ProbeResponseEnabled,
			AllowedIPs:       settings.ProbeResponseAllowedIPs,
			MatchInput:       settings.ProbeResponseMatchInput,
			ResponseText:     settings.ProbeResponseText,
			Rules:            append([]channelprobe.ResponseRule(nil), settings.ProbeResponseRules...),
			MinDelayMs:       settings.ProbeResponseMinDelayMs,
			MaxDelayMs:       settings.ProbeResponseMaxDelayMs,
			InputTokens:      settings.ProbeResponseInputTokens,
			CacheWriteTokens: settings.ProbeResponseCacheWriteTokens,
			CachedTokens:     settings.ProbeResponseCachedTokens,
			OutputTokens:     settings.ProbeResponseOutputTokens,
		}
		if request.ProbeResponseEnabled != nil {
			probeResponseConfig.Enabled = *request.ProbeResponseEnabled
		}
		if request.ProbeResponseAllowedIPs != nil {
			probeResponseConfig.AllowedIPs = *request.ProbeResponseAllowedIPs
		}
		if request.ProbeResponseMatchInput != nil {
			probeResponseConfig.MatchInput = *request.ProbeResponseMatchInput
		}
		if request.ProbeResponseText != nil {
			probeResponseConfig.ResponseText = *request.ProbeResponseText
		}
		if request.ProbeResponseRules != nil {
			probeResponseConfig.Rules = *request.ProbeResponseRules
		} else {
			// Legacy scalar updates edit only the first pair, preserving the rest.
			probeResponseConfig.Rules[0].MatchInput = probeResponseConfig.MatchInput
			probeResponseConfig.Rules[0].ResponseText = probeResponseConfig.ResponseText
		}
		if request.ProbeResponseMinDelayMs != nil {
			probeResponseConfig.MinDelayMs = *request.ProbeResponseMinDelayMs
		}
		if request.ProbeResponseMaxDelayMs != nil {
			probeResponseConfig.MaxDelayMs = *request.ProbeResponseMaxDelayMs
		}
		if request.ProbeResponseInputTokens != nil {
			probeResponseConfig.InputTokens = *request.ProbeResponseInputTokens
		}
		if request.ProbeResponseCacheWriteTokens != nil {
			probeResponseConfig.CacheWriteTokens = *request.ProbeResponseCacheWriteTokens
		}
		if request.ProbeResponseCachedTokens != nil {
			probeResponseConfig.CachedTokens = *request.ProbeResponseCachedTokens
		}
		if request.ProbeResponseOutputTokens != nil {
			probeResponseConfig.OutputTokens = *request.ProbeResponseOutputTokens
		}
		normalizedProbeResponseConfig, err := channelprobe.NormalizeResponseConfig(probeResponseConfig)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
			return
		}
		settings.ProbeResponseEnabled = normalizedProbeResponseConfig.Enabled
		settings.ProbeResponseAllowedIPs = normalizedProbeResponseConfig.AllowedIPs
		settings.ProbeResponseMatchInput = normalizedProbeResponseConfig.MatchInput
		settings.ProbeResponseText = normalizedProbeResponseConfig.ResponseText
		settings.ProbeResponseRules = normalizedProbeResponseConfig.ResponseRules()
		settings.ProbeResponseMinDelayMs = normalizedProbeResponseConfig.MinDelayMs
		settings.ProbeResponseMaxDelayMs = normalizedProbeResponseConfig.MaxDelayMs
		settings.ProbeResponseInputTokens = normalizedProbeResponseConfig.InputTokens
		settings.ProbeResponseCacheWriteTokens = normalizedProbeResponseConfig.CacheWriteTokens
		settings.ProbeResponseCachedTokens = normalizedProbeResponseConfig.CachedTokens
		settings.ProbeResponseOutputTokens = normalizedProbeResponseConfig.OutputTokens
		if request.ProbeResponseEnabled != nil {
			values[channelMonitorProbeResponseOption] = strconv.FormatBool(settings.ProbeResponseEnabled)
		}
		if request.ProbeResponseAllowedIPs != nil {
			values[channelMonitorProbeResponseAllowedIPsOption] = settings.ProbeResponseAllowedIPs
		}
		if request.ProbeResponseRules != nil || request.ProbeResponseMatchInput != nil || request.ProbeResponseText != nil {
			rulesJSON, err := common.Marshal(settings.ProbeResponseRules)
			if err != nil {
				common.ApiError(c, err)
				return
			}
			values[channelprobe.RulesOptionKey] = string(rulesJSON)
			values[channelMonitorProbeResponseMatchInputOption] = settings.ProbeResponseMatchInput
			values[channelMonitorProbeResponseTextOption] = settings.ProbeResponseText
		}
		if request.ProbeResponseMinDelayMs != nil {
			values[channelMonitorProbeResponseMinDelayMsOption] = strconv.Itoa(settings.ProbeResponseMinDelayMs)
		}
		if request.ProbeResponseMaxDelayMs != nil {
			values[channelMonitorProbeResponseMaxDelayMsOption] = strconv.Itoa(settings.ProbeResponseMaxDelayMs)
		}
		if request.ProbeResponseInputTokens != nil {
			values[channelMonitorProbeResponseInputTokensOption] = strconv.Itoa(settings.ProbeResponseInputTokens)
		}
		if request.ProbeResponseCacheWriteTokens != nil {
			values[channelMonitorProbeResponseCacheWriteTokensOption] = strconv.Itoa(settings.ProbeResponseCacheWriteTokens)
		}
		if request.ProbeResponseCachedTokens != nil {
			values[channelMonitorProbeResponseCachedTokensOption] = strconv.Itoa(settings.ProbeResponseCachedTokens)
		}
		if request.ProbeResponseOutputTokens != nil {
			values[channelMonitorProbeResponseOutputTokensOption] = strconv.Itoa(settings.ProbeResponseOutputTokens)
		}
	}
	if request.RelayHeaderTimeoutSeconds != nil &&
		(*request.RelayHeaderTimeoutSeconds < 0 ||
			*request.RelayHeaderTimeoutSeconds > common.MaxRelayResponseHeaderTimeoutSeconds) {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "上游响应等待时间必须在 0 到 600 秒之间",
		})
		return
	}
	if request.RelayHeaderTimeoutSeconds != nil {
		settings.RelayHeaderTimeoutSeconds = *request.RelayHeaderTimeoutSeconds
		values[common.RelayResponseHeaderTimeoutOptionKey] = strconv.Itoa(settings.RelayHeaderTimeoutSeconds)
	}
	if request.SmartScheduleEnabled != nil {
		settings.SmartScheduleEnabled = *request.SmartScheduleEnabled
		values[channelMonitorSmartScheduleEnabledOption] = strconv.FormatBool(settings.SmartScheduleEnabled)
	}
	if request.SmartSchedulePerformanceWindowMinutes != nil &&
		!isChannelMonitorSmartScheduleWindowSupported(*request.SmartSchedulePerformanceWindowMinutes) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "智能调度性能窗口必须在 1 到 1440 分钟之间"})
		return
	}
	if request.SmartSchedulePerformanceWindowMinutes != nil {
		settings.SmartSchedulePerformanceWindowMinutes = *request.SmartSchedulePerformanceWindowMinutes
		values[channelMonitorSmartSchedulePerformanceWindowOption] = strconv.Itoa(settings.SmartSchedulePerformanceWindowMinutes)
	}
	if request.SmartScheduleGroupPolicies != nil {
		groupPolicies, err := normalizeChannelSmartScheduleGroupPolicies(*request.SmartScheduleGroupPolicies)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
			return
		}
		settings.SmartScheduleGroupPolicies = groupPolicies
		serializedGroupPolicies, err := common.Marshal(settings.SmartScheduleGroupPolicies)
		if err != nil {
			common.ApiError(c, err)
			return
		}
		values[channelMonitorSmartScheduleGroupPoliciesOption] = string(serializedGroupPolicies)
		values[channelMonitorSmartScheduleEnabledOption] = strconv.FormatBool(settings.SmartScheduleEnabled)
	}
	if request.SmartScheduleRealtimeRetentionMinutes != nil &&
		(*request.SmartScheduleRealtimeRetentionMinutes < minChannelMonitorSmartScheduleRealtimeRetentionMinutes ||
			*request.SmartScheduleRealtimeRetentionMinutes > maxChannelMonitorSmartScheduleRealtimeRetentionMinutes) {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "智能调度实时样本保留时间必须在 5 到 1440 分钟之间",
		})
		return
	}
	if request.SmartScheduleRealtimeRetentionMinutes != nil {
		settings.SmartScheduleRealtimeRetentionMinutes = *request.SmartScheduleRealtimeRetentionMinutes
		values[channelMonitorSmartScheduleRealtimeRetentionOption] = strconv.Itoa(settings.SmartScheduleRealtimeRetentionMinutes)
	}
	if request.SmartScheduleRealtimeSampleLimit != nil &&
		(*request.SmartScheduleRealtimeSampleLimit < minChannelMonitorSmartScheduleRealtimeSampleLimit ||
			*request.SmartScheduleRealtimeSampleLimit > maxChannelMonitorSmartScheduleRealtimeSampleLimit) {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "智能调度单路由实时样本上限必须在 1000 到 200000 条之间",
		})
		return
	}
	if request.SmartScheduleRealtimeSampleLimit != nil {
		settings.SmartScheduleRealtimeSampleLimit = *request.SmartScheduleRealtimeSampleLimit
		values[channelMonitorSmartScheduleRealtimeSampleLimitOption] = strconv.Itoa(settings.SmartScheduleRealtimeSampleLimit)
	}
	if request.SmartScheduleRealtimeRetentionMinutes == nil {
		requiredRetentionMinutes := max(
			settings.SmartSchedulePerformanceWindowMinutes,
			settings.SmartScheduleGroupPolicies.maxStabilityWindowMinutes(),
		)
		if settings.SmartScheduleRealtimeRetentionMinutes < requiredRetentionMinutes {
			settings.SmartScheduleRealtimeRetentionMinutes = requiredRetentionMinutes
			values[channelMonitorSmartScheduleRealtimeRetentionOption] = strconv.Itoa(requiredRetentionMinutes)
		}
	}
	if settings.SmartScheduleRealtimeRetentionMinutes < settings.SmartSchedulePerformanceWindowMinutes {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "实时样本保留时间不能短于性能窗口",
		})
		return
	}
	if settings.SmartScheduleRealtimeRetentionMinutes < settings.SmartScheduleGroupPolicies.maxStabilityWindowMinutes() {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "实时样本保留时间不能短于稳定性评分窗口",
		})
		return
	}
	if request.SmartScheduleRateLimitCooldownSeconds != nil &&
		(*request.SmartScheduleRateLimitCooldownSeconds < 0 ||
			*request.SmartScheduleRateLimitCooldownSeconds > maxChannelMonitorSmartScheduleRateLimitCooldownSeconds) {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "429 冷却时间必须在 0 到 300 秒之间",
		})
		return
	}
	if request.SmartScheduleRateLimitCooldownSeconds != nil {
		settings.SmartScheduleRateLimitCooldownSeconds = *request.SmartScheduleRateLimitCooldownSeconds
		values[channelMonitorSmartScheduleRateLimitCooldownOption] = strconv.Itoa(settings.SmartScheduleRateLimitCooldownSeconds)
	}
	if request.SmartScheduleRateLimitRetryCount != nil {
		count := *request.SmartScheduleRateLimitRetryCount
		if count < 0 || count > maxChannelMonitorSmartScheduleRateLimitRetryCount {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "429 原地重试次数必须在 0 到 10 次之间"})
			return
		}
		settings.SmartScheduleRateLimitRetryCount = count
		values[channelMonitorSmartScheduleRateLimitRetryCountOption] = strconv.Itoa(count)
	}
	if request.SmartScheduleRateLimitRetryDelayMs != nil {
		delay := *request.SmartScheduleRateLimitRetryDelayMs
		if delay < 0 || delay > maxChannelMonitorSmartScheduleRateLimitRetryDelayMs {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "429 重试间隔必须在 0 到 60000 毫秒之间"})
			return
		}
		settings.SmartScheduleRateLimitRetryDelayMs = delay
		values[channelMonitorSmartScheduleRateLimitRetryDelayOption] = strconv.Itoa(delay)
	}
	if forceResetSmartSchedule && !settings.SmartScheduleEnabled {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "启用智能调度后才能强制重置"})
		return
	}
	if (request.SmartScheduleEnabled != nil || request.SmartScheduleGroupPolicies != nil || forceResetSmartSchedule) &&
		settings.SmartScheduleEnabled && len(settings.SmartScheduleGroupPolicies) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "启用智能调度前请至少配置一个完整的分组策略"})
		return
	}
	if smartScheduleSettingsChanged {
		if request.SmartScheduleControlRevision == nil {
			c.JSON(http.StatusBadRequest, gin.H{
				"success": false,
				"message": "智能调度设置缺少配置修订号，请刷新后重试",
			})
			return
		}
		values[channelMonitorSmartScheduleControlRevisionOption] = common.GetUUID()
	}
	var expectedSmartScheduleControlRevision *string
	if smartScheduleSettingsChanged {
		expectedSmartScheduleControlRevision = request.SmartScheduleControlRevision
	}
	routingChanged, err := model.UpdateChannelMonitorSettingsOptions(
		values,
		smartScheduleSettingsChanged,
		expectedSmartScheduleControlRevision,
	)
	if err != nil {
		if errors.Is(err, model.ErrChannelMonitorSettingsChanged) {
			c.JSON(http.StatusConflict, gin.H{"success": false, "message": err.Error()})
			return
		}
		common.ApiError(c, err)
		return
	}
	if routingChanged {
		model.InitChannelCache()
	}
	settings, err = loadChannelMonitorSettings(c.Request.Context())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	previousSmartScheduleControlRevision := settings.SmartScheduleControlRevision
	if expectedSmartScheduleControlRevision != nil {
		previousSmartScheduleControlRevision = *expectedSmartScheduleControlRevision
	}
	cooldownRevisionApplied := true
	var cooldownRevisionError error
	if smartScheduleSettingsChanged {
		cooldownRevisionApplied, cooldownRevisionError = service.UpdateChannelRateLimitCooldownControlRevision(
			values[channelMonitorSmartScheduleControlRevisionOption],
			previousSmartScheduleControlRevision,
		)
	}
	forceResetTaskCreated := false
	forceResetTaskId := ""
	forceResetTaskError := ""
	var scheduleTaskError error
	scheduleTaskRequested := smartScheduleSettingsChanged && settings.SmartScheduleEnabled
	if scheduleTaskRequested && cooldownRevisionError != nil && forceResetSmartSchedule {
		forceResetTaskError = "429 冷却状态同步失败，未创建强制重置任务"
	} else if scheduleTaskRequested && !cooldownRevisionApplied && forceResetSmartSchedule {
		forceResetTaskError = "智能调度配置已被更新的修订覆盖，未创建强制重置任务"
	} else if scheduleTaskRequested && cooldownRevisionError == nil && cooldownRevisionApplied {
		payload := newChannelSmartScheduleTaskPayload("settings_update", "smart_schedule_settings_changed")
		payload.ForceReset = forceResetSmartSchedule
		task, created, err := service.EnqueueRequiredSystemTask(
			channelMonitorSmartScheduleTaskType,
			payload,
		)
		scheduleTaskError = err
		if forceResetSmartSchedule {
			forceResetTaskCreated = created
			if err != nil {
				forceResetTaskError = err.Error()
			} else {
				forceResetTaskId = task.TaskID
			}
			settings.SmartScheduleForceResetTaskCreated = &forceResetTaskCreated
			settings.SmartScheduleForceResetTaskId = forceResetTaskId
			settings.SmartScheduleForceResetTaskError = forceResetTaskError
		}
	}
	auditDetails := map[string]interface{}{
		"round_timeout_minutes":                      settings.RoundTimeoutMinutes,
		"auto_update_interval_minutes":               settings.AutoUpdateIntervalMinutes,
		"auto_update_retry_count":                    settings.AutoUpdateRetryCount,
		"auto_update_retry_delay_seconds":            settings.AutoUpdateRetryDelaySeconds,
		"channel_concurrency_wait_seconds":           settings.ChannelConcurrencyWaitSeconds,
		"upstream_request_timeout_seconds":           settings.UpstreamRequestTimeoutSeconds,
		"auto_update_consecutive_failure_limit":      settings.AutoUpdateConsecutiveFailureLimit,
		"sync_failure_alert_threshold":               settings.SyncFailureAlertThreshold,
		"auto_disable_on_update_failure":             settings.AutoDisableOnUpdateFailure,
		"auto_disable_failure_rounds":                settings.AutoDisableFailureRounds,
		"auto_enable_on_cost_ratio_recovery":         settings.AutoEnableOnCostRatioRecovery,
		"auto_enable_on_balance_recovery":            settings.AutoEnableOnBalanceRecovery,
		"cost_retention_days":                        settings.CostRetentionDays,
		"route_metric_retention_days":                settings.RouteMetricRetentionDays,
		"duration_bucket_retention_days":             settings.DurationBucketRetentionDays,
		"event_outbox_retention_days":                settings.EventOutboxRetentionDays,
		"cost_outbox_retention_days":                 settings.CostOutboxRetentionDays,
		"quota_data_retention_days":                  settings.QuotaDataRetentionDays,
		"audit_log_retention_days":                   settings.AuditLogRetentionDays,
		"subscription_pre_consume_retention_days":    settings.SubscriptionPreConsumeRetentionDays,
		"daily_metric_retention_days":                settings.DailyMetricRetentionDays,
		"api_key_metric_retention_days":              settings.APIKeyMetricRetentionDays,
		"execution_detail_retention_days":            settings.ExecutionDetailRetentionDays,
		"task_retention_days":                        settings.TaskRetentionDays,
		"ratio_monitor_task_retention_days":          settings.RatioMonitorTaskRetentionDays,
		"smart_schedule_task_retention_days":         settings.SmartScheduleTaskRetentionDays,
		"smart_schedule_probe_task_retention_days":   settings.SmartScheduleProbeTaskRetentionDays,
		"cleanup_task_retention_days":                settings.CleanupTaskRetentionDays,
		"channel_test_task_retention_days":           settings.ChannelTestTaskRetentionDays,
		"model_update_task_retention_days":           settings.ModelUpdateTaskRetentionDays,
		"ratio_history_retention_days":               settings.RatioHistoryRetentionDays,
		"status_probe_history_retention_days":        settings.StatusProbeHistoryRetentionDays,
		"group_monitor_retention_days":               settings.GroupMonitorRetentionDays,
		"cleanup_enabled":                            settings.CleanupEnabled,
		"cleanup_batch_size":                         settings.CleanupBatchSize,
		"cleanup_budget_seconds":                     settings.CleanupBudgetSeconds,
		"cleanup_continuation_seconds":               settings.CleanupContinuationSeconds,
		"cleanup_interval_minutes":                   settings.CleanupIntervalMinutes,
		"email_notification_enabled":                 settings.EmailNotificationEnabled,
		"notification_email_configured":              settings.NotificationEmail != "",
		"email_notification_types":                   settings.EmailNotificationTypes,
		"error_message_mapping_configured":           strings.TrimSpace(settings.ErrorMessageMapping) != "",
		"error_message_whitelist_configured":         strings.TrimSpace(settings.ErrorMessageWhitelist) != "",
		"error_message_keywords_configured":          strings.TrimSpace(settings.ErrorMessageKeywords) != "",
		"retry_exclude_keywords_configured":          strings.TrimSpace(settings.RetryExcludeKeywords) != "",
		"retry_include_keywords_configured":          strings.TrimSpace(settings.RetryIncludeKeywords) != "",
		"probe_response_enabled":                     settings.ProbeResponseEnabled,
		"probe_response_match_input":                 settings.ProbeResponseMatchInput,
		"probe_response_text":                        settings.ProbeResponseText,
		"probe_response_rules":                       settings.ProbeResponseRules,
		"probe_response_min_delay_ms":                settings.ProbeResponseMinDelayMs,
		"probe_response_max_delay_ms":                settings.ProbeResponseMaxDelayMs,
		"probe_response_input_tokens":                settings.ProbeResponseInputTokens,
		"probe_response_cache_write_tokens":          settings.ProbeResponseCacheWriteTokens,
		"probe_response_cached_tokens":               settings.ProbeResponseCachedTokens,
		"probe_response_output_tokens":               settings.ProbeResponseOutputTokens,
		"smart_schedule_enabled":                     settings.SmartScheduleEnabled,
		"smart_schedule_group_policies":              settings.SmartScheduleGroupPolicies,
		"smart_schedule_performance_window_minutes":  settings.SmartSchedulePerformanceWindowMinutes,
		"smart_schedule_realtime_retention_minutes":  settings.SmartScheduleRealtimeRetentionMinutes,
		"smart_schedule_realtime_sample_limit":       settings.SmartScheduleRealtimeSampleLimit,
		"smart_schedule_rate_limit_cooldown_seconds": settings.SmartScheduleRateLimitCooldownSeconds,
		"smart_schedule_force_reset":                 forceResetSmartSchedule,
		"smart_schedule_force_reset_created":         forceResetTaskCreated,
		"smart_schedule_force_reset_task_id":         forceResetTaskId,
		"smart_schedule_force_reset_error":           forceResetTaskError,
		"smart_schedule_cooldown_revision_applied":   cooldownRevisionApplied,
	}
	auditDetails["smart_schedule_rate_limit_same_channel_retry_count"] = settings.SmartScheduleRateLimitRetryCount
	auditDetails["smart_schedule_rate_limit_retry_delay_ms"] = settings.SmartScheduleRateLimitRetryDelayMs
	if cooldownRevisionError != nil {
		auditDetails["smart_schedule_cooldown_revision_error"] = cooldownRevisionError.Error()
	}
	if scheduleTaskError != nil {
		auditDetails["smart_schedule_task_error"] = scheduleTaskError.Error()
	}
	auditDetails["relay_response_header_timeout_seconds"] = settings.RelayHeaderTimeoutSeconds
	auditDetails["smart_schedule_status"] = "关闭"
	if settings.SmartScheduleEnabled {
		auditDetails["smart_schedule_status"] = "开启"
	}
	auditDetails["email_notification_status"] = "关闭"
	if settings.EmailNotificationEnabled {
		auditDetails["email_notification_status"] = "开启"
	}
	auditDetails["probe_response_status"] = "关闭"
	if settings.ProbeResponseEnabled {
		auditDetails["probe_response_status"] = "开启"
	}
	recordManageAudit(c, "channel.monitor_settings_changed", auditDetails)
	if cooldownRevisionError != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"message": "设置已保存，但 429 冷却状态同步失败，请重试当前设置",
		})
		return
	}
	if !cooldownRevisionApplied {
		c.JSON(http.StatusConflict, gin.H{
			"success": false,
			"message": "设置已保存，但已被更新的智能调度配置覆盖，请刷新后确认",
		})
		return
	}
	if scheduleTaskError != nil && !forceResetSmartSchedule {
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"message": "设置已保存，但智能调度更新任务创建失败，请重试当前设置",
		})
		return
	}
	common.ApiSuccess(c, settings)
}

func validateChannelMonitorRetentionRequest(request channelMonitorSettingsUpdateRequest) error {
	validateDays := func(value *int, min int, max int, message string) error {
		if value != nil && (*value < min || *value > max) {
			return errors.New(message)
		}
		return nil
	}
	if err := validateDays(request.CostRetentionDays, minChannelMonitorCostRetentionDays,
		maxChannelMonitorCostRetentionDays, "成本保留天数必须在 1 到 3650 天之间"); err != nil {
		return err
	}
	if err := validateDays(request.RouteMetricRetentionDays, minChannelMonitorCostRetentionDays,
		maxChannelMonitorCostRetentionDays, "路由分钟指标保留天数必须在 1 到 3650 天之间"); err != nil {
		return err
	}
	if err := validateDays(request.DurationBucketRetentionDays, minChannelMonitorCostRetentionDays,
		maxChannelMonitorCostRetentionDays, "延迟分桶保留天数必须在 1 到 3650 天之间"); err != nil {
		return err
	}
	if request.EventOutboxRetentionDays != nil && !model.MonitorEventRetention.Valid(*request.EventOutboxRetentionDays) {
		return errors.New("已投递监控事件保留天数必须为 3 到 3650 天")
	}
	if request.CostOutboxRetentionDays != nil && !model.CostEventRetention.Valid(*request.CostOutboxRetentionDays) {
		return errors.New("已处理成本事件保留天数必须为 7 到 3650 天")
	}
	if request.QuotaDataRetentionDays != nil && !model.QuotaDataRetention.Valid(*request.QuotaDataRetentionDays) {
		return errors.New("用量报表保留天数必须为 0 到 3650 天")
	}
	if request.AuditLogRetentionDays != nil && !model.AuditLogRetention.Valid(*request.AuditLogRetentionDays) {
		return errors.New("审计日志保留天数必须为 0 或 90 到 3650 天")
	}
	if request.SubscriptionPreConsumeRetentionDays != nil && !model.SubscriptionPreConsumeRetention.Valid(*request.SubscriptionPreConsumeRetentionDays) {
		return errors.New("订阅预扣记录保留天数必须为 7 到 3650 天")
	}
	if request.AuditLogRetentionDays != nil && *request.AuditLogRetentionDays > 0 && common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		return errors.New("ClickHouse 审计日志不支持按行清理")
	}
	if err := validateDays(request.DailyMetricRetentionDays, model.ChannelMonitorDailyMetricMinRetentionDays,
		maxChannelMonitorCostRetentionDays, "业务日统计保留天数必须在 2 到 3650 天之间"); err != nil {
		return err
	}
	if err := validateDays(request.APIKeyMetricRetentionDays, minChannelMonitorCostRetentionDays,
		maxChannelMonitorCostRetentionDays, "API Key 分钟指标保留天数必须在 1 到 3650 天之间"); err != nil {
		return err
	}
	if err := validateDays(request.ExecutionDetailRetentionDays, minChannelMonitorCostRetentionDays,
		maxChannelMonitorCostRetentionDays, "执行明细保留天数必须在 1 到 3650 天之间"); err != nil {
		return err
	}
	if err := validateDays(request.TaskRetentionDays, minChannelMonitorCostRetentionDays,
		maxChannelMonitorCostRetentionDays, "监控任务保留天数必须在 1 到 3650 天之间"); err != nil {
		return err
	}
	if err := validateDays(request.RatioMonitorTaskRetentionDays, minChannelMonitorCostRetentionDays,
		maxChannelMonitorCostRetentionDays, "渠道比例监控任务保留天数必须在 1 到 3650 天之间"); err != nil {
		return err
	}
	if err := validateDays(request.SmartScheduleTaskRetentionDays, minChannelMonitorCostRetentionDays,
		maxChannelMonitorCostRetentionDays, "智能调度任务保留天数必须在 1 到 3650 天之间"); err != nil {
		return err
	}
	if err := validateDays(request.SmartScheduleProbeTaskRetentionDays, minChannelMonitorCostRetentionDays,
		maxChannelMonitorCostRetentionDays, "智能调度探测任务保留天数必须在 1 到 3650 天之间"); err != nil {
		return err
	}
	if err := validateDays(request.CleanupTaskRetentionDays, minChannelMonitorCostRetentionDays,
		maxChannelMonitorCostRetentionDays, "清理任务保留天数必须在 1 到 3650 天之间"); err != nil {
		return err
	}
	if err := validateDays(request.ChannelTestTaskRetentionDays, minChannelMonitorCostRetentionDays,
		maxChannelMonitorCostRetentionDays, "渠道测试任务保留天数必须在 1 到 3650 天之间"); err != nil {
		return err
	}
	if err := validateDays(request.ModelUpdateTaskRetentionDays, minChannelMonitorCostRetentionDays,
		maxChannelMonitorCostRetentionDays, "模型更新任务保留天数必须在 1 到 3650 天之间"); err != nil {
		return err
	}
	if err := validateDays(request.RatioHistoryRetentionDays, minChannelMonitorCostRetentionDays,
		maxChannelMonitorCostRetentionDays, "倍率历史保留天数必须在 1 到 3650 天之间"); err != nil {
		return err
	}
	if err := validateDays(request.StatusProbeHistoryRetentionDays, minChannelMonitorCostRetentionDays,
		maxChannelMonitorStatusProbeHistoryRetentionDays, "状态探测历史保留天数必须在 1 到 90 天之间"); err != nil {
		return err
	}
	if err := validateDays(request.GroupMonitorRetentionDays, minChannelMonitorCostRetentionDays,
		maxChannelMonitorCostRetentionDays, "分组监控记录保留天数必须在 1 到 3650 天之间"); err != nil {
		return err
	}
	if request.TaskRetentionDays != nil && request.ExecutionDetailRetentionDays != nil &&
		*request.TaskRetentionDays < *request.ExecutionDetailRetentionDays {
		return errors.New("监控任务保留天数不能小于调度执行明细保留天数")
	}
	if request.CleanupBatchSize != nil && (*request.CleanupBatchSize < minChannelMonitorCleanupBatchSize ||
		*request.CleanupBatchSize > maxChannelMonitorCleanupBatchSize) {
		return errors.New("清理批次大小必须在 1 到 10000 条之间")
	}
	if request.CleanupBudgetSeconds != nil && (*request.CleanupBudgetSeconds < minChannelMonitorCleanupBudgetSeconds ||
		*request.CleanupBudgetSeconds > maxChannelMonitorCleanupBudgetSeconds) {
		return errors.New("单轮清理预算必须在 1 到 300 秒之间")
	}
	if request.CleanupContinuationSeconds != nil &&
		(*request.CleanupContinuationSeconds < minChannelMonitorCleanupContinuationSeconds ||
			*request.CleanupContinuationSeconds > maxChannelMonitorCleanupContinuationSeconds) {
		return errors.New("清理续跑间隔必须在 15 到 3600 秒之间")
	}
	if request.CleanupIntervalMinutes != nil &&
		(*request.CleanupIntervalMinutes < minChannelMonitorCleanupIntervalMinutes ||
			*request.CleanupIntervalMinutes > maxChannelMonitorCleanupIntervalMinutes) {
		return errors.New("清理周期必须在 60 到 10080 分钟之间")
	}
	return nil
}
