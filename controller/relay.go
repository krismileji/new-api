package controller

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	taskdto "github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	pluginruntime "github.com/QuantumNous/new-api/pkg/jsplugin"
	perfmetrics "github.com/QuantumNous/new-api/pkg/perf_metrics"
	"github.com/QuantumNous/new-api/relay"
	"github.com/QuantumNous/new-api/relay/channel/task/taskcommon"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relay/requestplugin"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/bytedance/gopkg/util/gopool"
	"github.com/samber/lo"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

func relayHandler(c *gin.Context, info *relaycommon.RelayInfo) *types.NewAPIError {
	var err *types.NewAPIError
	switch info.RelayMode {
	case relayconstant.RelayModeImagesGenerations, relayconstant.RelayModeImagesEdits:
		err = relay.ImageHelper(c, info)
	case relayconstant.RelayModeAudioSpeech:
		fallthrough
	case relayconstant.RelayModeAudioTranslation:
		fallthrough
	case relayconstant.RelayModeAudioTranscription:
		err = relay.AudioHelper(c, info)
	case relayconstant.RelayModeRerank:
		err = relay.RerankHelper(c, info)
	case relayconstant.RelayModeEmbeddings:
		err = relay.EmbeddingHelper(c, info)
	case relayconstant.RelayModeResponses, relayconstant.RelayModeResponsesCompact:
		err = relay.ResponsesHelper(c, info)
	case relayconstant.RelayModeAlphaSearch:
		err = relay.AlphaSearchHelper(c, info)
	case relayconstant.RelayModeToolsSearch, relayconstant.RelayModeToolsFetch:
		err = relay.DeepSeekToolsHelper(c, info)
	default:
		err = relay.TextHelper(c, info)
	}
	return err
}

func geminiRelayHandler(c *gin.Context, info *relaycommon.RelayInfo) *types.NewAPIError {
	if info.IsNativeGeminiEmbedding() {
		return relay.GeminiEmbeddingHandler(c, info)
	}
	return relay.GeminiHelper(c, info)
}

