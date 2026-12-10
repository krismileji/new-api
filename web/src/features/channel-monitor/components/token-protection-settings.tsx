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
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Controller, useFieldArray, useForm } from 'react-hook-form'
import { toast } from 'sonner'

import { EmptyState } from '@/components/empty-state'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { Switch } from '@/components/ui/switch'

import { handleChannelMonitorMutationError } from '../lib/error'
import {
  newTokenProtectionRule,
  saveTokenProtectionSettings,
  tokenProtectionFormSchema,
  tokenProtectionFormValues,
  tokenProtectionPayload,
  tokenProtectionQueryKey,
  type TokenProtectionForm,
  type TokenProtectionSettings as Settings,
} from '../lib/token-protection'
import { TokenProtectionRuleFields } from './token-protection-rule-fields'

export function TokenProtectionSettings(props: { settings: Settings }) {
  const queryClient = useQueryClient()
  const form = useForm<TokenProtectionForm>({
    resolver: zodResolver(tokenProtectionFormSchema),
    defaultValues: tokenProtectionFormValues(props.settings),
  })
  const rules = useFieldArray({ control: form.control, name: 'rules' })
  const save = useMutation({
    mutationFn: saveTokenProtectionSettings,
    onError: handleChannelMonitorMutationError,
    onSuccess: (settings) => {
      queryClient.setQueryData(
        [...tokenProtectionQueryKey, 'settings'],
        settings
      )
      toast.success('API Key 自动禁用规则已保存')
    },
  })
  return (
    <form
      onSubmit={form.handleSubmit((values) =>
        save.mutate(tokenProtectionPayload(values, props.settings.revision))
      )}
      className='flex min-h-0 flex-1 flex-col gap-4'
    >
      <fieldset
        disabled={save.isPending}
        className='flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto p-1'
      >
        <Controller
          control={form.control}
          name='enabled'
          render={({ field }) => (
            <Field
              orientation='horizontal'
              className='bg-muted/30 rounded-xl border p-4'
            >
              <div className='flex-1'>
                <div className='flex flex-wrap items-center gap-2'>
                  <FieldLabel htmlFor='token-protection-enabled'>
                    自动禁用用户 API Key
                  </FieldLabel>
                  <Badge variant={field.value ? 'default' : 'secondary'}>
                    {field.value ? '开启' : '关闭'}
                  </Badge>
                </div>
                <FieldDescription>
                  关闭后停止触发新禁用，已有禁用仍需管理员解除。
                </FieldDescription>
              </div>
              <Switch
                id='token-protection-enabled'
                checked={field.value}
                onCheckedChange={field.onChange}
              />
            </Field>
          )}
        />
        <div className='space-y-2 rounded-lg border p-3 text-sm'>
          <p className='font-medium'>禁用的是用户 API Key，不是上游渠道密钥</p>
          <p className='text-muted-foreground'>
            上游状态码与错误关键词同时满足时，按顺序采用首条命中规则；禁用该 Key
            在所有渠道的新请求，并通知取消它的在途请求。恢复使用需在「禁用记录」中解除。
          </p>
          <p className='text-muted-foreground text-xs'>
            已开始的流式响应会结束，无法更改已发出的 HTTP 状态码。
          </p>
        </div>
        {rules.fields.length === 0 && (
          <EmptyState
            title='尚未配置禁用规则'
            description='先添加上游状态码和错误关键词，再保存规则。仅开启开关不会触发禁用。'
            className='min-h-40'
          />
        )}
        {rules.fields.map((rule, index) => (
          <TokenProtectionRuleFields
            key={rule.id}
            form={form}
            index={index}
            count={rules.fields.length}
            onMove={(to) => rules.move(index, to)}
            onRemove={() => rules.remove(index)}
          />
        ))}
        <Button
          type='button'
          variant='outline'
          disabled={rules.fields.length >= 64}
          onClick={() => rules.append(newTokenProtectionRule())}
        >
          添加规则
        </Button>
      </fieldset>
      <div className='flex flex-wrap items-center justify-between gap-2 border-t pt-4'>
        <p className='text-muted-foreground text-xs' role='status'>
          {form.formState.isDirty ? '有未保存的更改，保存后生效' : '配置已保存'}
        </p>
        <Button type='submit' disabled={save.isPending}>
          {save.isPending ? '正在保存…' : '保存规则'}
        </Button>
      </div>
    </form>
  )
}
