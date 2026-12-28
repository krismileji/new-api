package service

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	perfmetrics "github.com/QuantumNous/new-api/pkg/perf_metrics"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relaytypes "github.com/QuantumNous/new-api/relaykit/types"

	"github.com/gin-gonic/gin"
)

type ChannelMonitorSuccessEventInput struct {
	PromptTokens        int
	CompletionTokens    int
	CacheReadTokens     int
	CacheWriteTokens    int
	InputTokens         int
	ReliableInputTokens *int64
	CostEventId         string
	PerformanceTiming   *RelayPerformanceTiming
}

func EmitChannelMonitorSuccessEvent(
	ctx *gin.Context,
	relayInfo *relaycommon.RelayInfo,
	input ChannelMonitorSuccessEventInput,
) ChannelMonitorEventPublishStatus {
	if relayInfo == nil || relayInfo.ChannelId <= 0 {
		return ChannelMonitorEventPublishStatusInvalid
	}

	now := time.Now()
	outputTokens := max(input.CompletionTokens, 0)
	if input.PerformanceTiming != nil {
		if !input.PerformanceTiming.CompletedAt.IsZero() {
			now = input.PerformanceTiming.CompletedAt
		}
	}
	performanceTiming := BuildChannelMonitorPerformanceTiming(ctx, relayInfo, outputTokens, now)
	source := channelMonitorEventSource(ctx)
	if source == model.ChannelMonitorEventSourceLocalResponse {
		return ChannelMonitorEventPublishStatusInvalid
	}
	if relayInfo.IsChannelTest {
		return ChannelMonitorEventPublishStatusInvalid
	}
	event := model.NewChannelMonitorEvent(
		relayInfo.ChannelId,
		source,
		model.ChannelMonitorEventOutcomeSuccess,
		now.Unix(),
	)
	event.GroupName = strings.TrimSpace(relayInfo.UsingGroup)
	event.ModelName = strings.TrimSpace(relayInfo.OriginModelName)
	event.RequestId = channelMonitorRequestId(ctx, relayInfo.RequestId)
	event.APIKeyId = relayInfo.TokenId
	event.UserId = relayInfo.UserId
	if event.UserId > 0 {
		event.UserAttribution = model.ChannelMonitorEventUserAttributionRequest
	}
	if ctx != nil {
		event.APIKeyName = channelMonitorBoundedString(
			strings.TrimSpace(ctx.GetString("token_name")),
			model.ChannelMonitorEventMaxNameLength,
		)
	}
	event.TextGeneration = channelMonitorTextGeneration(relayInfo)
	event.IsStream = relayInfo.IsStream
	event.IsRetryAttempt = relayInfo.RetryIndex > 0
	event.Routing = channelRoutingDecisionForAttempt(ctx, relayInfo.ChannelId)
	event.IsFinalAttempt = true
	event.RequestDispatched = true
	event.SchedulingEligible = channelMonitorEventSchedulingEligible(ctx, source)
	if relayInfo.StreamStatus != nil || relayInfo.IsStream || relayInfo.Generation.JSONFailureCode != "" {
		classifySettledGeneration(ctx, relayInfo, &event)
	}
	event.PromptTokens = channelMonitorNonNegativeIntPointer(input.PromptTokens)
	event.CompletionTokens = channelMonitorNonNegativeIntPointer(input.CompletionTokens)
	event.CacheReadTokens = channelMonitorNonNegativeIntPointer(input.CacheReadTokens)
	event.CacheWriteTokens = channelMonitorNonNegativeIntPointer(input.CacheWriteTokens)
	event.InputTokens = channelMonitorNonNegativeIntPointer(input.InputTokens)
	event.ReliableInputTokens = input.ReliableInputTokens
	if costEventId := strings.TrimSpace(input.CostEventId); costEventId != "" {
		if other, err := common.Marshal(map[string]string{"cost_event_id": costEventId}); err == nil {
			event.OtherJson = string(other)
		}
	}

	durationMs := performanceTiming.AttemptDurationMs
	event.AttemptDurationMs = &durationMs
	if performanceTiming.FirstTokenMs != nil {
		value := *performanceTiming.FirstTokenMs
		event.FirstTokenMs = &value
	}
	if performanceTiming.TokensPerSecond != nil {
		value := *performanceTiming.TokensPerSecond
		event.TPS = &value
	}

	if settledCost := ChannelDailyCostAttemptSettledCost(ctx, relayInfo.ChannelId); settledCost != nil {
		event.CostStatus = model.ChannelMonitorEventCostSettled
		event.SettledCostNanoCNY = *settledCost
	} else {
		event.CostStatus = model.ChannelMonitorEventCostUnresolved
	}
	if !applyTokenProtectionEvent(ctx, &event) {
		return ChannelMonitorEventPublishStatusInvalid
	}
	status, err := EnqueueChannelMonitorEvent(event)
	ObserveChannelMonitorEventPublishStatus(channelMonitorPublishContext(ctx), status, err)
	return status
}

