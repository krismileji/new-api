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
  Alert02Icon,
  Cancel01Icon,
  PauseIcon,
  PinIcon,
  PlayIcon,
  Search01Icon,
  ViewIcon,
} from '@hugeicons/core-free-icons'
import { HugeiconsIcon } from '@hugeicons/react'
import { type ReactElement, useMemo, useState } from 'react'

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  InputGroup,
  InputGroupAddon,
  InputGroupButton,
  InputGroupInput,
} from '@/components/ui/input-group'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Spinner } from '@/components/ui/spinner'
import { Switch } from '@/components/ui/switch'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'
import { formatNumber, formatTimestampToDate } from '@/lib/format'
import { cn } from '@/lib/utils'

import { DEFAULT_CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_CONTROLS } from '../constants'
import { formatMonitorRatio } from '../lib/format'
import {
  formatChannelMonitorSmartScheduleEstimatedShare,
  formatChannelMonitorSmartScheduleTemporaryTraffic,
  formatChannelMonitorSmartScheduleUntil,
  formatFixedOrderDecision,
  formatFixedOrderRank,
  formatSmartScheduleWindowHealth,
  getChannelMonitorSmartScheduleTemporaryTrafficLabel,
} from '../lib/smart-schedule-display'
import { getChannelMonitorSmartScheduleSamplingOrderLabel } from '../lib/smart-schedule-options'
import {
  channelMonitorSmartScheduleKTokensToTokens,
  channelMonitorSmartScheduleTokensToKTokens,
  formatChannelMonitorSmartScheduleKTokens,
} from '../lib/smart-schedule-prompt-tokens'
import {
  channelMonitorSmartScheduleRouteKey,
  channelMonitorSmartScheduleRouteIsTrafficPaused,
  channelMonitorSmartScheduleRouteParticipates,
  channelMonitorSmartScheduleRouteCandidateChannelId,
  channelMonitorSmartScheduleRouteRuntimePriority,
  channelMonitorSmartScheduleRouteRuntimeState,
  channelMonitorSmartScheduleRouteRuntimeWeight,
  compareChannelMonitorSmartScheduleRoutesByAttention,
  getChannelMonitorSmartSchedulePoolStatus,
  getChannelMonitorSmartScheduleRouteDisplayStatus,
  type ChannelMonitorSmartSchedulePoolStatus,
  type ChannelMonitorSmartSchedulePoolSummary,
  type ChannelMonitorSmartScheduleRouteDisplayStatus,
  type ChannelMonitorSmartScheduleRoutePlacement,
} from '../lib/smart-schedule-summary'
import type {
  ChannelMonitorItem,
  ChannelMonitorSmartScheduleGroupPolicy,
  ChannelMonitorSmartScheduleRoute,
  ChannelMonitorSmartScheduleRoutePerformance,
  ChannelMonitorSmartScheduleRouteStability,
  ChannelMonitorSmartScheduleSampleItem,
} from '../types'
import { ChannelMonitorSmartScheduleFixedOrderSummary } from './channel-monitor-smart-schedule-fixed-order-summary'
import { ChannelMonitorSmartSchedulePrimaryControls } from './channel-monitor-smart-schedule-primary-controls'
import {
  ChannelMonitorSmartScheduleRouteDetails,
  ChannelMonitorSmartScheduleRouteStatus,
} from './channel-monitor-smart-schedule-route-details'

export type ChannelMonitorSmartSchedulePoolView = {
  summary: ChannelMonitorSmartSchedulePoolSummary
  routes: ChannelMonitorSmartScheduleRoute[]
}

type ChannelMonitorSmartSchedulePoolProps = {
  pool: ChannelMonitorSmartSchedulePoolView
  policy: ChannelMonitorSmartScheduleGroupPolicy | undefined
  channelsById: ReadonlyMap<number, ChannelMonitorItem>
  placements: ReadonlyMap<string, ChannelMonitorSmartScheduleRoutePlacement>
  performanceByRoute?: ReadonlyMap<
    string,
    ChannelMonitorSmartScheduleRoutePerformance
  >
  businessPerformanceByRoute?: ReadonlyMap<
    string,
    ChannelMonitorSmartScheduleRoutePerformance
  >
  stabilityByRoute?: ReadonlyMap<
    string,
    ChannelMonitorSmartScheduleRouteStability
  >
  samplesByRoute?: ReadonlyMap<string, ChannelMonitorSmartScheduleSampleItem>
  realtimeDegraded: boolean
  metricsUnavailable?: boolean
  routingAvailable?: boolean
  refreshFailed?: boolean
  updateRouteKey: string | null
  groupPauseKey: string | null
  rateLimitCooldownKey: string | null
  updateDisabled: boolean
  onParticipationChange: (
    route: ChannelMonitorSmartScheduleRoute,
    checked: boolean
  ) => void
  onClearProtection: (route: ChannelMonitorSmartScheduleRoute) => void
  onEditFixedOrder?: (route?: ChannelMonitorSmartScheduleRoute) => void
  onSetPrimary: (route: ChannelMonitorSmartScheduleRoute) => void
  onClearPrimary: (route: ChannelMonitorSmartScheduleRoute) => void
  onGroupPauseChange: (
    route: ChannelMonitorSmartScheduleRoute,
    durationMinutes: number | null
  ) => void
  onRateLimitCooldownChange: (route: ChannelMonitorSmartScheduleRoute) => void
}

type RouteFilter = 'all' | 'traffic' | 'attention' | 'backup' | 'excluded'
type TrafficScope = 'current_traffic' | 'recent_traffic'
type RouteSort = 'channel' | 'schedule' | 'traffic' | 'score' | 'cost' | 'name'

const ROUTE_FILTER_OPTIONS = [
  { value: 'all', label: '全部状态' },
  { value: 'traffic', label: '近 5 分钟有流量（含重试）' },
  { value: 'attention', label: '需要关注' },
  { value: 'backup', label: '备用渠道' },
  { value: 'excluded', label: '未参与' },
]

const ROUTE_SORT_OPTIONS = [
  { value: 'channel', label: '渠道视图顺序' },
  { value: 'schedule', label: '调度顺序' },
  { value: 'traffic', label: '预计流量从高到低' },
  { value: 'score', label: '当前窗口预计得分从高到低' },
  { value: 'cost', label: '成本倍率从低到高' },
  { value: 'name', label: '渠道名称' },
]

const ATTENTION_STATUSES =
  new Set<ChannelMonitorSmartScheduleRouteDisplayStatus>([
    'degraded',
    'probing',
    'insufficient_samples',
    'adaptive_sampling',
    'failed',
    'rate_limited',
    'paused',
    'unavailable',
  ])

function getPoolStatusVariant(status: ChannelMonitorSmartSchedulePoolStatus) {
  if (
    status === '稳定性降级' ||
    status === '稳定性降级 · 托底中' ||
    status === '最近失败'
  ) {
    return 'destructive'
  }
  if (
    status === '稳定性试放' ||
    status === '统一采样' ||
    status === '保本兜底接管' ||
    status === '流量已暂停' ||
    status === '部分流量暂停' ||
    status === '部分可调度'
  ) {
    return 'warning'
  }
  if (status === '正常') return 'secondary'
  return 'outline'
}

function formatSampleMode(
  policy: ChannelMonitorSmartScheduleGroupPolicy | undefined
) {
  if (!policy || policy.sample_mode === 'off') return '样本补充关闭'
  if (policy.sample_mode === 'traffic') {
    const maxPromptTokens =
      policy.exploration_max_prompt_tokens ??
      channelMonitorSmartScheduleKTokensToTokens(
        DEFAULT_CHANNEL_MONITOR_SMART_SCHEDULE_POLICY_CONTROLS.explorationMaxPromptKTokens
      )
    return maxPromptTokens === 0
      ? `探索流量 ${policy.exploration_traffic_percent}% · 无限制`
      : `探索流量 ${policy.exploration_traffic_percent}% · ≤ ${formatChannelMonitorSmartScheduleKTokens(
          channelMonitorSmartScheduleTokensToKTokens(maxPromptTokens)
        )}`
  }
  return `每 ${policy.probe_interval_minutes} 分钟文本探测`
}

