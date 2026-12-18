package service

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/alicebob/miniredis/v2"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type channelMonitorRedisRouteHealthPipelineCountingHook struct {
	mu            sync.Mutex
	pipelineCalls int
	commandCount  int
	afterRead     func()
	afterMetadata func()
}

func (*channelMonitorRedisRouteHealthPipelineCountingHook) BeforeProcess(
	ctx context.Context,
	_ redis.Cmder,
) (context.Context, error) {
	return ctx, nil
}

func (hook *channelMonitorRedisRouteHealthPipelineCountingHook) AfterProcess(_ context.Context, cmd redis.Cmder) error {
	if action := hook.afterMetadata; action != nil && cmd.Name() == "hgetall" {
		hook.afterMetadata = nil
		action()
	}
	return nil
}

func (hook *channelMonitorRedisRouteHealthPipelineCountingHook) BeforeProcessPipeline(
	ctx context.Context,
	commands []redis.Cmder,
) (context.Context, error) {
	hook.mu.Lock()
	hook.pipelineCalls++
	hook.commandCount += len(commands)
	hook.mu.Unlock()
	return ctx, nil
}

func (hook *channelMonitorRedisRouteHealthPipelineCountingHook) AfterProcessPipeline(
	context.Context,
	[]redis.Cmder,
) error {
	if action := hook.afterRead; action != nil {
		hook.afterRead = nil
		action()
	}
	return nil
}

func useChannelMonitorRedisRouteHealthTestProjection(
	t *testing.T,
) (*miniredis.Miniredis, *ChannelMonitorRedisRouteHealthProjection) {
	t.Helper()
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	projection, err := NewChannelMonitorRedisRouteHealthProjectionForClient(client)
	require.NoError(t, err)
	projection.settingsFn = func() model.ChannelMonitorSmartScheduleRealtimeSettings {
		return model.ChannelMonitorSmartScheduleRealtimeSettings{
			RetentionMinutes: 60,
			SampleLimit:      1000,
		}
	}
	return server, projection
}

func newChannelMonitorRedisRouteHealthTestEvent(
	eventID string,
	channelID int,
	modelName string,
	at int64,
	sequence uint64,
) model.ChannelMonitorEvent {
	return model.ChannelMonitorEvent{
		EventId:            eventID,
		EventSequence:      sequence,
		SchemaVersion:      model.ChannelMonitorEventSchemaVersion,
		OccurredAt:         at,
		CreatedAt:          at + 1,
		ChannelId:          channelID,
		ModelName:          modelName,
		Source:             model.ChannelMonitorEventSourceBusiness,
		Outcome:            model.ChannelMonitorEventOutcomeSuccess,
		CostStatus:         model.ChannelMonitorEventCostNone,
		RequestDispatched:  true,
		SchedulingEligible: true,
	}
}

func TestChannelMonitorRedisRouteHealthWindowOrdersDeduplicatesAndTrims(t *testing.T) {
	server, projection := useChannelMonitorRedisRouteHealthTestProjection(t)
	now := time.Unix(1_750_000_000, 0)
	server.SetTime(now)
	old := newChannelMonitorRedisRouteHealthTestEvent("old", 7, "model-a", now.Add(-time.Hour-time.Second).Unix(), 1)
	latest := newChannelMonitorRedisRouteHealthTestEvent("latest", 7, "model-a", now.Add(-10*time.Second).Unix(), 3)
	middle := newChannelMonitorRedisRouteHealthTestEvent("middle", 7, "model-a", now.Add(-20*time.Second).Unix(), 2)
	middle.RequestId = "request-raw-field"
	middle.IsStream = true
	middle.TextGeneration = true
	inputTokens := int64(32000)
	middle.ReliableInputTokens = &inputTokens
	middle.OtherJson = `{"raw":"field"}`
	require.NoError(t, projection.HandleChannelMonitorEvents(context.Background(), []model.ChannelMonitorEvent{latest, old, middle, middle}))

	window, available, err := projection.GetRouteHealthWindow(context.Background(), 7, "model-a")
	require.NoError(t, err)
	require.True(t, available)
	require.Len(t, window.Samples, 2)
	assert.Equal(t, []string{"middle", "latest"}, []string{window.Samples[0].EventID, window.Samples[1].EventID})
	assert.True(t, window.Samples[0].IsStream)
	assert.True(t, window.Samples[0].TextGeneration)
	require.NotNil(t, window.Samples[0].ReliableInputTokens)
	assert.Equal(t, int64(32000), *window.Samples[0].ReliableInputTokens)
	assert.Equal(t, int64(2), window.Snapshot.EventCount)
	assert.Equal(t, uint64(3), window.Snapshot.EventWatermark)
	assert.Equal(t, now.Add(-20*time.Second).Unix(), window.Snapshot.WindowStart)
	assert.Equal(t, now.Add(-10*time.Second).Unix(), window.Snapshot.WindowEnd)
	assert.Equal(t, 60, window.Snapshot.RetentionMinutes)
	assert.Equal(t, 1000, window.Snapshot.SampleLimit)
	rawSamples, err := projection.client.ZRange(context.Background(), ChannelMonitorRedisRouteHealthWindowKey(7, "model-a"), 0, -1).Result()
	require.NoError(t, err)
	assert.Len(t, rawSamples, 2)
	assert.False(t, strings.Contains(strings.Join(rawSamples, ""), "request-raw-field"))
	assert.False(t, strings.Contains(strings.Join(rawSamples, ""), `raw\":\"field`))
}

