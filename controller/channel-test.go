package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/QuantumNous/new-api/pkg/channelprobe"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/relay"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	hosttypes "github.com/QuantumNous/new-api/types"

	"github.com/MoeForge/moego/ojson"
	"github.com/samber/lo"

	"github.com/gin-gonic/gin"
)

type testResult struct {
	context                   *gin.Context
	localErr                  error
	newAPIError               *types.NewAPIError
	unsupported               bool
	requestDispatched         bool
	originalModelName         string
	attemptDuration           *time.Duration
	firstResponseMilliseconds *float64
	tokensPerSecond           *float64
	usageMetrics              channelTestUsageMetrics
}

type channelHealthCheckTestContextKey struct{}

func withChannelHealthCheckTestContext(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, channelHealthCheckTestContextKey{}, true)
}

func isChannelHealthCheckTest(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	enabled, _ := ctx.Value(channelHealthCheckTestContextKey{}).(bool)
	return enabled
}

func recordChannelTestResultError(
	result testResult,
	channel *model.Channel,
	apiError *types.NewAPIError,
	isRetryAttempt bool,
) {
	if result.unsupported || result.context == nil || channel == nil {
		return
	}
	if apiError == nil {
		apiError = result.newAPIError
	}
	if apiError == nil && result.localErr != nil {
		apiError = types.NewError(result.localErr, types.ErrorCodeGetChannelFailed)
	}
	if apiError == nil {
		return
	}
	recordRelayChannelErrorLog(
		result.context,
		*newRelayChannelError(result.context, channel),
		apiError,
		isRetryAttempt,
		result.attemptDuration,
		false,
	)
}

func normalizeChannelTestEndpoint(channel *model.Channel, endpointType string) string {
	normalized := strings.TrimSpace(endpointType)
	if strings.EqualFold(normalized, "auto") {
		normalized = ""
	}
	if normalized != "" {
		return normalized
	}
	if channel != nil && channel.Type == constant.ChannelTypeCodex {
		return string(constant.EndpointTypeOpenAIResponse)
	}
	return normalized
}

// providerTestEndpoints are the endpoints a task plugin channel test tries when
// its plugin's relay routes do not serve the default one, in this order.
var providerTestEndpoints = []constant.EndpointType{
	constant.EndpointTypeOpenAI,
	constant.EndpointTypeOpenAIResponse,
	constant.EndpointTypeAnthropic,
	constant.EndpointTypeGemini,
	constant.EndpointTypeEmbeddings,
	constant.EndpointTypeJinaRerank,
	constant.EndpointTypeImageGeneration,
}

// providerTestEndpoint prefers the usual endpoint when available, then the
// first enabled protocol that can probe this specific model.
func providerTestEndpoint(routes dto.AdvancedCustomConfig, requestPath, model string) constant.EndpointType {
	var fallback constant.EndpointType
	for _, endpoint := range providerTestEndpoints {
		info, _ := common.GetDefaultEndpointInfo(endpoint)
		path := strings.ReplaceAll(info.Path, "{model}", model)
		if _, served := routes.MatchPathForModel(path, model); !served {
			continue
		}
		if path == requestPath {
			return endpoint
		}
		if fallback == "" {
			fallback = endpoint
		}
	}
	return fallback
}

func unsupportedChannelTest(c *gin.Context, reason string) testResult {
	return testResult{context: c, localErr: common.NewMessage(reason), unsupported: true}
}

func resolveChannelTestUserID(c *gin.Context) (int, error) {
	if c != nil {
		if userID := c.GetInt("id"); userID > 0 {
			return userID, nil
		}
	}

	var rootUser model.User
	if err := model.DB.Select("id").Where("role = ?", common.RoleRootUser).First(&rootUser).Error; err != nil {
		return 0, fmt.Errorf("failed to resolve channel test user: %w", err)
	}
	if rootUser.Id == 0 {
		return 0, errors.New("failed to resolve channel test user")
	}
	return rootUser.Id, nil
}

func testChannel(ctx context.Context, channel *model.Channel, testUserID int, testModel string, endpointType string, isStream bool) testResult {
	return runChannelTest(ctx, channel, testUserID, testModel, endpointType, isStream, true)
}