function formatSamplingOrder(
  policy: ChannelMonitorSmartScheduleGroupPolicy | undefined
) {
  if (!policy) return '采样顺序 -'
  return `采样顺序 ${getChannelMonitorSmartScheduleSamplingOrderLabel(
    policy.sampling_order,
    true
  )}`
}

function routeMatchesFilter(
  route: ChannelMonitorSmartScheduleRoute,
  placement: ChannelMonitorSmartScheduleRoutePlacement | undefined,
  filter: RouteFilter,
  scope: TrafficScope
) {
  if (filter === 'all') return true
  if (filter === 'traffic') {
    const traffic = route[scope]
    return (
      !!traffic &&
      (traffic.first_count > 0 ||
        ('retry_count' in traffic && traffic.retry_count > 0))
    )
  }
  const status = getChannelMonitorSmartScheduleRouteDisplayStatus(
    route,
    placement
  )
  if (filter === 'attention') return ATTENTION_STATUSES.has(status)
  if (filter === 'backup') {
    return status === 'backup'
  }
  return status === 'excluded'
}

function compareNullableDescending(
  first: number | null | undefined,
  second: number | null | undefined
) {
  if (first == null && second == null) return 0
  if (first == null) return 1
  if (second == null) return -1
  return second - first
}

function RouteSamples(props: {
  route: ChannelMonitorSmartScheduleRoute
  metricsUnavailable?: boolean
  performance?: ChannelMonitorSmartScheduleRoutePerformance
  businessPerformance?: ChannelMonitorSmartScheduleRoutePerformance
  stability?: ChannelMonitorSmartScheduleRouteStability
  samples?: ChannelMonitorSmartScheduleSampleItem
}): ReactElement {
  if (props.metricsUnavailable || props.route.metrics_unavailable) {
    return <span className='text-muted-foreground'>窗口统计暂不可用</span>
  }
  const runtimeState = channelMonitorSmartScheduleRouteRuntimeState(props.route)
  const performanceSamples =
    props.samples?.performance_window ?? props.route.shared_samples
  const stabilitySamples =
    props.samples?.stability_window ?? props.route.shared_samples
  const stabilitySampleCount = props.stability?.sample_count ?? 0
  const performanceSampleCount = props.performance?.sample_count ?? 0
  const businessPerformanceSampleCount =
    props.businessPerformance?.sample_count ?? 0
  const performanceSharedSampleCount = performanceSamples?.sample_count ?? 0
  const stabilitySharedSampleCount = stabilitySamples?.sample_count ?? 0
  if (
    stabilitySampleCount === 0 &&
    performanceSampleCount === 0 &&
    performanceSharedSampleCount === 0 &&
    stabilitySharedSampleCount === 0
  ) {
    return (
      <div className='flex flex-col gap-0.5 text-xs'>
        <span className='text-muted-foreground'>窗口内暂无样本</span>
        <span className='font-medium'>
          样本欠账 {runtimeState.sampling_debt}
        </span>
      </div>
    )
  }

  let stabilityLabel = '稳定性 -'
  if (props.stability?.stability_score != null) {
    stabilityLabel = `稳定分 ${(props.stability.stability_score * 100).toFixed(1)}`
  } else if (props.stability != null) {
    stabilityLabel = `成功率 ${(props.stability.success_rate * 100).toFixed(1)}%`
  }
  const firstTokenMs =
    props.performance?.first_token_p50_ms ??
    props.performance?.average_first_token_ms
  const firstTokenLabel =
    firstTokenMs == null ? 'P50 -' : `P50 ${firstTokenMs.toFixed(0)} ms`
  const tpsLabel =
    props.performance?.average_tps == null
      ? 'TPS -'
      : `TPS ${props.performance.average_tps.toFixed(2)}`
  const rollingStabilityLabel =
    runtimeState.rolling_stability_score == null
      ? '滚动稳定性 -'
      : `滚动稳定性 ${(runtimeState.rolling_stability_score * 100).toFixed(1)} 分 · 慢成功 ${runtimeState.rolling_stability_slow_count}/${runtimeState.rolling_stability_allowed_slow_count}`
  const detail = `稳定性评分窗口 ${stabilitySampleCount} 次，其中测试/探测 ${stabilitySharedSampleCount} 次，${stabilityLabel}；性能窗口有效 ${performanceSampleCount} 次，其中业务 ${businessPerformanceSampleCount} 次、测试/探测 ${performanceSharedSampleCount} 次，${firstTokenLabel}，${tpsLabel}；${rollingStabilityLabel}；样本欠账 ${runtimeState.sampling_debt}`

  return (
    <div className='min-w-0 text-xs tabular-nums' title={detail}>
      <div className='truncate'>
        稳定 {stabilitySampleCount} 次 · {stabilityLabel}
      </div>
      <div className='text-muted-foreground mt-0.5 truncate font-mono'>
        性能 {performanceSampleCount} 次（业务 {businessPerformanceSampleCount}{' '}
        + 测试 {performanceSharedSampleCount}）· {firstTokenLabel} · {tpsLabel}
      </div>
      <div className='mt-0.5 truncate font-medium'>
        样本欠账 {runtimeState.sampling_debt} · {rollingStabilityLabel}
      </div>
    </div>
  )
}

function RouteAdaptiveHealthSummary(props: {
  route: ChannelMonitorSmartScheduleRoute
  placement: ChannelMonitorSmartScheduleRoutePlacement | undefined
  metricsUnavailable?: boolean
}): ReactElement | null {
  if (!props.placement?.isActualPrimary && !props.placement?.isScoringWinner) {
    return null
  }
  const health = formatSmartScheduleWindowHealth(
    props.route.current_window_score_details?.health
  )
  if (props.metricsUnavailable || props.route.metrics_unavailable || !health) {
    return null
  }
  let contextLabel = '当前主渠道'
  if (props.placement.isScoringWinner && !props.placement.isActualPrimary) {
    contextLabel = '评分第一渠道'
  } else if (
    props.placement.isActualPrimary &&
    !props.placement.isScoringWinner
  ) {
    contextLabel = '实际主渠道'
  }
  return (
    <span
      className='text-muted-foreground mt-1 block text-[11px] leading-4'
      title={`${contextLabel}自适应备援秒级窗口状态`}
    >
      {contextLabel}软健康 {health.state} · {health.ratios}
    </span>
  )
}

function ManualPrimaryIndicator(props: {
  route: ChannelMonitorSmartScheduleRoute
}) {
  const runtimeState = channelMonitorSmartScheduleRouteRuntimeState(props.route)
  if (runtimeState.manual_primary_until <= 0) return null

  const degradeLabel = runtimeState.manual_primary_allow_stability_degrade
    ? '允许稳定性降级'
    : '固定期间不降级'
  const sourceLabel = props.route.state.manual_primary_channel_rule
    ? '渠道规则固定至'
    : '管理员固定至'
  const label = `${sourceLabel} ${formatChannelMonitorSmartScheduleUntil(runtimeState.manual_primary_until)} · ${degradeLabel}`
  return (
    <span className='text-primary shrink-0' title={label} aria-label={label}>
      <HugeiconsIcon icon={PinIcon} className='size-3.5' aria-hidden='true' />
    </span>
  )
}

function formatPoolChannelReference(
  routes: readonly ChannelMonitorSmartScheduleRoute[],
  channelId: number
) {
  if (channelId <= 0) return '-'
  const route = routes.find((item) => item.channel_id === channelId)
  if ((route?.logical_channel_id ?? 0) > 0) {
    return `逻辑组 #${route?.logical_channel_id}`
  }
  return route
    ? `${route.channel_name}（ID ${channelId}）`
    : `渠道 ID ${channelId}`
}

