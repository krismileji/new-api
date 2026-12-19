package middleware

import (
	"context"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"

	"github.com/bytedance/gopkg/util/gopool"
	"github.com/gin-gonic/gin"
)

// Slots cover both in-flight extraction and pending persistence, bounding memory
// even when long streams or Redis outages prevent records from completing.
var contentCaptureSlots = make(chan struct{}, 16)
var contentCaptureWorkers = make(chan struct{}, 2)
var contentCaptureReserved atomic.Int64
var contentCaptureWarningAt atomic.Int64

// Account for pending snapshots in chunks to avoid an atomic operation for
// every SSE token. The relay never waits for another capture to release space.
type captureBudget struct {
	used, reserved int64
	dropped        bool
	request        captureRequestSnapshot
}

func (w *capturedResponseWriter) reserve(n int) bool {
	b := w.budget
	if b == nil {
		return true
	}
	if b.dropped {
		return false
	}
	b.used += int64(n)
	if b.used <= b.reserved {
		return true
	}
	const chunk = 64 << 10
	add := (b.used - b.reserved + chunk - 1) / chunk * chunk
	if contentCaptureReserved.Add(add) > 16<<20 {
		contentCaptureReserved.Add(-add)
		// No worker will consume this snapshot. Let another request use
		// the slot immediately, even if the client streams for minutes.
		b.dropped = true
		w.body = captureBuffer{}
		b.request.close()
		b.request.body = nil
		b.release()
		service.RecordContentCaptureSkipped()
		return false
	}
	b.reserved += add
	return true
}

func (b *captureBudget) release() {
	contentCaptureReserved.Add(-b.reserved)
	<-contentCaptureSlots
}

// ChannelMonitorContentCapture records user input and client-visible replies
// for relay POST requests while a temporary capture session is active.
func ChannelMonitorContentCapture() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Method != http.MethodPost || strings.HasPrefix(c.Request.URL.Path, "/api/") {
			c.Next()
			return
		}
		config := service.CachedContentCaptureConfig()
		if !config.Enabled {
			c.Next()
			return
		}
		select {
		case contentCaptureSlots <- struct{}{}:
		default:
			service.RecordContentCaptureSkipped()
			now := time.Now().Unix()
			previous := contentCaptureWarningAt.Load()
			if now-previous >= 60 && contentCaptureWarningAt.CompareAndSwap(previous, now) {
				logger.LogWarn(c, "请求内容抓取繁忙，已跳过 %d 条抓取，用户请求继续处理", service.ContentCaptureSkippedCount())
			}
			c.Next()
			return
		}
		budget := captureBudget{request: captureRequestSnapshot{size: -1}}
		handedOff := false
		defer func() {
			if !handedOff && !budget.dropped {
				budget.request.close()
				budget.release()
			}
		}()
		limit := config.MaxBodyKB << 10
		record := service.ContentCaptureRecord{}
		record.ContentExtracted = true
		record.RequestSize = c.Request.ContentLength
		record.RequestText = "（请求体未读取）"
		mediaType := captureMediaType(c.GetHeader("Content-Type"))
		if !captureJSON(mediaType) && !strings.HasPrefix(mediaType, "text/") {
			record.RequestText = "（非文本请求，仅记录大小）"
		}
		writer := &capturedResponseWriter{ResponseWriter: c.Writer, limit: limit, rawEnabled: config.CaptureRaw, budget: &budget}
		common.ObserveInitialBodyStorage(c, func(storage common.BodyStorage) {
			if budget.dropped {
				return
			}
			budget.request.observe(storage, mediaType, limit, config.CaptureRaw)
			writer.reserve(len(budget.request.body))
		})
		c.Writer = writer
		startedAt := time.Now()
		c.Next()
		if c.Writer == writer {
			c.Writer = writer.ResponseWriter
		}
		if budget.dropped || c.GetString(RouteTagKey) != "relay" {
			return
		}

		record.Id = c.GetString(common.RequestIdKey)
		if record.Id == "" {
			record.Id = common.NewRequestId()
		}
		record.CreatedAt = startedAt.Unix()
		record.UserId = c.GetInt("id")
		record.Username = common.GetContextKeyString(c, constant.ContextKeyUserName)
		record.TokenId = c.GetInt("token_id")
		record.TokenName = c.GetString("token_name")
		record.Group = common.GetContextKeyString(c, constant.ContextKeyUsingGroup)
		record.Model = c.GetString("original_model")
		record.ChannelId = common.GetContextKeyInt(c, constant.ContextKeyChannelId)
		record.Path = c.Request.URL.Path
		record.Ip = c.ClientIP()
		record.StatusCode = writer.Status()
		record.DurationMs = time.Since(startedAt).Milliseconds()
		// A stream may fail after sending 200. Capture the final attempt's
		// outcome now, before the request context is released.
		complete := true
		if writer.mediaType == "text/event-stream" {
			stream, _ := common.GetContextKeyType[*relaycommon.StreamStatus](c, constant.ContextKeyResponseStreamStatus)
			if stream != nil {
				outcome := stream.OutcomeSnapshot()
				complete = stream.IsNormalEnd() && stream.EndError == nil && !outcome.HasErrors &&
					(outcome.Response == relaycommon.ResponseOutcomeCompleted ||
						outcome.Response == relaycommon.ResponseOutcomeUnknown && !outcome.ExpectsTerminal)
			} else {
				complete = c.Request.Context().Err() == nil
			}
		}
		// Detach from the pooled Gin writer before handing off to the worker.
		response := *writer
		response.ResponseWriter = nil
		handedOff = true
		gopool.Go(func() {
			defer budget.release()
			contentCaptureWorkers <- struct{}{}
			defer func() { <-contentCaptureWorkers }()
			input := budget.request.extract(&record, limit, config.CaptureRaw)
			output := response.recordResponse(&record)
			record.HasDialogue = complete && input && output
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			if err := service.SaveContentCaptureRecord(ctx, config.Session, record); err != nil {
				service.RecordContentCaptureSkipped()
				logger.LogWarn(ctx, "save content capture record failed: %v", err)
			}
		})
	}
}
