import { useRef } from 'react'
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
import { useWatch, type UseFormReturn } from 'react-hook-form'

import { Checkbox } from '@/components/ui/checkbox'
import {
  FieldSet,
  FieldLegend,
  FieldDescription,
  FieldGroup,
} from '@/components/ui/field'
import {
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormMessage,
} from '@/components/ui/form'
import {
  InputGroup,
  InputGroupAddon,
  InputGroupInput,
} from '@/components/ui/input-group'
import { Switch } from '@/components/ui/switch'

import {
  MAX_SMART_SCHEDULE_REALTIME_RETENTION_MINUTES,
  MAX_SMART_SCHEDULE_REALTIME_SAMPLE_LIMIT,
  MAX_RELAY_RESPONSE_HEADER_TIMEOUT_SECONDS,
  MAX_SMART_SCHEDULE_RATE_LIMIT_COOLDOWN_SECONDS,
  MAX_SMART_SCHEDULE_RATE_LIMIT_RETRY_COUNT,
  MAX_SMART_SCHEDULE_RATE_LIMIT_RETRY_DELAY_MS,
  DEFAULT_SMART_SCHEDULE_RATE_LIMIT_RETRY_COUNT,
  MAX_SMART_SCHEDULE_WINDOW_MINUTES,
  MIN_SMART_SCHEDULE_REALTIME_RETENTION_MINUTES,
  MIN_SMART_SCHEDULE_REALTIME_SAMPLE_LIMIT,
  MIN_SMART_SCHEDULE_WINDOW_MINUTES,
  type ChannelMonitorSettingsFormValues,
} from '../lib/schema'
import type { ChannelMonitorSmartScheduleRoute } from '../types'
import {
  ChannelMonitorSettingLabel,
  type ChannelMonitorSettingHelpKey,
} from './channel-monitor-setting-label'
import { ChannelMonitorSmartScheduleGroupPolicies } from './channel-monitor-smart-schedule-group-policies'

type ChannelMonitorSmartScheduleFieldsProps = {
  form: UseFormReturn<ChannelMonitorSettingsFormValues>
  routes?: readonly ChannelMonitorSmartScheduleRoute[]
  modelOptionsByGroup: ReadonlyMap<string, string[]>
  groupOptions: string[]
}

function ChannelMonitorSmartScheduleRealtimeStorageField(props: {
  form: UseFormReturn<ChannelMonitorSettingsFormValues>
  name:
    | 'smartScheduleRealtimeRetentionMinutes'
    | 'smartScheduleRealtimeSampleLimit'
    | 'smartScheduleRateLimitSameChannelRetryCount'
    | 'smartScheduleRateLimitRetryDelayMs'
  label: string
  description: string
  helpKey: ChannelMonitorSettingHelpKey
  min: number
  max: number
  unit: string
  disabled?: boolean
}) {
  const inputId = `channel-monitor-global-${props.name}`
  return (
    <FormField
      control={props.form.control}
      name={props.name}
      render={({ field }) => (
        <FormItem data-disabled={props.disabled}>
          <ChannelMonitorSettingLabel
            label={props.label}
            helpKey={props.helpKey}
            htmlFor={inputId}
          />
          <FormControl>
            <InputGroup className='ring-inset'>
              <InputGroupInput
                id={inputId}
                type='number'
                min={props.min}
                max={props.max}
                step={1}
                inputMode='numeric'
                value={field.value}
                disabled={props.disabled}
                onBlur={field.onBlur}
                onChange={field.onChange}
                name={field.name}
                ref={field.ref}
                aria-invalid={props.form.getFieldState(props.name).invalid}
              />
              <InputGroupAddon align='inline-end'>{props.unit}</InputGroupAddon>
            </InputGroup>
          </FormControl>
          <FormDescription>{props.description}</FormDescription>
          <FormMessage />
        </FormItem>
      )}
    />
  )
}

function ChannelMonitorSmartScheduleWindowField(props: {
  form: UseFormReturn<ChannelMonitorSettingsFormValues>
  name: 'smartSchedulePerformanceWindowMinutes'
  label: string
  description: string
  helpKey: ChannelMonitorSettingHelpKey
}) {
  return (
    <FormField
      control={props.form.control}
      name={props.name}
      render={({ field }) => (
        <FormItem>
          <ChannelMonitorSettingLabel
            label={props.label}
            helpKey={props.helpKey}
          />
          <FormControl>
            <InputGroup className='ring-inset'>
              <InputGroupInput
                type='number'
                min={MIN_SMART_SCHEDULE_WINDOW_MINUTES}
                max={MAX_SMART_SCHEDULE_WINDOW_MINUTES}
                step={1}
                inputMode='numeric'
                value={field.value}
                onBlur={field.onBlur}
                onChange={field.onChange}
                name={field.name}
                ref={field.ref}
                aria-invalid={props.form.getFieldState(props.name).invalid}
              />
              <InputGroupAddon align='inline-end'>分钟</InputGroupAddon>
            </InputGroup>
          </FormControl>
          <FormDescription>{props.description}</FormDescription>
          <FormMessage />
        </FormItem>
      )}
    />
  )
}