func runChannelTest(ctx context.Context, channel *model.Channel, testUserID int, testModel, endpointType string, isStream, manual bool) (result testResult) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := service.CheckChannelProbeAllowed(ctx, channel.Id); err != nil {
		return testResult{localErr: err}
	}
	tik := time.Now()
	var unsupportedTestChannelTypes = []int{
		constant.ChannelTypeMidjourney,
		constant.ChannelTypeMidjourneyPlus,
		constant.ChannelTypeSunoAPI,
		constant.ChannelTypeKling,
		constant.ChannelTypeJimeng,
		constant.ChannelTypeDoubaoVideo,
		constant.ChannelTypeVidu,
	}
	// A task plugin channel whose plugin has relay routes tests like an
	// Advanced Custom channel.
	generation := jsplugin.DefaultRegistry.Generation()
	var plugin *jsplugin.LoadedPlugin
	if channel.Type == constant.ChannelTypeTaskPlugin {
		plugin, _ = generation.Get(channel.GetSetting().TaskPluginKey)
	}
	bound := plugin != nil
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Set(channelTestContextKey, true)
	c.Set(channelTestRequestDispatchedKey, false)
	requestID := common.NewRequestId()
	if contextRequestID, ok := ctx.Value(common.RequestIdKey).(string); ok && strings.TrimSpace(contextRequestID) != "" {
		requestID = strings.TrimSpace(contextRequestID)
	}
	c.Set(common.RequestIdKey, requestID)
	if requestStartTime, ok := ctx.Value(constant.ContextKeyRequestStartTime).(time.Time); ok && !requestStartTime.IsZero() {
		common.SetContextKey(c, constant.ContextKeyRequestStartTime, requestStartTime)
	} else {
		common.SetContextKey(c, constant.ContextKeyRequestStartTime, tik)
	}
	applyChannelMonitorSchedulingEligibility(ctx, c)
	if channel.Type == constant.ChannelTypeTaskPlugin && !bound {
		return unsupportedChannelTest(c, "No supported test endpoint is enabled for this model.")
	}

	testModel = strings.TrimSpace(testModel)
	if testModel == "" {
		if channel.TestModel != nil && *channel.TestModel != "" {
			testModel = strings.TrimSpace(*channel.TestModel)
		} else {
			models := channel.GetModels()
			if len(models) > 0 {
				testModel = strings.TrimSpace(models[0])
			}
			if testModel == "" {
				testModel = "gpt-4o-mini"
			}
		}
	}
	if !isChannelStatusProbeTest(ctx) && !isChannelGroupMonitorTest(ctx) &&
		service.ChannelRateLimitCooldownUntilMatchingForGroup(channel.Id, testModel, channelSmartScheduleProbeTestGroup(ctx)) > 0 {
		return testResult{
			localErr:          errors.New("渠道模型处于 429 冷却中，本次测试未发送"),
			originalModelName: testModel,
		}
	}

	endpointType = normalizeChannelTestEndpoint(channel, endpointType)

	requestPath := "/v1/chat/completions"

	// 如果指定了端点类型，使用指定的端点类型
	if endpointType != "" {
		if endpointInfo, ok := common.GetDefaultEndpointInfo(constant.EndpointType(endpointType)); ok {
			requestPath = endpointInfo.Path
		}
	} else {
		// 如果没有指定端点类型，使用原有的自动检测逻辑

		if strings.Contains(strings.ToLower(testModel), "rerank") {
			requestPath = "/v1/rerank"
		}

		// 先判断是否为 Embedding 模型
		if strings.Contains(strings.ToLower(testModel), "embedding") ||
			strings.HasPrefix(testModel, "m3e") || // m3e 系列模型
			strings.Contains(testModel, "bge-") || // bge 系列模型
			strings.Contains(testModel, "embed") ||
			channel.Type == constant.ChannelTypeMokaAI { // 其他 embedding 模型
			requestPath = "/v1/embeddings" // 修改请求路径
		}

		// VolcEngine 图像生成模型
		if channel.Type == constant.ChannelTypeVolcEngine && strings.Contains(testModel, "seedream") {
			requestPath = "/v1/images/generations"
			endpointType = string(constant.EndpointTypeImageGeneration)
		}

		// responses-only models
		if strings.Contains(strings.ToLower(testModel), "codex") {
			requestPath = "/v1/responses"
		}

	}
	// Apply the relay policy only to the automatic Chat default. An explicit
	// endpoint tests that protocol even when the relay would convert it.
	if endpointType == "" && !bound && requestPath == "/v1/chat/completions" &&
		!model_setting.GetGlobalSettings().PassThroughRequestEnabled &&
		service.ShouldChatCompletionsUseResponsesGlobal(channel.Id, channel.Type, testModel) &&
		!channel.GetSetting().PassThroughBodyEnabled {
		endpointType = string(constant.EndpointTypeOpenAIResponse)
		requestPath = "/v1/responses"
	}
	// A generic chat relay may accept every string, including a task model.
	// Resolve model-specific routes before trying the provider's fallback.
	var providerRoutes dto.AdvancedCustomConfig
	if bound {
		_, declared, known := model.ResolveTaskPluginModel(generation, testModel, plugin.Meta.Models)
		providerRoutes.Routes = jsplugin.ModelRelayRoutes(plugin.Meta, channel.GetOtherSettings().PluginRoutes, testModel, declared)
		if endpointType == "" {
			endpoint := providerTestEndpoint(providerRoutes, requestPath, testModel)
			task, _ := jsplugin.TaskModelBinding(plugin.Meta, declared)
			if endpoint == "" && known && task {
				if !slices.Contains(imageGenerationModels(plugin.Meta), declared) {
					return unsupportedChannelTest(c, "Channel tests only support synchronous image generation for task endpoints")
				}
				endpoint = constant.EndpointTypeImageGeneration
			}
			endpointType = string(endpoint)
		}
		info, ok := common.GetDefaultEndpointInfo(constant.EndpointType(endpointType))
		if !ok {
			return unsupportedChannelTest(c, "No supported test endpoint is enabled for this model.")
		}
		requestPath = strings.ReplaceAll(info.Path, "{model}", testModel)
	}
	// Gemini 原生流式通过 URL action（:streamGenerateContent）表达而非请求体字段，
	// GeminiChatRequest.IsStream 依据请求 URL 判定，合成请求路径需与生产入口保持一致
	if isStream && constant.EndpointType(endpointType) == constant.EndpointTypeGemini {
		requestPath = strings.Replace(requestPath, ":generateContent", ":streamGenerateContent", 1)
	}
	isSmartScheduleProbe := isChannelSmartScheduleProbeTest(ctx)
	isGroupMonitorProbe := isChannelGroupMonitorTest(ctx)
	isStatusProbe := isChannelStatusProbeTest(ctx)
	isHealthCheck := isChannelHealthCheckTest(ctx)
	isAutomatedProbe := !manual || isSmartScheduleProbe || isGroupMonitorProbe || isStatusProbe || isHealthCheck
	// Resolve the same endpoint and binding as distribution, but keep the
	// administrator's selected channel. Only an image probe can use the task
	// adapter. Do not turn automatic health checks into new task submissions.
	endpoint, matched := middleware.LookupTaskPluginEndpoint(generation, http.MethodPost, requestPath, testModel)
	taskImage := false
	if matched {
		setting := channel.GetSetting()
		for _, candidate := range endpoint.Candidates {
			if !model.ChannelServesTaskPlugin(channel.Type, setting, candidate.Plugin) {
				continue
			}
			if candidate.Protocol != jsplugin.ProtocolOpenAIImage || isAutomatedProbe {
				return unsupportedChannelTest(c, "Channel tests only support synchronous image generation for task endpoints")
			}
			endpoint.Plugin, endpoint.Protocol, endpoint.Operation = candidate.Plugin, candidate.Protocol, candidate.Operation
			endpoint.Candidates = []jsplugin.ProtocolBinding{candidate}
			taskImage = true
			break
		}
		if !taskImage {
			c.Set(jsplugin.ContextKeyRelayEndpoint, endpoint)
		}
	}
	if bound && !taskImage {
		if _, ok := providerRoutes.MatchPathForModel(requestPath, testModel); !ok {
			return unsupportedChannelTest(c, "This model does not support the selected endpoint. Choose Auto detect.")
		}
	}
	if lo.Contains(unsupportedTestChannelTypes, channel.Type) && !taskImage {
		channelTypeName := constant.GetChannelTypeName(channel.Type)
		return testResult{
			localErr: fmt.Errorf("%s channel test is not supported", channelTypeName),
		}
	}
	c.Request = httptest.NewRequestWithContext(ctx, http.MethodPost, requestPath, nil)
	applyChannelGroupMonitorAttemptLogContext(c)

	cache, err := model.GetUserCache(testUserID)
	if err != nil {
		return testResult{
			localErr:    err,
			newAPIError: nil,
		}
	}
	cache.WriteContext(c)
	c.Set("id", testUserID)

	//c.Request.Header.Set("Authorization", "Bearer "+channel.Key)
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("channel", channel.Type)
	c.Set("base_url", channel.GetBaseURL())
	group, _ := model.GetUserGroup(testUserID, false)
	common.SetContextKey(c, constant.ContextKeyUsingGroup, group)
	applyChannelSmartScheduleProbeTestContext(ctx, c)
	applyChannelGroupMonitorTestContext(ctx, c)
	switch {
	case isSmartScheduleProbe:
		c.Set("token_name", "智能调度探测")
		c.Set(model.ChannelMonitorSmartScheduleProbeLogKey, true)
	case isGroupMonitorProbe:
		c.Set("token_name", "分组监控探测")
		c.Set(model.ChannelMonitorGroupProbeLogKey, true)
	case isStatusProbe:
		c.Set("token_name", "状态探测")
		c.Set(model.ChannelMonitorStatusProbeLogKey, true)
	default:
		c.Set("token_name", "模型测试")
	}

	newAPIError := middleware.SetupContextForSelectedChannel(c, channel, testModel)
	if newAPIError != nil {
		return testResult{
			context:     c,
			localErr:    newAPIError,
			newAPIError: newAPIError,
		}
	}

	// Determine relay format based on endpoint type or request path
	var relayFormat types.RelayFormat
	if endpointType != "" {
		// 根据指定的端点类型设置 relayFormat
		switch constant.EndpointType(endpointType) {
		case constant.EndpointTypeOpenAI:
			relayFormat = types.RelayFormatOpenAI
		case constant.EndpointTypeOpenAIResponse:
			relayFormat = types.RelayFormatOpenAIResponses
		case constant.EndpointTypeOpenAIResponseCompact:
			relayFormat = types.RelayFormatOpenAIResponsesCompaction
		case constant.EndpointTypeAnthropic:
			relayFormat = types.RelayFormatClaude
		case constant.EndpointTypeGemini:
			relayFormat = types.RelayFormatGemini
		case constant.EndpointTypeJinaRerank:
			relayFormat = types.RelayFormatRerank
		case constant.EndpointTypeImageGeneration:
			relayFormat = types.RelayFormatOpenAIImage
		case constant.EndpointTypeEmbeddings:
			relayFormat = types.RelayFormatEmbedding
		default:
			relayFormat = types.RelayFormatOpenAI
		}
	} else {
		// 根据请求路径自动检测
		relayFormat = types.RelayFormatOpenAI
		if c.Request.URL.Path == "/v1/embeddings" {
			relayFormat = types.RelayFormatEmbedding
		}
		if c.Request.URL.Path == "/v1/images/generations" {
			relayFormat = types.RelayFormatOpenAIImage
		}
		if c.Request.URL.Path == "/v1/messages" {
			relayFormat = types.RelayFormatClaude
		}
		if strings.Contains(c.Request.URL.Path, "/v1beta/models") {
			relayFormat = types.RelayFormatGemini
		}
		if c.Request.URL.Path == "/v1/rerank" || c.Request.URL.Path == "/rerank" {
			relayFormat = types.RelayFormatRerank
		}
		if c.Request.URL.Path == "/v1/responses" {
			relayFormat = types.RelayFormatOpenAIResponses
		}
		if strings.HasPrefix(c.Request.URL.Path, "/v1/responses/compact") {
			relayFormat = types.RelayFormatOpenAIResponsesCompaction
		}
	}

	eventSource := model.ChannelMonitorEventSourceManualTest
	if isSmartScheduleProbe {
		eventSource = model.ChannelMonitorEventSourceSmartProbe
	} else if isGroupMonitorProbe {
		eventSource = model.ChannelMonitorEventSourceGroupProbe
	} else if isStatusProbe {
		eventSource = model.ChannelMonitorEventSourceStatusProbe
	}
	defer func() {
		emitChannelTestMonitorEvent(c, channel.Id, testModel, eventSource, tik, result)
	}()
	request := buildTestRequest(testModel, endpointType, channel, isStream)
	if isAutomatedProbe {
		if responseRequest, ok := request.(*dto.OpenAIResponsesRequest); ok {
			responseRequest.MaxOutputTokens = lo.ToPtr(uint(16))
		}
	}

	if taskImage {
		image, ok := request.(*dto.ImageRequest)
		if !ok {
			return testResult{context: c, localErr: errors.New("The task plugin rejected the channel test request")}
		}
		_, finish, err := beginChannelTestAttempt(c, channel.Id)
		if err != nil {
			return testResult{context: c, localErr: err}
		}
		defer finish(&result)
		result = testTaskImageChannel(c, channel, testUserID, image, endpoint, tik)
		result.originalModelName = testModel
		result.requestDispatched = !result.unsupported && wasChannelTestRequestDispatched(c, nil)
		return result
	}
	info, err := relaycommon.GenRelayInfo(c, relayFormat, request, nil)

	if err != nil {
		return testResult{
			context:     c,
			localErr:    err,
			newAPIError: types.NewError(err, types.ErrorCodeGenRelayInfoFailed),
		}
	}

	info.IsChannelTest = true
	info.InitChannelMeta(c)

	err = attachTestBillingRequestInput(info, request)
	if err != nil {
		return testResult{
			context:     c,
			localErr:    err,
			newAPIError: types.NewError(err, types.ErrorCodeJsonMarshalFailed),
		}
	}

	err = helper.ModelMappedHelper(c, info, request)
	if err != nil {
		return testResult{
			context:     c,
			localErr:    err,
			newAPIError: types.NewError(err, types.ErrorCodeChannelModelMappedError),
		}
	}
	if err := helper.ApplyReasoningModelSuffix(c, info, request); err != nil {
		return testResult{
			context:     c,
			localErr:    err,
			newAPIError: types.NewErrorWithStatusCode(err, types.ErrorCodeConvertRequestFailed, http.StatusBadRequest, types.ErrOptionWithSkipRetry()),
		}
	}

	testModel = info.UpstreamModelName
	// 更新请求中的模型名称
	request.SetModelName(testModel)

	// InitChannelMeta resolved the API type, the provider plugin one included.
	apiType := info.ApiType
	if info.RelayMode == relayconstant.RelayModeResponsesCompact &&
		!common.SupportsResponsesCompact(channel.Type, apiType) {
		return testResult{
			context:     c,
			localErr:    fmt.Errorf("responses compaction test is not supported for api type %d", apiType),
			newAPIError: types.NewError(fmt.Errorf("unsupported api type: %d", apiType), types.ErrorCodeInvalidApiType),
		}
	}
	adaptor := relay.GetAdaptor(apiType)
	if adaptor == nil {
		return testResult{
			context:     c,
			localErr:    fmt.Errorf("invalid api type: %d, adaptor is nil", apiType),
			newAPIError: types.NewError(fmt.Errorf("invalid api type: %d, adaptor is nil", apiType), types.ErrorCodeInvalidApiType),
		}
	}

	//// 创建一个用于日志的 info 副本，移除 ApiKey
	//logInfo := info
	//logInfo.ApiKey = ""
	if !isAutomatedProbe {
		common.SysLog(common.LogText("testing channel %d with model %s , info %+v ", channel.Id, testModel, info.ToString()))
	}

	tokenCountMeta := request.GetTokenCountMeta()
	priceData, err := helper.ModelPriceHelper(c, info, 0, tokenCountMeta)
	if err != nil {
		return testResult{
			context:     c,
			localErr:    err,
			newAPIError: types.NewError(err, types.ErrorCodeModelPriceError, types.ErrOptionWithStatusCode(http.StatusBadRequest)),
		}
	}

	adaptor.Init(info)

	var convertedRequest any
	// 根据 RelayMode 选择正确的转换函数
	switch info.RelayMode {
	case relayconstant.RelayModeEmbeddings:
		// Embedding 请求 - request 已经是正确的类型
		if embeddingReq, ok := request.(*dto.EmbeddingRequest); ok {
			convertedRequest, err = adaptor.ConvertEmbeddingRequest(c, info, *embeddingReq)
		} else {
			return testResult{
				context:     c,
				localErr:    errors.New("invalid embedding request type"),
				newAPIError: types.NewError(errors.New("invalid embedding request type"), types.ErrorCodeConvertRequestFailed),
			}
		}
	case relayconstant.RelayModeImagesGenerations:
		// 图像生成请求 - request 已经是正确的类型
		if imageReq, ok := request.(*dto.ImageRequest); ok {
			convertedRequest, err = adaptor.ConvertImageRequest(c, info, *imageReq)
		} else {
			return testResult{
				context:     c,
				localErr:    errors.New("invalid image request type"),
				newAPIError: types.NewError(errors.New("invalid image request type"), types.ErrorCodeConvertRequestFailed),
			}
		}
	case relayconstant.RelayModeRerank:
		// Rerank 请求 - request 已经是正确的类型
		if rerankReq, ok := request.(*dto.RerankRequest); ok {
			convertedRequest, err = adaptor.ConvertRerankRequest(c, info.RelayMode, *rerankReq)
		} else {
			return testResult{
				context:     c,
				localErr:    errors.New("invalid rerank request type"),
				newAPIError: types.NewError(errors.New("invalid rerank request type"), types.ErrorCodeConvertRequestFailed),
			}
		}
	case relayconstant.RelayModeResponses:
		// Response 请求 - request 已经是正确的类型
		if responseReq, ok := request.(*dto.OpenAIResponsesRequest); ok {
			convertedRequest, err = adaptor.ConvertOpenAIResponsesRequest(c, info, *responseReq)
		} else {
			return testResult{
				context:     c,
				localErr:    errors.New("invalid response request type"),
				newAPIError: types.NewError(errors.New("invalid response request type"), types.ErrorCodeConvertRequestFailed),
			}
		}
	case relayconstant.RelayModeResponsesCompact:
		// Response compaction request - convert to OpenAIResponsesRequest before adapting
		switch req := request.(type) {
		case *dto.OpenAIResponsesCompactionRequest:
			convertedRequest, err = adaptor.ConvertOpenAIResponsesRequest(c, info, dto.OpenAIResponsesRequest{
				Model:              req.Model,
				Input:              req.Input,
				Instructions:       req.Instructions,
				PreviousResponseID: req.PreviousResponseID,
			})
		case *dto.OpenAIResponsesRequest:
			convertedRequest, err = adaptor.ConvertOpenAIResponsesRequest(c, info, *req)
		default:
			return testResult{
				context:     c,
				localErr:    errors.New("invalid response compaction request type"),
				newAPIError: types.NewError(errors.New("invalid response compaction request type"), types.ErrorCodeConvertRequestFailed),
			}
		}
	default:
		switch req := request.(type) {
		case *dto.GeneralOpenAIRequest:
			convertedRequest, err = adaptor.ConvertOpenAIRequest(c, info, req)
		case *dto.ClaudeRequest:
			convertedRequest, err = adaptor.ConvertClaudeRequest(c, info, req)
		case *dto.GeminiChatRequest:
			convertedRequest, err = adaptor.ConvertGeminiRequest(c, info, req)
		default:
			return testResult{
				context:     c,
				localErr:    errors.New("invalid chat request type"),
				newAPIError: types.NewError(errors.New("invalid chat request type"), types.ErrorCodeConvertRequestFailed),
			}
		}
	}

	if err != nil {
		return testResult{
			context:     c,
			localErr:    err,
			newAPIError: types.NewError(err, types.ErrorCodeConvertRequestFailed),
		}
	}
	jsonData, err := common.Marshal(convertedRequest)
	if err != nil {
		return testResult{
			context:     c,
			localErr:    err,
			newAPIError: types.NewError(err, types.ErrorCodeJsonMarshalFailed),
		}
	}

	//jsonData, err = relaycommon.RemoveDisabledFields(jsonData, info.ChannelOtherSettings)
	//if err != nil {
	//	return testResult{
	//		context:     c,
	//		localErr:    err,
	//		newAPIError: types.NewError(err, types.ErrorCodeConvertRequestFailed),
	//	}
	//}

	if len(info.ParamOverride) > 0 {
		jsonData, err = relaycommon.ApplyParamOverrideWithRelayInfo(jsonData, info)
		if err != nil {
			if fixedErr, ok := relaycommon.AsParamOverrideReturnError(err); ok {
				return testResult{
					context:     c,
					localErr:    fixedErr,
					newAPIError: relaycommon.NewAPIErrorFromParamOverride(fixedErr),
				}
			}
			return testResult{
				context:     c,
				localErr:    err,
				newAPIError: types.NewError(err, types.ErrorCodeChannelParamOverrideInvalid),
			}
		}
	}

	attemptStartedAt, finish, err := beginChannelTestAttempt(c, channel.Id)
	if err != nil {
		return testResult{context: c, localErr: err}
	}
	defer finish(&result)
	requestBody := bytes.NewBuffer(jsonData)
	c.Request.Body = io.NopCloser(bytes.NewBuffer(jsonData))
	resp, err := adaptor.DoRequest(c, info, requestBody)
	requestDispatched := wasChannelTestRequestDispatched(c, resp)
	if err != nil {
		return testResult{
			context:           c,
			localErr:          err,
			newAPIError:       types.NewOpenAIError(err, types.ErrorCodeDoRequestFailed, http.StatusInternalServerError),
			requestDispatched: requestDispatched,
			originalModelName: info.OriginModelName,
		}
	}
	var httpResp *http.Response
	if resp != nil {
		httpResp = resp.(*http.Response)
		if httpResp.StatusCode != http.StatusOK {
			err := service.RelayErrorHandler(c.Request.Context(), httpResp, true)
			common.SysError(common.LogText(
				"channel test bad response: channel_id=%d name=%s type=%d model=%s endpoint_type=%s status=%d err=%v",
				channel.Id,
				channel.Name,
				channel.Type,
				testModel,
				endpointType,
				httpResp.StatusCode,
				err,
			))
			return testResult{
				context:           c,
				localErr:          err,
				newAPIError:       types.NewOpenAIError(err, types.ErrorCodeBadResponse, httpResp.StatusCode),
				requestDispatched: requestDispatched,
				originalModelName: info.OriginModelName,
			}
		}
	}
	usageA, respErr := adaptor.DoResponse(c, httpResp, info)
	requestDispatched = wasChannelTestRequestDispatched(c, resp)
	if respErr != nil {
		return testResult{
			context:           c,
			localErr:          respErr,
			newAPIError:       respErr,
			requestDispatched: requestDispatched,
			originalModelName: info.OriginModelName,
		}
	}
	usage, usageErr := coerceTestUsage(usageA, isStream, info.GetEstimatePromptTokens())
	if usageErr != nil && priceData.UsePrice {
		usage = &dto.Usage{}
		usageErr = nil
	}
	if usageErr != nil {
		return testResult{
			context:           c,
			localErr:          usageErr,
			newAPIError:       types.NewOpenAIError(usageErr, types.ErrorCodeBadResponseBody, http.StatusInternalServerError),
			requestDispatched: requestDispatched,
			originalModelName: info.OriginModelName,
		}
	}
	recordedResponse := w.Result()
	respBody, err := readTestResponseBody(recordedResponse.Body, isStream)
	if err != nil {
		return testResult{
			context:           c,
			localErr:          err,
			newAPIError:       types.NewOpenAIError(err, types.ErrorCodeReadResponseBodyFailed, http.StatusInternalServerError),
			requestDispatched: requestDispatched,
			originalModelName: info.OriginModelName,
		}
	}
	if bodyErr := validateTestResponseBody(respBody, isStream); bodyErr != nil {
		return testResult{
			context:           c,
			localErr:          bodyErr,
			newAPIError:       types.NewOpenAIError(bodyErr, types.ErrorCodeBadResponseBody, http.StatusInternalServerError),
			requestDispatched: requestDispatched,
			originalModelName: info.OriginModelName,
		}
	}
	info.SetEstimatePromptTokens(usage.PromptTokens)

	completedAt := time.Now()
	monitorPerformanceTiming := service.BuildChannelMonitorPerformanceTiming(
		c,
		info,
		usage.CompletionTokens,
		completedAt,
	)
	attemptDuration := completedAt.Sub(attemptStartedAt)
	quota, tieredResult := settleTestQuota(info, priceData, usage)
	_, pointerUsage := usageA.(*dto.Usage)
	_, valueUsage := usageA.(dto.Usage)
	usageIsAuthoritative := pointerUsage || valueUsage
	service.RecordChannelTestDailyCost(c, info, quota, tieredResult, usage, usageIsAuthoritative)
	consumedTime := time.Since(tik).Seconds()
	if isAutomatedProbe || !channelprobe.IsChannelMonitorProbeResponseEnabled() {
		other := buildTestLogOther(c, info, priceData, usage, tieredResult)
		tokenName := "Model test"
		content := "Model test"
		if isSmartScheduleProbe {
			other.SetPublic(model.ChannelMonitorSmartScheduleProbeLogKey, true)
			tokenName = "智能调度探测"
			content = "智能调度定时探测"
		} else if isGroupMonitorProbe {
			other.SetPublic(model.ChannelMonitorGroupProbeLogKey, true)
			probeInfo := make(map[string]any)
			appendChannelGroupMonitorAttemptLogInfoFromContext(c, probeInfo, model.ChannelStatusProbeResultSuccess)
			other.MergePublic(probeInfo)
			tokenName = "分组监控探测"
			content = "分组监控探测"
		} else if isStatusProbe {
			other.SetPublic(model.ChannelMonitorStatusProbeLogKey, true)
			tokenName = "状态探测"
			content = "渠道状态探测"
		}
		model.RecordConsumeLog(c, testUserID, model.RecordConsumeLogParams{
			ChannelId:        channel.Id,
			PromptTokens:     usage.PromptTokens,
			CompletionTokens: usage.CompletionTokens,
			ModelName:        info.OriginModelName,
			TokenName:        tokenName,
			Quota:            quota,
			Content:          []*common.Message{common.NewMessage(content)},
			UseTimeSeconds:   int(consumedTime),
			IsStream:         info.IsStream,
			Group:            info.UsingGroup,
			Other:            other,
		})
	}
	if !isAutomatedProbe {
		common.SysLog(common.LogText("testing channel #%d, response: \n%s", channel.Id, string(respBody)))
	}
	return testResult{
		context:                   c,
		localErr:                  nil,
		newAPIError:               nil,
		requestDispatched:         requestDispatched,
		originalModelName:         info.OriginModelName,
		attemptDuration:           &attemptDuration,
		firstResponseMilliseconds: monitorPerformanceTiming.FirstTokenMs,
		tokensPerSecond:           monitorPerformanceTiming.TokensPerSecond,
		usageMetrics:              buildChannelTestUsageMetrics(usage, usageIsAuthoritative),
	}
}

