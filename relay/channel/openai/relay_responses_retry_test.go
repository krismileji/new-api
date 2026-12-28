package openai

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type firstOutputRecorder struct {
	*httptest.ResponseRecorder
	output chan struct{}
}

func (w *firstOutputRecorder) Write(p []byte) (int, error) {
	n, err := w.ResponseRecorder.Write(p)
	if bytes.Contains(p, []byte("visible-output")) {
		select {
		case w.output <- struct{}{}:
		default:
		}
	}
	return n, err
}

func TestZeroOutputRetryReleasesStreamBeforeCompletion(t *testing.T) {
	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = oldTimeout })
	for _, tc := range []struct {
		name, first string
		responses   bool
	}{
		{"chat text", `{"choices":[{"delta":{"content":"visible-output"}}]}`, false},
		{"chat reasoning", `{"choices":[{"delta":{"reasoning_content":"visible-output"}}]}`, false},
		{"chat tool", `{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"visible-output","type":"function","function":{"name":"lookup"}}]}}]}`, false},
		{"chat refusal", `{"choices":[{"delta":{"refusal":"visible-output"}}]}`, false},
		{"responses text", `{"type":"response.output_text.delta","delta":"visible-output"}`, true},
		{"responses reasoning", `{"type":"response.reasoning_summary_text.delta","delta":"visible-output"}`, true},
		{"responses tool", `{"type":"response.output_item.added","item":{"type":"function_call","id":"visible-output","name":"lookup"}}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := &firstOutputRecorder{ResponseRecorder: httptest.NewRecorder(), output: make(chan struct{}, 1)}
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
			info := &relaycommon.RelayInfo{RetryEmptyResponse: true, DisablePing: true,
				RelayFormat: types.RelayFormatOpenAI, RelayMode: relayconstant.RelayModeChatCompletions,
				ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "test-model"}}
			reader, writer := io.Pipe()
			defer reader.Close()
			defer writer.Close()
			resp := &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: reader}
			done := make(chan *types.NewAPIError, 1)
			go func() {
				if tc.responses {
					_, err := OaiResponsesStreamHandler(c, info, resp)
					done <- err
				} else {
					_, err := OaiStreamHandler(c, info, resp)
					done <- err
				}
			}()
			prefix := `{"choices":[{"delta":{"role":"assistant"}}]}`
			if tc.responses {
				prefix = `{"type":"response.created","response":{"id":"prefix-event","status":"in_progress"}}`
			}
			_, err := io.WriteString(writer, "data: "+prefix+"\n\ndata: "+tc.first+"\n\n")
			require.NoError(t, err)
			select {
			case <-w.output:
			case <-time.After(2 * time.Second):
				t.Error("first output was held waiting for final usage")
			}
			terminal := `{"choices":[],"usage":{"prompt_tokens":3,"completion_tokens":0,"total_tokens":3}}`
			if tc.responses {
				terminal = `{"type":"response.completed","response":{"status":"completed","output":[],"usage":{"input_tokens":3,"output_tokens":0,"total_tokens":3}}}`
			}
			_, err = io.WriteString(writer, "data: "+terminal+"\n\ndata: [DONE]\n\n")
			// Responses stops at response.completed and can close the pipe before [DONE].
			assert.True(t, err == nil || err == io.ErrClosedPipe)
			writer.Close()
			require.Nil(t, <-done)
			assert.Nil(t, info.CompleteEmptyResponse, "released output must never be retried")
			assert.Equal(t, 1, strings.Count(w.Body.String(), "visible-output"))
			require.Contains(t, w.Body.String(), prefix)
			assert.Less(t, strings.Index(w.Body.String(), prefix), strings.Index(w.Body.String(), tc.first))
		})
	}
}

func TestZeroOutputRetryRetainsEmptyStreams(t *testing.T) {
	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = oldTimeout })
	for _, tc := range []struct {
		name, body string
		responses  bool
	}{
		{"chat zero usage", `{"choices":[{"delta":{"role":"assistant","content":""}}],"usage":{"prompt_tokens":3,"completion_tokens":0}}`, false},
		{"chat missing usage", `{"choices":[{"delta":{"role":"assistant","content":""}}]}`, false},
		{"responses zero usage", `{"type":"response.completed","response":{"status":"completed","output":[],"usage":{"input_tokens":3,"output_tokens":0}}}`, true},
		{"responses missing usage", `{"type":"response.completed","response":{"status":"completed","output":[]}}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, w := newResponsesTestContext()
			info := &relaycommon.RelayInfo{RetryEmptyResponse: true, DisablePing: true,
				RelayFormat: types.RelayFormatOpenAI, RelayMode: relayconstant.RelayModeChatCompletions,
				ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "test-model"}}
			resp := &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}},
				Body: io.NopCloser(strings.NewReader("data: " + tc.body + "\n\ndata: [DONE]\n\n"))}
			var apiErr *types.NewAPIError
			if tc.responses {
				_, apiErr = OaiResponsesStreamHandler(c, info, resp)
			} else {
				_, apiErr = OaiStreamHandler(c, info, resp)
			}
			require.NotNil(t, apiErr)
			assert.Equal(t, types.ErrorCodeEmptyResponse, apiErr.GetErrorCode())
			assert.Empty(t, w.Body.String())
			require.NotNil(t, info.CompleteEmptyResponse)
			require.Nil(t, info.CompleteEmptyResponse())
			assert.NotEmpty(t, w.Body.String(), "exhausted retries can return the original empty response")
		})
	}
}

