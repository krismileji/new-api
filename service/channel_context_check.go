package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
)

const (
	contextCheckConfigKey      = "channelMonitor:contextUsage:v1:config"
	contextCheckSamplesKey     = "channelMonitor:contextUsage:v1:samples"
	contextCheckCandidateKey   = "channel_monitor_context_check"
	contextCheckMaxBody        = 2 << 20
	contextCheckMaxStream      = 4 << 20
	contextCheckMaxFrames      = 16384
	contextCheckCapacity       = 4
	contextCheckRetentionLimit = 10_000
	contextCheckIOTimeout      = 2 * time.Second
)

type ChannelContextCheckConfig struct {
	Enabled       bool `json:"enabled"`
	WindowMinutes int  `json:"window_minutes"`
	MaxChecks     int  `json:"max_checks"`
	AnomalyCount  int  `json:"anomaly_count"`
	RetentionDays int  `json:"retention_days"`
}

func (config ChannelContextCheckConfig) Valid() bool {
	return config.WindowMinutes >= 1 && config.WindowMinutes <= 60 &&
		config.MaxChecks >= 1 && config.MaxChecks <= 20 &&
		config.AnomalyCount >= 1 && config.AnomalyCount <= 100 &&
		config.RetentionDays >= 1 && config.RetentionDays <= 30
}

type contextCheckConfigSnapshot struct {
	ChannelContextCheckConfig
	raw string
}

type contextCheckSample struct {
	ChannelID  int    `json:"channel_id"`
	Model      string `json:"model"`
	Protocol   string `json:"protocol"`
	RequestID  string `json:"request_id"`
	ResponseID string `json:"response_id,omitempty"`
	At         int64  `json:"at"`
	Reported   int    `json:"reported"`
	Reference  int    `json:"reference"`
	Difference int    `json:"difference"`
	Method     string `json:"method"`
	Anomaly    bool   `json:"anomaly"`
	Reason     string `json:"reason,omitempty"`

	Output *contextCheckOutput `json:"output,omitempty"`
}

type contextCheckCandidate struct {
	sample     contextCheckSample
	config     *contextCheckConfigSnapshot
	body       []byte
	upload     *contextCheckUpload
	response   []byte
	usagePath  string
	frames     []string
	frameBytes int

	output contextCheckOutputCapture
}

// On sampled HTTP requests this copies bytes already read by the transport.
// The replay reader remains owned by net/http.
type contextCheckUpload struct {
	io.ReadCloser
	mu       sync.Mutex
	buffer   []byte
	expected int
}

func (u *contextCheckUpload) Read(p []byte) (int, error) {
	n, err := u.ReadCloser.Read(p)
	u.mu.Lock()
	if u.expected > 0 && n > 0 {
		if n > u.expected-len(u.buffer) {
			u.buffer = nil
			u.expected = 0
		} else {
			if u.buffer == nil {
				u.buffer = make([]byte, 0, u.expected)
			}
			u.buffer = append(u.buffer, p[:n]...)
		}
	}
	u.mu.Unlock()
	return n, err
}

func (u *contextCheckUpload) take() []byte {
	u.mu.Lock()
	defer u.mu.Unlock()
	var body []byte
	if len(u.buffer) == u.expected {
		body = u.buffer
	}
	u.expected = 0
	u.buffer = nil
	return body
}

var contextChecks = struct {
	config  atomic.Pointer[contextCheckConfigSnapshot]
	jobs    chan *contextCheckCandidate
	slots   chan struct{}
	dropped atomic.Uint64
	localMu sync.Mutex
	local   map[int][]time.Time
}{
	jobs:  make(chan *contextCheckCandidate, contextCheckCapacity),
	slots: make(chan struct{}, contextCheckCapacity),
	local: make(map[int][]time.Time),
}

func GetChannelContextCheckConfig(ctx context.Context) (contextCheckConfigSnapshot, error) {
	config := contextCheckConfigSnapshot{ChannelContextCheckConfig: ChannelContextCheckConfig{
		WindowMinutes: 5, MaxChecks: 5, AnomalyCount: 3, RetentionDays: 3,
	}}
	client := common.RedisMonitorReadClient()
	if !common.RedisEnabled || client == nil {
		return config, errors.New("上下文用量检测需要 Redis")
	}
	raw, err := client.Get(ctx, contextCheckConfigKey).Result()
	if errors.Is(err, redis.Nil) {
		return config, nil
	}
	if err != nil {
		return config, err
	}
	if err := common.UnmarshalJsonStr(raw, &config.ChannelContextCheckConfig); err != nil {
		return config, err
	}
	if !config.Valid() {
		return config, errors.New("上下文用量检测配置无效")
	}
	config.raw = raw
	return config, nil
}

