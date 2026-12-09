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
  GaugeIcon,
  HistoryIcon,
  Layers01Icon,
  Refresh01Icon,
  Settings02Icon,
  TestTubeIcon,
} from '@hugeicons/core-free-icons'
import { HugeiconsIcon } from '@hugeicons/react'
import { Loader2, Power, PowerOff } from 'lucide-react'

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Empty,
  EmptyDescription,
  EmptyHeader,
  EmptyTitle,
} from '@/components/ui/empty'
import { Skeleton } from '@/components/ui/skeleton'
import { Spinner } from '@/components/ui/spinner'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { CHANNEL_STATUS } from '@/features/channels/constants'
import { formatTimestampToDate } from '@/lib/format'
import { cn } from '@/lib/utils'

import { getChannelMonitorStatusLabel } from '../constants'
import { formatChannelMonitorCost, formatMonitorRatio } from '../lib/format'
import type {
  ChannelMonitorChannelPerformance,
  ChannelMonitorItem,
  ChannelMonitorSuccessSummary,
  ChannelMonitorSmartScheduleRoute,
} from '../types'
import type {
  ChannelMonitorAnalyticsResponse,
  ChannelMonitorAnalyticsSummary,
} from '../types-analytics'
import { ChannelMonitorBalanceCell } from './channel-monitor-balance-cell'
import { ChannelMonitorPerformanceDetailButton } from './channel-monitor-performance-detail-button'
import {
  ChannelMonitorFirstTokenValue,
  ChannelMonitorTPSValue,
} from './channel-monitor-performance-value'
import { ChannelMonitorPrivate } from './channel-monitor-privacy'
import { ChannelMonitorProfitCell } from './channel-monitor-profit'
import { ChannelMonitorSmartScheduleCell } from './channel-monitor-smart-schedule-cell'
import { ChannelMonitorStatusBadge } from './channel-monitor-status-badge'
import { ChannelMonitorSuccessRateValue } from './channel-monitor-success-rate-value'
import { GroupRatioValue } from './group-ratio-value'
import type { ChannelLimitGroup } from '../api-limit-groups'
import { RatioChangeBadge } from './ratio-change-badge'

type ChannelMonitorChannelViewProps = {
  limitGroups?: ChannelLimitGroup[]
  channels: ChannelMonitorItem[]
  groupRatios: Record<string, number>
  groupCoefficients: Record<string, number>
  performanceByChannel: Map<number, ChannelMonitorChannelPerformance>
  successByChannel: Map<number, ChannelMonitorSuccessSummary>
  successMetricsAvailable: boolean
  performanceRangeLabel: string
  performanceLoading: boolean
  performanceError: boolean
  smartScheduleRoutesByChannel: Map<number, ChannelMonitorSmartScheduleRoute[]>
  smartScheduleSelectedGroupModel: Pick<
    ChannelMonitorSmartScheduleRoute,
    'group' | 'model'
  > | null
  smartScheduleUpdatePending: boolean
  onUpdateSmartSchedule: (channelId: number, excluded: boolean) => void
  onFetchUpstreamBalance: (channel: ChannelMonitorItem) => void
  onFetchUpstreamRatio: (channel: ChannelMonitorItem) => void
  onToggleStatus: (channel: ChannelMonitorItem) => void
  onTestConnection: (channel: ChannelMonitorItem) => void
  onEditConcurrency: (channel: ChannelMonitorItem) => void
  onEditGroups: (channel: ChannelMonitorItem) => void
  onConfigureUpstream: (channel: ChannelMonitorItem) => void
  onViewHistory: (channel: ChannelMonitorItem) => void
  onOpenCostHistory: (channel: ChannelMonitorItem) => void
  onOpenProfitHistory?: (channel: ChannelMonitorItem) => void
  profitByChannel?: ReadonlyMap<number, ChannelMonitorAnalyticsSummary>
  profitCoverage?: ChannelMonitorAnalyticsResponse['coverage']
  profitHasMore?: boolean
  onOpenSuccessDetail: (channel: ChannelMonitorItem) => void
  onOpenPerformanceDetail: (channel: ChannelMonitorItem) => void
  fetchingBalanceChannelId: number | null
  fetchingRatioChannelId: number | null
  updatingStatusChannelId: number | null
}