// testTaskImageChannel submits one image through the real plugin. Only an
// immediate result can be quoted here: a probe has no persisted task to poll.
func testTaskImageChannel(c *gin.Context, channel *model.Channel, userID int, image *dto.ImageRequest, endpoint jsplugin.PinnedEndpoint, started time.Time) testResult {
	image.Model = endpoint.Model
	// Let the provider choose its supported default resolution.
	image.Size = ""
	body, err := common.Marshal(image)
	if err != nil {
		return testResult{context: c, localErr: err}
	}
	c.Request.Body = io.NopCloser(bytes.NewReader(body))
	c.Request.ContentLength = int64(len(body))
	defer common.CleanupBodyStorage(c)
	c.Set(jsplugin.ContextKeyPinnedEndpoint, endpoint)
	middleware.PrepareTaskPluginEndpoint()(c)
	if c.IsAborted() {
		return testResult{context: c, localErr: errors.New("The task plugin rejected the channel test request")}
	}
	info, err := relaycommon.GenRelayInfo(c, types.RelayFormatTask, nil, nil)
	if err != nil {
		return testResult{context: c, localErr: err, newAPIError: types.NewError(err, types.ErrorCodeGenRelayInfoFailed)}
	}
	info.IsChannelTest = true
	info.Action = c.GetString("task_action")
	result, taskErr := relay.RelayTaskSubmit(c, info)
	if taskErr != nil {
		err = errors.New(taskErr.Message)
		if taskErr.Message == "" {
			err = errors.New(taskErr.Code)
		}
		return testResult{context: c, localErr: err, newAPIError: types.NewError(err, types.ErrorCode(taskErr.Code), types.ErrOptionWithStatusCode(taskErr.StatusCode))}
	}
	if result.Immediate == nil {
		return unsupportedChannelTest(c, "Channel tests only support synchronous image generation for task endpoints")
	}
	if result.Immediate.Status != model.TaskStatusSuccess {
		return testResult{context: c, localErr: errors.New("Image generation failed during the channel test")}
	}
	service.RecordTaskChannelTestDailyCost(c, info)
	if channelprobe.IsChannelMonitorProbeResponseEnabled() {
		return testResult{context: c}
	}
	model.RecordConsumeLog(c, userID, model.RecordConsumeLogParams{
		ChannelId:      channel.Id,
		ModelName:      info.OriginModelName,
		TokenName:      "Model test",
		Quota:          result.Quota,
		Content:        []*common.Message{common.NewMessage("Model test")},
		UseTimeSeconds: int(time.Since(started).Seconds()),
		Group:          info.UsingGroup,
		Other:          service.TaskConsumptionOther(c, info, nil),
	})
	return testResult{context: c}
}

