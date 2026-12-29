package service

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func startChannelBalanceOrphanTestAttempt(t *testing.T, f *channelBalanceFixture, id string, amount int64, marker any) {
	t.Helper()
	encoded := ""
	if marker != nil {
		data, err := common.Marshal(marker)
		require.NoError(t, err)
		encoded = string(data)
	}
	_, err := runChannelBalanceOperation(t.Context(), f.config, "start", id, "model", common.GetUUID(), amount, id, "0", encoded)
	require.NoError(t, err)
	f.advance(time.Millisecond)
}

func TestChannelBalanceSyncReclaimsIdleOrphan(t *testing.T) {
	f := newChannelBalanceFixture(t)
	require.NoError(t, f.client.HSet(t.Context(), channelConcurrencyRedisConfigKey, channelConcurrencyRedisLoadedField, 1).Err())
	f.sync(0)
	marker := channelBalanceAttempt{Config: f.config, ConversionFactor: 0.136}
	startChannelBalanceOrphanTestAttempt(t, f, "known", 1456, marker)
	startChannelBalanceOrphanTestAttempt(t, f, "unknown", -1, marker)
	f.advance(6 * time.Hour)
	estimate := f.sync(49.740274)
	assert.True(t, estimate.Complete)
	assert.Zero(t, estimate.InFlightCount)
	assert.Zero(t, estimate.UnknownCount)
	assert.Zero(t, estimate.InFlightConsumption)
	assert.Equal(t, 49.740274, estimate.EstimatedBalance)
	assert.Equal(t, "ok", estimate.Decision)

	// A callback arriving after the fresh baseline must not debit the orphan
	// again or turn an absorbed unknown request back into an active reservation.
	f.operation("finish", "known", "model", 1000, false, 0)
	estimate = f.operation("finish", "unknown", "model", -1, false, 0)
	assert.True(t, estimate.Complete)
	assert.Zero(t, estimate.CompletedConsumption)
	assert.Zero(t, estimate.InFlightCount)
	assert.Equal(t, 49.740274, estimate.EstimatedBalance)
	assert.Nil(t, model.DB)
}

func TestChannelBalanceSyncRecoversAfterReservationExpiry(t *testing.T) {
	for _, tc := range []struct {
		name    string
		overlap bool
	}{
		{name: "overlapping request", overlap: true},
		{name: "expired index with retained balance"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newChannelBalanceFixture(t)
			ctx := t.Context()
			require.NoError(t, f.client.HSet(ctx, channelConcurrencyRedisConfigKey, channelConcurrencyRedisLoadedField, 1).Err())
			require.True(t, f.sync(24).Complete)
			f.operation("start", "lost", "model", 3_000_000, false, 0)

			// Advance both Redis expiry and the clock used by the Lua script.
			beforeExpiry := 48*time.Hour - time.Second
			f.server.FastForward(beforeExpiry)
			f.advance(beforeExpiry)
			leaseKey := channelConcurrencyRedisActivePrefix + fmt.Sprint(f.config.ChannelID)
			if tc.overlap {
				require.NoError(t, f.client.ZAdd(ctx, leaseKey, &redis.Z{Score: float64(f.now.UnixMilli()), Member: "live"}).Err())
				f.operation("start", "live", "model", 2_000_000, false, 0)
			} else {
				// Reading the estimate extends the aggregate lifetime only.
				_, err := GetChannelBalanceEstimate(ctx, f.config)
				require.NoError(t, err)
			}
			f.server.FastForward(2 * time.Second)
			f.advance(2 * time.Second)
			estimate, err := GetChannelBalanceEstimate(ctx, f.config)
			require.NoError(t, err)
			assert.False(t, estimate.Complete, "an expired reservation requires a fresh balance")

			if tc.overlap {
				estimate = f.sync(22)
				assert.False(t, estimate.Complete)
				assert.Equal(t, 5.0, estimate.InFlightConsumption, "expiry cannot release the live or missing reservation")
				f.operation("finish", "live", "model", 1_000_000, false, 0)
				require.NoError(t, f.client.ZRem(ctx, leaseKey, "live").Err())
			}
			require.True(t, ChannelBalanceConfigHasIdleRequestCoverage(ctx, f.config))
			estimate = f.sync(20)
			assert.True(t, estimate.Available)
			assert.True(t, estimate.Complete)
			assert.Zero(t, estimate.InFlightCount)
			assert.Zero(t, estimate.InFlightConsumption)
			assert.Equal(t, 20.0, estimate.EstimatedBalance)
			assert.Equal(t, "ok", estimate.Decision)
		})
	}
}

