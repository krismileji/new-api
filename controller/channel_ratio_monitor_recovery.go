package controller

import (
	"context"
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
)

const (
	channelMonitorUpdateFailureDisableReason          = "渠道监控：上游倍率或余额更新失败"
	channelMonitorCostRatioPolicyDisableReason        = "渠道监控：成本倍率高于分组倍率"
	channelMonitorBalancePolicyDisableReasonPrefix    = "渠道监控：上游余额 "
	channelMonitorBalancePolicyDisableThresholdMarker = " 低于自动禁用阈值 "
)

func channelMonitorSupportsBalance(monitor model.ChannelRatioMonitor) bool {
	return monitor.UpstreamType != service.NewAPIUpstreamType ||
		monitor.UpstreamAuthType == service.NewAPIUpstreamAuthUser || monitor.UpstreamAccountID > 0
}

// Use the status observed before fetching. A later disable, even for the
// same reason, must not be undone by this response.
func tryRecoverChannelMonitorUpdateFailure(
	ctx context.Context, channel *model.Channel, monitor model.ChannelRatioMonitor,
	ratioUpdated bool, recordedBalance *float64, evaluation *channelMonitorBalanceEvaluation,
) (bool, string, error) {
	if !channelMonitorAutoDisabledForReason(channel, channelMonitorUpdateFailureDisableReason) {
		return false, "", nil
	}
	if !monitor.UpstreamRatioSyncDisabled && !ratioUpdated {
		return false, "未取得有效倍率", nil
	}
	if !monitor.UpstreamBalanceSyncDisabled && channelMonitorSupportsBalance(monitor) {
		if recordedBalance == nil || monitor.UpstreamBalance == nil || *monitor.UpstreamBalance != *recordedBalance {
			return false, "未取得本轮余额或余额已变更", nil
		}
		if monitor.BalanceAutoDisableThreshold != nil {
			// A transient read failure or a pending reservation may have
			// resolved since the balance was saved. Never fall back to raw funds.
			if evaluation == nil || !evaluation.Complete {
				current, err := evaluateChannelMonitorBalance(ctx, monitor, *recordedBalance)
				if err != nil {
					return false, "余额预估不可用", nil
				}
				evaluation = &current
			}
			if !evaluation.Complete {
				reason := "余额预估不完整"
				if evaluation.Estimate != nil && evaluation.Estimate.Reason != "" {
					reason += "，" + evaluation.Estimate.Reason
				}
				return false, reason, nil
			}
			if !channelMonitorUpdateFailureRecovered(monitor, channel, &evaluation.EffectiveBalance) {
				return false, "有效余额低于自动禁用阈值", nil
			}
		}
	} else {
		recordedBalance = nil
	}
	snapshot := model.CaptureChannelMonitorStatus(channel)
	snapshot.RecoveryMetrics = &model.ChannelMonitorRecoveryMetrics{
		Ratio: monitor.Ratio, Balance: recordedBalance, UpdateFailure: true,
	}
	changed, current, _, err := model.UpdateChannelMonitorStatusIfSnapshotRevision(
		channel.Id, monitor.UpstreamRevision, snapshot, common.ChannelStatusEnabled, "",
	)
	if err != nil {
		return false, "渠道状态更新失败", err
	}
	if !current || !changed {
		return false, "渠道状态、配置或同步结果已变更", nil
	}
	return true, "", nil
}

