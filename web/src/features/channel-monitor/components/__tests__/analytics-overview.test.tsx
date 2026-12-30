import { QueryClientProvider } from '@tanstack/react-query'
import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import { expect, test, vi } from 'vitest'

import { ChannelMonitorAnalyticsDialog } from '../channel-monitor-analytics-dialog'
import {
  analyticsItem,
  analyticsMetrics,
  analyticsResponse,
  renderAnalyticsQuery,
  type AnalyticsParams,
} from './analytics-query.fixture'

function overviewResponse(params: AnalyticsParams) {
  const summary = {
    ...analyticsMetrics,
    income_nano_cny: 12e9,
    cost_nano_cny: 3e9,
    profit_nano_cny: 9e9,
    profit_rate: 0.75,
    profit_confirmed: true,
    unresolved_count: 0,
  }
  let items = [analyticsItem('7', { ...summary, channel_id: 7 })]
  if (params.group_by === 'day') items = []
  if (params.group_by === 'user') {
    items = [
      analyticsItem('31', { ...summary, user_id: 31, user_name: 'alice' }),
    ]
  }
  if (params.group_by === 'api_key') {
    items = [
      analyticsItem('201', {
        ...summary,
        api_key_id: 201,
        api_key_name: '生产 Key',
      }),
    ]
  }
  return analyticsResponse(params, items, { summary, scope_summary: summary })
}

test('the overview shows cost, profit, success and cache metrics in the same row of one table', async () => {
  renderAnalyticsQuery('profit', overviewResponse, undefined, {
    showRequestOverview: true,
  })

  const dialog = screen.getByRole('dialog', { name: '成本、利润与请求概览' })
  const channel = await screen.findAllByRole('button', {
    name: '查看渠道 A明细',
  })
  expect(channel).toHaveLength(1)
  expect(screen.getAllByRole('table')).toHaveLength(1)
  const row = within(screen.getByRole('row', { name: /渠道 A/ }))
  expect(row.getByText('¥3.0000')).toBeVisible()
  expect(row.getByText('¥9.0000')).toBeVisible()
  expect(row.getByText('90.0%')).toBeVisible()
  expect(row.getByText('40.0%')).toBeVisible()
  expect(row.getAllByRole('cell')).toHaveLength(9)
  expect(dialog).toHaveClass('sm:max-w-[96rem]', 'overflow-y-auto')
  expect(screen.getByRole('table').parentElement).toHaveClass('overflow-x-auto')
  expect(screen.getAllByRole('button', { name: '下一页' })).toHaveLength(1)
  expect(screen.getAllByLabelText('搜索分析明细')).toHaveLength(1)
})

test.each([null, undefined])(
  'expanding a model with %s coverage reasons keeps user and API key metrics visible',
  async (reasons) => {
    const { requests } = renderAnalyticsQuery(
      'profit',
      (params) => {
        const response = overviewResponse(params)
        if (params.group_by === 'model') {
          return {
            ...response,
            items: [
              analyticsItem('model-a', {
                ...response.summary,
                model_key: 'model-a',
                model_name: 'model-a',
              }),
            ],
          }
        }
        if (params.group_by === 'user' || params.group_by === 'api_key') {
          return {
            ...response,
            coverage: { ...response.coverage, reasons },
          }
        }
        return response
      },
      undefined,
      { showRequestOverview: true }
    )

    const channel = await screen.findByRole('button', {
      name: '查看渠道 A明细',
    })
    fireEvent.click(channel)
    const model = await screen.findByRole('button', {
      name: '查看model-a明细',
    })
    fireEvent.click(model)
    const user = await screen.findByRole('button', { name: '查看alice明细' })
    expect(model).toHaveAttribute('aria-expanded', 'true')
    const userRow = within(screen.getByRole('row', { name: /alice/ }))
    expect(userRow.getByText('¥9.0000')).toBeVisible()
    expect(userRow.getByText('75.0%')).toBeVisible()
    expect(userRow.getByText('40.0%')).toBeVisible()

    fireEvent.click(user)
    expect(await screen.findByText('生产 Key')).toBeVisible()
    const keyRow = within(screen.getByRole('row', { name: /生产 Key/ }))
    expect(keyRow.getByText('¥9.0000')).toBeVisible()
    expect(keyRow.getByText('90.0%')).toBeVisible()
    expect(channel).toHaveAttribute('aria-expanded', 'true')
    expect(screen.getAllByRole('table')).toHaveLength(1)
    expect(requests).toContainEqual(
      expect.objectContaining({
        metric: 'overview',
        group_by: 'api_key',
        channel_id: 7,
        model: 'model-a',
        user_id: 31,
      })
    )
  }
)

