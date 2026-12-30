package model

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

	"github.com/samber/lo"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Ability struct {
	Group     string  `json:"group" gorm:"type:varchar(64);primaryKey;autoIncrement:false"`
	Model     string  `json:"model" gorm:"type:varchar(255);primaryKey;autoIncrement:false"`
	ChannelId int     `json:"channel_id" gorm:"primaryKey;autoIncrement:false;index"`
	Enabled   bool    `json:"enabled"`
	Priority  *int64  `json:"priority" gorm:"bigint;default:0;index"`
	Weight    uint    `json:"weight" gorm:"default:0;index"`
	Tag       *string `json:"tag" gorm:"index"`
}

type AbilityWithChannel struct {
	Ability
	ChannelType    int     `json:"channel_type"`
	TaskSetting    *string `json:"-"`
	PluginSettings *string `json:"-"`
}

func GetAllEnableAbilityWithChannels() ([]AbilityWithChannel, error) {
	return enabledPricingAbilities(nil, nil)
}

func enabledPricingAbilities(models, groups []string) ([]AbilityWithChannel, error) {
	var abilities []AbilityWithChannel
	query := DB.Table("abilities")
	if len(models) > 0 && len(models) <= 1000 {
		query = query.Where("abilities.model IN ?", models)
	}
	if len(groups) > 0 {
		query = query.Where("abilities."+commonGroupCol+" IN ?", groups)
	}
	err := query.
		// Read bindings in the same snapshot as enabled groups. A later
		// channel-cache lookup can miss a just-enabled provider.
		Select("abilities.*, channels.type as channel_type, CASE WHEN channels.type IN (?, ?) THEN channels.setting END as task_setting, "+
			"CASE WHEN channels.type = ? THEN channels.settings END as plugin_settings",
			constant.ChannelTypeTaskPlugin, constant.ChannelTypeNewAPI, constant.ChannelTypeTaskPlugin).
		Joins("left join channels on abilities.channel_id = channels.id").
		Where("abilities.enabled = ?", true).
		Scan(&abilities).Error
	return abilities, err
}

func GetGroupEnabledModels(group string) []string {
	var models []string
	// Find distinct models
	DB.Table("abilities").Where(commonGroupCol+" = ? and enabled = ?", group, true).Distinct("model").Pluck("model", &models)
	return models
}

// PluginReadChannels retains the channel and group behind each visible
// model. A model name alone cannot establish which plugin or project owns it.
func PluginReadChannels(ctx context.Context, groups []string, pinnedID int) ([]Channel, map[int][]Ability, error) {
	if len(groups) == 0 {
		return nil, nil, nil
	}
	db := DB.WithContext(ctx)
	channels := db.Model(&Channel{}).Where("type = ? AND status = ?", constant.ChannelTypeTaskPlugin, common.ChannelStatusEnabled)
	if pinnedID != 0 {
		channels = channels.Where("id = ?", pinnedID)
	}
	var abilities []Ability
	err := db.Select("group", "model", "channel_id").
		Where(map[string]any{"group": groups, "enabled": true}).
		Where("channel_id IN (?)", channels.Select("id")).Find(&abilities).Error
	if err != nil {
		return nil, nil, err
	}
	byChannel := make(map[int][]Ability)
	var ids []int
	for _, ability := range abilities {
		// Some database collations compare group names case-insensitively.
		if !slices.Contains(groups, ability.Group) {
			continue
		}
		if _, seen := byChannel[ability.ChannelId]; !seen {
			ids = append(ids, ability.ChannelId)
		}
		byChannel[ability.ChannelId] = append(byChannel[ability.ChannelId], ability)
	}
	if len(ids) == 0 {
		return nil, nil, nil
	}
	// Load credentials only for a selected upstream, never for discovery.
	var result []Channel
	err = channels.Select("id", "type", "base_url", "setting", "settings", "group", "models", "priority", "weight").
		Where("id IN ?", ids).Find(&result).Error
	return result, byChannel, err
}

