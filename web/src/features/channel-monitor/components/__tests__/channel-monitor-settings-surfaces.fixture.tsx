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
import assert from 'node:assert/strict'

import type { AxiosAdapter } from 'axios'
import { Window } from 'happy-dom'

import { DEFAULT_CHANNEL_MONITOR_EMAIL_NOTIFICATION_TYPES } from '../../lib/email-notification'
import {
  CHANNEL_MONITOR_SMART_SCHEDULE_EXECUTIONS_QUERY_KEY,
  CHANNEL_MONITOR_TASK_HISTORY_QUERY_KEY,
} from '../../lib/query-options'
import type { ChannelMonitorSettings } from '../../types'

const domWindow = new Window()
const domGlobals = [
  'window',
  'document',
  'navigator',
  'Document',
  'DocumentFragment',
  'HTMLElement',
  'HTMLButtonElement',
  'HTMLInputElement',
  'SVGElement',
  'Node',
  'NodeFilter',
  'Element',
  'ShadowRoot',
  'Event',
  'CustomEvent',
  'FocusEvent',
  'KeyboardEvent',
  'MouseEvent',
  'MutationObserver',
  'ResizeObserver',
  'requestAnimationFrame',
  'cancelAnimationFrame',
  'getComputedStyle',
] as const

for (const key of domGlobals) {
  Object.defineProperty(globalThis, key, {
    configurable: true,
    value: domWindow[key],
  })
}

const { act } = await import('react')
const { fireEvent, within } = await import('@testing-library/react')
const { createRoot } = await import('react-dom/client')
const { QueryClient, QueryClientProvider } =
  await import('@tanstack/react-query')
const { api } = await import('@/lib/api')
const {
  ChannelMonitorSettingsDialog,
  ChannelMonitorSmartScheduleSettingsSheet,
} = await import('../channel-monitor-settings-dialog')

const reactTestGlobals = globalThis as typeof globalThis & {
  IS_REACT_ACT_ENVIRONMENT?: boolean
}
reactTestGlobals.IS_REACT_ACT_ENVIRONMENT = true