func attachTestBillingRequestInput(info *relaycommon.RelayInfo, request dto.Request) error {
	if info == nil {
		return nil
	}

	input, err := helper.BuildBillingExprRequestInputFromRequest(request, info.RequestHeaders)
	if err != nil {
		return err
	}
	info.BillingRequestInput = &input
	return nil
}

func settleTestQuota(info *relaycommon.RelayInfo, priceData hosttypes.PriceData, usage *dto.Usage) (int, *billingexpr.TieredResult) {
	if usage != nil && info != nil && info.TieredBillingSnapshot != nil {
		isClaudeUsageSemantic := usage.UsageSemantic == "anthropic" || info.GetFinalRequestRelayFormat() == types.RelayFormatClaude
		usedVars := billingexpr.UsedVars(info.TieredBillingSnapshot.ExprString)
		if ok, quota, result := service.TryTieredSettle(info, service.BuildTieredTokenParams(usage, isClaudeUsageSemantic, usedVars)); ok {
			return quota, result
		}
	}

	quota := 0
	if !priceData.UsePrice {
		if priceData.CompletionRatio < 0 || priceData.ModelRatio < 0 {
			return 0, nil
		}
		quota, clamp := common.QuotaRoundChecked(
			(float64(usage.PromptTokens) + float64(usage.CompletionTokens)*priceData.CompletionRatio) * priceData.ModelRatio,
		)
		if clamp != nil && info != nil && info.QuotaClamp == nil {
			info.QuotaClamp = clamp
		}
		if clamp != nil && clamp.Kind == common.QuotaClampNaN {
			return 0, nil
		}
		if priceData.ModelRatio != 0 && quota <= 0 {
			quota = 1
		}
		return quota, nil
	}

	if priceData.ModelPrice < 0 {
		return 0, nil
	}
	quota, clamp := common.QuotaFromFloatChecked(priceData.ModelPrice * common.QuotaPerUnit)
	if clamp != nil && info != nil && info.QuotaClamp == nil {
		info.QuotaClamp = clamp
	}
	return quota, nil
}