// IsModelConfiguredForGroups checks enabled and disabled channel abilities for
// the requested model and its routing name.
func IsModelConfiguredForGroups(groups []string, modelName string) (bool, error) {
	names := []string{modelName}
	if normalized := ratio_setting.RoutingMatchModelName(modelName); normalized != "" && normalized != modelName {
		names = append(names, normalized)
	}
	var ability Ability
	result := DB.Select("channel_id").Where(map[string]any{"group": groups, "model": names}).Limit(1).Find(&ability)
	return result.RowsAffected > 0, result.Error
}

func GetEnabledModels() []string {
	var models []string
	// Find distinct models
	DB.Table("abilities").Where("enabled = ?", true).Distinct("model").Pluck("model", &models)
	return models
}

func GetAllEnableAbilities() []Ability {
	var abilities []Ability
	DB.Find(&abilities, "enabled = ?", true)
	return abilities
}

func getPriority(group string, model string, retry int, options ChannelSelectionOptions) (int, error) {

	var priorities []int
	priorityQuery := DB.Model(&Ability{}).
		Select("DISTINCT(priority)").
		Where(commonGroupCol+" = ? and model = ? and enabled = ?", group, model, true)
	priorityQuery = applyChannelSelectionOptions(priorityQuery, options)
	err := priorityQuery.Order("priority DESC").Pluck("priority", &priorities).Error

	if err != nil {
		// 处理错误
		return 0, err
	}

	if len(priorities) == 0 {
		// 如果没有查询到优先级，则返回错误
		return 0, errors.New("database consistency is broken")
	}

	// 确定要使用的优先级
	var priorityToUse int
	if retry >= len(priorities) {
		// 如果重试次数大于优先级数，则使用最小的优先级
		priorityToUse = priorities[len(priorities)-1]
	} else {
		priorityToUse = priorities[retry]
	}
	return priorityToUse, nil
}

func getChannelQuery(group string, model string, retry int, options ChannelSelectionOptions) (*gorm.DB, error) {
	maxPrioritySubQuery := applyChannelSelectionOptions(
		DB.Model(&Ability{}).Select("MAX(priority)").Where(commonGroupCol+" = ? and model = ? and enabled = ?", group, model, true),
		options,
	)
	channelQuery := applyChannelSelectionOptions(
		DB.Where(commonGroupCol+" = ? and model = ? and enabled = ? and priority = (?)", group, model, true, maxPrioritySubQuery),
		options,
	)
	if retry != 0 {
		priority, err := getPriority(group, model, retry, options)
		if err != nil {
			return nil, err
		} else {
			channelQuery = applyChannelSelectionOptions(
				DB.Where(commonGroupCol+" = ? and model = ? and enabled = ? and priority = ?", group, model, true, priority),
				options,
			)
		}
	}

	return channelQuery, nil
}

func GetChannel(group string, model string, retry int, filters []dto.ChannelFilter, options ...ChannelSelectionOptions) (*Channel, error) {
	selectionOptions := channelSelectionOptions(options)
	selectionOptions.Filters = filters
	if selectionOptions.HasExcludedChannels() {
		retry = 0
	}
	return getChannelFromDatabasePool(
		group,
		model,
		model,
		retry,
		requestPathFromChannelFilters(filters),
		selectionOptions,
	)
}

// filterAbilitiesByConstraints applies the same ChannelSatisfiesFilters
// predicate used by the memory-cache path. A failed channel lookup fails
// closed when a task-plugin identity is required and fails open otherwise.
func filterAbilitiesByConstraints(abilities []Ability, modelName string, filters []dto.ChannelFilter) []Ability {
	if len(abilities) == 0 {
		return nil
	}

	channelIds := make([]int, 0, len(abilities))
	seen := make(map[int]struct{}, len(abilities))
	for _, ability := range abilities {
		if _, ok := seen[ability.ChannelId]; ok {
			continue
		}
		seen[ability.ChannelId] = struct{}{}
		channelIds = append(channelIds, ability.ChannelId)
	}

	var channels []*Channel
	if err := DB.Where("id IN ?", channelIds).Find(&channels).Error; err != nil {
		if identityFilterRequiresKey(filters) {
			return nil
		}
		return abilities
	}

	channelsByID := make(map[int]*Channel, len(channels))
	for _, channel := range channels {
		channelsByID[channel.Id] = channel
	}

	filtered := make([]Ability, 0, len(abilities))
	for _, ability := range abilities {
		channel := channelsByID[ability.ChannelId]
		if ok, _ := ChannelSatisfiesFilters(channel, modelName, filters); ok {
			filtered = append(filtered, ability)
		}
	}
	return filtered
}

