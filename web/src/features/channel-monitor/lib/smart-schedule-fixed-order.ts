import type { ChannelMonitorSmartScheduleRoute } from '../types'
import {
  channelMonitorSmartScheduleRouteIsAvailable,
  channelMonitorSmartScheduleRouteParticipates,
} from './smart-schedule-summary'

function candidateAvailability(route: ChannelMonitorSmartScheduleRoute) {
  if (!channelMonitorSmartScheduleRouteParticipates(route)) return 0
  return channelMonitorSmartScheduleRouteIsAvailable(route) ? 2 : 1
}

export function fixedOrderCandidates(
  routes: readonly ChannelMonitorSmartScheduleRoute[],
  group: string,
  model: string,
  nowSeconds: number,
  models: readonly string[] = []
) {
  const allowed = new Set(models)
  const logicalByChannel = new Map<number, number>()
  const channels = new Map<number, ChannelMonitorSmartScheduleRoute>()
  const pinned = new Set<number>()
  for (const route of routes) {
    // A stored ID can represent its group even if a sibling is the only
    // member serving the selected model. Only offer in-scope routes below.
    const logical = route.logical_channel_id ?? route.order_logical_channel_id
    if (logical) {
      logicalByChannel.set(route.channel_id, logical)
      const listed = route.fixed_order?.rank_channel_id
      if (listed) logicalByChannel.set(listed, logical)
    }
    if (route.group !== group || (model && route.model !== model)) continue
    if (allowed.size && !allowed.has(route.model)) continue
    if (route.state.manual_primary_until > nowSeconds) {
      pinned.add(route.channel_id)
    }
    // For the group default, prefer a participating, enabled route as the
    // representative of a channel which serves more than one model.
    const previous = channels.get(route.channel_id)
    if (
      previous &&
      candidateAvailability(previous) >= candidateAvailability(route)
    ) {
      continue
    }
    channels.set(route.channel_id, route)
  }
  const names = new Map<number, string>()
  const candidates = new Map<string, { id: number; label: string }>()
  for (const route of channels.values()) {
    const id = route.channel_id
    const logical = logicalByChannel.get(id)
    const candidate = logical ? `group-${logical}` : `channel-${id}`
    let label = `${route.channel_name} #${id}`
    if (logical) label = `逻辑组 #${logical} · ${label}`
    if (route.economic_role === 'break_even_fallback') label += '（保本）'
    if (!channelMonitorSmartScheduleRouteParticipates(route)) {
      label += '（未参与）'
    } else if (!channelMonitorSmartScheduleRouteIsAvailable(route)) {
      label += '（暂不可用）'
    }
    names.set(id, label)
    const previous = candidates.get(candidate)
    const existing = previous && channels.get(previous.id)
    if (
      existing &&
      !pinned.has(id) &&
      candidateAvailability(existing) >= candidateAvailability(route)
    ) {
      continue
    }
    candidates.set(candidate, { id, label })
  }
  for (const [id, logical] of logicalByChannel) {
    if (!names.has(id) && candidates.has(`group-${logical}`)) {
      names.set(id, `逻辑组 #${logical} · 渠道 #${id}`)
    }
  }
  return {
    logicalByChannel,
    names,
    candidates,
    pinnedIds: pinned.size === 1 ? [...pinned] : [],
  }
}
