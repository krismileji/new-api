package service

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"

	"github.com/go-redis/redis/v8"
)

const (
	contentCaptureConfigKey    = "channelMonitor:contentCapture:v1:config"
	contentCaptureIdsKey       = "channelMonitor:contentCapture:v1:ids"
	contentCaptureSummariesKey = "channelMonitor:contentCapture:v1:summaries"
	contentCaptureBodiesKey    = "channelMonitor:contentCapture:v1:bodies"

	ContentCaptureMaxLimit       = 1000
	ContentCaptureMaxBodyKB      = 256
	contentCaptureMaxBytes       = 32 << 20
	contentCaptureIdleTTL        = 24 * time.Hour
	contentCapturePreviewBytes   = 300
	contentCaptureConfigCacheTTL = 2 * time.Second
)

var contentCaptureSkipped atomic.Uint64

// RecordContentCaptureSkipped counts requests skipped by the local safety cap.
func RecordContentCaptureSkipped() { contentCaptureSkipped.Add(1) }

// ContentCaptureSkippedCount reports skips since this process started.
func ContentCaptureSkippedCount() uint64 { return contentCaptureSkipped.Load() }

var ErrContentCaptureRedisRequired = errors.New("请求内容抓取需要启用 Redis")

// ContentCaptureConfig is the active capture session. Starting a new session
// changes Session so Redis can reject writes from an earlier one.
type ContentCaptureConfig struct {
	Enabled    bool   `json:"enabled"`
	Session    string `json:"-"`
	Limit      int    `json:"limit"`
	MaxBodyKB  int    `json:"max_body_kb"`
	CaptureRaw bool   `json:"capture_raw"`
	StartedAt  int64  `json:"started_at"`
	ExpiresAt  int64  `json:"-"` // Only pre-upgrade sessions have a deadline.
}

type ContentCaptureSummary struct {
	Id                string `json:"id"`
	CreatedAt         int64  `json:"created_at"`
	UserId            int    `json:"user_id"`
	Username          string `json:"username"`
	TokenId           int    `json:"token_id"`
	TokenName         string `json:"token_name"`
	Group             string `json:"group"`
	Model             string `json:"model"`
	ChannelId         int    `json:"channel_id"`
	Path              string `json:"path"`
	Ip                string `json:"ip"`
	StatusCode        int    `json:"status_code"`
	IsStream          bool   `json:"is_stream"`
	DurationMs        int64  `json:"duration_ms"`
	RequestSize       int64  `json:"request_size"`
	ResponseSize      int64  `json:"response_size"`
	RequestTruncated  bool   `json:"request_truncated"`
	ResponseTruncated bool   `json:"response_truncated"`
	RequestPreview    string `json:"request_preview"`
	ContentExtracted  bool   `json:"content_extracted,omitempty"`
	HasDialogue       bool   `json:"has_dialogue"`
}

type ContentCaptureRecord struct {
	ContentCaptureSummary
	ContentCaptureBodies
}

type ContentCaptureBodies struct {
	RequestBody           string `json:"request_body"`
	ResponseBody          string `json:"response_body"`
	RequestText           string `json:"request_text,omitempty"`
	ResponseText          string `json:"response_text,omitempty"`
	RequestTextTruncated  bool   `json:"request_text_truncated,omitempty"`
	ResponseTextTruncated bool   `json:"response_text_truncated,omitempty"`
}

// Serialize management writes without holding the request snapshot lock.
var contentCaptureManagement sync.Mutex

var contentCaptureCache struct {
	sync.Mutex
	config    ContentCaptureConfig
	refreshed time.Time
	revision  uint64
}

// CachedContentCaptureConfig never performs I/O on the relay path.
// Expired snapshots fail closed until the background refresh completes.
func CachedContentCaptureConfig() ContentCaptureConfig {
	if !common.RedisEnabled {
		return ContentCaptureConfig{}
	}
	contentCaptureCache.Lock()
	defer contentCaptureCache.Unlock()
	config := contentCaptureCache.config
	if time.Since(contentCaptureCache.refreshed) >= contentCaptureConfigCacheTTL || (config.ExpiresAt != 0 && config.ExpiresAt <= time.Now().Unix()) {
		return ContentCaptureConfig{}
	}
	return config
}

