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

import { within } from '@testing-library/react'
import { createInstance } from 'i18next'
import { renderToStaticMarkup } from 'react-dom/server'
import { I18nextProvider } from 'react-i18next'
import { describe, expect, test } from 'vitest'

import { formatTimestampToDate } from '@/lib/format'
import type { ChannelLimitGroup } from '../../api-limit-groups'

import { formatChannelMonitorCost, formatMonitorRatio } from '../../lib/format'
import type {
  ChannelMonitorItem,
  ChannelMonitorSmartScheduleRoute,
  ChannelMonitorSuccessSummary,
} from '../../types'
import './test-dom'

const noop = () => {}
const { act } = await import('react')
const { createRoot } = await import('react-dom/client')
const { ChannelMonitorChannelView } =
  await import('../channel-monitor-channel-view')
const reactTestGlobals = globalThis as typeof globalThis & {
  IS_REACT_ACT_ENVIRONMENT?: boolean
}
reactTestGlobals.IS_REACT_ACT_ENVIRONMENT = true
const testI18n = createInstance()

await testI18n.init({
  lng: 'zhCN',
  resources: { zhCN: { translation: {} } },
})

function createChannel(overrides: Partial<ChannelMonitorItem> = {}) {
  return {
    id: 7,
    name: '测试渠道',
    type: 1,
    status: 1,
    status_reason: '',
    priority: 0,
    weight: 0,
    base_url: 'https://example.com',
    models: 'test-model',
    test_model: 'test-model',
    groups: ['default'],
    ratio: 1.25,
    previous_ratio: 1,
    cost_ratio: 1.25,
    previous_cost_ratio: 1,
    conversion_factor: 1,
    remark: '',
    channel_remark: '',
    updated_time: 1_752_777_845,
    updated_by: 1,
    updated_by_username: '系统自动更新',
    last_fetch_status: 'succeeded',
    last_fetch_error: '',
    last_fetch_time: 1_752_777_845,
    consecutive_failures: 0,
    upstream_balance: 42.5,
    last_balance_time: 1_752_691_445,
    last_balance_error: '',
    today_cost_cny: 1.23456,
    today_cost_configured: true,
    today_cost_complete: true,
    today_cost_unresolved_count: 0,
    concurrency_limit: 0,
    concurrency_active: 0,
    current_rpm: 0,
    upstream: {
      type: 'new_api',
      base_url: 'https://upstream.example.com',
      group: 'default',
      auth_type: 'api_key',
      user_id: 0,
      has_access_token: true,
      account: '',
      has_password: false,
      single_channel_action: 'update_group_ratio',
      multiple_channels_action: 'disable_channel',
      balance_warning_threshold: null,
      balance_auto_disable_threshold: null,
      ratio_sync_enabled: true,
      balance_sync_enabled: true,
      cost_conversion: { mode: 'none' },
    },
    ...overrides,
  } satisfies ChannelMonitorItem
}

function createSmartScheduleRoute(): ChannelMonitorSmartScheduleRoute {
  return {
    channel_id: 7,
    channel_name: '测试渠道',
    channel_status: 1,
    channel_priority: 100,
    channel_weight: 100,
    group: 'default',
    model: 'test-model',
    enabled: true,
    priority: 80,
    weight: 60,
    shared_samples: {
      id: 0,
      channel_id: 7,
      model: 'test-model',
      window_start: 0,
      observation_since: 0,
      recovery_success_count: 0,
      recovery_success_at: 0,
      last_time: 0,
      last_success: false,
      last_error: '',
      sample_count: 0,
      success_count: 0,
      failure_duration_sample_count: 0,
      average_failure_duration_ms: null,
      first_token_sample_count: 0,
      average_first_token_ms: null,
      tps_sample_count: 0,
      average_tps: null,
    },
    state: {
      id: 1,
      channel_id: 7,
      group: 'default',
      model: 'test-model',
      participation_set: true,
      excluded: false,
      last_schedule_status: 'succeeded',
      last_schedule_error: '',
      last_schedule_score: 0.8,
      last_schedule_priority: 80,
      last_schedule_weight: 60,
      last_schedule_time: 1_752_777_845,
      stability_state: '',
      stability_until: 0,
      stability_since: 0,
      stability_saved_priority: 0,
      stability_saved_weight: 0,
      runtime_protection_until: 0,
      base_rank: 1,
      base_priority: 80,
      base_weight: 60,
      temporary_traffic_kind: '',
      temporary_traffic_since: 0,
      temporary_traffic_target_percent: 0,
      rolling_stability_score: null,
      rolling_stability_sample_count: 0,
      rolling_stability_slow_count: 0,
      rolling_stability_allowed_slow_count: 0,
      rolling_stability_updated_at: 0,
      sampling_debt: 0,
      sampling_candidate: false,
      sampling_order: '',
      last_sampling_at: 0,
      manual_primary_until: 0,
      manual_primary_allow_stability_degrade: false,
    },
  }
}

