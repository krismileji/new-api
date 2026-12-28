package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	relaytypes "github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/setting/operation_setting"

	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEmitChannelMonitorSuccessEventSkipsGenericChannelTestEmission(t *testing.T) {
	_, client := useChannelMonitorPublisherRedis(t)

	ctx, _ := gin.CreateTestContext(nil)
	ctx.Set("channel_test", true)
	info := &relaycommon.RelayInfo{
		OriginModelName: "model-a",
		IsChannelTest:   true,
		StartTime:       time.Now(),
		ChannelMeta:     &relaycommon.ChannelMeta{ChannelId: 7},
	}

	status := EmitChannelMonitorSuccessEvent(ctx, info, ChannelMonitorSuccessEventInput{})

	assert.Equal(t, ChannelMonitorEventPublishStatusInvalid, status)
	exists, err := client.Exists(context.Background(), ChannelMonitorRedisEventStream).Result()
	require.NoError(t, err)
	assert.Zero(t, exists)
}

func TestEmitChannelMonitorSuccessEventUsesAttemptPerformanceTiming(t *testing.T) {
	_, client := useChannelMonitorPublisherRedis(t)

	ctx, _ := gin.CreateTestContext(nil)
	completedAt := time.Unix(1000, 0)
	attemptStartedAt := completedAt.Add(-2500 * time.Millisecond)
	firstResponseAt := attemptStartedAt.Add(500 * time.Millisecond)
	BeginChannelMonitorPerformanceAttempt(ctx, attemptStartedAt)
	timing := RelayPerformanceTiming{
		CompletedAt:       completedAt,
		AttemptDurationMs: 9999,
	}
	info := &relaycommon.RelayInfo{
		OriginModelName:   "model-c",
		RelayMode:         relayconstant.RelayModeChatCompletions,
		Request:           &dto.GeneralOpenAIRequest{},
		StartTime:         completedAt.Add(-10 * time.Second),
		FirstResponseTime: firstResponseAt,
		IsStream:          true,
		ChannelMeta:       &relaycommon.ChannelMeta{ChannelId: 9},
	}

	status := EmitChannelMonitorSuccessEvent(ctx, info, ChannelMonitorSuccessEventInput{
		CompletionTokens:  100,
		PerformanceTiming: &timing,
	})
	require.Equal(t, ChannelMonitorEventPublishStatusQueued, status)
	var messages []redis.XMessage
	require.Eventually(t, func() bool {
		var err error
		messages, err = client.XRange(context.Background(), ChannelMonitorRedisEventStream, "-", "+").Result()
		return err == nil && len(messages) == 1
	}, time.Second, time.Millisecond)
	require.Len(t, messages, 1)
	event, err := model.UnmarshalChannelMonitorEvent([]byte(fmt.Sprint(
		messages[0].Values[ChannelMonitorRedisEventFieldPayload],
	)))
	require.NoError(t, err)
	require.NotNil(t, event.FirstTokenMs)
	assert.InDelta(t, 500, *event.FirstTokenMs, 1e-9)
	assert.True(t, event.TextGeneration)
	require.NotNil(t, event.TPS)
	assert.InDelta(t, 50, *event.TPS, 1e-9)
	require.NotNil(t, event.AttemptDurationMs)
	assert.Equal(t, int64(2500), *event.AttemptDurationMs)
}