func SaveChannelContextCheckConfig(ctx context.Context, config ChannelContextCheckConfig) error {
	client := common.RedisMonitorWriteClient()
	if !common.RedisEnabled || client == nil {
		return errors.New("上下文用量检测需要 Redis")
	}
	if !config.Valid() {
		return errors.New("窗口须为 1–60 分钟，检查次数 1–20，异常次数 1–100，保留天数 1–30")
	}
	raw, err := common.Marshal(config)
	if err != nil {
		return err
	}
	_, err = client.TxPipelined(ctx, func(pipe redis.Pipeliner) error {
		pipe.Set(ctx, contextCheckConfigKey, raw, 0)
		pipe.ZRemRangeByScore(ctx, contextCheckSamplesKey, "-inf", strconv.FormatInt(time.Now().Add(-time.Duration(config.RetentionDays)*24*time.Hour).Unix(), 10))
		pipe.Expire(ctx, contextCheckSamplesKey, time.Duration(config.RetentionDays)*24*time.Hour)
		return nil
	})
	if err == nil {
		if config.Enabled {
			contextChecks.config.Store(&contextCheckConfigSnapshot{ChannelContextCheckConfig: config, raw: string(raw)})
		} else {
			contextChecks.config.Store(nil)
		}
	}
	return err
}

// BeginChannelContextCheck snapshots only admitted requests.
func BeginChannelContextCheck(c *gin.Context, info *relaycommon.RelayInfo, req *http.Request, wsPayload []byte) {
	EndChannelContextCheck(c)
	config := contextChecks.config.Load()
	if config == nil || !config.Enabled || info == nil || !info.HasChannelMeta() || info.ChannelId <= 0 || info.IsChannelTest {
		return
	}
	switch c.Request.URL.Path {
	case "/v1/responses", "/v1/chat/completions", "/v1/messages":
	default:
		return
	}
	now := time.Now()
	if !contextChecks.localMu.TryLock() {
		contextChecks.dropped.Add(1)
		return
	}
	previous := contextChecks.local[info.ChannelId]
	cutoff := now.Add(-time.Duration(config.WindowMinutes) * time.Minute)
	expired := 0
	for expired < len(previous) && !previous[expired].After(cutoff) {
		expired++
	}
	previous = previous[expired:]
	if len(previous) >= config.MaxChecks {
		contextChecks.localMu.Unlock()
		return
	}
	select {
	case contextChecks.slots <- struct{}{}:
		contextChecks.local[info.ChannelId] = append(previous, now)
	default:
		contextChecks.dropped.Add(1)
		contextChecks.localMu.Unlock()
		return
	}
	contextChecks.localMu.Unlock()

	candidate := &contextCheckCandidate{config: config, sample: contextCheckSample{
		ChannelID: info.ChannelId, RequestID: info.RequestId, Model: info.GetUpstreamModelName(),
	}}
	c.Set(contextCheckCandidateKey, candidate)
	switch {
	case len(wsPayload) > 0 && len(wsPayload) <= contextCheckMaxBody:
		candidate.body = append([]byte(nil), wsPayload...)
	case req != nil && req.Body != nil && req.ContentLength > 0 && req.ContentLength <= contextCheckMaxBody &&
		strings.HasPrefix(req.Header.Get("Content-Type"), "application/json"):
		upload := &contextCheckUpload{ReadCloser: req.Body, expected: int(req.ContentLength)}
		candidate.upload = upload
		req.Body = upload
	}
}

func EndChannelContextCheck(c *gin.Context) {
	if value, _ := c.Get(contextCheckCandidateKey); value != nil {
		c.Set(contextCheckCandidateKey, nil)
		if candidate, ok := value.(*contextCheckCandidate); ok && candidate.upload != nil {
			candidate.upload.take()
		}
		<-contextChecks.slots
	}
}

func RecordClaudeChannelContextCheck(c *gin.Context, model, responseID string, uncached, cached, cacheWrite int, response []byte) {
	const maxReported = 1<<31 - 1
	reported := 0
	if uncached >= 0 && uncached <= maxReported && cached >= 0 && cached <= maxReported-uncached &&
		cacheWrite >= 0 && cacheWrite <= maxReported-uncached-cached {
		reported = uncached + cached + cacheWrite
	}
	RecordChannelContextCheck(c, "claude_messages", model, responseID, reported, response, "usage")
}

