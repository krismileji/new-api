import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { RefreshCw, Save } from 'lucide-react'
import { useState } from 'react'
import { Controller, useForm } from 'react-hook-form'
import { toast } from 'sonner'

import { CopyButton } from '@/components/copy-button'
import {
  StaticDataTable,
  type StaticDataTableColumn,
} from '@/components/data-table'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { StatusBadge } from '@/components/status-badge'
import { Button } from '@/components/ui/button'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { formatNumber, formatTimestamp } from '@/lib/format'

import {
  contextCheckQueryKey,
  getContextCheck,
  saveContextCheck,
  type ContextCheckConfig,
  type ContextCheckRow,
  type ContextCheckSample,
} from '../lib/context-check'

const fields = [
  ['window_minutes', '检查窗口（分钟）', 60],
  ['max_checks', '每渠道每窗口最多检查', 20],
  ['anomaly_count', '标记异常所需次数', 100],
  ['retention_days', '保留天数', 30],
] as const

const protocolNames = {
  responses: 'Responses',
  chat_completions: 'Chat Completions',
  claude_messages: 'Claude Messages',
} as const

const reasonNames = {
  body_unavailable: '出站正文不可用或超过上限',
  stateful_input: '包含会话引用或依赖上游状态',
  unsupported_input: '输入结构或模型不适用估算',
  invalid_attribution: '上游归因明细无效或超过上限',
  usage_unavailable: '上游用量缺失或无效',
} as const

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

