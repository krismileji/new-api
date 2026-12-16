package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/go-redis/redis/v8"
)

const tokenProtectionCapturePrefix = "channelMonitor:tokenProtection:capture:v1:"

// Separate keys give each incident an absolute deadline, independent of
// content-capture sessions, subsequent incidents and the release of the key.
type TokenProtectionCapture struct {
	ContentCaptureRecord
	UpstreamError          string   `json:"upstream_error"`
	UpstreamErrorTruncated bool     `json:"upstream_error_truncated"`
	MatchedKeywords        []string `json:"matched_keywords"`
	ExpiresAt              int64    `json:"expires_at"`
}

func SaveTokenProtectionCapture(ctx context.Context, record TokenProtectionCapture) error {
	client := common.RedisMonitorWriteClient()
	if !common.RedisEnabled || client == nil {
		return ErrContentCaptureRedisRequired
	}
	data, err := common.Marshal(record)
	if err != nil {
		return err
	}
	ttl := time.Until(time.Unix(record.ExpiresAt, 0))
	if ttl <= 0 {
		return nil
	}
	return client.Set(ctx, tokenProtectionCapturePrefix+record.Id, data, ttl).Err()
}

func GetTokenProtectionCapture(ctx context.Context, id string) (*TokenProtectionCapture, error) {
	client := common.RedisMonitorReadClient()
	if !common.RedisEnabled || client == nil {
		return nil, ErrContentCaptureRedisRequired
	}
	data, err := client.Get(ctx, tokenProtectionCapturePrefix+id).Result()
	if errors.Is(err, redis.Nil) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var record TokenProtectionCapture
	if err := common.UnmarshalJsonStr(data, &record); err != nil {
		return nil, err
	}
	if record.ExpiresAt <= time.Now().Unix() || record.Id != id {
		return nil, nil
	}
	return &record, nil
}

// TokenProtectionTrigger is ephemeral, owned by one registration. It is
// consumed after the relay finishes, before the request context is recycled.
type TokenProtectionTrigger struct {
	TokenProtectionOutput
	Record      model.TokenAutoDisableRecord
	Rule        TokenAutoDisableRule
	Limit       int
	CaptureRaw  bool
	ExpiresAt   int64
	Message     string
	SocketInput []byte
}

type TokenProtectionOutput struct {
	Raw        []byte
	Incomplete bool
	Stream     *tokenProtectionStream
}

func (t *TokenProtectionTrigger) MatchedKeywords() []string {
	message := t.Message
	if !t.Rule.CaseSensitive {
		message = strings.ToLower(message)
	}
	var matched []string
	for _, keyword := range t.Rule.Keywords {
		needle := keyword
		if !t.Rule.CaseSensitive {
			needle = strings.ToLower(needle)
		}
		if strings.Contains(message, needle) {
			matched = append(matched, keyword)
		}
	}
	return matched
}

func TakeTokenProtectionTrigger(ctx context.Context) *TokenProtectionTrigger {
	request, _ := ctx.Value(tokenProtectionContextKey{}).(*tokenProtectionRequest)
	if request == nil {
		return nil
	}
	trigger := request.trigger.Swap(nil)
	if trigger != nil && request.socket != nil {
		trigger.SocketInput = request.socket.input
	}
	return trigger
}

// Keep only complete events from the current attempt, never the client's
// replacement error. Text extraction runs only for the request that matched.
type tokenProtectionStream struct {
	Data      []byte
	Truncated bool
	limit     int
}

// Caller holds manager.mu. Reserve room for event framing as well as text.
// A busy gateway may lose the partial reply, never the error or the input.
func (request *tokenProtectionRequest) reserveStream() *tokenProtectionStream {
	m := request.manager
	limit := 4 * (m.settings.CaptureMaxBodyKB << 10)
	if m.streamReserved+limit > 64<<20 {
		return &tokenProtectionStream{Truncated: true}
	}
	m.streamReserved += limit
	request.streamReserved += limit
	return &tokenProtectionStream{limit: limit}
}

func (s *tokenProtectionStream) appendEvent(data []byte) {
	if s == nil || s.Truncated {
		return
	}
	if len(s.Data)+len(data)+8 > s.limit {
		s.Truncated = true
		return
	}
	s.Data = append(s.Data, "data: "...)
	s.Data = append(s.Data, data...)
	s.Data = append(s.Data, '\n', '\n')
}

type tokenProtectionSocket struct {
	input   []byte
	output  *tokenProtectionStream
	started bool
}

// Responses creates have their own registration. The outer socket registration
// never inherits the previous turn when an idle connection is rejected.
func SetTokenProtectionSocketInput(ctx context.Context, input []byte) {
	request, _ := ctx.Value(tokenProtectionContextKey{}).(*tokenProtectionRequest)
	if request == nil {
		return
	}
	settings, err := TokenAutoDisableSettingsSnapshot()
	if err != nil || !settings.Enabled || !settings.RedisAvailable {
		return
	}
	request.socket = &tokenProtectionSocket{input: input}
}