func newResponsesTestContext() (*gin.Context, *httptest.ResponseRecorder) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	return c, w
}

func TestZeroOutputRetryIgnoresSettlementEstimate(t *testing.T) {
	c, w := newResponsesTestContext()
	info := &relaycommon.RelayInfo{RetryEmptyResponse: true, ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "gpt-test"}}
	const body = `{"status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"estimated answer"}]}],"usage":{"input_tokens":7,"output_tokens":0,"billing_usage":{"source":"oai_responses","openai_usage":{"input_tokens":7}}}}`
	resp := &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}
	usage, apiErr := OaiResponsesHandler(c, info, resp)
	require.NotNil(t, apiErr)
	assert.Equal(t, types.ErrorCodeEmptyResponse, apiErr.GetErrorCode())
	assert.Empty(t, w.Body.String())
	require.NotNil(t, usage)
	assert.Positive(t, usage.CompletionTokens, "the final attempt can still settle the estimated output")
	assert.True(t, info.ChannelCostUsageUnresolved)
	require.NotNil(t, info.CompleteEmptyResponse)
	require.Nil(t, info.CompleteEmptyResponse())
	assert.JSONEq(t, body, w.Body.String())
}

func TestZeroOutputRetryPreservesResponsesFailures(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		generation bool
	}{
		{"failed generation", `{"status":"failed","error":{"code":"server_error","message":"failed"},"usage":{"input_tokens":7,"output_tokens":0}}`, true},
		{"standalone error", `{"error":{"code":"server_error","message":"failed"}}`, false},
		{"capacity error", `{"status":"failed","error":{"code":"server_is_overloaded"}}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, w := newResponsesTestContext()
			info := &relaycommon.RelayInfo{RetryEmptyResponse: true}
			resp := &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(tc.body)), Header: make(http.Header)}
			usage, apiErr := OaiResponsesHandler(c, info, resp)
			assert.Nil(t, info.CompleteEmptyResponse)
			if tc.generation {
				require.Nil(t, apiErr)
				require.NotNil(t, usage)
				assert.Equal(t, 7, usage.PromptTokens)
				assert.JSONEq(t, tc.body, w.Body.String())
				return
			}
			require.NotNil(t, apiErr)
			assert.NotEqual(t, types.ErrorCodeEmptyResponse, apiErr.GetErrorCode())
			assert.Empty(t, w.Body.String())
		})
	}
}

func TestOaiResponsesHandlerNormalizesCapacityErrorStatus(t *testing.T) {
	c, w := newResponsesTestContext()
	resp := &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(strings.NewReader(`{"status":"failed","error":{"type":"server_error","code":"server_is_overloaded","message":"Selected model is at capacity. Please try a different model."}}`)),
		Header:     http.Header{"Content-Type": []string{"application/json"}},
	}

	usage, apiErr := OaiResponsesHandler(c, &relaycommon.RelayInfo{}, resp)
	require.Nil(t, usage)
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusServiceUnavailable, apiErr.StatusCode)
	assert.True(t, types.IsModelCapacityError(apiErr))
	assert.Empty(t, w.Body.String())
}

func TestResponsesAffinityRequiresCompletedGeneration(t *testing.T) {
	for _, status := range []string{"completed", "incomplete", "failed", "cancelled", "in_progress"} {
		t.Run(status, func(t *testing.T) {
			c, w := newResponsesTestContext()
			policy := service.RequestPolicy(c)
			policy.BeginAttempt(&model.Channel{Id: 11}, "default")
			body := `{"status":"` + status + `","output":[]}`
			resp := &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}
			_, apiErr := OaiResponsesHandler(c, &relaycommon.RelayInfo{}, resp)
			require.Nil(t, apiErr)
			assert.JSONEq(t, body, w.Body.String())
			service.MarkRequestPolicySuccess(c, nil)
			assert.Equal(t, status == "completed", policy.Successful)
			policy.BeginAttempt(&model.Channel{Id: 12}, "default")
			service.MarkRequestPolicySuccess(c, nil)
			assert.True(t, policy.Successful)
		})
	}
}

func TestResponsesDoneAffinityRequiresCompletedStatus(t *testing.T) {
	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = oldTimeout })
	for _, tc := range []struct {
		name, status string
		want         relaycommon.ResponseOutcome
	}{
		{"completed", `"status":"completed",`, relaycommon.ResponseOutcomeCompleted},
		{"implicit completion", "", relaycommon.ResponseOutcomeCompleted},
		{"cancelled", `"status":"canceled",`, relaycommon.ResponseOutcomeCancelled},
		{"in progress", `"status":"in_progress",`, relaycommon.ResponseOutcomeIncomplete},
		{"invalid status", `"status":42,`, relaycommon.ResponseOutcomeIncomplete},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, w := newResponsesTestContext()
			info := &relaycommon.RelayInfo{DisablePing: true}
			body := `data: {"type":"response.done","response":{` + tc.status + `"usage":{"input_tokens":20,"output_tokens":5}}}` + "\n\ndata: [DONE]\n\n"
			usage, err := OaiResponsesStreamHandler(c, info, &http.Response{
				StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(body)),
			})
			require.Nil(t, err)
			require.NotNil(t, usage)
			assert.Equal(t, 20, usage.PromptTokens)
			assert.Equal(t, 5, usage.CompletionTokens)
			assert.Contains(t, w.Body.String(), "response.done")
			assert.Equal(t, tc.want, info.StreamStatus.OutcomeSnapshot().Response)
			service.MarkRequestPolicySuccess(c, info.StreamStatus)
			assert.Equal(t, tc.want == relaycommon.ResponseOutcomeCompleted, service.RequestPolicy(c).Successful)
		})
	}
}

func TestOaiResponsesStreamHandlerSuppressesCapacityFailure(t *testing.T) {
	c, w := newResponsesTestContext()
	info := &relaycommon.RelayInfo{DisablePing: true}
	body := strings.Join([]string{
		`data: {"type":"response.failed","response":{"status":"failed","error":{"type":"server_error","code":"server_is_overloaded","message":"Selected model is at capacity. Please try a different model."}}}`,
		"",
		"data: [DONE]",
		"",
	}, "\n")
	resp := &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(bytes.NewBufferString(body)),
		Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
	}

	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = oldTimeout })

	usage, apiErr := OaiResponsesStreamHandler(c, info, resp)
	assert.Nil(t, usage)
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusServiceUnavailable, apiErr.StatusCode)
	assert.True(t, types.IsModelCapacityError(apiErr))
	assert.NotContains(t, w.Body.String(), "response.failed")
}

func TestOaiResponsesStreamHandlerForwardsOrdinaryFailure(t *testing.T) {
	c, w := newResponsesTestContext()
	c.Set(string(constant.ContextKeyChannelBaseUrl), "https://relay.private.example/v1")
	info := &relaycommon.RelayInfo{DisablePing: true}
	body := strings.Join([]string{
		`data: {"type":"response.failed","response":{"status":"failed","error":{"type":"server_error","code":"invalid_prompt","message":"invalid prompt for group vip at https://relay.private.example/v1/responses","metadata":{"host":"RELAY.private.example"}}}}`,
		"",
		"data: [DONE]",
		"",
	}, "\n")
	resp := &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(strings.NewReader(body)),
		Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
	}
	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = oldTimeout })

	usage, apiErr := OaiResponsesStreamHandler(c, info, resp)
	require.NotNil(t, usage)
	assert.Nil(t, apiErr)
	assert.Contains(t, w.Body.String(), "response.failed")
	assert.Contains(t, w.Body.String(), `"code":"invalid_prompt"`)
	assert.Contains(t, w.Body.String(), "invalid prompt for group vip at https://***.example/***/***")
	assert.NotContains(t, strings.ToLower(w.Body.String()), "relay.private.example")
}

func TestForwardedStreamMasksOnlyUpstreamErrorFields(t *testing.T) {
	for _, tc := range []struct {
		name, data, want string
	}{
		{
			name: "chat failure",
			data: `{"error":{"message":"group vip: relay.private.example failed, see https://docs.example.org/help","code":"upstream_error"},"id":9007199254740993}`,
			want: `{"error":{"message":"group vip: ***.***.example failed, see https://docs.example.org/help","code":"upstream_error"},"id":9007199254740993}`,
		},
		{
			name: "bare error with escaped domain",
			data: `{"type":"error","message":"relay\u002eprivate.example","event_id":"evt_1"}`,
			want: `{"type":"error","message":"***.***.example","event_id":"evt_1"}`,
		},
		{
			name: "ordinary text and tool output",
			data: `{"error":null,"choices":[{"delta":{"content":"https://relay.private.example/v1","tool_calls":[{"function":{"arguments":"relay.private.example"}}]}}]}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, w := newResponsesTestContext()
			c.Set(string(constant.ContextKeyChannelBaseUrl), "https://relay.private.example")
			require.NoError(t, sendStreamData(c, &relaycommon.RelayInfo{}, tc.data, false, false))
			want := tc.want
			if want == "" {
				want = tc.data
			}
			assert.Equal(t, "data: "+want+"\n\n", w.Body.String())
		})
	}
}

