package service

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/go-redis/redis/v8"
	"github.com/google/uuid"
	"github.com/tidwall/gjson"
)

const tokenConcurrencyTTL = 2 * time.Minute
const tokenConcurrencyTimeout = 250 * time.Millisecond

// Redis's clock avoids disagreements between gateway hosts. Each Lua operation
// uses one key, including in the snapshot pipeline (no cross-slot transaction).
const tokenConcurrencyRenew = `
local t = redis.call('TIME')
local now = tonumber(t[1])*1000 + math.floor(tonumber(t[2])/1000)
redis.call('ZREMRANGEBYSCORE', KEYS[1], '-inf', now-tonumber(ARGV[2]))
redis.call('ZADD', KEYS[1], now, ARGV[1])
redis.call('PEXPIRE', KEYS[1], ARGV[2])
return 1`

const tokenConcurrencySnapshot = `
local t = redis.call('TIME')
local now = tonumber(t[1])*1000 + math.floor(tonumber(t[2])/1000)
redis.call('ZREMRANGEBYSCORE', KEYS[1], '-inf', now-tonumber(ARGV[1]))
return redis.call('ZCARD', KEYS[1])`

var tokenConcurrencyLocal = struct {
	sync.Mutex
	counts map[int]int
}{counts: make(map[int]int)}

var tokenConcurrencyUncertainUntil atomic.Int64
var tokenConcurrencyUntracked atomic.Int64

// Bound pending telemetry work, including long-lived streams.
var tokenConcurrencyWorkers = make(chan struct{}, 4096)

// TrackTokenConcurrency observes requests; telemetry failures never reject them.
// Its returned release is safe after cancellation and on repeated calls.
func TrackTokenConcurrency(ctx context.Context, tokenID int) func() {
	if tokenID <= 0 || ctx.Err() != nil {
		return func() {}
	}
	var once sync.Once
	var release func()
	if !common.RedisEnabled {
		tokenConcurrencyLocal.Lock()
		tokenConcurrencyLocal.counts[tokenID]++
		tokenConcurrencyLocal.Unlock()
		release = func() {
			once.Do(func() {
				tokenConcurrencyLocal.Lock()
				defer tokenConcurrencyLocal.Unlock()
				tokenConcurrencyLocal.counts[tokenID]--
				if tokenConcurrencyLocal.counts[tokenID] == 0 {
					delete(tokenConcurrencyLocal.counts, tokenID)
				}
			})
		}
	} else {
		client := common.RedisMonitorWriteClient()
		if client == nil {
			tokenConcurrencyUncertainUntil.Store(time.Now().Add(tokenConcurrencyTTL).UnixMilli())
			return func() {}
		}
		workers := tokenConcurrencyWorkers
		select {
		case workers <- struct{}{}:
		default:
			tokenConcurrencyUntracked.Add(1)
			release := func() { once.Do(func() { tokenConcurrencyUntracked.Add(-1) }) }
			stopCancel := context.AfterFunc(ctx, release)
			return func() { stopCancel(); release() }
		}
		key := "tokenConcurrency:v1:active:" + strconv.Itoa(tokenID)
		member := uuid.NewString()
		renew := func() {
			opCtx, cancel := context.WithTimeout(context.Background(), tokenConcurrencyTimeout)
			defer cancel()
			if err := client.Eval(opCtx, tokenConcurrencyRenew, []string{key}, member, tokenConcurrencyTTL.Milliseconds()).Err(); err != nil {
				tokenConcurrencyUncertainUntil.Store(time.Now().Add(tokenConcurrencyTTL).UnixMilli())
			}
		}
		stop := make(chan struct{})
		go func() {
			defer func() { <-workers }()
			select {
			case <-stop:
				return
			default:
			}
			renew()
			defer func() {
				opCtx, cancel := context.WithTimeout(context.Background(), tokenConcurrencyTimeout)
				defer cancel()
				if err := client.ZRem(opCtx, key, member).Err(); err != nil {
					tokenConcurrencyUncertainUntil.Store(time.Now().Add(tokenConcurrencyTTL).UnixMilli())
				}
			}()
			ticker := time.NewTicker(30 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-stop:
					return
				case <-ticker.C:
					renew()
				}
			}
		}()
		release = func() {
			once.Do(func() {
				close(stop)
			})
		}
	}
	stopCancel := context.AfterFunc(ctx, release)
	return func() { stopCancel(); release() }
}

func GetTokenConcurrency(ctx context.Context, ids []int) (map[int]int, error) {
	counts := make(map[int]int, len(ids))
	if !common.RedisEnabled {
		tokenConcurrencyLocal.Lock()
		defer tokenConcurrencyLocal.Unlock()
		for _, id := range ids {
			counts[id] = tokenConcurrencyLocal.counts[id]
		}
		return counts, nil
	}
	client := common.RedisMonitorReadClient()
	if client == nil || tokenConcurrencyUntracked.Load() > 0 || tokenConcurrencyUncertainUntil.Load() > time.Now().UnixMilli() {
		return nil, errors.New("并发统计尚未恢复")
	}
	opCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	pipe := client.Pipeline()
	defer pipe.Close()
	commands := make(map[int]*redis.Cmd, len(ids))
	for _, id := range ids {
		commands[id] = pipe.Eval(opCtx, tokenConcurrencySnapshot, []string{"tokenConcurrency:v1:active:" + strconv.Itoa(id)}, tokenConcurrencyTTL.Milliseconds())
	}
	if _, err := pipe.Exec(opCtx); err != nil {
		return nil, err
	}
	for id, command := range commands {
		count, err := command.Int()
		if err != nil {
			return nil, err
		}
		counts[id] = count
	}
	return counts, nil
}

// TokenGenerationTracker observes server-confirmed Realtime generations,
// including automatic VAD responses. Idle WebSocket connections count as zero.
type TokenGenerationTracker struct {
	mu      sync.Mutex
	ctx     context.Context
	tokenID int
	closed  bool
	active  map[string]func()
}

func NewTokenGenerationTracker(ctx context.Context, tokenID int) *TokenGenerationTracker {
	return &TokenGenerationTracker{ctx: ctx, tokenID: tokenID, active: make(map[string]func())}
}

func (tracker *TokenGenerationTracker) Observe(message []byte) {
	kind := gjson.GetBytes(message, "type").String()
	if kind != "response.created" && kind != "response.done" {
		return
	}
	id := gjson.GetBytes(message, "response.id").String()
	if id == "" {
		return
	}
	tracker.mu.Lock()
	defer tracker.mu.Unlock()
	if tracker.closed {
		return
	}
	if kind == "response.created" {
		if _, exists := tracker.active[id]; !exists {
			tracker.active[id] = TrackTokenConcurrency(tracker.ctx, tracker.tokenID)
		}
	} else if release, exists := tracker.active[id]; exists {
		release()
		delete(tracker.active, id)
	}
}

func (tracker *TokenGenerationTracker) Close() {
	tracker.mu.Lock()
	defer tracker.mu.Unlock()
	tracker.closed = true
	for id, release := range tracker.active {
		release()
		delete(tracker.active, id)
	}
}
