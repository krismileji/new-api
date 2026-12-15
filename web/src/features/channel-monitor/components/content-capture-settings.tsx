import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useForm, useWatch } from 'react-hook-form'
import { toast } from 'sonner'
import type { z } from 'zod'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { formatTimestamp } from '@/lib/format'

import {
  contentCaptureQueryKey,
  contentCaptureSchema,
  saveContentCapture,
  type ContentCaptureConfig,
} from '../lib/content-capture'

type Values = z.infer<typeof contentCaptureSchema>

const fields = [
  ['limit', '保留最新记录条数', 1, 1000],
  ['max_body_kb', '每项保存上限（KB）', 1, 256],
] as const

export function ContentCaptureSettings(props: {
  config: ContentCaptureConfig
}) {
  const queryClient = useQueryClient()
  const [pendingValues, setPendingValues] = useState<Values | null>(null)
  const form = useForm<Values>({
    resolver: zodResolver(contentCaptureSchema),
    defaultValues: {
      limit: props.config.limit || 200,
      capture_raw: props.config.capture_raw === true,
      max_body_kb: props.config.max_body_kb || 64,
    },
  })
  const captureRaw = useWatch({ control: form.control, name: 'capture_raw' })
  const save = useMutation({
    mutationFn: saveContentCapture,
    onSuccess: async (value, variables) => {
      setPendingValues(null)
      await queryClient.cancelQueries({ queryKey: contentCaptureQueryKey })
      queryClient.setQueryData(contentCaptureQueryKey, value)
      if (!variables.enabled) toast.success('已关闭抓取并清空全部记录')
      else if (props.config.enabled) toast.success('抓取设置已更新')
      else toast.success('已开始抓取请求内容')
    },
  })
  const submit = (values: Values) => {
    if (props.config.enabled) {
      save.mutate({ enabled: true, ...values })
      return
    }
    setPendingValues(values)
  }
  return (
    <form onSubmit={form.handleSubmit(submit)}>
      <fieldset
        disabled={save.isPending}
        className='space-y-4 rounded-lg border p-4'
      >
        <legend className='px-1 font-medium'>临时请求内容抓取</legend>
        <p className='text-muted-foreground text-sm'>
          {props.config.enabled
            ? `抓取中：开始于 ${formatTimestamp(props.config.started_at)}，请在排查结束后手动关闭。`
            : '未开启。开启后提取本轮用户输入和模型回复，只保存在 Redis 中。'}
        </p>
        <p className='text-muted-foreground text-xs'>
          关闭抓取会清空全部记录并保留设置，重新开启后从零开始。抓取期间按条数和
          16 MiB 正文上限滚动保留，连续 24 小时无新记录后过期。
        </p>
        <div className='grid gap-3 sm:grid-cols-2'>
          {fields.map(([name, label, min, max]) => (
            <Field key={name}>
              <FieldLabel htmlFor={`content-capture-${name}`}>
                {label}
              </FieldLabel>
              <Input
                id={`content-capture-${name}`}
                type='number'
                min={min}
                max={max}
                step={1}
                aria-invalid={Boolean(form.formState.errors[name])}
                {...form.register(name, { valueAsNumber: true })}
              />
              {form.formState.errors[name] && (
                <p role='alert' className='text-destructive text-sm'>
                  {form.formState.errors[name]?.message}
                </p>
              )}
            </Field>
          ))}
        </div>
        <Field orientation='horizontal'>
          <Checkbox
            id='content-capture-raw'
            checked={captureRaw}
            onCheckedChange={(checked) => form.setValue('capture_raw', checked)}
            aria-describedby='content-capture-raw-description'
          />
          <div>
            <FieldLabel htmlFor='content-capture-raw'>
              同时保留原始报文
            </FieldLabel>
            <p
              id='content-capture-raw-description'
              className='text-muted-foreground text-xs'
            >
              保存限额内的原始请求和响应，可能包含系统提示词、工具参数和历史消息。
            </p>
          </div>
        </Field>
        <div className='flex flex-wrap gap-2'>
          <Button type='submit'>
            {props.config.enabled ? '更新设置' : '开始抓取'}
          </Button>
          {props.config.enabled && (
            <Button
              type='button'
              variant='outline'
              onClick={() => save.mutate({ enabled: false })}
            >
              关闭抓取
            </Button>
          )}
        </div>
      </fieldset>
      <ConfirmDialog
        open={pendingValues !== null}
        onOpenChange={(open) => {
          if (!open) setPendingValues(null)
        }}
        title='开始抓取请求内容'
        desc='抓取期间，用户输入、模型回复和选择保留的原始报文会明文保存在 Redis 中，仅 Root 可以查看。抓取会持续到手动关闭，请确认符合服务条款与隐私要求。'
        confirmText='开始抓取'
        cancelBtnText='取消'
        isLoading={save.isPending}
        handleConfirm={() => {
          if (pendingValues) save.mutate({ enabled: true, ...pendingValues })
        }}
      />
    </form>
  )
}