func TestOaiResponsesCapacityRetryPreservesResponseModelEvidence(t *testing.T) {
	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = oldTimeout })
	for _, tc := range []struct {
		name   string
		prefix string
	}{
		{name: "failure is the first event"},
		{name: "failure differs from the created model", prefix: "data: {\"type\":\"response.created\",\"response\":{\"model\":\"mapped\"}}\n\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, w := newResponsesTestContext()
			info := &relaycommon.RelayInfo{
				DisablePing:     true,
				OriginModelName: "requested",
				ChannelMeta:     &relaycommon.ChannelMeta{UpstreamModelName: "mapped", IsModelMapped: true},
			}
			body := tc.prefix + `data: {"type":"response.failed","response":{"model":"returned","status":"failed","error":{"type":"server_error","code":"server_is_overloaded","message":"Selected model is at capacity. Please try a different model."}}}` + "\n\n"
			usage, apiErr := OaiResponsesStreamHandler(c, info, &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
				Body:       io.NopCloser(strings.NewReader(body)),
			})
			assert.Nil(t, usage)
			require.NotNil(t, apiErr)
			assert.Equal(t, http.StatusServiceUnavailable, apiErr.StatusCode)
			assert.True(t, types.IsModelCapacityError(apiErr))
			assert.NotContains(t, w.Body.String(), "response.failed")
			assert.Equal(t, "mapped", info.UpstreamModelName)
			other := model.NewLogOther()
			service.AppendResponseModelLogInfo(info, other)
			assert.Equal(t, relaycommon.ResponseModel{
				RequestedModel: "requested",
				UpstreamModel:  "mapped",
				ReturnedModel:  "returned",
			}, other.Snapshot()["response_model"])
		})
	}
}
