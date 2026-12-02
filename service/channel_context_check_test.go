package service

import (
	"context"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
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
	config := ChannelContextCheckConfig{Enabled: true, WindowMinutes: 5, MaxChecks: 3, AnomalyCount: 2, RetentionDays: 7}
	require.NoError(t, SaveChannelContextCheckConfig(ctx, config))
	active, err := GetChannelContextCheckConfig(ctx)
	require.NoError(t, err)
	contextChecks.config.Store(&active)

	const body = `{"model":"gpt-6.2-sol","input":"a synthetic request"}`
	const terminal = `{"response":{"usage":{"input_tokens":361906,"attribution":{"items":{"msg":{"input_tokens":220777}},"request_fields":{"instructions":{"input_tokens":5414}}}}}}`
	for i, requestID := range []string{"a", "b", "c"} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest("POST", "/v1/responses", nil)
		req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		info := &relaycommon.RelayInfo{RequestId: requestID, ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 77}}
		BeginChannelContextCheck(c, info, req, nil)
		sent, err := io.ReadAll(req.Body)
		require.NoError(t, err)
		assert.Equal(t, body, string(sent))
		if i == 2 {
			RecordChannelContextCheck(c, "chat_completions", "gpt-6.2-sol", requestID, 350000, nil, "")
		} else {
			RecordChannelContextCheck(c, "responses", "gpt-6.2-sol", requestID, 361906, []byte(terminal), "response.usage")
		}
		// A repeated terminal event for one physical attempt is ignored.
		RecordChannelContextCheck(c, "responses", "gpt-6.2-sol", requestID, 361906, []byte(terminal), "response.usage")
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
	assert.Equal(t, 1, report.Rows[1].Inconclusive)
	assert.False(t, report.Rows[1].RepeatedEstimate)
	require.Len(t, report.Recent, 3)
	detail, err := GetChannelContextCheckReport(ctx, ChannelContextCheckFilter{ChannelID: 77, Model: "gpt-6.2-sol", Protocol: "responses"})
	require.NoError(t, err)
	assert.Len(t, detail.Recent, 2)
	entries, err := client.ZRange(ctx, contextCheckSamplesKey, 0, -1).Result()
	require.NoError(t, err)
	for _, entry := range entries {
		assert.NotContains(t, entry, "a synthetic request")
	}

	stale := contextCheckSample{ChannelID: 78, At: time.Now().Add(-48 * time.Hour).Unix()}
	raw, err := common.Marshal(stale)
	require.NoError(t, err)
	require.NoError(t, client.ZAdd(ctx, contextCheckSamplesKey, &redis.Z{Score: float64(stale.At), Member: raw}).Err())
	retained, err := GetChannelContextCheckReport(ctx, ChannelContextCheckFilter{})
	require.NoError(t, err)
	assert.Greater(t, retained.SummarySince, stale.At)
	assert.LessOrEqual(t, retained.SummarySince, report.Recent[0].At)
	assert.Contains(t, retained.Recent, stale)
	assert.Len(t, retained.Rows, 2)
	config.RetentionDays = 1
	require.NoError(t, SaveChannelContextCheckConfig(ctx, config))
	cardinality, err := client.ZCard(ctx, contextCheckSamplesKey).Result()
	require.NoError(t, err)
	assert.EqualValues(t, 3, cardinality)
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
