import { Reorder } from 'motion/react'
import { useMemo, useState } from 'react'

import { AutoGroupOrderItem } from '@/components/auto-group-order-item'
import { Badge } from '@/components/ui/badge'
import {
  Combobox,
  ComboboxContent,
  ComboboxEmpty,
  ComboboxInput,
  ComboboxItem,
  ComboboxList,
} from '@/components/ui/combobox'
import { FieldDescription } from '@/components/ui/field'
import { Switch } from '@/components/ui/switch'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'
import { formatNumber } from '@/lib/format'

import { fixedOrderCandidates } from '../lib/smart-schedule-fixed-order'
import type {
  ChannelMonitorSmartScheduleFixedOrder as FixedOrder,
  ChannelMonitorSmartScheduleRoute,
} from '../types'

type FixedOrderProps = {
  group: string
  model: string
  models?: readonly string[]
  routes: readonly ChannelMonitorSmartScheduleRoute[]
  order?: FixedOrder
  groupOrder?: FixedOrder
  onChange: (order: FixedOrder | undefined) => void
}

type OrderOption = { value: string; label: string }

export function FixedOrderPicker(props: {
  label: string
  placeholder: string
  options: OrderOption[]
  value?: string
  onSelect: (value: string) => void
}) {
  return (
    <Combobox
      items={props.options}
      value={props.options.find((item) => item.value === props.value) ?? null}
      isItemEqualToValue={(item, value) => item.value === value.value}
      onValueChange={(item) => {
        if (item) props.onSelect(item.value)
      }}
    >
      <ComboboxInput
        className='w-full ring-inset'
        aria-label={props.label}
        triggerAriaLabel={props.label}
        placeholder={props.placeholder}
      />
      <ComboboxContent>
        <ComboboxEmpty>没有匹配项</ComboboxEmpty>
        <ComboboxList>
          {(item: OrderOption) => (
            <ComboboxItem key={item.value} value={item}>
              <span className='min-w-0 break-all'>{item.label}</span>
            </ComboboxItem>
          )}
        </ComboboxList>
      </ComboboxContent>
    </Combobox>
  )
}

