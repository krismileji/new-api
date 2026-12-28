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
import { Cancel01Icon, InformationCircleIcon } from '@hugeicons/core-free-icons'
import { HugeiconsIcon } from '@hugeicons/react'

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Sheet,
  SheetClose,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { Spinner } from '@/components/ui/spinner'
import { Switch } from '@/components/ui/switch'
import { CHANNEL_STATUS } from '@/features/channels/constants'
import { formatTimestampToDate } from '@/lib/format'

import { formatMonitorRatio } from '../lib/format'
import {
  formatChannelMonitorSmartScheduleEstimatedShare,
  formatChannelMonitorSmartScheduleTemporaryTraffic,
  formatFixedOrderDecision,
  formatFixedOrderRank,
  formatSmartScheduleWindowHealth,
} from '../lib/smart-schedule-display'
import { getChannelMonitorSmartScheduleSamplingOrderLabel } from '../lib/smart-schedule-options'
import {
  channelMonitorSmartScheduleRouteIsBreakEvenFallback,
  channelMonitorSmartScheduleRouteIsFixed,
  channelMonitorSmartScheduleRouteIsRateLimitCoolingDown,
  channelMonitorSmartScheduleRouteParticipates,
  channelMonitorSmartScheduleRouteRuntimePriority,
  channelMonitorSmartScheduleRouteRuntimeState,
  channelMonitorSmartScheduleRouteRuntimeWeight,
  getChannelMonitorSmartScheduleRouteDisplayStatus,
  type ChannelMonitorSmartScheduleRoutePlacement,
} from '../lib/smart-schedule-summary'
import type {
  ChannelMonitorItem,
  ChannelMonitorSmartScheduleRoute,
  ChannelMonitorSmartScheduleRoutePerformance,
  ChannelMonitorSmartScheduleRouteStability,
  ChannelMonitorSmartScheduleSampleItem,
} from '../types'
import { ChannelMonitorSmartScheduleGroupPause } from './channel-monitor-smart-schedule-group-pause'
import { ChannelMonitorSmartSchedulePrimaryControls } from './channel-monitor-smart-schedule-primary-controls'
import { ChannelMonitorSmartScheduleRouteState } from './channel-monitor-smart-schedule-route-state'
import { ChannelMonitorSmartScheduleSampleDetails } from './channel-monitor-smart-schedule-sample-details'
import { ChannelMonitorSmartScheduleScoreDetails } from './channel-monitor-smart-schedule-score-details'

type ChannelMonitorSmartScheduleRouteDetailsProps = {
  open: boolean
  manual: boolean
  route: ChannelMonitorSmartScheduleRoute | null
  channel: ChannelMonitorItem | undefined
  poolRoutes: readonly ChannelMonitorSmartScheduleRoute[]
  placement: ChannelMonitorSmartScheduleRoutePlacement | undefined
  performance: ChannelMonitorSmartScheduleRoutePerformance | undefined
  businessPerformance: ChannelMonitorSmartScheduleRoutePerformance | undefined
  stability: ChannelMonitorSmartScheduleRouteStability | undefined
  samples: ChannelMonitorSmartScheduleSampleItem | undefined
  metricsUnavailable?: boolean
  routingAvailable?: boolean
  refreshFailed?: boolean
  updatePending: boolean
  groupPausePending: boolean
  updateDisabled: boolean
  onOpenChange: (open: boolean) => void
  onParticipationChange: (
    route: ChannelMonitorSmartScheduleRoute,
    checked: boolean
  ) => void
  onClearProtection: (route: ChannelMonitorSmartScheduleRoute) => void
  onSetPrimary: (route: ChannelMonitorSmartScheduleRoute) => void
  onClearPrimary: (route: ChannelMonitorSmartScheduleRoute) => void
  onGroupPauseChange: (
    route: ChannelMonitorSmartScheduleRoute,
    durationMinutes: number | null
  ) => void
}

