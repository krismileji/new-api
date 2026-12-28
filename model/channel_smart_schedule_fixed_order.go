package model

import (
	"slices"
	"sync"
)

// ChannelSmartScheduleFixedOrder is a preference list, never an admission
// grant. A listed member identifies its whole enabled logical group.
type ChannelSmartScheduleFixedOrder struct {
	Mode          string `json:"mode"`
	ChannelIDs    []int  `json:"channel_ids,omitempty"`
	AllowFallback *bool  `json:"allow_fallback,omitempty"`
	AutoFailback  *bool  `json:"auto_failback,omitempty"`
}

type ChannelSmartScheduleFixedOrderStatus struct {
	Rank          int    `json:"rank"`
	RankChannelID int    `json:"rank_channel_id,omitempty"`
	Active        bool   `json:"active"`
	Next          bool   `json:"next"`
	Eligible      bool   `json:"eligible"`
	Reason        string `json:"reason"`
}

func ResolveChannelSmartScheduleFixedOrder(defaultOrder *ChannelSmartScheduleFixedOrder, overrides map[string]ChannelSmartScheduleFixedOrder, modelName string) *ChannelSmartScheduleFixedOrder {
	if override, ok := overrides[modelName]; ok {
		defaultOrder = &override
	}
	if defaultOrder == nil || defaultOrder.Mode != "manual" {
		return nil
	}
	return defaultOrder
}

func ChannelSmartScheduleFixedOrderForPool(group, modelName string) *ChannelSmartScheduleFixedOrder {
	return currentChannelSmartScheduleTrafficPolicy().fixedOrder(channelSmartScheduleRoutePool{group, modelName})
}

func (policy *channelSmartScheduleTrafficPolicy) fixedOrder(pool channelSmartScheduleRoutePool) *ChannelSmartScheduleFixedOrder {
	if policy == nil || policy.faulted || len(policy.orders) == 0 || !policy.managesPool(pool.group, pool.model) {
		return nil
	}
	config := policy.orders[pool.group]
	return ResolveChannelSmartScheduleFixedOrder(config.FixedOrder, config.ModelFixedOrders, pool.model)
}

// An explicitly configured strict model must not escape its list via a
// matching base model. Unconfigured aliases still resolve to their own pool.
func (policy *channelSmartScheduleTrafficPolicy) strictFixedModel(group, modelName string) bool {
	order := policy.fixedOrder(channelSmartScheduleRoutePool{group, modelName})
	if order == nil || order.AllowFallback == nil || *order.AllowFallback {
		return false
	}
	_, explicit := policy.modelsByGroup[group][modelName]
	_, override := policy.orders[group].ModelFixedOrders[modelName]
	return explicit || override
}

func (order *ChannelSmartScheduleFixedOrder) rank(channelID int, runtime *LogicalChannelRuntimeSnapshot) int {
	var members []LogicalChannelMemberSnapshot
	if runtime != nil && IsLogicalChannelGroupingEnabled() {
		identity := runtime.Channels[channelID]
		group := runtime.Groups[identity.LogicalChannelID]
		if identity.Revision > 0 && group.Status == ChannelLogicalGroupStatusEnabled {
			members = group.Members
		}
	}
	for i, id := range order.ChannelIDs {
		if channelID == id {
			return i + 1
		}
		for _, member := range members {
			if member.ChannelID == id {
				return i + 1
			}
		}
	}
	return 0
}

// With automatic failback the first healthy rank is always the default for
// unbound requests. Only the opt-out needs to remember a pool-wide incumbent.
func (order *ChannelSmartScheduleFixedOrder) keepIncumbent() bool {
	return order != nil && order.Mode == "manual" && order.AutoFailback != nil && !*order.AutoFailback
}

func (policy *channelSmartScheduleTrafficPolicy) keepsIncumbents() bool {
	for _, group := range policy.orders {
		if group.FixedOrder.keepIncumbent() {
			return true
		}
		for _, order := range group.ModelFixedOrders {
			if order.keepIncumbent() {
				return true
			}
		}
	}
	return false
}

// Ranks are one-based. The slot after the last fixed candidate represents
// the ordinary fallback pool. A zero active rank means there is no incumbent.
type channelSmartScheduleFixedOrderState struct {
	ChannelIDs []int
	Active     int
	// Only a change of incumbent advances the counter. A newer snapshot
	// from an idle peer must not supersede an actual cooldown handoff.
	Handoffs uint64
}

type channelSmartScheduleFixedOrderRuntime struct {
	mu    sync.Mutex
	state channelSmartScheduleFixedOrderState
}

func (policy *channelSmartScheduleTrafficPolicy) fixedOrderState(pool channelSmartScheduleRoutePool) *channelSmartScheduleFixedOrderState {
	entry, ok := policy.incumbents.Load(pool)
	if !ok {
		return nil
	}
	current := entry.(*channelSmartScheduleFixedOrderRuntime)
	current.mu.Lock()
	defer current.mu.Unlock()
	state := current.state
	return &state
}

