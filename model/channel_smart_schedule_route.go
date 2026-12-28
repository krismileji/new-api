package model

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"

	"github.com/QuantumNous/new-api/common"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type ChannelSmartScheduleRouteState struct {
	Id               int64  `json:"id"`
	ChannelId        int    `json:"channel_id" gorm:"not null;uniqueIndex:idx_channel_smart_schedule_route;index:idx_channel_smart_schedule_route_pool,priority:3"`
	GroupName        string `json:"group" gorm:"type:varchar(64);not null;uniqueIndex:idx_channel_smart_schedule_route;index:idx_channel_smart_schedule_route_pool,priority:1"`
	ModelName        string `json:"model" gorm:"type:varchar(255);not null;uniqueIndex:idx_channel_smart_schedule_route;index:idx_channel_smart_schedule_route_pool,priority:2"`
	ParticipationSet bool   `json:"participation_set"`
	Excluded         bool   `json:"excluded"`
	Revision         int64  `json:"-" gorm:"bigint"`

	LastScheduleStatus string   `json:"last_schedule_status" gorm:"type:varchar(16);index"`
	LastScheduleError  string   `json:"last_schedule_error" gorm:"type:varchar(255)"`
	LastScheduleScore  *float64 `json:"last_schedule_score"`
	// LastScheduleScoreAt changes only when a score is produced, independently
	// of protection renewals and other updates to LastScheduleTime.
	LastScheduleScoreAt      int64                                `json:"last_schedule_score_at" gorm:"bigint"`
	LastSchedulePriority     int64                                `json:"last_schedule_priority" gorm:"bigint"`
	LastScheduleWeight       uint                                 `json:"last_schedule_weight"`
	LastScheduleTime         int64                                `json:"last_schedule_time" gorm:"bigint;index"`
	LastScheduleScoreDetails ChannelSmartScheduleScoreDetailsJSON `json:"last_schedule_score_details,omitempty" gorm:"type:text"`

	StabilityState         string `json:"stability_state" gorm:"type:varchar(16);index"`
	StabilityUntil         int64  `json:"stability_until" gorm:"bigint;index"`
	StabilitySince         int64  `json:"stability_since" gorm:"bigint"`
	StabilitySavedPriority int64  `json:"stability_saved_priority" gorm:"bigint"`
	StabilitySavedWeight   uint   `json:"stability_saved_weight"`
	RuntimeProtectionUntil int64  `json:"runtime_protection_until" gorm:"bigint;index"`

	BaseRank     int   `json:"base_rank"`
	BasePriority int64 `json:"base_priority" gorm:"bigint"`
	BaseWeight   uint  `json:"base_weight"`

	TemporaryTrafficKind            string  `json:"temporary_traffic_kind" gorm:"type:varchar(32);index"`
	TemporaryTrafficSince           int64   `json:"temporary_traffic_since" gorm:"bigint"`
	TemporaryTrafficTargetPercent   float64 `json:"temporary_traffic_target_percent"`
	ExplorationMaxPromptTokens      int     `json:"exploration_max_prompt_tokens"`
	StabilityReleaseMaxPromptTokens int     `json:"stability_release_max_prompt_tokens"`

	AdaptiveHealthState                           string   `json:"adaptive_health_state" gorm:"type:varchar(16);index"`
	AdaptiveHealthPressure                        float64  `json:"adaptive_health_pressure"`
	AdaptiveHealthFirstTokenWarningRequestPercent float64  `json:"adaptive_health_first_token_warning_request_percent"`
	AdaptiveHealthSampleCount                     int64    `json:"adaptive_health_sample_count"`
	AdaptiveHealthLastSampleAt                    int64    `json:"adaptive_health_last_sample_at" gorm:"bigint"`
	RollingStabilityScore                         *float64 `json:"rolling_stability_score"`
	RollingStabilitySampleCount                   int64    `json:"rolling_stability_sample_count" gorm:"bigint"`
	RollingStabilitySlowCount                     int64    `json:"rolling_stability_slow_count" gorm:"bigint"`
	RollingStabilityAllowedSlowCount              int64    `json:"rolling_stability_allowed_slow_count" gorm:"bigint"`
	RollingStabilityUpdatedAt                     int64    `json:"rolling_stability_updated_at" gorm:"bigint;index"`
	SamplingDebt                                  int      `json:"sampling_debt"`
	SamplingCandidate                             bool     `json:"sampling_candidate"`
	SamplingOrder                                 string   `json:"sampling_order" gorm:"type:varchar(32)"`
	LastSamplingAt                                int64    `json:"last_sampling_at" gorm:"bigint;index"`

	// ManualPrimaryUntil keeps an administrator-selected primary route in
	// force until the unix timestamp. The saved routing values are internal
	// restore markers and are intentionally not exposed to API consumers.
	ManualPrimaryUntil                 int64 `json:"manual_primary_until" gorm:"bigint;index"`
	ManualPrimaryAllowStabilityDegrade bool  `json:"manual_primary_allow_stability_degrade"`
	ManualPrimaryChannelRule           bool  `json:"manual_primary_channel_rule"`
	ManualPrimarySaved                 bool  `json:"-"`
	ManualPrimarySavedPriority         int64 `json:"-" gorm:"bigint"`
	ManualPrimarySavedWeight           uint  `json:"-"`
}

const (
	ChannelSmartScheduleManualPrimaryMaxMinutes  = 525600
	ChannelSmartSchedulePermanentDurationMinutes = -1
)

var ErrChannelSmartScheduleRouteStabilityProtected = errors.New("该分组和模型路由处于稳定性保护状态，需要管理员确认后才能固定为主渠道")

type ChannelSmartScheduleRoutePrimaryResult struct {
	State                      ChannelSmartScheduleRouteState
	RoutingChanged             bool
	StabilityProtectionCleared bool
	ObservationSince           int64
}

type ChannelSmartScheduleRoutePrimaryOptions struct {
	PreserveUntil             bool
	DurationMinutes           int
	AllowStabilityDegrade     bool
	ConfirmStabilityOverride  bool
	StabilityFallbackPriority int64
	StabilityFallbackWeight   uint
}

func (state ChannelSmartScheduleRouteState) Participates() bool {
	return state.ParticipationSet && !state.Excluded
}

func resetChannelSmartScheduleInactiveRouteState(state *ChannelSmartScheduleRouteState) bool {
	changed := state.StabilityState != "" || state.StabilityUntil != 0 || state.StabilitySince != 0 ||
		state.StabilitySavedPriority != 0 || state.StabilitySavedWeight != 0 ||
		state.RuntimeProtectionUntil != 0 || state.TemporaryTrafficKind != "" ||
		state.TemporaryTrafficSince != 0 || state.TemporaryTrafficTargetPercent != 0 ||
		state.ExplorationMaxPromptTokens != 0 || state.StabilityReleaseMaxPromptTokens != 0 ||
		state.AdaptiveHealthState != "" || state.AdaptiveHealthPressure != 0 ||
		state.AdaptiveHealthFirstTokenWarningRequestPercent != 0 ||
		state.AdaptiveHealthSampleCount != 0 || state.AdaptiveHealthLastSampleAt != 0 ||
		state.RollingStabilityScore != nil || state.RollingStabilitySampleCount != 0 ||
		state.RollingStabilitySlowCount != 0 || state.RollingStabilityAllowedSlowCount != 0 ||
		state.RollingStabilityUpdatedAt != 0 || state.SamplingDebt != 0 ||
		state.SamplingCandidate || state.SamplingOrder != "" || state.LastSamplingAt != 0 ||
		state.ManualPrimaryUntil != 0 || state.ManualPrimaryAllowStabilityDegrade ||
		state.ManualPrimaryChannelRule ||
		state.ManualPrimarySaved || state.ManualPrimarySavedPriority != 0 ||
		state.ManualPrimarySavedWeight != 0
	state.StabilityState = ""
	state.StabilityUntil = 0
	state.StabilitySince = 0
	state.StabilitySavedPriority = 0
	state.StabilitySavedWeight = 0
	state.RuntimeProtectionUntil = 0
	state.TemporaryTrafficKind = ""
	state.TemporaryTrafficSince = 0
	state.TemporaryTrafficTargetPercent = 0
	state.ExplorationMaxPromptTokens = 0
	state.StabilityReleaseMaxPromptTokens = 0
	state.AdaptiveHealthState = ""
	state.AdaptiveHealthPressure = 0
	state.AdaptiveHealthFirstTokenWarningRequestPercent = 0
	state.AdaptiveHealthSampleCount = 0
	state.AdaptiveHealthLastSampleAt = 0
	state.RollingStabilityScore = nil
	state.RollingStabilitySampleCount = 0
	state.RollingStabilitySlowCount = 0
	state.RollingStabilityAllowedSlowCount = 0
	state.RollingStabilityUpdatedAt = 0
	state.SamplingDebt = 0
	state.SamplingCandidate = false
	state.SamplingOrder = ""
	state.LastSamplingAt = 0
	state.ManualPrimaryUntil = 0
	state.ManualPrimaryAllowStabilityDegrade = false
	state.ManualPrimaryChannelRule = false
	state.ManualPrimarySaved = false
	state.ManualPrimarySavedPriority = 0
	state.ManualPrimarySavedWeight = 0
	return changed
}

func saveChannelSmartScheduleRouteStateTx(tx *gorm.DB, state *ChannelSmartScheduleRouteState) error {
	return tx.Save(state).Error
}

type ChannelSmartScheduleRouteKey struct {
	ChannelId int
	Group     string
	Model     string
}

type ChannelSmartScheduleRoute struct {
	TrafficWindow      ChannelSmartScheduleTrafficWindow    `json:"-"`
	ChannelId          int                                  `json:"channel_id"`
	ChannelName        string                               `json:"channel_name"`
	ChannelStatus      int                                  `json:"channel_status"`
	ChannelPriority    int64                                `json:"channel_priority"`
	ChannelWeight      uint                                 `json:"channel_weight"`
	Group              string                               `json:"group"`
	Model              string                               `json:"model"`
	Enabled            bool                                 `json:"enabled"`
	Priority           int64                                `json:"priority"`
	Weight             uint                                 `json:"weight"`
	TrafficPausedUntil int64                                `json:"traffic_paused_until"`
	CostRatio          *float64                             `json:"cost_ratio,omitempty"`
	GroupRatio         *float64                             `json:"group_ratio,omitempty"`
	GrossMargin        *float64                             `json:"gross_margin,omitempty"`
	EconomicRole       string                               `json:"economic_role,omitempty"`
	State              ChannelSmartScheduleRouteState       `json:"state"`
	SharedSamples      ChannelSmartScheduleModelSampleState `json:"shared_samples"`
	LogicalChannelId   int64                                `json:"-"`
	LogicalRevision    int64                                `json:"-"`
	LogicalMemberIds   []int                                `json:"-"`
}

type ChannelSmartScheduleRouteResultUpdate struct {
	ChannelId                                     int
	LogicalChannelId                              int64
	LogicalRevision                               int64
	ExpectedLogicalStateRevision                  int64
	LogicalProjectionOnly                         bool
	Group                                         string
	Model                                         string
	Status                                        string
	Error                                         string
	Score                                         *float64
	ScoreDetails                                  *ChannelSmartScheduleScoreDetails
	Priority                                      int64
	Weight                                        uint
	Time                                          int64
	Stability                                     *ChannelSmartScheduleStabilityUpdate
	RuntimeProtectionUntil                        *int64
	RoutingSnapshot                               *ChannelSmartScheduleRoutingSnapshotUpdate
	GuardCurrent                                  bool
	PoolGuard                                     bool
	ObservationOnly                               bool
	AdaptiveOverlayOnly                           bool
	RuntimeStabilityRecovery                      bool
	ExpectedRevision                              int64
	ExpectedControlRevision                       string
	ExpectedEconomicRevision                      string
	ExpectedParticipationSet                      bool
	ExpectedExcluded                              bool
	ExpectedAbilityEnabled                        bool
	ExpectedChannelStatus                         int
	ExpectedPriority                              int64
	ExpectedWeight                                uint
	ApplyPriorityWeight                           bool
	AdaptiveHealthSet                             bool
	AdaptiveHealthState                           string
	AdaptiveHealthPressure                        float64
	AdaptiveHealthFirstTokenWarningRequestPercent float64
	AdaptiveHealthSampleCount                     int64
	AdaptiveHealthLastSampleAt                    int64
	RollingStabilitySet                           bool
	RollingStabilityScore                         *float64
	RollingStabilitySampleCount                   int64
	RollingStabilitySlowCount                     int64
	RollingStabilityAllowedSlowCount              int64
	RollingStabilityUpdatedAt                     int64
	SamplingStateSet                              bool
	SamplingDebt                                  int
	SamplingCandidate                             bool
	SamplingOrder                                 string
	LastSamplingAt                                int64
	RedisRuntimeEventSequence                     int64
}

type ChannelSmartScheduleRouteApplyOutcome struct {
	Key              ChannelSmartScheduleRouteKey
	Applied          bool
	RoutingChanged   bool
	ObservationOnly  bool
	ObservationSince int64
	ConflictReason   string
}

type ChannelSmartScheduleStabilityClearResult struct {
	PreviousState    string
	Cleared          bool
	RoutingChanged   bool
	Priority         int64
	Weight           uint
	ObservationSince int64
}

type ChannelSmartScheduleExplorationClearResult struct {
	PreviousKind   string
	Cleared        bool
	RoutingChanged bool
	Priority       int64
	Weight         uint
}

type ChannelSmartScheduleStabilityUpdate struct {
	State                  string
	Until                  int64
	Since                  int64
	SavedPriority          int64
	SavedWeight            uint
	ReleaseMaxPromptTokens int
}

