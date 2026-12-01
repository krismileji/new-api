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
import { Reorder } from 'motion/react'
import { useState, type ReactNode } from 'react'
import { toast } from 'sonner'

import { AutoGroupOrderItem } from '@/components/auto-group-order-item'
import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import { Empty, EmptyHeader, EmptyTitle } from '@/components/ui/empty'
import { Spinner } from '@/components/ui/spinner'
import {
  getServerErrorMessage,
  requireServerSuccess,
} from '@/lib/server-error-message'

import { getApiKeyOrder, saveApiKeyOrder, type ApiKeyOrderItem } from '../api'

export function ApiKeyOrderDialog(props: {
  onClose: () => void
  onSaved: () => void
}) {
  const queryClient = useQueryClient()
  const [draft, setDraft] = useState<ApiKeyOrderItem[] | null>(null)
  const query = useQuery({
    queryKey: ['key-display-order'],
    queryFn: async ({ signal }) =>
      requireServerSuccess(await getApiKeyOrder(signal)),
    staleTime: 0,
    gcTime: 0,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
    retry: false,
    meta: { errorToast: false },
  })
  const items = draft ?? query.data?.data?.items ?? []
  const mutation = useMutation({
    mutationFn: async () =>
      requireServerSuccess(await saveApiKeyOrder(items.map((item) => item.id))),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['keys'] })
      toast.success('密钥自定义顺序已保存')
      props.onSaved()
    },
    onError: (error) =>
      toast.error(getServerErrorMessage(error, '保存密钥顺序失败')),
  })
  const moveItem = (index: number, direction: 'up' | 'down') => {
    const target = index + (direction === 'up' ? -1 : 1)
    if (target < 0 || target >= items.length) return
    const next = [...items]
    ;[next[index], next[target]] = [next[target], next[index]]
    setDraft(next)
  }
  let content: ReactNode
  if (query.isPending) {
    content = (
      <div role='status' className='flex items-center gap-2 p-4'>
        <Spinner />
        加载密钥中
      </div>
    )
  } else if (query.isError) {
    content = (
      <div role='alert' className='space-y-3 p-4'>
        <p>{getServerErrorMessage(query.error, '加载密钥顺序失败')}</p>
        <Button
          variant='outline'
          disabled={query.isFetching}
          onClick={() => {
            void query.refetch()
          }}
        >
          重试
        </Button>
      </div>
    )
  } else if (items.length === 0) {
    content = (
      <Empty>
        <EmptyHeader>
          <EmptyTitle>暂无可排序的密钥</EmptyTitle>
        </EmptyHeader>
      </Empty>
    )
  } else {
    content = (
      <>
        <Button
          variant='outline'
          size='sm'
          className='mb-3'
          disabled={mutation.isPending}
          onClick={() => setDraft([...items].sort((a, b) => b.id - a.id))}
        >
          按新建顺序重排
        </Button>
        <Reorder.Group
          layoutScroll
          axis='y'
          values={items.map((item) => String(item.id))}
          onReorder={(ids) => {
            if (mutation.isPending) return
            const byId = new Map(items.map((item) => [String(item.id), item]))
            const reordered = ids.flatMap((id) => {
              const item = byId.get(id)
              return item ? [item] : []
            })
            if (reordered.length === items.length) setDraft(reordered)
          }}
          aria-label='密钥自定义顺序'
          className='relative max-h-[50dvh] space-y-2 overflow-y-auto'
        >
          {items.map((item, index) => {
            const label = `${item.name || '未命名密钥'}（#${item.id}）`
            return (
              <AutoGroupOrderItem
                key={item.id}
                group={label}
                value={String(item.id)}
                index={index}
                count={items.length}
                disabled={mutation.isPending}
                onMove={moveItem}
                labels={{
                  drag: `拖动${label}排序`,
                  up: `上移${label}`,
                  down: `下移${label}`,
                }}
              />
            )
          })}
        </Reorder.Group>
      </>
    )
  }
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !mutation.isPending) props.onClose()
      }}
      title='自定义密钥顺序'
      description='拖动手柄或使用上下按钮调整全部密钥的顺序，保存后跨页面和设备生效。新建密钥排在已保存的顺序之后。'
      contentClassName='max-h-[85dvh]'
      showCloseButton={!mutation.isPending}
      footer={
        <>
          <Button
            variant='outline'
            disabled={mutation.isPending}
            onClick={props.onClose}
          >
            取消
          </Button>
          <Button
            disabled={
              query.isPending ||
              query.isError ||
              mutation.isPending ||
              !items.length
            }
            onClick={() => mutation.mutate()}
          >
            {mutation.isPending && <Spinner />}
            {mutation.isPending ? '保存中' : '保存顺序'}
          </Button>
        </>
      }
    >
      {content}
    </Dialog>
  )
}
