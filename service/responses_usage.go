package service

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/MoeForge/moego/ojson"
	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/relayconvert"
	"github.com/QuantumNous/new-api/tokenkit"
	"github.com/samber/lo"
)

// ResponsesUsageAccumulator owns the accounting facts for one Responses stream.
// HTTP SSE and WebSocket transports feed the same events into it, then settle
// Finish's usage through the normal text billing path, including interrupted
// streams. Observe and Finish must be called by the same stream owner.
type ResponsesUsageAccumulator struct {
	info            *relaycommon.RelayInfo
	usage           *dto.Usage
	outputText      strings.Builder
	toolInput       strings.Builder
	hasToolPayload  bool
	pendingInput    *responsesCall
	anonymousInputs map[responsesInputSnapshot]int
	buffered        *bufferedResponseDeltas
	tools           responsesToolUsage
	started         bool
	finished        bool
	hasUsage        bool
	// OutputEstimated distinguishes a local stream count from a reported
	// snapshot when the terminal response omitted usage.
	OutputEstimated bool
	// SawTool includes function and custom calls even when the only
	// evidence was a final input snapshot.
	SawTool bool
}

func NewResponsesUsageAccumulator(info *relaycommon.RelayInfo) *ResponsesUsageAccumulator {
	return &ResponsesUsageAccumulator{info: info, usage: &dto.Usage{}}
}

// Buffered streams can supply answer text only in output_item.done. Keep the
// other generated deltas separate so replacing the answer never loses them.
type bufferedResponseDeltas struct {
	reasoning strings.Builder
	other     strings.Builder
}

func NewBufferedResponsesUsageAccumulator(info *relaycommon.RelayInfo) *ResponsesUsageAccumulator {
	a := NewResponsesUsageAccumulator(info)
	a.buffered = &bufferedResponseDeltas{}
	return a
}

// Decode 先记录原始 Responses 事件再交给转换器。WebSocket 已解析外层信封，
// 直接调用同一个 Observe，不能根据转换器补出的 completed 事件结算。
func (a *ResponsesUsageAccumulator) Decode(data string) (*dto.ResponsesStreamResponse, error) {
	var event dto.ResponsesStreamResponse
	if err := common.UnmarshalJsonStr(data, &event); err != nil {
		return nil, err
	}
	a.Observe(&event, common.StringToByteSlice(data))
	return &event, nil
}

// ObserveResponsesJSON 在下游转换前记录原生用量、工具调用和输出。
// 后台请求可以在 queued 或 in_progress 阶段返回空的 output。
func ObserveResponsesJSON(info *relaycommon.RelayInfo, response *dto.OpenAIResponsesResponse, raw []byte) {
	info.ObserveResponseModel(response.Model)
	status := response.StatusString()
	info.Generation.JSONUnfinished = status == "" || status == "failed" || status == "incomplete"
	if status == "failed" {
		info.Generation.JSONFailureCode = status
		if upstream := response.GetOpenAIError(); upstream != nil {
			if code, ok := upstream.Code.(string); ok && code != "" {
				info.Generation.JSONFailureCode = code
			}
		}
	}
	info.Generation.HasOutput = responsesHaveOutput(response, raw, "output.")
	if responsesRejected(response) {
		info.PerformanceBusinessRejection = true
	}
	info.Generation.Usage = &dto.Usage{}
	ApplyResponsesUsage(info.Generation.Usage, response.Usage)
	if response.Usage != nil {
		observeOpenAIUsageFields(&info.Generation.OpenAIFields, info.Generation.Usage, ojson.GetBytes(raw, "usage"))
		EstimateForwardedOutput(info, info.Generation.Usage, func() string {
			return relayconvert.ExtractOutputTextFromResponses(response)
		})
	}
	var tools responsesToolUsage
	tools.observeTerminal(info, response, raw)
}

// Responses 的 output_item.done 和末帧 output 是同一批调用的两种表示。
// 只保存调用身份，不保留参数、搜索结果或图片内容。JSON 也走同一套计数。
type responsesToolUsage struct {
	images    relaycommon.ImageGenerationCallCounter
	byID      map[string]*responsesCall
	byIndex   map[int]*responsesCall
	counts    map[string]*responsesCallCount
	committed bool
}

