package model

import (
	"strings"

	"github.com/QuantumNous/new-api/common"
)

const ChannelSmartScheduleScoreDetailsVersion = 9

const (
	ChannelSmartScheduleComparisonNone         = "none"
	ChannelSmartScheduleComparisonInsufficient = "insufficient"
	ChannelSmartScheduleComparisonComparable   = "comparable"
)

type ChannelSmartScheduleEconomicsDetails struct {
	CostRatio    *float64 `json:"cost_ratio,omitempty"`
	GroupRatio   *float64 `json:"group_ratio,omitempty"`
	GrossMargin  *float64 `json:"gross_margin,omitempty"`
	EconomicRole string   `json:"role"`
}

type ChannelSmartScheduleScoreInput struct {
	ContextAdjusted bool     `json:"context_adjusted,omitempty"`
	Value           *float64 `json:"value"`
	SampleCount     int64    `json:"sample_count"`
}

type ChannelSmartScheduleScoreInputs struct {
	CostRatio    ChannelSmartScheduleScoreInput `json:"cost_ratio"`
	FirstTokenMs ChannelSmartScheduleScoreInput `json:"first_token_ms"`
	TPS          ChannelSmartScheduleScoreInput `json:"tps"`
	Stability    ChannelSmartScheduleScoreInput `json:"stability"`
}

type ChannelSmartScheduleScoreRange struct {
	Minimum        *float64 `json:"minimum"`
	Maximum        *float64 `json:"maximum"`
	AvailableCount int      `json:"available_count"`
}

type ChannelSmartScheduleScoreCohort struct {
	Priority     *int64                         `json:"priority,omitempty"`
	CostRatio    ChannelSmartScheduleScoreRange `json:"cost_ratio"`
	FirstTokenMs ChannelSmartScheduleScoreRange `json:"first_token_ms"`
	TPS          ChannelSmartScheduleScoreRange `json:"tps"`
}

type ChannelSmartScheduleScoreComponent struct {
	Available               bool     `json:"available"`
	ComparisonState         string   `json:"comparison_state"`
	RawValue                *float64 `json:"raw_value"`
	NormalizedScore         *float64 `json:"normalized_score"`
	ConfiguredWeightPercent float64  `json:"configured_weight_percent"`
	EffectiveWeightPercent  float64  `json:"effective_weight_percent"`
}

type ChannelSmartScheduleScoreComponents struct {
	CostRatio    ChannelSmartScheduleScoreComponent `json:"cost_ratio"`
	FirstTokenMs ChannelSmartScheduleScoreComponent `json:"first_token_ms"`
	TPS          ChannelSmartScheduleScoreComponent `json:"tps"`
}

type ChannelSmartScheduleStabilityScoreDetails struct {
	Enabled                 bool     `json:"enabled"`
	Available               bool     `json:"available"`
	Applied                 bool     `json:"applied"`
	RawScore                *float64 `json:"raw_score"`
	ConfiguredWeightPercent float64  `json:"configured_weight_percent"`
	EffectiveWeightPercent  float64  `json:"effective_weight_percent"`
	BusinessContribution    float64  `json:"business_contribution"`
	Contribution            float64  `json:"contribution"`
}

type ChannelSmartScheduleHealthDetails struct {
	State                           string  `json:"state"`
	Evidence                        bool    `json:"evidence"`
	Pressure                        float64 `json:"pressure"`
	ErrorPressure                   float64 `json:"error_pressure"`
	LatencyPressure                 float64 `json:"latency_pressure"`
	SampleCount                     int64   `json:"sample_count"`
	WindowMinutes                   int     `json:"window_minutes"`
	WindowRequests                  int     `json:"window_requests"`
	ErrorRequestPercent             float64 `json:"error_request_percent"`
	RiskRequestPercent              float64 `json:"risk_request_percent"`
	FirstTokenWarningRequestPercent float64 `json:"first_token_warning_request_percent"`
	HealthyRequestPercent           float64 `json:"healthy_request_percent"`
}

