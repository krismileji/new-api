package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCompareResponsesChannels(t *testing.T) {
	const body = `{"model":"gpt-6.2-sol","input":"sample","stream":true}`
	requests := make(chan string, 5)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestBody, err := io.ReadAll(r.Body)
		if !assert.NoError(t, err) {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "/v1/responses", r.URL.Path)
		assert.Equal(t, body, string(requestBody))
		key := r.Header.Get("Authorization")
		requests <- key
		w.Header().Set("X-Oneapi-Request-Id", "gateway-request")
		switch key {
		case "Bearer sk-test-12":
			w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
			fmt.Fprint(w, "event: response.completed\r\n"+`data: {"type":"response.completed","response":`+"\r\n"+`data: {"id":"reference","model":"gpt-6.2-sol","status":"completed","usage":{"input_tokens":225157,"attribution":{"items":{"msg":{"input_tokens":220777}},"request_fields":{"instructions":{"input_tokens":4380}}}}}}`+"\r\n\r\n")
		case "Bearer sk-test-34":
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, `data: {"type":"response.completed","response":{"id":"anomaly","model":"gpt-6.2-sol","usage":{"input_tokens":361906,"attribution":{"items":{"msg":{"input_tokens":220777}},"request_fields":{"instructions":{"input_tokens":5414}}}},"billing_usage":{"input_tokens":361906}}}`+"\n\n")
		case "Bearer sk-test-56":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"id":"control","model":"gpt-6.2-sol","status":"completed","usage":{"input_tokens":224233,"input_tokens_details":{"cached_tokens":2662}}}`)
		case "Bearer sk-test-78":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"id":"other-model","model":"another-model","usage":{"input_tokens":400000}}`)
		case "Bearer sk-test-90":
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, `data: {"type":"response.incomplete"}`+"\n\n")
		default:
			t.Errorf("unexpected channel pin %s", key)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	t.Cleanup(server.Close)
	url := server.URL + "/v1/responses"
	ref := probeChannel(context.Background(), server.Client(), url, "sk-test", 12, []byte(body))
	require.Empty(t, ref.Error)
	require.NotNil(t, ref.UnattributedInputTokens)
	assert.Zero(t, *ref.UnattributedInputTokens)
	assert.Equal(t, "gateway-request", ref.RequestID)

	anomaly := probeChannel(context.Background(), server.Client(), url, "sk-test", 34, []byte(body))
	require.Empty(t, anomaly.Error)
	anomaly.compare(ref, 10000, 10)
	require.NotNil(t, anomaly.UnattributedInputTokens)
	require.NotNil(t, anomaly.ExtraInputTokens)
	require.NotNil(t, anomaly.BillingInputTokens)
	assert.Equal(t, "输入用量异常偏高", anomaly.Status)
	assert.EqualValues(t, 136749, *anomaly.ExtraInputTokens)
	assert.EqualValues(t, 135715, *anomaly.UnattributedInputTokens)
	assert.EqualValues(t, 361906, *anomaly.BillingInputTokens)

	control := probeChannel(context.Background(), server.Client(), url, "sk-test", 56, []byte(body))
	require.Empty(t, control.Error)
	control.compare(ref, 10000, 10)
	require.NotNil(t, control.ExtraInputTokens)
	require.NotNil(t, control.CachedTokens)
	assert.Nil(t, control.UnattributedInputTokens)
	assert.EqualValues(t, -924, *control.ExtraInputTokens)
	assert.EqualValues(t, 2662, *control.CachedTokens)
	assert.Equal(t, "用量差额低于阈值", control.Status)

	otherModel := probeChannel(context.Background(), server.Client(), url, "sk-test", 78, []byte(body))
	otherModel.compare(ref, 10000, 10)
	assert.Equal(t, "返回模型与参考渠道不同", otherModel.Status)
	assert.Nil(t, otherModel.ExtraInputTokens)

	incomplete := probeChannel(context.Background(), server.Client(), url, "sk-test", 90, []byte(body))
	incomplete.compare(ref, 10000, 10)
	assert.Equal(t, "检测失败", incomplete.Status)
	assert.Contains(t, incomplete.Error, "response.incomplete")
	assert.Len(t, requests, 5)
}
