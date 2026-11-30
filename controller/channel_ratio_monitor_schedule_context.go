package controller

import (
	"errors"
	"math"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

// The allowance is shared by every channel in a group, so a slow channel
// cannot improve its score by learning its own slower baseline.
type channelSmartScheduleFirstTokenContext struct {
	Enabled             bool    `json:"enabled"`
	BaseTokens          int64   `json:"base_tokens"`
	SecondsPer10KTokens float64 `json:"seconds_per_10k_tokens"`
	MaxExtraSeconds     float64 `json:"max_extra_seconds"`
}

func defaultChannelSmartScheduleFirstTokenContext() *channelSmartScheduleFirstTokenContext {
	return &channelSmartScheduleFirstTokenContext{
		Enabled: true, BaseTokens: 20_000, SecondsPer10KTokens: 0.5, MaxExtraSeconds: 30,
	}
}

func (config *channelSmartScheduleFirstTokenContext) UnmarshalJSON(data []byte) error {
	type contextAlias channelSmartScheduleFirstTokenContext
	value := contextAlias(*defaultChannelSmartScheduleFirstTokenContext())
	if err := common.Unmarshal(data, &value); err != nil {
		return err
	}
	*config = channelSmartScheduleFirstTokenContext(value)
	return nil
}

func (config channelSmartScheduleFirstTokenContext) validate() error {
	if config.BaseTokens < 0 || config.BaseTokens > 10_000_000 ||
		math.IsNaN(config.SecondsPer10KTokens) || math.IsInf(config.SecondsPer10KTokens, 0) ||
		config.SecondsPer10KTokens < 0 || config.SecondsPer10KTokens > 60 ||
		math.IsNaN(config.MaxExtraSeconds) || math.IsInf(config.MaxExtraSeconds, 0) ||
		config.MaxExtraSeconds < 0 || config.MaxExtraSeconds > 300 {
		return errors.New("首字上下文校正参数无效：基准为 0–10000000 Token，每万 Token 宽限为 0–60 秒，最大宽限为 0–300 秒")
	}
	return nil
}

func (config channelSmartScheduleFirstTokenContext) adjustedMs(event model.ChannelMonitorEvent) *float64 {
	if event.FirstTokenMs == nil || *event.FirstTokenMs < 0 ||
		math.IsNaN(*event.FirstTokenMs) || math.IsInf(*event.FirstTokenMs, 0) {
		return nil
	}
	// Controlled probes remain usable before business traffic arrives. They
	// never mix with business samples in the corrected metric window.
	if event.Source != model.ChannelMonitorEventSourceBusiness || !event.TextGeneration {
		return event.FirstTokenMs
	}
	if !event.IsStream || event.ReliableInputTokens == nil || *event.ReliableInputTokens < 0 {
		return nil
	}
	value := max(*event.FirstTokenMs-config.allowanceMs(*event.ReliableInputTokens), 0)
	return &value
}

func (config channelSmartScheduleFirstTokenContext) allowanceMs(inputTokens int64) float64 {
	extraTokens := max(inputTokens-config.BaseTokens, 0)
	return min(float64(extraTokens)/10_000*config.SecondsPer10KTokens, config.MaxExtraSeconds) * 1000
}