type ChannelActionButtonProps = {
  label: string
  icon: React.ComponentProps<typeof HugeiconsIcon>['icon']
  onClick: () => void
  disabled?: boolean
  loading?: boolean
  className?: string
  size?: 'icon-xs' | 'icon-sm'
}

type ChannelPerformanceCellProps = {
  performance: ChannelMonitorChannelPerformance | undefined
  loading: boolean
  error: boolean
  onClick: () => void
  label: string
}

type ChannelUpstreamBalanceCellProps = {
  channel: ChannelMonitorItem
}

type ChannelMonitorUpdateMetaProps = {
  timestamp: number
  className?: string
}

function ChannelMonitorUpdateMeta(props: ChannelMonitorUpdateMetaProps) {
  if (props.timestamp <= 0) {
    return null
  }

  const label = `更新：${formatTimestampToDate(props.timestamp)}`

  return (
    <div
      className={cn(
        'text-muted-foreground flex flex-col items-start gap-0.5 text-xs leading-4 whitespace-nowrap',
        props.className
      )}
    >
      <span title={label}>{label}</span>
    </div>
  )
}

function ChannelActionButton(props: ChannelActionButtonProps) {
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            variant='ghost'
            size={props.size ?? 'icon-sm'}
            onClick={props.onClick}
            disabled={props.disabled}
            aria-label={props.label}
            className={props.className}
          >
            {props.loading ? <Spinner /> : <HugeiconsIcon icon={props.icon} />}
          </Button>
        }
      />
      <TooltipContent>{props.label}</TooltipContent>
    </Tooltip>
  )
}

function ChannelPerformanceCell(props: ChannelPerformanceCellProps) {
  if (props.loading) {
    return <Skeleton className='h-9 w-28' />
  }
  if (props.error) {
    return <span className='text-destructive text-xs'>加载失败</span>
  }
  if (!props.performance) {
    return <span className='text-muted-foreground text-xs'>暂无样本</span>
  }
  return (
    <ChannelMonitorPerformanceDetailButton
      onClick={props.onClick}
      label={props.label}
    >
      <span className='flex w-full flex-col items-start gap-0.5 text-xs'>
        <span className='flex items-baseline gap-1.5'>
          <span className='text-muted-foreground'>首字</span>
          <ChannelMonitorFirstTokenValue
            value={props.performance.average_first_token_ms}
          />
        </span>
        <span className='flex items-baseline gap-1.5'>
          <span className='text-muted-foreground'>TPS</span>
          <ChannelMonitorTPSValue value={props.performance.average_tps} />
        </span>
        <span className='text-muted-foreground'>
          {props.performance.sample_count} 次请求
        </span>
      </span>
    </ChannelMonitorPerformanceDetailButton>
  )
}

function ChannelUpstreamBalanceCell(props: ChannelUpstreamBalanceCellProps) {
  if (!props.channel.upstream) {
    return <span className='text-muted-foreground'>-</span>
  }
  if (props.channel.upstream_balance == null) {
    if (props.channel.last_balance_error) {
      return (
        <span
          className='text-destructive text-xs'
          title={props.channel.last_balance_error}
        >
          无法获取
        </span>
      )
    }
    return <span className='text-muted-foreground text-xs'>暂无</span>
  }

  return (
    <ChannelMonitorBalanceCell
      accountId={props.channel.upstream?.upstream_account_id}
      balance={props.channel.upstream_balance}
      enabled={props.channel.upstream.balance_sync_enabled}
      warning={props.channel.upstream.balance_warning_threshold}
      error={props.channel.last_balance_error}
      estimate={props.channel.balance_estimate}
    />
  )
}