func TestChannelMonitorRedisRouteHealthAttributesModifiersToSelectedPool(t *testing.T) {
	server, projection := useChannelMonitorRedisRouteHealthTestProjection(t)
	now := time.Unix(1_750_000_000, 0)
	server.SetTime(now)
	const base = "qwen3-max"
	const requested = "qwen3-max@thinking:on@temperature:0.2"
	ctx := context.Background()
	events := []model.ChannelMonitorEvent{
		newChannelMonitorRedisRouteHealthTestEvent("fallback", 7, requested, now.Unix(), 1),
		newChannelMonitorRedisRouteHealthTestEvent("exact", 7, requested, now.Unix(), 2),
		newChannelMonitorRedisRouteHealthTestEvent("legacy", 7, requested, now.Unix(), 3),
		newChannelMonitorRedisRouteHealthTestEvent("probe", 7, requested, now.Unix(), 4),
		newChannelMonitorRedisRouteHealthTestEvent("pinned", 7, requested, now.Unix(), 5),
	}
	events[0].Routing = &model.ChannelRoutingDecision{Source: "smart_schedule", Model: base, ChannelID: 7}
	events[1].Routing = &model.ChannelRoutingDecision{Source: "retry", Model: requested, ChannelID: 7}
	events[3].Source = model.ChannelMonitorEventSourceSmartProbe
	events[4].Routing = &model.ChannelRoutingDecision{Source: "specific_channel", Model: requested, ChannelID: 7}
	require.NoError(t, projection.HandleChannelMonitorEvents(ctx, events))

	for pool, expected := range map[string][]string{
		base:      {"fallback", "legacy", "pinned"},
		requested: {"exact", "probe"},
	} {
		window, available, err := projection.GetRouteHealthWindow(ctx, 7, pool)
		require.NoError(t, err)
		require.True(t, available, pool)
		ids := make([]string, 0, len(window.Samples))
		for _, sample := range window.Samples {
			ids = append(ids, sample.EventID)
			assert.Equal(t, requested, sample.RequestModel)
		}
		assert.ElementsMatch(t, expected, ids, pool)
	}
	assert.Equal(t, requested, events[0].ModelName)
}

func TestChannelMonitorRedisRouteHealthWindowsReadsNormalizedRoutesInOnePipeline(t *testing.T) {
	server, projection := useChannelMonitorRedisRouteHealthTestProjection(t)
	now := time.Unix(1_750_000_000, 0)
	server.SetTime(now)
	requires := require.New(t)
	requires.NoError(projection.HandleChannelMonitorEvents(context.Background(), []model.ChannelMonitorEvent{
		newChannelMonitorRedisRouteHealthTestEvent("route-a", 7, "model-a", now.Add(-time.Second).Unix(), 1),
		newChannelMonitorRedisRouteHealthTestEvent("route-b", 8, "model-b", now.Unix(), 2),
	}))
	hook := &channelMonitorRedisRouteHealthPipelineCountingHook{}
	projection.client.AddHook(hook)

	batch, err := projection.GetRouteHealthWindows(context.Background(), []ChannelMonitorRedisRouteHealthRouteKey{
		{ChannelID: 7, ModelName: " model-a "},
		{ChannelID: 7, ModelName: "model-a"},
		{ChannelID: 8, ModelName: "model-b"},
	})
	requires.NoError(err)
	requires.Len(batch.Windows, 2)
	keyA, valid := NewChannelMonitorRedisRouteHealthRouteKey(7, "model-a")
	requires.True(valid)
	keyB, valid := NewChannelMonitorRedisRouteHealthRouteKey(8, "model-b")
	requires.True(valid)
	requires.Equal("route-a", batch.Windows[keyA].Samples[0].EventID)
	requires.Equal("route-b", batch.Windows[keyB].Samples[0].EventID)
	assert.Equal(t, now.Unix(), batch.CoverageStart)
	assert.Equal(t, now.Add(-time.Hour).Unix(), batch.RetentionStart)
	assert.Equal(t, now.Unix(), batch.ProjectionStartedAt)
	hook.mu.Lock()
	assert.Equal(t, 1, hook.pipelineCalls)
	assert.Equal(t, 7, hook.commandCount)
	hook.mu.Unlock()
}

