package controller

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

// These request-local markers distinguish setup failures from requests that
// reached an upstream transport without introducing a controller import cycle.
const (
	channelTestContextKey           = "channel_test"
	channelTestRequestDispatchedKey = "channel_test_request_dispatched"
)

func isChannelTestContext(c *gin.Context) bool {
	return c != nil && c.GetBool(channelTestContextKey)
}

func wasChannelTestRequestDispatched(c *gin.Context, response any) bool {
	return c.GetBool(channelTestRequestDispatchedKey) || response != nil
}

// Both relay and task-image probes share the channel limits and the same
// transport boundary for timing and unresolved costs.
func beginChannelTestAttempt(c *gin.Context, channelID int) (time.Time, func(*testResult), error) {
	ctx := c.Request.Context()
	if err := service.CheckChannelProbeAllowed(ctx, channelID); err != nil {
		return time.Time{}, nil, err
	}
	shared, err := service.AcquireChannelLimitProbeLease(ctx, channelID)
	if err != nil {
		return time.Time{}, nil, err
	}
	balance, err := service.AcquireChannelBalanceProbeLease(ctx, channelID)
	if err != nil {
		shared.Release()
		return time.Time{}, nil, err
	}
	if shared != nil && shared.Context != nil {
		c.Request = c.Request.WithContext(shared.Context)
	}
	service.BeginChannelDailyCostAttempt(c, channelID)
	started := time.Now()
	service.BeginChannelMonitorPerformanceAttempt(c, started)
	return started, func(result *testResult) {
		defer shared.Release()
		defer balance.Release()
		service.FinalizeChannelDailyCostAttempt(c, channelID, result.requestDispatched)
		if result.requestDispatched && result.attemptDuration == nil {
			duration := time.Since(started)
			result.attemptDuration = &duration
		}
	}, nil
}

// Keep an in-flight manual probe tied to the group that sent it, even if
// membership is edited while the upstream is responding.
func captureManualChannelSmartScheduleProbeIdentity(channel *model.Channel, record bool) *model.LogicalChannelIdentity {
	if !record || channel == nil {
		return nil
	}
	if channel.LogicalChannelID == nil || *channel.LogicalChannelID <= 0 || !model.IsLogicalChannelGroupingEnabled() {
		return &model.LogicalChannelIdentity{ChannelID: channel.Id, LogicalChannelID: int64(channel.Id)}
	}
	identity, err := model.ResolveChannelLogicalIdentity(channel.Id)
	if err != nil {
		common.SysError(fmt.Sprintf("手动渠道测试读取逻辑渠道失败: channel_id=%d err=%s", channel.Id, err))
		return &model.LogicalChannelIdentity{}
	}
	return &identity
}

func recordManualChannelSmartScheduleProbeResult(
	channel *model.Channel,
	result testResult,
	durationMs float64,
) (bool, string) {
	return recordManualChannelSmartScheduleProbeResultForGroup(channel, result, durationMs, "")
}

func recordManualChannelSmartScheduleProbeResultForGroup(
	channel *model.Channel,
	result testResult,
	durationMs float64,
	group string,
) (bool, string) {
	return recordChannelSmartScheduleProbeResult(
		channel,
		result,
		durationMs,
		group,
		model.ChannelSmartScheduleSampleSourceManualTest,
		"",
		0,
		nil,
	)
}

func recordChannelStatusProbeSmartScheduleResult(
	channel *model.Channel,
	result testResult,
	durationMs float64,
	sampleId string,
	probeTime int64,
) (bool, string) {
	return recordChannelSmartScheduleProbeResult(
		channel,
		result,
		durationMs,
		"",
		model.ChannelSmartScheduleSampleSourceStatusProbe,
		sampleId,
		probeTime,
		nil,
	)
}

func recordChannelStatusProbeSmartScheduleResultWithIdentity(
	channel *model.Channel,
	result testResult,
	durationMs float64,
	sampleId string,
	probeTime int64,
	identity model.LogicalChannelIdentity,
) (bool, string) {
	return recordChannelSmartScheduleProbeResult(
		channel,
		result,
		durationMs,
		"",
		model.ChannelSmartScheduleSampleSourceStatusProbe,
		sampleId,
		probeTime,
		&identity,
	)
}

