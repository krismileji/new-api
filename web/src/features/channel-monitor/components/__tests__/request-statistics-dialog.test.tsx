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
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterAll, beforeAll, describe, expect, test, vi } from 'vitest'

import type {
  ContextCheckReport,
  ContextCheckTarget,
} from '../../lib/context-check'
import type {
  RequestStatsQuery,
  RequestStatsResult,
  RequestStatsRow,
} from '../../lib/request-statistics'
import RequestStatisticsDialog from '../request-statistics-dialog'

const { getRequestStatsMock, getRequestStatsSettingsMock } = vi.hoisted(() => ({
  getRequestStatsMock: vi.fn(),
  getRequestStatsSettingsMock: vi.fn(),
}))
const getContextCheckMock = vi.hoisted(() => vi.fn())
const originalGetAnimations = Object.getOwnPropertyDescriptor(
  HTMLElement.prototype,
  'getAnimations'
)

beforeAll(() => {
  Object.defineProperty(HTMLElement.prototype, 'getAnimations', {
    configurable: true,
    value: () => [],
  })
})

afterAll(() => {
  if (originalGetAnimations) {
    Object.defineProperty(
      HTMLElement.prototype,
      'getAnimations',
      originalGetAnimations
    )
    return
  }
  Reflect.deleteProperty(HTMLElement.prototype, 'getAnimations')
})

vi.mock('../../lib/context-check', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../lib/context-check')>()),
  getContextCheck: getContextCheckMock,
}))

vi.mock('../../lib/request-statistics', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../lib/request-statistics')>()),
  getRequestStats: getRequestStatsMock,
  getRequestStatsSettings: getRequestStatsSettingsMock,
}))

const userRow: RequestStatsRow = {
  id: 7,
  name: 'alice',
  user_id: 7,
  api_key_id: 0,
  request_count: 3,
  stream_request_count: 1,
  non_stream_request_count: 2,
  unclassified_stream_request_count: 0,
  known_input_request_count: 3,
  unknown_input_request_count: 0,
  low_input_count: 2,
  low_input_rate: 66.67,
  low_input_auto_disabled_count: 0,
}

const apiKeyRow: RequestStatsRow = {
  ...userRow,
  id: 9,
  name: 'key-a',
  api_key_id: 9,
}

const channelRow: RequestStatsRow = {
  ...apiKeyRow,
  id: 12,
  name: 'channel-a',
}

function result(items: RequestStatsRow[]): RequestStatsResult {
  return {
    low_input_threshold_k: 10,
    revision: 1,
    source: 'redis_daily',
    coverage_partial: false,
    data_cutoff_at: 1,
    processed_at: 1,
    summary: userRow,
    items,
    total: items.length,
  }
}

const channels = [
  { id: 12, name: '主线路' },
  { id: 31, name: '主线路' },
  { id: 88, name: '历史线路' },
]

function renderDialog() {
  vi.spyOn(window, 'scrollTo').mockImplementation(() => undefined)
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: 0 } },
  })
  const root = createRootRoute()
  const dialog = createRoute({
    getParentRoute: () => root,
    path: '/',
    component: () => (
      <QueryClientProvider client={client}>
        <RequestStatisticsDialog channels={channels} onOpenChange={vi.fn()} />
      </QueryClientProvider>
    ),
  })
  const logs = createRoute({
    getParentRoute: () => root,
    path: '/usage-logs/$section',
  })
  const router = createRouter({
    routeTree: root.addChildren([dialog, logs]),
    history: createMemoryHistory({ initialEntries: ['/'] }),
  })
  return render(<RouterProvider router={router} />)
}

const responses = {
  channel_id: 12,
  model: 'gpt-6.2-sol',
  protocol: 'responses',
} as const
const chat = { ...responses, protocol: 'chat_completions' } as const
const summarySince = 1796119660

const detectedRow = {
  ...responses,
  checked: 4,
  attribution_anomalies: 3,
  attribution_checks: 4,
  estimate_anomalies: 0,
  estimate_checks: 0,
  inconclusive: 0,
  repeated_attribution: true,
  repeated_estimate: false,
  max_difference: 135715,
  output_estimate_checks: 4,
  output_inconclusive: 0,
  output_estimate_anomalies: 3,
  repeated_output_estimate: true,
  max_output_difference: 46250,
}