func TestChannelMonitorRedisRouteHealthWindowsEmptyInputDoesNotRequireRedis(t *testing.T) {
	var projection *ChannelMonitorRedisRouteHealthProjection
	batch, err := projection.GetRouteHealthWindows(context.Background(), nil)
	require.NoError(t, err)
	assert.Empty(t, batch.Windows)
}

func TestChannelMonitorRedisRouteHealthRefreshKeepsConcurrentSample(t *testing.T) {
	for _, initial := range []string{"empty", "expired"} {
		t.Run(initial, func(t *testing.T) {
			server, projection := useChannelMonitorRedisRouteHealthTestProjection(t)
			now := time.Unix(1_750_000_000, 0)
			ctx := t.Context()
			server.SetTime(now.Add(-10 * time.Minute))
			if initial == "expired" {
				old := newChannelMonitorRedisRouteHealthTestEvent("old", 7, "model-a", now.Add(-10*time.Minute).Unix(), 1)
				require.NoError(t, projection.HandleChannelMonitorEvents(ctx, []model.ChannelMonitorEvent{old}))
			}
			server.SetTime(now)
			projection.settingsFn = func() model.ChannelMonitorSmartScheduleRealtimeSettings {
				return model.ChannelMonitorSmartScheduleRealtimeSettings{RetentionMinutes: 5, SampleLimit: 1000}
			}
			// Insert after the reader has fetched its snapshot but before it prunes stale data.
			projection.client.AddHook(&channelMonitorRedisRouteHealthPipelineCountingHook{afterRead: func() {
				fresh := newChannelMonitorRedisRouteHealthTestEvent("fresh", 7, "model-a", now.Unix(), 2)
				require.NoError(t, projection.HandleChannelMonitorEvents(ctx, []model.ChannelMonitorEvent{fresh}))
			}})
			_, available, err := projection.GetRouteHealthWindow(ctx, 7, "model-a")
			require.NoError(t, err)
			assert.False(t, available)
			windows, err := projection.ListRouteHealthWindows(ctx)
			require.NoError(t, err)
			require.Len(t, windows, 1)
			require.Len(t, windows[0].Samples, 1)
			assert.Equal(t, "fresh", windows[0].Samples[0].EventID)
		})
	}
}

func TestChannelMonitorRedisRouteHealthBudgetsCountDistinctActiveData(t *testing.T) {
	server, projection := useChannelMonitorRedisRouteHealthTestProjection(t)
	now := time.Unix(1_750_000_000, 0)
	server.SetTime(now)
	ctx := t.Context()
	require.NoError(t, projection.HandleChannelMonitorEvents(ctx, []model.ChannelMonitorEvent{
		newChannelMonitorRedisRouteHealthTestEvent("expired", 7, "model-a", now.Add(-59*time.Minute).Unix(), 1),
		newChannelMonitorRedisRouteHealthTestEvent("active", 7, "model-a", now.Unix(), 2),
	}))
	limits := projection.batchLimitsFn()
	limits.maxRoutes, limits.maxSamples = 1, 1
	projection.batchLimitsFn = func() channelMonitorRedisRouteHealthBatchLimits { return limits }
	server.SetTime(now.Add(2 * time.Minute))
	key := ChannelMonitorRedisRouteHealthRouteKey{ChannelID: 7, ModelName: "model-a"}
	for _, targets := range [][]ChannelMonitorRedisRouteHealthRouteKey{
		{key}, {key, {ChannelID: 7, ModelName: " model-a "}},
	} {
		batch, err := projection.GetRouteHealthWindows(ctx, targets)
		if assert.NoError(t, err) {
			require.Len(t, batch.Windows[key].Samples, 1)
			assert.Equal(t, "active", batch.Windows[key].Samples[0].EventID)
		}
	}
	_, err := projection.GetRouteHealthWindows(ctx, []ChannelMonitorRedisRouteHealthRouteKey{key, {ChannelID: 8, ModelName: "model-a"}})
	require.ErrorContains(t, err, "路由数超过上限 1")
}