func TestEmitChannelMonitorSuccessEventWithCanceledRequestOnlyQueues(t *testing.T) {
	useChannelMonitorEventPublishStatsIsolation(t)
	writer := newChannelMonitorEventWriter(nil, channelMonitorEventWriterConfig{
		QueueCapacity: 1,
		MaxAttempts:   1,
	})
	setChannelMonitorEventWriterForTest(t, writer)
	t.Cleanup(writer.cancelRun)

	ctx, _ := gin.CreateTestContext(nil)
	request := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	requestContext, cancel := context.WithCancel(request.Context())
	cancel()
	ctx.Request = request.WithContext(requestContext)
	info := &relaycommon.RelayInfo{
		OriginModelName: "model-canceled",
		StartTime:       time.Now(),
		ChannelMeta:     &relaycommon.ChannelMeta{ChannelId: 10},
	}

	status := EmitChannelMonitorSuccessEvent(ctx, info, ChannelMonitorSuccessEventInput{})

	assert.Equal(t, ChannelMonitorEventPublishStatusQueued, status)
	require.Len(t, writer.queue, 1)
	item := <-writer.queue
	assert.Equal(t, 10, item.event.ChannelId)
	assert.Equal(t, "model-canceled", item.event.ModelName)
	publishStats := GetChannelMonitorEventPublishStats()
	assert.Zero(t, publishStats.PublishedEvents)
	assert.Zero(t, publishStats.FailedEvents)
	assert.Zero(t, publishStats.TimeoutEvents)
}

func TestChannelMonitorSettledStreamOutcome(t *testing.T) {
	useChannelMonitorEventPublishStatsIsolation(t)
	writer := newChannelMonitorEventWriter(nil, channelMonitorEventWriterConfig{QueueCapacity: 1, MaxAttempts: 1})
	setChannelMonitorEventWriterForTest(t, writer)
	t.Cleanup(writer.cancelRun)
	for _, tc := range []struct {
		name     string
		terminal string
		end      relaycommon.StreamEndReason
		cancel   bool
		want     model.ChannelMonitorEventOutcome
	}{
		{"failure after partial output", "response.failed", relaycommon.StreamEndReasonEOF, false, model.ChannelMonitorEventOutcomeFailure},
		{"failed JSON with usage", "failed", "", false, model.ChannelMonitorEventOutcomeFailure},
		{"upstream timeout", "", relaycommon.StreamEndReasonTimeout, false, model.ChannelMonitorEventOutcomeFailure},
		{"missing terminal", "", relaycommon.StreamEndReasonEOF, false, model.ChannelMonitorEventOutcomeFailure},
		{"protocol cancellation", "response.cancelled", relaycommon.StreamEndReasonEOF, false, model.ChannelMonitorEventOutcomeCanceled},
		{"alternate cancellation", "response.canceled", relaycommon.StreamEndReasonEOF, false, model.ChannelMonitorEventOutcomeCanceled},
		{"client disconnected", "", relaycommon.StreamEndReasonClientGone, false, model.ChannelMonitorEventOutcomeCanceled},
		{"cancel during read", "", relaycommon.StreamEndReasonScannerErr, true, model.ChannelMonitorEventOutcomeCanceled},
		{"failure received during cancellation", "response.failed", relaycommon.StreamEndReasonScannerErr, true, model.ChannelMonitorEventOutcomeCanceled},
		{"cancel after completion", "response.completed", relaycommon.StreamEndReasonDone, true, model.ChannelMonitorEventOutcomeSuccess},
		{"output limit", "max_output_tokens", relaycommon.StreamEndReasonEOF, false, model.ChannelMonitorEventOutcomeSuccess},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			requestCtx, cancel := context.WithCancel(t.Context())
			defer cancel()
			ctx.Request = httptest.NewRequestWithContext(requestCtx, http.MethodPost, "/v1/responses", nil)
			info := &relaycommon.RelayInfo{
				ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 7}, StartTime: time.Now(),
				OriginModelName: "model-a", RelayMode: relayconstant.RelayModeResponses,
			}
			if tc.terminal == "failed" {
				ObserveResponsesJSON(info, &dto.OpenAIResponsesResponse{
					Status: []byte(`"failed"`), Error: map[string]any{"code": "server_error"},
					Usage: &dto.Usage{InputTokens: 10, OutputTokens: 7},
				}, nil)
			} else {
				info.IsStream = true
				info.StreamStatus = relaycommon.NewStreamStatus()
				info.StreamStatus.RequireTerminal()
				if tc.terminal == "max_output_tokens" {
					info.StreamStatus.MarkIncomplete(tc.terminal)
				} else if tc.terminal != "" {
					ObserveResponsesOutcome(info, &dto.ResponsesStreamResponse{Type: tc.terminal})
				}
				info.StreamStatus.SetEndReason(tc.end, nil)
			}
			if tc.cancel {
				cancel()
			}
			status := EmitChannelMonitorSuccessEvent(ctx, info, ChannelMonitorSuccessEventInput{CompletionTokens: 7})
			require.Equal(t, ChannelMonitorEventPublishStatusQueued, status)
			require.Len(t, writer.queue, 1)
			event := (<-writer.queue).event
			require.NoError(t, event.Validate())
			assert.Equal(t, tc.want, event.Outcome)
			if !info.IsStream {
				assert.False(t, event.IsStream)
				assert.Equal(t, "server_error", event.ErrorCode)
			}
			assert.True(t, event.IsFinalAttempt)
			require.NotNil(t, event.CompletionTokens)
			assert.Equal(t, int64(7), *event.CompletionTokens)
			assert.Equal(t, tc.want != model.ChannelMonitorEventOutcomeCanceled, event.SchedulingEligible)
			assert.Equal(t, tc.want == model.ChannelMonitorEventOutcomeFailure, event.RuntimeProtectionEligible)
			delta, _ := channelMonitorRedisSharedEventDeltaFromEvent(event)
			assert.Equal(t, tc.want == model.ChannelMonitorEventOutcomeFailure, delta.Integers[channelMonitorRedisSharedMetricActualFailure] == 1)
			assert.Equal(t, tc.want == model.ChannelMonitorEventOutcomeFailure, delta.Integers[channelMonitorRedisSharedMetricFinalFailure] == 1)
			assert.Equal(t, tc.want == model.ChannelMonitorEventOutcomeSuccess, delta.Integers[channelMonitorRedisSharedMetricFinalSuccess] == 1)
		})
	}
}

