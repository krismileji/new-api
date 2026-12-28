package model

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
)

type channelSmartScheduleCachedRoute struct {
	channelId int
	// logicalChannelID is populated only for the transient logical-group
	// projection used by smart-schedule selection. Persisted route state and
	// the runtime route index remain keyed by physical channel_id.
	logicalChannelID                int64
	logicalRevision                 int64
	logicalMembers                  []channelSmartScheduleLogicalMember
	logicalPriority                 int64
	logicalWeight                   uint
	logicalOfficialPriority         int64
	logicalOfficialWeight           uint
	manualPrimaryUntil              int64
	priority                        int64
	weight                          uint
	officialPriority                int64
	officialWeight                  uint
	officialInherited               bool
	participates                    bool
	trafficPausedUntil              int64
	temporaryTrafficKind            string
	temporaryTrafficSince           int64
	stabilityState                  string
	stabilitySince                  int64
	degradedRank                    *channelSmartScheduleDegradedRank
	explorationMaxPromptTokens      int
	stabilityReleaseMaxPromptTokens int
}

func channelSmartScheduleCachedRouteRouting(
	route channelSmartScheduleCachedRoute,
	managedPool bool,
) (int64, uint) {
	if route.logicalChannelID > 0 {
		if managedPool {
			return route.logicalPriority, route.logicalWeight
		}
		return route.logicalOfficialPriority, route.logicalOfficialWeight
	}
	if managedPool {
		return route.priority, route.weight
	}
	if route.officialInherited {
		if channel := channelsIDM[route.channelId]; channel != nil {
			return channel.GetPriority(), uint(channel.GetWeight())
		}
	}
	if route.officialPriority == 0 && route.officialWeight == 0 &&
		(route.priority != 0 || route.weight != 0) {
		// Keep hand-built/legacy cache entries usable until the next full cache
		// rebuild populates the separate official routing fields.
		return route.priority, route.weight
	}
	return route.officialPriority, route.officialWeight
}

var channelSmartScheduleRouteCache map[string]map[string][]channelSmartScheduleCachedRoute
var channelLogicalSmartScheduleRoutingCache map[channelLogicalSmartScheduleRouteKey]channelLogicalSmartScheduleRouteOverlay

// channelSmartScheduleRouteCacheDirty tracks pools whose persisted state or
// logical membership changed after the last complete route snapshot. A dirty
// pool continues serving its previous immutable routes while one background
// rebuild is queued; it is never refreshed synchronously by a user request.
var channelSmartScheduleRouteCacheDirty map[channelSmartScheduleRoutePool]struct{}

func markChannelSmartScheduleRoutePoolDirty(group string, modelName string) {
	group = strings.TrimSpace(group)
	modelName = strings.TrimSpace(modelName)
	if group == "" || modelName == "" {
		return
	}
	channelSyncLock.Lock()
	if channelSmartScheduleRouteCacheDirty == nil {
		channelSmartScheduleRouteCacheDirty = make(map[channelSmartScheduleRoutePool]struct{})
	}
	markChannelSmartScheduleRouteSnapshotDirty()
	channelSmartScheduleRouteCacheDirty[channelSmartScheduleRoutePool{group: group, model: modelName}] = struct{}{}
	channelSyncLock.Unlock()
	signalChannelSmartScheduleRouteSnapshotDirty()
}

func markAllChannelSmartScheduleRoutePoolsDirty() {
	channelSyncLock.Lock()
	if channelSmartScheduleRouteCacheDirty == nil {
		channelSmartScheduleRouteCacheDirty = make(map[channelSmartScheduleRoutePool]struct{})
	}
	markChannelSmartScheduleRouteSnapshotDirty()
	for group, modelRoutes := range channelSmartScheduleRouteCache {
		for modelName := range modelRoutes {
			channelSmartScheduleRouteCacheDirty[channelSmartScheduleRoutePool{group: group, model: modelName}] = struct{}{}
		}
	}
	channelSyncLock.Unlock()
	signalChannelSmartScheduleRouteSnapshotDirty()
}