func identityFilterRequiresKey(filters []dto.ChannelFilter) bool {
	for _, filter := range filters {
		if filter.Kind == dto.FilterTaskPluginIdentity && filter.TaskPluginKey != "" {
			return true
		}
	}
	return false
}

func (channel *Channel) AddAbilities(tx *gorm.DB) error {
	models_ := strings.Split(channel.Models, ",")
	groups_ := strings.Split(channel.Group, ",")
	abilitySet := make(map[string]struct{})
	useDB := DB
	if tx != nil {
		useDB = tx
	}
	routingByKey, err := getChannelSmartScheduleRouteRouting(useDB, channel.Id)
	if err != nil {
		return err
	}
	abilities := make([]Ability, 0, len(models_))
	for _, model := range models_ {
		for _, group := range groups_ {
			key := group + "|" + model
			if _, exists := abilitySet[key]; exists {
				continue
			}
			abilitySet[key] = struct{}{}
			ability := Ability{
				Group:     group,
				Model:     model,
				ChannelId: channel.Id,
				Enabled:   channel.Status == common.ChannelStatusEnabled,
				Tag:       channel.Tag,
			}
			if routing, ok := routingByKey[channelSmartScheduleRouteKey(channel.Id, group, model)]; ok {
				ability.Priority = routing.priority
				ability.Weight = routing.weight
			}
			abilities = append(abilities, ability)
		}
	}
	if len(abilities) == 0 {
		return nil
	}
	for _, chunk := range lo.Chunk(abilities, 50) {
		err := useDB.Clauses(clause.OnConflict{DoNothing: true}).Create(&chunk).Error
		if err != nil {
			return err
		}
	}
	for _, ability := range abilities {
		key := channelSmartScheduleRouteKey(ability.ChannelId, ability.Group, ability.Model)
		if _, ok := routingByKey[key]; ok {
			continue
		}
		if err := clearChannelSmartScheduleAbilityRoutingTx(
			useDB,
			key,
		); err != nil {
			return err
		}
	}
	return nil
}

func (channel *Channel) DeleteAbilities() error {
	return deleteChannelAbilities(channel.Id)
}

