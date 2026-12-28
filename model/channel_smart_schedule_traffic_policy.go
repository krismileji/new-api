package model

import (
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/QuantumNous/new-api/common"
)

const (
	channelMonitorSmartScheduleEnabledOption       = "ChannelMonitorSmartScheduleEnabled"
	ChannelMonitorSmartScheduleGroupPoliciesOption = "ChannelMonitorSmartScheduleGroupPolicies"
	channelMonitorSmartScheduleGroupPoliciesOption = ChannelMonitorSmartScheduleGroupPoliciesOption
)

type channelSmartScheduleTrafficPolicyGroup struct {
	Group            string                                    `json:"group"`
	Models           *[]string                                 `json:"models"`
	FixedOrder       *ChannelSmartScheduleFixedOrder           `json:"fixed_order"`
	ModelFixedOrders map[string]ChannelSmartScheduleFixedOrder `json:"model_fixed_orders"`
}

type channelSmartScheduleTrafficPolicy struct {
	enabled        bool
	faulted        bool
	allModels      map[string]struct{}
	modelsByGroup  map[string]map[string]struct{}
	orders         map[string]channelSmartScheduleTrafficPolicyGroup
	incumbents     sync.Map // channelSmartScheduleRoutePool -> *channelSmartScheduleFixedOrderRuntime
	handoffPending atomic.Bool
}

type channelSmartScheduleTrafficPolicySnapshot struct {
	rawEnabled  string
	rawPolicies string
	policy      *channelSmartScheduleTrafficPolicy
}

var channelSmartScheduleTrafficPolicyCache atomic.Pointer[channelSmartScheduleTrafficPolicySnapshot]
var channelSmartScheduleTrafficPolicyCacheMu sync.Mutex

type channelSmartScheduleTrafficPolicyValidator struct {
	validate func(enabled string, policies string) bool
}

var channelSmartScheduleTrafficPolicyValidatorRef atomic.Pointer[channelSmartScheduleTrafficPolicyValidator]

// RegisterChannelSmartScheduleTrafficPolicyValidator lets the controller share
// its complete policy contract with the model package without creating an
// import cycle. A nil validator restores the model-only fallback used by
// standalone consumers and tests.
func RegisterChannelSmartScheduleTrafficPolicyValidator(
	validate func(enabled string, policies string) bool,
) {
	if validate == nil {
		channelSmartScheduleTrafficPolicyValidatorRef.Store(nil)
		return
	}
	channelSmartScheduleTrafficPolicyValidatorRef.Store(&channelSmartScheduleTrafficPolicyValidator{
		validate: validate,
	})
}

func currentChannelSmartScheduleTrafficPolicy() *channelSmartScheduleTrafficPolicy {
	common.OptionMapRWMutex.RLock()
	rawEnabled := common.OptionMap[channelMonitorSmartScheduleEnabledOption]
	rawPolicies := common.OptionMap[channelMonitorSmartScheduleGroupPoliciesOption]
	common.OptionMapRWMutex.RUnlock()

	if snapshot := channelSmartScheduleTrafficPolicyCache.Load(); snapshot != nil &&
		snapshot.rawEnabled == rawEnabled && snapshot.rawPolicies == rawPolicies {
		return snapshot.policy
	}

	channelSmartScheduleTrafficPolicyCacheMu.Lock()
	defer channelSmartScheduleTrafficPolicyCacheMu.Unlock()
	if snapshot := channelSmartScheduleTrafficPolicyCache.Load(); snapshot != nil &&
		snapshot.rawEnabled == rawEnabled && snapshot.rawPolicies == rawPolicies {
		return snapshot.policy
	}

	policy := parseChannelSmartScheduleTrafficPolicy(rawEnabled, rawPolicies)
	if previous := channelSmartScheduleTrafficPolicyCache.Load(); previous != nil {
		policy.inheritFixedOrders(previous.policy)
	}
	channelSmartScheduleTrafficPolicyCache.Store(&channelSmartScheduleTrafficPolicySnapshot{
		rawEnabled: rawEnabled, rawPolicies: rawPolicies, policy: policy,
	})
	return policy
}

