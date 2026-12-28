package model

import (
	"slices"

	"github.com/QuantumNous/new-api/dto"
	"gorm.io/gorm"
)

// ChannelSelectionOptions carries request-scoped channel exclusions without
// changing the existing selector call sites.
type ChannelSelectionOptions struct {
	ExcludedChannelIds    []int
	EstimatedPromptTokens int
	RequestBodyBytes      int64
	Filters               []dto.ChannelFilter
	FilterResult          *ChannelFilterResult
	ObserveRouting        func(ChannelRoutingDecision)
	RateLimitFallback     bool
	CooldownChannelIDs    []int // pool-wide exclusions, unlike request-specific retries and saturation
	// Set only when the exact and fallback model pools have different
	// cooldowns. Apply them after selecting which pool is being evaluated.
	PoolCooldowns map[string][]int
	// A saved session follows the group across membership revisions. Zero
	// keeps the physical lookup used by legacy bindings and normal selection.
	AffinityLogicalChannelID int64
	// Internal second pass after exact and matching model pools have no
	// non-degraded route. All other request constraints remain in force.
	smartScheduleDegradedFallback bool
	// IgnoreSmartScheduleRequestLimits is used only for the fallback pass
	// after all non-limited candidates have been tried. It never changes the
	// configured route state or the effective priority and weight.
	IgnoreSmartScheduleRequestLimits bool
}

func (options ChannelSelectionOptions) forPool(modelName string) ChannelSelectionOptions {
	if options.PoolCooldowns == nil {
		return options
	}
	ids := options.PoolCooldowns[modelName]
	options.PoolCooldowns = nil
	if len(ids) > 0 {
		options.ExcludedChannelIds = slices.Concat(options.ExcludedChannelIds, ids)
		options.CooldownChannelIDs = slices.Concat(options.CooldownChannelIDs, ids)
	}
	return options
}

// ChannelFilterResult combines the pools tried for one request, including
// normalized model names and auto groups. If any candidate passes the filters,
// a later scheduling failure must retain its original error.
type ChannelFilterResult struct {
	EmptiedBy dto.ChannelFilterKind
	matched   bool
}

func (r *ChannelFilterResult) record(kind dto.ChannelFilterKind) {
	if r == nil || r.matched {
		return
	}
	if kind == "" {
		r.matched = true
		r.EmptiedBy = ""
		return
	}
	// The last failing filter in evaluation order removed the final candidate.
	if slices.Index(filterEvalOrder, kind) > slices.Index(filterEvalOrder, r.EmptiedBy) {
		r.EmptiedBy = kind
	}
}

func (options ChannelSelectionOptions) eligibleChannelIDs(ids []int, modelName string) []int {
	kept, kind := filterCandidateIDs(ids, modelName, options.Filters)
	if len(ids) > 0 {
		options.FilterResult.record(kind)
	}
	return filterChannelIDsBySelectionOptions(kept, options)
}

func requestPathFromChannelFilters(filters []dto.ChannelFilter) string {
	for _, filter := range filters {
		if filter.Kind == dto.FilterRequestPath {
			return filter.RequestPath
		}
	}
	return ""
}

const (
	ChannelSmartSchedulePromptTokensPerK                       = 1_000
	DefaultChannelSmartScheduleExplorationMaxPromptTokens      = 50_000
	DefaultChannelSmartScheduleStabilityReleaseMaxPromptTokens = 50_000
	MaxChannelSmartScheduleExplorationPromptTokens             = 1_000_000
	requestBodyBytesPerPromptToken                             = 3
)

func (options ChannelSelectionOptions) HasExcludedChannels() bool {
	return len(options.ExcludedChannelIds) > 0
}

func (options ChannelSelectionOptions) HasRequestSize() bool {
	return options.EstimatedPromptTokens > 0 || options.RequestBodyBytes > 0
}

func (options ChannelSelectionOptions) ShouldAvoidSmartScheduleRoute(maxPromptTokens int) bool {
	if !options.HasRequestSize() {
		return false
	}
	if maxPromptTokens <= 0 {
		return false
	}
	if maxPromptTokens > MaxChannelSmartScheduleExplorationPromptTokens {
		maxPromptTokens = MaxChannelSmartScheduleExplorationPromptTokens
	}
	if options.EstimatedPromptTokens > maxPromptTokens {
		return true
	}
	return options.RequestBodyBytes > int64(maxPromptTokens)*requestBodyBytesPerPromptToken
}

// ShouldAvoidExploration is kept for callers compiled against the original
// exploration-only selector API. A zero limit now follows the shared
// smart-schedule rule and means unlimited.
func (options ChannelSelectionOptions) ShouldAvoidExploration(maxPromptTokens int) bool {
	return options.ShouldAvoidSmartScheduleRoute(maxPromptTokens)
}

func channelSelectionOptions(options []ChannelSelectionOptions) ChannelSelectionOptions {
	if len(options) == 0 {
		return ChannelSelectionOptions{}
	}
	return options[len(options)-1]
}

func filterChannelIDsBySelectionOptions(channelIDs []int, options ChannelSelectionOptions) []int {
	if len(channelIDs) == 0 || !options.HasExcludedChannels() {
		return channelIDs
	}
	excluded := make(map[int]struct{}, len(options.ExcludedChannelIds))
	for _, channelID := range options.ExcludedChannelIds {
		excluded[channelID] = struct{}{}
	}
	filtered := make([]int, 0, len(channelIDs))
	for _, channelID := range channelIDs {
		if _, ok := excluded[channelID]; !ok {
			filtered = append(filtered, channelID)
		}
	}
	return filtered
}

func applyChannelSelectionOptions(query *gorm.DB, options ChannelSelectionOptions) *gorm.DB {
	if query == nil || !options.HasExcludedChannels() {
		return query
	}
	return query.Where("channel_id NOT IN ?", options.ExcludedChannelIds)
}
