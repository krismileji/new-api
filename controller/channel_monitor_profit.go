package controller

import (
	"context"
	"database/sql"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"gorm.io/gorm"
)

type channelMonitorProfitRow struct {
	GroupProbeCost            int64  `gorm:"column:group_probe_cost_nano_cny"`
	CoverageIncomplete        int64  `gorm:"column:coverage_incomplete"`
	DayStart                  int64  `gorm:"column:day_start"`
	ChannelID                 int    `gorm:"column:channel_id"`
	UserID                    int    `gorm:"column:user_id"`
	APIKeyID                  int    `gorm:"column:api_key_id"`
	APIKeyKey                 string `gorm:"column:api_key_key"`
	APIKeyName                string `gorm:"column:api_key_name"`
	ModelKey                  string `gorm:"column:model_key"`
	ModelName                 string `gorm:"column:model_name"`
	Cost                      int64  `gorm:"column:cost_nano_cny"`
	SelfUseCostNanoCNY        int64  `gorm:"column:self_use_cost_nano_cny"`
	ProbeCost                 int64  `gorm:"column:probe_cost_nano_cny"`
	SettledCount              int64  `gorm:"column:settled_count"`
	UnresolvedCount           int64  `gorm:"column:unresolved_count"`
	IncomeNanoCNY             int64  `gorm:"column:income_nano_cny"`
	ExcludedIncomeNanoCNY     int64  `gorm:"column:excluded_income_nano_cny"`
	WalletIncomeNanoCNY       int64  `gorm:"column:wallet_income_nano_cny"`
	SubscriptionIncomeNanoCNY int64  `gorm:"column:subscription_income_nano_cny"`
	PendingIncomeCount        int64  `gorm:"column:pending_income_count"`
	PendingCostCount          int64  `gorm:"column:pending_cost_count"`
	ModelDetectionCostNanoCNY int64  `gorm:"column:model_detection_cost_nano_cny"`
}

func (query channelMonitorAnalyticsQuery) usesDailyProfitTotals() bool {
	return (query.GroupBy == "channel" || query.GroupBy == "day") && !query.hasCostDetailFilter()
}

func (query channelMonitorAnalyticsQuery) isSingleProfitDay() bool {
	return query.To-query.From == 86400 && query.From == model.ChannelDailyCostDayStart(query.From)
}

