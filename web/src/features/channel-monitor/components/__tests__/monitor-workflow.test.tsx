import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, test } from 'vitest'

import { api } from '@/lib/api'

import { ChannelMonitor } from '../../index'
import type { ChannelStatusProbeChannel } from '../../types'
import { ChannelStatusProbeView } from '../channel-status-probe-view'

const originalAdapter = api.defaults.adapter
let client: QueryClient

afterEach(() => {
  api.defaults.adapter = originalAdapter
  client?.clear()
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
  await act(async () => { await client.refetchQueries({ queryKey: ['channel-monitor-performance'] }) })
  expect(await screen.findByText(/性能统计刷新失败，当前显示/)).toBeVisible()
})
