package service

import (
	"context"
	"io"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/tokenkit"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestChannelContextCheckSamples(t *testing.T) {
	server := miniredis.RunT(t)
	server.SetTime(time.Now())
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	enabled, savedRead, savedWrite := common.RedisEnabled, common.RDBMonitorRead, common.RDBMonitorWrite
	common.RedisEnabled, common.RDBMonitorRead, common.RDBMonitorWrite = true, client, client
	t.Cleanup(func() {
		common.RedisEnabled, common.RDBMonitorRead, common.RDBMonitorWrite = enabled, savedRead, savedWrite
		contextChecks.config.Store(nil)
		contextChecks.localMu.Lock()
		delete(contextChecks.local, 77)
		contextChecks.localMu.Unlock()
		_ = client.Close()
	})
	ctx := context.Background()
	defaults, err := GetChannelContextCheckConfig(ctx)
	require.NoError(t, err)
	assert.Equal(t, 3, defaults.RetentionDays)

	config := ChannelContextCheckConfig{Enabled: true, WindowMinutes: 5, MaxChecks: 3, AnomalyCount: 2, RetentionDays: 7}
	require.NoError(t, SaveChannelContextCheckConfig(ctx, config))
	active, err := GetChannelContextCheckConfig(ctx)
	require.NoError(t, err)
	assert.Equal(t, 7, active.RetentionDays)

	const body = `{"model":"gpt-6.2-sol","input":"a synthetic request"}`
	const chatBody = `{"model":"gpt-6.2-sol","messages":[{"role":"user","content":"a synthetic request"}]}`
	const terminal = `{"type":"response.completed","response":{"status":"completed","model":"gpt-6.2-sol","output":[{"type":"message","content":[{"type":"output_text","text":"Hello world"}]}],"usage":{"input_tokens":361906,"output_tokens":1002,"output_tokens_details":{"reasoning_tokens":0},"attribution":{"items":{"msg":{"input_tokens":220777}},"request_fields":{"instructions":{"input_tokens":5414}}}}}}`
	var completed dto.ResponsesStreamResponse
	require.NoError(t, common.UnmarshalJsonStr(terminal, &completed))
	for i, requestID := range []string{"a", "b", "c"} {
		path, requestBody := "/v1/responses", body
		if i == 2 {
			path, requestBody = "/v1/chat/completions", chatBody
		}
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest("POST", path, nil)
		req := httptest.NewRequest("POST", path, strings.NewReader(requestBody))
		req.Header.Set("Content-Type", "application/json")
		info := &relaycommon.RelayInfo{RequestId: requestID, ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 77}}
		BeginChannelContextCheck(c, info, req, nil)
		sent, err := io.ReadAll(req.Body)
		require.NoError(t, err)
		assert.Equal(t, requestBody, string(sent))
		if i == 2 {
			AppendChannelContextCheckStreamResponse(c, "chat_completions",
				`{"choices":[{"index":0,"delta":{"content":"private output fixture"},"finish_reason":"stop"}],"obfuscation":"`+strings.Repeat("x", contextCheckMaxBody)+`"}`)
			AppendChannelContextCheckStreamResponse(c, "chat_completions",
				`{"choices":[],"usage":{"prompt_tokens":12,"completion_tokens":50000,"completion_tokens_details":{"reasoning_tokens":10000}}}`)
			RecordChatChannelContextCheckStream(c, "gpt-6.2-sol", requestID, 12, false)
		} else {
			RecordResponsesChannelContextCheck(c, completed.Response, []byte(terminal), "response.usage")
		}
		// A repeated terminal event for one physical attempt is ignored.
		RecordResponsesChannelContextCheck(c, completed.Response, []byte(terminal), "response.usage")
		require.Len(t, contextChecks.jobs, 1)
		processContextCheck(ctx, <-contextChecks.jobs)
		<-contextChecks.slots
		EndChannelContextCheck(c)
	}

	// Bypass local admission to model a second gateway writing to the same Redis.
	processContextCheck(ctx, &contextCheckCandidate{config: &active, sample: contextCheckSample{
		ChannelID: 77, RequestID: "another-instance", Protocol: "responses", Model: "gpt-6.2-sol", Reported: 360000, At: time.Now().Unix(),
	}})
	report, err := GetChannelContextCheckReport(ctx, ChannelContextCheckFilter{})
	require.NoError(t, err)
	require.Len(t, report.Rows, 2)
	assert.Equal(t, 2, report.Rows[0].AttributionAnomalies)
	assert.True(t, report.Rows[0].RepeatedAttribution)
	assert.Equal(t, 135715, report.Rows[0].MaxDifference)
	assert.Equal(t, 2, report.Rows[0].OutputEstimateAnomalies)
	assert.True(t, report.Rows[0].RepeatedOutputEstimate)
	assert.Equal(t, 1000, report.Rows[0].MaxOutputDifference)
	chat := report.Rows[1]
	require.Equal(t, "chat_completions", chat.Protocol)
	assert.Equal(t, 1, chat.EstimateChecks)
	assert.Zero(t, chat.EstimateAnomalies)
	assert.Equal(t, 1, chat.OutputEstimateChecks)
	assert.Equal(t, 1, chat.OutputEstimateAnomalies)
	assert.False(t, chat.RepeatedOutputEstimate)
	require.Len(t, report.Recent, 3)
	detail, err := GetChannelContextCheckReport(ctx, ChannelContextCheckFilter{ChannelID: 77, Model: "gpt-6.2-sol", Protocol: "responses"})
	require.NoError(t, err)
	assert.Len(t, detail.Recent, 2)
	entries, err := client.ZRange(ctx, contextCheckSamplesKey, 0, -1).Result()
	require.NoError(t, err)
	for _, entry := range entries {
		assert.NotContains(t, entry, "a synthetic request")
		assert.NotContains(t, entry, "private output fixture")
	}

	stale := contextCheckSample{ChannelID: 78, At: time.Now().Add(-48 * time.Hour).Unix()}
	raw, err := common.Marshal(stale)
	require.NoError(t, err)
	require.NoError(t, client.ZAdd(ctx, contextCheckSamplesKey, &redis.Z{Score: float64(stale.At), Member: raw}).Err())
	retained, err := GetChannelContextCheckReport(ctx, ChannelContextCheckFilter{})
	require.NoError(t, err)
	assert.Greater(t, retained.SummarySince, stale.At)
	assert.LessOrEqual(t, retained.SummarySince, report.Recent[0].At)
	assert.NotContains(t, retained.Recent, stale, "inconclusive samples must not displace anomalies")
	assert.Len(t, retained.Rows, 2)
	config.RetentionDays = 1
	require.NoError(t, SaveChannelContextCheckConfig(ctx, config))
	cardinality, err := client.ZCard(ctx, contextCheckSamplesKey).Result()
	require.NoError(t, err)
	assert.EqualValues(t, 3, cardinality)
}

