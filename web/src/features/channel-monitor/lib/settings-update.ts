/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import type { ChannelMonitorSettings } from '../types'
import type { ChannelMonitorSettingsFormValues } from './schema'
import { channelMonitorSmartScheduleGroupPoliciesToApi } from './smart-schedule-group-policy'

export type ChannelMonitorSettingsUpdateMode = 'general' | 'schedule'

export function createChannelMonitorSettingsUpdatePayload(
  mode: ChannelMonitorSettingsUpdateMode,
  values: ChannelMonitorSettingsFormValues,
  smartScheduleControlRevision: string
): Partial<ChannelMonitorSettings> & {
  smart_schedule_force_reset?: boolean
} {
  if (mode === 'schedule') {
    return {
      smart_schedule_control_revision: smartScheduleControlRevision,
      smart_schedule_enabled: values.smartScheduleEnabled,
      smart_schedule_group_policies:
        channelMonitorSmartScheduleGroupPoliciesToApi(
          values.smartScheduleGroupPolicies
        ),
      smart_schedule_performance_window_minutes:
        values.smartSchedulePerformanceWindowMinutes,
      smart_schedule_realtime_retention_minutes:
        values.smartScheduleRealtimeRetentionMinutes,
      smart_schedule_realtime_sample_limit:
        values.smartScheduleRealtimeSampleLimit,
      smart_schedule_rate_limit_cooldown_seconds:
        values.smartScheduleRateLimitCooldownSeconds,
      smart_schedule_rate_limit_same_channel_retry_count:
        values.smartScheduleRateLimitSameChannelRetryCount,
      smart_schedule_rate_limit_retry_delay_ms:
        values.smartScheduleRateLimitRetryDelayMs,
      relay_response_header_timeout_seconds:
        values.relayResponseHeaderTimeoutSeconds,
      smart_schedule_force_reset: values.smartScheduleForceReset,
    }
  }

  return {
    round_timeout_minutes: values.roundTimeoutMinutes,
    auto_update_interval_minutes: values.autoUpdateIntervalMinutes,
    auto_update_retry_count: values.autoUpdateRetryCount,
    auto_update_retry_delay_seconds: values.autoUpdateRetryDelaySeconds,
    channel_concurrency_wait_seconds: values.channelConcurrencyWaitSeconds,
    upstream_request_timeout_seconds: values.upstreamRequestTimeoutSeconds,
    auto_update_consecutive_failure_limit:
      values.autoUpdateConsecutiveFailureLimit,
    sync_failure_alert_threshold: values.syncFailureAlertThreshold,
    auto_disable_on_update_failure: values.autoDisableOnUpdateFailure,
    auto_disable_failure_rounds: values.autoDisableFailureRounds,
    auto_enable_on_cost_ratio_recovery: values.autoEnableOnCostRatioRecovery,
    auto_enable_on_balance_recovery: values.autoEnableOnBalanceRecovery,
    cost_retention_days: values.costRetentionDays,
    route_metric_retention_days: values.routeMetricRetentionDays,
    duration_bucket_retention_days: values.durationBucketRetentionDays,
    event_outbox_retention_days: values.eventOutboxRetentionDays,
    cost_outbox_retention_days: values.costOutboxRetentionDays,
    quota_data_retention_days: values.quotaDataRetentionDays,
    audit_log_retention_days: values.auditLogRetentionDays,
    subscription_pre_consume_retention_days:
      values.subscriptionPreConsumeRetentionDays,
    daily_metric_retention_days: values.dailyMetricRetentionDays,
    api_key_metric_retention_days: values.apiKeyMetricRetentionDays,
    execution_detail_retention_days: values.executionDetailRetentionDays,
    task_retention_days: values.taskRetentionDays,
    ratio_monitor_task_retention_days: values.ratioMonitorTaskRetentionDays,
    smart_schedule_task_retention_days: values.smartScheduleTaskRetentionDays,
    smart_schedule_probe_task_retention_days:
      values.smartScheduleProbeTaskRetentionDays,
    cleanup_task_retention_days: values.cleanupTaskRetentionDays,
    channel_test_task_retention_days: values.channelTestTaskRetentionDays,
    model_update_task_retention_days: values.modelUpdateTaskRetentionDays,
    ratio_history_retention_days: values.ratioHistoryRetentionDays,
    status_probe_history_retention_days: values.statusProbeHistoryRetentionDays,
    group_monitor_retention_days: values.groupMonitorRetentionDays,
    cleanup_enabled: values.cleanupEnabled,
    cleanup_batch_size: values.cleanupBatchSize,
    cleanup_budget_seconds: values.cleanupBudgetSeconds,
    cleanup_continuation_seconds: values.cleanupContinuationSeconds,
    cleanup_interval_minutes: values.cleanupIntervalMinutes,
    email_notification_enabled: values.emailNotificationEnabled,
    notification_email: values.notificationEmail,
    email_notification_types: values.emailNotificationTypes,
    error_message_mapping: values.errorMessageMapping,
    error_message_whitelist: values.errorMessageWhitelist,
    error_message_keywords: values.errorMessageKeywords,
    retry_exclude_keywords: values.retryExcludeKeywords,
    retry_include_keywords: values.retryIncludeKeywords,
    probe_response_enabled: values.probeResponseEnabled,
    probe_response_allowed_ips: values.probeResponseAllowedIPs,
    probe_response_rules: values.probeResponseRules.map((rule) => ({
      match_input: rule.matchInput,
      response_text: rule.responseText,
    })),
    probe_response_min_delay_ms: values.probeResponseMinDelayMs,
    probe_response_max_delay_ms: values.probeResponseMaxDelayMs,
    probe_response_input_tokens: values.probeResponseInputTokens,
    probe_response_cache_write_tokens: values.probeResponseCacheWriteTokens,
    probe_response_cached_tokens: values.probeResponseCachedTokens,
    probe_response_output_tokens: values.probeResponseOutputTokens,
  }
}
