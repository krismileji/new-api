import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { RefreshCw, Save, Settings2 } from 'lucide-react'
import { useMemo, useState } from 'react'
import { Controller, useForm } from 'react-hook-form'
import { toast } from 'sonner'

import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { StatusBadge } from '@/components/status-badge'
import { Button } from '@/components/ui/button'
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { formatNumber } from '@/lib/format'

import {
  contextCheckQueryKey,
  getContextCheck,
  saveContextCheck,
  type ContextCheckConfig,
} from '../lib/context-check'
import type { ChannelMonitorItem } from '../types'
import { ContextCheckOverview } from './context-check-overview'
import { ContextCheckRecent } from './context-check-recent'

const fields = [
  ['window_minutes', '检查窗口（分钟）', 60],
  ['max_checks', '每渠道每窗口最多检查', 20],
  ['anomaly_count', '标记异常所需次数', 100],
  ['retention_days', '保留天数', 30],
] as const

function ContextCheckSettings(props: { config: ContextCheckConfig }) {
  const queryClient = useQueryClient()
  const form = useForm<ContextCheckConfig>({ defaultValues: props.config })
  const mutation = useMutation({
    mutationFn: saveContextCheck,
    onSuccess: (value) => {
      form.reset(value)
      toast.success('检测设置已保存')
      void queryClient.invalidateQueries({ queryKey: contextCheckQueryKey })
    },
    onError: (error) => toast.error(error.message),
  })

  return (
    <form onSubmit={form.handleSubmit((value) => mutation.mutate(value))}>
      <fieldset
        disabled={mutation.isPending}
        className='space-y-3 rounded-lg border p-3'
      >
        <legend className='px-1 font-medium'>检测设置</legend>
        <Field orientation='horizontal'>
          <Controller
            name='enabled'
            control={form.control}
            render={({ field }) => (
              <Switch
                id='context-check-enabled'
                checked={field.value}
                onCheckedChange={field.onChange}
              />
            )}
          />
          <FieldLabel htmlFor='context-check-enabled'>开启检测</FieldLabel>
        </Field>
        <div className='grid gap-3 sm:grid-cols-2 lg:grid-cols-4'>
          {fields.map(([name, label, max]) => (
            <Field key={name}>
              <FieldLabel htmlFor={`context-check-${name}`}>{label}</FieldLabel>
              <Input
                id={`context-check-${name}`}
                type='number'
                min={1}
                max={max}
                step={1}
                required
                {...form.register(name, { valueAsNumber: true })}
              />
            </Field>
          ))}
        </div>
        <Button type='submit' size='sm' disabled={!form.formState.isDirty}>
          <Save data-icon='inline-start' />
          保存设置
        </Button>
      </fieldset>
    </form>
  )
}

export function ContextCheckPanel(props: {
  channels: ReadonlyArray<Pick<ChannelMonitorItem, 'id' | 'name'>>
}) {
  const queryClient = useQueryClient()
  const [showRecent, setShowRecent] = useState(false)
  const channelNames = useMemo(
    () => new Map(props.channels.map((channel) => [channel.id, channel.name])),
    [props.channels]
  )
  const report = useQuery({
    queryKey: contextCheckQueryKey,
    queryFn: ({ signal }) => getContextCheck(signal),
  })
  if (report.isError) {
    return (
      <ErrorState
        title='检测数据加载失败'
        description={report.error.message}
        onRetry={() => void report.refetch()}
      />
    )
  }
  if (!report.data) {
    return <LoadingState message='正在加载上下文用量检测…' />
  }
  const data = report.data
  const since =
    data.summary_since ?? Math.floor(report.dataUpdatedAt / 1000) - 24 * 60 * 60

  return (
    <div className='space-y-3'>
      <Collapsible className='space-y-3'>
        <header className='flex flex-wrap items-center justify-between gap-2'>
          <div className='flex flex-wrap items-center gap-2'>
            <h3 className='font-semibold'>
              {showRecent ? '近期问题样本' : '最近 24 小时'}
            </h3>
            <StatusBadge
              label={data.config.enabled ? '检测已开启' : '检测已关闭'}
              variant={data.config.enabled ? 'green' : 'neutral'}
              copyable={false}
              className='text-xs'
            />
          </div>
          <div className='flex flex-wrap items-center gap-2'>
            <Button
              size='sm'
              variant='outline'
              onClick={() => setShowRecent(!showRecent)}
            >
              {showRecent ? '返回汇总' : '近期问题样本'}
            </Button>
            <Button
              size='sm'
              variant='outline'
              onClick={() =>
                void queryClient.invalidateQueries({
                  queryKey: contextCheckQueryKey,
                })
              }
              disabled={report.isFetching}
            >
              <RefreshCw data-icon='inline-start' aria-hidden='true' />
              刷新
            </Button>
            <CollapsibleTrigger render={<Button size='sm' variant='outline' />}>
              <Settings2 data-icon='inline-start' aria-hidden='true' />
              检测设置
            </CollapsibleTrigger>
          </div>
        </header>
        <CollapsibleContent keepMounted>
          <ContextCheckSettings
            key={JSON.stringify(data.config)}
            config={data.config}
          />
        </CollapsibleContent>
      </Collapsible>
      {data.instance_dropped > 0 && (
        <p className='text-muted-foreground text-xs'>
          本实例累计丢弃 {formatNumber(data.instance_dropped)} 条样本
        </p>
      )}
      {showRecent ? (
        <ContextCheckRecent samples={data.recent} channelNames={channelNames} />
      ) : (
        <ContextCheckOverview
          rows={data.rows}
          channelNames={channelNames}
          since={since}
          retentionDays={data.config.retention_days}
        />
      )}
    </div>
  )
}