function ChannelTodayCostCell(props: {
  channel: ChannelMonitorItem
  onOpenCostHistory: (channel: ChannelMonitorItem) => void
}) {
  const unresolvedCount = props.channel.today_cost_unresolved_count
  let costDetailLabel = `查看渠道 ${props.channel.name} 的今日已结算成本详情`
  if (unresolvedCount > 0) {
    costDetailLabel += `，另有 ${unresolvedCount} 次成本未解析`
  }
  return (
    <Button
      type='button'
      variant='link'
      onClick={() => props.onOpenCostHistory(props.channel)}
      aria-label={costDetailLabel}
      className='mt-1 h-auto max-w-full min-w-0 justify-start gap-1.5 p-0 text-left text-xs font-normal'
      title={
        unresolvedCount > 0
          ? `当前金额不包含 ${unresolvedCount} 次未解析的上游请求尝试`
          : '查看每日成本详情'
      }
    >
      {!props.channel.today_cost_configured ? (
        <span className='text-muted-foreground text-xs'>未配置</span>
      ) : (
        <span className='font-mono font-semibold tabular-nums'>
          {formatChannelMonitorCost(props.channel.today_cost_cny)}
        </span>
      )}
      {unresolvedCount > 0 ? (
        <span className='text-warning'>未解析 {unresolvedCount}</span>
      ) : null}
    </Button>
  )
}

