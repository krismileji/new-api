package model

import (
	"slices"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
)

type ChannelSmartScheduleAffinityStatus int

const (
	ChannelSmartScheduleAffinityInvalid ChannelSmartScheduleAffinityStatus = iota
	ChannelSmartScheduleAffinityEligible
	ChannelSmartScheduleAffinityTemporarilyUnavailable
	channelSmartScheduleTemporaryRetryOnly
)

// ChannelSmartScheduleAffinityEligibility applies the strict participation
// gate to managed pools and preserves official affinity for other pools.
func ChannelSmartScheduleAffinityEligibility(
	group string,
	modelName string,
	channelId int,
	requestPath string,
	options ...ChannelSelectionOptions,
) ChannelSmartScheduleAffinityStatus {
	_, status, _ := resolveChannelSmartScheduleAffinity(group, modelName, channelId, requestPath, channelSelectionOptions(options), false)
	if status == channelSmartScheduleTemporaryRetryOnly {
		return ChannelSmartScheduleAffinityTemporarilyUnavailable
	}
	return status
}

// ChannelSmartScheduleSameChannelRetryEligibility checks the exact physical
// member, never a sibling. Sampling and recovery traffic may retry within
// the same request after a live cooldown check, but cannot bind a session.
func ChannelSmartScheduleSameChannelRetryEligibility(
	group, modelName string, channelID int, requestPath string, options ChannelSelectionOptions,
) (eligible, temporary bool) {
	_, status, _ := resolveChannelSmartScheduleAffinity(group, modelName, channelID, requestPath, options, false)
	temporary = status == channelSmartScheduleTemporaryRetryOnly
	return status == ChannelSmartScheduleAffinityEligible || temporary, temporary
}

// ChannelSmartScheduleAffinityCandidateEligibilityExcluding checks the
// logical candidate represented by the binding. Exclusions stay
// physical so one Key's cooldown does not invalidate its sibling Keys.
func ChannelSmartScheduleAffinityCandidateEligibilityExcluding(
	group string,
	modelName string,
	preferredChannelID int,
	requestPath string,
	excludedChannelIDs map[int]struct{},
	options ...ChannelSelectionOptions,
) ChannelSmartScheduleAffinityStatus {
	selection := channelSelectionOptions(options)
	selection.ObserveRouting = nil
	_, status, _ := SelectChannelSmartScheduleAffinity(group, modelName, preferredChannelID, requestPath, excludedChannelIDs, selection)
	return status
}

// SelectChannelSmartScheduleAffinityMember selects an eligible member by
// weight. Only legacy bindings infer their group from a physical channel.
// Explicit physical pins do not call this function.
func SelectChannelSmartScheduleAffinityMember(
	group string,
	modelName string,
	preferredChannelID int,
	requestPath string,
	options ...ChannelSelectionOptions,
) (*Channel, error) {
	return SelectChannelSmartScheduleAffinityMemberExcluding(
		group, modelName, preferredChannelID, requestPath, nil, options...,
	)
}

// SelectChannelSmartScheduleAffinityMemberExcluding reselects the physical
// Key inside one affinity-pinned logical candidate while preserving member
// weights. Exclusions are physical-channel conditions such as 429 cooldowns.
func SelectChannelSmartScheduleAffinityMemberExcluding(
	group string,
	modelName string,
	preferredChannelID int,
	requestPath string,
	excludedChannelIDs map[int]struct{},
	options ...ChannelSelectionOptions,
) (*Channel, error) {
	selected, _, err := SelectChannelSmartScheduleAffinity(group, modelName, preferredChannelID, requestPath, excludedChannelIDs, channelSelectionOptions(options))
	return selected, err
}

// SelectChannelSmartScheduleAffinity returns the selected member and the
// binding's availability from one filtered pool. A temporary failure must
// preserve the session binding for the next request.
func SelectChannelSmartScheduleAffinity(
	group, modelName string, preferredChannelID int, requestPath string,
	excludedChannelIDs map[int]struct{}, options ChannelSelectionOptions,
) (*Channel, ChannelSmartScheduleAffinityStatus, error) {
	if len(excludedChannelIDs) > 0 {
		options.ExcludedChannelIds = slices.Clone(options.ExcludedChannelIds)
		for id := range excludedChannelIDs {
			options.ExcludedChannelIds = append(options.ExcludedChannelIds, id)
			options.CooldownChannelIDs = append(options.CooldownChannelIDs, id)
		}
	}
	return resolveChannelSmartScheduleAffinity(group, modelName, preferredChannelID, requestPath, options, true)
}