func TestChannelMonitorRedisRouteHealthWindowsPreservesUnavailableError(t *testing.T) {
	var projection *ChannelMonitorRedisRouteHealthProjection
	key, valid := NewChannelMonitorRedisRouteHealthRouteKey(7, "model-a")
	require.True(t, valid)

	_, err := projection.GetRouteHealthWindows(
		context.Background(), []ChannelMonitorRedisRouteHealthRouteKey{key},
	)
	require.ErrorIs(t, err, ErrChannelMonitorRedisRouteHealthUnavailable)
}

func TestChannelMonitorRedisRouteHealthWindowsRejectsTotalSampleBudget(t *testing.T) {
	server, projection := useChannelMonitorRedisRouteHealthTestProjection(t)
	now := time.Unix(1_750_000_000, 0)
	server.SetTime(now)
	require.NoError(t, projection.HandleChannelMonitorEvents(context.Background(), []model.ChannelMonitorEvent{
		newChannelMonitorRedisRouteHealthTestEvent("route-a", 7, "model-a", now.Add(-time.Second).Unix(), 1),
		newChannelMonitorRedisRouteHealthTestEvent("route-b", 8, "model-b", now.Unix(), 2),
	}))
	projection.batchLimitsFn = func() channelMonitorRedisRouteHealthBatchLimits {
		return channelMonitorRedisRouteHealthBatchLimits{
			maxRoutes:       10,
			maxSamples:      1,
			maxPayloadBytes: channelMonitorRedisRouteHealthMaxBatchPayloadBytes,
			maxMetaFields:   channelMonitorRedisRouteHealthMaxMetaFields,
		}
	}
	keyA, valid := NewChannelMonitorRedisRouteHealthRouteKey(7, "model-a")
	require.True(t, valid)
	keyB, valid := NewChannelMonitorRedisRouteHealthRouteKey(8, "model-b")
	require.True(t, valid)

	_, err := projection.GetRouteHealthWindows(context.Background(), []ChannelMonitorRedisRouteHealthRouteKey{keyA, keyB})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "样本数超过上限 1")
}

func TestChannelMonitorRedisRouteHealthWindowUsesConfiguredSampleLimitAndReportsTruncation(t *testing.T) {
	server, projection := useChannelMonitorRedisRouteHealthTestProjection(t)
	now := time.Unix(1_750_000_000, 0)
	server.SetTime(now)
	projection.settingsFn = func() model.ChannelMonitorSmartScheduleRealtimeSettings {
		return model.ChannelMonitorSmartScheduleRealtimeSettings{RetentionMinutes: 60, SampleLimit: 3}
	}
	require.NoError(t, projection.client.Set(
		context.Background(),
		channelMonitorRedisRouteHealthStartedAtKey,
		now.Add(-time.Hour).Unix(),
		0,
	).Err())
	events := make([]model.ChannelMonitorEvent, 0, 5)
	for index := 0; index < 5; index++ {
		events = append(events, newChannelMonitorRedisRouteHealthTestEvent(
			fmt.Sprintf("event-%02d", index), 7, "model-a", now.Add(time.Duration(index-5)*time.Second).Unix(), uint64(index+1),
		))
	}
	require.NoError(t, projection.HandleChannelMonitorEvents(context.Background(), events))

	window, available, err := projection.GetRouteHealthWindow(context.Background(), 7, "model-a")
	require.NoError(t, err)
	require.True(t, available)
	require.Len(t, window.Samples, 3)
	assert.Equal(t, "event-02", window.Samples[0].EventID)
	assert.Equal(t, "event-04", window.Samples[2].EventID)
	assert.True(t, window.Snapshot.SampleLimitTruncated)
	assert.Equal(t, events[1].OccurredAt, window.Snapshot.SampleLimitCutoffAt)
	assert.Equal(t, events[1].OccurredAt+1, window.Snapshot.CoverageStart)
}