// RefreshChannelSmartScheduleRoutePoolCache reloads one route pool after a
// runtime overlay changes Ability routing or request-limit state.
func RefreshChannelSmartScheduleRoutePoolCache(group string, modelName string) error {
	if !common.MemoryCacheEnabled {
		return nil
	}
	group = strings.TrimSpace(group)
	modelName = strings.TrimSpace(modelName)
	if group == "" || modelName == "" {
		return nil
	}
	if channelSmartScheduleRefreshWorkerIsStarted() {
		markChannelSmartScheduleRoutePoolDirty(group, modelName)
		enqueueChannelSmartScheduleRefresh(channelSmartScheduleRefreshKey{group: group, model: modelName})
		return nil
	}
	channelCacheReloadLock.Lock()
	defer channelCacheReloadLock.Unlock()

	var abilities []*Ability
	if err := DB.Where(&Ability{Group: group, Model: modelName}).
		Order("channel_id ASC").Find(&abilities).Error; err != nil {
		return err
	}
	channelIds := make([]int, 0, len(abilities))
	for _, ability := range abilities {
		channelIds = append(channelIds, ability.ChannelId)
	}
	channels := make(map[int]*Channel, len(channelIds))
	if len(channelIds) > 0 {
		var poolChannels []*Channel
		if err := DB.Select("id", "status", "priority", "weight", "logical_channel_id").
			Where("id IN ?", channelIds).Find(&poolChannels).Error; err != nil {
			return err
		}
		for _, channel := range poolChannels {
			channels[channel.Id] = channel
		}
	}
	logicalIDs := make([]int64, 0)
	seenLogicalIDs := make(map[int64]struct{})
	for _, channel := range channels {
		if channel.LogicalChannelID == nil || *channel.LogicalChannelID <= 0 {
			continue
		}
		if _, exists := seenLogicalIDs[*channel.LogicalChannelID]; exists {
			continue
		}
		seenLogicalIDs[*channel.LogicalChannelID] = struct{}{}
		logicalIDs = append(logicalIDs, *channel.LogicalChannelID)
	}
	logicalRoutings, err := loadLogicalSmartScheduleRouteOverlays(logicalIDs, group, modelName)
	if err != nil {
		return err
	}
	var states []ChannelSmartScheduleRouteState
	if err := DB.Where("group_name = ? AND model_name = ?", group, modelName).
		Find(&states).Error; err != nil {
		return err
	}
	var pauses []ChannelSmartScheduleGroupPause
	if len(channelIds) > 0 {
		if err := DB.Where(
			"group_name = ? AND model_name = ? AND channel_id IN ? AND paused_until > ?",
			group, modelName, channelIds, common.GetTimestamp(),
		).Find(&pauses).Error; err != nil {
			return err
		}
	}
	refreshed := buildChannelSmartScheduleRouteCacheFromStates(abilities, channels, states, pauses)

	channelSyncLock.Lock()
	defer channelSyncLock.Unlock()
	if channelSmartScheduleRouteCache == nil {
		return nil
	}
	if channelLogicalSmartScheduleRoutingCache == nil {
		channelLogicalSmartScheduleRoutingCache = make(
			map[channelLogicalSmartScheduleRouteKey]channelLogicalSmartScheduleRouteOverlay,
		)
	}
	for key := range channelLogicalSmartScheduleRoutingCache {
		if key.group == group && key.model == modelName {
			delete(channelLogicalSmartScheduleRoutingCache, key)
		}
	}
	for key, routing := range logicalRoutings {
		channelLogicalSmartScheduleRoutingCache[key] = routing
	}
	modelRoutes := channelSmartScheduleRouteCache[group]
	previousRoutes := append([]channelSmartScheduleCachedRoute(nil), modelRoutes[modelName]...)
	poolRoutes := refreshed[group][modelName]
	if current := channelSmartScheduleLocalSnapshotMetadataCache; current != nil {
		updated := buildChannelSmartScheduleTrafficWindows(refreshed, logicalChannelRuntimeCache, logicalRoutings,
			current.TrafficWindows, time.Now().UnixMilli())
		metadata := *current
		metadata.TrafficWindows = make(channelSmartScheduleTrafficWindows, len(current.TrafficWindows)+1)
		maps.Copy(metadata.TrafficWindows, current.TrafficWindows)
		models := make(map[string]ChannelSmartScheduleTrafficWindow, len(current.TrafficWindows[group])+1)
		maps.Copy(models, current.TrafficWindows[group])
		models[modelName] = updated[group][modelName]
		metadata.TrafficWindows[group] = models
		channelSmartScheduleLocalSnapshotMetadataCache = &metadata
		currentChannelSmartScheduleTrafficPolicy().installFixedOrders(updated, false)
	}
	if len(poolRoutes) == 0 {
		if modelRoutes != nil {
			delete(modelRoutes, modelName)
			if len(modelRoutes) == 0 {
				delete(channelSmartScheduleRouteCache, group)
			}
		}
		refreshChannelSmartScheduleRuntimeRouteIndex(group, modelName, previousRoutes, nil)
		delete(channelSmartScheduleRouteCacheDirty, channelSmartScheduleRoutePool{group: group, model: modelName})
		enqueueChannelSmartScheduleRefresh(channelSmartScheduleRefreshKey{group: group, model: modelName})
		return nil
	}
	if modelRoutes == nil {
		modelRoutes = make(map[string][]channelSmartScheduleCachedRoute)
		channelSmartScheduleRouteCache[group] = modelRoutes
	}
	modelRoutes[modelName] = poolRoutes
	refreshChannelSmartScheduleRuntimeRouteIndex(group, modelName, previousRoutes, poolRoutes)
	delete(channelSmartScheduleRouteCacheDirty, channelSmartScheduleRoutePool{group: group, model: modelName})
	enqueueChannelSmartScheduleRefresh(channelSmartScheduleRefreshKey{group: group, model: modelName})
	return nil
}

