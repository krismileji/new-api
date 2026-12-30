import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, test, vi } from 'vitest'

import { api } from '@/lib/api'
import { useChannelMonitorPrivacyStore } from '@/stores/channel-monitor-privacy-store'

import { ChannelMonitor } from '../../index'
import type { ChannelStatusProbeChannel } from '../../types'
import type { ChannelPassiveView } from '../../types-passive'
import { ChannelStatusProbeView } from '../channel-status-probe-view'

const originalAdapter = api.defaults.adapter
let client: QueryClient

afterEach(() => {
  vi.useRealTimers()
  api.defaults.adapter = originalAdapter
  client?.clear()
  useChannelMonitorPrivacyStore.setState({ enabled: false })
  localStorage.clear()
})

function createChannel(
  id: number,
  name: string,
  groups: string[],
  models: string[]
): ChannelStatusProbeChannel {
  return {
    id,
    name,
    type: 1,
    channel_status: 1,
    remark: '',
    groups,
    cost_ratio: 1,
    supported_models: models,
    allows_custom_model: false,
    config: {
      id,
      channel_id: id,
      enabled: true,
      models,
      interval_seconds: 300,
      display_value: 60,
      display_unit: 'minute',
      record_sample: false,
      next_run_at: 0,
      manual_request_id: '',
      manual_requested_at: 0,
      revision: 1,
      running_trigger: '',
      running_run_id: '',
      running_started_at: 0,
      created_at: 1,
      updated_at: 1,
    },
    health_status: 'pending',
    running: false,
    latest: null,
    avg_first_token_ms: null,
    avg_tps: null,
    model_statuses: [],
    configured_model_count: models.length,
  }
}

test('批量提交显示失败渠道及原因，重试仅提交失败渠道', async () => {
  const requests: string[] = []
  let failing = true
  const channels = [
    createChannel(1, '渠道一', ['default'], ['model']),
    createChannel(2, '渠道二', ['default'], ['model']),
  ]
  api.defaults.adapter = async (config) => {
    let data: unknown = {
      success: true,
      data: {
        channels,
        groups: ['default'],
        models: ['model'],
        models_by_group: { default: ['model'] },
        summary: {},
        server_now: 1000,
      },
    }
    if (config.method === 'post') {
      requests.push(config.url ?? '')
      data =
        config.url?.includes('/2/') && failing
          ? { success: false, message: '上游暂不可用' }
          : { success: true, data: { manual_request_id: 'queued' } }
    }
    return { config, status: 200, statusText: 'OK', headers: {}, data }
  }
  client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <ChannelStatusProbeView channelOrder={[1, 2]} />
    </QueryClientProvider>
  )
  const user = userEvent.setup()
  await waitFor(() =>
    expect(
      screen.getByRole('button', { name: '批量执行已启用状态检测' })
    ).toBeEnabled()
  )
  await user.click(
    screen.getByRole('button', { name: '批量执行已启用状态检测' })
  )
  await user.click(screen.getByRole('button', { name: '确认执行' }))
  expect(await screen.findByText('渠道二：上游暂不可用')).toBeVisible()
  expect(requests).toHaveLength(2)
  failing = false
  await user.click(screen.getByRole('button', { name: '重试失败项' }))
  await waitFor(() =>
    expect(
      screen.queryByText('以下渠道未成功提交探测：')
    ).not.toBeInTheDocument()
  )
  expect(requests).toEqual([
    '/api/channel_monitor/status/channel/1/run',
    '/api/channel_monitor/status/channel/2/run',
    '/api/channel_monitor/status/channel/2/run',
  ])
})

test('分组视图开启截图隐私后收起业务周期卡片和已打开的历史弹窗', async () => {
  const item: ChannelPassiveView = {
    target: {
      id: 'member-17',
      scope: 'group_member',
      channel_id: 17,
      group_name: '私有分组',
      model_name: 'test-model',
      interval_seconds: 60,
      config_revision: 1,
      effective_at: 1,
    },
    periods: [],
  }
  api.defaults.adapter = async (config) => {
    const responses: Record<string, unknown> = {
      '/api/channel_monitor/': { channels: [], groups: [] },
      '/api/channel_monitor/passive': { items: [item], total: 1, page: 1 },
      '/api/channel_monitor/passive/member-17/versions': [item.target],
      '/api/channel_monitor/passive/member-17/history': item,
    }
    const data = responses[config.url ?? '']
    if (!data) throw new Error('offline')
    return {
      config,
      status: 200,
      statusText: 'OK',
      headers: {},
      data: { success: true, data },
    }
  }
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={client}>
      <ChannelMonitor />
    </QueryClientProvider>
  )
  const user = userEvent.setup()
  await user.click(await screen.findByRole('tab', { name: /分组/ }))
  expect(await screen.findByText(/私有分组 · 渠道 17/)).toBeVisible()
  await user.click(screen.getByRole('button', { name: '查看历史汇总' }))
  const history = await screen.findByRole('dialog', { name: /业务周期历史/ })
  act(() => useChannelMonitorPrivacyStore.getState().setEnabled(true))
  expect(history).not.toBeInTheDocument()
  expect(screen.queryByText(/私有分组 · 渠道 17/)).not.toBeInTheDocument()
  expect(screen.queryByText('查看历史汇总')).not.toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: '显示敏感信息' }))
  expect(await screen.findByText(/私有分组 · 渠道 17/)).toBeVisible()
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
})

