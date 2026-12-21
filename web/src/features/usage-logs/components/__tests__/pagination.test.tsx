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
import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, test, vi } from 'vitest'

import { SectionPageLayout } from '@/components/layout'
import { api } from '@/lib/api'
import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

import { usageLogSchema } from '../../data/schema'
import { UsageLogsProvider } from '../usage-logs-provider'
import { UsageLogsTable } from '../usage-logs-table'

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  useAuthStore.setState(useAuthStore.getInitialState(), true)
  localStorage.clear()
})

async function renderPages(search: string, supportsSkipTotal = true) {
  useAuthStore
    .getState()
    .auth.setUser({ id: 7, username: 'viewer', role: ROLE.USER })
  const pages: URLSearchParams[] = []
  const stats: URLSearchParams[] = []
  vi.spyOn(window, 'scrollTo').mockImplementation(() => {})
  vi.spyOn(api, 'get').mockImplementation(async (url) => {
    const { pathname, searchParams } = new URL(url, 'http://localhost')
    let data: unknown = {}
    if (pathname === '/api/log/self/stat') {
      stats.push(searchParams)
      data = { quota: 100, rpm: 2, tpm: 10 }
    } else if (pathname === '/api/log/self') {
      pages.push(searchParams)
      const page = Number(searchParams.get('p'))
      const record = usageLogSchema.parse({
        id: page,
        type: 2,
        created_at: 1788840000,
        content: '',
        model_name: `page-${page}`,
        user_id: 7,
        quota: 100,
        other: '{}',
      })
      const total =
        supportsSkipTotal && searchParams.get('skip_total') === '1' ? -1 : 301
      data = { items: [record], total }
    }
    return { data: { success: true, data } }
  })
  const root = createRootRoute()
  const auth = createRoute({ getParentRoute: () => root, id: '_authenticated' })
  const logs = createRoute({
    getParentRoute: () => auth,
    path: '/usage-logs/$section',
    component: () => (
      <UsageLogsProvider>
        <SectionPageLayout>
          <SectionPageLayout.Content>
            <UsageLogsTable logCategory='common' />
          </SectionPageLayout.Content>
        </SectionPageLayout>
      </UsageLogsProvider>
    ),
    validateSearch: (value: Record<string, unknown>) => value,
  })
  const router = createRouter({
    routeTree: root.addChildren([auth.addChildren([logs])]),
    history: createMemoryHistory({
      initialEntries: [`/usage-logs/common?${search}`],
    }),
  })
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, staleTime: 10000 } },
  })
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
  await screen.findByText('301')
  await waitFor(() => expect(client.isFetching()).toBe(0))
  return { pages, stats, client, router }
}

test('paging reuses the count and usage totals, while an explicit search recomputes both', async () => {
  const user = userEvent.setup()
  const { pages, stats, client } = await renderPages(
    'startTime=1000&endTime=2000'
  )
  expect(pages[0].has('skip_total')).toBe(false)
  expect(stats).toHaveLength(1)
  await user.click(screen.getByRole('button', { name: 'Go to next page' }))
  await waitFor(() => expect(pages.at(-1)?.get('p')).toBe('2'))
  await waitFor(() => expect(client.isFetching()).toBe(0))
  expect(pages.at(-1)?.get('skip_total')).toBe('1')
  expect(stats).toHaveLength(1)
  expect(screen.getByRole('button', { name: 'Go to next page' })).toBeEnabled()

  await user.click(screen.getByRole('button', { name: 'Search' }))
  await waitFor(() => expect(pages.at(-1)?.get('p')).toBe('1'))
  await waitFor(() => expect(client.isFetching()).toBe(0))
  expect(pages.at(-1)?.has('skip_total')).toBe(false)
  expect(pages).toHaveLength(3)
  expect(stats).toHaveLength(2)
  expect(stats[1].get('start_timestamp')).toBe('1')
  expect(stats[1].get('end_timestamp')).toBe('2')
})

test('landing on a later page without a prior total still requests an exact count', async () => {
  const { pages, stats } = await renderPages('page=2')
  expect(pages[0].get('p')).toBe('2')
  expect(pages[0].has('skip_total')).toBe(false)
  expect(stats).toHaveLength(1)
})

test('returning to the first page refetches rows without repeating the aggregate queries', async () => {
  const user = userEvent.setup()
  const { pages, stats, client } = await renderPages('')
  await user.click(screen.getByRole('button', { name: 'Go to next page' }))
  await waitFor(() => expect(pages.at(-1)?.get('p')).toBe('2'))
  await user.click(screen.getByRole('button', { name: 'Go to previous page' }))
  await waitFor(() => expect(pages.at(-1)?.get('p')).toBe('1'))
  await waitFor(() => expect(client.isFetching()).toBe(0))
  expect(pages.at(-1)?.get('skip_total')).toBe('1')
  expect(stats).toHaveLength(1)
})

test('changing page size reuses the count, but a different filter starts a new search', async () => {
  const { pages, stats, client, router } = await renderPages('pageSize=20')
  await router.navigate({
    to: '/usage-logs/$section',
    params: { section: 'common' },
    search: { pageSize: 50 },
  })
  await waitFor(() => expect(pages.at(-1)?.get('page_size')).toBe('50'))
  await waitFor(() => expect(client.isFetching()).toBe(0))
  expect(pages.at(-1)?.get('skip_total')).toBe('1')
  expect(stats).toHaveLength(1)
  await router.navigate({
    to: '/usage-logs/$section',
    params: { section: 'common' },
    search: { pageSize: 50, model: 'test-model' },
  })
  await waitFor(() =>
    expect(pages.at(-1)?.get('model_name')).toBe('test-model')
  )
  await waitFor(() => expect(client.isFetching()).toBe(0))
  expect(pages.at(-1)?.has('skip_total')).toBe(false)
  expect(stats).toHaveLength(2)
  expect(stats[1].get('model_name')).toBe('test-model')
})

test('a server returning the count on every page remains compatible', async () => {
  const user = userEvent.setup()
  const { pages, client } = await renderPages('', false)
  await user.click(screen.getByRole('button', { name: 'Go to next page' }))
  await waitFor(() => expect(pages.at(-1)?.get('p')).toBe('2'))
  await waitFor(() => expect(client.isFetching()).toBe(0))
  expect(screen.getByText('301')).toBeVisible()
  expect(screen.getByRole('button', { name: 'Go to next page' })).toBeEnabled()
})