func buildChannelSmartScheduleRouteCache(abilities []*Ability, channels map[int]*Channel) map[string]map[string][]channelSmartScheduleCachedRoute {
	var states []ChannelSmartScheduleRouteState
	if DB != nil && DB.Migrator().HasTable(&ChannelSmartScheduleRouteState{}) {
		if err := DB.
			Select(
				"channel_id", "group_name", "model_name", "participation_set", "excluded",
				"temporary_traffic_kind", "temporary_traffic_since", "stability_state", "stability_since",
				"exploration_max_prompt_tokens",
				"stability_release_max_prompt_tokens",
				"manual_primary_until",
				"last_schedule_score", "last_schedule_score_at", "rolling_stability_score", "rolling_stability_updated_at", "stability_saved_priority",
				"stability_saved_weight", "base_priority", "base_weight",
			).
			Where("participation_set = ? AND excluded = ?", true, false).
			Find(&states).Error; err != nil {
			common.SysError("load smart schedule managed pools failed: " + err.Error())
			return buildChannelSmartScheduleRouteCacheFromStates(abilities, channels, nil)
		}
	}
	groupPauses, err := loadActiveChannelSmartScheduleGroupPauses(DB, common.GetTimestamp())
	if err != nil {
		common.SysError("load smart schedule route pauses failed: " + err.Error())
	}
	return buildChannelSmartScheduleRouteCacheFromStates(abilities, channels, states, groupPauses)
}

func buildChannelSmartScheduleRouteCacheFromStates(
	abilities []*Ability,
	channels map[int]*Channel,
	states []ChannelSmartScheduleRouteState,
	groupPauses ...[]ChannelSmartScheduleGroupPause,
) map[string]map[string][]channelSmartScheduleCachedRoute {
	statesByPool := make(map[channelSmartScheduleRoutePool]map[int]ChannelSmartScheduleRouteState)
	for _, state := range states {
		if !state.Participates() {
			continue
		}
		pool := channelSmartScheduleRoutePool{group: state.GroupName, model: state.ModelName}
		if statesByPool[pool] == nil {
			statesByPool[pool] = make(map[int]ChannelSmartScheduleRouteState)
		}
		statesByPool[pool][state.ChannelId] = state
	}
	var pauses []ChannelSmartScheduleGroupPause
	if len(groupPauses) > 0 {
		pauses = groupPauses[0]
	}
	return buildChannelSmartScheduleRouteCacheWithStates(
		abilities,
		channels,
		statesByPool,
		channelSmartScheduleGroupPauseUntilByKey(pauses),
	)
}

