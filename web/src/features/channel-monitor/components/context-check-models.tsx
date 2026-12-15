import { ChevronRight } from 'lucide-react'
import { useState } from 'react'

import { StatusBadge } from '@/components/status-badge'
import { Button } from '@/components/ui/button'
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import {
  Pagination,
  PaginationContent,
  PaginationItem,
} from '@/components/ui/pagination'
import { formatNumber } from '@/lib/format'
import { cn } from '@/lib/utils'

import {
  contextCheckProtocolNames,
  type ContextCheckTarget,
} from '../lib/context-check'
import {
  contextCheckModelName,
  matchesContextCheckResult,
  type ContextCheckModelGroup,
  type ContextCheckResult,
} from '../lib/context-check-groups'
import { ContextCheckSamples } from './context-check-samples'

const modelColumns =
  'grid-cols-4 gap-x-3 gap-y-1.5 md:grid-cols-[minmax(0,1.8fr)_repeat(4,minmax(0,0.65fr))]'

function checkFraction(matched: number, checked: number): string {
  return checked > 0
    ? `${formatNumber(matched)} / ${formatNumber(checked)}`
    : '—'
}

export function ContextCheckModels(props: {
  models: ContextCheckModelGroup[]
  result: ContextCheckResult
  since: number
  retentionDays: number
}) {
  const [expanded, setExpanded] = useState<string | null>(null)
  const [page, setPage] = useState(0)
  const pageSize = 25
  const pages = Math.ceil(props.models.length / pageSize)
  const currentPage = Math.min(page, Math.max(0, pages - 1))
  const models = props.models.slice(
    currentPage * pageSize,
    (currentPage + 1) * pageSize
  )

  function changePage(nextPage: number) {
    setPage(nextPage)
    setExpanded(null)
  }

  return (
    <div className='space-y-2'>
      <div className='overflow-hidden rounded-lg border'>
        <div
          className={cn(
            'text-muted-foreground bg-muted/50 hidden border-b px-3 py-2 text-right text-xs md:grid',
            modelColumns
          )}
          aria-hidden='true'
        >
          <span className='text-left'>实际模型</span>
          <span>输入归因</span>
          <span>输入疑似</span>
          <span>输出疑似</span>
          <span>无法判定</span>
        </div>
        <ul className='divide-y' aria-label='实际模型'>
          {models.map((model) => (
            <li key={model.name}>
              <Collapsible
                open={expanded === model.name}
                onOpenChange={(open) => setExpanded(open ? model.name : null)}
              >
                <CollapsibleTrigger
                  render={<Button variant='ghost' />}
                  className={cn(
                    'group grid h-auto w-full justify-normal rounded-none px-3 py-2.5 text-left whitespace-normal focus-visible:ring-inset',
                    modelColumns
                  )}
                >
                  <span className='col-span-4 flex min-w-0 items-start gap-2 md:col-span-1'>
                    <ChevronRight
                      className='text-muted-foreground mt-0.5 size-3.5 group-aria-expanded:rotate-90'
                      aria-hidden='true'
                    />
                    <span className='min-w-0 space-y-1 text-left'>
                      <span className='block font-mono font-semibold [overflow-wrap:anywhere]'>
                        {contextCheckModelName(model.name)}
                      </span>
                      <span className='text-muted-foreground block text-xs font-normal'>
                        {model.protocols
                          .map((row) => contextCheckProtocolNames[row.protocol])
                          .join(' · ')}
                      </span>
                      <span className='flex flex-wrap gap-1'>
                        {model.attribution_anomalies > 0 && (
                          <StatusBadge
                            label={
                              model.repeated_attribution
                                ? '重复归因异常'
                                : '归因异常'
                            }
                            variant='red'
                            copyable={false}
                            className='text-xs'
                          />
                        )}
                        {model.estimate_anomalies > 0 && (
                          <StatusBadge
                            label={
                              model.repeated_estimate
                                ? '重复疑似偏高'
                                : '估算疑似偏高'
                            }
                            variant='orange'
                            copyable={false}
                            className='text-xs'
                          />
                        )}
                        {model.output_estimate_anomalies > 0 && (
                          <StatusBadge
                            label={
                              model.repeated_output_estimate
                                ? '重复输出疑似偏高'
                                : '输出疑似偏高'
                            }
                            variant='orange'
                            copyable={false}
                            className='text-xs'
                          />
                        )}
                      </span>
                    </span>
                  </span>
                  <span className='text-xs tabular-nums md:text-right'>
                    <span className='text-muted-foreground block md:sr-only'>
                      输入归因
                    </span>
                    <span>
                      {checkFraction(
                        model.attribution_anomalies,
                        model.attribution_checks
                      )}
                    </span>
                  </span>
                  <span className='text-xs tabular-nums md:text-right'>
                    <span className='text-muted-foreground block md:sr-only'>
                      输入疑似
                    </span>
                    <span>
                      {checkFraction(
                        model.estimate_anomalies,
                        model.estimate_checks
                      )}
                    </span>
                  </span>
                  <span className='text-xs tabular-nums md:text-right'>
                    <span className='text-muted-foreground block md:sr-only'>
                      输出疑似
                    </span>
                    <span>
                      {checkFraction(
                        model.output_estimate_anomalies,
                        model.output_estimate_checks
                      )}
                    </span>
                  </span>
                  <span className='text-xs tabular-nums md:text-right'>
                    <span className='text-muted-foreground block md:sr-only'>
                      无法判定
                    </span>
                    <span>
                      {formatNumber(model.inconclusive)} 输入 ·{' '}
                      {formatNumber(model.output_inconclusive)} 输出
                    </span>
                  </span>
                </CollapsibleTrigger>
                <CollapsibleContent className='space-y-3 border-t px-3 py-2.5'>
                  {expanded === model.name && (
                    <ContextCheckModelDetails
                      model={model}
                      result={props.result}
                      since={props.since}
                      retentionDays={props.retentionDays}
                    />
                  )}
                </CollapsibleContent>
              </Collapsible>
            </li>
          ))}
        </ul>
      </div>
      {pages > 1 && (
        <Pagination aria-label='模型分页' className='justify-end'>
          <PaginationContent>
            <PaginationItem>
              <Button
                size='sm'
                variant='outline'
                disabled={currentPage === 0}
                onClick={() => changePage(currentPage - 1)}
              >
                上一页
              </Button>
            </PaginationItem>
            <PaginationItem
              aria-live='polite'
              className='text-muted-foreground px-2 text-xs tabular-nums'
            >
              {formatNumber(currentPage + 1)} / {formatNumber(pages)}
            </PaginationItem>
            <PaginationItem>
              <Button
                size='sm'
                variant='outline'
                disabled={currentPage === pages - 1}
                onClick={() => changePage(currentPage + 1)}
              >
                下一页
              </Button>
            </PaginationItem>
          </PaginationContent>
        </Pagination>
      )}
    </div>
  )
}

