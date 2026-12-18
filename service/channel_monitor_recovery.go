package service

import (
	"slices"
	"strings"
)

const (
	channelMonitorRecoveryStableSeconds    = 60
	channelMonitorRecoveryStaleSeconds     = 30
	channelMonitorRecoveryAttentionSeconds = 300
)

// ChannelMonitorRecovery describes this node's runtime separately from the
// completeness of previously collected statistics.
type ChannelMonitorRecovery struct {
	ChannelMonitorMonitoringHealth
	NodeID                 string   `json:"node_id"`
	CheckedAt              int64    `json:"checked_at"`
	RecoveredAt            int64    `json:"recovered_at"`
	RecoveryStatus         string   `json:"recovery_status"`
	DataGapReasons         []string `json:"data_gap_reasons"`
	Message                string   `json:"message"`
	Action                 string   `json:"action"`
	NotificationError      string   `json:"notification_error,omitempty"`
	RecoveryConfirmed      bool     `json:"recovery_confirmed"`
	LastProgressAt         int64    `json:"last_progress_at"`
	QuarantineCount        int64    `json:"quarantine_count"`
	CostDeadLetterCount    int64    `json:"cost_dead_letter_count"`
	CostPublishFailedCount int64    `json:"cost_publish_failed_count"`

	Diagnostics *ChannelMonitorRecoveryDiagnostics `json:"diagnostics,omitempty"`
}

type channelMonitorRecoveryInput struct {
	Now                   int64
	NodeID                string
	Realtime              ChannelMonitorRedisRealtimeStatus
	ObservationComplete   bool
	WriterRunning         bool
	CostWorkerRunning     bool
	EventOutboxPending    int64
	EventOutboxOldest     int64
	CostLedgerApplied     int64
	CostStreamOldest      int64
	CostProjectionPending bool
	ExtraReasons          []string
	DataGapReasons        []string
}

type channelMonitorRecoveryState struct {
	Health                 ChannelMonitorHealthState
	Snapshot               ChannelMonitorRecovery
	HealthySince           int64
	LastProgressAt         int64
	LastProcessedAt        int64
	CostLedgerApplied      int64
	Dropped                int64
	PublishFailed          int64
	BacklogSince           int64
	ProjectionPendingSince int64
	EventCountsObserved    bool
}