// UpdateAbilities updates abilities of this channel.
// Make sure the channel is completed before calling this function.
func (channel *Channel) UpdateAbilities(tx *gorm.DB) error {
	isNewTx := false
	// 如果没有传入事务，创建新的事务
	if tx == nil {
		channelStatusLock.Lock()
		defer channelStatusLock.Unlock()
		tx = DB.Begin()
		if tx.Error != nil {
			return tx.Error
		}
		isNewTx = true
		defer func() {
			if r := recover(); r != nil {
				tx.Rollback()
				panic(r)
			}
		}()
		var current Channel
		if err := lockForUpdate(tx).Where("id = ?", channel.Id).First(&current).Error; err != nil {
			tx.Rollback()
			return err
		}
		channel = &current
	}
	var currentAbilities []Ability
	if err := tx.Select([]string{"group", "model"}).Where("channel_id = ?", channel.Id).
		Find(&currentAbilities).Error; err != nil {
		if isNewTx {
			tx.Rollback()
		}
		return err
	}
	smartSchedulePools := channelSmartScheduleRoutePoolsFromAbilities(
		currentAbilities,
		channelSmartScheduleRoutePools(channel.Group, channel.Models)...,
	)
	if err := lockChannelSmartScheduleRoutePoolsTx(tx, smartSchedulePools); err != nil {
		if isNewTx {
			tx.Rollback()
		}
		return err
	}
	routingByKey, err := getChannelSmartScheduleRouteRouting(tx, channel.Id)
	if err != nil {
		if isNewTx {
			tx.Rollback()
		}
		return err
	}
	if err := admitNewChannelSmartScheduleRoutesTx(tx, channel, currentAbilities); err != nil {
		if isNewTx {
			tx.Rollback()
		}
		return err
	}

	// First delete all abilities of this channel
	err = tx.Where("channel_id = ?", channel.Id).Delete(&Ability{}).Error
	if err != nil {
		if isNewTx {
			tx.Rollback()
		}
		return err
	}

	// Then add new abilities
	models_ := channel.GetModels()
	groups_ := strings.Split(channel.Group, ",")
	abilitySet := make(map[string]struct{})
	activeRoutes := make(map[ChannelSmartScheduleRouteKey]struct{})
	abilities := make([]Ability, 0, len(models_))
	for _, model := range models_ {
		for _, group := range groups_ {
			key := group + "|" + model
			if _, exists := abilitySet[key]; exists {
				continue
			}
			abilitySet[key] = struct{}{}
			activeRoutes[channelSmartScheduleRouteKey(channel.Id, group, model)] = struct{}{}
			ability := Ability{
				Group:     group,
				Model:     model,
				ChannelId: channel.Id,
				Enabled:   channel.Status == common.ChannelStatusEnabled,
				Tag:       channel.Tag,
			}
			if routing, ok := routingByKey[channelSmartScheduleRouteKey(channel.Id, group, model)]; ok {
				ability.Priority = routing.priority
				ability.Weight = routing.weight
			}
			abilities = append(abilities, ability)
		}
	}

	if len(abilities) > 0 {
		for _, chunk := range lo.Chunk(abilities, 50) {
			err = tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&chunk).Error
			if err != nil {
				if isNewTx {
					tx.Rollback()
				}
				return err
			}
		}
		for _, ability := range abilities {
			key := channelSmartScheduleRouteKey(ability.ChannelId, ability.Group, ability.Model)
			if _, ok := routingByKey[key]; ok {
				continue
			}
			if err = clearChannelSmartScheduleAbilityRoutingTx(tx, key); err != nil {
				if isNewTx {
					tx.Rollback()
				}
				return err
			}
		}
	}
	// Reconcile the old pools while removed fixed-primary states still exist.
	// This lets a moved fixed route withdraw pool-wide temporary traffic before
	// its obsolete state is deleted.
	if err = reapplyChannelSmartScheduleRoutePrimariesTx(tx, smartSchedulePools); err != nil {
		if isNewTx {
			tx.Rollback()
		}
		return err
	}
	if err = deleteObsoleteChannelSmartScheduleRouteStates(tx, channel.Id, activeRoutes); err != nil {
		if isNewTx {
			tx.Rollback()
		}
		return err
	}

	// 如果是新创建的事务，需要提交
	if isNewTx {
		return tx.Commit().Error
	}

	return nil
}

func UpdateAbilityStatus(channelId int, status bool) error {
	return updateAbilityStatusWithPrimaries(channelId, status)
}

func UpdateAbilityStatusByTag(tag string, status bool) error {
	return updateAbilitiesByTagWithPrimaries(tag, status)
}

var fixLock = sync.Mutex{}

func FixAbility() (int, int, error) {
	lock := fixLock.TryLock()
	if !lock {
		return 0, 0, common.NewMessage("A repair task is already running. Please try again later")
	}
	defer fixLock.Unlock()
	channelStatusLock.Lock()
	defer channelStatusLock.Unlock()

	var channels []*Channel
	// Find all channels
	err := DB.Model(&Channel{}).Find(&channels).Error
	if err != nil {
		return 0, 0, err
	}
	successCount := 0
	failCount := 0
	for _, channel := range channels {
		err = DB.Transaction(func(tx *gorm.DB) error {
			var current Channel
			if err := lockForUpdate(tx).Where("id = ?", channel.Id).First(&current).Error; err != nil {
				return err
			}
			return current.UpdateAbilities(tx)
		})
		if err != nil {
			common.SysLog(fmt.Sprintf("Update abilities for channel %d failed: %s", channel.Id, err.Error()))
			failCount++
			continue
		}
		successCount++
	}
	if err = DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where(
			"NOT EXISTS (?)",
			tx.Model(&Channel{}).Select("1").Where("channels.id = abilities.channel_id"),
		).Delete(&Ability{}).Error; err != nil {
			return err
		}
		return deleteChannelSmartScheduleRouteStatesForMissingChannels(tx)
	}); err != nil {
		return successCount, failCount, err
	}
	InitChannelCache()
	BumpSyncTopic(SyncTopicChannels)
	return successCount, failCount, nil
}
