import { ArrowLeft } from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'

import { EmptyState } from '@/components/empty-state'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { ScrollArea } from '@/components/ui/scroll-area'
import { useMediaQuery } from '@/hooks/use-media-query'
import { formatNumber } from '@/lib/format'

import type { ContextCheckRow } from '../lib/context-check'
import {
  compareContextCheckChannels,
  contextCheckModelName,
  contextCheckResultLabels,
  groupContextCheckRows,
  matchesContextCheckResult,
  type ContextCheckResult,
} from '../lib/context-check-groups'
import { ContextCheckModels } from './context-check-models'

export function ContextCheckOverview(props: {
  rows: ContextCheckRow[]
  channelNames: ReadonlyMap<number, string>
  since: number
  retentionDays: number
}) {
  const [search, setSearch] = useState('')
  const [result, setResult] = useState<ContextCheckResult>('all')
  const [selectedId, setSelectedId] = useState<number>()
  const [drilled, setDrilled] = useState(false)
  const narrow = useMediaQuery('(max-width: 767px)')
  const focusAfterNavigation = useRef(false)
  const backButton = useRef<HTMLButtonElement>(null)
  const activeChannelButton = useRef<HTMLButtonElement>(null)
  const channels = useMemo(
    () => groupContextCheckRows(props.rows, props.channelNames),
    [props.rows, props.channelNames]
  )
  const term = search.trim().toLowerCase()
  const visible = useMemo(() => {
    if (!term && result === 'all') return channels

    const idTerm = term.replace(/^#/, '')
    return channels
      .flatMap((channel) => {
        const nameMatches = channel.name.toLowerCase().includes(term)
        const idMatches = term.startsWith('#')
          ? idTerm === String(channel.id)
          : idTerm.length > 0 && String(channel.id).includes(idTerm)
        const models = channel.models.filter(
          (model) =>
            (nameMatches ||
              idMatches ||
              contextCheckModelName(model.name).toLowerCase().includes(term)) &&
            matchesContextCheckResult(model, result)
        )
        return models.length > 0 ? [{ ...channel, models }] : []
      })
      .sort(compareContextCheckChannels)
  }, [channels, result, term])
  const active =
    visible.find((channel) => channel.id === selectedId) ?? visible[0]
  const showModels = !!active && (!narrow || drilled)
  const showChannels = !narrow || !showModels

  useEffect(() => {
    if (!focusAfterNavigation.current) return
    focusAfterNavigation.current = false
    if (showModels) backButton.current?.focus()
    else activeChannelButton.current?.focus()
  }, [showModels])

  return (
    <section aria-label='渠道检测汇总' className='space-y-3'>
      <div className='flex flex-wrap gap-2'>
        <Input
          type='search'
          placeholder='搜索渠道名称、ID 或实际模型'
          aria-label='搜索渠道名称、ID 或实际模型'
          value={search}
          onChange={(event) => {
            setSearch(event.target.value)
            setDrilled(false)
          }}
          className='min-w-0 flex-1 basis-52'
        />
        <NativeSelect
          aria-label='检测结果'
          value={result}
          onChange={(event) => {
            setResult(event.target.value as ContextCheckResult)
            setDrilled(false)
          }}
        >
          {Object.entries(contextCheckResultLabels).map(([value, label]) => (
            <NativeSelectOption key={value} value={value}>
              {label}
            </NativeSelectOption>
          ))}
        </NativeSelect>
      </div>

      {!active ? (
        <EmptyState
          bordered
          className='min-h-40'
          title={
            channels.length
              ? '没有匹配的渠道或模型'
              : '最近 24 小时内暂无检测样本'
          }
        />
      ) : (
        <div className='grid min-w-0 gap-3 md:grid-cols-[minmax(12rem,1fr)_minmax(0,3fr)]'>
          {showChannels && (
            <aside
              aria-label='已抽样渠道'
              className='bg-muted/35 min-w-0 self-start rounded-lg border p-2'
            >
              <h3 className='text-muted-foreground px-2 py-1 text-xs font-medium'>
                已抽样渠道 · {formatNumber(visible.length)}
              </h3>
              <ScrollArea className='md:[&_[data-slot=scroll-area-viewport]]:max-h-96'>
                <ul className='space-y-1 p-1'>
                  {visible.map((channel) => {
                    const selected = channel.id === active.id
                    const affected = channel.models.filter(
                      (model) =>
                        model.attribution_anomalies > 0 ||
                        model.estimate_anomalies > 0 ||
                        model.output_estimate_anomalies > 0
                    ).length
                    const unresolved = channel.models.some(
                      (model) =>
                        model.inconclusive > 0 || model.output_inconclusive > 0
                    )
                    let status = '样本未见异常'
                    if (affected > 0) {
                      status = `${formatNumber(affected)} 个模型有异常信号`
                    } else if (unresolved) {
                      status = '含无法判定样本'
                    }

                    return (
                      <li key={channel.id}>
                        <Button
                          ref={selected ? activeChannelButton : undefined}
                          aria-current={selected ? true : undefined}
                          variant={selected ? 'outline' : 'ghost'}
                          className='h-auto w-full flex-col items-start gap-1 p-2 text-left whitespace-normal'
                          onClick={() => {
                            focusAfterNavigation.current = narrow
                            setSelectedId(channel.id)
                            setDrilled(true)
                          }}
                        >
                          <span className='flex w-full flex-wrap items-baseline gap-x-2 font-semibold'>
                            <span className='[overflow-wrap:anywhere]'>
                              {channel.name}
                            </span>
                            <span className='text-muted-foreground font-mono text-xs font-normal'>
                              #{channel.id}
                            </span>
                          </span>
                          <span className='text-muted-foreground block text-xs font-normal'>
                            {formatNumber(channel.models.length)} 个模型 ·{' '}
                            {status}
                          </span>
                        </Button>
                      </li>
                    )
                  })}
                </ul>
              </ScrollArea>
            </aside>
          )}
          {showModels && (
            <section
              aria-label='所选渠道的模型'
              className='min-w-0 space-y-2 rounded-lg border p-3'
            >
              {narrow && (
                <Button
                  ref={backButton}
                  variant='ghost'
                  size='sm'
                  onClick={() => {
                    focusAfterNavigation.current = true
                    setDrilled(false)
                  }}
                >
                  <ArrowLeft data-icon='inline-start' aria-hidden='true' />{' '}
                  返回渠道
                </Button>
              )}
              <h3 className='flex flex-wrap items-baseline gap-x-2 font-semibold [overflow-wrap:anywhere]'>
                <span>{active.name}</span>
                <span className='text-muted-foreground font-mono text-xs font-normal'>
                  #{active.id}
                </span>
              </h3>
              <p className='text-muted-foreground text-xs'>
                {formatNumber(active.models.length)} 个模型 ·{' '}
                {formatNumber(
                  active.models.reduce(
                    (total, model) => total + model.checked,
                    0
                  )
                )}{' '}
                次抽检
              </p>
              <ContextCheckModels
                key={JSON.stringify([active.id, term, result])}
                models={active.models}
                result={result}
                since={props.since}
                retentionDays={props.retentionDays}
              />
            </section>
          )}
        </div>
      )}
    </section>
  )
}
