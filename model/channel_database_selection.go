package model

import (
	"slices"
	"sort"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
)

func getRandomSatisfiedChannelWithoutCache(
	group string,
	modelName string,
	retry int,
	requestPath string,
	options ChannelSelectionOptions,
) (*Channel, error) {
	return getRandomSatisfiedChannelWithoutCacheWithTrafficPolicy(
		group, modelName, retry, requestPath, options, currentChannelSmartScheduleTrafficPolicy(),
	)
}

func getRandomSatisfiedChannelWithoutCacheWithTrafficPolicy(
	group string,
	modelName string,
	retry int,
	requestPath string,
	options ChannelSelectionOptions,
	trafficPolicy *channelSmartScheduleTrafficPolicy,
) (*Channel, error) {
	channel, err := getChannelFromDatabasePoolWithTrafficPolicy(
		group, modelName, modelName, retry, requestPath, options, trafficPolicy,
	)
	if err != nil || channel != nil {
		return channel, err
	}

	matchingModelName := ratio_setting.RoutingMatchModelName(modelName)
	if matchingModelName != "" && matchingModelName != modelName && !trafficPolicy.strictFixedModel(group, modelName) {
		channel, err = getChannelFromDatabasePoolWithTrafficPolicy(
			group, matchingModelName, modelName, retry, requestPath, options, trafficPolicy,
		)
		if err != nil || channel != nil {
			return channel, err
		}
	}
	if !options.smartScheduleDegradedFallback && trafficPolicy.managesAnyPool(group, channelSmartScheduleRouteModelNames(modelName)) {
		options.smartScheduleDegradedFallback = true
		return getRandomSatisfiedChannelWithoutCacheWithTrafficPolicy(group, modelName, retry, requestPath, options, trafficPolicy)
	}
	return nil, nil
}

func getChannelFromDatabasePool(
	group string,
	poolModelName string,
	requestModelName string,
	retry int,
	requestPath string,
	options ChannelSelectionOptions,
) (*Channel, error) {
	return getChannelFromDatabasePoolWithTrafficPolicy(
		group, poolModelName, requestModelName, retry, requestPath, options,
		currentChannelSmartScheduleTrafficPolicy(),
	)
}

