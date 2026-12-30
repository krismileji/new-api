package controller

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestChannelMonitorProfitAnalyticsCombinesIncomeAndAllCostSources(t *testing.T) {
	db := setupChannelMonitorControllerTestDB(t)
	t.Setenv("CHANNEL_DAILY_COST_RELIABLE_OUTBOX", "true")
	require.NoError(t, db.AutoMigrate(
		&model.ChannelMonitorIncome{}, &model.ChannelMonitorIncomeState{}, &model.ChannelMonitorIncomeGap{},
		&model.ChannelMonitorDailyCostDetail{}, &model.ChannelDailyCostOutbox{},
	))

	day := model.ChannelDailyCostDayStart(common.GetTimestamp()) - 2*24*60*60
	runChannelMonitorProfitAnalyticsCases(t, db, day)
	runChannelMonitorProfitCoverageCases(t, db, day+3*86400)
}

func runChannelMonitorProfitCoverageCases(t *testing.T, db *gorm.DB, day int64) {
	t.Helper()
	journalDir := t.TempDir()
	t.Setenv("CHANNEL_MONITOR_INCOME_GAP_DIR", journalDir)
	ctx := context.Background()
	const first, second = 900241, 900242
	for _, table := range []any{&model.ChannelMonitorIncome{}, &model.ChannelDailyCost{}, &model.ChannelDailyCostOutbox{}, &model.ChannelMonitorIncomeGap{}} {
		require.NoError(t, db.Where("channel_id IN ?", []int{first, second}).Delete(table).Error)
	}
	require.NoError(t, db.Model(&model.ChannelMonitorIncomeState{}).Where("id = 1").Updates(map[string]any{"started_at": day + 3600, "retained_from": 0, "gap_since": 0}).Error)
	for i := range 3 {
		for _, channel := range []int{first, second} {
			at := day + int64(i)*86400
			require.NoError(t, db.Create(&model.ChannelDailyCost{ChannelId: channel, DayStart: at, CostNanoCNY: 30, SettledCount: 1}).Error)
			require.NoError(t, db.Create(&model.ChannelMonitorIncome{SettlementKey: model.ChannelMonitorIncomeKey(fmt.Sprintf("%d:%d", at, channel), "coverage"), DayStart: at, ChannelID: channel, UserID: 1, BillingSource: "wallet", QuotaPerUnit: "1", USDToCNY: "1", Quota: 20, IncomeNanoCNY: 20, Status: "settled", CostRecorded: 1}).Error)
		}
	}
	query := channelMonitorAnalyticsQuery{Metric: "profit", GroupBy: "day", From: day, To: day + 3*86400, Channel: first, Sort: "profit", Direction: "desc", Page: 1, PageSize: 20}
	response, err := queryChannelMonitorProfitAnalytics(ctx, query)
	require.NoError(t, err)
	require.Len(t, response.Items, 3)
	for _, item := range response.Items {
		assert.Equal(t, item["day_start"] != day, item["profit_confirmed"])
	}
	assert.Equal(t, false, response.Summary["profit_confirmed"])
	query.OnlyLoss = true
	response, err = queryChannelMonitorProfitAnalytics(ctx, query)
	require.NoError(t, err)
	assert.EqualValues(t, 2, response.Total, "完整日期的亏损不能被启用日遮蔽")
	require.NoError(t, db.Model(&model.ChannelMonitorIncomeState{}).Where("id = 1").Update("started_at", day).Error)
	gap := model.ChannelMonitorIncomeGap{GapKey: "profit-scoped-gap", ChannelID: first, From: day + 86400, To: day + 2*86400}
	require.NoError(t, db.Create(&gap).Error)
	response, err = queryChannelMonitorProfitAnalytics(ctx, query)
	require.NoError(t, err)
	assert.EqualValues(t, 2, response.Total)
	query.GroupBy, query.Channel = "channel", 0
	response, err = queryChannelMonitorProfitAnalytics(ctx, query)
	require.NoError(t, err)
	require.Len(t, response.Items, 1)
	assert.Equal(t, second, response.Items[0]["channel_id"], "其他渠道仍可确认")
	query.Channel = second
	response, err = queryChannelMonitorProfitAnalytics(ctx, query)
	require.NoError(t, err)
	assert.Equal(t, true, response.Summary["profit_confirmed"])
	require.NoError(t, db.Delete(&gap).Error)
	// A second node reads the shared journal even when no DB marker or local
	// in-memory marker exists. Only the affected day/channel loses coverage.
	journalPath := filepath.Join(journalDir, fmt.Sprintf("%d_%d.gap", day+86400, first))
	require.NoError(t, os.WriteFile(journalPath, nil, 0600))
	query.GroupBy, query.Channel = "day", first
	response, err = queryChannelMonitorProfitAnalytics(ctx, query)
	require.NoError(t, err)
	assert.EqualValues(t, 2, response.Total)
	assert.Contains(t, response.Coverage.Reasons, "income_recording_gap")
	query.Channel = second
	response, err = queryChannelMonitorProfitAnalytics(ctx, query)
	require.NoError(t, err)
	assert.True(t, response.Summary["profit_confirmed"].(bool))
	require.NoError(t, os.Remove(journalPath))
	t.Run("cross_day_income_gap", func(t *testing.T) {
		t.Setenv("CHANNEL_MONITOR_INCOME_GAP_DIR", t.TempDir())
		wasReady := model.ChannelMonitorIncomeReady.Swap(true)
		t.Cleanup(func() { model.ChannelMonitorIncomeReady.Store(wasReady) })
		const eventID = "profit-cross-day-gap"
		model.MarkChannelMonitorIncomeGapForCost(ctx, first, day, eventID)
		event := model.ChannelDailyCostOutbox{EventId: eventID, ChannelId: first, OccurredAt: day + 86400, ProcessedAt: day + 86401}
		require.NoError(t, db.Create(&event).Error)
		require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
			return model.ConfirmChannelMonitorCostIncome(tx, []model.ChannelDailyCostOutbox{event})
		}))
		gapQuery := query
		gapQuery.Channel, gapQuery.From, gapQuery.To, gapQuery.OnlyLoss = first, day+86400, day+2*86400, false
		response, err := queryChannelMonitorProfitAnalytics(ctx, gapQuery)
		require.NoError(t, err)
		assert.False(t, response.Summary["profit_confirmed"].(bool), "the end day must retain the missing income gap")
		assert.Contains(t, response.Coverage.Reasons, "income_recording_gap")
		gapQuery.Channel = second
		response, err = queryChannelMonitorProfitAnalytics(ctx, gapQuery)
		require.NoError(t, err)
		assert.True(t, response.Summary["profit_confirmed"].(bool))
		gapQuery.Channel, gapQuery.From, gapQuery.To = first, day+2*86400, day+3*86400
		response, err = queryChannelMonitorProfitAnalytics(ctx, gapQuery)
		require.NoError(t, err)
		assert.True(t, response.Summary["profit_confirmed"].(bool), "later complete days remain usable")
		require.NoError(t, db.Where("gap_key = ?", model.ChannelMonitorIncomeKey(eventID, "gap")).Delete(&model.ChannelMonitorIncomeGap{}).Error)
		require.NoError(t, db.Delete(&event).Error)
	})
	t.Setenv("CHANNEL_MONITOR_INCOME_GAP_DIR", filepath.Join(journalDir, "unavailable"))
	response, err = queryChannelMonitorProfitAnalytics(ctx, query)
	require.NoError(t, err)
	assert.False(t, response.Summary["profit_confirmed"].(bool))
	assert.Zero(t, response.Total)
	t.Setenv("CHANNEL_MONITOR_INCOME_GAP_DIR", journalDir)
	outbox := model.ChannelDailyCostOutbox{EventId: "profit-scope-outbox", ChannelId: first, OccurredAt: day + 86400}
	require.NoError(t, db.Create(&outbox).Error)
	query.GroupBy, query.Channel = "day", first
	response, err = queryChannelMonitorProfitAnalytics(ctx, query)
	require.NoError(t, err)
	assert.EqualValues(t, 2, response.Total, "待入账事件只影响其归属日期")
	require.NoError(t, db.Delete(&outbox).Error)
	query.GroupBy, query.Channel = "channel", second
	if common.RedisEnabled && common.RDB != nil {
		for _, stream := range []string{service.ChannelDailyCostRedisStream, service.ChannelDailyCostRedisDeadLetter} {
			payload, err := common.Marshal(map[string]any{"channel_id": first, "occurred_at": day + 86400})
			require.NoError(t, err)
			require.NoError(t, common.RDB.XAdd(ctx, &redis.XAddArgs{Stream: stream, Values: map[string]any{"payload": string(payload)}}).Err())
			response, err = queryChannelMonitorProfitAnalytics(ctx, query)
			require.NoError(t, err)
			assert.Equal(t, true, response.Summary["profit_confirmed"], "其他渠道的队列不能阻塞此渠道")
			query.Channel, query.To = first, day+86400
			response, err = queryChannelMonitorProfitAnalytics(ctx, query)
			require.NoError(t, err)
			assert.Equal(t, true, response.Summary["profit_confirmed"], "之后日期的队列不能阻塞历史")
			query.GroupBy, query.To = "day", day+3*86400
			response, err = queryChannelMonitorProfitAnalytics(ctx, query)
			require.NoError(t, err)
			assert.EqualValues(t, 2, response.Total, "队列中的归属日期仍须待确认")
			assert.Equal(t, false, response.Summary["profit_confirmed"])
			query.GroupBy = "channel"
			query.Channel, query.To = second, day+3*86400
			require.NoError(t, common.RDB.Del(ctx, stream).Err())
		}
		// A trimmed message can remain pending without a payload identifying
		// its channel/day. It must not silently disappear from coverage.
		require.NoError(t, common.RDB.XGroupCreateMkStream(ctx, service.ChannelDailyCostRedisStream, service.ChannelDailyCostRedisConsumerGroup, "0").Err())
		id, err := common.RDB.XAdd(ctx, &redis.XAddArgs{Stream: service.ChannelDailyCostRedisStream, Values: map[string]any{"payload": "{}"}}).Result()
		require.NoError(t, err)
		require.NoError(t, common.RDB.XReadGroup(ctx, &redis.XReadGroupArgs{Group: service.ChannelDailyCostRedisConsumerGroup, Consumer: "profit-test", Streams: []string{service.ChannelDailyCostRedisStream, ">"}, Count: 1}).Err())
		require.NoError(t, common.RDB.XDel(ctx, service.ChannelDailyCostRedisStream, id).Err())
		response, err = queryChannelMonitorProfitAnalytics(ctx, query)
		require.NoError(t, err)
		assert.Equal(t, false, response.Summary["profit_confirmed"])
		assert.Contains(t, response.Coverage.Reasons, "cost_projection_pending")
		require.NoError(t, common.RDB.Del(ctx, service.ChannelDailyCostRedisStream).Err())
	}
	t.Run("retained_dates_preserve_independent_daily_coverage", func(t *testing.T) {
		retainedFrom := day + 86400
		require.NoError(t, db.Model(&model.ChannelMonitorIncomeState{}).Where("id = 1").Update("retained_from", retainedFrom).Error)
		require.NoError(t, db.Model(&model.ChannelMonitorIncome{}).Where("channel_id = ? AND day_start = ?", second, day+2*86400).Update("status", "pending").Error)
		t.Cleanup(func() {
			assert.NoError(t, db.Model(&model.ChannelMonitorIncomeState{}).Where("id = 1").Update("retained_from", 0).Error)
			assert.NoError(t, db.Model(&model.ChannelMonitorIncome{}).Where("channel_id = ? AND day_start = ?", second, day+2*86400).Update("status", "settled").Error)
		})
		dailyQuery := query
		dailyQuery.GroupBy, dailyQuery.Channel, dailyQuery.OnlyLoss = "day", second, false
		response, err := queryChannelMonitorProfitAnalytics(ctx, dailyQuery)
		require.NoError(t, err)
		assert.Equal(t, retainedFrom, response.Coverage.CoveredFrom, "coverage must begin at the reporting retention boundary")
		assert.Contains(t, response.Coverage.Reasons, "profit_history_expired")
		assert.Contains(t, response.Coverage.Reasons, "income_settlement_pending")
		require.Len(t, response.Items, 3)
		for _, item := range response.Items {
			assert.Equal(t, item["day_start"] == retainedFrom, item["profit_confirmed"])
		}
	})
}