func TestChannelBalanceRepairRequiresFreshIdleSnapshot(t *testing.T) {
	f := newChannelBalanceFixture(t)
	ctx := t.Context()
	require.NoError(t, f.client.HSet(ctx, channelConcurrencyRedisConfigKey, channelConcurrencyRedisLoadedField, 1).Err())
	require.True(t, f.sync(24).Complete)
	f.operation("start", "lost", "model", 3_000_000, false, 0)
	f.operation("start", "async", "model", -1, false, 0)
	// A stale aggregate and an unrelated, still indexed job share a balance.
	index := f.config.key() + ":active"
	require.NoError(t, f.client.ZRem(ctx, index, "lost").Err())
	estimate := f.sync(23)
	assert.False(t, estimate.Available)
	assert.EqualValues(t, 1, estimate.UnknownCount)

	sync, err := BeginChannelBalanceSync(ctx, f.monitor)
	require.NoError(t, err)
	require.NoError(t, f.client.Del(ctx, index).Err())
	estimate, err = CommitChannelBalanceSync(ctx, sync, 22, true)
	require.NoError(t, err)
	assert.False(t, estimate.Available, "a second loss during the query invalidates this snapshot")
	assert.EqualValues(t, 2, estimate.InFlightCount)

	sync, err = BeginChannelBalanceSync(ctx, f.monitor)
	require.NoError(t, err)
	require.NoError(t, FailChannelBalanceSync(ctx, sync))
	estimate, err = GetChannelBalanceEstimate(ctx, f.config)
	require.NoError(t, err)
	assert.False(t, estimate.Available)
	assert.Equal(t, 3.0, estimate.InFlightConsumption)

	estimate = f.sync(20)
	require.True(t, estimate.Complete)
	assert.Zero(t, estimate.UnknownCount)
	assert.Zero(t, estimate.BudgetCount)
	f.operation("start", "new", "model", 4_000_000, false, 0)
	estimate = f.operation("release", "lost", "model", 0, false, 0)
	assert.EqualValues(t, 1, estimate.InFlightCount, "a late release cannot consume a new reservation")
	assert.Equal(t, 4.0, estimate.InFlightConsumption)
	assert.True(t, estimate.Complete, "releasing an old reservation creates no new debit")
}

func TestChannelBalanceQueryCannotRepairNewCounterDamage(t *testing.T) {
	f := newChannelBalanceFixture(t)
	ctx := t.Context()
	require.NoError(t, f.client.HSet(ctx, channelConcurrencyRedisConfigKey, channelConcurrencyRedisLoadedField, 1).Err())
	f.sync(24)
	f.operation("finish", "before", "model", channelBalanceMaxMicro, false, 0)
	sync, err := BeginChannelBalanceSync(ctx, f.monitor)
	require.NoError(t, err)
	f.operation("finish", "during", "model", 1, false, 0)
	estimate, err := CommitChannelBalanceSync(ctx, sync, 20, true)
	require.NoError(t, err)
	assert.False(t, estimate.Available, "the balance query predates the lost consumption")
	assert.Equal(t, "unknown", estimate.Decision)
	assert.True(t, f.sync(19).Complete)
}

func TestChannelBalanceSyncOrphanRequiresConfirmedSynchronousRequest(t *testing.T) {
	for _, test := range []struct {
		name   string
		marker any
	}{
		{name: "missing recovery marker"},
		{name: "legacy marker lacks completion flag", marker: map[string]any{}},
		{name: "async task or websocket", marker: map[string]any{"CompletionUncertain": true}},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newChannelBalanceFixture(t)
			require.NoError(t, f.client.HSet(t.Context(), channelConcurrencyRedisConfigKey, channelConcurrencyRedisLoadedField, 1).Err())
			f.sync(0)
			startChannelBalanceOrphanTestAttempt(t, f, "pending", -1, test.marker)
			f.advance(6 * time.Hour)
			estimate := f.sync(50)
			assert.False(t, estimate.Complete)
			assert.EqualValues(t, 1, estimate.InFlightCount)
			assert.EqualValues(t, 1, estimate.UnknownCount)
		})
	}
}