func TestChannelContextCheckFiltersBeforeSampleLimit(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	enabled, savedRead := common.RedisEnabled, common.RDBMonitorRead
	common.RedisEnabled, common.RDBMonitorRead = true, client
	t.Cleanup(func() {
		common.RedisEnabled, common.RDBMonitorRead = enabled, savedRead
		require.NoError(t, client.Close())
	})
	now := time.Now().Unix()
	sample := contextCheckSample{ChannelID: 7, Protocol: "responses", Model: "gpt-4.1", At: now - 101, Method: "estimate", Anomaly: true, RequestID: "older-anomaly"}
	entries := make([]*redis.Z, 0, 101)
	for i := range 101 {
		if i > 0 {
			sample.Anomaly = false
			sample.Method = ""
			sample.RequestID = strconv.Itoa(i)
			sample.At++
		}
		data, err := common.Marshal(sample)
		require.NoError(t, err)
		entries = append(entries, &redis.Z{Score: float64(sample.At), Member: data})
	}
	require.NoError(t, client.ZAdd(t.Context(), contextCheckSamplesKey, entries...).Err())
	report, err := GetChannelContextCheckReport(t.Context(), ChannelContextCheckFilter{})
	require.NoError(t, err)
	require.Len(t, report.Rows, 1)
	assert.Equal(t, 101, report.Rows[0].Checked)
	assert.Equal(t, 100, report.Rows[0].Inconclusive)
	require.Len(t, report.Recent, 1)
	assert.Equal(t, "older-anomaly", report.Recent[0].RequestID)
	filter := ChannelContextCheckFilter{ChannelID: 7, Model: sample.Model, Protocol: sample.Protocol, Result: "anomaly"}
	detail, err := GetChannelContextCheckReport(t.Context(), filter)
	require.NoError(t, err)
	assert.Equal(t, report.Recent, detail.Recent)
	filter.Result = "inconclusive"
	unknown, err := GetChannelContextCheckReport(t.Context(), filter)
	require.NoError(t, err)
	assert.Len(t, unknown.Recent, 100)
}