func parseChannelSmartScheduleTrafficPolicy(rawEnabled string, rawPolicies string) *channelSmartScheduleTrafficPolicy {
	enabled, err := strconv.ParseBool(rawEnabled)
	if err != nil {
		enabled = false
	}
	policy := &channelSmartScheduleTrafficPolicy{
		enabled:       enabled,
		allModels:     make(map[string]struct{}),
		modelsByGroup: make(map[string]map[string]struct{}),
		orders:        make(map[string]channelSmartScheduleTrafficPolicyGroup),
	}
	if !policy.enabled {
		return policy
	}
	if validator := channelSmartScheduleTrafficPolicyValidatorRef.Load(); validator != nil && validator.validate != nil && !validator.validate(rawEnabled, rawPolicies) {
		policy.faulted = true
		return policy
	}

	var configured []channelSmartScheduleTrafficPolicyGroup
	if common.UnmarshalJsonStr(rawPolicies, &configured) != nil {
		policy.faulted = true
		return policy
	}
	if len(configured) == 0 {
		policy.faulted = true
		return policy
	}
	seenGroups := make(map[string]struct{}, len(configured))
	for _, groupPolicy := range configured {
		group := strings.TrimSpace(groupPolicy.Group)
		if group == "" || groupPolicy.Models == nil {
			policy.faulted = true
			return policy
		}
		if _, exists := seenGroups[group]; exists {
			policy.faulted = true
			return policy
		}
		seenGroups[group] = struct{}{}
		if groupPolicy.FixedOrder != nil || len(groupPolicy.ModelFixedOrders) > 0 {
			policy.orders[group] = groupPolicy
		}
		if len(*groupPolicy.Models) == 0 {
			policy.allModels[group] = struct{}{}
			continue
		}
		models := make(map[string]struct{}, len(*groupPolicy.Models))
		for _, configuredModel := range *groupPolicy.Models {
			modelName := strings.TrimSpace(configuredModel)
			if modelName == "" {
				policy.faulted = true
				return policy
			}
			models[modelName] = struct{}{}
		}
		policy.modelsByGroup[group] = models
	}
	return policy
}

func (policy *channelSmartScheduleTrafficPolicy) managesPool(group string, modelName string) bool {
	if policy == nil || !policy.enabled {
		return false
	}
	if policy.faulted {
		return true
	}
	group = strings.TrimSpace(group)
	modelName = strings.TrimSpace(modelName)
	if _, allModels := policy.allModels[group]; allModels {
		return true
	}
	_, allowed := policy.modelsByGroup[group][modelName]
	return allowed
}

func (policy *channelSmartScheduleTrafficPolicy) managesAnyPool(group string, modelNames []string) bool {
	if policy != nil && policy.enabled && policy.faulted {
		return true
	}
	for _, modelName := range modelNames {
		if policy.managesPool(group, modelName) {
			return true
		}
	}
	return false
}

func (policy *channelSmartScheduleTrafficPolicy) allowsRoute(
	group string,
	modelName string,
	participates bool,
) bool {
	if policy == nil || !policy.enabled {
		return true
	}
	return !policy.managesPool(group, modelName) || participates
}

func filterChannelSmartScheduleTrafficAbilities(
	abilities []Ability,
	group string,
	modelName string,
	policy *channelSmartScheduleTrafficPolicy,
	allowDegradedFallback bool,
) ([]Ability, error) {
	if policy == nil || !policy.managesPool(group, modelName) {
		return abilities, nil
	}
	if len(abilities) == 0 {
		return nil, nil
	}

	channelIDs := make([]int, 0, len(abilities))
	for _, ability := range abilities {
		channelIDs = append(channelIDs, ability.ChannelId)
	}
	var states []ChannelSmartScheduleRouteState
	if DB == nil {
		return nil, nil
	}
	if err := DB.Select("channel_id", "stability_state").
		Where(
			"group_name = ? AND model_name = ? AND channel_id IN ? AND participation_set = ? AND excluded = ?",
			group, modelName, channelIDs, true, false,
		).
		Find(&states).Error; err != nil {
		return nil, err
	}
	participating := make(map[int]struct{}, len(states))
	for _, state := range states {
		if state.StabilityState == ChannelSmartScheduleStabilityDegraded && !allowDegradedFallback {
			continue
		}
		participating[state.ChannelId] = struct{}{}
	}
	filtered := make([]Ability, 0, len(participating))
	for _, ability := range abilities {
		if _, allowed := participating[ability.ChannelId]; allowed {
			filtered = append(filtered, ability)
		}
	}
	return filtered, nil
}

func filterChannelSmartScheduleTrafficCachedRoutes(
	routes []channelSmartScheduleCachedRoute,
	group string,
	modelName string,
	policy *channelSmartScheduleTrafficPolicy,
	allowDegradedFallback bool,
) []channelSmartScheduleCachedRoute {
	if policy == nil || !policy.managesPool(group, modelName) {
		return routes
	}
	if len(routes) == 0 {
		return nil
	}
	filtered := make([]channelSmartScheduleCachedRoute, 0, len(routes))
	for _, route := range routes {
		if route.participates &&
			(allowDegradedFallback || route.stabilityState != ChannelSmartScheduleStabilityDegraded) {
			filtered = append(filtered, route)
		}
	}
	return filtered
}