const settings = {
  auto_update_interval_minutes: 10,
  auto_update_retry_count: 2,
  auto_update_retry_delay_seconds: 0,
  upstream_request_timeout_seconds: 45,
  auto_update_consecutive_failure_limit: 3,
  sync_failure_alert_threshold: 7,
  auto_disable_on_update_failure: false,
  auto_enable_on_cost_ratio_recovery: false,
  auto_enable_on_balance_recovery: false,
  cost_retention_days: 30,
  route_metric_retention_days: 30,
  duration_bucket_retention_days: 30,
  event_outbox_retention_days: 7,
  cost_outbox_retention_days: 30,
  quota_data_retention_days: 180,
  audit_log_retention_days: 0,
  subscription_pre_consume_retention_days: 7,
  daily_metric_retention_days: 30,
  api_key_metric_retention_days: 7,
  execution_detail_retention_days: 3,
  task_retention_days: 7,
  ratio_monitor_task_retention_days: 7,
  smart_schedule_task_retention_days: 7,
  smart_schedule_probe_task_retention_days: 3,
  cleanup_task_retention_days: 7,
  channel_test_task_retention_days: 7,
  model_update_task_retention_days: 7,
  ratio_history_retention_days: 365,
  status_probe_history_retention_days: 7,
  group_monitor_retention_days: 7,
  cleanup_enabled: true,
  cleanup_batch_size: 1000,
  cleanup_budget_seconds: 10,
  cleanup_continuation_seconds: 60,
  cleanup_interval_minutes: 1440,
  email_notification_enabled: true,
  notification_email: 'alerts@example.com',
  email_notification_types: DEFAULT_CHANNEL_MONITOR_EMAIL_NOTIFICATION_TYPES,
  error_message_keywords: '',
  retry_exclude_keywords: '/v1/alpha/search => 400',
  retry_include_keywords: 'unsupported request',
  error_message_mapping: '',
  error_message_whitelist: '',
  probe_response_enabled: false,
  probe_response_match_input: 'hi',
  probe_response_text: 'Hi. What are you working on?',
  probe_response_min_delay_ms: 500,
  probe_response_max_delay_ms: 2000,
  probe_response_input_tokens: 4387,
  probe_response_cache_write_tokens: 172,
  probe_response_cached_tokens: 4001,
  probe_response_output_tokens: 12,
  relay_response_header_timeout_seconds: 60,
  smart_schedule_enabled: true,
  smart_schedule_group_policies: [
    {
      group: 'vip',
      strategy: 'ratio',
      stability_enabled: true,
      stability_window_minutes: 15,
      jitter_enabled: true,
      jitter_tolerance_percent: 5,
      jitter_slow_threshold_seconds: 10,
      scoring: {
        stability_percent: 50,
        primary_traffic_percent: 90,
        primary_switch_threshold_percent: 3,
        smart: {
          cost_ratio_percent: 40,
          first_token_percent: 40,
          tps_percent: 20,
        },
        ratio: {
          cost_ratio_percent: 70,
          first_token_percent: 20,
          tps_percent: 10,
        },
      },
      apply_mode: 'priority_weight',
      models: [],
      min_samples: 5,
      recovery_stability_score: 95,
      fast_failure_penalty_percent: 40,
      fast_failure_seconds: 1,
      fast_failure_same_channel_retry_count: 2,
      fast_failure_same_channel_retry_delay_ms: 750,
      slow_failure_seconds: 10,
      cooldown_minutes: 30,
      sample_mode: 'traffic',
      sampling_order: 'priority_weight',
      exploration_traffic_percent: 3,
      exploration_max_prompt_tokens: 50_000,
      probe_interval_minutes: 10,
      adaptive_sampling_enabled: true,
      adaptive_sampling_base_percent: 3,
      adaptive_sampling_max_percent: 30,
      adaptive_sampling_error_warning_percent: 5,
      adaptive_sampling_error_critical_percent: 15,
      adaptive_sampling_first_token_warning_seconds: 5,
      adaptive_sampling_first_token_critical_seconds: 10,
      adaptive_sampling_window_minutes: 10,
      adaptive_sampling_window_requests: 100,
      adaptive_sampling_first_token_warning_request_percent: 10,
      adaptive_sampling_recover_request_percent: 95,
      adaptive_sampling_switch_confirm_request_percent: 95,
      adaptive_sampling_min_comparable_channels: 2,
    },
  ],
  smart_schedule_performance_window_minutes: 60,
  smart_schedule_realtime_retention_minutes: 120,
  smart_schedule_realtime_sample_limit: 20_000,
  smart_schedule_rate_limit_cooldown_seconds: 30,
  smart_schedule_control_revision: 'revision-a',
} satisfies ChannelMonitorSettings

async function renderSettingsSurface(
  surface: 'general' | 'schedule',
  onOpenChange: (open: boolean) => void = () => {}
) {
  const container = document.createElement('div')
  document.body.append(container)
  const root = createRoot(container)
  const queryClient = new QueryClient()

  await act(async () => {
    root.render(
      <QueryClientProvider client={queryClient}>
        {surface === 'general' ? (
          <ChannelMonitorSettingsDialog
            settings={settings}
            open
            onOpenChange={onOpenChange}
          />
        ) : (
          <ChannelMonitorSmartScheduleSettingsSheet
            settings={settings}
            modelOptionsByGroup={new Map([['default', ['model-a']]])}
            groupOptions={['default', 'vip']}
            open
            onOpenChange={onOpenChange}
          />
        )}
      </QueryClientProvider>
    )
  })

  return { container, queryClient, root }
}

async function unmountSettingsSurface(
  rendered: Awaited<ReturnType<typeof renderSettingsSurface>>
) {
  await act(async () => rendered.root.unmount())
  rendered.container.remove()
}