export function ChannelMonitorSmartScheduleFixedOrder(props: FixedOrderProps) {
  const [openedAt] = useState(() => Date.now() / 1000)
  const scope = useMemo(
    () =>
      fixedOrderCandidates(
        props.routes,
        props.group,
        props.model,
        openedAt,
        props.models
      ),
    [props.routes, props.group, props.model, props.models, openedAt]
  )
  const mode = props.order?.mode ?? (props.model ? 'inherit' : 'auto')
  const order = props.order ?? props.groupOrder
  const ids = order?.channel_ids ?? []
  const automatic = order?.auto_failback ?? true
  const selectedGroups = new Set(
    ids.map((id) => scope.logicalByChannel.get(id))
  )
  const options = [...scope.candidates.values()]
    .filter(({ id }) => {
      const logical = scope.logicalByChannel.get(id)
      return !ids.includes(id) && (!logical || !selectedGroups.has(logical))
    })
    .map(({ id, label }) => ({ value: String(id), label }))

  const update = (patch: Partial<FixedOrder>) => {
    props.onChange({ ...order, mode: 'manual', ...patch })
  }
  const move = (index: number, direction: 'up' | 'down') => {
    const target = index + (direction === 'up' ? -1 : 1)
    if (target < 0 || target >= ids.length) return
    const next = [...ids]
    next.splice(target, 0, ...next.splice(index, 1))
    update({ channel_ids: next })
  }

  return (
    <div className='flex min-w-0 flex-col gap-3'>
      <ToggleGroup
        aria-label='渠道调度模式'
        variant='outline'
        className='max-w-full flex-wrap'
        value={[mode]}
        onValueChange={(values) => {
          const next = values.find((item) => item !== mode)
          if (next === 'inherit') props.onChange(undefined)
          if (next === 'auto') {
            props.onChange({ ...props.order, mode: 'auto' })
          }
          if (next === 'manual') {
            update({ channel_ids: ids.length ? ids : scope.pinnedIds })
          }
        }}
      >
        {props.model && (
          <ToggleGroupItem value='inherit'>继承分组</ToggleGroupItem>
        )}
        <ToggleGroupItem value='auto'>自动调度</ToggleGroupItem>
        <ToggleGroupItem value='manual'>手动固定</ToggleGroupItem>
      </ToggleGroup>
      {mode === 'inherit' && (
        <FieldDescription className='break-words'>
          {order?.mode === 'manual'
            ? `继承分组顺序，模型不可用的渠道自动跳过。当前顺序为 ${ids.map((id) => scope.names.get(id) ?? `#${id}`).join(' → ')}`
            : '使用分组默认的自动调度策略'}
        </FieldDescription>
      )}
      {mode === 'auto' && (
        <FieldDescription>
          沿用原有评分和固定主渠道规则。切回手动固定时保留已编排的顺序。
        </FieldDescription>
      )}
      {mode === 'manual' && (
        <>
          <FieldDescription>
            首选降级后按顺序接管。固定期间暂停原固定主渠道规则和业务流量采样，保留恢复探测与试放。系统会为整个分组开启稳定性保护和立即摘除。
          </FieldDescription>
          {ids.length > 0 && (
            <Reorder.Group
              axis='y'
              values={ids.map(String)}
              onReorder={(next: string[]) =>
                update({ channel_ids: next.map(Number) })
              }
              className='flex min-w-0 flex-col gap-1.5'
              aria-label='固定渠道顺序'
            >
              {ids.map((id, index) => {
                const name = scope.names.get(id) ?? `渠道 #${id}（范围外）`
                return (
                  <AutoGroupOrderItem
                    key={id}
                    value={String(id)}
                    group={name}
                    index={index}
                    count={ids.length}
                    leading={
                      <Badge variant={index ? 'outline' : 'secondary'}>
                        {index ? `备 ${formatNumber(index)}` : '首选'}
                      </Badge>
                    }
                    labels={{
                      drag: `拖动排序 ${name}`,
                      up: `上移 ${name}`,
                      down: `下移 ${name}`,
                    }}
                    onMove={move}
                    onRemove={() =>
                      update({
                        channel_ids: ids.filter((value) => value !== id),
                      })
                    }
                  />
                )
              })}
            </Reorder.Group>
          )}
          <FixedOrderPicker
            key={ids.length}
            label='添加固定渠道'
            options={options}
            onSelect={(value) => {
              if (value && !ids.includes(Number(value))) {
                update({ channel_ids: [...ids, Number(value)] })
              }
            }}
            placeholder={
              ids.length ? '搜索并添加备用渠道' : '搜索并添加首选渠道'
            }
          />
          <FieldDescription>
            逻辑组占一个顺位，组内按权重分配。未参与调度的渠道需在看板开启参与后才能承接流量。保本渠道加入名单后也能成为主渠道。
          </FieldDescription>
          <div className='flex items-center justify-between gap-3 text-sm'>
            名单内无可用渠道时允许同池其他渠道兜底
            <Switch
              aria-label='允许名单外渠道兜底'
              checked={order?.allow_fallback ?? true}
              onCheckedChange={(value) => update({ allow_fallback: value })}
            />
          </div>
          {order?.allow_fallback === false && (
            <FieldDescription className='text-destructive'>
              只使用名单内渠道，未匹配到可用渠道时请求可能失败。
            </FieldDescription>
          )}
          <div className='flex items-center justify-between gap-3 text-sm'>
            高优先级渠道恢复后自动回切
            <Switch
              aria-label='恢复后自动回切'
              checked={automatic}
              onCheckedChange={(value) => update({ auto_failback: value })}
            />
          </div>
          <FieldDescription>
            {automatic
              ? '高优先级渠道恢复后，新请求立即按顺位选路。已有有效亲和绑定的会话继续使用原可用渠道，减少缓存损失。'
              : '当前渠道可用时继续承接流量，避免恢复后再次切换。'}
          </FieldDescription>
        </>
      )}
    </div>
  )
}
