package service

import (
	"context"
	"maps"
	"net/http/httptrace"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/MoeForge/moego/ojson"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/gin-gonic/gin"
)

const relayStagesKey = "relay_stage_timing"

// Cumulative process-local histograms. Compare bucket deltas over the same
// interval as DB and host metrics. No request identifiers or payloads.
var relayStageLimits = [...]int64{
	100, 250, 500, 1000, 2000, 3000, 5000, 7500, 10000, 15000, 20000, 30000,
	40000, 50000, 75000, 100000, 150000, 200000, 300000, 500000, 750000,
	1000000, 1500000, 2000000, 3000000, 5000000, 7500000, 10000000,
	15000000, 20000000, 30000000, 45000000, 60000000, 90000000, 120000000, 180000000, 300000000,
}

type relayStageHistogram struct {
	Samples uint64                            `json:"samples"`
	SumUS   uint64                            `json:"sum_us"`
	Buckets [len(relayStageLimits) + 1]uint64 `json:"buckets"`
}

// Return a bucket upper bound, not an interpolated latency. The last
// bucket is open-ended and has no finite upper bound.
func (h *relayStageHistogram) percentileUS(percent uint64) int64 {
	target := (h.Samples*percent + 99) / 100
	var cumulative uint64
	for i, upper := range relayStageLimits {
		cumulative += h.Buckets[i]
		if cumulative >= target {
			return upper
		}
	}
	return -1
}

type relayStageSeries struct {
	mu        sync.Mutex
	durations map[string]*relayStageHistogram
	counts    map[string]uint64
}

var relayStageTotals sync.Map
var relayStageStarted = time.Now().Unix()

type RelayStages struct {
	series                                     *relayStageSeries
	entry, ready, attempt, dispatch, streamEnd time.Time
	queued                                     time.Duration
	firstWrite, firstEvent                     bool
	dispatchPrefix                             string
	socket                                     bool
	socketResult                               string
}

// StartRelayStages is called once per HTTP request or Responses create. The
// protocol and stage names come only from fixed instrumentation sites.
func StartRelayStages(c *gin.Context, protocol string, entry time.Time, size int64) *RelayStages {
	class := "small"
	switch {
	case size < 0:
		class = "unknown"
	case size >= 4<<20:
		class = "4m_plus"
	case size >= 1<<20:
		class = "1m_4m"
	case size >= 64<<10:
		class = "64k_1m"
	}
	key := protocol + "/" + class
	value, ok := relayStageTotals.Load(key)
	if !ok {
		value, _ = relayStageTotals.LoadOrStore(key, &relayStageSeries{
			durations: make(map[string]*relayStageHistogram), counts: make(map[string]uint64),
		})
	}
	t := &RelayStages{series: value.(*relayStageSeries), entry: entry}
	c.Set(relayStagesKey, t)
	return t
}

func RelayStagesFor(c *gin.Context) *RelayStages {
	if c == nil {
		return nil
	}
	value, _ := c.Get(relayStagesKey)
	t, _ := value.(*RelayStages)
	return t
}

func (s *relayStageSeries) observe(name string, elapsed time.Duration) {
	if elapsed < 0 {
		return
	}
	us := elapsed.Microseconds()
	idx, _ := slices.BinarySearch(relayStageLimits[:], us)
	s.mu.Lock()
	defer s.mu.Unlock()
	h := s.durations[name]
	if h == nil {
		h = &relayStageHistogram{}
		s.durations[name] = h
	}
	h.Samples++
	h.SumUS += uint64(us)
	h.Buckets[idx]++
}

func (s *relayStageSeries) count(name string) {
	s.mu.Lock()
	s.counts[name]++
	s.mu.Unlock()
}

func (t *RelayStages) Since(stage string, start time.Time) {
	if t != nil {
		t.series.observe(stage, time.Since(start))
	}
}

func (t *RelayStages) BodyReady(at time.Time) {
	t.ready = at
	t.series.observe("entry_to_body", at.Sub(t.entry))
}

// A response.create frame is already available when the call starts.
func (t *RelayStages) SocketReady(idleSince time.Time) {
	t.socket = true
	t.ready = t.entry
	if !idleSince.IsZero() {
		t.series.observe("socket_idle", t.entry.Sub(idleSince))
	}
}

func (t *RelayStages) Waited(start time.Time) {
	if t != nil {
		t.queued += time.Since(start)
	}
}

