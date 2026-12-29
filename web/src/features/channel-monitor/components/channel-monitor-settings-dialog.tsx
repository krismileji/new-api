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
import { zodResolver } from '@hookform/resolvers/zod'
import { Route01Icon } from '@hugeicons/core-free-icons'
import { HugeiconsIcon } from '@hugeicons/react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useForm, type Resolver, type UseFormReturn } from 'react-hook-form'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import {
  sideDrawerContentClassName,
  sideDrawerFooterClassName,
  sideDrawerFormClassName,
  sideDrawerHeaderClassName,
} from '@/components/drawer-layout'
import { JsonEditor } from '@/components/json-editor'
import { Accordion } from '@/components/ui/accordion'
import { Alert, AlertDescription } from '@/components/ui/alert'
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
  Form,
  FormControl,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { IconBadge } from '@/components/ui/icon-badge'
import {
  InputGroup,
  InputGroupAddon,
  InputGroupInput,
} from '@/components/ui/input-group'
import {
  Sheet,
  SheetClose,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { Spinner } from '@/components/ui/spinner'
import { Switch } from '@/components/ui/switch'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Textarea } from '@/components/ui/textarea'
import { LogicalGroupsPanel } from '@/features/channels/components/dialogs/logical-groups-dialog'
import { SettingsAccordion } from '@/features/system-settings/components/settings-accordion'
import {
  ADMIN_PERMISSION_ACTIONS,
  ADMIN_PERMISSION_RESOURCES,
  hasPermission,
} from '@/lib/admin-permissions'
import { handleServerError } from '@/lib/handle-server-error'
import { useAuthStore } from '@/stores/auth-store'

import { updateChannelMonitorSettings } from '../api'
import { shouldReloadChannelMonitorSettings } from '../lib/error'
import {
  CHANNEL_MONITOR_SMART_SCHEDULE_EXECUTIONS_QUERY_KEY,
  CHANNEL_MONITOR_TASK_HISTORY_QUERY_KEY,
} from '../lib/query-options'
import {
  createChannelMonitorSettingsSchema,
  DEFAULT_HISTORY_RETENTION,
  DEFAULT_AUTO_DISABLE_FAILURE_ROUNDS,
  MAX_AUTO_DISABLE_FAILURE_ROUNDS,
  DEFAULT_AUTO_UPDATE_CONSECUTIVE_FAILURE_LIMIT,
  DEFAULT_ROUND_TIMEOUT_MINUTES,
  DEFAULT_SYNC_FAILURE_ALERT_THRESHOLD,
  DEFAULT_AUTO_UPDATE_RETRY_DELAY_SECONDS,
  DEFAULT_CHANNEL_CONCURRENCY_WAIT_SECONDS,
  DEFAULT_CHANNEL_MONITOR_UPSTREAM_REQUEST_TIMEOUT_SECONDS,
  DEFAULT_PROBE_RESPONSE_CACHE_WRITE_TOKENS,
  DEFAULT_PROBE_RESPONSE_CACHED_TOKENS,
  DEFAULT_PROBE_RESPONSE_INPUT_TOKENS,
  DEFAULT_PROBE_RESPONSE_MATCH_INPUT,
  DEFAULT_PROBE_RESPONSE_MAX_DELAY_MS,
  DEFAULT_PROBE_RESPONSE_MIN_DELAY_MS,
  DEFAULT_PROBE_RESPONSE_OUTPUT_TOKENS,
  DEFAULT_PROBE_RESPONSE_TEXT,
  DEFAULT_SMART_SCHEDULE_RATE_LIMIT_COOLDOWN_SECONDS,
  DEFAULT_SMART_SCHEDULE_RATE_LIMIT_RETRY_COUNT,
  DEFAULT_SMART_SCHEDULE_RATE_LIMIT_RETRY_DELAY_MS,
  MAX_AUTO_UPDATE_CONSECUTIVE_FAILURE_LIMIT,
  MAX_SYNC_FAILURE_ALERT_THRESHOLD,
  MAX_AUTO_UPDATE_INTERVAL_MINUTES,
  MAX_AUTO_UPDATE_RETRY_COUNT,
  MAX_AUTO_UPDATE_RETRY_DELAY_SECONDS,
  MAX_CHANNEL_CONCURRENCY_WAIT_SECONDS,
  MAX_CHANNEL_MONITOR_COST_RETENTION_DAYS,
  MAX_CHANNEL_MONITOR_COST_RETENTION_DAYS as MAX_CHANNEL_MONITOR_DURATION_BUCKET_RETENTION_DAYS,
  MAX_CHANNEL_MONITOR_COST_RETENTION_DAYS as MAX_CHANNEL_MONITOR_API_KEY_METRIC_RETENTION_DAYS,
  MAX_CHANNEL_MONITOR_COST_RETENTION_DAYS as MAX_CHANNEL_MONITOR_ROUTE_METRIC_RETENTION_DAYS,
  MAX_CHANNEL_MONITOR_CLEANUP_BATCH_SIZE,
  MAX_CHANNEL_MONITOR_CLEANUP_BUDGET_SECONDS,
  MAX_CHANNEL_MONITOR_CLEANUP_CONTINUATION_SECONDS,
  MAX_CHANNEL_MONITOR_CLEANUP_INTERVAL_MINUTES,
  MAX_CHANNEL_MONITOR_COST_RETENTION_DAYS as MAX_CHANNEL_MONITOR_CHANNEL_TEST_TASK_RETENTION_DAYS,
  MAX_CHANNEL_MONITOR_COST_RETENTION_DAYS as MAX_CHANNEL_MONITOR_MODEL_UPDATE_TASK_RETENTION_DAYS,
  MAX_CHANNEL_MONITOR_STATUS_PROBE_HISTORY_RETENTION_DAYS,
  MAX_CHANNEL_MONITOR_UPSTREAM_REQUEST_TIMEOUT_SECONDS,
  MIN_CHANNEL_MONITOR_COST_RETENTION_DAYS,
  MIN_CHANNEL_CONCURRENCY_WAIT_SECONDS,
  MIN_CHANNEL_MONITOR_COST_RETENTION_DAYS as MIN_CHANNEL_MONITOR_DURATION_BUCKET_RETENTION_DAYS,
  MIN_CHANNEL_MONITOR_COST_RETENTION_DAYS as MIN_CHANNEL_MONITOR_API_KEY_METRIC_RETENTION_DAYS,
  MIN_CHANNEL_MONITOR_COST_RETENTION_DAYS as MIN_CHANNEL_MONITOR_ROUTE_METRIC_RETENTION_DAYS,
  MIN_CHANNEL_MONITOR_CLEANUP_BATCH_SIZE,
  MIN_CHANNEL_MONITOR_CLEANUP_BUDGET_SECONDS,
  MIN_CHANNEL_MONITOR_CLEANUP_CONTINUATION_SECONDS,
  MIN_CHANNEL_MONITOR_CLEANUP_INTERVAL_MINUTES,
  MIN_CHANNEL_MONITOR_COST_RETENTION_DAYS as MIN_CHANNEL_MONITOR_CHANNEL_TEST_TASK_RETENTION_DAYS,
  MIN_CHANNEL_MONITOR_COST_RETENTION_DAYS as MIN_CHANNEL_MONITOR_MODEL_UPDATE_TASK_RETENTION_DAYS,
  MIN_AUTO_UPDATE_CONSECUTIVE_FAILURE_LIMIT,
  MIN_SYNC_FAILURE_ALERT_THRESHOLD,
  MIN_CHANNEL_MONITOR_UPSTREAM_REQUEST_TIMEOUT_SECONDS,
  type ChannelMonitorSettingsFormValues,
} from '../lib/schema'
import {
  createChannelMonitorSettingsUpdatePayload,
  type ChannelMonitorSettingsUpdateMode,
} from '../lib/settings-update'
import { channelMonitorSmartScheduleGroupPoliciesToForm } from '../lib/smart-schedule-group-policy'
import type {
  ChannelMonitorSettings,
  ChannelMonitorSmartScheduleRoute,
} from '../types'
import { channelMonitorDialogContentClassName } from './channel-monitor-dialog-layout'
import { ChannelMonitorEmailNotificationFields } from './channel-monitor-email-notification-fields'
import { ChannelMonitorFieldInfo } from './channel-monitor-field-info'
import { ChannelMonitorProbeResponseFields } from './channel-monitor-probe-response-fields'
import { ChannelMonitorSmartScheduleFields } from './channel-monitor-smart-schedule-fields'
import { ZeroOutputRetrySetting } from './zero-output-retry-setting'

