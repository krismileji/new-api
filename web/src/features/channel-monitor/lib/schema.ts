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
import * as z from 'zod'

import {
  DEFAULT_CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_CONTROLS,
  DEFAULT_CHANNEL_MONITOR_SMART_SCHEDULE_SCORING,
} from '../constants'
import type {
  ChannelMonitorEmailNotificationType,
  ChannelMonitorPolicyAction,
  ChannelMonitorSmartScheduleApplyMode,
  ChannelMonitorSmartScheduleFixedOrder,
  ChannelMonitorSmartScheduleGroupPolicy,
  ChannelMonitorSmartScheduleSampleMode,
  ChannelMonitorSmartScheduleSamplingOrder,
  ChannelMonitorSmartScheduleStrategy,
  ChannelMonitorUpstreamAuthType,
  ChannelMonitorUpstreamType,
} from '../types'
import { CHANNEL_MONITOR_SUBSCRIPTION_DAYS } from './cost-conversion'
import { CHANNEL_MONITOR_EMAIL_NOTIFICATION_TYPES } from './email-notification'
import { slowFailureRetryStatusTokens } from './smart-schedule-group-policy'

export const MAX_MONITOR_RATIO = 1_000_000
export const MAX_BALANCE_THRESHOLD = 1_000_000_000_000
export const MAX_COST_CONVERSION_AMOUNT = 1_000_000_000_000
export const MAX_CUSTOM_UPSTREAM_BALANCE = 1_000_000_000_000_000
export const MAX_CUSTOM_UPSTREAM_ENTRIES = 32
export const MAX_CUSTOM_UPSTREAM_BODY_BYTES = 49_152
export const MAX_AUTO_UPDATE_INTERVAL_MINUTES = 525_600
export const MAX_AUTO_UPDATE_RETRY_COUNT = 10
export const MAX_AUTO_UPDATE_RETRY_DELAY_SECONDS = 600
export const DEFAULT_AUTO_UPDATE_RETRY_COUNT = 3
export const DEFAULT_AUTO_UPDATE_RETRY_DELAY_SECONDS = 0
export const MIN_CHANNEL_CONCURRENCY_WAIT_SECONDS = 0
export const MAX_CHANNEL_CONCURRENCY_WAIT_SECONDS = 600
export const DEFAULT_CHANNEL_CONCURRENCY_WAIT_SECONDS = 1
export const MIN_CHANNEL_MONITOR_UPSTREAM_REQUEST_TIMEOUT_SECONDS = 1
export const MAX_CHANNEL_MONITOR_UPSTREAM_REQUEST_TIMEOUT_SECONDS = 600
export const DEFAULT_CHANNEL_MONITOR_UPSTREAM_REQUEST_TIMEOUT_SECONDS = 30
export const MIN_AUTO_UPDATE_CONSECUTIVE_FAILURE_LIMIT = 0
export const MAX_AUTO_UPDATE_CONSECUTIVE_FAILURE_LIMIT = 100
export const DEFAULT_AUTO_UPDATE_CONSECUTIVE_FAILURE_LIMIT = 10
export const MAX_AUTO_DISABLE_FAILURE_ROUNDS = 100
export const DEFAULT_AUTO_DISABLE_FAILURE_ROUNDS = 3
export const MIN_SYNC_FAILURE_ALERT_THRESHOLD = 1
export const MAX_SYNC_FAILURE_ALERT_THRESHOLD = 100
export const DEFAULT_ROUND_TIMEOUT_MINUTES = 3
export const DEFAULT_SYNC_FAILURE_ALERT_THRESHOLD = 3
export const MAX_CHANNEL_CONCURRENCY_LIMIT = 100_000
export const MAX_CHANNEL_RPM_LIMIT = 100_000
export const MIN_CHANNEL_MONITOR_COST_RETENTION_DAYS = 1
export const MAX_CHANNEL_MONITOR_COST_RETENTION_DAYS = 3_650
export const DEFAULT_CHANNEL_MONITOR_COST_RETENTION_DAYS = 30
export const DEFAULT_CHANNEL_MONITOR_ROUTE_METRIC_RETENTION_DAYS = 30
export const DEFAULT_CHANNEL_MONITOR_DURATION_BUCKET_RETENTION_DAYS = 30
export const DEFAULT_CHANNEL_MONITOR_DAILY_METRIC_RETENTION_DAYS = 30
export const DEFAULT_HISTORY_RETENTION = {
  event_outbox_retention_days: 7,
  cost_outbox_retention_days: 30,
  quota_data_retention_days: 180,
  audit_log_retention_days: 0,
  subscription_pre_consume_retention_days: 7,
} as const
export const DEFAULT_CHANNEL_MONITOR_API_KEY_METRIC_RETENTION_DAYS = 7
export const DEFAULT_CHANNEL_MONITOR_EXECUTION_DETAIL_RETENTION_DAYS = 3
export const DEFAULT_CHANNEL_MONITOR_TASK_RETENTION_DAYS = 7
export const DEFAULT_CHANNEL_MONITOR_RATIO_MONITOR_TASK_RETENTION_DAYS = 7
export const DEFAULT_CHANNEL_MONITOR_SMART_SCHEDULE_TASK_RETENTION_DAYS = 7
export const DEFAULT_CHANNEL_MONITOR_SMART_SCHEDULE_PROBE_TASK_RETENTION_DAYS = 3
export const DEFAULT_CHANNEL_MONITOR_CLEANUP_TASK_RETENTION_DAYS = 7
export const DEFAULT_CHANNEL_MONITOR_CHANNEL_TEST_TASK_RETENTION_DAYS = 7
export const DEFAULT_CHANNEL_MONITOR_MODEL_UPDATE_TASK_RETENTION_DAYS = 7
export const DEFAULT_CHANNEL_MONITOR_RATIO_HISTORY_RETENTION_DAYS = 365
export const MAX_CHANNEL_MONITOR_STATUS_PROBE_HISTORY_RETENTION_DAYS = 90
export const DEFAULT_CHANNEL_MONITOR_STATUS_PROBE_HISTORY_RETENTION_DAYS = 7
export const DEFAULT_CHANNEL_MONITOR_GROUP_MONITOR_RETENTION_DAYS = 7
export const DEFAULT_CHANNEL_MONITOR_CLEANUP_ENABLED = true
export const MIN_CHANNEL_MONITOR_CLEANUP_BATCH_SIZE = 1
export const MAX_CHANNEL_MONITOR_CLEANUP_BATCH_SIZE = 10_000
export const DEFAULT_CHANNEL_MONITOR_CLEANUP_BATCH_SIZE = 1_000
export const MIN_CHANNEL_MONITOR_CLEANUP_BUDGET_SECONDS = 1
export const MAX_CHANNEL_MONITOR_CLEANUP_BUDGET_SECONDS = 300
export const DEFAULT_CHANNEL_MONITOR_CLEANUP_BUDGET_SECONDS = 10
export const MIN_CHANNEL_MONITOR_CLEANUP_CONTINUATION_SECONDS = 15
export const MAX_CHANNEL_MONITOR_CLEANUP_CONTINUATION_SECONDS = 3_600
export const DEFAULT_CHANNEL_MONITOR_CLEANUP_CONTINUATION_SECONDS = 60
export const MIN_CHANNEL_MONITOR_CLEANUP_INTERVAL_MINUTES = 60
export const MAX_CHANNEL_MONITOR_CLEANUP_INTERVAL_MINUTES = 10_080
export const DEFAULT_CHANNEL_MONITOR_CLEANUP_INTERVAL_MINUTES = 1_440
export const MAX_RELAY_RESPONSE_HEADER_TIMEOUT_SECONDS = 600
export const MAX_ERROR_MESSAGE_MAPPING_ENTRIES = 100
export const MAX_ERROR_MESSAGE_MAPPING_KEY_LENGTH = 128
export const MAX_ERROR_MESSAGE_MAPPING_MESSAGE_LENGTH = 4096
export const MAX_ERROR_MESSAGE_KEYWORDS = 32
export const MAX_ERROR_MESSAGE_KEYWORD_LENGTH = 128
export const MAX_RETRY_EXCLUDE_KEYWORDS = 32
export const MAX_RETRY_EXCLUDE_KEYWORD_LENGTH = 128
export const MAX_ERROR_MESSAGE_WHITELIST_CODES = 32
export const MAX_ERROR_MESSAGE_WHITELIST_CODE_LENGTH = 128
export const DEFAULT_PROBE_RESPONSE_MATCH_INPUT = 'hi'
export const DEFAULT_PROBE_RESPONSE_TEXT = 'Hi. What are you working on?'
export const DEFAULT_PROBE_RESPONSE_MIN_DELAY_MS = 500
export const DEFAULT_PROBE_RESPONSE_MAX_DELAY_MS = 2_000
export const DEFAULT_PROBE_RESPONSE_INPUT_TOKENS = 4_387
export const DEFAULT_PROBE_RESPONSE_CACHE_WRITE_TOKENS = 0
export const DEFAULT_PROBE_RESPONSE_CACHED_TOKENS = 3_840
export const DEFAULT_PROBE_RESPONSE_OUTPUT_TOKENS = 14
export const MAX_PROBE_RESPONSE_MATCH_INPUT_LENGTH = 4_096
export const MAX_PROBE_RESPONSE_TEXT_LENGTH = 16_384
export const MAX_PROBE_RESPONSE_ALLOWED_IPS_LENGTH = 4_096
export const MAX_PROBE_RESPONSE_ALLOWED_IP_COUNT = 64
export const MAX_PROBE_RESPONSE_DELAY_MS = 600_000
export const MAX_PROBE_RESPONSE_TOKEN_COUNT = 1_000_000
export const MAX_PROBE_RESPONSE_RULES = 32
export const MAX_SMART_SCHEDULE_MIN_SAMPLES = 100_000
export const MAX_SMART_SCHEDULE_MODEL_COUNT = 100
export const MAX_SMART_SCHEDULE_GROUP_COUNT = 100
export const MAX_SMART_SCHEDULE_COOLDOWN_MINUTES = 525_600
export const MAX_SMART_SCHEDULE_EXPLORATION_TRAFFIC_PERCENT = 20
export const MAX_SMART_SCHEDULE_EXPLORATION_PROMPT_K_TOKENS = 1_000
export const MAX_SMART_SCHEDULE_PROBE_INTERVAL_MINUTES = 525_600
export const MIN_SMART_SCHEDULE_WINDOW_MINUTES = 1
export const MAX_SMART_SCHEDULE_WINDOW_MINUTES = 1_440
export const MIN_SMART_SCHEDULE_REALTIME_RETENTION_MINUTES = 5
export const MAX_SMART_SCHEDULE_REALTIME_RETENTION_MINUTES = 1_440
export const DEFAULT_SMART_SCHEDULE_REALTIME_RETENTION_MINUTES = 60
export const MIN_SMART_SCHEDULE_REALTIME_SAMPLE_LIMIT = 1_000
export const MAX_SMART_SCHEDULE_REALTIME_SAMPLE_LIMIT = 200_000
export const DEFAULT_SMART_SCHEDULE_REALTIME_SAMPLE_LIMIT = 20_000
export const DEFAULT_SMART_SCHEDULE_RATE_LIMIT_COOLDOWN_SECONDS = 30
export const MAX_SMART_SCHEDULE_RATE_LIMIT_COOLDOWN_SECONDS = 300
export const MAX_SMART_SCHEDULE_ADAPTIVE_SAMPLING_BASE_PERCENT = 10
export const MAX_SMART_SCHEDULE_ADAPTIVE_SAMPLING_PERCENT = 49
export const MIN_SMART_SCHEDULE_BURST_FAILURE_WINDOW_MINUTES = 1
export const MAX_SMART_SCHEDULE_BURST_FAILURE_WINDOW_MINUTES = 60
export const MAX_SMART_SCHEDULE_BURST_FAILURE_WINDOW_REQUESTS = 1_000
export const MIN_SMART_SCHEDULE_ADAPTIVE_SAMPLING_WINDOW_MINUTES = 1
export const MAX_SMART_SCHEDULE_ADAPTIVE_SAMPLING_WINDOW_MINUTES = 60
export const MAX_SMART_SCHEDULE_ADAPTIVE_SAMPLING_WINDOW_REQUESTS = 1_000
export const MAX_SMART_SCHEDULE_ADAPTIVE_MIN_COMPARABLE_CHANNELS = 10
export const MAX_SMART_SCHEDULE_JITTER_TOLERANCE_PERCENT = 50
export const MIN_SMART_SCHEDULE_PRIMARY_TRAFFIC_PERCENT = 51
export const MAX_SMART_SCHEDULE_PRIMARY_TRAFFIC_PERCENT = 99
export const MAX_SMART_SCHEDULE_PRIMARY_SWITCH_THRESHOLD_PERCENT = 100
export const MAX_SMART_SCHEDULE_JITTER_SLOW_THRESHOLD_SECONDS = 60
export const MAX_SMART_SCHEDULE_SAME_CHANNEL_RETRY_COUNT = 10
export const MAX_SMART_SCHEDULE_SAME_CHANNEL_RETRY_DELAY_MS = 60_000
export const DEFAULT_SMART_SCHEDULE_SLOW_FAILURE_ENABLED_RETRY_COUNT = 1
export const MAX_SMART_SCHEDULE_SLOW_FAILURE_RETRY_SECONDS = 600
export const DEFAULT_SMART_SCHEDULE_RATE_LIMIT_RETRY_COUNT = 3
export const DEFAULT_SMART_SCHEDULE_RATE_LIMIT_RETRY_DELAY_MS = 1000
export const MAX_SMART_SCHEDULE_RATE_LIMIT_RETRY_COUNT = 10
export const MAX_SMART_SCHEDULE_RATE_LIMIT_RETRY_DELAY_MS = 60000