type channelAffinityPool struct {
	routes             []channelSmartScheduleCachedRoute
	distributionRoutes []channelSmartScheduleCachedRoute
	runtime            *LogicalChannelRuntimeSnapshot
	channels           map[int]*Channel
	known              bool
}

func resolveChannelSmartScheduleAffinity(
	group, modelName string, preferredID int, requestPath string,
	options ChannelSelectionOptions, selectMember bool,
) (*Channel, ChannelSmartScheduleAffinityStatus, error) {
	group, modelName = strings.TrimSpace(group), strings.TrimSpace(modelName)
	modelNames := channelSmartScheduleRouteModelNames(modelName)
	if group == "" || len(modelNames) == 0 || preferredID <= 0 {
		return nil, ChannelSmartScheduleAffinityInvalid, ErrLogicalChannelSelectionNoAvailableMembers
	}
	if requestPath != "" && requestPathFromChannelFilters(options.Filters) != requestPath {
		options.Filters = append(slices.Clone(options.Filters), dto.ChannelFilter{Kind: dto.FilterRequestPath, RequestPath: requestPath})
	}
	trafficPolicy := currentChannelSmartScheduleTrafficPolicy()
	boundGroup := options.AffinityLogicalChannelID
	groupingEnabled := IsLogicalChannelGroupingEnabled()
	if len(modelNames) > 1 && trafficPolicy.strictFixedModel(group, modelName) {
		modelNames = modelNames[:1]
	}
	if trafficPolicy == nil || !trafficPolicy.managesAnyPool(group, modelNames) {
		if slices.Contains(options.ExcludedChannelIds, preferredID) {
			return nil, ChannelSmartScheduleAffinityTemporarilyUnavailable, ErrLogicalChannelSelectionNoAvailableMembers
		}
		paused, err := channelSmartScheduleAffinityRoutePaused(group, modelNames, preferredID)
		if err != nil || paused {
			return nil, ChannelSmartScheduleAffinityTemporarilyUnavailable, ErrLogicalChannelSelectionNoAvailableMembers
		}
		channel, err := CacheGetChannel(preferredID)
		// A pool leaving smart scheduling may still serve the last physical
		// member, but must not follow it into a different logical group.
		if boundGroup > 0 && !channelBelongsToAffinityGroup(channel, boundGroup) {
			return nil, ChannelSmartScheduleAffinityTemporarilyUnavailable, ErrLogicalChannelSelectionNoAvailableMembers
		}
		if err != nil || channel == nil || channel.Status != common.ChannelStatusEnabled ||
			!IsChannelEnabledForGroupModel(group, modelName, preferredID) {
			return nil, ChannelSmartScheduleAffinityInvalid, ErrLogicalChannelSelectionNoAvailableMembers
		}
		// A session can mix request types. A WebSocket-only constraint, for
		// example, must not erase a binding that still works for HTTP.
		if matches, _ := ChannelSatisfiesFilters(channel, modelName, options.Filters); !matches {
			return nil, ChannelSmartScheduleAffinityTemporarilyUnavailable, ErrLogicalChannelSelectionNoAvailableMembers
		}
		if selectMember {
			recordChannelRoutingDecision(options, channelSmartScheduleCachedRoute{channelId: preferredID}, preferredID, group, modelName, "affinity", false, nil)
		}
		return channel, ChannelSmartScheduleAffinityEligible, nil
	}

	cached := common.MemoryCacheEnabled
	var identity LogicalChannelIdentity
	if cached {
		if channelSmartScheduleRefreshWorkerIsStarted() && !channelSmartScheduleRouteSnapshotUsable(time.Now()) {
			return nil, ChannelSmartScheduleAffinityTemporarilyUnavailable, ErrChannelSmartScheduleRouteSnapshotUnavailable
		}
		channelSyncLock.RLock()
		defer channelSyncLock.RUnlock()
		if channelSmartScheduleRouteCache == nil {
			return nil, ChannelSmartScheduleAffinityTemporarilyUnavailable, ErrChannelSmartScheduleRouteSnapshotUnavailable
		}
		if selectMember && boundGroup == 0 && groupingEnabled {
			if logicalChannelRuntimeCache == nil && channelSmartScheduleRouteNeedsRuntime(group, modelNames) {
				return nil, ChannelSmartScheduleAffinityTemporarilyUnavailable, ErrLogicalChannelRuntimeUnavailable
			}
			identity, _ = identityFromRuntimeSnapshot(logicalChannelRuntimeCache, preferredID)
		}
	} else if selectMember && boundGroup == 0 && groupingEnabled {
		var err error
		identity, err = ResolveChannelLogicalIdentity(preferredID)
		if err != nil {
			return nil, ChannelSmartScheduleAffinityInvalid, err
		}
	}

	known := boundGroup > 0 || identity.Revision > 0 || slices.Contains(options.ExcludedChannelIds, preferredID)
	for _, poolModel := range modelNames {
		poolOptions := options.forPool(poolModel)
		known = known || slices.Contains(poolOptions.CooldownChannelIDs, preferredID)
		managed := trafficPolicy.managesPool(group, poolModel)
		var pool channelAffinityPool
		if cached {
			pool.channels, pool.runtime = channelsIDM, logicalChannelRuntimeCache
			raw := channelSmartScheduleRouteCache[group][poolModel]
			for _, route := range raw {
				if route.channelId == preferredID && (!managed || route.participates) {
					pool.known = true
					break
				}
			}
			pool.routes = prepareChannelSmartScheduleCachedRoutes(raw, group, poolModel, modelName, requestPath, poolOptions, trafficPolicy, false, managed)
		} else {
			var err error
			pool, err = channelAffinityDatabasePool(group, modelName, poolModel, preferredID, poolOptions, trafficPolicy)
			if err != nil {
				return nil, ChannelSmartScheduleAffinityTemporarilyUnavailable, err
			}
		}
		known = known || pool.known
		if len(pool.routes) == 0 {
			continue
		}
		// A disabled group no longer provides a shared candidate. Keep
		// every normal route filter and only allow its original member.
		if boundGroup > 0 && (!managed || !groupingEnabled ||
			(pool.runtime != nil && pool.runtime.Groups[boundGroup].Status == ChannelLogicalGroupStatusDisabled)) {
			if !channelBelongsToAffinityGroup(pool.channels[preferredID], boundGroup) {
				return nil, ChannelSmartScheduleAffinityTemporarilyUnavailable, ErrLogicalChannelSelectionNoAvailableMembers
			}
			boundGroup = 0
			options.AffinityLogicalChannelID = 0
		}
		manual := trafficPolicy.fixedOrder(channelSmartScheduleRoutePool{group, poolModel}) != nil
		if !selectMember {
			// Same-channel retries require the exact physical member.
			status := channelSmartScheduleCandidateAffinityStatus(pool.routes, preferredID, managed, manual, options)
			if status == ChannelSmartScheduleAffinityInvalid && known {
				status = ChannelSmartScheduleAffinityTemporarilyUnavailable
			}
			return nil, status, nil
		}
		for _, route := range pool.routes {
			if boundGroup > 0 {
				// Use the current revision of the original group. Its former
				// physical member may have moved or been deleted entirely.
				if route.logicalChannelID != boundGroup {
					continue
				}
			} else if route.logicalChannelID == 0 {
				if route.channelId != preferredID {
					continue
				}
			} else if identity.Revision == 0 || route.logicalChannelID != identity.LogicalChannelID || route.logicalRevision != identity.Revision {
				continue
			}
			memberID, err := selectLogicalSmartScheduleMemberID(route, pool.runtime)
			if err != nil {
				return nil, ChannelSmartScheduleAffinityTemporarilyUnavailable, err
			}
			if channelSmartScheduleCandidateAffinityStatus(pool.routes, memberID, managed, manual, options) != ChannelSmartScheduleAffinityEligible {
				return nil, ChannelSmartScheduleAffinityTemporarilyUnavailable, ErrLogicalChannelSelectionNoAvailableMembers
			}
			recordChannelRoutingDecision(poolOptions, route, memberID, group, poolModel, "affinity", cached, pool.distributionRoutes)
			return pool.channels[memberID], ChannelSmartScheduleAffinityEligible, nil
		}
		// An exact model pool with candidates takes precedence over aliases.
		break
	}
	if known {
		return nil, ChannelSmartScheduleAffinityTemporarilyUnavailable, ErrLogicalChannelSelectionNoAvailableMembers
	}
	return nil, ChannelSmartScheduleAffinityInvalid, ErrLogicalChannelSelectionNoAvailableMembers
}