func recordChannelSmartScheduleProbeResult(
	channel *model.Channel,
	result testResult,
	durationMs float64,
	group string,
	source string,
	sampleId string,
	requestedProbeTime int64,
	frozenIdentity *model.LogicalChannelIdentity,
) (bool, string) {
	if channel == nil {
		return false, "渠道不可用，未计入智能调度样本"
	}
	if service.ShouldExcludeErrorFromSmartScheduling(result.newAPIError) {
		return false, "命中错误码白名单，未计入智能调度样本"
	}
	probeLabel := "手动渠道测试"
	if source == model.ChannelSmartScheduleSampleSourceStatusProbe {
		probeLabel = "渠道状态探测"
	}
	group = strings.TrimSpace(group)
	modelName := strings.TrimSpace(result.originalModelName)
	if modelName == "" && result.context != nil {
		modelName = strings.TrimSpace(common.GetContextKeyString(result.context, constant.ContextKeyOriginalModel))
	}
	if modelName == "" {
		return false, "无法确定测试模型，未计入智能调度样本"
	}
	settings := getChannelMonitorSettings()
	if !settings.SmartScheduleEnabled {
		return false, "智能调度未启用，本次未计入样本"
	}
	probeTime := requestedProbeTime
	if probeTime <= 0 || probeTime > common.GetTimestamp() {
		probeTime = common.GetTimestamp()
	}
	retentionMinutes := max(
		settings.SmartSchedulePerformanceWindowMinutes,
		settings.SmartScheduleGroupPolicies.maxStabilityWindowMinutes(),
	)
	windowStart := probeTime - int64(retentionMinutes*60)
	sampleId = strings.TrimSpace(sampleId)
	if sampleId == "" && result.context != nil {
		sampleId = strings.TrimSpace(result.context.GetString(common.RequestIdKey))
		if sampleId == "" && result.context.Request != nil {
			if value, ok := result.context.Request.Context().Value(common.RequestIdKey).(string); ok {
				sampleId = strings.TrimSpace(value)
			}
		}
	}
	succeeded := result.localErr == nil && result.newAPIError == nil
	message := ""
	if result.localErr != nil {
		message = result.localErr.Error()
	} else if result.newAPIError != nil {
		message = result.newAPIError.Error()
	}

	eligibleGroup := ""
	routeModelName := ""
	for _, configured := range settings.SmartScheduleGroupPolicies {
		if group != "" && configured.Group != group {
			continue
		}
		route, _, found, err := model.LookupChannelSmartScheduleProbeRoute(
			channel.Id,
			configured.Group,
			modelName,
		)
		if err != nil {
			common.SysError(fmt.Sprintf(
				"保存%s样本前读取路由失败: channel_id=%d group=%s model=%s err=%s",
				probeLabel, channel.Id, configured.Group, modelName, err.Error(),
			))
			continue
		}
		if !found || route.ChannelStatus != common.ChannelStatusEnabled || !route.Enabled ||
			!route.State.Participates() {
			continue
		}
		policy := configured.policy()
		if len(policy.Models) > 0 && !slices.Contains(policy.Models, route.Model) {
			continue
		}
		eligibleGroup = configured.Group
		routeModelName = route.Model
		break
	}
	if eligibleGroup == "" {
		return false, "该渠道模型没有参与智能调度的路由，本次未计入样本"
	}
	if !result.requestDispatched {
		return false, "测试请求未发出，未计入智能调度样本"
	}
	if frozenIdentity != nil && ((source == model.ChannelSmartScheduleSampleSourceManualTest && frozenIdentity.ChannelID <= 0) ||
		(frozenIdentity.Revision > 0 && !model.IsLogicalChannelGroupingEnabled())) {
		return false, "逻辑渠道身份不可用，本次未计入样本"
	}
	if isChannelSmartScheduleUpstreamRateLimit(result) {
		protectChannelSmartScheduleRuntimeFailure(channel.Id, modelName, result.newAPIError)
		return false, "上游返回 429，已进入临时冷却，不计入稳定性样本"
	}
	var sampleDurationMs *float64
	if !math.IsNaN(durationMs) && !math.IsInf(durationMs, 0) && durationMs >= 0 {
		value := durationMs
		sampleDurationMs = &value
	}
	recoveryRequest, recoveryErr := channelSmartScheduleProbeRecoveryRequest(
		channel.Id,
		routeModelName,
		probeTime,
		false,
		message,
	)
	if recoveryErr != nil {
		common.SysError(fmt.Sprintf(
			"保存%s恢复状态前读取路由失败: channel_id=%d model=%s err=%s",
			probeLabel, channel.Id, modelName, recoveryErr.Error(),
		))
		return false, "恢复状态读取失败，请查看服务端日志"
	}
	identity := model.LogicalChannelIdentity{}
	if frozenIdentity != nil {
		identity = *frozenIdentity
		identity.ChannelID = channel.Id
	} else {
		var identityErr error
		identity, identityErr = model.ResolveChannelLogicalIdentity(channel.Id)
		if identityErr != nil {
			common.SysError(fmt.Sprintf(
				"保存%s共享样本前解析逻辑渠道失败: channel_id=%d model=%s err=%s",
				probeLabel, channel.Id, modelName, identityErr.Error(),
			))
			return false, "逻辑渠道读取失败，请查看服务端日志"
		}
	}
	_, err := model.SaveLogicalChannelSmartScheduleModelSample(identity, eligibleGroup, model.ChannelSmartScheduleModelSampleResult{
		ChannelId:     channel.Id,
		Model:         routeModelName,
		Source:        source,
		SampleId:      sampleId,
		WindowStart:   windowStart,
		Time:          probeTime,
		Success:       succeeded,
		Error:         message,
		DurationMs:    sampleDurationMs,
		FirstTokenMs:  result.firstResponseMilliseconds,
		TPS:           result.tokensPerSecond,
		ProbeRecovery: recoveryRequest,
	}, settings.SmartScheduleControlRevision)
	if err != nil {
		if errors.Is(err, model.ErrChannelMonitorSettingsChanged) {
			return false, "智能调度策略已变化，旧探测样本已丢弃"
		}
		if frozenIdentity != nil && (errors.Is(err, model.ErrChannelLogicalGroupRevisionConflict) ||
			errors.Is(err, model.ErrLogicalChannelSelectionGroupDisabled)) {
			return false, "逻辑渠道关系已变化，旧 revision 探测样本已丢弃"
		}
		common.SysError(fmt.Sprintf(
			"保存%s共享样本失败: channel_id=%d model=%s matched_group=%s err=%s",
			probeLabel, channel.Id, modelName, eligibleGroup, err.Error(),
		))
		return false, "样本保存失败，请查看服务端日志"
	}
	applyChannelSmartScheduleProbeRecoveryResult(channel.Id, routeModelName, recoveryRequest)
	if !succeeded && result.newAPIError != nil {
		protectChannelSmartScheduleManualProbeFailureAfterRecoveryResult(
			channel.Id, modelName, result.newAPIError,
		)
	}
	return true, "已计入渠道 + 模型共享样本"
}
