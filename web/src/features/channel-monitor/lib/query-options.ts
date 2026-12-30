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
import {
  queryOptions,
  type QueryClient,
  type QueryFilters,
} from '@tanstack/react-query'

import {
  getChannelMonitorConcurrency,
  getChannelMonitorOverview,
  getChannelMonitorPerformance,
  getChannelMonitorSmartScheduleRoutes,
} from '../api'
import type {
  ChannelMonitorPerformanceRangeMinutes,
  ChannelMonitorPerformanceRangeSource,
} from '../types'
import type {
  ChannelMonitorAnalyticsQuery,
  ChannelMonitorAnalyticsResponse,
} from '../types-analytics'
import { formatChannelMonitorBeijingDate } from './cost-date'

export const CHANNEL_MONITOR_MANUAL_REFRESH_QUERY_OPTIONS = {
  retry: false,
  refetchInterval: false,
  refetchIntervalInBackground: false,
  refetchOnWindowFocus: false,
  refetchOnReconnect: false,
  gcTime: 0,
} as const

export const CHANNEL_MONITOR_ACTIVE_REFETCH_INTERVAL_MS = 1000
export const CHANNEL_MONITOR_PROFIT_REUSE_MS = 10_000

export function canReuseTodayChannelProfit(
  request: ChannelMonitorAnalyticsQuery
) {
  if (request.metric !== 'profit' && request.metric !== 'overview') return false
  if (
    request.metric === 'profit' &&
    ((request.sort ?? 'profit') !== 'profit' ||
      request.direction === 'asc' ||
      request.onlyLoss ||
      (request.page ?? 1) !== 1)
  ) {
    return false
  }
  const now = Date.now()
  return (
    request.groupBy === 'channel' &&
    request.channelId == null &&
    request.userId == null &&
    request.apiKeyId == null &&
    request.apiKeyKey == null &&
    request.modelKey == null &&
    !request.model &&
    !request.search &&
    request.from === formatChannelMonitorBeijingDate(new Date(now)) &&
    request.to === formatChannelMonitorBeijingDate(new Date(now + 86_400_000))
  )
}

export const CHANNEL_MONITOR_DIAGNOSTICS_QUERY_KEY = [
  'channel-monitor',
  'diagnostics',
] as const

export function getChannelMonitorActiveRefetchInterval(active: boolean) {
  return active ? CHANNEL_MONITOR_ACTIVE_REFETCH_INTERVAL_MS : false
}

export function shouldRefreshChannelMonitorViewOnEnter(
  previousView: ChannelMonitorManualRefreshView | null,
  currentView: ChannelMonitorManualRefreshView
) {
  return previousView !== null && previousView !== currentView
}

export const CHANNEL_MONITOR_SMART_SCHEDULE_QUERY_KEY = [
  'channel-monitor',
  'smart-schedule',
  'routes',
] as const

export const CHANNEL_MONITOR_CONCURRENCY_QUERY_KEY = [
  'channel-monitor',
  'concurrency',
] as const

export const CHANNEL_MONITOR_SMART_SCHEDULE_EXECUTIONS_QUERY_KEY = [
  'channel-monitor-smart-schedule-executions',
] as const

export const CHANNEL_MONITOR_TASK_HISTORY_QUERY_KEY = [
  'channel-monitor-task-history',
] as const

export type ChannelMonitorManualRefreshView =
  | 'channels'
  | 'groups'
  | 'models'
  | 'status-probe'
  | 'smart-schedule'

export type ChannelMonitorManualRefreshScope = {
  view: ChannelMonitorManualRefreshView
  onViewEnter?: boolean
  taskHistoryOpen?: boolean
  smartScheduleHistoryOpen?: boolean
}

export function getChannelMonitorManualRefreshScopeKey(
  scope: ChannelMonitorManualRefreshScope
) {
  return `${scope.view}:${scope.taskHistoryOpen ? 'task-history' : ''}:${scope.smartScheduleHistoryOpen ? 'smart-schedule-history' : ''}`
}

export function shouldCoalesceChannelMonitorManualRefresh(props: {
  currentScope: string
  previousScope: string | null
  inFlight: boolean
}) {
  return props.currentScope === props.previousScope && props.inFlight
}

type ChannelMonitorRefreshTarget = {
  queryKey: readonly unknown[]
  exact?: boolean
}

function getChannelMonitorManualRefreshTargets(
  scope: ChannelMonitorManualRefreshScope
): ChannelMonitorRefreshTarget[] {
  const targets: ChannelMonitorRefreshTarget[] = [
    { queryKey: ['channel-monitor'], exact: true },
    { queryKey: ['channel-monitor', 'health'], exact: true },
    { queryKey: CHANNEL_MONITOR_DIAGNOSTICS_QUERY_KEY, exact: true },
    { queryKey: CHANNEL_MONITOR_CONCURRENCY_QUERY_KEY, exact: true },
    { queryKey: ['channel-monitor', 'limit-groups'], exact: true },
    { queryKey: ['channel-monitor-performance'] },
    { queryKey: ['channel-monitor', 'success', 'today'], exact: true },
    { queryKey: CHANNEL_MONITOR_SMART_SCHEDULE_QUERY_KEY },
  ]
  if (scope.view === 'status-probe') {
    targets.push({ queryKey: ['channel-monitor', 'status-probe'] })
    targets.push({ queryKey: ['channel-monitor', 'passive', 'status'] })
  } else if (scope.view === 'groups') {
    targets.push({ queryKey: ['channel-monitor', 'passive', 'group'] })
  }
  if (scope.taskHistoryOpen) {
    targets.push({ queryKey: CHANNEL_MONITOR_TASK_HISTORY_QUERY_KEY })
  }
  if (scope.smartScheduleHistoryOpen) {
    targets.push({
      queryKey: CHANNEL_MONITOR_SMART_SCHEDULE_EXECUTIONS_QUERY_KEY,
    })
  }
  return targets
}