func channelBelongsToAffinityGroup(channel *Channel, logicalID int64) bool {
	return channel != nil && channel.LogicalChannelID != nil && *channel.LogicalChannelID == logicalID
}

func channelSmartScheduleAffinityRoutePaused(
	group string,
	modelNames []string,
	channelId int,
) (bool, error) {
	now := common.GetTimestamp()
	if common.MemoryCacheEnabled {
		channelSyncLock.RLock()
		defer channelSyncLock.RUnlock()
		if channelSmartScheduleRouteCache == nil {
			return false, nil
		}
		for _, modelName := range modelNames {
			for _, route := range channelSmartScheduleRouteCache[group][modelName] {
				if route.channelId == channelId && route.trafficPausedUntil > now {
					return true, nil
				}
			}
		}
		return false, nil
	}
	if DB == nil || !DB.Migrator().HasTable(&ChannelSmartScheduleGroupPause{}) {
		return false, nil
	}
	for _, modelName := range modelNames {
		pausedChannelIDs, err := loadActiveChannelSmartSchedulePausedChannelIds(
			DB, group, modelName, []int{channelId}, now,
		)
		if err != nil {
			return false, err
		}
		if _, paused := pausedChannelIDs[channelId]; paused {
			return true, nil
		}
	}
	return false, nil
}

