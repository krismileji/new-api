package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"

	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func useContentCaptureRedis(t *testing.T) *miniredis.Miniredis {
	t.Helper()
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	originalEnabled, originalClient := common.RedisEnabled, common.RDB
	originalWrite, originalRead := common.RDBMonitorWrite, common.RDBMonitorRead
	common.RedisEnabled, common.RDB = true, client
	common.RDBMonitorWrite, common.RDBMonitorRead = nil, nil
	t.Cleanup(func() {
		require.NoError(t, service.DisableContentCapture(context.Background()))
		common.RedisEnabled, common.RDB = originalEnabled, originalClient
		common.RDBMonitorWrite, common.RDBMonitorRead = originalWrite, originalRead
		require.NoError(t, client.Close())
	})
	return server
}

func TestContentCaptureSessionKeepsNewestAndRejectsStaleWrites(t *testing.T) {
	server := useContentCaptureRedis(t)
	ctx := context.Background()

	config, err := service.EnableContentCapture(ctx, 2, 4, false)
	require.NoError(t, err)
	require.True(t, config.Enabled)
	assert.False(t, config.CaptureRaw)
	for _, id := range []string{"a", "b", "c"} {
		record := service.ContentCaptureRecord{}
		record.RequestBody, record.ResponseBody = "req-"+id, "resp-"+id
		record.Id = id
		require.NoError(t, service.SaveContentCaptureRecord(ctx, config.Session, record))
	}
	items, err := service.ListContentCaptureSummaries(ctx)
	require.NoError(t, err)
	require.Len(t, items, 2)
	assert.Equal(t, []string{"c", "b"}, []string{items[0].Id, items[1].Id})
	legacy, err := service.GetContentCaptureRecord(ctx, "c")
	require.NoError(t, err)
	require.NotNil(t, legacy)
	assert.False(t, legacy.ContentExtracted)
	assert.Equal(t, "req-c", legacy.RequestBody)
	assert.Equal(t, "resp-c", legacy.ResponseBody)
	trimmed, err := service.GetContentCaptureRecord(ctx, "a")
	require.NoError(t, err)
	assert.Nil(t, trimmed)
	assert.Greater(t, server.TTL("channelMonitor:contentCapture:v1:bodies"), time.Duration(0))

	updated, err := service.EnableContentCapture(ctx, 1, 4, true)
	require.NoError(t, err)
	assert.NotEqual(t, config.Session, updated.Session, "new settings fence off pending writes")
	assert.True(t, updated.CaptureRaw)
	items, err = service.ListContentCaptureSummaries(ctx)
	require.NoError(t, err)
	require.Len(t, items, 1)

	require.NoError(t, service.DisableContentCapture(ctx))
	stale := service.ContentCaptureRecord{}
	stale.Id = "late"
	require.NoError(t, service.SaveContentCaptureRecord(ctx, updated.Session, stale))
	stopped, err := service.GetContentCaptureConfig(ctx)
	require.NoError(t, err)
	assert.False(t, stopped.Enabled)
	assert.Equal(t, 1, stopped.Limit)
	assert.True(t, stopped.CaptureRaw)
	items, err = service.ListContentCaptureSummaries(ctx)
	require.NoError(t, err)
	assert.Empty(t, items)
	cleared, err := service.GetContentCaptureRecord(ctx, "c")
	require.NoError(t, err)
	assert.Nil(t, cleared)
	assert.Equal(t, []string{"channelMonitor:contentCapture:v1:config"}, server.Keys())

	next, err := service.EnableContentCapture(ctx, 5, 4, false)
	require.NoError(t, err)
	assert.NotEqual(t, updated.Session, next.Session)
	require.NoError(t, service.SaveContentCaptureRecord(ctx, updated.Session, stale))
	items, err = service.ListContentCaptureSummaries(ctx)
	require.NoError(t, err)
	assert.Empty(t, items, "a write from the previous session is rejected")
	fresh := service.ContentCaptureRecord{}
	fresh.Id = "fresh"
	require.NoError(t, service.SaveContentCaptureRecord(ctx, next.Session, fresh))
	items, err = service.ListContentCaptureSummaries(ctx)
	require.NoError(t, err)
	require.Len(t, items, 1)
	assert.Equal(t, "fresh", items[0].Id)
	server.FastForward(25 * time.Hour)
	items, err = service.ListContentCaptureSummaries(ctx)
	require.NoError(t, err)
	assert.Empty(t, items)
	active, err := service.GetContentCaptureConfig(ctx)
	require.NoError(t, err)
	assert.True(t, active.Enabled, "idle records expire independently of the switch")
}

