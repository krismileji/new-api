package controller

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	perfmetrics "github.com/QuantumNous/new-api/pkg/perf_metrics"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/perf_metrics_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type relayStageTestGroup struct {
	Counts    map[string]int `json:"counts"`
	Durations map[string]struct {
		Samples int   `json:"samples"`
		Buckets []int `json:"buckets"`
		P95     int64 `json:"p95_upper_us"`
	} `json:"durations"`
}

func readRelayStageGroup(t *testing.T, key string) relayStageTestGroup {
	t.Helper()
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/performance/stats?relay=1", nil)
	GetPerformanceStats(c)
	require.Equal(t, http.StatusOK, recorder.Code)
	var stats struct {
		Data struct {
			Stages struct {
				Groups map[string]relayStageTestGroup `json:"groups"`
			} `json:"relay_stages"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &stats))
	require.NotNil(t, stats.Data.Stages.Groups)
	return stats.Data.Stages.Groups[key]
}

func TestRelayStageTiming(t *testing.T) {
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/performance/stats", nil)
	GetPerformanceStats(c)
	assert.NotContains(t, recorder.Body.String(), "relay_stages")

	const key = "responses/small"
	before := readRelayStageGroup(t, key)
	engine := gin.New()
	engine.POST("/v1/responses", middleware.BodyStorageCleanup(), middleware.RelayStageTiming, func(c *gin.Context) {
		_, err := common.GetBodyStorage(c)
		require.NoError(t, err)
		stages := service.RelayStagesFor(c)
		require.NotNil(t, stages)
		trace := &httptrace.ClientTrace{}
		stages.BeginAttempt(time.Now())
		stages.TraceHTTP(trace)
		trace.GotConn(httptrace.GotConnInfo{})
		trace.GotFirstResponseByte()
		trace.WroteRequest(httptrace.WroteRequestInfo{})
		stages.FirstEvent(`{"type":"heartbeat"}`)
		stages.FirstEvent(`{"type":"response.created"}`)
		stages.FirstEvent(`{"type":"response.completed","response":{"output":[]}}`)
		c.Header("Content-Type", "text/event-stream")
		_, err = c.Writer.WriteString(": PING\n\n")
		require.NoError(t, err)
		_, err = c.Writer.WriteString("event: ping\ndata: {\"type\":\"ping\"}\n\n")
		require.NoError(t, err)
		_, err = c.Writer.WriteString("data: {\"type\":\"response.created\"}\n\n")
		require.NoError(t, err)
		assert.Equal(t, before.Durations["entry_to_client_data"].Samples, readRelayStageGroup(t, key).Durations["entry_to_client_data"].Samples)

		writes := 0
		trace = &httptrace.ClientTrace{WroteRequest: func(httptrace.WroteRequestInfo) { writes++ }}
		stages.BeginAttempt(time.Now())
		stages.TraceHTTP(trace)
		trace.GotConn(httptrace.GotConnInfo{Reused: true})
		trace.WroteRequest(httptrace.WroteRequestInfo{})
		trace.GotFirstResponseByte()
		assert.Equal(t, 1, writes)
		info := &relaycommon.RelayInfo{IsStream: true, FirstResponseTime: time.Now(), StreamStatus: relaycommon.NewStreamStatus()}
		info.StreamStatus.MarkCompleted()
		info.StreamStatus.SetEndReason(relaycommon.StreamEndReasonDone, nil)
		const delta = `{"type":"response.output_text.delta","delta":"hello"}`
		stages.FirstEvent(delta)
		_, err = c.Writer.WriteString("data: " + delta + "\n\n")
		require.NoError(t, err)
		_, err = c.Writer.Write([]byte("data: {\"type\":\"response.completed\"}\n\n"))
		require.NoError(t, err)
		_, err = c.Writer.WriteString("data: [DONE]\n\n")
		require.NoError(t, err)
		stages.StreamEnded()
		stages.FirstEvent(delta)
		stages.Finish(c, info, nil)
	})
	engine.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader("{}")))
	after := readRelayStageGroup(t, key)
	for _, name := range []string{"completed", "redispatch", "first_byte_before_write_callback"} {
		assert.Equal(t, 1, after.Counts[name]-before.Counts[name], name)
	}
	for _, name := range []string{"entry_to_body", "entry_to_dispatch", "body_to_dispatch", "connection_new", "retry_connection_reused", "retry_upload_to_first_byte", "retry_dispatch_to_first_event", "entry_to_client_data", "stream_tail"} {
		h := after.Durations[name]
		assert.Equal(t, 1, h.Samples-before.Durations[name].Samples, name)
		var count int
		for _, n := range h.Buckets {
			count += n
		}
		assert.Equal(t, h.Samples, count, name)
		assert.NotZero(t, h.P95, name)
	}
	assert.Equal(t, before.Durations["upload_to_first_byte"].Samples, after.Durations["upload_to_first_byte"].Samples)
	assert.Equal(t, before.Durations["dispatch_to_first_event"].Samples, after.Durations["dispatch_to_first_event"].Samples)
}

func TestRelayStageCompletedFixedReplyBeforeCancellation(t *testing.T) {
	const key = "chat/small"
	before := readRelayStageGroup(t, key)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	c.Request = httptest.NewRequestWithContext(ctx, http.MethodPost, "/v1/chat/completions", strings.NewReader("{}"))
	middleware.RelayStageTiming(c)
	defer common.CleanupBodyStorage(c)
	_, err := common.GetBodyStorage(c)
	require.NoError(t, err)
	stages := service.RelayStagesFor(c)
	require.NotNil(t, stages)
	stages.Dispatch()
	c.Header("Content-Length", "2")
	_, err = c.Writer.WriteString("{}")
	require.NoError(t, err)
	cancel()
	stages.Finish(c, &relaycommon.RelayInfo{}, nil)
	after := readRelayStageGroup(t, key)
	assert.Equal(t, 1, after.Counts["completed"]-before.Counts["completed"])
	assert.Equal(t, before.Counts["cancelled"], after.Counts["cancelled"])
}

func TestRelayStageSocketOutcomes(t *testing.T) {
	const key = "responses_ws/64k_1m"
	before := readRelayStageGroup(t, key)
	for _, outcome := range []string{"cancelled", "failed", "incomplete", "no_terminal_or_event", "auto_disabled", "terminal_write_failed"} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodGet, "/v1/responses", nil)
		now := time.Now()
		stages := service.StartRelayStages(c, "responses_ws", now, 64<<10)
		stages.SocketReady(now.Add(-time.Minute))
		stages.Dispatch()
		status := relaycommon.NewStreamStatus()
		status.RequireTerminal()
		status.SetEndReason(relaycommon.StreamEndReasonDone, nil)
		switch outcome {
		case "cancelled":
			status.MarkCancelled()
		case "failed":
			status.MarkFailed("", "", 502)
		case "incomplete":
			status.MarkIncomplete("max_output_tokens")
		case "auto_disabled":
			ctx, cancel := context.WithCancelCause(c.Request.Context())
			cancel(&service.TokenAutoDisableCause{})
			c.Request = c.Request.WithContext(ctx)
		case "terminal_write_failed":
			status.MarkCompleted()
		}
		stages.Finish(c, &relaycommon.RelayInfo{IsStream: true, StreamStatus: status}, nil)
		stages.FinishSocket(outcome == "terminal_write_failed")
	}
	after := readRelayStageGroup(t, key)
	for _, outcome := range []string{"cancelled", "auto_disabled", "incomplete", "no_terminal_or_event"} {
		assert.Equal(t, 1, after.Counts[outcome]-before.Counts[outcome], outcome)
	}
	assert.Equal(t, 2, after.Counts["failed"]-before.Counts["failed"])
	assert.Equal(t, before.Counts["completed"], after.Counts["completed"])
	assert.Equal(t, 6, after.Durations["socket_idle"].Samples-before.Durations["socket_idle"].Samples)
	assert.Equal(t, 6, after.Durations["entry_to_dispatch"].Samples-before.Durations["entry_to_dispatch"].Samples)
	assert.Equal(t, before.Durations["entry_to_client_data"].Samples, after.Durations["entry_to_client_data"].Samples)
}

func TestRelayLocalResponseDoesNotSampleUpstreamPerformance(t *testing.T) {
	gin.SetMode(gin.TestMode)
	metricsSetting, ok := config.GlobalConfig.Get("perf_metrics_setting").(*perf_metrics_setting.PerfMetricsSetting)
	require.True(t, ok)
	previousEnabled := metricsSetting.Enabled
	metricsSetting.Enabled = true
	t.Cleanup(func() {
		metricsSetting.Enabled = previousEnabled
	})
	for _, dialect := range []struct{ name, env string }{
		{"sqlite", ""}, {"mysql", "TEST_MYSQL_DSN"}, {"postgres", "TEST_POSTGRES_DSN"},
	} {
		t.Run(dialect.name, func(t *testing.T) {
			dsn := os.Getenv(dialect.env)
			if dialect.env != "" && dsn == "" {
				t.Skip("set " + dialect.env + " to run this database")
			}
			db := modelManagementDB(t, dialect.name, dsn)
			require.NoError(t, db.AutoMigrate(&model.ChannelRatioMonitor{}, &model.ChannelSmartScheduleRouteState{}, &model.PerfMetric{}))
			var calls atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.WriteHeader(http.StatusBadGateway)
			}))
			defer upstream.Close()
			for _, stream := range []bool{false, true} {
				t.Run(fmt.Sprintf("stream=%t", stream), func(t *testing.T) {
					modelName := fmt.Sprintf("gpt-4o-local-metrics-%s-%t", dialect.name, stream)
					channel := model.Channel{Name: modelName, Models: modelName, Group: "default", Type: constant.ChannelTypeOpenAI,
						Key: "test", BaseURL: &upstream.URL, Status: common.ChannelStatusEnabled}
					require.NoError(t, db.Create(&channel).Error)
					_, _, err := model.SaveChannelProbePolicy(t.Context(), channel.Id, model.ChannelProbePolicy{
						AutoProbeDisabled: true, SmallInputResponseEnabled: true, SmallInputThresholdTokens: 1000, SmallInputResponseText: "本地测试响应",
					})
					require.NoError(t, err)
					recorder := httptest.NewRecorder()
					c, _ := gin.CreateTestContext(recorder)
					body := fmt.Sprintf(`{"model":%q,"messages":[{"role":"user","content":"hi"}],"stream":%t}`, modelName, stream)
					c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
					c.Request.Header.Set("Content-Type", "application/json")
					common.SetContextKey(c, constant.ContextKeyUserId, 1)
					common.SetContextKey(c, constant.ContextKeyUserGroup, "default")
					common.SetContextKey(c, constant.ContextKeyTokenGroup, "default")
					common.SetContextKey(c, constant.ContextKeyUsingGroup, "default")
					require.Nil(t, middleware.SetupContextForSelectedChannel(c, &channel, modelName))
					middleware.RelayStageTiming(c)
					defer common.CleanupBodyStorage(c)
					before := readRelayStageGroup(t, "chat/small")
					Relay(c, types.RelayFormatOpenAI)
					after := readRelayStageGroup(t, "chat/small")
					assert.Equal(t, 1, after.Counts["local"]-before.Counts["local"])
					assert.Equal(t, before.Durations["entry_to_dispatch"].Samples, after.Durations["entry_to_dispatch"].Samples)
					assert.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
					assert.Equal(t, "local_response", recorder.Header().Get("X-New-Api-Response-Source"))
					assert.Contains(t, recorder.Body.String(), "本地测试响应")
					assert.Zero(t, calls.Load())
					metrics, err := perfmetrics.Query(perfmetrics.QueryParams{Model: modelName, Hours: 24})
					require.NoError(t, err)
					assert.Nil(t, metrics.Summary, "a local response must not improve upstream health")
					assert.Empty(t, metrics.Series)
					assert.Empty(t, metrics.Groups)
				})
			}
		})
	}
}