func RecordResponsesChannelContextCheck(c *gin.Context, response *dto.OpenAIResponsesResponse, raw []byte, usagePath string) {
	value, _ := c.Get(contextCheckCandidateKey)
	if response == nil || value == nil {
		return
	}
	if len(response.Status) > 0 {
		var status string
		if common.Unmarshal(response.Status, &status) != nil || status != "completed" {
			return
		}
	}
	reported := 0
	if response.Usage != nil {
		reported = response.Usage.InputTokens
	}
	RecordChannelContextCheck(c, "responses", response.Model, response.ID, reported, raw, usagePath)
}

func RecordChatChannelContextCheckStream(c *gin.Context, model, responseID string, reported int, receivedDone bool) {
	if receivedDone {
		value, _ := c.Get(contextCheckCandidateKey)
		if candidate, ok := value.(*contextCheckCandidate); ok {
			candidate.output.completed = true
		}
	}
	RecordChannelContextCheck(c, "chat_completions", model, responseID, reported, nil, "")
}

func RecordChannelContextCheck(c *gin.Context, protocol, model, responseID string, reported int, response []byte, usagePath string) {
	value, _ := c.Get(contextCheckCandidateKey)
	candidate, ok := value.(*contextCheckCandidate)
	if !ok {
		return
	}
	c.Set(contextCheckCandidateKey, nil)
	if candidate.upload != nil {
		candidate.body = candidate.upload.take()
		candidate.upload = nil
	}
	sample := &candidate.sample
	if model != "" {
		sample.Model = model
	}
	sample.Model = strings.Clone(strings.ToValidUTF8(sample.Model[:min(len(sample.Model), 256)], ""))
	sample.ResponseID = strings.Clone(strings.ToValidUTF8(responseID[:min(len(responseID), 256)], ""))
	sample.Protocol, sample.Reported, sample.At = protocol, reported, time.Now().Unix()
	if len(response) > 0 && len(response) <= contextCheckMaxBody {
		candidate.response = bytes.Clone(response)
		candidate.usagePath = usagePath
	}
	if reported <= 0 || reported > 1<<31-1 {
		sample.Reason = "usage_unavailable"
		sample.Reported = 0
		candidate.body = nil
	}
	select {
	case contextChecks.jobs <- candidate:
	default:
		contextChecks.dropped.Add(1)
		<-contextChecks.slots
	}
}

// Snapshot only bounded frame data. Decode it after the global sampling claim
// succeeds, never in the stream callback. A partial stream cannot be estimated.
func AppendChannelContextCheckStreamResponse(c *gin.Context, _ string, data string) {
	value, _ := c.Get(contextCheckCandidateKey)
	candidate, ok := value.(*contextCheckCandidate)
	if !ok || data == "" || candidate.output.text.truncated {
		return
	}
	if len(data) > contextCheckMaxStream-candidate.frameBytes || len(candidate.frames) >= contextCheckMaxFrames {
		candidate.frames = nil
		candidate.output.text.truncate()
		return
	}
	candidate.frames = append(candidate.frames, strings.Clone(data))
	candidate.frameBytes += len(data)
}

var claimContextCheck = redis.NewScript(`
if redis.call("GET", KEYS[1]) ~= ARGV[1] then return 0 end
local now = tonumber(redis.call("TIME")[1])
redis.call("ZREMRANGEBYSCORE", KEYS[2], "-inf", now - 3600)
if redis.call("ZSCORE", KEYS[2], ARGV[2]) then return 0 end
if redis.call("ZCOUNT", KEYS[2], "(" .. (now - tonumber(ARGV[3])), "+inf") >= tonumber(ARGV[4]) then return 0 end
redis.call("ZADD", KEYS[2], now, ARGV[2])
redis.call("EXPIRE", KEYS[2], 3600)
return 1
`)

var storeContextCheck = redis.NewScript(`
if redis.call("GET", KEYS[1]) ~= ARGV[1] then return 0 end
local now = tonumber(redis.call("TIME")[1])
redis.call("ZREMRANGEBYSCORE", KEYS[2], "-inf", now - tonumber(ARGV[2]))
redis.call("ZADD", KEYS[2], ARGV[3], ARGV[4])
redis.call("ZREMRANGEBYRANK", KEYS[2], 0, -tonumber(ARGV[5]) - 1)
redis.call("EXPIRE", KEYS[2], ARGV[2])
return 1
`)