// Changing unrelated scoring or display settings must not evict a warm backup.
func (policy *channelSmartScheduleTrafficPolicy) inheritFixedOrders(previous *channelSmartScheduleTrafficPolicy) {
	if previous == nil || len(policy.orders) == 0 {
		return
	}
	previous.incumbents.Range(func(key, value any) bool {
		pool := key.(channelSmartScheduleRoutePool)
		if state := previous.fixedOrderState(pool); state != nil {
			policy.restoreFixedOrder(pool, state)
		}
		return true
	})
	policy.handoffPending.Store(previous.handoffPending.Load())
}

func (policy *channelSmartScheduleTrafficPolicy) restoreFixedOrder(pool channelSmartScheduleRoutePool, state *channelSmartScheduleFixedOrderState) {
	order := policy.fixedOrder(pool)
	if !order.keepIncumbent() || state == nil || !slices.Equal(order.ChannelIDs, state.ChannelIDs) {
		return
	}
	entry, _ := policy.incumbents.LoadOrStore(pool, &channelSmartScheduleFixedOrderRuntime{})
	current := entry.(*channelSmartScheduleFixedOrderRuntime)
	current.mu.Lock()
	defer current.mu.Unlock()
	if state.Handoffs < current.state.Handoffs {
		// Republish the newer transition on the refresh worker's next tick.
		policy.handoffPending.Store(true)
		return
	}
	current.state = *state
}

// Install only windows that passed publication and revision checks. A local
// cache rebuild is not acknowledgement that Redis received a pending handoff.
func (policy *channelSmartScheduleTrafficPolicy) installFixedOrders(windows channelSmartScheduleTrafficWindows, fromRedis bool) {
	if len(policy.orders) == 0 {
		return
	}
	if fromRedis {
		policy.handoffPending.Store(false)
	}
	for group, models := range windows {
		for name, window := range models {
			if window.FixedOrder != nil {
				policy.restoreFixedOrder(channelSmartScheduleRoutePool{group, name}, window.FixedOrder)
			}
		}
	}
}

// Observe only the complete pool. Endpoint compatibility, request size,
// saturation and a previous attempt are not reasons to move other requests.
func observeChannelSmartScheduleFixedOrder(candidates []channelSmartScheduleCachedRoute, runtime *LogicalChannelRuntimeSnapshot, pool channelSmartScheduleRoutePool, policy *channelSmartScheduleTrafficPolicy, now int64) {
	order := policy.fixedOrder(pool)
	if !order.keepIncumbent() {
		return
	}
	entry, ok := policy.incumbents.Load(pool)
	if !ok {
		if len(candidates) == 0 {
			return
		}
		entry, _ = policy.incumbents.LoadOrStore(pool, &channelSmartScheduleFixedOrderRuntime{})
	}
	current := entry.(*channelSmartScheduleFixedOrderRuntime)
	current.mu.Lock()
	defer current.mu.Unlock()
	state := &current.state
	state.ChannelIDs = order.ChannelIDs
	best := 0
	for i := range candidates {
		route := &candidates[i]
		if !route.participates || route.trafficPausedUntil > now || route.stabilityState != "" {
			continue
		}
		rank := order.rank(route.channelId, runtime)
		if rank == 0 {
			if order.AllowFallback != nil && !*order.AllowFallback {
				continue
			}
			rank = len(order.ChannelIDs) + 1
		}
		if rank == state.Active {
			return
		}
		if best == 0 || rank < best {
			best = rank
		}
	}
	if state.Active != best {
		if state.Active != 0 || best > 1 {
			state.Handoffs++
			policy.handoffPending.Store(true)
		}
		state.Active = best
	}
}