// Settlement can include partial usage. Keep one event with that usage and
// classify the generation before publishing it to the dashboard and scheduler.
func classifySettledGeneration(ctx *gin.Context, info *relaycommon.RelayInfo, event *model.ChannelMonitorEvent) {
	requestCtx := context.Background()
	if ctx != nil && ctx.Request != nil {
		requestCtx = ctx.Request.Context()
	}
	stream := info.GenerationOutcome()
	outcome := perfmetrics.ClassifyRelayOutcome(requestCtx, info, nil)
	clientGone := stream.EndReason == relaycommon.StreamEndReasonClientGone && !errors.Is(info.StreamStatus.EndError, context.DeadlineExceeded)
	cancelledDuringGeneration := requestCtx.Err() == context.Canceled && (info.StreamStatus == nil || outcome != perfmetrics.OutcomeSuccess)
	if stream.Response == relaycommon.ResponseOutcomeCancelled || clientGone || cancelledDuringGeneration {
		event.Outcome = model.ChannelMonitorEventOutcomeCanceled
		event.SchedulingEligible = false
		return
	}
	if outcome == perfmetrics.OutcomeSuccess {
		return
	}
	if outcome == perfmetrics.OutcomeIgnored {
		// Business rejections are not channel faults.
		event.SchedulingEligible = false
		if stream.Response != relaycommon.ResponseOutcomeFailed {
			return
		}
	}
	event.Outcome = model.ChannelMonitorEventOutcomeFailure
	event.ErrorCode = channelMonitorBoundedString(stream.ErrorCode, model.ChannelMonitorEventMaxIdentityLength)
	event.ErrorType = channelMonitorBoundedString(stream.ErrorType, model.ChannelMonitorEventMaxIdentityLength)
	event.ErrorMessage = "上游流式响应未正常完成"
	if info.Generation.JSONFailureCode != "" {
		event.ErrorMessage = "上游生成失败"
	}
	if stream.ErrorStatus > 0 {
		event.StatusCode = &stream.ErrorStatus
	}
	if ShouldBypassErrorMessageHandling(event.ErrorCode, stream.ErrorStatus) ||
		stream.ErrorStatus == http.StatusTooManyRequests && ChannelRateLimitBypassActive(requestCtx, event.ChannelId, event.ModelName) {
		event.SchedulingEligible = false
	}
	event.RuntimeProtectionEligible = event.SchedulingEligible && event.Source == model.ChannelMonitorEventSourceBusiness
}

func EmitChannelMonitorFailureEvent(
	ctx *gin.Context,
	channelId int,
	modelName string,
	err *relaytypes.NewAPIError,
	isRetryAttempt bool,
	isFinalAttempt bool,
	finalRetrySummary bool,
	requestDispatched bool,
	runtimeProtectionEligible bool,
	attemptDuration *time.Duration,
) ChannelMonitorEventPublishStatus {
	if channelId <= 0 || err == nil {
		return ChannelMonitorEventPublishStatusInvalid
	}
	outcome := model.ChannelMonitorEventOutcomeFailure
	if relaytypes.IsClientGoneError(err) || ctx != nil && ctx.Request != nil && ctx.Request.Context().Err() == context.Canceled {
		outcome = model.ChannelMonitorEventOutcomeCanceled
	}
	event := model.NewChannelMonitorEvent(
		channelId,
		channelMonitorEventSource(ctx),
		outcome,
		common.GetTimestamp(),
	)
	event.GroupName = channelMonitorUsingGroup(ctx)
	event.ModelName = strings.TrimSpace(modelName)
	event.RequestId = channelMonitorRequestId(ctx, "")
	if ctx != nil {
		event.APIKeyId = ctx.GetInt("token_id")
		event.UserId = common.GetContextKeyInt(ctx, constant.ContextKeyUserId)
		if event.UserId > 0 {
			event.UserAttribution = model.ChannelMonitorEventUserAttributionRequest
		}
		event.APIKeyName = channelMonitorBoundedString(
			strings.TrimSpace(ctx.GetString("token_name")),
			model.ChannelMonitorEventMaxNameLength,
		)
	}
	event.IsStream = common.GetContextKeyBool(ctx, constant.ContextKeyIsStream)
	event.IsRetryAttempt = isRetryAttempt
	event.Routing = channelRoutingDecisionForAttempt(ctx, channelId)
	event.IsFinalAttempt = isFinalAttempt
	event.FinalRetrySummary = finalRetrySummary
	event.RequestDispatched = requestDispatched && !finalRetrySummary
	statusCode := err.StatusCode
	schedulingExcluded := outcome == model.ChannelMonitorEventOutcomeCanceled || ShouldExcludeErrorFromSmartScheduling(err) || statusCode == http.StatusTooManyRequests &&
		ChannelRateLimitBypassActive(channelMonitorPublishContext(ctx), channelId, event.ModelName)
	event.SchedulingEligible = channelMonitorEventSchedulingEligible(ctx, event.Source) && !schedulingExcluded
	event.ErrorType = channelMonitorBoundedString(
		string(err.GetErrorType()), model.ChannelMonitorEventMaxIdentityLength,
	)
	event.ErrorCode = channelMonitorBoundedString(
		string(err.GetErrorCode()), model.ChannelMonitorEventMaxIdentityLength,
	)
	event.ErrorMessage = channelMonitorBoundedString(err.MaskSensitiveErrorWithStatusCode(), 2048)
	event.RuntimeProtectionEligible = runtimeProtectionEligible && !schedulingExcluded && !finalRetrySummary &&
		!relaytypes.IsSkipRetryError(err) &&
		(relaytypes.IsChannelError(err) || statusCode == http.StatusRequestTimeout ||
			statusCode == http.StatusTooEarly || statusCode == http.StatusTooManyRequests ||
			statusCode >= http.StatusInternalServerError && statusCode <= 599)
	if event.RequestDispatched {
		event.CostStatus = model.ChannelMonitorEventCostUnresolved
	}
	event.StatusCode = &statusCode
	if attemptDuration != nil {
		durationMs := attemptDuration.Milliseconds()
		if durationMs < 0 {
			durationMs = 0
		}
		event.AttemptDurationMs = &durationMs
	}
	if !applyTokenProtectionEvent(ctx, &event) {
		return ChannelMonitorEventPublishStatusInvalid
	}
	status, enqueueErr := EnqueueChannelMonitorEvent(event)
	ObserveChannelMonitorEventPublishStatus(channelMonitorPublishContext(ctx), status, enqueueErr)
	return status
}