test.each([null, undefined])(
  'overview coverage with %s reasons preserves partial warnings and estimated profit',
  async (reasons) => {
    renderAnalyticsQuery(
      'profit',
      (params) => {
        const response = overviewResponse(params)
        const coverage = {
          ...response.coverage,
          status: 'partial' as const,
          reasons,
        }
        return {
          ...response,
          coverage,
          request_coverage: { ...coverage },
          summary: { ...response.summary, profit_confirmed: false },
          scope_summary: { ...response.scope_summary, profit_confirmed: false },
          items: response.items.map((item) => ({
            ...item,
            profit_confirmed: false,
          })),
        }
      },
      undefined,
      { showRequestOverview: true }
    )

    await screen.findByRole('button', { name: '查看渠道 A明细' })
    const row = within(screen.getByRole('row', { name: /渠道 A/ }))
    expect(row.getByText('¥9.0000')).toBeVisible()
    expect(row.getByText('暂估')).toBeVisible()
    expect(screen.getByText('请求统计覆盖不完整')).toBeVisible()
    fireEvent.click(screen.getByRole('button', { name: '统计说明' }))
    expect(screen.getByText('利润覆盖不完整')).toBeVisible()
  }
)

test('the unified table preserves date and search when expanding a user to API keys', async () => {
  const { requests } = renderAnalyticsQuery(
    'profit',
    (params) => {
      const response = overviewResponse(params)
      if (params.group_by === 'channel') response.total = 21
      return response
    },
    undefined,
    { showRequestOverview: true }
  )
  await screen.findByText('所选日期暂无利润记录')
  fireEvent.click(await screen.findByRole('button', { name: '下一页' }))
  await screen.findByText('第 2 / 2 页')
  const beforeDateChange = requests.length
  fireEvent.click(screen.getByRole('button', { name: '统计日期范围' }))
  fireEvent.change(screen.getByLabelText('开始日期'), {
    target: { value: '2026-09-01' },
  })
  fireEvent.change(screen.getByLabelText('结束日期'), {
    target: { value: '2026-09-03' },
  })
  fireEvent.click(screen.getByRole('button', { name: '应用' }))
  await screen.findByText('第 1 / 2 页')
  const changed = requests.slice(beforeDateChange)
  expect(changed).toHaveLength(2)
  expect(changed).toContainEqual(
    expect.objectContaining({
      metric: 'profit',
      group_by: 'day',
      from: '2026-09-01',
      to: '2026-09-04',
    })
  )
  fireEvent.click(screen.getByRole('button', { name: 'API Key 明细' }))
  fireEvent.change(screen.getByLabelText('搜索分析明细'), {
    target: { value: 'alice' },
  })
  await waitFor(() =>
    expect(requests).toContainEqual(
      expect.objectContaining({
        metric: 'overview',
        group_by: 'user',
        from: '2026-09-01',
        to: '2026-09-04',
        search: 'alice',
        sort: 'cache_utilization',
        direction: 'desc',
      })
    )
  )
  fireEvent.click(await screen.findByRole('button', { name: '查看alice明细' }))
  await screen.findByRole('button', { name: '查看生产 Key明细' })
  const row = within(screen.getByRole('row', { name: /生产 Key/ }))
  expect(row.getByText('¥3.0000')).toBeVisible()
  expect(row.getByText('90.0%')).toBeVisible()
  expect(row.getByText('40.0%')).toBeVisible()
  expect(screen.getAllByRole('table')).toHaveLength(1)
  expect(requests).toContainEqual(
    expect.objectContaining({
      metric: 'overview',
      group_by: 'api_key',
      user_id: 31,
      from: '2026-09-01',
      to: '2026-09-04',
      search: 'alice',
      sort: 'cache_utilization',
      direction: 'desc',
    })
  )
})

