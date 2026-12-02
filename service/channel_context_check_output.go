package service

import (
	"strconv"
	"strings"

	"github.com/MoeForge/moego/ojson"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/tokenkit"
)

type contextCheckOutput struct {
	Reported   *int   `json:"reported,omitempty"`
	Reasoning  int    `json:"reasoning,omitempty"`
	Reference  *int   `json:"reference,omitempty"`
	Difference int    `json:"difference"`
	Anomaly    bool   `json:"anomaly"`
	Reason     string `json:"reason,omitempty"`
}

type contextCheckOutputPart struct {
	kind string
	item int64
	part int64
}

const contextCheckMaxOutputParts = 2048

type contextCheckOutputText struct {
	parts        map[contextCheckOutputPart]*strings.Builder
	chatFinished map[int64]bool
	bytes        int
	reasoning    bool
	incomplete   bool
	truncated    bool
}

type contextCheckOutputCapture struct {
	text           contextCheckOutputText
	reported       *int
	reasoning      int
	reasoningKnown bool
	invalidDetails bool
	nonTextUsage   bool
	observed       bool
	stream         bool
	completed      bool
}

func (t *contextCheckOutputText) truncate() {
	t.parts = nil
	t.chatFinished = nil
	t.truncated = true
}

func (t *contextCheckOutputText) add(part contextCheckOutputPart, value ojson.Result) {
	if value.Type == ojson.Null {
		return
	}
	if value.Type != ojson.String {
		t.incomplete = true
		return
	}
	t.write(part, value.String())
}

func (t *contextCheckOutputText) write(part contextCheckOutputPart, text string) {
	if t.truncated {
		return
	}
	body := t.parts[part]
	if len(text) > contextCheckMaxBody-t.bytes || (body == nil && len(t.parts) >= contextCheckMaxOutputParts) {
		t.truncate()
		return
	}
	if body == nil {
		if t.parts == nil {
			t.parts = make(map[contextCheckOutputPart]*strings.Builder)
		}
		body = &strings.Builder{}
		t.parts[part] = body
	}
	body.WriteString(text)
	t.bytes += len(text)
}

func (capture *contextCheckOutputCapture) observeUsage(protocol string, usage ojson.Result) {
	total := usage.Get("output_tokens")
	details := usage.Get("output_tokens_details")
	if protocol == "chat_completions" {
		if completion := usage.Get("completion_tokens"); completion.Exists() {
			total = completion
		}
		if completionDetails := usage.Get("completion_tokens_details"); completionDetails.IsObject() {
			details = completionDetails
		}
	}
	if !total.Exists() {
		return
	}
	capture.reported = nil
	capture.reasoning = 0
	capture.reasoningKnown = false
	capture.invalidDetails = false
	capture.nonTextUsage = false

	reported, err := strconv.ParseInt(total.Raw, 10, 32)
	if err != nil || reported < 0 {
		return
	}
	capture.reported = new(int(reported))
	capture.nonTextUsage = details.Get("audio_tokens").Int() > 0 ||
		details.Get("image_tokens").Int() > 0 || details.Get("rejected_prediction_tokens").Int() > 0

	reasoning := details.Get("reasoning_tokens")
	if protocol == "claude_messages" {
		reasoning = details.Get("thinking_tokens")
	}
	if reasoning.Exists() && reasoning.Type != ojson.Null {
		count, err := strconv.ParseInt(reasoning.Raw, 10, 32)
		capture.invalidDetails = err != nil || count < 0 || count > reported
		if !capture.invalidDetails {
			capture.reasoning, capture.reasoningKnown = int(count), true
		}
	}
}

