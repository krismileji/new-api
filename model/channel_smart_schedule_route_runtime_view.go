package model

import (
	"context"
	"slices"
	"sort"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// ChannelSmartSchedulePoolKey identifies the group and model that share one routing policy.
type ChannelSmartSchedulePoolKey struct {
	Group, Model string
}

// Runtime views retain configuration/history separately from the fields that
// actually control selection. Every routing field comes from one published pool.
type ChannelSmartScheduleRouteRuntimeView struct {
	TrafficWindow        ChannelSmartScheduleTrafficWindow
	Priority             int64
	Weight               uint
	CandidateChannelId   int
	LogicalChannelId     int64
	LogicalRevision      int64
	LogicalMemberIds     []int
	LogicalMemberWeights []uint
	Participates         bool
	TrafficPausedUntil   int64
	State                *ChannelSmartScheduleRouteState
	Enabled              *bool
	ChannelStatus        *int
	RateLimitCoolingDown *bool
	DegradedFallback     bool
	FixedOrder           *ChannelSmartScheduleFixedOrderStatus
	FixedOrderCooldown   bool

	// Editor-only membership when the route is absent from the active candidate.
	OrderLogicalChannelId int64
}

func GetChannelSmartScheduleRouteRuntimeViewsWithContext(
	ctx context.Context, routes []ChannelSmartScheduleRoute,
	cooldownOptions ...map[ChannelSmartSchedulePoolKey][]int,
) (map[ChannelSmartScheduleRouteKey]ChannelSmartScheduleRouteRuntimeView, error) {
	views := make(map[ChannelSmartScheduleRouteKey]ChannelSmartScheduleRouteRuntimeView, len(routes))
	for _, route := range routes {
		state := route.State
		views[channelSmartScheduleRouteKey(route.ChannelId, route.Group, route.Model)] = ChannelSmartScheduleRouteRuntimeView{
			Priority: route.Priority, Weight: route.Weight, CandidateChannelId: route.ChannelId,
			Participates: state.Participates(), TrafficPausedUntil: route.TrafficPausedUntil, State: &state,
		}
	}
	if len(routes) == 0 {
		return views, nil
	}
	policy := currentChannelSmartScheduleTrafficPolicy()
	if common.MemoryCacheEnabled {
		channelSyncLock.RLock()
		defer channelSyncLock.RUnlock()
		// Pool maps can be replaced by a targeted refresh. Keep the lock for the
		// entire projection instead of retaining map references after unlocking.
		applyChannelSmartScheduleCachedRuntimeViews(views, routes, channelSmartScheduleRouteCache,
			channelsIDM, logicalChannelRuntimeCache, channelLogicalSmartScheduleRoutingCache, policy, cooldownOptions...)
		return views, nil
	}
	if DB == nil {
		return views, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	db := DB.WithContext(ctx)
	runtime, err := buildLogicalChannelRuntimeSnapshot(db)
	if err != nil {
		return nil, err
	}
	logicalIDs := make([]int64, 0, len(runtime.Groups))
	for id := range runtime.Groups {
		logicalIDs = append(logicalIDs, id)
	}
	overlays, err := loadLogicalSmartScheduleRouteOverlaysWithDB(db, logicalIDs, "", "")
	if err != nil {
		return nil, err
	}
	cache := make(map[string]map[string][]channelSmartScheduleCachedRoute)
	channels := make(map[int]*Channel, len(routes))
	for _, route := range routes {
		channels[route.ChannelId] = &Channel{Id: route.ChannelId, Status: route.ChannelStatus}
		if !route.Enabled {
			continue
		}
		if cache[route.Group] == nil {
			cache[route.Group] = make(map[string][]channelSmartScheduleCachedRoute)
		}
		cache[route.Group][route.Model] = append(cache[route.Group][route.Model], channelSmartScheduleCachedRoute{
			channelId: route.ChannelId, priority: route.Priority, weight: route.Weight,
			manualPrimaryUntil: route.State.ManualPrimaryUntil,
			participates:       route.State.Participates(), trafficPausedUntil: route.TrafficPausedUntil,
			stabilityState: route.State.StabilityState, stabilitySince: route.State.StabilitySince,
			degradedRank:         channelSmartScheduleDegradedRankFromState(route.State),
			temporaryTrafficKind: route.State.TemporaryTrafficKind, temporaryTrafficSince: route.State.TemporaryTrafficSince,
			explorationMaxPromptTokens:      route.State.ExplorationMaxPromptTokens,
			stabilityReleaseMaxPromptTokens: route.State.StabilityReleaseMaxPromptTokens,
		})
	}
	applyChannelSmartScheduleCachedRuntimeViews(views, routes, cache, channels, runtime, overlays, policy, cooldownOptions...)
	return views, nil
}

func applyChannelSmartScheduleCachedRuntimeViews(
	views map[ChannelSmartScheduleRouteKey]ChannelSmartScheduleRouteRuntimeView,
	routes []ChannelSmartScheduleRoute,
	cachedRoutes map[string]map[string][]channelSmartScheduleCachedRoute,
	cachedChannels map[int]*Channel,
	runtime *LogicalChannelRuntimeSnapshot,
	routings map[channelLogicalSmartScheduleRouteKey]channelLogicalSmartScheduleRouteOverlay,
	policy *channelSmartScheduleTrafficPolicy,
	cooldownOptions ...map[ChannelSmartSchedulePoolKey][]int,
) {
	now := common.GetTimestamp()
	var cooldowns map[ChannelSmartSchedulePoolKey][]int
	if len(cooldownOptions) > 0 {
		cooldowns = cooldownOptions[0]
	}
	pools := make(map[channelSmartScheduleRoutePool]bool)
	for _, row := range routes {
		pools[channelSmartScheduleRoutePool{group: row.Group, model: row.Model}] = true
	}
	physical := make(map[ChannelSmartScheduleRouteKey]channelSmartScheduleCachedRoute)
	candidates := make(map[ChannelSmartScheduleRouteKey]channelSmartScheduleCachedRoute)
	windows := make(map[channelSmartScheduleRoutePool]ChannelSmartScheduleTrafficWindow, len(pools))
	fixed := make(map[channelSmartScheduleRoutePool]map[int]ChannelSmartScheduleFixedOrderStatus)
	for pool := range pools {
		managed := policy != nil && policy.managesPool(pool.group, pool.model)
		poolCooldowns := cooldowns[ChannelSmartSchedulePoolKey{Group: pool.group, Model: pool.model}]
		coolingIDs := make(map[int]bool, len(poolCooldowns))
		for _, id := range poolCooldowns {
			coolingIDs[id] = true
		}
		available := make([]channelSmartScheduleCachedRoute, 0)
		for _, cached := range cachedRoutes[pool.group][pool.model] {
			key := channelSmartScheduleRouteKey(cached.channelId, pool.group, pool.model)
			physical[key] = cached
			if cooldowns != nil {
				view := views[key]
				cooling := coolingIDs[cached.channelId]
				view.RateLimitCoolingDown = &cooling
				views[key] = view
			}
			if managed && !cached.participates || cached.trafficPausedUntil > now {
				continue
			}
			if cachedChannels != nil {
				channel := cachedChannels[cached.channelId]
				if channel == nil || channel.Status != common.ChannelStatusEnabled {
					continue
				}
			}
			available = append(available, cached)
		}
		// Keep every candidate's shared state visible, including protected and
		// cooling members. Selection below uses the same cooldown-first fallback
		// order as a new request, without changing the published P/W values.
		poolCandidates := available
		if managed {
			poolCandidates = coalesceChannelSmartScheduleLogicalRoutesWithRouting(available, runtime, pool.group, pool.model, routings, true)
		}
		for _, candidate := range poolCandidates {
			if len(candidate.logicalMembers) == 0 {
				candidates[channelSmartScheduleRouteKey(candidate.channelId, pool.group, pool.model)] = candidate
				continue
			}
			for _, member := range candidate.logicalMembers {
				candidates[channelSmartScheduleRouteKey(member.channelID, pool.group, pool.model)] = candidate
			}
			// A protected member omitted before this revision has shared state
			// still belongs to the same logical candidate on the dashboard.
			if runtime == nil || len(runtime.Groups[candidate.logicalChannelID].Members) == len(candidate.logicalMembers) {
				continue
			}
			if _, shared := routings[channelLogicalSmartScheduleRouteKey{
				logicalID: candidate.logicalChannelID, revision: candidate.logicalRevision,
				group: pool.group, model: pool.model,
			}]; shared {
				continue
			}
			for _, member := range runtime.Groups[candidate.logicalChannelID].Members {
				key := channelSmartScheduleRouteKey(member.ChannelID, pool.group, pool.model)
				route, ok := physical[key]
				if !ok || !route.participates || route.trafficPausedUntil > now ||
					(route.stabilityState == "" && route.temporaryTrafficKind == "") {
					continue
				}
				if _, represented := candidates[key]; !represented {
					candidates[key] = candidate
				}
			}
		}
		var statuses map[int]ChannelSmartScheduleFixedOrderStatus
		if managed && policy.fixedOrder(pool) != nil {
			statuses = make(map[int]ChannelSmartScheduleFixedOrderStatus, len(available))
			fixed[pool] = statuses
		}
		var eligible []channelSmartScheduleCachedRoute
		if len(coolingIDs) > 0 {
			outsideCooldown := make([]channelSmartScheduleCachedRoute, 0, len(available))
			for _, route := range available {
				if !coolingIDs[route.channelId] {
					outsideCooldown = append(outsideCooldown, route)
				}
			}
			eligible = channelSmartScheduleMonitorEligibleCandidates(outsideCooldown, runtime, pool, routings, policy, statuses)
		}
		if len(eligible) == 0 {
			eligible = channelSmartScheduleMonitorEligibleCandidates(available, runtime, pool, routings, policy, statuses)
		}
		if managed {
			window := ChannelSmartScheduleTrafficWindow{Distribution: channelSmartScheduleDistribution(eligible, now)}
			if common.MemoryCacheEnabled && channelSmartScheduleLocalSnapshotMetadataCache != nil {
				published := channelSmartScheduleLocalSnapshotMetadataCache.TrafficWindows[pool.group][pool.model]
				window.SinceMs = published.SinceMs
			}
			windows[pool] = window
		}
		for _, candidate := range eligible {
			if len(candidate.logicalMembers) == 0 {
				candidates[channelSmartScheduleRouteKey(candidate.channelId, pool.group, pool.model)] = candidate
				continue
			}
			for _, member := range candidate.logicalMembers {
				candidates[channelSmartScheduleRouteKey(member.channelID, pool.group, pool.model)] = candidate
			}
		}
		if !managed || len(eligible) == 0 || eligible[0].stabilityState != ChannelSmartScheduleStabilityDegraded {
			continue
		}
		selected := bestChannelSmartScheduleDegradedRoute(eligible, now)[0]
		memberWeights := selected.logicalMembers
		if len(memberWeights) == 0 {
			memberWeights = []channelSmartScheduleLogicalMember{{channelID: selected.channelId, weight: 1}}
		}
		hasPositiveWeight := false
		for _, member := range memberWeights {
			hasPositiveWeight = hasPositiveWeight || member.weight > 0
		}
		for _, member := range memberWeights {
			if hasPositiveWeight && member.weight == 0 {
				continue
			}
			key := channelSmartScheduleRouteKey(member.channelID, pool.group, pool.model)
			view := views[key]
			view.DegradedFallback = true
			views[key] = view
		}
	}
	for _, row := range routes {
		key := channelSmartScheduleRouteKey(row.ChannelId, row.Group, row.Model)
		view := views[key]
		pool := channelSmartScheduleRoutePool{row.Group, row.Model}
		view.TrafficWindow = windows[pool]
		cached, exists := physical[key]
		managed := policy != nil && policy.managesPool(row.Group, row.Model)
		enabled := exists
		status := row.ChannelStatus
		if cachedChannels != nil {
			if channel := cachedChannels[row.ChannelId]; channel != nil {
				status = channel.Status
			} else {
				enabled = false
			}
		}
		view.Enabled, view.ChannelStatus = &enabled, &status
		view.TrafficPausedUntil = cached.trafficPausedUntil
		view.Priority, view.Weight = channelSmartScheduleCachedRouteRouting(cached, managed)
		view.Participates = exists && cached.participates
		if candidate, ok := candidates[key]; ok {
			view.Priority, view.Weight = channelSmartScheduleCachedRouteRouting(candidate, managed)
			view.Participates = cached.participates && candidate.participates
			view.CandidateChannelId = candidate.channelId
			view.LogicalChannelId, view.LogicalRevision = candidate.logicalChannelID, candidate.logicalRevision
			for _, member := range candidate.logicalMembers {
				view.LogicalMemberIds = append(view.LogicalMemberIds, member.channelID)
				view.LogicalMemberWeights = append(view.LogicalMemberWeights, member.weight)
			}
			_, sharedState := routings[channelLogicalSmartScheduleRouteKey{
				logicalID: candidate.logicalChannelID, revision: candidate.logicalRevision,
				group: row.Group, model: row.Model,
			}]
			if sharedState || candidate.logicalChannelID == 0 {
				cached = candidate
			} else if !slices.Contains(view.LogicalMemberIds, row.ChannelId) {
				view.Priority, view.Weight = 0, 0
			}
		}
		if identity, ok := identityFromRuntimeSnapshot(runtime, row.ChannelId); view.LogicalChannelId == 0 &&
			ok && identity.Revision > 0 && IsLogicalChannelGroupActive(runtime.Groups[identity.LogicalChannelID].Status) {
			view.OrderLogicalChannelId = identity.LogicalChannelID
		}
		// Historical scores and administrator configuration retain their database
		// values. Selection-affecting state always comes from the published cache,
		// including explicit empty values after protection has been removed.
		state := row.State
		state.ParticipationSet, state.Excluded = view.Participates, !view.Participates
		state.StabilityState, state.StabilitySince = cached.stabilityState, cached.stabilitySince
		state.TemporaryTrafficKind, state.TemporaryTrafficSince = cached.temporaryTrafficKind, cached.temporaryTrafficSince
		state.ExplorationMaxPromptTokens = cached.explorationMaxPromptTokens
		state.StabilityReleaseMaxPromptTokens = cached.stabilityReleaseMaxPromptTokens
		if statuses := fixed[pool]; statuses != nil {
			// Keep the original pin and sampling configuration on row.State;
			// neither controls requests in manual mode. Recovery trials still do.
			state.ManualPrimaryUntil = 0
			state.ManualPrimaryChannelRule = false
			state.ManualPrimaryAllowStabilityDegrade = false
			state.TemporaryTrafficKind = ""
			state.TemporaryTrafficSince = 0
			state.TemporaryTrafficTargetPercent = 0
			state.ExplorationMaxPromptTokens = 0
			state.SamplingCandidate = false
			decision := statuses[row.ChannelId]
			order := policy.fixedOrder(pool)
			if !decision.Eligible {
				decision.Rank = order.rank(row.ChannelId, runtime)
			}
			// The configured member can be absent from this model's routes.
			// Resolve its ID against this pool's order, never the editor's draft.
			if decision.Rank > 0 && (view.LogicalChannelId > 0 || view.OrderLogicalChannelId > 0) {
				decision.RankChannelID = order.ChannelIDs[decision.Rank-1]
			}
			if view.DegradedFallback {
				decision.Active, decision.Eligible, decision.Next = true, true, false
				decision.Reason = "全部可用渠道均已降级，按最近有效评分托底"
			} else if !decision.Eligible {
				switch {
				case status != common.ChannelStatusEnabled:
					decision.Reason = "渠道已禁用"
				case !enabled:
					decision.Reason = "模型路由已禁用"
				case !view.Participates:
					decision.Reason = "未参与智能调度"
				case view.TrafficPausedUntil > now:
					decision.Reason = "流量已暂停"
				case view.RateLimitCoolingDown != nil && *view.RateLimitCoolingDown:
					// Selection exclusions include the stability bridge. Only
					// the service snapshot can identify an actual upstream 429.
					view.FixedOrderCooldown = true
					decision.Reason = "冷却中"
				case state.StabilityState == ChannelSmartScheduleStabilityDegraded:
					decision.Reason = "稳定性降级中"
				case state.StabilityState == ChannelSmartScheduleStabilityProbing:
					decision.Reason = "稳定性试放中"
				case decision.Rank == 0 && order.AllowFallback != nil && !*order.AllowFallback:
					decision.Reason = "未列入固定顺序，名单外兜底未启用"
				case decision.Reason == "":
					decision.Reason = "未参与固定顺序调度"
				}
				view.Priority, view.Weight = 0, 0
			}
			view.FixedOrder = &decision
		}
		view.State = &state
		views[key] = view
	}
}

// Monitoring projects an initial request without request-specific exclusions
// or token limits. Keep normal logical members ahead of degraded fallback.
func channelSmartScheduleMonitorEligibleCandidates(
	physical []channelSmartScheduleCachedRoute,
	runtime *LogicalChannelRuntimeSnapshot,
	pool channelSmartScheduleRoutePool,
	routings map[channelLogicalSmartScheduleRouteKey]channelLogicalSmartScheduleRouteOverlay,
	policy *channelSmartScheduleTrafficPolicy,
	statuses map[int]ChannelSmartScheduleFixedOrderStatus,
) []channelSmartScheduleCachedRoute {
	if policy == nil || !policy.managesPool(pool.group, pool.model) {
		return physical
	}
	for _, fallback := range []bool{false, true} {
		candidates := coalesceChannelSmartScheduleLogicalRoutesWithRouting(physical, runtime, pool.group, pool.model, routings, fallback)
		clear(statuses)
		candidates, _ = projectChannelSmartScheduleTraffic(candidates, runtime, pool, policy, ChannelSelectionOptions{}, fallback, statuses)
		if len(candidates) > 0 {
			return candidates
		}
	}
	return nil
}

// The row inventory, effective fields and version are projected under one lock.
// A route removed in SQL may still serve requests until the next publication.
func GetChannelSmartScheduleMonitorRuntimeSnapshot(ctx context.Context, routes []ChannelSmartScheduleRoute, cooldownOptions ...map[ChannelSmartSchedulePoolKey][]int) (
	[]ChannelSmartScheduleRoute, map[ChannelSmartScheduleRouteKey]ChannelSmartScheduleRouteRuntimeView,
	ChannelSmartScheduleRouteSnapshotStatus, error,
) {
	if !common.MemoryCacheEnabled {
		views, err := GetChannelSmartScheduleRouteRuntimeViewsWithContext(ctx, routes, cooldownOptions...)
		status := ChannelSmartScheduleRouteSnapshotStatus{
			GeneratedAt:   common.GetTimestamp(),
			MaxAgeSeconds: int64(channelSmartScheduleRouteSnapshotMaxAgeDuration() / time.Second),
		}
		if err != nil {
			return nil, nil, status, err
		}
		for _, view := range views {
			if view.LogicalChannelId <= 0 {
				continue
			}
			observations, err := loadChannelLogicalScheduleObservations(DB.WithContext(ctx))
			if err != nil {
				return nil, nil, status, err
			}
			routes = append([]ChannelSmartScheduleRoute(nil), routes...)
			applyChannelLogicalScheduleObservations(routes, views, observations)
			break
		}
		status.Available = true
		return routes, views, status, nil
	}
	policy := currentChannelSmartScheduleTrafficPolicy()
	channelSyncLock.RLock()
	defer channelSyncLock.RUnlock()
	var rows []ChannelSmartScheduleRoute
	var observations []channelLogicalScheduleObservation
	status := channelSmartScheduleRouteSnapshotStatusLocked()
	monitorReady := channelSmartScheduleMonitorReadCache != nil && channelSmartScheduleMonitorReadCache.Revision == status.Revision
	if monitorReady {
		observations = channelSmartScheduleMonitorReadCache.LogicalObservations
	}
	if channelSmartScheduleUseSharedReadModel() && monitorReady {
		rows = cloneChannelSmartScheduleMonitorRoutes(channelSmartScheduleMonitorReadCache.Routes, "", "")
		economics := cloneChannelSmartScheduleMonitorEconomics(channelSmartScheduleMonitorReadCache.Economics)
		status.MonitorEconomics = &economics
	} else {
		rows = append([]ChannelSmartScheduleRoute(nil), routes...)
	}
	views := make(map[ChannelSmartScheduleRouteKey]ChannelSmartScheduleRouteRuntimeView, len(rows))
	seen := make(map[ChannelSmartScheduleRouteKey]bool, len(rows))
	for _, row := range rows {
		seen[channelSmartScheduleRouteKey(row.ChannelId, row.Group, row.Model)] = true
	}
	for group, models := range channelSmartScheduleRouteCache {
		for modelName, cached := range models {
			for _, route := range cached {
				key := channelSmartScheduleRouteKey(route.channelId, group, modelName)
				channel := channelsIDM[route.channelId]
				if seen[key] || channel == nil {
					continue
				}
				seen[key] = true
				rows = append(rows, ChannelSmartScheduleRoute{
					ChannelId: channel.Id, ChannelName: channel.Name, ChannelStatus: channel.Status,
					Group: group, Model: modelName,
					State: ChannelSmartScheduleRouteState{ChannelId: channel.Id, GroupName: group, ModelName: modelName},
				})
			}
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].Group != rows[j].Group {
			return rows[i].Group < rows[j].Group
		}
		if rows[i].Model != rows[j].Model {
			return rows[i].Model < rows[j].Model
		}
		return rows[i].ChannelId < rows[j].ChannelId
	})
	for _, row := range rows {
		views[channelSmartScheduleRouteKey(row.ChannelId, row.Group, row.Model)] = ChannelSmartScheduleRouteRuntimeView{
			CandidateChannelId: row.ChannelId,
		}
	}
	applyChannelSmartScheduleCachedRuntimeViews(views, rows, channelSmartScheduleRouteCache,
		channelsIDM, logicalChannelRuntimeCache, channelLogicalSmartScheduleRoutingCache, policy, cooldownOptions...)
	applyChannelLogicalScheduleObservations(rows, views, observations)
	if status.ProtectionMode {
		for key, view := range views {
			view.DegradedFallback = false
			view.FixedOrder = nil
			views[key] = view
		}
	}
	return rows, views, status, nil
}

// loadLogicalSmartScheduleRouteOverlaysWithDB is the context-aware read path
// used by monitoring. The scheduler's existing helper remains unchanged for
// callers that use the process-global database handle.
func loadLogicalSmartScheduleRouteOverlaysWithDB(
	db *gorm.DB,
	logicalIDs []int64,
	groupName string,
	modelName string,
) (map[channelLogicalSmartScheduleRouteKey]channelLogicalSmartScheduleRouteOverlay, error) {
	result := make(map[channelLogicalSmartScheduleRouteKey]channelLogicalSmartScheduleRouteOverlay)
	if db == nil || len(logicalIDs) == 0 || !IsLogicalChannelGroupingEnabled() ||
		!db.Migrator().HasTable(&ChannelLogicalSmartScheduleRouteState{}) {
		return result, nil
	}
	var rows []ChannelLogicalSmartScheduleRouteState
	query := db.Where("logical_group_id IN ?", logicalIDs)
	if groupName != "" {
		query = query.Where("group_name = ?", groupName)
	}
	if modelName != "" {
		query = query.Where("model_name = ?", modelName)
	}
	if err := query.Find(&rows).Error; err != nil {
		return nil, err
	}
	return logicalSmartScheduleRouteOverlaysFromStates(rows)
}
