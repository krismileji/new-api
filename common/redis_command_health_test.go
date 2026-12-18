package common

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRedisConsumerTimeoutLog(t *testing.T) {
	var output bytes.Buffer
	LogWriterMu.Lock()
	previous := gin.DefaultErrorWriter
	gin.DefaultErrorWriter = &output
	LogWriterMu.Unlock()
	t.Cleanup(func() {
		LogWriterMu.Lock()
		gin.DefaultErrorWriter = previous
		LogWriterMu.Unlock()
	})

	consumer := &redisClientCommandMetricsHook{metrics: &redisClientCommandMetrics{role: RedisClientRoleMonitorConsumer}}
	reader := &redisClientCommandMetricsHook{metrics: &redisClientCommandMetrics{role: RedisClientRoleMonitorRead}}
	writer := &redisClientCommandMetricsHook{metrics: &redisClientCommandMetrics{role: RedisClientRoleMonitorWrite}}
	user := &redisClientCommandMetricsHook{metrics: &redisClientCommandMetrics{role: RedisClientRoleUser}}
	ctx, err := consumer.BeforeProcess(t.Context(), nil)
	require.NoError(t, err)
	cmd := redis.NewCmd(ctx, "xreadgroup", "private-key", "private-value")
	require.NoError(t, consumer.AfterProcess(ctx, cmd))
	cmd.SetErr(fmt.Errorf("private-error: %w", context.DeadlineExceeded))
	require.NoError(t, user.AfterProcess(ctx, cmd))
	require.NoError(t, writer.AfterProcess(ctx, cmd))
	assert.Empty(t, output.String())

	require.NoError(t, consumer.AfterProcess(ctx, cmd))
	assert.Contains(t, output.String(), "命令=XREADGROUP")
	assert.Contains(t, output.String(), "任务=")
	assert.Contains(t, output.String(), "耗时=")
	assert.NotContains(t, output.String(), "private-")

	output.Reset()
	ack := redis.NewCmd(ctx, "xack", "private-key")
	ack.SetErr(context.DeadlineExceeded)
	require.NoError(t, consumer.AfterProcessPipeline(ctx, []redis.Cmder{redis.NewCmd(ctx, "ping"), ack, cmd}))
	assert.Equal(t, 1, strings.Count(output.String(), "监控消费 Redis 操作超时"))
	assert.Contains(t, output.String(), "命令=XACK")
	assert.NotContains(t, output.String(), "private-")
	assert.Equal(t, uint64(3), consumer.metrics.contextDeadlineCount.Load())
	var stats RedisClientPoolStats
	consumer.metrics.health.applyToPoolStats(&stats, time.Now())
	assert.False(t, stats.ContextDeadlineBurst, "two failed commands in one pipeline count as one timeout for alerting")
	require.NoError(t, consumer.AfterProcess(ctx, cmd))
	consumer.metrics.health.applyToPoolStats(&stats, time.Now())
	assert.True(t, stats.ContextDeadlineBurst, "three separate operations timed out")

	output.Reset()
	read := redis.NewCmd(ctx, "hget", "private-key", "private-field")
	read.SetErr(fmt.Errorf("private-error: %w", context.DeadlineExceeded))
	require.NoError(t, reader.AfterProcess(ctx, read))
	assert.Contains(t, output.String(), "监控读取 Redis 操作超时，任务=")
	assert.Contains(t, output.String(), "命令=HGET，耗时=")
	assert.Contains(t, output.String(), "批次命令数=1")
	assert.NotContains(t, output.String(), "private-")

	output.Reset()
	second := redis.NewCmd(ctx, "get", "private-key")
	second.SetErr(context.DeadlineExceeded)
	batch := []redis.Cmder{redis.NewCmd(ctx, "ping"), read, second}
	require.NoError(t, writer.AfterProcessPipeline(ctx, batch))
	require.NoError(t, user.AfterProcessPipeline(ctx, batch))
	assert.Empty(t, output.String())
	require.NoError(t, reader.AfterProcessPipeline(ctx, batch))
	assert.Equal(t, 1, strings.Count(output.String(), "监控读取 Redis 操作超时"))
	assert.Contains(t, output.String(), "命令=HGET，耗时=")
	assert.Contains(t, output.String(), "批次命令数=3")
	assert.NotContains(t, output.String(), "private-")
	assert.Equal(t, uint64(3), reader.metrics.contextDeadlineCount.Load())
}

func (health *redisCommandHealth) degradedReason() string {
	var stats RedisClientPoolStats
	health.applyToPoolStats(&stats, time.Now())
	return stats.DegradedReason
}