const probeResponseIPAddressSchema = z.union([z.ipv4(), z.ipv6()])
export const probeResponseRulesSchema = z
  .array(
    z.object({
      matchInput: z
        .string()
        .trim()
        .min(1, '探针匹配输入不能为空')
        .max(
          MAX_PROBE_RESPONSE_MATCH_INPUT_LENGTH,
          '探针匹配输入不能超过 4096 个字符'
        ),
      responseText: z
        .string()
        .trim()
        .min(1, '探针响应文本不能为空')
        .max(
          MAX_PROBE_RESPONSE_TEXT_LENGTH,
          '探针响应文本不能超过 16384 个字符'
        ),
    })
  )
  .min(1, '请至少配置一组探针输入输出')
  .max(MAX_PROBE_RESPONSE_RULES, '探针输入输出不能超过 32 组')
  .superRefine((rules, context) => {
    const inputs = new Set<string>()
    for (const [index, rule] of rules.entries()) {
      const input = rule.matchInput.toLowerCase()
      if (inputs.has(input)) {
        context.addIssue({
          code: 'custom',
          path: [index, 'matchInput'],
          message: '探针匹配输入不能重复',
        })
      }
      inputs.add(input)
    }
  })

const probeResponseAllowedIPsSchema = z
  .string()
  .trim()
  .max(
    MAX_PROBE_RESPONSE_ALLOWED_IPS_LENGTH,
    '探针生效 IP 配置不能超过 4096 个字符'
  )
  .superRefine((value, context) => {
    const addresses = value.split(/[,\s]+/).filter(Boolean)
    if (addresses.length > MAX_PROBE_RESPONSE_ALLOWED_IP_COUNT) {
      context.addIssue({
        code: 'custom',
        message: '探针生效 IP 不能超过 64 个',
      })
      return
    }
    if (
      addresses.some(
        (address) => !probeResponseIPAddressSchema.safeParse(address).success
      )
    ) {
      context.addIssue({
        code: 'custom',
        message: '请输入有效的 IPv4 或 IPv6 地址',
      })
    }
  })
  .default('')

const channelMonitorSmartScheduleApplyModes = [
  'weight',
  'priority_weight',
] as const satisfies readonly ChannelMonitorSmartScheduleApplyMode[]

const channelMonitorSmartScheduleStrategies = [
  'ratio',
  'first_token',
  'tps',
  'smart',
] as const satisfies readonly ChannelMonitorSmartScheduleStrategy[]

const channelMonitorSmartScheduleSampleModes = [
  'off',
  'traffic',
  'probe',
] as const satisfies readonly ChannelMonitorSmartScheduleSampleMode[]

const channelMonitorSmartScheduleSamplingOrders = [
  'priority_weight',
  'ratio',
] as const satisfies readonly ChannelMonitorSmartScheduleSamplingOrder[]

const channelMonitorPolicyActions = [
  'none',
  'update_group_ratio',
  'disable_channel',
  'remove_from_group',
] as const satisfies readonly ChannelMonitorPolicyAction[]

const smartSchedulePercentageSchema = z.coerce
  .number()
  .finite('占比必须是有效数字')
  .min(0, '占比不能小于 0%')
  .max(100, '占比不能超过 100%')

const smartScheduleMetricPercentagesSchema = z.object({
  costRatioPercent: smartSchedulePercentageSchema,
  firstTokenPercent: smartSchedulePercentageSchema,
  tpsPercent: smartSchedulePercentageSchema,
})

const smartScheduleScoringSchema = z
  .object({
    stabilityPercent: smartSchedulePercentageSchema,
    primaryTrafficPercent: z.coerce
      .number()
      .finite('主渠道目标流量必须是有效数字')
      .min(
        MIN_SMART_SCHEDULE_PRIMARY_TRAFFIC_PERCENT,
        '主渠道目标流量不能小于 51%'
      )
      .max(
        MAX_SMART_SCHEDULE_PRIMARY_TRAFFIC_PERCENT,
        '主渠道目标流量不能超过 99%'
      ),
    primarySwitchThresholdPercent: z.coerce
      .number()
      .finite('主渠道切换分差必须是有效数字')
      .min(0, '主渠道切换分差不能小于 0%')
      .max(
        MAX_SMART_SCHEDULE_PRIMARY_SWITCH_THRESHOLD_PERCENT,
        '主渠道切换分差不能超过 100%'
      ),
    smart: smartScheduleMetricPercentagesSchema,
    ratio: smartScheduleMetricPercentagesSchema,
  })
  .superRefine((values, context) => {
    const scoringGroups = [
      {
        key: 'smart' as const,
        label: '智能调度',
        percentages: values.smart,
      },
      {
        key: 'ratio' as const,
        label: '按成本倍率调度',
        percentages: values.ratio,
      },
    ]
    for (const group of scoringGroups) {
      const total =
        group.percentages.costRatioPercent +
        group.percentages.firstTokenPercent +
        group.percentages.tpsPercent
      if (Math.abs(total - 100) > 0.000001) {
        context.addIssue({
          code: 'custom',
          path: [group.key, 'tpsPercent'],
          message: `${group.label}的指标占比合计必须为 100%`,
        })
      }
    }
    if (values.ratio.costRatioPercent <= 0) {
      context.addIssue({
        code: 'custom',
        path: ['ratio', 'costRatioPercent'],
        message: '按成本倍率调度的成本倍率占比必须大于 0%',
      })
    }
  })

const smartScheduleModelsSchema = z
  .array(
    z
      .string()
      .trim()
      .min(1, '基准模型不能为空')
      .max(255, '基准模型不能超过 255 个字符')
  )
  .max(MAX_SMART_SCHEDULE_MODEL_COUNT, '基准模型不能超过 100 个')

const smartScheduleMinSamplesSchema = z.coerce
  .number()
  .int('最少样本数必须是整数')
  .min(1, '最少样本数不能小于 1')
  .max(MAX_SMART_SCHEDULE_MIN_SAMPLES, '最少样本数不能超过 100000')

const smartScheduleStabilityScoreSchema = z.coerce
  .number()
  .finite('稳定性得分必须是有效数字')
  .min(0, '稳定性得分不能小于 0%')
  .max(100, '稳定性得分不能超过 100%')

const smartScheduleStabilityWindowMinutesSchema = z.coerce
  .number()
  .int('稳定性评分窗口必须是整数')
  .min(MIN_SMART_SCHEDULE_WINDOW_MINUTES, '稳定性评分窗口不能小于 1 分钟')
  .max(MAX_SMART_SCHEDULE_WINDOW_MINUTES, '稳定性评分窗口不能超过 1440 分钟')

const smartScheduleFastFailurePenaltySchema = z.coerce
  .number()
  .finite('快速失败惩罚必须是有效数字')
  .min(0, '快速失败惩罚不能小于 0%')
  .max(100, '快速失败惩罚不能超过 100%')

const smartScheduleFailureSecondsSchema = z.coerce
  .number()
  .finite('失败耗时界限必须是有效数字')
  .gt(0, '失败耗时界限必须大于 0 秒')
  .max(60, '失败耗时界限不能超过 60 秒')

const smartScheduleFastFailureSecondsSchema = z.coerce
  .number()
  .finite('快速失败界限必须是有效数字')
  .gt(0, '快速失败界限必须大于 0 秒')
  .lt(60, '快速失败界限必须小于 60 秒')

function smartScheduleRetryInteger(
  label: string,
  unit: string,
  min: number,
  max: number
) {
  return z.preprocess(
    (value) =>
      typeof value === 'string' && value.trim() ? Number(value) : value,
    z
      .number({ error: `${label}必须是有效数字` })
      .int(`${label}必须是整数`)
      .min(min, `${label}不能小于 ${min} ${unit}`)
      .max(max, `${label}不能超过 ${max} ${unit}`)
  )
}

const slowRetryCodesSchema = z
  .string()
  .trim()
  .superRefine((value, context) => {
    const codes = slowFailureRetryStatusTokens(value)
    if (codes.some((code) => !/^5[0-9]{2}$/.test(code))) {
      context.addIssue({
        code: 'custom',
        message: '请输入 500–599 的三位整数，用逗号分隔',
      })
    } else if (codes.includes('504')) {
      context.addIssue({ code: 'custom', message: '慢失败重试不支持 504' })
    } else if (new Set(codes).size !== codes.length) {
      context.addIssue({ code: 'custom', message: '慢失败重试状态码不能重复' })
    }
  })

const smartScheduleRuntimeFailureThresholdSchema = z.coerce
  .number()
  .int('运行时失败阈值必须是整数')
  .min(1, '运行时失败阈值不能小于 1 次')
  .max(100, '运行时失败阈值不能超过 100 次')

const smartScheduleBurstFailureWindowMinutesSchema = z.coerce
  .number()
  .int('保护失败窗口分钟数必须是整数')
  .min(
    MIN_SMART_SCHEDULE_BURST_FAILURE_WINDOW_MINUTES,
    '保护失败窗口不能小于 1 分钟'
  )
  .max(
    MAX_SMART_SCHEDULE_BURST_FAILURE_WINDOW_MINUTES,
    '保护失败窗口不能超过 60 分钟'
  )

const smartScheduleBurstFailureWindowRequestsSchema = z.coerce
  .number()
  .int('保护失败窗口请求数必须是整数')
  .min(1, '保护失败窗口请求数不能小于 1 次')
  .max(
    MAX_SMART_SCHEDULE_BURST_FAILURE_WINDOW_REQUESTS,
    '保护失败窗口请求数不能超过 1000 次'
  )

const smartScheduleBurstFailureThresholdPercentSchema = z.coerce
  .number()
  .finite('窗口失败阈值必须是有效数字')
  .gt(0, '窗口失败阈值必须大于 0%')
  .max(100, '窗口失败阈值不能超过 100%')

const smartScheduleJitterToleranceSchema = z.coerce
  .number()
  .finite('允许抖动必须是有效数字')
  .min(0, '允许抖动不能小于 0%')
  .max(MAX_SMART_SCHEDULE_JITTER_TOLERANCE_PERCENT, '允许抖动不能超过 50%')

const smartScheduleJitterSlowThresholdSchema = z.preprocess(
  (value) => (value === '' ? undefined : value),
  z.coerce
    .number()
    .finite('慢成功阈值必须是有效数字')
    .min(0, '慢成功阈值不能小于 0 秒')
    .max(
      MAX_SMART_SCHEDULE_JITTER_SLOW_THRESHOLD_SECONDS,
      '慢成功阈值不能超过 60 秒'
    )
)

const smartScheduleCooldownSchema = z.coerce
  .number()
  .int('降级时长必须是整数')
  .min(1, '降级时长不能小于 1 分钟')
  .max(MAX_SMART_SCHEDULE_COOLDOWN_MINUTES, '降级时长不能超过 525600 分钟')

const smartScheduleExplorationTrafficSchema = z.coerce
  .number()
  .finite('探索流量必须是有效数字')
  .gt(0, '探索流量必须大于 0%')
  .max(MAX_SMART_SCHEDULE_EXPLORATION_TRAFFIC_PERCENT, '探索流量不能超过 20%')

const smartScheduleExplorationPromptKTokensSchema = z.preprocess(
  (value) => (value === '' ? undefined : value),
  z.coerce
    .number()
    .finite('探索请求上限必须是有效数字')
    .int('探索请求上限必须是整数 K Token')
    .min(0, '探索请求上限不能小于 0K Token')
    .max(
      MAX_SMART_SCHEDULE_EXPLORATION_PROMPT_K_TOKENS,
      '探索请求上限不能超过 1000K Token'
    )
)

const smartScheduleStabilityReleasePromptKTokensSchema = z.preprocess(
  (value) => (value === '' ? undefined : value),
  z.coerce
    .number()
    .finite('稳定性释放请求上限必须是有效数字')
    .int('稳定性释放请求上限必须是整数 K Token')
    .min(0, '稳定性释放请求上限不能小于 0K Token')
    .max(
      MAX_SMART_SCHEDULE_EXPLORATION_PROMPT_K_TOKENS,
      '稳定性释放请求上限不能超过 1000K Token'
    )
)

const smartScheduleProbeIntervalSchema = z.coerce
  .number()
  .int('探测间隔必须是整数')
  .min(1, '探测间隔不能小于 1 分钟')
  .max(
    MAX_SMART_SCHEDULE_PROBE_INTERVAL_MINUTES,
    '探测间隔不能超过 525600 分钟'
  )

