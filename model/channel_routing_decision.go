package model

import (
	"strings"
	"time"
)

// ChannelRoutingDecision contains routing metadata only, never keys or affinity values.
type ChannelRoutingDecision struct {
	Source              string `json:"source"`
	Group               string `json:"group"`
	Model               string `json:"model"`
	CandidateChannelID  int    `json:"candidate_channel_id"`
	ChannelID           int    `json:"channel_id"`
	LogicalChannelID    int64  `json:"logical_channel_id,omitempty"`
	LogicalRevision     int64  `json:"logical_revision,omitempty"`
	SnapshotRevision    int64  `json:"snapshot_revision,omitempty"`
	SnapshotGeneratedAt int64  `json:"snapshot_generated_at,omitempty"`
	SelectedAtMs        int64  `json:"selected_at_ms,omitempty"`
	Distribution        string `json:"distribution,omitempty"`
	AttemptNumber       int    `json:"attempt_number,omitempty"`
	Retry               bool   `json:"retry,omitempty"`
	RateLimitFallback   bool   `json:"rate_limit_fallback,omitempty"`
	SkipAffinityBinding bool   `json:"-"`
}

// MatchedPoolModel reports the pool selected for this attempt. Pinned and
// unobserved attempts only carry the original request name.
func (decision *ChannelRoutingDecision) MatchedPoolModel() string {
	if decision == nil || decision.Source == "specific_channel" || decision.Source == "other" {
		return ""
	}
	return strings.TrimSpace(decision.Model)
}

// Cached callers hold channelSyncLock so the recorded version belongs to the selection.
func recordChannelRoutingDecision(options ChannelSelectionOptions, route channelSmartScheduleCachedRoute,
	channelID int, group, modelName, source string, cached bool, candidates []channelSmartScheduleCachedRoute,
) {
	if options.ObserveRouting == nil {
		return
	}
	decision := ChannelRoutingDecision{
		SelectedAtMs: time.Now().UnixMilli(),
		Source:       source, Group: group, Model: modelName, ChannelID: channelID,
		CandidateChannelID: route.channelId, LogicalChannelID: route.logicalChannelID,
		LogicalRevision: route.logicalRevision, RateLimitFallback: options.RateLimitFallback,
		// Temporary traffic and last-resort fallback are not healthy session
		// targets. Use the selection snapshot even if protection changes later.
		SkipAffinityBinding: source == "smart_schedule" && (route.stabilityState != "" || route.temporaryTrafficKind != ""),
	}
	if cached && channelSmartScheduleLocalSnapshotMetadataCache != nil {
		metadata := channelSmartScheduleLocalSnapshotMetadataCache
		decision.SnapshotRevision = metadata.Revision
		decision.SnapshotGeneratedAt = time.UnixMilli(metadata.GeneratedAt).Unix()
		window := metadata.TrafficWindows[group][modelName]
		if window.RecheckAt == 0 || decision.SelectedAtMs/1000 < window.RecheckAt {
			decision.Distribution = window.Distribution
		}
	}
	if cached && source != "weighted" && (decision.Distribution == "" || len(options.CooldownChannelIDs) > 0) {
		decision.Distribution = channelSmartSchedulePoolDistribution(channelSmartScheduleRouteCache[group][modelName],
			logicalChannelRuntimeCache, channelSmartScheduleRoutePool{group, modelName}, channelLogicalSmartScheduleRoutingCache,
			currentChannelSmartScheduleTrafficPolicy(), options.CooldownChannelIDs, decision.SelectedAtMs/1000)
	} else if !cached && source != "weighted" && len(candidates) > 0 && len(options.ExcludedChannelIds) == len(options.CooldownChannelIDs) {
		decision.Distribution = channelSmartScheduleDistribution(candidates, decision.SelectedAtMs/1000)
	}
	options.ObserveRouting(decision)
}
