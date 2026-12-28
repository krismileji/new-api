package openai

import (
	"strings"
	"testing"

	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestObserveStreamChoicesDedupesFunctionCallNames(t *testing.T) {
	info := &relaycommon.RelayInfo{StreamStatus: relaycommon.NewStreamStatus()}
	seen := make(map[string]struct{})
	var names []string

	chunks := []string{
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"c1","type":"function","function":{"name":"get_weather","arguments":""}}]}}]}`,
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"{\"q\":"}}]}}]}`,
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"x\"}"}}]}}]}`,
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":1,"id":"c2","type":"function","function":{"name":"get_time","arguments":""}}]}}]}`,
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":1,"function":{"arguments":"{}"}}]}}]}`,
	}
	for _, chunk := range chunks {
		observeStreamChoices(info, chunk, seen, &names)
	}

	require.Len(t, names, 2)
	assert.Equal(t, []string{"get_weather", "get_time"}, names)
	assert.Empty(t, info.StreamStatus.ResponseOutcome(), "tool call deltas carry no finish reason")

	observeStreamChoices(info, `{"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`, seen, &names)
	assert.Equal(t, "completed", info.StreamStatus.ResponseOutcome())
	assert.False(t, info.PerformanceBusinessRejection)

	filtered := &relaycommon.RelayInfo{StreamStatus: relaycommon.NewStreamStatus()}
	observeStreamChoices(filtered, `{"choices":[{"index":0,"delta":{},"finish_reason":"content_filter"}]}`, map[string]struct{}{}, &names)
	assert.True(t, filtered.PerformanceBusinessRejection)
}

func TestStreamTokenDataAndObservations(t *testing.T) {
	const mixed = `{"model":"other","choices":[{"text":"legacy","delta":{"content":"answer","reasoning_content":"thought","tool_calls":[{"id":"c1","type":"function","function":{"name":"lookup","arguments":"{}"}}]},"finish_reason":"stop"}]}`
	const invalidChat = `{"model":"other","choices":[{"text":"legacy","delta":{"content":{}},"finish_reason":"stop"}]}`
	for _, tc := range []struct {
		name, data, wantText, outcome string
		mode                          int
		wantErr, wantChat             bool
	}{
		{name: "chat", mode: relayconstant.RelayModeChatCompletions, data: mixed, wantText: "answerthoughtlookup{}", outcome: "completed", wantChat: true},
		{name: "invalid chat", mode: relayconstant.RelayModeChatCompletions, data: invalidChat, wantErr: true, outcome: "completed"},
		{name: "legacy", mode: relayconstant.RelayModeCompletions, data: `{"choices":[{"text":"legacy","finish_reason":"stop"}]}`, wantText: "legacy", outcome: "completed"},
		{name: "legacy ignores invalid delta", mode: relayconstant.RelayModeCompletions, data: invalidChat, wantText: "legacy", outcome: "completed"},
		{name: "invalid legacy text", mode: relayconstant.RelayModeCompletions, data: `{"choices":[{"text":{},"finish_reason":"stop"}]}`, wantErr: true, outcome: "completed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			info := &relaycommon.RelayInfo{RelayMode: tc.mode, StreamStatus: relaycommon.NewStreamStatus()}
			var text strings.Builder
			var tools int
			var names []string
			seen := make(map[string]struct{})
			// The upstream finish reason survives even if the selected
			// client's typed decoder rejects a field in the same chunk.
			observeStreamChoices(info, tc.data, seen, &names)
			err := processTokenData(info, tc.data, &text, &tools)
			if tc.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, tc.wantText, text.String())
			assert.Equal(t, tc.outcome, info.StreamStatus.ResponseOutcome())
			if tc.wantChat {
				require.NotNil(t, info.ResponseModel)
				assert.Equal(t, "other", info.ResponseModel.ReturnedModel)
				assert.Equal(t, 1, tools)
				assert.Equal(t, []string{"lookup"}, names)
			} else {
				assert.Nil(t, info.ResponseModel)
				assert.Zero(t, tools)
				assert.Empty(t, names)
			}
		})
	}
}

func BenchmarkChatStreamTokenData(b *testing.B) {
	const data = `{"id":"chatcmpl-123","object":"chat.completion.chunk","created":1700000000,"model":"gpt-4o","choices":[{"index":0,"delta":{"content":"hello"},"finish_reason":null}]}`
	info := &relaycommon.RelayInfo{RelayMode: relayconstant.RelayModeChatCompletions, OriginModelName: "gpt-4o", StreamStatus: relaycommon.NewStreamStatus()}
	seen := make(map[string]struct{})
	var names []string
	var text strings.Builder
	var tools int
	b.ReportAllocs()
	for b.Loop() {
		text.Reset()
		observeStreamChoices(info, data, seen, &names)
		if err := processTokenData(info, data, &text, &tools); err != nil {
			b.Fatal(err)
		}
	}
	require.Equal(b, "hello", text.String())
}