func (t *RelayStages) Reselected() {
	if t != nil {
		t.series.count("capacity_reselection")
	}
}

func (t *RelayStages) BeginAttempt(at time.Time) {
	if t != nil {
		t.attempt = at
		t.streamEnd = time.Time{}
	}
}

func (t *RelayStages) Dispatch() {
	if t == nil {
		return
	}
	first := t.dispatch.IsZero()
	t.dispatch = time.Now()
	t.firstEvent = false
	if !first {
		t.dispatchPrefix = "retry_"
	}
	if !t.attempt.IsZero() {
		t.series.observe(t.dispatchPrefix+"attempt_to_dispatch", t.dispatch.Sub(t.attempt))
	}
	if first {
		t.series.observe("entry_to_dispatch", t.dispatch.Sub(t.entry))
		if !t.ready.IsZero() {
			t.series.observe("body_to_dispatch", t.dispatch.Sub(t.ready))
		}
	} else {
		t.series.count("redispatch")
	}
}

// Ignore common stream preludes without altering the adaptor's timing,
// empty-output retry policy or billing. Only inspect frames until output starts.
func relayStreamOutput(data string) bool {
	switch data {
	case "", "[DONE]", "ping", "[ping]", "heartbeat", "keepalive":
		return false
	}
	kind := ojson.Get(data, "type").String()
	switch kind {
	case "ping", "heartbeat", "keepalive", "error", "message_start", "message_delta", "message_stop", "content_block_stop",
		"response.created", "response.queued", "response.in_progress", "response.content_part.added", "response.content_part.done",
		"response.failed", "response.cancelled", "response.canceled":
		return false
	case "response.output_item.added":
		item := ojson.Get(data, "item.type").String()
		return item != "" && item != "message" && item != "reasoning"
	case "response.completed", "response.done", "response.incomplete":
		return ojson.Get(data, "response.output.0").Exists()
	case "content_block_start":
		return ojson.Get(data, "content_block.type").String() != "text" || ojson.Get(data, "content_block.text").String() != ""
	case "":
		if ojson.Get(data, "error").Exists() {
			return false
		}
		if choices := ojson.Get(data, "choices"); choices.Exists() {
			found := false
			choices.ForEach(func(_, choice ojson.Result) bool {
				found = choice.Get("text").String() != ""
				choice.Get("delta").ForEach(func(field, value ojson.Result) bool {
					if field.String() != "role" && value.Type != ojson.Null && value.Raw != `""` && value.Raw != "[]" && value.Raw != "{}" {
						found = true
					}
					return !found
				})
				return !found
			})
			return found
		}
	}
	return !strings.HasSuffix(kind, ".delta") || ojson.Get(data, "delta").String() != ""
}

func (t *RelayStages) FirstEvent(data string) {
	if t == nil || t.firstEvent || t.dispatch.IsZero() || !relayStreamOutput(data) {
		return
	}
	t.firstEvent = true
	t.Since(t.dispatchPrefix+"dispatch_to_first_event", t.dispatch)
}