type ChannelSmartScheduleRoutingSnapshotUpdate struct {
	BaseRank                        int
	BasePriority                    int64
	BaseWeight                      uint
	TemporaryTrafficKind            string
	TemporaryTrafficSince           int64
	TemporaryTrafficTargetPercent   float64
	ExplorationMaxPromptTokens      int
	StabilityReleaseMaxPromptTokens int
	AdaptiveHealthSet               bool
	AdaptiveHealthState             string
	AdaptiveHealthPressure          float64
	AdaptiveHealthSampleCount       int64
	AdaptiveHealthLastSampleAt      int64
}

const (
	ChannelSmartScheduleTemporaryTrafficExploration = "insufficient_samples"
	ChannelSmartScheduleTemporaryTrafficAdaptive    = "adaptive_sampling"
)

type ChannelSmartScheduleChannelConfigResult struct {
	Total          int  `json:"total"`
	Updated        int  `json:"updated"`
	RoutingChanged bool `json:"-"`
}

func abilityPriority(ability Ability) int64 {
	if ability.Priority == nil {
		return 0
	}
	return *ability.Priority
}

func channelSmartScheduleManualPrimaryPriority(
	abilities []Ability,
	states []ChannelSmartScheduleRouteState,
	channelStatusById map[int]int,
	channelId int,
	minimumPriority int64,
) (int64, error) {
	participatingChannelIds := make(map[int]struct{}, len(states))
	for _, state := range states {
		if state.Participates() {
			participatingChannelIds[state.ChannelId] = struct{}{}
		}
	}
	highestOtherPriority := int64(0)
	for _, ability := range abilities {
		if ability.ChannelId == channelId || !ability.Enabled {
			continue
		}
		if _, participates := participatingChannelIds[ability.ChannelId]; !participates {
			continue
		}
		if status, exists := channelStatusById[ability.ChannelId]; !exists || status != common.ChannelStatusEnabled {
			continue
		}
		priority := abilityPriority(ability)
		highestOtherPriority = max(highestOtherPriority, priority)
	}
	if highestOtherPriority == math.MaxInt64 {
		return 0, errors.New("当前路由优先级已达上限，不能固定主渠道")
	}
	return max(highestOtherPriority+1, minimumPriority), nil
}

func channelSmartScheduleRouteKey(channelId int, group string, modelName string) ChannelSmartScheduleRouteKey {
	return ChannelSmartScheduleRouteKey{
		ChannelId: channelId,
		Group:     group,
		Model:     modelName,
	}
}

func InitializeChannelSmartScheduleRouteStates() error {
	channelStatusLock.Lock()
	defer channelStatusLock.Unlock()

	return DB.Transaction(func(tx *gorm.DB) error {
		var channels []Channel
		if err := lockForUpdate(tx).
			Select("id", "priority", "weight").
			Order("id ASC").
			Find(&channels).Error; err != nil {
			return err
		}
		if len(channels) == 0 {
			return nil
		}
		channelIds := make([]int, len(channels))
		for index := range channels {
			channelIds[index] = channels[index].Id
		}
		var states []ChannelSmartScheduleRouteState
		if err := lockForUpdate(tx).
			Order("channel_id ASC, group_name ASC, model_name ASC").
			Find(&states).Error; err != nil {
			return err
		}
		var abilities []Ability
		if err := lockForUpdate(tx).
			Where("channel_id IN ?", channelIds).
			Order("channel_id ASC").
			Order(clause.OrderByColumn{Column: clause.Column{Name: "group"}}).
			Order(clause.OrderByColumn{Column: clause.Column{Name: "model"}}).
			Find(&abilities).Error; err != nil {
			return err
		}
		stateByKey := make(map[ChannelSmartScheduleRouteKey]*ChannelSmartScheduleRouteState, len(states))
		for index := range states {
			state := &states[index]
			stateByKey[channelSmartScheduleRouteKey(state.ChannelId, state.GroupName, state.ModelName)] = state
		}

		newStates := make([]ChannelSmartScheduleRouteState, 0)
		for _, ability := range abilities {
			key := channelSmartScheduleRouteKey(ability.ChannelId, ability.Group, ability.Model)
			if _, exists := stateByKey[key]; exists {
				continue
			}
			state := ChannelSmartScheduleRouteState{
				ChannelId:        ability.ChannelId,
				GroupName:        ability.Group,
				ModelName:        ability.Model,
				ParticipationSet: true,
				Excluded:         true,
				Revision:         1,
			}
			newStates = append(newStates, state)
		}
		if len(newStates) > 0 {
			if err := tx.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(newStates, 500).Error; err != nil {
				return err
			}
			for index := range newStates {
				state := &newStates[index]
				stateByKey[channelSmartScheduleRouteKey(state.ChannelId, state.GroupName, state.ModelName)] = state
			}
		}

		newStateKeys := make(map[ChannelSmartScheduleRouteKey]struct{}, len(newStates))
		for _, state := range newStates {
			newStateKeys[channelSmartScheduleRouteKey(state.ChannelId, state.GroupName, state.ModelName)] = struct{}{}
		}
		for index := range abilities {
			ability := &abilities[index]
			key := channelSmartScheduleRouteKey(ability.ChannelId, ability.Group, ability.Model)
			state := stateByKey[key]
			if state == nil {
				return gorm.ErrRecordNotFound
			}

			routingChanged := false
			if state.Participates() {
				continue
			} else if _, created := newStateKeys[key]; created &&
				(ability.Priority != nil || ability.Weight != 0) {
				if err := clearChannelSmartScheduleAbilityRoutingTx(tx, key); err != nil {
					return err
				}
				routingChanged = true
			}
			if !routingChanged {
				continue
			}
			if _, created := newStateKeys[key]; created {
				continue
			}
			if state.Revision == math.MaxInt64 {
				return errors.New("智能调度路由修订号已达上限")
			}
			state.Revision++
			if err := saveChannelSmartScheduleRouteStateTx(tx, state); err != nil {
				return err
			}
		}
		return nil
	})
}

func GetChannelSmartScheduleRoutes() ([]ChannelSmartScheduleRoute, error) {
	return GetChannelSmartScheduleRoutesWithContext(context.Background())
}

func GetChannelSmartScheduleRoutesWithContext(ctx context.Context) ([]ChannelSmartScheduleRoute, error) {
	if channelSmartScheduleUseSharedReadModel() {
		return channelSmartScheduleSharedRoutes("", "")
	}
	return getChannelSmartScheduleRoutes(ctx, true)
}

func GetChannelSmartScheduleRouteSummaries() ([]ChannelSmartScheduleRoute, error) {
	return GetChannelSmartScheduleRouteSummariesWithContext(context.Background())
}

func GetChannelSmartScheduleRouteSummariesWithContext(ctx context.Context) ([]ChannelSmartScheduleRoute, error) {
	if channelSmartScheduleUseSharedReadModel() {
		return channelSmartScheduleSharedRoutes("", "")
	}
	return getChannelSmartScheduleRoutes(ctx, false)
}

// GetChannelSmartScheduleRoutePool loads one exact group/model pool for a
// request-driven adaptive refresh. It avoids materializing unrelated route
// states and shared sample buffers on every runtime event.
func GetChannelSmartScheduleRoutePool(group string, modelName string) ([]ChannelSmartScheduleRoute, error) {
	group = strings.TrimSpace(group)
	modelName = strings.TrimSpace(modelName)
	if group == "" || modelName == "" {
		return []ChannelSmartScheduleRoute{}, nil
	}
	if channelSmartScheduleUseSharedReadModel() {
		return channelSmartScheduleSharedRoutes(group, modelName)
	}
	return getChannelSmartScheduleRoutePool(context.Background(), group, modelName, true)
}

