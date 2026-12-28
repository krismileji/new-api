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

import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ReactElement } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { toast } from 'sonner'
import { describe, expect, test, vi } from 'vitest'

import { CHANNEL_STATUS } from '@/features/channels/constants'
import { api } from '@/lib/api'
import { formatTimestampToDate } from '@/lib/format'

import {
  CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_TEMPLATE,
  channelMonitorSmartScheduleGroupPoliciesToApi,
  createChannelMonitorSmartScheduleGroupPolicy,
} from '../../lib/smart-schedule-group-policy'
import { sortChannelMonitorItems } from '../../lib/sort'
import type {
  ChannelMonitorItem,
  ChannelMonitorSmartScheduleGroupPolicy,
  ChannelMonitorSmartScheduleRoute,
  ChannelMonitorSmartScheduleRouteResult,
  ChannelMonitorSmartScheduleScoreDetails,
} from '../../types'
import { ChannelMonitorSmartScheduleBoard } from '../channel-monitor-smart-schedule-board'

const noop = () => {}

const ADAPTIVE_SAMPLING_POLICY = {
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
} as const

function createChannel(
  id: number,
  name: string,
  costRatio: number,
  remark: string
): ChannelMonitorItem {
  return {
    id,
    name,
    type: 1,
    status: 1,
    status_reason: '',
    priority: 100,
    weight: 100,
    base_url: 'https://example.com',
    models: 'model-fast',
    test_model: 'model-fast',
    groups: ['vip'],
    ratio: costRatio,
    previous_ratio: costRatio,
    cost_ratio: costRatio,
    previous_cost_ratio: costRatio,
    conversion_factor: 1,
    remark,
    channel_remark: remark,
    updated_time: 1_752_777_845,
    updated_by: 1,
    updated_by_username: '系统自动更新',
    last_fetch_status: 'succeeded',
    last_fetch_error: '',
    last_fetch_time: 1_752_777_845,
    consecutive_failures: 0,
    upstream_balance: 100,
    last_balance_time: 1_752_777_845,
    last_balance_error: '',
    today_cost_cny: 0,
    today_cost_configured: false,
    today_cost_complete: true,
    today_cost_unresolved_count: 0,
    concurrency_limit: 0,
    concurrency_active: 0,
    current_rpm: 0,
    upstream: null,
  }
}

