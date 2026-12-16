import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Controller, useForm } from 'react-hook-form'
import { toast } from 'sonner'

import { Dialog } from '@/components/dialog'
import { EmptyState } from '@/components/empty-state'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Field,
  FieldDescription,
  FieldError,
  FieldLabel,
  FieldLegend,
  FieldSet,
} from '@/components/ui/field'
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group'
import { Textarea } from '@/components/ui/textarea'
import { formatTimestamp } from '@/lib/format'
import { handleServerError } from '@/lib/handle-server-error'

import { CHANNEL_MONITOR_MANUAL_REFRESH_QUERY_OPTIONS } from '../lib/query-options'
import {
  getTokenProtectionCapture,
  saveTokenReview,
  tokenProtectionQueryKey,
  tokenReviewLabels,
  tokenReviewSchema,
  type TokenProtectionRecord,
  type TokenReview,
} from '../lib/token-protection'
import {
  CapturedBody,
  CapturedDialogue,
  CapturedRawBodies,
} from './content-capture-record-dialog'

export function TokenProtectionReviewDialog(props: {
  record: TokenProtectionRecord
  pending: boolean
  onClose: () => void
}) {
  const record = props.record
  const queryClient = useQueryClient()
  const capture = useQuery({
    ...CHANNEL_MONITOR_MANUAL_REFRESH_QUERY_OPTIONS,
    queryKey: [...tokenProtectionQueryKey, 'capture', record.id],
    queryFn: ({ signal }) => getTokenProtectionCapture(record.id, signal),
    meta: { errorToast: false },
  })
  const data = capture.data
  const form = useForm<TokenReview>({
    resolver: zodResolver(tokenReviewSchema),
    defaultValues: {
      review_status: record.review_status || 'pending',
      review_note: record.review_note || '',
    },
  })
  const save = useMutation({
    mutationFn: (values: TokenReview) => saveTokenReview(record, values),
    gcTime: 0,
    onError: (error) => handleServerError(error, '人工判定保存失败'),
    onSuccess: () => {
      void queryClient.invalidateQueries({
        queryKey: [...tokenProtectionQueryKey, 'records'],
      })
      toast.success('人工判定已保存')
      props.onClose()
    },
  })
  const disabled = props.pending || save.isPending
  const noteError = form.formState.errors.review_note
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !save.isPending) props.onClose()
      }}
      title='触发请求'
      description={`API Key #${record.token_id} · 渠道 #${record.channel_id} · ${formatTimestamp(record.created_at)}`}
      contentClassName='sm:max-w-5xl'
      contentHeight='min(48rem, calc(100dvh - 8rem))'
      bodyClassName='flex flex-col gap-4'
    >
      <div className='flex flex-wrap gap-x-4 gap-y-1 text-sm break-all'>
        {record.request_id && <span>请求 ID {record.request_id}</span>}
        {data?.model && <span>模型 {data.model}</span>}
        {data?.is_stream && <Badge variant='secondary'>流式</Badge>}
        {!!data?.expires_at && (
          <span className='text-muted-foreground'>
            正文于 {formatTimestamp(data.expires_at)} 过期
          </span>
        )}
      </div>
      {capture.isPending && <LoadingState message='正在加载请求正文…' />}
      {capture.isError && (
        <ErrorState
          className='min-h-32'
          title='请求正文加载失败'
          description='请重试或检查 Redis 是否可用。仍可根据禁用记录审核。'
          onRetry={() => void capture.refetch()}
        />
      )}
      {capture.isSuccess && !data && (
        <EmptyState
          className='min-h-32'
          title='暂无请求正文'
          description='正文可能正在保存、已过期或未抓取。仍可根据禁用记录审核。'
          action={
            <Button
              variant='outline'
              size='sm'
              onClick={() => void capture.refetch()}
            >
              重新加载
            </Button>
          }
        />
      )}
      {data && (
        <CapturedDialogue
          record={data}
          hideResponseSize
          emptyInput='未捕获用户输入'
          emptyOutput='未捕获模型回复'
        />
      )}
      <div className='flex flex-wrap items-center gap-2 text-sm break-all'>
        <span>命中规则 {record.rule_name}</span>
        {[...new Set(data?.matched_keywords)].map((word) => (
          <Badge
            key={word}
            render={<mark />}
            variant='destructive'
            className='h-auto max-w-full whitespace-pre-wrap'
          >
            {word}
          </Badge>
        ))}
      </div>
      <CapturedBody
        label={`${data?.upstream_error ? '上游错误' : '上游错误摘要'} · HTTP ${record.upstream_status}`}
        body={data?.upstream_error || record.error_summary}
        truncated={data?.upstream_error_truncated}
        emptyText='此历史记录未保存触发错误摘要'
      />
      {data && <CapturedRawBodies record={data} responseLabel='原始上游错误' />}
      <form onSubmit={form.handleSubmit((values) => save.mutate(values))}>
        <FieldSet disabled={disabled} className='rounded-lg border p-4'>
          <FieldLegend>人工判定</FieldLegend>
          <FieldDescription>
            {props.pending
              ? '禁用记录正在保存，完成后才可审核。'
              : '保存判定不会改变 API Key 的禁用状态。'}
          </FieldDescription>
          <Controller
            control={form.control}
            name='review_status'
            render={({ field }) => (
              <RadioGroup
                aria-label='人工判定'
                className='flex flex-wrap gap-x-5 gap-y-3'
                value={field.value}
                onValueChange={field.onChange}
                disabled={disabled}
              >
                {Object.entries(tokenReviewLabels).map(([status, label]) => (
                  <Field
                    key={status}
                    orientation='horizontal'
                    className='w-auto'
                  >
                    <RadioGroupItem id={`review-${status}`} value={status} />
                    <FieldLabel htmlFor={`review-${status}`}>
                      {label}
                    </FieldLabel>
                  </Field>
                ))}
              </RadioGroup>
            )}
          />
          <Field data-invalid={!!noteError}>
            <FieldLabel htmlFor='token-review-note'>审核备注</FieldLabel>
            <Textarea
              id='token-review-note'
              aria-invalid={!!noteError}
              placeholder='最多 500 个字符，请勿填入请求正文或密钥'
              {...form.register('review_note')}
            />
            <FieldError>{noteError?.message}</FieldError>
          </Field>
          <div className='flex flex-wrap items-center gap-2'>
            {!!record.reviewed_at && (
              <span className='text-muted-foreground text-xs'>
                管理员 #{record.reviewed_by} 于{' '}
                {formatTimestamp(record.reviewed_at)} 审核
              </span>
            )}
            <Button type='submit' className='ml-auto' disabled={disabled}>
              {save.isPending ? '正在保存…' : '保存判定'}
            </Button>
          </div>
        </FieldSet>
      </form>
    </Dialog>
  )
}