func buildChannelSmartScheduleRouteCacheWithStates(
	abilities []*Ability,
	channels map[int]*Channel,
	statesByPool map[channelSmartScheduleRoutePool]map[int]ChannelSmartScheduleRouteState,
	pausedUntilByKey ...map[ChannelSmartScheduleRouteKey]int64,
) map[string]map[string][]channelSmartScheduleCachedRoute {
	groupPauseUntilByKey := map[ChannelSmartScheduleRouteKey]int64{}
	if len(pausedUntilByKey) > 0 && pausedUntilByKey[0] != nil {
		groupPauseUntilByKey = pausedUntilByKey[0]
	}
	cache := make(map[string]map[string][]channelSmartScheduleCachedRoute)
	for _, ability := range abilities {
		channel := channels[ability.ChannelId]
		if channel == nil || channel.Status != common.ChannelStatusEnabled || !ability.Enabled {
			continue
		}
		modelRoutes := cache[ability.Group]
		if modelRoutes == nil {
			modelRoutes = make(map[string][]channelSmartScheduleCachedRoute)
			cache[ability.Group] = modelRoutes
		}
		pool := channelSmartScheduleRoutePool{group: ability.Group, model: ability.Model}
		state := statesByPool[pool][ability.ChannelId]
		priority, weight := channelSmartScheduleAbilityRouting(*ability)
		officialPriority, officialWeight := channelAbilityRouting(*ability, channel)
		modelRoutes[ability.Model] = append(modelRoutes[ability.Model], channelSmartScheduleCachedRoute{
			channelId:             ability.ChannelId,
			priority:              priority,
			weight:                weight,
			officialPriority:      officialPriority,
			officialWeight:        officialWeight,
			officialInherited:     ability.Priority == nil,
			manualPrimaryUntil:    state.ManualPrimaryUntil,
			participates:          state.Participates(),
			temporaryTrafficSince: state.TemporaryTrafficSince,
			stabilitySince:        state.StabilitySince,
			degradedRank:          channelSmartScheduleDegradedRankFromState(state),
			trafficPausedUntil: groupPauseUntilByKey[channelSmartScheduleRouteKey(
				ability.ChannelId, ability.Group, ability.Model,
			)],
			temporaryTrafficKind:            state.TemporaryTrafficKind,
			stabilityState:                  state.StabilityState,
			explorationMaxPromptTokens:      state.ExplorationMaxPromptTokens,
			stabilityReleaseMaxPromptTokens: state.StabilityReleaseMaxPromptTokens,
		})
	}
	for _, modelRoutes := range cache {
		for modelName := range modelRoutes {
			sort.Slice(modelRoutes[modelName], func(i int, j int) bool {
				if modelRoutes[modelName][i].priority != modelRoutes[modelName][j].priority {
					return modelRoutes[modelName][i].priority > modelRoutes[modelName][j].priority
				}
				return modelRoutes[modelName][i].channelId < modelRoutes[modelName][j].channelId
			})
		}
	}
	return cache
}

// getRandomSatisfiedChannelByAbility uses smart-scheduling routing for managed
// pools and official channel routing for pools outside the smart-scheduling
// policy. Caller must hold channelSyncLock for reading.
func getRandomSatisfiedChannelByAbility(group string, modelName string, retry int, requestPath string, options ChannelSelectionOptions) (*Channel, bool, error) {
	return getRandomSatisfiedChannelByAbilityWithTrafficPolicy(
		group, modelName, retry, requestPath, options, currentChannelSmartScheduleTrafficPolicy(),
	)
}