type ChannelSmartScheduleScoreDecision struct {
	ApplyMode                     string  `json:"apply_mode"`
	CurrentPrimaryChannelId       int     `json:"current_primary_channel_id"`
	RawWinnerChannelId            int     `json:"raw_winner_channel_id"`
	SelectedPrimaryChannelId      int     `json:"selected_primary_channel_id"`
	ActualPrimaryChannelId        int     `json:"actual_primary_channel_id"`
	SelectedPrimary               bool    `json:"selected_primary"`
	ManualPrimaryChannelId        int     `json:"manual_primary_channel_id"`
	BaseRank                      int     `json:"base_rank"`
	BasePriority                  int64   `json:"base_priority"`
	BaseWeight                    uint    `json:"base_weight"`
	AppliedPriority               int64   `json:"applied_priority"`
	AppliedWeight                 uint    `json:"applied_weight"`
	ActualHighestPriority         int64   `json:"actual_highest_priority"`
	ActualTopLayerChannelIds      []int   `json:"actual_top_layer_channel_ids"`
	TemporaryTrafficKind          string  `json:"temporary_traffic_kind"`
	TemporaryTrafficTargetPercent float64 `json:"temporary_traffic_target_percent"`
	PrimarySwitchThresholdPercent float64 `json:"switch_threshold_percent"`
	PrimaryTrafficPercent         float64 `json:"primary_traffic_percent"`
	ForceReset                    bool    `json:"force_reset"`
	ManualPrimary                 bool    `json:"manual_primary"`
	SelectionReason               string  `json:"selection_reason"`
	AdjustmentReason              string  `json:"adjustment_reason"`
	Reason                        string  `json:"reason"`
}

type ChannelSmartScheduleScoreDetails struct {
	Version               int                                       `json:"version"`
	WindowStart           int64                                     `json:"window_start"`
	WindowEnd             int64                                     `json:"window_end"`
	DataCutoffAt          int64                                     `json:"data_cutoff_at"`
	EventWatermark        uint64                                    `json:"event_watermark"`
	Strategy              string                                    `json:"strategy"`
	MinSamples            int                                       `json:"minimum_samples"`
	MinComparableChannels int                                       `json:"minimum_comparable_channels"`
	ComparisonState       string                                    `json:"comparison_state"`
	SampleScope           string                                    `json:"sample_scope"`
	SampleGroupCount      int                                       `json:"sample_group_count"`
	Economics             *ChannelSmartScheduleEconomicsDetails     `json:"economics,omitempty"`
	Inputs                ChannelSmartScheduleScoreInputs           `json:"inputs"`
	Cohort                ChannelSmartScheduleScoreCohort           `json:"cohort"`
	Components            ChannelSmartScheduleScoreComponents       `json:"components"`
	BusinessScore         *float64                                  `json:"business_score"`
	Stability             ChannelSmartScheduleStabilityScoreDetails `json:"stability"`
	Health                ChannelSmartScheduleHealthDetails         `json:"health"`
	FinalScore            *float64                                  `json:"final_score"`
	Decision              ChannelSmartScheduleScoreDecision         `json:"decision"`
}

// ChannelSmartScheduleScoreDetailsJSON is persisted as portable TEXT while
// marshaling to API consumers as the original structured snapshot.
type ChannelSmartScheduleScoreDetailsJSON string

func EncodeChannelSmartScheduleScoreDetails(
	details *ChannelSmartScheduleScoreDetails,
) (ChannelSmartScheduleScoreDetailsJSON, error) {
	if details == nil {
		return "", nil
	}
	raw, err := common.Marshal(details)
	if err != nil {
		return "", err
	}
	return ChannelSmartScheduleScoreDetailsJSON(raw), nil
}

func (raw ChannelSmartScheduleScoreDetailsJSON) Decode() (*ChannelSmartScheduleScoreDetails, error) {
	if strings.TrimSpace(string(raw)) == "" {
		return nil, nil
	}
	details := &ChannelSmartScheduleScoreDetails{}
	if err := common.UnmarshalJsonStr(string(raw), details); err != nil {
		return nil, err
	}
	if details.Version != ChannelSmartScheduleScoreDetailsVersion {
		return nil, nil
	}
	return details, nil
}

func (raw ChannelSmartScheduleScoreDetailsJSON) MarshalJSON() ([]byte, error) {
	details, err := raw.Decode()
	if err != nil {
		return nil, err
	}
	if details == nil {
		return []byte("null"), nil
	}
	return common.Marshal(details)
}

func (raw *ChannelSmartScheduleScoreDetailsJSON) UnmarshalJSON(data []byte) error {
	value := string(data)
	// Stored route snapshots contain either a structured object or a legacy JSON string.
	if common.GetJsonType(data) == "string" {
		if err := common.Unmarshal(data, &value); err != nil {
			return err
		}
	}
	if strings.TrimSpace(value) == "" {
		*raw = ""
		return nil
	}
	var details *ChannelSmartScheduleScoreDetails
	if err := common.UnmarshalJsonStr(value, &details); err != nil {
		return err
	}
	if details == nil {
		*raw = ""
		return nil
	}
	*raw = ChannelSmartScheduleScoreDetailsJSON(value)
	return nil
}