const smartScheduleAdaptiveSamplingPercentSchema = (
  min: number,
  max: number,
  label: string
) =>
  z.preprocess(
    (value) => (value === '' ? undefined : value),
    z.coerce
      .number()
      .finite(`${label}必须是有效数字`)
      .min(min, `${label}不能小于 ${min}%`)
      .max(max, `${label}不能超过 ${max}%`)
  )

const smartScheduleAdaptiveSamplingSecondsSchema = (label: string) =>
  z.preprocess(
    (value) => (value === '' ? undefined : value),
    z.coerce
      .number()
      .finite(`${label}必须是有效数字`)
      .min(0, `${label}不能小于 0 秒`)
      .max(60, `${label}不能超过 60 秒`)
  )

const smartScheduleAdaptiveSamplingWindowMinutesSchema = z.preprocess(
  (value) => (value === '' ? undefined : value),
  z.coerce
    .number()
    .finite('请求比例窗口分钟数必须是有效数字')
    .int('请求比例窗口分钟数必须是整数')
    .min(
      MIN_SMART_SCHEDULE_ADAPTIVE_SAMPLING_WINDOW_MINUTES,
      '请求比例窗口不能小于 1 分钟'
    )
    .max(
      MAX_SMART_SCHEDULE_ADAPTIVE_SAMPLING_WINDOW_MINUTES,
      '请求比例窗口不能超过 60 分钟'
    )
)

const smartScheduleAdaptiveSamplingWindowRequestsSchema = z.preprocess(
  (value) => (value === '' ? undefined : value),
  z.coerce
    .number()
    .finite('请求比例窗口请求数必须是有效数字')
    .int('请求比例窗口请求数必须是整数')
    .min(1, '请求比例窗口请求数不能小于 1 次')
    .max(
      MAX_SMART_SCHEDULE_ADAPTIVE_SAMPLING_WINDOW_REQUESTS,
      '请求比例窗口请求数不能超过 1000 次'
    )
)

const smartScheduleAdaptiveSamplingRequestPercentSchema = (label: string) =>
  z.preprocess(
    (value) => (value === '' ? undefined : value),
    z.coerce
      .number()
      .finite(`${label}必须是有效数字`)
      .gt(0, `${label}必须大于 0%`)
      .max(100, `${label}不能超过 100%`)
  )

const smartScheduleAdaptiveSamplingComparableChannelsSchema = z.preprocess(
  (value) => (value === '' ? undefined : value),
  z.coerce
    .number()
    .int('最少可比渠道数必须是整数')
    .min(2, '最少可比渠道数不能小于 2')
    .max(
      MAX_SMART_SCHEDULE_ADAPTIVE_MIN_COMPARABLE_CHANNELS,
      '最少可比渠道数不能超过 10'
    )
)

function fixedOrderError(
  order: ChannelMonitorSmartScheduleFixedOrder,
  model: string,
  policy: {
    models: string[]
    stabilityEnabled: boolean
    immediateEjectionEnabled: boolean
    overrideCount: number
  }
): string | undefined {
  if (policy.overrideCount > MAX_SMART_SCHEDULE_MODEL_COUNT) {
    return '单独配置渠道顺序的模型不能超过 100 个'
  }
  if (model && policy.models.length && !policy.models.includes(model)) {
    return '不在参与模型范围内，请恢复该模型或移除其调度设置'
  }
  const ids = order.channel_ids ?? []
  if (order.mode === 'manual' && !ids.length) return '手动固定至少需要一个渠道'
  if (ids.some((id) => !Number.isSafeInteger(id) || id <= 0)) {
    return '渠道编号必须是正整数'
  }
  if (new Set(ids).size !== ids.length) return '固定渠道不能重复'
  if (
    order.mode === 'manual' &&
    (!policy.stabilityEnabled || !policy.immediateEjectionEnabled)
  ) {
    return '手动固定需要同时开启稳定性保护和立即摘除'
  }
}

const smartScheduleFixedOrderSchema = z.object({
  mode: z.enum(['auto', 'manual']),
  channel_ids: z.array(z.number()).optional(),
  allow_fallback: z.boolean().optional(),
  auto_failback: z.boolean().optional(),
})

export function createFixedOrderEditSchema(
  policy: ChannelMonitorSmartScheduleGroupPolicy | undefined
) {
  const overrides = new Set(Object.keys(policy?.model_fixed_orders ?? {}))
  return z
    .object({
      scope: z.string(),
      modelOrder: smartScheduleFixedOrderSchema.optional(),
      groupOrder: smartScheduleFixedOrderSchema.optional(),
      confirmed: z.boolean(),
    })
    .superRefine((values, context) => {
      // Only the selected scope is submitted. The other draft may be unfinished.
      const order = values.scope ? values.modelOrder : values.groupOrder
      if (!policy || !order) return
      const addingModel = values.scope && !overrides.has(values.scope)
      const message = fixedOrderError(order, values.scope, {
        models: policy.models,
        overrideCount: overrides.size + (addingModel ? 1 : 0),
        stabilityEnabled: policy.stability_enabled || values.confirmed,
        immediateEjectionEnabled:
          policy.immediate_ejection_enabled !== false || values.confirmed,
      })
      if (message) {
        context.addIssue({
          code: 'custom',
          path: [values.scope ? 'modelOrder' : 'groupOrder'],
          message,
        })
      }
    })
}

export type FixedOrderEdit = z.infer<
  ReturnType<typeof createFixedOrderEditSchema>
>

// Keep model names as values so dots in a model name never become form paths.
const smartScheduleFixedOrdersSchema = z.array(
  z.object({
    model: z.string(),
    order: smartScheduleFixedOrderSchema,
  })
)

const smartSchedulePolicyShape = {
  fixedOrders: smartScheduleFixedOrdersSchema.optional(),
  strategy: z.enum(channelMonitorSmartScheduleStrategies),
  stabilityEnabled: z.boolean(),
  immediateEjectionEnabled: z
    .boolean()
    .default(
      DEFAULT_CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_CONTROLS.immediateEjectionEnabled
    ),
  stabilityWindowMinutes: smartScheduleStabilityWindowMinutesSchema,
  jitterEnabled: z.boolean(),
  jitterTolerancePercent: smartScheduleJitterToleranceSchema,
  jitterSlowThresholdSeconds: smartScheduleJitterSlowThresholdSchema,
  scoring: smartScheduleScoringSchema,
  applyMode: z.enum(channelMonitorSmartScheduleApplyModes),
  models: smartScheduleModelsSchema,
  modelOrder: smartScheduleModelsSchema.default([]),
  minSamples: smartScheduleMinSamplesSchema,
  recoveryStabilityScore: smartScheduleStabilityScoreSchema,
  fastFailurePenaltyPercent: smartScheduleFastFailurePenaltySchema,
  fastFailureSeconds: smartScheduleFastFailureSecondsSchema,
  fastFailureSameChannelRetryCount: smartScheduleRetryInteger(
    '快速失败同渠道重试次数',
    '次',
    0,
    MAX_SMART_SCHEDULE_SAME_CHANNEL_RETRY_COUNT
  ).default(
    DEFAULT_CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_CONTROLS.fastFailureSameChannelRetryCount
  ),
  fastFailureSameChannelRetryDelayMs: smartScheduleRetryInteger(
    '快速失败同渠道重试延迟',
    '毫秒',
    0,
    MAX_SMART_SCHEDULE_SAME_CHANNEL_RETRY_DELAY_MS
  ).default(
    DEFAULT_CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_CONTROLS.fastFailureSameChannelRetryDelayMs
  ),
  slowFailureSameChannelRetryCount: smartScheduleRetryInteger(
    '慢失败同渠道重试次数',
    '次',
    0,
    MAX_SMART_SCHEDULE_SAME_CHANNEL_RETRY_COUNT
  ).default(
    DEFAULT_CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_CONTROLS.slowFailureSameChannelRetryCount
  ),
  slowFailureSameChannelRetryDelayMs: smartScheduleRetryInteger(
    '慢失败同渠道重试延迟',
    '毫秒',
    0,
    MAX_SMART_SCHEDULE_SAME_CHANNEL_RETRY_DELAY_MS
  ).default(
    DEFAULT_CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_CONTROLS.slowFailureSameChannelRetryDelayMs
  ),
  slowFailureRetryMaxSeconds: smartScheduleRetryInteger(
    '慢失败重试总时限',
    '秒',
    1,
    MAX_SMART_SCHEDULE_SLOW_FAILURE_RETRY_SECONDS
  ).default(
    DEFAULT_CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_CONTROLS.slowFailureRetryMaxSeconds
  ),
  slowFailureRetryStatusCodes: slowRetryCodesSchema.default(
    DEFAULT_CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_CONTROLS.slowFailureRetryStatusCodes
  ),
  slowFailureSeconds: smartScheduleFailureSecondsSchema,
  burstFailureWindowMinutes:
    smartScheduleBurstFailureWindowMinutesSchema.default(
      DEFAULT_CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_CONTROLS.burstFailureWindowMinutes
    ),
  burstFailureWindowRequests:
    smartScheduleBurstFailureWindowRequestsSchema.default(
      DEFAULT_CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_CONTROLS.burstFailureWindowRequests
    ),
  burstFailureThresholdPercent:
    smartScheduleBurstFailureThresholdPercentSchema.default(
      DEFAULT_CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_CONTROLS.burstFailureThresholdPercent
    ),
  consecutiveFailureThreshold:
    smartScheduleRuntimeFailureThresholdSchema.default(
      DEFAULT_CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_CONTROLS.consecutiveFailureThreshold
    ),
  recoverySuccessThreshold: smartScheduleRuntimeFailureThresholdSchema.default(
    DEFAULT_CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_CONTROLS.recoverySuccessThreshold
  ),
  cooldownMinutes: smartScheduleCooldownSchema,
  sampleMode: z.enum(channelMonitorSmartScheduleSampleModes),
  samplingOrder: z.enum(channelMonitorSmartScheduleSamplingOrders),
  explorationTrafficPercent: smartScheduleExplorationTrafficSchema,
  explorationMaxPromptKTokens: smartScheduleExplorationPromptKTokensSchema,
  stabilityReleaseMaxPromptKTokens:
    smartScheduleStabilityReleasePromptKTokensSchema,
  probeIntervalMinutes: smartScheduleProbeIntervalSchema,
  degradedProbeEnabled: z
    .boolean()
    .default(
      DEFAULT_CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_CONTROLS.degradedProbeEnabled
    ),
  adaptiveSamplingEnabled: z.boolean(),
  adaptiveSamplingBasePercent: smartScheduleAdaptiveSamplingPercentSchema(
    0,
    MAX_SMART_SCHEDULE_ADAPTIVE_SAMPLING_BASE_PERCENT,
    '自适应采样基础预算'
  ),
  adaptiveSamplingMaxPercent: smartScheduleAdaptiveSamplingPercentSchema(
    1,
    MAX_SMART_SCHEDULE_ADAPTIVE_SAMPLING_PERCENT,
    '自适应采样最大预算'
  ),
  adaptiveSamplingErrorWarningPercent:
    smartScheduleAdaptiveSamplingPercentSchema(0, 100, '错误告警阈值'),
  adaptiveSamplingErrorCriticalPercent:
    smartScheduleAdaptiveSamplingPercentSchema(0, 100, '错误高风险阈值'),
  firstTokenContext: z
    .object({
      enabled: z.boolean(),
      baseTokens: z.coerce.number().int().min(0).max(10_000_000),
      secondsPer10KTokens: z.coerce.number().min(0).max(60),
      maxExtraSeconds: z.coerce.number().min(0).max(300),
    })
    .optional(),
  adaptiveSamplingFirstTokenWarningSeconds:
    smartScheduleAdaptiveSamplingSecondsSchema('首字告警阈值'),
  adaptiveSamplingFirstTokenCriticalSeconds:
    smartScheduleAdaptiveSamplingSecondsSchema('首字高风险阈值'),
  adaptiveSamplingWindowMinutes:
    smartScheduleAdaptiveSamplingWindowMinutesSchema,
  adaptiveSamplingWindowRequests:
    smartScheduleAdaptiveSamplingWindowRequestsSchema,
  adaptiveSamplingFirstTokenWarningRequestPercent:
    smartScheduleAdaptiveSamplingRequestPercentSchema('首字告警请求占比'),
  adaptiveSamplingRecoverRequestPercent:
    smartScheduleAdaptiveSamplingRequestPercentSchema('恢复健康请求占比'),
  adaptiveSamplingSwitchConfirmRequestPercent:
    smartScheduleAdaptiveSamplingRequestPercentSchema('切换确认请求占比'),
  adaptiveSamplingMinComparableChannels:
    smartScheduleAdaptiveSamplingComparableChannelsSchema,
}