func (capture *contextCheckOutputCapture) observeResponse(protocol string, raw []byte, usagePath string) {
	capture.observed = true
	capture.observeUsage(protocol, ojson.GetBytesNoCopy(raw, usagePath))
	if len(raw) > contextCheckMaxBody {
		capture.text.truncate()
		return
	}
	frame := ojson.GetBytesNoCopy(raw, "@this")
	switch protocol {
	case "chat_completions":
		capture.text.chatChoices(frame.Get("choices"), "message")
	case "responses":
		if usagePath == "response.usage" {
			frame = frame.Get("response")
		}
		capture.text.responsesItems(frame.Get("output"))
	case "claude_messages":
		capture.text.incomplete = strings.EqualFold(frame.Get("stop_reason").String(), "refusal")
		content := frame.Get("content")
		if !content.IsArray() {
			capture.text.incomplete = true
			return
		}
		for index, block := range content.Array() {
			capture.text.claudeBlock(int64(index), block)
		}
	}
}

func (capture *contextCheckOutputCapture) observeStream(protocol, data string) {
	capture.observed, capture.stream = true, true
	frame := ojson.Get(data, "@this")
	switch protocol {
	case "chat_completions":
		capture.observeUsage(protocol, frame.Get("usage"))
		if !capture.text.truncated {
			capture.text.chatChoices(frame.Get("choices"), "delta")
		}
	case "claude_messages":
		switch frame.Get("type").String() {
		case "message_delta":
			// message_start only describes usage before the generated output.
			capture.observeUsage(protocol, frame.Get("usage"))
			capture.text.incomplete = capture.text.incomplete || strings.EqualFold(frame.Get("delta.stop_reason").String(), "refusal")
		case "message_stop":
			capture.completed = true
		default:
			if !capture.text.truncated {
				capture.text.claudeFrame(frame)
			}
		}
	}
}

func (capture *contextCheckOutputCapture) estimate(protocol, model string) contextCheckOutput {
	text := &capture.text
	output := contextCheckOutput{Reported: capture.reported, Reasoning: capture.reasoning, Reason: "response_unavailable"}
	if !capture.observed || text.truncated {
		return output
	}
	if capture.stream && !capture.completed {
		if protocol != "chat_completions" || len(text.chatFinished) == 0 {
			return output
		}
		for _, finished := range text.chatFinished {
			if !finished {
				return output
			}
		}
	}
	if output.Reported == nil {
		output.Reason = "usage_unavailable"
		return output
	}

	family := tokenkit.ModelFamily(model)
	if capture.invalidDetails || (text.reasoning && capture.reasoningKnown && output.Reasoning == 0) {
		output.Reason = "invalid_output_reasoning"
		return output
	}
	if !capture.reasoningKnown && (text.reasoning ||
		(family == tokenkit.FamilyOpenAI && dto.GetOpenAIChatCapabilities(strings.ToLower(model), "").UseMaxCompletionTokens)) {
		output.Reason = "unsupported_output_reasoning"
		return output
	}
	if text.incomplete || capture.nonTextUsage ||
		(family != tokenkit.FamilyOpenAI && family != tokenkit.FamilyClaude && family != tokenkit.FamilyClaude47) {
		output.Reason = "unsupported_output"
		return output
	}
	visible := *output.Reported - output.Reasoning
	if len(text.parts) == 0 && visible > 0 {
		return output
	}
	reference := 0
	for part, body := range text.parts {
		reference += tokenkit.Count(model, body.String())
		if part.kind == "tool_name" {
			// Use the relay's approximate output overhead per generated tool call.
			if protocol == "claude_messages" {
				reference += 40
			} else {
				reference += 7
			}
		}
	}
	output.Reference = &reference
	output.Difference = visible - reference
	output.Anomaly = output.Difference >= 1000 && int64(output.Difference)*5 >= int64(reference)
	output.Reason = ""
	return output
}

