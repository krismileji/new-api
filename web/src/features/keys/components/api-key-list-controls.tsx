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
import { RefreshCw } from 'lucide-react'

import { Button } from '@/components/ui/button'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'

import type { ApiKeySortBy } from '../types'

const SORT_OPTIONS: { value: ApiKeySortBy; label: string }[] = [
  { value: 'custom', label: '自定义顺序' },
  { value: 'id', label: '默认顺序' },
  { value: 'name', label: '按名称' },
  { value: 'status', label: '按状态' },
  { value: 'created_time', label: '按创建时间' },
  { value: 'accessed_time', label: '按最近使用时间' },
  { value: 'expired_time', label: '按过期时间' },
]

export function ApiKeyListControls(props: {
  sortBy: ApiKeySortBy
  descending: boolean
  onSort: (by: ApiKeySortBy, descending: boolean) => void
  refreshing: boolean
  disabled: boolean
  onRefresh: () => void
  onEditOrder: () => void
}) {
  return (
    <>
      <Select
        value={props.sortBy}
        items={SORT_OPTIONS}
        onValueChange={(value) => {
          if (value) props.onSort(value, props.descending)
        }}
      >
        <SelectTrigger aria-label='排序字段'>
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {SORT_OPTIONS.map((option) => (
            <SelectItem key={option.value} value={option.value}>
              {option.label}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      <Select
        disabled={props.sortBy === 'custom'}
        value={props.descending ? 'desc' : 'asc'}
        items={[
          { value: 'desc', label: '降序' },
          { value: 'asc', label: '升序' },
        ]}
        onValueChange={(value) => {
          if (value) props.onSort(props.sortBy, value === 'desc')
        }}
      >
        <SelectTrigger aria-label='排序方向'>
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value='desc'>降序</SelectItem>
          <SelectItem value='asc'>升序</SelectItem>
        </SelectContent>
      </Select>
      <Button variant='outline' size='sm' onClick={props.onEditOrder}>
        自定义排序
      </Button>
      <Button
        variant='outline'
        size='sm'
        disabled={props.refreshing || props.disabled}
        onClick={props.onRefresh}
      >
        <RefreshCw
          className={props.refreshing ? 'size-4 animate-spin' : 'size-4'}
        />
        {props.refreshing ? '刷新中' : '刷新并发'}
      </Button>
    </>
  )
}