func buildTestLogOther(c *gin.Context, info *relaycommon.RelayInfo, priceData hosttypes.PriceData, usage *dto.Usage, tieredResult *billingexpr.TieredResult) *model.LogOther {
	other := service.GenerateTextOtherInfo(c, info, priceData.ModelRatio, priceData.GroupRatioInfo.GroupRatio, priceData.CompletionRatio,
		usage.PromptTokensDetails.CachedTokens, priceData.CacheRatio, priceData.ModelPrice, priceData.GroupRatioInfo.GroupSpecialRatio)
	if c == nil || c.Request == nil ||
		(!isChannelSmartScheduleProbeTest(c.Request.Context()) &&
			!isChannelGroupMonitorTest(c.Request.Context()) &&
			!isChannelStatusProbeTest(c.Request.Context())) {
		other.SetPublic(model.ChannelMonitorChannelTestLogKey, true)
	}
	other.SetPublic("is_channel_test", true)
	if tieredResult != nil {
		service.InjectTieredBillingInfo(other, info, tieredResult)
	}
	if info != nil && info.QuotaClamp != nil {
		other.SetAdmin("quota_saturation", info.QuotaClamp.AuditMap())
	}
	return other
}

func coerceTestUsage(usageAny any, isStream bool, estimatePromptTokens int) (*dto.Usage, error) {
	switch u := usageAny.(type) {
	case *dto.Usage:
		return u, nil
	case dto.Usage:
		return &u, nil
	case nil:
		if !isStream {
			return nil, errors.New("usage is nil")
		}
		usage := &dto.Usage{
			PromptTokens: estimatePromptTokens,
		}
		usage.TotalTokens = usage.PromptTokens
		return usage, nil
	default:
		if !isStream {
			return nil, fmt.Errorf("invalid usage type: %T", usageAny)
		}
		usage := &dto.Usage{
			PromptTokens: estimatePromptTokens,
		}
		usage.TotalTokens = usage.PromptTokens
		return usage, nil
	}
}