export type ChannelMonitorSettingsSection = 'monitor' | 'retention' | 'probe'

type ChannelMonitorSettingsDialogProps = {
  settings: ChannelMonitorSettings
  initialSection?: ChannelMonitorSettingsSection
  open: boolean
  onOpenChange: (open: boolean) => void
}

type ChannelMonitorSmartScheduleSettingsSheetProps = {
  settings: ChannelMonitorSettings
  routes?: readonly ChannelMonitorSmartScheduleRoute[]
  modelOptionsByGroup: ReadonlyMap<string, string[]>
  groupOptions: string[]
  open: boolean
  onOpenChange: (open: boolean) => void
  onOpenChangeComplete?: (open: boolean) => void
}

type ChannelMonitorSettingsFormProps = {
  settings: ChannelMonitorSettings
  routes?: readonly ChannelMonitorSmartScheduleRoute[]
  modelOptionsByGroup: ReadonlyMap<string, string[]>
  groupOptions: string[]
  initialSection: ChannelMonitorSettingsSection
  mode: ChannelMonitorSettingsUpdateMode
  open: boolean
  onOpenChange: (open: boolean) => void
  onOpenChangeComplete?: (open: boolean) => void
}

const EMPTY_OPTIONS: string[] = []
const EMPTY_MODEL_OPTIONS_BY_GROUP: ReadonlyMap<string, string[]> = new Map()

type ChannelMonitorRetentionFieldName =
  | 'costRetentionDays'
  | 'routeMetricRetentionDays'
  | 'durationBucketRetentionDays'
  | 'eventOutboxRetentionDays'
  | 'costOutboxRetentionDays'
  | 'quotaDataRetentionDays'
  | 'auditLogRetentionDays'
  | 'subscriptionPreConsumeRetentionDays'
  | 'dailyMetricRetentionDays'
  | 'apiKeyMetricRetentionDays'
  | 'executionDetailRetentionDays'
  | 'taskRetentionDays'
  | 'ratioMonitorTaskRetentionDays'
  | 'smartScheduleTaskRetentionDays'
  | 'smartScheduleProbeTaskRetentionDays'
  | 'cleanupTaskRetentionDays'
  | 'channelTestTaskRetentionDays'
  | 'modelUpdateTaskRetentionDays'
  | 'ratioHistoryRetentionDays'
  | 'statusProbeHistoryRetentionDays'
  | 'groupMonitorRetentionDays'

type ChannelMonitorNumberFieldName =
  | 'cleanupBatchSize'
  | 'cleanupBudgetSeconds'
  | 'cleanupContinuationSeconds'
  | 'cleanupIntervalMinutes'
  | 'roundTimeoutMinutes'
  | 'autoDisableFailureRounds'

function ChannelMonitorRetentionDayField(props: {
  form: UseFormReturn<ChannelMonitorSettingsFormValues>
  name: ChannelMonitorRetentionFieldName
  label: string
  min?: number
  description: string
  max?: number
}) {
  return (
    <FormField
      control={props.form.control}
      name={props.name}
      render={({ field }) => (
        <FormItem>
          <div className='flex items-center gap-1'>
            <FormLabel>{props.label}</FormLabel>
            <ChannelMonitorFieldInfo
              label={props.label}
              description={props.description}
            />
          </div>
          <InputGroup className='ring-inset'>
            <FormControl>
              <InputGroupInput
                type='number'
                min={props.min ?? MIN_CHANNEL_MONITOR_COST_RETENTION_DAYS}
                max={props.max ?? MAX_CHANNEL_MONITOR_COST_RETENTION_DAYS}
                step={1}
                inputMode='numeric'
                value={field.value}
                onBlur={field.onBlur}
                onChange={field.onChange}
                name={field.name}
                ref={field.ref}
                aria-invalid={Boolean(props.form.formState.errors[props.name])}
              />
            </FormControl>
            <InputGroupAddon align='inline-end'>天</InputGroupAddon>
          </InputGroup>
          <FormMessage />
        </FormItem>
      )}
    />
  )
}

function ChannelMonitorNumberField(props: {
  form: UseFormReturn<ChannelMonitorSettingsFormValues>
  name: ChannelMonitorNumberFieldName
  label: string
  description: string
  min: number
  max: number
  unit: string
}) {
  return (
    <FormField
      control={props.form.control}
      name={props.name}
      render={({ field }) => (
        <FormItem>
          <div className='flex items-center gap-1'>
            <FormLabel>{props.label}</FormLabel>
            <ChannelMonitorFieldInfo
              label={props.label}
              description={props.description}
            />
          </div>
          <InputGroup className='ring-inset'>
            <FormControl>
              <InputGroupInput
                type='number'
                min={props.min}
                max={props.max}
                step={1}
                inputMode='numeric'
                value={field.value}
                onBlur={field.onBlur}
                onChange={field.onChange}
                name={field.name}
                ref={field.ref}
                aria-invalid={Boolean(props.form.formState.errors[props.name])}
              />
            </FormControl>
            <InputGroupAddon align='inline-end'>{props.unit}</InputGroupAddon>
          </InputGroup>
          <FormMessage />
        </FormItem>
      )}
    />
  )
}

export function ChannelMonitorCostRetentionField(props: {
  form: UseFormReturn<ChannelMonitorSettingsFormValues>
}) {
  return (
    <ChannelMonitorRetentionDayField
      form={props.form}
      name='costRetentionDays'
      label='日成本保留天数'
      description='按北京时间保留日成本、成本明细、已结算收入及已完成且对账一致的回填记录。未完成结算的收入继续保留。'
    />
  )
}