func runContentCaptureConfigRefresh(ctx context.Context) {
	ticker := time.NewTicker(contentCaptureConfigCacheTTL / 2)
	defer ticker.Stop()
	for {
		contentCaptureCache.Lock()
		revision := contentCaptureCache.revision
		contentCaptureCache.Unlock()
		readCtx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
		config, err := GetContentCaptureConfig(readCtx)
		cancel()
		if err != nil {
			config = ContentCaptureConfig{}
		}
		contentCaptureCache.Lock()
		if revision == contentCaptureCache.revision && ctx.Err() == nil {
			contentCaptureCache.config = config
			contentCaptureCache.refreshed = time.Now()
		}
		contentCaptureCache.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func GetContentCaptureConfig(ctx context.Context) (ContentCaptureConfig, error) {
	if !common.RedisEnabled {
		return ContentCaptureConfig{}, ErrContentCaptureRedisRequired
	}
	client := common.RedisMonitorReadClient()
	if client == nil {
		return ContentCaptureConfig{}, ErrContentCaptureRedisRequired
	}
	values, err := client.HGetAll(ctx, contentCaptureConfigKey).Result()
	if err != nil {
		return ContentCaptureConfig{}, err
	}
	if len(values) == 0 {
		return ContentCaptureConfig{}, nil
	}
	config := ContentCaptureConfig{Enabled: values["session"] != "", Session: values["session"]}
	config.Limit, _ = strconv.Atoi(values["limit"])
	config.MaxBodyKB, _ = strconv.Atoi(values["max_body_kb"])
	config.CaptureRaw = values["capture_raw"] == "1"
	config.StartedAt, _ = strconv.ParseInt(values["started_at"], 10, 64)
	config.ExpiresAt, _ = strconv.ParseInt(values["expires_at"], 10, 64)
	if config.Limit < 1 || config.Limit > ContentCaptureMaxLimit || config.MaxBodyKB < 1 || config.MaxBodyKB > ContentCaptureMaxBodyKB {
		return ContentCaptureConfig{}, errors.New("抓取配置无效")
	}
	return config, nil
}

// KEYS: config, ids, summaries, bodies. Keep the byte counter with the
// bodies so it expires with them. Rebuild it once for pre-upgrade records.
const contentCaptureRetention = `
local function trim(limit, budget, added)
  local size = tonumber(redis.call('HGET', KEYS[4], ':bytes'))
  if size then
    size = size + added
  else
    size = 0
    for _, id in ipairs(redis.call('LRANGE', KEYS[2], 0, -1)) do
      size = size + redis.call('HSTRLEN', KEYS[4], id)
    end
  end
  while redis.call('LLEN', KEYS[2]) > limit or size > budget do
    local id = redis.call('RPOP', KEYS[2])
    if not id then break end
    size = size - redis.call('HSTRLEN', KEYS[4], id)
    redis.call('HDEL', KEYS[3], id)
    redis.call('HDEL', KEYS[4], id)
  end
  if redis.call('EXISTS', KEYS[4]) == 1 then
    redis.call('HSET', KEYS[4], ':bytes', size)
  end
end
`

var contentCaptureEnableScript = redis.NewScript(contentCaptureRetention + `
if not redis.call('HGET', KEYS[1], 'session') then
  -- Older versions could leave records behind while capture was disabled.
  redis.call('UNLINK', KEYS[2], KEYS[3], KEYS[4])
  redis.call('HSET', KEYS[1], 'started_at', ARGV[4])
end
redis.call('HSET', KEYS[1], 'session', ARGV[1], 'limit', ARGV[2], 'max_body_kb', ARGV[3], 'capture_raw', ARGV[5])
redis.call('HDEL', KEYS[1], 'expires_at')
redis.call('PERSIST', KEYS[1])
trim(tonumber(ARGV[2]), tonumber(ARGV[6]), 0)
return 1
`)

var contentCaptureDisableScript = redis.NewScript(`
redis.call('UNLINK', KEYS[2], KEYS[3], KEYS[4])
redis.call('HDEL', KEYS[1], 'session', 'started_at', 'expires_at')
redis.call('PERSIST', KEYS[1])
return 1
`)

// Reject queued work after a settings change and duplicate writes after retries.
var contentCapturePushScript = redis.NewScript(contentCaptureRetention + `
if redis.call('HGET', KEYS[1], 'session') ~= ARGV[1] or redis.call('HEXISTS', KEYS[4], ARGV[2]) == 1 then
  return 0
end
local limit = tonumber(redis.call('HGET', KEYS[1], 'limit'))
redis.call('LPUSH', KEYS[2], ARGV[2])
redis.call('HSET', KEYS[3], ARGV[2], ARGV[3])
redis.call('HSET', KEYS[4], ARGV[2], ARGV[4])
trim(limit, tonumber(ARGV[5]), string.len(ARGV[4]))
local ttl = redis.call('PTTL', KEYS[1])
if ttl < 0 then ttl = tonumber(ARGV[6]) end
for i = 2, 4 do
  redis.call('PEXPIRE', KEYS[i], ttl)
end
return 1
`)

func contentCaptureKeys() []string {
	return []string{contentCaptureConfigKey, contentCaptureIdsKey, contentCaptureSummariesKey, contentCaptureBodiesKey}
}

// Each save invalidates in-flight writes, including previously opted-in raw bodies.
func EnableContentCapture(ctx context.Context, limit, maxBodyKB int, captureRaw bool) (ContentCaptureConfig, error) {
	contentCaptureManagement.Lock()
	defer contentCaptureManagement.Unlock()
	client := common.RedisMonitorWriteClient()
	if !common.RedisEnabled || client == nil {
		return ContentCaptureConfig{}, ErrContentCaptureRedisRequired
	}
	if limit < 1 || limit > ContentCaptureMaxLimit || maxBodyKB < 1 || maxBodyKB > ContentCaptureMaxBodyKB {
		return ContentCaptureConfig{}, errors.New("记录条数须为 1–1000，每项保存上限须为 1–256KB")
	}
	raw := "0"
	if captureRaw {
		raw = "1"
	}
	_, err := contentCaptureEnableScript.Run(ctx, client, contentCaptureKeys(),
		common.GetUUID(), limit, maxBodyKB, time.Now().Unix(), raw, contentCaptureMaxBytes).Result()
	if err != nil {
		return ContentCaptureConfig{}, err
	}
	config, err := GetContentCaptureConfig(ctx)
	contentCaptureCache.Lock()
	contentCaptureCache.revision++
	contentCaptureCache.config = config
	contentCaptureCache.refreshed = time.Now()
	contentCaptureCache.Unlock()
	return config, err
}

// DisableContentCapture atomically clears records and invalidates pending writes, keeping the settings.
func DisableContentCapture(ctx context.Context) error {
	contentCaptureManagement.Lock()
	defer contentCaptureManagement.Unlock()
	client := common.RedisMonitorWriteClient()
	if !common.RedisEnabled || client == nil {
		return ErrContentCaptureRedisRequired
	}
	err := contentCaptureDisableScript.Run(ctx, client, contentCaptureKeys()).Err()
	contentCaptureCache.Lock()
	contentCaptureCache.revision++
	contentCaptureCache.config = ContentCaptureConfig{}
	contentCaptureCache.refreshed = time.Now()
	contentCaptureCache.Unlock()
	return err
}

func SaveContentCaptureRecord(ctx context.Context, session string, record ContentCaptureRecord) error {
	client := common.RedisMonitorWriteClient()
	if !common.RedisEnabled || client == nil {
		return ErrContentCaptureRedisRequired
	}
	preview := record.RequestBody
	if record.ContentExtracted {
		preview = record.RequestText
	}
	if len(preview) > contentCapturePreviewBytes {
		preview = strings.ToValidUTF8(preview[:contentCapturePreviewBytes], "")
	}
	record.RequestPreview = preview
	summary, err := common.Marshal(record.ContentCaptureSummary)
	if err != nil {
		return err
	}
	body, err := common.Marshal(record.ContentCaptureBodies)
	if err != nil {
		return err
	}
	return contentCapturePushScript.Run(ctx, client, contentCaptureKeys(),
		session, record.Id, summary, body, contentCaptureMaxBytes, contentCaptureIdleTTL.Milliseconds()).Err()
}

// ListContentCaptureSummaries returns summaries newest first.
func ListContentCaptureSummaries(ctx context.Context) ([]ContentCaptureSummary, error) {
	if !common.RedisEnabled {
		return nil, ErrContentCaptureRedisRequired
	}
	client := common.RedisMonitorReadClient()
	ids, err := client.LRange(ctx, contentCaptureIdsKey, 0, -1).Result()
	if err != nil || len(ids) == 0 {
		return []ContentCaptureSummary{}, err
	}
	values, err := client.HMGet(ctx, contentCaptureSummariesKey, ids...).Result()
	if err != nil {
		return nil, err
	}
	summaries := make([]ContentCaptureSummary, 0, len(values))
	for _, value := range values {
		raw, ok := value.(string)
		if !ok {
			continue
		}
		var summary ContentCaptureSummary
		if common.UnmarshalJsonStr(raw, &summary) == nil {
			summaries = append(summaries, summary)
		}
	}
	return summaries, nil
}

// GetContentCaptureRecord returns nil when the record was cleared, trimmed or expired.
func GetContentCaptureRecord(ctx context.Context, id string) (*ContentCaptureRecord, error) {
	if !common.RedisEnabled {
		return nil, ErrContentCaptureRedisRequired
	}
	client := common.RedisMonitorReadClient()
	values, err := client.HMGet(ctx, contentCaptureSummariesKey, id).Result()
	if err != nil {
		return nil, err
	}
	summary, ok := values[0].(string)
	if !ok {
		return nil, nil
	}
	body, err := client.HGet(ctx, contentCaptureBodiesKey, id).Result()
	if errors.Is(err, redis.Nil) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var record ContentCaptureRecord
	if err := common.UnmarshalJsonStr(summary, &record.ContentCaptureSummary); err != nil {
		return nil, err
	}
	if err := common.UnmarshalJsonStr(body, &record); err != nil {
		return nil, err
	}
	return &record, nil
}