func channelMonitorPublishContext(ctx *gin.Context) context.Context {
	if ctx == nil || ctx.Request == nil {
		return context.Background()
	}
	return context.WithoutCancel(ctx.Request.Context())
}

func channelMonitorEventSchedulingEligible(
	ctx *gin.Context,
	source model.ChannelMonitorEventSource,
) bool {
	if source == model.ChannelMonitorEventSourceLocalResponse {
		return false
	}
	if source == model.ChannelMonitorEventSourceBusiness || source == model.ChannelMonitorEventSourceSmartProbe {
		return true
	}
	return ctx != nil && ctx.GetBool(model.ChannelMonitorSchedulingEligibleContextKey)
}

func channelMonitorEventSource(ctx *gin.Context) model.ChannelMonitorEventSource {
	if ctx != nil && ctx.GetBool(ChannelLocalResponseContextKey) {
		return model.ChannelMonitorEventSourceLocalResponse
	}
	if ctx != nil && ctx.GetBool(model.ChannelMonitorGroupProbeLogKey) {
		return model.ChannelMonitorEventSourceGroupProbe
	}
	if ctx != nil && ctx.GetBool(model.ChannelMonitorStatusProbeLogKey) {
		return model.ChannelMonitorEventSourceStatusProbe
	}
	if ctx != nil && ctx.GetBool(model.ChannelMonitorSmartScheduleProbeLogKey) {
		return model.ChannelMonitorEventSourceSmartProbe
	}
	if ctx != nil && ctx.GetBool("channel_test") {
		return model.ChannelMonitorEventSourceManualTest
	}
	return model.ChannelMonitorEventSourceBusiness
}

func channelMonitorUsingGroup(ctx *gin.Context) string {
	if ctx == nil {
		return ""
	}
	group := common.GetContextKeyString(ctx, constant.ContextKeyUsingGroup)
	if group == "" {
		group = ctx.GetString("group")
	}
	if autoGroup := common.GetContextKeyString(ctx, constant.ContextKeyAutoGroup); autoGroup != "" {
		group = autoGroup
	}
	return strings.TrimSpace(group)
}

func channelMonitorRequestId(ctx *gin.Context, fallback string) string {
	if ctx != nil {
		if requestId := strings.TrimSpace(ctx.GetString(common.RequestIdKey)); requestId != "" {
			return requestId
		}
	}
	return strings.TrimSpace(fallback)
}

func channelMonitorNonNegativeIntPointer(value int) *int64 {
	if value < 0 {
		value = 0
	}
	converted := int64(value)
	return &converted
}

func channelMonitorBoundedString(value string, maximumBytes int) string {
	if maximumBytes <= 0 || len(value) <= maximumBytes {
		return value
	}
	value = value[:maximumBytes]
	for !utf8.ValidString(value) {
		value = value[:len(value)-1]
	}
	return value
}
