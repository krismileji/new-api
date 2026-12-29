package model

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// Both the settings endpoint and the independent maintenance workers use
// these bounds. A malformed persisted value must never shorten retention.
type RetentionPolicy struct {
	Key            string
	DefaultDays    int
	MinDays        int
	AllowPermanent bool
}

var (
	MonitorEventRetention           = RetentionPolicy{"ChannelMonitorEventOutboxRetentionDays", 7, 3, false}
	CostEventRetention              = RetentionPolicy{"ChannelMonitorCostOutboxRetentionDays", 30, 7, false}
	QuotaDataRetention              = RetentionPolicy{"QuotaDataRetentionDays", 180, 1, true}
	AuditLogRetention               = RetentionPolicy{"AuditLogRetentionDays", 0, 90, true}
	SubscriptionPreConsumeRetention = RetentionPolicy{"SubscriptionPreConsumeRetentionDays", 7, 7, false}
)

func (p RetentionPolicy) Valid(days int) bool {
	return (p.AllowPermanent && days == 0) || (days >= p.MinDays && days <= 3650)
}

func (p RetentionPolicy) Parse(raw string) (int, error) {
	days, err := strconv.Atoi(raw)
	if err != nil || !p.Valid(days) {
		return 0, fmt.Errorf("数据保留配置 %s 无效", p.Key)
	}
	return days, nil
}

func (p RetentionPolicy) LoadDays(ctx context.Context) (int, error) {
	var option Option
	res := DB.WithContext(ctx).Where(QuotedMainKeyColumn()+" = ?", p.Key).Limit(1).Find(&option)
	if res.Error != nil {
		return 0, res.Error
	}
	if res.RowsAffected == 0 {
		return p.DefaultDays, nil
	}
	return p.Parse(option.Value)
}

// Recheck the full predicate on deletion, including lease and status guards.
// Restrict writes to the selected keys and yield large backlogs to the next run.
func deleteRetentionBatches(
	query *gorm.DB,
	table any,
	key, order string,
	batchSize int,
	budget ChannelMonitorCleanupBudget,
) (int64, bool, error) {
	const maxRowsPerRun = 5000
	var total int64
	eligible := query.Session(&gorm.Session{})
	for !budget.Exhausted() {
		limit := min(batchSize, maxRowsPerRun-int(total))
		if limit == 0 {
			return total, true, nil
		}
		var ids []int64
		if err := eligible.Model(table).Order(order).Limit(limit).Pluck(key, &ids).Error; err != nil {
			return total, false, err
		}
		if len(ids) == 0 {
			return total, false, nil
		}
		deleted := eligible.Where(key+" IN ?", ids).Delete(table)
		if deleted.Error != nil {
			return total, false, deleted.Error
		}
		total += deleted.RowsAffected
		if len(ids) < limit {
			return total, false, nil
		}
		if deleted.RowsAffected == 0 {
			return total, true, nil
		}
	}
	return total, true, nil
}

type ChannelMonitorSupplementalRetentionResult struct {
	EventOutboxRowsDeleted     int64 `json:"event_outbox_rows_deleted"`
	RequestStatsDayRowsDeleted int64 `json:"request_stats_day_rows_deleted"`
	QuotaDataRowsDeleted       int64 `json:"quota_data_rows_deleted"`
	AuditLogRowsDeleted        int64 `json:"audit_log_rows_deleted"`
	Incomplete                 bool  `json:"-"`
}

// Zero cutoffs opt out of report or audit deletion. Usage logs are never
// eligible, even when the audit store shares their database.
func DeleteChannelMonitorSupplementalHistory(
	ctx context.Context,
	eventCutoff, dailyCutoff, quotaCutoff, auditCutoff int64,
	batchSize int,
	budget ChannelMonitorCleanupBudget,
) (ChannelMonitorSupplementalRetentionResult, error) {
	var result ChannelMonitorSupplementalRetentionResult
	if eventCutoff <= 0 || dailyCutoff <= 0 || quotaCutoff < 0 || auditCutoff < 0 || batchSize <= 0 {
		return result, errors.New("历史数据清理边界或批量大小无效")
	}
	db := DB.WithContext(ctx)
	tables := []struct {
		db          *gorm.DB
		model       any
		key, column string
		cutoff      int64
		deleted     *int64
	}{
		{db.Where("lease_owner = ? AND lease_until = ?", "", 0), &ChannelMonitorEventOutbox{}, "id", "processed_at", eventCutoff, &result.EventOutboxRowsDeleted},
		{db.Where("status IN ?", []string{"completed", "skipped"}), &ChannelMonitorRequestStatsDay{}, "day_start", "day_start", dailyCutoff, &result.RequestStatsDayRowsDeleted},
		{db, &QuotaData{}, "id", "created_at", quotaCutoff, &result.QuotaDataRowsDeleted},
		{LOG_DB, &AuditLog{}, "id", "created_at", auditCutoff, &result.AuditLogRowsDeleted},
	}
	for i, table := range tables {
		if table.cutoff == 0 {
			continue
		}
		if table.db == nil {
			return result, errors.New("审计日志库不可用")
		}
		if _, audit := table.model.(*AuditLog); audit && common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
			return result, errors.New("ClickHouse 审计日志不支持按行清理")
		}
		if !table.db.Migrator().HasTable(table.model) {
			continue
		}
		query := table.db.WithContext(ctx).Where(table.column+" > ? AND "+table.column+" < ?", 0, table.cutoff)
		n, incomplete, err := deleteRetentionBatches(query, table.model, table.key, table.column, min(batchSize, 1000), budget.Slice(len(tables)-i))
		*table.deleted = n
		if err != nil {
			return result, err
		}
		result.Incomplete = result.Incomplete || incomplete
	}
	return result, nil
}