const estimatedRow = {
  ...detectedRow,
  ...chat,
  checked: 3,
  attribution_anomalies: 0,
  attribution_checks: 0,
  estimate_anomalies: 2,
  estimate_checks: 3,
  repeated_attribution: false,
  max_difference: 46250,
  output_estimate_checks: 3,
  output_estimate_anomalies: 0,
  repeated_output_estimate: false,
  max_output_difference: 0,
}

const detectedSample = {
  ...responses,
  at: summarySince,
  request_id: 'context-check-1',
  response_id: 'resp_upstream',
  reported: 361906,
  reference: 226191,
  difference: 135715,
  method: 'attribution',
  anomaly: true,
  output: {
    reported: 50000,
    reasoning: 10000,
    reference: 3500,
    difference: 36500,
    anomaly: true,
  },
} as const
const olderSample = {
  ...detectedSample,
  at: summarySince - 1,
  request_id: 'context-check-older',
}

function mockContextCheck() {
  getRequestStatsMock.mockResolvedValue(result([userRow]))
  getRequestStatsSettingsMock.mockResolvedValue({ revision: 1, enabled: false })
  const report: ContextCheckReport = {
    config: {
      enabled: true,
      window_minutes: 5,
      max_checks: 5,
      anomaly_count: 3,
      retention_days: 7,
    },
    summary_since: summarySince,
    rows: [
      detectedRow,
      estimatedRow,
      { ...estimatedRow, model: 'gpt-5.5' },
      {
        ...estimatedRow,
        model: 'gpt-5.5',
        protocol: 'claude_messages',
        estimate_anomalies: 1,
      },
      {
        ...estimatedRow,
        channel_id: 31,
        estimate_anomalies: 0,
        output_estimate_anomalies: 1,
        max_output_difference: 1500,
      },
      { ...estimatedRow, channel_id: 77, model: '', estimate_anomalies: 0 },
      {
        ...estimatedRow,
        channel_id: 79,
        estimate_anomalies: 0,
        inconclusive: 1,
      },
    ],
    recent: [{ ...olderSample, channel_id: 88 }],
    instance_dropped: 0,
  }
  getContextCheckMock.mockImplementation(
    async (_signal: AbortSignal, target?: ContextCheckTarget) => {
      if (!target) return report
      const recent =
        target.protocol === 'responses' ? [detectedSample, olderSample] : []
      return { ...report, rows: [], recent }
    }
  )
  return report
}

