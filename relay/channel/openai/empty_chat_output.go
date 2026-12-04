package openai

import (
	"errors"
	"net/http"
	"strings"

	"github.com/MoeForge/moego/ojson"
	"github.com/QuantumNous/new-api/relaykit/types"
)

func newEmptyResponseError() *types.NewAPIError {
	return types.NewOpenAIError(errors.New("上游输出 Token 数为 0"), types.ErrorCodeEmptyResponse, http.StatusBadGateway)
}

// streamHasGeneratedOutput distinguishes generated output from role/created
// events. Once output starts, zero-usage retry must not hold or replay the stream.
func streamHasGeneratedOutput(data string, responses bool) bool {
	doc := ojson.Get(data, "@this")
	if responses {
		kind := doc.Get("type").String()
		if strings.HasSuffix(kind, ".delta") {
			return doc.Get("delta").String() != ""
		}
		if kind == "response.output_item.added" {
			switch doc.Get("item.type").String() {
			case "", "message", "reasoning":
				return false
			default:
				return true // Tool calls can start before any argument delta.
			}
		}
		return false
	}
	output := false
	doc.Get("choices").ForEach(func(_, choice ojson.Result) bool {
		for _, field := range []string{"content", "reasoning_content", "reasoning", "refusal", "tool_calls", "function_call", "audio"} {
			value := choice.Get("delta." + field)
			if value.Exists() && value.Type != ojson.Null && value.Raw != `""` && value.Raw != "[]" && value.Raw != "{}" {
				output = true
				return false
			}
		}
		return true
	})
	return output
}