// Callbacks can outlive the request. Capture only this dispatch's timestamp
// and series, never the Gin context or the mutable state of a later attempt.
func (t *RelayStages) TraceHTTP(trace *httptrace.ClientTrace) {
	if t == nil {
		return
	}
	t.Dispatch()
	series, start, prefix := t.series, t.dispatch, t.dispatchPrefix
	var mu sync.Mutex
	var connected, written time.Time
	trace.GotConn = func(conn httptrace.GotConnInfo) {
		mu.Lock()
		defer mu.Unlock()
		connected, written = time.Now(), time.Time{}
		if conn.Reused {
			series.observe(prefix+"connection_reused", connected.Sub(start))
		} else {
			series.observe(prefix+"connection_new", connected.Sub(start))
		}
	}
	wrote := trace.WroteRequest
	trace.WroteRequest = func(info httptrace.WroteRequestInfo) {
		if wrote != nil {
			wrote(info)
		}
		if info.Err != nil {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		written = time.Now()
		if !connected.IsZero() {
			series.observe(prefix+"upstream_upload", written.Sub(connected))
		}
	}
	trace.GotFirstResponseByte = func() {
		mu.Lock()
		defer mu.Unlock()
		now := time.Now()
		series.observe(prefix+"dispatch_to_first_byte", now.Sub(start))
		if !written.IsZero() {
			series.observe(prefix+"upload_to_first_byte", now.Sub(written))
		} else {
			series.count(prefix + "first_byte_before_write_callback")
		}
	}
}

func (t *RelayStages) StreamEnded() {
	if t != nil {
		t.streamEnd = time.Now()
	}
}

// Called by the serialized client writer, after successful writes only.
func (t *RelayStages) FirstWrite() {
	if t != nil && !t.firstWrite {
		t.firstWrite = true
		t.Since("entry_to_client_data", t.entry)
	}
}

func (t *RelayStages) ClientFrame(data string) bool {
	if t == nil || t.firstWrite {
		return true
	}
	if !relayStreamOutput(data) {
		return false
	}
	t.FirstWrite()
	return true
}

func (t *RelayStages) SocketFrame(frame []byte, upstream bool) {
	if t == nil || (upstream && t.firstEvent) || (!upstream && t.firstWrite) {
		return
	}
	data := string(frame[:min(len(frame), 4096)])
	if upstream {
		t.FirstEvent(data)
	} else {
		t.ClientFrame(data)
	}
}

func (t *RelayStages) Finish(c *gin.Context, info *relaycommon.RelayInfo, apiErr *types.NewAPIError) {
	if t == nil {
		return
	}
	if t.queued > 0 {
		t.series.count("capacity_waited")
		t.series.observe("capacity_wait", t.queued)
	}
	if !t.streamEnd.IsZero() {
		t.Since("stream_tail", t.streamEnd)
	}
	var status *relaycommon.StreamStatus
	if info != nil {
		status = info.StreamStatus
		if info.IsStream && !t.dispatch.IsZero() && !t.firstEvent {
			t.series.count(t.dispatchPrefix + "no_output_event")
		}
	}
	outcome := status.OutcomeSnapshot()
	result := "completed"
	switch {
	case TokenAutoDisableFromContext(c.Request.Context()) != nil || outcome.EndReason == "api_key_auto_disabled":
		result = "auto_disabled"
	case c.GetBool(ChannelLocalResponseContextKey):
		result = "local"
	case info != nil && !info.IsStream && t.firstWrite && apiErr == nil && status == nil:
		// For a fixed-length reply the client may close after receiving the
		// full body while the gateway is still settling the request.
		result = "completed"
	case outcome.EndReason == relaycommon.StreamEndReasonClientGone || outcome.Response == relaycommon.ResponseOutcomeCancelled ||
		apiErr != nil && types.IsClientGoneError(apiErr) || (c.Request.Context().Err() == context.Canceled && outcome.Response != relaycommon.ResponseOutcomeCompleted):
		result = "cancelled"
	case apiErr != nil || outcome.HasErrors || !status.IsNormalEnd() || outcome.Response == relaycommon.ResponseOutcomeFailed:
		result = "failed"
	case status.EndedWithoutEvent() || outcome.ExpectsTerminal && outcome.Response == relaycommon.ResponseOutcomeUnknown:
		result = "no_terminal_or_event"
	case outcome.Response == relaycommon.ResponseOutcomeIncomplete:
		result = "incomplete"
	}
	if t.socket {
		t.socketResult = result
		return
	}
	t.series.count(result)
}

// A socket terminal is written after the middleware releases the Gin context.
func (t *RelayStages) FinishSocket(writeFailed bool) {
	if t == nil {
		return
	}
	result := t.socketResult
	if writeFailed || result == "" {
		result = "failed"
	}
	t.series.count(result)
}

func RelayStageStats() map[string]any {
	type snapshot struct {
		relayStageHistogram
		P50 int64 `json:"p50_upper_us"`
		P95 int64 `json:"p95_upper_us"`
		P99 int64 `json:"p99_upper_us"`
	}
	groups := make(map[string]any)
	relayStageTotals.Range(func(key, value any) bool {
		s := value.(*relayStageSeries)
		s.mu.Lock()
		durations := make(map[string]*snapshot, len(s.durations))
		for stage, h := range s.durations {
			durations[stage] = &snapshot{relayStageHistogram: *h}
		}
		counts := maps.Clone(s.counts)
		s.mu.Unlock()
		for _, h := range durations {
			h.P50, h.P95, h.P99 = h.percentileUS(50), h.percentileUS(95), h.percentileUS(99)
		}
		groups[key.(string)] = gin.H{"durations": durations, "counts": counts}
		return true
	})
	return gin.H{"since": relayStageStarted, "upper_us": relayStageLimits, "groups": groups}
}
