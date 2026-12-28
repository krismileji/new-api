import { useMutation } from '@tanstack/react-query'
import { useState } from 'react'
import { toast } from 'sonner'

import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Spinner } from '@/components/ui/spinner'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'

import { updateChannelMonitorSettings } from '../api'
import {
  handleChannelMonitorMutationError,
  shouldReloadChannelMonitorSettings,
} from '../lib/error'
import { fixedOrderError, MAX_SMART_SCHEDULE_MODEL_COUNT } from '../lib/schema'
import { fixedOrderCandidates } from '../lib/smart-schedule-fixed-order'
import type {
  ChannelMonitorSmartScheduleFixedOrder as FixedOrder,
  ChannelMonitorSmartScheduleGroupPolicy as GroupPolicy,
  ChannelMonitorSmartScheduleRoute as Route,
} from '../types'
import { ChannelMonitorSmartScheduleFixedOrder } from './channel-monitor-smart-schedule-fixed-order'

export type FixedOrderTarget = {
  group: string
  model: string
  route?: Route
}

type Props = {
  target: FixedOrderTarget
  groupPolicies: readonly GroupPolicy[]
  controlRevision: string
  routes: readonly Route[]
  onSinglePrimary: (route: Route) => void
  onClose: () => void
  onActionComplete: () => Promise<void>
}

export function ChannelMonitorSmartScheduleFixedOrderDialog(props: Props) {
  const { group, model, route } = props.target
  const [scope, setScope] = useState(model)
  // A refresh while editing must not pair an older draft with a newer revision.
  const [revision] = useState(props.controlRevision)
  const policy = props.groupPolicies.find((item) => item.group === group)
  const overrides = new Map(Object.entries(policy?.model_fixed_orders ?? {}))
  const [drafts, setDrafts] = useState(() => {
    const drafts = new Map<string, FixedOrder | undefined>()
    if (!policy) return drafts
    for (const key of new Set([model, ''])) {
      const existing = key ? overrides.get(key) : policy.fixed_order
      if (!route) {
        drafts.set(key, existing)
        continue
      }
      const order = existing ?? policy.fixed_order
      const candidates = fixedOrderCandidates(
        props.routes,
        group,
        key,
        Date.now() / 1000
      )
      const ids = order?.channel_ids?.length
        ? [...order.channel_ids]
        : candidates.pinnedIds
      const logical = route.logical_channel_id
      if (
        !ids.some(
          (id) =>
            id === route.channel_id ||
            (logical &&
              candidates.channels.get(id)?.logical_channel_id === logical)
        )
      ) {
        ids.push(route.channel_id)
      }
      drafts.set(key, { ...order, mode: 'manual', channel_ids: ids })
    }
    return drafts
  })
  const [confirmed, setConfirmed] = useState(false)
  const mutation = useMutation({
    mutationFn: updateChannelMonitorSettings,
    onSuccess: async () => {
      toast.success('渠道调度方式已保存')
      props.onClose()
      await props.onActionComplete()
    },
    onError: (error) => {
      handleChannelMonitorMutationError(error)
      if (shouldReloadChannelMonitorSettings(error)) {
        props.onClose()
        void props.onActionComplete()
      }
    },
  })
  const draft = drafts.get(scope)
  const saved = scope ? overrides.get(scope) : policy?.fixed_order
  const needsProtection =
    draft?.mode === 'manual' &&
    (!policy?.stability_enabled || policy.immediate_ejection_enabled === false)
  const unchanged = JSON.stringify(saved) === JSON.stringify(draft)
  let error = fixedOrderError(draft)
  if (!policy || props.controlRevision !== revision) {
    error = '调度设置已变更，请关闭后重新编辑'
  } else if (
    scope &&
    !saved &&
    draft &&
    overrides.size >= MAX_SMART_SCHEDULE_MODEL_COUNT
  ) {
    error = '单独配置渠道顺序的模型不能超过 100 个'
  }
  const save = () => {
    if (!policy || error || (needsProtection && !confirmed)) return
    const next = { ...policy }
    if (scope) {
      if (draft) overrides.set(scope, draft)
      else overrides.delete(scope)
      next.model_fixed_orders = overrides.size
        ? Object.fromEntries(overrides)
        : undefined
    } else {
      next.fixed_order = draft
    }
    if (needsProtection) {
      next.stability_enabled = true
      next.immediate_ejection_enabled = true
    }
    mutation.mutate({
      smart_schedule_control_revision: revision,
      smart_schedule_group_policies: props.groupPolicies.map((item) =>
        item.group === group ? next : item
      ),
    })
  }
  const active = overrides.get(model) ?? policy?.fixed_order
  return (
    <Dialog
      open
      title='固定渠道顺序'
      description={
        scope
          ? `${group} / ${scope} · 单独设置此模型的调度方式`
          : `${group} 分组 · 作用于所有未单独设置的模型`
      }
      onOpenChange={(open) => {
        if (!open && !mutation.isPending) props.onClose()
      }}
      headerClassName='pr-8'
      descriptionClassName='break-all'
      bodyClassName='flex flex-col gap-4'
      footer={
        <>
          <Button
            variant='outline'
            disabled={mutation.isPending}
            onClick={props.onClose}
          >
            取消
          </Button>
          <Button
            disabled={
              mutation.isPending ||
              !!error ||
              unchanged ||
              (needsProtection && !confirmed)
            }
            onClick={save}
          >
            {mutation.isPending && <Spinner data-icon='inline-start' />}
            {scope ? '保存当前模型' : '保存分组默认'}
          </Button>
        </>
      }
    >
      {model && (
        <Tabs
          value={scope ? 'model' : 'group'}
          onValueChange={(value) => setScope(value === 'model' ? model : '')}
        >
          <TabsList aria-label='固定顺序范围'>
            <TabsTrigger value='model'>当前模型</TabsTrigger>
            <TabsTrigger value='group'>分组默认</TabsTrigger>
          </TabsList>
        </Tabs>
      )}
      <ChannelMonitorSmartScheduleFixedOrder
        key={scope}
        group={group}
        model={scope}
        routes={props.routes}
        order={draft}
        groupOrder={policy?.fixed_order}
        onChange={(next) =>
          setDrafts((previous) => new Map(previous).set(scope, next))
        }
      />
      {needsProtection && (
        <label className='flex items-start gap-2 text-sm'>
          <Checkbox checked={confirmed} onCheckedChange={setConfirmed} />
          同时为整个分组开启稳定性保护和立即摘除，其他模型也会受到影响
        </label>
      )}
      {error && (
        <p role='alert' className='text-destructive text-sm'>
          {error}
        </p>
      )}
      {route && active?.mode !== 'manual' && !route.fixed_order && (
        <Button
          variant='link'
          className='w-fit px-0'
          disabled={mutation.isPending}
          onClick={() => props.onSinglePrimary(route)}
        >
          限时或跨分组固定单个渠道
        </Button>
      )}
    </Dialog>
  )
}