func Relay(c *gin.Context, relayFormat types.RelayFormat) {
	defer service.EndChannelContextCheck(c)

	requestId := c.GetString(common.RequestIdKey)
	//group := common.GetContextKeyString(c, constant.ContextKeyUsingGroup)
	//originalModel := common.GetContextKeyString(c, constant.ContextKeyOriginalModel)

	var (
		newAPIError *types.NewAPIError
		relayInfo   *relaycommon.RelayInfo
		ws          *websocket.Conn
	)

	if relayFormat == types.RelayFormatOpenAIRealtime {
		var err error
		ws, err = upgrader.Upgrade(c.Writer, c.Request, nil)
		if err != nil {
			helper.WssError(c, ws, types.NewError(err, types.ErrorCodeGetChannelFailed, types.ErrOptionWithSkipRetry()).ToOpenAIError())
			return
		}
		defer ws.Close()
	}

	var ingressRecord []relaycommon.RequestPluginRecord
	// Registered first so that it runs last: the request plugins' report
	// hooks receive the request once the client has the whole response and
	// the request has settled.
	defer func() {
		requestplugin.Report(c, relayFormat, relayInfo, ingressRecord, newAPIError)
	}()

	defer func() {
		if service.TokenAutoDisableFromContext(c.Request.Context()) != nil {
			if ws != nil && !c.GetBool("token_protection_ws_notified") {
				cause := service.TokenAutoDisableFromContext(c.Request.Context())
				_ = ws.SetWriteDeadline(time.Now().Add(time.Second))
				helper.WssError(c, ws, types.OpenAIError{Code: service.TokenAutoDisabledCode, Type: "permission_error", Message: cause.Record.ResponseMessage})
			}
			return // The authentication middleware owns the terminal response.
		}
		if newAPIError != nil {
			service.RecordRequestPolicyTermination(c, newAPIError)
			logger.LogError(c, common.LogText("relay error: %s", common.LocalLogPreview(newAPIError.Error())))
			clientErr := newAPIError.ForClient()
			clientErr.SetMessage(common.MessageWithRequestId(clientErr.Error(), requestId))
			upstreamURLs := common.UpstreamAddresses(c)
			if relayFormat != types.RelayFormatOpenAIRealtime && c.Writer.Written() &&
				strings.HasPrefix(c.Writer.Header().Get("Content-Type"), "text/event-stream") {
				helper.StreamErrorData(c, relayFormat, clientErr)
				return
			}
			if relayFormat != types.RelayFormatOpenAIRealtime {
				c.Header("Content-Type", "application/json; charset=utf-8")
			}
			switch relayFormat {
			case types.RelayFormatOpenAIRealtime:
				helper.WssError(c, ws, clientErr.ToOpenAIError(upstreamURLs...))
			case types.RelayFormatClaude:
				c.JSON(clientErr.StatusCode, gin.H{
					"type":  "error",
					"error": clientErr.ToClaudeError(upstreamURLs...),
				})
			default:
				c.JSON(clientErr.StatusCode, gin.H{
					"error": clientErr.ToOpenAIError(upstreamURLs...),
				})
			}
		}
	}()

	// Ingress takes the request plugin plan and may patch the stored body
	// before it is parsed. A Realtime session runs its instances on its
	// events instead.
	var ingressSteps []relaycommon.RequestPluginStep
	if relayFormat == types.RelayFormatOpenAIRealtime {
		requestplugin.StartRealtime(c)
	} else if ingressSteps, ingressRecord, newAPIError = requestplugin.Ingress(c, relayFormat); newAPIError != nil {
		// The request reached no channel; its error log shows what the
		// plugins did.
		ingress := &relaycommon.RelayInfo{}
		ingress.SetRequestPluginIngress(ingressSteps, ingressRecord)
		service.RecordRelayErrorLog(c, 0, newAPIError, ingress)
		return
	}

	validationStarted := time.Now()
	request, err := helper.GetAndValidateRequest(c, relayFormat)
	stages := service.RelayStagesFor(c)
	stages.Since("validation", validationStarted)
	if err != nil {
		// Map "request body too large" to 413 so clients can handle it correctly
		if common.IsRequestBodyTooLargeError(err) || errors.Is(err, common.ErrRequestBodyTooLarge) {
			newAPIError = types.NewErrorWithStatusCode(err, types.ErrorCodeReadRequestBodyFailed, http.StatusRequestEntityTooLarge, types.ErrOptionWithSkipRetry())
		} else {
			newAPIError = types.NewError(err, types.ErrorCodeInvalidRequest, types.ErrOptionWithStatusCode(http.StatusBadRequest), types.ErrOptionWithSkipRetry())
		}
		return
	}

	relayInfo, err = relaycommon.GenRelayInfo(c, relayFormat, request, ws)
	if err != nil {
		newAPIError = types.NewError(err, types.ErrorCodeGenRelayInfoFailed)
		return
	}
	relayInfo.SetRequestPluginIngress(ingressSteps, ingressRecord)
	if relayInfo.RelayMode == relayconstant.RelayModeImagesGenerations {
		if _, enabled := ratio_setting.GetImageRatio(relayInfo.OriginModelName); !enabled {
			newAPIError = types.NewErrorWithStatusCode(
				errors.New("image generation is currently not supported"),
				types.ErrorCodeInvalidRequest,
				http.StatusOK,
				types.ErrOptionWithSkipRetry(),
			)
			return
		}
	}

	defer func() {
		recovered := recover()
		resultErr := newAPIError
		if recovered != nil {
			resultErr = types.NewError(fmt.Errorf("relay panic: %v", recovered), types.ErrorCodeBadResponse)
		}
		if relayFormat != types.RelayFormatOpenAIRealtime {
			stages.Finish(c, relayInfo, resultErr)
			perfmetrics.RecordRelayResult(c.Request.Context(), relayInfo, resultErr)
		}
		if recovered != nil {
			panic(recovered)
		}
	}()

	if handled, localErr := tryChannelSmallInputResponse(c, relayInfo, common.GetContextKeyInt(c, constant.ContextKeyChannelId)); handled || localErr != nil {
		newAPIError = localErr
		return
	}
	generalSettings := operation_setting.GetGeneralSetting()
	if relayFormat == types.RelayFormatClaude && relayInfo.IsStream && generalSettings.PingIntervalEnabled {
		stopKeepAlive := helper.StartStreamKeepAlive(c, time.Duration(generalSettings.PingIntervalSeconds)*time.Second)
		defer stopKeepAlive()
	}

	if newAPIError = relay.PrepareRequestBilling(c, relayInfo); newAPIError != nil {
		return
	}
	defer func() {
		newAPIError = relay.RefundFailedRequestBilling(c, relayInfo, newAPIError)
	}()

	tokens := relayInfo.GetEstimatePromptTokens()
	meta := fastTokenCountMetaForPricing(request)
	retryParam := &service.RetryParam{
		Ctx:              c,
		TokenGroup:       relayInfo.TokenGroup,
		ModelName:        relayInfo.OriginModelName,
		RequestPath:      common.NormalizeRelayPath(c.Request.URL.Path),
		Retry:            common.GetPointer(0),
		SelectionOptions: service.ChannelSelectionOptionsForRequest(c, tokens),
	}
	relayInfo.RetryIndex = 0
	relayInfo.LastError = nil
	retryRouting := newRelayRetryRouting()
	fastFailureRetryBudget := &relayFastFailureRetryBudget{ctx: c}
	relayInfo.RetryEmptyResponse = model.CurrentRequestPolicy().RetryZeroOutputEnabled &&
		(relayFormat == types.RelayFormatOpenAI || relayFormat == types.RelayFormatOpenAIResponses)
	var emptyResponse *relayEmptyResponse
	attemptIndex := 0
	finalRetryLogPending := false
	finalRetryAttemptDuration := time.Duration(0)
	var finalRetryChannelError *types.ChannelError
	attemptState, err := relaycommon.NewRelayAttemptState(c, relayInfo)
	if err != nil {
		newAPIError = types.NewError(
			fmt.Errorf("创建重试请求快照失败: %w", err),
			types.ErrorCodeInvalidRequest,
			types.ErrOptionWithSkipRetry(),
		)
		return
	}

	for retryParam.GetRetry() <= common.RetryTimes {
		if blocked := service.TokenAutoDisableError(c.Request.Context()); blocked != nil {
			emptyResponse.finalize()
			newAPIError = blocked
			return
		}
		if attemptIndex > 0 {
			err = attemptState.Reset(c, relayInfo)
		}
		if err != nil {
			newAPIError = types.NewError(
				fmt.Errorf("恢复重试请求快照失败: %w", err),
				types.ErrorCodeInvalidRequest,
				types.ErrOptionWithSkipRetry(),
			)
			break
		}
		relayInfo.StreamStatus = nil
		relayInfo.CompleteEmptyResponse = nil
		relayInfo.PerformanceBusinessRejection = false
		relayInfo.PerformanceOutputTokens = 0
		common.SetContextKey(c, service.UpstreamErrorDiagnosticContextKey, nil)
		relayInfo.RetryIndex = attemptIndex
		channel, channelErr := getChannel(c, relayInfo, retryParam, retryRouting)
		ordinaryRetryable := relayInfo.LastError != nil && shouldRetry(
			c, relayInfo.LastError, common.RetryTimes-retryParam.GetRetry(),
		)
		if unavailable, retryAllowed := resolveUnavailableSameChannelRetry(
			retryRouting, retryParam, fastFailureRetryBudget, ordinaryRetryable,
		); unavailable {
			if !retryAllowed {
				newAPIError = relayInfo.LastError
				break
			}
			channel, channelErr = getChannel(c, relayInfo, retryParam, retryRouting)
		}
		if channelErr != nil {
			if retryRouting.candidatesExhausted() && relayInfo.LastError != nil {
				newAPIError = relayInfo.LastError
				break
			}
			// No upstream attempt was made for this terminal error. Do not
			// reuse the previous retry's channel/duration in a final summary.
			finalRetryLogPending = false
			finalRetryChannelError = nil
			logger.LogError(c, channelErr.Error())
			newAPIError = channelErr
			break
		}
		bodyStorage, bodyErr := common.GetBodyStorage(c)
		if bodyErr != nil {
			finalRetryLogPending = false
			finalRetryChannelError = nil
			// Ensure consistent 413 for oversized bodies even when error occurs later (e.g., retry path)
			if common.IsRequestBodyTooLargeError(bodyErr) || errors.Is(bodyErr, common.ErrRequestBodyTooLarge) {
				newAPIError = types.NewErrorWithStatusCode(bodyErr, types.ErrorCodeReadRequestBodyFailed, http.StatusRequestEntityTooLarge, types.ErrOptionWithSkipRetry())
			} else {
				newAPIError = types.NewErrorWithStatusCode(bodyErr, types.ErrorCodeReadRequestBodyFailed, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
			}
			break
		}
		allowAlternative := !retryRouting.pinnedRetry() || ordinaryRetryable
		channel, concurrencyLease, concurrencyErr := acquireRelayChannelConcurrency(c, relayInfo, retryParam, retryRouting, channel, allowAlternative)
		if c.GetBool(service.ChannelLocalResponseContextKey) {
			emptyResponse.finalize()
			newAPIError = nil
			relayInfo.LastError = nil
			return
		}
		if concurrencyErr != nil {
			if retryRouting.pinnedRetry() && concurrencyErr.StatusCode == http.StatusTooManyRequests {
				newAPIError = relayInfo.LastError
				break
			}
			finalRetryLogPending = false
			finalRetryChannelError = nil
			newAPIError = concurrencyErr
			if emptyResponse != nil && concurrencyErr.StatusCode == http.StatusTooManyRequests {
				newAPIError = relayInfo.LastError
			}
			break
		}
		if billingErr := prepareRelayBillingForSelectedGroup(c, relayInfo, tokens, meta); billingErr != nil {
			addUsedChannel(c, channel.Id)
			concurrencyLease.Release()
			finalRetryLogPending = false
			finalRetryChannelError = nil
			newAPIError = billingErr
			break
		}
		if retryRouting.slowRetryExpired(c) {
			concurrencyLease.Release()
			if !fastFailureRetryBudget.useOrdinaryRetry(retryParam, ordinaryRetryable && c.Request.Context().Err() == nil) {
				newAPIError = relayInfo.LastError
				break
			}
			retryRouting.exclude(channel.Id)
			continue
		}
		addUsedChannel(c, channel.Id)
		c.Request.Body = io.NopCloser(bodyStorage)
		emptyResponse.finalize()
		emptyResponse = nil

		// The request plugins' reply checks read the answer this attempt
		// writes; without a reply instance nothing changes.
		service.BeginChannelDailyCostAttempt(c, channel.Id)
		attemptStartedAt := fastFailureRetryBudget.beginAttempt()
		service.BeginChannelMonitorPerformanceAttempt(c, attemptStartedAt)
		service.SetTokenProtectionChannel(c.Request.Context(), channel.Id)
		stages.BeginAttempt(attemptStartedAt)
		newAPIError = relayWithChannelConcurrency(c, relayInfo, relayFormat, concurrencyLease)
		attemptDuration := relayAttemptElapsed(attemptStartedAt)
		deferredEmpty := relayInfo.CompleteEmptyResponse != nil
		if !deferredEmpty {
			service.FinalizeChannelDailyCostAttempt(c, channel.Id, false)
		}
		if blocked := service.TokenAutoDisableError(c.Request.Context()); blocked != nil {
			if deferredEmpty {
				service.FinalizeChannelDailyCostAttempt(c, channel.Id, false)
			}
			newAPIError = blocked
			return
		}

		if newAPIError == nil {
			service.MarkRequestPolicySuccess(c, relayInfo.StreamStatus)
			relayInfo.LastError = nil
			return
		}

		newAPIError = service.NormalizeViolationFeeError(newAPIError)
		relayInfo.LastError = newAPIError

		responseStarted := relayAttemptResponseStarted(c, relayInfo, relayFormat)
		retryDecision, retryDelay := fastFailureRetryBudget.decide(
			relayRetryGroup(c, retryParam.TokenGroup),
			retryParam.ModelName,
			channel.Id,
			attemptDuration,
			!responseStarted && isFastFailureSameChannelRetryable(c, newAPIError),
			!responseStarted && shouldRetry(c, newAPIError, common.RetryTimes-retryParam.GetRetry()),
			sameChannelRetryStatus(c, newAPIError.StatusCode, !deferredEmpty && relayFormat != types.RelayFormatOpenAIRealtime),
		)
		if deferredEmpty && retryDecision == relayRetryNone {
			newAPIError = completeRelayEmptyResponse(c, relayInfo, relayFormat, channel.Id)
			relayInfo.LastError = newAPIError
			if newAPIError == nil {
				return
			}
		}
		shouldRetry := retryDecision != relayRetryNone
		decision := service.DecideRelayRetry(c, newAPIError, common.RetryTimes-retryParam.GetRetry())
		if shouldRetry {
			retryParam.IsRetry = true
		}
		switch retryDecision {
		case relayRetryFastFailureSameChannel, relayRetrySlowFailureSameChannel:
			retryRouting.retrySameChannel(channel, relayRetryGroup(c, retryParam.TokenGroup))
			retryRouting.slowRetryDeadline = fastFailureRetryBudget.slowRetryDeadline
			if newAPIError.StatusCode == http.StatusTooManyRequests {
				retryRouting.keepRateLimitedCredential(c)
			}
		case relayRetryOrdinary:
			retryParam.IncreaseRetry()
			retryRouting.exclude(channel.Id)
		}
		if shouldRetry {
			decision.Action = "retry"
			if retryDecision == relayRetrySlowFailureSameChannel {
				decision.Reason, decision.Source = "慢失败原渠道重试", "system"
			} else if types.IsModelCapacityError(newAPIError) {
				decision.Reason, decision.Source = "模型容量不足", "system"
			} else if retryDecision == relayRetryFastFailureSameChannel {
				decision.Reason, decision.Source = "retry_status_matched", "system"
				if newAPIError.StatusCode == http.StatusTooManyRequests {
					decision.Reason = "429 原渠道原 Key 重试"
				}
			}
		} else {
			if decision.Action == "retry" {
				decision.Reason, decision.Source = "non_retryable_error", "system"
			}
			decision.Action = "stop"
		}
		service.RecordPolicyFailure(c, channel.Id, newAPIError, decision)
		channelError := newRelayChannelError(c, channel)
		processRelayAttemptError(
			c, *channelError, newAPIError, retryDecision, attemptIndex > 0, &attemptDuration, false, relayInfo,
		)
		finalRetryLogPending = shouldRetry
		if shouldRetry {
			finalRetryAttemptDuration = attemptDuration
			finalRetryChannelError = channelError
			if deferredEmpty {
				emptyResponse = &relayEmptyResponse{
					info: *relayInfo, context: c.Copy(), headers: c.Writer.Header().Clone(), channelID: channel.Id,
					responseIncomplete: service.RequestPolicy(c).ResponseIncomplete,
				}
			}
		} else {
			finalRetryChannelError = nil
		}

		if !shouldRetry {
			break
		}
		if retryDecision != relayRetryOrdinary && !fastFailureRetryBudget.waitForSameChannelRetry(c.Request.Context(), retryDelay) {
			break
		}
		attemptIndex++
	}
	if emptyResponse != nil && newAPIError == emptyResponse.info.LastError &&
		!relayAttemptResponseStarted(c, relayInfo, relayFormat) && c.Request.Context().Err() == nil {
		emptyResponse.restore(c, relayInfo)
		newAPIError = completeRelayEmptyResponse(c, relayInfo, relayFormat, emptyResponse.channelID)
		relayInfo.LastError = newAPIError
		finalRetryLogPending = false
	} else {
		emptyResponse.finalize()
	}
	if newAPIError != nil && finalRetryLogPending && finalRetryChannelError != nil {
		processChannelErrorWithTiming(c, *finalRetryChannelError,
			newAPIError, false, false, &finalRetryAttemptDuration, true, relayInfo)
	}

	useChannel := c.GetStringSlice("use_channel")
	if len(useChannel) > 1 {
		retryLogStr := common.LogText("retry: %s", strings.Trim(strings.Join(strings.Fields(fmt.Sprint(useChannel)), "->"), "[]"))
		logger.LogInfo(c, retryLogStr)
	}
}

// CountClaudeTokens implements Anthropic's token-counting utility endpoint.
// It deliberately skips upstream generation and billing; callers use this
// endpoint to size prompts before creating a Message.
func CountClaudeTokens(c *gin.Context) {
	request, err := helper.GetAndValidateClaudeRequest(c)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"type": "error",
			"error": gin.H{
				"type":    "invalid_request_error",
				"message": common.MessageWithRequestId(common.PublicError(err).Error(), c.GetString(common.RequestIdKey)),
			},
		})
		return
	}

	info := relaycommon.GenRelayInfoClaude(c, request)
	inputTokens, err := service.CountRequestToken(c, request.GetTokenCountMeta(), info)
	if err != nil {
		statusCode := http.StatusInternalServerError
		errType := "api_error"
		if service.IsMediaInputError(err) {
			statusCode = http.StatusBadRequest
			errType = "invalid_request_error"
		}
		c.JSON(statusCode, gin.H{
			"type": "error",
			"error": gin.H{
				"type":    errType,
				"message": common.MessageWithRequestId(common.PublicError(err).Error(), c.GetString(common.RequestIdKey)),
			},
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{"input_tokens": inputTokens})
}

var upgrader = websocket.Upgrader{
	Subprotocols: []string{"realtime", "responses"}, // WS 握手支持的协议，如果有使用 Sec-WebSocket-Protocol，则必须在此声明对应的 Protocol
	CheckOrigin: func(r *http.Request) bool {
		return true // 允许跨域
	},
}

func addUsedChannel(c *gin.Context, channelId int) {
	useChannel := c.GetStringSlice("use_channel")
	useChannel = append(useChannel, fmt.Sprintf("%d", channelId))
	c.Set("use_channel", useChannel)
}

func fastTokenCountMetaForPricing(request dto.Request) *types.TokenCountMeta {
	if request == nil {
		return &types.TokenCountMeta{}
	}
	meta := &types.TokenCountMeta{
		TokenType: types.TokenTypeTokenizer,
	}
	switch r := request.(type) {
	case *dto.GeneralOpenAIRequest:
		maxCompletionTokens := lo.FromPtrOr(r.MaxCompletionTokens, uint(0))
		maxTokens := lo.FromPtrOr(r.MaxTokens, uint(0))
		if maxCompletionTokens > maxTokens {
			meta.MaxTokens = int(maxCompletionTokens)
		} else {
			meta.MaxTokens = int(maxTokens)
		}
	case *dto.OpenAIResponsesRequest:
		meta.MaxTokens = int(lo.FromPtrOr(r.MaxOutputTokens, uint(0)))
	case *dto.ClaudeRequest:
		meta.MaxTokens = int(lo.FromPtr(r.MaxTokens))
	case *dto.ImageRequest:
		// Pricing for image requests depends on ImagePriceRatio; safe to compute even when CountToken is disabled.
		return r.GetTokenCountMeta()
	default:
		// Best-effort: leave CombineText empty to avoid large allocations.
	}
	return meta
}

func getChannel(c *gin.Context, info *relaycommon.RelayInfo, retryParam *service.RetryParam, retryRoutings ...*relayRetryRouting) (*model.Channel, *types.NewAPIError) {
	if info == nil || retryParam == nil {
		return nil, types.NewError(
			errors.New("重试渠道参数无效"),
			types.ErrorCodeGetChannelFailed,
			types.ErrOptionWithSkipRetry(),
		)
	}
	if info.ChannelMeta == nil && (retryParam == nil || !retryParam.IsRetry) {
		autoBan := c.GetBool("auto_ban")
		autoBanInt := 1
		if !autoBan {
			autoBanInt = 0
		}
		channel := &model.Channel{
			Id:      c.GetInt("channel_id"),
			Type:    c.GetInt("channel_type"),
			Name:    c.GetString("channel_name"),
			AutoBan: &autoBanInt,
		}
		service.RequestPolicy(c).BeginAttempt(channel, info.UsingGroup)
		return channel, nil
	}
	var retryRouting *relayRetryRouting
	if len(retryRoutings) > 0 {
		retryRouting = retryRoutings[len(retryRoutings)-1]
	}
	if retryRouting == nil {
		retryRouting = newRelayRetryRouting()
	}
	modelName := info.OriginModelName
	if retryParam != nil && retryParam.ModelName != "" {
		modelName = retryParam.ModelName
	}
	setupFailedChannels := make(map[int]struct{})
	var lastSetupError *types.NewAPIError
	for {
		channel, selectGroup, err := retryRouting.selectChannel(retryParam)
		if retryParam.TokenGroup == "auto" && channel != nil && selectGroup != "" {
			common.SetContextKey(c, constant.ContextKeyAutoGroup, selectGroup)
		}
		if err != nil {
			return nil, types.NewError(fmt.Errorf("获取分组 %s 下模型 %s 的可用渠道失败（retry）: %s", selectGroup, modelName, err.Error()), types.ErrorCodeGetChannelFailed, types.ErrOptionWithSkipRetry())
		}
		if channel == nil {
			if lastSetupError != nil {
				return nil, lastSetupError
			}
			return nil, types.NewError(fmt.Errorf("分组 %s 下模型 %s 的可用渠道不存在（retry）", selectGroup, modelName), types.ErrorCodeGetChannelFailed, types.ErrOptionWithSkipRetry())
		}
		if _, repeated := setupFailedChannels[channel.Id]; repeated {
			return nil, lastSetupError
		}

		info.PriceData.GroupRatioInfo = helper.HandleGroupRatio(c, info)
		service.RequestPolicy(c).BeginAttempt(channel, selectGroup)
		setupErr := retryRouting.setupContext(c, channel, modelName)
		if setupErr == nil {
			return channel, nil
		}
		if !types.IsChannelError(setupErr) || types.IsSkipRetryError(setupErr) {
			return channel, setupErr
		}
		setupFailedChannels[channel.Id] = struct{}{}
		lastSetupError = setupErr
		retryRouting.exclude(channel.Id)
		if retryRouting.pinnedRetry() {
			retryRouting.sameChannelRetryUnavailable = true
			return nil, setupErr
		}
	}
}

func shouldRetry(c *gin.Context, openaiErr *types.NewAPIError, retryTimes int) bool {
	if c != nil && c.Request != nil && c.Request.Context().Err() != nil {
		return false
	}
	if openaiErr == nil {
		return false
	}
	if types.IsClientGoneError(openaiErr) {
		return false
	}
	if service.ShouldSkipRetryAfterChannelAffinityFailure(c) {
		return false
	}
	if types.IsSkipRetryError(openaiErr) {
		return false
	}
	if retryTimes <= 0 {
		return false
	}
	if _, ok := c.Get("specific_channel_id"); ok {
		return false
	}
	if service.GetChannelConstraints(c).SuppressesRetry() {
		return false
	}
	if service.ShouldExcludeErrorFromRetry(openaiErr.ErrorWithStatusCode()) {
		return false
	}
	if types.IsChannelError(openaiErr) {
		return true
	}
	if types.IsModelCapacityError(openaiErr) {
		if operation_setting.IsAlwaysSkipRetryCode(openaiErr.GetErrorCode()) {
			return false
		}
		return true
	}
	code := openaiErr.StatusCode
	if code >= 200 && code < 300 {
		return false
	}
	if code < 100 || code > 599 {
		return true
	}
	if operation_setting.IsAlwaysSkipRetryCode(openaiErr.GetErrorCode()) {
		return false
	}
	return service.ShouldIncludeErrorInRetry(openaiErr.ErrorWithStatusCode()) || operation_setting.ShouldRetryByStatusCode(code)
}

func processChannelErrorWithRetry(c *gin.Context, channelError types.ChannelError, err *types.NewAPIError, isRetryAttempt bool) {
	processChannelErrorWithTiming(c, channelError, err, isRetryAttempt, false, nil, false)
}

func recordRelayChannelErrorLog(
	c *gin.Context,
	channelError types.ChannelError,
	err *types.NewAPIError,
	isRetryAttempt bool,
	attemptDuration *time.Duration,
	finalRetrySummary bool,
	relayInfos ...*relaycommon.RelayInfo,
) {
	if c == nil || err == nil || !constant.ErrorLogEnabled || !types.IsRecordErrorLog(err) {
		return
	}
	if isChannelTestContext(c) && !service.WasChannelDailyCostRequestDispatched(c) {
		return
	}
	if isChannelTestContext(c) && (finalRetrySummary || err.GetErrorCode() == types.ErrorCodeChannelResponseTimeExceeded) {
		return
	}
	userId := c.GetInt("id")
	tokenName := c.GetString("token_name")
	modelName := c.GetString("original_model")
	tokenId := c.GetInt("token_id")
	usingGroup := common.GetContextKeyString(c, constant.ContextKeyUsingGroup)
	if usingGroup == "" {
		usingGroup = c.GetString("group")
	}
	if autoGroup := common.GetContextKeyString(c, constant.ContextKeyAutoGroup); autoGroup != "" {
		usingGroup = autoGroup
	}
	channelId := channelError.ChannelId
	other := make(map[string]interface{})
	if c.Request != nil && c.Request.URL != nil {
		other["request_path"] = c.Request.URL.Path
	}
	other["error_type"] = err.GetErrorType()
	other["error_code"] = err.GetErrorCode()
	other["status_code"] = err.StatusCode
	other["channel_id"] = channelId
	other["channel_name"] = channelError.ChannelName
	other["channel_type"] = channelError.ChannelType
	userVisibleMessage, hasUserVisibleMessage := resolveRelayUserVisibleErrorMessage(
		c,
		err.Error(),
		string(err.GetErrorCode()),
		err.StatusCode,
	)
	if hasUserVisibleMessage {
		other["user_visible_error_message"] = userVisibleMessage
	}
	isGroupProbe := c.Request != nil && isChannelGroupMonitorTest(c.Request.Context())
	if isChannelTestContext(c) && !isGroupProbe {
		switch {
		case c.GetBool(model.ChannelMonitorSmartScheduleProbeLogKey):
			other[model.ChannelMonitorSmartScheduleProbeLogKey] = true
		case c.GetBool(model.ChannelMonitorStatusProbeLogKey):
			other[model.ChannelMonitorStatusProbeLogKey] = true
		default:
			other[model.ChannelMonitorChannelTestLogKey] = true
		}
	}
	if isGroupProbe {
		appendChannelGroupMonitorAttemptLogInfoFromContext(c, other, channelGroupMonitorAttemptResultFromContext(c.Request.Context()))
	}
	if attemptDuration != nil {
		attemptDurationMs := attemptDuration.Milliseconds()
		if attemptDurationMs < 0 {
			attemptDurationMs = 0
		}
		other["channel_monitor_attempt_duration_ms"] = attemptDurationMs
	}
	if finalRetrySummary {
		other["channel_monitor_final_retry_summary"] = true
	}
	adminInfo := make(map[string]interface{})
	adminInfo["use_channel"] = c.GetStringSlice("use_channel")
	isMultiKey := channelError.IsMultiKey
	if isMultiKey {
		adminInfo["is_multi_key"] = true
		adminInfo["multi_key_index"] = common.GetContextKeyInt(c, constant.ContextKeyChannelMultiKeyIndex)
	}

	if diagnostic, ok := common.GetContextKeyType[service.UpstreamErrorDiagnostic](c, service.UpstreamErrorDiagnosticContextKey); ok {
		adminInfo["upstream_error"] = diagnostic
	}
	other["admin_info"] = adminInfo
	typedOther := model.LogOtherFromLegacyMap(other)
	service.AppendChannelAffinityAdminInfo(c, typedOther)
	var relayInfo *relaycommon.RelayInfo
	if len(relayInfos) > 0 {
		relayInfo = relayInfos[0]
	}
	service.AppendRelayLogAdminInfo(c, relayInfo, typedOther)
	service.AppendResponseModelLogInfo(relayInfo, typedOther)
	service.AppendTaskPluginContextAuditInfo(c, typedOther)
	service.AppendRequestPluginRecord(relayInfo, typedOther)
	startTime := common.GetContextKeyTime(c, constant.ContextKeyRequestStartTime)
	if startTime.IsZero() {
		startTime = time.Now()
	}
	useTimeSeconds := int(time.Since(startTime).Seconds())
	model.RecordErrorLog(c, userId, channelId, modelName, tokenName, err.MaskSensitiveErrorWithStatusCode(), tokenId, useTimeSeconds, common.GetContextKeyBool(c, constant.ContextKeyIsStream), usingGroup, typedOther, isRetryAttempt)
}

func processRelayAttemptError(
	c *gin.Context,
	channelError types.ChannelError,
	err *types.NewAPIError,
	retryDecision relayRetryDecision,
	monitorRetryAttempt bool,
	attemptDuration *time.Duration,
	finalRetrySummary bool,
	relayInfos ...*relaycommon.RelayInfo,
) {
	if c != nil && c.Request != nil && service.TokenAutoDisableFromContext(c.Request.Context()) != nil {
		return
	}
	willRetry := retryDecision != relayRetryNone
	if !isChannelTestContext(c) {
		// Keep every attempt observable. Only a 429 with no in-place retry
		// left can start cooldown, even if an ordinary retry follows.
		retryingRateLimit := err.StatusCode == http.StatusTooManyRequests && retryDecision == relayRetryFastFailureSameChannel
		service.EmitChannelMonitorFailureEvent(
			c,
			channelError.ChannelId,
			c.GetString("original_model"),
			err,
			monitorRetryAttempt,
			finalRetrySummary || !willRetry,
			finalRetrySummary,
			service.WasChannelDailyCostRequestDispatched(c),
			!finalRetrySummary && !retryingRateLimit,
			attemptDuration,
		)
	}

	if !finalRetrySummary {
		logger.LogError(c, fmt.Sprintf("channel error (channel #%d, status code: %d): %s", channelError.ChannelId, err.StatusCode, common.LocalLogPreview(err.Error())))
		// 不要使用context获取渠道信息，异步处理时可能会出现渠道信息不一致的情况
		// do not use context to get channel info, there may be inconsistent channel info when processing asynchronously
		if service.ShouldDisableChannel(err) && channelError.AutoBan {
			gopool.Go(func() {
				service.DisableChannel(channelError, err.ErrorWithStatusCode())
			})
		}
	}

	recordRelayChannelErrorLog(c, channelError, err, willRetry, attemptDuration, finalRetrySummary, relayInfos...)
}

func RelayMidjourney(c *gin.Context) {
	var relayInfo *relaycommon.RelayInfo
	policy := service.RequestPolicy(c)
	defer func() {
		if policy.Attempts > 0 && !policy.Successful {
			service.RecordRequestPolicyTermination(c, types.NewErrorWithStatusCode(errors.New("Midjourney submission failed"), types.ErrorCodeBadResponseStatusCode, http.StatusBadGateway, types.ErrOptionWithSkipRetry()))
		}
	}()
	var reportErr *types.NewAPIError
	// Registered first so that it runs last: the request plugins' report
	// hooks receive a submission once the client has the response.
	defer func() {
		requestplugin.Report(c, types.RelayFormatMjProxy, relayInfo, nil, reportErr)
	}()
	relayInfo, err := relaycommon.GenRelayInfo(c, types.RelayFormatMjProxy, nil, nil)

	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"description": fmt.Sprintf("failed to generate relay info: %s", common.PublicError(err)),
			"type":        "upstream_error",
			"code":        4,
		})
		return
	}

	var mjErr *taskdto.MidjourneyResponse
	switch relayInfo.RelayMode {
	case relayconstant.RelayModeMidjourneyNotify:
		mjErr = relay.RelayMidjourneyNotify(c)
	case relayconstant.RelayModeMidjourneyTaskFetch, relayconstant.RelayModeMidjourneyTaskFetchByCondition:
		mjErr = relay.RelayMidjourneyTask(c, relayInfo.RelayMode)
	case relayconstant.RelayModeMidjourneyTaskImageSeed:
		mjErr = relay.RelayMidjourneyTaskImageSeed(c)
	default:
		if reportErr = midjourneyRequestPlugins(c, relayInfo); reportErr != nil {
			code := constant.MjRequestError
			if reportErr.StatusCode >= http.StatusInternalServerError {
				code = constant.MjErrorUnknown
			}
			c.JSON(reportErr.StatusCode, gin.H{
				"description": common.MessageWithRequestId(reportErr.Error(), c.GetString(common.RequestIdKey)),
				"type":        string(reportErr.GetErrorCode()),
				"code":        code,
			})
			return
		}
		if relayInfo.RelayMode == relayconstant.RelayModeSwapFace {
			mjErr = relay.RelaySwapFace(c, relayInfo)
		} else {
			mjErr = relay.RelayMidjourneySubmit(c, relayInfo)
		}
	}
	//err = relayMidjourneySubmit(c, relayMode)
	log.Println(mjErr)
	if mjErr != nil {
		policy.Successful = false
		statusCode := http.StatusBadRequest
		if mjErr.Code == 30 {
			mjErr.Result = i18n.T(c, i18n.MsgRelayGroupSaturated)
			statusCode = http.StatusTooManyRequests
		}
		originalDescription := fmt.Sprintf("%s %s", mjErr.Description, mjErr.Result)
		description := originalDescription
		if message, ok := resolveRelayUserVisibleErrorMessage(
			c,
			originalDescription,
			fmt.Sprintf("%d", mjErr.Code),
			statusCode,
		); ok {
			description = message
		}
		reportErr = types.NewErrorWithStatusCode(fmt.Errorf("%s %s", mjErr.Description, mjErr.Result), types.ErrorCodeBadResponseStatusCode, statusCode)
		c.JSON(statusCode, gin.H{
			"description": common.PublicErrorText(description),
			"type":        "upstream_error",
			"code":        mjErr.Code,
		})
		channelId := c.GetInt("channel_id")
		logger.LogError(c, common.LogText("relay error (channel #%d, status code %d): %s", channelId, statusCode, originalDescription))
	}
}