const generalSurface = await renderSettingsSurface('general')
const generalDialog = document.body.querySelector(
  '[data-slot="dialog-content"]'
)
assert.ok(generalDialog)
const generalTitle = generalDialog.textContent ?? ''
const generalHasSchedule = generalTitle.includes('智能调度设置')
const generalUsesContentSizedViewport =
  generalDialog.classList.contains(
    'max-h-[var(--dialog-available-height,calc(100dvh-2rem))]'
  ) &&
  generalDialog.classList.contains('sm:max-w-4xl') &&
  ![...generalDialog.classList].some((className) => className.startsWith('h-['))
const generalUsesInsetRing = generalDialog.classList.contains('ring-inset')
const generalInputGroups = [
  ...generalDialog.querySelectorAll<HTMLElement>('.group\\/input-group'),
]
const generalInputGroupsUseInsetRing =
  generalInputGroups.length > 0 &&
  generalInputGroups.every((inputGroup) =>
    inputGroup.classList.contains('ring-inset')
  )
const notificationTypeFields = [
  ...generalDialog.querySelectorAll<HTMLElement>('[data-notification-type]'),
]
const notificationTypeCheckboxes = notificationTypeFields.map((field) =>
  field.querySelector<HTMLButtonElement>('[role="checkbox"]')
)
assert.equal(
  notificationTypeCheckboxes.length,
  DEFAULT_CHANNEL_MONITOR_EMAIL_NOTIFICATION_TYPES.length
)
assert.ok(notificationTypeCheckboxes.every(Boolean))
const allNotificationTypesSelected = notificationTypeCheckboxes.every(
  (checkbox) => checkbox?.getAttribute('aria-checked') === 'true'
)
const previewEmailButton = [...generalDialog.querySelectorAll('button')].find(
  (button) => button.textContent?.includes('预览邮件')
)
assert.ok(previewEmailButton)
const previewEmailButtonEnabled = !previewEmailButton.disabled
const firstNotificationCheckbox = notificationTypeCheckboxes[0]
assert.ok(firstNotificationCheckbox)
await act(async () => firstNotificationCheckbox.click())
const notificationTypeCanBeUnchecked =
  firstNotificationCheckbox.getAttribute('aria-checked') === 'false'

const settingsTabs = [
  ...generalDialog.querySelectorAll<HTMLButtonElement>('[role="tab"]'),
]
const monitorTab = settingsTabs.find(
  (tab) => tab.textContent?.trim() === '倍率与通知'
)
const errorHandlingTab = settingsTabs.find(
  (tab) => tab.textContent?.trim() === '错误处理'
)
const retentionTab = settingsTabs.find(
  (tab) => tab.textContent?.trim() === '数据保留'
)
const probeTab = settingsTabs.find(
  (tab) => tab.textContent?.trim() === '探针响应'
)
const logicalGroupsTab = settingsTabs.find(
  (tab) => tab.textContent?.trim() === '同渠道配置'
)
assert.ok(monitorTab)
assert.ok(errorHandlingTab)
assert.ok(retentionTab)
assert.ok(probeTab)
assert.ok(logicalGroupsTab)
const tabPanelFor = (tab: HTMLButtonElement) => {
  const panelId = tab.getAttribute('aria-controls')
  return panelId
    ? document.querySelector<HTMLElement>(`[id="${panelId}"]`)
    : null
}
const monitorRetentionFieldCount =
  tabPanelFor(monitorTab)?.querySelectorAll('input[name$="RetentionDays"]')
    .length ?? 0
const monitorPanel = tabPanelFor(monitorTab)
const monitorExcludesErrorSettings =
  !monitorPanel?.textContent?.includes('错误信息映射') &&
  !monitorPanel?.textContent?.includes('错误码白名单') &&
  !monitorPanel?.textContent?.includes('错误屏蔽关键字')
await act(async () => errorHandlingTab.click())
const errorHandlingPanelText = tabPanelFor(errorHandlingTab)?.textContent ?? ''
const errorSettingsUseDedicatedTab =
  monitorExcludesErrorSettings &&
  errorHandlingPanelText.includes('错误信息映射') &&
  errorHandlingPanelText.includes('错误码白名单') &&
  errorHandlingPanelText.includes('错误屏蔽关键字') &&
  errorHandlingPanelText.includes('不重试关键字')