function normalizeInactiveSmartSchedulePolicy(value: unknown): unknown {
  if (typeof value !== 'object' || value === null || Array.isArray(value)) {
    return value
  }

  const policy = value as Record<string, unknown>
  const normalized: Record<string, unknown> = { ...policy }
  const defaults = DEFAULT_CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_CONTROLS

  const retryFields = [
    [
      'fastFailureSameChannelRetryCount',
      ['fastFailureSameChannelRetryDelayMs'],
    ],
    [
      'slowFailureSameChannelRetryCount',
      [
        'slowFailureSameChannelRetryDelayMs',
        'slowFailureRetryMaxSeconds',
        'slowFailureRetryStatusCodes',
      ],
    ],
  ] as const
  for (const [count, fields] of retryFields) {
    if (smartSchedulePolicyShape[count].safeParse(policy[count]).data !== 0) {
      continue
    }
    for (const name of fields) {
      if (!smartSchedulePolicyShape[name].safeParse(policy[name]).success) {
        normalized[name] = defaults[name]
      }
    }
  }

  if (policy.immediateEjectionEnabled === false) {
    const inactiveThresholds = [
      [
        'burstFailureWindowMinutes',
        smartScheduleBurstFailureWindowMinutesSchema,
      ],
      [
        'burstFailureWindowRequests',
        smartScheduleBurstFailureWindowRequestsSchema,
      ],
      [
        'burstFailureThresholdPercent',
        smartScheduleBurstFailureThresholdPercentSchema,
      ],
      [
        'consecutiveFailureThreshold',
        smartScheduleRuntimeFailureThresholdSchema,
      ],
    ] as const
    for (const [name, schema] of inactiveThresholds) {
      if (!schema.safeParse(policy[name]).success) {
        normalized[name] = defaults[name]
      }
    }
  }

  if (policy.sampleMode !== 'traffic') {
    normalized.explorationTrafficPercent = defaults.explorationTrafficPercent
    normalized.explorationMaxPromptKTokens =
      defaults.explorationMaxPromptKTokens
  }
  if (
    policy.sampleMode !== 'probe' &&
    !(
      policy.stabilityEnabled === true &&
      (policy.degradedProbeEnabled ?? defaults.degradedProbeEnabled) === true
    )
  ) {
    normalized.probeIntervalMinutes = defaults.probeIntervalMinutes
  }

  if (policy.stabilityEnabled !== true) {
    normalized.minSamples = defaults.minSamples
    normalized.recoveryStabilityScore = defaults.recoveryStabilityScore
    normalized.fastFailurePenaltyPercent = defaults.fastFailurePenaltyPercent
    // Keep the inactive scoring range valid for independently configured retries.
    normalized.slowFailureSeconds =
      Number(policy.fastFailureSeconds) < defaults.slowFailureSeconds
        ? defaults.slowFailureSeconds
        : 60
    normalized.recoverySuccessThreshold = defaults.recoverySuccessThreshold
    normalized.cooldownMinutes = defaults.cooldownMinutes
    normalized.stabilityReleaseMaxPromptKTokens =
      defaults.stabilityReleaseMaxPromptKTokens
    if (
      typeof policy.scoring === 'object' &&
      policy.scoring !== null &&
      !Array.isArray(policy.scoring)
    ) {
      normalized.scoring = {
        ...(policy.scoring as Record<string, unknown>),
        stabilityPercent:
          DEFAULT_CHANNEL_MONITOR_SMART_SCHEDULE_SCORING.stability_percent,
      }
    }
  }

  if (policy.stabilityEnabled !== true || policy.jitterEnabled !== true) {
    normalized.jitterTolerancePercent = defaults.jitterTolerancePercent
    normalized.jitterSlowThresholdSeconds = defaults.jitterSlowThresholdSeconds
  }

  return normalized
}

function validateSmartSchedulePolicy(
  values: {
    fixedOrders?: z.infer<typeof smartScheduleFixedOrdersSchema>
    models: string[]
    stabilityEnabled: boolean
    immediateEjectionEnabled: boolean
    applyMode: ChannelMonitorSmartScheduleApplyMode
    sampleMode: ChannelMonitorSmartScheduleSampleMode
    fastFailureSeconds: number
    slowFailureSameChannelRetryCount: number
    slowFailureSameChannelRetryDelayMs: number
    slowFailureRetryMaxSeconds: number
    slowFailureRetryStatusCodes: string
    slowFailureSeconds: number
    adaptiveSamplingEnabled: boolean
    adaptiveSamplingBasePercent: number
    adaptiveSamplingMaxPercent: number
    adaptiveSamplingErrorWarningPercent: number
    adaptiveSamplingErrorCriticalPercent: number
    adaptiveSamplingFirstTokenWarningSeconds: number
    adaptiveSamplingFirstTokenCriticalSeconds: number
    adaptiveSamplingFirstTokenWarningRequestPercent: number
    adaptiveSamplingRecoverRequestPercent: number
    adaptiveSamplingSwitchConfirmRequestPercent: number
  },
  context: z.RefinementCtx
) {
  const fixedPolicy = {
    models: values.models,
    stabilityEnabled: values.stabilityEnabled,
    immediateEjectionEnabled: values.immediateEjectionEnabled,
    overrideCount:
      values.fixedOrders?.filter((entry) => entry.model).length ?? 0,
  }
  for (const { model, order } of values.fixedOrders ?? []) {
    const scope = model || '分组默认'
    const message = fixedOrderError(order, model, fixedPolicy)
    if (message) {
      context.addIssue({
        code: 'custom',
        path: ['fixedOrders'],
        message: `${scope} · ${message}`,
      })
      break
    }
  }
  if (values.applyMode === 'weight' && values.sampleMode === 'traffic') {
    context.addIssue({
      code: 'custom',
      path: ['sampleMode'],
      message: '探索流量只适用于优先级分层 + 权重',
    })
  }
  if (values.slowFailureSeconds <= values.fastFailureSeconds) {
    context.addIssue({
      code: 'custom',
      path: ['slowFailureSeconds'],
      message: '慢失败界限必须大于快速失败界限',
    })
  }
  if (values.slowFailureSameChannelRetryCount > 0) {
    if (!values.slowFailureRetryStatusCodes) {
      context.addIssue({
        code: 'custom',
        path: ['slowFailureRetryStatusCodes'],
        message: '启用慢失败重试时至少需要一个状态码',
      })
    }
    if (
      values.slowFailureRetryMaxSeconds <=
      values.fastFailureSeconds +
        values.slowFailureSameChannelRetryDelayMs / 1000
    ) {
      context.addIssue({
        code: 'custom',
        path: ['slowFailureRetryMaxSeconds'],
        message: '慢失败重试总时限必须大于快速失败界限与慢重试间隔之和',
      })
    }
  }
  if (values.adaptiveSamplingEnabled === true) {
    if (values.applyMode !== 'priority_weight') {
      context.addIssue({
        code: 'custom',
        path: ['adaptiveSamplingEnabled'],
        message: '自适应采样只适用于优先级分层 + 权重',
      })
    }
    if (
      values.adaptiveSamplingBasePercent > values.adaptiveSamplingMaxPercent
    ) {
      context.addIssue({
        code: 'custom',
        path: ['adaptiveSamplingBasePercent'],
        message: '自适应采样基础预算不能大于最大预算',
      })
    }
    if (
      values.adaptiveSamplingErrorCriticalPercent <=
      values.adaptiveSamplingErrorWarningPercent
    ) {
      context.addIssue({
        code: 'custom',
        path: ['adaptiveSamplingErrorCriticalPercent'],
        message: '错误高风险阈值必须大于告警阈值',
      })
    }
    if (
      values.adaptiveSamplingFirstTokenCriticalSeconds <=
      values.adaptiveSamplingFirstTokenWarningSeconds
    ) {
      context.addIssue({
        code: 'custom',
        path: ['adaptiveSamplingFirstTokenCriticalSeconds'],
        message: '首字高风险阈值必须大于告警阈值',
      })
    }
    if (
      values.adaptiveSamplingFirstTokenWarningRequestPercent +
        values.adaptiveSamplingRecoverRequestPercent <=
      100
    ) {
      context.addIssue({
        code: 'custom',
        path: ['adaptiveSamplingRecoverRequestPercent'],
        message: '首字告警和恢复健康请求占比必须保留滞回区间',
      })
    }
    if (
      values.adaptiveSamplingSwitchConfirmRequestPercent <
      values.adaptiveSamplingRecoverRequestPercent
    ) {
      context.addIssue({
        code: 'custom',
        path: ['adaptiveSamplingSwitchConfirmRequestPercent'],
        message: '切换确认请求占比不能低于恢复健康请求占比',
      })
    }
  }
}

export function createChannelMonitorSmartSchedulePolicySchema() {
  return z.preprocess(
    normalizeInactiveSmartSchedulePolicy,
    z.object(smartSchedulePolicyShape).superRefine(validateSmartSchedulePolicy)
  )
}

const smartScheduleGroupPolicySchema = z.preprocess(
  normalizeInactiveSmartSchedulePolicy,
  z
    .object({
      ...smartSchedulePolicyShape,
      group: z
        .string()
        .trim()
        .min(1, '分组名称不能为空')
        .max(64, '分组名称不能超过 64 个字符'),
    })
    .superRefine(validateSmartSchedulePolicy)
)

export function createChannelRatioSchema() {
  return z.object({
    ratio: z.coerce
      .number()
      .finite('倍率必须是有效数字')
      .min(0, '倍率不能小于 0')
      .max(MAX_MONITOR_RATIO, '倍率不能超过 1000000'),
    remark: z.string().max(255, '备注不能超过 255 个字符'),
  })
}

export function createGroupRatioSchema() {
  return z.object({
    ratio: z.coerce
      .number()
      .finite('倍率必须是有效数字')
      .min(0, '倍率不能小于 0')
      .max(MAX_MONITOR_RATIO, '倍率不能超过 1000000'),
  })
}

export function createChannelConcurrencyLimitSchema() {
  return z.object({
    concurrencyLimit: z.preprocess(
      (value) => (value === '' ? undefined : value),
      z.coerce
        .number({ error: '并发限制必须是有效数字' })
        .finite('并发限制必须是有效数字')
        .int('并发限制必须是整数')
        .min(0, '并发限制不能小于 0')
        .max(MAX_CHANNEL_CONCURRENCY_LIMIT, '并发限制不能超过 100000')
    ),
    rpmLimit: z
      .preprocess(
        (value) => (value === '' ? undefined : value),
        z.coerce
          .number({ error: 'RPM 限制必须是有效数字' })
          .finite('RPM 限制必须是有效数字')
          .int('RPM 限制必须是整数')
          .min(0, 'RPM 限制不能小于 0')
          .max(MAX_CHANNEL_RPM_LIMIT, 'RPM 限制不能超过 100000')
      )
      .optional()
      .default(0),
  })
}

const errorMessageMappingSchema = z
  .string()
  .default('')
  .superRefine((value, context) => {
    const raw = value.trim()
    if (!raw || raw === 'null') return

    let parsed: unknown
    try {
      parsed = JSON.parse(raw)
    } catch {
      context.addIssue({
        code: 'custom',
        message: '错误信息映射必须是有效的 JSON 对象',
      })
      return
    }
    if (
      typeof parsed !== 'object' ||
      parsed === null ||
      Array.isArray(parsed)
    ) {
      context.addIssue({
        code: 'custom',
        message: '错误信息映射必须是 JSON 对象',
      })
      return
    }

    const entries = Object.entries(parsed as Record<string, unknown>)
    if (entries.length > MAX_ERROR_MESSAGE_MAPPING_ENTRIES) {
      context.addIssue({
        code: 'custom',
        message: `错误信息映射最多支持 ${MAX_ERROR_MESSAGE_MAPPING_ENTRIES} 条规则`,
      })
      return
    }
    for (const [code, message] of entries) {
      if (!code.trim() || code.length > MAX_ERROR_MESSAGE_MAPPING_KEY_LENGTH) {
        context.addIssue({
          code: 'custom',
          message: `错误码不能为空且不能超过 ${MAX_ERROR_MESSAGE_MAPPING_KEY_LENGTH} 个字符`,
        })
        return
      }
      if (typeof message !== 'string' || !message.trim()) {
        context.addIssue({
          code: 'custom',
          message: '错误信息必须是非空字符串',
        })
        return
      }
      if (message.length > MAX_ERROR_MESSAGE_MAPPING_MESSAGE_LENGTH) {
        context.addIssue({
          code: 'custom',
          message: `错误信息不能超过 ${MAX_ERROR_MESSAGE_MAPPING_MESSAGE_LENGTH} 个字符`,
        })
        return
      }
    }
  })

const errorMessageKeywordsSchema = z
  .string()
  .default('')
  .superRefine((value, context) => {
    const keywords = value
      .split(/\r?\n/)
      .map((keyword) => keyword.trim())
      .filter(Boolean)
    if (keywords.length > MAX_ERROR_MESSAGE_KEYWORDS) {
      context.addIssue({
        code: 'custom',
        message: `错误屏蔽关键字最多支持 ${MAX_ERROR_MESSAGE_KEYWORDS} 个`,
      })
      return
    }
    const oversized = keywords.find(
      (keyword) => keyword.length > MAX_ERROR_MESSAGE_KEYWORD_LENGTH
    )
    if (oversized) {
      context.addIssue({
        code: 'custom',
        message: `错误屏蔽关键字长度不能超过 ${MAX_ERROR_MESSAGE_KEYWORD_LENGTH} 个字符`,
      })
    }
  })

const errorMessageWhitelistSchema = errorCodeListSchema(
  '错误码白名单',
  MAX_ERROR_MESSAGE_WHITELIST_CODES,
  MAX_ERROR_MESSAGE_WHITELIST_CODE_LENGTH
)

