package service

import (
	"strconv"
	"strings"

	"github.com/MoeForge/moego/ojson"
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/tokenkit"
)

func snapshotContextCheckAttribution(response []byte, path string) string {
	if len(response) == 0 || len(response) > contextCheckMaxBody {
		return ""
	}
	value := ojson.GetBytesNoCopy(response, path+".attribution")
	if !value.Exists() || value.Type == ojson.Null {
		return ""
	}
	if len(value.Raw) > 256<<10 {
		return "{}"
	}
	return strings.Clone(value.Raw)
}

func contextCheckAttribution(raw string, reported int) (int, bool) {
	a := ojson.Get(raw, "@this")
	items := a.Get("items")
	if !items.IsObject() || !a.IsObject() {
		return 0, false
	}
	total, entries := 0, 0
	for _, field := range []ojson.Result{items, a.Get("request_fields")} {
		if !field.Exists() || field.Type == ojson.Null {
			continue
		}
		if !field.IsObject() {
			return 0, false
		}
		valid := true
		field.ForEach(func(_, value ojson.Result) bool {
			n, err := strconv.ParseInt(value.Get("input_tokens").Raw, 10, 32)
			entries++
			valid = err == nil && n >= 0 && n <= int64(reported-total) && entries <= 2048
			if valid {
				total += int(n)
			}
			return valid
		})
		if !valid {
			return 0, false
		}
	}
	return total, total > 0
}

func estimateChannelContext(body []byte, protocol, model string) (int, string) {
	if len(body) == 0 {
		return 0, "body_unavailable"
	}
	doc := ojson.GetBytesNoCopy(body, "@this")
	for _, key := range []string{"conversation", "previous_response_id", "prompt", "context_management", "container", "mcp_servers"} {
		v := doc.Get(key)
		if v.Exists() && v.Type != ojson.Null && v.Raw != `""` {
			return 0, "stateful_input"
		}
	}
	var request dto.Request
	family := tokenkit.ModelFamily(model)
	messages := doc.Get("messages")
	switch protocol {
	case "responses":
		input := doc.Get("input")
		if family == tokenkit.FamilyOpenAI && (input.IsArray() || input.Type == ojson.String) && isContextCheckText(input, 0) {
			request = &dto.OpenAIResponsesRequest{}
		}
	case "chat_completions":
		if family == tokenkit.FamilyOpenAI && messages.IsArray() && isContextCheckText(messages, 0) {
			request = &dto.GeneralOpenAIRequest{}
		}
	case "claude_messages":
		if (family == tokenkit.FamilyClaude || family == tokenkit.FamilyClaude47) &&
			messages.IsArray() && isContextCheckText(messages, 0) && isContextCheckText(doc.Get("system"), 0) {
			request = &dto.ClaudeRequest{}
		}
	}
	if request == nil || common.Unmarshal(body, request) != nil {
		return 0, "unsupported_input"
	}
	meta := request.GetTokenCountMeta()
	if meta == nil || len(meta.Files) > 0 || meta.CombineText == "" || meta.TokenType == types.TokenTypeTextNumber {
		return 0, "unsupported_input"
	}
	count := tokenkit.Count(model, meta.CombineText)
	if protocol == "chat_completions" {
		count += meta.MessagesCount*3 + meta.NameCount*3 + meta.ToolsCount*8 + 3
	}
	if count <= 0 {
		return 0, "unsupported_input"
	}
	return count, ""
}

// Only estimate shapes the request DTO's token counter can account for.
func isContextCheckText(node ojson.Result, depth int) bool {
	if depth > 12 {
		return false
	}
	if node.Type == ojson.Null || node.Type == ojson.String {
		return true
	}
	if node.IsArray() {
		valid := true
		node.ForEach(func(_, item ojson.Result) bool {
			valid = isContextCheckText(item, depth+1)
			return valid
		})
		return valid
	}
	if !node.IsObject() {
		return false
	}
	switch node.Get("type").String() {
	case "", "message", "input_text", "output_text", "text", "function_call", "custom_tool_call", "tool_use", "tool_result":
		return isContextCheckText(node.Get("content"), depth+1)
	case "function_call_output", "custom_tool_call_output":
		return isContextCheckText(node.Get("output"), depth+1)
	default:
		return false
	}
}