export function ChannelMonitorRetentionFields(props: {
  form: UseFormReturn<ChannelMonitorSettingsFormValues>
}) {
  return (
    <section className='space-y-4' aria-labelledby='channel-monitor-retention'>
      <div className='space-y-1'>
        <div className='flex items-center gap-1'>
          <h3 id='channel-monitor-retention' className='text-sm font-medium'>
            数据保留
          </h3>
          <ChannelMonitorFieldInfo
            label='数据保留'
            description='按配置周期分批清理到期数据；删除后不可恢复。'
          />
        </div>
      </div>
      <FormField
        control={props.form.control}
        name='cleanupEnabled'
        render={({ field }) => (
          <FormItem className='flex items-center justify-between gap-4'>
            <div className='space-y-1'>
              <div className='flex items-center gap-1'>
                <FormLabel>启用自动清理</FormLabel>
                <ChannelMonitorFieldInfo
                  label='启用自动清理'
                  description='关闭后停止新建和续排监控清理任务。成本事件、订阅预扣记录和全局系统任务由独立任务维护。'
                />
              </div>
            </div>
            <FormControl>
              <Switch
                checked={field.value}
                onCheckedChange={field.onChange}
                aria-label='启用自动清理'
              />
            </FormControl>
          </FormItem>
        )}
      />

      <p className='text-muted-foreground text-sm'>
        消费日志（logs）只支持手动清理。用量报表填 0 可永久保留。
      </p>
      <div className='grid gap-4 sm:grid-cols-2'>
        <ChannelMonitorCostRetentionField form={props.form} />
        <ChannelMonitorRetentionDayField
          form={props.form}
          name='dailyMetricRetentionDays'
          label='业务日统计保留天数'
          description='按北京时间保留日汇总、分组缓存率及已完成或跳过的请求统计快照。至少保留今天和昨天。'
          min={2}
          max={MAX_CHANNEL_MONITOR_COST_RETENTION_DAYS}
        />
        <ChannelMonitorRetentionDayField
          form={props.form}
          name='eventOutboxRetentionDays'
          label='已投递监控事件'
          description='按投递完成时间保留，至少 3 天。待投递、重试中和仍被占用的事件不会清理。'
          min={3}
        />
        <ChannelMonitorRetentionDayField
          form={props.form}
          name='quotaDataRetentionDays'
          label='用量报表'
          description='影响全站用量趋势、排名和流量图。填 0 永久保留，不影响余额和消费日志。'
          min={0}
        />
      </div>

      <Accordion className='rounded-lg border px-3' multiple>
        <SettingsAccordion
          value='metrics'
          title='分钟指标与探测历史'
          keepMounted
        >
          <div className='grid gap-4 sm:grid-cols-2'>
            <ChannelMonitorRetentionDayField
              form={props.form}
              name='routeMetricRetentionDays'
              label='路由分钟指标保留天数'
              description='保留路由维度的分钟成功、失败、缓存和请求统计；智能调度使用的最长窗口会额外保护这段数据。'
              min={MIN_CHANNEL_MONITOR_ROUTE_METRIC_RETENTION_DAYS}
              max={MAX_CHANNEL_MONITOR_ROUTE_METRIC_RETENTION_DAYS}
            />
            <ChannelMonitorRetentionDayField
              form={props.form}
              name='durationBucketRetentionDays'
              label='延迟分桶保留天数'
              description='保留首字延迟分布的分桶统计，用于观察延迟趋势；智能调度使用的最长窗口会额外保护这段数据。'
              min={MIN_CHANNEL_MONITOR_DURATION_BUCKET_RETENTION_DAYS}
              max={MAX_CHANNEL_MONITOR_DURATION_BUCKET_RETENTION_DAYS}
            />
            <ChannelMonitorRetentionDayField
              form={props.form}
              name='apiKeyMetricRetentionDays'
              label='API Key 分钟指标保留天数'
              description='保留 API Key 维度的分钟成功、失败、缓存和 token 统计；只影响聚合指标，不影响请求日志。'
              min={MIN_CHANNEL_MONITOR_API_KEY_METRIC_RETENTION_DAYS}
              max={MAX_CHANNEL_MONITOR_API_KEY_METRIC_RETENTION_DAYS}
            />
            <ChannelMonitorRetentionDayField
              form={props.form}
              name='statusProbeHistoryRetentionDays'
              label='状态探测记录保留天数'
              description='保留渠道状态探测的执行记录，用于查看探测结果和失败原因；允许范围最多 90 天。'
              max={MAX_CHANNEL_MONITOR_STATUS_PROBE_HISTORY_RETENTION_DAYS}
            />
            <ChannelMonitorRetentionDayField
              form={props.form}
              name='groupMonitorRetentionDays'
              label='分组监控记录保留天数'
              description='保留分组监控每次执行的记录，用于查看分组状态变化和探测结果。'
            />
            <ChannelMonitorRetentionDayField
              form={props.form}
              name='ratioHistoryRetentionDays'
              label='倍率历史保留天数'
              description='保留渠道成本倍率的变更历史，用于追溯倍率何时被调整；超过保留期的历史变更会被删除。'
            />
          </div>
        </SettingsAccordion>
        <SettingsAccordion value='tasks' title='调度明细与任务历史' keepMounted>
          <p className='text-muted-foreground text-sm'>
            全局系统任务也会清理历史记录。两种规则都适用时，记录可能按较短的周期删除。
          </p>
          <div className='grid gap-4 sm:grid-cols-2'>
            <ChannelMonitorRetentionDayField
              form={props.form}
              name='executionDetailRetentionDays'
              label='调度执行明细保留天数'
              description='保留智能调度每次执行的渠道评分、采样数据和最终决策，过期后删除完整明细。'
            />
            <ChannelMonitorRetentionDayField
              form={props.form}
              name='smartScheduleTaskRetentionDays'
              label='智能调度任务保留天数'
              description='保留 channel_smart_schedule 类型的自动调度任务记录；只清理已结束且超过保留期的历史任务。'
            />
            <ChannelMonitorRetentionDayField
              form={props.form}
              name='smartScheduleProbeTaskRetentionDays'
              label='智能调度探测任务保留天数'
              description='保留 channel_smart_schedule_probe 类型的探测任务记录；只清理已结束且超过保留期的历史任务。'
            />
            <ChannelMonitorRetentionDayField
              form={props.form}
              name='ratioMonitorTaskRetentionDays'
              label='渠道比例监控任务保留天数'
              description='保留 channel_ratio_monitor 类型的系统任务记录；任务结束并超过天数后，任务及其关联明细会被删除。'
            />
            <ChannelMonitorRetentionDayField
              form={props.form}
              name='cleanupTaskRetentionDays'
              label='清理任务保留天数'
              description='保留 channel_monitor_cost_retention 清理任务本身的执行记录；不会改变清理周期或清理范围。'
            />
            <ChannelMonitorRetentionDayField
              form={props.form}
              name='channelTestTaskRetentionDays'
              label='渠道测试任务保留天数'
              description='保留 channel_test 类型的渠道测试任务记录；只清理已结束且超过保留期的历史任务。'
              min={MIN_CHANNEL_MONITOR_CHANNEL_TEST_TASK_RETENTION_DAYS}
              max={MAX_CHANNEL_MONITOR_CHANNEL_TEST_TASK_RETENTION_DAYS}
            />
            <ChannelMonitorRetentionDayField
              form={props.form}
              name='modelUpdateTaskRetentionDays'
              label='模型更新任务保留天数'
              description='保留 model_update 类型的上游模型更新任务记录；只清理已结束且超过保留期的历史任务。'
              min={MIN_CHANNEL_MONITOR_MODEL_UPDATE_TASK_RETENTION_DAYS}
              max={MAX_CHANNEL_MONITOR_MODEL_UPDATE_TASK_RETENTION_DAYS}
            />
            <ChannelMonitorRetentionDayField
              form={props.form}
              name='taskRetentionDays'
              label='未分类监控任务保留天数（兼容）'
              description='仅用于兼容旧版本选项的兜底配置：只有 system_tasks.type 没有独立保留配置时才使用它；当前已列出的渠道监控任务都有各自的保留天数。'
            />
          </div>
        </SettingsAccordion>
        <SettingsAccordion value='audit' title='全站审计日志' keepMounted>
          <p className='text-muted-foreground text-sm'>
            默认永久保留（0）。开启后保留 90 到 3650
            天。删除后无法在面板中找回。
          </p>
          <div className='grid gap-4 sm:grid-cols-2'>
            <ChannelMonitorRetentionDayField
              form={props.form}
              name='auditLogRetentionDays'
              label='审计日志'
              description='填 0 永久保留。开启后至少保留 90 天，影响登录、安全和管理员操作等审计历史。'
              min={0}
            />
          </div>
        </SettingsAccordion>
        <SettingsAccordion value='workers' title='独立维护任务' keepMounted>
          <p className='text-muted-foreground text-sm'>
            这两项始终由各自的后台任务清理，不受上方开关控制。缩短保留时间会缩短去重窗口。
          </p>
          <div className='grid gap-4 sm:grid-cols-2'>
            <ChannelMonitorRetentionDayField
              form={props.form}
              name='costOutboxRetentionDays'
              label='已处理成本事件'
              description='从处理完成起计算，至少 7 天。仍用于收入归属的事件继续保留。缩短周期会缩短重复事件的识别窗口。'
              min={7}
            />
            <ChannelMonitorRetentionDayField
              form={props.form}
              name='subscriptionPreConsumeRetentionDays'
              label='订阅预扣记录'
              description='按最后更新时间计算，至少保留 7 天，供重复请求识别与退款核对。'
              min={7}
            />
          </div>
        </SettingsAccordion>

        <SettingsAccordion value='cleanup' title='高级清理设置' keepMounted>
          <div className='grid gap-4 sm:grid-cols-2 lg:grid-cols-4'>
            <ChannelMonitorNumberField
              form={props.form}
              name='cleanupBatchSize'
              label='单批删除数'
              description='每次删除操作最多处理的记录数；数值越大清理越快，但单次数据库压力也越高。'
              min={MIN_CHANNEL_MONITOR_CLEANUP_BATCH_SIZE}
              max={MAX_CHANNEL_MONITOR_CLEANUP_BATCH_SIZE}
              unit='条'
            />
            <ChannelMonitorNumberField
              form={props.form}
              name='cleanupBudgetSeconds'
              label='单轮清理预算'
              description='单次清理任务最多运行的时间；超出预算会标记未完成，并按续跑间隔继续清理。'
              min={MIN_CHANNEL_MONITOR_CLEANUP_BUDGET_SECONDS}
              max={MAX_CHANNEL_MONITOR_CLEANUP_BUDGET_SECONDS}
              unit='秒'
            />
            <ChannelMonitorNumberField
              form={props.form}
              name='cleanupIntervalMinutes'
              label='清理周期'
              description='自动清理任务的调度间隔；它只控制清理任务频率，不影响渠道监控每分钟执行。保存后从下一次调度周期开始生效。'
              min={MIN_CHANNEL_MONITOR_CLEANUP_INTERVAL_MINUTES}
              max={MAX_CHANNEL_MONITOR_CLEANUP_INTERVAL_MINUTES}
              unit='分钟'
            />
            <ChannelMonitorNumberField
              form={props.form}
              name='cleanupContinuationSeconds'
              label='续跑间隔'
              description='单轮清理因预算不足未完成时，等待多长时间再续跑；不会改变数据的保留天数。'
              min={MIN_CHANNEL_MONITOR_CLEANUP_CONTINUATION_SECONDS}
              max={MAX_CHANNEL_MONITOR_CLEANUP_CONTINUATION_SECONDS}
              unit='秒'
            />
          </div>
        </SettingsAccordion>
      </Accordion>
    </section>
  )
}