const retryExcludeKeywordsSchema = z
  .string()
  .trim()
  .default('')
  .superRefine((value, context) => {
    const lines = value
      .split('\n')
      .map((line) => line.trim())
      .filter(Boolean)
    if (lines.length > MAX_RETRY_EXCLUDE_KEYWORDS) {
      context.addIssue({
        code: 'custom',
        message: `不重试关键字最多支持 ${MAX_RETRY_EXCLUDE_KEYWORDS} 个`,
      })
      return
    }
    for (const line of lines) {
      const separator = line.indexOf('=>')
      const keyword = (separator < 0 ? line : line.slice(0, separator)).trim()
      if (!keyword) {
        context.addIssue({
          code: 'custom',
          message: '不重试关键字不能为空',
        })
        return
      }
      if ([...keyword].length > MAX_RETRY_EXCLUDE_KEYWORD_LENGTH) {
        context.addIssue({
          code: 'custom',
          message: `不重试关键字长度不能超过 ${MAX_RETRY_EXCLUDE_KEYWORD_LENGTH} 个字符`,
        })
        return
      }
      if (
        separator >= 0 &&
        !/^[45]\d{2}$/.test(line.slice(separator + 2).trim())
      ) {
        context.addIssue({
          code: 'custom',
          message: '不重试关键字的返回状态码必须是 400 到 599',
        })
        return
      }
    }
  })

function errorCodeListSchema(
  label: string,
  maxCount: number,
  maxLength: number
) {
  return z
    .string()
    .default('')
    .superRefine((value, context) => {
      const lines = value
        .split(/\r?\n|,/)
        .map((line) => line.trim())
        .filter(Boolean)
      if (lines.length > maxCount) {
        context.addIssue({
          code: 'custom',
          message: `${label}最多支持 ${maxCount} 个`,
        })
        return
      }
      const oversized = lines.find((line) => line.length > maxLength)
      if (oversized) {
        context.addIssue({
          code: 'custom',
          message: `${label}长度不能超过 ${maxLength} 个字符`,
        })
      }
    })
}