// GetChannelSmartScheduleRoutePoolForRefresh reads current persisted state for
// guarded background writes. Published dashboard snapshots can lag behind the
// preceding runtime event and must not be reused as a write revision. Live
// samples come from Redis, so only the observation boundary is needed here.
func GetChannelSmartScheduleRoutePoolForRefresh(ctx context.Context, group string, modelName string) ([]ChannelSmartScheduleRoute, error) {
	group = strings.TrimSpace(group)
	modelName = strings.TrimSpace(modelName)
	if group == "" || modelName == "" {
		return []ChannelSmartScheduleRoute{}, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return getChannelSmartScheduleRoutePool(ctx, group, modelName, false)
}

func getChannelSmartScheduleRoutePool(ctx context.Context, group, modelName string, includeSampleHistory bool) ([]ChannelSmartScheduleRoute, error) {
	db := DB.WithContext(ctx)
	var abilities []Ability
	if err := db.Where(&Ability{Group: group, Model: modelName}).
		Order("channel_id ASC").Find(&abilities).Error; err != nil {
		return nil, err
	}
	if len(abilities) == 0 {
		return []ChannelSmartScheduleRoute{}, nil
	}
	channelIds := make([]int, 0, len(abilities))
	for _, ability := range abilities {
		channelIds = append(channelIds, ability.ChannelId)
	}
	var channels []Channel
	if err := db.Select("id", "name", "status", "priority", "weight").
		Where("id IN ?", channelIds).Find(&channels).Error; err != nil {
		return nil, err
	}
	var states []ChannelSmartScheduleRouteState
	if err := db.Where("group_name = ? AND model_name = ?", group, modelName).
		Find(&states).Error; err != nil {
		return nil, err
	}
	pausedUntilByChannel := make(map[int]int64)
	var pauses []ChannelSmartScheduleGroupPause
	if err := db.Select("channel_id", "paused_until").
		Where(
			"group_name = ? AND model_name = ? AND channel_id IN ? AND paused_until > ?",
			group, modelName, channelIds, common.GetTimestamp(),
		).
		Find(&pauses).Error; err != nil {
		return nil, err
	}
	for _, pause := range pauses {
		pausedUntilByChannel[pause.ChannelId] = pause.PausedUntil
	}
	normalizedModelName := channelSmartScheduleModelName(modelName)
	var sharedSampleStates []ChannelSmartScheduleModelSampleState
	sampleQuery := db.Where("channel_id IN ? AND model_name = ?", channelIds, normalizedModelName)
	if !includeSampleHistory {
		sampleQuery = sampleQuery.Select("channel_id", "model_name", "observation_since")
	}
	if err := sampleQuery.Find(&sharedSampleStates).Error; err != nil {
		return nil, err
	}
	channelById := make(map[int]Channel, len(channels))
	for _, channel := range channels {
		channelById[channel.Id] = channel
	}
	stateByChannel := make(map[int]ChannelSmartScheduleRouteState, len(states))
	for _, state := range states {
		stateByChannel[state.ChannelId] = state
	}
	sharedSamplesByChannel := make(map[int]ChannelSmartScheduleModelSampleState, len(sharedSampleStates))
	for _, state := range sharedSampleStates {
		sharedSamplesByChannel[state.ChannelId] = state
	}
	routes := make([]ChannelSmartScheduleRoute, 0, len(abilities))
	for _, ability := range abilities {
		channel, exists := channelById[ability.ChannelId]
		if !exists {
			continue
		}
		priority, weight := channelSmartScheduleAbilityRouting(ability)
		sharedSamples := sharedSamplesByChannel[ability.ChannelId]
		if sharedSamples.ChannelId == 0 {
			sharedSamples.ChannelId = ability.ChannelId
			sharedSamples.ModelName = normalizedModelName
		}
		routes = append(routes, ChannelSmartScheduleRoute{
			ChannelId: ability.ChannelId, ChannelName: channel.Name,
			ChannelStatus: channel.Status, ChannelPriority: channel.GetPriority(),
			ChannelWeight: uint(channel.GetWeight()), Group: group, Model: modelName,
			Enabled: ability.Enabled, Priority: priority, Weight: weight,
			TrafficPausedUntil: pausedUntilByChannel[ability.ChannelId], State: stateByChannel[ability.ChannelId],
			SharedSamples: sharedSamples,
		})
	}
	return routes, nil
}

func getChannelSmartScheduleRoutes(ctx context.Context, includeSharedSamples bool) ([]ChannelSmartScheduleRoute, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	db := DB.WithContext(ctx)
	var abilities []Ability
	if err := db.Find(&abilities).Error; err != nil {
		return nil, err
	}
	var channels []Channel
	if err := db.Select("id", "name", "status", "priority", "weight").Find(&channels).Error; err != nil {
		return nil, err
	}
	var states []ChannelSmartScheduleRouteState
	if err := db.Find(&states).Error; err != nil {
		return nil, err
	}
	groupPauses, err := loadActiveChannelSmartScheduleGroupPauses(db, common.GetTimestamp())
	if err != nil {
		return nil, err
	}
	var sharedSampleStates []ChannelSmartScheduleModelSampleState
	if includeSharedSamples {
		if err := db.Find(&sharedSampleStates).Error; err != nil {
			return nil, err
		}
	}
	channelById := make(map[int]Channel, len(channels))
	for _, channel := range channels {
		channelById[channel.Id] = channel
	}
	stateByKey := make(map[ChannelSmartScheduleRouteKey]ChannelSmartScheduleRouteState, len(states))
	for _, state := range states {
		stateByKey[channelSmartScheduleRouteKey(state.ChannelId, state.GroupName, state.ModelName)] = state
	}
	pausedUntilByKey := channelSmartScheduleGroupPauseUntilByKey(groupPauses)
	sharedSamplesByModel := make(map[channelSmartScheduleModelKey]ChannelSmartScheduleModelSampleState, len(sharedSampleStates))
	for _, state := range sharedSampleStates {
		modelName := channelSmartScheduleModelName(state.ModelName)
		state.ModelName = modelName
		sharedSamplesByModel[channelSmartScheduleModelKey{channelId: state.ChannelId, modelName: modelName}] = state
	}
	routes := make([]ChannelSmartScheduleRoute, 0, len(abilities))
	for _, ability := range abilities {
		channel, exists := channelById[ability.ChannelId]
		if !exists {
			continue
		}
		key := channelSmartScheduleRouteKey(ability.ChannelId, ability.Group, ability.Model)
		modelKey := channelSmartScheduleModelKey{
			channelId: ability.ChannelId,
			modelName: channelSmartScheduleModelName(ability.Model),
		}
		sharedSamples := sharedSamplesByModel[modelKey]
		if sharedSamples.ChannelId == 0 {
			sharedSamples.ChannelId = ability.ChannelId
			sharedSamples.ModelName = ability.Model
		}
		state := stateByKey[key]
		priority, weight := channelSmartScheduleAbilityRouting(ability)
		routes = append(routes, ChannelSmartScheduleRoute{
			ChannelId:       ability.ChannelId,
			ChannelName:     channel.Name,
			ChannelStatus:   channel.Status,
			ChannelPriority: channel.GetPriority(),
			ChannelWeight:   uint(channel.GetWeight()),
			Group:           ability.Group,
			Model:           ability.Model,
			Enabled:         ability.Enabled,
			Priority:        priority,
			Weight:          weight,
			TrafficPausedUntil: pausedUntilByKey[channelSmartScheduleRouteKey(
				ability.ChannelId, ability.Group, ability.Model,
			)],
			State:         state,
			SharedSamples: sharedSamples,
		})
	}
	sort.Slice(routes, func(i int, j int) bool {
		if routes[i].Group != routes[j].Group {
			return routes[i].Group < routes[j].Group
		}
		if routes[i].Model != routes[j].Model {
			return routes[i].Model < routes[j].Model
		}
		return routes[i].ChannelId < routes[j].ChannelId
	})
	return routes, nil
}

func SaveChannelSmartScheduleRouteConfig(channelId int, group string, modelName string, excluded bool) (state ChannelSmartScheduleRouteState, routingChanged bool, err error) {
	channelStatusLock.Lock()
	defer channelStatusLock.Unlock()

	err = DB.Transaction(func(tx *gorm.DB) error {
		pools := []channelSmartScheduleRoutePool{{group: group, model: modelName}}
		channels, err := lockChannelSmartScheduleRoutePoolChannelsTx(tx, group, modelName, channelId)
		if err != nil {
			return err
		}
		states, err := lockChannelSmartScheduleRoutePoolStatesTx(tx, pools)
		if err != nil {
			return err
		}
		abilities, err := lockChannelSmartScheduleRoutePoolAbilitiesTx(tx, pools)
		if err != nil {
			return err
		}

		var targetChannel *Channel
		for index := range channels {
			if channels[index].Id == channelId {
				targetChannel = &channels[index]
				break
			}
		}
		if targetChannel == nil {
			return gorm.ErrRecordNotFound
		}

		var targetState *ChannelSmartScheduleRouteState
		for index := range states {
			if states[index].ChannelId == channelId {
				targetState = &states[index]
				break
			}
		}
		created := targetState == nil
		if created {
			targetState = &ChannelSmartScheduleRouteState{
				ChannelId: channelId,
				GroupName: group,
				ModelName: modelName,
			}
		}
		var targetAbility *Ability
		for index := range abilities {
			if abilities[index].ChannelId == channelId {
				targetAbility = &abilities[index]
				break
			}
		}
		if targetAbility == nil {
			return gorm.ErrRecordNotFound
		}

		wasParticipating := targetState.Participates()
		participationChanged := !targetState.ParticipationSet || targetState.Excluded != excluded
		targetState.ParticipationSet = true
		targetState.Excluded = excluded
		stateChanged := created || participationChanged
		routingChanged = participationChanged
		if excluded {
			if targetState.ManualPrimaryUntil > 0 || targetState.ManualPrimarySaved {
				changed, restoreErr := restoreChannelSmartScheduleRoutePrimaryTx(tx, targetState, targetAbility)
				if restoreErr != nil {
					return restoreErr
				}
				routingChanged = routingChanged || changed
				changed, clearErr := clearChannelSmartScheduleRoutePoolTemporaryTrafficTx(
					tx, states, abilities, group, modelName, common.GetTimestamp(),
				)
				if clearErr != nil {
					return clearErr
				}
				routingChanged = routingChanged || changed
			}
			if targetAbility.Priority != nil || targetAbility.Weight != 0 {
				routingChanged = true
			}
			if err := clearChannelSmartScheduleAbilityRoutingTx(
				tx, channelSmartScheduleRouteKey(channelId, group, modelName),
			); err != nil {
				return err
			}
			targetAbility.Priority = nil
			targetAbility.Weight = 0
			stateChanged = resetChannelSmartScheduleInactiveRouteState(targetState) || stateChanged
		} else if !excluded && !wasParticipating {
			stateChanged = resetChannelSmartScheduleInactiveRouteState(targetState) || stateChanged
		}
		if !stateChanged && !routingChanged {
			state = *targetState
			return nil
		}
		if targetState.Revision == math.MaxInt64 {
			return errors.New("智能调度路由修订号已达上限")
		}
		targetState.Revision++
		if created {
			if err := tx.Create(targetState).Error; err != nil {
				return err
			}
		} else if err := saveChannelSmartScheduleRouteStateTx(tx, targetState); err != nil {
			return err
		}
		changedKeys, err := reapplyChannelSmartScheduleRoutePrimariesTxWithChanges(tx, pools)
		if err != nil {
			return err
		}
		routingChanged = routingChanged || len(changedKeys) > 0
		if err := tx.Where("channel_id = ? AND group_name = ? AND model_name = ?", channelId, group, modelName).
			First(targetState).Error; err != nil {
			return err
		}
		state = *targetState
		return nil
	})
	return state, routingChanged, err
}

func SaveChannelSmartScheduleChannelConfig(channelId int, excluded bool) (result ChannelSmartScheduleChannelConfigResult, err error) {
	channelStatusLock.Lock()
	defer channelStatusLock.Unlock()

	err = DB.Transaction(func(tx *gorm.DB) error {
		var channels []Channel
		if err := lockForUpdate(tx).
			Select("id", "priority", "weight").
			Order("id ASC").
			Find(&channels).Error; err != nil {
			return err
		}
		var targetChannel *Channel
		for index := range channels {
			if channels[index].Id == channelId {
				targetChannel = &channels[index]
				break
			}
		}
		if targetChannel == nil {
			return gorm.ErrRecordNotFound
		}

		var configuredAbilities []Ability
		if err := tx.Select(commonGroupCol, "model").
			Where("channel_id = ?", channelId).
			Find(&configuredAbilities).Error; err != nil {
			return err
		}
		pools := channelSmartScheduleRoutePoolsFromAbilities(configuredAbilities)
		if len(pools) == 0 {
			return nil
		}
		states, err := lockChannelSmartScheduleRoutePoolStatesTx(tx, pools)
		if err != nil {
			return err
		}
		abilities, err := lockChannelSmartScheduleRoutePoolAbilitiesTx(tx, pools)
		if err != nil {
			return err
		}

		stateByKey := make(map[ChannelSmartScheduleRouteKey]*ChannelSmartScheduleRouteState, len(states))
		for index := range states {
			state := &states[index]
			stateByKey[channelSmartScheduleRouteKey(state.ChannelId, state.GroupName, state.ModelName)] = state
		}

		now := common.GetTimestamp()
		for index := range abilities {
			ability := &abilities[index]
			if ability.ChannelId != channelId {
				continue
			}
			result.Total++
			key := channelSmartScheduleRouteKey(channelId, ability.Group, ability.Model)
			state := stateByKey[key]
			created := state == nil
			if created {
				state = &ChannelSmartScheduleRouteState{
					ChannelId: channelId,
					GroupName: ability.Group,
					ModelName: ability.Model,
				}
			}
			wasParticipating := state.Participates()
			participationChanged := !state.ParticipationSet || state.Excluded != excluded
			state.ParticipationSet = true
			state.Excluded = excluded
			stateChanged := created || participationChanged
			routingChanged := participationChanged
			if excluded {
				if state.ManualPrimaryUntil > 0 || state.ManualPrimarySaved {
					changed, restoreErr := restoreChannelSmartScheduleRoutePrimaryTx(tx, state, ability)
					if restoreErr != nil {
						return restoreErr
					}
					routingChanged = routingChanged || changed
					changed, clearErr := clearChannelSmartScheduleRoutePoolTemporaryTrafficTx(
						tx, states, abilities, ability.Group, ability.Model, now,
					)
					if clearErr != nil {
						return clearErr
					}
					routingChanged = routingChanged || changed
				}
				if ability.Priority != nil || ability.Weight != 0 {
					routingChanged = true
				}
				if err := clearChannelSmartScheduleAbilityRoutingTx(tx, key); err != nil {
					return err
				}
				ability.Priority = nil
				ability.Weight = 0
				stateChanged = resetChannelSmartScheduleInactiveRouteState(state) || stateChanged
			} else if !excluded && !wasParticipating {
				stateChanged = resetChannelSmartScheduleInactiveRouteState(state) || stateChanged
			}
			if !stateChanged && !routingChanged {
				continue
			}
			if state.Revision == math.MaxInt64 {
				return errors.New("智能调度路由修订号已达上限")
			}
			state.Revision++
			if created {
				if err := tx.Create(state).Error; err != nil {
					return err
				}
			} else if err := saveChannelSmartScheduleRouteStateTx(tx, state); err != nil {
				return err
			}
			result.Updated++
			result.RoutingChanged = result.RoutingChanged || routingChanged
		}
		changedKeys, err := reapplyChannelSmartScheduleRoutePrimariesTxWithChanges(tx, pools)
		if err != nil {
			return err
		}
		result.RoutingChanged = result.RoutingChanged || len(changedKeys) > 0
		return nil
	})
	return result, err
}

func SaveChannelSmartScheduleRoutePrimary(
	channelId int,
	group string,
	modelName string,
	options ChannelSmartScheduleRoutePrimaryOptions,
) (result ChannelSmartScheduleRoutePrimaryResult, err error) {
	durationMinutes := options.DurationMinutes
	if options.PreserveUntil && durationMinutes != ChannelSmartSchedulePermanentDurationMinutes {
		return result, errors.New("保留到期时间时不能同时设置固定时长")
	}
	if durationMinutes != ChannelSmartSchedulePermanentDurationMinutes &&
		(durationMinutes < 0 || durationMinutes > ChannelSmartScheduleManualPrimaryMaxMinutes) {
		return result, fmt.Errorf("主渠道固定时间必须在 0 到 %d 分钟之间", ChannelSmartScheduleManualPrimaryMaxMinutes)
	}
	channelStatusLock.Lock()
	defer channelStatusLock.Unlock()

	now := common.GetTimestamp()
	err = DB.Transaction(func(tx *gorm.DB) error {
		trafficPolicy, err := channelSmartScheduleTrafficPolicyTx(lockForUpdate(tx))
		if err != nil {
			return err
		}
		pool := channelSmartScheduleRoutePool{group: group, model: modelName}
		if durationMinutes != 0 && trafficPolicy.fixedOrder(pool) != nil {
			return errors.New("该调度池已使用手动顺序，请在分组策略中调整渠道顺位")
		}
		channels, err := lockChannelSmartScheduleRoutePoolChannelsTx(tx, group, modelName, channelId)
		if err != nil {
			return err
		}
		identity, err := lockLogicalSmartScheduleMemberTx(tx, channelId)
		if err != nil {
			return err
		}
		var targetChannel *Channel
		channelStatusById := make(map[int]int, len(channels))
		for index := range channels {
			channelStatusById[channels[index].Id] = channels[index].Status
			if channels[index].Id == channelId {
				targetChannel = &channels[index]
			}
		}

		var states []ChannelSmartScheduleRouteState
		if err := lockForUpdate(tx).
			Where("group_name = ? AND model_name = ?", group, modelName).
			Order("channel_id ASC").
			Find(&states).Error; err != nil {
			return err
		}
		stateByChannel := make(map[int]*ChannelSmartScheduleRouteState, len(states))
		for index := range states {
			stateByChannel[states[index].ChannelId] = &states[index]
		}
		targetState := stateByChannel[channelId]
		if targetState == nil {
			return gorm.ErrRecordNotFound
		}
		abilities, err := lockChannelSmartScheduleRoutePoolAbilitiesTx(
			tx,
			[]channelSmartScheduleRoutePool{{group: group, model: modelName}},
		)
		if err != nil {
			return err
		}
		abilityByChannel := make(map[int]*Ability, len(abilities))
		for index := range abilities {
			abilityByChannel[abilities[index].ChannelId] = &abilities[index]
		}
		targetAbility := abilityByChannel[channelId]
		now = common.GetTimestamp()
		until := channelSmartSchedulePrimaryRuleUntil(now, durationMinutes)
		if options.PreserveUntil {
			if targetState.ManualPrimaryUntil <= now || targetState.ManualPrimaryChannelRule {
				return errors.New("单模型固定已过期、已解除或已变为渠道固定，请刷新后重试")
			}
			until = targetState.ManualPrimaryUntil
		}

		if durationMinutes == 0 {
			if trafficPolicy.fixedOrder(pool) != nil {
				result.RoutingChanged, err = restoreChannelSmartScheduleRoutePrimaryTx(tx, targetState, targetAbility)
				result.State = *targetState
				return err
			}
			if targetState.ManualPrimaryUntil <= 0 && !targetState.ManualPrimarySaved {
				changedKeys, reapplyErr := reapplyChannelSmartScheduleRoutePrimariesTxWithChanges(
					tx, []channelSmartScheduleRoutePool{{group: group, model: modelName}},
				)
				if reapplyErr != nil {
					return reapplyErr
				}
				result.RoutingChanged = result.RoutingChanged || len(changedKeys) > 0
				if err := tx.Where("channel_id = ? AND group_name = ? AND model_name = ?", channelId, group, modelName).
					First(targetState).Error; err != nil {
					return err
				}
				result.State = *targetState
				return nil
			}
			changed, restoreErr := restoreChannelSmartScheduleRoutePrimaryTx(tx, targetState, targetAbility)
			if restoreErr != nil {
				return restoreErr
			}
			result.RoutingChanged = result.RoutingChanged || changed
			changed, clearErr := clearChannelSmartScheduleRoutePoolTemporaryTrafficTx(
				tx, states, abilities, group, modelName, now,
			)
			if clearErr != nil {
				return clearErr
			}
			result.RoutingChanged = result.RoutingChanged || changed
			changedKeys, reapplyErr := reapplyChannelSmartScheduleRoutePrimariesTxWithChanges(
				tx, []channelSmartScheduleRoutePool{{group: group, model: modelName}},
			)
			if reapplyErr != nil {
				return reapplyErr
			}
			result.RoutingChanged = result.RoutingChanged || len(changedKeys) > 0
			if err := tx.Where("channel_id = ? AND group_name = ? AND model_name = ?", channelId, group, modelName).
				First(targetState).Error; err != nil {
				return err
			}
			result.State = *targetState
			return nil
		}

		for index := range states {
			state := &states[index]
			if state.ChannelId == channelId || state.ManualPrimaryUntil <= 0 {
				continue
			}
			changed, restoreErr := restoreChannelSmartScheduleRoutePrimaryTx(
				tx, state, abilityByChannel[state.ChannelId],
			)
			if restoreErr != nil {
				return restoreErr
			}
			result.RoutingChanged = result.RoutingChanged || changed
		}

		if targetAbility == nil {
			return gorm.ErrRecordNotFound
		}

		if targetChannel == nil {
			return gorm.ErrRecordNotFound
		}
		if targetChannel.Status != common.ChannelStatusEnabled {
			return errors.New("渠道已禁用，不能固定为主渠道")
		}
		if !targetAbility.Enabled {
			return errors.New("该分组和模型路由已禁用，不能固定为主渠道")
		}
		if !targetState.Participates() {
			return errors.New("该分组和模型路由未参与智能调度，不能固定为主渠道")
		}
		if targetState.ManualPrimaryUntil <= now || !targetState.ManualPrimarySaved || !options.AllowStabilityDegrade {
			cleared, err := clearLogicalSmartScheduleStabilityTx(tx, identity, group, modelName,
				"管理员确认固定主渠道，已解除稳定性保护", options.ConfirmStabilityOverride)
			if err != nil {
				return err
			}
			result.StabilityProtectionCleared = cleared.Cleared
			result.ObservationSince = cleared.ObservationSince
			result.RoutingChanged = result.RoutingChanged || cleared.RoutingChanged
		}
		currentPriority, currentWeight := channelSmartScheduleAbilityRouting(*targetAbility)
		if targetState.ManualPrimaryUntil > now && targetState.ManualPrimarySaved &&
			targetState.StabilityState != "" && options.AllowStabilityDegrade {
			if targetState.Revision == math.MaxInt64 {
				return errors.New("智能调度路由修订号已达上限")
			}
			targetState.ManualPrimaryUntil = until
			targetState.ManualPrimaryAllowStabilityDegrade = options.AllowStabilityDegrade
			targetState.ManualPrimaryChannelRule = false
			targetState.Revision++
			if err := saveChannelSmartScheduleRouteStateTx(tx, targetState); err != nil {
				return err
			}
			if err := reapplyChannelSmartScheduleRoutePrimariesTx(tx, []channelSmartScheduleRoutePool{{group: group, model: modelName}}); err != nil {
				return err
			}
			if err := tx.Where("channel_id = ? AND group_name = ? AND model_name = ?", channelId, group, modelName).
				First(targetState).Error; err != nil {
				return err
			}
			result.State = *targetState
			return nil
		}

		if targetState.ManualPrimaryUntil > 0 && targetState.ManualPrimaryUntil <= now {
			changed, restoreErr := restoreChannelSmartScheduleRoutePrimaryTx(tx, targetState, targetAbility)
			if restoreErr != nil {
				return restoreErr
			}
			result.RoutingChanged = result.RoutingChanged || changed
			currentPriority, currentWeight = channelSmartScheduleAbilityRouting(*targetAbility)
		}
		if targetState.StabilityState != "" {
			if !options.ConfirmStabilityOverride {
				return ErrChannelSmartScheduleRouteStabilityProtected
			}
			clearResult, clearErr := clearChannelSmartScheduleRouteStabilityTx(
				tx,
				targetState,
				targetAbility,
				options.StabilityFallbackPriority,
				options.StabilityFallbackWeight,
				"管理员确认固定主渠道，已解除稳定性保护",
			)
			if clearErr != nil {
				return clearErr
			}
			result.StabilityProtectionCleared = clearResult.Cleared
			result.ObservationSince = clearResult.ObservationSince
			result.RoutingChanged = result.RoutingChanged || clearResult.RoutingChanged
			currentPriority, currentWeight = channelSmartScheduleAbilityRouting(*targetAbility)
		}

		if targetState.TemporaryTrafficKind != "" {
			restoredPriority := targetState.BasePriority
			restoredWeight := targetState.BaseWeight
			if targetAbility.Priority == nil || currentPriority != restoredPriority || currentWeight != restoredWeight {
				if err := updateAbilitySmartSchedulePriorityWeightTx(
					tx,
					channelSmartScheduleRouteKey(channelId, group, modelName),
					&restoredPriority,
					&restoredWeight,
				); err != nil {
					return err
				}
				result.RoutingChanged = true
				targetAbility.Priority = &restoredPriority
				targetAbility.Weight = restoredWeight
				currentPriority = restoredPriority
				currentWeight = restoredWeight
			}
			targetState.TemporaryTrafficKind = ""
			targetState.TemporaryTrafficSince = 0
			targetState.TemporaryTrafficTargetPercent = 0
			targetState.ExplorationMaxPromptTokens = 0
			targetState.StabilityReleaseMaxPromptTokens = 0
		}

		if targetState.ManualPrimaryUntil <= now || !targetState.ManualPrimarySaved {
			targetState.ManualPrimarySaved = true
			targetState.ManualPrimarySavedPriority = currentPriority
			targetState.ManualPrimarySavedWeight = currentWeight
		}
		minimumPriority := currentPriority
		if targetState.ManualPrimaryUntil > now && targetState.ManualPrimarySaved {
			minimumPriority = max(minimumPriority, targetState.LastSchedulePriority)
		}
		manualPriority, err := channelSmartScheduleManualPrimaryPriority(
			abilities,
			states,
			channelStatusById,
			channelId,
			minimumPriority,
		)
		if err != nil {
			return err
		}
		manualWeight := uint(1000)
		if targetAbility.Priority == nil || currentPriority != manualPriority || currentWeight != manualWeight {
			if err := updateAbilitySmartSchedulePriorityWeightTx(
				tx,
				channelSmartScheduleRouteKey(channelId, group, modelName),
				&manualPriority,
				&manualWeight,
			); err != nil {
				return err
			}
			result.RoutingChanged = true
		}

		if targetState.Revision == math.MaxInt64 {
			return errors.New("智能调度路由修订号已达上限")
		}
		targetState.ManualPrimaryUntil = until
		targetState.ManualPrimaryAllowStabilityDegrade = options.AllowStabilityDegrade
		targetState.ManualPrimaryChannelRule = false
		targetState.LastScheduleStatus = ChannelSmartScheduleStatusSucceeded
		targetState.LastScheduleError = "管理员已固定该路由为主渠道"
		targetState.LastScheduleScore = nil
		targetState.LastScheduleScoreAt = 0
		targetState.LastScheduleScoreDetails = ""
		targetState.LastSchedulePriority = manualPriority
		targetState.LastScheduleWeight = manualWeight
		targetState.LastScheduleTime = now
		targetState.Revision++
		if err := saveChannelSmartScheduleRouteStateTx(tx, targetState); err != nil {
			return err
		}
		changedKeys, err := reapplyChannelSmartScheduleRoutePrimariesTxWithChanges(
			tx, []channelSmartScheduleRoutePool{{group: group, model: modelName}},
		)
		if err != nil {
			return err
		}
		result.RoutingChanged = result.RoutingChanged || len(changedKeys) > 0
		if err := tx.Where("channel_id = ? AND group_name = ? AND model_name = ?", channelId, group, modelName).
			First(targetState).Error; err != nil {
			return err
		}
		result.State = *targetState
		return nil
	})
	return result, err
}

func ClearExpiredChannelSmartScheduleRoutePrimaries(now int64) (routingChanged bool, err error) {
	if now <= 0 {
		now = common.GetTimestamp()
	}
	channelStatusLock.Lock()
	defer channelStatusLock.Unlock()

	err = DB.Transaction(func(tx *gorm.DB) error {
		var expiredStates []ChannelSmartScheduleRouteState
		if err := tx.Select("channel_id", "group_name", "model_name").
			Where("manual_primary_until > ? AND manual_primary_until <= ?", 0, now).
			Find(&expiredStates).Error; err != nil {
			return err
		}
		var expiredRules []ChannelSmartScheduleChannelPrimaryRule
		if tx.Migrator().HasTable(&ChannelSmartScheduleChannelPrimaryRule{}) {
			if err := tx.Where("manual_primary_until > ? AND manual_primary_until <= ?", 0, now).
				Find(&expiredRules).Error; err != nil {
				return err
			}
		}
		if len(expiredStates) == 0 && len(expiredRules) == 0 {
			return nil
		}
		expiredPools := make([]channelSmartScheduleRoutePool, 0, len(expiredStates))
		for _, state := range expiredStates {
			expiredPools = append(expiredPools, channelSmartScheduleRoutePool{
				group: state.GroupName,
				model: state.ModelName,
			})
		}
		channelIds := make([]int, 0, len(expiredStates)+len(expiredRules))
		for _, state := range expiredStates {
			channelIds = append(channelIds, state.ChannelId)
		}
		for _, rule := range expiredRules {
			channelIds = append(channelIds, rule.ChannelId)
		}
		if len(expiredRules) > 0 {
			var ruleAbilities []Ability
			if err := tx.Select(commonGroupCol, "model", "channel_id").
				Where("channel_id IN ?", channelIds).
				Find(&ruleAbilities).Error; err != nil {
				return err
			}
			expiredPools = append(expiredPools, channelSmartScheduleRoutePoolsFromAbilities(ruleAbilities)...)
		}
		expiredPools = channelSmartScheduleRoutePoolsFromAbilities(nil, expiredPools...)
		for _, pool := range expiredPools {
			var poolChannelIds []int
			if err := tx.Model(&Ability{}).
				Where(&Ability{Group: pool.group, Model: pool.model}).
				Pluck("channel_id", &poolChannelIds).Error; err != nil {
				return err
			}
			channelIds = append(channelIds, poolChannelIds...)
		}
		if tx.Migrator().HasTable(&Channel{}) {
			if _, err := lockChannelsForDependentWriteTx(tx, channelIds); err != nil {
				return err
			}
		}
		if len(expiredPools) == 0 {
			if len(expiredRules) > 0 {
				ruleIds := make([]int64, 0, len(expiredRules))
				for _, rule := range expiredRules {
					ruleIds = append(ruleIds, rule.Id)
				}
				if err := tx.Where("id IN ?", ruleIds).Delete(&ChannelSmartScheduleChannelPrimaryRule{}).Error; err != nil {
					return err
				}
			}
			return nil
		}
		states, err := lockChannelSmartScheduleRoutePoolStatesTx(tx, expiredPools)
		if err != nil {
			return err
		}
		abilities, err := lockChannelSmartScheduleRoutePoolAbilitiesTx(tx, expiredPools)
		if err != nil {
			return err
		}
		if len(expiredRules) > 0 {
			ruleIds := make([]int64, 0, len(expiredRules))
			for _, rule := range expiredRules {
				ruleIds = append(ruleIds, rule.Id)
			}
			var lockedRules []ChannelSmartScheduleChannelPrimaryRule
			if err := lockForUpdate(tx).Where("id IN ?", ruleIds).Find(&lockedRules).Error; err != nil {
				return err
			}
			if err := tx.Where("id IN ?", ruleIds).Delete(&ChannelSmartScheduleChannelPrimaryRule{}).Error; err != nil {
				return err
			}
		}
		abilityByKey := make(map[ChannelSmartScheduleRouteKey]*Ability, len(abilities))
		for index := range abilities {
			ability := &abilities[index]
			abilityByKey[channelSmartScheduleRouteKey(ability.ChannelId, ability.Group, ability.Model)] = ability
		}

		for index := range states {
			state := &states[index]
			if state.ManualPrimaryUntil <= 0 || state.ManualPrimaryUntil > now {
				continue
			}
			changed, restoreErr := restoreChannelSmartScheduleRoutePrimaryTx(
				tx,
				state,
				abilityByKey[channelSmartScheduleRouteKey(state.ChannelId, state.GroupName, state.ModelName)],
			)
			if restoreErr != nil {
				return restoreErr
			}
			routingChanged = routingChanged || changed
		}
		for _, pool := range expiredPools {
			changed, clearErr := clearChannelSmartScheduleRoutePoolTemporaryTrafficTx(
				tx, states, abilities, pool.group, pool.model, now,
			)
			if clearErr != nil {
				return clearErr
			}
			routingChanged = routingChanged || changed
		}
		changedKeys, err := reapplyChannelSmartScheduleRoutePrimariesTxWithChanges(tx, expiredPools)
		if err != nil {
			return err
		}
		routingChanged = routingChanged || len(changedKeys) > 0
		return nil
	})
	if err != nil {
		routingChanged = false
	}
	return routingChanged, err
}

func restoreChannelSmartScheduleRoutePrimaryTx(
	tx *gorm.DB,
	state *ChannelSmartScheduleRouteState,
	ability *Ability,
) (routingChanged bool, err error) {
	if state.ManualPrimaryUntil <= 0 && !state.ManualPrimarySaved && !state.ManualPrimaryChannelRule {
		return false, nil
	}
	if state.Revision == math.MaxInt64 {
		return false, errors.New("智能调度路由修订号已达上限")
	}
	routingChanged, err = suspendChannelSmartSchedulePrimaryRoutingTx(tx, state, ability)
	if err != nil {
		return false, err
	}
	state.ManualPrimaryUntil = 0
	state.ManualPrimaryAllowStabilityDegrade = false
	state.ManualPrimaryChannelRule = false
	state.ManualPrimarySaved = false
	state.ManualPrimarySavedPriority = 0
	state.ManualPrimarySavedWeight = 0
	state.Revision++
	if err := saveChannelSmartScheduleRouteStateTx(tx, state); err != nil {
		return false, err
	}
	return routingChanged, nil
}

// Withdraw only the pin's priority and weight. The caller persists the state
// after deciding whether the underlying pin is suspended or released.
func suspendChannelSmartSchedulePrimaryRoutingTx(
	tx *gorm.DB,
	state *ChannelSmartScheduleRouteState,
	ability *Ability,
) (routingChanged bool, err error) {
	if state.ManualPrimarySaved && state.StabilityState == "" && ability != nil && state.Participates() {
		if ability.Priority == nil || abilityPriority(*ability) != state.ManualPrimarySavedPriority ||
			ability.Weight != state.ManualPrimarySavedWeight {
			priority := state.ManualPrimarySavedPriority
			weight := state.ManualPrimarySavedWeight
			if err := updateAbilitySmartSchedulePriorityWeightTx(
				tx,
				channelSmartScheduleRouteKey(state.ChannelId, state.GroupName, state.ModelName),
				&priority,
				&weight,
			); err != nil {
				return false, err
			}
			ability.Priority = &priority
			ability.Weight = weight
			routingChanged = true
		}
	} else if state.ManualPrimarySaved && ability != nil && !state.Participates() {
		if ability.Priority != nil || ability.Weight != 0 {
			if err := clearChannelSmartScheduleAbilityRoutingTx(
				tx,
				channelSmartScheduleRouteKey(state.ChannelId, state.GroupName, state.ModelName),
			); err != nil {
				return false, err
			}
			ability.Priority = nil
			ability.Weight = 0
			routingChanged = true
		}
	}
	if state.ManualPrimarySaved && state.StabilityState != "" {
		state.StabilitySavedPriority = state.ManualPrimarySavedPriority
		state.StabilitySavedWeight = state.ManualPrimarySavedWeight
	}
	return routingChanged, nil
}

func clearChannelSmartScheduleRoutePoolTemporaryTrafficTx(
	tx *gorm.DB,
	states []ChannelSmartScheduleRouteState,
	abilities []Ability,
	group string,
	modelName string,
	now int64,
) (routingChanged bool, err error) {
	if now <= 0 {
		now = common.GetTimestamp()
	}
	abilityByKey := make(map[ChannelSmartScheduleRouteKey]*Ability, len(abilities))
	for index := range abilities {
		ability := &abilities[index]
		abilityByKey[channelSmartScheduleRouteKey(ability.ChannelId, ability.Group, ability.Model)] = ability
	}
	for index := range states {
		state := &states[index]
		ability := abilityByKey[channelSmartScheduleRouteKey(state.ChannelId, state.GroupName, state.ModelName)]
		if state.GroupName == group && state.ModelName == modelName &&
			state.ManualPrimaryUntil > now && state.Participates() && state.StabilityState == "" &&
			ability != nil && ability.Enabled {
			return false, nil
		}
	}

	for index := range states {
		state := &states[index]
		if state.GroupName != group || state.ModelName != modelName ||
			(state.TemporaryTrafficKind == "" && state.StabilityReleaseMaxPromptTokens == 0) {
			continue
		}
		if state.StabilityState == ChannelSmartScheduleStabilityProbing {
			continue
		}
		if state.Revision == math.MaxInt64 {
			return false, errors.New("智能调度路由修订号已达上限")
		}
		key := channelSmartScheduleRouteKey(state.ChannelId, state.GroupName, state.ModelName)
		ability := abilityByKey[key]
		if ability != nil && state.ParticipationSet && !state.Participates() {
			if ability.Priority != nil || ability.Weight != 0 {
				if err := clearChannelSmartScheduleAbilityRoutingTx(tx, key); err != nil {
					return false, err
				}
				ability.Priority = nil
				ability.Weight = 0
				routingChanged = true
			}
		} else if ability != nil && (ability.Priority == nil || abilityPriority(*ability) != state.BasePriority || ability.Weight != state.BaseWeight) {
			priority := state.BasePriority
			weight := state.BaseWeight
			if err := updateAbilitySmartSchedulePriorityWeightTx(
				tx,
				key,
				&priority,
				&weight,
			); err != nil {
				return false, err
			}
			ability.Priority = &priority
			ability.Weight = weight
			routingChanged = true
		}
		state.TemporaryTrafficKind = ""
		state.TemporaryTrafficSince = 0
		state.TemporaryTrafficTargetPercent = 0
		state.ExplorationMaxPromptTokens = 0
		state.StabilityReleaseMaxPromptTokens = 0
		state.Revision++
		if err := saveChannelSmartScheduleRouteStateTx(tx, state); err != nil {
			return false, err
		}
		routingChanged = true
	}
	return routingChanged, nil
}

func ClearChannelSmartScheduleTemporaryTraffic() (routingChanged bool, err error) {
	channelStatusLock.Lock()
	defer channelStatusLock.Unlock()

	err = DB.Transaction(func(tx *gorm.DB) error {
		var clearErr error
		routingChanged, clearErr = clearChannelSmartScheduleTemporaryTrafficTx(tx)
		return clearErr
	})
	if err != nil {
		routingChanged = false
	}
	return routingChanged, err
}

func clearChannelSmartScheduleTemporaryTrafficTx(tx *gorm.DB) (routingChanged bool, err error) {
	previous := currentChannelSmartScheduleTrafficPolicy()
	trafficPolicy, err := channelSmartScheduleTrafficPolicyTx(tx)
	if err != nil {
		return false, err
	}
	query := tx.Where(
		"temporary_traffic_kind <> ? OR stability_state = ? OR stability_release_max_prompt_tokens <> ?",
		"", ChannelSmartScheduleStabilityProbing, 0,
	)
	// Reconcile existing pins in the same transaction as mode changes, even
	// for quiet pools with no temporary traffic. Channel rules may exist only
	// on the rule table while an ordered pool is ignoring them.
	now := common.GetTimestamp()
	if len(trafficPolicy.orders) > 0 || len(previous.orders) > 0 {
		query = query.Or("manual_primary_until > ?", now)
	}
	if len(previous.orders) > 0 && tx.Migrator().HasTable(&ChannelSmartScheduleChannelPrimaryRule{}) {
		query = query.Or("channel_id IN (?)", tx.Model(&ChannelSmartScheduleChannelPrimaryRule{}).
			Select("channel_id").Where("manual_primary_until > ?", now))
	}
	var affectedStates []ChannelSmartScheduleRouteState
	if err := query.Order("channel_id ASC, group_name ASC, model_name ASC").Find(&affectedStates).Error; err != nil {
		return false, err
	}
	pools := make([]channelSmartScheduleRoutePool, 0, len(affectedStates))
	for _, state := range affectedStates {
		pool := channelSmartScheduleRoutePool{group: state.GroupName, model: state.ModelName}
		if state.TemporaryTrafficKind != "" || state.StabilityState == ChannelSmartScheduleStabilityProbing ||
			state.StabilityReleaseMaxPromptTokens != 0 || previous.fixedOrder(pool) != nil || trafficPolicy.fixedOrder(pool) != nil {
			pools = append(pools, pool)
		}
	}
	if len(pools) == 0 {
		return false, nil
	}
	pools = channelSmartScheduleRoutePoolsFromAbilities(nil, pools...)
	if tx.Migrator().HasTable(&Channel{}) {
		channelIds := make([]int, 0, len(affectedStates))
		for _, state := range affectedStates {
			channelIds = append(channelIds, state.ChannelId)
		}
		for _, pool := range pools {
			var poolChannelIds []int
			if err := tx.Model(&Ability{}).
				Where(&Ability{Group: pool.group, Model: pool.model}).
				Pluck("channel_id", &poolChannelIds).Error; err != nil {
				return false, err
			}
			channelIds = append(channelIds, poolChannelIds...)
		}
		if _, err := lockChannelsForDependentWriteTx(tx, channelIds); err != nil {
			return false, err
		}
	}
	states, err := lockChannelSmartScheduleRoutePoolStatesTx(tx, pools)
	if err != nil {
		return false, err
	}
	abilities, err := lockChannelSmartScheduleRoutePoolAbilitiesTx(tx, pools)
	if err != nil {
		return false, err
	}
	abilityByKey := make(map[ChannelSmartScheduleRouteKey]*Ability, len(abilities))
	for index := range abilities {
		ability := &abilities[index]
		abilityByKey[channelSmartScheduleRouteKey(ability.ChannelId, ability.Group, ability.Model)] = ability
	}

	for index := range states {
		state := &states[index]
		// Recovery trials are independent of exploration. Keep the original
		// release time and input limit across settings and mode changes.
		if state.StabilityState == ChannelSmartScheduleStabilityProbing ||
			(state.TemporaryTrafficKind == "" && state.StabilityReleaseMaxPromptTokens == 0) {
			continue
		}
		if state.Revision == math.MaxInt64 {
			return false, errors.New("智能调度路由修订号已达上限")
		}
		key := channelSmartScheduleRouteKey(state.ChannelId, state.GroupName, state.ModelName)
		ability := abilityByKey[key]
		targetPriority := state.BasePriority
		targetWeight := state.BaseWeight
		if ability != nil && state.ParticipationSet && !state.Participates() {
			if ability.Priority != nil || ability.Weight != 0 {
				if err := clearChannelSmartScheduleAbilityRoutingTx(tx, key); err != nil {
					return false, err
				}
				ability.Priority = nil
				ability.Weight = 0
				routingChanged = true
			}
		} else if ability != nil && (ability.Priority == nil || abilityPriority(*ability) != targetPriority ||
			ability.Weight != targetWeight) {
			priority := targetPriority
			weight := targetWeight
			if err := updateAbilitySmartSchedulePriorityWeightTx(tx, key, &priority, &weight); err != nil {
				return false, err
			}
			ability.Priority = &priority
			ability.Weight = weight
			routingChanged = true
		}
		state.TemporaryTrafficKind = ""
		state.TemporaryTrafficSince = 0
		state.TemporaryTrafficTargetPercent = 0
		state.ExplorationMaxPromptTokens = 0
		state.StabilityReleaseMaxPromptTokens = 0
		state.Revision++
		if err := saveChannelSmartScheduleRouteStateTx(tx, state); err != nil {
			return false, err
		}
	}
	if _, err := reapplyChannelSmartScheduleRoutePrimariesTxWithOptions(tx, pools, channelSmartSchedulePrimaryRuleApplyOptions{
		trafficPolicy: trafficPolicy,
	}); err != nil {
		return false, err
	}
	if len(states) > 0 {
		routingChanged = true
	}
	return routingChanged, nil
}

type ChannelSmartScheduleRuntimeFailureResult struct {
	Handled        bool
	RoutingChanged bool
	PreviousState  string
}

const (
	channelSmartScheduleRuntimeFallbackPriority int64 = 80
	channelSmartScheduleRuntimeFallbackWeight   uint  = 10
)

// ProtectChannelSmartScheduleRouteOnRuntimeFailure immediately removes
// temporary traffic from a route that failed while it was being explored or
// stability-tested. The normal scheduler remains responsible for recovery.
func ProtectChannelSmartScheduleRouteOnRuntimeFailure(
	channelId int,
	group string,
	modelName string,
	protectionUntil int64,
	reason string,
	expectedControlRevision string,
) (result ChannelSmartScheduleRuntimeFailureResult, err error) {
	return protectChannelSmartScheduleRouteOnRuntimeFailure(
		channelId, group, modelName, protectionUntil, reason, expectedControlRevision, false, false, 0, nil,
	)
}

func ProtectChannelSmartScheduleRouteOnRuntimeFailureFromRedis(
	channelId int,
	group string,
	modelName string,
	protectionUntil int64,
	reason string,
	expectedControlRevision string,
	eventSequence int64,
) (result ChannelSmartScheduleRuntimeFailureResult, err error) {
	return protectChannelSmartScheduleRouteOnRuntimeFailure(
		channelId, group, modelName, protectionUntil, reason, expectedControlRevision, false, false, eventSequence, nil,
	)
}

// ProtectChannelSmartScheduleRouteOnShortTermFailure also protects a normal
// participating route after its shared channel/model runtime failure threshold
// is reached.
func ProtectChannelSmartScheduleRouteOnShortTermFailure(
	channelId int,
	group string,
	modelName string,
	protectionUntil int64,
	reason string,
	expectedControlRevision string,
) (result ChannelSmartScheduleRuntimeFailureResult, err error) {
	return protectChannelSmartScheduleRouteOnRuntimeFailure(
		channelId, group, modelName, protectionUntil, reason, expectedControlRevision, true, false, 0, nil,
	)
}

func ProtectChannelSmartScheduleRouteOnShortTermFailureFromRedis(
	channelId int,
	group string,
	modelName string,
	protectionUntil int64,
	reason string,
	expectedControlRevision string,
	eventSequence int64,
) (result ChannelSmartScheduleRuntimeFailureResult, err error) {
	return protectChannelSmartScheduleRouteOnRuntimeFailure(
		channelId, group, modelName, protectionUntil, reason, expectedControlRevision, true, false, eventSequence, nil,
	)
}

// ProtectChannelSmartScheduleRouteOnRecoveryProbeFailure renews an existing
// degraded route, or returns a probing route to degradation. It does not
// degrade a route that has already recovered while the probe was in flight.
func ProtectChannelSmartScheduleRouteOnRecoveryProbeFailure(
	channelId int,
	group string,
	modelName string,
	protectionUntil int64,
	reason string,
	expectedControlRevision string,
) (result ChannelSmartScheduleRuntimeFailureResult, err error) {
	return protectChannelSmartScheduleRouteOnRuntimeFailure(
		channelId, group, modelName, protectionUntil, reason, expectedControlRevision, false, true, 0, nil,
	)
}

// ProtectOnFailure retains the relation that supplied the runtime health.
// A membership change must not redirect a failed trial to a different group.
func (route ChannelSmartScheduleRuntimeRoute) ProtectOnFailure(
	channelID int, group string, protectionUntil int64, reason, expectedControlRevision string,
	degradedProbe bool, eventSequence int64,
) (ChannelSmartScheduleRuntimeFailureResult, error) {
	temporary := route.StabilityState == ChannelSmartScheduleStabilityProbing || route.TemporaryTrafficKind != ""
	return protectChannelSmartScheduleRouteOnRuntimeFailure(
		channelID, group, route.ModelName, protectionUntil, reason, expectedControlRevision,
		!temporary && !degradedProbe, !temporary && degradedProbe, eventSequence, &route.logicalIdentity,
	)
}

func protectChannelSmartScheduleRouteOnRuntimeFailure(
	channelId int,
	group string,
	modelName string,
	protectionUntil int64,
	reason string,
	expectedControlRevision string,
	allowNormalRoute bool,
	recoveryProbeOnly bool,
	redisEventSequence int64,
	snapshot *LogicalChannelIdentity,
) (result ChannelSmartScheduleRuntimeFailureResult, err error) {
	group = strings.TrimSpace(group)
	modelName = strings.TrimSpace(modelName)
	if channelId <= 0 || group == "" || modelName == "" {
		return result, nil
	}
	if redisEventSequence < 0 {
		return result, errors.New("渠道监控 Redis 运行时保护事件顺序无效")
	}
	now := common.GetTimestamp()
	protectionExpired := protectionUntil <= now
	if protectionExpired && redisEventSequence == 0 {
		protectionUntil = now + 60
		protectionExpired = false
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "渠道运行时错误，已立即停止临时流量并进入稳定性保护"
	}
	if messageRunes := []rune(reason); len(messageRunes) > 255 {
		reason = string(messageRunes[:255])
	}
	if snapshot == nil && IsLogicalChannelGroupingEnabled() {
		identity, identityErr := ResolveChannelLogicalIdentity(channelId)
		if identityErr != nil {
			return result, identityErr
		}
		snapshot = &identity
	}
	if snapshot != nil && snapshot.Revision > 0 {
		if snapshot.ChannelID != channelId || !IsLogicalChannelGroupingEnabled() {
			return result, ErrChannelLogicalGroupRevisionConflict
		}
		return protectLogicalChannelSmartScheduleRouteOnRuntimeFailure(
			*snapshot, group, modelName, protectionUntil, reason, expectedControlRevision,
			allowNormalRoute, recoveryProbeOnly, redisEventSequence,
		)
	}
	channelStatusLock.Lock()
	defer channelStatusLock.Unlock()

	err = DB.Transaction(func(tx *gorm.DB) error {
		var redisEffectState *ChannelMonitorRedisEffectState
		if redisEventSequence > 0 {
			redisEffectState, err = lockChannelMonitorRedisEffectStateTx(
				tx,
				channelMonitorRedisProtectionEffectKey(channelId, group, modelName),
			)
			if err != nil {
				return err
			}
			if redisEventSequence <= redisEffectState.EventSequence {
				return nil
			}
		}
		finishRedisEffect := func() error {
			return advanceChannelMonitorRedisEffectStateTx(tx, redisEffectState, redisEventSequence)
		}
		controlRevision, err := lockChannelSmartScheduleControlRevisionTx(tx)
		if err != nil {
			return err
		}
		if controlRevision != expectedControlRevision {
			return finishRedisEffect()
		}
		pool := channelSmartScheduleRoutePool{group: group, model: modelName}
		channels, err := lockChannelSmartScheduleRoutePoolChannelsTx(tx, group, modelName, channelId)
		if err != nil {
			return err
		}
		channelById := make(map[int]Channel, len(channels))
		for _, channel := range channels {
			channelById[channel.Id] = channel
		}
		states, err := lockChannelSmartScheduleRoutePoolStatesTx(tx, []channelSmartScheduleRoutePool{pool})
		if err != nil {
			return err
		}
		abilities, err := lockChannelSmartScheduleRoutePoolAbilitiesTx(tx, []channelSmartScheduleRoutePool{pool})
		if err != nil {
			return err
		}
		var state *ChannelSmartScheduleRouteState
		for index := range states {
			if states[index].ChannelId == channelId {
				state = &states[index]
				break
			}
		}
		var ability *Ability
		for index := range abilities {
			if abilities[index].ChannelId == channelId {
				ability = &abilities[index]
				break
			}
		}
		if state == nil || ability == nil || !state.Participates() || !ability.Enabled || protectionExpired {
			return finishRedisEffect()
		}
		activeTemporaryTraffic := state.TemporaryTrafficKind != "" ||
			state.StabilityState == ChannelSmartScheduleStabilityProbing
		legacyPin := state.ManualPrimaryUntil > now && ChannelSmartScheduleFixedOrderForPool(group, modelName) == nil
		activeFixedPrimary := legacyPin &&
			state.ManualPrimaryAllowStabilityDegrade && state.StabilityState == ""
		normalRouteEligible := allowNormalRoute &&
			(state.StabilityState == "" || state.StabilityState == ChannelSmartScheduleStabilityDegraded)
		recoveryProbeEligible := recoveryProbeOnly &&
			(state.StabilityState == ChannelSmartScheduleStabilityDegraded ||
				state.StabilityState == ChannelSmartScheduleStabilityProbing)
		manualPrimaryBlocksDegrade := legacyPin &&
			!state.ManualPrimaryAllowStabilityDegrade && state.StabilityState == ""
		if manualPrimaryBlocksDegrade ||
			(!activeTemporaryTraffic && !activeFixedPrimary && !normalRouteEligible && !recoveryProbeEligible) {
			return finishRedisEffect()
		}
		if state.Revision == math.MaxInt64 {
			return errors.New("智能调度路由修订号已达上限")
		}

		result.Handled = true
		result.PreviousState = state.StabilityState
		savedPriority := state.StabilitySavedPriority
		savedWeight := state.StabilitySavedWeight
		if state.TemporaryTrafficKind != "" {
			if state.BasePriority > 0 {
				savedPriority = state.BasePriority
			}
			if state.BaseWeight > 0 {
				savedWeight = state.BaseWeight
			}
			state.TemporaryTrafficKind = ""
			state.TemporaryTrafficSince = 0
			state.TemporaryTrafficTargetPercent = 0
			state.ExplorationMaxPromptTokens = 0
			state.StabilityReleaseMaxPromptTokens = 0
		}
		if state.StabilityState == ChannelSmartScheduleStabilityProbing {
			state.StabilityReleaseMaxPromptTokens = 0
		}
		if savedPriority <= 0 {
			if _, ok := channelById[channelId]; ok {
				savedPriority, savedWeight = channelSmartScheduleAbilityRouting(*ability)
			} else {
				savedPriority = abilityPriority(*ability)
				savedWeight = ability.Weight
			}
		}
		if savedPriority <= 0 {
			savedPriority = channelSmartScheduleRuntimeFallbackPriority
		}
		if savedWeight == 0 {
			if _, ok := channelById[channelId]; ok {
				_, savedWeight = channelSmartScheduleAbilityRouting(*ability)
			} else {
				savedWeight = ability.Weight
			}
		}
		if savedWeight == 0 {
			savedWeight = channelSmartScheduleRuntimeFallbackWeight
		}

		degradedPriority := int64(0)
		degradedWeight := uint(0)
		state.StabilityState = ChannelSmartScheduleStabilityDegraded
		state.StabilityUntil = max(state.StabilityUntil, protectionUntil)
		state.StabilitySince = 0
		state.StabilitySavedPriority = savedPriority
		state.StabilitySavedWeight = savedWeight
		state.RuntimeProtectionUntil = max(state.RuntimeProtectionUntil, protectionUntil)

		if legacyPin {
			changed, clearErr := clearChannelSmartScheduleRoutePoolTemporaryTrafficTx(
				tx, states, abilities, group, modelName, now,
			)
			if clearErr != nil {
				return clearErr
			}
			result.RoutingChanged = result.RoutingChanged || changed
		}
		if ability.Priority == nil || abilityPriority(*ability) != degradedPriority || ability.Weight != degradedWeight {
			if err := updateAbilitySmartSchedulePriorityWeightTx(
				tx,
				channelSmartScheduleRouteKey(channelId, group, modelName),
				&degradedPriority,
				&degradedWeight,
			); err != nil {
				return err
			}
			result.RoutingChanged = true
		}
		state.LastScheduleStatus = ChannelSmartScheduleStatusFailed
		state.LastScheduleError = reason
		// Keep the last valid score for selection when the entire pool degrades.
		state.LastScheduleScoreDetails = ""
		state.LastSchedulePriority = degradedPriority
		state.LastScheduleWeight = degradedWeight
		state.LastScheduleTime = now
		state.Revision++
		if err := saveChannelSmartScheduleRouteStateTx(tx, state); err != nil {
			return err
		}
		return finishRedisEffect()
	})
	if err != nil {
		result.Handled = false
		result.RoutingChanged = false
	}
	return result, err
}

func ApplyChannelSmartScheduleRouteResults(results []ChannelSmartScheduleRouteResultUpdate) ([]ChannelSmartScheduleRouteApplyOutcome, error) {
	if len(results) == 0 {
		return nil, nil
	}
	group := results[0].Group
	modelName := results[0].Model
	seenChannels := make(map[int]struct{}, len(results))
	outcomes := make([]ChannelSmartScheduleRouteApplyOutcome, len(results))
	poolGuarded := false
	adaptiveOverlayOnly := results[0].AdaptiveOverlayOnly
	redisRuntimeEventSequence := results[0].RedisRuntimeEventSequence
	for index, result := range results {
		if result.Group != group || result.Model != modelName {
			return nil, errors.New("智能调度路由结果必须属于同一分组和模型池")
		}
		if _, exists := seenChannels[result.ChannelId]; exists {
			return nil, errors.New("智能调度池包含重复渠道")
		}
		seenChannels[result.ChannelId] = struct{}{}
		if result.AdaptiveOverlayOnly != adaptiveOverlayOnly {
			return nil, errors.New("智能调度整池结果不能混用运行时覆盖和完整调度写入")
		}
		if result.RedisRuntimeEventSequence != redisRuntimeEventSequence || result.RedisRuntimeEventSequence < 0 {
			return nil, errors.New("智能调度整池结果的 Redis 运行时事件顺序不一致")
		}
		if result.RedisRuntimeEventSequence > 0 && !result.AdaptiveOverlayOnly {
			return nil, errors.New("Redis 运行时事件顺序只能用于自适应运行时覆盖")
		}
		if result.AdaptiveOverlayOnly && !result.ObservationOnly && !result.RuntimeStabilityRecovery &&
			(result.Status != "" || result.Error != "" || result.Score != nil || result.ScoreDetails != nil ||
				result.Stability != nil || result.RuntimeProtectionUntil != nil) {
			return nil, errors.New("自适应运行时覆盖不能修改完整调度或稳定性保护状态")
		}
		if result.RuntimeStabilityRecovery &&
			(!result.AdaptiveOverlayOnly || result.ObservationOnly || result.Stability == nil ||
				result.Stability.State != "" || result.RuntimeProtectionUntil == nil ||
				*result.RuntimeProtectionUntil != 0) {
			return nil, errors.New("运行时稳定性恢复必须原子清除试放保护")
		}
		outcomes[index].Key = channelSmartScheduleRouteKey(result.ChannelId, result.Group, result.Model)
		outcomes[index].ObservationOnly = result.ObservationOnly
		poolGuarded = poolGuarded || result.PoolGuard
	}
	if poolGuarded {
		for _, result := range results {
			if !result.PoolGuard {
				return nil, errors.New("智能调度整池保护要求包含池内全部路由")
			}
		}
	}
	channelStatusLock.Lock()
	defer channelStatusLock.Unlock()
	err := DB.Transaction(func(tx *gorm.DB) error {
		var redisEffectState *ChannelMonitorRedisEffectState
		if redisRuntimeEventSequence > 0 {
			var effectErr error
			redisEffectState, effectErr = lockChannelMonitorRedisEffectStateTx(
				tx,
				channelMonitorRedisAdaptiveEffectKey(group, modelName),
			)
			if effectErr != nil {
				return effectErr
			}
		}
		// Settings, physical channels, then logical groups. This matches
		// policy cleanup and membership replacement across scheduler nodes.
		controlRevision, economicRevision, err := lockChannelSmartScheduleRevisionsTx(tx)
		if err != nil {
			return err
		}
		resultChannelIds := make([]int, 0, len(results))
		for _, result := range results {
			resultChannelIds = append(resultChannelIds, result.ChannelId)
		}
		channels, err := lockChannelSmartScheduleRoutePoolChannelsTx(
			tx, group, modelName, resultChannelIds...,
		)
		if err != nil {
			return err
		}
		for _, result := range results {
			if result.LogicalChannelId <= 0 {
				continue
			}
			if result.LogicalRevision <= 0 || result.ExpectedLogicalStateRevision <= 0 {
				return errors.New("逻辑智能调度路由结果缺少关系或状态修订号")
			}
			if _, err := lockLogicalSmartScheduleIdentityTx(tx, LogicalChannelIdentity{
				ChannelID: result.ChannelId, LogicalChannelID: result.LogicalChannelId, Revision: result.LogicalRevision,
			}); err != nil {
				if errors.Is(err, ErrChannelLogicalGroupRevisionConflict) ||
					errors.Is(err, ErrLogicalChannelSelectionGroupDisabled) || errors.Is(err, gorm.ErrRecordNotFound) {
					return &channelSmartScheduleRouteConflict{channelID: result.ChannelId, cause: err,
						reason: fmt.Sprintf("逻辑渠道组 %d 的关系或启用状态已变化（快照版本 %d）：%v", result.LogicalChannelId, result.LogicalRevision, err)}
				}
				return err
			}
		}
		type logicalRouteMutation struct {
			stored  ChannelLogicalSmartScheduleRouteState
			payload channelLogicalSmartScheduleRoutePayload
		}
		logicalRoutes := make(map[channelLogicalSmartScheduleRouteKey]*logicalRouteMutation)
		for _, result := range results {
			if result.LogicalChannelId <= 0 || result.LogicalProjectionOnly || result.ObservationOnly {
				continue
			}
			key := channelLogicalSmartScheduleRouteKey{
				logicalID: result.LogicalChannelId, revision: result.LogicalRevision,
				group: result.Group, model: result.Model,
			}
			if _, exists := logicalRoutes[key]; exists {
				return errors.New("逻辑智能调度整池结果包含重复路由")
			}
			var stored ChannelLogicalSmartScheduleRouteState
			if err := lockForUpdate(tx).Where(&ChannelLogicalSmartScheduleRouteState{
				LogicalGroupID: key.logicalID, LogicalRevision: key.revision,
				GroupName: key.group, ModelName: key.model,
			}).First(&stored).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return &channelSmartScheduleRouteConflict{channelID: result.ChannelId, reason: "逻辑调度路由状态已移除", cause: err}
				}
				return err
			}
			if stored.StateRevision != result.ExpectedLogicalStateRevision {
				return &channelSmartScheduleRouteConflict{channelID: result.ChannelId, cause: ErrChannelLogicalGroupRevisionConflict,
					reason: fmt.Sprintf("逻辑路由状态版本已变化（快照 %d，当前 %d）", result.ExpectedLogicalStateRevision, stored.StateRevision)}
			}
			payload, err := decodeLogicalSmartScheduleRoutePayload(stored.StateJSON)
			if err != nil {
				return err
			}
			payload.State.Revision = stored.StateRevision
			payload.State.ChannelId = 0
			payload.State.GroupName = key.group
			payload.State.ModelName = key.model
			logicalRoutes[key] = &logicalRouteMutation{stored: stored, payload: payload}
		}
		if redisEffectState != nil && redisRuntimeEventSequence <= redisEffectState.EventSequence {
			for index := range outcomes {
				outcomes[index].Applied = true
			}
			return nil
		}
		channelById := make(map[int]Channel, len(channels))
		for _, channel := range channels {
			channelById[channel.Id] = channel
		}

		var poolStates []ChannelSmartScheduleRouteState
		if err := lockForUpdate(tx).
			Where("group_name = ? AND model_name = ?", group, modelName).
			Order("channel_id ASC").
			Find(&poolStates).Error; err != nil {
			return err
		}
		stateByChannel := make(map[int]ChannelSmartScheduleRouteState, len(poolStates))
		for _, state := range poolStates {
			stateByChannel[state.ChannelId] = state
		}

		var poolAbilities []Ability
		if err := lockForUpdate(tx).
			Where(&Ability{Group: group, Model: modelName}).
			Order("channel_id ASC").
			Find(&poolAbilities).Error; err != nil {
			return err
		}
		abilityByChannel := make(map[int]Ability, len(poolAbilities))
		for _, ability := range poolAbilities {
			abilityByChannel[ability.ChannelId] = ability
		}
		if poolGuarded {
			if len(poolAbilities) != len(results) {
				return &channelSmartScheduleRouteConflict{reason: fmt.Sprintf(
					"调度池成员数量已变化（快照 %d，当前 %d）", len(results), len(poolAbilities))}
			}
			for _, ability := range poolAbilities {
				if _, exists := seenChannels[ability.ChannelId]; !exists {
					return &channelSmartScheduleRouteConflict{channelID: ability.ChannelId, reason: "路由已加入调度池，但不在本轮快照中"}
				}
			}
		}

		states := make([]ChannelSmartScheduleRouteState, len(results))
		abilities := make([]Ability, len(results))
		for index, result := range results {
			state, stateExists := stateByChannel[result.ChannelId]
			if !stateExists {
				if result.PoolGuard {
					return &channelSmartScheduleRouteConflict{channelID: result.ChannelId, reason: "调度路由状态已移除或尚未初始化"}
				}
				state = ChannelSmartScheduleRouteState{
					ChannelId: result.ChannelId, GroupName: result.Group, ModelName: result.Model,
					ParticipationSet: true, Excluded: true,
				}
			}
			ability, abilityExists := abilityByChannel[result.ChannelId]
			if !abilityExists {
				if result.PoolGuard {
					return &channelSmartScheduleRouteConflict{channelID: result.ChannelId, reason: "分组和模型路由已移除"}
				}
				return gorm.ErrRecordNotFound
			}
			channel, channelExists := channelById[result.ChannelId]
			if result.PoolGuard || result.GuardCurrent {
				if !channelExists {
					return &channelSmartScheduleRouteConflict{channelID: result.ChannelId, reason: "渠道已移除"}
				}
				if reason := channelSmartScheduleRouteGuardConflict(result, state, ability, channel, controlRevision, economicRevision); reason != "" {
					return &channelSmartScheduleRouteConflict{channelID: result.ChannelId, reason: reason}
				}
			}
			states[index] = state
			abilities[index] = ability
		}

		var refreshedIDs []int64
		var refreshedAt int64
		for index, result := range results {
			if result.ObservationOnly {
				outcomes[index].Applied = true
				continue
			}
			if result.LogicalChannelId > 0 && result.LogicalProjectionOnly {
				outcomes[index].Applied = true
				continue
			}
			key := outcomes[index].Key
			state := states[index]
			ability := abilities[index]
			var logicalKey channelLogicalSmartScheduleRouteKey
			var logicalRoute *logicalRouteMutation
			if result.LogicalChannelId > 0 {
				logicalKey = channelLogicalSmartScheduleRouteKey{
					logicalID: result.LogicalChannelId, revision: result.LogicalRevision,
					group: result.Group, model: result.Model,
				}
				logicalRoute = logicalRoutes[logicalKey]
				if logicalRoute == nil {
					return errors.New("逻辑智能调度路由状态未锁定")
				}
				state = logicalRoute.payload.State
				state.useMemberControls(states[index])
			}
			if result.RuntimeStabilityRecovery && state.StabilityState != ChannelSmartScheduleStabilityProbing {
				return &channelSmartScheduleRouteConflict{channelID: result.ChannelId, reason: "路由已不处于稳定性试放阶段，不能应用本轮恢复结果"}
			}
			previousStabilityState := state.StabilityState
			applyPriorityWeight := result.ApplyPriorityWeight && state.Participates()
			message := strings.TrimSpace(result.Error)
			messageRunes := []rune(message)
			if len(messageRunes) > 255 {
				message = string(messageRunes[:255])
			}
			if !adaptiveOverlayOnly || result.RuntimeStabilityRecovery {
				updatedTime := result.Time
				if updatedTime <= 0 {
					updatedTime = common.GetTimestamp()
				}
				scoreDetails, encodeErr := EncodeChannelSmartScheduleScoreDetails(result.ScoreDetails)
				if encodeErr != nil {
					return fmt.Errorf("保存智能调度评分明细失败: %w", encodeErr)
				}
				state.LastScheduleStatus = result.Status
				state.LastScheduleError = message
				scoreState := state.StabilityState
				if result.Stability != nil {
					scoreState = result.Stability.State
				}
				if result.Score != nil || (scoreState != ChannelSmartScheduleStabilityDegraded && scoreState != ChannelSmartScheduleStabilityProbing) {
					state.LastScheduleScore = result.Score
					state.LastScheduleScoreAt = 0
					if result.Score != nil {
						state.LastScheduleScoreAt = updatedTime
					}
				}
				state.LastScheduleScoreDetails = scoreDetails
				state.LastSchedulePriority = result.Priority
				state.LastScheduleWeight = result.Weight
				state.LastScheduleTime = updatedTime
				if logicalRoute != nil && result.Stability != nil && result.Stability.State == ChannelSmartScheduleStabilityProbing {
					if !state.Participates() || state.StabilityUntil <= 0 || !state.stabilityReleaseDue(updatedTime) {
						return &channelSmartScheduleRouteConflict{channelID: result.ChannelId, reason: "逻辑组未处于可试放的降级状态"}
					}
					state.startStabilityRelease(updatedTime, result.Stability.ReleaseMaxPromptTokens)
					// Compare against shared routing, not the representative member's overlay.
					applyPriorityWeight = true
				} else if result.Stability != nil {
					state.StabilityState = result.Stability.State
					state.StabilityUntil = result.Stability.Until
					state.StabilitySince = result.Stability.Since
					state.StabilitySavedPriority = result.Stability.SavedPriority
					state.StabilitySavedWeight = result.Stability.SavedWeight
					if previousStabilityState != "" && result.Stability.State == "" {
						state.StabilitySince = 0
						if logicalRoute != nil {
							sampleState, _, observationErr := advanceLogicalChannelSmartScheduleObservationSinceTx(
								tx, LogicalChannelIdentity{
									ChannelID: result.ChannelId, LogicalChannelID: result.LogicalChannelId,
									Revision: result.LogicalRevision,
								}, result.Group, result.Model, updatedTime,
							)
							if observationErr != nil {
								return observationErr
							}
							outcomes[index].ObservationSince = sampleState.ObservationSince
						} else {
							sampleState, _, observationErr := advanceChannelSmartScheduleObservationSinceTx(
								tx, result.ChannelId, result.Model, updatedTime,
							)
							if observationErr != nil {
								return observationErr
							}
							outcomes[index].ObservationSince = sampleState.ObservationSince
						}
					}
				}
				if result.RuntimeProtectionUntil != nil {
					state.RuntimeProtectionUntil = *result.RuntimeProtectionUntil
				}
			}
			if result.RuntimeStabilityRecovery {
				state.StabilityReleaseMaxPromptTokens = 0
			}
			if result.AdaptiveHealthSet {
				state.AdaptiveHealthState = result.AdaptiveHealthState
				state.AdaptiveHealthPressure = result.AdaptiveHealthPressure
				state.AdaptiveHealthFirstTokenWarningRequestPercent = result.AdaptiveHealthFirstTokenWarningRequestPercent
				state.AdaptiveHealthSampleCount = result.AdaptiveHealthSampleCount
				state.AdaptiveHealthLastSampleAt = result.AdaptiveHealthLastSampleAt
			}
			if result.RollingStabilitySet {
				if result.RollingStabilityScore == nil {
					state.RollingStabilityScore = nil
				} else if state.RollingStabilityScore == nil || *result.RollingStabilityScore != *state.RollingStabilityScore {
					value := *result.RollingStabilityScore
					state.RollingStabilityScore = &value
				}
				state.RollingStabilitySampleCount = result.RollingStabilitySampleCount
				state.RollingStabilitySlowCount = result.RollingStabilitySlowCount
				state.RollingStabilityAllowedSlowCount = result.RollingStabilityAllowedSlowCount
				state.RollingStabilityUpdatedAt = result.RollingStabilityUpdatedAt
			}
			if result.SamplingStateSet {
				state.SamplingDebt = result.SamplingDebt
				state.SamplingCandidate = result.SamplingCandidate
				state.SamplingOrder = result.SamplingOrder
				state.LastSamplingAt = result.LastSamplingAt
			}
			if result.RoutingSnapshot != nil {
				if adaptiveOverlayOnly {
					state.TemporaryTrafficKind = result.RoutingSnapshot.TemporaryTrafficKind
					state.TemporaryTrafficSince = result.RoutingSnapshot.TemporaryTrafficSince
					state.TemporaryTrafficTargetPercent = result.RoutingSnapshot.TemporaryTrafficTargetPercent
					state.ExplorationMaxPromptTokens = result.RoutingSnapshot.ExplorationMaxPromptTokens
				} else {
					state.BaseRank = result.RoutingSnapshot.BaseRank
					state.BasePriority = result.RoutingSnapshot.BasePriority
					state.BaseWeight = result.RoutingSnapshot.BaseWeight
					if state.ManualPrimarySaved {
						state.ManualPrimarySavedPriority = result.RoutingSnapshot.BasePriority
						state.ManualPrimarySavedWeight = result.RoutingSnapshot.BaseWeight
					}
				}
			}
			if state.Revision == math.MaxInt64 {
				return errors.New("智能调度路由修订号已达上限")
			}
			state.Revision++
			if logicalRoute != nil {
				priority := logicalRoute.payload.EffectivePriority
				weight := logicalRoute.payload.EffectiveWeight
				if applyPriorityWeight {
					outcomes[index].RoutingChanged = priority != result.Priority || weight != result.Weight
					priority = result.Priority
					weight = result.Weight
				}
				state.Id = 0
				state.ChannelId = 0
				state.GroupName = logicalKey.group
				state.ModelName = logicalKey.model
				raw, encodeErr := encodeLogicalSmartScheduleRouteStateWithRouting(state, priority, weight)
				if encodeErr != nil {
					return encodeErr
				}
				updated := tx.Model(&ChannelLogicalSmartScheduleRouteState{}).Where(
					"id = ? AND state_revision = ?",
					logicalRoute.stored.Id, logicalRoute.stored.StateRevision,
				).Updates(map[string]any{
					"state_revision": state.Revision, "state_json": raw, "updated_at": common.GetTimestamp(),
				})
				if updated.Error != nil {
					return updated.Error
				}
				if updated.RowsAffected != 1 {
					return &channelSmartScheduleRouteConflict{channelID: result.ChannelId, reason: "逻辑路由状态版本在写入时已变化", cause: ErrChannelLogicalGroupRevisionConflict}
				}
				logicalRoute.stored.StateRevision = state.Revision
				logicalRoute.payload.State = state
				logicalRoute.payload.EffectivePriority = priority
				logicalRoute.payload.EffectiveWeight = weight
				outcomes[index].Applied = true
				continue
			}
			if applyPriorityWeight && (ability.Priority == nil || result.Priority != *ability.Priority || result.Weight != ability.Weight) {
				priority := result.Priority
				weight := result.Weight
				if err := updateAbilitySmartSchedulePriorityWeightTx(tx, key, &priority, &weight); err != nil {
					return err
				}
				outcomes[index].RoutingChanged = true
			}
			// Even quiet routes advance their sample timestamp and revision.
			// The pool rows are already locked. Group these refreshes without
			// rewriting every score, protection and primary-setting column.
			if adaptiveOverlayOnly && result.RollingStabilitySet && !result.RuntimeStabilityRecovery &&
				state.Id != 0 && (len(refreshedIDs) == 0 || refreshedAt == state.RollingStabilityUpdatedAt) {
				refreshed := states[index]
				refreshed.Revision = state.Revision
				refreshed.RollingStabilityUpdatedAt = state.RollingStabilityUpdatedAt
				if state == refreshed {
					refreshedAt = state.RollingStabilityUpdatedAt
					refreshedIDs = append(refreshedIDs, state.Id)
					outcomes[index].Applied = true
					continue
				}
			}
			if state.Id == 0 {
				if err := tx.Create(&state).Error; err != nil {
					return err
				}
			} else if adaptiveOverlayOnly && !result.RuntimeStabilityRecovery {
				// Keep the full scheduling snapshot out of frequent overlay writes.
				// Select explicitly so zero values and a cleared score are persisted.
				updated := tx.Model(&state).Select(
					"revision", "adaptive_health_state", "adaptive_health_pressure",
					"adaptive_health_first_token_warning_request_percent", "adaptive_health_sample_count", "adaptive_health_last_sample_at",
					"rolling_stability_score", "rolling_stability_sample_count", "rolling_stability_slow_count",
					"rolling_stability_allowed_slow_count", "rolling_stability_updated_at",
					"sampling_debt", "sampling_candidate", "sampling_order", "last_sampling_at",
					"temporary_traffic_kind", "temporary_traffic_since", "temporary_traffic_target_percent", "exploration_max_prompt_tokens",
				).Updates(&state)
				if updated.Error != nil {
					return updated.Error
				}
				if updated.RowsAffected != 1 {
					return &channelSmartScheduleRouteConflict{channelID: result.ChannelId, reason: "自适应刷新时路由状态已变化"}
				}
			} else if err := saveChannelSmartScheduleRouteStateTx(tx, &state); err != nil {
				return err
			}
			states[index] = state
			outcomes[index].Applied = true
		}
		for ids := range slices.Chunk(refreshedIDs, 500) {
			updated := tx.Model(&ChannelSmartScheduleRouteState{}).Where("id IN ?", ids).
				Updates(map[string]any{
					"revision":                     gorm.Expr("COALESCE(revision, 0) + 1"),
					"rolling_stability_updated_at": refreshedAt,
				})
			if updated.Error != nil {
				return updated.Error
			}
			if updated.RowsAffected != int64(len(ids)) {
				return &channelSmartScheduleRouteConflict{reason: "刷新滚动稳定性时路由数量已变化"}
			}
		}
		if poolGuarded && !adaptiveOverlayOnly && len(logicalRoutes) == 0 {
			changedKeys, reapplyErr := reapplyChannelSmartScheduleRoutePrimariesTxWithChanges(
				tx,
				[]channelSmartScheduleRoutePool{{group: group, model: modelName}},
			)
			if reapplyErr != nil {
				return reapplyErr
			}
			for index := range outcomes {
				if _, changed := changedKeys[outcomes[index].Key]; changed {
					outcomes[index].RoutingChanged = true
				}
			}
		}
		return advanceChannelMonitorRedisEffectStateTx(
			tx,
			redisEffectState,
			redisRuntimeEventSequence,
		)
	})
	if err != nil {
		var conflict *channelSmartScheduleRouteConflict
		isConflict := errors.As(err, &conflict)
		for index := range outcomes {
			outcomes[index].Applied = false
			outcomes[index].RoutingChanged = false
			outcomes[index].ObservationSince = 0
			if isConflict {
				outcomes[index].ConflictReason = conflict.Error()
			}
		}
		if isConflict && conflict.cause == nil {
			err = nil
		}
	}
	return outcomes, err
}