func (t *responsesToolUsage) observeItem(info *relaycommon.RelayInfo, item *dto.ResponsesOutput, index *int, terminal bool) {
	if item == nil || t.committed {
		return
	}
	switch item.Type {
	case dto.ResponsesOutputTypeImageGenerationCall:
		t.images.Observe(item, index)
		return
	case dto.BuildInCallWebSearchCall:
		if !info.ShouldCountResponsesWebSearch(item) {
			return
		}
	case dto.BuildInCallFunctionCall, dto.BuildInCallToolUse:
		if item.Name == "" {
			return
		}
		fallthrough
	case dto.BuildInCallFileSearchCall:
		if item.Status != "" && item.Status != "completed" {
			return
		}
	default:
		return
	}

	call := t.identify(item, index)
	if terminal && call.terminal || !terminal && call.done {
		return // 同一批事件内重放
	}
	if t.counts == nil {
		t.counts = make(map[string]*responsesCallCount)
	}
	key := item.Type + "\x00" + item.Name
	count := t.counts[key]
	if count == nil {
		count = &responsesCallCount{}
		t.counts[key] = count
	}
	// done 和末帧各自能证明一批调用。缺 ID 时两边按同名次数配对；
	// 不同的明确 ID 即使出现在相同序号也不能合并（末帧可能省略前面的项）。
	before := max(count.done, count.terminal, count.identified)
	if !call.identified && (call.id != "" || call.callID != "") {
		call.identified = true
		count.identified++
	}
	if terminal {
		call.terminal = true
		count.terminal++
	} else {
		call.done = true
		count.done++
	}
	if max(count.done, count.terminal, count.identified) > before {
		info.CountBillableToolCall(item.Type, item.Name)
	}
}

type responsesCallCount struct {
	done, terminal, identified int
}

type responsesCall struct {
	id, callID, kind, name     string
	done, terminal, identified bool
	inputBytes                 int
}

// identify 只关联身份。added 帧通常同时携带 id 和 call_id，后续帧可能各用其一。
func (t *responsesToolUsage) identify(item *dto.ResponsesOutput, index *int) *responsesCall {
	if t.byID == nil {
		t.byID = make(map[string]*responsesCall)
		t.byIndex = make(map[int]*responsesCall)
	}
	call := t.byID["id:"+item.ID]
	if call == nil {
		call = t.byID["call:"+item.CallId]
	}
	positioned := index != nil && *index >= 0
	if call == nil && positioned {
		if prev := t.byIndex[*index]; prev != nil && !prev.terminal && prev.kind == item.Type &&
			(prev.name == "" || item.Name == "" || prev.name == item.Name) &&
			(prev.id == "" || item.ID == "" || prev.id == item.ID) &&
			(prev.callID == "" || item.CallId == "" || prev.callID == item.CallId) {
			call = prev
		}
	}
	if call == nil {
		call = &responsesCall{kind: item.Type, name: item.Name}
	} else if call.name == "" {
		call.name = item.Name
	}
	if item.ID != "" {
		call.id = item.ID
		t.byID["id:"+item.ID] = call
	}
	if item.CallId != "" {
		call.callID = item.CallId
		t.byID["call:"+item.CallId] = call
	}
	if positioned {
		t.byIndex[*index] = call
	}
	return call
}

type responsesInputSnapshot struct {
	kind, name, input string
}

// A tool's final input can appear in arguments.done, output_item.done and
// the terminal output. Keep only the suffix not already received as deltas.
func (a *ResponsesUsageAccumulator) observeToolInput(event *dto.ResponsesStreamResponse, item *dto.ResponsesOutput, index *int, input string) {
	a.SawTool = true
	call := a.tools.identify(item, index)
	delta := strings.HasSuffix(event.Type, ".delta")
	if input != "" && (delta || item.Type == "custom_tool_call" || strings.TrimSpace(input) != "{}") {
		a.hasToolPayload = true
	}
	anonymous := item.ID == "" && item.CallId == "" && (index == nil || *index < 0)
	itemDone := event.Type == dto.ResponsesOutputTypeItemDone
	// Without a position, only consecutive deltas of the same kind can
	// establish a prefix. A new delta after arguments.done starts a new call.
	if prev := a.pendingInput; prev != nil && prev.kind == item.Type && call.inputBytes == 0 {
		continuation := delta && anonymous && !prev.done
		snapshot := itemDone || event.IsTerminal() || !delta && !prev.done
		prefix := a.toolInput.String()[a.toolInput.Len()-prev.inputBytes:]
		if continuation || snapshot && strings.HasPrefix(input, prefix) {
			call.inputBytes = prev.inputBytes
		}
	}
	a.pendingInput = nil
	key := responsesInputSnapshot{item.Type, item.Name, input}
	switch {
	case itemDone && anonymous && input != "":
		if a.anonymousInputs == nil {
			a.anonymousInputs = make(map[responsesInputSnapshot]int)
		}
		a.anonymousInputs[key]++
	case event.IsTerminal() && call.inputBytes == 0 && a.anonymousInputs[key] > 0:
		// A terminal replay can supply a previously absent ID. Match each
		// anonymous done once, keeping independent identical calls distinct.
		a.anonymousInputs[key]--
		call.inputBytes = len(input)
	case anonymous && !itemDone && (delta || strings.HasSuffix(event.Type, ".done")):
		a.pendingInput = call
		call.done = !delta
	}
	if !delta {
		if len(input) <= call.inputBytes {
			return
		}
		input = input[call.inputBytes:]
	}
	call.inputBytes += len(input)
	a.toolInput.WriteString(input)
}