func TestChannelBalanceSyncOrphanRequiresIdleAtBothQueryBoundaries(t *testing.T) {
	for _, boundary := range []string{"start", "end", "uninitialized", "query_gap"} {
		t.Run(boundary, func(t *testing.T) {
			f := newChannelBalanceFixture(t)
			if boundary != "uninitialized" {
				require.NoError(t, f.client.HSet(t.Context(), channelConcurrencyRedisConfigKey, channelConcurrencyRedisLoadedField, 1).Err())
			}
			f.sync(0)
			startChannelBalanceOrphanTestAttempt(t, f, "pending", -1, channelBalanceAttempt{Config: f.config})
			f.advance(6 * time.Hour)
			leaseKey := channelConcurrencyRedisActivePrefix + fmt.Sprint(f.config.ChannelID)
			if boundary == "start" {
				require.NoError(t, f.client.ZAdd(t.Context(), leaseKey, &redis.Z{Score: float64(f.now.UnixMilli()), Member: "live"}).Err())
			}
			sync, err := BeginChannelBalanceSync(t.Context(), f.monitor)
			require.NoError(t, err)
			if boundary == "start" {
				require.NoError(t, f.client.Del(t.Context(), leaseKey).Err())
			}
			if boundary == "end" {
				require.NoError(t, f.client.ZAdd(t.Context(), leaseKey, &redis.Z{Score: float64(f.now.UnixMilli()), Member: "live"}).Err())
			}
			if boundary == "query_gap" {
				f.operation("gap", "", "", 0, false, 0)
			}
			f.advance(time.Millisecond)
			estimate, err := CommitChannelBalanceSync(t.Context(), sync, 50, true)
			require.NoError(t, err)
			assert.False(t, estimate.Complete)
			assert.EqualValues(t, 1, estimate.InFlightCount)
			assert.EqualValues(t, 1, estimate.UnknownCount)
		})
	}
}

func TestChannelBalanceProbeLeasePreventsOrphanRecovery(t *testing.T) {
	f := newChannelBalanceFixture(t)
	require.NoError(t, f.client.HSet(t.Context(), channelConcurrencyRedisConfigKey, channelConcurrencyRedisLoadedField, 1).Err())
	f.sync(0)
	startChannelBalanceOrphanTestAttempt(t, f, "pending", -1, channelBalanceAttempt{Config: f.config})
	f.advance(6 * time.Hour)
	lease, err := AcquireChannelBalanceProbeLease(t.Context(), f.config.ChannelID)
	require.NoError(t, err)
	require.NotNil(t, lease)
	t.Cleanup(lease.Release)
	assert.False(t, ChannelBalanceHasIdleRequestCoverage(t.Context(), f.config.ChannelID))
	estimate := f.sync(50)
	assert.False(t, estimate.Complete)
	assert.EqualValues(t, 1, estimate.UnknownCount)
	lease.Release()
	assert.True(t, ChannelBalanceHasIdleRequestCoverage(t.Context(), f.config.ChannelID))
	estimate = f.sync(50)
	assert.True(t, estimate.Complete)
	assert.Zero(t, estimate.InFlightCount)
}

func TestChannelBalanceSyncOrphanRequiresSuccessfulCurrentQuery(t *testing.T) {
	f := newChannelBalanceFixture(t)
	require.NoError(t, f.client.HSet(t.Context(), channelConcurrencyRedisConfigKey, channelConcurrencyRedisLoadedField, 1).Err())
	f.sync(0)
	startChannelBalanceOrphanTestAttempt(t, f, "pending", -1, channelBalanceAttempt{Config: f.config})
	f.advance(6 * time.Hour)
	failed, err := BeginChannelBalanceSync(t.Context(), f.monitor)
	require.NoError(t, err)
	require.NoError(t, FailChannelBalanceSync(t.Context(), failed))
	estimate, err := GetChannelBalanceEstimate(t.Context(), f.config)
	require.NoError(t, err)
	assert.EqualValues(t, 1, estimate.UnknownCount)
	older, err := BeginChannelBalanceSync(t.Context(), f.monitor)
	require.NoError(t, err)
	current, err := BeginChannelBalanceSync(t.Context(), f.monitor)
	require.NoError(t, err)
	_, err = CommitChannelBalanceSync(t.Context(), older, 50, true)
	require.ErrorIs(t, err, model.ErrChannelRatioMonitorConfigChanged)
	// A call started during the query must remain, even if a caller supplies
	// complete coverage and the business lease has not yet become visible.
	f.advance(time.Millisecond)
	startChannelBalanceOrphanTestAttempt(t, f, "query-window", -1, channelBalanceAttempt{Config: f.config})
	estimate, err = CommitChannelBalanceSync(t.Context(), current, 50, true)
	require.NoError(t, err)
	assert.False(t, estimate.Complete)
	assert.EqualValues(t, 1, estimate.InFlightCount)
	assert.EqualValues(t, 1, estimate.UnknownCount)
}