func getChannelFromDatabasePoolWithTrafficPolicy(
	group string,
	poolModelName string,
	requestModelName string,
	retry int,
	requestPath string,
	options ChannelSelectionOptions,
	trafficPolicy *channelSmartScheduleTrafficPolicy,
) (*Channel, error) {
	query := DB.Model(&Ability{}).
		Where(commonGroupCol+" = ? AND model = ? AND enabled = ?", group, poolModelName, true)
	pool := channelSmartScheduleRoutePool{group, poolModelName}
	observePool := trafficPolicy.fixedOrder(pool).keepIncumbent()
	if !observePool {
		query = applyChannelSelectionOptions(query, options)
	}

	var abilities []Ability
	if err := query.
		Order("priority DESC").
		Order("channel_id ASC").
		Find(&abilities).Error; err != nil {
		return nil, err
	}
	if len(abilities) == 0 {
		return nil, nil
	}
	var err error
	abilities, err = filterChannelSmartScheduleParticipatingAbilities(
		abilities, group, poolModelName, trafficPolicy,
	)
	if err != nil || len(abilities) == 0 {
		return nil, err
	}

	channelIds := make([]int, len(abilities))
	for index := range abilities {
		channelIds[index] = abilities[index].ChannelId
	}
	pausedChannelIds, err := loadActiveChannelSmartSchedulePausedChannelIds(
		DB, group, poolModelName, channelIds, common.GetTimestamp(),
	)
	if err != nil {
		return nil, err
	}
	var channels []Channel
	if err := DB.
		Where("id IN ? AND status = ?", channelIds, common.ChannelStatusEnabled).
		Find(&channels).Error; err != nil {
		return nil, err
	}
	channelById := make(map[int]*Channel, len(channels))
	for index := range channels {
		channelById[channels[index].Id] = &channels[index]
	}

	available := make([]Ability, 0, len(abilities))
	excluded := make(map[int]bool)
	filteredForRequest := false
	for _, ability := range abilities {
		if _, paused := pausedChannelIds[ability.ChannelId]; paused {
			continue
		}
		channel := channelById[ability.ChannelId]
		if channel == nil {
			continue
		}
		if observePool && slices.Contains(options.ExcludedChannelIds, ability.ChannelId) {
			available = append(available, ability)
			excluded[ability.ChannelId] = true
			continue
		}
		matches, kind := ChannelSatisfiesFilters(channel, requestModelName, options.Filters)
		options.FilterResult.record(kind)
		if !matches {
			filteredForRequest = true
			if observePool {
				available = append(available, ability)
				excluded[ability.ChannelId] = true
			}
			continue
		}
		available = append(available, ability)
	}
	if len(available) == 0 {
		return nil, nil
	}
	allowDegradedFallback := retry > 0 || options.smartScheduleDegradedFallback
	routes, logicalRuntime, err := channelSmartScheduleDatabaseRoutes(
		available, channelById, group, poolModelName, trafficPolicy, options, excluded, allowDegradedFallback,
	)
	if err != nil {
		return nil, err
	}
	routes = filterChannelSmartScheduleParticipatingCachedRoutes(
		routes, group, poolModelName, trafficPolicy,
	)
	routes = filterChannelSmartScheduleStableCachedRoutes(
		routes, group, poolModelName, trafficPolicy, allowDegradedFallback,
	)
	routes = applyChannelSmartScheduleFixedOrder(routes, logicalRuntime, pool, trafficPolicy, nil)
	// Only an unfiltered pool can identify a distribution change. A request
	// rejected by a particular endpoint still counts at its selection time.
	distributionRoutes := routes
	if filteredForRequest {
		distributionRoutes = nil
	}
	routes = filterChannelSmartScheduleRequestLimits(routes, options)
	if trafficPolicy.managesPool(group, poolModelName) {
		routes = bestChannelSmartScheduleDegradedRoute(routes, common.GetTimestamp())
	}
	if len(routes) == 0 {
		return nil, nil
	}
	priorities := make([]int64, 0, len(routes))
	seenPriorities := make(map[int64]struct{}, len(routes))
	managedPool := trafficPolicy != nil && trafficPolicy.managesPool(group, poolModelName)
	for _, route := range routes {
		priority, _ := channelSmartScheduleCachedRouteRouting(route, managedPool)
		if _, exists := seenPriorities[priority]; exists {
			continue
		}
		seenPriorities[priority] = struct{}{}
		priorities = append(priorities, priority)
	}
	sort.Slice(priorities, func(i int, j int) bool { return priorities[i] > priorities[j] })
	if retry < 0 {
		retry = 0
	}
	if retry >= len(priorities) {
		retry = len(priorities) - 1
	}
	targetPriority := priorities[retry]
	channelIds = channelIds[:0]
	weights := make([]uint, 0, len(routes))
	targetRoutes := make([]channelSmartScheduleCachedRoute, 0, len(routes))
	for _, route := range routes {
		priority, weight := channelSmartScheduleCachedRouteRouting(route, managedPool)
		if priority != targetPriority {
			continue
		}
		channelIds = append(channelIds, route.channelId)
		weights = append(weights, weight)
		targetRoutes = append(targetRoutes, route)
	}
	channelId, err := chooseChannelByWeights(channelIds, weights)
	if err != nil {
		return nil, err
	}
	for _, route := range targetRoutes {
		if route.channelId != channelId {
			continue
		}
		channelId, err = selectLogicalSmartScheduleMemberID(route, logicalRuntime)
		if err != nil {
			return nil, err
		}
		source := "weighted"
		if managedPool {
			source = "smart_schedule"
		}
		recordChannelRoutingDecision(options, route, channelId, group, poolModelName, source, false, distributionRoutes)
		break
	}
	return channelById[channelId], nil
}