const retryExcludeKeywordsInput = tabPanelFor(
  errorHandlingTab
)?.querySelector<HTMLTextAreaElement>('textarea[name="retryExcludeKeywords"]')
assert.ok(retryExcludeKeywordsInput)
const retryIncludeKeywordsInput = tabPanelFor(
  errorHandlingTab
)?.querySelector<HTMLTextAreaElement>('textarea[name="retryIncludeKeywords"]')
assert.ok(retryIncludeKeywordsInput)
assert.equal(retryIncludeKeywordsInput.value, 'unsupported request')
assert.equal(
  generalDialog.querySelector(`label[for="${retryIncludeKeywordsInput.id}"]`)
    ?.textContent,
  '重试关键字'
)
await act(async () => {
  fireEvent.change(retryIncludeKeywordsInput, {
    target: { value: 'unsupported request\n不支持此参数' },
  })
})
assert.equal(retryExcludeKeywordsInput.value, '/v1/alpha/search => 400')
assert.ok(retryExcludeKeywordsInput.id)
assert.equal(
  generalDialog.querySelector(`label[for="${retryExcludeKeywordsInput.id}"]`)
    ?.textContent,
  '不重试关键字'
)
await act(async () => {
  fireEvent.change(retryExcludeKeywordsInput, {
    target: { value: '/v1/alpha/search => 400\nunsupported endpoint' },
  })
})
const generalAdapterBefore = api.defaults.adapter
let savedNotificationTypes: string[] = []
let savedRetryExcludeKeywords: string | undefined
let savedRetryIncludeKeywords: string | undefined
let finishGeneralSave: (() => void) | undefined
let generalSaveStarted: (() => void) | undefined
const generalSaveReady = new Promise<void>((resolve) => {
  generalSaveStarted = resolve
})
const generalSaveFinished = new Promise<void>((resolve) => {
  finishGeneralSave = resolve
})
api.defaults.adapter = async (config) => {
  const payload = JSON.parse(config.data as string)
  savedNotificationTypes = payload.email_notification_types
  savedRetryExcludeKeywords = payload.retry_exclude_keywords
  savedRetryIncludeKeywords = payload.retry_include_keywords
  generalSaveStarted?.()
  await generalSaveFinished
  return {
    config,
    data: {
      success: true,
      data: {
        ...settings,
        retry_exclude_keywords: savedRetryExcludeKeywords,
        retry_include_keywords: savedRetryIncludeKeywords,
      },
    },
    headers: {},
    status: 200,
    statusText: 'OK',
  }
}
let retryExcludeKeywordsDisabledWhileSaving = false
try {
  const saveButton = [...generalDialog.querySelectorAll('button')].find(
    (button) => button.textContent?.trim() === '保存'
  )
  assert.ok(saveButton)
  await act(async () => {
    saveButton.click()
    await generalSaveReady
  })
  retryExcludeKeywordsDisabledWhileSaving = retryExcludeKeywordsInput.disabled
  assert.equal(retryIncludeKeywordsInput.disabled, true)
  await act(async () => {
    finishGeneralSave?.()
  })
} finally {
  finishGeneralSave?.()
  api.defaults.adapter = generalAdapterBefore
}
assert.ok(savedNotificationTypes.includes('api_key_auto_disabled'))
assert.equal(savedRetryIncludeKeywords, 'unsupported request\n不支持此参数')
const retryExcludeKeywordsLoadedAndSaved =
  savedRetryExcludeKeywords === '/v1/alpha/search => 400\nunsupported endpoint'
const retentionTabWrapsText = retentionTab.classList.contains('text-wrap')
const retentionTabIsLast = settingsTabs.at(-1) === retentionTab
await act(async () => {
  monitorTab.focus()
  for (const tab of settingsTabs.slice(0, -1)) {
    tab.dispatchEvent(
      new domWindow.KeyboardEvent('keydown', {
        key: 'ArrowRight',
        bubbles: true,
      }) as unknown as KeyboardEvent
    )
  }
  retentionTab.dispatchEvent(
    new domWindow.KeyboardEvent('keydown', {
      key: ' ',
      bubbles: true,
    }) as unknown as KeyboardEvent
  )
})
const retentionTabKeyboardActivated =
  retentionTab.getAttribute('aria-selected') === 'true'
