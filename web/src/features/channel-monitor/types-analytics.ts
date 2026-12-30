import type {
  ChannelMonitorFailureCategory,
  ChannelMonitorSuccessMode,
} from './types'

export type ChannelMonitorAnalyticsMetric =
  | 'success'
  | 'cost'
  | 'performance'
  | 'profit'
  | 'overview'
export type ChannelMonitorAnalyticsSort =
  | 'samples'
  | 'success'
  | 'failure'
  | 'success_rate'
  | 'cache_tokens'
  | 'cache_utilization'
  | 'cache_write'
  | 'cost'
  | 'income'
  | 'profit'
  | 'profit_rate'
  | 'settled'
  | 'unresolved'
  | 'resolution_rate'
  | 'first_token'
  | 'tps'
  | 'output_tokens'
export type ChannelMonitorAnalyticsChannel = {
  name: string
  remark?: string | null
}

export type ChannelMonitorAnalyticsGroupBy =
  | 'day'
  | 'channel'
  | 'user'
  | 'api_key'
  | 'model'
  | 'channel_model'
  | 'api_key_channel_model'

export type ChannelMonitorAnalyticsQuery = {
  metric: ChannelMonitorAnalyticsMetric
  groupBy: ChannelMonitorAnalyticsGroupBy
  from?: string
  to?: string
  minutes?: number
  group?: string
  successMode?: ChannelMonitorSuccessMode
  channelId?: number
  userId?: number
  apiKeyId?: number
  apiKeyKey?: string
  model?: string
  modelKey?: string
  search?: string
  sort?: ChannelMonitorAnalyticsSort
  direction?: 'asc' | 'desc'
  page?: number
  pageSize?: number
  onlyLoss?: boolean
}

export type ChannelMonitorAnalyticsSummary = {
  excluded_income_nano_cny?: number
  request_metrics_available?: boolean
  actual_success_count: number
  actual_failure_count: number
  actual_sample_count: number
  actual_success_rate: number
  final_success_count: number
  final_failure_count: number
  final_sample_count: number
  final_success_rate: number
  cache_hit_count: number
  cache_sample_count: number
  cache_hit_rate: number
  cache_read_tokens: number
  input_tokens: number
  cache_utilization_rate: number
  cache_write_request_count: number
  first_token_sample_count?: number
  average_first_token_ms?: number | null
  tps_sample_count?: number
  average_tps?: number | null
  tps_output_tokens?: number
  tps_generation_duration_ms?: number
  cost_nano_cny?: number
  self_use_cost_nano_cny?: number
  settled_count?: number
  unresolved_count?: number
  income_nano_cny?: number
  wallet_income_nano_cny?: number
  subscription_income_nano_cny?: number
  probe_cost_nano_cny?: number
  model_detection_cost_nano_cny?: number
  profit_nano_cny?: number
  group_probe_cost_nano_cny?: number
  profit_rate?: number | null
  profit_confirmed?: boolean
  profit_day_start?: number | null
  pending_income_count?: number
  income_started_at?: number
}

export type ChannelMonitorAnalyticsItem = ChannelMonitorAnalyticsSummary & {
  key: string
  day_start?: number
  channel_id?: number
  user_id?: number
  user_name?: string
  user_display_name?: string
  user_attribution?: string
  api_key_id?: number
  api_key_key?: string
  api_key_name?: string
  model_key?: string
  model_name?: string
  group_by?: ChannelMonitorAnalyticsGroupBy
}

export type ChannelMonitorAnalyticsResponse = {
  snapshot_revision?: number
  processed_at?: number
  generated_at?: number
  profit_snapshot_source?: 'fresh' | 'cached'
  source:
    | 'database_daily'
    | 'redis_daily'
    | 'redis_and_database_daily'
    | 'redis_minutes'
  range_minutes?: number
  window_start?: number
  window_end?: number
  failure_categories?: ChannelMonitorFailureCategory[]
  failure_categories_truncated?: boolean
  group_by: ChannelMonitorAnalyticsGroupBy
  coverage: {
    status: 'complete' | 'partial' | 'unavailable'
    covered_from: number
    covered_through: number
    reasons: string[]
  }
  request_coverage?: ChannelMonitorAnalyticsResponse['coverage']
  summary: ChannelMonitorAnalyticsSummary
  scope_summary: ChannelMonitorAnalyticsSummary
  items: ChannelMonitorAnalyticsItem[]
  page: number
  page_size: number
  total: number
}