// UNION ALL retains both cost-only and income-only dimensions. Aggregation,
// sorting and pagination run in SQL, never over a truncated page of costs.
func channelMonitorProfitFacts(ctx context.Context, db *gorm.DB, query channelMonitorAnalyticsQuery, settings channelMonitorProfitSettings) *gorm.DB {
	// Keep excluded rows (and their cost projection markers) in the facts. Only
	// income is removed; dropping the rows would hide cost and pending costs.
	excluded := "0 = 1"
	var incomeArgs []any
	if len(settings.CostOnlyAPIKeyIDs) > 0 {
		excluded = "api_key_id IN ?"
		incomeArgs = append(incomeArgs, settings.CostOnlyAPIKeyIDs)
	}
	// Apply the scope to every source before grouping. In particular, a
	// single-channel view must not materialize other channels' income.
	scope := db.WithContext(ctx)
	if query.isSingleProfitDay() {
		// Ledger dates are Beijing midnights. Equality lets MySQL seek to
		// this day's channels instead of scanning the full grouping index.
		scope = scope.Where("day_start = ?", query.From)
	} else {
		scope = scope.Where("day_start >= ? AND day_start < ?", query.From, query.To)
	}
	if query.Channel > 0 {
		scope = scope.Where("channel_id = ?", query.Channel)
	}
	scope = scope.Session(&gorm.Session{})

	const incomeMeasures = `CASE WHEN status = 'settled' AND cost_only = 0 THEN income_nano_cny ELSE 0 END AS income_nano_cny,
		CASE WHEN status = 'settled' AND cost_only = 1 THEN income_nano_cny ELSE 0 END AS excluded_income_nano_cny,
		CASE WHEN status = 'settled' AND cost_only = 0 AND billing_source = 'wallet' THEN income_nano_cny ELSE 0 END AS wallet_income_nano_cny,
		CASE WHEN status = 'settled' AND cost_only = 0 AND billing_source = 'subscription' THEN income_nano_cny ELSE 0 END AS subscription_income_nano_cny,
		CASE WHEN status = 'settled' OR cost_only = 1 THEN 0 ELSE 1 END AS pending_income_count,
		CASE WHEN cost_recorded = 1 THEN 0 ELSE 1 END AS pending_cost_count`
	const noCost = "0 AS cost_nano_cny, 0 AS probe_cost_nano_cny, 0 AS group_probe_cost_nano_cny, 0 AS model_detection_cost_nano_cny, 0 AS settled_count, 0 AS unresolved_count, 0 AS self_use_cost_nano_cny"
	const noIncome = "0 AS income_nano_cny, 0 AS excluded_income_nano_cny, 0 AS wallet_income_nano_cny, 0 AS subscription_income_nano_cny, 0 AS pending_income_count, 0 AS pending_cost_count"
	if query.usesDailyProfitTotals() {
		// Only these two dimensions affect totals and coverage. Reduce income
		// to one row per day and channel before UNION ALL with the daily costs.
		source := scope.Model(&model.ChannelMonitorIncome{}).
			Select("day_start, channel_id, status, billing_source, income_nano_cny, cost_recorded, CASE WHEN "+excluded+" THEN 1 ELSE 0 END AS cost_only", incomeArgs...)
		rows := db.WithContext(ctx).Table("(?) AS income_policy", source).
			Select("day_start, channel_id, " + incomeMeasures)
		income := db.WithContext(ctx).Table("(?) AS income_rows", rows).
			Select("day_start, channel_id, " + channelMonitorProfitIncomeSums + ", " + noCost).
			Group("day_start, channel_id")
		dailyCost := scope.Model(&model.ChannelDailyCost{}).
			Select("day_start, channel_id, " + noIncome + ", cost_nano_cny, probe_cost_nano_cny, group_probe_cost_nano_cny, model_detection_cost_nano_cny, settled_count, unresolved_count")
		cost := db.WithContext(ctx).Table("(?) AS totals", dailyCost).
			Select("totals.*, 0 AS self_use_cost_nano_cny")
		if len(settings.CostOnlyAPIKeyIDs) > 0 {
			// Preserve authoritative totals, including costs without API key detail.
			// Aggregate before joining so multiple self-use keys never multiply them.
			selfUseCost := scope.Model(&model.ChannelMonitorDailyCostDetail{}).
				Where("api_key_id IN ?", settings.CostOnlyAPIKeyIDs).
				Select("day_start, channel_id, SUM(cost_nano_cny) AS cost_nano_cny").
				Group("day_start, channel_id")
			cost = cost.Joins("LEFT JOIN (?) AS self_use ON self_use.day_start = totals.day_start AND self_use.channel_id = totals.channel_id", selfUseCost).
				Select("totals.*, COALESCE(self_use.cost_nano_cny, 0) AS self_use_cost_nano_cny")
		}
		return db.WithContext(ctx).Table("(? UNION ALL ?) AS facts", income, cost)
	}

	const dimensions = "day_start, channel_id, user_id, api_key_id, api_key_key, api_key_name, model_key, model_name"
	source := scope.Model(&model.ChannelMonitorIncome{}).
		Select(dimensions+", status, billing_source, income_nano_cny, cost_recorded, CASE WHEN "+excluded+" THEN 1 ELSE 0 END AS cost_only", incomeArgs...)
	income := db.WithContext(ctx).Table("(?) AS income_policy", source).
		Select(dimensions + ", 'business' AS source_kind, " + incomeMeasures + ", " + noCost)
	cost := scope.Model(&model.ChannelMonitorDailyCostDetail{}).
		Select(dimensions+", source_kind, "+noIncome+", cost_nano_cny, probe_cost_nano_cny, group_probe_cost_nano_cny, CASE WHEN source_kind = 'model_detection' THEN cost_nano_cny ELSE 0 END AS model_detection_cost_nano_cny, settled_count, unresolved_count, CASE WHEN "+excluded+" THEN cost_nano_cny ELSE 0 END AS self_use_cost_nano_cny", incomeArgs...)
	base := db.WithContext(ctx).Table("(? UNION ALL ?) AS facts", income, cost)
	if query.hasUserFilter() {
		base = base.Where("user_id = ?", query.User)
	}
	if query.hasAPIKeyFilter() {
		base = base.Where("api_key_id = ?", query.APIKey)
	}
	if query.APIKeyKey != nil {
		if channelMonitorAnalyticsSystemAPIKey(*query.APIKeyKey) {
			base = base.Where("api_key_id = 0 AND ("+channelMonitorAnalyticsCostAPIKeyGroupSQL+") = ?", *query.APIKeyKey)
		} else {
			base = base.Where("api_key_key = ?", *query.APIKeyKey)
		}
	}
	if query.ModelKey != nil {
		base = base.Where("model_key = ?", *query.ModelKey)
	} else if query.Model != "" {
		base = base.Where("model_name = ? OR model_key = ?", query.Model, query.Model)
	}
	return query.applySearch(base)
}