func ClearChannelSmartScheduleRouteStability(channelId int, group string, modelName string, fallbackPriority int64, fallbackWeight uint) (result ChannelSmartScheduleStabilityClearResult, err error) {
	channelStatusLock.Lock()
	defer channelStatusLock.Unlock()

	err = DB.Transaction(func(tx *gorm.DB) error {
		channels, err := lockChannelSmartScheduleRoutePoolChannelsTx(tx, group, modelName, channelId)
		if err != nil {
			return err
		}
		identity, err := lockLogicalSmartScheduleMemberTx(tx, channelId)
		if err != nil {
			return err
		}
		channelStatusById := make(map[int]int, len(channels))
		channelById := make(map[int]Channel, len(channels))
		for _, channel := range channels {
			channelStatusById[channel.Id] = channel.Status
			channelById[channel.Id] = channel
		}
		var states []ChannelSmartScheduleRouteState
		if err := lockForUpdate(tx).
			Where("group_name = ? AND model_name = ?", group, modelName).
			Order("channel_id ASC").
			Find(&states).Error; err != nil {
			return err
		}
		var state *ChannelSmartScheduleRouteState
		for index := range states {
			if states[index].ChannelId == channelId {
				state = &states[index]
				break
			}
		}
		if state == nil {
			return gorm.ErrRecordNotFound
		}
		var abilities []Ability
		if err := lockForUpdate(tx).
			Where(&Ability{Group: group, Model: modelName}).
			Order("channel_id ASC").
			Find(&abilities).Error; err != nil {
			return err
		}
		var ability *Ability
		for index := range abilities {
			if abilities[index].ChannelId == channelId {
				ability = &abilities[index]
			}
		}
		if ability == nil {
			return gorm.ErrRecordNotFound
		}
		if state.Participates() {
			result, err = clearLogicalSmartScheduleStabilityTx(tx, identity, group, modelName, "管理员已手动解除稳定性保护", true)
			if err != nil || result.Cleared {
				return err
			}
		}
		var clearErr error
		result, clearErr = clearChannelSmartScheduleRouteStabilityTx(
			tx,
			state,
			ability,
			fallbackPriority,
			fallbackWeight,
			"管理员已手动解除稳定性保护",
		)
		if clearErr != nil || !result.Cleared {
			return clearErr
		}
		now := common.GetTimestamp()
		if state.ManualPrimaryUntil <= now || !ability.Enabled || ChannelSmartScheduleFixedOrderForPool(group, modelName) != nil ||
			channelStatusById[channelId] != common.ChannelStatusEnabled {
			return nil
		}
		_, channelExists := channelById[channelId]
		if !channelExists {
			return gorm.ErrRecordNotFound
		}
		currentPriority, _ := channelSmartScheduleAbilityRouting(*ability)
		manualPriority, priorityErr := channelSmartScheduleManualPrimaryPriority(
			abilities,
			states,
			channelStatusById,
			channelId,
			max(currentPriority, state.LastSchedulePriority),
		)
		if priorityErr != nil {
			return priorityErr
		}
		manualWeight := uint(1000)
		currentPriority, currentWeight := channelSmartScheduleAbilityRouting(*ability)
		if ability.Priority == nil || currentPriority != manualPriority || currentWeight != manualWeight {
			if err := updateAbilitySmartSchedulePriorityWeightTx(
				tx,
				channelSmartScheduleRouteKey(channelId, group, modelName),
				&manualPriority,
				&manualWeight,
			); err != nil {
				return err
			}
			result.RoutingChanged = true
		}
		if state.Revision == math.MaxInt64 {
			return errors.New("智能调度路由修订号已达上限")
		}
		state.LastScheduleStatus = ChannelSmartScheduleStatusSucceeded
		state.LastScheduleError = "管理员已手动解除稳定性保护，固定意图仍有效，已重新置顶"
		state.LastSchedulePriority = manualPriority
		state.LastScheduleWeight = manualWeight
		state.LastScheduleTime = now
		state.Revision++
		if err := saveChannelSmartScheduleRouteStateTx(tx, state); err != nil {
			return err
		}
		result.Priority = manualPriority
		result.Weight = manualWeight
		return nil
	})
	return result, err
}