func TestContentCaptureMiddlewareRecordsOriginalInputAndVisibleReply(t *testing.T) {
	useContentCaptureRedis(t)
	gin.SetMode(gin.TestMode)
	ctx := context.Background()
	_, err := service.EnableContentCapture(ctx, 10, 1, false)
	require.NoError(t, err)

	router := gin.New()
	router.Use(BodyStorageCleanup(), ChannelMonitorContentCapture())
	responseParts := []string{
		": ping\r\n\r\n",
		`data: {"choices":[{"index":0,"delta":{"reasoning_content":"` + strings.Repeat("y", 1500) + `"}}]}` + "\r\n\r\n",
		"da",
		`ta: {"choices":[{"index":0,"delta":{"content":"第一段"}}]}` + "\n\n",
		`data: {"choices":[{"index":1,"delta":{"content":"备用答案"}}]}` + "\n\n",
		`data: {"choices":[{"index":0,"delta":{"content":"\n第二段"}}]}` + "\n\n",
		"data: [DONE]\n\n",
	}
	router.POST("/v1/chat/completions", RouteTag("relay"), func(c *gin.Context) {
		c.Set(common.RequestIdKey, c.GetHeader("X-Test-Request"))
		c.Set("token_id", 3)
		c.Set("username", "test-user")
		c.Set("original_model", "gpt-test")
		original, err := common.GetBodyStorage(c)
		require.NoError(t, err)
		require.Equal(t, c.GetHeader("X-Test-Request") == "raw-opt-in", original.IsDisk())
		modified, err := common.CreateBodyStorage([]byte(`{"messages":[{"role":"user","content":"rewritten"}]}`))
		require.NoError(t, err)
		require.NoError(t, original.Close())
		c.Set(common.KeyBodyStorage, modified)
		c.Request.ContentLength = modified.Size()

		c.Header("Content-Type", "text/event-stream")
		for _, part := range responseParts {
			_, err := c.Writer.WriteString(part)
			require.NoError(t, err)
		}
	})
	router.POST("/v1/other", func(c *gin.Context) { c.Status(http.StatusOK) })
	router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/v1/other", strings.NewReader("{}")))

	prompt := strings.Repeat("问", 400)
	requestBody := `{"tools":[{"description":"` + strings.Repeat("x", 1500) + `"}],"messages":[{"role":"user","content":"old"},{"role":"assistant","content":"old reply"},{"role":"user","content":"` + prompt + `"}]}`
	for _, tc := range []struct {
		id  string
		raw bool
	}{{"default", false}, {"raw-opt-in", true}} {
		t.Run(tc.id, func(t *testing.T) {
			diskConfig := common.GetDiskCacheConfig()
			t.Cleanup(func() { common.SetDiskCacheConfig(diskConfig) })
			common.SetDiskCacheConfig(common.DiskCacheConfig{
				Enabled: tc.raw, ThresholdMB: 0, MaxSizeMB: 16, Path: t.TempDir(),
			})
			_, err := service.EnableContentCapture(ctx, 10, 1, tc.raw)
			require.NoError(t, err)
			request := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(requestBody))
			request.Header.Set("Content-Type", "application/json")
			request.Header.Set("X-Test-Request", tc.id)
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)

			rawResponse := strings.Join(responseParts, "")
			require.Equal(t, rawResponse, response.Body.String())
			var record *service.ContentCaptureRecord
			require.EventuallyWithT(t, func(collect *assert.CollectT) {
				record, err = service.GetContentCaptureRecord(ctx, tc.id)
				require.NoError(collect, err)
				require.NotNil(collect, record)
			}, 2*time.Second, 10*time.Millisecond)
			assert.True(t, record.ContentExtracted)
			assert.False(t, record.HasDialogue)
			assert.Equal(t, "test-user", record.Username)
			assert.Equal(t, strings.Repeat("问", 341), record.RequestText)
			assert.True(t, record.RequestTextTruncated)
			assert.Equal(t, strings.Repeat("问", 100), record.RequestPreview)
			assert.Equal(t, "第一段\n第二段", record.ResponseText)
			assert.False(t, record.ResponseTextTruncated)
			assert.Equal(t, int64(len(requestBody)), record.RequestSize)
			assert.Equal(t, int64(len(rawResponse)), record.ResponseSize)
			assert.True(t, record.IsStream)
			assert.Equal(t, 3, record.TokenId)
			assert.Equal(t, "gpt-test", record.Model)
			if tc.raw {
				entries, err := os.ReadDir(common.GetDiskCacheDir())
				require.NoError(t, err)
				assert.Empty(t, entries, "independent snapshot must not prevent disk cache cleanup")
				assert.Equal(t, requestBody[:1024], record.RequestBody)
				assert.Equal(t, rawResponse[:1024], record.ResponseBody)
				assert.True(t, record.RequestTruncated)
				assert.True(t, record.ResponseTruncated)
			} else {
				assert.Empty(t, record.RequestBody)
				assert.Empty(t, record.ResponseBody)
				assert.False(t, record.RequestTruncated)
				assert.False(t, record.ResponseTruncated)
			}
		})
	}

	items, err := service.ListContentCaptureSummaries(ctx)
	require.NoError(t, err)
	assert.Len(t, items, 2, "routes without the relay tag are not captured")
}

