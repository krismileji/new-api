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

import { render, screen, within, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderToStaticMarkup } from 'react-dom/server'
import { useForm } from 'react-hook-form'
import { describe, expect, test } from 'vitest'

import { Form } from '@/components/ui/form'

import { DEFAULT_CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_CONTROLS } from '../../constants'
import {
  MAX_PROBE_RESPONSE_RULES,
  type ChannelMonitorSettingsFormValues,
  type ChannelMonitorSmartSchedulePolicyFormValues,
} from '../../lib/schema'
import { ChannelMonitorProbeResponseFields } from '../channel-monitor-probe-response-fields'
import {
  ChannelMonitorConsecutiveFailureLimitField,
  ChannelMonitorSyncFailureAlertThresholdField,
  ChannelMonitorConcurrencyWaitField,
  ChannelMonitorRetryDelayField,
  ChannelMonitorRetentionFields,
  ChannelMonitorUpstreamRequestTimeoutField,
} from '../channel-monitor-settings-dialog'
import { ChannelMonitorSmartScheduleFields } from '../channel-monitor-smart-schedule-fields'
import { ChannelMonitorSmartScheduleGroupPolicies } from '../channel-monitor-smart-schedule-group-policies'
import { ChannelMonitorSmartScheduleGroupPolicyFields } from '../channel-monitor-smart-schedule-group-policy-fields'

function CostRetentionFieldFixture() {
  const form = useForm<ChannelMonitorSettingsFormValues>({
    defaultValues: {
      costRetentionDays: 30,
      routeMetricRetentionDays: 30,
      durationBucketRetentionDays: 30,
      eventOutboxRetentionDays: 7,
      costOutboxRetentionDays: 30,
      quotaDataRetentionDays: 180,
      auditLogRetentionDays: 0,
      subscriptionPreConsumeRetentionDays: 7,
      dailyMetricRetentionDays: 30,
      apiKeyMetricRetentionDays: 7,
      executionDetailRetentionDays: 3,
      taskRetentionDays: 7,
      ratioMonitorTaskRetentionDays: 7,
      smartScheduleTaskRetentionDays: 7,
      smartScheduleProbeTaskRetentionDays: 3,
      cleanupTaskRetentionDays: 7,
      channelTestTaskRetentionDays: 7,
      modelUpdateTaskRetentionDays: 7,
      ratioHistoryRetentionDays: 365,
      statusProbeHistoryRetentionDays: 7,
      groupMonitorRetentionDays: 7,
      cleanupEnabled: true,
      cleanupBatchSize: 1000,
      cleanupBudgetSeconds: 10,
      cleanupContinuationSeconds: 60,
      cleanupIntervalMinutes: 1440,
    },
  })
  return (
    <Form {...form}>
      <ChannelMonitorRetentionFields form={form} />
    </Form>
  )
}

function ConsecutiveFailureLimitFieldFixture(props: { limit: number }) {
  const form = useForm<ChannelMonitorSettingsFormValues>({
    defaultValues: { autoUpdateConsecutiveFailureLimit: props.limit },
  })
  return (
    <Form {...form}>
      <ChannelMonitorConsecutiveFailureLimitField form={form} />
    </Form>
  )
}

function SyncFailureAlertThresholdFieldFixture() {
  const form = useForm<ChannelMonitorSettingsFormValues>({
    defaultValues: { syncFailureAlertThreshold: 7 },
  })
  return (
    <Form {...form}>
      <ChannelMonitorSyncFailureAlertThresholdField form={form} />
    </Form>
  )
}

function UpstreamRequestTimeoutFieldFixture() {
  const form = useForm<ChannelMonitorSettingsFormValues>({
    defaultValues: { upstreamRequestTimeoutSeconds: 30 },
  })
  return (
    <Form {...form}>
      <ChannelMonitorUpstreamRequestTimeoutField form={form} />
    </Form>
  )
}

function ConcurrencyWaitFieldFixture() {
  const form = useForm<ChannelMonitorSettingsFormValues>({
    defaultValues: { channelConcurrencyWaitSeconds: 8 },
  })
  return (
    <Form {...form}>
      <ChannelMonitorConcurrencyWaitField form={form} />
    </Form>
  )
}

function RetryDelayFieldFixture() {
  const form = useForm<ChannelMonitorSettingsFormValues>({
    defaultValues: { autoUpdateRetryDelaySeconds: 7 },
  })
  return (
    <Form {...form}>
      <ChannelMonitorRetryDelayField form={form} />
    </Form>
  )
}

function ProbeResponseFieldsFixture(props: {
  enabled?: boolean
  rules?: ChannelMonitorSettingsFormValues['probeResponseRules']
}) {
  const form = useForm<ChannelMonitorSettingsFormValues>({
    defaultValues: {
      probeResponseEnabled: props.enabled ?? true,
      probeResponseAllowedIPs: '203.0.113.10\n2001:db8::10',
      probeResponseRules: props.rules ?? [
        { matchInput: 'hi', responseText: 'Hi. What are you working on?' },
      ],
      probeResponseMinDelayMs: 500,
      probeResponseMaxDelayMs: 2000,
      probeResponseInputTokens: 4387,
      probeResponseCacheWriteTokens: 172,
      probeResponseCachedTokens: 4001,
      probeResponseOutputTokens: 12,
    },
  })
  return (
    <Form {...form}>
      <ChannelMonitorProbeResponseFields form={form} />
    </Form>
  )
}