// midjourneyRequestPlugins runs the request plugins of a Midjourney
// submission on its client body before the body is read: the request's
// ingress, then the late ingress of its channel. A Midjourney submission
// has one attempt, so the late record stays with the request's. A stop is
// written to the error log.
func midjourneyRequestPlugins(c *gin.Context, relayInfo *relaycommon.RelayInfo) *types.NewAPIError {
	_, steps, record, apiErr := requestplugin.SubmitIngress(c, types.RelayFormatMjProxy, common.GetContextKeyString(c, constant.ContextKeyOriginalModel))
	relayInfo.SetRequestPluginIngress(steps, record)
	channelID := 0
	if apiErr == nil {
		relayInfo.InitChannelMeta(c)
		channelID = relayInfo.ChannelId
		_, apiErr = requestplugin.TaskAttempt(c, relayInfo)
		relayInfo.SetRequestPluginIngress(relayInfo.RequestPluginSteps, relayInfo.RequestPluginRecord)
	}
	if apiErr != nil {
		service.RecordRelayErrorLog(c, channelID, apiErr, relayInfo)
	}
	return apiErr
}

func RelayNotImplemented(c *gin.Context) {
	err := types.OpenAIError{
		Message: "API not implemented",
		Type:    "new_api_error",
		Param:   "",
		Code:    "api_not_implemented",
	}
	c.JSON(http.StatusNotImplemented, gin.H{
		"error": err,
	})
}