func ClearChannelSmartScheduleRouteExploration(channelId int, group string, modelName string) (result ChannelSmartScheduleExplorationClearResult, err error) {
	channelStatusLock.Lock()
	defer channelStatusLock.Unlock()

	err = DB.Transaction(func(tx *gorm.DB) error {
		if _, err := lockChannelSmartScheduleRoutePoolChannelsTx(tx, group, modelName, channelId); err != nil {
			return err
		}
		var state ChannelSmartScheduleRouteState
		if err := lockForUpdate(tx).
			Where(&ChannelSmartScheduleRouteState{ChannelId: channelId, GroupName: group, ModelName: modelName}).
			First(&state).Error; err != nil {
			return err
		}
		var ability Ability
		if err := lockForUpdate(tx).
			Where(&Ability{ChannelId: channelId, Group: group, Model: modelName}).
			First(&ability).Error; err != nil {
			return err
		}

		result.PreviousKind = state.TemporaryTrafficKind
		result.Priority = abilityPriority(ability)
		result.Weight = ability.Weight
		if result.PreviousKind != ChannelSmartScheduleTemporaryTrafficExploration &&
			result.PreviousKind != ChannelSmartScheduleTemporaryTrafficAdaptive {
			return nil
		}
		if state.Revision == math.MaxInt64 {
			return errors.New("智能调度路由修订号已达上限")
		}

		result.Priority = state.BasePriority
		result.Weight = state.BaseWeight
		if ability.Priority == nil || abilityPriority(ability) != result.Priority || ability.Weight != result.Weight {
			key := channelSmartScheduleRouteKey(channelId, group, modelName)
			if err := updateAbilitySmartSchedulePriorityWeightTx(tx, key, &result.Priority, &result.Weight); err != nil {
				return err
			}
			result.RoutingChanged = true
		}

		now := common.GetTimestamp()
		state.TemporaryTrafficKind = ""
		state.TemporaryTrafficSince = 0
		state.TemporaryTrafficTargetPercent = 0
		state.ExplorationMaxPromptTokens = 0
		state.LastScheduleStatus = ChannelSmartScheduleStatusSucceeded
		state.LastScheduleError = "管理员已手动解除探索流量"
		state.LastScheduleScore = nil
		state.LastScheduleScoreAt = 0
		state.LastScheduleScoreDetails = ""
		state.LastSchedulePriority = result.Priority
		state.LastScheduleWeight = result.Weight
		state.LastScheduleTime = now
		state.Revision++
		result.Cleared = true
		return saveChannelSmartScheduleRouteStateTx(tx, &state)
	})
	return result, err
}