func TestContentCaptureStreamOutcome(t *testing.T) {
	useContentCaptureRedis(t)
	_, err := service.EnableContentCapture(t.Context(), 10, 1, false)
	require.NoError(t, err)
	cancelled := &relaycommon.StreamStatus{EndReason: relaycommon.StreamEndReasonDone}
	cancelled.MarkCancelled()
	missingTerminal := &relaycommon.StreamStatus{EndReason: relaycommon.StreamEndReasonEOF}
	missingTerminal.RequireTerminal()
	completed := &relaycommon.StreamStatus{EndReason: relaycommon.StreamEndReasonDone}
	completed.MarkCompleted()
	for _, tc := range []struct {
		name         string
		stream       *relaycommon.StreamStatus
		cancel       bool
		wantDialogue bool
	}{
		{"cancelled during output", &relaycommon.StreamStatus{EndReason: relaycommon.StreamEndReasonClientGone}, true, false},
		{"cancelled by upstream", cancelled, false, false},
		{"missing terminal event", missingTerminal, false, false},
		{"disconnected after completion", completed, true, true},
		{"upstream timed out", &relaycommon.StreamStatus{EndReason: relaycommon.StreamEndReasonTimeout}, false, false},
		{"cancelled without stream metadata", nil, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			engine := gin.New()
			engine.Use(BodyStorageCleanup(), ChannelMonitorContentCapture())
			engine.POST("/v1/responses", RouteTag("relay"), func(c *gin.Context) {
				c.Set(common.RequestIdKey, tc.name)
				_, err := common.GetBodyStorage(c)
				require.NoError(t, err)
				c.Data(http.StatusOK, "text/event-stream", []byte(`data: {"type":"response.output_text.delta","delta":"answer"}`+"\n\n"))
				if tc.stream != nil {
					common.SetContextKey(c, constant.ContextKeyResponseStreamStatus, tc.stream)
				}
				if tc.cancel {
					cancel()
				}
			})
			req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/v1/responses", strings.NewReader(`{"input":"question"}`))
			req.Header.Set("Content-Type", "application/json")
			engine.ServeHTTP(httptest.NewRecorder(), req)
			var record *service.ContentCaptureRecord
			require.EventuallyWithT(t, func(collect *assert.CollectT) {
				record, err = service.GetContentCaptureRecord(t.Context(), tc.name)
				require.NoError(collect, err)
				require.NotNil(collect, record)
			}, time.Second, 10*time.Millisecond)
			assert.Equal(t, "answer", record.ResponseText)
			assert.Equal(t, tc.wantDialogue, record.HasDialogue)
		})
	}
}