func TestChannelMonitorRedisRouteHealthWindowUsesConfiguredRetention(t *testing.T) {
	server, projection := useChannelMonitorRedisRouteHealthTestProjection(t)
	now := time.Unix(1_750_000_000, 0)
	server.SetTime(now)
	projection.settingsFn = func() model.ChannelMonitorSmartScheduleRealtimeSettings {
		return model.ChannelMonitorSmartScheduleRealtimeSettings{RetentionMinutes: 120, SampleLimit: 1000}
	}
	require.NoError(t, projection.client.Set(
		context.Background(),
		channelMonitorRedisRouteHealthStartedAtKey,
		now.Add(-2*time.Hour).Unix(),
		0,
	).Err())
	event := newChannelMonitorRedisRouteHealthTestEvent("retained", 7, "model-a", now.Add(-90*time.Minute).Unix(), 1)
	require.NoError(t, projection.HandleChannelMonitorEvents(context.Background(), []model.ChannelMonitorEvent{event}))

	window, available, err := projection.GetRouteHealthWindow(context.Background(), 7, "model-a")
	require.NoError(t, err)
	require.True(t, available)
	require.Len(t, window.Samples, 1)
	assert.Equal(t, "retained", window.Samples[0].EventID)
	assert.Equal(t, now.Add(-2*time.Hour).Unix(), window.Snapshot.CoverageStart)
	assert.Equal(t, 120, window.Snapshot.RetentionMinutes)
}

func TestChannelMonitorRedisRouteHealthWindowMarksRetentionIncreaseAsIncomplete(t *testing.T) {
	server, projection := useChannelMonitorRedisRouteHealthTestProjection(t)
	now := time.Unix(1_750_000_000, 0)
	server.SetTime(now)
	settings := model.ChannelMonitorSmartScheduleRealtimeSettings{RetentionMinutes: 60, SampleLimit: 1000}
	projection.settingsFn = func() model.ChannelMonitorSmartScheduleRealtimeSettings { return settings }
	require.NoError(t, projection.client.Set(
		context.Background(),
		channelMonitorRedisRouteHealthStartedAtKey,
		now.Add(-2*time.Hour).Unix(),
		0,
	).Err())
	event := newChannelMonitorRedisRouteHealthTestEvent("current", 7, "model-a", now.Add(-30*time.Minute).Unix(), 1)
	require.NoError(t, projection.HandleChannelMonitorEvents(context.Background(), []model.ChannelMonitorEvent{event}))
	settings.RetentionMinutes = 120

	window, available, err := projection.GetRouteHealthWindow(context.Background(), 7, "model-a")
	require.NoError(t, err)
	require.True(t, available)
	assert.Equal(t, now.Add(-time.Hour).Unix(), window.Snapshot.CoverageStart)
	assert.Equal(t, 120, window.Snapshot.RetentionMinutes)
	server.FastForward(61 * time.Minute)
	server.SetTime(now.Add(61 * time.Minute))
	windows, err := projection.ListRouteHealthWindows(t.Context())
	require.NoError(t, err)
	require.Len(t, windows, 1)
	assert.Equal(t, "current", windows[0].Samples[0].EventID)
}

func TestChannelMonitorRedisRouteHealthProjectionHasNoGlobalRouteLimitAndReadsConsistently(t *testing.T) {
	server, projection := useChannelMonitorRedisRouteHealthTestProjection(t)
	now := time.Unix(1_750_000_000, 0)
	server.SetTime(now)
	events := make([]model.ChannelMonitorEvent, 0, 513)
	for channelID := 1; channelID <= 513; channelID++ {
		events = append(events, newChannelMonitorRedisRouteHealthTestEvent(
			fmt.Sprintf("route-%04d", channelID), channelID, "model-a", now.Unix(), uint64(channelID),
		))
	}
	require.NoError(t, projection.HandleChannelMonitorEvents(context.Background(), events))
	indexSize, err := projection.client.ZCard(context.Background(), ChannelMonitorRedisRouteHealthIndexKey()).Result()
	require.NoError(t, err)
	assert.Equal(t, int64(513), indexSize)
	windows, err := projection.ListRouteHealthWindows(context.Background())
	require.NoError(t, err)
	assert.Len(t, windows, 513)
	secondProjection, err := NewChannelMonitorRedisRouteHealthProjectionForClient(projection.client)
	require.NoError(t, err)
	secondProjection.settingsFn = projection.settingsFn
	first, firstAvailable, err := projection.GetRouteHealthWindow(context.Background(), 513, "model-a")
	require.NoError(t, err)
	second, secondAvailable, err := secondProjection.GetRouteHealthWindow(context.Background(), 513, "model-a")
	require.NoError(t, err)
	assert.True(t, firstAvailable)
	assert.True(t, secondAvailable)
	assert.Equal(t, first, second)
}

