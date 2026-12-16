package middleware

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/service"
	"github.com/bytedance/gopkg/util/gopool"
	"github.com/gin-gonic/gin"
)

// Do not contend with the temporary capture session for worker capacity.
var tokenCaptureQueue = make(chan struct{}, 16)
var tokenCaptureWorkers = make(chan struct{}, 2)

func observeTokenProtectionInput(c *gin.Context) *captureRequestSnapshot {
	input := &captureRequestSnapshot{size: -1}
	if !common.RedisEnabled || c.Request.Method != http.MethodPost {
		return input
	}
	settings, err := service.TokenAutoDisableSettingsSnapshot()
	if err != nil || !settings.Enabled || !settings.RedisAvailable {
		return input
	}
	media := captureMediaType(c.GetHeader("Content-Type"))
	if media == "" {
		media = "application/json"
	}
	// Reuse immutable storage. Do not parse normal requests, copy uploads or
	// retain an unparseable JSON prefix as a raw body.
	common.ObserveInitialBodyStorage(c, func(storage common.BodyStorage) {
		input.observe(storage, media, settings.CaptureMaxBodyKB<<10, false)
	})
	return input
}

func saveTokenProtectionTrigger(c *gin.Context, input *captureRequestSnapshot, trigger *service.TokenProtectionTrigger, key string) {
	select {
	case tokenCaptureQueue <- struct{}{}:
	default:
		input.close()
		logger.LogWarn(c, "自动禁用触发请求保存队列已满，已跳过记录 %s", trigger.Record.Id)
		return
	}
	record := service.TokenProtectionCapture{ExpiresAt: trigger.ExpiresAt}
	record.Id, record.CreatedAt = trigger.Record.Id, trigger.Record.CreatedAt
	record.TokenId, record.UserId = trigger.Record.TokenId, trigger.Record.UserId
	record.ChannelId, record.StatusCode = trigger.Record.ChannelId, trigger.Record.UpstreamStatus
	record.ContentExtracted = true
	record.RequestSize = input.size
	record.Model = c.GetString("original_model")
	record.Path = c.Request.URL.Path
	record.IsStream = trigger.Stream != nil || record.StatusCode == http.StatusSwitchingProtocols || common.GetContextKeyBool(c, constant.ContextKeyIsStream)
	if trigger.SocketInput != nil {
		input.close()
		input = &captureRequestSnapshot{json: true, size: int64(len(trigger.SocketInput)), body: trigger.SocketInput}
		if input.size > captureRequestJSONLimit {
			input.body = nil
		}
		trigger.SocketInput = nil
	}
	record.ResponseSize = int64(len(trigger.Raw))
	if len(trigger.Raw) > captureResponseJSONLimit {
		record.ResponseTruncated = true
		trigger.Raw = nil
	}
	channelKey := common.GetContextKeyString(c, constant.ContextKeyChannelKey)
	// The triggering request is already canceled. Nothing used by the
	// asynchronous worker may depend on the pooled Gin context or writer.
	gopool.Go(func() {
		defer func() { <-tokenCaptureQueue }()
		tokenCaptureWorkers <- struct{}{}
		defer func() { <-tokenCaptureWorkers }()
		limit := trigger.Limit
		input.extract(&record.ContentCaptureRecord, limit, false)
		var reply captureResponseText
		if trigger.Stream != nil {
			var stream captureSSE
			stream.parse(trigger.Stream.Data, &reply, limit, false)
			record.ResponseTextTruncated = stream.skipped || trigger.Stream.Truncated
		}
		// Some providers include partial output only in the terminal failure.
		// Exclude its error and status text, and never repeat streamed deltas.
		if reply.text.Len() == 0 && len(trigger.Raw) > 0 {
			var terminal captureResponse
			if common.UnmarshalNoCopy(trigger.Raw, &terminal) == nil {
				if terminal.Response != nil {
					terminal = *terminal.Response
				}
				if len(terminal.Output)+len(terminal.Choices)+len(terminal.Candidates)+len(terminal.Content) > 0 {
					terminal.Error, terminal.Text = captureError{}, nil
					reply.appendResponse(terminal, limit)
				}
			}
		}
		if reply.text.Len() == 0 {
			reply.text = reply.tools
		}
		record.ResponseText = reply.text.text()
		record.ResponseTextTruncated = record.ResponseTextTruncated || reply.text.truncated
		record.MatchedKeywords = trigger.MatchedKeywords()
		record.UpstreamErrorTruncated = trigger.Incomplete
		record.UpstreamError = service.MaskTokenProtectionText(trigger.Message)
		record.RequestText = service.MaskTokenProtectionText(record.RequestText)
		record.ResponseText = service.MaskTokenProtectionText(record.ResponseText)
		if trigger.CaptureRaw {
			record.ResponseTruncated = record.ResponseTruncated || trigger.Incomplete
			if input.json && input.size <= captureRequestJSONLimit && len(input.body) > 0 {
				record.RequestBody = service.MaskTokenProtectionJSON(input.body)
			} else if input.text {
				record.RequestBody = record.RequestText
				record.RequestTruncated = record.RequestTextTruncated
			}
			raw := bytes.TrimSpace(trigger.Raw)
			if len(raw) > 0 {
				if raw[0] == '{' || raw[0] == '[' {
					record.ResponseBody = service.MaskTokenProtectionJSON(raw)
				} else {
					record.ResponseBody = service.MaskTokenProtectionText(string(raw))
				}
			}
		}
		for _, field := range []struct {
			text      *string
			truncated *bool
		}{
			{&record.RequestText, &record.RequestTextTruncated}, {&record.ResponseText, &record.ResponseTextTruncated},
			{&record.RequestBody, &record.RequestTruncated}, {&record.ResponseBody, &record.ResponseTruncated},
			{&record.UpstreamError, &record.UpstreamErrorTruncated},
			{&record.Model, nil}, {&record.Path, nil},
		} {
			text := *field.text
			for _, secret := range []string{key, channelKey} {
				if secret != "" {
					text = strings.ReplaceAll(text, secret, "***")
				}
			}
			if len(text) > limit && field.truncated != nil {
				*field.truncated = true
			}
			*field.text = strings.ToValidUTF8(text[:min(len(text), limit)], "")
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := service.SaveTokenProtectionCapture(ctx, record); err != nil {
			logger.LogWarn(ctx, "自动禁用触发请求保存失败，记录 %s", record.Id)
		}
	})
}
