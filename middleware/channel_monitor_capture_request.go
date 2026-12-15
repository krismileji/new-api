package middleware

import (
	"bytes"
	"fmt"
	"io"
	"mime"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/service"
)

const captureRequestJSONLimit = 4 << 20

type captureBuffer struct {
	bytes.Buffer
	truncated bool
}

func (b *captureBuffer) append(p []byte, limit int) {
	room := max(0, limit-b.Len())
	b.truncated = b.truncated || len(p) > room
	b.Write(p[:min(room, len(p))])
}

func (b *captureBuffer) appendString(s string, limit int) {
	room := max(0, limit-b.Len())
	b.truncated = b.truncated || len(s) > room
	b.WriteString(s[:min(room, len(s))])
}

func (b *captureBuffer) text() string {
	return strings.ToValidUTF8(b.String(), "")
}

func captureMediaType(header string) string {
	mediaType, _, _ := mime.ParseMediaType(header)
	return mediaType
}

func captureJSON(mediaType string) bool {
	return mediaType == "application/json" || strings.HasSuffix(mediaType, "+json")
}

type captureTool struct {
	Name string `json:"name"`
}

type capturePart struct {
	Type             string        `json:"type"`
	Text             string        `json:"text"`
	Refusal          string        `json:"refusal"`
	Thought          bool          `json:"thought"`
	FunctionCall     *captureTool  `json:"functionCall"`
	FunctionResponse *struct{}     `json:"functionResponse"`
	InlineData       *captureMedia `json:"inlineData"`
	FileData         *captureMedia `json:"fileData"`
	Name             string        `json:"name"`
}

type captureMedia struct {
	MimeType string `json:"mimeType"`
}

type captureContent struct {
	Text  string
	Parts []capturePart
}

func (c *captureContent) UnmarshalJSON(data []byte) error {
	switch common.GetJsonType(data) {
	case "string":
		return common.Unmarshal(data, &c.Text)
	case "array":
		return common.Unmarshal(data, &c.Parts)
	default:
		return nil
	}
}

type captureMessage struct {
	Role    string         `json:"role"`
	Type    string         `json:"type"`
	Content captureContent `json:"content"`
	Parts   []capturePart  `json:"parts"`
}

type captureInput struct {
	Text     string
	Messages []captureMessage
}

func (in *captureInput) UnmarshalJSON(data []byte) error {
	switch common.GetJsonType(data) {
	case "string":
		return common.Unmarshal(data, &in.Text)
	case "array":
		return common.Unmarshal(data, &in.Messages)
	default:
		return nil
	}
}

type capturePrompt struct {
	Text  string
	Items []string
}

func (p *capturePrompt) UnmarshalJSON(data []byte) error {
	switch common.GetJsonType(data) {
	case "string":
		return common.Unmarshal(data, &p.Text)
	case "array":
		// Legacy completions also accepts token IDs. Those are not text.
		if err := common.Unmarshal(data, &p.Items); err != nil {
			p.Items = nil
		}
		return nil
	default:
		return nil
	}
}

// Keep immutable in-memory bodies by reference. A disk-backed body needs its
// own cursor before the relay rewrites or closes the original storage.
type captureRequestSnapshot struct {
	size   int64
	json   bool
	text   bool
	body   []byte
	reader io.ReadCloser
}

func (r *captureRequestSnapshot) observe(storage common.BodyStorage, mediaType string, limit int, raw bool) {
	r.size = storage.Size()
	r.json = captureJSON(mediaType)
	r.text = strings.HasPrefix(mediaType, "text/")
	if !r.json && !r.text {
		return
	}
	if r.json && r.size > captureRequestJSONLimit && !raw {
		return
	}
	if storage.IsDisk() {
		r.reader, _ = common.NewContentCaptureReader(storage)
		return
	}
	r.body, _ = storage.Bytes()
	// A short prefix must not pin a large upload until the stream ends.
	if (!r.json || r.size > captureRequestJSONLimit) && len(r.body) > limit {
		r.body = bytes.Clone(r.body[:limit])
	}
}

func (r *captureRequestSnapshot) close() {
	if r.reader != nil {
		_ = r.reader.Close()
		r.reader = nil
	}
}