test('sorting request metrics and changing pages applies to the whole overview', async () => {
  const { requests } = renderAnalyticsQuery(
    'profit',
    (params) => ({ ...overviewResponse(params), total: 21 }),
    undefined,
    { showRequestOverview: true }
  )
  expect(
    await screen.findByRole('columnheader', { name: /流式缓存利用率/ })
  ).toHaveAttribute('aria-sort', 'descending')
  fireEvent.click(
    await screen.findByRole('button', { name: /按上游成功率排序/ })
  )
  await waitFor(() =>
    expect(requests).toContainEqual(
      expect.objectContaining({
        metric: 'overview',
        sort: 'success_rate',
        page: 1,
      })
    )
  )
  await waitFor(() =>
    expect(screen.getByRole('button', { name: '下一页' })).toBeEnabled()
  )
  fireEvent.click(screen.getByRole('button', { name: '下一页' }))
  await waitFor(() =>
    expect(requests).toContainEqual(
      expect.objectContaining({
        metric: 'overview',
        sort: 'success_rate',
        page: 2,
      })
    )
  )
  expect(screen.getAllByRole('table')).toHaveLength(1)
  fireEvent.click(screen.getByRole('button', { name: '仅看已确认亏损' }))
  await waitFor(() =>
    expect(requests).toContainEqual(
      expect.objectContaining({
        metric: 'overview',
        sort: 'success_rate',
        page: 1,
        only_loss: true,
      })
    )
  )
  expect(requests.filter((request) => request.only_loss)).toHaveLength(1)
})

test('single-day overview reuses the full profit summary across paging, sorting and refresh', async () => {
  let income = 12e9
  const { requests } = renderAnalyticsQuery(
    'profit',
    (params) => {
      const response = overviewResponse(params)
      const scope = {
        ...response.scope_summary,
        profit_day_start: Date.parse(`${params.from}T00:00:00+08:00`) / 1000,
        income_nano_cny: income,
        profit_nano_cny: income - 3e9,
      }
      return {
        ...response,
        scope_summary: scope,
        total: 21,
        generated_at: income === 12e9 ? 1790524800 : 1790524812,
        profit_snapshot_source: income === 12e9 ? 'cached' : 'fresh',
      }
    },
    undefined,
    { showRequestOverview: true }
  )
  const trend = await screen.findByRole('region', { name: '利润历史趋势' })
  fireEvent.click(within(trend).getByText('查看每日数值'))
  expect(within(trend).getByText('¥9.0000')).toBeVisible()
  expect(requests).toHaveLength(1)
  expect(requests[0].profit_snapshot).toBe('reuse')
  expect(screen.getByText('核对 00:00:00 · 缓存')).toBeVisible()
  fireEvent.click(await screen.findByRole('button', { name: '下一页' }))
  await screen.findByText('第 2 / 2 页')
  const beforeSort = requests.length
  fireEvent.click(screen.getByRole('button', { name: /按流式缓存利用率排序/ }))
  await screen.findByText('第 1 / 2 页')
  expect(
    screen.getByRole('columnheader', { name: /流式缓存利用率/ })
  ).toHaveAttribute('aria-sort', 'ascending')
  expect(requests.slice(beforeSort)).toEqual([
    expect.objectContaining({
      metric: 'overview',
      sort: 'cache_utilization',
      direction: 'asc',
      profit_snapshot: 'reuse',
      page: 1,
    }),
  ])

  const beforeRefresh = requests.length
  income = 15e9
  fireEvent.click(screen.getByRole('button', { name: '刷新核对' }))
  const updated = await screen.findByRole('region', { name: '利润历史趋势' })
  expect(await within(updated).findByText('¥15.0000')).toBeInTheDocument()
  expect(screen.getByText('本次核对 00:00:12')).toBeVisible()
  expect(requests.slice(beforeRefresh)).toEqual([
    expect.objectContaining({
      metric: 'overview',
      direction: 'asc',
      page: 1,
      profit_snapshot: 'refresh',
    }),
  ])
  expect(requests.some((request) => request.group_by === 'day')).toBe(false)
})

