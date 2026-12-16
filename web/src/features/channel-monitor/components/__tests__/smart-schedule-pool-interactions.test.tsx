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
import { expect, test } from 'vitest'

import { runBunFixture } from '@/test-utils/run-bun-fixture'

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