function renderView(
  channel: ChannelMonitorItem,
  groupRatios: Record<string, number> = { default: 1 },
  groupCoefficients: Record<string, number> = { default: 1 },
  successByChannel: Map<number, ChannelMonitorSuccessSummary> = new Map(),
  smartScheduleRoutes: ChannelMonitorSmartScheduleRoute[] = [],
  limitGroups: ChannelLimitGroup[] = []
) {
  return renderToStaticMarkup(
    <I18nextProvider i18n={testI18n}>
      <ChannelMonitorChannelView
        channels={[channel]}
        limitGroups={limitGroups}
        groupRatios={groupRatios}
        groupCoefficients={groupCoefficients}
        performanceByChannel={new Map()}
        successByChannel={successByChannel}
        successMetricsAvailable={successByChannel.size > 0}
        performanceRangeLabel='24 小时'
        performanceLoading={false}
        performanceError={false}
        smartScheduleRoutesByChannel={
          new Map([[channel.id, smartScheduleRoutes]])
        }
        smartScheduleSelectedGroupModel={{
          group: 'default',
          model: 'test-model',
        }}
        smartScheduleUpdatePending={false}
        onUpdateSmartSchedule={noop}
        onFetchUpstreamBalance={noop}
        onFetchUpstreamRatio={noop}
        onToggleStatus={noop}
        onTestConnection={noop}
        onEditConcurrency={noop}
        onEditGroups={noop}
        onConfigureUpstream={noop}
        onViewHistory={noop}
        onOpenCostHistory={noop}
        onOpenSuccessDetail={noop}
        onOpenPerformanceDetail={noop}
        fetchingBalanceChannelId={null}
        fetchingRatioChannelId={null}
        updatingStatusChannelId={null}
      />
    </I18nextProvider>
  )
}

function getTableCells(markup: string) {
  return markup.match(/<td\b[\s\S]*?<\/td>/g) ?? []
}

function getTableHeaders(markup: string) {
  return markup.match(/<th\b[\s\S]*?<\/th>/g) ?? []
}

