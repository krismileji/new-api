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

import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ComponentProps, ReactElement } from 'react'
import { expect, test, vi } from 'vitest'

import { runBunFixture } from '@/test-utils/run-bun-fixture'

import {
  CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_TEMPLATE,
  channelMonitorSmartScheduleGroupPoliciesToApi,
} from '../../lib/smart-schedule-group-policy'
import {
  placeChannelMonitorSmartScheduleRoutes,
  summarizeChannelMonitorSmartSchedulePools,
} from '../../lib/smart-schedule-summary'
import type { ChannelMonitorSmartScheduleRoute } from '../../types'
import { ChannelMonitorSmartSchedulePool } from '../channel-monitor-smart-schedule-pool'
import { createSmartScheduleCellRoute } from './smart-schedule-cell-test-data'

test(
  'supports dense pool filtering and route details',
  { timeout: 15_000 },
  () => {
    const execution = runBunFixture(
      'src/features/channel-monitor/components/__tests__/smart-schedule-pool-interactions.fixture.tsx'
    )

    assert.equal(
      execution.status,
      0,
      execution.stderr ||
        execution.stdout ||
        'smart schedule pool fixture failed'
    )
  }
)

function traffic(
  first: number,
  retry: number,
  complete = true
): NonNullable<ChannelMonitorSmartScheduleRoute['recent_traffic']> {
  return {
    first_count: first,
    retry_count: retry,
    last_request_at: first + retry > 0 ? 1_752_777_845 : 0,
    complete,
  }
}

function pool(
  ...counts: ChannelMonitorSmartScheduleRoute['recent_traffic'][]
): ReactElement<ComponentProps<typeof ChannelMonitorSmartSchedulePool>> {
  const routes = counts.map((recent_traffic, index) =>
    createSmartScheduleCellRoute({
      channel_id: index + 1,
      channel_name: ['甲', '乙', '丙'][index],
      priority: 100 - index,
      recent_traffic,
    })
  )
  return (
    <ChannelMonitorSmartSchedulePool
      pool={{
        summary: summarizeChannelMonitorSmartSchedulePools(routes)[0],
        routes,
      }}
      placements={placeChannelMonitorSmartScheduleRoutes(routes)}
      channelsById={new Map()}
      policy={undefined}
      realtimeDegraded={false}
      updateRouteKey={null}
      groupPauseKey={null}
      rateLimitCooldownKey={null}
      updateDisabled={false}
      onParticipationChange={() => {}}
      onClearProtection={() => {}}
      onSetPrimary={() => {}}
      onClearPrimary={() => {}}
      onGroupPauseChange={() => {}}
      onRateLimitCooldownChange={() => {}}
    />
  )
}

test('当前策略只比较生效后的首选，切到历史时图表和渠道行同步显示完整窗口', async () => {
  const user = userEvent.setup()
  const view = pool(traffic(17, 0), traffic(12, 1))
  const [primary, backup] = view.props.pool.routes
  const current = {
    first_count: 17,
    window_start: 1_752_777_800,
    complete: true,
  }
  primary.current_traffic = current
  backup.current_traffic = { ...current, first_count: 0 }
  render(view)
  const stats = screen.getByRole('group', { name: '实际流量（当前策略）' })
  expect(stats).toHaveTextContent('首次 17 次')
  expect(stats).toHaveTextContent('100.0%')
  expect(stats).not.toHaveTextContent('41.4%')
  expect(screen.getByRole('table')).toHaveTextContent('实际 100.0%')
  expect(screen.getAllByRole('article')[1]).toHaveTextContent('实际 0.0%')
  const history = screen.getByRole('button', { name: '历史 5 分钟' })
  await user.click(history)
  expect(history).toHaveAttribute('aria-pressed', 'true')
  expect(stats).toHaveTextContent('首次 29 次 · 重试 1 次')
  expect(stats).toHaveTextContent('41.4%')
  expect(screen.getByRole('table')).toHaveTextContent('实际 58.6%')
  expect(screen.getAllByRole('article')[1]).toHaveTextContent('实际 41.4%')
  await user.keyboard('{ArrowLeft}{Enter}')
  expect(screen.getByRole('button', { name: '当前策略' })).toHaveAttribute(
    'aria-pressed',
    'true'
  )
  expect(stats).toHaveTextContent('100.0%')
  await user.click(screen.getByLabelText('按状态筛选'))
  await user.click(
    await screen.findByRole('option', { name: '当前策略有首次请求' })
  )
  expect(
    within(screen.getByRole('table')).queryByText('乙')
  ).not.toBeInTheDocument()
  await user.click(history)
  expect(within(screen.getByRole('table')).getByText('乙')).toBeVisible()
})