func getRandomSatisfiedChannelByAbilityWithTrafficPolicy(
	group string,
	modelName string,
	retry int,
	requestPath string,
	options ChannelSelectionOptions,
	trafficPolicy *channelSmartScheduleTrafficPolicy,
) (*Channel, bool, error) {
	if channelSmartScheduleRouteCache == nil {
		if trafficPolicy != nil && trafficPolicy.managesAnyPool(
			group, channelSmartScheduleRouteModelNames(modelName),
		) {
			return nil, true, nil
		}
		return nil, false, nil
	}
	if logicalChannelRuntimeCache == nil && trafficPolicy != nil && IsLogicalChannelGroupingEnabled() {
		names := channelSmartScheduleRouteModelNames(modelName)
		if trafficPolicy.managesAnyPool(group, names) && channelSmartScheduleRouteNeedsRuntime(group, names) {
			return nil, true, ErrLogicalChannelRuntimeUnavailable
		}
	}
	selectionModelName := modelName
	managedPool := trafficPolicy != nil && trafficPolicy.managesPool(group, selectionModelName)
	selectedOptions := options.forPool(selectionModelName)
	routes := prepareChannelSmartScheduleCachedRoutes(
		channelSmartScheduleRouteCache[group][selectionModelName], group, selectionModelName,
		modelName, requestPath, selectedOptions, trafficPolicy, retry > 0, managedPool,
	)
	if len(routes) == 0 {
		normalizedModel := ratio_setting.RoutingMatchModelName(modelName)
		exactManaged := managedPool
		if normalizedModel != "" && normalizedModel != modelName && !trafficPolicy.strictFixedModel(group, modelName) {
			selectionModelName = normalizedModel
			managedPool = trafficPolicy.managesPool(group, selectionModelName)
			selectedOptions = options.forPool(selectionModelName)
			routes = prepareChannelSmartScheduleCachedRoutes(
				channelSmartScheduleRouteCache[group][selectionModelName], group, selectionModelName,
				modelName, requestPath, selectedOptions, trafficPolicy, retry > 0, managedPool,
			)
		}
		if len(routes) == 0 && retry <= 0 && !options.smartScheduleDegradedFallback && (exactManaged || managedPool) {
			options.smartScheduleDegradedFallback = true
			return getRandomSatisfiedChannelByAbilityWithTrafficPolicy(group, modelName, retry, requestPath, options, trafficPolicy)
		}
	}
	if len(routes) == 0 {
		return nil, true, nil
	}

	// Only priority-based retries need a sorted list of distinct layers.
	// On a first attempt track the highest effective layer as we go.
	targetPriority, _ := channelSmartScheduleCachedRouteRouting(routes[0], managedPool)
	if retry > 0 {
		priorities := make([]int64, 0)
		seen := make(map[int64]struct{})
		for i := range routes {
			priority, _ := channelSmartScheduleCachedRouteRouting(routes[i], managedPool)
			if _, ok := seen[priority]; ok {
				continue
			}
			seen[priority] = struct{}{}
			priorities = append(priorities, priority)
		}
		slices.Sort(priorities)
		targetPriority = priorities[max(0, len(priorities)-1-retry)]
	}
	// Keep only the indexes in this immutable pool; the weight picker
	// returns the selected value without interpreting it.
	indexes := make([]int, 0, len(routes))
	weights := make([]uint, 0, len(routes))
	for i := range routes {
		priority, weight := channelSmartScheduleCachedRouteRouting(routes[i], managedPool)
		if retry <= 0 && priority > targetPriority {
			targetPriority = priority
			indexes = indexes[:0]
			weights = weights[:0]
		}
		if priority == targetPriority {
			indexes = append(indexes, i)
			weights = append(weights, weight)
		}
	}
	selected, selectionErr := chooseChannelByWeights(indexes, weights)
	if selectionErr != nil {
		return nil, true, selectionErr
	}
	selectedRoute := &routes[selected]
	channelId, memberErr := selectLogicalSmartScheduleMemberID(*selectedRoute, logicalChannelRuntimeCache)
	if memberErr != nil {
		return nil, true, memberErr
	}
	channel := channelsIDM[channelId]
	if channel == nil {
		return nil, true, fmt.Errorf("数据库一致性错误，渠道# %d 不存在，请联系管理员修复", channelId)
	}
	source := "weighted"
	if managedPool {
		source = "smart_schedule"
	}
	recordChannelRoutingDecision(selectedOptions, *selectedRoute, channelId, group, selectionModelName, source, true, nil)
	return channel, true, nil
}

// channelSmartScheduleRouteNeedsRuntime reports whether the requested managed
// pools contain a logical route that needs the relation snapshot to choose a
// physical member. Physical smart-schedule routes remain selectable while the
// optional logical-group snapshot is rebuilding. Callers must hold
// channelSyncLock for reading.
func channelSmartScheduleRouteNeedsRuntime(group string, modelNames []string) bool {
	if channelSmartScheduleRouteCache == nil {
		return false
	}
	for _, modelName := range modelNames {
		for _, route := range channelSmartScheduleRouteCache[group][modelName] {
			if route.logicalChannelID > 0 && len(route.logicalMembers) > 0 {
				return true
			}
		}
	}
	return false
}

