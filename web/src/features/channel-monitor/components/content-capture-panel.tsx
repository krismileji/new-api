import { useQuery } from '@tanstack/react-query'
import {
  getCoreRowModel,
  getPaginationRowModel,
  useReactTable,
  type ColumnDef,
} from '@tanstack/react-table'
import { useMemo, useState } from 'react'

import { DataTablePagination, DataTableView } from '@/components/data-table'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { formatNumber, formatTimestamp } from '@/lib/format'

import {
  contentCaptureQueryKey,
  getContentCapture,
  type ContentCaptureSummary,
} from '../lib/content-capture'
import { ContentCaptureRecordDialog } from './content-capture-record-dialog'
import { ContentCaptureSettings } from './content-capture-settings'

type UserTotal = {
  user_id: number
  username: string
  count: number
  tokens: number
  models: number
}

const ALL_FILTER_VALUE = 'all'
const UNKNOWN_MODEL_FILTER_VALUE = '__unknown_model__'

function summarizeUsers(items: ContentCaptureSummary[]): UserTotal[] {
  const users = new Map<
    number,
    UserTotal & { tokenIds: Set<number>; modelNames: Set<string> }
  >()
  for (const item of items) {
    const user = users.get(item.user_id) ?? {
      user_id: item.user_id,
      username: item.username,
      count: 0,
      tokens: 0,
      models: 0,
      tokenIds: new Set<number>(),
      modelNames: new Set<string>(),
    }
    user.count += 1
    user.tokenIds.add(item.token_id)
    user.modelNames.add(item.model)
    users.set(item.user_id, user)
  }
  return [...users.values()]
    .map((user) => ({
      user_id: user.user_id,
      username: user.username,
      count: user.count,
      tokens: user.tokenIds.size,
      models: user.modelNames.size,
    }))
    .sort((a, b) => b.count - a.count)
}

function matchesSearch(item: ContentCaptureSummary, search: string): boolean {
  if (!search) return true
  return [
    item.username,
    String(item.user_id),
    item.token_name,
    String(item.token_id),
    item.model,
    item.ip,
    item.request_preview,
  ].some((value) => value.toLowerCase().includes(search))
}