func (r *captureRequestSnapshot) extract(record *service.ContentCaptureRecord, limit int, raw bool) bool {
	defer r.close()
	if r.size < 0 {
		return false
	}
	record.RequestSize = r.size
	oversized := r.json && r.size > captureRequestJSONLimit
	if r.reader != nil {
		size := r.size
		if oversized || !r.json {
			size = min(size, int64(limit))
		}
		r.body = make([]byte, size)
		if _, err := io.ReadFull(r.reader, r.body); err != nil {
			r.body = nil
		}
	}
	if raw && len(r.body) > 0 {
		record.RequestBody = strings.ToValidUTF8(string(r.body[:min(len(r.body), limit)]), "")
		record.RequestTruncated = r.size > int64(limit)
	}
	if oversized {
		record.RequestText = "（请求超过抓取解析上限，仅记录大小）"
		record.RequestTextTruncated = true
		return false
	}
	if r.body == nil {
		if r.json || r.text {
			record.RequestText = "（请求读取失败）"
		}
		return false
	}
	if !r.json {
		record.RequestText = strings.ToValidUTF8(string(r.body), "")
		record.RequestTextTruncated = r.size > int64(limit)
		return strings.TrimSpace(record.RequestText) != "" && !record.RequestTextTruncated
	}
	var request struct {
		Messages []captureMessage `json:"messages"`
		Input    captureInput     `json:"input"`
		Contents []captureMessage `json:"contents"`
		Prompt   capturePrompt    `json:"prompt"`
	}
	if common.UnmarshalNoCopy(r.body, &request) != nil {
		record.RequestText = "（无法提取请求内容）"
		return false
	}
	var hasText bool
	switch {
	case len(request.Messages) > 0:
		record.RequestText, record.RequestTextTruncated, hasText = captureUserTurn(request.Messages, false, limit)
	case len(request.Input.Messages) > 0:
		record.RequestText, record.RequestTextTruncated, hasText = captureUserTurn(request.Input.Messages, false, limit)
	case len(request.Contents) > 0:
		record.RequestText, record.RequestTextTruncated, hasText = captureUserTurn(request.Contents, true, limit)
	default:
		var text captureBuffer
		for _, value := range []string{request.Input.Text, request.Prompt.Text} {
			appendCaptureLine(&text, value, limit)
		}
		for _, value := range request.Prompt.Items {
			appendCaptureLine(&text, value, limit)
		}
		record.RequestText, record.RequestTextTruncated = text.text(), text.truncated
		hasText = strings.TrimSpace(record.RequestText) != ""
	}
	if record.RequestText == "" {
		record.RequestText = "（无可提取的用户输入）"
	}
	return hasText && !record.RequestTextTruncated
}

func captureUserTurn(messages []captureMessage, gemini bool, limit int) (string, bool, bool) {
	start := len(messages)
	for start > 0 {
		message := messages[start-1]
		if (message.Role != "user" && !(gemini && message.Role == "")) || message.isToolResult() {
			break
		}
		start--
	}
	if start == len(messages) {
		if messages[start-1].isToolResult() {
			return "（本次仅提交工具结果）", false, false
		}
		return "", false, false
	}
	var text captureBuffer
	var images, audio, videos, files int
	for _, message := range messages[start:] {
		appendCaptureLine(&text, message.Content.Text, limit)
		parts := message.Content.Parts
		if gemini {
			parts = message.Parts
		}
		for _, part := range parts {
			switch part.Type {
			case "", "text", "input_text":
				if !part.Thought {
					appendCaptureLine(&text, part.Text, limit)
				}
			case "image", "image_url", "input_image":
				images++
			case "audio", "input_audio":
				audio++
			case "video", "video_url", "input_video":
				videos++
			case "file", "input_file", "document":
				files++
			}
			media := part.InlineData
			if media == nil {
				media = part.FileData
			}
			if media != nil {
				switch group, _, _ := strings.Cut(media.MimeType, "/"); group {
				case "image":
					images++
				case "audio":
					audio++
				case "video":
					videos++
				default:
					files++
				}
			}
		}
	}
	hasText := len(bytes.TrimSpace(text.Bytes())) > 0
	for _, attachment := range []struct {
		name  string
		count int
	}{{"图片", images}, {"音频", audio}, {"视频", videos}, {"文件", files}} {
		if attachment.count > 0 {
			appendCaptureLine(&text, fmt.Sprintf("［%s × %d］", attachment.name, attachment.count), limit)
		}
	}
	return text.text(), text.truncated, hasText
}

func (m captureMessage) isToolResult() bool {
	if m.Role == "tool" || m.Role == "function" || m.Type == "tool_result" || strings.HasSuffix(m.Type, "_call_output") {
		return true
	}
	parts := m.Content.Parts
	if len(m.Parts) > 0 {
		parts = m.Parts
	}
	for _, part := range parts {
		if part.Type != "tool_result" && part.FunctionResponse == nil {
			return false
		}
	}
	return len(parts) > 0
}

func appendCaptureLine(text *captureBuffer, value string, limit int) {
	if value == "" {
		return
	}
	if text.Len() > 0 {
		text.append([]byte("\n"), limit)
	}
	text.appendString(value, limit)
}