func runChannelMonitorProfitAnalyticsCases(t *testing.T, db *gorm.DB, day int64) {
	t.Helper()
	t.Setenv("CHANNEL_MONITOR_INCOME_GAP_DIR", t.TempDir())
	t.Setenv("CHANNEL_DAILY_COST_RELIABLE_OUTBOX", "true")
	const firstChannel, secondChannel = 900211, 900222
	channels := []int{firstChannel, secondChannel, 900233}
	settlementKeys := []string{"profit-income-channel-one", "profit-income-channel-two", "profit-income-pending"}
	for _, table := range []any{&model.ChannelDailyCost{}, &model.ChannelMonitorDailyCostDetail{}, &model.ChannelDailyCostOutbox{}, &model.ChannelMonitorIncome{}} {
		query := db.Where("channel_id IN ? AND day_start = ?", channels, day)
		switch table.(type) {
		case *model.ChannelDailyCostOutbox:
			query = db.Where("channel_id IN ? AND occurred_at >= ? AND occurred_at < ?", channels, day, day+24*60*60)
		case *model.ChannelMonitorIncome:
			query = db.Where("settlement_key IN ?", settlementKeys)
		}
		require.NoError(t, query.Delete(table).Error)
	}
	require.NoError(t, db.Where("id = ?", 1).Delete(&model.ChannelMonitorIncomeState{}).Error)
	state := model.ChannelMonitorIncomeState{ID: 1, StartedAt: day - 24*60*60}
	require.NoError(t, db.Create(&state).Error)

	modelKey := model.ChannelMonitorDailyCostModelKey("gpt-4.1")
	for _, income := range []model.ChannelMonitorIncome{
		{
			SettlementKey: settlementKeys[0], DayStart: day, ChannelID: firstChannel,
			UserID: 101, APIKeyID: 201, APIKeyKey: "key-one", APIKeyName: "Key One",
			ModelKey: modelKey, ModelName: "gpt-4.1", BillingSource: "wallet", Quota: 100,
			QuotaPerUnit: "1", USDToCNY: "1",
			IncomeNanoCNY: 100_000_000_000, Status: "settled", CostEventID: "cost-one", CostRecorded: 1,
		},
		{
			SettlementKey: settlementKeys[1], DayStart: day, ChannelID: secondChannel,
			UserID: 102, APIKeyID: 202, APIKeyKey: "key-two", APIKeyName: "Key Two",
			ModelKey: modelKey, ModelName: "gpt-4.1", BillingSource: "subscription", Quota: 10,
			QuotaPerUnit: "1", USDToCNY: "1",
			IncomeNanoCNY: 10_000_000_000, Status: "settled", CostEventID: "cost-two", CostRecorded: 1,
		},
	} {
		require.NoError(t, db.Create(&income).Error)
	}

	require.NoError(t, db.Create(&[]model.ChannelDailyCost{
		{ChannelId: firstChannel, DayStart: day, CostNanoCNY: 50_000_000_000, ProbeCostNanoCNY: 5_000_000_000, ModelDetectionCostNanoCNY: 10_000_000_000, SettledCount: 3},
		{ChannelId: secondChannel, DayStart: day, CostNanoCNY: 25_000_000_000, SettledCount: 1},
	}).Error)
	require.NoError(t, db.Create(&[]model.ChannelMonitorDailyCostDetail{
		{DayStart: day, ChannelId: firstChannel, UserId: 101, APIKeyId: 201, APIKeyKey: "key-one", APIKeyName: "Key One", ModelKey: modelKey, ModelName: "gpt-4.1", SourceKind: "business", CostNanoCNY: 35_000_000_000, SettledCount: 1},
		{DayStart: day, ChannelId: firstChannel, ModelKey: modelKey, ModelName: "gpt-4.1", SourceKind: "model_detection", CostNanoCNY: 10_000_000_000, SettledCount: 1},
		{DayStart: day, ChannelId: firstChannel, ModelKey: modelKey, ModelName: "gpt-4.1", SourceKind: "status_probe", CostNanoCNY: 5_000_000_000, ProbeCostNanoCNY: 5_000_000_000, SettledCount: 1},
		{DayStart: day, ChannelId: secondChannel, UserId: 102, APIKeyId: 202, APIKeyKey: "key-two", APIKeyName: "Key Two", ModelKey: modelKey, ModelName: "gpt-4.1", SourceKind: "business", CostNanoCNY: 25_000_000_000, SettledCount: 1},
	}).Error)

	query := channelMonitorAnalyticsQuery{
		Metric: "profit", GroupBy: "channel", From: day, To: day + 24*60*60,
		Sort: "profit", Direction: "desc", Page: 1, PageSize: 20,
	}
	response, err := queryChannelMonitorProfitAnalytics(context.Background(), query)
	require.NoError(t, err)
	require.Len(t, response.Items, 2)
	assert.Equal(t, int64(110_000_000_000), response.ScopeSummary["income_nano_cny"])
	assert.Equal(t, int64(100_000_000_000), response.ScopeSummary["wallet_income_nano_cny"])
	assert.Equal(t, int64(10_000_000_000), response.ScopeSummary["subscription_income_nano_cny"])
	assert.Equal(t, int64(75_000_000_000), response.ScopeSummary["cost_nano_cny"])
	assert.Equal(t, int64(0), response.ScopeSummary["self_use_cost_nano_cny"])
	assert.Equal(t, int64(35_000_000_000), response.ScopeSummary["profit_nano_cny"])
	assert.Equal(t, int64(10_000_000_000), response.Items[0]["model_detection_cost_nano_cny"])
	assert.Equal(t, true, response.Items[0]["profit_confirmed"])
	assert.Equal(t, int64(5_000_000_000), response.ScopeSummary["probe_cost_nano_cny"])
	t.Run("single_day_trend_distinguishes_filtered_and_empty_scopes", func(t *testing.T) {
		filtered := query
		filtered.Channel, filtered.OnlyLoss = firstChannel, true
		result, err := queryChannelMonitorProfitAnalytics(t.Context(), filtered)
		require.NoError(t, err)
		assert.Empty(t, result.Items)
		assert.Equal(t, day, result.ScopeSummary["profit_day_start"])
		assert.EqualValues(t, 50_000_000_000, result.ScopeSummary["profit_nano_cny"])

		filtered.Channel = channels[2]
		empty, err := queryChannelMonitorProfitAnalytics(t.Context(), filtered)
		require.NoError(t, err)
		assert.Contains(t, empty.ScopeSummary, "profit_day_start")
		assert.Nil(t, empty.ScopeSummary["profit_day_start"])
	})
	t.Run("pagination_preserves_totals", func(t *testing.T) {
		for _, tc := range []struct {
			page int
			size int
			from int
			to   int
		}{{1, 2, 0, 2}, {1, 1, 0, 1}, {2, 1, 1, 2}, {3, 1, 2, 2}} {
			paged := query
			paged.Page, paged.PageSize = tc.page, tc.size
			got, err := queryChannelMonitorProfitAnalytics(t.Context(), paged)
			require.NoError(t, err)
			assert.EqualValues(t, 2, got.Total)
			assert.Equal(t, response.Items[tc.from:tc.to], got.Items)
			assert.Equal(t, response.ScopeSummary, got.ScopeSummary)
		}
	})
	for _, dimension := range []string{"day", "user", "api_key", "model", "channel_model", "api_key_channel_model"} {
		detailQuery := query
		detailQuery.GroupBy, detailQuery.PageSize, detailQuery.Sort = dimension, 1, "profit_rate"
		detail, err := queryChannelMonitorProfitAnalytics(context.Background(), detailQuery)
		require.NoError(t, err, dimension)
		assert.Equal(t, int64(35_000_000_000), detail.ScopeSummary["profit_nano_cny"], dimension)
		assert.Equal(t, true, detail.ScopeSummary["profit_confirmed"], dimension)
		require.Len(t, detail.Items, 1)
	}
	filtered := query
	filtered.Channel, filtered.User, filtered.APIKey, filtered.Model = firstChannel, 101, 201, "gpt-4.1"
	detail, err := queryChannelMonitorProfitAnalytics(context.Background(), filtered)
	require.NoError(t, err)
	assert.Equal(t, int64(65_000_000_000), detail.ScopeSummary["profit_nano_cny"])

	t.Run("self_use_keys_exclude_income_but_keep_all_costs", func(t *testing.T) {
		ctx := context.Background()
		t.Cleanup(func() {
			assert.NoError(t, db.Where(&model.Option{Key: channelMonitorProfitSettingsOption}).Delete(&model.Option{}).Error)
			common.OptionMapRWMutex.Lock()
			delete(common.OptionMap, channelMonitorProfitSettingsOption)
			common.OptionMapRWMutex.Unlock()
		})
		settings, err := readChannelMonitorProfitSettings(ctx, db)
		require.NoError(t, err)
		assert.Empty(t, settings.CostOnlyAPIKeyIDs)
		common.OptionMapRWMutex.Lock()
		if common.OptionMap == nil {
			common.OptionMap = make(map[string]string)
		}
		common.OptionMapRWMutex.Unlock()
		router := gin.New()
		router.GET("/settings", GetChannelMonitorProfitSettings)
		router.PUT("/settings", SaveChannelMonitorProfitSettings)
		for _, body := range []string{`{}`, `{"cost_only_api_key_ids":null}`, `{"cost_only_api_key_ids":[0]}`, `{"cost_only_api_key_ids":[-1]}`, `{"cost_only_api_key_ids":[1.5]}`, `{"cost_only_api_key_ids":[2147483648]}`, `{"cost_only_api_key_ids":["sk-secret"]}`, `{"cost_only_api_key_ids":[` + strings.Repeat("1,", 1000) + `1]}`} {
			result := httptest.NewRecorder()
			router.ServeHTTP(result, httptest.NewRequest(http.MethodPut, "/settings", strings.NewReader(body)))
			assert.Equal(t, http.StatusBadRequest, result.Code, body)
		}
		result := httptest.NewRecorder()
		router.ServeHTTP(result, httptest.NewRequest(http.MethodPut, "/settings", strings.NewReader(`{"cost_only_api_key_ids":[202,201,201]}`)))
		require.Equal(t, http.StatusOK, result.Code, result.Body.String())
		settings, err = readChannelMonitorProfitSettings(ctx, db)
		require.NoError(t, err)
		assert.Equal(t, []int{201, 202}, settings.CostOnlyAPIKeyIDs)
		result = httptest.NewRecorder()
		router.ServeHTTP(result, httptest.NewRequest(http.MethodGet, "/settings", nil))
		assert.JSONEq(t, `{"success":true,"message":"","data":{"cost_only_api_key_ids":[201,202]}}`, result.Body.String())

		for _, dimension := range []string{"channel", "day", "user", "api_key", "model", "channel_model", "api_key_channel_model"} {
			detailQuery := query
			detailQuery.GroupBy, detailQuery.PageSize = dimension, 1
			response, err := queryChannelMonitorProfitAnalytics(ctx, detailQuery)
			require.NoError(t, err, dimension)
			assert.Equal(t, int64(0), response.ScopeSummary["income_nano_cny"], dimension)
			assert.Equal(t, int64(110_000_000_000), response.ScopeSummary["excluded_income_nano_cny"], dimension)
			assert.Equal(t, int64(0), response.ScopeSummary["wallet_income_nano_cny"], dimension)
			assert.Equal(t, int64(0), response.ScopeSummary["subscription_income_nano_cny"], dimension)
			assert.Equal(t, int64(75_000_000_000), response.ScopeSummary["cost_nano_cny"], dimension)
			assert.Equal(t, int64(60_000_000_000), response.ScopeSummary["self_use_cost_nano_cny"], dimension)
			assert.Equal(t, int64(-75_000_000_000), response.ScopeSummary["profit_nano_cny"], dimension)
			assert.Equal(t, true, response.ScopeSummary["profit_confirmed"], dimension)
			assert.Nil(t, response.ScopeSummary["profit_rate"].(*float64), dimension)
			require.Len(t, response.Items, 1, dimension)
		}

		t.Run("self_use_cost_without_income_preserves_totals_without_key_details", func(t *testing.T) {
			cost := model.ChannelMonitorDailyCostDetail{
				DayStart: day, ChannelId: firstChannel, UserId: 102, APIKeyId: 202,
				APIKeyKey: "key-two", APIKeyName: "Key Two", ModelKey: modelKey, ModelName: "gpt-4.1",
				SourceKind: "business", CostNanoCNY: 2_000_000_000, SettledCount: 1,
			}
			require.NoError(t, db.Create(&cost).Error)
			t.Cleanup(func() {
				assert.NoError(t, db.Delete(&cost).Error)
				assert.NoError(t, db.Model(&model.ChannelDailyCost{}).Where("day_start = ? AND channel_id = ?", day, firstChannel).Update("cost_nano_cny", 50_000_000_000).Error)
			})
			// The total also contains 7 CNY whose API key details are unavailable.
			require.NoError(t, db.Model(&model.ChannelDailyCost{}).Where("day_start = ? AND channel_id = ?", day, firstChannel).Update("cost_nano_cny", 59_000_000_000).Error)
			channelQuery := query
			channelQuery.Channel = firstChannel
			response, err := queryChannelMonitorProfitAnalytics(ctx, channelQuery)
			require.NoError(t, err)
			assert.Equal(t, int64(59_000_000_000), response.ScopeSummary["cost_nano_cny"])
			assert.Equal(t, int64(37_000_000_000), response.ScopeSummary["self_use_cost_nano_cny"])
			require.Len(t, response.Items, 1)
			assert.Equal(t, int64(37_000_000_000), response.Items[0]["self_use_cost_nano_cny"])
			channelQuery.From, channelQuery.To = day+86400, day+2*86400
			response, err = queryChannelMonitorProfitAnalytics(ctx, channelQuery)
			require.NoError(t, err)
			assert.Equal(t, int64(0), response.ScopeSummary["self_use_cost_nano_cny"])
		})

		// Changing policy applies to existing history and preserves other keys.
		result = httptest.NewRecorder()
		router.ServeHTTP(result, httptest.NewRequest(http.MethodPut, "/settings", strings.NewReader(`{"cost_only_api_key_ids":[201]}`)))
		require.Equal(t, http.StatusOK, result.Code)
		t.Run("daily_totals_keep_unmatched_costs_and_pending_self_use", func(t *testing.T) {
			nextDay := day + 86400
			incomes := []model.ChannelMonitorIncome{
				{DayStart: nextDay, ChannelID: firstChannel, SettlementKey: "daily-wallet", APIKeyID: 202, BillingSource: "wallet", IncomeNanoCNY: 70, Status: "settled", CostRecorded: 1},
				{DayStart: nextDay, ChannelID: firstChannel, SettlementKey: "daily-subscription", APIKeyID: 203, BillingSource: "subscription", IncomeNanoCNY: 30, Status: "settled", CostRecorded: 1},
				{DayStart: nextDay, ChannelID: firstChannel, SettlementKey: "daily-self-use", APIKeyID: 201, BillingSource: "wallet", IncomeNanoCNY: 40, Status: "pending", CostRecorded: 0},
			}
			cost := model.ChannelDailyCost{DayStart: nextDay, ChannelId: secondChannel, CostNanoCNY: 45, SettledCount: 1}
			require.NoError(t, db.Create(&incomes).Error)
			t.Cleanup(func() { assert.NoError(t, db.Delete(&incomes).Error) })
			require.NoError(t, db.Create(&cost).Error)
			t.Cleanup(func() { assert.NoError(t, db.Delete(&cost).Error) })

			next := query
			next.From, next.To = nextDay, nextDay+86400
			channels, err := queryChannelMonitorProfitAnalytics(t.Context(), next)
			require.NoError(t, err)
			require.Len(t, channels.Items, 2)
			assert.Equal(t, firstChannel, channels.Items[0]["channel_id"])
			assert.EqualValues(t, 100, channels.Items[0]["profit_nano_cny"])
			assert.EqualValues(t, 0, channels.Items[0]["pending_income_count"])
			assert.Equal(t, false, channels.Items[0]["profit_confirmed"])
			assert.EqualValues(t, -45, channels.Items[1]["profit_nano_cny"])
			assert.Equal(t, true, channels.Items[1]["profit_confirmed"])

			next.GroupBy = "day"
			days, err := queryChannelMonitorProfitAnalytics(t.Context(), next)
			require.NoError(t, err)
			require.Len(t, days.Items, 1)
			assert.Equal(t, channels.ScopeSummary, days.ScopeSummary)
			assert.Equal(t, nextDay, channels.ScopeSummary["profit_day_start"])
			both := next
			both.From = day
			history, err := queryChannelMonitorProfitAnalytics(t.Context(), both)
			require.NoError(t, err)
			require.Len(t, history.Items, 2)
			assert.NotContains(t, history.ScopeSummary, "profit_day_start")
			assert.EqualValues(t, 55, days.Items[0]["profit_nano_cny"])
			assert.EqualValues(t, 70, days.Items[0]["wallet_income_nano_cny"])
			assert.EqualValues(t, 30, days.Items[0]["subscription_income_nano_cny"])
			assert.Contains(t, days.Coverage.Reasons, "cost_projection_pending")
			next.Channel = secondChannel
			scoped, err := queryChannelMonitorProfitAnalytics(t.Context(), next)
			require.NoError(t, err)
			assert.EqualValues(t, -45, scoped.ScopeSummary["profit_nano_cny"])
			assert.Equal(t, true, scoped.ScopeSummary["profit_confirmed"])
		})
		lossQuery := query
		lossQuery.OnlyLoss, lossQuery.PageSize = true, 1
		losses, err := queryChannelMonitorProfitAnalytics(ctx, lossQuery)
		require.NoError(t, err)
		assert.EqualValues(t, 2, losses.Total)
		assert.Equal(t, int64(10_000_000_000), losses.ScopeSummary["income_nano_cny"])
		assert.Equal(t, int64(-65_000_000_000), losses.ScopeSummary["profit_nano_cny"])
		assert.Equal(t, int64(35_000_000_000), losses.ScopeSummary["self_use_cost_nano_cny"])
		assert.Equal(t, secondChannel, losses.Items[0]["channel_id"], "profit sort follows the policy before pagination")
		assert.Equal(t, int64(0), losses.Items[0]["self_use_cost_nano_cny"])
		selfUse, err := queryChannelMonitorProfitAnalytics(ctx, filtered)
		require.NoError(t, err)
		assert.Equal(t, int64(-35_000_000_000), selfUse.ScopeSummary["profit_nano_cny"])
		assert.Equal(t, int64(100_000_000_000), selfUse.ScopeSummary["excluded_income_nano_cny"])
		assert.Equal(t, int64(35_000_000_000), selfUse.ScopeSummary["self_use_cost_nano_cny"])

		require.NoError(t, db.AutoMigrate(&model.ChannelMonitorDailySuccessLedger{}, &model.ChannelMonitorDailyCheckpoint{}))
		require.NoError(t, db.Where("day_start = ? AND channel_id = ?", day, firstChannel).Delete(&model.ChannelMonitorDailySuccessLedger{}).Error)
		require.NoError(t, db.Where("day_start = ?", day).Delete(&model.ChannelMonitorDailyCheckpoint{}).Error)
		require.NoError(t, db.Create(&model.ChannelMonitorDailyCheckpoint{DayStart: day, Revision: 1, UpdatedAt: day + 86399}).Error)
		identity := model.ChannelMonitorDailyMetricIdentity{ChannelID: firstChannel, UserID: 101, APIKeyID: 201, APIKeyKey: "request-key-one", Model: "gpt-4.1"}
		requests := identity.LedgerRow(day)
		requests.ActualSuccessCount, requests.ActualFailureCount = 3, 1
		requests.CacheReadTokens, requests.InputTokens, requests.CacheWriteCount = 40, 100, 1
		require.NoError(t, db.Create(&requests).Error)
		overviewQuery := filtered
		overviewQuery.Metric, overviewQuery.GroupBy = "overview", "api_key"
		overview, err := queryChannelMonitorHistoricalAnalytics(ctx, overviewQuery)
		require.NoError(t, err)
		require.Len(t, overview.Items, 1)
		assert.EqualValues(t, -35_000_000_000, overview.Items[0]["profit_nano_cny"])
		assert.EqualValues(t, 35_000_000_000, overview.ScopeSummary["self_use_cost_nano_cny"])
		assert.EqualValues(t, 35_000_000_000, overview.Items[0]["self_use_cost_nano_cny"])
		assert.EqualValues(t, 4, overview.Items[0]["actual_sample_count"])
		assert.Equal(t, 0.75, overview.Items[0]["actual_success_rate"])
		assert.Equal(t, 0.4, overview.Items[0]["cache_utilization_rate"])
		assert.EqualValues(t, 1, overview.Items[0]["cache_write_request_count"])

		// A pending excluded charge does not block profit, but missing costs do.
		require.NoError(t, db.Model(&model.ChannelMonitorIncome{}).Where("settlement_key = ?", settlementKeys[0]).Updates(map[string]any{"status": "pending", "cost_recorded": 0}).Error)
		selfUse, err = queryChannelMonitorProfitAnalytics(ctx, filtered)
		require.NoError(t, err)
		assert.Equal(t, int64(0), selfUse.ScopeSummary["pending_income_count"])
		assert.Equal(t, false, selfUse.ScopeSummary["profit_confirmed"])
		assert.Equal(t, int64(35_000_000_000), selfUse.ScopeSummary["self_use_cost_nano_cny"])
		require.NoError(t, db.Model(&model.ChannelMonitorIncome{}).Where("settlement_key = ?", settlementKeys[0]).Update("cost_recorded", 1).Error)
		selfUse, err = queryChannelMonitorProfitAnalytics(ctx, filtered)
		require.NoError(t, err)
		assert.Equal(t, true, selfUse.ScopeSummary["profit_confirmed"])
		require.NoError(t, db.Model(&model.ChannelMonitorIncome{}).Where("settlement_key = ?", settlementKeys[0]).Update("status", "settled").Error)

		result = httptest.NewRecorder()
		router.ServeHTTP(result, httptest.NewRequest(http.MethodPut, "/settings", strings.NewReader(`{"cost_only_api_key_ids":[]}`)))
		require.Equal(t, http.StatusOK, result.Code)
		restored, err := queryChannelMonitorProfitAnalytics(ctx, query)
		require.NoError(t, err)
		assert.Equal(t, int64(110_000_000_000), restored.ScopeSummary["income_nano_cny"])
		assert.Equal(t, int64(35_000_000_000), restored.ScopeSummary["profit_nano_cny"])
		assert.Equal(t, int64(0), restored.ScopeSummary["excluded_income_nano_cny"])
		assert.Equal(t, int64(0), restored.ScopeSummary["self_use_cost_nano_cny"])
		require.NoError(t, db.Model(&model.Option{}).Where(&model.Option{Key: channelMonitorProfitSettingsOption}).Update("value", `{"cost_only_api_key_ids":[0]}`).Error)
		_, err = queryChannelMonitorProfitAnalytics(ctx, query)
		assert.Error(t, err, "invalid stored policy must not silently count self-use income")
	})

	require.NoError(t, db.Create(&model.ChannelMonitorIncome{
		SettlementKey: "profit-income-pending", DayStart: day, ChannelID: 900233,
		UserID: 103, APIKeyID: 203, APIKeyKey: "key-pending", APIKeyName: "Pending Key",
		ModelKey: modelKey, ModelName: "gpt-4.1", BillingSource: "wallet", Quota: 10,
		QuotaPerUnit: "100", USDToCNY: "7", IncomeNanoCNY: 7_000_000_000,
		Status: "pending", CostEventID: "cost-pending", CostRecorded: 1,
	}).Error)
	require.NoError(t, db.Create(&model.ChannelDailyCost{
		ChannelId: 900233, DayStart: day, CostNanoCNY: 1_000_000_000, SettledCount: 1,
	}).Error)

	query.OnlyLoss = true
	losses, err := queryChannelMonitorProfitAnalytics(context.Background(), query)
	require.NoError(t, err)
	require.Len(t, losses.Items, 1)
	assert.Equal(t, secondChannel, losses.Items[0]["channel_id"])
	assert.Equal(t, int64(-15_000_000_000), losses.Items[0]["profit_nano_cny"])
	assert.Equal(t, int64(34_000_000_000), losses.ScopeSummary["profit_nano_cny"])
	assert.Equal(t, int64(1), losses.ScopeSummary["pending_income_count"])
	assert.Equal(t, true, losses.Items[0]["profit_confirmed"])
	assert.Equal(t, false, losses.ScopeSummary["profit_confirmed"])

	if common.RedisEnabled && common.RDB != nil {
		require.NoError(t, common.RDB.XAdd(context.Background(), &redis.XAddArgs{Stream: service.ChannelDailyCostRedisStream, Values: map[string]any{"pending": "cost-only-attempt"}}).Err())
		queued, err := queryChannelMonitorProfitAnalytics(context.Background(), query)
		require.NoError(t, err)
		assert.Empty(t, queued.Items)
		assert.Contains(t, queued.Coverage.Reasons, "cost_projection_pending")
		require.NoError(t, common.RDB.Del(context.Background(), service.ChannelDailyCostRedisStream).Err())
	}
	require.NoError(t, db.Model(&model.ChannelMonitorIncomeState{}).Where("id = 1").Update("retained_from", day+86400).Error)
	expired, err := queryChannelMonitorProfitAnalytics(context.Background(), query)
	require.NoError(t, err)
	assert.Empty(t, expired.Items)
	assert.Contains(t, expired.Coverage.Reasons, "profit_history_expired")
}