func RelayNotFound(c *gin.Context) {
	// The web fallback may already have applied static-asset cache headers.
	// A missing API or asset can appear after an upgrade; never cache its 404.
	c.Header("Cache-Control", "no-store, no-cache, must-revalidate, private, max-age=0")
	c.Header("Pragma", "no-cache")
	c.Header("Expires", "0")
	err := types.OpenAIError{
		Message: fmt.Sprintf("Invalid URL (%s %s)", c.Request.Method, c.Request.URL.Path),
		Type:    "invalid_request_error",
		Param:   "",
		Code:    "",
	}
	c.JSON(http.StatusNotFound, gin.H{
		"error": err,
	})
}

// RelayTaskPluginEndpoint keeps unclaimed shared-endpoint traffic on its
// existing handler while claimed requests enter the generation-pinned
// host-owned protocol bridge.
func RelayTaskPluginEndpoint(c *gin.Context, fallback gin.HandlerFunc) {
	pinnedValue, exists := c.Get(pluginruntime.ContextKeyPinnedEndpoint)
	if !exists {
		fallback(c)
		return
	}
	pinned, ok := pinnedValue.(pluginruntime.PinnedEndpoint)
	if !ok || pinned.Plugin == nil || pinned.Generation == nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": gin.H{
				"message": "Task protocol request failed",
				"type":    "new_api_error",
				"code":    "task_protocol_error",
			},
		})
		return
	}
	switch pinned.Protocol {
	case "openai_responses":
		serveTaskPluginProtocol(c, pinned, defaultPluginProtocolBridgeDeps())
	case pluginruntime.ProtocolOpenAIImage:
		serveTaskPluginImageProtocol(c, pinned, defaultPluginProtocolBridgeDeps())
	default:
		fallback(c)
	}
}

