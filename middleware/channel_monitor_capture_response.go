package middleware

import (
	"bytes"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

// Bound temporary JSON parsing memory independently of the saved text limit.
// On SSE streams this applies per event, so a large event cannot hide later ones.
const captureResponseJSONLimit = 4 << 20
const captureStreamParseLimit = 8 << 20

type capturedResponseWriter struct {
	gin.ResponseWriter
	limit      int
	rawEnabled bool
	mediaType  string
	size       int64
	body       captureBuffer
	budget     *captureBudget
}

func (w *capturedResponseWriter) Write(p []byte) (int, error) {
	n, err := w.ResponseWriter.Write(p)
	w.capture(p[:n])
	return n, err
}

func (w *capturedResponseWriter) WriteString(s string) (int, error) {
	n, err := w.ResponseWriter.WriteString(s)
	w.capture(common.StringToByteSlice(s[:n]))
	return n, err
}

func (w *capturedResponseWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *capturedResponseWriter) capture(p []byte) {
	if len(p) == 0 || w.budget != nil && w.budget.dropped {
		return
	}
	if w.size == 0 {
		w.mediaType = captureMediaType(w.Header().Get("Content-Type"))
	}
	w.size += int64(len(p))
	limit := w.limit
	switch {
	case w.mediaType == "text/event-stream":
		limit = captureStreamParseLimit
	case captureJSON(w.mediaType):
		limit = captureResponseJSONLimit
	case !strings.HasPrefix(w.mediaType, "text/"):
		return
	}
	if !w.reserve(min(len(p), limit-w.body.Len())) {
		return
	}
	w.body.append(p, limit)
}

// Called only after the writer is detached. No Gin or HTTP state is read here.
func (w *capturedResponseWriter) recordResponse(record *service.ContentCaptureRecord) bool {
	record.IsStream = w.mediaType == "text/event-stream"
	record.ResponseSize = w.size
	if w.rawEnabled {
		record.ResponseBody = strings.ToValidUTF8(string(w.body.Bytes()[:min(w.body.Len(), w.limit)]), "")
		record.ResponseTruncated = w.size > int64(w.limit) && w.body.Len() > 0
	}
	var visible captureResponseText
	if record.IsStream {
		var stream captureSSE
		stream.parse(w.body.Bytes(), &visible, w.limit, w.body.truncated)
		record.ResponseTextTruncated = stream.skipped || w.body.truncated
	} else if captureJSON(w.mediaType) {
		if w.body.truncated {
			record.ResponseText = "（JSON 响应超过解析上限）"
			record.ResponseTextTruncated = true
			return false
		}
		var response captureResponse
		if common.UnmarshalNoCopy(w.body.Bytes(), &response) == nil {
			if record.StatusCode >= http.StatusBadRequest && response.Error.Message == "" {
				_ = common.Unmarshal(response.Message, &response.Error.Message)
			}
			visible.appendResponse(response, w.limit)
		}
	} else {
		visible.text = w.body
	}

	hasText := len(bytes.TrimSpace(visible.text.Bytes())) > 0 && visible.err.Len() == 0
	if visible.text.Len() == 0 && visible.err.Len() == 0 {
		if visible.tools.Len() > 0 {
			visible.text = visible.tools
		} else if record.StatusCode >= http.StatusBadRequest {
			visible.err.appendString("请求失败", w.limit)
		}
	}
	text, truncated := visible.result(w.limit)
	record.ResponseText, record.ResponseTextTruncated = text, record.ResponseTextTruncated || truncated
	if record.ResponseText == "" {
		record.ResponseText = "（无可提取的模型回复）"
	}
	return hasText && record.StatusCode >= 200 && record.StatusCode < 300 && !record.ResponseTextTruncated
}

type captureSSE struct {
	data    captureBuffer
	skipped bool
}

// The worker owns the whole snapshot, so lines can share its backing bytes.
func (s *captureSSE) parse(p []byte, output *captureResponseText, limit int, truncated bool) {
	for len(p) > 0 && !output.text.truncated {
		line, rest, complete := bytes.Cut(p, []byte("\n"))
		if !complete && truncated {
			return
		}
		p = rest
		line = bytes.TrimSuffix(line, []byte("\r"))
		if len(line) == 0 {
			s.finishEvent(output, limit)
			continue
		}
		if data, ok := bytes.CutPrefix(line, []byte("data:")); ok {
			if s.data.Len() > 0 {
				s.data.append([]byte("\n"), captureResponseJSONLimit)
			}
			s.data.append(bytes.TrimPrefix(data, []byte(" ")), captureResponseJSONLimit)
		}
	}
	if !truncated {
		s.finishEvent(output, limit)
	}
}

func (s *captureSSE) finishEvent(output *captureResponseText, limit int) {
	if s.data.truncated {
		s.skipped = true
	} else if s.data.Len() > 0 && !bytes.Equal(bytes.TrimSpace(s.data.Bytes()), []byte("[DONE]")) {
		var event captureResponse
		if common.UnmarshalNoCopy(s.data.Bytes(), &event) == nil {
			switch event.Type {
			case "response.incomplete", "response.failed", "response.cancelled", "response.canceled", "response.error":
				s.skipped = true
			}
			if event.interrupted() || event.Response != nil && event.Response.interrupted() {
				s.skipped = true
			}
			output.appendEvent(event, limit)
		} else {
			s.skipped = true
		}
	}
	s.data.resetEventBuffer()
}

// Avoid retaining the backing array of a large event for the rest of the stream.
func (b *captureBuffer) resetEventBuffer() {
	if b.Cap() > service.ContentCaptureMaxBodyKB<<10 {
		*b = captureBuffer{}
		return
	}
	b.Reset()
	b.truncated = false
}

type captureResponse struct {
	Type         string              `json:"type"`
	Text         common.RawMessage   `json:"text"`
	Status       string              `json:"status"`
	Refusal      string              `json:"refusal"`
	Message      common.RawMessage   `json:"message"`
	Error        captureError        `json:"error"`
	Content      []capturePart       `json:"content"`
	ContentBlock capturePart         `json:"content_block"`
	Delta        common.RawMessage   `json:"delta"`
	Item         captureOutputItem   `json:"item"`
	Output       []captureOutputItem `json:"output"`
	Response     *captureResponse    `json:"response"`
	Choices      []captureChoice     `json:"choices"`
	Candidates   []struct {
		Index   int `json:"index"`
		Content struct {
			Parts []capturePart `json:"parts"`
		} `json:"content"`
	} `json:"candidates"`
}

type captureOutputItem struct {
	Type    string        `json:"type"`
	Name    string        `json:"name"`
	Content []capturePart `json:"content"`
}

type captureChoice struct {
	Index   int                  `json:"index"`
	Text    string               `json:"text"`
	Message captureChoiceMessage `json:"message"`
	Delta   captureChoiceMessage `json:"delta"`
}

type captureChoiceMessage struct {
	Content      captureContent `json:"content"`
	Refusal      string         `json:"refusal"`
	FunctionCall captureTool    `json:"function_call"`
	ToolCalls    []struct {
		Function captureTool `json:"function"`
	} `json:"tool_calls"`
}

type captureError struct {
	Message string `json:"message"`
}

func (e *captureError) UnmarshalJSON(data []byte) error {
	if common.GetJsonType(data) == "string" {
		return common.Unmarshal(data, &e.Message)
	}
	type errorObject captureError
	return common.Unmarshal(data, (*errorObject)(e))
}

type captureResponseText struct {
	text  captureBuffer
	tools captureBuffer
	err   captureBuffer
}

func (out *captureResponseText) result(limit int) (string, bool) {
	truncated := out.text.truncated || out.err.truncated
	if out.err.Len() > 0 {
		appendCaptureLine(&out.text, "错误："+out.err.text(), limit)
	}
	return out.text.text(), truncated || out.text.truncated
}

func (response *captureResponse) interrupted() bool {
	switch response.Status {
	case "incomplete", "failed", "cancelled", "canceled":
		return true
	}
	return false
}

func (out *captureResponseText) appendResponse(response captureResponse, limit int) {
	if response.Error.Message != "" {
		out.err.appendString(response.Error.Message, limit)
		return
	}
	if response.interrupted() {
		out.text.truncated = true
	}
	// Responses also uses "text" for an output format object.
	if common.GetJsonType(response.Text) == "string" {
		var text string
		if common.Unmarshal(response.Text, &text) == nil {
			out.text.appendString(text, limit)
		}
	}
	out.appendParts(response.Content, limit)
	for _, choice := range response.Choices {
		if choice.Index == 0 {
			out.text.appendString(choice.Text, limit)
			out.appendChoice(choice.Message, limit)
			out.appendChoice(choice.Delta, limit)
			break
		}
	}
	for _, candidate := range response.Candidates {
		if candidate.Index == 0 {
			out.appendParts(candidate.Content.Parts, limit)
			break
		}
	}
	for _, item := range response.Output {
		if item.Type == "message" {
			if len(item.Content) > 0 && out.text.Len() > 0 {
				out.text.appendString("\n", limit)
			}
			out.appendParts(item.Content, limit)
		} else if strings.HasSuffix(item.Type, "_call") {
			out.appendTool(item.Name, limit)
		}
	}
}

func (out *captureResponseText) appendEvent(event captureResponse, limit int) {
	switch event.Type {
	case "response.output_text.delta", "response.refusal.delta":
		var text string
		if common.Unmarshal(event.Delta, &text) == nil {
			out.text.appendString(text, limit)
		}
	case "response.output_text.done", "response.refusal.done":
		// Done events repeat the completed value after its delta events. Keep
		// the snapshot when it was not already emitted as the end of the text.
		var text string
		if len(event.Text) > 0 {
			_ = common.Unmarshal(event.Text, &text)
		}
		if text == "" {
			text = event.Refusal
		}
		if text != "" && !strings.HasSuffix(out.text.String(), text) {
			out.text.appendString(text, limit)
		}
	case "response.output_item.added", "response.output_item.done":
		if strings.HasSuffix(event.Item.Type, "_call") {
			out.appendTool(event.Item.Name, limit)
		}
	case "response.completed", "response.done", "response.incomplete", "response.failed", "response.cancelled", "response.canceled":
		if event.Response != nil {
			if out.text.Len() == 0 {
				out.appendResponse(*event.Response, limit)
			} else if event.Response.Error.Message != "" {
				out.err.appendString(event.Response.Error.Message, limit)
			}
		}
	case "content_block_start":
		out.appendParts([]capturePart{event.ContentBlock}, limit)
	case "content_block_delta":
		var part capturePart
		if common.Unmarshal(event.Delta, &part) == nil && part.Type == "text_delta" {
			out.text.appendString(part.Text, limit)
		}
	case "error", "response.error":
		message := event.Error.Message
		if message == "" {
			_ = common.Unmarshal(event.Message, &message)
		}
		if message == "" {
			message = "请求失败"
		}
		out.err.appendString(message, limit)
	default:
		out.appendResponse(event, limit)
	}
}

func (out *captureResponseText) appendParts(parts []capturePart, limit int) {
	for _, part := range parts {
		switch part.Type {
		case "", "text", "output_text":
			if !part.Thought {
				out.text.appendString(part.Text, limit)
			}
		case "refusal":
			out.text.appendString(part.Refusal, limit)
		case "tool_use", "server_tool_use":
			out.appendTool(part.Name, limit)
		}
		if part.FunctionCall != nil {
			out.appendTool(part.FunctionCall.Name, limit)
		}
	}
}

func (out *captureResponseText) appendChoice(message captureChoiceMessage, limit int) {
	out.text.appendString(message.Content.Text, limit)
	out.text.appendString(message.Refusal, limit)
	out.appendParts(message.Content.Parts, limit)
	out.appendTool(message.FunctionCall.Name, limit)
	for _, tool := range message.ToolCalls {
		out.appendTool(tool.Function.Name, limit)
	}
}

func (out *captureResponseText) appendTool(name string, limit int) {
	name = strings.TrimSpace(name)
	if name == "" || out.tools.truncated {
		return
	}
	line := "调用工具：" + strings.ReplaceAll(name, "\n", "")
	for existing := range strings.SplitSeq(out.tools.String(), "\n") {
		if existing == line {
			return
		}
	}
	appendCaptureLine(&out.tools, line, limit)
}