func readTestResponseBody(body io.ReadCloser, isStream bool) ([]byte, error) {
	defer func() { _ = body.Close() }()
	const maxStreamLogBytes = 8 << 10
	if isStream {
		return io.ReadAll(io.LimitReader(body, maxStreamLogBytes))
	}
	return io.ReadAll(body)
}

func detectErrorFromTestResponseBody(respBody []byte) error {
	b := bytes.TrimSpace(respBody)
	if len(b) == 0 {
		return nil
	}
	if message := detectErrorMessageFromJSONBytes(b); message != "" {
		return fmt.Errorf("upstream error: %s", message)
	}

	for line := range bytes.SplitSeq(b, []byte{'\n'}) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		if !bytes.HasPrefix(line, []byte("data:")) {
			continue
		}
		payload := bytes.TrimSpace(bytes.TrimPrefix(line, []byte("data:")))
		if len(payload) == 0 || bytes.Equal(payload, []byte("[DONE]")) {
			continue
		}
		if message := detectErrorMessageFromJSONBytes(payload); message != "" {
			return fmt.Errorf("upstream error: %s", message)
		}
	}

	return nil
}

func validateStreamTestResponseBody(respBody []byte) error {
	b := bytes.TrimSpace(respBody)
	if len(b) == 0 {
		return errors.New("stream response body is empty")
	}

	for line := range bytes.SplitSeq(b, []byte{'\n'}) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 || !bytes.HasPrefix(line, []byte("data:")) {
			continue
		}
		payload := bytes.TrimSpace(bytes.TrimPrefix(line, []byte("data:")))
		if len(payload) == 0 || bytes.Equal(payload, []byte("[DONE]")) {
			continue
		}

		return nil
	}

	return errors.New("stream response body does not contain a valid stream event")
}

func validateTestResponseBody(respBody []byte, isStream bool) error {
	if bodyErr := detectErrorFromTestResponseBody(respBody); bodyErr != nil {
		return bodyErr
	}
	if isStream {
		return validateStreamTestResponseBody(respBody)
	}
	return nil
}

func shouldUseStreamForAutomaticChannelTest(channel *model.Channel) bool {
	return channel != nil && channel.Type == constant.ChannelTypeCodex
}

func detectErrorMessageFromJSONBytes(jsonBytes []byte) string {
	if len(jsonBytes) == 0 {
		return ""
	}
	if jsonBytes[0] != '{' && jsonBytes[0] != '[' {
		return ""
	}
	errVal := ojson.GetBytes(jsonBytes, "error")
	if !errVal.Exists() || errVal.Type == ojson.Null {
		return ""
	}

	message := ojson.GetBytes(jsonBytes, "error.message").String()
	if message == "" {
		message = ojson.GetBytes(jsonBytes, "error.error.message").String()
	}
	if message == "" && errVal.Type == ojson.String {
		message = errVal.String()
	}
	if message == "" {
		message = errVal.Raw
	}
	message = strings.TrimSpace(message)
	if message == "" {
		return "upstream returned error payload"
	}
	return message
}

func buildTestRequest(model string, endpointType string, channel *model.Channel, isStream bool) dto.Request {
	testResponsesInput := json.RawMessage(`[{"role":"user","content":"hi"}]`)

	// 根据端点类型构建不同的测试请求
	if endpointType != "" {
		switch constant.EndpointType(endpointType) {
		case constant.EndpointTypeEmbeddings:
			// 返回 EmbeddingRequest
			return &dto.EmbeddingRequest{
				Model: model,
				Input: []any{"hello world"},
			}
		case constant.EndpointTypeImageGeneration:
			// 返回 ImageRequest
			return &dto.ImageRequest{
				Model:  model,
				Prompt: "a cute cat",
				N:      lo.ToPtr(uint(1)),
				Size:   "1024x1024",
			}
		case constant.EndpointTypeJinaRerank:
			// 返回 RerankRequest
			return &dto.RerankRequest{
				Model:     model,
				Query:     "What is Deep Learning?",
				Documents: []any{"Deep Learning is a subset of machine learning.", "Machine learning is a field of artificial intelligence."},
				TopN:      lo.ToPtr(2),
			}
		case constant.EndpointTypeOpenAIResponse:
			// 返回 OpenAIResponsesRequest
			return &dto.OpenAIResponsesRequest{
				Model:  model,
				Input:  json.RawMessage(`[{"role":"user","content":"hi"}]`),
				Stream: lo.ToPtr(isStream),
			}
		case constant.EndpointTypeOpenAIResponseCompact:
			// 返回 OpenAIResponsesCompactionRequest
			return &dto.OpenAIResponsesCompactionRequest{
				Model: model,
				Input: testResponsesInput,
			}
		case constant.EndpointTypeAnthropic:
			return &dto.ClaudeRequest{
				Model:     model,
				Stream:    lo.ToPtr(isStream),
				MaxTokens: lo.ToPtr(uint(16)),
				Messages: []dto.ClaudeMessage{
					{
						Role:    "user",
						Content: "hi",
					},
				},
			}
		case constant.EndpointTypeGemini:
			return &dto.GeminiChatRequest{
				Contents: []dto.GeminiChatContent{
					{
						Role:  "user",
						Parts: []dto.GeminiPart{{Text: "hi"}},
					},
				},
				GenerationConfig: dto.GeminiChatGenerationConfig{
					MaxOutputTokens: lo.ToPtr(uint(3000)),
				},
			}
		case constant.EndpointTypeOpenAI:
			req := &dto.GeneralOpenAIRequest{
				Model:  model,
				Stream: lo.ToPtr(isStream),
				Messages: []dto.Message{
					{
						Role:    "user",
						Content: "hi",
					},
				},
				MaxTokens: lo.ToPtr(uint(16)),
			}
			if isStream {
				req.StreamOptions = &dto.StreamOptions{IncludeUsage: true}
			}
			return req
		}
	}

	// 自动检测逻辑（保持原有行为）
	if strings.Contains(strings.ToLower(model), "rerank") {
		return &dto.RerankRequest{
			Model:     model,
			Query:     "What is Deep Learning?",
			Documents: []any{"Deep Learning is a subset of machine learning.", "Machine learning is a field of artificial intelligence."},
			TopN:      lo.ToPtr(2),
		}
	}

	// 先判断是否为 Embedding 模型
	if strings.Contains(strings.ToLower(model), "embedding") ||
		strings.HasPrefix(model, "m3e") ||
		strings.Contains(model, "bge-") {
		// 返回 EmbeddingRequest
		return &dto.EmbeddingRequest{
			Model: model,
			Input: []any{"hello world"},
		}
	}

	// Responses-only models (e.g. codex series)
	if strings.Contains(strings.ToLower(model), "codex") {
		return &dto.OpenAIResponsesRequest{
			Model:  model,
			Input:  json.RawMessage(`[{"role":"user","content":"hi"}]`),
			Stream: lo.ToPtr(isStream),
		}
	}

	// Chat/Completion 请求 - 返回 GeneralOpenAIRequest
	testRequest := &dto.GeneralOpenAIRequest{
		Model:  model,
		Stream: lo.ToPtr(isStream),
		Messages: []dto.Message{
			{
				Role:    "user",
				Content: "hi",
			},
		},
	}
	if isStream {
		testRequest.StreamOptions = &dto.StreamOptions{IncludeUsage: true}
	}

	if dto.IsOpenAIReasoningOModel(model) {
		testRequest.MaxCompletionTokens = lo.ToPtr(uint(16))
	} else if strings.Contains(model, "thinking") {
		if !strings.Contains(model, "claude") {
			testRequest.MaxTokens = lo.ToPtr(uint(50))
		}
	} else if strings.Contains(model, "gemini") {
		testRequest.MaxTokens = lo.ToPtr(uint(3000))
	} else {
		testRequest.MaxTokens = lo.ToPtr(uint(16))
	}

	return testRequest
}