func (a *ResponsesUsageAccumulator) observeToolItem(event *dto.ResponsesStreamResponse, item *dto.ResponsesOutput, index *int) {
	switch item.Type {
	case dto.BuildInCallFunctionCall:
		a.observeToolInput(event, item, index, item.ArgumentsString())
	case "custom_tool_call":
		a.observeToolInput(event, item, index, item.InputString())
	}
}

func (t *responsesToolUsage) observeTerminal(info *relaycommon.RelayInfo, response *dto.OpenAIResponsesResponse, raw []byte) {
	if response != nil && !t.committed {
		for i := range response.Output {
			t.observeItem(info, &response.Output[i], &i, true)
		}
	}
	// Vendor counts (including an explicit zero) override all item evidence.
	info.ApplyVendorToolUsage(raw)
	if !t.committed {
		t.images.Commit(info)
		t.committed = true
	}
}

func responsesRejected(response *dto.OpenAIResponsesResponse) bool {
	if response == nil || response.IncompleteDetails == nil {
		return false
	}
	switch response.IncompleteDetails.Reason {
	case "content_filter", "safety", "content_policy_violation":
		return true
	}
	return false
}

func responsesEventHasOutput(event *dto.ResponsesStreamResponse, raw []byte) bool {
	if event.Delta != "" || lo.FromPtr(event.Text) != "" || lo.FromPtr(event.Arguments) != "" || lo.FromPtr(event.Input) != "" {
		return true
	}
	if event.Type == "response.image_generation_call.partial_image" || event.Type == "response.refusal.done" ||
		event.Part != nil && event.Part.Text != "" {
		return true
	}
	if item := event.Item; item != nil && (responsesItemHasOutput(item) ||
		item.Type == "reasoning" && ojson.GetBytes(raw, "item.encrypted_content").Str != "") {
		return true
	}
	return responsesHaveOutput(event.Response, raw, "response.output.")
}

func responsesHaveOutput(response *dto.OpenAIResponsesResponse, raw []byte, path string) bool {
	if response == nil {
		return false
	}
	if UsageHasOutputTokens(response.Usage) {
		return true
	}
	for i := range response.Output {
		item := &response.Output[i]
		// The converter DTO omits opaque reasoning. Inspect its presence
		// on the wire without storing it or copying it into another format.
		if responsesItemHasOutput(item) || item.Type == "reasoning" &&
			ojson.GetBytes(raw, path+strconv.Itoa(i)+".encrypted_content").Str != "" {
			return true
		}
	}
	return false
}

// Message and reasoning items may start as empty placeholders. A tool call
// already carries output before the first argument delta arrives.
func responsesItemHasOutput(item *dto.ResponsesOutput) bool {
	switch item.Type {
	case "message", "reasoning":
		for _, part := range item.Content {
			if part.Text != "" || part.Type == "refusal" || len(part.Annotations) > 0 {
				return true
			}
		}
		for _, part := range item.Summary {
			if part.Text != "" {
				return true
			}
		}
		return false
	case dto.ResponsesOutputTypeImageGenerationCall:
		return item.Result != ""
	case dto.BuildInCallWebSearchCall, dto.BuildInCallFileSearchCall:
		// 仅声明搜索正在准备，尚未执行且没有实际输出。
		return item.Status == "completed" || ojson.GetBytes(item.Action, "type").Str != "" ||
			ojson.GetBytes(item.Queries, "0").Exists() || ojson.GetBytes(item.Results, "0").Exists()
	default:
		return item.Type != ""
	}
}

