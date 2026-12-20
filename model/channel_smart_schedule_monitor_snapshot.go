package model

import (
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// This companion payload is committed with the routing snapshot pointer. The
// established routing JSON/checksum remains compatible with older nodes.
type channelSmartScheduleMonitorReadModel struct {
	Revision             int64
	SourceWatermark      int64
	GeneratedAt          int64
	TrafficWindows       channelSmartScheduleTrafficWindows `json:",omitempty"`
	Routes               channelSmartScheduleMonitorRoutes
	Economics            ChannelSmartScheduleEconomicSnapshot
	LogicalDegradedRanks []channelLogicalSmartScheduleDegradedRank `json:",omitempty"`
	LogicalObservations  []channelLogicalScheduleObservation       `json:",omitempty"`
}

type channelLogicalScheduleObservation struct {
	LogicalGroupID   int64
	LogicalRevision  int64
	GroupName        string
	ModelName        string
	ObservationSince int64
}

func loadChannelLogicalScheduleObservations(db *gorm.DB) ([]channelLogicalScheduleObservation, error) {
	if !IsLogicalChannelGroupingEnabled() || !db.Migrator().HasTable(&ChannelLogicalSmartScheduleSampleState{}) {
		return nil, nil
	}
	var observations []channelLogicalScheduleObservation
	err := db.Model(&ChannelLogicalSmartScheduleSampleState{}).
		Select("logical_group_id", "logical_revision", "group_name", "model_name", "observation_since").
		Where("observation_since > ?", 0).Find(&observations).Error
	return observations, err
}

// A logical candidate shares a reset boundary across its members. A previous
// revision or a member's independent reset must not change that boundary.
func applyChannelLogicalScheduleObservations(
	routes []ChannelSmartScheduleRoute,
	views map[ChannelSmartScheduleRouteKey]ChannelSmartScheduleRouteRuntimeView,
	observations []channelLogicalScheduleObservation,
) {
	boundaries := make(map[channelLogicalSmartScheduleRouteKey]int64, len(observations))
	for _, item := range observations {
		key := channelLogicalSmartScheduleRouteKey{item.LogicalGroupID, item.LogicalRevision, item.GroupName, item.ModelName}
		boundaries[key] = item.ObservationSince
	}
	for index := range routes {
		route := &routes[index]
		view := views[channelSmartScheduleRouteKey(route.ChannelId, route.Group, route.Model)]
		if view.LogicalChannelId <= 0 {
			continue
		}
		key := channelLogicalSmartScheduleRouteKey{view.LogicalChannelId, view.LogicalRevision, route.Group, channelSmartScheduleModelName(route.Model)}
		route.SharedSamples.ObservationSince = boundaries[key]
	}
}

// Internal snapshots must retain fields hidden from the public route JSON.
// In particular, a lost state revision makes every guarded scheduler write fail.
type channelSmartScheduleMonitorRoutes []ChannelSmartScheduleRoute

type channelSmartScheduleMonitorRouteJSON struct {
	ChannelSmartScheduleRoute
	StateRevision              int64                           `json:"state_revision"`
	ManualPrimarySaved         bool                            `json:"manual_primary_saved"`
	ManualPrimarySavedPriority int64                           `json:"manual_primary_saved_priority"`
	ManualPrimarySavedWeight   uint                            `json:"manual_primary_saved_weight"`
	LogicalChannelId           int64                           `json:"logical_channel_id,omitempty"`
	LogicalRevision            int64                           `json:"logical_revision,omitempty"`
	LogicalMemberIds           []int                           `json:"logical_member_ids,omitempty"`
	SharedSamplesJSON          ChannelSmartScheduleSamplesJSON `json:"shared_samples_json,omitempty"`
}

func (routes channelSmartScheduleMonitorRoutes) MarshalJSON() ([]byte, error) {
	var payload []channelSmartScheduleMonitorRouteJSON
	if routes != nil {
		payload = make([]channelSmartScheduleMonitorRouteJSON, len(routes))
	}
	for index, route := range routes {
		payload[index] = channelSmartScheduleMonitorRouteJSON{
			ChannelSmartScheduleRoute: route,
			StateRevision:             route.State.Revision, ManualPrimarySaved: route.State.ManualPrimarySaved,
			ManualPrimarySavedPriority: route.State.ManualPrimarySavedPriority,
			ManualPrimarySavedWeight:   route.State.ManualPrimarySavedWeight,
			LogicalChannelId:           route.LogicalChannelId, LogicalRevision: route.LogicalRevision,
			LogicalMemberIds: route.LogicalMemberIds, SharedSamplesJSON: route.SharedSamples.SamplesJSON,
		}
	}
	return common.Marshal(payload)
}

func (routes *channelSmartScheduleMonitorRoutes) UnmarshalJSON(data []byte) error {
	var payload []channelSmartScheduleMonitorRouteJSON
	if err := common.Unmarshal(data, &payload); err != nil {
		return err
	}
	var result channelSmartScheduleMonitorRoutes
	if payload != nil {
		result = make(channelSmartScheduleMonitorRoutes, len(payload))
	}
	for index, stored := range payload {
		route := stored.ChannelSmartScheduleRoute
		route.State.Revision = stored.StateRevision
		route.State.ManualPrimarySaved = stored.ManualPrimarySaved
		route.State.ManualPrimarySavedPriority = stored.ManualPrimarySavedPriority
		route.State.ManualPrimarySavedWeight = stored.ManualPrimarySavedWeight
		route.LogicalChannelId = stored.LogicalChannelId
		route.LogicalRevision = stored.LogicalRevision
		route.LogicalMemberIds = stored.LogicalMemberIds
		route.SharedSamples.SamplesJSON = stored.SharedSamplesJSON
		result[index] = route
	}
	*routes = result
	return nil
}

var channelSmartScheduleMonitorReadCache *channelSmartScheduleMonitorReadModel

func buildChannelSmartScheduleMonitorReadModel(db *gorm.DB, snapshot channelCacheSnapshot) (*channelSmartScheduleMonitorReadModel, error) {
	result := &channelSmartScheduleMonitorReadModel{Routes: make([]ChannelSmartScheduleRoute, 0, len(snapshot.abilities))}
	channels := make(map[int]*Channel, len(snapshot.channels))
	for _, channel := range snapshot.channels {
		channels[channel.Id] = channel
	}
	states := make(map[ChannelSmartScheduleRouteKey]ChannelSmartScheduleRouteState, len(snapshot.smartScheduleStates))
	for _, state := range snapshot.smartScheduleStates {
		states[channelSmartScheduleRouteKey(state.ChannelId, state.GroupName, state.ModelName)] = state
	}
	pauses := channelSmartScheduleGroupPauseUntilByKey(snapshot.smartScheduleGroupPauses)
	// Only the reset boundary belongs to this snapshot. Window samples are
	// read from Redis on demand, independently of routing publication.
	observationSince := make(map[channelSmartScheduleModelKey]int64)
	if db.Migrator().HasTable(&ChannelSmartScheduleModelSampleState{}) {
		var samples []struct {
			ChannelId        int
			ModelName        string
			ObservationSince int64
		}
		if err := db.Model(&ChannelSmartScheduleModelSampleState{}).Select("channel_id", "model_name", "observation_since").
			Where("observation_since > ?", 0).Find(&samples).Error; err != nil {
			return nil, err
		}
		for _, sample := range samples {
			key := channelSmartScheduleModelKey{channelId: sample.ChannelId, modelName: channelSmartScheduleModelName(sample.ModelName)}
			observationSince[key] = sample.ObservationSince
		}
	}
	logicalObservations, err := loadChannelLogicalScheduleObservations(db)
	if err != nil {
		return nil, err
	}
	result.LogicalObservations = logicalObservations
	for _, ability := range snapshot.abilities {
		channel := channels[ability.ChannelId]
		if channel == nil {
			continue
		}
		key := channelSmartScheduleRouteKey(ability.ChannelId, ability.Group, ability.Model)
		sampleKey := channelSmartScheduleModelKey{channelId: ability.ChannelId, modelName: channelSmartScheduleModelName(ability.Model)}
		priority, weight := channelSmartScheduleAbilityRouting(*ability)
		result.Routes = append(result.Routes, ChannelSmartScheduleRoute{
			ChannelId: channel.Id, ChannelName: channel.Name, ChannelStatus: channel.Status,
			ChannelPriority: channel.GetPriority(), ChannelWeight: uint(channel.GetWeight()),
			Group: ability.Group, Model: ability.Model, Enabled: ability.Enabled, Priority: priority, Weight: weight,
			TrafficPausedUntil: pauses[key], State: states[key],
			SharedSamples: ChannelSmartScheduleModelSampleState{ObservationSince: observationSince[sampleKey]},
		})
	}
	result.Economics.GroupRatios = ratio_setting.GetGroupRatioCopy()
	if db.Migrator().HasTable(&Option{}) {
		var options []Option
		if err := db.Where(clause.IN{Column: clause.Column{Name: "key"}, Values: []any{ChannelMonitorEconomicRevisionOption, "GroupRatio"}}).Find(&options).Error; err != nil {
			return nil, err
		}
		for _, option := range options {
			switch option.Key {
			case ChannelMonitorEconomicRevisionOption:
				result.Economics.Revision = option.Value
			case "GroupRatio":
				if strings.TrimSpace(option.Value) == "" {
					continue
				}
				if err := common.UnmarshalJsonStr(option.Value, &result.Economics.GroupRatios); err != nil {
					return nil, err
				}
			}
		}
	}
	if db.Migrator().HasTable(&ChannelRatioMonitor{}) {
		if err := db.Select("channel_id", "ratio", "cost_conversion", "updated_time").Find(&result.Economics.Monitors).Error; err != nil {
			return nil, err
		}
	}
	return result, nil
}

func channelSmartScheduleUseSharedReadModel() bool {
	return common.RedisEnabled && common.MemoryCacheEnabled
}

func loadChannelSmartScheduleMonitorReadModel(data string, snapshot *channelSmartScheduleRouteSnapshot) {
	var readModel channelSmartScheduleMonitorReadModel
	if common.UnmarshalJsonStr(data, &readModel) != nil {
		return
	}
	if readModel.Revision != snapshot.Revision || readModel.SourceWatermark != snapshot.SourceWatermark || readModel.GeneratedAt != snapshot.GeneratedAt {
		return
	}
	snapshot.Monitor = &readModel
}

func channelSmartScheduleSharedRoutes(group, modelName string) ([]ChannelSmartScheduleRoute, error) {
	channelSyncLock.RLock()
	cached := channelSmartScheduleMonitorReadCache
	metadata := channelSmartScheduleLocalSnapshotMetadataCache
	channelSyncLock.RUnlock()
	if cached == nil || metadata == nil || cached.Revision != metadata.Revision ||
		time.Since(time.UnixMilli(metadata.GeneratedAt)) > channelSmartScheduleRouteSnapshotMaxAgeDuration() {
		return nil, ErrChannelSmartScheduleRouteSnapshotUnavailable
	}
	return cloneChannelSmartScheduleMonitorRoutes(cached.Routes, group, modelName), nil
}

// Published rows are immutable. Detach mutable fields for callers that annotate
// routes without re-encoding scores and samples through the Redis wire format.
func cloneChannelSmartScheduleMonitorRoutes(rows []ChannelSmartScheduleRoute, group, modelName string) []ChannelSmartScheduleRoute {
	var result []ChannelSmartScheduleRoute
	if group == "" && modelName == "" {
		result = slices.Clone(rows)
	} else {
		result = make([]ChannelSmartScheduleRoute, 0)
		for i := range rows {
			if (group == "" || rows[i].Group == group) && (modelName == "" || rows[i].Model == modelName) {
				result = append(result, rows[i])
			}
		}
	}
	// Back the detached numeric pointers with one allocation per result.
	var values []float64
	for i := range result {
		row := &result[i]
		row.LogicalMemberIds = slices.Clone(row.LogicalMemberIds)
		fields := [...]**float64{
			&row.CostRatio, &row.GroupRatio, &row.GrossMargin,
			&row.State.LastScheduleScore, &row.State.RollingStabilityScore,
			&row.SharedSamples.AverageFailureDurationMs, &row.SharedSamples.AverageFirstTokenMs, &row.SharedSamples.AverageTPS,
		}
		for _, field := range fields {
			if *field == nil {
				continue
			}
			if values == nil {
				values = make([]float64, 0, len(fields)*len(result))
			}
			values = append(values, **field)
			*field = &values[len(values)-1]
		}
	}
	return result
}

func channelSmartScheduleSharedEconomics() (ChannelSmartScheduleEconomicSnapshot, error) {
	channelSyncLock.RLock()
	defer channelSyncLock.RUnlock()
	cached := channelSmartScheduleMonitorReadCache
	metadata := channelSmartScheduleLocalSnapshotMetadataCache
	if cached == nil || metadata == nil || cached.Revision != metadata.Revision ||
		time.Since(time.UnixMilli(metadata.GeneratedAt)) > channelSmartScheduleRouteSnapshotMaxAgeDuration() {
		return ChannelSmartScheduleEconomicSnapshot{}, errors.New("智能调度 Redis 运行快照尚未就绪")
	}
	return cloneChannelSmartScheduleMonitorEconomics(cached.Economics), nil
}

func cloneChannelSmartScheduleMonitorEconomics(source ChannelSmartScheduleEconomicSnapshot) ChannelSmartScheduleEconomicSnapshot {
	result := ChannelSmartScheduleEconomicSnapshot{Revision: source.Revision,
		Monitors: append([]ChannelRatioMonitor(nil), source.Monitors...), GroupRatios: make(map[string]float64, len(source.GroupRatios))}
	for group, ratio := range source.GroupRatios {
		result.GroupRatios[group] = ratio
	}
	return result
}

// Cost settings change outside the request-statistics stream. Refresh their
// shared read model after the configuration transaction has committed.
func InvalidateChannelSmartScheduleReadModel() {
	if channelSmartScheduleUseSharedReadModel() {
		markAllChannelSmartScheduleRoutePoolsDirty()
	}
}