function PoolDecisionSummary(props: {
  pool: ChannelMonitorSmartSchedulePoolView
  realtimeDegraded: boolean
}) {
  const summary = props.pool.summary
  const topLayer = summary.actualTopLayerChannelIds
    .map((channelId) =>
      formatPoolChannelReference(props.pool.routes, channelId)
    )
    .join('、')
  const scoringWinnerRoute = props.pool.routes.find(
    (route) =>
      channelMonitorSmartScheduleRouteCandidateChannelId(route) ===
      summary.scoringWinnerChannelId
  )
  const decision =
    scoringWinnerRoute?.current_window_score_details?.decision ??
    props.pool.routes
      .map((route) => route.current_window_score_details?.decision)
      .find((item) => item != null)
  const historicalWinnerRoute = props.pool.routes.find(
    (route) =>
      channelMonitorSmartScheduleRouteCandidateChannelId(route) ===
      summary.historicalScoringWinnerChannelId
  )
  const historicalDecision =
    (historicalWinnerRoute
      ? channelMonitorSmartScheduleRouteRuntimeState(historicalWinnerRoute)
          .last_schedule_score_details?.decision
      : undefined) ??
    props.pool.routes
      .map(
        (route) =>
          channelMonitorSmartScheduleRouteRuntimeState(route)
            .last_schedule_score_details?.decision
      )
      .find((item) => item != null)
  let nonSwitchReason =
    decision?.selection_reason ||
    decision?.reason ||
    historicalDecision?.selection_reason ||
    historicalDecision?.reason ||
    '暂无可用评分决策'
  if (props.realtimeDegraded) {
    nonSwitchReason = '实时链路已降级，当前评分与实际流量可能不同步'
  } else if (summary.degradedFallback) {
    nonSwitchReason =
      '当前可用候选均已降级，按有效评分或降级前顺序托底；失败后按重试策略换路'
  } else if (
    summary.scoringWinnerChannelId > 0 &&
    summary.actualPrimaryChannelId > 0 &&
    summary.scoringWinnerChannelId === summary.actualPrimaryChannelId
  ) {
    nonSwitchReason = '当前无需切换'
  }
  const scoringWinnerLabel =
    summary.scoringWinnerSource === 'current_window'
      ? '当前评分第一'
      : '上次调度评分第一'
  const showHistoricalWinner =
    summary.scoringWinnerSource === 'current_window' &&
    summary.historicalScoringWinnerChannelId > 0

  return (
    <div
      className='bg-muted/10 grid gap-x-5 gap-y-3 border-b px-4 py-3 sm:grid-cols-2 lg:grid-cols-4'
      aria-label='调度池决策结果'
    >
      <div className='min-w-0'>
        <div className='text-muted-foreground text-[11px]'>
          {scoringWinnerLabel}
        </div>
        <div className='mt-0.5 truncate text-xs font-medium'>
          {formatPoolChannelReference(
            props.pool.routes,
            summary.scoringWinnerChannelId
          )}
        </div>
        {showHistoricalWinner ? (
          <div className='text-muted-foreground mt-0.5 truncate text-[11px]'>
            上次调度：
            {formatPoolChannelReference(
              props.pool.routes,
              summary.historicalScoringWinnerChannelId
            )}
          </div>
        ) : null}
      </div>
      <div className='min-w-0'>
        <div className='text-muted-foreground text-[11px]'>
          {summary.degradedFallback ? '当前托底渠道' : '实际主渠道（当前生效）'}
        </div>
        <div className='mt-0.5 truncate text-xs font-medium'>
          {formatPoolChannelReference(
            props.pool.routes,
            summary.actualPrimaryChannelId
          )}
        </div>
      </div>
      <div className='min-w-0'>
        <div className='text-muted-foreground text-[11px]'>实际最高层</div>
        <div className='mt-0.5 text-xs font-medium break-words'>
          {summary.actualHighestPriority == null
            ? '-'
            : `P${summary.actualHighestPriority} · ${topLayer || '未记录渠道'}`}
        </div>
      </div>
      <div className='min-w-0'>
        <div className='text-muted-foreground text-[11px]'>
          {summary.degradedFallback ? '托底原因' : '未切换原因'}
        </div>
        <div className='mt-0.5 text-xs font-medium break-words'>
          {nonSwitchReason}
        </div>
      </div>
    </div>
  )
}

function RouteRank(props: {
  manual: boolean
  route: ChannelMonitorSmartScheduleRoute
  routingAvailable: boolean
}) {
  if (props.manual) {
    return props.routingAvailable
      ? formatFixedOrderRank(props.route.fixed_order)
      : '未知'
  }
  const rank = channelMonitorSmartScheduleRouteRuntimeState(
    props.route
  ).base_rank
  return rank > 0 ? `第 ${formatNumber(rank, 'zh-CN')} 名` : '-'
}

function RouteDecisionBadges(props: {
  manual: boolean
  route: ChannelMonitorSmartScheduleRoute
  placement: ChannelMonitorSmartScheduleRoutePlacement | undefined
}) {
  if (!props.placement) return <span className='text-muted-foreground'>-</span>
  if (props.manual) {
    const order = props.route.fixed_order
    return (
      <div className='flex flex-wrap items-center gap-1 text-xs break-words'>
        {order?.next && <Badge variant='secondary'>下一顺位</Badge>}
        {formatFixedOrderDecision(order)}
      </div>
    )
  }
  return (
    <div className='flex flex-wrap gap-1'>
      {props.placement.isScoringWinner ? (
        <Badge variant='outline'>评分第一</Badge>
      ) : null}
      {props.placement.isActualPrimary ? (
        <Badge>
          {props.placement.isDegradedFallback ? '当前托底渠道' : '实际主渠道'}
        </Badge>
      ) : null}
      {props.placement.isActualTopLayer ? (
        <Badge variant='secondary'>实际最高层</Badge>
      ) : null}
      {!props.placement.isScoringWinner &&
      !props.placement.isActualPrimary &&
      !props.placement.isActualTopLayer ? (
        <span className='text-muted-foreground'>-</span>
      ) : null}
    </div>
  )
}

function RouteTemporaryTraffic(props: {
  route: ChannelMonitorSmartScheduleRoute
}) {
  const runtimeState = channelMonitorSmartScheduleRouteRuntimeState(props.route)
  const samplingOrderLabel = runtimeState.sampling_order
    ? getChannelMonitorSmartScheduleSamplingOrderLabel(
        runtimeState.sampling_order,
        true
      )
    : '-'
  if (!runtimeState.temporary_traffic_kind) {
    return (
      <div className='flex flex-col gap-0.5'>
        <span className='text-muted-foreground'>当前未采样</span>
        {runtimeState.sampling_candidate ? (
          <span className='text-muted-foreground text-[11px]'>
            候选 · 欠账 {runtimeState.sampling_debt} · 顺序 {samplingOrderLabel}
          </span>
        ) : null}
      </div>
    )
  }
  return (
    <div className='flex flex-col gap-0.5'>
      <span className='font-medium'>当前采样渠道</span>
      <span>
        {getChannelMonitorSmartScheduleTemporaryTrafficLabel(
          runtimeState.temporary_traffic_kind
        )}
      </span>
      <span className='text-muted-foreground font-mono'>
        目标 {runtimeState.temporary_traffic_target_percent.toFixed(1)}% · 欠账{' '}
        {runtimeState.sampling_debt} · 顺序 {samplingOrderLabel}
      </span>
    </div>
  )
}