func channelAffinityDatabasePool(
	group, requestModelName, candidateModel string,
	channelID int,
	selectionOptions ChannelSelectionOptions,
	trafficPolicy *channelSmartScheduleTrafficPolicy,
) (channelAffinityPool, error) {
	var pool channelAffinityPool
	var abilities []Ability
	if err := DB.Where(&Ability{Group: group, Model: candidateModel, Enabled: true}).Find(&abilities).Error; err != nil {
		return pool, err
	}
	var err error
	abilities, err = filterChannelSmartScheduleParticipatingAbilities(abilities, group, candidateModel, trafficPolicy)
	if err != nil {
		return pool, err
	}
	if len(abilities) == 0 {
		return pool, nil
	}
	pool.known = containsAbilityChannel(abilities, channelID)
	channelIDs := make([]int, 0, len(abilities))
	for _, ability := range abilities {
		channelIDs = append(channelIDs, ability.ChannelId)
	}
	paused, err := loadActiveChannelSmartSchedulePausedChannelIds(DB, group, candidateModel, channelIDs, common.GetTimestamp())
	if err != nil {
		return pool, err
	}
	var channels []Channel
	if err := DB.Where("id IN ? AND status = ?", channelIDs, common.ChannelStatusEnabled).Find(&channels).Error; err != nil {
		return pool, err
	}
	channelByID := make(map[int]*Channel, len(channels))
	key := channelSmartScheduleRoutePool{group, candidateModel}
	observePool := trafficPolicy.fixedOrder(key).keepIncumbent()
	excluded := make(map[int]bool)
	for index := range channels {
		channel := &channels[index]
		if matches, _ := ChannelSatisfiesFilters(channel, requestModelName, selectionOptions.Filters); matches {
			channelByID[channel.Id] = channel
		} else if observePool {
			channelByID[channel.Id] = channel
			excluded[channel.Id] = true
		}
	}
	allowedIDs := filterChannelIDsBySelectionOptions(channelIDs, selectionOptions)
	allowed := make(map[int]bool, len(allowedIDs))
	for _, id := range allowedIDs {
		allowed[id] = true
	}
	available := make([]Ability, 0, len(abilities))
	for _, ability := range abilities {
		_, isPaused := paused[ability.ChannelId]
		if (observePool || allowed[ability.ChannelId]) && !isPaused && channelByID[ability.ChannelId] != nil {
			available = append(available, ability)
			if !allowed[ability.ChannelId] {
				excluded[ability.ChannelId] = true
			}
		}
	}
	routes, runtime, err := channelSmartScheduleDatabaseRoutes(available, channelByID, group, candidateModel, trafficPolicy, selectionOptions, excluded, false)
	if err != nil {
		return pool, err
	}
	routes, distribution := projectChannelSmartScheduleTraffic(routes, runtime, key, trafficPolicy, selectionOptions, false, nil)
	if len(channelByID) == len(channels) && len(excluded) == 0 {
		pool.distributionRoutes = distribution
	}
	if len(routes) == 0 {
		return pool, nil
	}
	pool.routes, pool.runtime, pool.channels = routes, runtime, channelByID
	return pool, nil
}