const retentionRetentionFieldCount =
  tabPanelFor(retentionTab)?.querySelectorAll('input[name$="RetentionDays"]')
    .length ?? 0
const expectedRetentionSettings = [
  ['costRetentionDays', '30'],
  ['routeMetricRetentionDays', '30'],
  ['durationBucketRetentionDays', '30'],
  ['eventOutboxRetentionDays', '7'],
  ['costOutboxRetentionDays', '30'],
  ['quotaDataRetentionDays', '180'],
  ['auditLogRetentionDays', '0'],
  ['subscriptionPreConsumeRetentionDays', '7'],
  ['dailyMetricRetentionDays', '30'],
  ['apiKeyMetricRetentionDays', '7'],
  ['executionDetailRetentionDays', '3'],
  ['taskRetentionDays', '7'],
  ['ratioMonitorTaskRetentionDays', '7'],
  ['smartScheduleTaskRetentionDays', '7'],
  ['smartScheduleProbeTaskRetentionDays', '3'],
  ['cleanupTaskRetentionDays', '7'],
  ['channelTestTaskRetentionDays', '7'],
  ['modelUpdateTaskRetentionDays', '7'],
  ['ratioHistoryRetentionDays', '365'],
  ['statusProbeHistoryRetentionDays', '7'],
  ['groupMonitorRetentionDays', '7'],
  ['cleanupBatchSize', '1000'],
  ['cleanupBudgetSeconds', '10'],
  ['cleanupContinuationSeconds', '60'],
  ['cleanupIntervalMinutes', '1440'],
] as const
const retentionSettingsLoaded =
  expectedRetentionSettings.every(
    ([name, value]) =>
      tabPanelFor(retentionTab)?.querySelector<HTMLInputElement>(
        `input[name="${name}"]`
      )?.value === value
  ) &&
  tabPanelFor(retentionTab)
    ?.querySelector('[aria-label="启用自动清理"]')
    ?.getAttribute('aria-checked') === 'true'
const retentionFieldsOnlyInRetentionTab =
  monitorRetentionFieldCount === 0 &&
  retentionRetentionFieldCount ===
    expectedRetentionSettings.filter(([name]) => name.endsWith('RetentionDays'))
      .length
let savedEventDays: number | undefined
api.defaults.adapter = async (config) => {
  savedEventDays = JSON.parse(config.data as string).event_outbox_retention_days
  return {
    config,
    data: { success: true, data: settings },
    headers: {},
    status: 200,
    statusText: 'OK',
  }
}
try {
  const days = within(document.body).getByRole('spinbutton', {
    name: '已投递监控事件',
  })
  const save = within(document.body).getByRole('button', { name: '保存' })
  await act(async () => {
    fireEvent.change(days, { target: { value: '5' } })
  })
  await act(async () => save.click())
  const dialog = within(document.body).getByRole('alertdialog')
  assert.equal(savedEventDays, undefined)
  await act(async () =>
    within(dialog).getByRole('button', { name: '取消' }).click()
  )
  assert.equal(savedEventDays, undefined)
  await act(async () => save.click())
  await act(async () =>
    within(document.body).getByRole('button', { name: '确认保存' }).click()
  )
  assert.equal(savedEventDays, 5)
} finally {
  api.defaults.adapter = generalAdapterBefore
}
await unmountSettingsSurface(generalSurface)

const scheduleSurface = await renderSettingsSurface('schedule')
const sheet = document.body.querySelector('[data-slot="sheet-content"]')
assert.ok(sheet)
const scheduleSide = sheet.getAttribute('data-side')
const scheduleTitle = sheet.textContent ?? ''
const scheduleHeader = sheet.querySelector('[data-slot="sheet-header"]')
const scheduleForm = sheet.querySelector(
  '#channel-monitor-smart-schedule-settings-form'
)
const scheduleFooter = sheet.querySelector('[data-slot="sheet-footer"]')
const scheduleInputGroups = [
  ...sheet.querySelectorAll<HTMLElement>('.group\\/input-group'),
]
const scheduleInputGroupsUseInsetRing =
  scheduleInputGroups.length > 0 &&
  scheduleInputGroups.every((inputGroup) =>
    inputGroup.classList.contains('ring-inset')
  )