func TestChannel(c *gin.Context) {
	channelId, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	channel, err := model.CacheGetChannel(channelId)
	if err != nil {
		channel, err = model.GetChannelById(channelId, true)
		if err != nil {
			common.ApiError(c, err)
			return
		}
	}
	//defer func() {
	//	if channel.ChannelInfo.IsMultiKey {
	//		go func() { _ = channel.SaveChannelInfo() }()
	//	}
	//}()
	testModel := c.Query("model")
	endpointType := strings.TrimSpace(c.Query("endpoint_type"))
	isStream := true
	if streamValue, exists := c.GetQuery("stream"); exists {
		if parsedStream, parseErr := strconv.ParseBool(streamValue); parseErr == nil {
			isStream = parsedStream
		}
	}
	recordSample := true
	if recordSampleValue, exists := c.GetQuery("record_sample"); exists {
		if parsedRecordSample, parseErr := strconv.ParseBool(recordSampleValue); parseErr == nil {
			recordSample = parsedRecordSample
		}
	}
	testUserID, err := resolveChannelTestUserID(c)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	tik := time.Now()
	requestCtx := context.Background()
	if c.Request != nil {
		requestCtx = c.Request.Context()
	}
	requestCtx = withChannelMonitorSchedulingEligibility(requestCtx, recordSample)
	probeIdentity := captureManualChannelSmartScheduleProbeIdentity(channel, recordSample)
	result := testChannel(requestCtx, channel, testUserID, testModel, endpointType, isStream)
	finishedAt := time.Now()
	durationMs := float64(finishedAt.Sub(tik)) / float64(time.Millisecond)
	sampleRecorded := false
	sampleMessage := "已关闭渠道样本记录，本次未计入样本"
	if result.unsupported {
		sampleMessage = "不支持该测试，本次未计入样本"
	} else if recordSample {
		sampleRecorded, sampleMessage = recordChannelSmartScheduleProbeResult(
			channel, result, durationMs, "", model.ChannelSmartScheduleSampleSourceManualTest, "", 0, probeIdentity,
		)
	}
	responseData := gin.H{
		"response_time":                  durationMs,
		"first_token_ms":                 result.firstResponseMilliseconds,
		"tokens_per_second":              result.tokensPerSecond,
		"smart_schedule_sample_recorded": sampleRecorded,
		"smart_schedule_sample_message":  sampleMessage,
	}
	addChannelTestUsageMetrics(responseData, result.usageMetrics)
	if result.localErr != nil {
		resp := gin.H{
			"success": false,
			"message": common.PublicError(result.localErr).Error(),
			"time":    durationMs / 1000,
			"data":    responseData,
		}
		if result.unsupported {
			resp["error_code"] = "channel_test_unsupported"
			resp["message_key"] = resp["message"]
		} else if result.newAPIError != nil {
			resp["error_code"] = result.newAPIError.GetErrorCode()
		}
		c.JSON(http.StatusOK, resp)
		return
	}
	milliseconds := finishedAt.Sub(tik).Milliseconds()
	go channel.UpdateResponseTime(milliseconds)
	consumedTime := durationMs / 1000
	if result.newAPIError != nil {
		c.JSON(http.StatusOK, gin.H{
			"success":    false,
			"message":    common.PublicError(result.newAPIError).Error(),
			"time":       consumedTime,
			"error_code": result.newAPIError.GetErrorCode(),
			"data":       responseData,
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"time":    consumedTime,
		"data":    responseData,
	})
}

// channelTestSummary records the outcome of one channel test cycle so the
// system task can persist a per-run result for history.
type channelTestSummary struct {
	Tested    int `json:"tested"`
	Succeeded int `json:"succeeded"`
	Failed    int `json:"failed"`
	Disabled  int `json:"disabled"`
	Enabled   int `json:"enabled"`
}

func testChannelForHealthCheck(ctx context.Context, channel *model.Channel, testUserID int, allowDisable bool, disableThreshold int64) channelTestSummary {
	summary := channelTestSummary{}
	ctx = channelHealthTestTrigger(ctx)
	if service.CheckChannelProbeAllowed(ctx, channel.Id) != nil {
		return summary
	}
	isChannelEnabled := channel.Status == common.ChannelStatusEnabled
	tik := time.Now()
	result := runChannelTest(withChannelHealthCheckTestContext(ctx), channel, testUserID, "", "", shouldUseStreamForAutomaticChannelTest(channel), false)
	if result.unsupported || service.IsChannelProbePolicySkip(result.localErr) {
		return summary
	}
	milliseconds := time.Since(tik).Milliseconds()
	if ctx.Err() != nil {
		if result.localErr != nil || result.newAPIError != nil {
			recordChannelTestResultError(result, channel, nil, false)
		}
		return summary
	}

	summary.Tested++

	shouldBanChannel := false
	newAPIError := result.newAPIError
	if newAPIError != nil {
		shouldBanChannel = service.ShouldDisableChannel(result.newAPIError)
	}

	if common.AutomaticDisableChannelEnabled && result.localErr == nil && !shouldBanChannel {
		if milliseconds > disableThreshold {
			// The reason is stored with the channel and sent in the disable
			// notice; no request states a language here.
			err := errors.New(i18n.Translate("", i18n.MsgChannelResponseTimeExceeded, map[string]any{
				"Seconds":   fmt.Sprintf("%.2f", float64(milliseconds)/1000.0),
				"Threshold": fmt.Sprintf("%.2f", float64(disableThreshold)/1000.0),
			}))
			newAPIError = types.NewOpenAIError(err, types.ErrorCodeChannelResponseTimeExceeded, http.StatusRequestTimeout)
			shouldBanChannel = true
		}
	}
	if newAPIError == nil && result.localErr != nil {
		newAPIError = types.NewError(result.localErr, types.ErrorCodeGetChannelFailed)
	}

	if newAPIError == nil {
		summary.Succeeded++
	} else {
		summary.Failed++
	}

	shouldProcessChannelError := allowDisable && isChannelEnabled && shouldBanChannel && channel.GetAutoBan()
	if (newAPIError != nil || result.localErr != nil) && !shouldProcessChannelError {
		recordChannelTestResultError(result, channel, newAPIError, false)
	}
	if shouldProcessChannelError {
		processChannelErrorWithRetry(result.context, *types.NewChannelError(channel.Id, channel.Type, channel.Name, channel.ChannelInfo.IsMultiKey, common.GetContextKeyString(result.context, constant.ContextKeyChannelKey), channel.GetAutoBan()), newAPIError, false)
		summary.Disabled++
	}

	if result.localErr == nil && !isChannelEnabled && service.ShouldEnableChannel(newAPIError, channel.Status) {
		allowEnable, enableErr := channelMonitorAllowsHealthCheckAutoEnable(channel.Id)
		if enableErr != nil {
			common.SysLog(fmt.Sprintf("渠道 #%d 健康检查自动启用条件校验失败：%v", channel.Id, enableErr))
		} else if allowEnable {
			service.EnableChannel(channel.Id, common.GetContextKeyString(result.context, constant.ContextKeyChannelKey), channel.Name)
			summary.Enabled++
		}
	}

	channel.UpdateResponseTime(milliseconds)
	return summary
}

// runChannelTestWorkers executes independent channel tests with bounded
// concurrency. Results and progress are reduced by the caller goroutine, so
// summary counts and the progress reporter remain serialized.
func runChannelTestWorkers(
	ctx context.Context,
	channels []*model.Channel,
	concurrency int,
	run func(context.Context, *model.Channel) channelTestSummary,
	report func(processed, total int),
) channelTestSummary {
	if ctx == nil {
		ctx = context.Background()
	}
	total := len(channels)
	if report != nil {
		report(0, total)
	}
	if total == 0 {
		return channelTestSummary{}
	}

	workerCount := min(operation_setting.NormalizeChannelTestConcurrency(concurrency), total)
	jobs := make(chan *model.Channel)
	results := make(chan channelTestSummary)

	var workers sync.WaitGroup
	workers.Add(workerCount)
	for range workerCount {
		go func() {
			defer workers.Done()
			for {
				select {
				case <-ctx.Done():
					return
				case channel, ok := <-jobs:
					if !ok {
						return
					}
					if ctx.Err() != nil {
						return
					}

					result := channelTestSummary{}
					if channel != nil && channel.Status != common.ChannelStatusManuallyDisabled {
						result = run(ctx, channel)
					}

					results <- result

					if common.RequestInterval > 0 {
						select {
						case <-ctx.Done():
							return
						case <-time.After(common.RequestInterval):
						}
					}
				}
			}
		}()
	}

	go func() {
		defer close(jobs)
		for _, channel := range channels {
			select {
			case <-ctx.Done():
				return
			case jobs <- channel:
			}
		}
	}()

	go func() {
		workers.Wait()
		close(results)
	}()

	summary := channelTestSummary{}
	processed := 0
	for result := range results {
		summary.Tested += result.Tested
		summary.Succeeded += result.Succeeded
		summary.Failed += result.Failed
		summary.Disabled += result.Disabled
		summary.Enabled += result.Enabled
		processed++
		if report != nil && ctx.Err() == nil {
			report(processed, total)
		}
	}
	return summary
}

// performChannelTests runs channel health checks with the configured bounded
// concurrency and honors cancellation when a system-task runner loses its
// lease.
func performChannelTests(ctx context.Context, channels []*model.Channel, testUserID int, allowDisable bool, concurrency int, report func(processed, total int)) channelTestSummary {
	if ctx == nil {
		ctx = context.Background()
	}
	disableThreshold := int64(common.ChannelDisableThreshold * 1000)
	if disableThreshold == 0 {
		disableThreshold = 10000000 // an impossible value
	}
	return runChannelTestWorkers(
		ctx,
		channels,
		concurrency,
		func(ctx context.Context, channel *model.Channel) channelTestSummary {
			return testChannelForHealthCheck(ctx, channel, testUserID, allowDisable, disableThreshold)
		},
		report,
	)
}

// runChannelTestTask runs one synchronous channel test cycle for the system task
// runner (both the scheduled job and the manual "test all channels" trigger go
// through here). It honors ctx cancellation so a runner that loses its lease
// stops promptly. mode selects the channel set: an empty mode falls back to the
// configured monitor ChannelTestMode (scheduled behavior), while a manual
// trigger passes ChannelTestModeScheduledAll to test every channel. When notify
// is set, the administrators who receive channel notices are notified on
// completion. Cross-instance execution is guarded by the system task per-type
// lock, so no process-local guard is needed.
func runChannelTestTask(ctx context.Context, mode string, notify bool, report func(processed, total int)) (channelTestSummary, error) {
	testUserID, err := resolveChannelTestUserID(nil)
	if err != nil {
		return channelTestSummary{}, err
	}
	channels, err := model.GetAllChannels(0, 0, true, false)
	if err != nil {
		return channelTestSummary{}, err
	}
	if strings.TrimSpace(mode) == "" {
		mode = operation_setting.GetMonitorSetting().ChannelTestMode
	}
	selected := selectChannelsForAutomaticTest(channels, mode)
	allowDisable := mode != operation_setting.ChannelTestModePassiveRecovery
	concurrency := operation_setting.GetMonitorSetting().ChannelTestConcurrency
	summary := performChannelTests(ctx, selected, testUserID, allowDisable, concurrency, report)
	if notify && (ctx == nil || ctx.Err() == nil) {
		service.NotifyChannelWatchers(dto.NotifyTypeChannelTest, func(lang string) (string, string) {
			return i18n.Translate(lang, i18n.MsgChannelTestCompletedSubject), i18n.Translate(lang, i18n.MsgChannelTestCompletedContent)
		})
	}
	return summary, nil
}

func selectChannelsForAutomaticTest(channels []*model.Channel, mode string) []*model.Channel {
	selected := make([]*model.Channel, 0, len(channels))
	for _, channel := range channels {
		if channel.Status == common.ChannelStatusManuallyDisabled {
			continue
		}
		if mode == operation_setting.ChannelTestModeAutoBanOnly && !channel.GetAutoBan() {
			continue
		}
		if mode == operation_setting.ChannelTestModePassiveRecovery && channel.Status != common.ChannelStatusAutoDisabled {
			continue
		}
		selected = append(selected, channel)
	}
	return selected
}

// TestAllChannels enqueues a channel_test system task instead of running the
// test loop inline. If any channel_test task is already active, the manual run is
// rejected so the caller does not mistake a scheduled run for this manual one.
func TestAllChannels(c *gin.Context) {
	task, created, err := service.EnqueueSystemTask(model.SystemTaskTypeChannelTest, channelTestTaskPayload{
		Trigger: model.ChannelStatusProbeTriggerManual,
		Mode:    operation_setting.ChannelTestModeScheduledAll,
		Notify:  true,
	})
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if !created {
		msg := common.NewMessage("A channel test task is already running or queued. Cannot start this manual task")
		common.ApiErrorStatus(c, http.StatusConflict, msg, gin.H{"data": gin.H{
			"task_id": task.TaskID,
			"status":  task.Status,
			"type":    task.Type,
		}})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data": gin.H{
			"task_id": task.TaskID,
			"status":  task.Status,
		},
	})
}