func RelayTaskFetch(c *gin.Context) {
	relayInfo, err := relaycommon.GenRelayInfo(c, types.RelayFormatTask, nil, nil)
	if err != nil {
		respondTaskError(c, &taskdto.TaskError{
			Code:       "gen_relay_info_failed",
			Message:    err.Error(),
			StatusCode: http.StatusInternalServerError,
		})
		return
	}
	if taskErr := relay.RelayTaskFetch(c, relayInfo.RelayMode); taskErr != nil {
		respondTaskError(c, taskErr)
	}
}

type taskSubmissionOutcome struct {
	Result    *relay.TaskSubmitResult
	Task      *model.Task
	RelayInfo *relaycommon.RelayInfo
}

func RelayTask(c *gin.Context) {
	var relayInfo *relaycommon.RelayInfo
	var taskErr *taskdto.TaskError
	// Registered first so that it runs last: the request plugins' report
	// hooks receive the submission once the client has the response.
	defer func() {
		requestplugin.Report(c, types.RelayFormatTask, relayInfo, nil, taskReportError(taskErr))
	}()
	relayInfo, err := relaycommon.GenRelayInfo(c, types.RelayFormatTask, nil, nil)
	if err != nil {
		respondTaskSubmissionError(c, &taskdto.TaskError{
			Code:       "gen_relay_info_failed",
			Message:    err.Error(),
			StatusCode: http.StatusInternalServerError,
		})
		return
	}
	if action := c.GetString("task_action"); action != "" {
		relayInfo.Action = action
	}

	if taskErr = relay.ResolveOriginTask(c, relayInfo); taskErr != nil {
		respondTaskSubmissionError(c, taskErr)
		return
	}
	if taskErr = relay.ApplyOriginTaskAffinity(c, relayInfo); taskErr != nil {
		respondTaskSubmissionError(c, taskErr)
		return
	}

	var outcome *taskSubmissionOutcome
	outcome, taskErr = executeTaskSubmission(c, relayInfo)
	if taskErr != nil {
		respondTaskSubmissionError(c, taskErr)
		return
	}
	presentTaskSubmission(c, outcome)
}

// taskReportError is the error a task submission's client received, as the
// request plugins' report record shows it; nil when it succeeded.
func taskReportError(taskErr *taskdto.TaskError) *types.NewAPIError {
	if taskErr == nil {
		return nil
	}
	err := taskErr.Error
	if err == nil {
		err = errors.New(taskErr.Message)
	}
	return types.NewErrorWithStatusCode(err, types.ErrorCode(taskErr.Code), taskErr.StatusCode)
}

// executeTaskSubmission owns the retry, billing, and persistence lifecycle.
// It deliberately performs no client response writes so JSON and protocol
// presenters share the same durable task barrier. Its cancellation semantics
// come from c.Request.Context: native task endpoints use the client context,
// while the Responses bridge supplies an independently bounded context.
func executeTaskSubmission(c *gin.Context, relayInfo *relaycommon.RelayInfo) (*taskSubmissionOutcome, *taskdto.TaskError) {
	return executeTaskSubmissionWith(c, relayInfo, relay.RelayTaskSubmit)
}

type taskSubmitAttempt func(*gin.Context, *relaycommon.RelayInfo) (*relay.TaskSubmitResult, *taskdto.TaskError)