const scheduleUsesChannelDrawerLayout =
  sheet.classList.contains('h-dvh') &&
  sheet.classList.contains('w-full') &&
  sheet.classList.contains('overflow-hidden') &&
  sheet.classList.contains('p-0') &&
  sheet.classList.contains('sm:max-w-[72em]') &&
  scheduleHeader?.classList.contains('border-b') === true &&
  scheduleHeader.classList.contains('sm:px-6') &&
  scheduleForm?.classList.contains('overflow-y-auto') === true &&
  scheduleForm.classList.contains('overflow-x-hidden') &&
  scheduleForm.classList.contains('min-w-0') &&
  scheduleForm.classList.contains('sm:px-6') &&
  scheduleFooter?.classList.contains('border-t') === true &&
  scheduleFooter.classList.contains('sm:px-6')
const scheduleUsesUnifiedTransition =
  sheet.classList.contains('transition-[opacity,translate]') &&
  sheet.classList.contains('duration-300') &&
  sheet.classList.contains('data-starting-style:translate-x-full') &&
  sheet.classList.contains('data-ending-style:translate-x-full') &&
  sheet.classList.contains('motion-reduce:transition-none')
const scheduleHasExplicitPolicyScope =
  scheduleTitle.includes('只有已配置策略的分组参与智能调度') &&
  scheduleTitle.includes('未配置分组不会参与智能调度')
const scheduleHasNoImplicitPolicyControls =
  !scheduleTitle.includes('参与分组') && !scheduleTitle.includes('默认策略')

const policyList = sheet.querySelector('[data-slot="group-policy-list"]')
assert.ok(policyList)
const policyListAvoidsHorizontalOverflow =
  policyList.classList.contains('min-w-0') &&
  policyList.classList.contains('overflow-hidden') &&
  !policyList.classList.contains('overflow-x-auto') &&
  policyList.querySelector('table') === null
const addPolicyButton = [...sheet.querySelectorAll('button')].find((button) =>
  button.textContent?.includes('新增分组策略')
)
assert.ok(addPolicyButton)
await act(async () => addPolicyButton.click())

const policyDialog = document.body.querySelector('[data-slot="dialog-content"]')
assert.ok(policyDialog)
const policyInputGroups = [
  ...policyDialog.querySelectorAll<HTMLElement>('.group\\/input-group'),
]
const policyInputGroupsUseInsetRing =
  policyInputGroups.length > 0 &&
  policyInputGroups.every((inputGroup) =>
    inputGroup.classList.contains('ring-inset')
  )
const policyDialogCentered =
  policyDialog.className.includes(
    'top-[var(--dialog-viewport-center,50dvh)]'
  ) && policyDialog.className.includes('left-1/2')
const policyDialogUsesInsetRing = policyDialog.classList.contains('ring-inset')
const policyDialogUsesContentSizedViewport =
  policyDialog.classList.contains(
    'max-h-[var(--dialog-available-height,calc(100dvh-2rem))]'
  ) &&
  policyDialog.classList.contains('sm:max-w-5xl') &&
  ![...policyDialog.classList].some((className) => className.startsWith('h-['))
const policyDialogScrollArea = policyDialog.querySelector(
  '[data-slot="group-policy-dialog-scroll-area"]'
)
const policyDialogBlocksHorizontalOverflow =
  policyDialogScrollArea?.classList.contains('overflow-x-hidden') === true
const policyDialogText = policyDialog.textContent ?? ''
const policyDialogHasGroupSettingHelp =
  policyDialog.querySelector('button[aria-label="查看“分组”说明"]') !== null