export function createChannelMonitorSettingsSchema() {
  return z
    .object({
      roundTimeoutMinutes: z.coerce
        .number()
        .int('单轮执行超时必须是整数')
        .min(1, '单轮执行超时至少为 1 分钟')
        .max(1440, '单轮执行超时不能超过 1440 分钟')
        .default(DEFAULT_ROUND_TIMEOUT_MINUTES),
      autoUpdateIntervalMinutes: z.coerce
        .number()
        .int('自动更新间隔必须是整数')
        .min(0, '自动更新间隔不能小于 0')
        .max(
          MAX_AUTO_UPDATE_INTERVAL_MINUTES,
          '自动更新间隔不能超过 525600 分钟'
        ),
      autoUpdateRetryCount: z.coerce
        .number()
        .int('失败重试次数必须是整数')
        .min(0, '失败重试次数不能小于 0')
        .max(MAX_AUTO_UPDATE_RETRY_COUNT, '失败重试次数不能超过 10 次'),
      autoUpdateRetryDelaySeconds: z.coerce
        .number()
        .int('失败重试等待时间必须是整数')
        .min(0, '失败重试等待时间不能小于 0 秒')
        .max(
          MAX_AUTO_UPDATE_RETRY_DELAY_SECONDS,
          '失败重试等待时间不能超过 600 秒'
        )
        .default(DEFAULT_AUTO_UPDATE_RETRY_DELAY_SECONDS),
      channelConcurrencyWaitSeconds: z.coerce
        .number()
        .int('渠道满载等待时间必须是整数')
        .min(
          MIN_CHANNEL_CONCURRENCY_WAIT_SECONDS,
          '渠道满载等待时间不能小于 0 秒'
        )
        .max(
          MAX_CHANNEL_CONCURRENCY_WAIT_SECONDS,
          '渠道满载等待时间不能超过 600 秒'
        )
        .default(DEFAULT_CHANNEL_CONCURRENCY_WAIT_SECONDS),
      upstreamRequestTimeoutSeconds: z.coerce
        .number()
        .int('上游请求超时时间必须是整数')
        .min(
          MIN_CHANNEL_MONITOR_UPSTREAM_REQUEST_TIMEOUT_SECONDS,
          '上游请求超时时间不能小于 1 秒'
        )
        .max(
          MAX_CHANNEL_MONITOR_UPSTREAM_REQUEST_TIMEOUT_SECONDS,
          '上游请求超时时间不能超过 600 秒'
        ),
      autoUpdateConsecutiveFailureLimit: z.coerce
        .number()
        .int('连续失败停止次数必须是整数')
        .min(
          MIN_AUTO_UPDATE_CONSECUTIVE_FAILURE_LIMIT,
          '连续失败停止次数不能小于 0 次'
        )
        .max(
          MAX_AUTO_UPDATE_CONSECUTIVE_FAILURE_LIMIT,
          '连续失败停止次数不能超过 100 次'
        ),
      autoDisableOnUpdateFailure: z.boolean(),
      autoDisableFailureRounds: z.coerce
        .number()
        .int('自动禁用轮数必须是整数')
        .min(1, '自动禁用轮数不能小于 1 轮')
        .max(MAX_AUTO_DISABLE_FAILURE_ROUNDS, '自动禁用轮数不能超过 100 轮')
        .default(DEFAULT_AUTO_DISABLE_FAILURE_ROUNDS),
      syncFailureAlertThreshold: z.coerce
        .number()
        .int('同步失败告警次数必须是整数')
        .min(MIN_SYNC_FAILURE_ALERT_THRESHOLD, '同步失败告警次数不能小于 1 次')
        .max(
          MAX_SYNC_FAILURE_ALERT_THRESHOLD,
          '同步失败告警次数不能超过 100 次'
        )
        .default(DEFAULT_SYNC_FAILURE_ALERT_THRESHOLD),
      autoEnableOnCostRatioRecovery: z.boolean(),
      autoEnableOnBalanceRecovery: z.boolean(),
      costRetentionDays: z.coerce
        .number()
        .int('成本数据保留天数必须是整数')
        .min(
          MIN_CHANNEL_MONITOR_COST_RETENTION_DAYS,
          '成本数据保留天数不能小于 1 天'
        )
        .max(
          MAX_CHANNEL_MONITOR_COST_RETENTION_DAYS,
          '成本数据保留天数不能超过 3650 天'
        ),
      routeMetricRetentionDays: z.coerce
        .number()
        .int('路由分钟指标保留天数必须是整数')
        .min(
          MIN_CHANNEL_MONITOR_COST_RETENTION_DAYS,
          '路由分钟指标保留天数不能小于 1 天'
        )
        .max(
          MAX_CHANNEL_MONITOR_COST_RETENTION_DAYS,
          '路由分钟指标保留天数不能超过 3650 天'
        )
        .default(DEFAULT_CHANNEL_MONITOR_ROUTE_METRIC_RETENTION_DAYS),
      durationBucketRetentionDays: z.coerce
        .number()
        .int('延迟分桶保留天数必须是整数')
        .min(1, '延迟分桶保留天数不能小于 1 天')
        .max(3650, '延迟分桶保留天数不能超过 3650 天')
        .default(DEFAULT_CHANNEL_MONITOR_DURATION_BUCKET_RETENTION_DAYS),
      eventOutboxRetentionDays: z.coerce
        .number()
        .int('已投递监控事件保留天数必须是整数')
        .min(3, '已投递监控事件保留天数不能小于 3 天')
        .max(3650, '已投递监控事件保留天数不能超过 3650 天')
        .default(DEFAULT_HISTORY_RETENTION.event_outbox_retention_days),
      costOutboxRetentionDays: z.coerce
        .number()
        .int('已处理成本事件保留天数必须是整数')
        .min(7, '已处理成本事件保留天数不能小于 7 天')
        .max(3650, '已处理成本事件保留天数不能超过 3650 天')
        .default(DEFAULT_HISTORY_RETENTION.cost_outbox_retention_days),
      quotaDataRetentionDays: z.coerce
        .number()
        .int('用量报表保留天数必须是整数')
        .min(0, '用量报表保留天数不能小于 0 天')
        .max(3650, '用量报表保留天数不能超过 3650 天')
        .default(DEFAULT_HISTORY_RETENTION.quota_data_retention_days),
      auditLogRetentionDays: z.coerce
        .number()
        .int('审计日志保留天数必须是整数')
        .min(0, '审计日志保留天数不能小于 0 天')
        .max(3650, '审计日志保留天数不能超过 3650 天')
        .refine(
          (days) => days === 0 || days >= 90,
          '审计日志请填 0 或至少 90 天'
        )
        .default(DEFAULT_HISTORY_RETENTION.audit_log_retention_days),
      subscriptionPreConsumeRetentionDays: z.coerce
        .number()
        .int('订阅预扣记录保留天数必须是整数')
        .min(7, '订阅预扣记录保留天数不能小于 7 天')
        .max(3650, '订阅预扣记录保留天数不能超过 3650 天')
        .default(
          DEFAULT_HISTORY_RETENTION.subscription_pre_consume_retention_days
        ),
      dailyMetricRetentionDays: z.coerce
        .number()
        .int('业务日统计保留天数必须是整数')
        .min(2, '业务日统计保留天数不能小于 2 天')
        .max(3650, '业务日统计保留天数不能超过 3650 天')
        .default(DEFAULT_CHANNEL_MONITOR_DAILY_METRIC_RETENTION_DAYS),
      apiKeyMetricRetentionDays: z.coerce
        .number()
        .int('API Key 分钟指标保留天数必须是整数')
        .min(
          MIN_CHANNEL_MONITOR_COST_RETENTION_DAYS,
          'API Key 分钟指标保留天数不能小于 1 天'
        )
        .max(
          MAX_CHANNEL_MONITOR_COST_RETENTION_DAYS,
          'API Key 分钟指标保留天数不能超过 3650 天'
        )
        .default(DEFAULT_CHANNEL_MONITOR_API_KEY_METRIC_RETENTION_DAYS),
      executionDetailRetentionDays: z.coerce
        .number()
        .int('调度执行明细保留天数必须是整数')
        .min(
          MIN_CHANNEL_MONITOR_COST_RETENTION_DAYS,
          '调度执行明细保留天数不能小于 1 天'
        )
        .max(
          MAX_CHANNEL_MONITOR_COST_RETENTION_DAYS,
          '调度执行明细保留天数不能超过 3650 天'
        ),
      taskRetentionDays: z.coerce
        .number()
        .int('监控任务保留天数必须是整数')
        .min(
          MIN_CHANNEL_MONITOR_COST_RETENTION_DAYS,
          '监控任务保留天数不能小于 1 天'
        )
        .max(
          MAX_CHANNEL_MONITOR_COST_RETENTION_DAYS,
          '监控任务保留天数不能超过 3650 天'
        ),
      ratioMonitorTaskRetentionDays: z.coerce
        .number()
        .int()
        .min(1)
        .max(3650)
        .default(DEFAULT_CHANNEL_MONITOR_RATIO_MONITOR_TASK_RETENTION_DAYS),
      smartScheduleTaskRetentionDays: z.coerce
        .number()
        .int()
        .min(1)
        .max(3650)
        .default(DEFAULT_CHANNEL_MONITOR_SMART_SCHEDULE_TASK_RETENTION_DAYS),
      smartScheduleProbeTaskRetentionDays: z.coerce
        .number()
        .int()
        .min(1)
        .max(3650)
        .default(
          DEFAULT_CHANNEL_MONITOR_SMART_SCHEDULE_PROBE_TASK_RETENTION_DAYS
        ),
      cleanupTaskRetentionDays: z.coerce
        .number()
        .int()
        .min(1)
        .max(3650)
        .default(DEFAULT_CHANNEL_MONITOR_CLEANUP_TASK_RETENTION_DAYS),
      channelTestTaskRetentionDays: z.coerce
        .number()
        .int()
        .min(1)
        .max(3650)
        .default(DEFAULT_CHANNEL_MONITOR_CHANNEL_TEST_TASK_RETENTION_DAYS),
      modelUpdateTaskRetentionDays: z.coerce
        .number()
        .int()
        .min(1)
        .max(3650)
        .default(DEFAULT_CHANNEL_MONITOR_MODEL_UPDATE_TASK_RETENTION_DAYS),
      ratioHistoryRetentionDays: z.coerce
        .number()
        .int('倍率历史保留天数必须是整数')
        .min(
          MIN_CHANNEL_MONITOR_COST_RETENTION_DAYS,
          '倍率历史保留天数不能小于 1 天'
        )
        .max(
          MAX_CHANNEL_MONITOR_COST_RETENTION_DAYS,
          '倍率历史保留天数不能超过 3650 天'
        ),
      statusProbeHistoryRetentionDays: z.coerce
        .number()
        .int('状态探测执行记录保留天数必须是整数')
        .min(
          MIN_CHANNEL_MONITOR_COST_RETENTION_DAYS,
          '状态探测执行记录保留天数不能小于 1 天'
        )
        .max(
          MAX_CHANNEL_MONITOR_STATUS_PROBE_HISTORY_RETENTION_DAYS,
          '状态探测执行记录保留天数不能超过 90 天'
        ),
      groupMonitorRetentionDays: z.coerce
        .number()
        .int('分组监控记录保留天数必须是整数')
        .min(
          MIN_CHANNEL_MONITOR_COST_RETENTION_DAYS,
          '分组监控记录保留天数不能小于 1 天'
        )
        .max(
          MAX_CHANNEL_MONITOR_COST_RETENTION_DAYS,
          '分组监控记录保留天数不能超过 3650 天'
        )
        .default(DEFAULT_CHANNEL_MONITOR_GROUP_MONITOR_RETENTION_DAYS),
      cleanupEnabled: z
        .boolean()
        .default(DEFAULT_CHANNEL_MONITOR_CLEANUP_ENABLED),
      cleanupBatchSize: z.coerce
        .number()
        .int('清理批次大小必须是整数')
        .min(
          MIN_CHANNEL_MONITOR_CLEANUP_BATCH_SIZE,
          '清理批次大小不能小于 1 条'
        )
        .max(
          MAX_CHANNEL_MONITOR_CLEANUP_BATCH_SIZE,
          '清理批次大小不能超过 10000 条'
        )
        .default(DEFAULT_CHANNEL_MONITOR_CLEANUP_BATCH_SIZE),
      cleanupBudgetSeconds: z.coerce
        .number()
        .int('单轮清理预算必须是整数')
        .min(
          MIN_CHANNEL_MONITOR_CLEANUP_BUDGET_SECONDS,
          '单轮清理预算不能小于 1 秒'
        )
        .max(
          MAX_CHANNEL_MONITOR_CLEANUP_BUDGET_SECONDS,
          '单轮清理预算不能超过 300 秒'
        )
        .default(DEFAULT_CHANNEL_MONITOR_CLEANUP_BUDGET_SECONDS),
      cleanupContinuationSeconds: z.coerce
        .number()
        .int('清理续跑间隔必须是整数')
        .min(
          MIN_CHANNEL_MONITOR_CLEANUP_CONTINUATION_SECONDS,
          '清理续跑间隔不能小于 15 秒'
        )
        .max(
          MAX_CHANNEL_MONITOR_CLEANUP_CONTINUATION_SECONDS,
          '清理续跑间隔不能超过 3600 秒'
        )
        .default(DEFAULT_CHANNEL_MONITOR_CLEANUP_CONTINUATION_SECONDS),
      cleanupIntervalMinutes: z.coerce
        .number()
        .int('清理周期必须是整数')
        .min(
          MIN_CHANNEL_MONITOR_CLEANUP_INTERVAL_MINUTES,
          '清理周期不能小于 60 分钟'
        )
        .max(
          MAX_CHANNEL_MONITOR_CLEANUP_INTERVAL_MINUTES,
          '清理周期不能超过 10080 分钟'
        )
        .default(DEFAULT_CHANNEL_MONITOR_CLEANUP_INTERVAL_MINUTES),
      emailNotificationEnabled: z.boolean(),
      emailNotificationTypes: z
        .array(
          z.enum(
            CHANNEL_MONITOR_EMAIL_NOTIFICATION_TYPES
          ) as z.ZodType<ChannelMonitorEmailNotificationType>
        )
        .max(
          CHANNEL_MONITOR_EMAIL_NOTIFICATION_TYPES.length,
          '邮件通知类型选择无效'
        ),
      notificationEmail: z
        .string()
        .trim()
        .max(254, '通知邮箱不能超过 254 个字符')
        .refine(
          (value) =>
            value === '' || z.string().email().safeParse(value).success,
          '请输入有效的通知邮箱'
        ),
      errorMessageMapping: errorMessageMappingSchema,
      errorMessageWhitelist: errorMessageWhitelistSchema,
      errorMessageKeywords: errorMessageKeywordsSchema,
      retryIncludeKeywords: z
        .string()
        .trim()
        .default('')
        .superRefine((value, context) => {
          const keywords = value
            .split('\n')
            .map((line) => line.trim())
            .filter(Boolean)
          if (keywords.length > 32) {
            context.addIssue({
              code: 'custom',
              message: '重试关键字最多支持 32 个',
            })
          }
          if (keywords.some((keyword) => [...keyword].length > 128)) {
            context.addIssue({
              code: 'custom',
              message: '重试关键字长度不能超过 128 个字符',
            })
          }
        }),
      retryExcludeKeywords: retryExcludeKeywordsSchema,
      probeResponseEnabled: z.boolean(),
      probeResponseAllowedIPs: probeResponseAllowedIPsSchema,
      probeResponseRules: probeResponseRulesSchema.default([
        {
          matchInput: DEFAULT_PROBE_RESPONSE_MATCH_INPUT,
          responseText: DEFAULT_PROBE_RESPONSE_TEXT,
        },
      ]),
      probeResponseMinDelayMs: z.coerce
        .number()
        .int('探针最小延迟必须是整数')
        .min(0, '探针最小延迟不能小于 0 毫秒')
        .max(MAX_PROBE_RESPONSE_DELAY_MS, '探针最小延迟不能超过 600000 毫秒'),
      probeResponseMaxDelayMs: z.coerce
        .number()
        .int('探针最大延迟必须是整数')
        .min(0, '探针最大延迟不能小于 0 毫秒')
        .max(MAX_PROBE_RESPONSE_DELAY_MS, '探针最大延迟不能超过 600000 毫秒'),
      probeResponseInputTokens: z.coerce
        .number()
        .int('探针输入 Token 必须是整数')
        .min(0, '探针输入 Token 不能小于 0')
        .max(MAX_PROBE_RESPONSE_TOKEN_COUNT, '探针输入 Token 不能超过 1000000'),
      probeResponseCacheWriteTokens: z.coerce
        .number()
        .int('探针缓存写 Token 必须是整数')
        .min(0, '探针缓存写 Token 不能小于 0')
        .max(
          MAX_PROBE_RESPONSE_TOKEN_COUNT,
          '探针缓存写 Token 不能超过 1000000'
        ),
      probeResponseCachedTokens: z.coerce
        .number()
        .int('探针缓存命中 Token 必须是整数')
        .min(0, '探针缓存命中 Token 不能小于 0')
        .max(
          MAX_PROBE_RESPONSE_TOKEN_COUNT,
          '探针缓存命中 Token 不能超过 1000000'
        ),
      probeResponseOutputTokens: z.coerce
        .number()
        .int('探针输出 Token 必须是整数')
        .min(0, '探针输出 Token 不能小于 0')
        .max(MAX_PROBE_RESPONSE_TOKEN_COUNT, '探针输出 Token 不能超过 1000000'),
      relayResponseHeaderTimeoutSeconds: z.coerce
        .number()
        .int('上游响应等待时间必须是整数')
        .min(0, '上游响应等待时间不能小于 0 秒')
        .max(
          MAX_RELAY_RESPONSE_HEADER_TIMEOUT_SECONDS,
          '上游响应等待时间不能超过 600 秒'
        ),
      smartScheduleEnabled: z.boolean(),
      smartScheduleGroupPolicies: z
        .array(smartScheduleGroupPolicySchema)
        .max(MAX_SMART_SCHEDULE_GROUP_COUNT, '分组调度策略不能超过 100 个')
        .default([]),
      smartSchedulePerformanceWindowMinutes: z.coerce
        .number()
        .int('性能窗口必须是整数')
        .min(MIN_SMART_SCHEDULE_WINDOW_MINUTES, '性能窗口不能小于 1 分钟')
        .max(MAX_SMART_SCHEDULE_WINDOW_MINUTES, '性能窗口不能超过 1440 分钟'),
      smartScheduleRealtimeRetentionMinutes: z.coerce
        .number()
        .int('实时样本保留时间必须是整数')
        .min(
          MIN_SMART_SCHEDULE_REALTIME_RETENTION_MINUTES,
          '实时样本保留时间不能小于 5 分钟'
        )
        .max(
          MAX_SMART_SCHEDULE_REALTIME_RETENTION_MINUTES,
          '实时样本保留时间不能超过 1440 分钟'
        )
        .default(DEFAULT_SMART_SCHEDULE_REALTIME_RETENTION_MINUTES),
      smartScheduleRealtimeSampleLimit: z.coerce
        .number()
        .int('单路由实时样本上限必须是整数')
        .min(
          MIN_SMART_SCHEDULE_REALTIME_SAMPLE_LIMIT,
          '单路由实时样本上限不能小于 1000 条'
        )
        .max(
          MAX_SMART_SCHEDULE_REALTIME_SAMPLE_LIMIT,
          '单路由实时样本上限不能超过 200000 条'
        )
        .default(DEFAULT_SMART_SCHEDULE_REALTIME_SAMPLE_LIMIT),
      smartScheduleRateLimitCooldownSeconds: z.coerce
        .number()
        .int('429 冷却时间必须是整数')
        .min(0, '429 冷却时间不能小于 0 秒')
        .max(
          MAX_SMART_SCHEDULE_RATE_LIMIT_COOLDOWN_SECONDS,
          '429 冷却时间不能超过 300 秒'
        )
        .default(DEFAULT_SMART_SCHEDULE_RATE_LIMIT_COOLDOWN_SECONDS),
      smartScheduleRateLimitSameChannelRetryCount: z
        .preprocess(
          (value) => (value === '' ? Number.NaN : value),
          z.coerce
            .number()
            .int('429 原地重试次数必须是整数')
            .min(0, '429 原地重试次数不能小于 0 次')
            .max(
              MAX_SMART_SCHEDULE_RATE_LIMIT_RETRY_COUNT,
              '429 原地重试次数不能超过 10 次'
            )
        )
        .default(DEFAULT_SMART_SCHEDULE_RATE_LIMIT_RETRY_COUNT),
      smartScheduleRateLimitRetryDelayMs: z
        .preprocess(
          (value) => (value === '' ? Number.NaN : value),
          z.coerce
            .number()
            .int('429 重试间隔必须是整数')
            .min(0, '429 重试间隔不能小于 0 毫秒')
            .max(
              MAX_SMART_SCHEDULE_RATE_LIMIT_RETRY_DELAY_MS,
              '429 重试间隔不能超过 60000 毫秒'
            )
        )
        .default(DEFAULT_SMART_SCHEDULE_RATE_LIMIT_RETRY_DELAY_MS),
      smartScheduleForceReset: z.boolean(),
    })
    .superRefine((values, context) => {
      if (values.taskRetentionDays < values.executionDetailRetentionDays) {
        context.addIssue({
          code: 'custom',
          path: ['taskRetentionDays'],
          message: '监控任务保留天数不能小于调度执行明细保留天数',
        })
      }
      if (values.emailNotificationEnabled && !values.notificationEmail) {
        context.addIssue({
          code: 'custom',
          path: ['notificationEmail'],
          message: '开启邮件通知时请填写通知邮箱',
        })
      }
      if (
        values.emailNotificationEnabled &&
        values.emailNotificationTypes.length === 0
      ) {
        context.addIssue({
          code: 'custom',
          path: ['emailNotificationTypes'],
          message: '开启邮件通知时请至少选择一种通知类型',
        })
      }
      if (
        values.smartScheduleEnabled &&
        values.smartScheduleGroupPolicies.length === 0
      ) {
        context.addIssue({
          code: 'custom',
          path: ['smartScheduleGroupPolicies'],
          message: '启用智能调度前请至少配置一个分组策略',
        })
      }
      if (
        values.smartScheduleRealtimeRetentionMinutes <
        values.smartSchedulePerformanceWindowMinutes
      ) {
        context.addIssue({
          code: 'custom',
          path: ['smartScheduleRealtimeRetentionMinutes'],
          message: '实时样本保留时间不能短于性能窗口',
        })
      }
      const maxStabilityWindowMinutes = Math.max(
        0,
        ...values.smartScheduleGroupPolicies.map(
          (policy) => policy.stabilityWindowMinutes
        )
      )
      if (
        values.smartScheduleRealtimeRetentionMinutes < maxStabilityWindowMinutes
      ) {
        context.addIssue({
          code: 'custom',
          path: ['smartScheduleRealtimeRetentionMinutes'],
          message: '实时样本保留时间不能短于稳定性评分窗口',
        })
      }
      if (values.probeResponseMinDelayMs > values.probeResponseMaxDelayMs) {
        context.addIssue({
          code: 'custom',
          path: ['probeResponseMinDelayMs'],
          message: '探针最小延迟不能大于最大延迟',
        })
      }
      const configuredGroups = new Set<string>()
      for (const [
        index,
        policy,
      ] of values.smartScheduleGroupPolicies.entries()) {
        if (configuredGroups.has(policy.group)) {
          context.addIssue({
            code: 'custom',
            path: ['smartScheduleGroupPolicies', index, 'group'],
            message: '同一分组不能配置多个调度策略',
          })
        } else {
          configuredGroups.add(policy.group)
        }
      }
    })
}

export function createChannelGroupsSchema() {
  return z.object({
    groups: z
      .array(
        z
          .string()
          .trim()
          .min(1, '分组名称不能为空')
          .max(64, '单个分组名称不能超过 64 个字符')
      )
      .min(1, '请至少选择一个关联分组')
      .refine(
        (groups) => groups.join(',').length <= 64,
        '关联分组名称合计不能超过 64 个字符'
      ),
  })
}