test('策略刚切换没有新首选时保持空状态，窗口不完整不显示占比', () => {
  const view = pool(traffic(12, 0))
  const current = {
    first_count: 0,
    window_start: 1_752_777_800,
    complete: true,
  }
  view.props.pool.routes[0].current_traffic = current
  const rendered = render(view)
  const stats = screen.getByRole('group', { name: '实际流量（当前策略）' })
  expect(stats).toHaveTextContent('暂无首次请求')
  expect(stats).not.toHaveTextContent('%')
  const partial = pool(traffic(12, 0))
  partial.props.pool.routes[0].current_traffic = {
    ...current,
    first_count: 1,
    complete: false,
  }
  rendered.rerender(partial)
  expect(stats).toHaveTextContent('统计不完整')
  expect(stats).not.toHaveTextContent('%')
})

test('刷新后按全池首次请求更新占比和并列最多渠道，重试单列且搜索不改变分母', async () => {
  const user = userEvent.setup()
  const view = render(pool(traffic(1, 8), traffic(3, 0)))
  const stats = screen.getByRole('group', { name: '实际流量（近 5 分钟）' })
  expect(stats).toHaveTextContent('首次 4 次 · 重试 8 次')
  expect(stats).toHaveTextContent('首次请求最多 · 乙')
  expect(stats).toHaveTextContent('只统计已记录的业务请求，不含在途请求')
  expect(screen.getByLabelText('调度池决策结果')).toHaveTextContent(
    /实际主渠道（当前生效）甲/
  )
  await user.type(screen.getByLabelText('搜索调度池渠道'), '甲')
  expect(screen.getByRole('table')).toHaveTextContent('实际 25.0%')
  expect(screen.getByRole('article')).toHaveTextContent('实际 25.0%')
  expect(screen.getByRole('article')).toHaveTextContent('首次 1 次 · 重试 8 次')
  view.rerender(pool(traffic(3, 0), traffic(3, 0)))
  expect(stats).toHaveTextContent('首次请求最多（并列） · 甲、乙')
  expect(screen.getByRole('group', { name: '流量分布对比' })).toHaveClass(
    'grid',
    'lg:grid-cols-2'
  )
  expect(within(stats).getByTitle('甲、乙')).toHaveClass('truncate')
  expect(screen.getByLabelText('按状态筛选')).toHaveClass('w-48')
  expect(
    screen.getByRole('columnheader', { name: '首次占比 / 近 5 分钟' })
  ).toHaveClass('w-[13%]')
  expect(screen.getByRole('table')).toHaveTextContent('实际 50.0%')
})

test('近 5 分钟流量筛选保留仅重试的路由，排除只有预计流量的路由', async () => {
  const user = userEvent.setup()
  render(pool(traffic(0, 0), traffic(0, 1), traffic(2, 0)))
  const filter = screen.getByLabelText('按状态筛选')
  filter.focus()
  await user.keyboard('{ArrowDown}')
  await user.click(
    await screen.findByRole('option', { name: '近 5 分钟有流量（含重试）' })
  )
  const table = within(screen.getByRole('table'))
  expect(table.queryByText('甲')).not.toBeInTheDocument()
  expect(table.getByText('乙')).toBeVisible()
  expect(table.getByText('丙')).toBeVisible()
})

test('统计缺失、覆盖不全和首次请求为零时分别提示，避免误报实际占比', () => {
  const view = render(pool(undefined))
  const stats = screen.getByRole('group', { name: '实际流量（近 5 分钟）' })
  expect(stats).toHaveTextContent('实际流量暂不可用')
  view.rerender(pool(traffic(1, 0), traffic(0, 1, false)))
  expect(stats).toHaveTextContent('统计不完整')
  expect(stats).not.toHaveTextContent('首次请求最多')
  expect(screen.getByRole('table')).not.toHaveTextContent('实际 100.0%')
  view.rerender(pool(traffic(0, 1)))
  expect(stats).toHaveTextContent('首次 0 次 · 重试 1 次')
  expect(stats).toHaveTextContent('暂无首次请求')
  expect(stats).not.toHaveTextContent('%')
})