function ContextCheckModelDetails(props: {
  model: ContextCheckModelGroup
  result: ContextCheckResult
  since: number
  retentionDays: number
}) {
  const [protocol, setProtocol] = useState<ContextCheckTarget['protocol']>()
  const rows = props.model.protocols
  const selected =
    rows.find((row) => row.protocol === protocol) ??
    rows.find((row) => matchesContextCheckResult(row, props.result)) ??
    rows[0]

  return (
    <>
      <div
        role='group'
        aria-label='样本协议'
        className='flex flex-wrap items-center gap-1.5'
      >
        <span className='text-muted-foreground mr-1 text-xs'>协议</span>
        {rows.map((row) => (
          <Button
            key={row.protocol}
            size='xs'
            variant={
              selected.protocol === row.protocol ? 'secondary' : 'outline'
            }
            aria-pressed={selected.protocol === row.protocol}
            onClick={() => setProtocol(row.protocol)}
          >
            {contextCheckProtocolNames[row.protocol]}
          </Button>
        ))}
      </div>
      <p className='text-muted-foreground text-xs tabular-nums'>
        归因异常{' '}
        {checkFraction(
          selected.attribution_anomalies,
          selected.attribution_checks
        )}{' '}
        · 估算疑似{' '}
        {checkFraction(selected.estimate_anomalies, selected.estimate_checks)} ·
        输出疑似{' '}
        {checkFraction(
          selected.output_estimate_anomalies,
          selected.output_estimate_checks
        )}{' '}
        · 无法判定 {formatNumber(selected.inconclusive)} 输入 ·{' '}
        {formatNumber(selected.output_inconclusive)} 输出 · 最大输入差额{' '}
        {selected.attribution_checks + selected.estimate_checks > 0
          ? `${formatNumber(selected.max_difference)} Token`
          : '—'}
        · 最大输出差额{' '}
        {selected.output_estimate_checks > 0
          ? `${formatNumber(selected.max_output_difference)} Token`
          : '—'}
      </p>
      <ContextCheckSamples
        target={{
          channel_id: selected.channel_id,
          model: selected.model,
          protocol: selected.protocol,
          result: props.result === 'repeated' ? 'anomaly' : props.result,
        }}
        since={props.since}
        retentionDays={props.retentionDays}
      />
    </>
  )
}
