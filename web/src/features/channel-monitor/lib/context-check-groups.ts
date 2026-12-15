import type { ContextCheckRow } from './context-check'

type ContextCheckCounts = Omit<
  ContextCheckRow,
  'channel_id' | 'model' | 'protocol'
>

export type ContextCheckModelGroup = ContextCheckCounts & {
  name: string
  protocols: ContextCheckRow[]
}

export type ContextCheckChannelGroup = {
  id: number
  name: string
  models: ContextCheckModelGroup[]
}

export const contextCheckResultLabels = {
  anomaly: '仅看异常',
  all: '全部结果',
  repeated: '重复异常',
  attribution: '归因异常',
  estimate: '输入疑似偏高',
  output: '输出疑似偏高',
  inconclusive: '无法判定',
} as const

export type ContextCheckResult = keyof typeof contextCheckResultLabels

export function contextCheckChannelName(
  names: ReadonlyMap<number, string>,
  id: number
): string {
  return names.get(id)?.trim() || '渠道名称不可用'
}

export function contextCheckModelName(model: string): string {
  return model || '未识别模型'
}

export function matchesContextCheckResult(
  row: ContextCheckCounts,
  result: ContextCheckResult
): boolean {
  switch (result) {
    case 'anomaly':
      return (
        row.attribution_anomalies > 0 ||
        row.estimate_anomalies > 0 ||
        row.output_estimate_anomalies > 0
      )
    case 'repeated':
      return (
        row.repeated_attribution ||
        row.repeated_estimate ||
        row.repeated_output_estimate
      )
    case 'attribution':
      return row.attribution_anomalies > 0
    case 'estimate':
      return row.estimate_anomalies > 0
    case 'output':
      return row.output_estimate_anomalies > 0
    case 'inconclusive':
      return row.inconclusive > 0 || row.output_inconclusive > 0
    default:
      return true
  }
}

function resultPriority(counts: ContextCheckCounts): number {
  if (counts.repeated_attribution) return 5
  if (counts.repeated_estimate || counts.repeated_output_estimate) return 4
  if (counts.attribution_anomalies > 0) return 3
  if (counts.estimate_anomalies > 0 || counts.output_estimate_anomalies > 0) {
    return 2
  }
  return counts.inconclusive > 0 || counts.output_inconclusive > 0 ? 1 : 0
}

function compareContextCheckResults(
  first: ContextCheckCounts,
  second: ContextCheckCounts
): number {
  return (
    resultPriority(second) - resultPriority(first) ||
    Math.max(second.max_difference, second.max_output_difference) -
      Math.max(first.max_difference, first.max_output_difference)
  )
}

export function compareContextCheckChannels(
  first: ContextCheckChannelGroup,
  second: ContextCheckChannelGroup
): number {
  return (
    compareContextCheckResults(first.models[0], second.models[0]) ||
    first.id - second.id
  )
}

export function groupContextCheckRows(
  rows: readonly ContextCheckRow[],
  names: ReadonlyMap<number, string>
): ContextCheckChannelGroup[] {
  const byChannel = new Map<number, Map<string, ContextCheckModelGroup>>()
  for (const row of rows) {
    let models = byChannel.get(row.channel_id)
    if (!models) {
      models = new Map()
      byChannel.set(row.channel_id, models)
    }
    const model = models.get(row.model)
    if (!model) {
      models.set(row.model, { ...row, name: row.model, protocols: [row] })
      continue
    }
    model.protocols.push(row)
    model.checked += row.checked
    model.attribution_anomalies += row.attribution_anomalies
    model.attribution_checks += row.attribution_checks
    model.estimate_anomalies += row.estimate_anomalies
    model.estimate_checks += row.estimate_checks
    model.inconclusive += row.inconclusive
    model.output_estimate_checks += row.output_estimate_checks
    model.output_inconclusive += row.output_inconclusive
    model.output_estimate_anomalies += row.output_estimate_anomalies
    model.max_difference = Math.max(model.max_difference, row.max_difference)
    model.max_output_difference = Math.max(
      model.max_output_difference,
      row.max_output_difference
    )
    // Each repeated flag is already evaluated for a single upstream protocol.
    model.repeated_attribution ||= row.repeated_attribution
    model.repeated_estimate ||= row.repeated_estimate
    model.repeated_output_estimate ||= row.repeated_output_estimate
  }

  return Array.from(byChannel, ([id, byModel]) => {
    const models = [...byModel.values()].sort(compareContextCheckResults)
    for (const model of models) model.protocols.sort(compareContextCheckResults)
    return { id, name: contextCheckChannelName(names, id), models }
  }).sort(compareContextCheckChannels)
}