func TestChannelMonitorRedisRouteHealthProjectionPrunesExpiredHighCardinalityIndex(t *testing.T) {
	server, projection := useChannelMonitorRedisRouteHealthTestProjection(t)
	now := time.Unix(1_750_000_000, 0)
	server.SetTime(now)
	const expiredRouteCount = 2048
	expiredRoutes := make([]*redis.Z, 0, expiredRouteCount)
	for channelID := 1; channelID <= expiredRouteCount; channelID++ {
		expiredRoutes = append(expiredRoutes, &redis.Z{
			Score:  float64(now.Add(-time.Minute).UnixMilli()),
			Member: ChannelMonitorRedisRouteHealthWindowKey(channelID, "expired-model"),
		})
	}
	require.NoError(t, projection.client.ZAdd(
		context.Background(), ChannelMonitorRedisRouteHealthIndexKey(), expiredRoutes...,
	).Err())
	windows, err := projection.ListRouteHealthWindows(context.Background())
	require.NoError(t, err)
	assert.Empty(t, windows)
	indexSize, err := projection.client.ZCard(context.Background(), ChannelMonitorRedisRouteHealthIndexKey()).Result()
	require.NoError(t, err)
	assert.Zero(t, indexSize)
}

func TestChannelMonitorRedisRouteHealthProjectionRemovesMissingWindowFromActiveIndex(t *testing.T) {
	server, projection := useChannelMonitorRedisRouteHealthTestProjection(t)
	now := time.Unix(1_750_000_000, 0)
	server.SetTime(now)
	missingKey := ChannelMonitorRedisRouteHealthWindowKey(99, "missing-model")
	require.NoError(t, projection.client.ZAdd(
		context.Background(),
		ChannelMonitorRedisRouteHealthIndexKey(),
		&redis.Z{Score: float64(now.Add(time.Hour).UnixMilli()), Member: missingKey},
	).Err())

	windows, err := projection.ListRouteHealthWindows(context.Background())
	require.NoError(t, err)
	assert.Empty(t, windows)
	indexSize, err := projection.client.ZCard(context.Background(), ChannelMonitorRedisRouteHealthIndexKey()).Result()
	require.NoError(t, err)
	assert.Zero(t, indexSize)
}

func TestChannelMonitorRedisRouteHealthProjectionRemovesCorruptRouteFromActiveIndex(t *testing.T) {
	server, projection := useChannelMonitorRedisRouteHealthTestProjection(t)
	now := time.Unix(1_750_000_000, 0)
	server.SetTime(now)
	corruptKey := ChannelMonitorRedisRouteHealthWindowKey(99, "corrupt-model")
	metaKey := channelMonitorRedisRouteHealthMetaKeyFromWindowKey(corruptKey)
	require.NoError(t, projection.client.ZAdd(
		context.Background(),
		corruptKey,
		&redis.Z{Score: float64(now.Unix()), Member: `{}`},
	).Err())
	require.NoError(t, projection.client.HSet(context.Background(), metaKey, map[string]interface{}{
		"channel_id": "invalid",
		"model_name": "corrupt-model",
	}).Err())
	require.NoError(t, projection.client.ZAdd(
		context.Background(),
		ChannelMonitorRedisRouteHealthIndexKey(),
		&redis.Z{Score: float64(now.Add(time.Hour).UnixMilli()), Member: corruptKey},
	).Err())

	windows, err := projection.ListRouteHealthWindows(context.Background())
	require.NoError(t, err)
	assert.Empty(t, windows)
	existingKeys, err := projection.client.Exists(context.Background(), corruptKey, metaKey).Result()
	require.NoError(t, err)
	assert.Zero(t, existingKeys)
	indexSize, err := projection.client.ZCard(context.Background(), ChannelMonitorRedisRouteHealthIndexKey()).Result()
	require.NoError(t, err)
	assert.Zero(t, indexSize)
}

