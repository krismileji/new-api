package model

import (
	"errors"
	"math"
	"sort"
	"strings"

	"github.com/QuantumNous/new-api/common"

	"gorm.io/gorm"
)

type channelSmartScheduleRoutePool struct {
	group string
	model string
}

func channelSmartScheduleRoutePools(groupList string, modelList string) []channelSmartScheduleRoutePool {
	seen := make(map[channelSmartScheduleRoutePool]struct{})
	for _, group := range strings.Split(groupList, ",") {
		for _, modelName := range strings.Split(modelList, ",") {
			seen[channelSmartScheduleRoutePool{group: group, model: modelName}] = struct{}{}
		}
	}
	pools := make([]channelSmartScheduleRoutePool, 0, len(seen))
	for pool := range seen {
		pools = append(pools, pool)
	}
	sort.Slice(pools, func(i int, j int) bool {
		if pools[i].group != pools[j].group {
			return pools[i].group < pools[j].group
		}
		return pools[i].model < pools[j].model
	})
	return pools
}

func channelSmartScheduleRoutePoolsFromAbilities(
	abilities []Ability,
	additional ...channelSmartScheduleRoutePool,
) []channelSmartScheduleRoutePool {
	seen := make(map[channelSmartScheduleRoutePool]struct{}, len(abilities)+len(additional))
	for _, pool := range additional {
		seen[pool] = struct{}{}
	}
	for _, ability := range abilities {
		seen[channelSmartScheduleRoutePool{group: ability.Group, model: ability.Model}] = struct{}{}
	}
	pools := make([]channelSmartScheduleRoutePool, 0, len(seen))
	for pool := range seen {
		pools = append(pools, pool)
	}
	sort.Slice(pools, func(i int, j int) bool {
		if pools[i].group != pools[j].group {
			return pools[i].group < pools[j].group
		}
		return pools[i].model < pools[j].model
	})
	return pools
}

func lockChannelSmartScheduleRoutePoolsTx(tx *gorm.DB, pools []channelSmartScheduleRoutePool) error {
	_, err := lockChannelSmartScheduleRoutePoolStatesTx(tx, pools)
	return err
}

func reapplyChannelSmartScheduleRoutePrimariesTx(
	tx *gorm.DB,
	pools []channelSmartScheduleRoutePool,
) error {
	_, err := reapplyChannelSmartScheduleRoutePrimariesTxWithChanges(tx, pools)
	return err
}

type channelSmartScheduleAbilityRoutingValue struct {
	priority    int64
	hasPriority bool
	weight      uint
}

func channelSmartScheduleAbilityRoutingSnapshot(
	abilities []Ability,
) map[ChannelSmartScheduleRouteKey]channelSmartScheduleAbilityRoutingValue {
	snapshot := make(map[ChannelSmartScheduleRouteKey]channelSmartScheduleAbilityRoutingValue, len(abilities))
	for _, ability := range abilities {
		priority, hasPriority := int64(0), ability.Priority != nil
		if hasPriority {
			priority = *ability.Priority
		}
		snapshot[channelSmartScheduleRouteKey(ability.ChannelId, ability.Group, ability.Model)] =
			channelSmartScheduleAbilityRoutingValue{
				priority:    priority,
				hasPriority: hasPriority,
				weight:      ability.Weight,
			}
	}
	return snapshot
}

func channelSmartScheduleRecordChangedAbilityRouting(
	changedKeys map[ChannelSmartScheduleRouteKey]struct{},
	before map[ChannelSmartScheduleRouteKey]channelSmartScheduleAbilityRoutingValue,
	abilities []Ability,
) {
	for _, ability := range abilities {
		key := channelSmartScheduleRouteKey(ability.ChannelId, ability.Group, ability.Model)
		priority, hasPriority := int64(0), ability.Priority != nil
		if hasPriority {
			priority = *ability.Priority
		}
		current := channelSmartScheduleAbilityRoutingValue{
			priority:    priority,
			hasPriority: hasPriority,
			weight:      ability.Weight,
		}
		if current != before[key] {
			changedKeys[key] = struct{}{}
		}
	}
}

func reapplyChannelSmartScheduleRoutePrimariesTxWithChanges(
	tx *gorm.DB,
	pools []channelSmartScheduleRoutePool,
) (map[ChannelSmartScheduleRouteKey]struct{}, error) {
	return reapplyChannelSmartScheduleRoutePrimariesTxWithOptions(
		tx, pools, channelSmartSchedulePrimaryRuleApplyOptions{},
	)
}