func TestRedisCommandHealthRequiresSameClientSuccessAfterQuietWindow(t *testing.T) {
	for _, tt := range []struct {
		name   string
		err    error
		reason string
	}{
		{"deadline", context.DeadlineExceeded, RedisClientPoolDegradedReasonContextDeadline},
		{"pool timeout", errors.New("redis: connection pool timeout"), RedisClientPoolDegradedReasonPoolTimeout},
	} {
		t.Run(tt.name, func(t *testing.T) {
			now := time.Unix(100, 0)
			var affected, other redisCommandHealth
			affected.observe(tt.err, now)
			require.Equal(t, tt.reason, affected.degradedReason())
			affected.observe(nil, now.Add(29*time.Second))
			assert.Equal(t, tt.reason, affected.degradedReason())
			other.observe(nil, now.Add(time.Hour))
			assert.Equal(t, tt.reason, affected.degradedReason(), "another client and elapsed time cannot confirm recovery")
			affected.observe(tt.err, now.Add(30*time.Second))
			affected.observe(nil, now.Add(59*time.Second))
			assert.Equal(t, tt.reason, affected.degradedReason(), "a new failure restarts the quiet window")
			affected.observe(redis.Nil, now.Add(60*time.Second))
			assert.Empty(t, affected.degradedReason(), "a valid missing-key response proves a successful Redis operation")
			assert.Empty(t, affected.degradedReason(), "an idle recovered client must not become degraded again")
		})
	}
}

func TestRedisCommandHealthDoesNotRecoverDuringOtherFailures(t *testing.T) {
	var health redisCommandHealth
	now := time.Unix(100, 0)
	health.observe(context.DeadlineExceeded, now)
	health.observe(errors.New("connection refused"), now.Add(time.Minute))
	health.observe(nil, now.Add(61*time.Second))
	assert.Equal(t, RedisClientPoolDegradedReasonContextDeadline, health.degradedReason())
	health.observe(nil, now.Add(90*time.Second))
	assert.Empty(t, health.degradedReason())
}

func TestRedisMonitorTransactionConflictDoesNotExtendTimeout(t *testing.T) {
	server := miniredis.RunT(t)
	for _, tt := range []struct {
		role         RedisClientRole
		afterSuccess string
	}{
		{RedisClientRoleMonitorConsumer, ""},
		{RedisClientRoleMonitorRead, ""},
		{RedisClientRoleUser, RedisClientPoolDegradedReasonContextDeadline},
		{RedisClientRoleMonitorWrite, RedisClientPoolDegradedReasonContextDeadline},
	} {
		t.Run(string(tt.role), func(t *testing.T) {
			metrics := &redisClientCommandMetrics{role: tt.role}
			client := newRedisClientWithMetrics(&redis.Options{Addr: server.Addr()}, metrics)
			t.Cleanup(func() { assert.NoError(t, client.Close()) })
			ctx := t.Context()
			err := client.Watch(ctx, func(tx *redis.Tx) error {
				require.NoError(t, server.Set("watched", "concurrent write"))
				metrics.health.observe(context.DeadlineExceeded, time.Now().Add(-126*time.Second))
				_, err := tx.TxPipelined(ctx, func(pipe redis.Pipeliner) error {
					pipe.Set(ctx, "watched", "stale value", 0)
					return nil
				})
				assert.Equal(t, RedisClientPoolDegradedReasonContextDeadline, metrics.health.degradedReason(), "an aborted transaction cannot confirm recovery")
				return err
			}, "watched")
			require.ErrorIs(t, err, redis.TxFailedErr)
			require.NoError(t, client.Ping(ctx).Err())
			stats := redisClientPoolStats(tt.role, client, 4, metrics)
			assert.Equal(t, tt.afterSuccess, stats.DegradedReason)
			assert.Positive(t, stats.CommandErrorCount)
		})
	}
}

func TestRedisPoolRecoveryPreservesCumulativeCounters(t *testing.T) {
	server := miniredis.RunT(t)
	metrics := &redisClientCommandMetrics{}
	client := newRedisClientWithMetrics(&redis.Options{Addr: server.Addr()}, metrics)
	t.Cleanup(func() { _ = client.Close() })
	metrics.recordError(context.DeadlineExceeded)
	metrics.recordError(errors.New("redis: connection pool timeout"))
	failed := redisClientPoolStats(RedisClientRoleMonitorWrite, client, 4, metrics)
	require.Equal(t, RedisClientPoolDegradedReasonPoolTimeout, failed.DegradedReason)
	metrics.health.observe(nil, time.Now().Add(time.Minute))
	recovered := redisClientPoolStats(RedisClientRoleMonitorWrite, client, 4, metrics)
	assert.Empty(t, recovered.DegradedReason)
	assert.Equal(t, uint64(1), recovered.ContextDeadlineCount)
	assert.Equal(t, uint64(1), recovered.PoolTimeoutCount)
	assert.Equal(t, failed.CommandErrorCount, recovered.CommandErrorCount)
}