function SmartScheduleFieldsFixture(props: {
  onSubmit?: (values: ChannelMonitorSettingsFormValues) => void
}) {
  const form = useForm<ChannelMonitorSettingsFormValues>({
    defaultValues: {
      relayResponseHeaderTimeoutSeconds: 60,
      smartScheduleEnabled: false,
      smartScheduleGroupPolicies: [],
      smartSchedulePerformanceWindowMinutes: 60,
      smartScheduleRealtimeRetentionMinutes: 120,
      smartScheduleRealtimeSampleLimit: 20_000,
      smartScheduleRateLimitCooldownSeconds: 30,
      smartScheduleRateLimitSameChannelRetryCount: 3,
      smartScheduleRateLimitRetryDelayMs: 1000,
      smartScheduleForceReset: false,
    } as unknown as ChannelMonitorSettingsFormValues,
  })
  return (
    <Form {...form}>
      <form onSubmit={form.handleSubmit(props.onSubmit ?? (() => {}))}>
        <ChannelMonitorSmartScheduleFields
          form={form}
          modelOptionsByGroup={new Map()}
          groupOptions={['default', 'vip']}
        />
        {props.onSubmit ? <button type='submit'>保存全局设置</button> : null}
      </form>
    </Form>
  )
}

function SmartScheduleGroupPoliciesFixture(props: {
  configured: boolean
  sampleMode?: ChannelMonitorSmartSchedulePolicyFormValues['sampleMode']
}) {
  const form = useForm<ChannelMonitorSettingsFormValues>({
    defaultValues: {
      smartScheduleGroupPolicies: props.configured
        ? [
            {
              ...DEFAULT_CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_CONTROLS,
              group: 'vip',
              strategy: 'ratio',
              stabilityEnabled: false,
              jitterEnabled: true,
              jitterTolerancePercent: 5,
              jitterSlowThresholdSeconds: 10,
              scoring: {
                stabilityPercent: 50,
                primaryTrafficPercent: 90,
                primarySwitchThresholdPercent: 3,
                smart: {
                  costRatioPercent: 40,
                  firstTokenPercent: 40,
                  tpsPercent: 20,
                },
                ratio: {
                  costRatioPercent: 70,
                  firstTokenPercent: 20,
                  tpsPercent: 10,
                },
              },
              applyMode: 'priority_weight',
              models: [],
              modelOrder: [],
              minSamples: 5,
              recoveryStabilityScore: 95,
              fastFailurePenaltyPercent: 40,
              fastFailureSeconds: 1,
              fastFailureSameChannelRetryCount: 0,
              fastFailureSameChannelRetryDelayMs: 1_000,
              slowFailureSeconds: 10,
              cooldownMinutes: 30,
              sampleMode: props.sampleMode ?? 'traffic',
              explorationTrafficPercent: 3,
              explorationMaxPromptKTokens: 50,
              stabilityReleaseMaxPromptKTokens: 0,
              probeIntervalMinutes: 10,
              degradedProbeEnabled: false,
            },
          ]
        : [],
    } as unknown as ChannelMonitorSettingsFormValues,
  })
  return (
    <Form {...form}>
      <ChannelMonitorSmartScheduleGroupPolicies
        form={form}
        groupOptions={['default', 'vip']}
        modelOptionsByGroup={
          new Map([
            ['default', ['model-a']],
            ['vip', ['model-b']],
          ])
        }
      />
    </Form>
  )
}

function SmartScheduleGroupPolicyFieldsFixture(props: {
  applyMode: ChannelMonitorSmartSchedulePolicyFormValues['applyMode']
  sampleMode: ChannelMonitorSmartSchedulePolicyFormValues['sampleMode']
  samplingOrder?: ChannelMonitorSmartSchedulePolicyFormValues['samplingOrder']
  jitterEnabled?: boolean
  degradedProbeEnabled?: boolean
}) {
  const form = useForm<ChannelMonitorSmartSchedulePolicyFormValues>({
    defaultValues: {
      ...DEFAULT_CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_CONTROLS,
      strategy: 'smart',
      stabilityEnabled: true,
      jitterEnabled: props.jitterEnabled ?? true,
      jitterTolerancePercent: 5,
      jitterSlowThresholdSeconds: 10,
      scoring: {
        stabilityPercent: 50,
        primaryTrafficPercent: 90,
        primarySwitchThresholdPercent: 3,
        smart: {
          costRatioPercent: 40,
          firstTokenPercent: 40,
          tpsPercent: 20,
        },
        ratio: {
          costRatioPercent: 70,
          firstTokenPercent: 20,
          tpsPercent: 10,
        },
      },
      applyMode: props.applyMode,
      models: [],
      modelOrder: [],
      minSamples: 5,
      recoveryStabilityScore: 95,
      fastFailurePenaltyPercent: 40,
      fastFailureSeconds: 1,
      fastFailureSameChannelRetryCount: 0,
      fastFailureSameChannelRetryDelayMs: 1_000,
      slowFailureSeconds: 10,
      cooldownMinutes: 30,
      sampleMode: props.sampleMode,
      samplingOrder: props.samplingOrder ?? 'priority_weight',
      explorationTrafficPercent: 3,
      explorationMaxPromptKTokens: 50,
      stabilityReleaseMaxPromptKTokens: 0,
      probeIntervalMinutes: 15,
      degradedProbeEnabled: props.degradedProbeEnabled ?? false,
    },
  })
  return (
    <Form {...form}>
      <ChannelMonitorSmartScheduleGroupPolicyFields
        form={form}
        modelOptions={['model-a']}
      />
    </Form>
  )
}

