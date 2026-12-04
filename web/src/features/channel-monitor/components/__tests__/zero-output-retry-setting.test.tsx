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
import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, test } from 'vitest'

import { api } from '@/lib/api'

import { ZeroOutputRetrySetting } from '../zero-output-retry-setting'

const originalAdapter = api.defaults.adapter
let client: QueryClient

afterEach(() => {
  cleanup()
  client?.clear()
  api.defaults.adapter = originalAdapter
})

function show(initial: boolean, failure?: 'read' | 'write') {
  const state = {
    options: { RetryTimes: '2', RetryZeroOutputEnabled: String(initial) },
    failure,
    writes: [] as Record<string, string>[],
  }
  api.defaults.adapter = async (config) => {
    expect(config.url).toBe('/api/option/request_policy')
    const write = config.method === 'patch'
    const failed = state.failure === (write ? 'write' : 'read')
    if (write) {
      const body = JSON.parse(String(config.data)) as {
        options: Record<string, string>
      }
      state.writes.push(body.options)
      if (!failed) Object.assign(state.options, body.options)
    }
    return {
      config,
      status: 200,
      statusText: 'OK',
      headers: {},
      data: {
        success: !failed,
        message: failed ? '设置操作失败' : '',
        data: { options: { ...state.options } },
      },
    }
  }
  client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <ZeroOutputRetrySetting />
    </QueryClientProvider>
  )
  return state
}

test('reads the existing value and saves only the zero output option in both directions', async () => {
  const state = show(true)
  const toggle = screen.getByRole('switch', { name: '输出为零时自动重试' })
  await waitFor(() =>
    expect(toggle).not.toHaveAttribute('aria-disabled', 'true')
  )
  expect(toggle).toBeChecked()
  await userEvent.click(toggle)
  await waitFor(() => expect(toggle).not.toBeChecked())
  await userEvent.click(toggle)
  await waitFor(() => expect(toggle).toBeChecked())
  expect(state.writes).toEqual([
    { RetryZeroOutputEnabled: 'false' },
    { RetryZeroOutputEnabled: 'true' },
  ])
  expect(state.options.RetryTimes).toBe('2')
})

test('a failed save keeps the previous setting and allows another attempt', async () => {
  const state = show(false, 'write')
  const toggle = screen.getByRole('switch', { name: '输出为零时自动重试' })
  await waitFor(() =>
    expect(toggle).not.toHaveAttribute('aria-disabled', 'true')
  )
  await userEvent.click(toggle)
  await waitFor(() => expect(state.writes).toHaveLength(1))
  await waitFor(() =>
    expect(toggle).not.toHaveAttribute('aria-disabled', 'true')
  )
  expect(toggle).not.toBeChecked()
  state.failure = undefined
  await userEvent.click(toggle)
  await waitFor(() => expect(toggle).toBeChecked())
})

test('a failed read disables editing until the setting is reloaded', async () => {
  const state = show(true, 'read')
  await screen.findByRole('alert')
  const toggle = screen.getByRole('switch', { name: '输出为零时自动重试' })
  expect(toggle).toHaveAttribute('aria-disabled', 'true')
  state.failure = undefined
  await userEvent.click(screen.getByRole('button', { name: '重新加载' }))
  await waitFor(() =>
    expect(toggle).not.toHaveAttribute('aria-disabled', 'true')
  )
  expect(toggle).toBeChecked()
  expect(state.writes).toEqual([])
})