const channelMonitorProfitIncomeSums = "COALESCE(SUM(income_nano_cny),0) AS income_nano_cny, COALESCE(SUM(excluded_income_nano_cny),0) AS excluded_income_nano_cny, COALESCE(SUM(wallet_income_nano_cny),0) AS wallet_income_nano_cny, COALESCE(SUM(subscription_income_nano_cny),0) AS subscription_income_nano_cny, COALESCE(SUM(pending_income_count),0) AS pending_income_count, COALESCE(SUM(pending_cost_count),0) AS pending_cost_count"
const channelMonitorProfitSums = channelMonitorProfitIncomeSums + ", COALESCE(SUM(cost_nano_cny),0) AS cost_nano_cny, COALESCE(SUM(self_use_cost_nano_cny),0) AS self_use_cost_nano_cny, COALESCE(SUM(probe_cost_nano_cny),0) AS probe_cost_nano_cny, COALESCE(SUM(group_probe_cost_nano_cny),0) AS group_probe_cost_nano_cny, COALESCE(SUM(model_detection_cost_nano_cny),0) AS model_detection_cost_nano_cny, COALESCE(SUM(settled_count),0) AS settled_count, COALESCE(SUM(unresolved_count),0) AS unresolved_count"

func channelMonitorProfitSummary(row channelMonitorProfitRow, complete bool) map[string]any {
	profit := row.IncomeNanoCNY - row.Cost
	var rate *float64
	if row.IncomeNanoCNY > 0 {
		value := float64(profit) / float64(row.IncomeNanoCNY)
		rate = &value
	}
	return map[string]any{
		"income_nano_cny": row.IncomeNanoCNY, "wallet_income_nano_cny": row.WalletIncomeNanoCNY,
		"excluded_income_nano_cny":     row.ExcludedIncomeNanoCNY,
		"self_use_cost_nano_cny":       row.SelfUseCostNanoCNY,
		"subscription_income_nano_cny": row.SubscriptionIncomeNanoCNY, "pending_income_count": row.PendingIncomeCount,
		"cost_nano_cny": row.Cost, "probe_cost_nano_cny": row.ProbeCost, "group_probe_cost_nano_cny": row.GroupProbeCost, "model_detection_cost_nano_cny": row.ModelDetectionCostNanoCNY,
		"profit_nano_cny": profit, "profit_rate": rate, "profit_confirmed": complete && row.PendingIncomeCount == 0 && row.PendingCostCount == 0 && row.UnresolvedCount == 0,
		"settled_count": row.SettledCount, "unresolved_count": row.UnresolvedCount,
	}
}

// Every grouped row contributes disjoint income and cost facts. Use only
// complete, unfiltered result sets and retain SQL's overflow protection.
func (total *channelMonitorProfitRow) add(row channelMonitorProfitRow) error {
	for _, field := range []struct {
		target *int64
		value  int64
	}{
		{&total.IncomeNanoCNY, row.IncomeNanoCNY},
		{&total.ExcludedIncomeNanoCNY, row.ExcludedIncomeNanoCNY},
		{&total.WalletIncomeNanoCNY, row.WalletIncomeNanoCNY},
		{&total.SubscriptionIncomeNanoCNY, row.SubscriptionIncomeNanoCNY},
		{&total.PendingIncomeCount, row.PendingIncomeCount},
		{&total.PendingCostCount, row.PendingCostCount},
		{&total.Cost, row.Cost},
		{&total.SelfUseCostNanoCNY, row.SelfUseCostNanoCNY},
		{&total.ProbeCost, row.ProbeCost},
		{&total.GroupProbeCost, row.GroupProbeCost},
		{&total.ModelDetectionCostNanoCNY, row.ModelDetectionCostNanoCNY},
		{&total.SettledCount, row.SettledCount},
		{&total.UnresolvedCount, row.UnresolvedCount},
	} {
		if err := channelMonitorAddNonNegativeInt64(field.target, field.value); err != nil {
			return err
		}
	}
	return nil
}