export function createGroupRatioSyncSchema(highestCostRatio: number | null) {
  return z
    .object({
      coefficient: z.coerce
        .number()
        .finite('系数必须是有效数字')
        .min(0, '系数不能小于 0')
        .max(MAX_MONITOR_RATIO, '系数不能超过 1000000'),
    })
    .superRefine((values, context) => {
      if (highestCostRatio == null) return
      if (highestCostRatio * values.coefficient > MAX_MONITOR_RATIO) {
        context.addIssue({
          code: 'custom',
          path: ['coefficient'],
          message: '成本倍率乘以系数后的结果不能超过 1000000',
        })
      }
    })
}

type SavedUpstreamCredential = {
  type: ChannelMonitorUpstreamType
  baseUrl: string
  authType: ChannelMonitorUpstreamAuthType
  hasAccessToken: boolean
  hasRefreshToken: boolean
  account: string
  hasPassword: boolean
} | null

const customKeyValueSchema = z.object({
  key: z.string().trim().max(256, '名称不能超过 256 个字符'),
  value: z.string().max(8192, '值不能超过 8192 个字符'),
  valueTemplate: z
    .string()
    .max(8192, '变量模板不能超过 8192 个字符')
    .optional(),
  secret: z.boolean(),
  hasValue: z.boolean(),
})

const customRequestSchema = z.object({
  method: z.enum(['GET', 'POST']),
  path: z.string().trim().max(2048, '接口路径不能超过 2048 个字符'),
  query: z
    .array(customKeyValueSchema)
    .max(MAX_CUSTOM_UPSTREAM_ENTRIES, '查询参数不能超过 32 项'),
  headers: z
    .array(customKeyValueSchema)
    .max(MAX_CUSTOM_UPSTREAM_ENTRIES, '请求头不能超过 32 项'),
  bodyType: z.enum(['none', 'json', 'form']),
  body: z
    .string()
    .max(MAX_CUSTOM_UPSTREAM_BODY_BYTES, 'JSON 请求体不能超过 49152 字节'),
  bodySecret: z.boolean(),
  hasBody: z.boolean(),
  form: z
    .array(customKeyValueSchema)
    .max(MAX_CUSTOM_UPSTREAM_ENTRIES, '表单参数不能超过 32 项'),
})

const customResultSchema = z.object({
  responseType: z.enum(['json', 'text']),
  valuePath: z
    .string()
    .trim()
    .max(512, 'JSON 取值路径或表达式不能超过 512 个字符'),
  multiplier: z.coerce
    .number()
    .finite('结果乘数必须是有效数字')
    .min(0, '结果乘数不能小于 0')
    .max(MAX_MONITOR_RATIO, '结果乘数不能超过 1000000'),
})

const customMetricSchema = z.object({
  source: z.enum(['fixed', 'http', 'account']),
  accountId: z.coerce.number().int().min(0).optional(),
  fixedValue: z.coerce.number().finite('固定值必须是有效数字'),
  request: customRequestSchema,
  result: customResultSchema,
})

const customUpstreamConfigSchema = z.object({
  version: z.literal(1),
  ratio: customMetricSchema,
  balance: customMetricSchema,
  balanceReuseRatioRequest: z.boolean(),
  actions: z
    .array(
      z.object({
        id: z.string().regex(/^[A-Za-z0-9_-]{1,64}$/, '触发规则标识无效'),
        triggerMode: z.enum(['edge', 'repeat']).optional(),
        name: z
          .string()
          .trim()
          .min(1, '请输入规则名称')
          .max(80, '规则名称不能超过 80 个字符'),
        enabled: z.boolean(),
        metric: z.enum(['balance', 'ratio']),
        operator: z.enum(['lt', 'lte', 'gt', 'gte']),
        threshold: z
          .union([z.number(), z.string().trim().min(1, '请输入触发阈值')])
          .pipe(
            z.coerce
              .number<string | number>()
              .finite('请输入有效阈值')
              .min(-MAX_CUSTOM_UPSTREAM_BALANCE, '阈值超出允许范围')
              .max(MAX_CUSTOM_UPSTREAM_BALANCE, '阈值超出允许范围')
          ),
        timezone: z
          .string()
          .trim()
          .min(1, '请输入时区')
          .refine((value) => {
            if (value === 'Local') return false
            try {
              new Intl.DateTimeFormat('en', { timeZone: value })
              return true
            } catch {
              return false
            }
          }, '请输入有效时区，例如 Asia/Shanghai'),
        startTime: z
          .string()
          .regex(/^([01]\d|2[0-3]):[0-5]\d$/, '请输入 HH:mm 格式的时间'),
        endTime: z
          .string()
          .regex(/^([01]\d|2[0-3]):[0-5]\d$/, '请输入 HH:mm 格式的时间'),
        dailyLimit: z.coerce
          .number()
          .int('每日次数必须为整数')
          .min(1, '每日次数至少为 1')
          .max(100, '每日次数不能超过 100'),
        cooldownMinutes: z.coerce
          .number()
          .int('冷却时间必须为整数')
          .min(1, '冷却时间至少为 1 分钟')
          .max(10080, '冷却时间不能超过 10080 分钟'),
        baseUrl: z.string().trim().max(2048, '接口基础地址过长'),
        request: customRequestSchema,
        successPath: z.string().trim().max(512, '成功判定路径过长'),
        successValue: z.string().max(256, '成功判定期望值过长'),
      })
    )
    .max(8, '触发规则不能超过 8 条')
    .default([]),
  variableGroupId: z.number().int().min(0).optional(),
  variableRequests: z
    .array(
      z.object({
        id: z
          .string()
          .trim()
          .regex(/^[A-Za-z0-9_-]{1,64}$/, '独立请求标识无效'),
        name: z
          .string()
          .trim()
          .min(1, '请输入请求名称')
          .max(80, '请求名称不能超过 80 个字符'),
        baseUrl: z
          .string()
          .trim()
          .max(2048, '独立请求基础地址不能超过 2048 个字符'),
        refreshPolicy: z.enum(['always', 'on_failure']),
        request: customRequestSchema,
        responseType: z.enum(['json', 'text']),
        variables: z
          .array(
            z.object({
              name: z
                .string()
                .trim()
                .regex(
                  /^[A-Za-z_][A-Za-z0-9_]{0,63}$/,
                  '变量名须以字母或下划线开头，只能包含字母、数字和下划线，最多 64 个字符'
                ),
              valuePath: z
                .string()
                .trim()
                .max(512, 'JSON 取值路径不能超过 512 个字符'),
              value: z.string().max(8192, '变量值不能超过 8192 个字符'),
              hasValue: z.boolean(),
            })
          )
          .min(1, '至少添加一个变量')
          .max(32, '变量不能超过 32 个'),
      })
    )
    .max(8, '独立请求不能超过 8 个'),
})

type CustomMetricFormValue = z.infer<typeof customMetricSchema>

function validateCustomEntries(
  entries: z.infer<typeof customKeyValueSchema>[],
  path: (string | number)[],
  label: string,
  context: z.RefinementCtx
) {
  const keys = new Set<string>()
  for (const [index, entry] of entries.entries()) {
    const key = entry.key.trim()
    if (!key) {
      context.addIssue({
        code: 'custom',
        path: [...path, index, 'key'],
        message: `${label}名称不能为空`,
      })
      continue
    }
    const normalizedKey = key.toLowerCase()
    if (keys.has(normalizedKey)) {
      context.addIssue({
        code: 'custom',
        path: [...path, index, 'key'],
        message: `${label}名称不能重复`,
      })
    }
    keys.add(normalizedKey)
    if (
      entry.secret &&
      !entry.value &&
      !entry.hasValue &&
      entry.valueTemplate === undefined
    ) {
      context.addIssue({
        code: 'custom',
        path: [...path, index, 'value'],
        message: `敏感${label}的值不能为空`,
      })
    }
  }
}

function validateCustomRequest(
  request: z.infer<typeof customRequestSchema>,
  pathPrefix: (string | number)[],
  context: z.RefinementCtx
) {
  if (!request.path.trim()) {
    context.addIssue({
      code: 'custom',
      path: [...pathPrefix, 'request', 'path'],
      message: '请输入接口路径',
    })
  }
  let decodedPath = request.path
  try {
    decodedPath = decodeURIComponent(request.path)
  } catch {
    context.addIssue({
      code: 'custom',
      path: [...pathPrefix, 'request', 'path'],
      message: '接口路径格式无效',
    })
  }
  if (
    decodedPath.includes('?') ||
    decodedPath.includes('#') ||
    /^https?:\/\//i.test(request.path)
  ) {
    context.addIssue({
      code: 'custom',
      path: [...pathPrefix, 'request', 'path'],
      message: '接口路径请填写不含查询参数的相对路径',
    })
  }
  if (request.method === 'GET' && request.bodyType !== 'none') {
    context.addIssue({
      code: 'custom',
      path: [...pathPrefix, 'request', 'bodyType'],
      message: 'GET 请求不能配置请求体',
    })
  }
  validateCustomEntries(
    request.query,
    [...pathPrefix, 'request', 'query'],
    '查询参数',
    context
  )
  validateCustomEntries(
    request.headers,
    [...pathPrefix, 'request', 'headers'],
    '请求头',
    context
  )
  if (request.bodyType === 'json') {
    const preservesSavedBody = request.bodySecret && request.hasBody
    if (!request.body && !preservesSavedBody) {
      context.addIssue({
        code: 'custom',
        path: [...pathPrefix, 'request', 'body'],
        message: 'JSON 请求体不能为空',
      })
    } else if (request.body) {
      try {
        JSON.parse(request.body)
      } catch {
        context.addIssue({
          code: 'custom',
          path: [...pathPrefix, 'request', 'body'],
          message: 'JSON 请求体格式无效',
        })
      }
    }
  }
  if (request.bodyType === 'form') {
    validateCustomEntries(
      request.form,
      [...pathPrefix, 'request', 'form'],
      '表单参数',
      context
    )
  }
}

function validateCustomMetric(
  metric: CustomMetricFormValue,
  metricName: 'ratio' | 'balance',
  reuseRequest: boolean,
  context: z.RefinementCtx
) {
  const pathPrefix = ['customConfig', metricName]
  if (metric.source === 'account') {
    if (metricName !== 'balance' || !metric.accountId) {
      context.addIssue({
        code: 'custom',
        path: [...pathPrefix, 'accountId'],
        message: '请选择上游余额账户',
      })
    }
    return
  }
  if (metric.source === 'fixed') {
    if (metricName === 'ratio') {
      if (metric.fixedValue < 0 || metric.fixedValue > MAX_MONITOR_RATIO) {
        context.addIssue({
          code: 'custom',
          path: [...pathPrefix, 'fixedValue'],
          message: '固定倍率必须在 0 到 1000000 之间',
        })
      }
    } else if (Math.abs(metric.fixedValue) > MAX_CUSTOM_UPSTREAM_BALANCE) {
      context.addIssue({
        code: 'custom',
        path: [...pathPrefix, 'fixedValue'],
        message: '固定余额绝对值不能超过 1000000000000000',
      })
    }
    return
  }

  if (!reuseRequest) {
    validateCustomRequest(metric.request, pathPrefix, context)
  }

  if (
    metric.result.responseType === 'json' &&
    !metric.result.valuePath.trim()
  ) {
    context.addIssue({
      code: 'custom',
      path: [...pathPrefix, 'result', 'valuePath'],
      message: '请输入 JSON 取值路径或表达式',
    })
  }
  if (metric.result.multiplier <= 0) {
    context.addIssue({
      code: 'custom',
      path: [...pathPrefix, 'result', 'multiplier'],
      message: '结果乘数必须大于 0',
    })
  }
}