func clearChannelSmartScheduleRouteStabilityTx(
	tx *gorm.DB,
	state *ChannelSmartScheduleRouteState,
	ability *Ability,
	fallbackPriority int64,
	fallbackWeight uint,
	reason string,
) (result ChannelSmartScheduleStabilityClearResult, err error) {
	if state == nil || ability == nil {
		return result, gorm.ErrRecordNotFound
	}
	result.PreviousState = state.StabilityState
	result.Priority = abilityPriority(*ability)
	result.Weight = ability.Weight
	if result.PreviousState == "" {
		return result, nil
	}
	if state.Revision == math.MaxInt64 {
		return result, errors.New("智能调度路由修订号已达上限")
	}
	result.Priority = state.StabilitySavedPriority
	if result.Priority <= 0 {
		result.Priority = fallbackPriority
	}
	result.Weight = state.StabilitySavedWeight
	if result.Weight == 0 {
		result.Weight = fallbackWeight
	}
	if ability.Priority == nil || abilityPriority(*ability) != result.Priority || ability.Weight != result.Weight {
		key := channelSmartScheduleRouteKey(state.ChannelId, state.GroupName, state.ModelName)
		if err := updateAbilitySmartSchedulePriorityWeightTx(tx, key, &result.Priority, &result.Weight); err != nil {
			return result, err
		}
		result.RoutingChanged = true
	}
	restoredPriority := result.Priority
	ability.Priority = &restoredPriority
	ability.Weight = result.Weight

	now := common.GetTimestamp()
	state.StabilityState = ""
	state.StabilityUntil = 0
	state.StabilitySince = 0
	state.StabilitySavedPriority = 0
	state.StabilitySavedWeight = 0
	state.RuntimeProtectionUntil = 0
	state.StabilityReleaseMaxPromptTokens = 0
	state.LastScheduleStatus = ChannelSmartScheduleStatusSucceeded
	state.LastScheduleError = reason
	state.LastScheduleScore = nil
	state.LastScheduleScoreAt = 0
	state.LastScheduleScoreDetails = ""
	state.LastSchedulePriority = result.Priority
	state.LastScheduleWeight = result.Weight
	state.LastScheduleTime = now
	state.Revision++
	sampleState, _, observationErr := advanceChannelSmartScheduleObservationSinceTx(
		tx, state.ChannelId, state.ModelName, now,
	)
	if observationErr != nil {
		return result, observationErr
	}
	result.ObservationSince = sampleState.ObservationSince
	result.Cleared = true
	return result, saveChannelSmartScheduleRouteStateTx(tx, state)
}

func updateAbilitySmartSchedulePriorityWeightTx(tx *gorm.DB, key ChannelSmartScheduleRouteKey, priority *int64, weight *uint) error {
	updates := make(map[string]any, 2)
	if priority != nil {
		updates["priority"] = *priority
	}
	if weight != nil {
		updates["weight"] = *weight
	}
	if len(updates) == 0 {
		return nil
	}
	conditions := &Ability{ChannelId: key.ChannelId, Group: key.Group, Model: key.Model}
	result := tx.Model(&Ability{}).Where(conditions).Updates(updates)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected > 0 {
		return nil
	}
	var count int64
	if err := tx.Model(&Ability{}).Where(conditions).Count(&count).Error; err != nil {
		return err
	}
	if count == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}
