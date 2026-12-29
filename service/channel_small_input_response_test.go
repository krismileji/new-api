package service

import (
	"fmt"
	"github.com/QuantumNous/new-api/tokenkit"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestChannelSmallInputResponseCompleteContextAndUnknownInputs(t *testing.T) {
	previous := constant.CountToken
	constant.CountToken = false
	t.Cleanup(func() { constant.CountToken = previous })
	for _, tc := range []struct {
		name, body string
		request    dto.Request
		valid      bool
	}{
		{"chat", `{"model":"gpt-4o","messages":[{"role":"system","content":"完整系统提示"},{"role":"user","content":"hello"}]}`, &dto.GeneralOpenAIRequest{}, true},
		{"responses", `{"model":"gpt-4o","input":"hello","instructions":"完整系统提示"}`, &dto.OpenAIResponsesRequest{}, true},
		{"claude", `{"model":"claude-sonnet-4","system":"完整系统提示","messages":[{"role":"user","content":"hello"}],"max_tokens":10}`, &dto.ClaudeRequest{}, true},
		{"gemini", `{"contents":[{"role":"user","parts":[{"text":"hello"}]}],"systemInstruction":{"parts":[{"text":"完整系统提示"}]}}`, &dto.GeminiChatRequest{}, true},
		{"referenced context", `{"input":"hello","previous_response_id":"resp_previous"}`, &dto.OpenAIResponsesRequest{}, false},
		{"image", `{"messages":[{"role":"user","content":[{"type":"image_url","image_url":{"url":"https://invalid.example/image.png"}}]}]}`, &dto.GeneralOpenAIRequest{}, false},
		{"required tool", `{"messages":[{"role":"user","content":"hello"}],"tool_choice":"required"}`, &dto.GeneralOpenAIRequest{}, false},
		{"json schema", `{"messages":[{"role":"user","content":"hello"}],"response_format":{"type":"json_schema"}}`, &dto.GeneralOpenAIRequest{}, false},
		{"gemini cached", `{"contents":[{"parts":[{"text":"hello"}]}],"cachedContent":"cachedContents/1"}`, &dto.GeminiChatRequest{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.NoError(t, common.UnmarshalJsonStr(tc.body, tc.request))
			info := &relaycommon.RelayInfo{Request: tc.request, OriginModelName: "gpt-4o", RelayMode: relayconstant.RelayModeChatCompletions}
			tokens, _, valid := EstimateChannelSmallInput(info)
			assert.Equal(t, tc.valid, valid)
			if valid {
				assert.Positive(t, tokens)
			}
		})
	}
	var short, full dto.GeneralOpenAIRequest
	require.NoError(t, common.UnmarshalJsonStr(`{"messages":[{"role":"user","content":"hello"}]}`, &short))
	full = short
	full.Messages = append([]dto.Message{{Role: "system", Content: strings.Repeat("system context ", 50)}}, full.Messages...)
	info := &relaycommon.RelayInfo{Request: &short, OriginModelName: "gpt-4o", RelayMode: relayconstant.RelayModeChatCompletions}
	shortTokens, _, valid := EstimateChannelSmallInput(info)
	require.True(t, valid)
	info.Request = &full
	fullTokens, _, valid := EstimateChannelSmallInput(info)
	require.True(t, valid)
	assert.Greater(t, fullTokens, shortTokens)
	info.IsChannelTest = true
	_, _, valid = EstimateChannelSmallInput(info)
	assert.False(t, valid)
}

func TestChannelSmallInputRechecksChangedRequest(t *testing.T) {
	c := &gin.Context{}
	request := &dto.OpenAIResponsesRequest{Input: []byte(`"hello"`), MaxOutputTokens: common.GetPointer(uint(5))}
	info := &relaycommon.RelayInfo{Request: request, OriginModelName: "gpt-4o", RelayFormat: types.RelayFormatOpenAIResponses, RelayMode: relayconstant.RelayModeResponses}
	short, limit, valid := EstimateChannelSmallInputForRequest(c, info)
	require.True(t, valid)
	require.NotNil(t, limit)
	*limit = 0
	again, limit, valid := EstimateChannelSmallInputForRequest(c, info)
	require.True(t, valid)
	assert.Equal(t, short, again)
	require.NotNil(t, limit)
	assert.Equal(t, 5, *limit)

	// A retry can reuse the same DTO while changing its content or limits.
	request.Input = []byte(`[{"type":"function_call_output","output":"` + strings.Repeat("code ", 100) + `"}]`)
	*request.MaxOutputTokens = 0
	long, limit, valid := EstimateChannelSmallInputForRequest(c, info)
	require.True(t, valid)
	assert.Greater(t, long, short)
	require.NotNil(t, limit)
	assert.Zero(t, *limit)

	info.OriginModelName = "claude-sonnet-4-5"
	want, _, valid := EstimateChannelSmallInput(info)
	require.True(t, valid)
	require.NotEqual(t, long, want)
	got, _, valid := EstimateChannelSmallInputForRequest(c, info)
	require.True(t, valid)
	assert.Equal(t, want, got)

	request.PreviousResponseID = "resp_previous"
	_, _, valid = EstimateChannelSmallInputForRequest(c, info)
	assert.False(t, valid)
	request.PreviousResponseID = ""
	request.MaxOutputTokens = nil
	got, limit, valid = EstimateChannelSmallInputForRequest(c, info)
	assert.True(t, valid)
	assert.Equal(t, want, got)
	assert.Nil(t, limit)
}

func BenchmarkChannelSmallInputAdmission(b *testing.B) {
	var items []map[string]string
	for i := range 384 {
		var code strings.Builder
		for j := range 24 {
			fmt.Fprintf(&code, "func handleResult%d(ctx context.Context, item Item) error {\n    // 读取记录\n    return persist(ctx, item.ID, %d)\n}\n", i*24+j, 1000+j)
		}
		items = append(items, map[string]string{"type": "function_call_output", "call_id": fmt.Sprintf("call_%d", i), "output": code.String()})
	}
	input, err := common.Marshal(items)
	require.NoError(b, err)
	info := &relaycommon.RelayInfo{
		Request:         &dto.OpenAIResponsesRequest{Input: input, MaxOutputTokens: common.GetPointer(uint(4096))},
		OriginModelName: "gpt-5-codex",
		RelayFormat:     types.RelayFormatOpenAIResponses,
		RelayMode:       relayconstant.RelayModeResponses,
	}
	want, _, valid := EstimateChannelSmallInput(info)
	require.True(b, valid)
	for _, name := range []string{"independent", "request_scoped"} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(input)))
			for b.Loop() {
				var c *gin.Context
				if name == "request_scoped" {
					c = &gin.Context{}
				}
				// Check before reservation and again at admission.
				for range 2 {
					got, limit, ok := EstimateChannelSmallInputForRequest(c, info)
					if !ok || got != want || limit == nil || *limit != 4096 {
						b.Fatal("unexpected small input estimate")
					}
				}
			}
		})
	}
}

func TestChannelSmallInputResponseHonorsOutputLimit(t *testing.T) {
	text := "第一行中文\nSecond line with extra output."
	for _, limit := range []int{0, 1, 5, 1000} {
		result := BuildChannelSmallInputText(text, "gpt-4o", 42, &limit)
		assert.LessOrEqual(t, result.OutputTokens, limit)
		assert.Equal(t, 42, result.InputTokens)
		assert.Equal(t, tokenkit.Count("gpt-4o", result.Text), result.OutputTokens)
		assert.Equal(t, limit < tokenkit.Count("gpt-4o", text), result.Truncated)
	}
}