func TestChannelContextCheckOutputEstimates(t *testing.T) {
	for _, test := range []struct {
		name, protocol, model, path, body string
		stream                            bool
		reported, reasoning               int
		visible                           string
		anomaly                           bool
		reason                            string
	}{
		{
			name: "chat text", protocol: "chat_completions", model: "gpt-4.1", path: "usage", stream: false,
			body:     `{"choices":[{"index":0,"message":{"content":"Hello world"}}],"usage":{"completion_tokens":1002}}`,
			reported: 1002, reasoning: 0, visible: "Hello world", anomaly: true, reason: "",
		},
		{
			name: "chat stream", protocol: "chat_completions", model: "gpt-4.1", path: "usage", stream: true,
			body: `{"choices":[{"index":0,"delta":{"content":"Hel"}}]}
{"choices":[{"index":0,"delta":{"content":"lo world"},"finish_reason":"stop"}]}
{"choices":[],"usage":{"completion_tokens":2}}`,
			reported: 2, reasoning: 0, visible: "Hello world", anomaly: false, reason: "",
		},
		{
			name: "chat stream ends before all choices finish", protocol: "chat_completions", model: "gpt-4.1", path: "usage", stream: true,
			body: `{"choices":[{"index":0,"delta":{"content":"first"},"finish_reason":"stop"},{"index":1,"delta":{"content":"partial"}}]}
{"choices":[],"usage":{"completion_tokens":1500}}`,
			reported: 1500, reason: "response_unavailable",
		},
		{
			name: "chat content filtered", protocol: "chat_completions", model: "gpt-4.1", path: "usage",
			body:     `{"choices":[{"message":{"content":"Partial text"},"finish_reason":"content_filter"}],"usage":{"completion_tokens":1500}}`,
			reported: 1500, reason: "unsupported_output",
		},
		{
			name: "output above the capture limit keeps reported usage", protocol: "chat_completions", model: "gpt-4.1", stream: true,
			body: `{"choices":[{"index":0,"delta":{"content":"` + strings.Repeat("x", contextCheckMaxBody+1) + `"},"finish_reason":"stop"}]}
{"choices":[],"usage":{"completion_tokens":20000}}`,
			reported: 20000, reason: "response_unavailable",
		},
		{
			name: "explicit zero", protocol: "chat_completions", model: "gpt-4.1", path: "usage", stream: false,
			body:     `{"choices":[{"index":0,"message":{"content":""}}],"usage":{"completion_tokens":0}}`,
			reported: 0, reasoning: 0, visible: "", anomaly: false, reason: "",
		},
		{
			name: "empty output with inflated usage", protocol: "chat_completions", model: "gpt-4.1", path: "usage",
			body:     `{"choices":[{"index":0,"message":{"content":""}}],"usage":{"completion_tokens":1000}}`,
			reported: 1000, anomaly: true,
		},
		{
			name: "Responses HTTP", protocol: "responses", model: "gpt-4.1", path: "usage", stream: false,
			body:     `{"output":[{"type":"message","content":[{"type":"output_text","text":"Hello world"}]}],"usage":{"output_tokens":2}}`,
			reported: 2, reasoning: 0, visible: "Hello world", anomaly: false, reason: "",
		},
		{
			name: "Responses terminal event", protocol: "responses", model: "gpt-6.2-sol", path: "response.usage", stream: false,
			body:     `{"type":"response.completed","response":{"output":[{"type":"reasoning","summary":[{"type":"summary_text","text":"Excluded summary"}]},{"type":"message","content":[{"type":"output_text","text":"Hello world"}]}],"usage":{"output_tokens":15002,"output_tokens_details":{"reasoning_tokens":15000}}}}`,
			reported: 15002, reasoning: 15000, visible: "Hello world", anomaly: false, reason: "",
		},
		{
			name: "Claude stream", protocol: "claude_messages", model: "claude-sonnet-5", path: "usage", stream: true,
			body: `{"type":"message_start","message":{"usage":{"output_tokens":0}}}
{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}
{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"Excluded summary"}}
{"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}
{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"Hello world"}}
{"type":"message_delta","usage":{"output_tokens":10004,"output_tokens_details":{"thinking_tokens":10000}}}
{"type":"message_stop"}`,
			reported: 10004, reasoning: 10000, visible: "Hello world", anomaly: false, reason: "",
		},
		{
			name: "Claude stream without final usage", protocol: "claude_messages", model: "claude-sonnet-5", path: "usage", stream: true,
			body: `{"type":"message_start","message":{"usage":{"output_tokens":0}}}
{"type":"message_delta"}
{"type":"message_stop"}`,
			reported: -1, reasoning: 0, visible: "", anomaly: false, reason: "usage_unavailable",
		},
		{
			name: "Claude stream refusal", protocol: "claude_messages", model: "claude-sonnet-5", stream: true,
			body: `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}
{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Partial text"}}
{"type":"message_delta","delta":{"stop_reason":"refusal"},"usage":{"output_tokens":1500}}
{"type":"message_stop"}`,
			reported: 1500, reason: "unsupported_output",
		},
		{
			name: "reasoning without breakdown", protocol: "claude_messages", model: "claude-sonnet-5", path: "usage", stream: false,
			body:     `{"content":[{"type":"redacted_thinking"},{"type":"text","text":"Hello world"}],"usage":{"output_tokens":15000}}`,
			reported: 15000, reasoning: 0, visible: "", anomaly: false, reason: "unsupported_output_reasoning",
		},
		{
			name: "invalid reasoning count", protocol: "responses", model: "gpt-6.2-sol", path: "usage", stream: false,
			body:     `{"output":[{"type":"reasoning"}],"usage":{"output_tokens":10,"output_tokens_details":{"reasoning_tokens":11}}}`,
			reported: 10, reasoning: 0, visible: "", anomaly: false, reason: "invalid_output_reasoning",
		},
		{
			name: "zero reasoning count with reasoning content", protocol: "chat_completions", model: "gpt-6.2-sol", path: "usage",
			body:     `{"choices":[{"message":{"content":"Hello world","reasoning_content":"Reasoning text"}}],"usage":{"completion_tokens":1002,"completion_tokens_details":{"reasoning_tokens":0}}}`,
			reported: 1002, reason: "invalid_output_reasoning",
		},
		{
			name: "multimodal output", protocol: "chat_completions", model: "gpt-4.1", path: "usage", stream: false,
			body:     `{"choices":[{"message":{"audio":{"transcript":"Hello world"}}}],"usage":{"completion_tokens":20000}}`,
			reported: 20000, reasoning: 0, visible: "", anomaly: false, reason: "unsupported_output",
		},
		{
			name: "hidden reasoning without breakdown", protocol: "chat_completions", model: "gpt-6.2-sol", path: "usage",
			body:     `{"choices":[{"message":{"content":"Hello world"}}],"usage":{"completion_tokens":15002}}`,
			reported: 15002, reason: "unsupported_output_reasoning",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			var captured contextCheckOutputCapture
			if test.stream {
				for frame := range strings.SplitSeq(test.body, "\n") {
					captured.observeStream(test.protocol, frame)
				}
			} else {
				captured.observeResponse(test.protocol, []byte(test.body), test.path)
			}
			output := captured.estimate(test.protocol, test.model)
			require.Equal(t, test.reason, output.Reason)
			if test.reported < 0 {
				assert.Nil(t, output.Reported)
			} else {
				require.NotNil(t, output.Reported)
				assert.Equal(t, test.reported, *output.Reported)
			}
			assert.Equal(t, test.reasoning, output.Reasoning)
			assert.Equal(t, test.anomaly, output.Anomaly)
			if test.reason == "" {
				require.NotNil(t, output.Reference)
				reference := tokenkit.Count(test.model, test.visible)
				assert.Equal(t, reference, *output.Reference)
				assert.Equal(t, test.reported-test.reasoning-reference, output.Difference)
			} else {
				assert.Nil(t, output.Reference)
			}
		})
	}
}