// Project the manual order onto a request-local copy. The underlying automatic
// priorities remain available for fallback and switching back to automatic mode.
func applyChannelSmartScheduleFixedOrder(
	candidates []channelSmartScheduleCachedRoute, runtime *LogicalChannelRuntimeSnapshot,
	pool channelSmartScheduleRoutePool, policy *channelSmartScheduleTrafficPolicy,
	order *ChannelSmartScheduleFixedOrder, statuses map[int]ChannelSmartScheduleFixedOrderStatus,
) []channelSmartScheduleCachedRoute {
	if len(candidates) == 0 {
		return candidates
	}
	incumbent := 0
	if order.keepIncumbent() {
		if state := policy.fixedOrderState(pool); state != nil {
			incumbent = state.Active
		}
	}
	outside := len(order.ChannelIDs) + 1
	best, second, probes := 0, 0, 0
	var fallbackPriority int64
	var fallbackWeight float64
	fallbackCount := 0
	serving := false
	routes := make([]channelSmartScheduleCachedRoute, 0, len(candidates))
	ranks := make([]int, 0, len(candidates))
	for _, route := range candidates {
		rank := order.rank(route.channelId, runtime)
		if rank == 0 {
			if order.AllowFallback != nil && !*order.AllowFallback {
				continue
			}
			rank = outside
		}
		routes = append(routes, route)
		ranks = append(ranks, rank)
		switch route.stabilityState {
		case ChannelSmartScheduleStabilityProbing:
			if rank != outside {
				probes++
			}
		case "":
			if rank == outside {
				priority, weight := channelSmartScheduleCachedRouteRouting(route, true)
				if fallbackCount == 0 || priority > fallbackPriority {
					fallbackPriority, fallbackWeight, fallbackCount = priority, 0, 0
				}
				if priority == fallbackPriority {
					fallbackCount++
					fallbackWeight += float64(weight)
				}
			}
			if rank == incumbent {
				serving = true
			}
			if best == 0 || rank < best {
				second, best = best, rank
			} else if rank != best && (second == 0 || rank < second) {
				second = rank
			}
		}
	}
	if serving && best != incumbent {
		second, best = best, incumbent
	}
	// If only trials can serve, keep them ahead of all-degraded fallback.
	if best == 0 {
		trials := routes[:0]
		for i, route := range routes {
			if route.stabilityState != ChannelSmartScheduleStabilityProbing {
				continue
			}
			rank := ranks[i]
			if rank == outside {
				rank = 0
			}
			route.priority, route.logicalPriority = 0, 0
			route.weight, route.logicalWeight = ChannelSmartScheduleStabilityReleaseWeight, ChannelSmartScheduleStabilityReleaseWeight
			route.setFixedOrderStatus(statuses, ChannelSmartScheduleFixedOrderStatus{Rank: rank, Eligible: true, Active: true, Reason: "恢复试放"})
			trials = append(trials, route)
		}
		if len(trials) > 0 {
			return trials
		}
		return routes
	}
	highest := int64(outside + 1)
	kept := routes[:0]
	for i, route := range routes {
		rank := ranks[i]
		if route.stabilityState == ChannelSmartScheduleStabilityDegraded {
			continue
		}
		// Ignore any exploration overlay left by the previous automatic policy.
		route.temporaryTrafficKind, route.explorationMaxPromptTokens = "", 0
		priority, weight := int64(outside-rank+1), uint(100)
		status := ChannelSmartScheduleFixedOrderStatus{Rank: rank, Eligible: true, Reason: "备用"}
		switch {
		case rank == outside:
			if route.stabilityState != "" {
				continue
			}
			status.Rank, status.Reason = 0, "名单外备用"
			// Keep the automatic weight for affinity even when a listed
			// channel serves new requests. Only an all-zero top layer is uniform.
			p, w := channelSmartScheduleCachedRouteRouting(route, true)
			weight = w
			if best == outside && p == fallbackPriority {
				priority = highest
				status.Active, status.Reason = w > 0 || fallbackWeight == 0, "自动兜底"
				if status.Active && probes > 0 {
					// Preserve relative weights while reserving 1% for trials.
					share := 1 / float64(fallbackCount)
					if fallbackWeight > 0 {
						share = float64(w) / fallbackWeight
					}
					weight = max(1, uint(share*float64(99000*probes)+0.5))
				}
			}
			if w == 0 && !status.Active {
				status.Eligible, status.Reason = false, "名单外渠道权重为 0"
			}
		case route.stabilityState == ChannelSmartScheduleStabilityProbing:
			// Recovery is the only normal business traffic allowed to share
			// the incumbent's layer. All trials combined receive one percent.
			priority, weight = highest, 1
			if best == outside {
				weight = 1000
			}
			status.Reason = "恢复试放"
		case rank == best:
			priority = highest
			if probes > 0 {
				weight = uint(probes) * 99
			}
			status.Active, status.Reason = true, "当前主渠道"
		default:
			status.Next = rank == second
			if rank < best {
				status.Reason = "已关闭自动回切"
			}
		}
		route.priority, route.weight = priority, weight
		route.logicalPriority, route.logicalWeight = priority, weight
		route.setFixedOrderStatus(statuses, status)
		kept = append(kept, route)
	}
	return kept
}

func (route *channelSmartScheduleCachedRoute) setFixedOrderStatus(statuses map[int]ChannelSmartScheduleFixedOrderStatus, status ChannelSmartScheduleFixedOrderStatus) {
	if statuses == nil {
		return
	}
	if len(route.logicalMembers) == 0 {
		statuses[route.channelId] = status
		return
	}
	hasPositiveWeight := slices.ContainsFunc(route.logicalMembers, func(member channelSmartScheduleLogicalMember) bool {
		return member.weight > 0
	})
	for _, member := range route.logicalMembers {
		if hasPositiveWeight && member.weight == 0 {
			statuses[member.channelID] = ChannelSmartScheduleFixedOrderStatus{Rank: status.Rank, Reason: "组内权重为 0"}
			continue
		}
		statuses[member.channelID] = status
	}
}
