package model

import (
	"context"
	"errors"

	"gorm.io/gorm"
)

type ChannelMonitorCostRetentionResult struct {
	DailyCostDetailRowsDeleted int64 `json:"daily_cost_detail_rows_deleted"`
	BackfillPairsDeleted       int64 `json:"backfill_pairs_deleted"`
	ChannelRowsDeleted         int64 `json:"channel_rows_deleted"`
	APIKeyRowsDeleted          int64 `json:"api_key_rows_deleted"`
	TaskCostEventRowsDeleted   int64 `json:"task_cost_event_rows_deleted"`
	RouteMetricRowsDeleted     int64 `json:"route_metric_rows_deleted"`
	APIKeyMetricRowsDeleted    int64 `json:"api_key_metric_rows_deleted"`
	MinuteRowsDeleted          int64 `json:"minute_rows_deleted"`
	DurationBucketRowsDeleted  int64 `json:"duration_bucket_rows_deleted"`
	Incomplete                 bool  `json:"-"`
}

// DeleteChannelMonitorCostsBefore deletes each metric table
// against their configured cutoffs. The legacy entry point keeps duration
// buckets aligned with route metrics; the extended entry point supports an
// independent duration-bucket cutoff.
func DeleteChannelMonitorCostsBefore(
	ctx context.Context,
	costCutoff int64,
	routeMetricCutoff int64,
	apiKeyMetricCutoff int64,
	batchSize int,
	budget ChannelMonitorCleanupBudget,
) (ChannelMonitorCostRetentionResult, error) {
	return DeleteChannelMonitorCostsBeforeWithDurationBucketCutoff(
		ctx, costCutoff, routeMetricCutoff, routeMetricCutoff, apiKeyMetricCutoff, batchSize, budget,
	)
}

// DeleteChannelMonitorCostsBeforeWithDurationBucketCutoff lets duration
// buckets use an independent retention cutoff from route metrics.
func DeleteChannelMonitorCostsBeforeWithDurationBucketCutoff(
	ctx context.Context,
	costCutoff int64,
	routeMetricCutoff int64,
	durationBucketCutoff int64,
	apiKeyMetricCutoff int64,
	batchSize int,
	budget ChannelMonitorCleanupBudget,
) (ChannelMonitorCostRetentionResult, error) {
	result := ChannelMonitorCostRetentionResult{}
	if costCutoff <= 0 {
		return result, errors.New("channel monitor cost cutoff must be positive")
	}
	if routeMetricCutoff <= 0 {
		return result, errors.New("channel monitor route metric cutoff must be positive")
	}
	if durationBucketCutoff <= 0 {
		return result, errors.New("channel monitor duration bucket cutoff must be positive")
	}
	if apiKeyMetricCutoff <= 0 {
		return result, errors.New("channel monitor API Key metric cutoff must be positive")
	}
	if batchSize <= 0 {
		return result, errors.New("channel monitor cost cleanup batch size must be positive")
	}

	var err error
	result.Incomplete, err = DeleteChannelMonitorIncomeBefore(ctx, costCutoff, batchSize, budget.Slice(8))
	if err != nil {
		return result, err
	}
	durationBudget := budget.Slice(7)
	if DB.Migrator().HasTable(&ChannelMonitorMinuteDurationBucket{}) {
		for {
			if durationBudget.Exhausted() {
				result.Incomplete = true
				break
			}
			var ids []int64
			if err := DB.WithContext(ctx).
				Model(&ChannelMonitorMinuteDurationBucket{}).
				Where("minute_start < ?", durationBucketCutoff).
				Order("minute_start ASC, id ASC").
				Limit(batchSize).
				Pluck("id", &ids).Error; err != nil {
				return result, err
			}
			if len(ids) == 0 {
				break
			}
			deleted := DB.WithContext(ctx).Where("id IN ?", ids).Delete(&ChannelMonitorMinuteDurationBucket{})
			if deleted.Error != nil {
				return result, deleted.Error
			}
			result.DurationBucketRowsDeleted += deleted.RowsAffected
		}
	}

	deleteMetricRows := func(table any, cutoff int64, metricBudget ChannelMonitorCleanupBudget, rowsDeleted *int64) error {
		if !DB.Migrator().HasTable(table) {
			return nil
		}
		for {
			if metricBudget.Exhausted() {
				result.Incomplete = true
				break
			}
			var ids []int64
			if err := DB.WithContext(ctx).
				Model(table).
				Where("minute_start < ?", cutoff).
				Order("minute_start ASC, id ASC").
				Limit(batchSize).
				Pluck("id", &ids).Error; err != nil {
				return err
			}
			if len(ids) == 0 {
				break
			}
			deleted := DB.WithContext(ctx).Where("id IN ?", ids).Delete(table)
			if deleted.Error != nil {
				return deleted.Error
			}
			*rowsDeleted += deleted.RowsAffected
		}
		return nil
	}
	routeMetricBudget := budget.Slice(6)
	if err := deleteMetricRows(
		&ChannelMonitorMinuteRouteMetric{}, routeMetricCutoff, routeMetricBudget,
		&result.RouteMetricRowsDeleted,
	); err != nil {
		return result, err
	}
	apiKeyMetricBudget := budget.Slice(5)
	if err := deleteMetricRows(
		&ChannelMonitorMinuteAPIKeyMetric{}, apiKeyMetricCutoff, apiKeyMetricBudget,
		&result.APIKeyMetricRowsDeleted,
	); err != nil {
		return result, err
	}
	result.MinuteRowsDeleted = result.RouteMetricRowsDeleted + result.APIKeyMetricRowsDeleted
	if err := TrimChannelMonitorAggregationCoverage(ctx, routeMetricCutoff); err != nil {
		return result, err
	}
	// Failed and in-flight backfills still need both their source ledgers
	// and their detail projection. Reapply these guards on every batch.
	db := DB.WithContext(ctx)
	costs := db.Where("day_start < ?", costCutoff)
	hasCheckpoints := db.Migrator().HasTable(&ChannelMonitorCostBackfillCheckpoint{})
	hasReconciliations := db.Migrator().HasTable(&ChannelMonitorCostReconciliation{})
	if hasCheckpoints {
		costs = costs.Where("day_start NOT IN (?)", db.Model(&ChannelMonitorCostBackfillCheckpoint{}).
			Select("day_start").Where("status <> ?", ChannelMonitorCostBackfillStatusComplete))
	}
	if hasReconciliations {
		costs = costs.Where("day_start NOT IN (?)", db.Model(&ChannelMonitorCostReconciliation{}).
			Select("day_start").Where("status <> ?", ChannelMonitorCostReconciliationMatched))
	}
	tables := []struct {
		model   any
		deleted *int64
	}{
		{&ChannelTaskCostEvent{}, &result.TaskCostEventRowsDeleted},
		{&ChannelMonitorDailyCostDetail{}, &result.DailyCostDetailRowsDeleted},
		{&ChannelDailyAPIKeyCost{}, &result.APIKeyRowsDeleted},
		{&ChannelDailyCost{}, &result.ChannelRowsDeleted},
	}
	for i, table := range tables {
		if !db.Migrator().HasTable(table.model) {
			continue
		}
		n, incomplete, err := deleteRetentionBatches(
			costs, table.model, "id", "day_start ASC, id ASC", batchSize, budget.Slice(len(tables)+1-i),
		)
		*table.deleted = n
		if err != nil {
			return result, err
		}
		result.Incomplete = result.Incomplete || incomplete
	}
	if hasCheckpoints && hasReconciliations && !result.Incomplete {
		var incomplete bool
		result.BackfillPairsDeleted, incomplete, err = deleteCompletedCostBackfills(db, costCutoff, batchSize, budget)
		result.Incomplete = incomplete
	}
	return result, err
}

