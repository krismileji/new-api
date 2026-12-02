import { api } from '@/lib/api'
import { requireServerSuccess } from '@/lib/server-error-message'

import type { ChannelMonitorApiResponse } from '../types'

export type ContextCheckConfig = {
  enabled: boolean
  window_minutes: number
  max_checks: number
  anomaly_count: number
  retention_days: number
}

export const contextCheckProtocolNames = {
  responses: 'Responses',
  chat_completions: 'Chat Completions',
  claude_messages: 'Claude Messages',
} as const

export type ContextCheckTarget = {
  channel_id: number
  model: string
  protocol: keyof typeof contextCheckProtocolNames
}

export type ContextCheckRow = ContextCheckTarget & {
  checked: number
  attribution_checks: number
  estimate_checks: number
  inconclusive: number
  attribution_anomalies: number
  estimate_anomalies: number
  repeated_attribution: boolean
  repeated_estimate: boolean
  max_difference: number
}

export type ContextCheckSample = ContextCheckTarget & {
  request_id: string
  response_id?: string
  at: number
  reported: number
  reference: number
  difference: number
  method: 'attribution' | 'estimate' | ''
  anomaly: boolean
  reason?:
    | 'body_unavailable'
    | 'stateful_input'
    | 'unsupported_input'
    | 'invalid_attribution'
    | 'usage_unavailable'
}

export type ContextCheckReport = {
  config: ContextCheckConfig
  rows: ContextCheckRow[]
  recent: ContextCheckSample[]
  instance_dropped: number
  summary_since?: number
}

const endpoint = '/api/channel_monitor/request-stats/context-check'
const config = { skipBusinessError: true, skipErrorHandler: true }
export const contextCheckQueryKey = ['channel-monitor-context-check']

export async function getContextCheck(
  signal?: AbortSignal,
  target?: ContextCheckTarget
) {
  return requireServerSuccess(
    (
      await api.get<ChannelMonitorApiResponse<ContextCheckReport>>(endpoint, {
        ...config,
        params: target,
        signal,
      })
    ).data
  ).data
}

export async function saveContextCheck(values: ContextCheckConfig) {
  return requireServerSuccess(
    (
      await api.put<ChannelMonitorApiResponse<ContextCheckConfig>>(
        endpoint,
        values,
        config
      )
    ).data
  ).data
}
