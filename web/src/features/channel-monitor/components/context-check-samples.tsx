import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { ChevronRight, ExternalLink } from 'lucide-react'
import { useId, useState } from 'react'

import { CopyButton } from '@/components/copy-button'
import { EmptyState } from '@/components/empty-state'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { StatusBadge, type StatusVariant } from '@/components/status-badge'
import { Button, buttonVariants } from '@/components/ui/button'
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { formatNumber, formatTimestamp } from '@/lib/format'

import {
  contextCheckProtocolNames,
  contextCheckQueryKey,
  getContextCheck,
  type ContextCheckSample,
  type ContextCheckSampleFilter,
} from '../lib/context-check'

const reasonNames = {
  body_unavailable: '出站正文不可用或超过上限',
  stateful_input: '包含会话引用或依赖上游状态',
  unsupported_input: '输入结构或模型不适用估算',
  invalid_attribution: '上游归因明细无效或超过上限',
  usage_unavailable: '上游用量缺失或无效',
  response_unavailable: '上游响应未完整结束、正文缺失或超过检测上限',
  unsupported_output: '输出被过滤，或输出结构、模型不支持估算',
  unsupported_output_reasoning: '上游缺少可用于对照的推理 Token 明细',
  invalid_output_reasoning: '上游推理 Token 明细无效',
} as const

export function ContextCheckSamples(props: {
  target: ContextCheckSampleFilter
  since: number
  retentionDays: number
}) {
  const [retained, setRetained] = useState(false)
  const report = useQuery({
    queryKey: [...contextCheckQueryKey, 'samples', props.target],
    queryFn: ({ signal }) => getContextCheck(signal, props.target),
  })
  const recent = report.data?.recent ?? []
  const samples = retained
    ? recent
    : recent.filter((sample) => sample.at >= props.since)

  return (
    <section className='space-y-2' aria-label='检测样本'>
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <h4 className='text-sm font-medium'>检测样本</h4>
        <NativeSelect
          size='sm'
          aria-label='样本时间范围'
          value={retained ? 'retention' : 'day'}
          onChange={(event) => setRetained(event.target.value === 'retention')}
        >
          <NativeSelectOption value='day'>最近 24 小时</NativeSelectOption>
          <NativeSelectOption value='retention'>
            保留期（{formatNumber(props.retentionDays)} 天）
          </NativeSelectOption>
        </NativeSelect>
      </div>
      {report.isError && (
        <ErrorState
          title='检测样本加载失败'
          description={report.error.message}
          onRetry={() => void report.refetch()}
          className='min-h-32'
        />
      )}
      {report.isPending && (
        <LoadingState inline size='sm' message='正在加载检测样本…' />
      )}
      {report.data && (
        <>
          {recent.length >= 100 && (
            <p className='text-muted-foreground text-xs'>
              最多显示最新 100 条样本
            </p>
          )}
          <ContextCheckSampleList samples={samples} />
        </>
      )}
    </section>
  )
}

export function ContextCheckSampleList(props: {
  samples: readonly ContextCheckSample[]
  showProtocol?: boolean
}) {
  const id = useId()
  const [showAll, setShowAll] = useState(false)
  if (!props.samples.length) {
    return <EmptyState title='所选时间内暂无样本' className='min-h-28 py-3' />
  }

  const previewSize = 5
  const visible = showAll ? props.samples : props.samples.slice(0, previewSize)
  return (
    <>
      <ul id={id} className='divide-y border-y'>
        {visible.map((sample) => (
          <li
            key={JSON.stringify([
              sample.channel_id,
              sample.protocol,
              sample.request_id,
            ])}
          >
            <ContextCheckSampleRow
              sample={sample}
              showProtocol={props.showProtocol}
            />
          </li>
        ))}
      </ul>
      {props.samples.length > previewSize && (
        <Button
          size='xs'
          variant='outline'
          aria-controls={id}
          aria-expanded={showAll}
          onClick={() => setShowAll(!showAll)}
        >
          {showAll
            ? '收起较早样本'
            : `查看全部 ${formatNumber(props.samples.length)} 条样本`}
        </Button>
      )}
    </>
  )
}

