import { api } from '@/lib/api'
import { requireServerSuccess } from '@/lib/server-error-message'

import type { ChannelMonitorApiResponse } from '../types'
import type { ContextCheckResult } from './context-check-groups'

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

export type ContextCheckSampleFilter = ContextCheckTarget & {
  result: Exclude<ContextCheckResult, 'repeated'>
}

type ContextCheckInputRow = ContextCheckTarget & {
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

const emptyOutputCounts = {
  output_estimate_checks: 0,
  output_inconclusive: 0,
  output_estimate_anomalies: 0,
  repeated_output_estimate: false,
  max_output_difference: 0,
}

export type ContextCheckRow = ContextCheckInputRow & typeof emptyOutputCounts

export type ContextCheckSample = ContextCheckTarget & {
  request_id: string
  response_id?: string
  at: number
  reported: number
  reference: number
  difference: number
  method: 'attribution' | 'estimate' | ''
  anomaly: boolean
  output?: {
    reported?: number
    reasoning?: number
    reference?: number
    difference: number
    anomaly: boolean
    reason?:
      | 'usage_unavailable'
      | 'response_unavailable'
      | 'unsupported_output'
      | 'unsupported_output_reasoning'
      | 'invalid_output_reasoning'
  }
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

type ContextCheckReportResponse = Omit<ContextCheckReport, 'rows'> & {
  rows: (ContextCheckInputRow & Partial<typeof emptyOutputCounts>)[]
}

const endpoint = '/api/channel_monitor/request-stats/context-check'
const config = { skipBusinessError: true, skipErrorHandler: true }
export const contextCheckQueryKey = ['channel-monitor-context-check']

export async function getContextCheck(
  signal?: AbortSignal,
  target?: ContextCheckSampleFilter
): Promise<ContextCheckReport> {
  const report = requireServerSuccess(
    (
      await api.get<ChannelMonitorApiResponse<ContextCheckReportResponse>>(
        endpoint,
        { ...config, params: target, signal }
      )
    ).data
  ).data
  return {
    ...report,
    rows: report.rows.map((row) => ({ ...emptyOutputCounts, ...row })),
  }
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