func queryChannelMonitorProfitAnalytics(ctx context.Context, query channelMonitorAnalyticsQuery) (channelMonitorAnalyticsResponse, error) {
	snapshot, err := loadChannelMonitorProfit(ctx, model.DB, query)
	return snapshot.response, err
}

func loadChannelMonitorProfit(ctx context.Context, db *gorm.DB, query channelMonitorAnalyticsQuery) (*channelMonitorProfitSnapshot, error) {
	queue := service.ReadChannelMonitorProfitCostQueue(ctx)
	journal, journalErr := model.ReadChannelMonitorIncomeGapJournal()
	if journalErr != nil {
		queue = append(queue, service.ChannelMonitorProfitBlock{Reason: "income_recording_gap"})
	}
	for _, gap := range journal {
		queue = append(queue, service.ChannelMonitorProfitBlock{From: gap.From, To: gap.To, ChannelID: gap.ChannelID, Reason: "income_recording_gap"})
	}
	// Capture pending markers before the DB snapshot too: flushing one while
	// reading must not hide it from both memory and the transaction's view.
	for _, gap := range model.PendingChannelMonitorIncomeGaps() {
		queue = append(queue, service.ChannelMonitorProfitBlock{From: gap.From, To: gap.To, ChannelID: gap.ChannelID, Reason: "income_recording_gap"})
	}
	snapshot := &channelMonitorProfitSnapshot{db: db, day: query.From}
	options := &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true}
	if common.UsingMainDatabase(common.DatabaseTypeSQLite) {
		options = &sql.TxOptions{ReadOnly: true}
	}
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		snapshot.settings, err = readChannelMonitorProfitSettings(ctx, tx)
		if err != nil {
			return err
		}
		snapshot.response, err = readChannelMonitorProfitAnalytics(ctx, tx, query, queue, snapshot.settings)
		return err
	}, options)
	return snapshot, err
}