function ChannelMonitorRelayResponseHeaderTimeoutField(props: {
  form: UseFormReturn<ChannelMonitorSettingsFormValues>
}) {
  return (
    <FormField
      control={props.form.control}
      name='relayResponseHeaderTimeoutSeconds'
      render={({ field }) => (
        <FormItem>
          <ChannelMonitorSettingLabel
            label='上游响应等待时间'
            helpKey='responseHeaderTimeout'
          />
          <FormControl>
            <InputGroup className='ring-inset'>
              <InputGroupInput
                type='number'
                min={0}
                max={MAX_RELAY_RESPONSE_HEADER_TIMEOUT_SECONDS}
                step={1}
                inputMode='numeric'
                value={field.value}
                onBlur={field.onBlur}
                onChange={field.onChange}
                name={field.name}
                ref={field.ref}
                aria-invalid={Boolean(
                  props.form.formState.errors.relayResponseHeaderTimeoutSeconds
                )}
              />
              <InputGroupAddon align='inline-end'>秒</InputGroupAddon>
            </InputGroup>
          </FormControl>
          <FormMessage />
        </FormItem>
      )}
    />
  )
}

function ChannelMonitorRateLimitCooldownField(props: {
  form: UseFormReturn<ChannelMonitorSettingsFormValues>
}) {
  return (
    <FormField
      control={props.form.control}
      name='smartScheduleRateLimitCooldownSeconds'
      render={({ field }) => (
        <FormItem>
          <ChannelMonitorSettingLabel
            label='429 冷却时间'
            helpKey='rateLimitCooldown'
            htmlFor='channel-monitor-global-rate-limit-cooldown'
          />
          <FormControl>
            <InputGroup className='ring-inset'>
              <InputGroupInput
                type='number'
                min={0}
                max={MAX_SMART_SCHEDULE_RATE_LIMIT_COOLDOWN_SECONDS}
                id='channel-monitor-global-rate-limit-cooldown'
                step={1}
                inputMode='numeric'
                value={field.value}
                onBlur={field.onBlur}
                onChange={field.onChange}
                name={field.name}
                ref={field.ref}
                aria-invalid={Boolean(
                  props.form.formState.errors
                    .smartScheduleRateLimitCooldownSeconds
                )}
              />
              <InputGroupAddon align='inline-end'>秒</InputGroupAddon>
            </InputGroup>
          </FormControl>
          <FormDescription>
            冷却期间，新请求优先避开该渠道的对应模型，到期自动恢复。0
            秒表示关闭冷却
          </FormDescription>
          <FormMessage />
        </FormItem>
      )}
    />
  )
}

