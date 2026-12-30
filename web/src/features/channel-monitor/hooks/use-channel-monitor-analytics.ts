import { useQuery } from '@tanstack/react-query'

import { getChannelMonitorAnalytics } from '../api'
import {
  CHANNEL_MONITOR_MANUAL_REFRESH_QUERY_OPTIONS,
  CHANNEL_MONITOR_PROFIT_REUSE_MS,
  canReuseTodayChannelProfit,
} from '../lib/query-options'
import type { ChannelMonitorAnalyticsQuery } from '../types-analytics'

export function useChannelMonitorAnalytics(
  request: ChannelMonitorAnalyticsQuery,
  enabled = true
) {
  const reuse = canReuseTodayChannelProfit(request)
  return useQuery({
    queryKey: ['channel-monitor', 'analytics', request],
    queryFn: ({ client, queryKey }) => {
      if (
        (request.metric === 'profit' || request.metric === 'overview') &&
        client.getQueryState(queryKey)?.isInvalidated
      ) {
        return getChannelMonitorAnalytics(request, 'refresh')
      }
      return getChannelMonitorAnalytics(request, reuse ? 'reuse' : undefined)
    },
    enabled,
    staleTime: 0,
    ...CHANNEL_MONITOR_MANUAL_REFRESH_QUERY_OPTIONS,
    gcTime: reuse ? CHANNEL_MONITOR_PROFIT_REUSE_MS : 0,
    refetchOnMount: 'always',
  })
}