func prepareChannelSmartScheduleCachedRoutes(
	routes []channelSmartScheduleCachedRoute,
	group string,
	selectionModelName string,
	requestModelName string,
	requestPath string,
	options ChannelSelectionOptions,
	trafficPolicy *channelSmartScheduleTrafficPolicy,
	allowDegradedFallback bool,
	managedPool bool,
) []channelSmartScheduleCachedRoute {
	allowDegradedFallback = allowDegradedFallback || options.smartScheduleDegradedFallback
	routes = filterChannelSmartScheduleParticipatingCachedRoutes(
		routes, group, selectionModelName, trafficPolicy,
	)
	pool := channelSmartScheduleRoutePool{group, selectionModelName}
	if trafficPolicy.fixedOrder(pool).keepIncumbent() {
		available := filterChannelSmartScheduleCachedRouteAvailability(routes, "", requestModelName,
			ChannelSelectionOptions{ExcludedChannelIds: options.CooldownChannelIDs})
		full := coalesceChannelSmartScheduleLogicalRoutesWithRouting(available, logicalChannelRuntimeCache,
			group, selectionModelName, channelLogicalSmartScheduleRoutingCache)
		observeChannelSmartScheduleFixedOrder(full, logicalChannelRuntimeCache, pool, trafficPolicy, common.GetTimestamp())
	}
	routes = filterChannelSmartScheduleCachedRouteAvailability(
		routes, requestPath, requestModelName, options,
	)
	if managedPool {
		routes = coalesceChannelSmartScheduleLogicalRoutesWithRouting(
			routes, logicalChannelRuntimeCache, group, selectionModelName,
			channelLogicalSmartScheduleRoutingCache,
			allowDegradedFallback,
		)
	}
	routes, _ = projectChannelSmartScheduleTraffic(routes, logicalChannelRuntimeCache, pool, trafficPolicy, options, allowDegradedFallback, nil)
	if managedPool {
		routes = bestChannelSmartScheduleDegradedRoute(routes, common.GetTimestamp())
	}
	return routes
}

// Return the request's candidates and the pool distribution before size limits.
// Manual orders discard stale exploration limits as part of their projection.
// Automatic trials must share their budget only with other eligible traffic.
func projectChannelSmartScheduleTraffic(
	candidates []channelSmartScheduleCachedRoute, runtime *LogicalChannelRuntimeSnapshot,
	pool channelSmartScheduleRoutePool, policy *channelSmartScheduleTrafficPolicy,
	options ChannelSelectionOptions, allowDegradedFallback bool, statuses map[int]ChannelSmartScheduleFixedOrderStatus,
) (routes, distribution []channelSmartScheduleCachedRoute) {
	candidates = filterChannelSmartScheduleParticipatingCachedRoutes(candidates, pool.group, pool.model, policy)
	candidates = filterChannelSmartScheduleStableCachedRoutes(candidates, pool.group, pool.model, policy, allowDegradedFallback)
	if order := policy.fixedOrder(pool); order != nil {
		distribution = applyChannelSmartScheduleFixedOrder(candidates, runtime, pool, policy, order, statuses)
		return filterChannelSmartScheduleRequestLimits(distribution, options), distribution
	}
	routes = filterChannelSmartScheduleRequestLimits(candidates, options)
	if len(candidates) < 2 || !policy.managesPool(pool.group, pool.model) {
		return routes, candidates
	}
	for i := range candidates {
		if candidates[i].stabilityState != ChannelSmartScheduleStabilityProbing {
			continue
		}
		now := common.GetTimestamp()
		// Priority retries keep the original layers. Moving a P0 trial out
		// of a retry layer could leave only zero-weight degraded routes.
		if !allowDegradedFallback {
			routes = applyChannelSmartScheduleRecoveryTraffic(routes, now)
			if len(routes) == len(candidates) {
				return routes, routes
			}
		}
		return routes, applyChannelSmartScheduleRecoveryTraffic(candidates, now)
	}
	return routes, candidates
}

