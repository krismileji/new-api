package service

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/common"
)

const tokenAutoDisableBodyLimit = 1 << 20

// Observation never consumes a separate copy of the response. The adaptor sees
// exactly the bytes it would normally read; successful model text is excluded.
func ProtectTokenUpstreamResponse(ctx context.Context, channelId int, resp *http.Response) bool {
	request, _ := ctx.Value(tokenProtectionContextKey{}).(*tokenProtectionRequest)
	if request == nil || resp == nil || resp.Body == nil {
		return false
	}
	if _, wrapped := resp.Body.(*tokenProtectionResponseBody); wrapped {
		return true
	}
	body := &tokenProtectionResponseBody{ReadCloser: resp.Body, ctx: ctx, channelId: channelId, status: resp.StatusCode, expected: resp.ContentLength,
		stream: strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") && resp.StatusCode >= 200 && resp.StatusCode < 300}
	m := request.manager
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.settings.Enabled || !slices.ContainsFunc(m.settings.Rules, func(rule TokenAutoDisableRule) bool {
		return rule.appliesTo(channelId, resp.StatusCode)
	}) {
		return false
	}
	if body.stream && common.RedisEnabled && common.RedisMonitorWriteClient() != nil {
		body.output = request.reserveStream()
	}
	resp.Body = body
	return true
}

type tokenProtectionResponseBody struct {
	io.ReadCloser
	ctx               context.Context
	channelId, status int
	stream, overflow  bool
	buffer            []byte
	output            *tokenProtectionStream
	expected          int64
}

func (body *tokenProtectionResponseBody) Read(p []byte) (int, error) {
	n, err := body.ReadCloser.Read(p)
	if body.ctx.Err() != nil {
		return n, err
	}
	if body.stream {
		for _, chunk := range bytes.SplitAfter(p[:n], []byte{'\n'}) {
			if len(body.buffer)+len(chunk) > tokenAutoDisableBodyLimit {
				body.overflow = true
			}
			if !body.overflow {
				body.buffer = append(body.buffer, chunk...)
			}
			if len(chunk) == 0 || chunk[len(chunk)-1] != '\n' {
				continue
			}
			if !body.overflow {
				line := bytes.TrimSpace(body.buffer)
				if bytes.HasPrefix(line, []byte("data:")) {
					data := bytes.TrimSpace(line[5:])
					if message := tokenAutoDisableJSONMessage(data); message != "" {
						observeTokenAutoDisableError(body.ctx, body.channelId, body.status, message, TokenProtectionOutput{Raw: data, Stream: body.output})
						if body.ctx.Err() != nil {
							return n, err
						}
					} else {
						body.output.appendEvent(data)
					}
				}
			} else if body.output != nil {
				body.output.Truncated = true
			}
			body.buffer = body.buffer[:0]
			body.overflow = false
		}
		return n, err
	}
	remaining := min(n, tokenAutoDisableBodyLimit-len(body.buffer))
	body.overflow = body.overflow || remaining < n
	body.buffer = append(body.buffer, p[:remaining]...)
	if body.status < 200 || body.status >= 300 {
		message := tokenAutoDisableJSONMessage(body.buffer)
		incomplete := body.overflow || body.expected > int64(len(body.buffer)) || (message == "" && body.expected <= 0 && err != io.EOF)
		if message == "" {
			message = string(body.buffer)
		}
		observeTokenAutoDisableError(body.ctx, body.channelId, body.status, message, TokenProtectionOutput{Raw: body.buffer, Incomplete: incomplete})
	} else if err == io.EOF {
		ObserveTokenAutoDisableJSON(body.ctx, body.channelId, body.status, body.buffer)
	}
	return n, err
}

func ObserveTokenAutoDisableJSON(ctx context.Context, channelId, status int, data []byte) {
	var output *tokenProtectionStream
	if status == http.StatusSwitchingProtocols {
		if request, ok := ctx.Value(tokenProtectionContextKey{}).(*tokenProtectionRequest); ok && request.socket != nil {
			if !request.socket.started {
				request.socket.started = true
				m := request.manager
				m.mu.Lock()
				if m.settings.Enabled && slices.ContainsFunc(m.settings.Rules, func(rule TokenAutoDisableRule) bool {
					return rule.appliesTo(channelId, status)
				}) {
					request.socket.output = request.reserveStream()
				}
				m.mu.Unlock()
			}
			output = request.socket.output
		}
	}
	if message := tokenAutoDisableJSONMessage(data); message != "" {
		observeTokenAutoDisableError(ctx, channelId, status, message, TokenProtectionOutput{Raw: data, Stream: output})
	} else if ctx.Err() == nil {
		output.appendEvent(data)
	}
}

func tokenAutoDisableJSONMessage(data []byte) string {
	var envelope struct {
		Type     string          `json:"type"`
		Event    string          `json:"event"`
		Error    json.RawMessage `json:"error"`
		Message  string          `json:"message"`
		Response *struct {
			Error json.RawMessage `json:"error"`
		} `json:"response"`
	}
	if common.Unmarshal(data, &envelope) != nil {
		return ""
	}
	raw := envelope.Error
	if envelope.Type == "response.failed" && envelope.Response != nil {
		raw = envelope.Response.Error
	}
	if len(raw) == 0 || string(raw) == "null" {
		if envelope.Type == "error" || envelope.Event == "error" {
			return envelope.Message
		}
		return ""
	}
	var message string
	if common.Unmarshal(raw, &message) == nil {
		return message
	}
	var detail struct {
		Message string `json:"message"`
	}
	if common.Unmarshal(raw, &detail) == nil && detail.Message != "" {
		return detail.Message
	}
	return string(raw)
}