func TestChannelMonitorClientCancellationDuringUpstreamError(t *testing.T) {
	useChannelMonitorEventPublishStatsIsolation(t)
	writer := newChannelMonitorEventWriter(nil, channelMonitorEventWriterConfig{QueueCapacity: 1, MaxAttempts: 1})
	setChannelMonitorEventWriterForTest(t, writer)
	t.Cleanup(writer.cancelRun)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	requestCtx, cancel := context.WithCancel(t.Context())
	ctx.Request = httptest.NewRequestWithContext(requestCtx, http.MethodPost, "/v1/responses", nil)
	cancel()
	err := relaytypes.NewErrorWithStatusCode(errors.New("upstream read interrupted"), relaytypes.ErrorCodeBadResponse, http.StatusBadGateway)
	status := EmitChannelMonitorFailureEvent(ctx, 7, "model-a", err, false, true, false, true, true, nil)
	require.Equal(t, ChannelMonitorEventPublishStatusQueued, status)
	require.Len(t, writer.queue, 1)
	event := (<-writer.queue).event
	assert.Equal(t, model.ChannelMonitorEventOutcomeCanceled, event.Outcome)
	assert.False(t, event.SchedulingEligible)
	assert.False(t, event.RuntimeProtectionEligible)
}

func TestChannelMonitorEventSourcePrefersGroupProbe(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Set(model.ChannelMonitorGroupProbeLogKey, true)
	ctx.Set(model.ChannelMonitorStatusProbeLogKey, true)

	assert.Equal(t, model.ChannelMonitorEventSourceGroupProbe, channelMonitorEventSource(ctx))
}

