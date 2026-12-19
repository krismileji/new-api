package middleware

import (
	"net/http"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

// RelayStageTiming starts before request parsing. Attach only to text routes,
// and only once their input has actually been read. Use the decompressed size.
func RelayStageTiming(c *gin.Context) {
	if c.Request.Method != http.MethodPost {
		return
	}
	path := common.NormalizeRelayPath(c.Request.URL.Path)
	var protocol string
	switch {
	case path == "/v1/responses" || path == "/v1/responses/compact":
		protocol = "responses"
	case path == "/v1/messages":
		protocol = "claude"
	case path == "/v1/chat/completions" || path == "/v1/completions":
		protocol = "chat"
	case strings.Contains(path, "/models/") && (strings.HasSuffix(path, ":generateContent") || strings.HasSuffix(path, ":streamGenerateContent")):
		protocol = "gemini"
	default:
		return
	}
	entry := time.Now()
	writer := &relayStageWriter{ResponseWriter: c.Writer}
	c.Writer = writer
	common.ObserveInitialBodyStorage(c, func(body common.BodyStorage) {
		ready := time.Now()
		writer.stages = service.StartRelayStages(c, protocol, entry, body.Size())
		writer.stages.BodyReady(ready)
	})
}

type relayStageWriter struct {
	gin.ResponseWriter
	stages    *service.RelayStages
	pingEvent bool
}

func (w *relayStageWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *relayStageWriter) Write(p []byte) (int, error) {
	n, err := w.ResponseWriter.Write(p)
	if w.stages != nil && n > 0 && err == nil {
		w.observe(string(p[:min(n, 4096)]))
	}
	return n, err
}

func (w *relayStageWriter) WriteString(s string) (int, error) {
	n, err := w.ResponseWriter.WriteString(s)
	if w.stages != nil && n > 0 && err == nil {
		w.observe(s[:min(n, 4096)])
	}
	return n, err
}

func (w *relayStageWriter) observe(prefix string) {
	if w.Status() >= http.StatusBadRequest {
		return
	}
	if strings.HasPrefix(w.Header().Get("Content-Type"), "text/event-stream") {
		// Event and data lines can be sent in separate writes. Inspect only
		// the bounded prefix of the first frames, never parse the full body.
		for line := range strings.SplitSeq(prefix, "\n") {
			if event, ok := strings.CutPrefix(line, "event:"); ok {
				switch strings.TrimSpace(event) {
				case "ping", "heartbeat", "keepalive":
					w.pingEvent = true
				default:
					w.pingEvent = false
				}
				continue
			}
			payload, ok := strings.CutPrefix(line, "data:")
			if !ok {
				continue
			}
			payload = strings.TrimSpace(payload)
			if w.pingEvent {
				w.pingEvent = false
				continue
			}
			if w.stages.ClientFrame(payload) {
				w.stages = nil
				return
			}
		}
		return
	}
	w.stages.FirstWrite()
	w.stages = nil
}