func (t *contextCheckOutputText) chatChoices(choices ojson.Result, field string) {
	for _, choice := range choices.Array() {
		index := choice.Get("index").Int()
		if t.truncated {
			return
		}
		finishReason := choice.Get("finish_reason")
		t.incomplete = t.incomplete || finishReason.String() == constant.FinishReasonContentFilter
		if field == "delta" {
			finished, known := t.chatFinished[index]
			if !known && len(t.chatFinished) >= contextCheckMaxOutputParts {
				t.truncate()
				return
			}
			if t.chatFinished == nil {
				t.chatFinished = make(map[int64]bool)
			}
			t.chatFinished[index] = finished || (finishReason.Type == ojson.String && finishReason.String() != "")
		}
		message := choice.Get(field)
		content := message.Get("content")
		if content.IsArray() {
			for partIndex, part := range content.Array() {
				switch part.Get("type").String() {
				case "text", "output_text":
					t.add(contextCheckOutputPart{"text", index, int64(partIndex)}, part.Get("text"))
				case "refusal":
					t.add(contextCheckOutputPart{"refusal", index, int64(partIndex)}, part.Get("refusal"))
				default:
					t.incomplete = true
				}
			}
		} else {
			t.add(contextCheckOutputPart{"text", index, 0}, content)
		}
		t.add(contextCheckOutputPart{"refusal", index, 0}, message.Get("refusal"))
		t.reasoning = t.reasoning || message.Get("reasoning").String() != "" ||
			message.Get("reasoning_content").String() != "" || message.Get("reasoning_details.#").Int() > 0
		for _, name := range []string{"audio", "images", "function_call"} {
			value := message.Get(name)
			t.incomplete = t.incomplete || (value.Exists() && value.Type != ojson.Null)
		}
		for i, tool := range message.Get("tool_calls").Array() {
			part := int64(i)
			if tool.Get("index").Exists() {
				part = tool.Get("index").Int()
			}
			function := tool.Get("function")
			if !function.IsObject() {
				t.incomplete = true
				continue
			}
			t.add(contextCheckOutputPart{"tool_name", index, part}, function.Get("name"))
			t.add(contextCheckOutputPart{"tool_arguments", index, part}, function.Get("arguments"))
		}
	}
}

func (t *contextCheckOutputText) responsesItems(items ojson.Result) {
	if !items.IsArray() {
		t.incomplete = true
		return
	}
	for index, item := range items.Array() {
		switch item.Get("type").String() {
		case "message":
			for partIndex, part := range item.Get("content").Array() {
				switch part.Get("type").String() {
				case "output_text":
					t.add(contextCheckOutputPart{"text", int64(index), int64(partIndex)}, part.Get("text"))
				case "refusal":
					t.add(contextCheckOutputPart{"refusal", int64(index), int64(partIndex)}, part.Get("refusal"))
				default:
					t.incomplete = true
				}
			}
		case "function_call", "custom_tool_call":
			t.add(contextCheckOutputPart{"tool_name", int64(index), 0}, item.Get("name"))
			args := item.Get("arguments")
			if item.Get("type").String() == "custom_tool_call" {
				args = item.Get("input")
			}
			t.add(contextCheckOutputPart{"tool_arguments", int64(index), 0}, args)
		case "reasoning":
			t.reasoning = true
		default:
			t.incomplete = true
		}
	}
}

func (t *contextCheckOutputText) claudeBlock(index int64, block ojson.Result) {
	switch block.Get("type").String() {
	case "text":
		t.add(contextCheckOutputPart{"text", index, 0}, block.Get("text"))
	case "tool_use":
		t.add(contextCheckOutputPart{"tool_name", index, 0}, block.Get("name"))
		if input := block.Get("input"); input.IsObject() && input.Raw != "{}" {
			t.write(contextCheckOutputPart{"tool_arguments", index, 0}, input.Raw)
		}
	case "thinking", "redacted_thinking":
		t.reasoning = true
	default:
		t.incomplete = true
	}
}

func (t *contextCheckOutputText) claudeFrame(frame ojson.Result) {
	index := frame.Get("index").Int()
	switch frame.Get("type").String() {
	case "content_block_start":
		t.claudeBlock(index, frame.Get("content_block"))
	case "content_block_delta":
		delta := frame.Get("delta")
		switch delta.Get("type").String() {
		case "text_delta":
			t.add(contextCheckOutputPart{"text", index, 0}, delta.Get("text"))
		case "input_json_delta":
			t.add(contextCheckOutputPart{"tool_arguments", index, 0}, delta.Get("partial_json"))
		case "thinking_delta", "signature_delta":
			t.reasoning = true
		case "citations_delta":
		default:
			t.incomplete = true
		}
	}
}