// A completed checkpoint and its matched reconciliation form one receipt.
// Keep orphaned or mismatched rows for investigation.
func deleteCompletedCostBackfills(db *gorm.DB, cutoff int64, batchSize int, budget ChannelMonitorCleanupBudget) (int64, bool, error) {
	var total int64
	for !budget.Exhausted() {
		var pairs []struct{ CheckpointID, ReconciliationID int64 }
		err := db.Transaction(func(tx *gorm.DB) error {
			if err := lockForUpdate(tx.Table("channel_monitor_cost_backfill_checkpoints AS c")).
				Select("c.id AS checkpoint_id, r.id AS reconciliation_id").
				Joins("JOIN channel_monitor_cost_reconciliations AS r ON r.batch_id = c.batch_id AND r.day_start = c.day_start").
				Where("c.day_start < ? AND c.status = ? AND r.status = ?", cutoff, ChannelMonitorCostBackfillStatusComplete, ChannelMonitorCostReconciliationMatched).
				Order("c.day_start, c.id").Limit(batchSize).Find(&pairs).Error; err != nil {
				return err
			}
			if len(pairs) == 0 {
				return nil
			}
			checkpoints := make([]int64, len(pairs))
			reconciliations := make([]int64, len(pairs))
			for i, pair := range pairs {
				checkpoints[i] = pair.CheckpointID
				reconciliations[i] = pair.ReconciliationID
			}
			if err := tx.Where("id IN ?", reconciliations).Delete(&ChannelMonitorCostReconciliation{}).Error; err != nil {
				return err
			}
			return tx.Where("id IN ?", checkpoints).Delete(&ChannelMonitorCostBackfillCheckpoint{}).Error
		})
		if err != nil {
			return total, false, err
		}
		total += int64(len(pairs))
		if len(pairs) < batchSize {
			return total, false, nil
		}
	}
	return total, true, nil
}
