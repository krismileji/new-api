package service

import (
	"errors"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/gin-gonic/gin"
)

// FinalizeTokenProtectionRequest retains the terminal evidence of a revoked request.
func FinalizeTokenProtectionRequest(c *gin.Context) {
	if c == nil || c.Request == nil {
		return
	}
	ctx := c.Request.Context()
	cause := TokenAutoDisableFromContext(ctx)
	request, _ := ctx.Value(tokenProtectionContextKey{}).(*tokenProtectionRequest)
	if cause == nil || request == nil || request.terminationLogged.Swap(true) {
		return
	}
	record := cause.Record
	trigger := request.requestId == record.RequestId
	channelId := TokenProtectionChannel(ctx)
	if channelId == 0 {
		channelId = common.GetContextKeyInt(c, constant.ContextKeyChannelId)
	}
	status, message := record.ResponseStatus, "请求因 API Key 自动禁用而取消"
	if trigger {
		channelId, status, message = record.ChannelId, record.UpstreamStatus, record.ErrorSummary
	}
	apiErr := types.NewErrorWithStatusCode(errors.New(message), TokenAutoDisabledCode, status, types.ErrOptionWithSkipRetry())
	started := common.GetContextKeyTime(c, constant.ContextKeyRequestStartTime)
	var duration *time.Duration
	if !started.IsZero() {
		elapsed := time.Since(started)
		duration = &elapsed
	}
	// Settlement may already have emitted an event with partial usage. The
	// per-registration marker keeps that event and this fallback mutually exclusive.
	EmitChannelMonitorFailureEvent(c, channelId, c.GetString("original_model"), apiErr, false, true, false,
		trigger || WasChannelDailyCostRequestDispatched(c), false, duration)
	if !constant.ErrorLogEnabled {
		return
	}
	other := model.NewLogOther()
	other.SetPublic("request_path", c.Request.URL.Path)
	other.SetPublic("error_code", TokenAutoDisabledCode)
	other.SetPublic("status_code", status)
	other.SetPublic("user_visible_error_message", record.ResponseMessage)
	other.SetAdmin("token_auto_disable", map[string]any{
		"record_id": record.Id, "rule_id": record.RuleId, "rule_name": record.RuleName,
		"trigger_request_id": record.RequestId, "trigger": trigger,
	})
	AppendRelayLogAdminInfo(c, nil, other)
	useTimeSeconds := 0
	if duration != nil {
		useTimeSeconds = max(0, int(duration.Seconds()))
	}
	model.RecordErrorLog(c, request.userId, channelId, c.GetString("original_model"), request.tokenName,
		apiErr.MaskSensitiveErrorWithStatusCode(common.UpstreamAddresses(c)...), request.tokenId, useTimeSeconds,
		common.GetContextKeyBool(c, constant.ContextKeyIsStream), channelMonitorUsingGroup(c), other)
}

// applyTokenProtectionEvent preserves the upstream evidence on the triggering
// request while excluding all revocations from channel health decisions.
func applyTokenProtectionEvent(c *gin.Context, event *model.ChannelMonitorEvent) bool {
	if c == nil || c.Request == nil {
		return true
	}
	ctx := c.Request.Context()
	request, _ := ctx.Value(tokenProtectionContextKey{}).(*tokenProtectionRequest)
	if request == nil {
		return true
	}
	cause := TokenAutoDisableFromContext(ctx)
	if cause == nil {
		if event.Outcome == model.ChannelMonitorEventOutcomeSuccess {
			request.monitorRecorded.Store(true)
		}
		return true
	}
	if request.monitorRecorded.Swap(true) {
		return false
	}
	event.RequestId = request.requestId
	event.APIKeyId, event.APIKeyName, event.UserId = request.tokenId, request.tokenName, request.userId
	event.UserAttribution = model.ChannelMonitorEventUserAttributionRequest
	event.SchedulingEligible, event.RuntimeProtectionEligible = false, false
	event.ErrorCode = string(TokenAutoDisabledCode)
	event.ErrorMessage = "请求因 API Key 自动禁用而取消"
	event.Outcome = model.ChannelMonitorEventOutcomeCanceled
	status := cause.Record.ResponseStatus
	if request.requestId == cause.Record.RequestId {
		event.ChannelId = cause.Record.ChannelId
		event.Outcome = model.ChannelMonitorEventOutcomeFailure
		event.ErrorMessage = channelMonitorBoundedString(cause.Record.ErrorSummary, 2048)
		status = cause.Record.UpstreamStatus
	}
	event.StatusCode = &status
	return true
}