export function ChannelMonitorChannelView(
  props: ChannelMonitorChannelViewProps
) {
  const sharedByChannel = new Map<
    number,
    { group: ChannelLimitGroup; priority: number }
  >()
  for (const group of props.limitGroups ?? []) {
    for (const member of group.members) {
      sharedByChannel.set(member.channel_id, { group, priority: member.priority })
    }
  }
  if (props.channels.length === 0) {
    return (
      <Empty className='min-h-72'>
        <EmptyHeader>
          <EmptyTitle>当前筛选下没有渠道</EmptyTitle>
          <EmptyDescription>切换上游类型或调整搜索条件</EmptyDescription>
        </EmptyHeader>
      </Empty>
    )
  }

  return (
    <div
      role='region'
      aria-label='渠道列表'
      tabIndex={0}
      className='max-h-[65svh] min-w-0 overflow-auto rounded-lg border [scrollbar-color:var(--muted-foreground)_var(--muted)] [scrollbar-width:auto] focus-visible:ring-2 focus-visible:ring-ring/50 focus-visible:outline-none'
    >
      <Table
        withContainer={false}
        className='w-max min-w-full table-auto [&_td]:py-3 [&_td]:align-top'
      >
        <TableHeader>
          <TableRow className='[&_th]:text-left'>
            <TableHead>渠道</TableHead>
            <TableHead className='min-w-[224px] pl-[34px]'>上游余额</TableHead>
            {props.onOpenProfitHistory ? <TableHead>今日利润</TableHead> : null}
            <TableHead className='pl-[34px]'>成本倍率</TableHead>
            <TableHead>关联分组</TableHead>
            <TableHead>性能（{props.performanceRangeLabel}）</TableHead>
            <TableHead title='按真实上游调用统计，包含重试过程中的失败'>
              成功率（{props.performanceRangeLabel}）
            </TableHead>
            <TableHead>并发 / RPM</TableHead>
            <TableHead>智能调度</TableHead>
            <TableHead className='min-w-[112px]'>操作</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {props.channels.map((channel) => {
            const shared = sharedByChannel.get(channel.id)
            const channelEnabled = channel.status === CHANNEL_STATUS.ENABLED
            const successMetric = props.successByChannel.get(channel.id)
            const channelStatusLabel = `渠道状态：${getChannelMonitorStatusLabel(channel.status)}`
            const refreshesMetricsTogether =
              channel.upstream?.type === 'custom' &&
              channel.upstream.custom_config?.balance_reuse_ratio_request ===
                true
            let statusActionIcon = <Power className='size-4' />
            if (props.updatingStatusChannelId === channel.id) {
              statusActionIcon = <Loader2 className='size-4 animate-spin' />
            } else if (channelEnabled) {
              statusActionIcon = <PowerOff className='size-4' />
            }
            const sortedGroups = [...channel.groups].sort((left, right) => {
              const ratioDifference =
                (props.groupRatios[left] ?? 1) - (props.groupRatios[right] ?? 1)
              return ratioDifference || left.localeCompare(right)
            })
            return (
              <TableRow key={channel.id} className='[&_td]:text-left'>
                <TableCell className='whitespace-nowrap'>
                  <div className='flex flex-col items-start gap-0.5'>
                    <div className='flex items-center gap-1.5'>
                      <span
                        className={cn(
                          'size-2 shrink-0 rounded-full',
                          channelEnabled ? 'bg-success' : 'bg-destructive'
                        )}
                        role='img'
                        aria-label={channelStatusLabel}
                        title={channelStatusLabel}
                      />
                      <ChannelMonitorPrivate>
                        <span className='font-medium' title={channel.name}>
                          {channel.name}
                        </span>
                      </ChannelMonitorPrivate>
                      {channel.auto_probe_disabled && (
                        <span className='text-muted-foreground text-xs'>
                          自动探测已禁用
                          {channel.small_input_response_enabled
                            ? ' · 小输入本地响应'
                            : ''}
                        </span>
                      )}
                      {!channelEnabled && (
                        <ChannelMonitorStatusBadge
                          status={channel.status}
                          reason={channel.status_reason}
                          className='max-w-full shrink-0'
                        />
                      )}
                    </div>
                    <ChannelMonitorPrivate fallback={null}>
                      {channel.channel_remark && (
                        <span
                          className='text-muted-foreground text-xs'
                          title={channel.channel_remark}
                        >
                          备注：{channel.channel_remark}
                        </span>
                      )}
                    </ChannelMonitorPrivate>
                    <ChannelMonitorPrivate fallback={null}>
                      <span className='text-muted-foreground text-xs'>
                        ID {channel.id}
                      </span>
                    </ChannelMonitorPrivate>
                  </div>
                </TableCell>
                <TableCell className='min-w-[224px] whitespace-normal'>
                  <ChannelMonitorPrivate>
                    <div className='grid w-max grid-cols-[24px_max-content] items-start gap-x-0.5'>
                      {channel.upstream ? (
                        <ChannelActionButton
                          label='更新上游余额'
                          icon={Refresh01Icon}
                          onClick={() => props.onFetchUpstreamBalance(channel)}
                          disabled={
                            props.fetchingBalanceChannelId !== null ||
                            props.fetchingRatioChannelId !== null
                          }
                          loading={
                            props.fetchingBalanceChannelId === channel.id ||
                            (refreshesMetricsTogether &&
                              channel.upstream.balance_sync_enabled &&
                              props.fetchingRatioChannelId === channel.id)
                          }
                          className='shrink-0'
                          size='icon-xs'
                        />
                      ) : null}
                      <div className='col-start-2 flex min-w-0 flex-col items-start'>
                        <ChannelUpstreamBalanceCell channel={channel} />
                        <ChannelTodayCostCell
                          channel={channel}
                          onOpenCostHistory={props.onOpenCostHistory}
                        />
                        {channel.upstream &&
                        channel.upstream_balance != null ? (
                          <ChannelMonitorUpdateMeta
                            timestamp={channel.last_balance_time}
                          />
                        ) : null}
                      </div>
                    </div>
                  </ChannelMonitorPrivate>
                </TableCell>
                {props.onOpenProfitHistory ? (
                  <TableCell>
                    <ChannelMonitorPrivate>
                      <ChannelMonitorProfitCell
                        channelId={channel.id}
                        channelName={channel.name}
                        summary={props.profitByChannel?.get(channel.id)}
                        coverage={props.profitCoverage}
                        needsQuery={
                          props.profitHasMore &&
                          !props.profitByChannel?.has(channel.id)
                        }
                        onOpen={() => props.onOpenProfitHistory?.(channel)}
                      />
                    </ChannelMonitorPrivate>
                  </TableCell>
                ) : null}
                <TableCell className='whitespace-normal'>
                  <ChannelMonitorPrivate>
                    <div className='grid w-max grid-cols-[24px_max-content] items-start gap-x-0.5'>
                      {channel.upstream ? (
                        <ChannelActionButton
                          label='更新上游倍率'
                          icon={Refresh01Icon}
                          onClick={() => props.onFetchUpstreamRatio(channel)}
                          disabled={
                            props.fetchingBalanceChannelId !== null ||
                            props.fetchingRatioChannelId !== null
                          }
                          loading={
                            props.fetchingRatioChannelId === channel.id ||
                            (refreshesMetricsTogether &&
                              channel.upstream.ratio_sync_enabled &&
                              props.fetchingBalanceChannelId === channel.id)
                          }
                          className='shrink-0'
                          size='icon-xs'
                        />
                      ) : null}
                      <div className='col-start-2'>
                        <div className='flex items-center gap-2 whitespace-nowrap'>
                          <span
                            className={cn(
                              'font-mono text-base font-semibold',
                              channel.upstream?.ratio_sync_enabled === false &&
                                'text-muted-foreground'
                            )}
                          >
                            {formatMonitorRatio(channel.cost_ratio)}
                          </span>
                          <RatioChangeBadge
                            current={channel.cost_ratio}
                            previous={channel.previous_cost_ratio}
                          />
                        </div>
                        <ChannelMonitorUpdateMeta
                          timestamp={channel.updated_time}
                          className='mt-0.5'
                        />
                        {channel.last_fetch_error ? (
                          <span
                            className='text-warning mt-0.5 block text-xs whitespace-nowrap'
                            title={channel.last_fetch_error}
                          >
                            更新失败
                          </span>
                        ) : null}
                        {channel.upstream ? (
                          <span
                            className='text-muted-foreground mt-0.5 block text-xs whitespace-nowrap'
                            title={`上游分组：${channel.upstream.group}`}
                          >
                            上游分组：{channel.upstream.group}
                          </span>
                        ) : null}
                      </div>
                    </div>
                  </ChannelMonitorPrivate>
                </TableCell>
                <TableCell className='whitespace-normal'>
                  <ChannelMonitorPrivate>
                    {channel.groups.length === 0 ? (
                      <span className='text-muted-foreground'>-</span>
                    ) : (
                      <div className='flex w-max flex-col items-start gap-1'>
                        {sortedGroups.map((group) => {
                          const groupRatio = props.groupRatios[group] ?? 1
                          const coefficient =
                            props.groupCoefficients[group] ?? 1
                          return (
                            <Badge key={group} variant='outline' title={group}>
                              <span>{group}</span>
                              <span className='shrink-0'>
                                {' '}
                                ×{' '}
                                <GroupRatioValue
                                  groupRatio={groupRatio}
                                  costRatio={channel.cost_ratio}
                                  coefficient={coefficient}
                                />
                              </span>
                            </Badge>
                          )
                        })}
                      </div>
                    )}
                  </ChannelMonitorPrivate>
                </TableCell>
                <TableCell className='whitespace-normal'>
                  <ChannelPerformanceCell
                    performance={props.performanceByChannel.get(channel.id)}
                    loading={props.performanceLoading}
                    error={props.performanceError}
                    onClick={() => props.onOpenPerformanceDetail(channel)}
                    label={`查看 ${channel.name} 的性能明细`}
                  />
                </TableCell>
                <TableCell className='whitespace-normal'>
                  <ChannelMonitorSuccessRateValue
                    rate={successMetric?.actual_success_rate}
                    successCount={successMetric?.actual_success_count}
                    sampleCount={successMetric?.actual_sample_count}
                    cacheUtilizationRate={successMetric?.cache_utilization_rate}
                    cacheReadTokens={successMetric?.cache_read_tokens}
                    inputTokens={successMetric?.input_tokens}
                    showCacheUtilization
                    available={props.successMetricsAvailable}
                    loading={props.performanceLoading}
                    error={props.performanceError}
                    onClick={() => props.onOpenSuccessDetail(channel)}
                    detailLabel={`查看 ${channel.name} 的成功率明细`}
                  />
                </TableCell>
                <TableCell className='whitespace-normal'>
                  <div className='flex min-w-0 flex-col items-start gap-0.5'>
                    <span className='font-mono text-sm font-medium'>
                      当前并发：{channel.concurrency_active} /{' '}
                      {channel.concurrency_limit > 0
                        ? channel.concurrency_limit
                        : '不限'}
                    </span>
                    <span className='text-muted-foreground text-xs'>
                      当前 RPM：{channel.current_rpm ?? 0} /{' '}
                      {channel.rpm_limit && channel.rpm_limit > 0
                        ? channel.rpm_limit
                        : '不限'}
                    </span>
                    {shared && (
                      <>
                        <ChannelMonitorPrivate>
                          <Badge variant='secondary'>
                            {shared.group.name} · 优先级 {shared.priority}
                          </Badge>
                        </ChannelMonitorPrivate>
                        <span className='text-muted-foreground text-xs'>
                          组并发：{shared.group.runtime?.active ?? '—'} /{' '}
                          {shared.group.concurrency_limit || '不限'}
                        </span>
                        <span className='text-muted-foreground text-xs'>
                          组 RPM：{shared.group.runtime?.rpm ?? '—'} /{' '}
                          {shared.group.rpm_limit || '不限'}
                        </span>
                      </>
                    )}
                  </div>
                </TableCell>
                <TableCell className='whitespace-normal'>
                  <ChannelMonitorPrivate>
                    <ChannelMonitorSmartScheduleCell
                      channelName={channel.name}
                      routes={
                        props.smartScheduleRoutesByChannel.get(channel.id) ?? []
                      }
                      selectedGroupModel={props.smartScheduleSelectedGroupModel}
                      pending={props.smartScheduleUpdatePending}
                      onUpdate={(excluded) =>
                        props.onUpdateSmartSchedule(channel.id, excluded)
                      }
                    />
                  </ChannelMonitorPrivate>
                </TableCell>
                <TableCell className='min-w-[112px]'>
                  <div className='inline-grid grid-cols-3 gap-0.5'>
                    <Tooltip>
                      <TooltipTrigger
                        render={
                          <Button
                            variant='ghost'
                            size='icon-sm'
                            onClick={() => props.onToggleStatus(channel)}
                            disabled={props.updatingStatusChannelId !== null}
                            aria-label={
                              channelEnabled ? '禁用渠道' : '启用渠道'
                            }
                            className={
                              channelEnabled
                                ? 'text-destructive hover:text-destructive'
                                : 'text-success hover:text-success'
                            }
                          />
                        }
                      >
                        {statusActionIcon}
                      </TooltipTrigger>
                      <TooltipContent>
                        {channelEnabled ? '禁用渠道' : '启用渠道'}
                      </TooltipContent>
                    </Tooltip>
                    <ChannelActionButton
                      label='测试连接'
                      icon={TestTubeIcon}
                      onClick={() => props.onTestConnection(channel)}
                    />
                    <ChannelActionButton
                      label='设置并发限制'
                      icon={GaugeIcon}
                      onClick={() => props.onEditConcurrency(channel)}
                    />
                    <ChannelActionButton
                      label='更改关联分组'
                      icon={Layers01Icon}
                      onClick={() => props.onEditGroups(channel)}
                    />
                    <ChannelActionButton
                      label={channel.upstream ? '编辑上游配置' : '配置上游'}
                      icon={Settings02Icon}
                      onClick={() => props.onConfigureUpstream(channel)}
                    />
                    <ChannelActionButton
                      label='倍率变更历史'
                      icon={HistoryIcon}
                      onClick={() => props.onViewHistory(channel)}
                    />
                  </div>
                </TableCell>
              </TableRow>
            )
          })}
        </TableBody>
      </Table>
    </div>
  )
}