export function channelMonitorAnalyticsFilters(
  scope: 'profit' | 'other' | 'view'
): QueryFilters {
  return {
    queryKey: ['channel-monitor', 'analytics'],
    type: 'active',
    predicate: (query) => {
      const request = query.queryKey[2] as ChannelMonitorAnalyticsQuery
      const profit =
        request?.metric === 'profit' || request?.metric === 'overview'
      if (scope === 'other') return !profit
      if (!profit || scope === 'profit') return profit
      if (
        !canReuseTodayChannelProfit(request) ||
        query.state.status !== 'success'
      ) {
        return true
      }
      // Reusing an older server snapshot must not start a second 10s window.
      const result = query.state.data as {
        data?: ChannelMonitorAnalyticsResponse
      }
      const generatedAt = result?.data?.generated_at
      const updated = query.state.dataUpdatedAt
      const since = generatedAt
        ? Math.min(updated, generatedAt * 1000)
        : updated
      return Date.now() - since >= CHANNEL_MONITOR_PROFIT_REUSE_MS
    },
  }
}

export function refetchChannelMonitorAnalytics(
  queryClient: QueryClient,
  scope: 'profit' | 'other' | 'view'
) {
  const filters = channelMonitorAnalyticsFilters(scope)
  if (scope === 'profit') {
    queryClient.removeQueries({ ...filters, type: 'inactive' })
    return queryClient.invalidateQueries(filters, { cancelRefetch: false })
  }
  return queryClient.refetchQueries(filters, { cancelRefetch: false })
}

export async function refetchChannelMonitorQueries(
  queryClient: QueryClient,
  scope: ChannelMonitorManualRefreshScope,
  onDashboardSettled?: () => void
) {
  const dashboard = getChannelMonitorManualRefreshTargets(scope).map(
    ({ queryKey, exact }) =>
      queryClient.refetchQueries(
        { queryKey, exact, type: 'active' },
        { cancelRefetch: false }
      )
  )
  dashboard.push(refetchChannelMonitorAnalytics(queryClient, 'other'))
  // The toolbar only waits for live data. An action that changes the data
  // still needs the full promise to queue a fresh read after this snapshot.
  await Promise.all([
    Promise.all(dashboard).finally(onDashboardSettled),
    refetchChannelMonitorAnalytics(
      queryClient,
      scope.onViewEnter ? 'view' : 'profit'
    ),
  ])
}

export function getChannelMonitorOverviewQueryOptions() {
  return queryOptions({
    queryKey: ['channel-monitor'],
    queryFn: getChannelMonitorOverview,
    staleTime: 0,
    ...CHANNEL_MONITOR_MANUAL_REFRESH_QUERY_OPTIONS,
    refetchOnMount: 'always',
  })
}

export function getChannelMonitorConcurrencyQueryOptions(enabled = true) {
  return queryOptions({
    queryKey: CHANNEL_MONITOR_CONCURRENCY_QUERY_KEY,
    queryFn: getChannelMonitorConcurrency,
    enabled,
    staleTime: 0,
    ...CHANNEL_MONITOR_MANUAL_REFRESH_QUERY_OPTIONS,
    refetchOnMount: 'always',
  })
}

export function getChannelMonitorPerformanceQueryOptions(
  minutes: ChannelMonitorPerformanceRangeMinutes,
  source: ChannelMonitorPerformanceRangeSource,
  active = true
) {
  return queryOptions({
    queryKey: ['channel-monitor-performance', source, minutes],
    queryFn: () => getChannelMonitorPerformance(minutes),
    enabled: active,
    staleTime: 0,
    ...CHANNEL_MONITOR_MANUAL_REFRESH_QUERY_OPTIONS,
    refetchOnMount: 'always',
  })
}

export function isChannelMonitorPerformanceQueryActive(view: string) {
  return view !== 'status-probe'
}

export function getChannelStatusProbeHistoryLatestExecutionKey(
  page: number,
  latestExecutionId: number
) {
  return page === 1 ? latestExecutionId : 0
}

export function getChannelMonitorSmartScheduleQueryOptions(
  metrics: boolean = true
) {
  return queryOptions({
    queryKey: [
      ...CHANNEL_MONITOR_SMART_SCHEDULE_QUERY_KEY,
      metrics ? 'metrics' : 'summary',
    ],
    queryFn: () => getChannelMonitorSmartScheduleRoutes(metrics),
    staleTime: 0,
    ...CHANNEL_MONITOR_MANUAL_REFRESH_QUERY_OPTIONS,
    refetchOnMount: 'always',
  })
}