export function ChannelMonitorSmartScheduleRouteStatus(props: {
  route: ChannelMonitorSmartScheduleRoute
  placement: ChannelMonitorSmartScheduleRoutePlacement | undefined
  routingAvailable?: boolean
  onClearProtection: () => void
}) {
  if (props.routingAvailable === false) {
    return (
      <Badge variant='warning' className='text-foreground'>
        路由状态未知
      </Badge>
    )
  }
  if (
    !props.route.enabled ||
    props.route.channel_status !== CHANNEL_STATUS.ENABLED
  ) {
    return (
      <ChannelMonitorSmartScheduleRouteState
        route={props.route}
        onProtectedStatusClick={props.onClearProtection}
      />
    )
  }
  if (props.route.degraded_fallback === true) {
    return (
      <div className='flex flex-wrap gap-1'>
        <ChannelMonitorSmartScheduleRouteState
          route={props.route}
          onProtectedStatusClick={props.onClearProtection}
        />
        {channelMonitorSmartScheduleRouteIsRateLimitCoolingDown(props.route) ? (
          <Badge variant='warning'>429 冷却 · 兜底中</Badge>
        ) : null}
      </div>
    )
  }
  if ((props.route.rate_limit_bypass_until ?? 0) > Date.now() / 1000) {
    return <Badge variant='default'>429 限制已暂停</Badge>
  }
  const runtimeState = channelMonitorSmartScheduleRouteRuntimeState(props.route)
  const status = getChannelMonitorSmartScheduleRouteDisplayStatus(
    props.route,
    props.placement
  )
  if (status === 'paused') {
    return <Badge variant='warning'>流量已暂停</Badge>
  }
  if (status === 'rate_limited') {
    return (
      <Badge variant='warning'>
        {props.placement?.estimatedShare ? '429 冷却 · 兜底中' : '429 冷却'}
      </Badge>
    )
  }
  if (
    runtimeState.stability_state !== '' ||
    runtimeState.temporary_traffic_kind === 'insufficient_samples' ||
    runtimeState.temporary_traffic_kind === 'adaptive_sampling'
  ) {
    return (
      <ChannelMonitorSmartScheduleRouteState
        route={props.route}
        onProtectedStatusClick={props.onClearProtection}
      />
    )
  }

  if (status === 'failed') {
    return <Badge variant='destructive'>调度失败</Badge>
  }
  if (status === 'insufficient_samples') {
    return <Badge variant='warning'>统一探索采样</Badge>
  }
  if (status === 'adaptive_sampling') {
    return <Badge variant='warning'>自适应备援采样</Badge>
  }
  if (
    channelMonitorSmartScheduleRouteIsBreakEvenFallback(props.route) &&
    (status === 'primary' || status === 'candidate' || status === 'backup')
  ) {
    if (channelMonitorSmartScheduleRouteIsFixed(props.route)) {
      return <Badge variant='warning'>保本兜底 · 已手动固定</Badge>
    }
    if (props.placement?.isActualTopLayer) {
      return <Badge variant='warning'>保本兜底 · 接管中</Badge>
    }
    return <Badge variant='outline'>保本兜底</Badge>
  }
  if (status === 'primary') {
    return (
      <Badge>{props.route.fixed_order ? '新会话首选' : '实际主渠道'}</Badge>
    )
  }
  if (status === 'candidate') {
    return <Badge variant='secondary'>实际最高层</Badge>
  }
  if (status === 'backup') return <Badge variant='outline'>备用顺位</Badge>
  if (status === 'excluded') return <Badge variant='outline'>未参与</Badge>
  return <Badge variant='destructive'>不可调度</Badge>
}

function DetailMetric(props: { label: string; value: string }) {
  return (
    <div className='bg-background min-w-0 rounded-md border px-3 py-2'>
      <div className='text-muted-foreground text-xs leading-4'>
        {props.label}
      </div>
      <div
        className='mt-1 font-mono text-sm leading-5 font-medium break-words tabular-nums'
        title={props.value}
      >
        {props.value}
      </div>
    </div>
  )
}

