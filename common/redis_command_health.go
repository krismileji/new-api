package common

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/go-redis/redis/v8"
)

const redisCommandHealthRecoveryWindow = 30 * time.Second

// A timeout stays active until the same client succeeds after a quiet window.
// Cumulative diagnostic counters are independent of this recovery state.
type redisCommandHealth struct {
	sync.Mutex
	lastFailure    time.Time
	poolTimeout    bool
	deadlineSince  time.Time
	priorDeadlines [2]time.Time
	deadlineBurst  bool
}

func (health *redisCommandHealth) observe(err error, now time.Time) {
	health.Lock()
	defer health.Unlock()
	if err == nil || errors.Is(err, redis.Nil) {
		if !health.lastFailure.IsZero() && now.Sub(health.lastFailure) >= redisCommandHealthRecoveryWindow {
			health.poolTimeout = false
			health.deadlineSince = time.Time{}
			health.deadlineBurst = false
		}
		return
	}
	// Idempotent XGROUP CREATE can report an existing consumer group. This
	// must not renew a failure window; a successful command confirms recovery.
	var reply redis.Error
	if errors.As(err, &reply) && strings.HasPrefix(reply.Error(), "BUSYGROUP ") {
		return
	}
	health.lastFailure = now
	if errors.Is(err, context.DeadlineExceeded) {
		if health.deadlineSince.IsZero() {
			health.deadlineSince = now
		}
		// Three operation deadlines within a rolling minute can span a quiet
		// interval. Keep the last two timestamps across recovery, and latch
		// a burst until the client recovers so sampling cannot miss it.
		if oldest := health.priorDeadlines[0]; !oldest.IsZero() && now.Sub(oldest) <= time.Minute {
			health.deadlineBurst = true
		}
		health.priorDeadlines = [2]time.Time{health.priorDeadlines[1], now}
	}
	if strings.Contains(strings.ToLower(err.Error()), "connection pool timeout") {
		health.poolTimeout = true
	}
}

func (health *redisCommandHealth) applyToPoolStats(stats *RedisClientPoolStats, now time.Time) {
	health.Lock()
	defer health.Unlock()
	if !health.deadlineSince.IsZero() {
		stats.ContextDeadlineSeconds = max(0, int64(now.Sub(health.deadlineSince)/time.Second))
		stats.ContextDeadlineBurst = health.deadlineBurst
	}
	if health.poolTimeout {
		stats.DegradedReason = RedisClientPoolDegradedReasonPoolTimeout
	} else if !health.deadlineSince.IsZero() {
		stats.DegradedReason = RedisClientPoolDegradedReasonContextDeadline
	}
}