// Observe feeds one decoded stream event. raw is the same event's wire bytes;
// the vendor tool-usage reader runs on it once, at the terminal event.
func (a *ResponsesUsageAccumulator) Observe(event *dto.ResponsesStreamResponse, raw []byte) {
	if a == nil || event == nil || a.finished {
		return
	}
	if event.Response != nil {
		a.info.ObserveResponseModel(event.Response.Model)
		// Usage snapshots are cumulative. Some providers report the
		// prompt before a terminal event that omits usage or never arrives.
		if src := event.Response.Usage; src != nil {
			a.hasUsage = true
			ApplyResponsesUsage(a.usage, src)
			observeOpenAIUsageFields(&a.info.Generation.OpenAIFields, a.usage, ojson.GetBytes(raw, "response.usage"))
		}
	}
	a.started = true
	ObserveResponsesOutcome(a.info, event)
	a.info.Generation.HasOutput = a.info.Generation.HasOutput || responsesEventHasOutput(event, raw)
	if responsesRejected(event.Response) {
		a.info.PerformanceBusinessRejection = true
	}
	if event.IsTerminal() {
		if event.Response != nil && a.usage.CompletionTokens == 0 {
			for i := range event.Response.Output {
				a.observeToolItem(event, &event.Response.Output[i], &i)
			}
		}
		if event.Response != nil && a.outputText.Len() == 0 && (a.buffered == nil || event.IsFailure() && a.buffered.reasoning.Len() == 0) {
			// Some upstreams carry the output only on the terminal event.
			a.outputText.WriteString(relayconvert.ExtractOutputTextFromResponses(event.Response))
		}
		a.tools.observeTerminal(a.info, event.Response, raw)
		return
	}
	switch event.Type {
	case "response.output_text.delta":
		a.outputText.WriteString(event.Delta)
	case "response.reasoning_summary_text.delta", "response.reasoning_text.delta":
		if a.buffered != nil {
			a.buffered.reasoning.WriteString(event.Delta)
		} else {
			a.outputText.WriteString(event.Delta)
		}
	case "response.function_call_arguments.delta", "response.function_call_arguments.done",
		"response.custom_tool_call_input.delta", "response.custom_tool_call_input.done":
		item := dto.ResponsesOutput{Type: dto.BuildInCallFunctionCall, ID: event.ItemID, Name: event.Name}
		input := lo.FromPtr(event.Arguments)
		if strings.HasPrefix(event.Type, "response.custom_tool_call_input.") {
			item.Type = "custom_tool_call"
			input = lo.FromPtr(event.Input)
		}
		if strings.HasSuffix(event.Type, ".delta") {
			input = event.Delta
		}
		a.observeToolInput(event, &item, event.OutputIndex, input)
	case "response.refusal.delta":
		if a.buffered != nil {
			a.buffered.other.WriteString(event.Delta)
		} else {
			a.outputText.WriteString(event.Delta)
		}
	case dto.ResponsesOutputTypeItemAdded, dto.ResponsesOutputTypeItemDone:
		item := event.Item
		if item != nil && item.ID == "" && event.ItemID != "" {
			withID := *item
			withID.ID = event.ItemID
			item = &withID
		}
		if item != nil {
			a.observeToolItem(event, item, event.OutputIndex)
		}
		if event.Type == dto.ResponsesOutputTypeItemDone {
			a.tools.observeItem(a.info, item, event.OutputIndex, false)
		} else if item != nil && item.ID != "" && item.CallId != "" {
			a.tools.identify(item, event.OutputIndex)
		}
	}
}

// Finish 为断流等缺少输出计数的情况补算已收到的内容。估算只用于计费，不改写上游事件。
func (a *ResponsesUsageAccumulator) Finish() *dto.Usage {
	return a.finish(nil, "")
}

// FinishConverted uses the converter's complete tool text, including names
// and recovered calls, for the same estimate the streaming client receives.
func (a *ResponsesUsageAccumulator) FinishConverted(text string) *dto.Usage {
	return a.finish(nil, text)
}

// FinishBuffered uses the assembled output only for a missing-usage estimate.
// A message can arrive solely in output_item.done, or in both deltas and done.
// Keep raw counters and tool accounting independent of the converted response.
func (a *ResponsesUsageAccumulator) FinishBuffered(buffered *dto.OpenAIResponsesResponse) *dto.Usage {
	return a.finish(buffered, "")
}