// Manual refreshes query only the selected metric. A second successful
// refresh can complete the pair, but an old value from before the failure
// cannot be used as proof that the other endpoint has recovered.
func recoverChannelMonitorAfterManualRefresh(ctx context.Context, channel *model.Channel, monitor model.ChannelRatioMonitor, ratioUpdated, balanceUpdated bool) error {
	if !channelMonitorAutoDisabledForReason(channel, channelMonitorUpdateFailureDisableReason) {
		return nil
	}
	needRatio := !monitor.UpstreamRatioSyncDisabled
	needBalance := !monitor.UpstreamBalanceSyncDisabled && channelMonitorSupportsBalance(monitor)
	if !(needRatio && ratioUpdated || needBalance && balanceUpdated) {
		return nil
	}
	if needRatio && needBalance && !(ratioUpdated && balanceUpdated) {
		complete, err := model.RecordChannelMonitorManualRefresh(ctx, channel, monitor.UpstreamRevision, ratioUpdated)
		if err != nil || !complete {
			return err
		}
	}
	current, err := model.GetChannelRatioMonitorWithContext(ctx, channel.Id)
	if err != nil || current.UpstreamRevision != monitor.UpstreamRevision {
		return err
	}
	if needRatio && (current.LastFetchStatus != model.ChannelRatioFetchStatusSucceeded || current.LastFetchError != "") ||
		needBalance && (current.UpstreamBalance == nil || current.LastBalanceError != "") {
		return nil
	}
	// Unlike the bulk task, a manual refresh does not run a second policy
	// pass over newly enabled channels.
	if needRatio {
		plan, err := channelMonitorSingleUpdatePlan(ctx, current, true)
		if err != nil {
			return err
		}
		if plan != nil && (len(plan.DisableChannelIds) > 0 || len(plan.GroupMembershipRemovals) > 0) {
			return nil
		}
	}
	enabled, _, err := tryRecoverChannelMonitorUpdateFailure(ctx, channel, current, needRatio, current.UpstreamBalance, nil)
	if enabled {
		service.ResetProxyClientCache()
		model.NotifyChannelStatusProbeOverviewChanged()
		_ = requestChannelSmartScheduleRun(ctx)
	}
	return err
}

func channelMonitorUpdateFailureRecovered(
	monitor model.ChannelRatioMonitor,
	channel *model.Channel,
	balance *float64,
) bool {
	if !channelMonitorAutoDisabledForReason(channel, channelMonitorUpdateFailureDisableReason) {
		return false
	}
	if balance == nil || monitor.BalanceAutoDisableThreshold == nil {
		return true
	}
	return *balance >= *monitor.BalanceAutoDisableThreshold
}

func channelMonitorAutoDisabledForReason(channel *model.Channel, reason string) bool {
	if channel == nil || channel.Status != common.ChannelStatusAutoDisabled {
		return false
	}
	if code, ok := channel.GetOtherInfo()[model.ChannelMonitorStatusReasonCodeKey].(string); ok && code != "" {
		switch reason {
		case channelMonitorUpdateFailureDisableReason:
			return code == model.ChannelMonitorReasonUpdateFailure
		case channelMonitorCostRatioPolicyDisableReason:
			return code == model.ChannelMonitorReasonCostRatio
		default:
			return false
		}
	}
	statusReason, ok := channel.GetOtherInfo()["status_reason"].(string)
	return ok && statusReason == reason
}

func channelMonitorAutoDisabledForLowBalance(channel *model.Channel) bool {
	if channel == nil || channel.Status != common.ChannelStatusAutoDisabled {
		return false
	}
	if code, ok := channel.GetOtherInfo()[model.ChannelMonitorStatusReasonCodeKey].(string); ok && code != "" {
		return code == model.ChannelMonitorReasonLowBalance
	}
	statusReason, ok := channel.GetOtherInfo()["status_reason"].(string)
	if !ok || !strings.HasPrefix(statusReason, channelMonitorBalancePolicyDisableReasonPrefix) {
		return false
	}
	balance, threshold, found := strings.Cut(
		strings.TrimPrefix(statusReason, channelMonitorBalancePolicyDisableReasonPrefix),
		channelMonitorBalancePolicyDisableThresholdMarker,
	)
	return found && strings.TrimSpace(balance) != "" && strings.TrimSpace(threshold) != ""
}

func channelMonitorCostRatioMeetsEveryGroup(
	channel *model.Channel,
	costRatio float64,
	groupRatios map[string]float64,
	coefficients map[string]float64,
	allowEqual bool,
) bool {
	if channel == nil || !validateChannelMonitorRatio(&costRatio) {
		return false
	}
	hasGroup := false
	seenGroups := make(map[string]struct{})
	for _, group := range channel.GetGroups() {
		if group == "" {
			continue
		}
		if _, seen := seenGroups[group]; seen {
			continue
		}
		seenGroups[group] = struct{}{}
		hasGroup = true

		groupRatio, exists := groupRatios[group]
		if !exists {
			groupRatio = 1
		}
		targetRatio := costRatio * getChannelMonitorGroupCoefficient(coefficients, group)
		if !validateChannelMonitorRatio(&groupRatio) || !validateChannelMonitorRatio(&targetRatio) {
			return false
		}
		if allowEqual {
			if targetRatio > groupRatio {
				return false
			}
			continue
		}
		if targetRatio >= groupRatio {
			return false
		}
	}
	return hasGroup
}

