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
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { ExternalLink } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { CopyButton } from '@/components/copy-button'
import { EmptyState } from '@/components/empty-state'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button, buttonVariants } from '@/components/ui/button'
import { formatNumber, formatTimestamp } from '@/lib/format'

import { handleChannelMonitorMutationError } from '../lib/error'
import {
  getTokenProtectionRecords,
  releaseTokenProtection,
  tokenProtectionQueryKey,
  tokenReviewLabels,
  type TokenProtectionRecord,
} from '../lib/token-protection'
import { TokenProtectionReviewDialog } from './token-protection-review-dialog'

export function TokenProtectionRecords() {
  const [page, setPage] = useState(1)
  const [releasing, setReleasing] = useState<TokenProtectionRecord | null>(null)
  const [reviewing, setReviewing] = useState<TokenProtectionRecord | null>(null)
  const queryClient = useQueryClient()
  const query = useQuery({
    queryKey: [...tokenProtectionQueryKey, 'records', page],
    queryFn: () => getTokenProtectionRecords(page),
    refetchInterval: 5000,
  })
  const release = useMutation({
    mutationFn: releaseTokenProtection,
    onError: handleChannelMonitorMutationError,
    onSuccess: () => {
      setReleasing(null)
      void queryClient.invalidateQueries({
        queryKey: [...tokenProtectionQueryKey, 'records'],
      })
      toast.success('已解除自动禁用')
    },
  })
  const pendingIds = new Set(query.data?.pending.map((record) => record.id))
  const records = [
    ...(query.data?.pending ?? []),
    ...(query.data?.records.filter((record) => !pendingIds.has(record.id)) ??
      []),
  ]
  const unreleasedCount = records.filter((record) => !record.released_at).length
  return (
    <div className='flex min-h-0 flex-1 flex-col gap-4'>
      <div className='flex flex-wrap items-center justify-between gap-3'>
        <div className='space-y-1'>
          <p className='text-sm font-medium'>
            禁用历史 {formatNumber(query.data?.total ?? 0)} 条
            {query.data && (
              <span className='text-muted-foreground ml-3 font-normal'>
                当前列表未解除 {formatNumber(unreleasedCount)} 条
              </span>
            )}
          </p>
          <p className='text-muted-foreground text-xs'>
            仅管理员可解除；过期或额度不足的 Key 仍无法使用。
          </p>
        </div>
        <Button
          variant='outline'
          disabled={query.isFetching}
          onClick={() => void query.refetch()}
        >
          刷新记录
        </Button>
      </div>
      <div className='flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto p-1'>
        {query.isPending && <LoadingState message='正在加载禁用记录…' />}
        {query.isError && (
          <ErrorState
            title='禁用记录加载失败'
            description='请重试以获取最新禁用状态。'
            onRetry={() => void query.refetch()}
          />
        )}
        {query.isSuccess && records.length === 0 && (
          <EmptyState
            title='暂无自动禁用记录'
            description='上游错误命中已启用的规则后，会在这里显示触发原因和请求信息。'
          />
        )}
        {records.map((record) => (
          <article
            key={record.id}
            aria-label={`API Key ${record.token_id} 禁用记录`}
            className='bg-card flex flex-col gap-4 rounded-xl border p-4'
          >
            <div className='flex flex-wrap items-center justify-between gap-2'>
              <div className='min-w-0 space-y-1'>
                <div className='flex flex-wrap items-center gap-2'>
                  <h3 className='font-semibold break-all'>
                    {record.token_name || '未命名 Key'}
                  </h3>
                  <span className='text-muted-foreground text-sm'>
                    #{record.token_id}
                  </span>
                  <Badge
                    variant={record.released_at ? 'secondary' : 'destructive'}
                  >
                    {record.released_at ? '已解除' : '已禁用'}
                  </Badge>
                  <Badge variant='outline'>
                    {tokenReviewLabels[record.review_status || 'pending']}
                  </Badge>
                </div>
                <p className='text-muted-foreground text-xs'>
                  触发时间 {formatTimestamp(record.created_at)}
                </p>
              </div>
              <div className='flex flex-wrap items-center gap-2'>
                <Button size='sm' onClick={() => setReviewing(record)}>
                  查看触发请求
                </Button>
                {!record.released_at && (
                  <Button
                    variant='outline'
                    size='sm'
                    disabled={pendingIds.has(record.id) || release.isPending}
                    onClick={() => setReleasing(record)}
                  >
                    解除禁用
                  </Button>
                )}
              </div>
            </div>
            {pendingIds.has(record.id) && (
              <Alert variant='destructive'>
                <AlertDescription>
                  {record.persistence_error || '本机已拦截，禁用记录正在保存。'}
                </AlertDescription>
              </Alert>
            )}
            <section className='border-destructive/20 bg-destructive/5 space-y-2 rounded-lg border p-3'>
              <div className='flex flex-wrap items-center justify-between gap-2 text-sm'>
                <h4 className='font-medium'>触发原因</h4>
                <span className='text-muted-foreground'>
                  上游 HTTP {record.upstream_status}
                </span>
              </div>
              <p className='text-sm break-words'>
                命中规则：{record.rule_name}
              </p>
              <pre className='bg-background/80 max-h-40 overflow-auto rounded-md border p-2 font-mono text-xs break-all whitespace-pre-wrap'>
                {record.error_summary || '此历史记录未保存触发错误摘要'}
              </pre>
            </section>
            <dl className='grid grid-cols-2 gap-3 text-sm sm:grid-cols-3'>
              <div className='space-y-1'>
                <dt className='text-muted-foreground text-xs'>所属用户</dt>
                <dd>#{record.user_id}</dd>
              </div>
              <div className='space-y-1'>
                <dt className='text-muted-foreground text-xs'>触发渠道</dt>
                <dd>#{record.channel_id}</dd>
              </div>
              <div className='space-y-1'>
                <dt className='text-muted-foreground text-xs'>已通知取消</dt>
                <dd>{formatNumber(record.canceled_requests)} 个在途请求</dd>
              </div>
            </dl>
            <section className='bg-muted/30 space-y-2 rounded-lg border p-3'>
              <div className='flex flex-wrap items-center justify-between gap-2'>
                <h4 className='text-sm font-medium'>请求追踪</h4>
                {record.request_id && (
                  <div className='flex flex-wrap items-center gap-2'>
                    <CopyButton
                      value={record.request_id}
                      variant='outline'
                      size='sm'
                      aria-label='复制请求 ID'
                    >
                      复制 ID
                    </CopyButton>
                    <Link
                      className={buttonVariants({
                        variant: 'outline',
                        size: 'sm',
                      })}
                      to='/usage-logs/$section'
                      params={{ section: 'common' }}
                      search={{
                        requestId: record.request_id,
                        startTime: Math.max(
                          1,
                          (record.created_at - 3600) * 1000
                        ),
                      }}
                      target='_blank'
                      rel='noopener noreferrer'
                    >
                      查看使用日志
                      <ExternalLink aria-hidden='true' />
                    </Link>
                  </div>
                )}
              </div>
              <code className='block text-xs break-all'>
                {record.request_id || '此历史记录未保存请求 ID'}
              </code>
              <p className='text-muted-foreground text-xs'>
                历史日志若已清理或当时未记录，可查看上方保存的触发错误摘要。
              </p>
            </section>
            <div className='space-y-1 text-sm'>
              <p className='text-muted-foreground text-xs'>
                客户端收到的错误 · HTTP {record.response_status}
              </p>
              <p className='break-words whitespace-pre-wrap'>
                {record.response_message}
              </p>
            </div>
            {!!record.released_at && (
              <p className='text-muted-foreground border-t pt-3 text-xs'>
                管理员 #{record.released_by} 于{' '}
                {formatTimestamp(record.released_at)} 解除
              </p>
            )}
          </article>
        ))}
      </div>
      <div className='flex flex-wrap items-center justify-end gap-3 border-t pt-3'>
        <span className='text-muted-foreground text-sm'>
          第 {formatNumber(page)} 页 · 共 {formatNumber(query.data?.total ?? 0)}{' '}
          条
        </span>
        <Button
          variant='outline'
          disabled={page <= 1 || query.isFetching}
          onClick={() => setPage((value) => value - 1)}
        >
          上一页
        </Button>
        <Button
          variant='outline'
          disabled={
            !query.data || page * 20 >= query.data.total || query.isFetching
          }
          onClick={() => setPage((value) => value + 1)}
        >
          下一页
        </Button>
      </div>
      {reviewing && (
        <TokenProtectionReviewDialog
          record={reviewing}
          pending={pendingIds.has(reviewing.id)}
          onClose={() => setReviewing(null)}
        />
      )}
      <ConfirmDialog
        open={releasing !== null}
        onOpenChange={(open) => {
          if (!open && !release.isPending) setReleasing(null)
        }}
        title='解除 API Key 自动禁用'
        desc={`解除后，${releasing?.token_name || '该 Key'} 的新请求可以重新通过此项检查；已中断的请求不会恢复。`}
        confirmText='解除禁用'
        isLoading={release.isPending}
        handleConfirm={() => {
          if (releasing) release.mutate(releasing.id)
        }}
      />
    </div>
  )
}