func deriveChannelMonitorRecovery(input channelMonitorRecoveryInput, previous channelMonitorRecoveryState) channelMonitorRecoveryState {
	raw := input.Realtime
	diagnostics := deriveChannelMonitorRecoveryDiagnostics(input, previous.Snapshot)
	reasons := append([]string{}, input.ExtraReasons...)
	gaps := append([]string{}, previous.Snapshot.DataGapReasons...)
	gaps = append(gaps, input.DataGapReasons...)
	transientDeadline := diagnostics.transientMonitorDeadline()
	for _, reason := range raw.DegradedReasons {
		switch reason {
		case ChannelMonitorRedisDegradedReasonWriterQueueFull, ChannelMonitorRedisDegradedReasonCostPublishFailure, ChannelMonitorRedisDegradedReasonCostDeadLetter, "samples_dropped", "daily_replay_incomplete":
			gaps = append(gaps, reason)
		case ChannelMonitorRedisDegradedReasonEventBacklog, ChannelMonitorRedisDegradedReasonCostStreamBacklog:
			// Small in-flight batches are normal. Persistent backlog is assessed below.
		case ChannelMonitorRedisDegradedReasonContextDeadline:
			if !transientDeadline {
				reasons = append(reasons, reason)
			}
		case ChannelMonitorRedisDegradedReasonPoolCongested:
			// Repeated short peaks must not accumulate into a five-minute
			// incident while no individual pool stays congested for a minute.
			if diagnostics.PoolCongestionConfirmed {
				reasons = append(reasons, reason)
			}
		default:
			reasons = append(reasons, reason)
		}
	}
	if raw.WriterDroppedEvents > 0 {
		gaps = append(gaps, "samples_dropped")
	}
	if raw.QuarantineCount > 0 {
		gaps = append(gaps, "events_quarantined")
	}
	if raw.CostDeadLetterCount > 0 {
		gaps = append(gaps, ChannelMonitorRedisDegradedReasonCostDeadLetter)
	}
	if raw.CostPublishFailedCount > 0 {
		gaps = append(gaps, ChannelMonitorRedisDegradedReasonCostPublishFailure)
	}
	if !input.ObservationComplete {
		reasons = append(reasons, "health_observation_failed")
	}
	if !input.WriterRunning {
		reasons = append(reasons, ChannelMonitorRedisDegradedReasonWriterStopped)
	}
	if !input.CostWorkerRunning {
		reasons = append(reasons, "cost_worker_stopped")
	}
	if raw.WriterDroppedEvents > previous.Dropped {
		reasons = append(reasons, "samples_dropped")
	}
	if raw.CostPublishFailedCount > previous.PublishFailed {
		reasons = append(reasons, ChannelMonitorRedisDegradedReasonCostPublishFailure)
	}
	quarantined, costDeadLetters := previous.Snapshot.QuarantineCount, previous.Snapshot.CostDeadLetterCount
	countsObserved := previous.EventCountsObserved
	newQuarantine := false
	if input.ObservationComplete && raw.RedisAvailable {
		quarantined, costDeadLetters = max(0, raw.QuarantineCount), max(0, raw.CostDeadLetterCount)
		if countsObserved && quarantined > previous.Snapshot.QuarantineCount {
			reasons = append(reasons, "events_quarantined")
			newQuarantine = true
		}
		if countsObserved && costDeadLetters > previous.Snapshot.CostDeadLetterCount {
			reasons = append(reasons, ChannelMonitorRedisDegradedReasonCostDeadLetter)
			newQuarantine = true
		}
		countsObserved = true
	}
	if input.CostStreamOldest > 0 && input.Now-input.CostStreamOldest >= 30 {
		reasons = append(reasons, ChannelMonitorRedisDegradedReasonCostStreamBacklog)
	}
	projectionSince := previous.ProjectionPendingSince
	if input.CostProjectionPending {
		if projectionSince == 0 {
			projectionSince = input.Now
		}
		if input.Now-projectionSince >= 30 {
			reasons = append(reasons, "cost_projection_pending")
		}
	} else {
		projectionSince = 0
	}

	// Minute ledger batches must not restart the stall timer for other queues.
	events := diagnostics.pendingEvents()
	costStream := diagnostics.CostStreamPendingCount + diagnostics.CostStreamUnreadCount
	pending := events + costStream + diagnostics.CostOutboxPendingCount
	eventProgress := raw.LastProcessedAt > previous.LastProcessedAt
	ledgerProgress := input.CostLedgerApplied > previous.CostLedgerApplied
	streamProgress := false
	prior := previous.Snapshot.Diagnostics
	if prior != nil && prior.ObservationComplete && diagnostics.ObservationComplete && previous.Snapshot.NodeID == input.NodeID {
		eventProgress = eventProgress || events < prior.pendingEvents()
		streamProgress = costStream < prior.CostStreamPendingCount+prior.CostStreamUnreadCount
		ledgerProgress = ledgerProgress || diagnostics.CostOutboxPendingCount < prior.CostOutboxPendingCount
	}
	backlogSince := previous.BacklogSince
	backlog := events > 0 || raw.OldestPendingAt > 0 || costStream > 0
	if backlog {
		if backlogSince == 0 || eventProgress || streamProgress {
			backlogSince = input.Now
		}
		if input.Now-backlogSince >= 30 || raw.ConsumerLagSeconds >= 30 || input.EventOutboxOldest > 0 && input.Now-input.EventOutboxOldest >= 30 {
			reasons = append(reasons, ChannelMonitorRedisDegradedReasonEventBacklog)
		}
	} else {
		backlogSince = 0
	}

	health, base := DeriveChannelMonitorMonitoringHealth(ChannelMonitorHealthInput{
		Now: input.Now, RedisAvailable: raw.RedisAvailable, ConsumerRunning: raw.RedisConsumerRunning,
		DegradedReasons: normalizeChannelMonitorHealthReasons(reasons),
	}, previous.Health)
	health.PendingCount = pending
	health.DroppedSampleCount = max(0, raw.WriterDroppedEvents)
	health.ConsumerLagSeconds = raw.ConsumerLagSeconds
	snapshot := ChannelMonitorRecovery{
		ChannelMonitorMonitoringHealth: health, NodeID: input.NodeID, CheckedAt: input.Now,
		RecoveredAt: previous.Snapshot.RecoveredAt, DataGapReasons: normalizeChannelMonitorHealthReasons(gaps),
		QuarantineCount: quarantined, CostDeadLetterCount: costDeadLetters,
		CostPublishFailedCount: max(0, raw.CostPublishFailedCount),
		Diagnostics:            diagnostics,
	}
	state := channelMonitorRecoveryState{
		Health: base, Snapshot: snapshot, HealthySince: previous.HealthySince,
		LastProgressAt: previous.LastProgressAt, LastProcessedAt: raw.LastProcessedAt,
		CostLedgerApplied: input.CostLedgerApplied, Dropped: raw.WriterDroppedEvents,
		PublishFailed: raw.CostPublishFailedCount, BacklogSince: backlogSince,
		ProjectionPendingSince: projectionSince,
		EventCountsObserved:    countsObserved,
	}
	if eventProgress || streamProgress || ledgerProgress {
		state.LastProgressAt = input.Now
	}
	state.Snapshot.LastProgressAt = state.LastProgressAt
	wasAbnormal := previous.Snapshot.FirstDegradedAt > 0
	if health.Status != ChannelMonitorHealthHealthy {
		state.HealthySince = 0
		state.Snapshot.RecoveryStatus = "retrying"
		state.Snapshot.Message = "监控异常，等待后台重试"
		state.Snapshot.Action = "若持续出现，请检查 Redis、监控后台任务和数据库连接。"
		// Historical quarantine totals belong to DataGapReasons; they do not
		// establish that a new runtime delay needs manual intervention.
		if newQuarantine || !input.ObservationComplete || !input.WriterRunning || !input.CostWorkerRunning || input.Now-health.FirstDegradedAt >= channelMonitorRecoveryAttentionSeconds {
			state.Snapshot.RecoveryStatus = "manual_required"
			state.Snapshot.Message = "需要人工处理"
			if newQuarantine {
				state.Snapshot.Action = "新增事件进入隔离队列，后台无法自动修复；请检查对应隔离原因。"
			}
			return state
		}
		if !raw.RedisAvailable || !raw.RedisConsumerRunning || pending == 0 {
			return state
		}
		switch {
		case ledgerProgress && slices.Contains(health.DegradedReasons, ChannelMonitorRedisDegradedReasonCostOutboxBacklog):
			state.Snapshot.Action = "成本记账已有进展，请留意最早待记账时间和待记账数量。"
		case streamProgress && slices.Contains(health.DegradedReasons, ChannelMonitorRedisDegradedReasonCostStreamBacklog):
			state.Snapshot.Action = "成本事件处理已有进展，请留意待确认和未读取的数量。"
		case eventProgress && slices.Contains(health.DegradedReasons, ChannelMonitorRedisDegradedReasonEventBacklog):
			state.Snapshot.Action = "后台正在处理积压事件，请留意待处理数量和最近进展。"
		default:
			return state
		}
		state.Snapshot.RecoveryStatus = "recovering"
		state.Snapshot.Message = "正在自动恢复"
		return state
	}
	// A transient monitor timeout need not start an incident, but it is not
	// evidence of stable recovery from an existing one.
	if transientDeadline {
		state.HealthySince = 0
	} else if state.HealthySince == 0 || input.Now-previous.Snapshot.CheckedAt > channelMonitorRecoveryStaleSeconds {
		state.HealthySince = input.Now
	}
	state.Snapshot.RecoveryConfirmed = state.HealthySince > 0 && input.Now-state.HealthySince >= channelMonitorRecoveryStableSeconds
	if wasAbnormal {
		if !state.Snapshot.RecoveryConfirmed {
			state.Health = previous.Health
			state.Snapshot.Status = ChannelMonitorHealthDegraded
			state.Snapshot.FirstDegradedAt = previous.Snapshot.FirstDegradedAt
			state.Snapshot.DegradedReasons = previous.Snapshot.DegradedReasons
			state.Snapshot.RecoveryStatus = "recovering"
			state.Snapshot.Message = "正在确认恢复"
			state.Snapshot.Action = "相关链路需连续正常 60 秒，正常批处理中的新事件仍会继续处理。"
			return state
		}
		state.Snapshot.RecoveredAt = input.Now
	}
	state.Snapshot.RecoveryStatus = "healthy"
	state.Snapshot.Message = "监控运行正常"
	if state.Snapshot.RecoveredAt > 0 {
		state.Snapshot.RecoveryStatus = "recovered"
		state.Snapshot.Message = "运行已恢复"
	}
	if len(state.Snapshot.DataGapReasons) > 0 {
		state.Snapshot.RecoveryStatus = "data_incomplete"
		state.Snapshot.Message = "运行正常，部分历史统计不完整"
		state.Snapshot.Action = "当前事件由后台自动处理；历史缺口提示保留，仅在核对相关时段统计时需要复核。"
		if len(state.Snapshot.DataGapReasons) == 1 && state.Snapshot.DataGapReasons[0] == "events_quarantined" {
			state.Snapshot.Message = "运行正常，存在历史隔离记录"
			state.Snapshot.Action = "历史隔离记录已保留，不代表同等数量的请求失败或统计丢失；当前事件由后台自动处理。"
		}
	}
	return state
}

func normalizeChannelMonitorHealthReasons(reasons []string) []string {
	result := make([]string, 0, len(reasons))
	for _, reason := range reasons {
		if reason = strings.TrimSpace(reason); reason != "" {
			result = append(result, reason)
		}
	}
	slices.Sort(result)
	return slices.Compact(result)
}