func TestRedisCommandHealthExistingGroupDoesNotExtendFailure(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { assert.NoError(t, client.Close()) })
	ctx := context.Background()
	require.NoError(t, client.XGroupCreateMkStream(ctx, "events", "consumer", "0").Err())
	busyGroup := client.XGroupCreateMkStream(ctx, "events", "consumer", "0").Err()
	require.ErrorContains(t, busyGroup, "BUSYGROUP ")
	permissionDenied := client.Eval(ctx, "return redis.error_reply('NOPERM command is not allowed')", nil).Err()
	require.ErrorContains(t, permissionDenied, "NOPERM ")
	for _, tt := range []struct {
		name           string
		reply          error
		delaysRecovery bool
	}{
		{name: "existing group", reply: busyGroup},
		{name: "wrapped existing group", reply: fmt.Errorf("create consumer group: %w", busyGroup)},
		{name: "permission denied", reply: permissionDenied, delaysRecovery: true},
		{name: "transport error mentioning group", reply: errors.New("BUSYGROUP connection closed"), delaysRecovery: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			now := time.Unix(100, 0)
			var health redisCommandHealth
			health.observe(context.DeadlineExceeded, now)
			health.observe(tt.reply, now.Add(29*time.Second))
			health.observe(nil, now.Add(29*time.Second))
			assert.Equal(t, RedisClientPoolDegradedReasonContextDeadline, health.degradedReason(), "successful operations must still wait for the quiet window")
			health.observe(tt.reply, now.Add(30*time.Second))
			assert.Equal(t, RedisClientPoolDegradedReasonContextDeadline, health.degradedReason(), "an existing-group response alone must not confirm recovery")
			health.observe(nil, now.Add(30*time.Second))
			if tt.delaysRecovery {
				assert.Equal(t, RedisClientPoolDegradedReasonContextDeadline, health.degradedReason())
			} else {
				assert.Empty(t, health.degradedReason(), "idempotent group creation must not keep an old timeout active")
			}
		})
	}
}

func TestRedisPoolRecoveryWithExistingConsumerGroup(t *testing.T) {
	addr := os.Getenv("TEST_REDIS_HEALTH_ADDR")
	if addr == "" {
		addr = miniredis.RunT(t).Addr()
	}
	ctx := context.Background()
	metrics := &redisClientCommandMetrics{}
	client := newRedisClientWithMetrics(&redis.Options{Addr: addr, PoolSize: 4}, metrics)
	t.Cleanup(func() { assert.NoError(t, client.Close()) })
	stream := "redis-health:" + t.Name()
	require.NoError(t, client.XGroupCreateMkStream(ctx, stream, "consumer", "0").Err())
	t.Cleanup(func() { assert.NoError(t, client.Del(ctx, stream).Err()) })
	metrics.recordError(context.DeadlineExceeded)
	// Advance the original failure beyond its quiet window without sleeping.
	metrics.health.observe(context.DeadlineExceeded, time.Unix(100, 0))
	require.ErrorContains(t, client.XGroupCreateMkStream(ctx, stream, "consumer", "0").Err(), "BUSYGROUP ")
	before := redisClientPoolStats(RedisClientRoleMonitorConsumer, client, 4, metrics)
	require.Equal(t, RedisClientPoolDegradedReasonContextDeadline, before.DegradedReason)
	require.NoError(t, client.Ping(ctx).Err())
	after := redisClientPoolStats(RedisClientRoleMonitorConsumer, client, 4, metrics)
	assert.Empty(t, after.DegradedReason)
	assert.Equal(t, uint64(1), after.ContextDeadlineCount, "recovery must preserve the historical timeout count")
	assert.Zero(t, after.PoolTimeoutCount)
	assert.Equal(t, before.CommandErrorCount, after.CommandErrorCount)
	assert.False(t, after.PoolCongested)
}

func TestRedisConsumerDeadlineWindow(t *testing.T) {
	var health redisCommandHealth
	start := time.Unix(100, 0)
	for _, step := range []struct {
		seconds int
		err     error
		active  int64
		burst   bool
	}{
		{0, context.DeadlineExceeded, 0, false},
		{20, context.DeadlineExceeded, 20, false},
		{50, redis.Nil, 0, false},
		{61, context.DeadlineExceeded, 0, false}, // The first timeout has expired.
		{80, context.DeadlineExceeded, 19, true}, // Three in 60s, across a quiet interval.
		{105, nil, 44, true},
		{110, nil, 0, false},
		{200, context.DeadlineExceeded, 0, false},
		{319, errors.New("connection refused"), 119, false},
		{320, context.DeadlineExceeded, 120, false},
		{350, nil, 0, false},
	} {
		now := start.Add(time.Duration(step.seconds) * time.Second)
		health.observe(step.err, now)
		var stats RedisClientPoolStats
		health.applyToPoolStats(&stats, now)
		assert.Equal(t, step.active, stats.ContextDeadlineSeconds, "at %ds", step.seconds)
		assert.Equal(t, step.burst, stats.ContextDeadlineBurst, "at %ds", step.seconds)
	}
}