export function ContentCapturePanel() {
  const [dialogueOnly, setDialogueOnly] = useState(true)
  const [search, setSearch] = useState('')
  const [channelFilter, setChannelFilter] = useState(ALL_FILTER_VALUE)
  const [userFilter, setUserFilter] = useState(ALL_FILTER_VALUE)
  const [modelFilter, setModelFilter] = useState(ALL_FILTER_VALUE)
  const [tokenFilter, setTokenFilter] = useState(ALL_FILTER_VALUE)
  const [selected, setSelected] = useState<string | null>(null)
  const capture = useQuery({
    queryKey: contentCaptureQueryKey,
    gcTime: 0,
    queryFn: ({ signal }) => getContentCapture(signal),
    refetchInterval: (query) =>
      query.state.data?.config.enabled && !selected ? 5000 : false,
  })
  const items = useMemo(() => {
    const records = capture.data?.items ?? []
    return dialogueOnly
      ? records.filter((record) => record.has_dialogue)
      : records
  }, [capture.data, dialogueOnly])
  const keyword = search.trim().toLowerCase()
  const channels = useMemo(() => {
    const counts = new Map<number, number>()
    for (const item of items) {
      counts.set(item.channel_id, (counts.get(item.channel_id) ?? 0) + 1)
    }
    return [...counts.entries()]
      .sort(([left], [right]) => left - right)
      .map(([id, count]) => ({
        id,
        count,
        label: id > 0 ? `渠道 #${id}` : '未识别渠道',
      }))
  }, [items])
  const users = useMemo(() => summarizeUsers(items), [items])
  const userOptions = useMemo(
    () =>
      users.map((user) => ({
        id: user.user_id,
        count: user.count,
        label: `${user.username || '未命名用户'}（#${user.user_id}）`,
      })),
    [users]
  )
  const models = useMemo(() => {
    const counts = new Map<string, number>()
    for (const item of items) {
      const model = item.model || UNKNOWN_MODEL_FILTER_VALUE
      counts.set(model, (counts.get(model) ?? 0) + 1)
    }
    return [...counts.entries()]
      .sort(([left], [right]) => left.localeCompare(right))
      .map(([model, count]) => ({
        value: model,
        count,
        label: model === UNKNOWN_MODEL_FILTER_VALUE ? '未识别模型' : model,
      }))
  }, [items])
  const tokens = useMemo(() => {
    const counts = new Map<number, { name: string; count: number }>()
    for (const item of items) {
      const token = counts.get(item.token_id) ?? {
        name: item.token_name,
        count: 0,
      }
      token.count += 1
      counts.set(item.token_id, token)
    }
    return [...counts.entries()]
      .sort(([left], [right]) => left - right)
      .map(([id, token]) => ({
        id,
        count: token.count,
        label: `${token.name || '未命名 API Key'}（#${id}）`,
      }))
  }, [items])
  const rows = useMemo(
    () =>
      items.filter(
        (item) =>
          matchesSearch(item, keyword) &&
          (channelFilter === ALL_FILTER_VALUE ||
            String(item.channel_id) === channelFilter) &&
          (userFilter === ALL_FILTER_VALUE ||
            String(item.user_id) === userFilter) &&
          (modelFilter === ALL_FILTER_VALUE ||
            (item.model || UNKNOWN_MODEL_FILTER_VALUE) === modelFilter) &&
          (tokenFilter === ALL_FILTER_VALUE ||
            String(item.token_id) === tokenFilter)
      ),
    [items, keyword, channelFilter, userFilter, modelFilter, tokenFilter]
  )
  const overview = useMemo(
    () => ({
      records: items.length,
      users: users.length,
      models: new Set(items.map((item) => item.model).filter(Boolean)).size,
      streams: items.filter((item) => item.is_stream).length,
      failures: items.filter((item) => item.status_code >= 400).length,
    }),
    [items, users.length]
  )
  const columns = useMemo<ColumnDef<ContentCaptureSummary>[]>(
    () => [
      {
        id: 'time',
        header: '时间',
        cell: ({ row }) => formatTimestamp(row.original.created_at),
      },
      {
        id: 'user',
        header: '用户 / API Key',
        cell: ({ row }) => (
          <span className='break-all'>
            {row.original.username || '-'}（#{row.original.user_id}）
            <br />
            <span className='text-muted-foreground text-xs'>
              {row.original.token_name || '-'}（#{row.original.token_id}）
            </span>
          </span>
        ),
      },
      {
        id: 'model',
        header: '模型 / 接口',
        cell: ({ row }) => (
          <div className='space-y-1'>
            <div className='break-all'>{row.original.model || '-'}</div>
            <div className='text-muted-foreground text-xs break-all'>
              {row.original.path || '-'}
            </div>
          </div>
        ),
      },
      {
        id: 'status',
        header: '状态',
        cell: ({ row }) => (
          <div className='flex flex-wrap gap-1'>
            <Badge
              variant={
                row.original.status_code >= 400 ? 'destructive' : 'secondary'
              }
            >
              HTTP {row.original.status_code || '-'}
            </Badge>
            {row.original.is_stream && <Badge variant='outline'>流式</Badge>}
          </div>
        ),
      },
      {
        id: 'duration',
        header: '耗时',
        cell: ({ row }) => `${formatNumber(row.original.duration_ms)} ms`,
      },
      {
        id: 'preview',
        header: '输入预览',
        cell: ({ row }) => (
          <span className='line-clamp-2 max-w-96 text-xs break-all'>
            {row.original.request_preview}
          </span>
        ),
      },
      {
        id: 'actions',
        header: '操作',
        cell: ({ row }) => (
          <Button
            variant='link'
            onClick={() => setSelected(row.original.id)}
            aria-label={`查看请求 ${row.original.id}`}
          >
            查看
          </Button>
        ),
      },
    ],
    []
  )
  const table = useReactTable({
    data: rows,
    columns,
    getCoreRowModel: getCoreRowModel(),
    getPaginationRowModel: getPaginationRowModel(),
    initialState: { pagination: { pageIndex: 0, pageSize: 20 } },
    autoResetPageIndex: false,
  })

  if (capture.isPending) return <LoadingState message='正在加载抓取状态…' />
  if (capture.isError || !capture.data) {
    return (
      <ErrorState
        title='抓取状态加载失败'
        description='该功能需要启用 Redis。'
        onRetry={() => void capture.refetch()}
      />
    )
  }
  const total = capture.data.items.length
  let emptyDescription = capture.data.config.enabled
    ? '新的中继请求完成后会出现在这里。'
    : '开启抓取后开始记录。'
  if (total > 0) {
    emptyDescription =
      dialogueOnly && !items.length
        ? '当前没有完整对话，可切换到“全部记录”查看其他请求。'
        : '请调整筛选条件。'
  }
  return (
    <div className='space-y-4'>
      <ContentCaptureSettings
        key={JSON.stringify(capture.data.config)}
        config={capture.data.config}
      />
      <div className='flex flex-wrap items-center gap-2'>
        <NativeSelect
          aria-label='抓取内容'
          value={dialogueOnly ? 'dialogue' : 'all'}
          onChange={(event) => {
            setDialogueOnly(event.target.value === 'dialogue')
            setChannelFilter(ALL_FILTER_VALUE)
            setUserFilter(ALL_FILTER_VALUE)
            setModelFilter(ALL_FILTER_VALUE)
            setTokenFilter(ALL_FILTER_VALUE)
            table.setPageIndex(0)
          }}
        >
          <NativeSelectOption value='dialogue'>仅完整对话</NativeSelectOption>
          <NativeSelectOption value='all'>全部记录</NativeSelectOption>
        </NativeSelect>
        <span className='text-muted-foreground text-xs'>
          {formatNumber(items.length)} / {formatNumber(total)} 条
          {dialogueOnly && ' · 仅显示已提取输入和回复、文本未截断的成功请求'}
        </span>
      </div>
      <dl
        aria-label='抓取数据概览'
        className='grid grid-cols-2 gap-2 sm:grid-cols-3'
      >
        {(
          [
            ['当前记录', overview.records],
            ['涉及用户', overview.users],
            ['涉及模型', overview.models],
            ['流式请求', overview.streams],
            ['失败请求', overview.failures],
            ['本机跳过抓取', capture.data.skipped_count ?? 0],
          ] as const
        ).map(([label, value]) => (
          <div key={label} className='bg-muted/30 rounded-lg border px-3 py-2'>
            <dt className='text-muted-foreground text-xs'>{label}</dt>
            <dd className='mt-1 font-semibold tabular-nums'>
              {formatNumber(value)}
            </dd>
          </div>
        ))}
      </dl>
      <p className='text-muted-foreground text-xs'>
        当前进程启动以来累计，服务重启后清零，其他实例的跳过数量不包含在内。该计数只影响抓取完整性，不影响用户请求。
      </p>
      {users.length > 0 && (
        <section className='space-y-2'>
          <h3 className='font-medium'>按用户汇总</h3>
          <div className='flex flex-wrap gap-2'>
            {users.slice(0, 20).map((user) => (
              <Button
                key={user.user_id}
                variant='outline'
                size='sm'
                onClick={() => {
                  setUserFilter(String(user.user_id))
                  table.setPageIndex(0)
                }}
              >
                {user.username || '-'}（#{user.user_id}）
                {formatNumber(user.count)} 条 · {user.tokens} Key ·{' '}
                {user.models} 模型
              </Button>
            ))}
          </div>
        </section>
      )}
      <div className='flex flex-wrap items-end gap-3'>
        <label className='min-w-56 flex-1 space-y-1 text-sm'>
          筛选
          <Input
            aria-label='筛选抓取记录'
            placeholder='用户、Key、模型、IP 或请求内容'
            value={search}
            maxLength={255}
            className='w-80'
            onChange={(event) => {
              setSearch(event.target.value)
              table.setPageIndex(0)
            }}
          />
        </label>
        <label className='space-y-1 text-sm'>
          渠道
          <NativeSelect
            aria-label='按渠道筛选'
            value={channelFilter}
            onChange={(event) => {
              setChannelFilter(event.target.value)
              table.setPageIndex(0)
            }}
            className='min-w-32'
          >
            <NativeSelectOption value={ALL_FILTER_VALUE}>
              全部渠道
            </NativeSelectOption>
            {channels.map((channel) => (
              <NativeSelectOption key={channel.id} value={String(channel.id)}>
                {channel.label}（{formatNumber(channel.count)}）
              </NativeSelectOption>
            ))}
          </NativeSelect>
        </label>
        <label className='space-y-1 text-sm'>
          用户
          <NativeSelect
            aria-label='按用户筛选'
            value={userFilter}
            onChange={(event) => {
              setUserFilter(event.target.value)
              table.setPageIndex(0)
            }}
            className='min-w-36'
          >
            <NativeSelectOption value={ALL_FILTER_VALUE}>
              全部用户
            </NativeSelectOption>
            {userOptions.map((user) => (
              <NativeSelectOption key={user.id} value={String(user.id)}>
                {user.label}（{formatNumber(user.count)}）
              </NativeSelectOption>
            ))}
          </NativeSelect>
        </label>
        <label className='space-y-1 text-sm'>
          模型
          <NativeSelect
            aria-label='按模型筛选'
            value={modelFilter}
            onChange={(event) => {
              setModelFilter(event.target.value)
              table.setPageIndex(0)
            }}
            className='min-w-36'
          >
            <NativeSelectOption value={ALL_FILTER_VALUE}>
              全部模型
            </NativeSelectOption>
            {models.map((model) => (
              <NativeSelectOption key={model.value} value={model.value}>
                {model.label}（{formatNumber(model.count)}）
              </NativeSelectOption>
            ))}
          </NativeSelect>
        </label>
        <label className='space-y-1 text-sm'>
          API Key
          <NativeSelect
            aria-label='按 API Key 筛选'
            value={tokenFilter}
            onChange={(event) => {
              setTokenFilter(event.target.value)
              table.setPageIndex(0)
            }}
            className='min-w-40'
          >
            <NativeSelectOption value={ALL_FILTER_VALUE}>
              全部 API Key
            </NativeSelectOption>
            {tokens.map((token) => (
              <NativeSelectOption key={token.id} value={String(token.id)}>
                {token.label}（{formatNumber(token.count)}）
              </NativeSelectOption>
            ))}
          </NativeSelect>
        </label>
        <Button
          variant='outline'
          disabled={capture.isFetching}
          onClick={() => void capture.refetch()}
        >
          刷新记录
        </Button>
        <span className='text-muted-foreground text-sm'>
          共 {formatNumber(rows.length)} / {formatNumber(items.length)} 条
        </span>
      </div>
      <DataTableView
        table={table}
        isLoading={false}
        tableContainerClassName='overflow-x-auto'
        tableClassName='min-w-[64rem]'
        emptyTitle={total ? '暂无匹配记录' : '暂无抓取记录'}
        emptyDescription={emptyDescription}
      />
      <DataTablePagination table={table} compact />
      {selected && (
        <ContentCaptureRecordDialog
          id={selected}
          onClose={() => setSelected(null)}
        />
      )}
    </div>
  )
}