func executeTaskSubmissionWith(
	c *gin.Context,
	relayInfo *relaycommon.RelayInfo,
	submit taskSubmitAttempt,
) (*taskSubmissionOutcome, *taskdto.TaskError) {
	policy := service.RequestPolicy(c)
	diagnostics := newTaskPluginSubmitDiagnostics(c)
	diagnostics.start(relayInfo)
	var result *relay.TaskSubmitResult
	var taskErr *taskdto.TaskError
	finalRetryLogPending := false
	finalRetryAttemptDuration := time.Duration(0)
	var finalRetryChannelError *types.ChannelError
	durable := false
	stage := "start"
	defer func() {
		// The client of a relayed event stream already holds the vendor's
		// work, so the submission is billed instead of refunded.
		if !durable && relayInfo.Billing != nil && !c.Writer.Written() {
			diagnostics.refund(stage)
			relayInfo.Billing.Refund(c)
		}
	}()
	stage = "before_attempt"
	if requestErr := c.Request.Context().Err(); requestErr != nil {
		diagnostics.cancelled("before_attempt", 0)
		return nil, service.TaskErrorWrapperLocal(requestErr, "request_cancelled", http.StatusRequestTimeout)
	}

	// The request plugins' ingress runs once, on the client body, before the
	// submission is validated, priced or reserved; a changed body is decoded
	// again.
	stage = "request_plugins"
	var format types.RelayFormat = types.RelayFormatTask
	if pinnedValue, exists := c.Get(pluginruntime.ContextKeyPinnedEndpoint); exists {
		if pinned, ok := pinnedValue.(pluginruntime.PinnedEndpoint); ok && (pinned.Protocol == string(types.RelayFormatOpenAIResponses) || pinned.Protocol == pluginruntime.ProtocolOpenAIImage) {
			format = types.RelayFormat(pinned.Protocol)
		}
	}
	ingressModel := relayInfo.OriginModelName
	if ingressModel == "" {
		ingressModel = common.GetContextKeyString(c, constant.ContextKeyOriginalModel)
	}
	changed, ingressSteps, ingressRecord, ingressErr := requestplugin.SubmitIngress(c, format, ingressModel)
	relayInfo.SetRequestPluginIngress(ingressSteps, ingressRecord)
	if ingressErr != nil {
		// The submission reached no channel and reserved nothing; its error
		// log shows what the plugins did.
		service.RecordRelayErrorLog(c, 0, ingressErr, relayInfo)
		taskErr = requestplugin.TaskError(ingressErr)
		diagnostics.failed(stage, "request_plugin", taskErr, false)
		return nil, taskErr
	}
	if changed {
		if taskErr = middleware.RefreshTaskPluginRequest(c); taskErr != nil {
			diagnostics.failed(stage, "request_decode", taskErr, false)
			return nil, taskErr
		}
	}

	retryParam := &service.RetryParam{
		Ctx:              c,
		TokenGroup:       relayInfo.TokenGroup,
		ModelName:        relayInfo.OriginModelName,
		RequestPath:      common.NormalizeRelayPath(c.Request.URL.Path),
		Retry:            common.GetPointer(0),
		SelectionOptions: service.ChannelSelectionOptionsForRequest(c, 0),
	}
	retryRouting := newRelayRetryRouting()
	fastFailureRetryBudget := &relayFastFailureRetryBudget{ctx: c}
	attemptIndex := 0
	successfulChannelID := 0
	attemptState, err := relaycommon.NewRelayAttemptState(c, relayInfo)
	if err != nil {
		taskErr = service.TaskErrorWrapperLocal(fmt.Errorf("创建重试请求快照失败: %w", err), "retry_state_failed", http.StatusInternalServerError)
		diagnostics.failed("retry_snapshot", "snapshot_error", taskErr, false)
		return nil, taskErr
	}

	for retryParam.GetRetry() <= common.RetryTimes {
		stage = "select_channel"
		if requestErr := c.Request.Context().Err(); requestErr != nil {
			diagnostics.cancelled("before_attempt", attemptIndex+1)
			taskErr = service.TaskErrorWrapperLocal(requestErr, "request_cancelled", http.StatusRequestTimeout)
			break
		}
		if attemptIndex > 0 {
			err = attemptState.Reset(c, relayInfo)
		}
		if err != nil {
			taskErr = service.TaskErrorWrapperLocal(fmt.Errorf("恢复重试请求快照失败: %w", err), "retry_state_failed", http.StatusInternalServerError)
			break
		}
		common.SetContextKey(c, service.UpstreamErrorDiagnosticContextKey, nil)
		relayInfo.RetryIndex = attemptIndex
		var channel *model.Channel
		allowAlternative := true
		allowAdmissionFallback := false

		if lockedCh, ok := relayInfo.LockedChannel.(*model.Channel); ok && lockedCh != nil {
			if attemptIndex > 0 {
				lockedCh, taskErr = refreshLockedTaskChannel(relayInfo, lockedCh)
				if taskErr != nil {
					finalRetryLogPending = false
					finalRetryChannelError = nil
					break
				}
			}
			channel = lockedCh
			policy.BeginAttempt(channel, relayInfo.UsingGroup)
			allowAlternative = false
			if setupErr := middleware.SetupContextForRetry(c, channel, relayInfo.OriginModelName); setupErr != nil {
				finalRetryLogPending = false
				finalRetryChannelError = nil
				taskErr = service.TaskErrorWrapperLocal(setupErr.Err, "setup_locked_channel_failed", http.StatusInternalServerError)
				break
			}
		} else {
			var channelErr *types.NewAPIError
			channel, channelErr = getChannel(c, relayInfo, retryParam, retryRouting)
			ordinaryRetryable := taskErr != nil && shouldRetryTaskRelay(
				c, 0, taskErr, common.RetryTimes-retryParam.GetRetry(),
			)
			if unavailable, retryAllowed := resolveUnavailableSameChannelRetry(
				retryRouting, retryParam, fastFailureRetryBudget, ordinaryRetryable,
			); unavailable {
				if !retryAllowed {
					break
				}
				channel, channelErr = getChannel(c, relayInfo, retryParam, retryRouting)
			}
			if channelErr != nil {
				if retryRouting.candidatesExhausted() && taskErr != nil {
					break
				}
				finalRetryLogPending = false
				finalRetryChannelError = nil
				logger.LogError(c, channelErr.Error())
				taskErr = service.TaskErrorWrapperLocal(channelErr.Err, "get_channel_failed", channelErr.StatusCode)
				break
			}
			allowAdmissionFallback = !retryRouting.pinnedRetry() || ordinaryRetryable
		}
		diagnostics.attempt(attemptIndex+1, channel, relayInfo.LockedChannel != nil)

		bodyStorage, bodyErr := common.GetBodyStorage(c)
		if bodyErr != nil {
			finalRetryLogPending = false
			finalRetryChannelError = nil
			stage = "read_body"
			if common.IsRequestBodyTooLargeError(bodyErr) || errors.Is(bodyErr, common.ErrRequestBodyTooLarge) {
				taskErr = service.TaskErrorWrapperLocal(bodyErr, "read_request_body_failed", http.StatusRequestEntityTooLarge)
			} else {
				taskErr = service.TaskErrorWrapperLocal(bodyErr, "read_request_body_failed", http.StatusBadRequest)
			}
			break
		}
		channel, concurrencyLease, concurrencyErr := acquireRelayChannelConcurrency(c, relayInfo, retryParam, retryRouting, channel, allowAdmissionFallback)
		if concurrencyErr != nil {
			if retryRouting.pinnedRetry() && concurrencyErr.StatusCode == http.StatusTooManyRequests {
				break
			}
			finalRetryLogPending = false
			finalRetryChannelError = nil
			taskErr = service.TaskErrorWrapperLocal(concurrencyErr.Err, "channel_concurrency_limit", concurrencyErr.StatusCode)
			break
		}
		if retryRouting.slowRetryExpired(c) {
			concurrencyLease.Release()
			if !fastFailureRetryBudget.useOrdinaryRetry(retryParam, allowAdmissionFallback && c.Request.Context().Err() == nil) {
				break
			}
			retryRouting.exclude(channel.Id)
			continue
		}
		addUsedChannel(c, channel.Id)
		c.Request.Body = io.NopCloser(bodyStorage)

		service.BeginChannelDailyCostAttempt(c, channel.Id)
		attemptStartedAt := fastFailureRetryBudget.beginAttempt()
		service.BeginChannelMonitorPerformanceAttempt(c, attemptStartedAt)
		stage = "submit"
		service.SetTokenProtectionChannel(c.Request.Context(), channel.Id)
		result, taskErr = relayTaskWithChannelConcurrency(c, relayInfo, concurrencyLease, submit)
		attemptDuration := relayAttemptElapsed(attemptStartedAt)
		if retryParam.ModelName == "" && relayInfo.OriginModelName != "" {
			retryParam.ModelName = relayInfo.OriginModelName
		}
		if requestErr := c.Request.Context().Err(); requestErr != nil {
			diagnostics.cancelled("after_submit", attemptIndex+1)
			taskErr = service.TaskErrorWrapperLocal(requestErr, "request_cancelled", http.StatusRequestTimeout)
		}
		if taskErr == nil {
			successfulChannelID = channel.Id
			diagnostics.attemptSucceeded(attemptIndex+1, result)
			break
		}
		service.FinalizeChannelDailyCostAttempt(c, channel.Id, false)
		responseStarted := relayResponseStarted(c)
		retryModelName := retryParam.ModelName
		if retryModelName == "" {
			retryModelName = relayInfo.OriginModelName
		}
		taskAPIError := taskSubmissionAPIError(taskErr)
		retryDecision, retryDelay := fastFailureRetryBudget.decide(
			relayRetryGroup(c, retryParam.TokenGroup),
			retryModelName,
			channel.Id,
			attemptDuration,
			!responseStarted && !service.ShouldIncludeErrorInRetry(taskAPIError.ErrorWithStatusCode()) && shouldRetryTaskRelay(c, channel.Id, taskErr, 1),
			!responseStarted && shouldRetryTaskRelay(c, channel.Id, taskErr, common.RetryTimes-retryParam.GetRetry()),
			sameChannelRetryStatus(c, taskErr.StatusCode, allowAlternative),
		)
		shouldRetry := retryDecision != relayRetryNone
		if shouldRetry {
			retryParam.IsRetry = true
		}
		switch retryDecision {
		case relayRetryFastFailureSameChannel, relayRetrySlowFailureSameChannel:
			if allowAlternative {
				retryRouting.retrySameChannel(channel, relayRetryGroup(c, retryParam.TokenGroup))
				retryRouting.slowRetryDeadline = fastFailureRetryBudget.slowRetryDeadline
				if taskErr.StatusCode == http.StatusTooManyRequests {
					retryRouting.keepRateLimitedCredential(c)
				}
			}
		case relayRetryOrdinary:
			retryParam.IncreaseRetry()
			if allowAlternative {
				retryRouting.exclude(channel.Id)
			}
		}

		relayInfo.LastError = taskAPIError
		decision := decideTaskRetry(c, taskErr, common.RetryTimes-retryParam.GetRetry())
		if shouldRetry {
			decision.Action = "retry"
			if retryDecision == relayRetrySlowFailureSameChannel {
				decision.Reason, decision.Source = "慢失败原渠道重试", "system"
			} else if decision.Reason != service.RetryIncludeKeywordsReason {
				decision.Reason = "retry_status_matched"
				if allowAlternative && retryDecision == relayRetryFastFailureSameChannel && taskErr.StatusCode == http.StatusTooManyRequests {
					decision.Reason = "429 原渠道原 Key 重试"
				}
			}
		} else if decision.Action == "retry" {
			decision = service.PolicyDecision{Action: "stop", Reason: "non_retryable_error", Source: "system"}
		}
		service.RecordPolicyFailure(c, channel.Id, taskAPIError, decision)
		if !taskErr.LocalError {
			channelError := newRelayChannelError(c, channel)
			processRelayAttemptError(
				c, *channelError, taskAPIError, retryDecision,
				attemptIndex > 0, &attemptDuration, false, relayInfo,
			)
			finalRetryLogPending = shouldRetry
			if shouldRetry {
				finalRetryAttemptDuration = attemptDuration
				finalRetryChannelError = channelError
			} else {
				finalRetryChannelError = nil
			}
		} else {
			finalRetryLogPending = false
			finalRetryChannelError = nil

			if requestplugin.Stopped(taskErr) {
				service.RecordRelayErrorLog(c, channel.Id, taskReportError(taskErr), relayInfo)
			}
		}

		diagnostics.attemptFailed(attemptIndex+1, channel, taskErr, shouldRetry)
		if !shouldRetry {
			break
		}
		if retryDecision != relayRetryOrdinary && !fastFailureRetryBudget.waitForSameChannelRetry(c.Request.Context(), retryDelay) {
			break
		}
		attemptIndex++
	}
	if taskErr != nil && finalRetryLogPending && finalRetryChannelError != nil {
		processChannelErrorWithTiming(c, *finalRetryChannelError,
			taskSubmissionAPIError(taskErr),
			false, false, &finalRetryAttemptDuration, true, relayInfo)
	}

	useChannel := c.GetStringSlice("use_channel")
	if len(useChannel) > 1 {
		retryLogStr := common.LogText("retry: %s", strings.Trim(strings.Join(strings.Fields(fmt.Sprint(useChannel)), "->"), "[]"))
		logger.LogInfo(c, retryLogStr)
	}

	if taskErr != nil {
		diagnostics.failed(stage, "task_error", taskErr, false)
		return nil, taskErr
	}
	if result == nil {
		taskErr = service.TaskErrorWrapperLocal(errors.New("task submission returned no result"), "task_submit_failed", http.StatusInternalServerError)
		diagnostics.failed("submit", "missing_result", taskErr, false)
		return nil, taskErr
	}
	if requestErr := c.Request.Context().Err(); requestErr != nil {
		diagnostics.cancelled("before_reserve", retryParam.GetRetry()+1)
		return nil, service.TaskErrorWrapperLocal(requestErr, "request_cancelled", http.StatusRequestTimeout)
	}

	// Reserve any submit-time upward billing adjustment before persistence.
	// This keeps insertion failures fully refundable while ensuring settlement
	// after the barrier normally has a zero positive delta. A relayed event
	// stream is billed even when this reserve fails: settlement then charges
	// past the available quota, as it does for any usage above its reservation.
	if relayInfo.Billing != nil {
		stage = "reserve"
		diagnostics.reserve("reserve_start", result.Quota)
		if reserveErr := relayInfo.Billing.Reserve(result.Quota); reserveErr != nil {
			common.SysError(common.LogText("reserve adjusted task billing error: %s", reserveErr.Error()))
			if !c.Writer.Written() {
				taskErr = service.TaskErrorWrapperLocal(errors.New("insufficient quota for adjusted task cost"), string(types.ErrorCodeInsufficientUserQuota), http.StatusForbidden)
				diagnostics.failed("reserve", "insufficient_quota", taskErr, false)
				return nil, taskErr
			}
		} else {
			diagnostics.reserve("reserve_complete", result.Quota)
		}
	}
	if requestErr := c.Request.Context().Err(); requestErr != nil {
		diagnostics.cancelled("before_insert", retryParam.GetRetry()+1)
		return nil, service.TaskErrorWrapperLocal(requestErr, "request_cancelled", http.StatusRequestTimeout)
	}

	stage = "insert"
	task := model.InitTask(result.Platform, relayInfo)
	task.PrivateData.Execution = service.TaskExecutionSnapshotFromContext(c)
	task.PrivateData.UpstreamTaskID = result.UpstreamTaskID
	task.PrivateData.BillingSource = relayInfo.BillingSource
	task.PrivateData.SubscriptionId = relayInfo.SubscriptionId
	task.PrivateData.TokenId = relayInfo.TokenId
	task.PrivateData.NodeName = common.NodeName
	task.PrivateData.BillingContext = &model.TaskBillingContext{
		ModelPrice:      relayInfo.PriceData.ModelPrice,
		GroupRatio:      relayInfo.PriceData.GroupRatioInfo.GroupRatio,
		ModelRatio:      relayInfo.PriceData.ModelRatio,
		OtherRatios:     relayInfo.PriceData.OtherRatios(),
		OriginModelName: relayInfo.OriginModelName,
		PerCallBilling:  common.StringsContains(constant.TaskPricePatches, relayInfo.OriginModelName) || relayInfo.PriceData.UsePrice,
		TieredSnapshot:  relayInfo.TieredBillingSnapshot,
	}
	task.Quota = result.Quota
	task.Data = result.TaskData
	if len(result.PluginState) > 0 {
		task.PrivateData.PluginState = result.PluginState
	}
	// A request plugin instance that may report the task gets it once, at
	// its final state.
	task.PrivateData.RequestPlugins = requestplugin.TaskReport(c, relayInfo)
	task.Action = relayInfo.Action
	if immediate := result.Immediate; immediate != nil {
		task.Status = model.TaskStatus(immediate.Status)
		task.Progress = immediate.Progress
		if immediate.Status == model.TaskStatusSuccess || immediate.Status == model.TaskStatusFailure {
			task.FinishTime = time.Now().Unix()
		}
		if immediate.Status == model.TaskStatusFailure {
			task.FailReason = immediate.Reason
		}
		if immediate.Url != "" {
			task.PrivateData.ResultURL = immediate.Url
		} else if immediate.Status == model.TaskStatusSuccess {
			task.PrivateData.ResultURL = taskcommon.BuildProxyURL(task.TaskID)
		}
	}
	// The presenter reads the in-memory snapshot. Asynchronous tasks also
	// need it in storage for polling and retrieval.
	var insertOmits []string
	immediateTerminal := result.Immediate != nil && (result.Immediate.Status == model.TaskStatusSuccess || result.Immediate.Status == model.TaskStatusFailure)
	if pluginruntime.DiscardsImmediateResult(c) {
		if immediateTerminal {
			task.PrivateData.ResultDiscarded = true
			insertOmits = append(insertOmits, "data")
		} else if pinned, ok := common.GetContextKeyType[pluginruntime.PinnedRoute](c, pluginruntime.ContextKeyPinnedRoute); ok {
			logger.LogWarn(c, common.LogText("task plugin route %s %s declares retainResult: false but returned an asynchronous result; retaining task %s", pinned.Route.Method, pinned.Route.Path, task.TaskID))
		}
	}
	service.PrepareTaskChannelCost(c, task)
	diagnostics.insertStart(task)
	if insertErr := service.PersistTaskWithBilling(c, relayInfo, task, insertOmits...); insertErr != nil {
		common.SysError(common.LogText("insert task error: %s", insertErr.Error()))
		taskErr = service.TaskErrorWrapperLocal(errors.New("failed to persist task"), "task_insert_failed", http.StatusInternalServerError)
		diagnostics.failed("insert", "database_error", taskErr, false)
		// The client of a relayed event stream already holds the vendor's
		// work, so it is settled and logged without a task row.
		if c.Writer.Written() {
			if settleErr := service.SettleBilling(c, relayInfo, result.Quota); settleErr != nil {
				common.SysError(common.LogText("settle task billing error: %s", settleErr.Error()))
				return nil, taskErr
			}
			service.LogTaskConsumption(c, relayInfo, task)
		}
		return nil, taskErr
	}
	durable = true
	requestplugin.TaskCreated(c)
	if immediateTerminal {
		// Reported once settled, whatever the settlement did.
		defer requestplugin.ReportTask(task)
	}
	stage = "settle"
	diagnostics.durable(task)
	diagnostics.settleStart(task, result.Quota)

	if settleErr := service.SettleBilling(c, relayInfo, result.Quota); settleErr != nil {
		service.FinalizeChannelDailyCostAttempt(c, successfulChannelID, false)
		common.SysError(common.LogText("settle task billing error: %s", settleErr.Error()))
		taskErr = service.TaskErrorWrapperLocal(errors.New("failed to settle task billing"), "task_billing_settlement_failed", http.StatusInternalServerError)
		diagnostics.failed("settle", "billing_error", taskErr, true)
		return nil, taskErr
	}
	perfmetrics.RecordImmediateTaskResult(relayInfo, result.Immediate)
	if task.Status != model.TaskStatusFailure {
		service.MarkRequestPolicySuccess(c, nil)
	} else {
		policy.AddEvent(service.PolicyEvent{Decision: service.PolicyDecision{Action: "stop", Reason: "task_failed", Source: "upstream"}})
	}
	service.LogTaskConsumption(c, relayInfo, task)
	service.FinalizeChannelDailyCostAttempt(c, successfulChannelID, false)
	diagnostics.complete(task, result.Quota)

	return &taskSubmissionOutcome{Result: result, Task: task, RelayInfo: relayInfo}, nil
}