function summarizePoolTraffic(
  routes: readonly ChannelMonitorSmartScheduleRoute[],
  scope: TrafficScope
): {
  available: boolean
  complete: boolean
  first: number
  retries: number
  leaders: string[]
  start: number
} {
  let first = 0
  let retries = 0
  let available = false
  let complete = routes.length > 0
  let highest = 0
  let start = 0
  const leaders: string[] = []
  for (const route of routes) {
    const traffic = route[scope]
    if (!traffic?.complete) complete = false
    if (!traffic) continue
    available = true
    first += traffic.first_count
    if ('retry_count' in traffic) retries += traffic.retry_count
    if ('window_start' in traffic) {
      if (start && start !== traffic.window_start) complete = false
      start = traffic.window_start
    }
    if (traffic.first_count > highest) {
      highest = traffic.first_count
      leaders.length = 0
    }
    if (highest > 0 && traffic.first_count === highest) {
      leaders.push(route.channel_name)
    }
  }
  return { available, complete, first, retries, leaders, start }
}

function formatTrafficCounts(first: number, retries?: number): string {
  const label = `首次 ${formatNumber(first, 'zh-CN')} 次`
  if (retries === undefined) return label
  return `${label} · 重试 ${formatNumber(retries, 'zh-CN')} 次`
}

function firstRequestShare(
  route: ChannelMonitorSmartScheduleRoute,
  scope: TrafficScope,
  poolFirst: number
): number | null {
  const traffic = route[scope]
  if (!traffic || poolFirst <= 0) return null
  return traffic.first_count / poolFirst
}

function RouteTraffic(props: {
  route: ChannelMonitorSmartScheduleRoute
  scope: TrafficScope
  poolFirst: number
  placement: ChannelMonitorSmartScheduleRoutePlacement | undefined
}): ReactElement {
  const traffic = props.route[props.scope]
  const share = firstRequestShare(props.route, props.scope, props.poolFirst)
  return (
    <div className='flex flex-col gap-0.5 tabular-nums'>
      <span>
        预计 {formatChannelMonitorSmartScheduleEstimatedShare(props.placement)}
      </span>
      <span className='font-medium'>
        实际 {share == null ? '—' : `${(share * 100).toFixed(1)}%`}
      </span>
      <span className='text-muted-foreground text-[11px]'>
        {traffic
          ? formatTrafficCounts(
              traffic.first_count,
              'retry_count' in traffic ? traffic.retry_count : undefined
            )
          : '统计暂不可用'}
      </span>
    </div>
  )
}

function TrafficDistribution(props: {
  routes: readonly ChannelMonitorSmartScheduleRoute[]
  getShare: (
    route: ChannelMonitorSmartScheduleRoute
  ) => number | null | undefined
}) {
  const trafficRoutes = props.routes
    .map((route) => ({ route, share: props.getShare(route) }))
    .filter(
      (
        item
      ): item is { route: ChannelMonitorSmartScheduleRoute; share: number } =>
        item.share != null && item.share > 0
    )
    .sort((first, second) => second.share - first.share)
  const visibleTrafficRoutes = trafficRoutes.slice(0, 4)
  const otherTrafficShare = trafficRoutes
    .slice(4)
    .reduce((total, item) => total + item.share, 0)

  if (visibleTrafficRoutes.length === 0) {
    return (
      <div className='text-muted-foreground py-1 text-xs'>当前没有预计流量</div>
    )
  }

  return (
    <div className='grid gap-2'>
      {visibleTrafficRoutes.map((item) => {
        const percentage = item.share * 100
        return (
          <div
            key={channelMonitorSmartScheduleRouteKey(item.route)}
            className='grid grid-cols-[minmax(0,10rem)_minmax(5rem,1fr)_3.75rem] items-center gap-2 text-xs'
          >
            <span className='truncate' title={item.route.channel_name}>
              {item.route.channel_name}
            </span>
            <span className='bg-muted h-1.5 overflow-hidden rounded-full'>
              <span
                className='bg-primary block h-full rounded-full transition-[width] duration-200'
                style={{ width: `${Math.max(2, percentage)}%` }}
              />
            </span>
            <span className='text-right font-mono tabular-nums'>
              {percentage.toFixed(1)}%
            </span>
          </div>
        )
      })}
      {otherTrafficShare > 0 ? (
        <div className='grid grid-cols-[minmax(0,10rem)_minmax(5rem,1fr)_3.75rem] items-center gap-2 text-xs'>
          <span className='text-muted-foreground'>其他渠道</span>
          <span className='bg-muted h-1.5 overflow-hidden rounded-full'>
            <span
              className='bg-muted-foreground/50 block h-full rounded-full'
              style={{ width: `${Math.max(2, otherTrafficShare * 100)}%` }}
            />
          </span>
          <span className='text-right font-mono tabular-nums'>
            {(otherTrafficShare * 100).toFixed(1)}%
          </span>
        </div>
      ) : null}
    </div>
  )
}

function RouteActions(props: {
  route: ChannelMonitorSmartScheduleRoute
  manual: boolean
  disabled: boolean
  detailsExpanded: boolean
  onSetPrimary: (route: ChannelMonitorSmartScheduleRoute) => void
  onClearPrimary: (route: ChannelMonitorSmartScheduleRoute) => void
  onRateLimitCooldownChange: (route: ChannelMonitorSmartScheduleRoute) => void
  rateLimitCooldownKey: string | null
  onOpenDetails: (route: ChannelMonitorSmartScheduleRoute) => void
}) {
  const trafficPaused = channelMonitorSmartScheduleRouteIsTrafficPaused(
    props.route
  )
  const rateLimitPaused =
    (props.route.rate_limit_bypass_until ?? 0) > Date.now() / 1000
  const rateLimitPending =
    props.rateLimitCooldownKey ===
    channelMonitorSmartScheduleRouteKey(props.route)
  return (
    <div className='flex items-center justify-end gap-1'>
      <ChannelMonitorSmartSchedulePrimaryControls
        compact
        manual={props.manual}
        route={props.route}
        disabled={props.disabled}
        onEdit={props.onSetPrimary}
        onClear={props.onClearPrimary}
      />
      <Button
        type='button'
        variant='ghost'
        size='icon-xs'
        className={cn(trafficPaused && 'text-warning')}
        onClick={() => props.onOpenDetails(props.route)}
        aria-label={
          trafficPaused
            ? `恢复 ${props.route.channel_name} 在 ${props.route.group} 分组使用 ${props.route.model} 模型的流量`
            : `暂停 ${props.route.channel_name} 在 ${props.route.group} 分组使用 ${props.route.model} 模型的流量`
        }
        title={trafficPaused ? '恢复路由流量' : '暂停路由流量'}
      >
        <HugeiconsIcon
          icon={trafficPaused ? PlayIcon : PauseIcon}
          aria-hidden='true'
        />
      </Button>
      <Button
        type='button'
        variant='ghost'
        size='icon-xs'
        className={cn(rateLimitPaused && 'text-warning')}
        disabled={props.disabled}
        onClick={() => props.onRateLimitCooldownChange(props.route)}
        aria-label={
          rateLimitPaused
            ? `恢复 ${props.route.channel_name} 在 ${props.route.group} 分组使用 ${props.route.model} 模型的 429 限制`
            : `暂停 ${props.route.channel_name} 在 ${props.route.group} 分组使用 ${props.route.model} 模型的 429 限制`
        }
        title={rateLimitPaused ? '恢复 429 限制' : '暂停 429 限制'}
      >
        {rateLimitPending ? (
          <Spinner className='size-3.5' />
        ) : (
          <HugeiconsIcon icon={Alert02Icon} aria-hidden='true' />
        )}
      </Button>
      <Button
        type='button'
        variant='ghost'
        size='icon-xs'
        onClick={() => props.onOpenDetails(props.route)}
        aria-label={`查看 ${props.route.channel_name} 的调度详情`}
        aria-expanded={props.detailsExpanded}
        aria-controls={`channel-monitor-route-details-${props.route.channel_id}`}
        title='查看调度详情'
      >
        <HugeiconsIcon icon={ViewIcon} aria-hidden='true' />
      </Button>
    </div>
  )
}