function createRoute(
  channelId: number,
  overrides: Partial<ChannelMonitorSmartScheduleRoute> = {}
): ChannelMonitorSmartScheduleRoute {
  const group = overrides.group ?? 'vip'
  const model = overrides.model ?? 'model-fast'
  return {
    channel_id: channelId,
    channel_name: `渠道 ${channelId}`,
    channel_status: 1,
    channel_priority: 100,
    channel_weight: 100,
    group,
    model,
    enabled: true,
    priority: 100,
    weight: 100,
    current_window_score: 0.75,
    shared_samples: {
      id: 0,
      channel_id: channelId,
      model,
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
    ...overrides,
    state: {
      id: channelId,
      channel_id: channelId,
      group,
      model,
      participation_set: true,
      excluded: false,
      last_schedule_status: 'succeeded',
      last_schedule_error: '',
      last_schedule_score: 0.9,
      last_schedule_priority: overrides.priority ?? 100,
      last_schedule_weight: overrides.weight ?? 100,
      last_schedule_time: 1_752_777_845,
      stability_state: '',
      stability_until: 0,
      stability_since: 0,
      stability_saved_priority: 0,
      stability_saved_weight: 0,
      runtime_protection_until: 0,
      base_rank: 1,
      base_priority: overrides.priority ?? 100,
      base_weight: overrides.weight ?? 100,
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
      ...overrides.state,
    },
  }
}

function createResult(): ChannelMonitorSmartScheduleRouteResult {
  return {
    generated_at: 1_752_777_845,
    route_snapshot: {
      available: true,
      revision: 7,
      generated_at: 1_752_777_845,
      source_watermark: 7,
      snapshot_age_seconds: 0,
      max_age_seconds: 300,
      redis_backed: true,
      dirty: false,
      stale: false,
      degraded: false,
      protection_mode: false,
      last_redis_success_at: 1_752_777_845,
      last_redis_failure_at: 0,
    },
    data_cutoff_at: 1_752_777_840,
    processed_at: 1_752_777_845,
    event_watermark: 42,
    queue_depth: 6,
    realtime_degraded: true,
    performance_window_minutes: 60,
    stability_window_minutes: 120,
    sample_scope: 'channel_model',
    enabled: true,
    metric_coverage: {
      aggregation_enabled: true,
      aggregated_from: 1_752_770_400,
      aggregated_through: 1_752_777_840,
      performance_window_start: 1_752_774_240,
      stability_window_start: 1_752_770_640,
      performance_window_complete: true,
      stability_window_complete: true,
      configured_retention_days: 120,
      required_retention_minutes: 120,
      configured_retention_sufficient: true,
      realtime_retention_minutes: 120,
      realtime_sample_limit: 20_000,
      sample_limit_truncated: false,
      sample_limit_cutoff_at: 0,
    },
    routes: [
      createRoute(1, {
        channel_name: '高速渠道',
        weight: 75,
        shared_samples: {
          id: 1,
          channel_id: 1,
          model: 'model-fast',
          window_start: 1_752_700_000,
          observation_since: 0,
          recovery_success_count: 0,
          recovery_success_at: 0,
          last_time: 1_752_777_845,
          last_success: true,
          last_error: '',
          sample_count: 5,
          success_count: 5,
          failure_duration_sample_count: 0,
          average_failure_duration_ms: null,
          first_token_sample_count: 5,
          average_first_token_ms: 420,
          tps_sample_count: 5,
          average_tps: 18.5,
        },
      }),
      createRoute(2, {
        channel_name: '恢复中渠道',
        weight: 25,
        state: {
          stability_state: 'degraded',
          stability_since: 1_752_700_000,
          stability_until: 1_752_800_000,
          stability_saved_priority: 100,
          stability_saved_weight: 25,
        } as ChannelMonitorSmartScheduleRoute['state'],
      }),
      createRoute(3, {
        channel_name: '备用渠道',
        priority: 90,
        weight: 100,
      }),
      createRoute(4, {
        channel_name: '未参与渠道',
        priority: 0,
        weight: 0,
        state: {
          excluded: true,
        } as ChannelMonitorSmartScheduleRoute['state'],
      }),
      createRoute(5, {
        channel_name: '默认分组渠道',
        group: 'default',
        model: 'model-standard',
      }),
    ],
    sample_items: [
      {
        channel_id: 1,
        model: 'model-fast',
        performance_window: {
          id: 1,
          channel_id: 1,
          model: 'model-fast',
          window_start: 1_752_700_000,
          observation_since: 0,
          recovery_success_count: 0,
          recovery_success_at: 0,
          last_time: 1_752_777_845,
          last_success: true,
          last_error: '',
          sample_count: 5,
          success_count: 5,
          failure_duration_sample_count: 0,
          average_failure_duration_ms: null,
          first_token_sample_count: 5,
          average_first_token_ms: 420,
          tps_sample_count: 5,
          average_tps: 18.5,
        },
        stability_window: {
          id: 1,
          channel_id: 1,
          model: 'model-fast',
          window_start: 1_752_750_000,
          observation_since: 0,
          recovery_success_count: 0,
          recovery_success_at: 0,
          last_time: 1_752_777_845,
          last_success: true,
          last_error: '',
          sample_count: 2,
          success_count: 2,
          failure_duration_sample_count: 0,
          average_failure_duration_ms: null,
          first_token_sample_count: 2,
          average_first_token_ms: 400,
          tps_sample_count: 2,
          average_tps: 20,
        },
      },
    ],
    business_performance_items: [
      {
        channel_id: 1,
        group: 'vip',
        model: 'model-fast',
        group_count: 2,
        sample_count: 15,
        first_token_sample_count: 13,
        first_token_duration_sample_count: 13,
        tps_sample_count: 11,
        average_first_token_ms: 405,
        first_token_p50_ms: 375,
        first_token_p95_ms: 750,
        winsorized_average_first_token_ms: 400,
        average_tps: 27,
        last_used_time: 1_752_777_800,
      },
    ],
    performance_items: [
      {
        channel_id: 1,
        group: 'vip',
        model: 'model-fast',
        group_count: 2,
        sample_count: 20,
        first_token_sample_count: 18,
        first_token_duration_sample_count: 18,
        tps_sample_count: 16,
        average_first_token_ms: 410,
        first_token_p50_ms: 380,
        first_token_p95_ms: 760,
        winsorized_average_first_token_ms: 405,
        average_tps: 24.5,
        last_used_time: 1_752_777_845,
      },
    ],
    stability_metrics_available: true,
    stability_items: [
      {
        channel_id: 1,
        group: 'vip',
        model: 'model-fast',
        group_count: 2,
        success_count: 24,
        failure_count: 1,
        final_failure_count: 0,
        retry_failure_count: 1,
        sample_count: 25,
        success_rate: 0.96,
        stability_score: 0.98,
        average_retry_failure_duration_ms: 500,
        retry_failure_duration_buckets: [],
        jitter_available: true,
        first_token_p50_ms: 380,
        first_token_p95_ms: 760,
        jitter_threshold_ms: 11_750,
        jitter_sample_count: 18,
        jitter_slow_count: 0,
        jitter_allowed_count: 1,
        jitter_penalty: 0,
      },
    ],
  }
}

test('同一物理渠道和模型在多个分组时，分别使用各组的探测样本窗口', () => {
  const result = createResult()
  const sample = result.sample_items?.[0]
  assert.ok(sample)
  result.sample_items = [
    { ...sample, group: 'vip' },
    {
      ...sample,
      group: 'default',
      stability_window: { ...sample.stability_window, sample_count: 17 },
    },
  ]
  const markup = renderBoard({ result })
  expect(markup).toContain('稳定性评分窗口 25 次，其中测试/探测 2 次')
  expect(markup).not.toContain('其中测试/探测 17 次')
})

test('窗口读取使用精确路由名，兼容旧版缺分组的响应', () => {
  const result = createResult()
  result.routes[0].sample_model = 'model-*'
  result.routes[0].shared_samples = undefined
  expect(renderBoard({ result })).toContain(
    '稳定性评分窗口 25 次，其中测试/探测 2 次'
  )
})

test('路由快照不可用时隐藏全部预计占比', () => {
  const result = createResult()
  result.route_snapshot = undefined
  const markup = renderBoard({ result })
  assert.ok(markup.includes('路由快照不可用'))
  assert.ok(markup.includes('预计占比未知'))
  assert.equal(markup.includes('100.0%'), false)
  expect(markup).not.toContain('实际主渠道')
  expect(markup).not.toContain('实际最高层')
  expect(markup).toContain('路由状态未知')
  expect(markup).not.toContain('>不可调度<')
})

test('路由过期时模型、表格、卡片与详情不再显示上一次生效的路由结论', async () => {
  const user = userEvent.setup()
  const result = createResult()
  assert.ok(result.route_snapshot)
  result.route_snapshot.stale = true
  const route = result.routes[0]
  route.effective_priority = 313
  route.effective_weight = 888
  render(createBoardElement({ result }))

  expect(screen.getByRole('button', { name: /^model-fast/ })).toHaveTextContent(
    '可调度 未知'
  )
  expect(screen.queryByLabelText('当前调度状态')).not.toBeInTheDocument()
  for (const list of [
    screen.getByRole('table'),
    screen.getAllByRole('article')[0],
  ]) {
    expect(list).not.toHaveTextContent('P313')
    expect(list).not.toHaveTextContent('W888')
    expect(list).toHaveTextContent('路由状态未知')
  }
  await user.click(
    screen.getAllByRole('button', { name: '查看 高速渠道 的调度详情' })[0]
  )
  const summary = await screen.findByRole('region', { name: '渠道调度摘要' })
  expect(summary).not.toHaveTextContent('P313')
  expect(summary).toHaveTextContent('最近调度得分90.0 分')
  const decision = screen.getByRole('region', { name: '调度池决策结果' })
  expect(decision).toHaveTextContent('路由状态未知')
  expect(decision).not.toHaveTextContent('当前无需切换')
})

test('最新窗口高风险时列表和详情使用相同的健康状态、压力和错误率，统计失败时仅保留历史快照', async () => {
  const user = userEvent.setup()
  const result = createResult()
  const route = result.routes[0]
  route.state.adaptive_health_state = 'healthy'
  route.state.adaptive_health_pressure = 0
  route.state.adaptive_health_sample_count = 12
  const latest = {
    health: {
      state: 'high_risk',
      evidence: true,
      pressure: 0.87,
      error_request_percent: 100,
      first_token_warning_request_percent: 0,
      risk_request_percent: 100,
      healthy_request_percent: 0,
    },
    decision: { raw_winner_channel_id: 1 },
    inputs: { first_token_ms: {}, stability: { sample_count: 3 } },
    stability: { configured_weight_percent: 0 },
    components: { cost_ratio: {}, first_token_ms: {}, tps: {} },
    cohort: {},
    business_score: 0.75,
    final_score: 0.75,
  } as ChannelMonitorSmartScheduleScoreDetails
  route.current_window_score_details = latest
  route.state.last_schedule_score_details = {
    ...latest,
    health: {
      ...latest.health,
      state: 'healthy',
      pressure: 0,
      error_request_percent: 0,
      healthy_request_percent: 100,
    },
  }
  const view = render(createBoardElement({ result }))
  expect(screen.getByRole('table')).toHaveTextContent('软健康 高风险')
  expect(screen.getAllByRole('article')[0]).toHaveTextContent('软健康 高风险')
  await user.click(
    screen.getAllByRole('button', { name: '查看 高速渠道 的调度详情' })[0]
  )
  const summary = await screen.findByRole('region', { name: '渠道调度摘要' })
  expect(summary).toHaveTextContent('高风险 / 压力 87.0%')
  expect(summary).toHaveTextContent('错误 100.0%')

  const failed = createResult()
  failed.metrics_error = '实时请求统计暂不可用'
  failed.performance_items = []
  failed.stability_items = []
  failed.routes[0].state = route.state
  view.rerender(createBoardElement({ result: failed }))
  expect(summary).toHaveTextContent('窗口统计暂不可用')
  expect(summary).not.toHaveTextContent('错误 0.0%')
  expect(screen.getByText('最近一次实际调度快照')).toBeVisible()
  expect(view.container).toHaveTextContent('窗口统计暂不可用')
  expect(view.container).not.toHaveTextContent('窗口内暂无样本')
  expect(view.container).not.toHaveTextContent('软健康 健康')
})

test('部分路由统计不可用时，标记对应窗口并保留同池其他渠道的统计', async () => {
  const result = createResult()
  result.routes[2].metrics_unavailable = true
  result.routes[2].current_window_score = null
  result.routes[0].recent_traffic = {
    first_count: 8,
    retry_count: 2,
    complete: true,
    last_request_at: 1_752_777_810,
  }
  render(createBoardElement({ result }))
  expect(screen.getByText(/部分路由窗口统计暂不可用/)).toBeVisible()
  const affected = screen.getByRole('row', { name: /备用渠道/ })
  expect(affected).toHaveTextContent('窗口统计暂不可用')
  expect(affected).not.toHaveTextContent('窗口内暂无样本')
  const healthy = screen.getByRole('row', { name: /高速渠道/ })
  expect(healthy).toHaveTextContent('性能 20 次')
  expect(healthy).toHaveTextContent('首次 8 次 · 重试 2 次')
  expect(screen.getByText('统计不完整，仅展示已记录的次数')).toBeVisible()
  const user = userEvent.setup()
  await user.click(
    within(affected).getByRole('button', { name: '查看 备用渠道 的调度详情' })
  )
  const summary = await screen.findByRole('region', { name: '渠道调度摘要' })
  expect(summary).toHaveTextContent('窗口统计暂不可用')
  expect(
    screen.queryByLabelText('渠道与模型共享窗口数据')
  ).not.toBeInTheDocument()
})

test('调度详情打开时，新一轮查询会更新最近业务请求时间', async () => {
  const user = userEvent.setup()
  const result = createResult()
  const traffic = {
    first_count: 1,
    retry_count: 0,
    complete: true,
    last_request_at: 1_752_777_810,
  }
  result.routes[0].recent_traffic = traffic
  const view = render(createBoardElement({ result }))
  const actions = screen.getAllByRole('button', {
    name: '查看 高速渠道 的调度详情',
  })
  await user.click(actions[0])
  const summary = await screen.findByRole('region', { name: '渠道调度摘要' })
  expect(summary).toHaveTextContent(
    `最近业务请求 ${formatTimestampToDate(traffic.last_request_at)}`
  )
  const refreshed = createResult()
  refreshed.routes[0].recent_traffic = {
    ...traffic,
    retry_count: 1,
    last_request_at: 1_752_777_840,
  }
  view.rerender(createBoardElement({ result: refreshed }))
  expect(summary).toHaveTextContent(
    `最近业务请求 ${formatTimestampToDate(1_752_777_840)}`
  )
})

test('全降级托底展示真实状态、可调度数与首次请求占比，恢复后清除托底标识', () => {
  const result = createResult()
  result.routes = [
    createRoute(1, { channel_name: '托底渠道', priority: 0, weight: 0 }),
    createRoute(2, { channel_name: '其他降级渠道', priority: 0, weight: 0 }),
  ]
  for (const route of result.routes) {
    route.state.stability_state = 'degraded'
    route.state.temporary_traffic_kind = ''
  }
  result.routes[0].degraded_fallback = true
  const markup = renderBoard({ result })
  expect(markup).toContain('稳定性降级 · 托底中')
  expect(markup).toContain('当前托底渠道')
  expect(markup).toContain('池内首次请求 · 降级托底')
  expect(markup).toContain('可调度 1/2')
  expect(markup).toContain('100.0%')
  expect(markup).not.toContain('当前没有流入渠道')
  expect(markup).toContain('失败重试、模型匹配和请求限制可能改变实际流量')

  result.routes[0].degraded_fallback = false
  result.routes[1].state.stability_state = ''
  const recovered = renderBoard({ result })
  expect(recovered).not.toContain('托底中')
  expect(recovered).toContain('100.0%')

  result.routes[0].degraded_fallback = true
  result.routes[1].state.stability_state = 'degraded'
  result.route_snapshot = undefined
  const unavailable = renderBoard({ result })
  expect(unavailable).toContain('预计占比未知')
  expect(unavailable).not.toContain('托底中')
  expect(unavailable).not.toContain('100.0%')
})

test('逻辑组托底显示组身份，不把零权重代表成员显示为当前托底渠道', () => {
  const result = createResult()
  result.routes = [
    createRoute(1, { channel_name: '零权重成员', priority: 0, weight: 0 }),
    createRoute(2, { channel_name: '承接成员', priority: 0, weight: 0 }),
  ]
  for (const route of result.routes) {
    route.state.stability_state = 'degraded'
    route.state.temporary_traffic_kind = ''
    route.logical_channel_id = 99
    route.routing_candidate_channel_id = 1
    route.logical_member_ids = [1, 2]
    route.logical_member_weights = [0, 3]
  }
  result.routes[1].degraded_fallback = true
  const container = document.createElement('div')
  container.innerHTML = renderBoard({ result })
  const decision = within(container).getByLabelText('调度池决策结果')
  expect(decision.textContent).toContain('当前托底渠道逻辑组 #99')
  expect(decision.textContent).not.toContain('零权重成员')
  expect(container.textContent).toContain('承接成员')
  expect(container.textContent).toContain('100.0%')
})

test('页面刚刷新但近期没有请求时，不把路由标记为过期', () => {
  const result = createResult()
  result.generated_at = Date.now() / 1000
  result.data_cutoff_at = result.generated_at - 7200
  const markup = renderBoard({ result })
  assert.equal(markup.includes('调度数据可能已过期'), false)
  assert.equal(markup.includes('手动快照可能已过期'), false)
})

function renderBoard(
  options: {
    result?: ChannelMonitorSmartScheduleRouteResult
    groupRatios?: Readonly<Record<string, number>>
    groupOrder?: readonly string[]
    channels?: ChannelMonitorItem[]
    groupPolicies?: ChannelMonitorSmartScheduleGroupPolicy[]
    selection?: { group: string; model: string }
    isError?: boolean
  } = {}
) {
  return renderToStaticMarkup(createBoardElement(options))
}

function createBoardElement(options: {
  controlRevision?: string
  onActionComplete?: () => Promise<void>
  result?: ChannelMonitorSmartScheduleRouteResult
  groupRatios?: Readonly<Record<string, number>>
  groupOrder?: readonly string[]
  channels?: ChannelMonitorItem[]
  groupPolicies?: ChannelMonitorSmartScheduleGroupPolicy[]
  selection?: { group: string; model: string }
  isError?: boolean
}): ReactElement {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  return (
    <QueryClientProvider client={queryClient}>
      <ChannelMonitorSmartScheduleBoard
        active
        controlRevision={options.controlRevision ?? 'revision-1'}
        result={options.result ?? createResult()}
        channels={
          options.channels ?? [
            createChannel(1, '高速渠道', 0.8, '主线路'),
            createChannel(2, '恢复中渠道', 1.1, '备用供应商'),
            createChannel(3, '备用渠道', 1.2, '低频备用'),
            createChannel(4, '未参与渠道', 1.3, '手动暂停'),
            createChannel(5, '默认分组渠道', 1, '默认线路'),
          ]
        }
        groupPolicies={
          options.groupPolicies ?? [
            {
              ...ADAPTIVE_SAMPLING_POLICY,
              group: 'vip',
              strategy: 'smart',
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
              model_order: [],
              min_samples: 5,
              recovery_stability_score: 95,
              fast_failure_penalty_percent: 40,
              fast_failure_seconds: 1,
              slow_failure_seconds: 10,
              cooldown_minutes: 30,
              sample_mode: 'traffic',
              sampling_order: 'priority_weight',
              exploration_traffic_percent: 3,
              exploration_max_prompt_tokens: 50_000,
              probe_interval_minutes: 10,
            },
            {
              ...ADAPTIVE_SAMPLING_POLICY,
              group: 'default',
              strategy: 'ratio',
              stability_enabled: false,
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
              apply_mode: 'weight',
              adaptive_sampling_enabled: false,
              models: ['model-standard'],
              model_order: [],
              min_samples: 5,
              recovery_stability_score: 95,
              fast_failure_penalty_percent: 40,
              fast_failure_seconds: 1,
              slow_failure_seconds: 10,
              cooldown_minutes: 30,
              sample_mode: 'probe',
              sampling_order: 'ratio',
              exploration_traffic_percent: 3,
              exploration_max_prompt_tokens: 50_000,
              probe_interval_minutes: 15,
            },
          ]
        }
        groupRatios={options.groupRatios ?? { default: 1, vip: 0.5 }}
        groupOrder={options.groupOrder ?? ['vip', 'default']}
        isLoading={false}
        isError={options.isError ?? false}
        onOpenHistory={noop}
        onOpenSettings={noop}
        onActionComplete={options.onActionComplete ?? (async () => {})}
        selection={options.selection}
      />
    </QueryClientProvider>
  )
}

test('从已有固定主渠道追加备用，保持顺序并带原设置版本保存当前模型', async () => {
  const user = userEvent.setup()
  const result = createResult()
  result.routes[0].state.manual_primary_until = 2 ** 52
  const put = vi.spyOn(api, 'put').mockResolvedValue({
    data: { success: true, data: {} },
  })
  try {
    render(createBoardElement({ result }))
    const buttons = screen.getAllByRole('button', {
      name: '设置 备用渠道 的固定顺序',
    })
    expect(buttons).toHaveLength(2)
    for (const button of buttons) {
      expect(button).toHaveAttribute('title', '设置固定顺序')
    }
    await user.click(buttons[0])
    const dialog = within(screen.getByRole('dialog', { name: '固定渠道顺序' }))
    expect(dialog.getByRole('switch', { name: '恢复后自动回切' })).toBeChecked()
    expect(dialog.getByText(/有效亲和绑定的会话/)).toBeVisible()
    expect(dialog.queryByRole('spinbutton')).not.toBeInTheDocument()
    const order = dialog.getByRole('list', { name: '固定渠道顺序' })
    expect(order.textContent).toMatch(/首选高速渠道.*备 1备用渠道/)
    await user.click(dialog.getByRole('button', { name: '保存当前模型' }))
    await waitFor(() =>
      expect(put).toHaveBeenCalledWith(
        '/api/channel_monitor/settings',
        {
          smart_schedule_control_revision: 'revision-1',
          smart_schedule_group_policies: [
            expect.objectContaining({
              group: 'vip',
              model_fixed_orders: {
                'model-fast': { mode: 'manual', channel_ids: [1, 3] },
              },
            }),
            expect.objectContaining({
              group: 'default',
              stability_enabled: false,
            }),
          ],
        },
        expect.any(Object)
      )
    )
  } finally {
    put.mockRestore()
  }
})

test('从另一模型打开已在分组顺序中的逻辑组时保留继承', async () => {
  const user = userEvent.setup()
  const result = createResult()
  const [policy] = channelMonitorSmartScheduleGroupPoliciesToApi([
    createChannelMonitorSmartScheduleGroupPolicy(
      'vip',
      CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_TEMPLATE
    ),
  ])
  policy.fixed_order = { mode: 'manual', channel_ids: [1] }
  result.routes = [
    createRoute(1, { model: 'model-a', logical_channel_id: 18 }),
    createRoute(2, {
      model: 'model-b',
      logical_channel_id: 18,
      fixed_order: {
        rank: 1,
        active: true,
        next: false,
        eligible: true,
        reason: '当前主渠道',
      },
    }),
  ]
  render(
    createBoardElement({
      result,
      groupPolicies: [policy],
      selection: { group: 'vip', model: 'model-b' },
    })
  )
  await user.click(
    within(screen.getByRole('table')).getByRole('button', {
      name: '编辑 渠道 2 的固定顺序',
    })
  )
  const dialog = within(screen.getByRole('dialog', { name: '固定渠道顺序' }))
  expect(dialog.getByText(/继承分组顺序/)).toBeVisible()
  expect(dialog.getByRole('button', { name: '保存当前模型' })).toBeDisabled()
  await user.click(dialog.getByRole('tab', { name: '分组默认' }))
  expect(dialog.getAllByRole('listitem')).toHaveLength(1)
  expect(dialog.getByRole('button', { name: '保存分组默认' })).toBeDisabled()
})

test('暂停的跨模型成员沿用分组顺位，不生成覆盖或重复候选', async () => {
  const user = userEvent.setup()
  const result = createResult()
  const [policy] = channelMonitorSmartScheduleGroupPoliciesToApi([
    createChannelMonitorSmartScheduleGroupPolicy(
      'vip',
      CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_TEMPLATE
    ),
  ])
  policy.fixed_order = { mode: 'manual', channel_ids: [1] }
  result.routes = [
    createRoute(1, { model: 'model-a', logical_channel_id: 18 }),
    createRoute(2, {
      model: 'model-b',
      traffic_paused_until: 4_000_000_000,
      order_logical_channel_id: 18,
      fixed_order: {
        rank: 1,
        rank_channel_id: 1,
        active: false,
        next: false,
        eligible: false,
        reason: '流量已暂停',
      },
    }),
    createRoute(3, { model: 'model-b' }),
  ]
  render(
    createBoardElement({
      result,
      groupPolicies: [policy],
      selection: { group: 'vip', model: 'model-b' },
    })
  )
  await user.click(
    within(screen.getByRole('table')).getByRole('button', {
      name: '编辑 渠道 2 的固定顺序',
    })
  )
  const dialog = within(screen.getByRole('dialog', { name: '固定渠道顺序' }))
  expect(dialog.getByRole('button', { name: '保存当前模型' })).toBeDisabled()
  expect(dialog.getByText(/继承分组顺序/)).toHaveTextContent('逻辑组 #18')
  await user.click(dialog.getByRole('button', { name: '手动固定' }))
  await user.click(dialog.getByRole('combobox', { name: '添加固定渠道' }))
  expect(await screen.findByRole('option', { name: /渠道 3/ })).toBeVisible()
  expect(screen.queryByRole('option', { name: /渠道 2/ })).toBeNull()
})

test('原成员没有路由时，编辑同组成员保留分组继承，切换手动后不能重复添加', async () => {
  const user = userEvent.setup()
  const result = createResult()
  const [policy] = channelMonitorSmartScheduleGroupPoliciesToApi([
    createChannelMonitorSmartScheduleGroupPolicy(
      'vip',
      CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_TEMPLATE
    ),
  ])
  policy.fixed_order = { mode: 'manual', channel_ids: [1] }
  policy.model_fixed_orders = {
    'model-a': { mode: 'manual', channel_ids: [3] },
  }
  result.routes = [
    createRoute(2, {
      model: 'model-b',
      logical_channel_id: 18,
      fixed_order: {
        rank: 1,
        rank_channel_id: 1,
        active: true,
        next: false,
        eligible: true,
        reason: '当前主渠道',
      },
    }),
    createRoute(4, {
      model: 'model-a',
      logical_channel_id: 19,
      fixed_order: {
        rank: 1,
        rank_channel_id: 3,
        active: true,
        next: false,
        eligible: true,
        reason: '当前主渠道',
      },
    }),
    createRoute(4, {
      model: 'model-b',
      logical_channel_id: 19,
      fixed_order: {
        rank: 0,
        active: false,
        next: false,
        eligible: true,
        reason: '名单外备用',
      },
    }),
  ]
  render(
    createBoardElement({
      result,
      groupPolicies: [policy],
      selection: { group: 'vip', model: 'model-b' },
    })
  )
  await user.click(
    within(screen.getByRole('table')).getByRole('button', {
      name: '编辑 渠道 2 的固定顺序',
    })
  )
  const dialog = within(screen.getByRole('dialog', { name: '固定渠道顺序' }))
  expect(dialog.getByRole('button', { name: '保存当前模型' })).toBeDisabled()
  expect(dialog.getByText(/继承分组顺序/)).toHaveTextContent('逻辑组 #18')
  await user.click(dialog.getByRole('button', { name: '手动固定' }))
  await user.click(dialog.getByRole('combobox', { name: '添加固定渠道' }))
  expect(
    await screen.findByRole('option', { name: /逻辑组 #19/ })
  ).toBeVisible()
  expect(screen.queryByRole('option', { name: /逻辑组 #18/ })).toBeNull()
})

test('弹窗编辑期间刷新到新版本时阻止旧草稿保存', async () => {
  const user = userEvent.setup()
  const view = render(createBoardElement({}))
  await user.click(
    screen.getAllByRole('button', { name: '设置 备用渠道 的固定顺序' })[0]
  )
  const save = screen.getByRole('button', { name: '保存当前模型' })
  expect(save).toBeEnabled()
  view.rerender(createBoardElement({ controlRevision: 'revision-2' }))
  expect(screen.getByText(/调度设置已变更/)).toBeVisible()
  expect(save).toBeDisabled()
})

test('键盘调整顺位后保存失败保留草稿，重试时发送调整后的顺序', async () => {
  const user = userEvent.setup()
  const result = createResult()
  result.routes[0].state.manual_primary_until = 2 ** 52
  const put = vi
    .spyOn(api, 'put')
    .mockResolvedValueOnce({
      data: { success: false, message: '暂时无法写入' },
    })
    .mockResolvedValueOnce({ data: { success: true, data: {} } })
  const error = vi.spyOn(toast, 'error')
  try {
    render(createBoardElement({ result }))
    await user.click(
      screen.getAllByRole('button', { name: '设置 备用渠道 的固定顺序' })[0]
    )
    const dialog = within(screen.getByRole('dialog', { name: '固定渠道顺序' }))
    const handle = dialog.getByRole('button', { name: /拖动排序 备用渠道/ })
    handle.focus()
    await user.keyboard('{ArrowUp}')
    const save = dialog.getByRole('button', { name: '保存当前模型' })
    await user.click(save)
    await waitFor(() => expect(error).toHaveBeenCalledWith('暂时无法写入'))
    expect(error).toHaveBeenCalledTimes(1)
    expect(dialog.getAllByRole('listitem')[0]).toHaveTextContent('首选备用渠道')
    await user.click(save)
    await waitFor(() => expect(put).toHaveBeenCalledTimes(2))
    expect(put.mock.calls[1][1]).toMatchObject({
      smart_schedule_control_revision: 'revision-1',
      smart_schedule_group_policies: [
        { model_fixed_orders: { 'model-fast': { channel_ids: [3, 1] } } },
        { group: 'default' },
      ],
    })
  } finally {
    error.mockRestore()
    put.mockRestore()
  }
})

test('固定顺序保存遇到版本冲突时关闭弹窗并重新加载设置', async () => {
  const user = userEvent.setup()
  const refresh = vi.fn(async () => {})
  const put = vi.spyOn(api, 'put').mockRejectedValue({
    isAxiosError: true,
    response: { status: 409, data: { message: '设置已被其他请求修改' } },
  })
  try {
    render(createBoardElement({ onActionComplete: refresh }))
    await user.click(
      screen.getAllByRole('button', { name: '设置 备用渠道 的固定顺序' })[0]
    )
    await user.click(screen.getByRole('button', { name: '保存当前模型' }))
    await waitFor(() => expect(refresh).toHaveBeenCalledTimes(1))
    expect(screen.queryByRole('dialog', { name: '固定渠道顺序' })).toBeNull()
  } finally {
    put.mockRestore()
  }
})

test('取消保存请求时不提示失败，仍可重试', async () => {
  const user = userEvent.setup()
  const put = vi
    .spyOn(api, 'put')
    .mockRejectedValueOnce(new DOMException('操作已取消', 'AbortError'))
    .mockResolvedValueOnce({ data: { success: true, data: {} } })
  const error = vi.spyOn(toast, 'error')
  try {
    render(createBoardElement({}))
    await user.click(
      screen.getAllByRole('button', { name: '设置 备用渠道 的固定顺序' })[0]
    )
    const save = screen.getByRole('button', { name: '保存当前模型' })
    await user.click(save)
    await waitFor(() => expect(put).toHaveBeenCalledTimes(1))
    await waitFor(() => expect(save).toBeEnabled())
    await user.click(save)
    await waitFor(() => expect(put).toHaveBeenCalledTimes(2))
    expect(error).not.toHaveBeenCalled()
  } finally {
    error.mockRestore()
    put.mockRestore()
  }
})

test('缺少分组保护时先说明影响，确认后才能保存单渠道顺序', async () => {
  const user = userEvent.setup()
  const put = vi
    .spyOn(api, 'put')
    .mockResolvedValue({ data: { success: true, data: {} } })
  try {
    render(createBoardElement({ groupOrder: ['default', 'vip'] }))
    await user.click(
      within(screen.getByRole('table')).getByRole('button', {
        name: '设置 默认分组渠道 的固定顺序',
      })
    )
    const save = screen.getByRole('button', { name: '保存当前模型' })
    expect(save).toBeDisabled()
    await user.click(
      screen.getByRole('checkbox', { name: /为整个分组开启稳定性保护/ })
    )
    await user.click(save)
    await waitFor(() =>
      expect(put).toHaveBeenCalledWith(
        '/api/channel_monitor/settings',
        expect.objectContaining({
          smart_schedule_group_policies: [
            expect.objectContaining({ group: 'vip' }),
            expect.objectContaining({
              group: 'default',
              stability_enabled: true,
              immediate_ejection_enabled: true,
              model_fixed_orders: {
                'model-standard': { mode: 'manual', channel_ids: [5] },
              },
            }),
          ],
        }),
        expect.any(Object)
      )
    )
  } finally {
    put.mockRestore()
  }
})

test('使用固定项管理查找并调整分组默认顺序，保持模型例外', async () => {
  const user = userEvent.setup()
  const [policy] = channelMonitorSmartScheduleGroupPoliciesToApi([
    createChannelMonitorSmartScheduleGroupPolicy(
      'vip',
      CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_TEMPLATE
    ),
  ])
  policy.fixed_order = { mode: 'manual', channel_ids: [1, 3] }
  policy.model_fixed_orders = { 'model-fast': { mode: 'auto' } }
  policy.stability_enabled = true
  policy.immediate_ejection_enabled = true
  const put = vi
    .spyOn(api, 'put')
    .mockResolvedValue({ data: { success: true, data: {} } })
  const get = vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: { channel_rules: [], route_primaries: [] } },
  })
  try {
    render(createBoardElement({ groupPolicies: [policy] }))
    await user.click(screen.getByRole('button', { name: '固定项管理' }))
    const search = screen.getByRole('searchbox', { name: '搜索固定项' })
    await user.type(search, '备用')
    expect(screen.getByText('高速渠道 → 备用渠道')).toBeVisible()
    await user.click(
      screen.getByRole('button', { name: '编辑 vip / 分组默认 的固定顺序' })
    )
    await user.click(screen.getByRole('button', { name: /上移 备用渠道/ }))
    await user.click(screen.getByRole('button', { name: '保存分组默认' }))
    await waitFor(() =>
      expect(put).toHaveBeenCalledWith(
        '/api/channel_monitor/settings',
        {
          smart_schedule_control_revision: 'revision-1',
          smart_schedule_group_policies: [
            { ...policy, fixed_order: { mode: 'manual', channel_ids: [3, 1] } },
          ],
        },
        expect.any(Object)
      )
    )
  } finally {
    put.mockRestore()
    get.mockRestore()
  }
})

test('channel fixed scope selects the current group or all groups', async () => {
  const user = userEvent.setup()
  const result = createResult()
  render(createBoardElement({ result }))

  await user.click(
    screen.getAllByRole('button', { name: '设置 高速渠道 的固定顺序' })[0]
  )
  await user.click(
    screen.getByRole('button', { name: '限时或跨分组固定单个渠道' })
  )
  const groupScope = screen.getByRole('radio', {
    name: '固定当前分组的所有模型',
  })
  await user.click(groupScope)
  expect(
    screen.getByRole('heading', { name: '固定 vip 分组全部模型' })
  ).toBeVisible()
  expect(screen.getByText(/后续新增模型/)).toBeVisible()
  expect(groupScope).toHaveAttribute('aria-checked', 'true')
  expect(screen.getByText('允许稳定性降级')).toBeVisible()

  await user.click(
    screen.getByRole('radio', { name: '固定全部分组的所有模型' })
  )
  expect(
    screen.getByRole('heading', { name: '固定全部分组模型' })
  ).toBeVisible()
  expect(screen.getByText('已有单模型固定可以覆盖渠道固定。')).toBeVisible()
})

test('channel fixed scope confirms before clearing stability protection', async () => {
  const originalAdapter = api.defaults.adapter
  const requests: Array<{ data: unknown }> = []
  api.defaults.adapter = async (config) => {
    const request = JSON.parse(String(config.data)) as {
      confirm_stability_override?: boolean
    }
    requests.push({ data: request })
    return {
      data: request.confirm_stability_override
        ? {
            success: true,
            message: '',
            data: {
              channel_id: 1,
              group: 'vip',
              duration_minutes: 60,
              allow_stability_degrade: true,
              manual_primary_until: 1_900_000_000,
              total_routes: 1,
              fixed_routes: 1,
              skipped_routes: 0,
              routing_changed: true,
              task: null,
            },
          }
        : {
            success: false,
            code: 'smart_schedule_channel_primary_stability_confirmation_required',
            message: '有模型路由处于稳定性保护中',
            data: null,
          },
      status: 200,
      statusText: 'OK',
      headers: {},
      config,
    }
  }

  const result = createResult()
  result.routes[0].state.stability_state = 'degraded'
  const user = userEvent.setup()
  try {
    render(createBoardElement({ result }))
    await user.click(
      screen.getAllByRole('button', { name: '设置 高速渠道 的固定顺序' })[0]
    )
    await user.click(
      screen.getByRole('button', { name: '限时或跨分组固定单个渠道' })
    )
    await user.click(
      screen.getByRole('radio', { name: '固定当前分组的所有模型' })
    )
    await user.click(screen.getByRole('button', { name: '固定当前分组' }))

    expect(
      await screen.findByRole('heading', {
        name: '部分模型路由处于稳定性保护中',
      })
    ).toBeVisible()
    expect(screen.getByText(/vip 分组中/)).toBeVisible()
    await user.click(screen.getByRole('button', { name: '解除保护并固定渠道' }))
    await waitFor(() => expect(requests).toHaveLength(2))
  } finally {
    api.defaults.adapter = originalAdapter
  }

  expect(requests[0]?.data).toEqual({
    group: 'vip',
    duration_minutes: 60,
    allow_stability_degrade: true,
  })
  expect(requests[1]?.data).toEqual({
    group: 'vip',
    duration_minutes: 60,
    allow_stability_degrade: true,
    confirm_stability_override: true,
  })
})

describe('channel monitor smart schedule board', () => {
  test('shows schedule metrics and actions without repeating global monitoring', () => {
    const markup = renderBoard()
    const container = document.createElement('div')
    container.innerHTML = markup
    const view = within(container)

    const overview = within(view.getByRole('region', { name: '智能调度概览' }))
    expect(overview.getByRole('heading', { name: '调度概览' })).toBeDefined()
    expect(overview.getByText('已启用')).toBeDefined()
    expect(overview.getByRole('group', { name: '调度池' })).toHaveTextContent(
      '2 个分组'
    )
    expect(overview.getByRole('group', { name: '参与路由' })).toHaveTextContent(
      '4/5'
    )
    expect(
      within(overview.getByRole('group', { name: '当前可调度' })).getByText('3')
    ).toBeDefined()
    expect(
      within(overview.getByRole('group', { name: '最近执行' })).getByText(
        formatTimestampToDate(1_752_777_845)
      )
    ).toBeDefined()
    expect(overview.getByText('路由已生效')).toBeDefined()
    expect(view.queryByRole('group', { name: '运行状态摘要' })).toBeNull()
    expect(view.queryByRole('button', { name: '运行详情' })).toBeNull()
    for (const name of ['数据截至', '处理延迟', '事件待处理', '成本汇总']) {
      expect(overview.queryByRole('group', { name })).toBeNull()
    }
    expect(view.getByRole('region', { name: '当前调度状态' })).toBeDefined()
    expect(view.getByRole('button', { name: '稳定性降级 1' })).toBeDefined()
    expect(view.queryByText('最近调度失败 0')).toBeNull()
    expect(overview.getByRole('button', { name: '智能调度记录' })).toBeDefined()
    expect(overview.getByRole('button', { name: '调度设置' })).toBeDefined()
    expect(overview.getByRole('button', { name: '立即调度' })).toBeEnabled()
    expect(view.getByRole('table')).toBeDefined()
  })

  test.each([{ groupOrder: ['default', 'vip'] }, { groupOrder: [] }])(
    'uses group order $groupOrder with name fallback and preserves the selected pool',
    ({ groupOrder }) => {
      const container = document.createElement('div')
      container.innerHTML = renderBoard({
        groupOrder,
        selection: { group: 'vip', model: 'model-fast' },
      })
      const view = within(container)
      const navigation = within(
        view.getByRole('navigation', { name: '智能调度分组' })
      )
      const buttons = navigation.getAllByRole('button')
      expect(buttons).toHaveLength(2)
      expect(buttons[0]).toHaveAccessibleName(/^default/)
      expect(navigation.getByRole('button', { name: /^vip/ })).toHaveAttribute(
        'aria-pressed',
        'true'
      )
      expect(
        view.getByRole('region', { name: 'model-fast 调度池' })
      ).toBeDefined()
    }
  )

  test('orders group navigation by configured order and shows only the selected model pool', () => {
    const markup = renderBoard()

    assert.ok(markup.indexOf('vip') < markup.indexOf('default'))
    assert.match(markup, /vip[\s\S]*x0\.5[\s\S]*1 池/)
    assert.match(markup, /default[\s\S]*x1[\s\S]*1 池/)
    assert.ok(markup.includes('1. 选择分组'))
    assert.ok(markup.includes('选择模型'))
    assert.ok(markup.includes('· vip'))
    assert.ok(markup.includes('aria-label="vip 分组下的智能调度模型"'))
    assert.ok(markup.includes('model-fast'))
    assert.equal(markup.includes('model-standard'), false)
    assert.equal(markup.includes('测试 vip model-fast 调度池模型'), false)
    assert.ok(markup.includes('实际最高层 P100 · 1 条'))
    assert.ok(markup.includes('评分第一'))
    assert.ok(markup.includes('实际主渠道'))
    assert.ok(markup.includes('基础排名'))
    assert.ok(markup.includes('基础 P / W'))
    assert.ok(markup.includes('当前 P / W'))
    assert.ok(markup.includes('当前采样'))
    assert.ok(markup.includes('采样顺序 基础 P/W'))
    assert.ok(markup.includes('未切换原因'))
    assert.ok(markup.includes('主线路'))
    assert.ok(markup.includes('成本倍率'))
    assert.ok(markup.includes('探索流量 3%'))
    assert.ok(markup.includes('≤ 50K Token'))
    assert.ok(markup.includes('预计流量分布'))
    assert.ok(markup.includes('实际流量暂不可用'))
    assert.ok(markup.includes('title="当前 75.0 · 最近 90.0"'))
    assert.ok(markup.includes('100.0%'))
    assert.equal(markup.includes('25.0%'), false)
    assert.ok(markup.includes('transition-[width]'))
    assert.ok(markup.includes('窗口数据 / 测试样本'))
    assert.ok(markup.includes('稳定 25 次 · 稳定分 98.0'))
    assert.ok(markup.includes('性能 20 次（业务 15 + 测试 5）'))
    assert.ok(markup.includes('P50 380 ms'))
    assert.ok(markup.includes('TPS 24.50'))
    assert.ok(markup.includes('其中测试/探测 2 次'))
    assert.ok(markup.includes('搜索渠道名称、ID 或备注'))
    assert.ok(markup.includes('按状态筛选'))
    assert.ok(markup.includes('按渠道排序'))
    assert.ok(markup.includes('查看 高速渠道 的调度详情'))
    assert.ok(markup.indexOf('主线路') < markup.indexOf('备用供应商'))
  })

  test('restores a persisted group and model selection', () => {
    const markup = renderBoard({
      selection: { group: 'default', model: 'model-standard' },
    })

    assert.ok(markup.includes('· default'))
    assert.ok(markup.includes('model-standard'))
    assert.ok(markup.includes('默认分组渠道'))
    assert.equal(markup.includes('高速渠道'), false)
  })

  test('keeps the last schedule result visible after a background refresh fails', () => {
    const result = createResult()
    result.routes[0].recent_traffic = {
      first_count: 7,
      retry_count: 2,
      last_request_at: result.data_cutoff_at,
      complete: true,
    }
    const markup = renderBoard({ result, isError: true })

    assert.ok(markup.includes('刷新失败，显示上次结果'))
    assert.ok(markup.includes('高速渠道'))
    assert.equal(markup.includes('智能调度加载失败'), false)
    expect(markup).not.toContain('路由已生效')
    expect(markup).not.toContain('实际主渠道')
    expect(markup).toContain('路由状态未知')
    expect(markup).toContain('预计占比未知')
    expect(markup).toContain(
      `上次查询时间 ${formatTimestampToDate(result.generated_at)}`
    )
    expect(markup).toContain('窗口数据和实际流量来自上次查询')
    expect(markup).toContain('首次 7 次 · 重试 2 次')
    expect(markup).toContain('稳定 25 次')
  })

  test('warns when realtime samples do not fill a schedule window', () => {
    const result = createResult()
    assert.ok(result.metric_coverage)
    result.metric_coverage = {
      ...result.metric_coverage,
      aggregated_from: 1_752_776_000,
      performance_window_complete: false,
      stability_window_complete: true,
      configured_retention_days: 1,
      configured_retention_sufficient: false,
      sample_limit_truncated: true,
      sample_limit_cutoff_at: 1_752_776_000,
    }

    const markup = renderBoard({ result })

    assert.ok(markup.includes('调度窗口数据尚未覆盖完整'))
    assert.ok(markup.includes('性能窗口覆盖不足'))
    assert.equal(markup.includes('稳定性窗口覆盖不足'), false)
    assert.ok(markup.includes('实时样本已达到单路由数量上限'))
    assert.ok(markup.includes('当前实时样本覆盖从'))
    assert.ok(markup.includes('配置为保留 120 分钟'))
    assert.ok(markup.includes('每个渠道模型最多'))
    assert.ok(markup.includes('保留时间短于最长调度窗口'))
  })

  test('keeps dozens of routes in a fixed-header scroll region', () => {
    const result = createResult()
    result.routes = Array.from({ length: 36 }, (_, index) =>
      createRoute(index + 1, {
        channel_name: `生产渠道 ${String(index + 1).padStart(2, '0')}`,
        weight: 100 - index,
      })
    )
    const channels = result.routes.map((route, index) =>
      createChannel(
        route.channel_id,
        route.channel_name,
        0.5 + index / 100,
        `线路备注 ${index + 1}`
      )
    )

    const markup = renderBoard({ result, channels })

    assert.ok(markup.includes('data-schedule-scroll-region="true"'))
    assert.ok(markup.includes('sticky top-0'))
    assert.equal((markup.match(/data-schedule-route-row=/g) ?? []).length, 36)
    assert.ok(markup.includes('共 36 条渠道'))
    assert.equal(markup.includes('备用与未参与路由'), false)
  })

  test.each(['ratio_asc', 'ratio_desc', 'channel_desc', 'custom'] as const)(
    'follows the channel view order for %s, including disabled channels',
    (sortMode) => {
      const channels = [
        createChannel(11, '渠道 A', 1.5, '启用高倍率'),
        createChannel(12, '渠道 B', 0.9, '启用低倍率'),
        {
          ...createChannel(13, '渠道 C', 0.5, '手动禁用低倍率'),
          status: CHANNEL_STATUS.MANUAL_DISABLED,
        },
        {
          ...createChannel(14, '渠道 D', 0.3, '系统禁用低倍率'),
          status: CHANNEL_STATUS.AUTO_DISABLED,
        },
      ]
      const orderedChannels = sortChannelMonitorItems(
        channels,
        sortMode,
        [14, 11, 13, 12],
        new Map()
      )
      const result = createResult()
      result.routes = channels.map((channel) =>
        createRoute(channel.id, {
          channel_name: channel.name,
          channel_status: channel.status,
        })
      )
      const container = document.createElement('div')
      container.innerHTML = renderBoard({ result, channels: orderedChannels })
      const table = within(container).getByRole('table')
      const channelNames = within(table)
        .getAllByRole('row')
        .slice(1)
        .map((row) => {
          const channelCell = within(row).getAllByRole('cell')[0]
          return within(channelCell).getByTitle(/^渠道 [A-D]$/).textContent
        })

      expect(channelNames).toEqual(
        orderedChannels.map((channel) => channel.name)
      )
      expect(
        within(container).getByRole('combobox', { name: '按渠道排序' })
          .textContent
      ).toContain('渠道视图顺序')
      expect(within(table).getAllByText('渠道禁用')).toHaveLength(2)
    }
  )

  test('orders model pool cards by the configured order before the name fallback', () => {
    const result = createResult()
    result.routes = [
      createRoute(11, { channel_name: 'Alpha 渠道', model: 'model-alpha' }),
      createRoute(12, { channel_name: 'Beta 渠道', model: 'model-beta' }),
      createRoute(13, { channel_name: 'Gamma 渠道', model: 'model-gamma' }),
      createRoute(14, { channel_name: 'Zeta 渠道', model: 'model-zeta' }),
    ]
    const groupPolicy = {
      ...ADAPTIVE_SAMPLING_POLICY,
      group: 'vip',
      strategy: 'smart',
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
      model_order: ['model-zeta', 'model-beta'],
      min_samples: 5,
      recovery_stability_score: 95,
      fast_failure_penalty_percent: 40,
      fast_failure_seconds: 1,
      slow_failure_seconds: 10,
      cooldown_minutes: 30,
      sample_mode: 'traffic',
      sampling_order: 'priority_weight',
      exploration_traffic_percent: 3,
      exploration_max_prompt_tokens: 50_000,
      probe_interval_minutes: 10,
    } satisfies ChannelMonitorSmartScheduleGroupPolicy

    const markup = renderBoard({ result, groupPolicies: [groupPolicy] })

    assert.ok(markup.indexOf('model-zeta') < markup.indexOf('model-beta'))
    assert.ok(markup.indexOf('model-beta') < markup.indexOf('model-alpha'))
    assert.ok(markup.indexOf('model-alpha') < markup.indexOf('model-gamma'))
    assert.ok(markup.includes('Zeta 渠道'))
    assert.equal(markup.includes('Beta 渠道'), false)
    assert.equal(markup.includes('Alpha 渠道'), false)
    assert.equal(markup.includes('Gamma 渠道'), false)
  })

  test('opens the first configured group without prioritizing ratio or a group that needs attention', () => {
    const markup = renderBoard({
      groupOrder: ['default', 'vip'],
      groupRatios: { default: 2, vip: 0.5 },
    })

    assert.ok(markup.indexOf('default') < markup.indexOf('vip'))
    assert.match(
      markup,
      /<button[^>]*aria-pressed="true"[^>]*>[\s\S]*?<span[^>]*>default<\/span>/
    )
    assert.ok(markup.includes('model-standard'))
    assert.ok(markup.includes('每 15 分钟文本探测'))
    assert.equal(markup.includes('model-fast'), false)
  })

  test('excludes routes outside explicitly configured group and model policies', () => {
    const result = createResult()
    result.routes.push(
      createRoute(6, {
        channel_name: '未配置分组渠道',
        group: 'unconfigured',
        model: 'model-fast',
      }),
      createRoute(7, {
        channel_name: '未配置模型渠道',
        group: 'default',
        model: 'model-other',
      })
    )

    const markup = renderBoard({ result })

    assert.equal(markup.includes('未配置分组渠道'), false)
    assert.equal(markup.includes('未配置模型渠道'), false)
  })

  test('hides stale protection information while smart scheduling is disabled', () => {
    const result = createResult()
    result.enabled = false

    const markup = renderBoard({ result })

    assert.ok(markup.includes('智能调度尚未启用'))
    assert.equal(markup.includes('当前保护与异常'), false)
    assert.equal(markup.includes('稳定性降级 1'), false)
  })

  test('keeps protection recovery clickable and secondary routes directly visible', () => {
    const markup = renderBoard()

    assert.match(
      markup,
      /<button[^>]*data-slot="badge"[^>]*aria-label="解除 恢复中渠道 vip model-fast 的稳定性降级保护"[^>]*>/
    )
    assert.ok(markup.includes('备用渠道'))
    assert.ok(markup.includes('备用顺位'))
    assert.ok(markup.includes('未参与渠道'))
    assert.ok(markup.includes('未参与'))
    assert.equal(markup.includes('备用与未参与路由'), false)
  })

  test('turns the fixed-primary route action into a clear action', () => {
    const result = createResult()
    result.routes[0] = createRoute(1, {
      channel_name: '高速渠道',
      state: {
        manual_primary_until: 1_752_800_000,
        manual_primary_allow_stability_degrade: true,
      } as ChannelMonitorSmartScheduleRoute['state'],
    })

    const markup = renderBoard({ result })

    assert.ok(markup.includes('管理员固定至'))
    assert.ok(markup.includes('允许稳定性降级'))
    assert.ok(markup.includes('取消固定 高速渠道'))
    assert.ok(markup.includes('查看 高速渠道 的调度详情'))
  })

  test('routes channel-rule pins to unified fixed-item management', () => {
    const result = createResult()
    result.routes[0] = createRoute(1, {
      channel_name: '规则渠道',
      state: {
        manual_primary_until: 1_752_800_000,
        manual_primary_allow_stability_degrade: true,
        manual_primary_channel_rule: true,
      } as ChannelMonitorSmartScheduleRoute['state'],
    })

    const markup = renderBoard({ result })

    assert.ok(markup.includes('管理 规则渠道 的渠道固定规则'))
    assert.ok(markup.includes('固定项管理'))
  })
})