func presentTaskSubmission(c *gin.Context, outcome *taskSubmissionOutcome) {
	diagnostics := newTaskPluginSubmitDiagnostics(c)
	// A native route that relayed the vendor's event stream has answered.
	if c.Writer.Written() {
		diagnostics.present(outcome.Task, "native_stream")
		return
	}
	otherRatios := outcome.RelayInfo.PriceData.OtherRatios()
	if otherRatios == nil {
		otherRatios = map[string]float64{}
	}
	if ratiosJSON, err := common.Marshal(otherRatios); err == nil {
		c.Header("X-New-Api-Other-Ratios", string(ratiosJSON))
	}
	if pinnedValue, exists := c.Get(pluginruntime.ContextKeyPinnedRoute); exists {
		if pinned, ok := pinnedValue.(pluginruntime.PinnedRoute); ok && pinned.Plugin != nil && pinned.Route.Render != "" {
			view, err := service.BuildTaskPluginView(outcome.Task)
			requestValue, _ := c.Get(pluginruntime.ContextKeyRouteRequest)
			requestContext, _ := requestValue.(pluginruntime.RouteRequestContext)
			if err == nil {
				viewValue, valueErr := taskPluginProtocolJSONValue(view)
				if valueErr == nil {
					if body, callErr := pinned.Plugin.Engine.CallPath(c.Request.Context(), "native", []string{pinned.Route.Render}, requestContext.JSValue(), viewValue); callErr == nil {
						if replyErr := middleware.WriteNativeReply(c, http.StatusOK, body); replyErr == nil {
							diagnostics.present(outcome.Task, "native_presenter")
							return
						} else {
							logger.LogError(c, common.LogText("task plugin native submit presenter failed: %s", replyErr.Error()))
						}
					} else {
						logger.LogError(c, common.LogText("task plugin native submit presenter failed: %s", callErr.Error()))
					}
				} else {
					logger.LogError(c, common.LogText("encode task plugin native submit view failed: %s", valueErr.Error()))
				}
			} else {
				logger.LogError(c, common.LogText("build task plugin native submit view failed: %s", err.Error()))
			}
		}
	}
	if pinnedValue, exists := c.Get(pluginruntime.ContextKeyPinnedEndpoint); exists {
		if pinned, ok := pinnedValue.(pluginruntime.PinnedEndpoint); ok && pinned.Protocol == "openai_video" && pinned.Operation.Name == "create" {
			diagnostics.present(outcome.Task, "openai_video_create")
			c.JSON(http.StatusOK, outcome.Task.ToOpenAIVideo())
			return
		}
	}
	createdAt := outcome.Task.CreatedAt
	if createdAt == 0 {
		createdAt = outcome.Task.SubmitTime
	}
	diagnostics.present(outcome.Task, "host_fallback")
	c.JSON(http.StatusOK, map[string]any{
		"id":         outcome.Task.TaskID,
		"task_id":    outcome.Task.TaskID,
		"status":     "queued",
		"model":      outcome.RelayInfo.OriginModelName,
		"created_at": createdAt,
	})
}