func StartChannelContextChecks(ctx context.Context) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer contextChecks.config.Store(nil)
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		prune := time.NewTicker(time.Minute)
		defer prune.Stop()
		refresh := func() {
			readCtx, cancel := context.WithTimeout(ctx, contextCheckIOTimeout)
			defer cancel()
			config, err := GetChannelContextCheckConfig(readCtx)
			if err != nil || !config.Enabled {
				contextChecks.config.Store(nil)
				return
			}
			contextChecks.config.Store(&config)
		}
		refresh()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				refresh()
			case <-prune.C:
				contextChecks.localMu.Lock()
				for id, times := range contextChecks.local {
					if len(times) == 0 || time.Since(times[len(times)-1]) >= time.Hour {
						delete(contextChecks.local, id)
					}
				}
				contextChecks.localMu.Unlock()
				pruneContextCheckSamples(ctx)
			case candidate := <-contextChecks.jobs:
				processContextCheck(ctx, candidate)
				<-contextChecks.slots
			}
		}
	}()
	return done
}

func pruneContextCheckSamples(ctx context.Context) {
	client := common.RedisMonitorWriteClient()
	if client == nil {
		return
	}
	pruneCtx, cancel := context.WithTimeout(ctx, contextCheckIOTimeout)
	defer cancel()
	config, err := GetChannelContextCheckConfig(pruneCtx)
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-time.Duration(config.RetentionDays) * 24 * time.Hour).Unix()
	// Guard against a setting update between the read and deletion.
	_ = redis.NewScript(`
if redis.call("GET", KEYS[1]) == ARGV[1] then
  redis.call("ZREMRANGEBYSCORE", KEYS[2], "-inf", ARGV[2])
  redis.call("ZREMRANGEBYRANK", KEYS[2], 0, -tonumber(ARGV[3]) - 1)
end
`).Run(pruneCtx, client, []string{contextCheckConfigKey, contextCheckSamplesKey}, config.raw, cutoff, contextCheckRetentionLimit).Err()
}

func processContextCheck(ctx context.Context, candidate *contextCheckCandidate) {
	client := common.RedisMonitorWriteClient()
	if client == nil {
		contextChecks.dropped.Add(1)
		return
	}
	config, sample := candidate.config, &candidate.sample
	keys := []string{contextCheckConfigKey, fmt.Sprintf("channelMonitor:contextUsage:v1:quota:%d", sample.ChannelID)}
	redisCtx, cancel := context.WithTimeout(ctx, contextCheckIOTimeout)
	claimed, err := claimContextCheck.Run(redisCtx, client, keys, config.raw, sample.RequestID, config.WindowMinutes*60, config.MaxChecks).Int()
	cancel()
	if err != nil {
		contextChecks.dropped.Add(1)
		return
	}
	if claimed != 1 {
		return
	}
	if len(candidate.response) > 0 {
		candidate.output.observeResponse(sample.Protocol, candidate.response, candidate.usagePath)
	}
	for _, frame := range candidate.frames {
		candidate.output.observeStream(sample.Protocol, frame)
	}
	var attribution string
	if sample.Protocol == "responses" && sample.Reason == "" {
		attribution = snapshotContextCheckAttribution(candidate.response, candidate.usagePath)
	}
	if attribution != "" {
		if reference, ok := contextCheckAttribution(attribution, sample.Reported); ok {
			sample.Method = "attribution"
			sample.Reference = reference
		} else {
			sample.Reason = "invalid_attribution"
		}
	}
	if sample.Method == "" && sample.Reason == "" {
		sample.Reference, sample.Reason = estimateChannelContext(candidate.body, sample.Protocol, sample.Model)
		if sample.Reference > 0 {
			sample.Method = "estimate"
		}
	}
	sample.classify()
	output := candidate.output.estimate(sample.Protocol, sample.Model)
	sample.Output = &output
	data, err := common.Marshal(sample)
	if err != nil {
		contextChecks.dropped.Add(1)
		return
	}
	redisCtx, cancel = context.WithTimeout(ctx, contextCheckIOTimeout)
	defer cancel()
	err = storeContextCheck.Run(redisCtx, client, []string{contextCheckConfigKey, contextCheckSamplesKey},
		config.raw, config.RetentionDays*86400, sample.At, string(data), contextCheckRetentionLimit).Err()
	if err != nil {
		contextChecks.dropped.Add(1)
	}
}

func (s *contextCheckSample) classify() {
	if s.Method == "" {
		return
	}
	s.Difference = s.Reported - s.Reference
	if s.Method == "attribution" {
		s.Anomaly = s.Difference >= 10000 && int64(s.Difference)*10 >= int64(s.Reported)
	} else {
		s.Anomaly = s.Difference >= 20000 && int64(s.Difference)*5 >= int64(s.Reference)
	}
}