test('渠道总览刷新完成后可再次刷新，未完成的利润查询不会重复发起', async () => {
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(new Date('2026-09-28T00:00:02+08:00'))
  let releaseOverview!: () => void
  let releaseProfit!: () => void
  const overview = new Promise<void>((resolve) => {
    releaseOverview = resolve
  })
  const profit = new Promise<void>((resolve) => {
    releaseProfit = resolve
  })
  let overviewRefreshes = 0
  let profitRefreshes = 0
  const profitRequests: string[] = []
  let refreshing = false
  api.defaults.adapter = async (config) => {
    let data: unknown
    if (config.url === '/api/channel_monitor/') {
      if (refreshing) {
        overviewRefreshes++
        await overview
      }
      data = { channels: [], groups: [] }
    } else if (config.params?.metric === 'profit') {
      profitRequests.push(config.params.profit_snapshot)
      if (refreshing) {
        profitRefreshes++
        await profit
      }
      data = {
        items: [],
        scope_summary: { cost_nano_cny: refreshing ? 2e9 : 1e9 },
        generated_at: refreshing ? 1790524812 : 1790524800,
        profit_snapshot_source: refreshing ? 'fresh' : 'cached',
        coverage: { status: 'complete', reasons: [] },
      }
    } else {
      throw new Error('offline')
    }
    return {
      config,
      status: 200,
      statusText: 'OK',
      headers: {},
      data: { success: true, data },
    }
  }
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={client}>
      <ChannelMonitor />
    </QueryClientProvider>
  )
  const user = userEvent.setup()
  await screen.findByText('¥1.0000')
  expect(screen.getByText('核对 00:00:00 · 缓存')).toBeVisible()
  await user.click(screen.getByRole('tab', { name: /分组/ }))
  expect(profitRequests).toEqual(['reuse'])
  await user.click(screen.getByRole('tab', { name: /^渠道 / }))
  const refresh = await screen.findByRole('button', { name: '刷新' })
  await waitFor(() => expect(refresh).toBeEnabled())
  refreshing = true
  try {
    await user.click(refresh)
    await waitFor(() => expect(profitRefreshes).toBe(1))
    expect(overviewRefreshes).toBe(1)
    expect(refresh).toBeDisabled()
    expect(refresh).toHaveAttribute('aria-busy', 'true')

    releaseOverview()
    await waitFor(() => expect(refresh).toBeEnabled())
    expect(refresh).toHaveAttribute('aria-busy', 'false')
    expect(screen.getByText('¥1.0000')).toBeVisible()
    expect(screen.getByText('正在核对…')).toBeVisible()
    expect(screen.getByText('上次核对 00:00:00')).toBeVisible()
    await user.click(refresh)
    await waitFor(() => expect(overviewRefreshes).toBe(2))
    await waitFor(() => expect(refresh).toBeEnabled())
    expect(profitRefreshes).toBe(1)
    expect(profitRequests).toEqual(['reuse', 'refresh'])
  } finally {
    releaseOverview()
    releaseProfit()
  }
  expect(await screen.findByText('¥2.0000')).toBeVisible()
  expect(screen.getByText('本次核对 00:00:12')).toBeVisible()
  expect(screen.queryByText('正在核对…')).not.toBeInTheDocument()
})

test('刷新失败保留时间提示，编辑设置不因总览刷新而丢失', async () => {
  let failing = false
  api.defaults.adapter = async (config) => {
    if (
      failing ||
      !['/api/channel_monitor/', '/api/channel_monitor/performance'].includes(
        config.url ?? ''
      )
    ) {
      throw new Error('offline')
    }
    return {
      config,
      status: 200,
      statusText: 'OK',
      headers: {},
      data: {
        success: true,
        data: {
          channels: [],
          items: [],
          groups: [],
          routes: [],
          group_order: [],
          settings: undefined,
        },
      },
    }
  }
  client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <ChannelMonitor />
    </QueryClientProvider>
  )
  const user = userEvent.setup()
  await user.click(await screen.findByRole('button', { name: '配置管理' }))
  await user.click(screen.getByRole('menuitem', { name: '渠道监控设置' }))
  const dialog = await screen.findByRole('dialog', { name: '渠道监控设置' })
  const input = within(dialog).getAllByRole('spinbutton')[0]
  await user.clear(input)
  await user.type(input, '37')
  act(() =>
    client.setQueryData(['channel-monitor'], {
      success: true,
      data: { channels: [], settings: { auto_update_interval_minutes: 99 } },
    })
  )
  expect(input).toHaveValue(37)
  expect(input).toBeInTheDocument()
  await user.click(within(dialog).getByRole('button', { name: '取消' }))
  failing = true
  await act(async () => {
    await client.refetchQueries({ queryKey: ['channel-monitor'], exact: true })
  })
  expect(await screen.findByText(/总览刷新失败，当前显示/)).toBeVisible()
  await act(async () => {
    await client.refetchQueries({ queryKey: ['channel-monitor-performance'] })
  })
  expect(await screen.findByText(/性能统计刷新失败，当前显示/)).toBeVisible()
})