// Rankings govern new sessions. A healthy binding survives re-ranking unless
// an administrator explicitly pinned a primary in this automatic pool.
func channelSmartScheduleCandidateAffinityStatus(
	routes []channelSmartScheduleCachedRoute, channelID int, managed, manual bool, options ChannelSelectionOptions,
) ChannelSmartScheduleAffinityStatus {
	var preferred *channelSmartScheduleCachedRoute
	highestPriority := int64(0)
	highestSet := false
	positiveWeight := false
	hasPinnedPrimary := false
	now := common.GetTimestamp()
	for index := range routes {
		route := &routes[index]
		if !manual && route.manualPrimaryUntil > now && route.stabilityState == "" {
			hasPinnedPrimary = true
		}
		priority, weight := channelSmartScheduleCachedRouteRouting(*route, managed)
		if !highestSet || priority > highestPriority {
			highestPriority, highestSet, positiveWeight = priority, true, weight > 0
		} else if priority == highestPriority && weight > 0 {
			positiveWeight = true
		}
		if route.logicalChannelID == 0 && route.channelId == channelID {
			preferred = route
		}
		for _, member := range route.logicalMembers {
			if member.channelID == channelID {
				preferred = route
			}
		}
	}
	if preferred == nil {
		return ChannelSmartScheduleAffinityInvalid
	}
	if options.AffinityLogicalChannelID > 0 && preferred.logicalChannelID != options.AffinityLogicalChannelID {
		return ChannelSmartScheduleAffinityTemporarilyUnavailable
	}
	if !managed {
		return ChannelSmartScheduleAffinityEligible
	}
	priority, weight := channelSmartScheduleCachedRouteRouting(*preferred, true)
	if hasPinnedPrimary && priority != highestPriority {
		return ChannelSmartScheduleAffinityTemporarilyUnavailable
	}
	// A zero weight is selectable only in the selector's all-zero top layer.
	if weight == 0 && (priority != highestPriority || positiveWeight) {
		return ChannelSmartScheduleAffinityTemporarilyUnavailable
	}
	if len(preferred.logicalMembers) > 0 {
		memberWeight := uint(0)
		positiveMember := false
		for _, member := range preferred.logicalMembers {
			positiveMember = positiveMember || member.weight > 0
			if member.channelID == channelID {
				memberWeight = member.weight
			}
		}
		if memberWeight == 0 && positiveMember {
			return ChannelSmartScheduleAffinityTemporarilyUnavailable
		}
	}
	if preferred.stabilityState != "" && preferred.stabilityState != ChannelSmartScheduleStabilityProbing {
		return ChannelSmartScheduleAffinityTemporarilyUnavailable
	}
	if preferred.stabilityState == ChannelSmartScheduleStabilityProbing || preferred.temporaryTrafficKind != "" {
		if slices.Contains(options.CooldownChannelIDs, channelID) || shouldAvoidChannelSmartScheduleRoute(
			preferred.temporaryTrafficKind, preferred.stabilityState,
			preferred.explorationMaxPromptTokens, preferred.stabilityReleaseMaxPromptTokens, options,
		) {
			return ChannelSmartScheduleAffinityTemporarilyUnavailable
		}
		return channelSmartScheduleTemporaryRetryOnly
	}
	return ChannelSmartScheduleAffinityEligible
}

func containsAbilityChannel(abilities []Ability, channelId int) bool {
	for _, ability := range abilities {
		if ability.ChannelId == channelId {
			return true
		}
	}
	return false
}

func containsChannelSmartScheduleCachedRoute(routes []channelSmartScheduleCachedRoute, channelId int) bool {
	for _, route := range routes {
		if route.channelId == channelId {
			return true
		}
	}
	return false
}