test('reopening a recent overview shows the previous row while fetching fresh request metrics', async () => {
  let release!: () => void
  const pending = new Promise<void>((resolve) => {
    release = resolve
  })
  let reopened = false
  const view = renderAnalyticsQuery(
    'profit',
    async (params) => {
      const response = overviewResponse(params)
      if (reopened && params.metric === 'overview') {
        await pending
        response.items[0].actual_success_rate = 0.8
      }
      return response
    },
    undefined,
    { showRequestOverview: true }
  )
  await screen.findByText('所选日期暂无利润记录')
  await screen.findByRole('row', { name: /渠道 A/ })
  vi.useFakeTimers()
  try {
    view.rerender(<div />)
    await vi.advanceTimersByTimeAsync(1000)
  } finally {
    vi.useRealTimers()
  }
  reopened = true
  view.rerender(
    <QueryClientProvider client={view.client}>
      <ChannelMonitorAnalyticsDialog
        open
        metric='profit'
        channels={[{ id: 7, name: '渠道 A' }]}
        showRequestOverview
        onOpenChange={() => undefined}
      />
    </QueryClientProvider>
  )
  const row = within(screen.getByRole('row', { name: /渠道 A/ }))
  expect(row.getByText('90.0%')).toBeVisible()
  await act(async () => release())
  expect(await row.findByText('80.0%')).toBeVisible()
})

test('request-only activity has no daily profit point or second lookup', async () => {
  const { requests } = renderAnalyticsQuery(
    'profit',
    (params) => {
      const response = overviewResponse(params)
      const scope = { ...analyticsMetrics, profit_day_start: null }
      return { ...response, scope_summary: scope }
    },
    undefined,
    { showRequestOverview: true }
  )
  await screen.findByText('所选日期暂无利润记录')
  expect(requests).toHaveLength(1)
})

test('a failed overview retries as one table with all metrics', async () => {
  let unavailable = true
  renderAnalyticsQuery(
    'profit',
    (params) => {
      if (params.group_by !== 'day' && unavailable) {
        throw new Error('统计暂不可用')
      }
      return overviewResponse(params)
    },
    undefined,
    { showRequestOverview: true }
  )
  await screen.findByText('统计加载失败')
  unavailable = false
  fireEvent.click(screen.getByRole('button', { name: '重试' }))
  await screen.findByRole('button', { name: '查看渠道 A明细' })
  expect(
    within(screen.getByRole('row', { name: /渠道 A/ })).getByText('40.0%')
  ).toBeVisible()
  expect(screen.getAllByRole('table')).toHaveLength(1)
})

test('missing request coverage leaves request cells unknown while keeping financial values in the same row', async () => {
  renderAnalyticsQuery(
    'profit',
    (params) => {
      const response = overviewResponse(params)
      return {
        ...response,
        request_coverage: {
          ...response.coverage,
          status: 'partial',
          reasons: ['daily_checkpoint_missing'],
        },
        items: response.items.map((item) => ({
          ...item,
          request_metrics_available: false,
        })),
      }
    },
    undefined,
    { showRequestOverview: true }
  )
  await screen.findByRole('button', { name: '查看渠道 A明细' })
  const row = within(screen.getByRole('row', { name: /渠道 A/ }))
  expect(row.getByText('¥3.0000')).toBeVisible()
  expect(row.queryByText('90.0%')).not.toBeInTheDocument()
  expect(row.getAllByTitle('请求统计尚未完整，不能确认此行数据')).toHaveLength(
    4
  )
  expect(screen.getByText('请求统计覆盖不完整')).toBeVisible()
})