func TestEmitChannelMonitorFailureEventExcludesBypassed429FromScheduling(t *testing.T) {
	useChannelMonitorEventPublishStatsIsolation(t)
	writer := newChannelMonitorEventWriter(nil, channelMonitorEventWriterConfig{
		QueueCapacity: 1,
		MaxAttempts:   1,
	})
	setChannelMonitorEventWriterForTest(t, writer)
	t.Cleanup(writer.cancelRun)
	ClearChannelRateLimitBypasses()
	t.Cleanup(ClearChannelRateLimitBypasses)
	_, err := UpdateChannelRateLimitBypass(context.Background(), 21, "model-a", 60)
	require.NoError(t, err)
	rateLimitErr := relaytypes.NewErrorWithStatusCode(
		errors.New("upstream rate limited"),
		relaytypes.ErrorCodeBadResponseStatusCode,
		http.StatusTooManyRequests,
	)
	ctx, _ := gin.CreateTestContext(nil)

	status := EmitChannelMonitorFailureEvent(
		ctx, 21, "model-a", rateLimitErr, false, true, false, true, true, nil,
	)

	assert.Equal(t, ChannelMonitorEventPublishStatusQueued, status)
	require.Len(t, writer.queue, 1)
	item := <-writer.queue
	assert.False(t, item.event.SchedulingEligible)
	assert.False(t, item.event.RuntimeProtectionEligible)
}

func TestAlphaSearchUnsupportedEndpointDoesNotAffectChannelHealth(t *testing.T) {
	useChannelMonitorEventPublishStatsIsolation(t)
	writer := newChannelMonitorEventWriter(nil, channelMonitorEventWriterConfig{QueueCapacity: 1, MaxAttempts: 1})
	setChannelMonitorEventWriterForTest(t, writer)
	t.Cleanup(writer.cancelRun)
	oldAutoDisable, oldRanges := common.AutomaticDisableChannelEnabled, operation_setting.AutomaticDisableStatusCodeRanges
	common.AutomaticDisableChannelEnabled = true
	operation_setting.AutomaticDisableStatusCodeRanges = []operation_setting.StatusCodeRange{{Start: 500, End: 599}}
	t.Cleanup(func() {
		common.AutomaticDisableChannelEnabled, operation_setting.AutomaticDisableStatusCodeRanges = oldAutoDisable, oldRanges
	})

	for _, tc := range []struct {
		name, body  string
		status      int
		unsupported bool
	}{
		{"local channel type", "channel does not support /v1/alpha/search", 0, true},
		{"local missing route", "advanced custom channel does not support request path /v1/alpha/search for model model-a", 0, true},
		{"bare route 404", "404 page not found", http.StatusNotFound, true},
		{"method not allowed", "Method Not Allowed", http.StatusMethodNotAllowed, true},
		{"not implemented", "Not Implemented", http.StatusNotImplemented, true},
		{"explicit unsupported endpoint", `{"error":{"code":"unsupported_endpoint","message":"Search is disabled here"}}`, http.StatusBadRequest, true},
		{"model not found", `{"error":{"code":"model_not_found","message":"Model not found"}}`, http.StatusNotFound, false},
		{"upstream unavailable", `{"error":{"code":"upstream_error","message":"Service unavailable"}}`, http.StatusServiceUnavailable, false},
		{"transport timeout", "upstream request timed out", 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/alpha/search", nil)
			dispatched := tc.status != 0
			var err *relaytypes.NewAPIError
			if dispatched {
				err = RelayErrorHandler(ctx.Request.Context(), &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.body))}, false)
			} else {
				err = relaytypes.NewOpenAIError(errors.New(tc.body), relaytypes.ErrorCodeDoRequestFailed, http.StatusInternalServerError)
			}
			originalMessage, originalCode, originalStatus := err.Error(), err.GetErrorCode(), err.StatusCode
			err = ClassifyAlphaSearchError(err, dispatched)
			assert.Equal(t, originalMessage, err.Error())
			assert.Equal(t, originalCode, err.GetErrorCode())
			assert.Equal(t, originalStatus, err.StatusCode)
			assert.False(t, relaytypes.IsSkipRetryError(err))
			// A channel can map a 4xx upstream response to a 5xx client status.
			ResetStatusCode(err, `{"400":502,"404":502,"405":502}`)
			status := EmitChannelMonitorFailureEvent(ctx, 21, "model-a", err, false, true, false, dispatched, true, nil)
			require.Equal(t, ChannelMonitorEventPublishStatusQueued, status)
			event := (<-writer.queue).event
			assert.Equal(t, model.ChannelMonitorEventOutcomeFailure, event.Outcome)
			assert.Equal(t, !tc.unsupported, event.SchedulingEligible)
			assert.Equal(t, !tc.unsupported, event.RuntimeProtectionEligible)
			assert.Equal(t, !tc.unsupported, ShouldDisableChannel(err))
		})
	}
}