export function ChannelMonitorSmartScheduleFields(
  props: ChannelMonitorSmartScheduleFieldsProps
) {
  const retryCount = useWatch({
    control: props.form.control,
    name: 'smartScheduleRateLimitSameChannelRetryCount',
  })
  const retryEnabled =
    retryCount != null &&
    (String(retryCount) === '' || Number(retryCount) !== 0)
  const lastRetryCount = useRef(
    retryCount > 0 ? retryCount : DEFAULT_SMART_SCHEDULE_RATE_LIMIT_RETRY_COUNT
  )
  return (
    <div className='flex min-w-0 flex-col gap-5'>
      <FormField
        control={props.form.control}
        name='smartScheduleEnabled'
        render={({ field }) => (
          <FormItem className='flex items-center justify-between gap-4'>
            <div className='flex flex-col gap-1'>
              <ChannelMonitorSettingLabel label='智能调度' helpKey='enabled' />
              <FormDescription>
                只调度下方已配置策略的分组；未配置分组不会参与智能调度
              </FormDescription>
            </div>
            <FormControl>
              <Switch
                checked={field.value}
                onCheckedChange={field.onChange}
                aria-label='开启智能调度'
              />
            </FormControl>
          </FormItem>
        )}
      />

      <section
        className='flex flex-col gap-4'
        aria-labelledby='channel-monitor-smart-schedule-runtime-title'
      >
        <div>
          <h3
            id='channel-monitor-smart-schedule-runtime-title'
            className='text-sm font-medium'
          >
            运行设置
          </h3>
          <p className='text-muted-foreground mt-1 text-sm'>
            控制全局性能窗口、实时样本、4xx 过滤、429
            临时冷却和响应等待时间；稳定性评分窗口在各分组策略中配置
          </p>
        </div>
        <div
          data-slot='smart-schedule-runtime-fields'
          className='grid items-start gap-4 md:grid-cols-2 xl:grid-cols-3'
        >
          <ChannelMonitorSmartScheduleWindowField
            form={props.form}
            name='smartSchedulePerformanceWindowMinutes'
            label='性能窗口'
            description='用于首字、TPS 和业务性能评分'
            helpKey='performanceRange'
          />

          <ChannelMonitorSmartScheduleRealtimeStorageField
            form={props.form}
            name='smartScheduleRealtimeRetentionMinutes'
            label='实时样本保留时间'
            description='同时覆盖性能窗口和稳定性评分窗口'
            helpKey='realtimeRetention'
            min={MIN_SMART_SCHEDULE_REALTIME_RETENTION_MINUTES}
            max={MAX_SMART_SCHEDULE_REALTIME_RETENTION_MINUTES}
            unit='分钟'
          />

          <ChannelMonitorSmartScheduleRealtimeStorageField
            form={props.form}
            name='smartScheduleRealtimeSampleLimit'
            label='单路由实时样本上限'
            description='每个渠道和模型独立计算，超出后删除最早样本'
            helpKey='realtimeSampleLimit'
            min={MIN_SMART_SCHEDULE_REALTIME_SAMPLE_LIMIT}
            max={MAX_SMART_SCHEDULE_REALTIME_SAMPLE_LIMIT}
            unit='条'
          />

          <ChannelMonitorRelayResponseHeaderTimeoutField form={props.form} />
        </div>
      </section>

      <FieldSet className='min-w-0 rounded-lg border p-4'>
        <FieldLegend variant='label'>429 限流处理（全局）</FieldLegend>
        <div className='flex items-center justify-between gap-4'>
          <FieldDescription>
            所有匹配智能调度策略的分组共用此设置。当前请求在原物理渠道用原 Key
            重试，重试次数用尽后仍收到 429 才触发冷却。
          </FieldDescription>
          <Switch
            checked={retryEnabled}
            aria-label='启用全局 429 原地重试'
            onCheckedChange={(enabled) => {
              if (!enabled && Number(retryCount) > 0) {
                lastRetryCount.current = Number(retryCount)
              }
              props.form.setValue(
                'smartScheduleRateLimitSameChannelRetryCount',
                enabled ? lastRetryCount.current : 0,
                { shouldDirty: true, shouldValidate: true }
              )
            }}
          />
        </div>
        <FieldGroup className='grid items-start gap-4 md:grid-cols-3'>
          <ChannelMonitorSmartScheduleRealtimeStorageField
            form={props.form}
            name='smartScheduleRateLimitSameChannelRetryCount'
            label='429 原地重试次数'
            helpKey='rateLimitSameChannelRetry'
            min={0}
            max={MAX_SMART_SCHEDULE_RATE_LIMIT_RETRY_COUNT}
            unit='次'
            disabled={!retryEnabled}
            description='设为 0 次时，首次收到 429 即触发冷却'
          />
          <ChannelMonitorSmartScheduleRealtimeStorageField
            form={props.form}
            name='smartScheduleRateLimitRetryDelayMs'
            label='429 重试间隔'
            helpKey='rateLimitSameChannelRetryDelay'
            min={0}
            max={MAX_SMART_SCHEDULE_RATE_LIMIT_RETRY_DELAY_MS}
            unit='毫秒'
            disabled={!retryEnabled}
            description='每次原地重试前等待；0 表示不等待'
          />
          <ChannelMonitorRateLimitCooldownField form={props.form} />
        </FieldGroup>
      </FieldSet>

      <FormField
        control={props.form.control}
        name='smartScheduleGroupPolicies'
        render={() => (
          <FormItem className='min-w-0'>
            <ChannelMonitorSmartScheduleGroupPolicies
              routes={props.routes}
              form={props.form}
              groupOptions={props.groupOptions}
              modelOptionsByGroup={props.modelOptionsByGroup}
            />
            <FormMessage />
          </FormItem>
        )}
      />

      <FormField
        control={props.form.control}
        name='smartScheduleForceReset'
        render={({ field }) => (
          <FormItem className='flex items-start gap-3 rounded-lg border p-3'>
            <FormControl>
              <Checkbox
                id='channel-monitor-force-smart-schedule-reset'
                checked={field.value}
                onCheckedChange={(checked) => field.onChange(checked === true)}
                aria-label='强制重置优先级和权重'
              />
            </FormControl>
            <div className='flex flex-col gap-1'>
              <ChannelMonitorSettingLabel
                label='强制重置优先级和权重'
                helpKey='forceReset'
                htmlFor='channel-monitor-force-smart-schedule-reset'
              />
              <FormDescription>
                保存后，根据当前日志重新计算所有已配置分组中的参与渠道，并立即应用优先级和权重。此操作仅执行一次。
              </FormDescription>
            </div>
          </FormItem>
        )}
      />
    </div>
  )
}