const policyDialogHasCompletePolicyControls = [
  '调度方式',
  '调整方式',
  '参与模型',
  '样本补充方式',
  '探索流量',
  '定时探测',
  '稳定性保护',
  '稳定性占比',
  '恢复稳定性得分',
  '最少样本',
  '快速失败惩罚',
  '快速失败界限',
  '同渠道快速重试',
  '快速重试间隔',
  '原渠道重试',
  '慢失败重试',
  '同渠道慢重试',
  '慢重试间隔',
  '慢失败重试状态码',
  '慢失败重试总时限',
  '慢失败界限',
  '降级时长',
  '保护失败窗口分钟数',
  '保护失败窗口请求数',
  '连续失败阈值',
  '窗口失败阈值',
  '恢复探测成功次数',
  '成功延迟抖动',
  '允许抖动',
  '慢成功阈值',
  '智能调度指标占比',
  '主渠道切换分差',
].every((label) => policyDialogText.includes(label))
const policyDialogHidesLegacyDegradeScore =
  !policyDialogText.includes('降级稳定性得分')
const policyDialogHasNoLegacyWeightControls =
  !policyDialogText.includes('得分曲线指数') &&
  !policyDialogText.includes('相对权重拉伸')
const policyDialogStabilityInputsAligned = [
  [
    'fastFailureSeconds',
    'fastFailureSameChannelRetryCount',
    'fastFailureSameChannelRetryDelayMs',
  ],
  [
    'slowFailureSameChannelRetryCount',
    'slowFailureSameChannelRetryDelayMs',
    'slowFailureRetryStatusCodes',
    'slowFailureRetryMaxSeconds',
  ],
  ['fastFailurePenaltyPercent', 'slowFailureSeconds', 'cooldownMinutes'],
].every((names) => {
  const grid = policyDialog
    .querySelector(`input[name="${names[0]}"]`)
    ?.closest('.grid.items-start')
  return (
    grid?.classList.contains('items-start') === true &&
    names.every((name) => grid.querySelector(`input[name="${name}"]`))
  )
})
const policyDialogExplainsExplicitScope = policyDialogText.includes(
  '应用到当前设置并保存智能调度设置后，该分组才会进入调度范围'
)
const savePolicyButton = [...policyDialog.querySelectorAll('button')].find(
  (button) => button.textContent?.includes('应用到当前设置')
)
assert.ok(savePolicyButton)
await act(async () => savePolicyButton.click())
const policyRows = [
  ...sheet.querySelectorAll('[data-slot="group-policy-summary"]'),
]
const newPolicyVisible =
  policyRows.length === 2 &&
  policyRows.some((row) => row.textContent?.includes('default'))
// The board's successful save can finish refreshing after this sheet opens.
await act(async () => {
  scheduleSurface.root.render(
    <QueryClientProvider client={scheduleSurface.queryClient}>
      <ChannelMonitorSmartScheduleSettingsSheet
        settings={{
          ...settings,
          smart_schedule_control_revision: 'revision-b',
          smart_schedule_group_policies: [
            {
              ...settings.smart_schedule_group_policies[0],
              fixed_order: { mode: 'manual', channel_ids: [2, 1] },
            },
          ],
        }}
        modelOptionsByGroup={new Map([['default', ['model-a']]])}
        groupOptions={['default', 'vip']}
        open
        onOpenChange={() => {}}
      />
    </QueryClientProvider>
  )
})
const staleSheet = within(document.body)
const staleDraftBlocked =
  staleSheet.getByRole('button', { name: '保存' }).hasAttribute('disabled') &&
  staleSheet.queryByText(/调度设置已变更/) !== null
await unmountSettingsSurface(scheduleSurface)

let conflictFormClosed = false
let resolveConflictClose: (() => void) | undefined
const conflictClose = new Promise<void>((resolve) => {
  resolveConflictClose = resolve
})
const conflictSurface = await renderSettingsSurface('schedule', (open) => {
  if (open) return
  conflictFormClosed = true
  resolveConflictClose?.()
})
conflictSurface.queryClient.setQueryData(['channel-monitor'], {})
conflictSurface.queryClient.setQueryData(
  CHANNEL_MONITOR_SMART_SCHEDULE_EXECUTIONS_QUERY_KEY,
  {}
)
conflictSurface.queryClient.setQueryData(
  CHANNEL_MONITOR_TASK_HISTORY_QUERY_KEY,
  {}
)