func TestChannelMonitorRedisRouteHealthIndexKeepsRepairedWindow(t *testing.T) {
	server, projection := useChannelMonitorRedisRouteHealthTestProjection(t)
	now := time.Unix(1_750_000_000, 0)
	ctx := t.Context()
	server.SetTime(now)
	key := ChannelMonitorRedisRouteHealthWindowKey(7, "model-a")
	require.NoError(t, projection.client.ZAdd(ctx, ChannelMonitorRedisRouteHealthIndexKey(),
		&redis.Z{Score: float64(now.Add(time.Hour).UnixMilli()), Member: key}).Err())
	projection.client.AddHook(&channelMonitorRedisRouteHealthPipelineCountingHook{afterMetadata: func() {
		event := newChannelMonitorRedisRouteHealthTestEvent("restored", 7, "model-a", now.Unix(), 1)
		require.NoError(t, projection.HandleChannelMonitorEvents(ctx, []model.ChannelMonitorEvent{event}))
	}})
	_, err := projection.ListRouteHealthWindows(ctx)
	require.NoError(t, err)
	windows, err := projection.ListRouteHealthWindows(ctx)
	require.NoError(t, err)
	require.Len(t, windows, 1)
	assert.Equal(t, "restored", windows[0].Samples[0].EventID)
}

func TestChannelMonitorRedisRouteHealthRefreshShrinksSampleLimit(t *testing.T) {
	server, projection := useChannelMonitorRedisRouteHealthTestProjection(t)
	now := time.Unix(1_750_000_000, 0)
	server.SetTime(now)
	ctx := t.Context()
	require.NoError(t, projection.HandleChannelMonitorEvents(ctx, []model.ChannelMonitorEvent{
		newChannelMonitorRedisRouteHealthTestEvent("first", 7, "model-a", now.Unix()-1, 1),
		newChannelMonitorRedisRouteHealthTestEvent("second", 7, "model-a", now.Unix(), 2),
	}))
	projection.settingsFn = func() model.ChannelMonitorSmartScheduleRealtimeSettings {
		return model.ChannelMonitorSmartScheduleRealtimeSettings{RetentionMinutes: 60, SampleLimit: 1}
	}
	for range 2 {
		window, available, err := projection.GetRouteHealthWindow(ctx, 7, "model-a")
		require.NoError(t, err)
		require.True(t, available)
		require.Len(t, window.Samples, 1)
		assert.Equal(t, "second", window.Samples[0].EventID)
		assert.Equal(t, now.Unix()-1, window.Snapshot.SampleLimitCutoffAt)
	}
}

func TestChannelMonitorRedisRouteHealthProjectionConcurrentWritesConverge(t *testing.T) {
	server, projection := useChannelMonitorRedisRouteHealthTestProjection(t)
	now := time.Unix(1_750_000_000, 0)
	server.SetTime(now)
	const eventCount = 32
	errs := make(chan error, eventCount)
	var waitGroup sync.WaitGroup
	for index := 0; index < eventCount; index++ {
		index := index
		waitGroup.Add(1)
		go func() {
			defer waitGroup.Done()
			event := newChannelMonitorRedisRouteHealthTestEvent(
				fmt.Sprintf("concurrent-%02d", index), 7, "model-a", now.Unix()-int64(index), uint64(index+1),
			)
			errs <- projection.HandleChannelMonitorEvents(context.Background(), []model.ChannelMonitorEvent{event})
		}()
	}
	waitGroup.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	window, available, err := projection.GetRouteHealthWindow(context.Background(), 7, "model-a")
	require.NoError(t, err)
	require.True(t, available)
	assert.Len(t, window.Samples, eventCount)
	assert.Equal(t, "concurrent-31", window.Samples[0].EventID)
	assert.Equal(t, "concurrent-00", window.Samples[len(window.Samples)-1].EventID)
}

func TestChannelMonitorRedisRouteHealthProjectionKeepsUnscoredBusinessOutsideHealthCounts(t *testing.T) {
	server, projection := useChannelMonitorRedisRouteHealthTestProjection(t)
	now := time.Unix(1_750_000_000, 0)
	server.SetTime(now)
	event := newChannelMonitorRedisRouteHealthTestEvent("not-eligible", 7, "model-a", now.Unix(), 1)
	event.SchedulingEligible = false
	require.NoError(t, projection.HandleChannelMonitorEvents(context.Background(), []model.ChannelMonitorEvent{event}))
	window, available, err := projection.GetRouteHealthWindow(context.Background(), 7, "model-a")
	require.NoError(t, err)
	require.True(t, available)
	assert.Zero(t, window.Snapshot.EventCount)
	assert.Len(t, window.Samples, 1)
}