describe('channel monitor channel view timestamps', () => {
  test('keeps wide channel tables scrollable within a focusable, viewport-sized region', () => {
    const container = document.createElement('div')
    container.innerHTML = renderView(
      createChannel({ name: '很长的渠道名称'.repeat(12) })
    )
    const region = within(container).getByRole('region', { name: '渠道列表' })

    expect(region.tabIndex).toBe(0)
    expect(region.classList).toContain('overflow-auto')
    expect(region.classList).toContain('max-h-[65svh]')
    expect(region.classList).toContain('[scrollbar-width:auto]')
    expect(
      within(region).getByRole('columnheader', { name: '操作' })
    ).toBeTruthy()
  })

  test('sizes columns from content while preserving balance and action minimums', () => {
    const markup = renderView(createChannel())
    const cells = getTableCells(markup)
    const headers = getTableHeaders(markup)

    assert.match(markup, /table-auto/)
    assert.match(markup, /w-max/)
    assert.match(markup, /min-w-full/)
    assert.doesNotMatch(markup, /<colgroup>/)
    assert.match(headers[1] ?? '', /min-w-\[224px\]/)
    assert.match(headers[8] ?? '', /min-w-\[112px\]/)
    assert.match(cells[1] ?? '', /min-w-\[224px\]/)
    assert.match(cells[8] ?? '', /min-w-\[112px\]/)
  })

  test('shows ratio, group, and update time without updater attribution', () => {
    const channel = createChannel()
    const markup = renderView(channel)
    const cells = getTableCells(markup)

    assert.equal(cells.length, 9)
    assert.doesNotMatch(markup, /<th\b[^>]*>更新时间<\/th>/)
    assert.doesNotMatch(markup, /<th\b[^>]*>倍率更新状态<\/th>/)
    assert.doesNotMatch(markup, /<th\b[^>]*>今日成本<\/th>/)
    assert.ok(markup.indexOf('上游余额') < markup.indexOf('成本倍率'))
    assert.ok(
      cells[1]?.includes(
        `更新：${formatTimestampToDate(channel.last_balance_time)}`
      )
    )
    assert.ok(
      cells[2]?.includes(`更新：${formatTimestampToDate(channel.updated_time)}`)
    )
    assert.ok(cells[2]?.includes('上游分组：default'))
    assert.equal(cells[2]?.includes(channel.updated_by_username), false)
  })

  test('places upstream refresh actions before their metric text with compact spacing', () => {
    const channel = createChannel()
    const markup = renderView(channel)
    const cells = getTableCells(markup)
    const headers = getTableHeaders(markup)
    const balanceCell = cells[1] ?? ''
    const ratioCell = cells[2] ?? ''

    assert.ok(
      balanceCell.indexOf('aria-label="更新上游余额"') <
        balanceCell.indexOf('42.5')
    )
    assert.ok(
      ratioCell.indexOf('aria-label="更新上游倍率"') <
        ratioCell.indexOf(formatMonitorRatio(channel.cost_ratio))
    )
    assert.match(balanceCell, /grid-cols-\[24px_max-content\]/)
    assert.match(ratioCell, /grid-cols-\[24px_max-content\]/)
    assert.match(balanceCell, /w-max/)
    assert.match(ratioCell, /w-max/)
    assert.match(balanceCell, /col-start-2/)
    assert.match(ratioCell, /col-start-2/)
    assert.ok(headers[1]?.includes('pl-[34px]'))
    assert.ok(headers[2]?.includes('pl-[34px]'))
  })

  test('uses muted text only when ratio sync is disabled', () => {
    const channel = createChannel()
    assert.ok(channel.upstream)
    const enabledCells = getTableCells(renderView(channel))
    const cells = getTableCells(
      renderView({
        ...channel,
        conversion_factor: 0.5,
        upstream: {
          ...channel.upstream,
          ratio_sync_enabled: false,
        },
      })
    )

    assert.equal(cells[2]?.includes('换算'), false)
    assert.equal(cells[2]?.includes('倍率同步已关闭'), false)
    assert.match(
      enabledCells[2] ?? '',
      /class="font-mono text-base font-semibold"/
    )
    assert.match(
      cells[2] ?? '',
      /class="font-mono text-base font-semibold text-muted-foreground"/
    )
    assert.ok(cells[2]?.includes('上游分组：default'))
  })

  test('shows complete cell values and preserves their hover details', () => {
    const channel = createChannel()
    assert.ok(channel.upstream)
    const longChannelName = '这是一个用于验证省略展示的特别长渠道名称'
    const longUpstreamGroup = '这是一个用于验证省略展示的特别长上游分组名称'
    const longGroup = '这是一个用于验证省略展示的特别长关联分组名称'
    const cells = getTableCells(
      renderView({
        ...channel,
        name: longChannelName,
        groups: [longGroup],
        last_fetch_status: 'failed',
        last_fetch_error: 'Sub2API 当前账号不可见分组',
        consecutive_failures: 942,
        upstream: {
          ...channel.upstream,
          group: longUpstreamGroup,
        },
      })
    )
    const balanceTimestamp = formatTimestampToDate(channel.last_balance_time)
    const ratioTimestamp = formatTimestampToDate(channel.updated_time)

    assert.equal(cells.length, 9)
    assert.ok(cells[0]?.includes(`title="${longChannelName}"`))
    assert.ok(cells[1]?.includes(`title="更新：${balanceTimestamp}"`))
    assert.ok(cells[2]?.includes(`title="更新：${ratioTimestamp}"`))
    assert.ok(cells[2]?.includes('更新失败'))
    assert.ok(cells[2]?.includes('title="Sub2API 当前账号不可见分组"'))
    assert.ok(cells[2]?.includes(`title="上游分组：${longUpstreamGroup}"`))
    assert.ok(cells[3]?.includes(`title="${longGroup}"`))
    assert.doesNotMatch(cells[0] ?? '', /truncate/)
    assert.doesNotMatch(cells[1] ?? '', /truncate/)
    assert.ok(
      cells[2]?.includes(
        `whitespace-nowrap" title="上游分组：${longUpstreamGroup}`
      )
    )
    assert.doesNotMatch(cells[3] ?? '', /truncate/)
  })

  test('stacks related groups and orders them from lowest ratio to highest', () => {
    const cells = getTableCells(
      renderView(
        createChannel({ groups: ['premium', 'default', 'basic'] }),
        { premium: 2, default: 1, basic: 0.5 },
        { premium: 1, default: 1, basic: 1 }
      )
    )
    const groupCell = cells[3] ?? ''
    const basicIndex = groupCell.indexOf('title="basic"')
    const defaultIndex = groupCell.indexOf('title="default"')
    const premiumIndex = groupCell.indexOf('title="premium"')

    assert.match(groupCell, /flex-col/)
    assert.ok(basicIndex >= 0)
    assert.ok(basicIndex < defaultIndex)
    assert.ok(defaultIndex < premiumIndex)
  })

  test('does not show update metadata before either metric has been updated', () => {
    const markup = renderView(
      createChannel({
        updated_time: 0,
        updated_by_username: '',
        last_balance_time: 0,
      })
    )
    const cells = getTableCells(markup)

    assert.equal(cells[1]?.includes('更新：'), false)
    assert.equal(cells[2]?.includes('更新：'), false)
  })

  test('places the cost amount between upstream balance and update time without a prefix', () => {
    const channel = createChannel()
    const cells = getTableCells(renderView(channel))
    const balanceCell = cells[1] ?? ''

    const costText = formatChannelMonitorCost(1.23456)

    assert.doesNotMatch(balanceCell, />\s*今日成本\s*</)
    assert.ok(balanceCell.indexOf('42.5') < balanceCell.indexOf(costText))
    assert.ok(
      balanceCell.indexOf(costText) <
        balanceCell.indexOf(
          `更新：${formatTimestampToDate(channel.last_balance_time)}`
        )
    )
    assert.ok(balanceCell.includes(costText))
    assert.equal(balanceCell.includes('不完整'), false)
    assert.match(balanceCell, /<button\b/)
    assert.ok(balanceCell.includes('查看渠道 测试渠道 的今日已结算成本详情'))
  })

  test('shows an explicit state when cost conversion is not configured', () => {
    const cells = getTableCells(
      renderView(createChannel({ today_cost_configured: false }))
    )

    assert.doesNotMatch(cells[1] ?? '', />\s*今日成本\s*</)
    assert.ok(cells[1]?.includes('未配置'))
    assert.match(cells[1] ?? '', /<button\b/)
    assert.ok(cells[1]?.includes('查看渠道 测试渠道 的今日已结算成本详情'))
  })

  test('shows the low-balance warning badge immediately after the balance', () => {
    const channel = createChannel()
    assert.ok(channel.upstream)
    const cells = getTableCells(
      renderView(
        createChannel({
          upstream_balance: 4.5,
          upstream: {
            ...channel.upstream,
            balance_warning_threshold: 5,
          },
        })
      )
    )
    const balanceCell = cells[1] ?? ''

    assert.match(balanceCell, /4\.5[\s\S]*data-slot="badge"[\s\S]*低于预警值/)
  })

  test('keeps zero visible and exposes unresolved upstream attempts', () => {
    const cells = getTableCells(
      renderView(
        createChannel({
          today_cost_cny: 0,
          today_cost_complete: false,
          today_cost_unresolved_count: 2,
        })
      )
    )

    assert.ok(cells[1]?.includes(formatChannelMonitorCost(0)))
    assert.ok(cells[1]?.includes('未解析 2'))
    assert.ok(cells[1]?.includes('当前金额不包含 2 次未解析的上游请求尝试'))
    assert.ok(
      cells[1]?.includes(
        '查看渠道 测试渠道 的今日已结算成本详情，另有 2 次成本未解析'
      )
    )
  })

  test('配置渠道限额时，并发和 RPM 分别显示当前用量与上限', () => {
    const cells = getTableCells(
      renderView(
        createChannel({
          concurrency_limit: 8,
          rpm_limit: 60,
          concurrency_active: 3,
          current_rpm: 42,
        })
      )
    )

    expect(cells[6]).toMatch(/当前并发：3 \/ 8[\s\S]*当前 RPM：42 \/ 60/)
    expect(cells[6]).not.toContain('RPM 限制：')
  })

  test('加入共享组时，仅显示一份渠道 RPM 并保留组用量', () => {
    const markup = renderView(
      createChannel({ concurrency_active: 2, current_rpm: 12, rpm_limit: 60 }),
      {},
      {},
      new Map(),
      [],
      [
        {
          id: 1,
          name: '共享上游',
          revision: 1,
          enabled: true,
          updated_at: 0,
          concurrency_limit: 10,
          rpm_limit: 300,
          tiers: [{ priority: 100, reserved_concurrency: 3, reserved_rpm: 90 }],
          members: [{ channel_id: 7, priority: 100 }],
          channel_usage: { 7: { active: 2, current_rpm: 12 } },
          runtime: { active: 6, rpm: 80, waiting: 0 },
        },
      ]
    )
    expect(markup).toContain('当前并发：2 / 不限')
    expect(markup).toContain('当前 RPM：12 / 60')
    expect(markup.match(/当前 RPM：/g)).toHaveLength(1)
    expect(markup).not.toContain('消费日志请求数')
    expect(markup).not.toContain('渠道限流 RPM')
    expect(markup).toContain('共享上游 · 优先级 100')
    expect(markup).toContain('组并发：6 / 10')
    expect(markup).toContain('组 RPM：80 / 300')
  })

  test('shows cache utilization on the third line of the success rate cell', () => {
    const successByChannel = new Map<number, ChannelMonitorSuccessSummary>([
      [
        7,
        {
          actual_success_count: 9,
          actual_failure_count: 1,
          actual_sample_count: 10,
          actual_success_rate: 0.9,
          final_success_count: 9,
          final_failure_count: 1,
          final_sample_count: 10,
          final_success_rate: 0.9,
          cache_hit_count: 1,
          cache_sample_count: 2,
          cache_hit_rate: 0.5,
          cache_read_tokens: 50,
          input_tokens: 100,
          cache_utilization_rate: 0.5,
        },
      ],
    ])
    const cells = getTableCells(
      renderView(
        createChannel(),
        { default: 1 },
        { default: 1 },
        successByChannel
      )
    )
    const successCell = cells[5] ?? ''

    assert.match(successCell, /90%[\s\S]*9 \/ 10 次[\s\S]*缓存利用率[\s\S]*50%/)
    assert.ok(successCell.includes('缓存读取 50 / 输入 100 tokens'))
  })

  test('shows unlimited concurrency, its current count, and exposes the edit action', () => {
    const markup = renderView(
      createChannel({ concurrency_limit: 0, concurrency_active: 4 })
    )
    const cells = getTableCells(markup)

    expect(cells[6]).toContain('当前并发：4 / 不限')
    expect(cells[6]).toContain('当前 RPM：0 / 不限')
    assert.ok(markup.includes('aria-label="设置并发限制"'))
  })

  test('places group-model smart scheduling after the concurrency column', () => {
    const markup = renderView(
      createChannel(),
      { default: 1 },
      { default: 1 },
      new Map(),
      [createSmartScheduleRoute()]
    )
    const headers = getTableHeaders(markup)
    const cells = getTableCells(markup)
    const smartScheduleCell = cells[7] ?? ''

    assert.equal(cells.length, 9)
    expect(headers[6]).toContain('并发 / RPM')
    assert.ok(headers[7]?.includes('智能调度'))
    assert.match(smartScheduleCell, /优先级[\s\S]*80[\s\S]*权重[\s\S]*60/)
    assert.equal(smartScheduleCell.includes('路由参与'), false)
    assert.equal(smartScheduleCell.includes('预计'), false)
    assert.equal(smartScheduleCell.includes('default / test-model'), false)
    assert.equal(smartScheduleCell.includes('智能调度详情'), false)
  })

  test('disables every channel participation switch while an update is pending', async () => {
    const primaryChannel = createChannel({ id: 7, name: '主渠道' })
    const standbyChannel = createChannel({ id: 8, name: '备用渠道' })
    const primaryRoute = {
      ...createSmartScheduleRoute(),
      channel_name: primaryChannel.name,
    }
    const standbyRoute = {
      ...createSmartScheduleRoute(),
      channel_id: standbyChannel.id,
      channel_name: standbyChannel.name,
      state: {
        ...createSmartScheduleRoute().state,
        id: 2,
        channel_id: standbyChannel.id,
      },
    }
    const routesByChannel = new Map([
      [primaryChannel.id, [primaryRoute]],
      [standbyChannel.id, [standbyRoute]],
    ])
    const updates: Array<{ channelId: number; excluded: boolean }> = []
    const container = document.createElement('div')
    document.body.append(container)
    const root = createRoot(container)

    const renderChannelView = (pending: boolean) => (
      <I18nextProvider i18n={testI18n}>
        <ChannelMonitorChannelView
          channels={[primaryChannel, standbyChannel]}
          groupRatios={{ default: 1 }}
          groupCoefficients={{ default: 1 }}
          performanceByChannel={new Map()}
          successByChannel={new Map()}
          successMetricsAvailable={false}
          performanceRangeLabel='24 小时'
          performanceLoading={false}
          performanceError={false}
          smartScheduleRoutesByChannel={routesByChannel}
          smartScheduleSelectedGroupModel={{
            group: 'default',
            model: 'test-model',
          }}
          smartScheduleUpdatePending={pending}
          onUpdateSmartSchedule={(channelId, excluded) =>
            updates.push({ channelId, excluded })
          }
          onFetchUpstreamBalance={noop}
          onFetchUpstreamRatio={noop}
          onToggleStatus={noop}
          onTestConnection={noop}
          onEditConcurrency={noop}
          onEditGroups={noop}
          onConfigureUpstream={noop}
          onViewHistory={noop}
          onOpenCostHistory={noop}
          onOpenSuccessDetail={noop}
          onOpenPerformanceDetail={noop}
          fetchingBalanceChannelId={null}
          fetchingRatioChannelId={null}
          updatingStatusChannelId={null}
        />
      </I18nextProvider>
    )

    await act(async () => {
      root.render(renderChannelView(false))
    })

    const primarySwitch = container.querySelector<HTMLElement>(
      '[aria-label="取消 主渠道 全部路由的智能调度参与"]'
    )
    const standbySwitch = container.querySelector<HTMLElement>(
      '[aria-label="取消 备用渠道 全部路由的智能调度参与"]'
    )
    assert.ok(primarySwitch)
    assert.ok(standbySwitch)
    assert.equal(primarySwitch.hasAttribute('data-disabled'), false)
    assert.equal(standbySwitch.hasAttribute('data-disabled'), false)

    await act(async () => {
      standbySwitch.click()
    })
    assert.deepEqual(updates, [
      { channelId: standbyChannel.id, excluded: true },
    ])

    await act(async () => {
      root.render(renderChannelView(true))
    })
    assert.equal(primarySwitch.hasAttribute('data-disabled'), true)
    assert.equal(standbySwitch.hasAttribute('data-disabled'), true)

    await act(async () => {
      primarySwitch.click()
    })
    assert.deepEqual(updates, [
      { channelId: standbyChannel.id, excluded: true },
    ])

    await act(async () => root.unmount())
    container.remove()
  })

  test('keeps manual upstream ratio editing out of the operation column', () => {
    const cells = getTableCells(renderView(createChannel()))
    const operationCell = cells[8] ?? ''

    assert.equal(operationCell.includes('aria-label="修改渠道倍率"'), false)
    assert.equal(operationCell.includes('aria-label="记录渠道倍率"'), false)
  })

  test('uses the standard channel status action icons and semantic colors', () => {
    const enabledOperationCell =
      getTableCells(renderView(createChannel()))[8] ?? ''
    const disabledOperationCell =
      getTableCells(renderView(createChannel({ status: 2 })))[8] ?? ''

    assert.match(
      enabledOperationCell,
      /aria-label="禁用渠道"[\s\S]*text-destructive hover:text-destructive/
    )
    assert.match(enabledOperationCell, /lucide-power-off size-4/)
    assert.match(
      disabledOperationCell,
      /aria-label="启用渠道"[\s\S]*text-success hover:text-success/
    )
    assert.match(disabledOperationCell, /lucide-power size-4/)
  })

  test('exposes the system disable reason from the status badge', () => {
    const markup = renderView(
      createChannel({
        status: 3,
        status_reason: '渠道监控：上游倍率或余额更新失败',
      })
    )

    assert.ok(markup.includes('系统禁用'))
    assert.ok(
      markup.includes(
        'aria-label="系统禁用，原因：渠道监控：上游倍率或余额更新失败"'
      )
    )
    assert.ok(markup.includes('tabindex="0"'))
  })
})