describe('channel monitor settings dialog', () => {
  test('分组默认关闭慢失败重试，快速重试与稳定性均关闭时也能独立配置并重新打开', async () => {
    const user = userEvent.setup()
    render(<SmartScheduleGroupPoliciesFixture configured />)
    const edit = screen.getByRole('button', { name: '编辑分组策略 vip' })
    await user.click(edit)
    const slow = within(
      await screen.findByRole('group', { name: '慢失败重试' })
    )
    const toggle = slow.getByRole('switch', { name: '启用慢失败重试' })
    const count = slow.getByRole('spinbutton', { name: '同渠道慢重试' })
    const delay = slow.getByRole('spinbutton', { name: '慢重试间隔' })
    const limit = slow.getByRole('spinbutton', { name: '慢失败重试总时限' })
    const codes = slow.getByRole('textbox', { name: '慢失败重试状态码' })
    expect(toggle).not.toBeChecked()
    expect(count).toHaveValue(0)
    expect(delay).toHaveValue(1000)
    expect(limit).toHaveValue(120)
    expect(codes).toHaveValue('502,503')
    for (const input of [count, delay, limit, codes]) {
      expect(input).toBeDisabled()
    }
    await user.click(toggle)
    expect(count).toHaveValue(1)
    expect(screen.getByRole('switch', { name: '稳定性保护' })).not.toBeChecked()
    expect(
      screen.getByRole('switch', { name: '启用快速失败重试' })
    ).not.toBeChecked()
    expect(
      screen.getByRole('spinbutton', { name: '快速失败界限' })
    ).toBeEnabled()
    await user.clear(count)
    await user.type(count, '3')
    await user.clear(delay)
    await user.type(delay, '0')
    await user.clear(limit)
    await user.type(limit, '85')
    await user.clear(codes)
    await user.type(codes, '502,524')
    await user.click(screen.getByRole('button', { name: '应用到当前设置' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    await user.click(edit)
    const reopened = within(
      await screen.findByRole('group', { name: '慢失败重试' })
    )
    expect(reopened.getByRole('switch')).toBeChecked()
    expect(
      reopened.getByRole('spinbutton', { name: '同渠道慢重试' })
    ).toHaveValue(3)
    expect(
      reopened.getByRole('spinbutton', { name: '慢重试间隔' })
    ).toHaveValue(0)
    expect(
      reopened.getByRole('spinbutton', { name: '慢失败重试总时限' })
    ).toHaveValue(85)
    expect(reopened.getByRole('textbox')).toHaveValue('502,524')
    const reopenedCount = reopened.getByRole('spinbutton', {
      name: '同渠道慢重试',
    })
    await user.clear(reopenedCount)
    expect(reopenedCount).toBeEnabled()
    await user.type(reopenedCount, '0')
    expect(reopened.getByRole('switch')).not.toBeChecked()
    expect(reopened.getByRole('textbox')).toBeDisabled()
    await user.click(reopened.getByRole('switch'))
    expect(reopenedCount).toHaveValue(3)
    expect(reopened.getByRole('textbox')).toHaveValue('502,524')
  })

  test('edits one global 429 policy and submits zero when retries are disabled', async () => {
    const user = userEvent.setup()
    let submitted: ChannelMonitorSettingsFormValues | undefined
    render(
      <SmartScheduleFieldsFixture
        onSubmit={(values) => {
          submitted = values
        }}
      />
    )
    const global = within(
      screen.getByRole('group', { name: '429 限流处理（全局）' })
    )
    const count = global.getByRole('spinbutton', { name: '429 原地重试次数' })
    const delay = global.getByRole('spinbutton', { name: '429 重试间隔' })
    expect(
      global.getByText(/重试次数用尽后仍收到 429 才触发冷却/)
    ).toBeVisible()
    expect(
      screen.getAllByRole('spinbutton', { name: '429 原地重试次数' })
    ).toHaveLength(1)
    await user.clear(count)
    await user.type(count, '2')
    await user.clear(delay)
    await user.type(delay, '750')
    await user.click(screen.getByRole('button', { name: '保存全局设置' }))
    await waitFor(() =>
      expect(submitted).toMatchObject({
        smartScheduleRateLimitSameChannelRetryCount: '2',
        smartScheduleRateLimitRetryDelayMs: '750',
      })
    )
    await user.click(
      global.getByRole('switch', { name: '启用全局 429 原地重试' })
    )
    expect(count).toBeDisabled()
    expect(delay).toBeDisabled()
    expect(
      global.getByText(/设为 0 次时，首次收到 429 即触发冷却/)
    ).toBeVisible()
    expect(
      global.getByRole('spinbutton', { name: '429 冷却时间' })
    ).toBeEnabled()
    await user.click(screen.getByRole('button', { name: '保存全局设置' }))
    await waitFor(() =>
      expect(submitted?.smartScheduleRateLimitSameChannelRetryCount).toBe(0)
    )
    await user.click(
      global.getByRole('switch', { name: '启用全局 429 原地重试' })
    )
    expect(count).toHaveValue(2)
    expect(delay).toHaveValue(750)
  })
  test('shows and edits the independent sync failure alert threshold', async () => {
    render(<SyncFailureAlertThresholdFieldFixture />)

    const input = screen.getByRole('spinbutton', { name: '同步失败告警次数' })
    expect(input).toHaveValue(7)
    expect(input).toHaveAttribute('min', '1')
    expect(input).toHaveAttribute('max', '100')
    const user = userEvent.setup()
    await user.clear(input)
    await user.type(input, '3')
    expect(input).toHaveValue(3)
  })

  test.each([0, 3])(
    'shows consecutive failure limit %i and allows zero to disable automatic stopping',
    (limit) => {
      render(<ConsecutiveFailureLimitFieldFixture limit={limit} />)

      const input = screen.getByRole('spinbutton')
      expect(input).toHaveValue(limit)
      expect(input).toHaveAttribute('min', '0')
      expect(input).toHaveAttribute('max', '100')
      expect(
        screen.getByRole('button', { name: '查看“连续失败停止次数”说明' })
      ).toBeVisible()
    }
  )

  test('shows the configured upstream request timeout for ratio and balance updates', () => {
    const markup = renderToStaticMarkup(<UpstreamRequestTimeoutFieldFixture />)

    assert.ok(markup.includes('上游请求超时'))
    assert.match(markup, /type="number"[^>]*min="1"[^>]*max="600"/)
    assert.match(markup, /value="30"/)
    assert.ok(markup.includes('aria-label="查看“上游请求超时”说明"'))
  })

  test('shows the configured retry delay and allows immediate retries', () => {
    const markup = renderToStaticMarkup(<RetryDelayFieldFixture />)

    assert.ok(markup.includes('失败重试等待时间'))
    assert.match(markup, /type="number"[^>]*min="0"[^>]*max="600"/)
    assert.match(markup, /value="7"/)
    assert.ok(markup.includes('aria-label="查看“失败重试等待时间”说明"'))
  })

  test('shows the configured channel capacity wait time', () => {
    const markup = renderToStaticMarkup(<ConcurrencyWaitFieldFixture />)

    assert.ok(markup.includes('渠道满载等待时间'))
    assert.match(markup, /type="number"[^>]*min="0"[^>]*max="600"/)
    assert.match(markup, /value="8"/)
    assert.ok(markup.includes('aria-label="查看“渠道满载等待时间”说明"'))
  })

  test('常用周期直接可见，展开独立维护任务后可调整并保留输入', async () => {
    const user = userEvent.setup()
    render(<CostRetentionFieldFixture />)
    expect(screen.getAllByRole('spinbutton')).toHaveLength(4)
    expect(
      screen.getByRole('spinbutton', { name: '已投递监控事件' })
    ).toHaveValue(7)
    expect(screen.getByRole('spinbutton', { name: '用量报表' })).toHaveValue(
      180
    )
    const toggle = screen.getByRole('button', { name: '独立维护任务' })
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    await user.click(toggle)
    expect(toggle).toHaveAttribute('aria-expanded', 'true')
    const cost = screen.getByRole('spinbutton', { name: '已处理成本事件' })
    expect(cost).toHaveValue(30)
    await user.clear(cost)
    await user.type(cost, '21')
    await user.click(toggle)
    toggle.focus()
    await user.keyboard('{Enter}')
    expect(
      screen.getByRole('spinbutton', { name: '已处理成本事件' })
    ).toHaveValue(21)
    expect(screen.getByText(/消费日志.*手动清理/)).toBeInTheDocument()
  })

  test('shows persisted retention settings with bounded numeric inputs', () => {
    const markup = renderToStaticMarkup(<CostRetentionFieldFixture />)

    assert.ok(markup.includes('日成本保留天数'))
    assert.ok(markup.includes('aria-label="查看“日成本保留天数”说明"'))
    const retentionHelpButton = markup.match(
      /<button(?=[^>]*aria-label="查看“日成本保留天数”说明")(?=[^>]*class="[^"]*size-5[^"]*")(?=[^>]*class="[^"]*rounded-sm[^"]*")(?=[^>]*class="[^"]*cursor-help[^"]*")[^>]*>/
    )?.[0]
    assert.ok(retentionHelpButton)
    assert.ok(markup.includes('路由分钟指标保留天数'))
    assert.ok(markup.includes('业务日统计保留天数'))
    assert.match(
      markup,
      /<input(?=[^>]*name="dailyMetricRetentionDays")(?=[^>]*min="2")[^>]*>/
    )
    assert.ok(markup.includes('API Key 分钟指标保留天数'))
    assert.ok(markup.includes('调度执行明细保留天数'))
    assert.ok(markup.includes('监控任务保留天数'))
    assert.ok(markup.includes('倍率历史保留天数'))
    assert.ok(markup.includes('状态探测记录保留天数'))
    assert.doesNotMatch(markup, /模型检测.*保留天数/)
    for (const [name, value] of [
      ['costRetentionDays', '30'],
      ['routeMetricRetentionDays', '30'],
      ['apiKeyMetricRetentionDays', '7'],
      ['executionDetailRetentionDays', '3'],
      ['taskRetentionDays', '7'],
      ['ratioHistoryRetentionDays', '365'],
    ]) {
      const inputElement = markup.match(
        new RegExp(
          `<input(?=[^>]*name="${name}")(?=[^>]*min="1")(?=[^>]*max="3650")(?=[^>]*value="${value}")[^>]*>`
        )
      )?.[0]
      assert.ok(inputElement)
      const inputId = inputElement.match(/\sid="([^"]+)"/)?.[1]
      assert.ok(inputId)
      assert.ok(markup.includes(`for="${inputId}"`))
    }
    assert.match(
      markup,
      /<input(?=[^>]*name="statusProbeHistoryRetentionDays")(?=[^>]*min="1")(?=[^>]*max="90")(?=[^>]*value="7")[^>]*>/
    )
    assert.ok(markup.includes('分组监控记录保留天数'))
    assert.ok(markup.includes('aria-label="查看“数据保留”说明"'))
    assert.ok(markup.includes('启用自动清理'))
    assert.ok(markup.includes('aria-label="启用自动清理"'))
    assert.ok(markup.includes('data-checked'))
    assert.ok(markup.includes('高级清理设置'))
    assert.match(
      markup,
      /<input(?=[^>]*name="cleanupBatchSize")(?=[^>]*min="1")(?=[^>]*max="10000")(?=[^>]*value="1000")[^>]*>/
    )
    assert.match(
      markup,
      /<input(?=[^>]*name="cleanupBudgetSeconds")(?=[^>]*min="1")(?=[^>]*max="300")(?=[^>]*value="10")[^>]*>/
    )
    assert.match(
      markup,
      /<input(?=[^>]*name="cleanupContinuationSeconds")(?=[^>]*min="15")(?=[^>]*max="3600")(?=[^>]*value="60")[^>]*>/
    )
    assert.match(
      markup,
      /<input(?=[^>]*name="cleanupIntervalMinutes")(?=[^>]*min="60")(?=[^>]*max="10080")(?=[^>]*value="1440")[^>]*>/
    )
  })

  test('shows the enabled local probe response contract', () => {
    const markup = renderToStaticMarkup(<ProbeResponseFieldsFixture />)

    assert.ok(markup.includes('启用本地探针响应'))
    assert.ok(markup.includes('aria-label="启用本地探针响应"'))
    assert.ok(markup.includes('data-checked'))
    assert.ok(markup.includes('匹配输入'))
    assert.ok(markup.includes('生效 IP（可选）'))
    assert.ok(markup.includes('203.0.113.10'))
    assert.ok(markup.includes('2001:db8::10'))
    assert.ok(markup.includes('aria-label="查看“生效 IP（可选）”说明"'))
    assert.ok(markup.includes('响应文本'))
    assert.ok(markup.includes('最小延迟'))
    assert.ok(markup.includes('最大延迟'))
    assert.ok(markup.includes('输入 Token'))
    assert.ok(markup.includes('输出 Token'))
    assert.ok(markup.includes('Hi. What are you working on?'))
    assert.ok(markup.includes('/v1/responses'))
    assert.ok(markup.includes('/v1/chat/completions'))
    assert.ok(markup.includes('渠道连通性测试不经过此拦截'))
  })

  test('adding and removing a probe pair keeps each input with its own output', async () => {
    render(<ProbeResponseFieldsFixture />)
    const user = userEvent.setup()

    await user.click(screen.getByRole('button', { name: '添加输入输出' }))
    const secondPair = within(screen.getByRole('group', { name: '输入输出 2' }))
    const input = secondPair.getByRole('textbox', { name: '匹配输入' })
    expect(input).toHaveFocus()
    await user.type(input, 'ping')
    await user.type(
      secondPair.getByRole('textbox', { name: '响应文本' }),
      'pong'
    )

    await user.click(screen.getByRole('button', { name: '删除输入输出 1' }))
    const remainingPair = within(
      screen.getByRole('group', { name: '输入输出 1' })
    )
    expect(
      remainingPair.getByRole('textbox', { name: '匹配输入' })
    ).toHaveValue('ping')
    expect(
      remainingPair.getByRole('textbox', { name: '响应文本' })
    ).toHaveValue('pong')
    expect(
      screen.getByRole('button', { name: '删除输入输出 1' })
    ).toBeDisabled()
  })

  test('disabling the probe prevents editing pairs and preserves them when re-enabled', async () => {
    render(<ProbeResponseFieldsFixture enabled={false} />)
    const pair = within(screen.getByRole('group', { name: '输入输出 1' }))
    expect(pair.getByRole('textbox', { name: '匹配输入' })).toBeDisabled()
    expect(pair.getByRole('textbox', { name: '响应文本' })).toBeDisabled()
    expect(screen.getByRole('button', { name: '添加输入输出' })).toBeDisabled()

    const user = userEvent.setup()
    await user.click(screen.getByRole('switch', { name: '启用本地探针响应' }))
    expect(pair.getByRole('textbox', { name: '匹配输入' })).toBeEnabled()
    expect(pair.getByRole('textbox', { name: '响应文本' })).toHaveValue(
      'Hi. What are you working on?'
    )
  })

  test('reaching the pair limit disables adding until a pair is removed', async () => {
    render(
      <ProbeResponseFieldsFixture
        rules={Array.from({ length: MAX_PROBE_RESPONSE_RULES }, (_, index) => ({
          matchInput: `probe ${index}`,
          responseText: 'healthy',
        }))}
      />
    )
    const addButton = screen.getByRole('button', { name: '添加输入输出' })
    expect(addButton).toBeDisabled()

    const user = userEvent.setup()
    await user.click(screen.getByRole('button', { name: '删除输入输出 32' }))
    expect(addButton).toBeEnabled()
    expect(
      screen.queryByRole('group', { name: '输入输出 32' })
    ).not.toBeInTheDocument()
  })

  test('top-aligns runtime settings without repeating response wait help', () => {
    const markup = renderToStaticMarkup(<SmartScheduleFieldsFixture />)

    assert.ok(markup.includes('上游响应等待时间'))
    assert.match(markup, /type="number"[^>]*min="0"[^>]*max="600"/)
    assert.match(markup, /value="60"/)
    assert.match(
      markup,
      /<input(?=[^>]*name="smartSchedulePerformanceWindowMinutes")(?=[^>]*min="1")(?=[^>]*max="1440")(?=[^>]*value="60")[^>]*>/
    )
    assert.match(
      markup,
      /<input(?=[^>]*name="smartScheduleRealtimeRetentionMinutes")(?=[^>]*min="5")(?=[^>]*max="1440")(?=[^>]*value="120")[^>]*>/
    )
    assert.match(
      markup,
      /<input(?=[^>]*name="smartScheduleRealtimeSampleLimit")(?=[^>]*min="1000")(?=[^>]*max="200000")(?=[^>]*value="20000")[^>]*>/
    )
    assert.ok(markup.includes('实时样本保留时间'))
    assert.ok(markup.includes('单路由实时样本上限'))
    assert.match(
      markup,
      /<input(?=[^>]*name="smartScheduleRateLimitCooldownSeconds")(?=[^>]*min="0")(?=[^>]*max="300")(?=[^>]*value="30")[^>]*>/
    )
    assert.ok(markup.includes('429 冷却时间'))
    assert.ok(markup.includes('冷却期间，新请求优先避开该渠道的对应模型'))
    assert.ok(markup.includes('0 秒表示关闭冷却'))
    assert.ok(markup.includes('用于首字、TPS 和业务性能评分'))
    assert.equal(markup.includes('用于成功率、失败耗时和首字抖动'), false)
    assert.match(
      markup,
      /<div(?=[^>]*data-slot="smart-schedule-runtime-fields")(?=[^>]*class="[^"]*\bitems-start\b[^"]*")[^>]*>/
    )
    assert.equal(markup.includes('0 表示不限制'), false)
    assert.ok(markup.includes('aria-label="查看“上游响应等待时间”说明"'))
  })

  test('separates global runtime controls from explicit group policies', () => {
    const markup = renderToStaticMarkup(<SmartScheduleFieldsFixture />)
    const runtimeSettingsIndex = markup.indexOf('运行设置')
    const groupPolicyIndex = markup.indexOf('分组策略')
    const forceResetIndex = markup.indexOf('强制重置优先级和权重')

    assert.ok(runtimeSettingsIndex >= 0)
    assert.ok(runtimeSettingsIndex < groupPolicyIndex)
    assert.ok(markup.includes('控制全局性能窗口'))
    assert.equal(markup.includes('执行频率'), false)
    assert.ok(forceResetIndex > groupPolicyIndex)
  })

  test('only exposes explicitly configured groups to smart scheduling', () => {
    const markup = renderToStaticMarkup(<SmartScheduleFieldsFixture />)

    assert.ok(markup.includes('只调度下方已配置策略的分组'))
    assert.ok(markup.includes('未配置分组不会参与智能调度'))
    assert.equal(markup.includes('参与分组'), false)
    assert.equal(markup.includes('默认策略'), false)
  })

  test('provides accessible help for every visible smart schedule setting', () => {
    const globalMarkup = renderToStaticMarkup(<SmartScheduleFieldsFixture />)
    const trafficPolicyMarkup = renderToStaticMarkup(
      <SmartScheduleGroupPolicyFieldsFixture
        applyMode='priority_weight'
        sampleMode='traffic'
      />
    )
    const probePolicyMarkup = renderToStaticMarkup(
      <SmartScheduleGroupPolicyFieldsFixture
        applyMode='priority_weight'
        sampleMode='probe'
      />
    )
    const weightPolicyMarkup = renderToStaticMarkup(
      <SmartScheduleGroupPolicyFieldsFixture
        applyMode='weight'
        sampleMode='probe'
      />
    )
    const degradedProbePolicyMarkup = renderToStaticMarkup(
      <SmartScheduleGroupPolicyFieldsFixture
        applyMode='priority_weight'
        sampleMode='off'
        degradedProbeEnabled
      />
    )

    for (const label of [
      '智能调度',
      '性能窗口',
      '429 冷却时间',
      '上游响应等待时间',
      '强制重置优先级和权重',
    ]) {
      assert.ok(globalMarkup.includes(`aria-label="查看“${label}”说明"`))
    }
    for (const label of [
      '调度方式',
      '调整方式',
      '参与模型',
      '模型卡片顺序',
      '样本补充方式',
      '统一采样顺序',
      '目标探索流量',
      '探索请求上限',
      '稳定性保护',
      '稳定性评分窗口',
      '降级期间定时探测',
      '稳定性占比',
      '恢复稳定性得分',
      '稳定性释放请求上限',
      '最少样本',
      '快速失败惩罚',
      '快速失败界限',
      '同渠道快速重试',
      '快速重试间隔',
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
      '成本倍率',
      '首字时间',
      'TPS',
      '主渠道切换分差',
      '自适应备援采样',
      '基础备援预算',
      '最大备援预算',
      '错误告警阈值',
      '错误高风险阈值',
      '首字告警阈值',
      '首字高风险阈值',
      '首字告警请求占比',
      '恢复健康请求占比',
      '请求比例窗口分钟数',
      '请求比例窗口请求数',
      '切换确认请求占比',
      '最少可比渠道数',
    ]) {
      assert.ok(trafficPolicyMarkup.includes(`aria-label="查看“${label}”说明"`))
    }
    const stabilityHelpIndex = trafficPolicyMarkup.indexOf(
      'aria-label="查看“稳定性保护”说明"'
    )
    const softDegradeSectionIndex = trafficPolicyMarkup.indexOf(
      '软降级与自适应备援采样'
    )
    assert.ok(stabilityHelpIndex >= 0)
    assert.ok(softDegradeSectionIndex > stabilityHelpIndex)
    assert.equal(trafficPolicyMarkup.includes('降级稳定性得分'), false)
    assert.equal(
      trafficPolicyMarkup.includes('adaptiveSamplingPrimaryMinPercent'),
      false
    )
    assert.ok(
      trafficPolicyMarkup.includes(
        '池级最高采样比例，主渠道最低保留 100% - 本值'
      )
    )
    assert.match(
      trafficPolicyMarkup,
      /<input(?=[^>]*name="fastFailureSameChannelRetryCount")(?=[^>]*min="0")(?=[^>]*max="10")(?=[^>]*value="0")[^>]*>/
    )
    assert.match(
      trafficPolicyMarkup,
      /<input(?=[^>]*name="fastFailureSameChannelRetryDelayMs")(?=[^>]*min="0")(?=[^>]*max="60000")(?=[^>]*value="1000")[^>]*>/
    )
    assert.match(
      trafficPolicyMarkup,
      /<input(?=[^>]*name="explorationMaxPromptKTokens")(?=[^>]*min="0")(?=[^>]*max="1000")(?=[^>]*step="1")(?=[^>]*value="50")[^>]*>/
    )
    assert.match(
      trafficPolicyMarkup,
      /<input(?=[^>]*name="stabilityReleaseMaxPromptKTokens")(?=[^>]*min="0")(?=[^>]*max="1000")(?=[^>]*step="1")(?=[^>]*value="0")[^>]*>/
    )
    assert.ok(trafficPolicyMarkup.includes('K Token'))
    assert.ok(
      trafficPolicyMarkup.includes('aria-label="查看“目标探索流量”说明"')
    )
    assert.ok(probePolicyMarkup.includes('aria-label="查看“探测间隔”说明"'))
    assert.ok(
      degradedProbePolicyMarkup.includes(
        'aria-label="查看“降级期间定时探测”说明"'
      )
    )
    assert.ok(
      degradedProbePolicyMarkup.includes('aria-label="查看“探测间隔”说明"')
    )
    assert.ok(
      weightPolicyMarkup.includes('aria-label="查看“主渠道目标流量”说明"')
    )
  })

  test('keeps adaptive error and first-token thresholds in decision order', () => {
    const markup = renderToStaticMarkup(
      <SmartScheduleGroupPolicyFieldsFixture
        applyMode='priority_weight'
        sampleMode='traffic'
      />
    )
    const fieldNames = [
      'adaptiveSamplingErrorWarningPercent',
      'adaptiveSamplingErrorCriticalPercent',
      'adaptiveSamplingFirstTokenWarningSeconds',
      'adaptiveSamplingFirstTokenCriticalSeconds',
      'adaptiveSamplingFirstTokenWarningRequestPercent',
      'adaptiveSamplingRecoverRequestPercent',
      'adaptiveSamplingWindowMinutes',
      'adaptiveSamplingWindowRequests',
      'adaptiveSamplingSwitchConfirmRequestPercent',
      'adaptiveSamplingMinComparableChannels',
    ]
    const indexes = fieldNames.map((name) => markup.indexOf(`name="${name}"`))

    assert.equal(
      indexes.every((index) => index >= 0),
      true
    )
    assert.deepEqual(
      indexes,
      [...indexes].sort((left, right) => left - right)
    )
    assert.ok(markup.includes('首字告警请求占比'))
    assert.equal(markup.includes('进入压力请求占比'), false)
  })

  test('shows primary traffic only for weight mode and switch threshold for both modes', () => {
    const weightMarkup = renderToStaticMarkup(
      <SmartScheduleGroupPolicyFieldsFixture
        applyMode='weight'
        sampleMode='probe'
      />
    )
    const priorityWeightMarkup = renderToStaticMarkup(
      <SmartScheduleGroupPolicyFieldsFixture
        applyMode='priority_weight'
        sampleMode='probe'
      />
    )

    assert.match(
      weightMarkup,
      /<input(?=[^>]*name="scoring.primaryTrafficPercent")(?=[^>]*min="51")(?=[^>]*max="99")(?=[^>]*value="90")[^>]*>/
    )
    assert.equal(
      priorityWeightMarkup.includes('name="scoring.primaryTrafficPercent"'),
      false
    )
    for (const markup of [weightMarkup, priorityWeightMarkup]) {
      assert.match(
        markup,
        /<input(?=[^>]*name="scoring.primarySwitchThresholdPercent")(?=[^>]*min="0")(?=[^>]*max="100")(?=[^>]*value="3")[^>]*>/
      )
      assert.equal(markup.includes('得分曲线指数'), false)
      assert.equal(markup.includes('相对权重拉伸'), false)
    }
  })

  test('shows the empty state before any group scheduling policy is configured', () => {
    const markup = renderToStaticMarkup(
      <SmartScheduleGroupPoliciesFixture configured={false} />
    )

    assert.ok(markup.includes('尚未配置分组调度策略'))
    assert.ok(markup.includes('智能调度不会处理任何分组'))
    assert.ok(markup.includes('新增分组策略'))
  })

  test('summarizes each explicitly configured group policy without horizontal scrolling', () => {
    const markup = renderToStaticMarkup(
      <SmartScheduleGroupPoliciesFixture configured />
    )

    assert.ok(markup.includes('data-slot="group-policy-list"'))
    assert.ok(markup.includes('data-slot="group-policy-summary"'))
    assert.equal(markup.includes('overflow-x-auto'), false)
    assert.ok(markup.includes('vip'))
    assert.ok(markup.includes('按成本倍率'))
    assert.ok(markup.includes('优先级分层 + 权重'))
    assert.ok(markup.includes('探索流量 3%'))
    assert.ok(markup.includes('≤ 50K Token'))
    assert.ok(markup.includes('统一采样顺序'))
    assert.ok(markup.includes('按基础优先级和权重'))
    assert.ok(markup.includes('全部模型'))
    assert.equal(markup.includes('未参与调度'), false)
    assert.ok(markup.includes('aria-label="编辑分组策略 vip"'))
    assert.ok(markup.includes('aria-label="删除分组调度策略 vip"'))
  })

  test('summarizes timed probing with its configured interval', () => {
    const markup = renderToStaticMarkup(
      <SmartScheduleGroupPoliciesFixture configured sampleMode='probe' />
    )

    assert.ok(markup.includes('样本补充'))
    assert.ok(markup.includes('每 10 分钟文本探测'))
    assert.equal(markup.includes('探索流量 3%'), false)
  })

  test('shows traffic percentage only while traffic exploration is selected', () => {
    const markup = renderToStaticMarkup(
      <SmartScheduleGroupPolicyFieldsFixture
        applyMode='priority_weight'
        sampleMode='traffic'
      />
    )

    assert.ok(markup.includes('aria-label="分组样本补充方式"'))
    assert.ok(markup.includes('关闭'))
    assert.ok(markup.includes('探索流量'))
    assert.ok(markup.includes('定时探测'))
    assert.ok(markup.includes('目标探索流量'))
    assert.ok(markup.includes('探索请求上限'))
    assert.ok(markup.includes('统一采样顺序'))
    assert.ok(markup.indexOf('统一采样顺序') > markup.indexOf('探索请求上限'))
    assert.equal(markup.includes('探测间隔'), false)
  })

  test('shows the probe interval and disables traffic exploration in weight-only mode', () => {
    const markup = renderToStaticMarkup(
      <SmartScheduleGroupPolicyFieldsFixture
        applyMode='weight'
        sampleMode='probe'
      />
    )

    assert.ok(markup.includes('探测间隔'))
    assert.ok(markup.includes('value="15"'))
    assert.equal(markup.includes('目标探索流量'), false)
    assert.match(markup, /<button[^>]*disabled=""[^>]*>探索流量<\/button>/)
    assert.ok(markup.includes('不改变真实业务请求的路由'))
    assert.ok(markup.includes('固定使用 /v1/responses 流式请求'))
    assert.ok(markup.includes('非文本模型会跳过'))
    assert.ok(markup.includes('需要先将调整方式设为'))
  })

  test('places the downgrade probe interval below its setting when sample probing is off', () => {
    const markup = renderToStaticMarkup(
      <SmartScheduleGroupPolicyFieldsFixture
        applyMode='priority_weight'
        sampleMode='off'
        degradedProbeEnabled
      />
    )
    const degradedProbeIndex = markup.indexOf('降级期间定时探测')
    const probeIntervalIndex = markup.indexOf('name="probeIntervalMinutes"')

    assert.ok(degradedProbeIndex >= 0)
    assert.ok(probeIntervalIndex > degradedProbeIndex)
  })

  test('places one shared sampling order below the exploration traffic controls without legacy rotation controls', () => {
    const offMarkup = renderToStaticMarkup(
      <SmartScheduleGroupPolicyFieldsFixture
        applyMode='priority_weight'
        sampleMode='off'
      />
    )
    const trafficMarkup = renderToStaticMarkup(
      <SmartScheduleGroupPolicyFieldsFixture
        applyMode='priority_weight'
        sampleMode='traffic'
      />
    )
    const probeMarkup = renderToStaticMarkup(
      <SmartScheduleGroupPolicyFieldsFixture
        applyMode='weight'
        sampleMode='probe'
      />
    )
    const ratioMarkup = renderToStaticMarkup(
      <SmartScheduleGroupPolicyFieldsFixture
        applyMode='priority_weight'
        sampleMode='traffic'
        samplingOrder='ratio'
      />
    )

    for (const markup of [offMarkup, probeMarkup]) {
      assert.equal(markup.includes('统一采样顺序'), false)
      assert.equal(markup.includes('常规探索和自适应备援共用此候选顺序'), false)
    }
    for (const markup of [offMarkup, trafficMarkup, probeMarkup, ratioMarkup]) {
      assert.equal(markup.includes('低优先级轮转采样'), false)
      assert.equal(markup.includes('轮转间隔'), false)
    }
    assert.ok(trafficMarkup.includes('统一采样顺序'))
    assert.ok(trafficMarkup.includes('按基础优先级和权重'))
    assert.ok(trafficMarkup.includes('常规探索和自适应备援共用此候选顺序'))
    assert.ok(ratioMarkup.includes('按成本倍率'))
    assert.ok(
      trafficMarkup.indexOf('统一采样顺序') >
        trafficMarkup.indexOf('探索请求上限')
    )
    assert.ok(
      trafficMarkup.indexOf('软降级与自适应备援采样') >
        trafficMarkup.indexOf('统一采样顺序')
    )
  })

  test('shows bounded successful latency jitter controls while enabled', () => {
    const markup = renderToStaticMarkup(
      <SmartScheduleGroupPolicyFieldsFixture
        applyMode='priority_weight'
        sampleMode='off'
      />
    )

    assert.ok(markup.includes('成功延迟抖动'))
    assert.match(
      markup,
      /<input(?=[^>]*name="stabilityWindowMinutes")(?=[^>]*min="1")(?=[^>]*max="1440")(?=[^>]*value="5")[^>]*>/
    )
    assert.ok(markup.includes('aria-label="成功延迟抖动"'))
    assert.ok(markup.includes('允许偶发的慢成功'))
    assert.match(
      markup,
      /<input(?=[^>]*name="jitterTolerancePercent")(?=[^>]*min="0")(?=[^>]*max="50")(?=[^>]*value="5")[^>]*>/
    )
    assert.equal(markup.includes('判定倍率'), false)
    assert.match(
      markup,
      /<input(?=[^>]*name="jitterSlowThresholdSeconds")(?=[^>]*min="0")(?=[^>]*max="60")(?=[^>]*value="10")[^>]*>/
    )
    assert.ok(markup.includes('首字时间达到该值即记为慢成功'))
    assert.equal(markup.includes('基线学习周期'), false)
  })

  test('hides successful latency jitter tuning while disabled', () => {
    const markup = renderToStaticMarkup(
      <SmartScheduleGroupPolicyFieldsFixture
        applyMode='priority_weight'
        sampleMode='off'
        jitterEnabled={false}
      />
    )

    assert.ok(markup.includes('成功延迟抖动'))
    assert.equal(markup.includes('name="jitterTolerancePercent"'), false)
    assert.equal(markup.includes('name="jitterSlowThresholdSeconds"'), false)
  })
})

test('context correction controls expose enabled state and editable budget', async () => {
  const user = userEvent.setup()
  render(
    <SmartScheduleGroupPolicyFieldsFixture
      applyMode='priority_weight'
      sampleMode='off'
    />
  )
  const toggle = screen.getByRole('switch', { name: '首字上下文校正' })
  expect(toggle).toBeChecked()
  await user.click(toggle)
  expect(toggle).not.toBeChecked()
  const input = screen.getByRole('spinbutton', { name: '上下文基准长度' })
  expect(input).toHaveValue(20000)
  expect(
    screen.getByRole('spinbutton', { name: '每万 Token 首字宽限' })
  ).toHaveValue(0.5)
  await user.clear(input)
  await user.type(input, '16000')
  expect(input).toHaveValue(16000)
})