func TestChannelBalanceRealRedisReclaimsIdleOrphan(t *testing.T) {
	address := os.Getenv("TEST_CHANNEL_BALANCE_REDIS_ADDR")
	if address == "" {
		t.Skip("设置 TEST_CHANNEL_BALANCE_REDIS_ADDR 验证真实 Redis 残留占用回收")
	}
	require.True(t, strings.HasPrefix(address, "127.0.0.1:"), "use a dedicated loopback test Redis")
	client := redis.NewClient(&redis.Options{Addr: address})
	require.NoError(t, client.Ping(t.Context()).Err())
	oldWrite, oldRead, oldEnabled := common.RDBMonitorWrite, common.RDBMonitorRead, common.RedisEnabled
	common.RDBMonitorWrite, common.RDBMonitorRead, common.RedisEnabled = client, client, true
	t.Cleanup(func() {
		common.RDBMonitorWrite, common.RDBMonitorRead, common.RedisEnabled = oldWrite, oldRead, oldEnabled
		assert.NoError(t, client.Close())
	})
	require.NoError(t, client.HSet(t.Context(), channelConcurrencyRedisConfigKey, channelConcurrencyRedisLoadedField, 1).Err())
	monitor := model.ChannelRatioMonitor{ChannelId: 4103, UpstreamType: "orphan-test-" + common.GetUUID(), UpstreamRevision: 28,
		BalanceWarningThreshold: common.GetPointer(5.0), BalanceAutoDisableThreshold: common.GetPointer(1.0)}
	config := ChannelBalanceConfigForMonitor(monitor)
	sync, err := BeginChannelBalanceSync(t.Context(), monitor)
	require.NoError(t, err)
	_, err = CommitChannelBalanceSync(t.Context(), sync, 0, true)
	require.NoError(t, err)
	encoded, err := common.Marshal(channelBalanceAttempt{Config: config, ConversionFactor: 0.136})
	require.NoError(t, err)
	for _, item := range []struct {
		id     string
		amount int64
	}{{"known", 1456}, {"unknown", -1}} {
		_, err = runChannelBalanceOperation(t.Context(), config, "start", item.id, "model", common.GetUUID(), item.amount, item.id, "0", string(encoded))
		require.NoError(t, err)
		// Reproduce pre-query entries without a wall-clock sleep.
		now, err := client.Time(t.Context()).Result()
		require.NoError(t, err)
		require.NoError(t, client.ZAdd(t.Context(), config.key()+":active", &redis.Z{Score: float64(now.Add(-6 * time.Hour).UnixMilli()), Member: item.id}).Err())
	}
	sync, err = BeginChannelBalanceSync(t.Context(), monitor)
	require.NoError(t, err)
	estimate, err := CommitChannelBalanceSync(t.Context(), sync, 49.740274, true)
	require.NoError(t, err)
	assert.True(t, estimate.Complete)
	assert.Zero(t, estimate.InFlightCount)
	assert.Zero(t, estimate.UnknownCount)
	assert.Equal(t, 49.740274, estimate.EstimatedBalance)
	_, err = runChannelBalanceOperation(t.Context(), config, "finish", "known", "model", common.GetUUID(), 1000, "known", "0", 0)
	require.NoError(t, err)
	estimate, err = GetChannelBalanceEstimate(t.Context(), config)
	require.NoError(t, err)
	assert.Zero(t, estimate.CompletedConsumption)
	assert.Equal(t, 49.740274, estimate.EstimatedBalance)

	// Older releases could leave counters behind after the last indexed
	// request finished. A failed refresh or an active probe must not heal them.
	require.NoError(t, client.HSet(t.Context(), config.key()+":state",
		"damaged", 1, "coverage", 0, "active", 1, "average_active", 1, "inflight", 3_000_000).Err())
	lease, err := AcquireChannelBalanceProbeLease(t.Context(), monitor.ChannelId)
	require.NoError(t, err)
	require.NotNil(t, lease)
	t.Cleanup(lease.Release)
	sync, err = BeginChannelBalanceSync(t.Context(), monitor)
	require.NoError(t, err)
	lease.Release()
	estimate, err = CommitChannelBalanceSync(t.Context(), sync, 22, true)
	require.NoError(t, err)
	assert.False(t, estimate.Available)
	assert.Equal(t, 3.0, estimate.InFlightConsumption)
	sync, err = BeginChannelBalanceSync(t.Context(), monitor)
	require.NoError(t, err)
	estimate, err = CommitChannelBalanceSync(t.Context(), sync, 20, true)
	require.NoError(t, err)
	assert.True(t, estimate.Complete)
	assert.Zero(t, estimate.AverageCount)
	assert.Equal(t, 20.0, estimate.EstimatedBalance)
}
