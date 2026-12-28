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
  nowSeconds: number
) {
  const channels = new Map<number, ChannelMonitorSmartScheduleRoute>()
  const pinned = new Set<number>()
  for (const route of routes) {
    if (route.group !== group || (model && route.model !== model)) continue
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
    const logical = route.logical_channel_id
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
  return {
    channels,
    names,
    candidates,
    pinnedIds: pinned.size === 1 ? [...pinned] : [],
  }
}