export function ChannelMonitorSmartSchedulePool(
  props: ChannelMonitorSmartSchedulePoolProps
) {
  const [query, setQuery] = useState('')
  const [filter, setFilter] = useState<RouteFilter>('all')
  const [selectedSort, setSort] = useState<RouteSort | null>(null)
  const [detailRouteKey, setDetailRouteKey] = useState<string | null>(null)
  const [showHistory, setShowHistory] = useState(false)
  const override = props.policy?.model_fixed_orders?.[props.pool.summary.model]
  const config = override ?? props.policy?.fixed_order
  const hasFixedOrder = props.pool.routes.some((route) => route.fixed_order)
  const manual = config?.mode === 'manual' || hasFixedOrder
  const routingAvailable =
    props.routingAvailable !== false && (!manual || hasFixedOrder)
  const sort = selectedSort ?? (manual ? 'schedule' : 'channel')
  const editOrder = props.onEditFixedOrder ?? props.onSetPrimary
  let trafficLabel = '池内首次请求 · 当前优先级与权重'
  if (manual) trafficLabel = '无亲和绑定的首次请求 · 固定顺序'
  if (props.pool.summary.degradedFallback) {
    trafficLabel = '池内首次请求 · 降级托底'
  }
  const hasCurrent =
    routingAvailable && props.pool.routes.some((route) => route.current_traffic)
  const current = hasCurrent && !showHistory
  const scope: TrafficScope = current ? 'current_traffic' : 'recent_traffic'
  const filterOptions = current
    ? ROUTE_FILTER_OPTIONS.map((item) =>
        item.value === 'traffic'
          ? { ...item, label: '当前策略有首次请求' }
          : item
      )
    : ROUTE_FILTER_OPTIONS
  const status = getChannelMonitorSmartSchedulePoolStatus(props.pool.summary)
  const traffic = useMemo(
    () => summarizePoolTraffic(props.pool.routes, scope),
    [props.pool.routes, scope]
  )
  const poolFirst = traffic.complete ? traffic.first : 0
  const filteredRoutes = useMemo(() => {
    const normalizedQuery = query.trim().toLowerCase()
    return props.pool.routes
      .filter((route) => {
        const key = channelMonitorSmartScheduleRouteKey(route)
        const channel = props.channelsById.get(route.channel_id)
        const remark = channel?.channel_remark || channel?.remark || ''
        const matchesQuery =
          normalizedQuery === '' ||
          route.channel_name.toLowerCase().includes(normalizedQuery) ||
          String(route.channel_id).includes(normalizedQuery) ||
          remark.toLowerCase().includes(normalizedQuery)
        return (
          matchesQuery &&
          routeMatchesFilter(route, props.placements.get(key), filter, scope)
        )
      })
      .sort((first, second) => {
        if (sort === 'channel') return 0
        if (sort === 'schedule' && manual) {
          const firstRank = first.fixed_order?.rank || Number.MAX_SAFE_INTEGER
          const secondRank = second.fixed_order?.rank || Number.MAX_SAFE_INTEGER
          return firstRank - secondRank
        }
        const firstKey = channelMonitorSmartScheduleRouteKey(first)
        const secondKey = channelMonitorSmartScheduleRouteKey(second)
        if (sort === 'traffic') {
          const trafficOrder = compareNullableDescending(
            props.placements.get(firstKey)?.estimatedShare,
            props.placements.get(secondKey)?.estimatedShare
          )
          if (trafficOrder !== 0) return trafficOrder
          return (
            compareChannelMonitorSmartScheduleRoutesByAttention(
              first,
              second,
              props.placements
            ) ||
            first.channel_name.localeCompare(second.channel_name) ||
            first.channel_id - second.channel_id
          )
        }
        if (sort === 'score') {
          return compareNullableDescending(
            first.current_window_score,
            second.current_window_score
          )
        }
        if (sort === 'cost') {
          const firstRatio =
            first.cost_ratio ??
            props.channelsById.get(first.channel_id)?.cost_ratio
          const secondRatio =
            second.cost_ratio ??
            props.channelsById.get(second.channel_id)?.cost_ratio
          if (firstRatio == null && secondRatio == null) return 0
          if (firstRatio == null) return 1
          if (secondRatio == null) return -1
          return firstRatio - secondRatio
        }
        if (sort === 'name') {
          return (
            first.channel_name.localeCompare(second.channel_name) ||
            first.channel_id - second.channel_id
          )
        }
        return (
          compareChannelMonitorSmartScheduleRoutesByAttention(
            first,
            second,
            props.placements
          ) ||
          first.channel_name.localeCompare(second.channel_name) ||
          first.channel_id - second.channel_id
        )
      })
  }, [
    filter,
    manual,
    props.channelsById,
    props.placements,
    props.pool.routes,
    query,
    scope,
    sort,
  ])
  const detailRoute =
    props.pool.routes.find(
      (route) => channelMonitorSmartScheduleRouteKey(route) === detailRouteKey
    ) ?? null
  const detailPlacement =
    detailRoute && routingAvailable
      ? props.placements.get(channelMonitorSmartScheduleRouteKey(detailRoute))
      : undefined
  const detailPerformance = detailRouteKey
    ? props.performanceByRoute?.get(detailRouteKey)
    : undefined
  const detailBusinessPerformance = detailRouteKey
    ? props.businessPerformanceByRoute?.get(detailRouteKey)
    : undefined
  const detailStability = detailRouteKey
    ? props.stabilityByRoute?.get(detailRouteKey)
    : undefined
  const detailChannel = detailRoute
    ? props.channelsById.get(detailRoute.channel_id)
    : undefined
  const detailSamples = detailRouteKey
    ? props.samplesByRoute?.get(detailRouteKey)
    : undefined
  const openDetails = (route: ChannelMonitorSmartScheduleRoute) => {
    setDetailRouteKey(channelMonitorSmartScheduleRouteKey(route))
  }

  return (
    <section
      className='border-border bg-card min-w-0 overflow-hidden rounded-md border'
      aria-label={`${props.pool.summary.model} 调度池`}
    >
      <header className='flex flex-col gap-3 border-b px-4 py-3 lg:flex-row lg:items-center lg:justify-between'>
        <div className='min-w-0'>
          <div className='flex min-w-0 flex-wrap items-center gap-2'>
            <h3
              className='truncate text-sm font-semibold'
              title={props.pool.summary.model}
            >
              {props.pool.summary.model}
            </h3>
            <Badge variant='outline'>
              {manual ? '手动固定' : '自动调度'}
              {override && ' · 模型独立'}
              {!override && manual && ' · 分组默认'}
            </Badge>
            {!routingAvailable ? (
              <Badge variant='warning' className='text-foreground'>
                路由状态未知
              </Badge>
            ) : (
              <Badge variant={getPoolStatusVariant(status)}>{status}</Badge>
            )}
            {props.refreshFailed && (
              <span className='text-muted-foreground text-xs' role='status'>
                窗口数据和实际流量来自上次查询
              </span>
            )}
          </div>
          <p className='text-muted-foreground mt-1 flex flex-wrap gap-x-3 gap-y-0.5 text-xs'>
            {routingAvailable ? (
              <>
                <span>
                  可调度 {props.pool.summary.activeCount}/
                  {props.pool.summary.participatingCount}
                </span>
                <span>
                  {props.pool.summary.topPriority == null
                    ? '无实际最高层'
                    : `实际最高层 P${props.pool.summary.topPriority} · ${props.pool.summary.candidateCount} 条`}
                </span>
              </>
            ) : null}
            {routingAvailable &&
            props.pool.summary.breakEvenFallbackCount > 0 ? (
              <span>
                保本兜底 {props.pool.summary.breakEvenFallbackCount} 条
                {props.pool.summary.breakEvenFallbackFixedCount > 0
                  ? ` · 已固定 ${props.pool.summary.breakEvenFallbackFixedCount} 条`
                  : ''}
              </span>
            ) : null}
            {routingAvailable && props.pool.summary.pausedCount > 0 ? (
              <span>流量暂停 {props.pool.summary.pausedCount} 条</span>
            ) : null}
            {manual ? (
              <span>
                {config?.allow_fallback === false
                  ? '仅固定名单'
                  : '允许名单外兜底'}
              </span>
            ) : (
              <>
                <span>{formatSampleMode(props.policy)}</span>
                <span>{formatSamplingOrder(props.policy)}</span>
              </>
            )}
          </p>
        </div>
        {props.onEditFixedOrder && (
          <Button
            type='button'
            variant='outline'
            size='sm'
            className='self-start'
            disabled={props.updateDisabled}
            onClick={() => props.onEditFixedOrder?.()}
          >
            <HugeiconsIcon
              icon={PinIcon}
              data-icon='inline-start'
              aria-hidden='true'
            />
            编辑渠道顺序
          </Button>
        )}
      </header>

      {routingAvailable && manual && (
        <ChannelMonitorSmartScheduleFixedOrderSummary
          routes={props.pool.routes}
          config={config}
        />
      )}
      {routingAvailable && !manual ? (
        <PoolDecisionSummary
          pool={props.pool}
          realtimeDegraded={props.realtimeDegraded}
        />
      ) : null}

      <div
        role='group'
        aria-label='流量分布对比'
        className='bg-muted/15 grid gap-x-6 gap-y-3 border-b px-4 py-3 lg:grid-cols-2'
      >
        <div className='grid min-w-0 content-start gap-2'>
          <div className='flex flex-wrap items-baseline gap-x-3 gap-y-1'>
            <div className='text-sm font-medium'>预计流量分布</div>
            <span className='text-muted-foreground text-xs'>
              {trafficLabel}
            </span>
          </div>
          {!routingAvailable ? (
            <p className='text-muted-foreground text-xs' role='status'>
              当前路由不可用，预计占比未知
            </p>
          ) : (
            <TrafficDistribution
              routes={props.pool.routes}
              getShare={(route) =>
                props.placements.get(channelMonitorSmartScheduleRouteKey(route))
                  ?.estimatedShare
              }
            />
          )}
          {routingAvailable && manual && (
            <p className='text-muted-foreground text-xs'>
              已有会话命中渠道亲和时，只要原渠道健康且符合当前策略，就可继续使用。实际流量可能与预计占比不同。
            </p>
          )}
          {props.pool.summary.degradedFallback ? (
            <p className='text-muted-foreground text-xs'>
              预计占比按当前分组和模型池的首次请求计算，逻辑组按可用成员权重分配；失败重试、模型匹配和请求限制可能改变实际流量。
            </p>
          ) : null}
        </div>
        <div
          role='group'
          aria-label={
            current ? '实际流量（当前策略）' : '实际流量（近 5 分钟）'
          }
          className='grid min-w-0 content-start gap-2 text-xs'
        >
          <div className='flex flex-wrap items-baseline gap-x-3 gap-y-1'>
            <div className='text-sm font-medium'>实际流量</div>
            {hasCurrent ? (
              <ToggleGroup
                aria-label='实际流量统计范围'
                size='sm'
                variant='outline'
                value={[scope]}
                onValueChange={([value]) => {
                  if (value) setShowHistory(value === 'recent_traffic')
                }}
              >
                <ToggleGroupItem value='current_traffic'>
                  当前策略
                </ToggleGroupItem>
                <ToggleGroupItem value='recent_traffic'>
                  历史 5 分钟
                </ToggleGroupItem>
              </ToggleGroup>
            ) : (
              <span>历史 5 分钟</span>
            )}
            {traffic.available ? (
              <span className='text-muted-foreground tabular-nums'>
                {formatTrafficCounts(
                  traffic.first,
                  current ? undefined : traffic.retries
                )}
              </span>
            ) : null}
          </div>
          {!traffic.available ? (
            <p className='text-muted-foreground'>实际流量暂不可用</p>
          ) : null}
          {traffic.available && !traffic.complete ? (
            <p className='text-foreground border-warning border-l-2 pl-2'>
              统计不完整，仅展示已记录的次数
            </p>
          ) : null}
          {traffic.complete && poolFirst === 0 ? (
            <p className='text-muted-foreground'>暂无首次请求</p>
          ) : null}
          {poolFirst > 0 ? (
            <>
              <TrafficDistribution
                routes={props.pool.routes}
                getShare={(route) => firstRequestShare(route, scope, poolFirst)}
              />
              <p
                className='text-muted-foreground truncate'
                title={traffic.leaders.join('、')}
              >
                首次请求最多{traffic.leaders.length > 1 ? '（并列）' : ''} ·{' '}
                {traffic.leaders.join('、')}
              </p>
            </>
          ) : null}
          <p className='text-muted-foreground'>
            {current
              ? `自 ${formatTimestampToDate(traffic.start)} 起，按首次选路时间统计，最多回看 5 分钟。仅含已记录的业务请求，不含在途请求和重试。`
              : '只统计已记录的业务请求，不含在途请求。按近 5 分钟的结果记录时间统计，含策略切换前的请求，重试单列。'}
          </p>
        </div>
      </div>

      <div className='flex flex-col gap-2 border-b px-3 py-2.5 lg:flex-row lg:items-center'>
        <InputGroup className='lg:max-w-sm'>
          <InputGroupAddon>
            <HugeiconsIcon icon={Search01Icon} aria-hidden='true' />
          </InputGroupAddon>
          <InputGroupInput
            value={query}
            onChange={(event) => setQuery(event.target.value)}
            placeholder='搜索渠道名称、ID 或备注'
            aria-label='搜索调度池渠道'
          />
          {query ? (
            <InputGroupAddon align='inline-end'>
              <InputGroupButton
                size='icon-xs'
                onClick={() => setQuery('')}
                aria-label='清空渠道搜索'
                title='清空搜索'
              >
                <HugeiconsIcon icon={Cancel01Icon} aria-hidden='true' />
              </InputGroupButton>
            </InputGroupAddon>
          ) : null}
        </InputGroup>
        <div className='flex min-w-0 flex-wrap items-center gap-2 lg:ml-auto'>
          <Select
            items={filterOptions}
            value={filter}
            onValueChange={(value) => {
              if (value !== null) setFilter(value as RouteFilter)
            }}
          >
            <SelectTrigger
              size='sm'
              className='w-48 text-xs'
              aria-label='按状态筛选'
            >
              <SelectValue />
            </SelectTrigger>
            <SelectContent alignItemWithTrigger={false}>
              <SelectGroup>
                {filterOptions.map((item) => (
                  <SelectItem key={item.value} value={item.value}>
                    {item.label}
                  </SelectItem>
                ))}
              </SelectGroup>
            </SelectContent>
          </Select>
          <Select
            items={ROUTE_SORT_OPTIONS}
            value={sort}
            onValueChange={(value) => {
              if (value !== null) setSort(value as RouteSort)
            }}
          >
            <SelectTrigger
              size='sm'
              className='w-44 text-xs'
              aria-label='按渠道排序'
            >
              <SelectValue />
            </SelectTrigger>
            <SelectContent alignItemWithTrigger={false}>
              <SelectGroup>
                <SelectItem value='channel'>渠道视图顺序</SelectItem>
                <SelectItem value='schedule'>调度顺序</SelectItem>
                <SelectItem value='traffic'>预计流量从高到低</SelectItem>
                <SelectItem value='score'>当前窗口预计得分从高到低</SelectItem>
                <SelectItem value='cost'>成本倍率从低到高</SelectItem>
                <SelectItem value='name'>渠道名称</SelectItem>
              </SelectGroup>
            </SelectContent>
          </Select>
          <span className='text-muted-foreground ml-auto text-xs tabular-nums lg:ml-1'>
            {filteredRoutes.length === props.pool.routes.length
              ? `共 ${props.pool.routes.length} 条渠道`
              : `显示 ${filteredRoutes.length} / ${props.pool.routes.length} 条`}
          </span>
        </div>
      </div>

      {filteredRoutes.length === 0 ? (
        <div className='px-4 py-10 text-center'>
          <p className='text-sm font-medium'>没有符合条件的渠道</p>
          <p className='text-muted-foreground mt-1 text-xs'>
            调整搜索内容或状态筛选后重试
          </p>
        </div>
      ) : (
        <>
          <div
            className='hidden max-h-[36rem] overflow-auto md:block'
            data-schedule-scroll-region='true'
          >
            <table
              className='w-full min-w-[76rem] table-fixed text-left text-xs tabular-nums'
              data-schedule-route-list='desktop-table'
            >
              <thead className='bg-card/95 sticky top-0 z-10 border-b supports-backdrop-filter:backdrop-blur-sm'>
                <tr className='text-muted-foreground'>
                  <th className='w-[18%] px-3 py-2 font-medium'>渠道</th>
                  <th className='w-[10%] px-2 py-2 font-medium'>状态</th>
                  <th className='w-[9%] px-2 py-2 font-medium'>
                    成本倍率 /{' '}
                    {props.refreshFailed ? '上次预计得分' : '当前预计得分'}
                  </th>
                  <th className='w-[7%] px-2 py-2 font-medium'>
                    {manual ? '固定顺位' : '基础排名'}
                  </th>
                  <th className='w-[9%] px-2 py-2 font-medium'>基础 P / W</th>
                  <th className='w-[9%] px-2 py-2 font-medium'>当前 P / W</th>
                  <th className='w-[14%] px-2 py-2 font-medium'>决策结果</th>
                  <th className='w-[11%] px-2 py-2 font-medium'>当前采样</th>
                  <th className='w-[13%] px-2 py-2 font-medium'>
                    {current ? '首次占比 / 当前策略' : '首次占比 / 近 5 分钟'}
                  </th>
                  <th className='w-[15%] px-2 py-2 font-medium'>
                    窗口数据 / 测试样本
                  </th>
                  <th className='w-[6%] min-w-[4.5rem] px-2 py-2 text-center font-medium'>
                    参与
                  </th>
                  <th className='w-[9rem] min-w-[9rem] px-3 py-2 text-right font-medium'>
                    操作
                  </th>
                </tr>
              </thead>
              <tbody className='divide-y'>
                {filteredRoutes.map((route) => {
                  const key = channelMonitorSmartScheduleRouteKey(route)
                  const channel = props.channelsById.get(route.channel_id)
                  const remark = channel?.channel_remark || channel?.remark
                  const placement = routingAvailable
                    ? props.placements.get(key)
                    : undefined
                  const updatePending = props.updateRouteKey === key
                  const runtimeState =
                    channelMonitorSmartScheduleRouteRuntimeState(route)
                  const runtimePriority =
                    channelMonitorSmartScheduleRouteRuntimePriority(route)
                  const runtimeWeight =
                    channelMonitorSmartScheduleRouteRuntimeWeight(route)
                  return (
                    <tr
                      key={key}
                      className='hover:bg-muted/35 h-15 transition-colors'
                      data-schedule-route-row={route.channel_id}
                    >
                      <td className='px-3 py-2 align-middle'>
                        <button
                          type='button'
                          className='focus-visible:ring-ring/50 block w-full min-w-0 rounded-sm text-left outline-none focus-visible:ring-3'
                          onClick={() => openDetails(route)}
                        >
                          <span className='flex min-w-0 items-center gap-1.5'>
                            <span
                              className='truncate font-medium'
                              title={route.channel_name}
                            >
                              {route.channel_name}
                            </span>
                            {!manual && (
                              <ManualPrimaryIndicator route={route} />
                            )}
                          </span>
                          <span className='text-muted-foreground mt-0.5 block truncate'>
                            ID {route.channel_id} · {remark || '暂无备注'}
                          </span>
                        </button>
                      </td>
                      <td className='px-2 py-2 align-middle'>
                        <div>
                          <ChannelMonitorSmartScheduleRouteStatus
                            route={route}
                            placement={placement}
                            routingAvailable={routingAvailable}
                            onClearProtection={() =>
                              props.onClearProtection(route)
                            }
                          />
                          <RouteAdaptiveHealthSummary
                            route={route}
                            placement={placement}
                            metricsUnavailable={props.metricsUnavailable}
                          />
                        </div>
                      </td>
                      <td className='px-2 py-2 align-middle font-mono'>
                        <span className='block'>
                          {formatMonitorRatio(
                            route.cost_ratio ?? channel?.cost_ratio
                          )}
                        </span>
                        <span
                          className='text-muted-foreground mt-0.5 block truncate text-[11px] whitespace-nowrap'
                          title={`${props.refreshFailed ? '上次查询' : '当前'} ${route.current_window_score == null ? '-' : (route.current_window_score * 100).toFixed(1)} · 最近 ${runtimeState.last_schedule_score == null ? '-' : (runtimeState.last_schedule_score * 100).toFixed(1)}`}
                        >
                          {props.refreshFailed ? '上次查询' : '当前'}{' '}
                          {route.current_window_score == null
                            ? '-'
                            : (route.current_window_score * 100).toFixed(1)}
                          {' · '}
                          {runtimeState.last_schedule_score == null
                            ? '最近 -'
                            : `最近 ${(runtimeState.last_schedule_score * 100).toFixed(1)}`}
                        </span>
                      </td>
                      <td className='px-2 py-2 align-middle font-mono font-medium'>
                        <RouteRank
                          route={route}
                          manual={manual}
                          routingAvailable={routingAvailable}
                        />
                      </td>
                      <td className='px-2 py-2 align-middle font-mono'>
                        {runtimeState.base_rank > 0
                          ? `P${runtimeState.base_priority} · W${runtimeState.base_weight}`
                          : '-'}
                      </td>
                      <td className='px-2 py-2 align-middle font-mono font-medium'>
                        {placement
                          ? `P${runtimePriority} · W${runtimeWeight}`
                          : '未知'}
                      </td>
                      <td className='px-2 py-2 align-middle'>
                        <RouteDecisionBadges
                          manual={manual}
                          route={route}
                          placement={placement}
                        />
                      </td>
                      <td className='px-2 py-2 align-middle'>
                        {placement ? (
                          <RouteTemporaryTraffic route={route} />
                        ) : (
                          '未知'
                        )}
                      </td>
                      <td className='px-2 py-2 align-middle'>
                        <RouteTraffic
                          route={route}
                          scope={scope}
                          poolFirst={poolFirst}
                          placement={placement}
                        />
                      </td>
                      <td className='px-2 py-2 align-middle'>
                        <RouteSamples
                          route={route}
                          metricsUnavailable={props.metricsUnavailable}
                          performance={props.performanceByRoute?.get(key)}
                          businessPerformance={props.businessPerformanceByRoute?.get(
                            key
                          )}
                          stability={props.stabilityByRoute?.get(key)}
                          samples={props.samplesByRoute?.get(key)}
                        />
                      </td>
                      <td className='w-[6%] min-w-[4.5rem] px-2 py-2 text-center align-middle'>
                        <div className='flex items-center justify-center'>
                          {updatePending ? (
                            <Spinner className='size-4' />
                          ) : (
                            <Switch
                              checked={channelMonitorSmartScheduleRouteParticipates(
                                route
                              )}
                              disabled={props.updateDisabled}
                              onCheckedChange={(checked) =>
                                props.onParticipationChange(route, checked)
                              }
                              aria-label={`${route.channel_name} ${route.group} ${route.model} 参与智能调度`}
                            />
                          )}
                        </div>
                      </td>
                      <td className='w-[9rem] min-w-[9rem] px-3 py-2 align-middle'>
                        <RouteActions
                          route={route}
                          manual={manual}
                          disabled={props.updateDisabled}
                          detailsExpanded={detailRouteKey === key}
                          onSetPrimary={editOrder}
                          onClearPrimary={props.onClearPrimary}
                          onRateLimitCooldownChange={
                            props.onRateLimitCooldownChange
                          }
                          rateLimitCooldownKey={props.rateLimitCooldownKey}
                          onOpenDetails={openDetails}
                        />
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>

          <div
            className='max-h-[42rem] divide-y overflow-y-auto md:hidden'
            data-schedule-route-list='mobile-list'
          >
            {filteredRoutes.map((route) => {
              const key = channelMonitorSmartScheduleRouteKey(route)
              const channel = props.channelsById.get(route.channel_id)
              const remark = channel?.channel_remark || channel?.remark
              const placement = routingAvailable
                ? props.placements.get(key)
                : undefined
              const updatePending = props.updateRouteKey === key
              const runtimeState =
                channelMonitorSmartScheduleRouteRuntimeState(route)
              const runtimePriority =
                channelMonitorSmartScheduleRouteRuntimePriority(route)
              const runtimeWeight =
                channelMonitorSmartScheduleRouteRuntimeWeight(route)
              return (
                <article key={key} className='px-3 py-3'>
                  <div className='flex min-w-0 items-start justify-between gap-3'>
                    <button
                      type='button'
                      className='focus-visible:ring-ring/50 min-w-0 flex-1 rounded-sm text-left outline-none focus-visible:ring-3'
                      onClick={() => openDetails(route)}
                    >
                      <span className='flex min-w-0 items-center gap-1.5'>
                        <span className='truncate text-sm font-medium'>
                          {route.channel_name}
                        </span>
                        {!manual && <ManualPrimaryIndicator route={route} />}
                      </span>
                      <span className='text-muted-foreground mt-0.5 block truncate text-xs'>
                        ID {route.channel_id} · {remark || '暂无备注'}
                      </span>
                    </button>
                    <div className='text-right'>
                      <ChannelMonitorSmartScheduleRouteStatus
                        route={route}
                        placement={placement}
                        routingAvailable={routingAvailable}
                        onClearProtection={() => props.onClearProtection(route)}
                      />
                      <RouteAdaptiveHealthSummary
                        route={route}
                        placement={placement}
                        metricsUnavailable={props.metricsUnavailable}
                      />
                    </div>
                  </div>

                  <div className='mt-3 grid grid-cols-2 gap-x-4 gap-y-2 border-y py-2 text-xs'>
                    <div>
                      <span className='text-muted-foreground block'>
                        成本倍率 /{' '}
                        {props.refreshFailed ? '上次预计' : '当前预计'} /
                        最近调度
                      </span>
                      <span className='font-mono font-medium tabular-nums'>
                        {formatMonitorRatio(
                          route.cost_ratio ?? channel?.cost_ratio
                        )}{' '}
                        /{' '}
                        {route.current_window_score == null
                          ? '-'
                          : (route.current_window_score * 100).toFixed(1)}{' '}
                        /{' '}
                        {runtimeState.last_schedule_score == null
                          ? '-'
                          : (runtimeState.last_schedule_score * 100).toFixed(1)}
                      </span>
                    </div>
                    <div>
                      <span className='text-muted-foreground block'>
                        {manual ? '固定顺位' : '基础排名'}
                      </span>
                      <span className='font-mono font-medium'>
                        <RouteRank
                          route={route}
                          manual={manual}
                          routingAvailable={routingAvailable}
                        />
                      </span>
                    </div>
                    <div>
                      <span className='text-muted-foreground block'>
                        基础 P / W
                      </span>
                      <span className='font-mono'>
                        {runtimeState.base_rank > 0
                          ? `P${runtimeState.base_priority} · W${runtimeState.base_weight}`
                          : '-'}
                      </span>
                    </div>
                    <div>
                      <span className='text-muted-foreground block'>
                        当前 P / W
                      </span>
                      <span className='font-mono font-medium'>
                        {placement
                          ? `P${runtimePriority} · W${runtimeWeight}`
                          : '未知'}
                      </span>
                    </div>
                    <div>
                      <span className='text-muted-foreground block'>
                        当前采样
                      </span>
                      <span className='font-medium'>
                        {placement
                          ? formatChannelMonitorSmartScheduleTemporaryTraffic(
                              runtimeState.temporary_traffic_kind,
                              runtimeState.temporary_traffic_target_percent
                            )
                          : '未知'}
                      </span>
                    </div>
                    <div>
                      <span className='text-muted-foreground block'>
                        {current
                          ? '首次占比 / 当前策略'
                          : '首次占比 / 近 5 分钟'}
                      </span>
                      <RouteTraffic
                        route={route}
                        scope={scope}
                        poolFirst={poolFirst}
                        placement={placement}
                      />
                    </div>
                  </div>

                  <div className='mt-2'>
                    <RouteDecisionBadges
                      manual={manual}
                      route={route}
                      placement={placement}
                    />
                  </div>

                  <div className='mt-2 flex items-center justify-between gap-3'>
                    <RouteSamples
                      route={route}
                      metricsUnavailable={props.metricsUnavailable}
                      performance={props.performanceByRoute?.get(key)}
                      businessPerformance={props.businessPerformanceByRoute?.get(
                        key
                      )}
                      stability={props.stabilityByRoute?.get(key)}
                      samples={props.samplesByRoute?.get(key)}
                    />
                    <div className='flex shrink-0 items-center gap-2'>
                      {updatePending ? (
                        <Spinner className='size-4' />
                      ) : (
                        <Switch
                          checked={channelMonitorSmartScheduleRouteParticipates(
                            route
                          )}
                          disabled={props.updateDisabled}
                          onCheckedChange={(checked) =>
                            props.onParticipationChange(route, checked)
                          }
                          aria-label={`${route.channel_name} ${route.group} ${route.model} 参与智能调度`}
                        />
                      )}
                      <RouteActions
                        route={route}
                        manual={manual}
                        disabled={props.updateDisabled}
                        detailsExpanded={detailRouteKey === key}
                        onSetPrimary={editOrder}
                        onClearPrimary={props.onClearPrimary}
                        onRateLimitCooldownChange={
                          props.onRateLimitCooldownChange
                        }
                        rateLimitCooldownKey={props.rateLimitCooldownKey}
                        onOpenDetails={openDetails}
                      />
                    </div>
                  </div>
                </article>
              )
            })}
          </div>
        </>
      )}

      <ChannelMonitorSmartScheduleRouteDetails
        open={detailRoute !== null}
        route={detailRoute}
        channel={detailChannel}
        poolRoutes={props.pool.routes}
        placement={detailPlacement}
        refreshFailed={props.refreshFailed}
        metricsUnavailable={
          props.metricsUnavailable || detailRoute?.metrics_unavailable
        }
        routingAvailable={routingAvailable}
        manual={manual}
        performance={detailPerformance}
        businessPerformance={detailBusinessPerformance}
        stability={detailStability}
        samples={detailSamples}
        updatePending={
          detailRoute != null &&
          props.updateRouteKey ===
            channelMonitorSmartScheduleRouteKey(detailRoute)
        }
        groupPausePending={
          detailRoute != null &&
          props.groupPauseKey ===
            channelMonitorSmartScheduleRouteKey(detailRoute)
        }
        updateDisabled={props.updateDisabled}
        onOpenChange={(open) => {
          if (!open) setDetailRouteKey(null)
        }}
        onParticipationChange={props.onParticipationChange}
        onClearProtection={props.onClearProtection}
        onSetPrimary={
          !manual && detailRoute?.state.manual_primary_until
            ? props.onSetPrimary
            : editOrder
        }
        onClearPrimary={props.onClearPrimary}
        onGroupPauseChange={props.onGroupPauseChange}
      />
    </section>
  )
}