const originalAdapter = api.defaults.adapter
let legacyPolicy:
  | ChannelMonitorSettings['smart_schedule_group_policies'][number]
  | undefined
const conflictAdapter: AxiosAdapter = async (config) => {
  const submitted = JSON.parse(config.data) as ChannelMonitorSettings
  legacyPolicy = submitted.smart_schedule_group_policies[0]
  throw Object.assign(new Error('智能调度配置已被其他管理员更新'), {
    config,
    isAxiosError: true,
    response: {
      config,
      data: { message: '智能调度配置已被其他管理员更新' },
      headers: {},
      status: 409,
      statusText: 'Conflict',
    },
  })
}
api.defaults.adapter = conflictAdapter

try {
  const conflictSheet = document.body.querySelector(
    '[data-slot="sheet-content"]'
  )
  assert.ok(conflictSheet)
  const saveSettingsButton = [...conflictSheet.querySelectorAll('button')].find(
    (button) => button.textContent?.trim() === '保存'
  )
  assert.ok(saveSettingsButton)
  await act(async () => {
    saveSettingsButton.click()
    await conflictClose
  })
} finally {
  api.defaults.adapter = originalAdapter
}

const conflictMonitorQueryInvalidated =
  conflictSurface.queryClient.getQueryState(['channel-monitor'])
    ?.isInvalidated === true
const conflictExecutionsQueryInvalidated =
  conflictSurface.queryClient.getQueryState(
    CHANNEL_MONITOR_SMART_SCHEDULE_EXECUTIONS_QUERY_KEY
  )?.isInvalidated === true
const conflictHistoryQueryInvalidated =
  conflictSurface.queryClient.getQueryState(
    CHANNEL_MONITOR_TASK_HISTORY_QUERY_KEY
  )?.isInvalidated === true

process.stdout.write(
  `${JSON.stringify({
    allNotificationTypesSelected,
    conflictExecutionsQueryInvalidated,
    conflictFormClosed,
    conflictHistoryQueryInvalidated,
    conflictMonitorQueryInvalidated,
    legacyPolicy,
    errorSettingsUseDedicatedTab,
    retryExcludeKeywordsLoadedAndSaved,
    retryExcludeKeywordsDisabledWhileSaving,
    generalHasSchedule,
    generalTitle,
    generalUsesContentSizedViewport,
    generalInputGroupsUseInsetRing,
    generalUsesInsetRing,
    generalTabCount: settingsTabs.length,
    retentionSettingsLoaded,
    notificationTypeCanBeUnchecked,
    retentionFieldsOnlyInRetentionTab,
    retentionTabIsLast,
    retentionTabKeyboardActivated,
    retentionTabWrapsText,
    policyDialogBlocksHorizontalOverflow,
    policyDialogCentered,
    policyDialogUsesContentSizedViewport,
    policyListAvoidsHorizontalOverflow,
    previewEmailButtonEnabled,
    newPolicyVisible,
    policyDialogExplainsExplicitScope,
    policyDialogHasGroupSettingHelp,
    policyDialogHasCompletePolicyControls,
    policyInputGroupsUseInsetRing,
    policyDialogHidesLegacyDegradeScore,
    policyDialogHasNoLegacyWeightControls,
    policyDialogUsesInsetRing,
    policyDialogStabilityInputsAligned,
    scheduleHasExplicitPolicyScope,
    scheduleHasNoImplicitPolicyControls,
    scheduleInputGroupsUseInsetRing,
    scheduleSide,
    scheduleTitle,
    scheduleUsesChannelDrawerLayout,
    scheduleUsesUnifiedTransition,
    staleDraftBlocked,
  })}\n`
)

await unmountSettingsSurface(conflictSurface)
domWindow.close()