// A shared account may have been refreshed again since its channels finished.
func (input channelMonitorPolicyInput) recoverySnapshot(channel *model.Channel) model.ChannelMonitorStatusSnapshot {
	snapshot := model.CaptureChannelMonitorStatus(channel)
	snapshot.RecoveryMetrics = input.RecoveryMetrics
	return snapshot
}

func autoEnableChannelsAfterCostRatioRecovery(
	ctx context.Context,
	channels []*model.Channel,
	policyInputs map[int]channelMonitorPolicyInput,
	groupRatios map[string]float64,
	coefficients map[string]float64,
) ([]int, error) {
	enabledChannelIds := make([]int, 0)
	for _, channel := range channels {
		if ctx != nil && ctx.Err() != nil {
			return enabledChannelIds, ctx.Err()
		}
		if !channelMonitorAutoDisabledForReason(channel, channelMonitorCostRatioPolicyDisableReason) {
			continue
		}
		input, exists := policyInputs[channel.Id]
		if !exists || input.BalanceUnavailable || input.BalanceBelowAutoDisableThreshold {
			continue
		}
		currentChannel, err := model.GetChannelById(channel.Id, true)
		if err != nil {
			logger.LogWarn(ctx, fmt.Sprintf(
				"channel ratio monitor: channel_id=%d cost ratio recovery status lookup failed: %v",
				channel.Id,
				err,
			))
			continue
		}
		if !channelMonitorAutoDisabledForReason(currentChannel, channelMonitorCostRatioPolicyDisableReason) {
			continue
		}

		if !channelMonitorCostRatioMeetsEveryGroup(
			currentChannel,
			input.CostRatio,
			groupRatios,
			coefficients,
			false,
		) {
			continue
		}
		changed, revisionCurrent, _, updateErr := model.UpdateChannelMonitorStatusIfSnapshotRevision(
			channel.Id,
			input.UpstreamRevision,
			input.recoverySnapshot(currentChannel),
			common.ChannelStatusEnabled,
			"",
		)
		if updateErr != nil {
			return enabledChannelIds, updateErr
		}
		if !revisionCurrent {
			continue
		}
		if changed {
			channel.Status = common.ChannelStatusEnabled
			enabledChannelIds = append(enabledChannelIds, channel.Id)
		}
	}
	return enabledChannelIds, nil
}

func autoEnableChannelsAfterBalanceRecovery(
	ctx context.Context,
	channels []*model.Channel,
	recoveryInputs map[int]channelMonitorPolicyInput,
	groupRatios map[string]float64,
	coefficients map[string]float64,
) ([]int, error) {
	enabledChannelIds := make([]int, 0)
	for _, channel := range channels {
		if ctx != nil && ctx.Err() != nil {
			return enabledChannelIds, ctx.Err()
		}
		if !channelMonitorAutoDisabledForLowBalance(channel) {
			continue
		}
		input, exists := recoveryInputs[channel.Id]
		if !exists || input.BalanceUnavailable || input.BalanceBelowAutoDisableThreshold {
			continue
		}
		currentChannel, err := model.GetChannelById(channel.Id, true)
		if err != nil {
			logger.LogWarn(ctx, fmt.Sprintf(
				"channel ratio monitor: channel_id=%d balance recovery status lookup failed: %v",
				channel.Id,
				err,
			))
			continue
		}
		if !channelMonitorAutoDisabledForLowBalance(currentChannel) ||
			!channelMonitorCostRatioMeetsEveryGroup(
				currentChannel,
				input.CostRatio,
				groupRatios,
				coefficients,
				true,
			) {
			continue
		}
		changed, revisionCurrent, _, updateErr := model.UpdateChannelMonitorStatusIfSnapshotRevision(
			channel.Id,
			input.UpstreamRevision,
			input.recoverySnapshot(currentChannel),
			common.ChannelStatusEnabled,
			"",
		)
		if updateErr != nil {
			return enabledChannelIds, updateErr
		}
		if !revisionCurrent {
			continue
		}
		if changed {
			channel.Status = common.ChannelStatusEnabled
			enabledChannelIds = append(enabledChannelIds, channel.Id)
		}
	}
	return enabledChannelIds, nil
}