describe('用户请求统计弹窗', () => {
  test('按渠道名称和实际模型分组，跨协议的次数各自判定重复异常', async () => {
    const user = userEvent.setup()
    mockContextCheck()
    renderDialog()

    await user.click(await screen.findByRole('tab', { name: '上下文用量检测' }))
    const selected = await screen.findByRole('button', { name: /主线路.*#12/ })
    expect(selected).toHaveAttribute('aria-current', 'true')
    expect(screen.getByRole('button', { name: /主线路.*#31/ })).toBeVisible()
    const filter = screen.getByRole('combobox', { name: '检测结果' })
    expect(filter).toHaveValue('anomaly')
    expect(
      screen.queryByRole('button', { name: /#77|#79/ })
    ).not.toBeInTheDocument()
    await user.selectOptions(filter, 'inconclusive')
    expect(screen.getByRole('button', { name: /#79/ })).toBeVisible()
    await user.selectOptions(filter, 'all')
    expect(
      screen.getByRole('button', { name: /渠道名称不可用.*#77/ })
    ).toBeVisible()
    const repeated = screen.getByRole('button', { name: /^gpt-6\.2-sol/ })
    expect(within(repeated).getByText('重复归因异常')).toBeVisible()
    expect(within(repeated).getByText('重复输出疑似偏高')).toBeVisible()
    expect(within(repeated).getByText('3 / 4')).toBeVisible()
    const belowThreshold = screen.getByRole('button', { name: /^gpt-5\.5/ })
    expect(within(belowThreshold).getByText('3 / 6')).toBeVisible()
    expect(
      within(belowThreshold).queryByText('重复疑似偏高')
    ).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: '检测设置' })).toHaveAttribute(
      'aria-expanded',
      'false'
    )

    const search = screen.getByRole('searchbox', { name: /渠道名称/ })
    await user.type(search, '主线路')
    expect(screen.getByRole('button', { name: /主线路.*#12/ })).toBeVisible()
    expect(
      screen.queryByRole('button', { name: /#77/ })
    ).not.toBeInTheDocument()
    await user.clear(search)
    await user.type(search, '#31')
    expect(screen.getByRole('button', { name: /主线路.*#31/ })).toBeVisible()
    expect(
      screen.queryByRole('button', { name: /#12/ })
    ).not.toBeInTheDocument()
    await user.clear(search)
    await user.type(search, 'gpt-5.5')
    expect(screen.getByRole('button', { name: /^gpt-5\.5/ })).toBeVisible()
    expect(
      screen.queryByRole('button', { name: /^gpt-6\.2-sol/ })
    ).not.toBeInTheDocument()
    await user.clear(search)
    await user.selectOptions(
      screen.getByRole('combobox', { name: '检测结果' }),
      'repeated'
    )
    expect(screen.getByRole('button', { name: /主线路.*#12/ })).toBeVisible()
    expect(
      screen.queryByRole('button', { name: /^gpt-5\.5/ })
    ).not.toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: /#31/ })
    ).not.toBeInTheDocument()
    await user.selectOptions(
      screen.getByRole('combobox', { name: '检测结果' }),
      'output'
    )
    await user.click(screen.getByRole('button', { name: /主线路.*#31/ }))
    expect(
      within(screen.getByRole('button', { name: /^gpt-6\.2-sol/ })).getByText(
        '输出疑似偏高'
      )
    ).toBeVisible()
  })

  test('展开模型后按协议加载样本，范围可切换并能从请求 ID 查日志', async () => {
    const user = userEvent.setup()
    mockContextCheck()
    renderDialog()

    await user.click(await screen.findByRole('tab', { name: '上下文用量检测' }))
    const model = await screen.findByRole('button', { name: /^gpt-6\.2-sol/ })
    expect(model).toHaveAttribute('aria-expanded', 'false')
    expect(getContextCheckMock).toHaveBeenCalledTimes(1)
    await user.click(model)
    expect(model).toHaveAttribute('aria-expanded', 'true')
    expect(getContextCheckMock).toHaveBeenLastCalledWith(expect.anything(), {
      ...responses,
      result: 'anomaly',
    })
    const sample = await screen.findByRole('button', { name: /^查看样本/ })
    expect(sample).toBeVisible()
    await user.click(sample)
    expect(screen.getByText('context-check-1')).toBeVisible()
    expect(screen.getByText('上游上报输出 Token')).toBeVisible()
    expect(screen.getByText('50,000')).toBeVisible()
    expect(screen.getByText('扣除推理后的输出差额')).toBeVisible()
    expect(
      screen.getByRole('button', { name: '复制上游响应 ID' })
    ).toBeVisible()
    const logLink = screen.getByRole('link', { name: '查看请求日志' })
    const logUrl = new URL(
      logLink.getAttribute('href') ?? '',
      'http://localhost'
    )
    expect(logUrl.pathname).toBe('/usage-logs/common')
    expect(logUrl.searchParams.get('requestId')).toBe('context-check-1')
    expect(Number(logUrl.searchParams.get('startTime'))).toBeGreaterThan(0)
    expect(Number(logUrl.searchParams.get('startTime'))).toBeLessThan(
      summarySince * 1000
    )
    expect(logLink).toHaveAttribute('target', '_blank')

    await user.selectOptions(
      screen.getByRole('combobox', { name: '样本时间范围' }),
      'retention'
    )
    expect(screen.getAllByRole('button', { name: /^查看样本/ })).toHaveLength(2)
    await user.click(screen.getByRole('button', { name: 'Chat Completions' }))
    expect(getContextCheckMock).toHaveBeenLastCalledWith(expect.anything(), {
      ...chat,
      result: 'anomaly',
    })
    expect(await screen.findByText('所选时间内暂无样本')).toBeVisible()
  })

  test('样本加载失败后可在原模型重试并查看无法判定原因', async () => {
    const user = userEvent.setup()
    const report = mockContextCheck()
    renderDialog()

    await user.click(await screen.findByRole('tab', { name: '上下文用量检测' }))
    const model = await screen.findByRole('button', { name: /^gpt-6\.2-sol/ })
    getContextCheckMock.mockRejectedValueOnce(new Error('样本读取失败'))
    await user.click(model)
    expect(await screen.findByText('检测样本加载失败')).toBeVisible()
    expect(model).toHaveAttribute('aria-expanded', 'true')
    const retried: ContextCheckReport = {
      ...report,
      rows: [],
      recent: [
        {
          ...detectedSample,
          method: '',
          reason: 'usage_unavailable',
          reported: 0,
          reference: 0,
          difference: 0,
          anomaly: false,
          response_id: undefined,
        },
      ],
    }
    getContextCheckMock.mockResolvedValueOnce(retried)
    await user.click(screen.getByRole('button', { name: 'Retry' }))
    await user.click(
      await screen.findByRole('button', { name: /查看样本.*无法判定/ })
    )
    expect(screen.getByText('上游用量缺失或无效')).toBeVisible()
    expect(
      screen.queryByRole('button', { name: '复制上游响应 ID' })
    ).not.toBeInTheDocument()
  })

  test('从近期问题样本能找到 24 小时内暂无抽检的渠道', async () => {
    const user = userEvent.setup()
    mockContextCheck()
    renderDialog()

    await user.click(await screen.findByRole('tab', { name: '上下文用量检测' }))
    await user.click(
      await screen.findByRole('button', { name: '近期问题样本' })
    )
    await user.click(screen.getByRole('button', { name: /历史线路.*#88/ }))
    await user.click(screen.getByRole('button', { name: /^gpt-6\.2-sol/ }))
    await user.click(screen.getByRole('button', { name: /^查看样本/ }))
    expect(screen.getByText('context-check-older')).toBeVisible()
  })

  test('窄屏从模型返回渠道列表时保留搜索并恢复键盘焦点', async () => {
    const user = userEvent.setup()
    const originalMatchMedia = window.matchMedia
    vi.spyOn(window, 'matchMedia').mockImplementation((query) => ({
      ...originalMatchMedia(query),
      matches:
        query === '(max-width: 767px)' || originalMatchMedia(query).matches,
    }))
    mockContextCheck()
    renderDialog()

    await user.click(await screen.findByRole('tab', { name: '上下文用量检测' }))
    const search = await screen.findByRole('searchbox', { name: /渠道名称/ })
    await user.type(search, '主线路')
    const channel = screen.getByRole('button', { name: /主线路.*#31/ })
    channel.focus()
    await user.keyboard('{Enter}')
    expect(screen.getByRole('button', { name: /^gpt-6\.2-sol/ })).toBeVisible()
    const back = screen.getByRole('button', { name: '返回渠道' })
    expect(back).toHaveFocus()
    await user.keyboard('{Enter}')
    expect(screen.getByRole('button', { name: /主线路.*#31/ })).toHaveFocus()
    expect(search).toHaveValue('主线路')
  })

  test('按用户、API Key、渠道逐层下钻并保留父级筛选', async () => {
    const user = userEvent.setup()
    getRequestStatsMock.mockImplementation(async (query: RequestStatsQuery) => {
      if (query.level === 'user') return result([userRow])
      if (query.level === 'api_key') return result([apiKeyRow])
      return result([channelRow])
    })
    getRequestStatsSettingsMock.mockResolvedValue({
      revision: 1,
      low_input_threshold_k: 10,
      enabled: false,
      disable_rate_percent: 80,
      minimum_known_input_requests: 100,
      started_at: 1,
    })

    renderDialog()

    await user.click(
      (await screen.findAllByRole('button', { name: /alice/ }))[0]
    )
    await user.click(
      (await screen.findAllByRole('button', { name: /key-a/ }))[0]
    )

    expect(await screen.findByText(/channel-a/)).toBeVisible()
    await waitFor(() => {
      const query = getRequestStatsMock.mock.calls.at(
        -1
      )?.[0] as RequestStatsQuery
      expect(query).toMatchObject({
        level: 'channel',
        user_id: 7,
        api_key_id: 9,
      })
    })
  })
})
