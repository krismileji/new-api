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
import { useContext } from 'react'
import { useTranslation } from 'react-i18next'

import { toIntlLocale } from '@/i18n/languages'
import { formatNumber } from '@/lib/format'

import { ApiKeyConcurrencyContext } from '../lib/concurrency-context'

export function ApiKeyConcurrencyCell(props: { id: number }) {
  const view = useContext(ApiKeyConcurrencyContext)
  const { i18n } = useTranslation()
  const count = view?.snapshot?.counts[String(props.id)]
  if (view?.unavailable) {
    return <span className='text-muted-foreground'>暂不可用</span>
  }
  if (view?.loading || count === undefined) {
    return <span className='text-muted-foreground'>—</span>
  }
  return (
    <span
      className='tabular-nums'
      title={
        view?.snapshot?.scope === 'instance'
          ? '当前实例的活跃请求数，点击刷新并发更新'
          : '所有实例的活跃请求数，点击刷新并发更新'
      }
    >
      {formatNumber(
        count,
        toIntlLocale(i18n.resolvedLanguage || i18n.language)
      )}
    </span>
  )
}
