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
import { formatNumber, formatTimestampToDate } from '@/lib/format'

import type {
  ChannelMonitorSmartScheduleRoute,
  ChannelMonitorSmartScheduleRouteSnapshotStatus,
  ChannelMonitorSmartScheduleScoreDetails,
} from '../types'
import type { ChannelMonitorSmartScheduleRoutePlacement } from './smart-schedule-summary'

export function formatFixedOrderRank(
  order: ChannelMonitorSmartScheduleRoute['fixed_order']
): string {
  if (!order) return '未知'
  return order.rank > 0
    ? `第 ${formatNumber(order.rank, 'zh-CN')} 顺位`
    : '名单外'
}

export function formatFixedOrderDecision(
  order: ChannelMonitorSmartScheduleRoute['fixed_order']
): string {
  if (!order) return '路由状态未知'
  return order.reason || '暂无调度说明'
}

export function isSmartScheduleRoutingAvailable(
  snapshot: ChannelMonitorSmartScheduleRouteSnapshotStatus | undefined
): boolean {
  return (
    snapshot?.available === true && !snapshot.stale && !snapshot.protection_mode
  )
}

const adaptiveHealthLabels = {
  '': '未知',
  unknown: '未知',
  healthy: '健康',
  observation: '观察',
  pressure: '压力',
  high_risk: '高风险',
}

export function formatSmartScheduleWindowHealth(
  health: ChannelMonitorSmartScheduleScoreDetails['health'] | undefined
): { state: string; pressure: string; ratios: string } | null {
  if (!health?.evidence) return null
  return {
    state: adaptiveHealthLabels[health.state] ?? '未知',
    pressure: `${(health.pressure * 100).toFixed(1)}%`,
    ratios: `错误 ${health.error_request_percent.toFixed(1)}% / 首字告警 ${health.first_token_warning_request_percent.toFixed(1)}% / 风险 ${health.risk_request_percent.toFixed(1)}% / 健康 ${health.healthy_request_percent.toFixed(1)}%`,
  }
}

export const CHANNEL_MONITOR_SMART_SCHEDULE_PERMANENT_UNTIL = 2 ** 52

export function channelMonitorSmartScheduleUntilIsPermanent(
  until?: number
): boolean {
  return (
    until != null && until >= CHANNEL_MONITOR_SMART_SCHEDULE_PERMANENT_UNTIL
  )
}

export function formatChannelMonitorSmartScheduleUntil(until?: number): string {
  if (channelMonitorSmartScheduleUntilIsPermanent(until)) return '永久'
  return formatTimestampToDate(until)
}

export type ChannelMonitorSmartScheduleTemporaryTrafficKind =
  | ''
  | 'insufficient_samples'
  | 'adaptive_sampling'

export function getChannelMonitorSmartScheduleTemporaryTrafficLabel(
  kind: ChannelMonitorSmartScheduleTemporaryTrafficKind
) {
  if (kind === 'insufficient_samples') return '统一探索采样'
  if (kind === 'adaptive_sampling') return '自适应备援采样'
  return '无临时流量'
}

export function formatChannelMonitorSmartScheduleTemporaryTraffic(
  kind: ChannelMonitorSmartScheduleTemporaryTrafficKind,
  targetPercent: number
) {
  if (!kind) return '-'
  return `${getChannelMonitorSmartScheduleTemporaryTrafficLabel(kind)} · 目标 ${targetPercent.toFixed(1)}%`
}

export function formatChannelMonitorSmartScheduleEstimatedShare(
  placement: ChannelMonitorSmartScheduleRoutePlacement | undefined
) {
  if (placement?.estimatedShare != null) {
    return `${(placement.estimatedShare * 100).toFixed(1)}%`
  }
  if (placement?.role === 'backup') {
    return '0%'
  }
  return '-'
}
