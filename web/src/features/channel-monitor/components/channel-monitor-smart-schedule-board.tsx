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
  PinIcon,
  Settings02Icon,
} from '@hugeicons/core-free-icons'
import { HugeiconsIcon } from '@hugeicons/react'
import { useMutation } from '@tanstack/react-query'
import { useMemo, useState } from 'react'
import { toast } from 'sonner'

import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import {
  Empty,
  EmptyDescription,
  EmptyHeader,
  EmptyTitle,
} from '@/components/ui/empty'
import {
  Field,
  FieldDescription,
  FieldGroup,
  FieldLabel,
} from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group'
import { Skeleton } from '@/components/ui/skeleton'
import { Spinner } from '@/components/ui/spinner'
import { formatNumber, formatTimestampToDate } from '@/lib/format'
import { orderGroupNames } from '@/lib/group-order'
import { cn } from '@/lib/utils'

import {
  ChannelMonitorSmartScheduleChannelPrimaryRuleStabilityConfirmationRequiredError,
  type ChannelMonitorSmartSchedulePrimaryUpdateRequest,
  ChannelMonitorSmartScheduleStabilityConfirmationRequiredError,
  runChannelMonitorSmartSchedule,
  updateChannelMonitorSmartScheduleChannelPrimaryRule,
  updateChannelMonitorSmartScheduleGroupPause,
  updateChannelMonitorSmartScheduleRateLimitCooldown,
  updateChannelMonitorSmartScheduleRoutePrimary,
  updateChannelMonitorSmartScheduleRouteConfig,
} from '../api'
import { handleChannelMonitorMutationError } from '../lib/error'
import { formatMonitorRatio } from '../lib/format'
import {
  channelMonitorSmartScheduleUntilIsPermanent,
  formatChannelMonitorSmartScheduleUntil,
  isSmartScheduleRoutingAvailable,
} from '../lib/smart-schedule-display'
import { compareChannelMonitorSmartScheduleModels } from '../lib/smart-schedule-model-order'
import {
  channelMonitorSmartSchedulePrimaryRequiresConfirmation,
  createChannelMonitorSmartSchedulePrimaryFormState,
} from '../lib/smart-schedule-primary'
import {
  channelMonitorSmartScheduleRouteParticipates,
  channelMonitorSmartScheduleRouteKey,
  compareChannelMonitorSmartScheduleGroupsByRatio,
  filterChannelMonitorSmartScheduleRoutes,
  isChannelMonitorSmartScheduleResultStale,
  placeChannelMonitorSmartScheduleRoutes,
  summarizeChannelMonitorSmartScheduleOverview,
  summarizeChannelMonitorSmartSchedulePools,
} from '../lib/smart-schedule-summary'
import type {
  ChannelMonitorItem,
  ChannelMonitorSmartScheduleGroupPolicy,
  ChannelMonitorSmartScheduleRoute,
  ChannelMonitorSmartScheduleRoutePerformance,
  ChannelMonitorSmartScheduleRouteResult,
  ChannelMonitorSmartScheduleRouteStability,
  ChannelMonitorSmartScheduleSampleItem,
} from '../types'
import { ChannelMonitorSmartScheduleClearDialog } from './channel-monitor-smart-schedule-clear-dialog'
import {
  ChannelMonitorSmartScheduleFixedOrderDialog,
  type FixedOrderTarget,
} from './channel-monitor-smart-schedule-fixed-order-dialog'
import { ChannelMonitorSmartScheduleOverview } from './channel-monitor-smart-schedule-overview'
import {
  ChannelMonitorSmartSchedulePool,
  type ChannelMonitorSmartSchedulePoolView,
} from './channel-monitor-smart-schedule-pool'
import { ChannelMonitorSmartSchedulePrimaryConfirmDialog } from './channel-monitor-smart-schedule-primary-confirm-dialog'
import { ChannelMonitorSmartSchedulePrimaryStabilityField } from './channel-monitor-smart-schedule-primary-controls'
import { ChannelMonitorSmartSchedulePrimaryManagementDialog } from './channel-monitor-smart-schedule-primary-management-dialog'

type ChannelMonitorSmartScheduleBoardProps = {
  active: boolean
  result: ChannelMonitorSmartScheduleRouteResult | undefined
  channels: readonly ChannelMonitorItem[]
  groupPolicies: readonly ChannelMonitorSmartScheduleGroupPolicy[]
  controlRevision: string
  groupRatios: Readonly<Record<string, number>>
  groupOrder?: readonly string[]
  isLoading: boolean
  isError: boolean
  onOpenSettings: () => void
  onOpenHistory: () => void
  onActionComplete: () => Promise<void>
  selection?: {
    group: string
    model: string
  }
  onSelectionChange?: (selection: { group: string; model: string }) => void
}

type PrimaryMutationVariables = {
  request: ChannelMonitorSmartSchedulePrimaryUpdateRequest
  route: ChannelMonitorSmartScheduleRoute
  channelRule?: boolean
}

type PrimaryScope = 'route' | 'group' | 'all'

const EMPTY_ROUTES: readonly ChannelMonitorSmartScheduleRoute[] = []
const MAX_RATE_LIMIT_COOLDOWN_MINUTES = 300

function formatChannelMonitorSmartScheduleDuration(
  duration: number | null
): string {
  return duration == null ? '永久' : `${duration} 分钟`
}

function parseOptionalChannelMonitorSmartScheduleDuration(
  value: string,
  maxMinutes: number
): number | null | undefined {
  const trimmed = value.trim()
  if (trimmed === '') return null
  const duration = Number(trimmed)
  if (!Number.isInteger(duration) || duration < 1 || duration > maxMinutes) {
    return undefined
  }
  return duration
}