export function createUpstreamConfigSchema(
  savedCredential: SavedUpstreamCredential
) {
  return z
    .object({
      upstreamType: z.enum(['new_api', 'sub2api', 'custom']),
      baseUrl: z
        .string()
        .trim()
        .min(1, '请输入上游地址')
        .max(2048, '上游地址过长')
        .url({ error: '请输入有效的上游地址' }),
      group: z.string().trim().max(64, '上游分组不能超过 64 个字符'),
      authType: z.enum([
        'public',
        'user',
        'api_key',
        'account',
        'token',
        'refresh_token',
        'custom',
      ]),
      userId: z.coerce.number().int().min(0, '上游用户 ID 必须大于 0'),
      accessToken: z.string().trim().max(4096, '访问令牌过长'),
      refreshToken: z
        .string()
        .trim()
        .max(4096, 'Refresh Token 过长')
        .default(''),
      account: z
        .string()
        .trim()
        .max(320, 'Sub2API 登录邮箱过长')
        .email('请输入有效的 Sub2API 登录邮箱')
        .or(z.literal('')),
      password: z.string().max(4096, 'Sub2API 登录密码过长'),
      singleChannelAction: z.enum(channelMonitorPolicyActions),
      multipleChannelsAction: z.enum(channelMonitorPolicyActions),
      ratioSyncEnabled: z.boolean(),
      balanceSyncEnabled: z.boolean(),
      balanceWarningThreshold: z
        .number()
        .finite('余额预警值必须是有效数字')
        .min(0, '余额预警值不能小于 0')
        .max(MAX_BALANCE_THRESHOLD, '余额预警值不能超过 1000000000000')
        .nullable(),
      balanceAutoDisableThreshold: z
        .number()
        .finite('余额自动禁用阈值必须是有效数字')
        .min(0, '余额自动禁用阈值不能小于 0')
        .max(MAX_BALANCE_THRESHOLD, '余额自动禁用阈值不能超过 1000000000000')
        .nullable(),
      costConversionMode: z.enum(['none', 'recharge', 'subscription']),
      rechargePaidCny: z.coerce
        .number()
        .finite('实付人民币金额必须是有效数字')
        .min(0, '实付人民币金额不能小于 0')
        .max(
          MAX_COST_CONVERSION_AMOUNT,
          '实付人民币金额不能超过 1000000000000'
        ),
      rechargeCreditedUsd: z.coerce
        .number()
        .finite('到账美元额度必须是有效数字')
        .min(0, '到账美元额度不能小于 0')
        .max(MAX_COST_CONVERSION_AMOUNT, '到账美元额度不能超过 1000000000000'),
      subscriptionPeriod: z.enum(['day', 'week', 'month']),
      subscriptionPriceCny: z.coerce
        .number()
        .finite('订阅价格必须是有效数字')
        .min(0, '订阅价格不能小于 0')
        .max(MAX_COST_CONVERSION_AMOUNT, '订阅价格不能超过 1000000000000'),
      subscriptionDailyUsd: z.coerce
        .number()
        .finite('每日美元额度必须是有效数字')
        .min(0, '每日美元额度不能小于 0')
        .max(MAX_COST_CONVERSION_AMOUNT, '每日美元额度不能超过 1000000000000'),
      customConfig: customUpstreamConfigSchema,
    })
    .superRefine((values, context) => {
      const accountBalance =
        values.upstreamType === 'custom' &&
        values.customConfig.balance.source === 'account'
      if (!accountBalance && values.costConversionMode === 'recharge') {
        if (values.rechargePaidCny <= 0) {
          context.addIssue({
            code: 'custom',
            path: ['rechargePaidCny'],
            message: '实付人民币金额必须大于 0',
          })
        }
        if (values.rechargeCreditedUsd <= 0) {
          context.addIssue({
            code: 'custom',
            path: ['rechargeCreditedUsd'],
            message: '到账美元额度必须大于 0',
          })
        }
        const factor = values.rechargePaidCny / values.rechargeCreditedUsd
        if (Number.isFinite(factor) && factor > MAX_MONITOR_RATIO) {
          context.addIssue({
            code: 'custom',
            path: ['rechargePaidCny'],
            message: '倍率换算系数不能超过 1000000',
          })
        }
      }
      if (!accountBalance && values.costConversionMode === 'subscription') {
        if (values.subscriptionPriceCny <= 0) {
          context.addIssue({
            code: 'custom',
            path: ['subscriptionPriceCny'],
            message: '订阅价格必须大于 0',
          })
        }
        if (values.subscriptionDailyUsd <= 0) {
          context.addIssue({
            code: 'custom',
            path: ['subscriptionDailyUsd'],
            message: '每日美元额度必须大于 0',
          })
        }
        const factor =
          values.subscriptionPriceCny /
          (values.subscriptionDailyUsd *
            CHANNEL_MONITOR_SUBSCRIPTION_DAYS[values.subscriptionPeriod])
        if (Number.isFinite(factor) && factor > MAX_MONITOR_RATIO) {
          context.addIssue({
            code: 'custom',
            path: ['subscriptionPriceCny'],
            message: '倍率换算系数不能超过 1000000',
          })
        }
      }
      if (values.upstreamType === 'custom') {
        const actionIDs = new Set<string>()
        for (const [index, action] of values.customConfig.actions.entries()) {
          const path = ['customConfig', 'actions', index]
          if (actionIDs.has(action.id)) {
            context.addIssue({
              code: 'custom',
              path: [...path, 'name'],
              message: '触发规则标识重复，请重新添加',
            })
          }
          actionIDs.add(action.id)
          if (action.startTime >= action.endTime) {
            context.addIssue({
              code: 'custom',
              path: [...path, 'endTime'],
              message: '截止时间须晚于开始时间，不支持跨日时段',
            })
          }
          if (
            action.metric === 'ratio' &&
            (action.threshold < 0 || action.threshold > MAX_MONITOR_RATIO)
          ) {
            context.addIssue({
              code: 'custom',
              path: [...path, 'threshold'],
              message: '倍率阈值必须在 0 到 1000000 之间',
            })
          }
          if (action.baseUrl) {
            try {
              const url = new URL(action.baseUrl)
              if (
                !['http:', 'https:'].includes(url.protocol) ||
                url.username ||
                url.password ||
                url.search ||
                url.hash
              ) {
                throw new Error('invalid URL')
              }
            } catch {
              context.addIssue({
                code: 'custom',
                path: [...path, 'baseUrl'],
                message:
                  '请输入不含账号密码、查询参数或片段的 HTTP 或 HTTPS 地址',
              })
            }
          }
          validateCustomRequest(action.request, path, context)
        }
        const variableNames = new Set<string>()
        const requestIDs = new Set<string>()
        let variableCount = 0
        for (const [
          requestIndex,
          request,
        ] of values.customConfig.variableRequests.entries()) {
          const pathPrefix = ['customConfig', 'variableRequests', requestIndex]
          if (requestIDs.has(request.id)) {
            context.addIssue({
              code: 'custom',
              path: [...pathPrefix, 'name'],
              message: '独立请求标识重复，请重新添加',
            })
          }
          requestIDs.add(request.id)
          if (request.baseUrl) {
            try {
              const url = new URL(request.baseUrl)
              if (
                !['http:', 'https:'].includes(url.protocol) ||
                url.username ||
                url.password ||
                url.search ||
                url.hash
              ) {
                throw new Error('invalid URL')
              }
            } catch {
              context.addIssue({
                code: 'custom',
                path: [...pathPrefix, 'baseUrl'],
                message:
                  '请输入不含账号密码、查询参数或片段的 HTTP 或 HTTPS 地址',
              })
            }
          }
          validateCustomRequest(request.request, pathPrefix, context)
          for (const [variableIndex, variable] of request.variables.entries()) {
            const variablePath = [...pathPrefix, 'variables', variableIndex]
            if (variableNames.has(variable.name)) {
              context.addIssue({
                code: 'custom',
                path: [...variablePath, 'name'],
                message: '变量名不能重复，不同请求之间也需使用不同名称',
              })
            }
            variableNames.add(variable.name)
            variableCount++
            if (request.responseType === 'json' && !variable.valuePath.trim()) {
              context.addIssue({
                code: 'custom',
                path: [...variablePath, 'valuePath'],
                message: '请输入 JSON 取值路径',
              })
            }
            if (
              [...variable.value].some(
                (character) =>
                  (character.charCodeAt(0) < 32 && character !== '\t') ||
                  character.charCodeAt(0) === 127
              )
            ) {
              context.addIssue({
                code: 'custom',
                path: [...variablePath, 'value'],
                message: '变量值不能包含换行或控制字符',
              })
            }
          }
        }
        if (variableCount > 32) {
          context.addIssue({
            code: 'custom',
            path: ['customConfig', 'variableRequests'],
            message: '所有独立请求的变量合计不能超过 32 个',
          })
        }
        const templateRequests = (['ratio', 'balance'] as const)
          .filter(
            (name) =>
              values.customConfig[name].source === 'http' &&
              !(
                name === 'balance' &&
                values.customConfig.balanceReuseRatioRequest
              )
          )
          .map((name) => ({
            request: values.customConfig[name].request,
            path: ['customConfig', name] as (string | number)[],
          }))
        for (const [index, action] of values.customConfig.actions.entries()) {
          templateRequests.push({
            request: action.request,
            path: ['customConfig', 'actions', index],
          })
        }
        for (const metric of templateRequests) {
          for (const entryType of ['query', 'headers'] as const) {
            metric.request[entryType].forEach((entry, index) => {
              if (entry.valueTemplate === undefined) return
              const placeholder = /\{\{\s*([A-Za-z_][A-Za-z0-9_]*)\s*\}\}/g
              const matches = [...entry.valueTemplate.matchAll(placeholder)]
              if (
                matches.length === 0 ||
                (!values.customConfig.variableGroupId &&
                  matches.some((match) => !variableNames.has(match[1]))) ||
                /[{}]/.test(entry.valueTemplate.replaceAll(placeholder, ''))
              ) {
                context.addIssue({
                  code: 'custom',
                  path: [
                    ...metric.path,
                    'request',
                    entryType,
                    index,
                    'valueTemplate',
                  ],
                  message: '请使用已配置的变量，例如 {{token}}',
                })
              }
            })
          }
        }
        if (values.authType !== 'custom') {
          context.addIssue({
            code: 'custom',
            path: ['authType'],
            message: '自定义上游认证方式无效',
          })
        }
        if (
          values.customConfig.balanceReuseRatioRequest &&
          (values.customConfig.ratio.source !== 'http' ||
            values.customConfig.balance.source !== 'http')
        ) {
          context.addIssue({
            code: 'custom',
            path: ['customConfig', 'balanceReuseRatioRequest'],
            message: '只有倍率和余额都使用接口查询时才能复用倍率接口',
          })
        }
        validateCustomMetric(values.customConfig.ratio, 'ratio', false, context)
        validateCustomMetric(
          values.customConfig.balance,
          'balance',
          values.customConfig.balanceReuseRatioRequest,
          context
        )
        return
      }
      const hasSavedCredential =
        savedCredential?.type === values.upstreamType &&
        savedCredential.authType === values.authType
      const hasSavedAccessToken =
        hasSavedCredential && savedCredential?.hasAccessToken === true
      if (values.upstreamType === 'new_api') {
        if (values.authType !== 'public' && values.authType !== 'user') {
          context.addIssue({
            code: 'custom',
            path: ['authType'],
            message: '请选择 New API 认证方式',
          })
          return
        }
        if (values.authType === 'public') return
        if (values.userId <= 0) {
          context.addIssue({
            code: 'custom',
            path: ['userId'],
            message: '上游用户 ID 必须大于 0',
          })
        }
        if (!values.accessToken && !hasSavedAccessToken) {
          context.addIssue({
            code: 'custom',
            path: ['accessToken'],
            message: '请输入上游访问令牌',
          })
        }
        return
      }

      if (values.authType === 'api_key') return
      if (values.authType === 'account') {
        if (!values.account) {
          context.addIssue({
            code: 'custom',
            path: ['account'],
            message: '请输入 Sub2API 登录邮箱',
          })
        }
        const hasSavedPassword =
          hasSavedCredential &&
          savedCredential?.hasPassword === true &&
          savedCredential.baseUrl === values.baseUrl &&
          savedCredential.account === values.account
        if (!values.password && !hasSavedPassword) {
          context.addIssue({
            code: 'custom',
            path: ['password'],
            message: '请输入 Sub2API 登录密码',
          })
        }
        return
      }
      if (values.authType !== 'token' && values.authType !== 'refresh_token') {
        context.addIssue({
          code: 'custom',
          path: ['authType'],
          message: '请选择 Sub2API 认证方式',
        })
        return
      }
      if (values.authType === 'token') {
        if (!values.accessToken && !hasSavedAccessToken) {
          context.addIssue({
            code: 'custom',
            path: ['accessToken'],
            message: '请输入 Sub2API Token（旧版访问令牌）',
          })
        }
        return
      }
      const credential = values.refreshToken
      if (!credential && !hasSavedAccessToken) {
        context.addIssue({
          code: 'custom',
          path:
            values.authType === 'refresh_token'
              ? ['refreshToken']
              : ['accessToken'],
          message:
            values.authType === 'refresh_token'
              ? '请输入 Sub2API Refresh Token'
              : '请输入 Sub2API Token（旧版访问令牌）',
        })
      }
    })
}

export type ChannelRatioFormValues = z.infer<
  ReturnType<typeof createChannelRatioSchema>
>

export type GroupRatioFormValues = z.infer<
  ReturnType<typeof createGroupRatioSchema>
>

export type ChannelConcurrencyLimitFormValues = z.infer<
  ReturnType<typeof createChannelConcurrencyLimitSchema>
>

export type ChannelMonitorSettingsFormValues = z.infer<
  ReturnType<typeof createChannelMonitorSettingsSchema>
>

export type ChannelMonitorSmartSchedulePolicyFormValues = z.infer<
  ReturnType<typeof createChannelMonitorSmartSchedulePolicySchema>
>

export type ChannelMonitorSmartScheduleGroupPolicyFormValues =
  ChannelMonitorSettingsFormValues['smartScheduleGroupPolicies'][number]

export type ChannelGroupsFormValues = z.infer<
  ReturnType<typeof createChannelGroupsSchema>
>

export type GroupRatioSyncFormValues = z.infer<
  ReturnType<typeof createGroupRatioSyncSchema>
>

export type UpstreamConfigFormValues = z.infer<
  ReturnType<typeof createUpstreamConfigSchema>
>