func reapplyChannelSmartScheduleRoutePrimariesTxWithOptions(
	tx *gorm.DB,
	pools []channelSmartScheduleRoutePool,
	options channelSmartSchedulePrimaryRuleApplyOptions,
) (map[ChannelSmartScheduleRouteKey]struct{}, error) {
	changedKeys := make(map[ChannelSmartScheduleRouteKey]struct{})
	if len(pools) == 0 || !tx.Migrator().HasTable(&ChannelSmartScheduleRouteState{}) {
		return changedKeys, nil
	}
	if err := lockChannelSmartScheduleRoutePoolsTx(tx, pools); err != nil {
		return nil, err
	}
	if options.trafficPolicy == nil {
		options.trafficPolicy = currentChannelSmartScheduleTrafficPolicy()
	}
	now := common.GetTimestamp()
	for _, pool := range pools {
		var states []ChannelSmartScheduleRouteState
		if err := tx.
			Where("group_name = ? AND model_name = ?", pool.group, pool.model).
			Order("channel_id ASC").
			Find(&states).Error; err != nil {
			return nil, err
		}
		var abilities []Ability
		if err := lockForUpdate(tx).
			Where(&Ability{Group: pool.group, Model: pool.model}).
			Order("channel_id ASC").
			Find(&abilities).Error; err != nil {
			return nil, err
		}
		abilityByKey := make(map[ChannelSmartScheduleRouteKey]*Ability, len(abilities))
		channelIds := make([]int, 0, len(abilities))
		for index := range abilities {
			ab := &abilities[index]
			abilityByKey[channelSmartScheduleRouteKey(ab.ChannelId, ab.Group, ab.Model)] = ab
			channelIds = append(channelIds, ab.ChannelId)
		}
		var channels []Channel
		if err := tx.
			Select("id", "status", "priority", "weight").
			Where("id IN ?", channelIds).
			Order("id ASC").
			Find(&channels).Error; err != nil {
			return nil, err
		}
		channelStatusById := make(map[int]int, len(channels))
		channelById := make(map[int]Channel, len(channels))
		for _, channel := range channels {
			channelStatusById[channel.Id] = channel.Status
			channelById[channel.Id] = channel
		}
		before := channelSmartScheduleAbilityRoutingSnapshot(abilities)
		if err := reconcileChannelSmartSchedulePrimaryRulePoolTx(
			tx, pool, states, abilities, channelStatusById, now, options,
		); err != nil {
			return nil, err
		}
		channelSmartScheduleRecordChangedAbilityRouting(changedKeys, before, abilities)
		var primaryState *ChannelSmartScheduleRouteState
		for index := range states {
			if states[index].ManualPrimaryUntil <= now {
				continue
			}
			if primaryState != nil {
				return nil, errors.New("同一分组和模型存在多个有效的固定主渠道")
			}
			primaryState = &states[index]
		}
		if primaryState == nil {
			continue
		}
		if options.trafficPolicy.fixedOrder(pool) != nil {
			key := channelSmartScheduleRouteKey(primaryState.ChannelId, pool.group, pool.model)
			original := *primaryState
			changed, err := suspendChannelSmartSchedulePrimaryRoutingTx(tx, primaryState, abilityByKey[key])
			if err != nil {
				return nil, err
			}
			if changed || original != *primaryState {
				if primaryState.Revision == math.MaxInt64 {
					return nil, errors.New("智能调度路由修订号已达上限")
				}
				primaryState.Revision++
				if err := saveChannelSmartScheduleRouteStateTx(tx, primaryState); err != nil {
					return nil, err
				}
				changedKeys[key] = struct{}{}
			}
			continue
		}

		var primaryAbility *Ability
		for index := range abilities {
			if abilities[index].ChannelId == primaryState.ChannelId {
				primaryAbility = &abilities[index]
			}
		}
		primaryAvailable := primaryState.Participates() && primaryState.StabilityState == "" &&
			primaryAbility != nil && primaryAbility.Enabled &&
			channelStatusById[primaryState.ChannelId] == common.ChannelStatusEnabled
		if !primaryAvailable {
			before := channelSmartScheduleAbilityRoutingSnapshot(abilities)
			changed, err := clearChannelSmartScheduleRoutePoolTemporaryTrafficTx(
				tx, states, abilities, pool.group, pool.model, now,
			)
			if err != nil {
				return nil, err
			}
			if changed {
				channelSmartScheduleRecordChangedAbilityRouting(changedKeys, before, abilities)
			}
			continue
		}
		if _, primaryChannelExists := channelById[primaryState.ChannelId]; !primaryChannelExists {
			return nil, gorm.ErrRecordNotFound
		}
		primaryPriority, _ := channelSmartScheduleAbilityRouting(*primaryAbility)
		priority, err := channelSmartScheduleManualPrimaryPriority(
			abilities,
			states,
			channelStatusById,
			primaryState.ChannelId,
			max(primaryPriority, primaryState.LastSchedulePriority),
		)
		if err != nil {
			return nil, err
		}
		weight := uint(1000)
		if primaryAbility.Priority != nil && primaryPriority == priority && primaryAbility.Weight == weight {
			continue
		}
		if primaryState.Revision == math.MaxInt64 {
			return nil, errors.New("智能调度路由修订号已达上限")
		}
		key := channelSmartScheduleRouteKey(primaryState.ChannelId, pool.group, pool.model)
		if err := updateAbilitySmartSchedulePriorityWeightTx(
			tx,
			key,
			&priority,
			&weight,
		); err != nil {
			return nil, err
		}
		changedKeys[key] = struct{}{}
		primaryState.LastScheduleStatus = ChannelSmartScheduleStatusSucceeded
		primaryState.LastScheduleError = "池内渠道能力已变化，固定主渠道已重新置顶"
		primaryState.LastScheduleScore = nil
		primaryState.LastScheduleScoreAt = 0
		primaryState.LastScheduleScoreDetails = ""
		primaryState.LastSchedulePriority = priority
		primaryState.LastScheduleWeight = weight
		primaryState.LastScheduleTime = now
		primaryState.Revision++
		if err := saveChannelSmartScheduleRouteStateTx(tx, primaryState); err != nil {
			return nil, err
		}
	}
	return changedKeys, nil
}
