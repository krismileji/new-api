package service

import (
	"context"
	"github.com/QuantumNous/new-api/common"
	"github.com/alicebob/miniredis/v2"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"sync"
	"testing"
	"time"
)

type monitorBlockingHook struct {
	command          string
	entered, proceed chan struct{}
	once             sync.Once
}

func (h *monitorBlockingHook) BeforeProcess(ctx context.Context, cmd redis.Cmder) (context.Context, error) {
	if cmd.Name() == h.command {
		h.once.Do(func() { close(h.entered); <-h.proceed })
	}
	return ctx, nil
}
func (h *monitorBlockingHook) AfterProcess(context.Context, redis.Cmder) error { return nil }
func (h *monitorBlockingHook) BeforeProcessPipeline(ctx context.Context, _ []redis.Cmder) (context.Context, error) {
	return ctx, nil
}
func (h *monitorBlockingHook) AfterProcessPipeline(context.Context, []redis.Cmder) error { return nil }

func TestMonitorRuntimeDoesNotWaitForRedisOnRequestPath(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	oldEnabled, oldRead, oldWrite := common.RedisEnabled, common.RDBMonitorRead, common.RDBMonitorWrite
	common.RedisEnabled, common.RDBMonitorRead, common.RDBMonitorWrite = true, client, client
	t.Cleanup(func() {
		common.RedisEnabled, common.RDBMonitorRead, common.RDBMonitorWrite = oldEnabled, oldRead, oldWrite
		require.NoError(t, client.Close())
	})
	config, err := EnableContentCapture(t.Context(), 10, 4, 1, false)
	require.NoError(t, err)
	require.Equal(t, config, CachedContentCaptureConfig())
	hook := &monitorBlockingHook{command: "hgetall", entered: make(chan struct{}), proceed: make(chan struct{})}
	client.AddHook(hook)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); runContentCaptureConfigRefresh(ctx) }()
	<-hook.entered
	// The refresh is blocked in Redis, but request reads and management disable complete.
	assert.True(t, CachedContentCaptureConfig().Enabled)
	require.NoError(t, DisableContentCapture(t.Context()))
	assert.False(t, CachedContentCaptureConfig().Enabled)
	cancel()
	close(hook.proceed)
	<-done
	assert.False(t, CachedContentCaptureConfig().Enabled)

	tokenHook := &monitorBlockingHook{command: "eval", entered: make(chan struct{}), proceed: make(chan struct{})}
	client.AddHook(tokenHook)
	release := TrackTokenConcurrency(t.Context(), 123)
	<-tokenHook.entered
	release()
	release()
	close(tokenHook.proceed)
	require.Eventually(t, func() bool { return len(tokenConcurrencyWorkers) == 0 }, time.Second, time.Millisecond)
	assert.Zero(t, client.Exists(t.Context(), "tokenConcurrency:v1:active:123").Val())
}

func TestTokenConcurrencyOverflowRemainsUnknownUntilRelease(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	oldEnabled, oldRead, oldWrite := common.RedisEnabled, common.RDBMonitorRead, common.RDBMonitorWrite
	common.RedisEnabled, common.RDBMonitorRead, common.RDBMonitorWrite = true, client, client
	oldWorkers := tokenConcurrencyWorkers
	tokenConcurrencyWorkers = make(chan struct{}, 1)
	tokenConcurrencyWorkers <- struct{}{}
	t.Cleanup(func() {
		tokenConcurrencyWorkers = oldWorkers
		common.RedisEnabled, common.RDBMonitorRead, common.RDBMonitorWrite = oldEnabled, oldRead, oldWrite
		require.NoError(t, client.Close())
	})
	release := TrackTokenConcurrency(t.Context(), 123)
	defer release()
	_, err := GetTokenConcurrency(t.Context(), []int{123})
	require.Error(t, err)
	release()
	release()
	counts, err := GetTokenConcurrency(t.Context(), []int{123})
	require.NoError(t, err)
	assert.Zero(t, counts[123])
}

func TestContentCaptureSnapshotExpiresWithoutRedis(t *testing.T) {
	oldEnabled := common.RedisEnabled
	common.RedisEnabled = true
	defer func() { common.RedisEnabled = oldEnabled }()
	contentCaptureCache.Lock()
	oldConfig, oldRefreshed := contentCaptureCache.config, contentCaptureCache.refreshed
	contentCaptureCache.config = ContentCaptureConfig{Enabled: true, ExpiresAt: time.Now().Add(time.Hour).Unix()}
	contentCaptureCache.refreshed = time.Now().Add(-contentCaptureConfigCacheTTL)
	contentCaptureCache.Unlock()
	defer func() {
		contentCaptureCache.Lock()
		contentCaptureCache.config = oldConfig
		contentCaptureCache.refreshed = oldRefreshed
		contentCaptureCache.Unlock()
	}()
	assert.False(t, CachedContentCaptureConfig().Enabled)
	contentCaptureCache.Lock()
	contentCaptureCache.refreshed = time.Now()
	contentCaptureCache.config.ExpiresAt = time.Now().Add(-time.Second).Unix()
	contentCaptureCache.Unlock()
	assert.False(t, CachedContentCaptureConfig().Enabled)
}