test('路由快照不可用时保留已记录的业务流量，不显示生效主渠道', () => {
  const view = pool(traffic(3, 0))
  render(
    <ChannelMonitorSmartSchedulePool {...view.props} routingAvailable={false} />
  )
  expect(screen.getByText(/预计占比未知/)).toBeVisible()
  expect(screen.getByRole('table')).toHaveTextContent('实际 100.0%')
  expect(screen.queryByText('实际主渠道（当前生效）')).not.toBeInTheDocument()
  expect(screen.getByRole('table')).not.toHaveTextContent('实际主渠道')
})

test('关闭自动回切时新会话仍优先使用接管渠道，并保留统一编辑入口', async () => {
  const user = userEvent.setup()
  const editor = vi.fn()
  const { props } = pool(undefined, undefined, undefined)
  const routes = props.pool.routes
  const [other, preferred, serving] = routes
  other.fixed_order = {
    rank: 0,
    eligible: false,
    active: false,
    next: false,
    reason: '未参与固定顺序调度',
  }
  preferred.fixed_order = {
    rank: 1,
    eligible: true,
    active: false,
    next: true,
    reason: '已关闭自动回切',
  }
  preferred.state.manual_primary_until = 2 ** 52
  serving.fixed_order = {
    rank: 2,
    eligible: true,
    active: true,
    next: false,
    reason: '当前主渠道',
  }
  const [policy] = channelMonitorSmartScheduleGroupPoliciesToApi([
    { ...CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_TEMPLATE, group: 'default' },
  ])
  policy.model_fixed_orders = {
    'model-a': {
      mode: 'manual',
      channel_ids: [2, 3],
      allow_fallback: false,
      auto_failback: false,
    },
  }
  const options = {
    ...props,
    pool: {
      routes,
      summary: summarizeChannelMonitorSmartSchedulePools(routes)[0],
    },
    placements: placeChannelMonitorSmartScheduleRoutes(routes),
    policy,
    onEditFixedOrder: editor,
  }
  const view = render(<ChannelMonitorSmartSchedulePool {...options} />)
  const summary = screen.getByLabelText('调度池决策结果')
  expect(summary).toHaveTextContent('配置首选乙')
  expect(summary).toHaveTextContent('新会话首选丙')
  expect(summary).toHaveTextContent('下一顺位乙')
  expect(summary).toHaveTextContent('已关闭，当前渠道可用时继续使用')
  expect(screen.getByText('手动固定 · 模型独立')).toBeVisible()
  expect(screen.getByText('仅固定名单')).toBeVisible()
  const table = within(screen.getByRole('table'))
  expect(table.getAllByRole('row')[1]).toHaveTextContent('乙')
  expect(table.getByRole('row', { name: /丙/ })).toHaveTextContent(
    '预计 100.0%'
  )
  expect(table.getByRole('row', { name: /乙/ })).toHaveTextContent(
    '已关闭自动回切'
  )
  expect(screen.getAllByRole('article')[0]).toHaveTextContent('第 1 顺位')
  expect(screen.queryByLabelText('取消固定 乙')).not.toBeInTheDocument()
  const append = table.getByRole('button', { name: '将 甲 加入固定顺序' })
  expect(append).toHaveAttribute('title', '加入固定顺序')
  await user.click(append)
  expect(editor).toHaveBeenCalledWith(other)
  const edit = table.getByRole('button', { name: '编辑 乙 的固定顺序' })
  expect(edit).toHaveAttribute('title', '编辑固定顺序')
  await user.click(edit)
  expect(editor).toHaveBeenCalledWith(preferred)
  await user.click(screen.getByRole('button', { name: '编辑渠道顺序' }))
  expect(editor).toHaveBeenLastCalledWith()
  view.rerender(
    <ChannelMonitorSmartSchedulePool {...options} routingAvailable={false} />
  )
  expect(screen.queryByLabelText('调度池决策结果')).not.toBeInTheDocument()
  expect(screen.getByRole('table')).not.toHaveTextContent('已关闭自动回切')
  expect(screen.getByText(/预计占比未知/)).toBeVisible()
})