func TestContentCaptureConversationFormats(t *testing.T) {
	for _, tc := range []struct {
		name     string
		request  string
		response string
		stream   bool
		status   int
		wantIn   string
		wantOut  string
		partial  bool
		dialogue bool
	}{
		{
			dialogue: true,
			name:     "Responses retains typed user input and falls back to the final event",
			request:  `{"instructions":"hidden","input":[{"role":"user","content":[{"type":"input_text","text":"Read this"},{"type":"input_file","file_data":"secret"}]},{"role":"user","content":"Summarize"}]}`,
			response: "event: response.completed\n" + `data: {"type":"response.completed","response":{"text":{"format":{"type":"text"}},"output":[{"type":"reasoning","summary":[{"text":"hidden"}]},{"type":"message","content":[{"type":"output_text","text":"Summary"}]}]}}` + "\n\n",
			stream:   true,
			wantIn:   "Read this\nSummarize\n［文件 × 1］",
			wantOut:  "Summary",
		},
		{
			dialogue: true,
			name:     "Responses keeps text deltas without duplicating the completed snapshot",
			request:  `{"input":"问好"}`,
			response: `data: {"type":"response.output_text.delta","delta":"你"}` + "\n\n" +
				`data: {"type":"response.output_text.delta","delta":"好"}` + "\n\n" +
				`data: {"type":"response.completed","response":{"output":[{"type":"message","content":[{"type":"output_text","text":"你好"}]}]}}` + "\n\n",
			stream:  true,
			wantIn:  "问好",
			wantOut: "你好",
		},
		{
			dialogue: true,
			name:     "Responses ignores the completed output text snapshot after deltas",
			request:  `{"input":"问好"}`,
			response: `data: {"type":"response.output_text.delta","delta":"你"}` + "\n\n" +
				`data: {"type":"response.output_text.delta","delta":"好"}` + "\n\n" +
				`data: {"type":"response.output_text.done","text":"你好"}` + "\n\n",
			stream:  true,
			wantIn:  "问好",
			wantOut: "你好",
		},
		{
			name:     "Claude tool follow-up with a tool-only response",
			request:  `{"messages":[{"role":"user","content":"Old question"},{"role":"assistant","content":[{"type":"tool_use","name":"fetch"}]},{"role":"user","content":[{"type":"tool_result","tool_use_id":"id","content":"secret"}]}]}`,
			response: `{"type":"message","content":[{"type":"thinking","thinking":"hidden"},{"type":"tool_use","name":"lookup","input":{"secret":true}}]}`,
			wantIn:   "（本次仅提交工具结果）",
			wantOut:  "调用工具：lookup",
		},
		{
			name:    "Claude SSE message metadata is not a malformed text event",
			request: `{"messages":[{"role":"user","content":"你好"}]}`,
			response: `data: {"type":"message_start","message":{"id":"msg_1","content":[]}}` + "\n\n" +
				`data: {"type":"content_block_delta","delta":{"type":"text_delta","text":"你好"}}` + "\n\n" +
				`data: {"type":"message_stop"}` + "\n\n",
			stream: true, wantIn: "你好", wantOut: "你好", dialogue: true,
		},
		{
			name:     "only attachment metadata does not qualify as input text",
			request:  `{"messages":[{"role":"user","content":[{"type":"image_url"}]}]}`,
			response: `{"choices":[{"message":{"content":"An image"}}]}`,
			wantIn:   "［图片 × 1］", wantOut: "An image",
		},
		{
			name:     "tool calls do not qualify as a visible reply",
			request:  `{"input":"weather?"}`,
			response: `{"output":[{"type":"function_call","name":"weather"}]}`,
			wantIn:   "weather?", wantOut: "调用工具：weather",
		},
		{
			name:    "cancelled after visible text",
			request: `{"input":"Hello"}`,
			response: `data: {"type":"response.output_text.delta","delta":"partial"}` + "\n\n" +
				`data: {"type":"response.cancelled"}` + "\n\n",
			stream: true, wantIn: "Hello", wantOut: "partial", partial: true,
		},
		{
			name:     "canceled snapshot keeps partial text",
			request:  `{"input":"Hello"}`,
			response: `data: {"type":"response.canceled","response":{"output":[{"type":"message","content":[{"type":"output_text","text":"partial"}]}]}}` + "\n\n",
			stream:   true, wantIn: "Hello", wantOut: "partial", partial: true,
		},
		{
			name:    "nested status overrides done after text deltas",
			request: `{"input":"Hello"}`,
			response: `data: {"type":"response.output_text.delta","delta":"partial"}` + "\n\n" +
				`data: {"type":"response.done","response":{"status":"cancelled"}}` + "\n\n",
			stream: true, wantIn: "Hello", wantOut: "partial", partial: true,
		},
		{
			name:     "done includes complete snapshot",
			request:  `{"input":"Hello"}`,
			response: `data: {"type":"response.done","response":{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"answer"}]}]}}` + "\n\n",
			stream:   true, wantIn: "Hello", wantOut: "answer", dialogue: true,
		},
		{
			name:     "canceled JSON preserves text",
			request:  `{"input":"Hello"}`,
			response: `{"status":"canceled","output":[{"type":"message","content":[{"type":"output_text","text":"partial"}]}]}`,
			wantIn:   "Hello", wantOut: "partial", partial: true,
		},
		{
			name:     "incomplete terminal event does not qualify as a full reply",
			request:  `{"input":"Hello"}`,
			response: `data: {"type":"response.incomplete","response":{"output":[{"type":"message","content":[{"type":"output_text","text":"partial"}]}]}}` + "\n\n",
			stream:   true, wantIn: "Hello", wantOut: "partial", partial: true,
		},
		{
			name:    "Claude SSE preserves visible text and reports a midstream error",
			request: `{"messages":[{"role":"user","content":[{"type":"text","text":"问"}]}]}`,
			response: "event: content_block_delta\r\n" + `data: {"type":"content_block_delta",` + "\r\n" +
				`data: "delta":{"type":"text_delta","text":"部分回复"}}` + "\r\n\r\n" +
				`data: {"type":"error","error":{"type":"overloaded_error","message":"please retry"}}`,
			stream:  true,
			wantIn:  "问",
			wantOut: "部分回复\n错误：please retry",
		},
		{
			dialogue: true,
			name:     "Gemini attachments are counted and thought parts are skipped",
			request:  `{"systemInstruction":{"parts":[{"text":"hidden"}]},"contents":[{"parts":[{"text":"Describe"},{"inlineData":{"mimeType":"image/png","data":"secret"}},{"fileData":{"mimeType":"image/jpeg","fileUri":"secret"}}]}]}`,
			response: `{"candidates":[{"index":0,"content":{"parts":[{"text":"hidden","thought":true},{"text":"Description"}]}}]}`,
			wantIn:   "Describe\n［图片 × 2］",
			wantOut:  "Description",
		},
		{
			name:     "Gemini tool results do not replay the earlier question",
			request:  `{"contents":[{"role":"user","parts":[{"text":"Old question"}]},{"role":"model","parts":[{"functionCall":{"name":"lookup","args":{}}}]},{"role":"user","parts":[{"functionResponse":{"name":"lookup","response":{"secret":"hidden"}}}]}]}`,
			response: `{"candidates":[{"index":0,"content":{"parts":[{"text":"Found it"}]}}]}`,
			wantIn:   "（本次仅提交工具结果）",
			wantOut:  "Found it",
		},
		{
			name:     "failed JSON replies show the returned error message",
			request:  `{"input":"Hello"}`,
			response: `{"message":"too many requests","details":{"secret":"hidden"}}`,
			status:   http.StatusTooManyRequests,
			wantIn:   "Hello",
			wantOut:  "错误：too many requests",
		},
		{
			name:    "SSE skips oversized events and still examines subsequent events",
			request: `{"input":"Hello"}`,
			response: `data: {"choices":[{"delta":{"reasoning_content":"` + strings.Repeat("x", captureResponseJSONLimit) + `"}}]}` + "\n\n" +
				`data: {"choices":[{"delta":{"content":"Hello"}}]}` + "\n\n",
			stream:  true,
			wantIn:  "Hello",
			wantOut: "Hello",
			partial: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			storage, err := common.CreateBodyStorage([]byte(tc.request))
			require.NoError(t, err)
			defer storage.Close()

			var record service.ContentCaptureRecord
			var request captureRequestSnapshot
			request.observe(storage, "application/json", 1024, false)
			input := request.extract(&record, 1024, false)
			assert.Equal(t, tc.wantIn, record.RequestText)

			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Header("Content-Type", "application/json")
			if tc.stream {
				c.Header("Content-Type", "text/event-stream")
			}
			w := capturedResponseWriter{ResponseWriter: c.Writer, limit: 1024}
			if tc.status != 0 {
				w.WriteHeader(tc.status)
			}
			_, err = w.WriteString(tc.response)
			require.NoError(t, err)
			record.StatusCode = w.Status()
			output := w.recordResponse(&record)
			assert.Equal(t, tc.dialogue, input && output)
			assert.Equal(t, tc.wantOut, record.ResponseText)
			assert.Equal(t, tc.partial, record.ResponseTextTruncated)
		})
	}
}