export function ChannelMonitorSmartScheduleBoard(
  props: ChannelMonitorSmartScheduleBoardProps
) {
  const [selectedGroup, setSelectedGroup] = useState('')
  const [selectedModel, setSelectedModel] = useState('')
  const [clearTarget, setClearTarget] =
    useState<ChannelMonitorSmartScheduleRoute | null>(null)
  const [primaryTarget, setPrimaryTarget] =
    useState<ChannelMonitorSmartScheduleRoute | null>(null)
  const [primaryConfirmation, setPrimaryConfirmation] =
    useState<PrimaryMutationVariables | null>(null)
  const [primaryManagementOpen, setPrimaryManagementOpen] = useState(false)
  const [fixedOrderTarget, setFixedOrderTarget] =
    useState<FixedOrderTarget | null>(null)
  const [primaryScope, setPrimaryScope] = useState<PrimaryScope>('route')
  const [primaryDuration, setPrimaryDuration] = useState('60')
  const [allowPrimaryStabilityDegrade, setAllowPrimaryStabilityDegrade] =
    useState(true)
  const [rateLimitTarget, setRateLimitTarget] =
    useState<ChannelMonitorSmartScheduleRoute | null>(null)
  const [rateLimitDuration, setRateLimitDuration] = useState('1')
  const snapshot = props.isError ? undefined : props.result?.route_snapshot
  const routingAvailable = isSmartScheduleRoutingAvailable(snapshot)
  const routes = useMemo(() => {
    const filtered = filterChannelMonitorSmartScheduleRoutes(
      props.result?.routes ?? EMPTY_ROUTES,
      props.result?.enabled === true,
      props.groupPolicies
    )
    if (routingAvailable) return filtered
    return filtered.map((route) =>
      route.degraded_fallback ? { ...route, degraded_fallback: false } : route
    )
  }, [
    props.groupPolicies,
    props.result?.enabled,
    props.result?.routes,
    routingAvailable,
  ])
  const poolSummaries = useMemo(
    () => summarizeChannelMonitorSmartSchedulePools(routes, props.groupRatios),
    [props.groupRatios, routes]
  )
  const summary = useMemo(
    () => summarizeChannelMonitorSmartScheduleOverview(routes, poolSummaries),
    [routes, poolSummaries]
  )
  const groups = useMemo(
    () =>
      orderGroupNames(
        [...new Set(routes.map((route) => route.group))],
        props.groupOrder
      ),
    [props.groupOrder, routes]
  )
  const policyByGroup = useMemo(
    () => new Map(props.groupPolicies.map((policy) => [policy.group, policy])),
    [props.groupPolicies]
  )
  const channelsById = useMemo(
    () => new Map(props.channels.map((channel) => [channel.id, channel])),
    [props.channels]
  )
  const performanceByRoute = useMemo(
    () =>
      new Map<string, ChannelMonitorSmartScheduleRoutePerformance>(
        (props.result?.performance_items ?? []).map((item) => [
          channelMonitorSmartScheduleRouteKey(item),
          item,
        ])
      ),
    [props.result?.performance_items]
  )
  const businessPerformanceByRoute = useMemo(
    () =>
      new Map<string, ChannelMonitorSmartScheduleRoutePerformance>(
        (props.result?.business_performance_items ?? []).map((item) => [
          channelMonitorSmartScheduleRouteKey(item),
          item,
        ])
      ),
    [props.result?.business_performance_items]
  )
  const samplesByRoute = useMemo(() => {
    const samples = new Map<string, ChannelMonitorSmartScheduleSampleItem>()
    const legacy = new Map<string, ChannelMonitorSmartScheduleSampleItem>()
    for (const item of props.result?.sample_items ?? []) {
      if (item.group == null) {
        legacy.set(`${item.channel_id}\u0000${item.model}`, item)
      } else {
        const { channel_id, group, model } = item
        samples.set(
          channelMonitorSmartScheduleRouteKey({ channel_id, group, model }),
          item
        )
      }
    }
    // Older servers omitted the group and sometimes returned a wildcard model.
    if (legacy.size > 0) {
      for (const route of routes) {
        const key = channelMonitorSmartScheduleRouteKey(route)
        if (samples.has(key)) continue
        const item =
          legacy.get(`${route.channel_id}\u0000${route.model}`) ??
          legacy.get(
            `${route.channel_id}\u0000${route.sample_model ?? route.model}`
          )
        if (item) samples.set(key, item)
      }
    }
    return samples
  }, [props.result?.sample_items, routes])
  const stabilityByRoute = useMemo(
    () =>
      new Map<string, ChannelMonitorSmartScheduleRouteStability>(
        (props.result?.stability_items ?? []).map((item) => [
          channelMonitorSmartScheduleRouteKey(item),
          item,
        ])
      ),
    [props.result?.stability_items]
  )
  const pools = useMemo(() => {
    const channelOrder = new Map(
      props.channels.map((channel, index) => [channel.id, index])
    )
    const routesByPool = new Map<string, ChannelMonitorSmartScheduleRoute[]>()
    for (const route of routes) {
      const key = `${route.group}\u0000${route.model}`
      const poolRoutes = routesByPool.get(key)
      if (poolRoutes) poolRoutes.push(route)
      else routesByPool.set(key, [route])
    }
    return poolSummaries
      .map<ChannelMonitorSmartSchedulePoolView>((poolSummary) => ({
        summary: poolSummary,
        routes: (
          routesByPool.get(`${poolSummary.group}\u0000${poolSummary.model}`) ??
          []
        ).sort((first, second) => {
          const referenceOrder =
            (channelOrder.get(first.channel_id) ?? Number.MAX_SAFE_INTEGER) -
            (channelOrder.get(second.channel_id) ?? Number.MAX_SAFE_INTEGER)
          if (referenceOrder !== 0) return referenceOrder
          const nameOrder = first.channel_name.localeCompare(
            second.channel_name
          )
          return nameOrder || first.channel_id - second.channel_id
        }),
      }))
      .sort((first, second) => {
        const groupOrder = compareChannelMonitorSmartScheduleGroupsByRatio(
          first.summary.group,
          second.summary.group,
          props.groupRatios
        )
        if (groupOrder !== 0) return groupOrder
        return compareChannelMonitorSmartScheduleModels(
          first.summary.model,
          second.summary.model,
          policyByGroup.get(first.summary.group)?.model_order
        )
      })
  }, [policyByGroup, poolSummaries, props.channels, props.groupRatios, routes])
  const poolCountByGroup = useMemo(() => {
    const counts = new Map<string, number>()
    for (const pool of pools) {
      counts.set(pool.summary.group, (counts.get(pool.summary.group) ?? 0) + 1)
    }
    return counts
  }, [pools])
  const channelPrimaryRulePreview = useMemo(() => {
    if (primaryScope === 'route' || !primaryTarget) return null
    const channelRoutes = (props.result?.routes ?? []).filter(
      (route) =>
        route.channel_id === primaryTarget.channel_id &&
        channelMonitorSmartScheduleRouteParticipates(route) &&
        (primaryScope === 'all' || route.group === primaryTarget.group)
    )
    const available = channelRoutes.filter((route) => !route.fixed_order)
    return {
      routeCount: available.length,
      suspended: channelRoutes.length - available.length,
      stabilityProtected: available.filter(
        (route) => route.state.stability_state !== ''
      ).length,
    }
  }, [primaryScope, primaryTarget, props.result?.routes])
  const warningCountByGroup = useMemo(() => {
    const counts = new Map<string, number>()
    for (const pool of pools) {
      if (
        pool.summary.degradedCount === 0 &&
        pool.summary.probingCount === 0 &&
        pool.summary.insufficientSampleCount === 0 &&
        pool.summary.failedCount === 0 &&
        pool.summary.pausedCount === 0
      ) {
        continue
      }
      counts.set(pool.summary.group, (counts.get(pool.summary.group) ?? 0) + 1)
    }
    return counts
  }, [pools])
  const firstDegradedPool = pools.find((pool) => pool.summary.degradedCount > 0)
  let primaryDialogTitle = '固定主渠道'
  let primarySubmitLabel = '固定主渠道'
  if (primaryScope === 'group') {
    primaryDialogTitle = `固定 ${primaryTarget?.group ?? ''} 分组全部模型`
    primarySubmitLabel = '固定当前分组'
  } else if (primaryScope === 'all') {
    primaryDialogTitle = '固定全部分组模型'
    primarySubmitLabel = '保存渠道固定规则'
  } else if (primaryTarget?.state.manual_primary_until) {
    primaryDialogTitle = '重新设置固定时长'
    primarySubmitLabel = '更新固定时长'
  }
  const firstFailedPool = pools.find((pool) => pool.summary.failedCount > 0)
  const firstProbingPool = pools.find((pool) => pool.summary.probingCount > 0)
  const firstInsufficientSamplePool = pools.find(
    (pool) => pool.summary.insufficientSampleCount > 0
  )
  const firstPausedPool = pools.find((pool) => pool.summary.pausedCount > 0)
  const selectedGroupValue = props.selection?.group ?? selectedGroup
  const selectedModelValue = props.selection?.model ?? selectedModel
  const visibleGroup = groups.includes(selectedGroupValue)
    ? selectedGroupValue
    : (groups[0] ?? '')
  const visiblePools = useMemo(
    () => pools.filter((pool) => pool.summary.group === visibleGroup),
    [pools, visibleGroup]
  )
  const visibleModels = useMemo(
    () => visiblePools.map((pool) => pool.summary.model),
    [visiblePools]
  )
  const visibleModel = visibleModels.includes(selectedModelValue)
    ? selectedModelValue
    : (visibleModels[0] ?? '')
  const visiblePool =
    visiblePools.find((pool) => pool.summary.model === visibleModel) ?? null
  const placements = useMemo(
    () =>
      placeChannelMonitorSmartScheduleRoutes(
        routingAvailable && visiblePool ? visiblePool.routes : EMPTY_ROUTES
      ),
    [visiblePool, routingAvailable]
  )

  const updateSelection = (group: string, model: string) => {
    setSelectedGroup(group)
    setSelectedModel(model)
    props.onSelectionChange?.({ group, model })
  }
  const selectGroup = (group: string) => {
    const firstModel = pools.find((pool) => pool.summary.group === group)
    updateSelection(group, firstModel?.summary.model ?? '')
  }
  const selectPool = (pool: ChannelMonitorSmartSchedulePoolView) => {
    updateSelection(pool.summary.group, pool.summary.model)
  }
  const closePrimaryDialog = () => {
    setPrimaryConfirmation(null)
    setPrimaryTarget(null)
    setPrimaryScope('route')
  }
  const openSinglePrimary = (route: ChannelMonitorSmartScheduleRoute) => {
    setFixedOrderTarget(null)
    const formState = createChannelMonitorSmartSchedulePrimaryFormState(
      route,
      Date.now() / 1000
    )
    setPrimaryDuration(formState.durationMinutes)
    setAllowPrimaryStabilityDegrade(formState.allowStabilityDegrade)
    setPrimaryScope('route')
    setPrimaryTarget(route)
  }

  const updateMutation = useMutation({
    mutationFn: updateChannelMonitorSmartScheduleRouteConfig,
    onError: handleChannelMonitorMutationError,
    onSuccess: async () => {
      toast.success('路由调度设置已保存')
      await props.onActionComplete()
    },
  })
  const primaryMutation = useMutation({
    mutationFn: ({ request }: PrimaryMutationVariables) =>
      updateChannelMonitorSmartScheduleRoutePrimary(request),
    onError: (error, variables) => {
      if (
        error instanceof
          ChannelMonitorSmartScheduleStabilityConfirmationRequiredError &&
        variables.request.confirmStabilityOverride !== true
      ) {
        setPrimaryConfirmation(variables)
        return
      }
      handleChannelMonitorMutationError(error)
    },
    onSuccess: async (response) => {
      const duration = response.data.duration_minutes
      let successMessage = '已解除主渠道固定'
      if (duration === null) {
        successMessage = '主渠道已永久固定'
      } else if (duration > 0) {
        successMessage = `主渠道已固定 ${formatChannelMonitorSmartScheduleDuration(duration)}`
      }
      if (response.data.stability_protection_cleared) {
        successMessage = `已解除稳定性保护，主渠道固定 ${formatChannelMonitorSmartScheduleDuration(response.data.duration_minutes)}`
      }
      toast.success(successMessage)
      closePrimaryDialog()
      await props.onActionComplete()
    },
  })
  const channelPrimaryRuleMutation = useMutation({
    mutationFn: (variables: PrimaryMutationVariables) =>
      updateChannelMonitorSmartScheduleChannelPrimaryRule({
        channelId: variables.request.channelId,
        group: primaryScope === 'group' ? variables.route.group : '',
        durationMinutes: variables.request.durationMinutes,
        allowStabilityDegrade: variables.request.allowStabilityDegrade,
        confirmStabilityOverride: variables.request.confirmStabilityOverride,
      }),
    onError: (error, variables) => {
      if (
        error instanceof
          ChannelMonitorSmartScheduleChannelPrimaryRuleStabilityConfirmationRequiredError &&
        variables.request.confirmStabilityOverride !== true
      ) {
        setPrimaryConfirmation({ ...variables, channelRule: true })
        return
      }
      handleChannelMonitorMutationError(error)
    },
    onSuccess: async (response) => {
      const { total_routes: total, fixed_routes: fixed } = response.data
      let message = '渠道固定已保存'
      if (response.data.duration_minutes === null) {
        message = `已永久固定${response.data.group ? ` ${response.data.group} 分组` : '全部分组'}，当前 ${fixed}/${total} 个路由已固定`
      } else if (response.data.duration_minutes === 0) {
        message = '已解除渠道固定'
      } else {
        message = `已固定${response.data.group ? ` ${response.data.group} 分组` : '全部分组'} ${formatChannelMonitorSmartScheduleDuration(response.data.duration_minutes)}，当前 ${fixed}/${total} 个路由已固定`
      }
      if (fixed < total && response.data.duration_minutes !== 0) {
        message += `，${formatNumber(response.data.skipped_routes, 'zh-CN')} 个路由未生效，详情见固定项管理`
      }
      toast.success(message)
      closePrimaryDialog()
      await props.onActionComplete()
    },
  })
  const groupPauseMutation = useMutation({
    mutationFn: updateChannelMonitorSmartScheduleGroupPause,
    onError: handleChannelMonitorMutationError,
    onSuccess: async (response) => {
      const duration = response.data.duration_minutes
      let message = `已恢复“${response.data.group} / ${response.data.model}”路由流量`
      if (duration == null) {
        message = `已永久暂停“${response.data.group} / ${response.data.model}”路由流量`
      } else if (duration > 0) {
        message = `已暂停“${response.data.group} / ${response.data.model}”路由流量 ${formatChannelMonitorSmartScheduleDuration(duration)}`
      }
      toast.success(message)
      await props.onActionComplete()
    },
  })
  const rateLimitCooldownMutation = useMutation({
    mutationFn: updateChannelMonitorSmartScheduleRateLimitCooldown,
    onError: handleChannelMonitorMutationError,
    onSuccess: async (response) => {
      const duration = response.data.duration_minutes
      let message = `已恢复“${response.data.group} / ${response.data.model}”路由的 429 限制`
      if (duration == null) {
        message = `已永久暂停“${response.data.group} / ${response.data.model}”路由的 429 限制`
      } else if (duration > 0) {
        message = `已暂停“${response.data.group} / ${response.data.model}”路由的 429 限制 ${formatChannelMonitorSmartScheduleDuration(duration)}`
      }
      toast.success(message)
      setRateLimitTarget(null)
      await props.onActionComplete()
    },
  })
  const runMutation = useMutation({
    mutationFn: runChannelMonitorSmartSchedule,
    onError: handleChannelMonitorMutationError,
    onSuccess: async (response) => {
      toast.success(
        response.data.created
          ? '智能调度任务已创建'
          : '已有智能调度任务正在运行'
      )
      await props.onActionComplete()
    },
  })
  const submitPrimary = () => {
    if (!primaryTarget) return
    const durationMinutes = parseOptionalChannelMonitorSmartScheduleDuration(
      primaryDuration,
      525600
    )
    if (durationMinutes === undefined) return
    const request: ChannelMonitorSmartSchedulePrimaryUpdateRequest = {
      channelId: primaryTarget.channel_id,
      group: primaryTarget.group,
      model: primaryTarget.model,
      durationMinutes,
      allowStabilityDegrade: allowPrimaryStabilityDegrade,
    }
    if (primaryScope !== 'route') {
      channelPrimaryRuleMutation.mutate({
        request,
        route: primaryTarget,
      })
      return
    }
    if (
      channelMonitorSmartSchedulePrimaryRequiresConfirmation(
        primaryTarget,
        Date.now() / 1000
      )
    ) {
      setPrimaryConfirmation({ request, route: primaryTarget })
      return
    }
    primaryMutation.mutate({ request, route: primaryTarget })
  }
  const updateRouteKey =
    updateMutation.isPending && updateMutation.variables
      ? channelMonitorSmartScheduleRouteKey({
          channel_id: updateMutation.variables.channelId,
          group: updateMutation.variables.group,
          model: updateMutation.variables.model,
        })
      : null
  const groupPauseKey =
    groupPauseMutation.isPending && groupPauseMutation.variables
      ? channelMonitorSmartScheduleRouteKey({
          channel_id: groupPauseMutation.variables.channelId,
          group: groupPauseMutation.variables.group,
          model: groupPauseMutation.variables.model,
        })
      : null
  const rateLimitCooldownKey =
    rateLimitCooldownMutation.isPending && rateLimitCooldownMutation.variables
      ? channelMonitorSmartScheduleRouteKey({
          channel_id: rateLimitCooldownMutation.variables.channelId,
          group: rateLimitCooldownMutation.variables.group,
          model: rateLimitCooldownMutation.variables.model,
        })
      : null
  const stale = isChannelMonitorSmartScheduleResultStale(
    props.result?.generated_at || 0
  )
  const metricCoverage = props.result?.metric_coverage
  const incompleteMetricWindows: string[] = []
  if (metricCoverage?.aggregation_enabled) {
    if (
      !props.result?.metrics_error &&
      routes.some((route) => route.metrics_unavailable)
    ) {
      incompleteMetricWindows.push('部分路由窗口统计暂不可用')
    }
    if (!metricCoverage.performance_window_complete) {
      incompleteMetricWindows.push('性能窗口覆盖不足')
    }
    if (!metricCoverage.stability_window_complete) {
      incompleteMetricWindows.push('稳定性窗口覆盖不足')
    }
    if (metricCoverage.sample_limit_truncated) {
      incompleteMetricWindows.push('实时样本已达到单路由数量上限')
    }
  }

  if (props.isLoading) {
    return (
      <div className='flex flex-col gap-4'>
        <Skeleton className='h-20 w-full' />
        <Skeleton className='h-10 w-full' />
        <div className='grid gap-4 lg:grid-cols-2'>
          <Skeleton className='h-72 w-full' />
          <Skeleton className='h-72 w-full' />
        </div>
      </div>
    )
  }

  if (props.isError && !props.result) {
    return (
      <Empty className='min-h-72'>
        <EmptyHeader>
          <EmptyTitle>智能调度加载失败</EmptyTitle>
          <EmptyDescription>请刷新页面后重试</EmptyDescription>
        </EmptyHeader>
      </Empty>
    )
  }

  return (
    <div className='flex flex-col gap-4'>
      <ChannelMonitorSmartScheduleOverview
        enabled={props.result?.enabled === true}
        summary={summary}
        snapshot={snapshot}
        realtime={props.result}
        refreshFailed={props.isError && !!props.result}
        stale={stale}
        runDisabled={!props.active || props.isError}
        running={runMutation.isPending}
        onOpenHistory={props.onOpenHistory}
        onOpenPrimaryManagement={() => setPrimaryManagementOpen(true)}
        onOpenSettings={props.onOpenSettings}
        onRun={() => runMutation.mutate()}
      />

      {metricCoverage?.aggregation_enabled &&
      incompleteMetricWindows.length > 0 ? (
        <Alert className='mx-4 w-auto'>
          <HugeiconsIcon icon={Alert02Icon} aria-hidden='true' />
          <AlertTitle>调度窗口数据尚未覆盖完整</AlertTitle>
          <AlertDescription>
            {incompleteMetricWindows.join('、')}。当前实时样本覆盖从{' '}
            {metricCoverage.aggregated_from > 0
              ? formatTimestampToDate(metricCoverage.aggregated_from)
              : '尚未建立'}{' '}
            到{' '}
            {metricCoverage.aggregated_through > 0
              ? formatTimestampToDate(metricCoverage.aggregated_through)
              : '尚未建立'}
            ；配置为保留 {metricCoverage.realtime_retention_minutes}{' '}
            分钟、每个渠道模型最多 {metricCoverage.realtime_sample_limit} 条
            {!metricCoverage.configured_retention_sufficient
              ? '；保留时间短于最长调度窗口，请调整智能调度设置'
              : ''}
            。
          </AlertDescription>
        </Alert>
      ) : null}

      {props.result?.enabled &&
      routingAvailable &&
      (summary.degradedCount > 0 ||
        summary.failedCount > 0 ||
        summary.probingCount > 0 ||
        summary.insufficientSampleCount > 0 ||
        summary.pausedCount > 0) ? (
        <section
          className='border-border flex flex-wrap items-center gap-2 border-b px-4 pb-3'
          aria-label='当前调度状态'
        >
          <span className='text-muted-foreground mr-1 text-xs font-medium'>
            当前调度状态
          </span>
          {summary.degradedCount > 0 ? (
            <Badge
              render={<button type='button' />}
              variant='destructive'
              className='cursor-pointer'
              onClick={() => {
                if (firstDegradedPool) selectPool(firstDegradedPool)
              }}
            >
              稳定性降级 {summary.degradedCount}
            </Badge>
          ) : null}
          {summary.failedCount > 0 ? (
            <Badge
              render={<button type='button' />}
              variant='destructive'
              className='cursor-pointer'
              onClick={() => {
                if (firstFailedPool) selectPool(firstFailedPool)
              }}
            >
              最近调度失败 {summary.failedCount}
            </Badge>
          ) : null}
          {summary.probingCount > 0 ? (
            <Badge
              render={<button type='button' />}
              variant='warning'
              className='cursor-pointer'
              onClick={() => {
                if (firstProbingPool) selectPool(firstProbingPool)
              }}
            >
              稳定性试放 {summary.probingCount}
            </Badge>
          ) : null}
          {summary.insufficientSampleCount > 0 ? (
            <Badge
              render={<button type='button' />}
              variant='warning'
              className='cursor-pointer'
              onClick={() => {
                if (firstInsufficientSamplePool) {
                  selectPool(firstInsufficientSamplePool)
                }
              }}
            >
              统一采样 {summary.insufficientSampleCount}
            </Badge>
          ) : null}
          {summary.pausedCount > 0 ? (
            <Badge
              render={<button type='button' />}
              variant='warning'
              className='cursor-pointer'
              onClick={() => {
                if (firstPausedPool) selectPool(firstPausedPool)
              }}
            >
              流量已暂停 {summary.pausedCount}
            </Badge>
          ) : null}
        </section>
      ) : null}

      {!props.result?.enabled ? (
        <Empty className='min-h-72'>
          <EmptyHeader>
            <EmptyTitle>智能调度尚未启用</EmptyTitle>
            <EmptyDescription>
              启用后将按照分组和模型建立独立调度池
            </EmptyDescription>
          </EmptyHeader>
          <Button type='button' onClick={props.onOpenSettings}>
            <HugeiconsIcon icon={Settings02Icon} data-icon='inline-start' />
            打开调度设置
          </Button>
        </Empty>
      ) : null}

      {props.result?.enabled && groups.length === 0 ? (
        <Empty className='min-h-72'>
          <EmptyHeader>
            <EmptyTitle>暂无智能调度路由</EmptyTitle>
            <EmptyDescription>请先在调度设置中配置分组和模型</EmptyDescription>
          </EmptyHeader>
        </Empty>
      ) : null}

      {props.result?.enabled && groups.length > 0 ? (
        <div className='grid items-start gap-4 xl:grid-cols-[16rem_minmax(0,1fr)]'>
          <aside className='grid min-w-0 gap-3 xl:sticky xl:top-4'>
            <div className='grid min-w-0 gap-2'>
              <div className='text-muted-foreground px-1 text-xs font-medium'>
                1. 选择分组
              </div>
              <nav
                className='flex gap-2 overflow-x-auto pb-1 xl:flex-col xl:overflow-visible xl:pb-0'
                aria-label='智能调度分组'
              >
                {groups.map((group) => {
                  const selected = group === visibleGroup
                  const warningCount = routingAvailable
                    ? (warningCountByGroup.get(group) ?? 0)
                    : 0
                  return (
                    <button
                      key={group}
                      type='button'
                      className={cn(
                        'focus-visible:ring-ring/50 flex min-h-12 shrink-0 items-center justify-between gap-2 rounded-md border px-3 py-2 text-sm outline-none transition-colors focus-visible:ring-3',
                        selected
                          ? 'border-foreground/20 bg-muted text-foreground'
                          : 'bg-background hover:bg-muted/50'
                      )}
                      aria-pressed={selected}
                      onClick={() => selectGroup(group)}
                    >
                      <span className='min-w-0 flex-1 text-left'>
                        <span
                          className='block truncate font-medium'
                          title={group}
                        >
                          {group}
                        </span>
                        <span
                          className={cn(
                            'block font-mono text-xs tabular-nums',
                            selected
                              ? 'text-foreground/70'
                              : 'text-muted-foreground'
                          )}
                        >
                          x{formatMonitorRatio(props.groupRatios[group] ?? 1)} ·{' '}
                          {poolCountByGroup.get(group) ?? 0} 池
                        </span>
                      </span>
                      {warningCount > 0 ? (
                        <span
                          className={cn(
                            'flex size-5 items-center justify-center rounded-full text-[11px] font-medium tabular-nums',
                            selected
                              ? 'bg-warning/15 text-warning'
                              : 'bg-warning/10 text-warning'
                          )}
                          aria-label={`${warningCount} 个调度池需要关注`}
                        >
                          {warningCount}
                        </span>
                      ) : null}
                    </button>
                  )
                })}
              </nav>
            </div>
          </aside>

          <div className='grid min-w-0 gap-4'>
            <section
              className='border-border grid min-w-0 gap-2 border-b pb-3'
              aria-label={`${visibleGroup} 分组下的模型选择`}
            >
              <div className='flex items-center justify-between gap-2 px-1'>
                <span className='min-w-0 truncate text-sm font-medium'>
                  选择模型
                  <span className='text-muted-foreground'>
                    {' '}
                    · {visibleGroup}
                  </span>
                </span>
                <span className='text-muted-foreground font-mono text-xs tabular-nums'>
                  {visibleModels.length} 个模型
                </span>
              </div>
              <nav
                className='flex gap-2 overflow-x-auto pb-1 xl:max-h-32 xl:flex-wrap xl:overflow-y-auto xl:pr-1 xl:pb-0'
                aria-label={`${visibleGroup} 分组下的智能调度模型`}
              >
                {visiblePools.map((pool) => {
                  const selected = pool.summary.model === visibleModel
                  const needsAttention =
                    pool.summary.degradedCount > 0 ||
                    pool.summary.probingCount > 0 ||
                    pool.summary.insufficientSampleCount > 0 ||
                    pool.summary.failedCount > 0 ||
                    pool.summary.pausedCount > 0
                  return (
                    <button
                      key={pool.summary.model}
                      type='button'
                      className={cn(
                        'focus-visible:ring-ring/50 flex min-h-12 min-w-48 shrink-0 items-center justify-between gap-2 rounded-md border px-3 py-2 text-sm outline-none transition-colors focus-visible:ring-3',
                        selected
                          ? 'border-foreground/20 bg-muted text-foreground'
                          : 'bg-background hover:bg-muted/50'
                      )}
                      aria-pressed={selected}
                      onClick={() => selectPool(pool)}
                    >
                      <span className='min-w-0 flex-1 text-left'>
                        <span
                          className='block truncate font-medium'
                          title={pool.summary.model}
                        >
                          {pool.summary.model}
                        </span>
                        <span
                          className={cn(
                            'block text-xs tabular-nums',
                            selected
                              ? 'text-foreground/70'
                              : 'text-muted-foreground'
                          )}
                        >
                          可调度{' '}
                          {routingAvailable
                            ? `${pool.summary.activeCount}/${pool.summary.participatingCount}`
                            : '未知'}
                        </span>
                      </span>
                      {routingAvailable && needsAttention ? (
                        <span
                          className='bg-warning size-2 shrink-0 rounded-full'
                          aria-label='需要关注'
                        />
                      ) : null}
                    </button>
                  )
                })}
              </nav>
            </section>

            {visiblePool ? (
              <ChannelMonitorSmartSchedulePool
                key={`${visiblePool.summary.group}\u0000${visiblePool.summary.model}`}
                pool={visiblePool}
                policy={policyByGroup.get(visiblePool.summary.group)}
                channelsById={channelsById}
                placements={placements}
                performanceByRoute={performanceByRoute}
                businessPerformanceByRoute={businessPerformanceByRoute}
                stabilityByRoute={stabilityByRoute}
                samplesByRoute={samplesByRoute}
                routingAvailable={routingAvailable}
                refreshFailed={props.isError}
                metricsUnavailable={
                  !!props.result?.metrics_error ||
                  props.result?.metrics_included === false
                }
                realtimeDegraded={props.result?.realtime_degraded === true}
                updateRouteKey={updateRouteKey}
                groupPauseKey={groupPauseKey}
                rateLimitCooldownKey={rateLimitCooldownKey}
                updateDisabled={
                  updateMutation.isPending ||
                  primaryMutation.isPending ||
                  channelPrimaryRuleMutation.isPending ||
                  groupPauseMutation.isPending ||
                  rateLimitCooldownMutation.isPending
                }
                onParticipationChange={(route, checked) =>
                  updateMutation.mutate({
                    channelId: route.channel_id,
                    group: route.group,
                    model: route.model,
                    excluded: !checked,
                  })
                }
                onClearProtection={setClearTarget}
                onSetPrimary={openSinglePrimary}
                onEditFixedOrder={(route) =>
                  setFixedOrderTarget({
                    group: visibleGroup,
                    model: visibleModel,
                    route,
                  })
                }
                onClearPrimary={(route) => {
                  if (route.state.manual_primary_channel_rule) {
                    setPrimaryManagementOpen(true)
                    return
                  }
                  primaryMutation.mutate({
                    route,
                    request: {
                      channelId: route.channel_id,
                      group: route.group,
                      model: route.model,
                      durationMinutes: 0,
                      allowStabilityDegrade: false,
                    },
                  })
                }}
                onGroupPauseChange={(route, durationMinutes) =>
                  groupPauseMutation.mutate({
                    channelId: route.channel_id,
                    group: route.group,
                    model: route.model,
                    durationMinutes,
                  })
                }
                onRateLimitCooldownChange={(route) => {
                  if (
                    channelMonitorSmartScheduleUntilIsPermanent(
                      route.rate_limit_bypass_until
                    )
                  ) {
                    setRateLimitDuration('')
                  } else {
                    const remainingMinutes = Math.ceil(
                      ((route.rate_limit_bypass_until ?? 0) -
                        Date.now() / 1000) /
                        60
                    )
                    setRateLimitDuration(
                      String(
                        Math.min(
                          MAX_RATE_LIMIT_COOLDOWN_MINUTES,
                          Math.max(1, remainingMinutes)
                        )
                      )
                    )
                  }
                  setRateLimitTarget(route)
                }}
              />
            ) : (
              <Empty className='min-h-72'>
                <EmptyHeader>
                  <EmptyTitle>当前分组暂无模型池</EmptyTitle>
                  <EmptyDescription>
                    请检查该分组的模型和渠道配置
                  </EmptyDescription>
                </EmptyHeader>
              </Empty>
            )}
          </div>
        </div>
      ) : null}

      <ChannelMonitorSmartScheduleClearDialog
        route={clearTarget}
        onActionComplete={props.onActionComplete}
        onOpenChange={(open) => {
          if (!open) setClearTarget(null)
        }}
      />
      {rateLimitTarget ? (
        <Dialog
          open
          onOpenChange={(open) => {
            if (!open && !rateLimitCooldownMutation.isPending) {
              setRateLimitTarget(null)
            }
          }}
        >
          <DialogContent className='sm:max-w-md'>
            <DialogHeader>
              <DialogTitle>
                {(rateLimitTarget.rate_limit_bypass_until ?? 0) >
                Date.now() / 1000
                  ? '更新 429 限制暂停时间'
                  : '暂停 429 限制'}
              </DialogTitle>
              <DialogDescription>
                {rateLimitTarget.channel_name} 在“{rateLimitTarget.group}
                ”分组使用“
                {rateLimitTarget.model}”模型的路由将在指定时间内忽略 429
                限制：429 不计入智能调度样本，也不会触发或受到 429
                冷却影响。该设置优先于自动 429
                冷却，并同时作用于该渠道同一模型的其他分组路由。
              </DialogDescription>
            </DialogHeader>
            <FieldGroup className='gap-3'>
              <Field>
                <FieldLabel htmlFor='channel-monitor-rate-limit-duration'>
                  暂停时长（可选）
                </FieldLabel>
                <div className='flex items-center gap-2'>
                  <Input
                    id='channel-monitor-rate-limit-duration'
                    type='number'
                    min={1}
                    max={MAX_RATE_LIMIT_COOLDOWN_MINUTES}
                    step={1}
                    placeholder='留空表示永久'
                    value={rateLimitDuration}
                    onChange={(event) =>
                      setRateLimitDuration(event.target.value)
                    }
                    aria-label='429 限制暂停时长（分钟）'
                  />
                  <span className='text-muted-foreground text-sm'>分钟</span>
                </div>
                <FieldDescription>
                  留空表示永久暂停，可随时手动恢复。
                </FieldDescription>
              </Field>
            </FieldGroup>
            <DialogFooter>
              <Button
                variant='outline'
                disabled={rateLimitCooldownMutation.isPending}
                onClick={() => setRateLimitTarget(null)}
              >
                <HugeiconsIcon icon={Cancel01Icon} data-icon='inline-start' />
                取消
              </Button>
              {(rateLimitTarget.rate_limit_bypass_until ?? 0) >
              Date.now() / 1000 ? (
                <Button
                  variant='outline'
                  disabled={rateLimitCooldownMutation.isPending}
                  onClick={() =>
                    rateLimitCooldownMutation.mutate({
                      channelId: rateLimitTarget.channel_id,
                      group: rateLimitTarget.group,
                      model: rateLimitTarget.model,
                      durationMinutes: 0,
                    })
                  }
                >
                  恢复 429 限制
                </Button>
              ) : null}
              <Button
                disabled={
                  rateLimitCooldownMutation.isPending ||
                  parseOptionalChannelMonitorSmartScheduleDuration(
                    rateLimitDuration,
                    MAX_RATE_LIMIT_COOLDOWN_MINUTES
                  ) === undefined
                }
                onClick={() => {
                  const durationMinutes =
                    parseOptionalChannelMonitorSmartScheduleDuration(
                      rateLimitDuration,
                      MAX_RATE_LIMIT_COOLDOWN_MINUTES
                    )
                  if (durationMinutes === undefined) return
                  rateLimitCooldownMutation.mutate({
                    channelId: rateLimitTarget.channel_id,
                    group: rateLimitTarget.group,
                    model: rateLimitTarget.model,
                    durationMinutes,
                  })
                }}
              >
                {rateLimitCooldownMutation.isPending ? (
                  <Spinner data-icon='inline-start' />
                ) : (
                  <HugeiconsIcon icon={Alert02Icon} data-icon='inline-start' />
                )}
                更新限制暂停时间
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>
      ) : null}
      {primaryTarget ? (
        <Dialog
          open
          onOpenChange={(open) => {
            if (
              !open &&
              !primaryMutation.isPending &&
              !channelPrimaryRuleMutation.isPending
            ) {
              closePrimaryDialog()
            }
          }}
        >
          <DialogContent className='sm:max-w-md'>
            <DialogHeader>
              <DialogTitle>{primaryDialogTitle}</DialogTitle>
              <DialogDescription>
                {primaryScope !== 'route' ? (
                  <>
                    {primaryTarget.channel_name} 将固定
                    {primaryScope === 'group'
                      ? ` ${primaryTarget.group} 分组内`
                      : '所有分组内'}
                    当前及以后新增的模型。已有单模型固定可以覆盖这项渠道固定。
                  </>
                ) : (
                  <>
                    {primaryTarget.channel_name}{' '}
                    将固定在当前分组和模型中；渠道固定不会覆盖这项单模型固定。
                  </>
                )}
                {primaryScope === 'route' &&
                primaryTarget.state.manual_primary_until > 0
                  ? ` 当前固定至 ${formatChannelMonitorSmartScheduleUntil(primaryTarget.state.manual_primary_until)}。`
                  : null}
              </DialogDescription>
            </DialogHeader>
            <FieldGroup className='gap-3'>
              <Field>
                <FieldLabel>固定范围</FieldLabel>
                <RadioGroup
                  value={primaryScope}
                  onValueChange={(value) => {
                    if (
                      value === 'route' ||
                      value === 'group' ||
                      value === 'all'
                    ) {
                      setPrimaryScope(value)
                    }
                  }}
                  aria-label='固定范围'
                  className='gap-2'
                >
                  <label className='flex items-center gap-2 text-sm'>
                    <RadioGroupItem value='route' />
                    固定当前分组的当前模型
                  </label>
                  <label className='flex items-center gap-2 text-sm'>
                    <RadioGroupItem value='group' />
                    固定当前分组的所有模型
                  </label>
                  <label className='flex items-center gap-2 text-sm'>
                    <RadioGroupItem value='all' />
                    固定全部分组的所有模型
                  </label>
                </RadioGroup>
              </Field>
              {channelPrimaryRulePreview ? (
                <div className='bg-muted/30 grid gap-1 rounded-md px-3 py-2 text-xs'>
                  <span>
                    当前覆盖{' '}
                    {formatNumber(
                      channelPrimaryRulePreview.routeCount,
                      'zh-CN'
                    )}{' '}
                    个参与调度的模型路由；后续新增模型会自动纳入。
                  </span>
                  <span>已有单模型固定可以覆盖渠道固定。</span>
                  {channelPrimaryRulePreview.suspended > 0 && (
                    <span>
                      另有{' '}
                      {formatNumber(
                        channelPrimaryRulePreview.suspended,
                        'zh-CN'
                      )}{' '}
                      个路由使用手动顺序，单渠道规则在这些路由暂挂。
                    </span>
                  )}
                  {channelPrimaryRulePreview.stabilityProtected > 0 ? (
                    <span className='text-warning'>
                      {channelPrimaryRulePreview.stabilityProtected}{' '}
                      个路由处于稳定性保护中，提交后需要确认解除保护。
                    </span>
                  ) : null}
                </div>
              ) : null}
              <Field>
                <FieldLabel htmlFor='channel-monitor-manual-primary-duration'>
                  固定时长（可选）
                </FieldLabel>
                <div className='flex items-center gap-2'>
                  <Input
                    id='channel-monitor-manual-primary-duration'
                    type='number'
                    min={1}
                    max={525600}
                    step={1}
                    placeholder='留空表示永久'
                    value={primaryDuration}
                    onChange={(event) => setPrimaryDuration(event.target.value)}
                    aria-label='固定时长（分钟）'
                  />
                  <span className='text-muted-foreground text-sm'>分钟</span>
                </div>
                <FieldDescription>
                  留空表示永久固定，可随时解除。
                </FieldDescription>
              </Field>
              <ChannelMonitorSmartSchedulePrimaryStabilityField
                checked={allowPrimaryStabilityDegrade}
                onCheckedChange={setAllowPrimaryStabilityDegrade}
              />
            </FieldGroup>
            <DialogFooter>
              <Button
                variant='outline'
                disabled={
                  primaryMutation.isPending ||
                  channelPrimaryRuleMutation.isPending
                }
                onClick={closePrimaryDialog}
              >
                <HugeiconsIcon icon={Cancel01Icon} data-icon='inline-start' />
                取消
              </Button>
              <Button
                disabled={
                  primaryMutation.isPending ||
                  channelPrimaryRuleMutation.isPending ||
                  parseOptionalChannelMonitorSmartScheduleDuration(
                    primaryDuration,
                    525600
                  ) === undefined
                }
                onClick={submitPrimary}
              >
                {primaryMutation.isPending ||
                channelPrimaryRuleMutation.isPending ? (
                  <Spinner data-icon='inline-start' />
                ) : (
                  <HugeiconsIcon icon={PinIcon} data-icon='inline-start' />
                )}
                {primarySubmitLabel}
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>
      ) : null}
      <ChannelMonitorSmartSchedulePrimaryConfirmDialog
        route={primaryConfirmation?.route ?? null}
        channelRule={primaryConfirmation?.channelRule === true}
        channelRuleGroup={
          primaryConfirmation?.channelRule && primaryScope === 'group'
            ? primaryConfirmation.route.group
            : ''
        }
        pending={
          primaryMutation.isPending || channelPrimaryRuleMutation.isPending
        }
        onOpenChange={(open) => {
          if (
            !open &&
            !primaryMutation.isPending &&
            !channelPrimaryRuleMutation.isPending
          ) {
            setPrimaryConfirmation(null)
          }
        }}
        onConfirm={() => {
          if (!primaryConfirmation) return
          const variables = {
            ...primaryConfirmation,
            request: {
              ...primaryConfirmation.request,
              confirmStabilityOverride: true,
            },
          }
          if (primaryConfirmation.channelRule) {
            channelPrimaryRuleMutation.mutate(variables)
          } else {
            primaryMutation.mutate(variables)
          }
        }}
      />
      {fixedOrderTarget ? (
        <ChannelMonitorSmartScheduleFixedOrderDialog
          target={fixedOrderTarget}
          groupPolicies={props.groupPolicies}
          controlRevision={props.controlRevision}
          routes={props.result?.routes ?? EMPTY_ROUTES}
          onClose={() => setFixedOrderTarget(null)}
          onSinglePrimary={openSinglePrimary}
          onActionComplete={props.onActionComplete}
        />
      ) : null}
      <ChannelMonitorSmartSchedulePrimaryManagementDialog
        open={primaryManagementOpen}
        groupPolicies={props.groupPolicies}
        routes={routes}
        onEditFixedOrder={(target) => {
          setPrimaryManagementOpen(false)
          setFixedOrderTarget(target)
        }}
        onOpenChange={setPrimaryManagementOpen}
        onActionComplete={props.onActionComplete}
      />
    </div>
  )
}
