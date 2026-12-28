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
import type {
  ChannelMonitorSmartScheduleFixedOrder,
  ChannelMonitorSmartScheduleRoute,
} from '../types'

function channelLabel(route: ChannelMonitorSmartScheduleRoute): string {
  if (route.logical_channel_id) return `逻辑组 #${route.logical_channel_id}`
  return `${route.channel_name}（ID ${route.channel_id}）`
}

export function ChannelMonitorSmartScheduleFixedOrderSummary(props: {
  routes: readonly ChannelMonitorSmartScheduleRoute[]
  config?: ChannelMonitorSmartScheduleFixedOrder
}) {
  const routes = props.routes
  const config = props.config
  // A logical group takes one position, even when some members are cooling down.
  const preferred =
    routes.find(
      (route) => route.fixed_order?.rank === 1 && route.fixed_order.eligible
    ) ?? routes.find((route) => route.fixed_order?.rank === 1)
  const serving = routes.filter((route) => route.fixed_order?.active)
  const active = serving[0]
  const activeLabels = [...new Set(serving.map(channelLabel))].join('、')
  const next = routes.find((route) => route.fixed_order?.next)
  let nextLabel = '无可用备用渠道'
  if (next) {
    nextLabel = channelLabel(next)
  } else if (
    routes.some(
      (route) =>
        route.fixed_order?.rank === 0 &&
        route.fixed_order.eligible &&
        !route.fixed_order.active
    )
  ) {
    nextLabel = '名单外自动兜底'
  }
  const preferredId = config?.channel_ids?.[0]
  let preferredLabel = preferredId
    ? `渠道 ID ${preferredId}（无对应路由）`
    : '无'
  if (preferred) preferredLabel = channelLabel(preferred)
  const recovery =
    config?.auto_failback === false
      ? '已关闭，当前渠道可用时继续使用'
      : '高优先级渠道恢复后，新会话立即回切'
  return (
    <div
      className='bg-muted/10 border-b px-4 py-3 text-xs'
      aria-label='调度池决策结果'
    >
      <dl className='grid gap-x-5 gap-y-3 sm:grid-cols-2 lg:grid-cols-4'>
        {[
          ['配置首选', preferredLabel],
          ['新会话首选', activeLabels || '无可用渠道'],
          ['下一顺位', nextLabel],
          ['自动回切', recovery],
        ].map(([label, value]) => (
          <div key={label} className='min-w-0'>
            <dt className='text-muted-foreground text-[11px]'>{label}</dt>
            <dd className='mt-0.5 font-medium break-words'>{value}</dd>
          </div>
        ))}
      </dl>
      <p className='text-muted-foreground mt-2 flex flex-wrap gap-x-3 gap-y-1'>
        {preferred && !preferred.fixed_order?.active && (
          <span>首选状态 · {preferred.fixed_order?.reason}</span>
        )}
        {active?.fixed_order?.reason && (
          <span>调度结果 · {active.fixed_order.reason}</span>
        )}
        <span>评分不改变固定顺序，原有主渠道固定规则暂挂。</span>
      </p>
    </div>
  )
}