func respondTaskSubmissionError(c *gin.Context, taskErr *taskdto.TaskError) {
	service.RecordRequestPolicyTermination(c, taskSubmissionAPIError(taskErr))
	newTaskPluginSubmitDiagnostics(c).presentError(taskErr)
	// The client of a relayed event stream already has the vendor's events,
	// including any error event; nothing can follow them.
	if c.Writer.Written() {
		return
	}
	responseErr := taskErr
	if taskErr != nil {
		if status := service.RetryExcludedErrorStatusCode(taskSubmissionAPIError(taskErr).ErrorWithStatusCode()); status != 0 {
			copy := *taskErr
			copy.StatusCode = status
			responseErr = &copy
		}
	}
	if middleware.RespondTaskPluginError(c, responseErr) {
		return
	}
	respondTaskError(c, taskErr)
}

// taskSubmissionAPIError 将任务提交错误适配为共享 Relay 错误类型。
// 若底层已携带 NewAPIError，直接保留其错误码、来源与重试/日志标记；
// 其余本机拒绝保留为 ErrorTypeNewAPIError，避免被误归因为上游响应；
// 传输层失败保留 ErrorCodeDoRequestFailed，其余上游失败走 ErrorCodeBadResponseStatusCode。
func taskSubmissionAPIError(taskErr *taskdto.TaskError) *types.NewAPIError {
	if taskErr == nil {
		return nil
	}
	if apiErr, ok := errors.AsType[*types.NewAPIError](taskErr.Error); ok && apiErr != nil {
		return apiErr
	}
	err := taskErr.Error
	if err == nil {
		err = errors.New(taskErr.Message)
	}
	if taskErr.LocalError {
		code := types.ErrorCode(taskErr.Code)
		if code == "" {
			code = types.ErrorCodeInvalidRequest
		}
		return types.NewErrorWithStatusCode(err, code, taskErr.StatusCode)
	}
	if taskErr.Code == string(types.ErrorCodeDoRequestFailed) {
		return types.NewErrorWithStatusCode(err, types.ErrorCodeDoRequestFailed, taskErr.StatusCode)
	}
	return types.NewOpenAIError(err, types.ErrorCodeBadResponseStatusCode, taskErr.StatusCode)
}

// respondTaskError 统一输出 Task 错误响应（含 429 限流提示改写）
func respondTaskError(c *gin.Context, taskErr *taskdto.TaskError) {
	if taskErr == nil || relayResponseStarted(c) {
		return
	}
	public := *taskErr
	statusCode := taskErr.StatusCode
	if override := service.RetryExcludedErrorStatusCode(taskSubmissionAPIError(taskErr).ErrorWithStatusCode()); override != 0 {
		statusCode = override
	}
	if taskErr.StatusCode == http.StatusTooManyRequests {
		public.Message = i18n.T(c, i18n.MsgRelayGroupUpstreamSaturated)
	}
	if message, ok := resolveRelayUserVisibleErrorMessage(
		c,
		public.Message,
		taskErr.Code,
		taskErr.StatusCode,
	); ok {
		public.Message = message
	}
	public.Message = common.PublicErrorText(public.Message)
	c.JSON(statusCode, &public)
}

func shouldRetryTaskRelay(c *gin.Context, channelId int, taskErr *taskdto.TaskError, retryTimes int) bool {
	if c != nil && c.Request != nil && c.Request.Context().Err() != nil {
		return false
	}
	if taskErr == nil {
		return false
	}
	if types.IsClientGoneError(taskErr.Error) {
		return false
	}
	if taskErr.LocalError || taskErr.NoRetry {
		return false
	}
	var apiErr *types.NewAPIError
	if errors.As(taskErr.Error, &apiErr) && types.IsSkipRetryError(apiErr) {
		return false
	}
	if service.ShouldSkipRetryAfterChannelAffinityFailure(c) {
		return false
	}
	if retryTimes <= 0 {
		return false
	}
	if _, ok := c.Get("specific_channel_id"); ok {
		return false
	}
	if service.GetChannelConstraints(c).SuppressesRetry() {
		return false
	}
	if service.ShouldExcludeErrorFromRetry(taskSubmissionAPIError(taskErr).ErrorWithStatusCode()) {
		return false
	}
	if taskErr.StatusCode/100 != 2 &&
		!operation_setting.IsAlwaysSkipRetryCode(types.ErrorCode(taskErr.Code)) &&
		(apiErr == nil || !operation_setting.IsAlwaysSkipRetryCode(apiErr.GetErrorCode())) &&
		service.ShouldIncludeErrorInRetry(taskSubmissionAPIError(taskErr).ErrorWithStatusCode()) {
		return true
	}
	if taskErr.StatusCode == http.StatusTooManyRequests {
		return true
	}
	if taskErr.StatusCode == 307 {
		return true
	}
	if taskErr.StatusCode/100 == 5 {
		// 超时不重试
		if operation_setting.IsAlwaysSkipRetryStatusCode(taskErr.StatusCode) {
			return false
		}
		return true
	}
	if taskErr.StatusCode == http.StatusBadRequest {
		return false
	}
	if taskErr.StatusCode == 408 {
		// azure处理超时不重试
		return false
	}
	if taskErr.StatusCode/100 == 2 {
		return false
	}
	return true
}

// decideTaskRetry is the single retry decision for task submissions. The
// reason is recorded in the request policy decision events of the log details.
func decideTaskRetry(c *gin.Context, taskErr *taskdto.TaskError, retryTimes int) service.PolicyDecision {
	stop := service.PolicyDecision{Action: "stop", Source: "system"}
	retry := service.PolicyDecision{Action: "retry", Reason: "retry_status_matched", Source: "system"}
	skipRetry := false
	if taskErr != nil {
		if apiErr, ok := errors.AsType[*types.NewAPIError](taskErr.Error); ok && !types.IsChannelError(apiErr) && types.IsSkipRetryError(apiErr) {
			skipRetry = true
		}
	}
	switch {
	case taskErr == nil:
		stop.Reason = "request_completed"
	case taskErr.NoRetry:
		stop.Reason = "task_accepted"
	case requestplugin.Stopped(taskErr):
		stop.Reason, stop.Source = "local_rejection", "plugin"
	case taskErr.LocalError:
		stop.Reason = "local_rejection"
	case types.IsClientGoneError(taskErr.Error):
		stop.Reason = "client_gone"
	case skipRetry:
		stop.Reason = "non_retryable_error"
	case service.ShouldSkipRetryAfterChannelAffinityFailure(c):
		stop.Reason, stop.Source = "strict_session", "session_rule"
		if source := service.RequestPolicy(c).SessionModeSource; source != "" {
			stop.Source = source
		}
	case retryTimes <= 0:
		stop.Reason, stop.Source = "attempt_budget_exhausted", "global"
	case service.GetChannelConstraints(c).SuppressesRetry():
		stop.Reason, stop.Source = "pinned_channel", "channel_constraint"
	case service.ShouldExcludeErrorFromRetry(taskSubmissionAPIError(taskErr).ErrorWithStatusCode()):
		stop.Reason, stop.Source = service.RetryExcludeKeywordsReason, "global"
	case shouldRetryTaskRelay(c, 0, taskErr, retryTimes) && service.ShouldIncludeErrorInRetry(taskSubmissionAPIError(taskErr).ErrorWithStatusCode()):
		return service.PolicyDecision{Action: "retry", Reason: service.RetryIncludeKeywordsReason, Source: "global"}
	case taskErr.StatusCode == http.StatusTooManyRequests, taskErr.StatusCode == 307:
		return retry
	case taskErr.StatusCode/100 == 5:
		// 超时不重试
		if operation_setting.IsAlwaysSkipRetryStatusCode(taskErr.StatusCode) {
			stop.Reason = "system_retry_exclusion"
			break
		}
		return retry
	case taskErr.StatusCode == http.StatusBadRequest, taskErr.StatusCode == 408:
		// azure处理超时不重试
		stop.Reason = "status_not_retryable"
	case taskErr.StatusCode/100 == 2:
		stop.Reason = "system_retry_exclusion"
	default:
		return retry
	}
	return stop
}