func readChannelMonitorProfitAnalytics(ctx context.Context, db *gorm.DB, query channelMonitorAnalyticsQuery, queue []service.ChannelMonitorProfitBlock, settings channelMonitorProfitSettings) (channelMonitorAnalyticsResponse, error) {
	var state model.ChannelMonitorIncomeState
	if err := db.WithContext(ctx).First(&state, 1).Error; err != nil {
		return channelMonitorAnalyticsResponse{}, err
	}
	columns := channelMonitorAnalyticsCostGroupColumns(query.GroupBy)
	selects := []string{channelMonitorProfitSums}
	if query.usesDailyProfitTotals() {
		selects = append(selects, columns...)
	} else {
		for _, dimension := range []string{"day_start", "channel_id", "user_id", "api_key_id", "api_key_key", "api_key_name", "model_key", "model_name"} {
			selects = append(selects, channelMonitorAnalyticsSelectDimension(dimension, columns))
		}
	}
	reasons, incompleteSQL, err := channelMonitorProfitCoverage(ctx, db, query, state, queue)
	if err != nil {
		return channelMonitorAnalyticsResponse{}, err
	}
	selects = append(selects, incompleteSQL+" AS coverage_incomplete")
	grouped := channelMonitorProfitFacts(ctx, db, query, settings).Select(strings.Join(selects, ", ")).Group(strings.Join(columns, ", "))
	if query.OnlyLoss {
		grouped = grouped.Having("SUM(income_nano_cny) < SUM(cost_nano_cny) AND SUM(pending_income_count) = 0 AND SUM(pending_cost_count) = 0 AND SUM(unresolved_count) = 0")
		if incompleteSQL != "0" {
			grouped = grouped.Having(incompleteSQL + " = 0")
		}
	}
	order := "SUM(income_nano_cny) - SUM(cost_nano_cny)"
	switch query.Sort {
	case "income":
		order = "SUM(income_nano_cny)"
	case "cost":
		order = "SUM(cost_nano_cny)"
	case "profit_rate":
		order = "(SUM(income_nano_cny) - SUM(cost_nano_cny)) * 1.0 / NULLIF(SUM(income_nano_cny), 0)"
	}
	// A single extra row tells us when the dashboard's first page already
	// contains every group. Keep the count query free of ordering and limits.
	offset := (query.Page - 1) * query.PageSize
	page := grouped.Session(&gorm.Session{})
	if query.Sort == "profit_rate" {
		page = page.Order("CASE WHEN SUM(income_nano_cny) = 0 THEN 1 ELSE 0 END ASC")
	}
	var rows []channelMonitorProfitRow
	if err := page.Order(order + " " + query.Direction + ", " + strings.Join(columns, " ASC, ") + " ASC").Offset(offset).Limit(query.PageSize + 1).Scan(&rows).Error; err != nil {
		return channelMonitorAnalyticsResponse{}, err
	}
	completePage := query.Page == 1 && len(rows) <= query.PageSize
	total := int64(len(rows))
	if !completePage {
		if err := db.WithContext(ctx).Table("(?) AS profit_rows", grouped).Count(&total).Error; err != nil {
			return channelMonitorAnalyticsResponse{}, err
		}
		rows = rows[:min(len(rows), query.PageSize)]
	}
	var summaryRow channelMonitorProfitRow
	singleDayTrend := query.isSingleProfitDay() && (query.GroupBy == "channel" || query.GroupBy == "day")
	if completePage && !query.OnlyLoss {
		for _, row := range rows {
			if err := summaryRow.add(row); err != nil {
				return channelMonitorAnalyticsResponse{}, err
			}
		}
	} else {
		selectSummary := channelMonitorProfitSums
		if singleDayTrend && query.OnlyLoss {
			// A loss-only page can be empty even when the day's ledger isn't.
			selectSummary += ", MAX(day_start) AS day_start"
		}
		if err := channelMonitorProfitFacts(ctx, db, query, settings).Select(selectSummary).Scan(&summaryRow).Error; err != nil {
			return channelMonitorAnalyticsResponse{}, err
		}
	}
	if summaryRow.PendingIncomeCount > 0 {
		reasons = append(reasons, "income_settlement_pending")
	}
	if summaryRow.UnresolvedCount > 0 {
		reasons = append(reasons, "profit_cost_unresolved")
	}
	if summaryRow.PendingCostCount > 0 {
		reasons = append(reasons, "cost_projection_pending")
	}
	coverage := service.DeriveChannelMonitorCoverage(true, query.From, query.To, max(query.From, state.StartedAt, state.RetainedFrom), query.To, reasons)
	complete := coverage.Status == "complete"
	summary := channelMonitorProfitSummary(summaryRow, complete)
	summary["income_started_at"] = state.StartedAt
	if singleDayTrend {
		summary["profit_day_start"] = nil
		if total > 0 || summaryRow.DayStart != 0 {
			summary["profit_day_start"] = query.From
		}
	}
	items := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		item := channelMonitorProfitSummary(row, row.CoverageIncomplete == 0)
		item["day_start"], item["channel_id"], item["user_id"] = row.DayStart, row.ChannelID, row.UserID
		item["api_key_id"], item["api_key_key"], item["api_key_name"] = row.APIKeyID, row.APIKeyKey, row.APIKeyName
		item["model_key"], item["model_name"] = row.ModelKey, row.ModelName
		channelMonitorAnalyticsGroupItem("cost", query.GroupBy, item)
		items = append(items, item)
	}
	if err := attachChannelMonitorAnalyticsUserNames(ctx, items); err != nil {
		return channelMonitorAnalyticsResponse{}, err
	}
	return channelMonitorAnalyticsResponse{Source: "database_daily", GroupBy: query.GroupBy, Coverage: coverage, Summary: summary, ScopeSummary: summary, Items: items, Page: query.Page, PageSize: query.PageSize, Total: total, GeneratedAt: common.GetTimestamp()}, nil
}