// A released route is stored at P0/W10. Give all recovery trials together
// one percent of the first healthy layer, even in a priority-based pool.
// Never change the published routes or the weights inside a logical group.
func applyChannelSmartScheduleRecoveryTraffic(routes []channelSmartScheduleCachedRoute, now int64) []channelSmartScheduleCachedRoute {
	var highest int64
	var total float64
	healthy, trials := 0, 0
	for i := range routes {
		route := &routes[i]
		switch route.stabilityState {
		case ChannelSmartScheduleStabilityProbing:
			trials++
		case "":
			if route.manualPrimaryUntil > now {
				return routes
			}
			priority, weight := channelSmartScheduleCachedRouteRouting(*route, true)
			if healthy == 0 || priority > highest {
				highest, total, healthy = priority, 0, 0
			}
			if priority == highest {
				total += float64(weight)
				healthy++
			}
		}
	}
	if trials == 0 || healthy == 0 {
		return routes
	}
	// Preserve uniform selection for an all-zero layer. Otherwise zero stays
	// zero. Bound the scaled sum below the picker's integer limit, leaving
	// room for rounding and a positive slot for even the smallest weight.
	uniform := total == 0
	if uniform {
		total = float64(healthy)
	}
	trialWeight := min(total, float64(math.MaxInt/200/trials))
	scale := 99 * float64(trials) * trialWeight / total
	projected := slices.Clone(routes)
	for i := range projected {
		route := &projected[i]
		priority, weight := channelSmartScheduleCachedRouteRouting(*route, true)
		switch {
		case route.stabilityState == ChannelSmartScheduleStabilityProbing:
			weight = uint(trialWeight)
		case route.stabilityState == "" && priority == highest:
			if uniform {
				weight = 1
			}
			if weight > 0 {
				weight = max(1, uint(float64(weight)*scale+0.5))
			}
		default:
			continue
		}
		route.priority, route.weight = highest, weight
		route.logicalPriority, route.logicalWeight = highest, weight
	}
	return projected
}

// Published routes are immutable. Reuse an unchanged slice (or a prefix)
// and only copy when a retained route follows a rejected one.
func matchingChannelSmartScheduleRoutes(
	routes []channelSmartScheduleCachedRoute,
	keep func(*channelSmartScheduleCachedRoute) bool,
) []channelSmartScheduleCachedRoute {
	prefix := 0
	var matched []channelSmartScheduleCachedRoute
	for i := range routes {
		if !keep(&routes[i]) {
			continue
		}
		if prefix == i {
			prefix++
			continue
		}
		if matched == nil {
			matched = make([]channelSmartScheduleCachedRoute, prefix, prefix+len(routes)-i)
			copy(matched, routes[:prefix])
		}
		matched = append(matched, routes[i])
	}
	if matched == nil {
		return routes[:prefix:prefix]
	}
	return matched
}

func filterChannelSmartScheduleCachedRoutes(routes []channelSmartScheduleCachedRoute, requestPath string, requestModel string, options ChannelSelectionOptions) []channelSmartScheduleCachedRoute {
	return filterChannelSmartScheduleRequestLimits(
		filterChannelSmartScheduleCachedRouteAvailability(routes, requestPath, requestModel, options),
		options,
	)
}

func filterChannelSmartScheduleCachedRouteAvailability(routes []channelSmartScheduleCachedRoute, requestPath string, requestModel string, options ChannelSelectionOptions) []channelSmartScheduleCachedRoute {
	if len(routes) == 0 {
		return nil
	}
	now := common.GetTimestamp()
	if len(options.Filters) == 0 && !options.HasExcludedChannels() {
		return matchingChannelSmartScheduleRoutes(routes, func(route *channelSmartScheduleCachedRoute) bool {
			channel := channelsIDM[route.channelId]
			return channel != nil && channel.Status == common.ChannelStatusEnabled && route.trafficPausedUntil <= now
		})
	}
	channelIds := make([]int, 0, len(routes))
	for i := range routes {
		route := &routes[i]
		channel := channelsIDM[route.channelId]
		if channel == nil || channel.Status != common.ChannelStatusEnabled || route.trafficPausedUntil > now {
			continue
		}
		channelIds = append(channelIds, route.channelId)
	}
	channelIds = options.eligibleChannelIDs(channelIds, requestModel)
	// Both filters only remove IDs, preserving order.
	if len(channelIds) == len(routes) {
		return routes
	}
	if len(channelIds) == 0 {
		return nil
	}
	filtered := make([]channelSmartScheduleCachedRoute, 0, len(channelIds))
	for i := range routes {
		if routes[i].channelId != channelIds[len(filtered)] {
			continue
		}
		filtered = append(filtered, routes[i])
		if len(filtered) == len(channelIds) {
			break
		}
	}
	return filtered
}