export function ContextCheckPanel() {
  const [selected, setSelected] = useState<ContextCheckRow | null>(null)
  const [search, setSearch] = useState('')
  const [page, setPage] = useState(0)
  const report = useQuery({
    queryKey: contextCheckQueryKey,
    queryFn: ({ signal }) => getContextCheck(signal),
  })
  const samples = useQuery({
    queryKey: [
      ...contextCheckQueryKey,
      'samples',
      selected?.channel_id,
      selected?.model,
      selected?.protocol,
    ],
    queryFn: ({ signal }) =>
      getContextCheck(
        signal,
        selected && {
          channel_id: selected.channel_id,
          model: selected.model,
          protocol: selected.protocol,
        }
      ),
    enabled: selected !== null,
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
  const term = search.trim().toLowerCase()
  const rows = report.data.rows.filter(
    (row) =>
      String(row.channel_id).includes(term) ||
      row.model.toLowerCase().includes(term)
  )
  const pageSize = 25
  const lastPage = Math.max(0, Math.ceil(rows.length / pageSize) - 1)
  const currentPage = Math.min(page, lastPage)
  const visibleRows = rows.slice(
    currentPage * pageSize,
    (currentPage + 1) * pageSize
  )
  const recent = selected ? (samples.data?.recent ?? []) : report.data.recent
  const columns: StaticDataTableColumn<ContextCheckRow>[] = [
    { id: 'channel', header: '渠道 ID', cell: (row) => row.channel_id },
    { id: 'model', header: '实际模型', cell: (row) => row.model },
    {
      id: 'protocol',
      header: '协议',
      cell: (row) => protocolNames[row.protocol],
    },
    {
      id: 'attribution',
      header: '归因异常 / 检查',
      cell: (row) =>
        `${formatNumber(row.attribution_anomalies)} / ${formatNumber(row.attribution_checks)}`,
    },
    {
      id: 'estimate',
      header: '估算疑似 / 检查',
      cell: (row) =>
        `${formatNumber(row.estimate_anomalies)} / ${formatNumber(row.estimate_checks)}`,
    },
    {
      id: 'inconclusive',
      header: '无法判定',
      cell: (row) => formatNumber(row.inconclusive),
    },
    {
      id: 'difference',
      header: '最大差额',
      cell: (row) => formatNumber(row.max_difference),
    },
    {
      id: 'status',
      header: '状态',
      cell: (row) => (
        <div className='flex gap-2'>
          {row.repeated_attribution && (
            <StatusBadge label='重复归因异常' variant='red' copyable={false} />
          )}
          {row.repeated_estimate && (
            <StatusBadge
              label='重复疑似偏高'
              variant='orange'
              copyable={false}
            />
          )}
          {!row.repeated_attribution && !row.repeated_estimate && '—'}
        </div>
      ),
    },
    {
      id: 'samples',
      header: '样本',
      cell: (row) => (
        <Button variant='ghost' size='sm' onClick={() => setSelected(row)}>
          查看样本
        </Button>
      ),
    },
  ]
  return (
    <div className='space-y-4'>
      <ContextCheckSettings
        key={JSON.stringify(report.data.config)}
        config={report.data.config}
      />
      <section className='space-y-2' aria-label='渠道检测汇总'>
        <div className='flex flex-wrap items-center justify-between gap-2'>
          <h3 className='font-medium'>最近 24 小时</h3>
          <div className='flex items-center gap-2'>
            <Input
              placeholder='搜索渠道 ID 或模型'
              aria-label='搜索渠道 ID 或模型'
              value={search}
              onChange={(event) => {
                setSearch(event.target.value)
                setPage(0)
              }}
            />
            <Button
              size='sm'
              variant='outline'
              onClick={() => void report.refetch()}
              disabled={report.isFetching}
            >
              <RefreshCw data-icon='inline-start' />
              刷新
            </Button>
          </div>
        </div>
        {report.data.instance_dropped > 0 && (
          <p className='text-muted-foreground text-xs'>
            本实例累计丢弃 {formatNumber(report.data.instance_dropped)} 条样本
          </p>
        )}
        <StaticDataTable
          columns={columns}
          data={visibleRows}
          getRowKey={(row) =>
            JSON.stringify([row.channel_id, row.model, row.protocol])
          }
          emptyContent={term ? '没有匹配的渠道' : '暂无检测数据'}
        />
        {lastPage > 0 && (
          <div className='flex items-center justify-end gap-2'>
            <Button
              size='sm'
              variant='outline'
              disabled={currentPage === 0}
              onClick={() => setPage(currentPage - 1)}
            >
              上一页
            </Button>
            <span className='text-muted-foreground text-xs'>
              {currentPage + 1} / {lastPage + 1}
            </span>
            <Button
              size='sm'
              variant='outline'
              disabled={currentPage === lastPage}
              onClick={() => setPage(currentPage + 1)}
            >
              下一页
            </Button>
          </div>
        )}
      </section>
      <section className='space-y-2' aria-label='检测样本'>
        <div className='flex flex-wrap items-center gap-2'>
          <h3 className='font-medium'>
            {selected
              ? `渠道 ${selected.channel_id} · ${selected.model}`
              : '近期异常与无法判定样本'}
          </h3>
          {selected && (
            <Button variant='ghost' size='sm' onClick={() => setSelected(null)}>
              全部样本
            </Button>
          )}
        </div>
        {selected && samples.isFetching && (
          <LoadingState message='正在加载渠道样本…' />
        )}
        {selected && samples.isError && (
          <ErrorState
            title='渠道样本加载失败'
            onRetry={() => void samples.refetch()}
          />
        )}
        {(!selected || samples.data) && (
          <StaticDataTable
            columns={sampleColumns}
            data={recent}
            getRowKey={(sample) =>
              JSON.stringify([sample.channel_id, sample.request_id])
            }
            emptyContent='暂无相关样本'
          />
        )}
      </section>
    </div>
  )
}

const sampleColumns: StaticDataTableColumn<ContextCheckSample>[] = [
  { id: 'time', header: '时间', cell: (sample) => formatTimestamp(sample.at) },
  { id: 'channel', header: '渠道 ID', cell: (sample) => sample.channel_id },
  { id: 'model', header: '实际模型', cell: (sample) => sample.model },
  {
    id: 'method',
    header: '结果',
    cell: (sample) => {
      if (sample.method === 'attribution') {
        return sample.anomaly ? '归因差额异常' : '归因差额低于阈值'
      }
      if (sample.method === 'estimate') {
        return sample.anomaly ? '估算疑似偏高' : '估算差额低于阈值'
      }
      return sample.reason ? reasonNames[sample.reason] : '无法判定'
    },
  },
  {
    id: 'reported',
    header: '上报输入',
    cell: (sample) => formatNumber(sample.reported),
  },
  {
    id: 'reference',
    header: '归因或估算',
    cell: (sample) => (sample.method ? formatNumber(sample.reference) : '—'),
  },
  {
    id: 'difference',
    header: '差额',
    cell: (sample) => (sample.method ? formatNumber(sample.difference) : '—'),
  },
  {
    id: 'request',
    header: '请求标识',
    cell: (sample) => (
      <div className='flex items-center gap-1'>
        <CopyButton
          size='sm'
          value={sample.request_id}
          tooltip='复制网关请求 ID'
        >
          网关
        </CopyButton>
        {sample.response_id && (
          <CopyButton
            size='sm'
            value={sample.response_id}
            tooltip='复制上游响应 ID'
          >
            上游
          </CopyButton>
        )}
      </div>
    ),
  },
]