func (a *ResponsesUsageAccumulator) finish(buffered *dto.OpenAIResponsesResponse, convertedText string) *dto.Usage {
	if a.finished {
		return a.usage
	}
	a.finished = true
	promptTokens, completionTokens := a.usage.PromptTokens, a.usage.CompletionTokens
	// A final image item can already have reached the client before the stream
	// disconnects, so completed tool usage is retained even without a terminal.
	if !a.tools.committed {
		a.tools.images.Commit(a.info)
	}
	if a.usage.CompletionTokens == 0 {
		output := a.outputText.String()
		if d := a.buffered; d != nil {
			if answer := relayconvert.ExtractAssistantTextFromResponses(buffered); answer != "" {
				output = answer
			}
			if output == "" && d.reasoning.Len() == 0 {
				output = relayconvert.ExtractReasoningTextFromResponses(buffered)
			}
			output = d.reasoning.String() + output + d.other.String()
		}
		// An input-only usage report and an argument-free function snapshot
		// incur the call fee, without estimating tokens for its name and {}.
		if a.SawTool && (promptTokens == 0 || a.hasToolPayload) {
			// A converter can omit a tool it cannot represent. Retain all raw
			// input in that case, even if the client also received answer text.
			if promptTokens == 0 && len(convertedText) >= len(output)+a.toolInput.Len() {
				output = convertedText
			} else {
				output += a.toolInput.String()
			}
		}
		a.usage.CompletionTokens = tokenkit.Count(a.info.GetUpstreamModelName(), output)
		if a.usage.CompletionTokens > 0 {
			a.OutputEstimated = true
			if native, ok := usageFromBillingUsage(a.usage); ok {
				a.usage.BillingUsage = native.BillingUsage
			}
		}
	}
	// Upstream bills the prompt as soon as it starts generating, so a stream
	// that produced any event but no usage still owes its input tokens unless
	// upstream reported an explicit failure.
	billsPrompt := a.usage.CompletionTokens != 0 || (a.started && !a.info.StreamStatus.ResponseFailed())
	if a.usage.PromptTokens == 0 && billsPrompt {
		a.usage.PromptTokens = a.info.GetEstimatePromptTokens()
	}
	a.usage.TotalTokens = a.usage.PromptTokens + a.usage.CompletionTokens
	a.info.ChannelCostUsageUnresolved = !a.hasUsage || a.usage.PromptTokens != promptTokens || a.usage.CompletionTokens != completionTokens
	a.info.Generation.Usage = a.usage
	return a.usage
}

// ObserveResponsesOutcome records the protocol outcome of one Responses event
// on the stream status for health classification. Only codes and types are
// kept; messages never leave the event.
func ObserveResponsesOutcome(info *relaycommon.RelayInfo, event *dto.ResponsesStreamResponse) {
	if info == nil || info.StreamStatus == nil || event == nil {
		return
	}
	if kind := event.FailureType(); kind != "" {
		if kind == dto.ResponsesEventCancelled {
			info.StreamStatus.MarkCancelled()
			return
		}
		code, errorType := event.Code, ""
		if event.Response != nil {
			if oaiErr := event.Response.GetOpenAIError(); oaiErr != nil {
				if oaiErr.Code != nil {
					code = fmt.Sprint(oaiErr.Code)
				}
				errorType = oaiErr.Type
			}
		}
		info.StreamStatus.MarkFailed(code, errorType, 0)
		return
	}
	responseStatus := event.Response.StatusString()
	switch {
	case event.Type == "response.incomplete" || responseStatus == "incomplete":
		reason := ""
		if event.Response != nil && event.Response.IncompleteDetails != nil {
			reason = event.Response.IncompleteDetails.Reason
		}
		info.StreamStatus.MarkIncomplete(reason)
	case event.Type == "response.completed" || event.Type == "response.done":
		// The terminal event implies success only when the provider omits
		// status. An explicit unfinished or invalid status takes precedence.
		if event.Response != nil && len(event.Response.Status) > 0 && responseStatus != "completed" {
			info.StreamStatus.MarkIncomplete("")
			return
		}
		info.StreamStatus.MarkCompleted()
	}
}

func ApplyResponsesUsage(dst *dto.Usage, src *dto.Usage) {
	if dst == nil || src == nil {
		return
	}
	incoming := relayconvert.NormalizeResponsesUsage(src)
	if src.InputTokensDetails != nil {
		inputDetails := src.InputTokensDetails.Clone()
		incoming.InputTokensDetails = &inputDetails
	}
	if src.OutputTokensDetails != nil {
		incoming.CompletionTokenDetails = *src.OutputTokensDetails
	}
	incoming.PromptCacheHitTokens = src.PromptCacheHitTokens
	dto.MergeUsageNonZero(dst, incoming)
	outputDetails := dst.CompletionTokenDetails
	if outputDetails != (dto.OutputTokenDetails{}) {
		dst.OutputTokensDetails = &outputDetails
	}
}