function formatPoolChannelReference(
  routes: readonly ChannelMonitorSmartScheduleRoute[],
  channelId: number
) {
  if (channelId <= 0) return '-'
  const route = routes.find((item) => item.channel_id === channelId)
  if (route?.logical_channel_id) return `逻辑组 #${route.logical_channel_id}`
  return route
    ? `${route.channel_name}（ID ${channelId}）`
    : `渠道 ID ${channelId}`
}

export function ChannelMonitorSmartScheduleRouteDetails(
  props: ChannelMonitorSmartScheduleRouteDetailsProps
) {
  if (!props.route) return null

  const route = props.route
  const windowLabel = props.refreshFailed ? '上次查询窗口' : '当前窗口'
  const runtimeState = channelMonitorSmartScheduleRouteRuntimeState(route)
  const runtimePriority = channelMonitorSmartScheduleRouteRuntimePriority(route)
  const runtimeWeight = channelMonitorSmartScheduleRouteRuntimeWeight(route)
  const remark = props.channel?.channel_remark || props.channel?.remark
  const currentWindowScore =
    route.current_window_score == null
      ? '-'
      : `${(route.current_window_score * 100).toFixed(1)} 分`
  const lastScheduleScore =
    runtimeState.last_schedule_score == null
      ? '-'
      : `${(runtimeState.last_schedule_score * 100).toFixed(1)} 分`
  const participates = channelMonitorSmartScheduleRouteParticipates(route)
  const currentScoreDetails = route.current_window_score_details
  const decision = currentScoreDetails?.decision
  const baseRank = runtimeState.base_rank || decision?.base_rank || 0
  const basePriority =
    runtimeState.base_priority || decision?.base_priority || 0
  const baseWeight = runtimeState.base_weight || decision?.base_weight || 0
  const scoringWinnerChannelId = props.placement?.scoringWinnerChannelId ?? 0
  const actualPrimaryChannelId = props.placement?.actualPrimaryChannelId ?? 0
  const actualHighestPriority = props.placement?.actualHighestPriority ?? null
  const actualTopLayerChannelIds =
    props.placement?.actualTopLayerChannelIds ?? []
  const pending = props.updatePending || props.groupPausePending
  const samplingOrder = runtimeState.sampling_order
    ? getChannelMonitorSmartScheduleSamplingOrderLabel(
        runtimeState.sampling_order
      )
    : '-'
  const rollingStability =
    runtimeState.rolling_stability_score == null
      ? '-'
      : `${(runtimeState.rolling_stability_score * 100).toFixed(1)} 分 · ${runtimeState.rolling_stability_sample_count} 个样本`
  const health = props.metricsUnavailable
    ? null
    : formatSmartScheduleWindowHealth(currentScoreDetails?.health)
  const healthFallback = props.metricsUnavailable
    ? '窗口统计暂不可用'
    : '暂无当前窗口健康数据'
  let nonSwitchReason = '暂无当前窗口决策'
  if (!props.placement) {
    nonSwitchReason = '路由状态未知'
  } else if (props.manual) {
    nonSwitchReason = formatFixedOrderDecision(route.fixed_order)
  } else if (
    decision &&
    actualPrimaryChannelId > 0 &&
    scoringWinnerChannelId > 0
  ) {
    nonSwitchReason =
      scoringWinnerChannelId === actualPrimaryChannelId
        ? '当前无需切换'
        : decision.selection_reason || decision.reason || '未记录未切换原因'
  }
  const rollingSlowSuccess =
    runtimeState.rolling_stability_sample_count > 0
      ? `${runtimeState.rolling_stability_slow_count} / ${runtimeState.rolling_stability_allowed_slow_count}`
      : '-'
  const channelNameById = new Map(
    props.poolRoutes.map((poolRoute) => [
      poolRoute.channel_id,
      poolRoute.channel_name,
    ])
  )

  return (
    <Sheet
      open={props.open}
      onOpenChange={(open) => {
        if (!open && pending) return
        props.onOpenChange(open)
      }}
    >
      <SheetContent
        id={`channel-monitor-route-details-${route.channel_id}`}
        className='w-full gap-0 sm:max-w-3xl'
        showCloseButton={false}
        aria-label={`${route.channel_name} 调度详情`}
      >
        <SheetHeader className='relative border-b pr-12'>
          <div className='flex min-w-0 flex-wrap items-center gap-2'>
            <SheetTitle className='truncate' title={route.channel_name}>
              {route.channel_name}
            </SheetTitle>
            {props.manual && <Badge variant='outline'>手动固定</Badge>}
            {!props.manual && runtimeState.manual_primary_until > 0 ? (
              <Badge variant='secondary'>管理员固定</Badge>
            ) : null}
            {channelMonitorSmartScheduleRouteIsBreakEvenFallback(route) ? (
              <Badge variant='warning'>保本兜底</Badge>
            ) : null}
            {props.placement?.isScoringWinner ? (
              <Badge variant='outline'>评分第一</Badge>
            ) : null}
            {props.placement?.isActualPrimary ? (
              <Badge>{props.manual ? '新会话首选' : '实际主渠道'}</Badge>
            ) : null}
            {props.placement?.isActualTopLayer ? (
              <Badge variant='secondary'>实际最高层</Badge>
            ) : null}
          </div>
          <SheetDescription className='truncate' title={remark || undefined}>
            ID {route.channel_id} · {route.group} / {route.model}
            {remark ? ` · ${remark}` : ''}
          </SheetDescription>
          <SheetClose
            disabled={pending}
            render={
              <Button
                type='button'
                variant='ghost'
                size='icon-sm'
                className='absolute top-3 right-3'
              />
            }
          >
            <HugeiconsIcon icon={Cancel01Icon} aria-hidden='true' />
            <span className='sr-only'>关闭渠道调度详情</span>
          </SheetClose>
        </SheetHeader>

        <div className='min-h-0 flex-1 overflow-y-auto'>
          <section className='bg-muted/20 px-4 py-4' aria-label='渠道调度摘要'>
            {props.refreshFailed && (
              <p className='mb-2 text-xs' role='status'>
                刷新失败，显示上次查询的窗口数据
              </p>
            )}
            <div className='flex flex-wrap items-start justify-between gap-3'>
              <div className='min-w-0'>
                <div className='text-muted-foreground text-xs'>当前状态</div>
                <div className='mt-1 flex flex-wrap items-center gap-2'>
                  <ChannelMonitorSmartScheduleRouteStatus
                    route={route}
                    placement={props.placement}
                    routingAvailable={props.routingAvailable}
                    onClearProtection={() => props.onClearProtection(route)}
                  />
                  {props.updatePending || props.groupPausePending ? (
                    <Spinner className='size-4' />
                  ) : null}
                  {runtimeState.last_schedule_time > 0 ? (
                    <span className='text-muted-foreground text-xs'>
                      最近调度{' '}
                      {formatTimestampToDate(runtimeState.last_schedule_time)}
                    </span>
                  ) : null}
                  {route.recent_traffic &&
                  route.recent_traffic.last_request_at > 0 ? (
                    <span className='text-muted-foreground text-xs'>
                      最近业务请求{' '}
                      {formatTimestampToDate(
                        route.recent_traffic.last_request_at
                      )}
                    </span>
                  ) : null}
                </div>
              </div>
              <div className='text-right'>
                <div className='text-muted-foreground text-xs'>
                  {props.manual ? '无亲和绑定时的预计占比' : '预计流量'}
                </div>
                <div className='mt-1 font-mono text-lg font-semibold tabular-nums'>
                  {formatChannelMonitorSmartScheduleEstimatedShare(
                    props.placement
                  )}
                </div>
              </div>
            </div>

            <div className='mt-4 grid grid-cols-2 gap-2 sm:grid-cols-4'>
              <DetailMetric
                label='成本倍率'
                value={formatMonitorRatio(
                  route.cost_ratio ?? props.channel?.cost_ratio
                )}
              />
              <DetailMetric
                label='分组倍率'
                value={formatMonitorRatio(route.group_ratio)}
              />
              <DetailMetric
                label='倍率差'
                value={formatMonitorRatio(route.gross_margin)}
              />
              <DetailMetric
                label={`${windowLabel}预计得分`}
                value={currentWindowScore}
              />
              <DetailMetric label='最近调度得分' value={lastScheduleScore} />
              <DetailMetric
                label='当前 P / W'
                value={
                  props.placement
                    ? `P${runtimePriority} / W${runtimeWeight}`
                    : '未知'
                }
              />
              <DetailMetric
                label={`${windowLabel}软健康状态`}
                value={
                  health
                    ? `${health.state} / 压力 ${health.pressure}`
                    : healthFallback
                }
              />
              <DetailMetric
                label='错误 / 首字告警 / 风险 / 健康请求'
                value={health?.ratios ?? '-'}
              />
            </div>
          </section>

          <section className='border-t px-4 py-4' aria-label='评分与流量依据'>
            <div className='mb-3'>
              <h3 className='text-sm font-medium'>评分与流量依据</h3>
              <p className='text-muted-foreground mt-0.5 text-xs'>
                {props.manual
                  ? '按固定顺序调度，评分不改变顺位。'
                  : '用于解释本渠道为什么处于当前顺位和流量状态'}
              </p>
            </div>
            <div className='grid grid-cols-2 gap-2 sm:grid-cols-4'>
              <DetailMetric
                label='基础排名'
                value={baseRank > 0 ? `第 ${baseRank} 名` : '-'}
              />
              <DetailMetric
                label='基础 P / W'
                value={baseRank > 0 ? `P${basePriority} / W${baseWeight}` : '-'}
              />
              <DetailMetric
                label='当前采样渠道与类型'
                value={
                  props.placement
                    ? formatChannelMonitorSmartScheduleTemporaryTraffic(
                        runtimeState.temporary_traffic_kind,
                        runtimeState.temporary_traffic_target_percent
                      )
                    : '未知'
                }
              />
              <DetailMetric
                label='最近调度'
                value={
                  runtimeState.last_schedule_time > 0
                    ? formatTimestampToDate(runtimeState.last_schedule_time)
                    : '-'
                }
              />
              <DetailMetric
                label='样本欠账 / 候选'
                value={`${runtimeState.sampling_debt} / ${runtimeState.sampling_candidate ? '是' : '否'}`}
              />
              <DetailMetric label='采样顺序' value={samplingOrder} />
              <DetailMetric
                label='最近采样'
                value={
                  runtimeState.last_sampling_at > 0
                    ? formatTimestampToDate(runtimeState.last_sampling_at)
                    : '-'
                }
              />
              <DetailMetric label='滚动稳定性' value={rollingStability} />
              <DetailMetric
                label='滚动慢成功 / 允许'
                value={rollingSlowSuccess}
              />
              <DetailMetric
                label='滚动稳定性刷新'
                value={
                  runtimeState.rolling_stability_updated_at > 0
                    ? formatTimestampToDate(
                        runtimeState.rolling_stability_updated_at
                      )
                    : '-'
                }
              />
            </div>
          </section>

          <section className='border-t px-4 py-4' aria-label='调度池决策结果'>
            <div className='mb-3'>
              <h3 className='text-sm font-medium'>调度池决策结果</h3>
              <p className='text-muted-foreground mt-0.5 text-xs'>
                当前渠道在本分组和模型中的实际路由位置
              </p>
            </div>
            <div className='grid gap-x-5 gap-y-3 sm:grid-cols-2 lg:grid-cols-4'>
              <DetailMetric
                label={props.manual ? '固定顺位' : '评分第一'}
                value={
                  props.manual
                    ? formatFixedOrderRank(props.placement && route.fixed_order)
                    : formatPoolChannelReference(
                        props.poolRoutes,
                        scoringWinnerChannelId
                      )
                }
              />
              <DetailMetric
                label={props.manual ? '新会话首选' : '实际主渠道'}
                value={formatPoolChannelReference(
                  props.poolRoutes,
                  actualPrimaryChannelId
                )}
              />
              <DetailMetric
                label='实际最高层'
                value={
                  actualHighestPriority == null
                    ? '-'
                    : `P${actualHighestPriority} · ${
                        actualTopLayerChannelIds
                          .map((channelId) =>
                            formatPoolChannelReference(
                              props.poolRoutes,
                              channelId
                            )
                          )
                          .join('、') || '渠道 -'
                      }`
                }
              />
              <DetailMetric
                label={props.manual ? '当前调度说明' : '未切换原因'}
                value={nonSwitchReason}
              />
            </div>
          </section>

          <section className='border-t px-4 py-3' aria-label='渠道调度控制'>
            <div className='flex flex-wrap items-center justify-between gap-3'>
              <div className='flex flex-wrap items-center gap-2'>
                <Switch
                  checked={participates}
                  disabled={props.updateDisabled}
                  onCheckedChange={(checked) =>
                    props.onParticipationChange(route, checked)
                  }
                  aria-label={`${route.channel_name} ${route.group} ${route.model} 参与智能调度`}
                />
                <span className='text-muted-foreground text-xs'>参与调度</span>
              </div>
              <ChannelMonitorSmartSchedulePrimaryControls
                route={route}
                manual={props.manual}
                disabled={props.updateDisabled}
                onEdit={props.onSetPrimary}
                onClear={props.onClearPrimary}
              />
            </div>
          </section>

          <ChannelMonitorSmartScheduleGroupPause
            route={route}
            pending={props.groupPausePending}
            disabled={props.updateDisabled}
            onUpdate={props.onGroupPauseChange}
          />

          <ChannelMonitorSmartScheduleScoreDetails
            details={route.current_window_score_details}
            snapshotLabel={`${windowLabel}只读预估`}
            inputLabel={`${windowLabel}输入`}
            showDecision={false}
            defaultOpen={false}
            channelNameById={channelNameById}
          />
          <ChannelMonitorSmartScheduleScoreDetails
            details={runtimeState.last_schedule_score_details}
            snapshotLabel='最近一次实际调度快照'
            showDecision={!props.manual}
            defaultOpen={false}
            channelNameById={channelNameById}
          />
          {!route.current_window_score_details &&
          !runtimeState.last_schedule_score_details ? (
            <section className='border-t px-4 py-4' aria-label='评分计算'>
              <div className='flex items-start gap-2'>
                <HugeiconsIcon
                  icon={InformationCircleIcon}
                  className='text-muted-foreground mt-0.5 size-4 shrink-0'
                  aria-hidden='true'
                />
                <div>
                  <h3 className='text-sm font-medium'>评分计算</h3>
                  <p className='text-muted-foreground mt-1 text-sm'>
                    当前窗口和最近一次调度都没有可展示的评分快照。
                  </p>
                </div>
              </div>
            </section>
          ) : null}
          {!props.metricsUnavailable && (
            <ChannelMonitorSmartScheduleSampleDetails
              route={route}
              performance={props.performance}
              businessPerformance={props.businessPerformance}
              stability={props.stability}
              samples={props.samples}
            />
          )}
        </div>
      </SheetContent>
    </Sheet>
  )
}