func TestChannelMonitorTextGenerationExcludesNonTextAndUnknownRequests(t *testing.T) {
	cases := []struct {
		name    string
		mode    int
		request dto.Request
		want    bool
	}{
		{"chat", relayconstant.RelayModeChatCompletions, &dto.GeneralOpenAIRequest{}, true},
		{"completion", relayconstant.RelayModeCompletions, &dto.GeneralOpenAIRequest{}, true},
		{"native messages", relayconstant.RelayModeUnknown, &dto.ClaudeRequest{}, true},
		{"responses text", relayconstant.RelayModeResponses, &dto.OpenAIResponsesRequest{}, true},
		{"gemini text", relayconstant.RelayModeGemini, &dto.GeminiChatRequest{}, true},
		{"chat text modality", relayconstant.RelayModeChatCompletions, &dto.GeneralOpenAIRequest{Modalities: []byte(`["text"]`)}, true},
		{"chat audio", relayconstant.RelayModeChatCompletions, &dto.GeneralOpenAIRequest{Modalities: []byte(`["text","audio"]`)}, false},
		{"chat image", relayconstant.RelayModeChatCompletions, &dto.GeneralOpenAIRequest{Modalities: []byte(`["image"]`)}, false},
		{"malformed modalities", relayconstant.RelayModeChatCompletions, &dto.GeneralOpenAIRequest{Modalities: []byte(`{}`)}, false},
		{"responses image tool", relayconstant.RelayModeResponses, &dto.OpenAIResponsesRequest{Tools: []byte(`[{"type":"image_generation"}]`)}, false},
		{"responses function tool", relayconstant.RelayModeResponses, &dto.OpenAIResponsesRequest{Tools: []byte(`[{"type":"function","name":"lookup"}]`)}, true},
		{"malformed tools", relayconstant.RelayModeResponses, &dto.OpenAIResponsesRequest{Tools: []byte(`{}`)}, false},
		{"gemini image", relayconstant.RelayModeGemini, &dto.GeminiChatRequest{GenerationConfig: dto.GeminiChatGenerationConfig{ResponseModalities: []string{"TEXT", "IMAGE"}}}, false},
		{"gemini audio", relayconstant.RelayModeGemini, &dto.GeminiChatRequest{GenerationConfig: dto.GeminiChatGenerationConfig{ResponseModalities: []string{"AUDIO"}}}, false},
		{"image route", relayconstant.RelayModeImagesGenerations, &dto.GeneralOpenAIRequest{}, false},
		{"audio route", relayconstant.RelayModeAudioSpeech, &dto.GeneralOpenAIRequest{}, false},
		{"video route", relayconstant.RelayModeVideoSubmit, nil, false},
		{"embedding route", relayconstant.RelayModeEmbeddings, &dto.GeneralOpenAIRequest{}, false},
		{"rerank route", relayconstant.RelayModeRerank, &dto.GeneralOpenAIRequest{}, false},
		{"missing request", relayconstant.RelayModeChatCompletions, nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, channelMonitorTextGeneration(&relaycommon.RelayInfo{RelayMode: tc.mode, Request: tc.request}))
		})
	}
	assert.False(t, channelMonitorTextGeneration(nil))
}