func TestChannelContextCheckEstimates(t *testing.T) {
	for _, test := range []struct {
		name, protocol, model, body, reason string
	}{
		{"OpenAI tools", "chat_completions", "gpt-6.2-sol", `{"messages":[{"role":"user","content":"read the status"}],"tools":[{"type":"function","function":{"name":"check_status","parameters":{"type":"object"}}}]}`, ""},
		{"Claude tool result", "claude_messages", "claude-sonnet-5", `{"system":"test","messages":[{"role":"user","content":[{"type":"tool_result","tool_use_id":"tool_1","content":"read the status"}]}]}`, ""},
		{"Responses history", "responses", "gpt-6.2-sol", `{"input":[{"role":"user","content":"earlier turn"}],"instructions":"reply"}`, ""},
		{"Stored response", "responses", "gpt-6.2-sol", `{"input":"hi","previous_response_id":"resp_external"}`, "stateful_input"},
		{"Claude document", "claude_messages", "claude-sonnet-5", `{"messages":[{"role":"user","content":[{"type":"document","source":{}}]}]}`, "unsupported_input"},
	} {
		t.Run(test.name, func(t *testing.T) {
			count, reason := estimateChannelContext([]byte(test.body), test.protocol, test.model)
			assert.Equal(t, test.reason, reason)
			if test.reason == "" {
				assert.Positive(t, count)
				sample := contextCheckSample{Reported: 350000, Method: "estimate", Reference: count}
				sample.classify()
				assert.True(t, sample.Anomaly)
			} else {
				assert.Zero(t, count)
			}
		})
	}
}