func TestContentCaptureResourceLimitsPreserveClientResponse(t *testing.T) {
	t.Run("oversized input", func(t *testing.T) {
		storage, err := common.CreateBodyStorage([]byte(`{"input":"` + strings.Repeat("x", captureRequestJSONLimit) + `"}`))
		require.NoError(t, err)
		defer storage.Close()
		var record service.ContentCaptureRecord
		var request captureRequestSnapshot
		request.observe(storage, "application/json", 1024, false)
		assert.False(t, request.extract(&record, 1024, false))
		assert.Equal(t, "（请求超过抓取解析上限，仅记录大小）", record.RequestText)
		assert.True(t, record.RequestTextTruncated)
	})
	t.Run("stream capture stops but forwarding continues", func(t *testing.T) {
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		c.Header("Content-Type", "text/event-stream")
		writer := capturedResponseWriter{ResponseWriter: c.Writer, limit: 4}
		first := `data: {"choices":[{"delta":{"content":"abcd"}}]}` + "\n\n"
		tail := `data: {"choices":[{"delta":{"content":"efgh"}}]}` + "\n\n"
		_, err := writer.WriteString(first)
		require.NoError(t, err)
		_, err = writer.WriteString(tail)
		require.NoError(t, err)
		var record service.ContentCaptureRecord
		writer.recordResponse(&record)
		assert.Equal(t, first+tail, recorder.Body.String())
		assert.Equal(t, "abcd", record.ResponseText)
		assert.True(t, record.ResponseTextTruncated)
	})
	t.Run("exactly fitting a stream limit does not truncate on DONE", func(t *testing.T) {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Header("Content-Type", "text/event-stream")
		writer := capturedResponseWriter{ResponseWriter: c.Writer, limit: 4}
		_, err := writer.WriteString("data: {\"choices\":[{\"delta\":{\"content\":\"abcd\"}}]}\n\ndata: [DONE]\n\n")
		require.NoError(t, err)
		var record service.ContentCaptureRecord
		writer.recordResponse(&record)
		assert.False(t, record.ResponseTextTruncated)
	})
	t.Run("saturated capture bypasses extraction", func(t *testing.T) {
		useContentCaptureRedis(t)
		_, err := service.EnableContentCapture(t.Context(), 10, 1, false)
		require.NoError(t, err)
		for range cap(contentCaptureSlots) {
			contentCaptureSlots <- struct{}{}
			defer func() { <-contentCaptureSlots }()
		}
		before := service.ContentCaptureSkippedCount()
		engine := gin.New()
		engine.Use(ChannelMonitorContentCapture())
		engine.POST("/v1/responses", func(c *gin.Context) {
			_, wrapped := c.Writer.(*capturedResponseWriter)
			assert.False(t, wrapped)
			c.String(200, "complete response")
		})
		recorder := httptest.NewRecorder()
		engine.ServeHTTP(recorder, httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"input":"hi"}`)))
		assert.Equal(t, 200, recorder.Code)
		assert.Equal(t, "complete response", recorder.Body.String())
		assert.Equal(t, before+1, service.ContentCaptureSkippedCount())
	})
	t.Run("over budget releases capacity before the stream ends", func(t *testing.T) {
		useContentCaptureRedis(t)
		_, err := service.EnableContentCapture(t.Context(), 10, 1, false)
		require.NoError(t, err)
		// Leave room for the request and an initial event only.
		const occupied = (16 << 20) - (64 << 10)
		contentCaptureReserved.Add(occupied)
		defer contentCaptureReserved.Add(-occupied)
		before := service.ContentCaptureSkippedCount()
		event := "data: first\n\n"
		large := ":" + strings.Repeat("x", 64<<10) + "\n\n"
		tail := "data: [DONE]\n\n"
		engine := gin.New()
		engine.Use(BodyStorageCleanup(), ChannelMonitorContentCapture())
		engine.POST("/v1/responses", RouteTag("relay"), func(c *gin.Context) {
			_, err := common.GetBodyStorage(c)
			require.NoError(t, err)
			c.Header("Content-Type", "text/event-stream")
			_, err = c.Writer.WriteString(event)
			require.NoError(t, err)
			require.Len(t, contentCaptureSlots, 1)
			_, err = c.Writer.Write([]byte(large))
			require.NoError(t, err)
			assert.Empty(t, contentCaptureSlots)
			assert.EqualValues(t, occupied, contentCaptureReserved.Load())
			_, err = c.Writer.WriteString(tail)
			require.NoError(t, err)
		})
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"input":"hi"}`))
		request.Header.Set("Content-Type", "application/json")
		engine.ServeHTTP(recorder, request)
		assert.Equal(t, event+large+tail, recorder.Body.String())
		assert.Equal(t, before+1, service.ContentCaptureSkippedCount())
		assert.EqualValues(t, occupied, contentCaptureReserved.Load())
		items, err := service.ListContentCaptureSummaries(t.Context())
		require.NoError(t, err)
		assert.Empty(t, items)
	})
}

