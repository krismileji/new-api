package claude

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestClaudeResponsesContextCheckRecordsUpstreamInputWithCache(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	enabled, read, write := common.RedisEnabled, common.RDBMonitorRead, common.RDBMonitorWrite
	timeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	common.RedisEnabled, common.RDBMonitorRead, common.RDBMonitorWrite = true, client, client
	t.Cleanup(func() {
		common.RedisEnabled, common.RDBMonitorRead, common.RDBMonitorWrite = enabled, read, write
		constant.StreamingTimeout = timeout
		require.NoError(t, client.Close())
	})
	ctx, cancel := context.WithCancel(t.Context())
	require.NoError(t, service.SaveChannelContextCheckConfig(ctx, service.ChannelContextCheckConfig{
		Enabled: true, WindowMinutes: 5, MaxChecks: 1, AnomalyCount: 1, RetentionDays: 1,
	}))
	done := service.StartChannelContextChecks(ctx)
	defer func() { cancel(); <-done }()

	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	info := &relaycommon.RelayInfo{RequestId: "converted", RelayFormat: types.RelayFormatOpenAIResponses, IsStream: true, DisablePing: true,
		ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 17, UpstreamModelName: "claude-opus-4-8"}}
	req := httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(`{"messages":[{"role":"user","content":"hello"}]}`))
	req.Header.Set("Content-Type", "application/json")
	service.BeginChannelContextCheck(c, info, req, nil)
	defer service.EndChannelContextCheck(c)
	_, err := io.Copy(io.Discard, req.Body)
	require.NoError(t, err)
	const body = `data: {"type":"message_start","message":{"id":"msg_1","model":"claude-opus-4-8","usage":{"input_tokens":5,"cache_read_input_tokens":30000,"cache_creation_input_tokens":20}}}

data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}

data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"hello"}}

data: {"type":"content_block_stop","index":0}

data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":2}}

data: {"type":"message_stop"}

`
	_, apiErr := ClaudeResponsesStreamHandler(c, &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, info)
	require.Nil(t, apiErr)
	require.EventuallyWithT(t, func(collect *assert.CollectT) {
		report, err := service.GetChannelContextCheckReport(ctx, service.ChannelContextCheckFilter{})
		require.NoError(collect, err)
		require.Len(collect, report.Recent, 1)
		assert.Equal(collect, 30025, report.Recent[0].Reported)
		assert.Equal(collect, "claude_messages", report.Recent[0].Protocol)
	}, 2*time.Second, 10*time.Millisecond)
}