export function ChannelMonitorConsecutiveFailureLimitField(props: {
  form: UseFormReturn<ChannelMonitorSettingsFormValues>
}) {
  return (
    <FormField
      control={props.form.control}
      name='autoUpdateConsecutiveFailureLimit'
      render={({ field }) => (
        <FormItem>
          <div className='flex items-center gap-1'>
            <FormLabel>连续失败停止次数</FormLabel>
            <ChannelMonitorFieldInfo
              label='连续失败停止次数'
              description='关闭更新失败自动禁用时，倍率和余额分别达到此轮数后暂停，设为 0 可持续同步。开启自动禁用时会持续同步以判定禁用和恢复。'
            />
          </div>
          <FormControl>
            <InputGroup className='ring-inset'>
              <InputGroupInput
                type='number'
                min={MIN_AUTO_UPDATE_CONSECUTIVE_FAILURE_LIMIT}
                max={MAX_AUTO_UPDATE_CONSECUTIVE_FAILURE_LIMIT}
                step={1}
                inputMode='numeric'
                value={field.value}
                onBlur={field.onBlur}
                onChange={field.onChange}
                name={field.name}
                ref={field.ref}
                aria-invalid={Boolean(
                  props.form.formState.errors.autoUpdateConsecutiveFailureLimit
                )}
              />
              <InputGroupAddon align='inline-end'>次</InputGroupAddon>
            </InputGroup>
          </FormControl>
          <FormMessage />
        </FormItem>
      )}
    />
  )
}

export function ChannelMonitorSyncFailureAlertThresholdField(props: {
  form: UseFormReturn<ChannelMonitorSettingsFormValues>
}) {
  return (
    <FormField
      control={props.form.control}
      name='syncFailureAlertThreshold'
      render={({ field }) => (
        <FormItem>
          <div className='flex items-center gap-1'>
            <FormLabel>同步失败告警次数</FormLabel>
            <ChannelMonitorFieldInfo
              label='同步失败告警次数'
              description='启用对应邮件类型后，整轮任务、各渠道的倍率和余额分别连续失败达到该次数时通知一次。如需在渠道停止更新前收到告警，告警次数应小于或等于停止次数。持续失败不重复通知，成功恢复后可再次告警；邮件发送失败会继续重试。'
            />
          </div>
          <FormControl>
            <InputGroup className='ring-inset'>
              <InputGroupInput
                type='number'
                min={MIN_SYNC_FAILURE_ALERT_THRESHOLD}
                max={MAX_SYNC_FAILURE_ALERT_THRESHOLD}
                step={1}
                inputMode='numeric'
                aria-label='同步失败告警次数'
                value={field.value}
                onBlur={field.onBlur}
                onChange={field.onChange}
                name={field.name}
                ref={field.ref}
                aria-invalid={Boolean(
                  props.form.formState.errors.syncFailureAlertThreshold
                )}
              />
              <InputGroupAddon align='inline-end'>次</InputGroupAddon>
            </InputGroup>
          </FormControl>
          <FormMessage />
        </FormItem>
      )}
    />
  )
}