func TestContentCaptureStreamBudgetStopsReasoningOnlyStream(t *testing.T) {
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Header("Content-Type", "text/event-stream")
	writer := capturedResponseWriter{ResponseWriter: c.Writer, limit: 1024}
	// An upstream stream may emit unlimited comments/reasoning without visible text.
	prefix := ":" + strings.Repeat("x", captureStreamParseLimit) + "\n\n"
	_, err := writer.WriteString(prefix)
	require.NoError(t, err)
	tail := `data: {"choices":[{"delta":{"content":"late text"}}]}` + "\n\n"
	_, err = writer.WriteString(tail)
	require.NoError(t, err)
	var record service.ContentCaptureRecord
	writer.recordResponse(&record)
	assert.True(t, record.ResponseTextTruncated)
	assert.NotContains(t, record.ResponseText, "late text")
	assert.Equal(t, prefix+tail, recorder.Body.String())
	assert.LessOrEqual(t, writer.body.Len(), captureStreamParseLimit)
}

func TestContentCaptureReturnsBeforeConsumersCanParseAndSave(t *testing.T) {
	useContentCaptureRedis(t)
	_, err := service.EnableContentCapture(t.Context(), 2, 1, false)
	require.NoError(t, err)
	for range cap(contentCaptureWorkers) {
		contentCaptureWorkers <- struct{}{}
	}
	engine := gin.New()
	engine.Use(BodyStorageCleanup(), ChannelMonitorContentCapture())
	engine.POST("/v1/responses", RouteTag("relay"), func(c *gin.Context) {
		c.Set(common.RequestIdKey, "queued")
		_, err := common.GetBodyStorage(c)
		require.NoError(t, err)
		c.Data(200, "application/json", []byte(`{"output":[{"type":"message","content":[{"type":"output_text","text":"answer"}]}]}`))
	})
	request := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"input":"question"}`))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, request)
	assert.Contains(t, recorder.Body.String(), "answer")
	pending, err := service.ListContentCaptureSummaries(t.Context())
	assert.NoError(t, err)
	assert.Empty(t, pending)
	for range cap(contentCaptureWorkers) {
		<-contentCaptureWorkers
	}
	require.EventuallyWithT(t, func(collect *assert.CollectT) {
		items, err := service.ListContentCaptureSummaries(t.Context())
		require.NoError(collect, err)
		require.Len(collect, items, 1)
		assert.True(collect, items[0].HasDialogue)
		assert.Equal(collect, "question", items[0].RequestPreview)
	}, 2*time.Second, 10*time.Millisecond)
}
