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
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { SettingsSwitchField } from '@/features/system-settings/components/settings-form-layout'
import {
  getPolicyConfig,
  savePolicyConfig,
} from '@/features/system-settings/request-policies/api'

import { handleChannelMonitorMutationError } from '../lib/error'

export function ZeroOutputRetrySetting() {
  const queryClient = useQueryClient()
  const query = useQuery({
    queryKey: ['request-policy'],
    queryFn: getPolicyConfig,
  })
  const save = useMutation({
    mutationFn: (enabled: boolean) =>
      savePolicyConfig({ RetryZeroOutputEnabled: String(enabled) }),
    onSuccess: (data) => {
      queryClient.setQueryData(['request-policy'], data)
      toast.success('零输出重试设置已保存')
    },
    onError: handleChannelMonitorMutationError,
  })

  return (
    <div className='rounded-lg border p-4'>
      <SettingsSwitchField
        controlId='channel-monitor-zero-output-retry'
        label='输出为零时自动重试'
        description='全局生效，切换后立即保存。上游输出 Token 数为 0 时按重试预算和状态码规则重试（需包含 502），未上报用量按 0 处理。流式响应出现正文、思考、工具调用或拒答后立即转发，不再因最终用量为 0 重试；非流式响应仍仅按用量判断。重试次数和状态码在系统设置中配置。'
        checked={query.data?.options.RetryZeroOutputEnabled === 'true'}
        disabled={
          query.isPending || query.isFetching || query.isError || save.isPending
        }
        onCheckedChange={(enabled) => save.mutate(enabled)}
      />
      {query.isError && (
        <div role='alert' className='flex items-center gap-2 text-sm'>
          无法读取零输出重试设置
          <Button
            type='button'
            variant='outline'
            size='sm'
            onClick={() => void query.refetch()}
          >
            重新加载
          </Button>
        </div>
      )}
    </div>
  )
}