function ContextCheckSampleRow(props: {
  sample: ContextCheckSample
  showProtocol?: boolean
}) {
  const sample = props.sample
  const output = sample.output
  const time = formatTimestamp(sample.at)
  const reason = sample.reason && reasonNames[sample.reason]
  const outputReason = output?.reason && reasonNames[output.reason]
  const attribution = sample.method === 'attribution'
  let label = '未达异常阈值'
  let variant: StatusVariant = 'neutral'
  if (!sample.method) {
    label = '无法判定'
  } else if (sample.anomaly) {
    label = attribution ? '归因差额异常' : '估算疑似偏高'
    variant = attribution ? 'red' : 'orange'
  }
  const difference = sample.method
    ? `${sample.difference > 0 ? '+' : ''}${formatNumber(sample.difference)} Token`
    : '—'
  let outputLabel
  if (output) {
    outputLabel = '输出未达异常阈值'
    if (output.reference === undefined) {
      outputLabel = '输出无法判定'
    } else if (output.anomaly) {
      outputLabel = '输出疑似偏高'
    }
  }
  const outputDifference =
    output?.reference === undefined
      ? '—'
      : `${output.difference > 0 ? '+' : ''}${formatNumber(output.difference)} Token`

  return (
    <Collapsible className='min-w-0'>
      <CollapsibleTrigger
        render={<Button variant='ghost' size='sm' />}
        aria-label={`查看样本 · ${time} · 输入${label}${outputLabel ? ` · ${outputLabel}` : ''}`}
        className='group h-auto w-full flex-wrap justify-between gap-x-2 gap-y-1 py-2 text-left whitespace-normal'
      >
        <span className='flex min-w-0 flex-wrap items-center gap-2'>
          <ChevronRight
            className='text-muted-foreground size-3.5 group-aria-expanded:rotate-90'
            aria-hidden='true'
          />
          <span className='text-muted-foreground text-xs tabular-nums'>
            {time}
          </span>
          {props.showProtocol && (
            <span className='text-muted-foreground text-xs'>
              {contextCheckProtocolNames[sample.protocol]}
            </span>
          )}
          <StatusBadge
            label={`输入${label}`}
            variant={variant}
            copyable={false}
            className='text-xs'
          />
          {outputLabel && (
            <StatusBadge
              label={outputLabel}
              variant={output?.anomaly ? 'orange' : 'neutral'}
              copyable={false}
              className='text-xs'
            />
          )}
        </span>
        <span className='text-muted-foreground text-xs tabular-nums'>
          输入 {difference}
          {output && <> · 输出 {outputDifference}</>}
        </span>
      </CollapsibleTrigger>
      <CollapsibleContent className='bg-muted/50 mb-2 space-y-2 rounded-md p-3 text-xs'>
        <dl className='grid gap-2 sm:grid-cols-3'>
          <div>
            <dt className='text-muted-foreground'>上游上报输入 Token</dt>
            <dd className='mt-0.5 font-medium tabular-nums'>
              {sample.reported > 0 ? formatNumber(sample.reported) : '—'}
            </dd>
          </div>
          <div>
            <dt className='text-muted-foreground'>
              {attribution ? '请求字段归因合计' : '本地估算输入 Token'}
            </dt>
            <dd className='mt-0.5 font-medium tabular-nums'>
              {sample.method ? formatNumber(sample.reference) : '—'}
            </dd>
          </div>
          <div>
            <dt className='text-muted-foreground'>输入差额</dt>
            <dd className='mt-0.5 font-medium tabular-nums'>{difference}</dd>
          </div>
          {output && (
            <>
              <div>
                <dt className='text-muted-foreground'>上游上报输出 Token</dt>
                <dd className='mt-0.5 font-medium tabular-nums'>
                  {output.reported === undefined
                    ? '—'
                    : formatNumber(output.reported)}
                </dd>
                {!!output.reasoning && (
                  <dd className='text-muted-foreground mt-0.5'>
                    含推理 {formatNumber(output.reasoning)} Token
                  </dd>
                )}
              </div>
              <div>
                <dt className='text-muted-foreground'>本地估算输出 Token</dt>
                <dd className='mt-0.5 font-medium tabular-nums'>
                  {output.reference === undefined
                    ? '—'
                    : formatNumber(output.reference)}
                </dd>
              </div>
              <div>
                <dt className='text-muted-foreground'>
                  {output.reasoning ? '扣除推理后的输出差额' : '输出差额'}
                </dt>
                <dd className='mt-0.5 font-medium tabular-nums'>
                  {outputDifference}
                </dd>
              </div>
            </>
          )}
        </dl>
        {reason && <p className='text-muted-foreground'>{reason}</p>}
        {outputReason && (
          <p className='text-muted-foreground'>输出检测 · {outputReason}</p>
        )}
        <div className='flex flex-wrap items-center gap-x-2'>
          <span className='text-muted-foreground'>网关请求 ID</span>
          <code className='[overflow-wrap:anywhere]'>
            {sample.request_id || '—'}
          </code>
          {sample.request_id && (
            <CopyButton
              value={sample.request_id}
              size='sm'
              tooltip='复制网关请求 ID'
            />
          )}
        </div>
        {sample.response_id && (
          <div className='flex flex-wrap items-center gap-x-2'>
            <span className='text-muted-foreground'>上游响应 ID</span>
            <code className='[overflow-wrap:anywhere]'>
              {sample.response_id}
            </code>
            <CopyButton
              value={sample.response_id}
              size='sm'
              tooltip='复制上游响应 ID'
            />
          </div>
        )}
        {sample.request_id && (
          <Link
            className={buttonVariants({ variant: 'outline', size: 'xs' })}
            to='/usage-logs/$section'
            params={{ section: 'common' }}
            search={{
              requestId: sample.request_id,
              startTime: Math.max(1, (sample.at - 3600) * 1000),
            }}
            target='_blank'
            rel='noopener noreferrer'
          >
            查看请求日志{' '}
            <ExternalLink data-icon='inline-end' aria-hidden='true' />
          </Link>
        )}
      </CollapsibleContent>
    </Collapsible>
  )
}