test('首选恢复时新会话立即回切，实际流量仍显示备用渠道上的已有请求', () => {
  const { props } = pool(traffic(1, 0), traffic(3, 0))
  const routes = props.pool.routes
  routes[0].fixed_order = {
    rank: 1,
    active: true,
    eligible: true,
    next: false,
    reason: '当前主渠道',
  }
  routes[1].fixed_order = {
    rank: 2,
    active: false,
    eligible: true,
    next: true,
    reason: '备用',
  }
  render(
    <ChannelMonitorSmartSchedulePool
      {...props}
      placements={placeChannelMonitorSmartScheduleRoutes(routes)}
      pool={{
        routes,
        summary: summarizeChannelMonitorSmartSchedulePools(routes)[0],
      }}
    />
  )
  const summary = screen.getByLabelText('调度池决策结果')
  expect(summary).toHaveTextContent('新会话首选甲')
  expect(summary).toHaveTextContent('高优先级渠道恢复后，新会话立即回切')
  expect(screen.getByRole('group', { name: '流量分布对比' })).toHaveTextContent(
    '已有会话命中渠道亲和时，只要原渠道健康且符合当前策略，就可继续使用'
  )
  const primary = screen.getByRole('row', { name: /甲/ })
  expect(primary).toHaveTextContent('预计 100.0%')
  expect(primary).toHaveTextContent('实际 25.0%')
  expect(screen.getByRole('row', { name: /乙/ })).toHaveTextContent(
    '实际 75.0%'
  )
})

test('首选是逻辑组且只剩名单外备用时，显示组名和自动兜底', () => {
  const { props } = pool(undefined, undefined, undefined)
  const routes = props.pool.routes
  const [cooling, serving, other] = routes
  for (const route of [cooling, serving]) {
    route.logical_channel_id = 18
    route.routing_candidate_channel_id = 1
    route.fixed_order = {
      rank: 1,
      eligible: route === serving,
      active: route === serving,
      next: false,
      reason: route === serving ? '当前主渠道' : '429 冷却中',
    }
  }
  other.fixed_order = {
    rank: 0,
    eligible: true,
    active: false,
    next: false,
    reason: '名单外备用',
  }
  render(
    <ChannelMonitorSmartSchedulePool
      {...props}
      placements={placeChannelMonitorSmartScheduleRoutes(routes)}
      pool={{
        routes,
        summary: summarizeChannelMonitorSmartSchedulePools(routes)[0],
      }}
    />
  )
  const summary = screen.getByLabelText('调度池决策结果')
  expect(summary).toHaveTextContent('配置首选逻辑组 #18')
  expect(summary).toHaveTextContent('新会话首选逻辑组 #18')
  expect(summary).toHaveTextContent('下一顺位名单外自动兜底')
  expect(summary).not.toHaveTextContent('429 冷却中')
  expect(screen.getByRole('row', { name: /乙/ })).toHaveTextContent(
    '预计 100.0%'
  )
})

test('手动模式下的详情展示实际回切依据，不能直接解除已暂挂的旧固定', async () => {
  const user = userEvent.setup()
  const editor = vi.fn()
  const { props } = pool(undefined)
  const route = props.pool.routes[0]
  route.fixed_order = {
    rank: 1,
    eligible: false,
    active: false,
    next: false,
    reason: '稳定性降级中',
  }
  route.state.stability_state = 'degraded'
  route.state.manual_primary_until = 2 ** 52
  render(
    <ChannelMonitorSmartSchedulePool
      {...props}
      onEditFixedOrder={editor}
      placements={placeChannelMonitorSmartScheduleRoutes([route])}
      pool={{
        routes: [route],
        summary: summarizeChannelMonitorSmartSchedulePools([route])[0],
      }}
    />
  )
  expect(screen.getByLabelText('调度池决策结果')).toHaveTextContent(
    '无可用渠道'
  )
  expect(screen.getByText('当前没有预计流量')).toBeVisible()
  await user.click(
    screen.getAllByRole('button', { name: '查看 甲 的调度详情' })[0]
  )
  const details = await screen.findByRole('dialog')
  expect(within(details).getByRole('heading', { name: '甲' })).toBeVisible()
  expect(details).toHaveTextContent('固定顺位第 1 顺位')
  expect(details).toHaveTextContent('无亲和绑定时的预计占比')
  expect(details).toHaveTextContent('当前调度说明稳定性降级中')
  expect(details).not.toHaveTextContent('固定期间不降级')
  expect(details).not.toHaveTextContent('未切换原因')
  const edit = within(details).getByRole('button', {
    name: '编辑 甲 的固定顺序',
  })
  expect(edit).toHaveAttribute('title', '编辑固定顺序')
  await user.click(edit)
  expect(editor).toHaveBeenCalledWith(route)
})
