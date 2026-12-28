import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation } from '@tanstack/react-query'
import { useState } from 'react'
import { useForm, useWatch } from 'react-hook-form'
import { toast } from 'sonner'

import { Dialog } from '@/components/dialog'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Field, FieldGroup, FieldLabel } from '@/components/ui/field'
import { Spinner } from '@/components/ui/spinner'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { handleServerError } from '@/lib/handle-server-error'

import { updateChannelMonitorSettings } from '../api'
import { shouldReloadChannelMonitorSettings } from '../lib/error'
import { createFixedOrderEditSchema, type FixedOrderEdit } from '../lib/schema'
import { fixedOrderCandidates } from '../lib/smart-schedule-fixed-order'
import type {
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
  // A refresh while editing must not pair an older draft with a newer revision.
  const [revision] = useState(props.controlRevision)
  const policy = props.groupPolicies.find((item) => item.group === group)
  const overrides = new Map(Object.entries(policy?.model_fixed_orders ?? {}))
  const [schema] = useState(() => createFixedOrderEditSchema(policy))
  const [defaultValues] = useState<FixedOrderEdit>(() => {
    const drafts: FixedOrderEdit = {
      scope: model,
      modelOrder: overrides.get(model),
      groupOrder: policy?.fixed_order,
      confirmed: false,
    }
    if (!policy || !route) return drafts
    for (const key of new Set([model, ''])) {
      const field = key ? 'modelOrder' : 'groupOrder'
      const order = drafts[field] ?? policy.fixed_order
      const candidates = fixedOrderCandidates(
        props.routes,
        group,
        key,
        Date.now() / 1000,
        policy.models
      )
      const ids = order?.channel_ids?.length
        ? [...order.channel_ids]
        : candidates.pinnedIds
      const logical = candidates.logicalByChannel.get(route.channel_id)
      const listed = ids.some(
        (id) =>
          id === route.channel_id ||
          (logical && candidates.logicalByChannel.get(id) === logical)
      )
      // Editing an inherited member must not create a model override.
      if (listed && order?.mode === 'manual') continue
      if (!listed) ids.push(route.channel_id)
      drafts[field] = { ...order, mode: 'manual', channel_ids: ids }
    }
    return drafts
  })
  const form = useForm<FixedOrderEdit>({
    resolver: zodResolver(schema),
    defaultValues,
  })
  const mutation = useMutation({
    mutationFn: updateChannelMonitorSettings,
    onSuccess: async () => {
      toast.success('渠道调度方式已保存')
      props.onClose()
      await props.onActionComplete()
    },
    onError: (error) => {
      handleServerError(error, '渠道调度方式保存失败')
      if (shouldReloadChannelMonitorSettings(error)) {
        props.onClose()
        void props.onActionComplete()
      }
    },
  })
  const [scope, modelOrder, groupOrder, confirmed] = useWatch({
    control: form.control,
    name: ['scope', 'modelOrder', 'groupOrder', 'confirmed'],
  })
  const field = scope ? 'modelOrder' : 'groupOrder'
  const draft = scope ? modelOrder : groupOrder
  const saved = scope ? overrides.get(scope) : policy?.fixed_order
  const needsProtection =
    draft?.mode === 'manual' &&
    (!policy?.stability_enabled || policy.immediate_ejection_enabled === false)
  const unchanged = JSON.stringify(saved) === JSON.stringify(draft)
  const stale = !policy || props.controlRevision !== revision
  const validation = schema.safeParse({
    scope,
    modelOrder,
    groupOrder,
    confirmed,
  })
  const error = stale
    ? '调度设置已变更，请关闭后重新编辑'
    : validation.error?.issues[0]?.message
  const save = form.handleSubmit((submitted) => {
    if (!policy || stale || unchanged || mutation.isPending) return
    const order = submitted[field]
    const next = { ...policy }
    if (scope) {
      const updated = new Map(overrides)
      if (order) updated.set(scope, order)
      else updated.delete(scope)
      next.model_fixed_orders = updated.size
        ? Object.fromEntries(updated)
        : undefined
    } else {
      next.fixed_order = order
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
  })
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
            type='submit'
            form='fixed-order-form'
            disabled={mutation.isPending || !!error || unchanged}
          >
            {mutation.isPending && <Spinner data-icon='inline-start' />}
            {scope ? '保存当前模型' : '保存分组默认'}
          </Button>
        </>
      }
    >
      <form id='fixed-order-form' onSubmit={save}>
        <FieldGroup className='gap-4'>
          {model && (
            <Tabs
              value={scope ? 'model' : 'group'}
              onValueChange={(value) =>
                form.setValue('scope', value === 'model' ? model : '')
              }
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
            models={policy?.models}
            routes={props.routes}
            order={draft}
            groupOrder={policy?.fixed_order}
            onChange={(next) => form.setValue(field, next)}
          />
          {needsProtection && (
            <Field orientation='horizontal'>
              <Checkbox
                id='fixed-order-protection'
                checked={confirmed}
                onCheckedChange={(value) => form.setValue('confirmed', value)}
              />
              <FieldLabel htmlFor='fixed-order-protection'>
                同时为整个分组开启稳定性保护和立即摘除，其他模型也会受到影响
              </FieldLabel>
            </Field>
          )}
          {error && (
            <Alert variant='destructive'>
              <AlertDescription>{error}</AlertDescription>
            </Alert>
          )}
        </FieldGroup>
      </form>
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