func TestChannelMonitorRedisRouteHealthDashboardWindowBudgets(t *testing.T) {
	addr := os.Getenv("TEST_REDIS_ADDR")
	if addr == "" {
		addr = miniredis.RunT(t).Addr()
	}
	client := redis.NewClient(&redis.Options{Addr: addr})
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	ctx := t.Context()
	now := time.Unix(1_750_000_000, 0)
	projection, err := newChannelMonitorRedisRouteHealthProjection(client, func(context.Context) (time.Time, error) { return now, nil })
	require.NoError(t, err)
	projection.settingsFn = func() model.ChannelMonitorSmartScheduleRealtimeSettings {
		return model.ChannelMonitorSmartScheduleRealtimeSettings{RetentionMinutes: 60, SampleLimit: 1000}
	}
	limits := projection.batchLimitsFn()
	limits.maxSamples = 2
	limits.maxPayloadBytes = 2048
	projection.batchLimitsFn = func() channelMonitorRedisRouteHealthBatchLimits { return limits }
	modelName := "dashboard-" + common.GetUUID()
	var targets []ChannelMonitorRedisRouteHealthRouteKey
	// Two healthy windows exceed one batch together. Oversized, malformed
	// and wrong-type windows in between must not hide the second one.
	for _, tc := range []struct {
		id    int
		times []int64
	}{
		{1, []int64{-3601, -2, -1, 1}},
		{2, []int64{-3, -2, -1}},
		{3, []int64{0}},
		{4, []int64{0}},
		{5, nil},
		{6, []int64{0}},
		{7, nil},
	} {
		key := ChannelMonitorRedisRouteHealthRouteKey{ChannelID: tc.id, ModelName: modelName}
		targets = append(targets, key)
		if tc.id == 7 {
			continue
		}
		name := ChannelMonitorRedisRouteHealthWindowKey(tc.id, modelName)
		meta := channelMonitorRedisRouteHealthMetaKey(tc.id, modelName)
		t.Cleanup(func() { require.NoError(t, client.Del(context.Background(), name, meta).Err()) })
		require.NoError(t, client.HSet(ctx, meta, "channel_id", tc.id, "model_name", modelName, "retention_minutes", 60).Err())
		if tc.id == 5 {
			require.NoError(t, client.Set(ctx, name, "wrong type", time.Minute).Err())
		}
		for _, delta := range tc.times {
			event := newChannelMonitorRedisRouteHealthTestEvent(fmt.Sprint(delta), tc.id, modelName, now.Unix()+delta, 1)
			payload, err := common.Marshal(channelMonitorRedisRouteHealthSampleFromEvent(event))
			require.NoError(t, err)
			if tc.id == 3 {
				payload = append(payload, strings.Repeat(" ", limits.maxPayloadBytes)...)
			}
			if tc.id == 4 {
				payload = []byte("broken")
			}
			require.NoError(t, client.ZAdd(ctx, name, &redis.Z{Score: float64(event.OccurredAt), Member: string(payload)}).Err())
		}
	}
	targets = append(targets, ChannelMonitorRedisRouteHealthRouteKey{ChannelID: 1, ModelName: " " + modelName + " "})
	var visited []int
	err = projection.VisitDashboardWindows(ctx, targets, now.Unix(), func(key ChannelMonitorRedisRouteHealthRouteKey, window ChannelMonitorRedisRouteHealthWindow) {
		visited = append(visited, key.ChannelID)
		switch key.ChannelID {
		case 1:
			require.Len(t, window.Samples, 2)
			assert.Equal(t, "-2", window.Samples[0].EventID)
			assert.Equal(t, "-1", window.Samples[1].EventID)
		case 6:
			require.Len(t, window.Samples, 1)
			assert.Equal(t, "0", window.Samples[0].EventID)
		case 7:
			assert.Empty(t, window.Samples)
		}
	})
	require.NoError(t, err)
	assert.Equal(t, []int{1, 6, 7}, visited)
	count, err := client.ZCard(ctx, ChannelMonitorRedisRouteHealthWindowKey(1, modelName)).Result()
	require.NoError(t, err)
	assert.EqualValues(t, 4, count, "dashboard reads must not prune the live window")
}