export function ChannelMonitorRetryDelayField(props: {
  form: UseFormReturn<ChannelMonitorSettingsFormValues>
}) {
  return (
    <FormField
      control={props.form.control}
      name='autoUpdateRetryDelaySeconds'
      render={({ field }) => (
        <FormItem>
          <div className='flex items-center gap-1'>
            <FormLabel>失败重试等待时间</FormLabel>
            <ChannelMonitorFieldInfo
              label='失败重试等待时间'
              description='每次重试前等待的时间；设置为 0 时立即重试。'
            />
          </div>
          <FormControl>
            <InputGroup className='ring-inset'>
              <InputGroupInput
                type='number'
                min={0}
                max={MAX_AUTO_UPDATE_RETRY_DELAY_SECONDS}
                step={1}
                inputMode='numeric'
                value={field.value}
                onBlur={field.onBlur}
                onChange={field.onChange}
                name={field.name}
                ref={field.ref}
                aria-invalid={Boolean(
                  props.form.formState.errors.autoUpdateRetryDelaySeconds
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

export function ChannelMonitorUpstreamRequestTimeoutField(props: {
  form: UseFormReturn<ChannelMonitorSettingsFormValues>
}) {
  return (
    <FormField
      control={props.form.control}
      name='upstreamRequestTimeoutSeconds'
      render={({ field }) => (
        <FormItem>
          <div className='flex items-center gap-1'>
            <FormLabel>上游请求超时</FormLabel>
            <ChannelMonitorFieldInfo
              label='上游请求超时'
              description='单次倍率或余额更新超过该时间会终止；自动更新随后按失败重试规则处理。'
            />
          </div>
          <FormControl>
            <InputGroup className='ring-inset'>
              <InputGroupInput
                type='number'
                min={MIN_CHANNEL_MONITOR_UPSTREAM_REQUEST_TIMEOUT_SECONDS}
                max={MAX_CHANNEL_MONITOR_UPSTREAM_REQUEST_TIMEOUT_SECONDS}
                step={1}
                inputMode='numeric'
                value={field.value}
                onBlur={field.onBlur}
                onChange={field.onChange}
                name={field.name}
                ref={field.ref}
                aria-invalid={Boolean(
                  props.form.formState.errors.upstreamRequestTimeoutSeconds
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

export function ChannelMonitorConcurrencyWaitField(props: {
  form: UseFormReturn<ChannelMonitorSettingsFormValues>
}) {
  return (
    <FormField
      control={props.form.control}
      name='channelConcurrencyWaitSeconds'
      render={({ field }) => (
        <FormItem>
          <div className='flex items-center gap-1'>
            <FormLabel>渠道满载等待时间</FormLabel>
            <ChannelMonitorFieldInfo
              label='渠道满载等待时间'
              description='当前渠道并发或 RPM 达到上限时，自动尝试同组其它渠道；无可用渠道时最多等待该时间。设置为 0 时不等待。'
            />
          </div>
          <FormControl>
            <InputGroup className='ring-inset'>
              <InputGroupInput
                type='number'
                min={MIN_CHANNEL_CONCURRENCY_WAIT_SECONDS}
                max={MAX_CHANNEL_CONCURRENCY_WAIT_SECONDS}
                step={1}
                inputMode='numeric'
                value={field.value}
                onBlur={field.onBlur}
                onChange={field.onChange}
                name={field.name}
                ref={field.ref}
                aria-invalid={Boolean(
                  props.form.formState.errors.channelConcurrencyWaitSeconds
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

export function ChannelMonitorSettingsDialog(
  props: ChannelMonitorSettingsDialogProps
) {
  return (
    <ChannelMonitorSettingsForm
      {...props}
      modelOptionsByGroup={EMPTY_MODEL_OPTIONS_BY_GROUP}
      groupOptions={EMPTY_OPTIONS}
      initialSection={props.initialSection ?? 'monitor'}
      mode='general'
    />
  )
}

export function ChannelMonitorSmartScheduleSettingsSheet(
  props: ChannelMonitorSmartScheduleSettingsSheetProps
) {
  return (
    <ChannelMonitorSettingsForm
      {...props}
      initialSection='monitor'
      mode='schedule'
    />
  )
}

function ChannelMonitorSettingsForm(props: ChannelMonitorSettingsFormProps) {
  const [activeSection, setActiveSection] = useState<string>(
    props.initialSection
  )
  const currentUser = useAuthStore((state) => state.auth.user)
  const canReadLogicalGroups = hasPermission(
    currentUser,
    ADMIN_PERMISSION_RESOURCES.CHANNEL,
    ADMIN_PERMISSION_ACTIONS.READ
  )
  const canEditLogicalGroups = hasPermission(
    currentUser,
    ADMIN_PERMISSION_RESOURCES.CHANNEL,
    ADMIN_PERMISSION_ACTIONS.WRITE
  )
  const canDeleteLogicalGroups = hasPermission(
    currentUser,
    ADMIN_PERMISSION_RESOURCES.CHANNEL,
    ADMIN_PERMISSION_ACTIONS.SENSITIVE_WRITE
  )
  const queryClient = useQueryClient()
  // React Hook Form keeps the opening defaults when the overview refreshes.
  const [draftRevision] = useState(
    props.settings.smart_schedule_control_revision
  )
  const staleDraft =
    props.mode === 'schedule' &&
    draftRevision !== props.settings.smart_schedule_control_revision
  const form = useForm<ChannelMonitorSettingsFormValues>({
    resolver: zodResolver(
      createChannelMonitorSettingsSchema()
    ) as Resolver<ChannelMonitorSettingsFormValues>,
    defaultValues: {
      roundTimeoutMinutes:
        props.settings.round_timeout_minutes ?? DEFAULT_ROUND_TIMEOUT_MINUTES,
      autoUpdateIntervalMinutes: props.settings.auto_update_interval_minutes,
      autoUpdateRetryCount: props.settings.auto_update_retry_count,
      autoUpdateRetryDelaySeconds:
        props.settings.auto_update_retry_delay_seconds ??
        DEFAULT_AUTO_UPDATE_RETRY_DELAY_SECONDS,
      channelConcurrencyWaitSeconds:
        props.settings.channel_concurrency_wait_seconds ??
        DEFAULT_CHANNEL_CONCURRENCY_WAIT_SECONDS,
      upstreamRequestTimeoutSeconds:
        props.settings.upstream_request_timeout_seconds ??
        DEFAULT_CHANNEL_MONITOR_UPSTREAM_REQUEST_TIMEOUT_SECONDS,
      autoUpdateConsecutiveFailureLimit:
        props.settings.auto_update_consecutive_failure_limit ??
        DEFAULT_AUTO_UPDATE_CONSECUTIVE_FAILURE_LIMIT,
      syncFailureAlertThreshold:
        props.settings.sync_failure_alert_threshold ??
        DEFAULT_SYNC_FAILURE_ALERT_THRESHOLD,
      autoDisableOnUpdateFailure:
        props.settings.auto_disable_on_update_failure ?? false,
      autoDisableFailureRounds:
        props.settings.auto_disable_failure_rounds ??
        DEFAULT_AUTO_DISABLE_FAILURE_ROUNDS,
      autoEnableOnCostRatioRecovery:
        props.settings.auto_enable_on_cost_ratio_recovery ?? false,
      autoEnableOnBalanceRecovery:
        props.settings.auto_enable_on_balance_recovery ?? false,
      costRetentionDays: props.settings.cost_retention_days,
      routeMetricRetentionDays: props.settings.route_metric_retention_days,
      durationBucketRetentionDays:
        props.settings.duration_bucket_retention_days,
      eventOutboxRetentionDays:
        props.settings.event_outbox_retention_days ??
        DEFAULT_HISTORY_RETENTION.event_outbox_retention_days,
      costOutboxRetentionDays:
        props.settings.cost_outbox_retention_days ??
        DEFAULT_HISTORY_RETENTION.cost_outbox_retention_days,
      quotaDataRetentionDays:
        props.settings.quota_data_retention_days ??
        DEFAULT_HISTORY_RETENTION.quota_data_retention_days,
      auditLogRetentionDays:
        props.settings.audit_log_retention_days ??
        DEFAULT_HISTORY_RETENTION.audit_log_retention_days,
      subscriptionPreConsumeRetentionDays:
        props.settings.subscription_pre_consume_retention_days ??
        DEFAULT_HISTORY_RETENTION.subscription_pre_consume_retention_days,
      dailyMetricRetentionDays:
        props.settings.daily_metric_retention_days ?? 30,
      apiKeyMetricRetentionDays: props.settings.api_key_metric_retention_days,
      executionDetailRetentionDays:
        props.settings.execution_detail_retention_days,
      taskRetentionDays: props.settings.task_retention_days,
      ratioMonitorTaskRetentionDays:
        props.settings.ratio_monitor_task_retention_days,
      smartScheduleTaskRetentionDays:
        props.settings.smart_schedule_task_retention_days,
      smartScheduleProbeTaskRetentionDays:
        props.settings.smart_schedule_probe_task_retention_days,
      cleanupTaskRetentionDays: props.settings.cleanup_task_retention_days,
      channelTestTaskRetentionDays:
        props.settings.channel_test_task_retention_days,
      modelUpdateTaskRetentionDays:
        props.settings.model_update_task_retention_days,
      ratioHistoryRetentionDays: props.settings.ratio_history_retention_days,
      statusProbeHistoryRetentionDays:
        props.settings.status_probe_history_retention_days,
      groupMonitorRetentionDays: props.settings.group_monitor_retention_days,
      cleanupEnabled: props.settings.cleanup_enabled,
      cleanupBatchSize: props.settings.cleanup_batch_size,
      cleanupBudgetSeconds: props.settings.cleanup_budget_seconds,
      cleanupContinuationSeconds: props.settings.cleanup_continuation_seconds,
      cleanupIntervalMinutes: props.settings.cleanup_interval_minutes,
      emailNotificationEnabled: props.settings.email_notification_enabled,
      notificationEmail: props.settings.notification_email,
      emailNotificationTypes: props.settings.email_notification_types,
      errorMessageMapping: props.settings.error_message_mapping ?? '',
      errorMessageWhitelist: props.settings.error_message_whitelist ?? '',
      errorMessageKeywords: props.settings.error_message_keywords ?? '',
      retryExcludeKeywords: props.settings.retry_exclude_keywords ?? '',
      retryIncludeKeywords: props.settings.retry_include_keywords ?? '',
      probeResponseEnabled: props.settings.probe_response_enabled ?? false,
      probeResponseAllowedIPs: props.settings.probe_response_allowed_ips ?? '',
      probeResponseRules: props.settings.probe_response_rules?.map((rule) => ({
        matchInput: rule.match_input,
        responseText: rule.response_text,
      })) ?? [
        {
          matchInput:
            props.settings.probe_response_match_input ??
            DEFAULT_PROBE_RESPONSE_MATCH_INPUT,
          responseText:
            props.settings.probe_response_text ?? DEFAULT_PROBE_RESPONSE_TEXT,
        },
      ],
      probeResponseMinDelayMs:
        props.settings.probe_response_min_delay_ms ??
        DEFAULT_PROBE_RESPONSE_MIN_DELAY_MS,
      probeResponseMaxDelayMs:
        props.settings.probe_response_max_delay_ms ??
        DEFAULT_PROBE_RESPONSE_MAX_DELAY_MS,
      probeResponseInputTokens:
        props.settings.probe_response_input_tokens ??
        DEFAULT_PROBE_RESPONSE_INPUT_TOKENS,
      probeResponseCacheWriteTokens:
        props.settings.probe_response_cache_write_tokens ??
        DEFAULT_PROBE_RESPONSE_CACHE_WRITE_TOKENS,
      probeResponseCachedTokens:
        props.settings.probe_response_cached_tokens ??
        DEFAULT_PROBE_RESPONSE_CACHED_TOKENS,
      probeResponseOutputTokens:
        props.settings.probe_response_output_tokens ??
        DEFAULT_PROBE_RESPONSE_OUTPUT_TOKENS,
      relayResponseHeaderTimeoutSeconds:
        props.settings.relay_response_header_timeout_seconds ?? 0,
      smartScheduleEnabled: props.settings.smart_schedule_enabled,
      smartScheduleGroupPolicies:
        channelMonitorSmartScheduleGroupPoliciesToForm(
          props.settings.smart_schedule_group_policies
        ),
      smartSchedulePerformanceWindowMinutes:
        props.settings.smart_schedule_performance_window_minutes,
      smartScheduleRealtimeRetentionMinutes:
        props.settings.smart_schedule_realtime_retention_minutes,
      smartScheduleRealtimeSampleLimit:
        props.settings.smart_schedule_realtime_sample_limit,
      smartScheduleRateLimitCooldownSeconds:
        props.settings.smart_schedule_rate_limit_cooldown_seconds ??
        DEFAULT_SMART_SCHEDULE_RATE_LIMIT_COOLDOWN_SECONDS,
      smartScheduleRateLimitSameChannelRetryCount:
        props.settings.smart_schedule_rate_limit_same_channel_retry_count ??
        DEFAULT_SMART_SCHEDULE_RATE_LIMIT_RETRY_COUNT,
      smartScheduleRateLimitRetryDelayMs:
        props.settings.smart_schedule_rate_limit_retry_delay_ms ??
        DEFAULT_SMART_SCHEDULE_RATE_LIMIT_RETRY_DELAY_MS,
      smartScheduleForceReset: false,
    },
  })
  const mutation = useMutation({
    mutationFn: updateChannelMonitorSettings,
    onError: (error) => {
      handleServerError(error, '渠道监控设置保存失败')
      if (!shouldReloadChannelMonitorSettings(error)) return
      queryClient.invalidateQueries({ queryKey: ['channel-monitor'] })
      queryClient.invalidateQueries({
        queryKey: CHANNEL_MONITOR_SMART_SCHEDULE_EXECUTIONS_QUERY_KEY,
      })
      queryClient.invalidateQueries({
        queryKey: CHANNEL_MONITOR_TASK_HISTORY_QUERY_KEY,
      })
      props.onOpenChange(false)
    },
    onSuccess: (response) => {
      if (response.data.smart_schedule_force_reset_task_error) {
        toast.error(
          `设置已保存，但无法创建重算任务：${response.data.smart_schedule_force_reset_task_error}`
        )
      } else if (
        response.data.smart_schedule_force_reset_task_created === true
      ) {
        toast.success('设置已保存，强制重算任务已创建')
      } else if (
        response.data.smart_schedule_force_reset_task_created === false
      ) {
        toast.warning(
          '设置已保存，但已有智能调度任务正在运行，本次强制重算未排队'
        )
      } else {
        toast.success(
          props.mode === 'schedule'
            ? '智能调度设置已保存'
            : '渠道监控设置已保存'
        )
      }
      queryClient.invalidateQueries({ queryKey: ['channel-monitor'] })
      queryClient.invalidateQueries({
        queryKey: CHANNEL_MONITOR_SMART_SCHEDULE_EXECUTIONS_QUERY_KEY,
      })
      queryClient.invalidateQueries({
        queryKey: CHANNEL_MONITOR_TASK_HISTORY_QUERY_KEY,
      })
      props.onOpenChange(false)
    },
  })
  const [pendingRetention, setPendingRetention] =
    useState<Partial<ChannelMonitorSettings> | null>(null)
  const handleSubmit = form.handleSubmit(
    (values) => {
      if (staleDraft || mutation.isPending) return
      const payload = createChannelMonitorSettingsUpdatePayload(
        props.mode,
        values,
        draftRevision
      )
      const shortensHistory = Object.entries(payload).some(([key, days]) => {
        if (
          !key.endsWith('_retention_days') ||
          typeof days !== 'number' ||
          days === 0
        ) {
          return false
        }
        const previous = props.settings[key as keyof ChannelMonitorSettings]
        return (
          typeof previous === 'number' && (previous === 0 || days < previous)
        )
      })
      if (
        shortensHistory ||
        (payload.cleanup_enabled && !props.settings.cleanup_enabled)
      ) {
        setPendingRetention(payload)
        return
      }
      mutation.mutate(payload)
    },
    (errors) => {
      if (props.mode !== 'general') return
      const field = Object.keys(errors).find(
        (key) => key.endsWith('RetentionDays') || key.startsWith('cleanup')
      )
      if (field) {
        setActiveSection('retention')
        toast.error(
          errors[field as keyof ChannelMonitorSettingsFormValues]?.message ??
            '请检查数据保留设置'
        )
      }
    }
  )

  if (props.mode === 'schedule') {
    return (
      <Sheet
        open={props.open}
        onOpenChange={(open) => {
          if (!open && mutation.isPending) return
          props.onOpenChange(open)
        }}
        onOpenChangeComplete={props.onOpenChangeComplete}
      >
        <SheetContent
          className={sideDrawerContentClassName('sm:max-w-[72em]')}
          showCloseButton={!mutation.isPending}
        >
          <SheetHeader className={sideDrawerHeaderClassName()}>
            <SheetTitle className='flex items-center gap-3'>
              <IconBadge tone='info' size='title'>
                <HugeiconsIcon icon={Route01Icon} aria-hidden='true' />
              </IconBadge>
              <span>智能调度设置</span>
            </SheetTitle>
            <SheetDescription className='mt-1'>
              按分组配置独立的调度方式、模型范围和稳定性规则
            </SheetDescription>
          </SheetHeader>

          <Form {...form}>
            <form
              id='channel-monitor-smart-schedule-settings-form'
              className={sideDrawerFormClassName(
                'min-w-0 gap-5 overflow-x-hidden'
              )}
              onSubmit={handleSubmit}
            >
              <ChannelMonitorSmartScheduleFields
                routes={props.routes}
                form={form}
                modelOptionsByGroup={props.modelOptionsByGroup}
                groupOptions={props.groupOptions}
              />
            </form>
          </Form>

          <SheetFooter className={sideDrawerFooterClassName()}>
            {staleDraft && (
              <Alert variant='destructive'>
                <AlertDescription>
                  调度设置已变更，请关闭后重新编辑
                </AlertDescription>
              </Alert>
            )}
            <SheetClose
              render={
                <Button variant='outline' disabled={mutation.isPending} />
              }
            >
              取消
            </SheetClose>
            <Button
              form='channel-monitor-smart-schedule-settings-form'
              type='submit'
              disabled={mutation.isPending || staleDraft}
            >
              {mutation.isPending && <Spinner data-icon='inline-start' />}
              保存
            </Button>
          </SheetFooter>
        </SheetContent>
      </Sheet>
    )
  }

  return (
    <Dialog
      open={props.open}
      onOpenChange={(open) => {
        if (!open && mutation.isPending) return
        props.onOpenChange(open)
      }}
    >
      <DialogContent
        className={channelMonitorDialogContentClassName(
          'grid-rows-[auto_minmax(0,1fr)] sm:max-w-4xl'
        )}
        showCloseButton={!mutation.isPending}
      >
        <DialogHeader>
          <DialogTitle>渠道监控设置</DialogTitle>
          <DialogDescription>
            设置上游倍率更新、通知、错误信息和探针响应规则
          </DialogDescription>
        </DialogHeader>

        <Form {...form}>
          <form
            className='flex min-h-0 flex-col gap-5'
            noValidate
            onSubmit={handleSubmit}
          >
            <Tabs
              value={activeSection}
              onValueChange={setActiveSection}
              className='min-h-0 flex-1 gap-4'
            >
              <TabsList className='grid h-auto w-full shrink-0 grid-cols-2 sm:grid-cols-5'>
                <TabsTrigger value='monitor' className='h-auto px-2 text-wrap'>
                  倍率与通知
                </TabsTrigger>
                <TabsTrigger
                  value='error-handling'
                  className='h-auto px-2 text-wrap'
                >
                  错误处理
                </TabsTrigger>
                <TabsTrigger value='probe' className='h-auto px-2 text-wrap'>
                  探针响应
                </TabsTrigger>
                <TabsTrigger
                  value='logical-groups'
                  className='h-auto px-2 text-wrap'
                  disabled={!canReadLogicalGroups}
                >
                  同渠道配置
                </TabsTrigger>
                <TabsTrigger
                  value='retention'
                  className='h-auto px-2 text-wrap'
                >
                  数据保留
                </TabsTrigger>
              </TabsList>

              <TabsContent
                value='monitor'
                className='mt-0 min-h-0 overflow-x-hidden overflow-y-auto pr-1'
              >
                <div className='space-y-5'>
                  <section className='space-y-3'>
                    <div className='flex items-center gap-2'>
                      <h3 className='text-sm font-medium'>自动更新</h3>
                      <ChannelMonitorFieldInfo
                        label='自动更新'
                        description='控制渠道倍率、余额和状态的自动更新节奏，以及更新失败时的重试行为。'
                      />
                    </div>
                    <div className='grid gap-4 sm:grid-cols-2'>
                      <FormField
                        control={form.control}
                        name='autoUpdateIntervalMinutes'
                        render={({ field }) => (
                          <FormItem>
                            <div className='flex items-center gap-1'>
                              <FormLabel>更新间隔</FormLabel>
                              <ChannelMonitorFieldInfo
                                label='更新间隔'
                                description='设置为 0 时关闭自动更新；保存后自动生效。'
                              />
                            </div>
                            <FormControl>
                              <InputGroup className='ring-inset'>
                                <InputGroupInput
                                  type='number'
                                  min={0}
                                  max={MAX_AUTO_UPDATE_INTERVAL_MINUTES}
                                  step={1}
                                  inputMode='numeric'
                                  value={field.value}
                                  onBlur={field.onBlur}
                                  onChange={field.onChange}
                                  name={field.name}
                                  ref={field.ref}
                                  aria-invalid={Boolean(
                                    form.formState.errors
                                      .autoUpdateIntervalMinutes
                                  )}
                                />
                                <InputGroupAddon align='inline-end'>
                                  分钟
                                </InputGroupAddon>
                              </InputGroup>
                            </FormControl>
                            <FormMessage />
                          </FormItem>
                        )}
                      />

                      <FormField
                        control={form.control}
                        name='autoUpdateRetryCount'
                        render={({ field }) => (
                          <FormItem>
                            <div className='flex items-center gap-1'>
                              <FormLabel>失败重试次数</FormLabel>
                              <ChannelMonitorFieldInfo
                                label='失败重试次数'
                                description='首次失败后最多再尝试的次数；设置为 0 时不重试。'
                              />
                            </div>
                            <FormControl>
                              <InputGroup className='ring-inset'>
                                <InputGroupInput
                                  type='number'
                                  min={0}
                                  max={MAX_AUTO_UPDATE_RETRY_COUNT}
                                  step={1}
                                  inputMode='numeric'
                                  value={field.value}
                                  onBlur={field.onBlur}
                                  onChange={field.onChange}
                                  name={field.name}
                                  ref={field.ref}
                                  aria-invalid={Boolean(
                                    form.formState.errors.autoUpdateRetryCount
                                  )}
                                />
                                <InputGroupAddon align='inline-end'>
                                  次
                                </InputGroupAddon>
                              </InputGroup>
                            </FormControl>
                            <FormMessage />
                          </FormItem>
                        )}
                      />

                      <ChannelMonitorNumberField
                        form={form}
                        name='roundTimeoutMinutes'
                        label='单轮执行超时'
                        description='从本轮开始执行时计时。期间到期的更新合并为一轮，等本轮结束后执行。'
                        min={1}
                        max={1440}
                        unit='分钟'
                      />
                      <ChannelMonitorRetryDelayField form={form} />
                      <ChannelMonitorConcurrencyWaitField form={form} />
                      <ChannelMonitorUpstreamRequestTimeoutField form={form} />
                      <ChannelMonitorConsecutiveFailureLimitField form={form} />
                      <ChannelMonitorSyncFailureAlertThresholdField
                        form={form}
                      />
                    </div>
                  </section>

                  <section className='space-y-3 border-t pt-5'>
                    <div className='flex items-center gap-2'>
                      <h3 className='text-sm font-medium'>渠道状态</h3>
                      <ChannelMonitorFieldInfo
                        label='渠道状态'
                        description='设置自动更新失败、成本倍率恢复和余额恢复时，系统是否自动切换渠道状态。'
                      />
                    </div>
                    <div className='grid gap-3 sm:grid-cols-2'>
                      <FormField
                        control={form.control}
                        name='autoDisableOnUpdateFailure'
                        render={({ field }) => (
                          <FormItem className='flex min-h-16 items-center justify-between gap-4 rounded-lg border p-3'>
                            <div className='flex min-w-0 items-center gap-1'>
                              <FormLabel>更新失败自动禁用渠道</FormLabel>
                              <ChannelMonitorFieldInfo
                                label='更新失败自动禁用渠道'
                                description='开启后，连续更新失败或超时达到设定轮数时自动禁用渠道。若本轮倍率更新成功、仅余额查询超时，且该渠道近期有实际模型请求成功、无失败，则保持启用，仍记录失败并按设置告警。'
                              />
                            </div>
                            <FormControl>
                              <Switch
                                checked={field.value}
                                onCheckedChange={field.onChange}
                                aria-label='更新失败自动禁用渠道'
                              />
                            </FormControl>
                          </FormItem>
                        )}
                      />

                      <ChannelMonitorNumberField
                        form={form}
                        name='autoDisableFailureRounds'
                        label='自动禁用轮数'
                        description='倍率或余额任一项最终失败或超时，每轮为该渠道累计一次。完整更新成功后清零。'
                        min={1}
                        max={MAX_AUTO_DISABLE_FAILURE_ROUNDS}
                        unit='轮'
                      />

                      <FormField
                        control={form.control}
                        name='autoEnableOnCostRatioRecovery'
                        render={({ field }) => (
                          <FormItem className='flex min-h-16 items-center justify-between gap-4 rounded-lg border p-3'>
                            <div className='flex min-w-0 items-center gap-1'>
                              <FormLabel>成本倍率恢复后自动启用渠道</FormLabel>
                              <ChannelMonitorFieldInfo
                                label='成本倍率恢复后自动启用渠道'
                                description='开启后，因成本倍率过高被系统禁用的渠道，在按分组系数换算后严格低于全部所属分组倍率时自动启用。'
                              />
                            </div>
                            <FormControl>
                              <Switch
                                checked={field.value}
                                onCheckedChange={field.onChange}
                                aria-label='成本倍率恢复后自动启用渠道'
                              />
                            </FormControl>
                          </FormItem>
                        )}
                      />

                      <FormField
                        control={form.control}
                        name='autoEnableOnBalanceRecovery'
                        render={({ field }) => (
                          <FormItem className='flex min-h-16 items-center justify-between gap-4 rounded-lg border p-3'>
                            <div className='flex min-w-0 items-center gap-1'>
                              <FormLabel>余额恢复后自动启用渠道</FormLabel>
                              <ChannelMonitorFieldInfo
                                label='余额恢复后自动启用渠道'
                                description='开启后，因余额低于阈值被系统禁用的渠道，在余额恢复且按分组系数换算后的成本倍率不高于全部所属分组倍率时自动启用。'
                              />
                            </div>
                            <FormControl>
                              <Switch
                                checked={field.value}
                                onCheckedChange={field.onChange}
                                aria-label='余额恢复后自动启用渠道'
                              />
                            </FormControl>
                          </FormItem>
                        )}
                      />
                    </div>
                  </section>

                  <ChannelMonitorEmailNotificationFields form={form} />
                </div>
              </TabsContent>

              <TabsContent
                value='error-handling'
                className='mt-0 min-h-0 overflow-x-hidden overflow-y-auto pr-1'
              >
                <div className='space-y-4'>
                  <ZeroOutputRetrySetting />
                  <div className='flex items-center gap-2'>
                    <h3 className='text-sm font-medium'>错误规则</h3>
                    <ChannelMonitorFieldInfo
                      label='错误规则'
                      description='统一控制错误的用户可见文案、屏蔽关键字、不重试关键字和白名单调度排除。全局重试状态码在系统设置中配置，慢失败重试的状态码在智能调度分组策略中进一步限定。'
                    />
                  </div>
                  <div className='flex flex-col gap-5'>
                    <FormField
                      control={form.control}
                      name='errorMessageMapping'
                      render={({ field }) => (
                        <FormItem className='space-y-3'>
                          <div className='flex items-center gap-1'>
                            <FormLabel>错误信息映射</FormLabel>
                            <ChannelMonitorFieldInfo
                              label='错误信息映射'
                              description='统一应用于所有渠道的用户请求和使用日志；按上游错误码优先、最终 HTTP 状态码其次匹配，用户请求仅在响应尚未开始时替换。'
                            />
                          </div>
                          <FormControl>
                            <JsonEditor
                              value={field.value || ''}
                              onChange={field.onChange}
                              disabled={mutation.isPending}
                              keyPlaceholder='429 或 insufficient_quota'
                              valuePlaceholder='请求过于频繁，请稍后再试'
                              keyLabel='错误码 / 状态码'
                              valueLabel='用户可见信息'
                              emptyMessage='未配置错误信息映射。'
                              template={{
                                '429': '请求过于频繁，请稍后再试',
                                insufficient_quota: '额度不足，请联系管理员',
                              }}
                              valueType='string'
                            />
                          </FormControl>
                          <FormMessage />
                        </FormItem>
                      )}
                    />
                    <FormField
                      control={form.control}
                      name='errorMessageWhitelist'
                      render={({ field }) => (
                        <FormItem className='space-y-3 border-t pt-4'>
                          <div className='flex items-center gap-1'>
                            <FormLabel>错误码白名单</FormLabel>
                            <ChannelMonitorFieldInfo
                              label='错误码白名单'
                              description='命中的上游错误码或 HTTP 状态码原样返回给用户，跳过错误映射和关键字屏蔽；对应失败不参与智能调度评分、保护和冷却，仍计入成功率统计。每行填写一个，也支持逗号分隔，最多 32 个。'
                            />
                          </div>
                          <FormControl>
                            <Textarea
                              rows={4}
                              placeholder='例如：provider_specific_error\n503'
                              {...field}
                              disabled={mutation.isPending}
                            />
                          </FormControl>
                          <FormMessage />
                        </FormItem>
                      )}
                    />
                    <FormField
                      control={form.control}
                      name='errorMessageKeywords'
                      render={({ field }) => (
                        <FormItem className='space-y-3 border-t pt-4'>
                          <div className='flex items-center gap-1'>
                            <FormLabel>错误屏蔽关键字</FormLabel>
                            <ChannelMonitorFieldInfo
                              label='错误屏蔽关键字'
                              description='全局应用于所有渠道；每行填写一个关键字，最多 32 个、每个不超过 128 个字符。匹配后只从用户可见错误中删除，管理员日志仍保留完整原始错误，匹配不区分大小写。'
                            />
                          </div>
                          <FormControl>
                            <Textarea
                              rows={4}
                              placeholder='每行填写一个关键字'
                              {...field}
                              disabled={mutation.isPending}
                            />
                          </FormControl>
                          <FormMessage />
                        </FormItem>
                      )}
                    />
                    <FormField
                      control={form.control}
                      name='retryIncludeKeywords'
                      render={({ field }) => (
                        <FormItem className='space-y-3 border-t pt-4'>
                          <div className='flex items-center gap-1'>
                            <FormLabel>重试关键字</FormLabel>
                            <ChannelMonitorFieldInfo
                              label='重试关键字'
                              description='全局应用于所有渠道。每行一个关键字，最多 32 个、每个不超过 128 个字符。按原始错误内容（含 status_code）进行不区分大小写的子串匹配，命中后即使状态码不允许重试，也按正常重试次数切换其他渠道，不进行同渠道快速或慢速重试。不重试关键字优先。已输出响应、固定渠道、严格会话和明确禁止重试的错误仍不重试。留空关闭。'
                            />
                          </div>
                          <FormControl>
                            <Textarea
                              rows={4}
                              placeholder='例如：unsupported request'
                              {...field}
                              disabled={mutation.isPending}
                            />
                          </FormControl>
                          <FormMessage />
                        </FormItem>
                      )}
                    />
                    <FormField
                      control={form.control}
                      name='retryExcludeKeywords'
                      render={({ field }) => (
                        <FormItem className='space-y-3 border-t pt-4'>
                          <div className='flex items-center gap-1'>
                            <FormLabel>不重试关键字</FormLabel>
                            <ChannelMonitorFieldInfo
                              label='不重试关键字'
                              description='全局应用于所有渠道；每行一个关键字，最多 32 个、每个不超过 128 个字符。按原始错误内容（含 status_code）进行不区分大小写的子串匹配，命中即停止重试。可在行末加 => 400 设置返回给客户端的 HTTP 状态码（400–599）；不填写则保持原状态码，多项命中时以首项为准。管理员日志仍记录原始错误。'
                            />
                          </div>
                          <FormControl>
                            <Textarea
                              rows={4}
                              placeholder='例如：channel does not support /v1/alpha/search => 400'
                              {...field}
                              disabled={mutation.isPending}
                            />
                          </FormControl>
                          <FormMessage />
                        </FormItem>
                      )}
                    />
                  </div>
                </div>
              </TabsContent>

              <TabsContent
                value='probe'
                className='mt-0 min-h-0 overflow-x-hidden overflow-y-auto pr-1'
              >
                <ChannelMonitorProbeResponseFields form={form} />
              </TabsContent>

              <TabsContent
                value='retention'
                className='mt-0 min-h-0 overflow-x-hidden overflow-y-auto pr-1'
              >
                <ChannelMonitorRetentionFields form={form} />
              </TabsContent>

              <TabsContent
                value='logical-groups'
                className='mt-0 min-h-0 overflow-x-hidden overflow-y-auto pr-1'
              >
                <div className='mb-4 flex items-center gap-1'>
                  <h3 className='text-base leading-none font-medium'>
                    同渠道配置
                  </h3>
                  <ChannelMonitorFieldInfo
                    label='同渠道配置'
                    description='将请求地址一致的物理渠道配置为同一逻辑渠道，组内共享调度和状态探测。'
                  />
                </div>
                <LogicalGroupsPanel
                  open={props.open && activeSection === 'logical-groups'}
                  canRead={canReadLogicalGroups}
                  canEdit={canEditLogicalGroups}
                  canDelete={canDeleteLogicalGroups}
                />
              </TabsContent>
            </Tabs>

            {activeSection !== 'logical-groups' ? (
              <DialogFooter className='shrink-0'>
                <Button
                  type='button'
                  variant='outline'
                  onClick={() => props.onOpenChange(false)}
                  disabled={mutation.isPending}
                >
                  取消
                </Button>
                <Button type='submit' disabled={mutation.isPending}>
                  {mutation.isPending && <Spinner data-icon='inline-start' />}
                  保存
                </Button>
              </DialogFooter>
            ) : null}
          </form>
        </Form>
        <ConfirmDialog
          open={pendingRetention !== null}
          onOpenChange={(open) => {
            if (!open) setPendingRetention(null)
          }}
          title='确认调整数据保留时间？'
          desc='保存后，后台任务会按新周期分批删除过期记录。已删除的历史无法从设置中恢复。消费日志仍需手动清理。'
          cancelBtnText='取消'
          confirmText='确认保存'
          destructive
          handleConfirm={() => {
            if (!pendingRetention || mutation.isPending) return
            mutation.mutate(pendingRetention)
            setPendingRetention(null)
          }}
        />
      </DialogContent>
    </Dialog>
  )
}
