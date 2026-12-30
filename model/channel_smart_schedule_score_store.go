package model

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	routeScoreStorageEnv = "CHANNEL_SMART_SCHEDULE_SCORE_STORAGE"
	// A reference is different from a cleared score. Only a reference may
	// read the companion row, including during a rolling upgrade or rollback.
	externalRouteScore ChannelSmartScheduleScoreDetailsJSON = `{"external":true}`
)

type channelSmartScheduleRouteScore struct {
	RouteID int64                                `gorm:"primaryKey;autoIncrement:false"`
	Details ChannelSmartScheduleScoreDetailsJSON `gorm:"type:text;not null"`
}

// Mixed readers are installed before the first cache snapshot, including
// after an interrupted upgrade. Writers keep using the original column
// until the background worker verifies the historical scores.
const (
	scoreStorageInline uint32 = iota
	scoreStorageMixed
	scoreStorageSplit
)

var automaticRouteScoreState atomic.Uint32

func routeScoreStorage() string {
	mode := common.GetEnvOrDefaultString(routeScoreStorageEnv, "inline")
	if mode != "auto" {
		return mode
	}
	switch automaticRouteScoreState.Load() {
	case scoreStorageMixed:
		return "mixed"
	case scoreStorageSplit:
		return "split"
	}
	return "inline"
}

func (state *ChannelSmartScheduleRouteState) resolveScoreDetails(stored ChannelSmartScheduleScoreDetailsJSON) error {
	if state.LastScheduleScoreDetails != externalRouteScore {
		return nil
	}
	if stored == "" || stored == externalRouteScore {
		return fmt.Errorf("智能调度路由 %d 的分表评分明细缺失", state.Id)
	}
	state.LastScheduleScoreDetails = stored
	return nil
}

func initializeRouteScoreStorage(db *gorm.DB, master bool) error {
	mode := common.GetEnvOrDefaultString(routeScoreStorageEnv, "inline")
	switch mode {
	case "inline":
		if !db.Migrator().HasTable(&ChannelSmartScheduleRouteState{}) {
			return nil
		}
		return requireInlineRouteScores(db)
	case "auto":
		if !master {
			return errors.New("评分明细自动切换仅适用于单实例主节点，多节点请使用双写模式升级")
		}
		automaticRouteScoreState.Store(scoreStorageInline)
		if err := db.AutoMigrate(&channelSmartScheduleRouteScore{}); err != nil {
			if checkErr := requireInlineRouteScores(db); checkErr != nil {
				return errors.Join(err, checkErr)
			}
			common.SysError("智能调度评分明细表初始化失败，本次继续使用原列: " + err.Error())
			return nil
		}
		// A missing reference would prevent loading the routing cache. Check
		// only for broken links, without locking or copying historical rows.
		var missing []int64
		if err := db.Table("channel_smart_schedule_route_states AS r").
			Joins("LEFT JOIN channel_smart_schedule_route_scores AS s ON s.route_id = r.id").
			Where("r.last_schedule_score_details = ? AND (s.route_id IS NULL OR s.details = '' OR s.details = ?)", externalRouteScore, externalRouteScore).
			Limit(1).Pluck("r.id", &missing).Error; err != nil {
			return err
		}
		if len(missing) != 0 {
			return fmt.Errorf("智能调度路由 %d 的分表评分明细缺失", missing[0])
		}
		automaticRouteScoreState.Store(scoreStorageMixed)
		return nil
	case "dual", "split":
	default:
		return fmt.Errorf("%s 只允许 inline、auto、dual 或 split", routeScoreStorageEnv)
	}
	if !master {
		if !db.Migrator().HasTable(&channelSmartScheduleRouteScore{}) {
			return errors.New("智能调度评分明细表尚未初始化，请先启动主节点")
		}
		return nil
	}
	if err := db.AutoMigrate(&channelSmartScheduleRouteScore{}); err != nil {
		return err
	}
	return migrateRouteScores(db, mode)
}

// RunAutomaticRouteScoreMigration runs once after HTTP starts listening.
// Cancelling it leaves committed batches readable and resumable.
func RunAutomaticRouteScoreMigration(ctx context.Context) {
	if routeScoreStorage() != "mixed" {
		return
	}
	db := DB.WithContext(ctx)
	if err := migrateRouteScores(db, "auto"); err != nil {
		if ctx.Err() != nil {
			return
		}
		// Keep mixed reads even during rollback, so an old transaction can
		// still resolve references from its snapshot. Never undo live edits.
		if restoreErr := migrateRouteScores(db, "restore"); restoreErr != nil {
			if ctx.Err() == nil {
				common.SysError("智能调度评分明细还原未完成，保留兼容读取: " + errors.Join(err, restoreErr).Error())
			}
			return
		}
		common.SysError("智能调度评分明细自动分表失败，本次继续写入原列: " + err.Error())
		return
	}
	if ctx.Err() != nil {
		return
	}
	automaticRouteScoreState.Store(scoreStorageSplit)
	// A live rescore may have rewritten a row behind the cursor. After
	// switching new writes, sweep those inline scores once more.
	if err := migrateRouteScores(db, "auto"); err != nil {
		if ctx.Err() == nil {
			common.SysError("智能调度评分明细增量迁移未完成，保留兼容读取: " + err.Error())
		}
		return
	}
	common.SysLog("智能调度评分明细已校验，启用分表存储")
}

func requireInlineRouteScores(db *gorm.DB) error {
	var refs []int64
	if err := db.Model(&ChannelSmartScheduleRouteState{}).
		Where("last_schedule_score_details = ?", externalRouteScore).Limit(1).Pluck("id", &refs).Error; err != nil {
		return err
	}
	if len(refs) > 0 {
		return errors.New("智能调度评分明细已分表，请先使用双写模式还原旧列")
	}
	return nil
}

func migrateRouteScores(db *gorm.DB, mode string) error {
	// Each batch is independently reversible. Never change the route revision,
	// score time or eligibility when moving its explanation between tables.
	batchSize := 128
	background := mode == "auto" || mode == "restore"
	var cursor, through int64
	if background {
		batchSize = 32
		// Bound this pass even if routes are continuously created.
		var last ChannelSmartScheduleRouteState
		if err := db.Select("id").Order("id DESC").Limit(1).Find(&last).Error; err != nil {
			return err
		}
		through = last.Id
	}
	for {
		var candidates []int64
		if background {
			// Never lock the ranges scanned for candidates. Live traffic can
			// update or delete them; re-read their current values under lock.
			query := db.Model(&ChannelSmartScheduleRouteState{}).Where("id > ? AND id <= ?", cursor, through)
			if mode == "restore" {
				query = query.Where("last_schedule_score_details = ?", externalRouteScore)
			} else {
				query = query.Where("last_schedule_score_details <> '' AND last_schedule_score_details <> ?", externalRouteScore)
			}
			if err := query.Order("id").Limit(batchSize).Pluck("id", &candidates).Error; err != nil || len(candidates) == 0 {
				return err
			}
			cursor = candidates[len(candidates)-1]
		}
		// A busy route must not hold up other routing updates for the
		// database's full lock wait timeout.
		batchDB := db
		var cancel context.CancelFunc
		if background {
			var ctx context.Context
			ctx, cancel = context.WithTimeout(db.Statement.Context, time.Second)
			batchDB = db.WithContext(ctx)
		}
		var states []ChannelSmartScheduleRouteState
		err := batchDB.Transaction(func(tx *gorm.DB) error {
			query := lockForUpdate(tx).Select("id", "last_schedule_score_details")
			if background {
				query = query.Where("id IN ?", candidates)
			} else {
				query = query.Where("id > ?", cursor)
			}
			if err := query.Order("id").Limit(batchSize).Find(&states).Error; err != nil {
				return err
			}
			if len(states) == 0 {
				return nil
			}
			if !background {
				cursor = states[len(states)-1].Id
			}
			ids := make([]int64, len(states))
			for i := range states {
				ids[i] = states[i].Id
			}
			var scores []channelSmartScheduleRouteScore
			if err := lockForUpdate(tx).Where("route_id IN ?", ids).
				Order("route_id").Find(&scores).Error; err != nil {
				return err
			}
			stored := make(map[int64]ChannelSmartScheduleScoreDetailsJSON, len(scores))
			for _, score := range scores {
				stored[score.RouteID] = score.Details
			}
			var splitIDs, clearedIDs []int64
			var pending []channelSmartScheduleRouteScore
			for _, state := range states {
				if state.LastScheduleScoreDetails == externalRouteScore {
					if err := state.resolveScoreDetails(stored[state.Id]); err != nil {
						return err
					}
					if mode == "dual" || mode == "restore" {
						if err := tx.Model(&state).UpdateColumn("last_schedule_score_details", state.LastScheduleScoreDetails).Error; err != nil {
							return err
						}
					}
					continue
				}
				if mode == "restore" {
					continue
				}
				if state.LastScheduleScoreDetails == "" {
					if _, exists := stored[state.Id]; exists {
						clearedIDs = append(clearedIDs, state.Id)
					}
					continue
				}
				if state.LastScheduleScoreDetails != stored[state.Id] {
					pending = append(pending, channelSmartScheduleRouteScore{RouteID: state.Id, Details: state.LastScheduleScoreDetails})
				}
				if mode == "split" || mode == "auto" {
					splitIDs = append(splitIDs, state.Id)
				}
			}
			if len(clearedIDs) > 0 {
				if err := tx.Where("route_id IN ?", clearedIDs).Delete(&channelSmartScheduleRouteScore{}).Error; err != nil {
					return err
				}
			}
			if len(pending) > 0 {
				if err := upsertRouteScoresTx(tx, pending); err != nil {
					return err
				}
			}
			if mode == "auto" && len(splitIDs) > 0 {
				// Compare exact bytes in Go, independent of database collation.
				var copied []channelSmartScheduleRouteScore
				if err := tx.Where("route_id IN ?", splitIDs).Find(&copied).Error; err != nil {
					return err
				}
				clear(stored)
				for _, score := range copied {
					stored[score.RouteID] = score.Details
				}
				for _, state := range states {
					if state.LastScheduleScoreDetails != externalRouteScore && state.LastScheduleScoreDetails != stored[state.Id] {
						return fmt.Errorf("智能调度路由 %d 的评分明细复制校验失败", state.Id)
					}
				}
			}
			if len(splitIDs) > 0 {
				result := tx.Model(&ChannelSmartScheduleRouteState{}).Where("id IN ?", splitIDs).
					UpdateColumn("last_schedule_score_details", externalRouteScore)
				if result.Error != nil {
					return result.Error
				}
				if result.RowsAffected != int64(len(splitIDs)) {
					return errors.New("智能调度评分明细切换行数不匹配")
				}
			}
			return nil
		})
		if cancel != nil {
			cancel()
		}
		if err != nil || !background && len(states) < batchSize {
			return err
		}
		if background {
			if len(candidates) < batchSize || cursor >= through {
				return nil
			}
			// Yield between commits, never while holding route locks.
			select {
			case <-db.Statement.Context.Done():
				return db.Statement.Context.Err()
			case <-time.After(25 * time.Millisecond):
			}
		}
	}
}

func upsertRouteScoresTx(tx *gorm.DB, scores []channelSmartScheduleRouteScore) error {
	return tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "route_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"details"}),
	}).Create(&scores).Error
}

// The caller holds the physical route lock. Partial health updates bypass
// this function and never read or write the score table.
func saveChannelSmartScheduleRouteStateTx(tx *gorm.DB, state *ChannelSmartScheduleRouteState) error {
	mode := routeScoreStorage()
	details := state.LastScheduleScoreDetails
	// Clearing a score must also remove any copy from an earlier batch.
	if mode == "inline" || details == externalRouteScore || mode == "mixed" && details != "" {
		return tx.Save(state).Error
	}
	stored := *state
	if mode == "split" && details != "" {
		stored.LastScheduleScoreDetails = externalRouteScore
	}
	if err := tx.Save(&stored).Error; err != nil {
		return err
	}
	state.Id = stored.Id
	if details == "" {
		return tx.Where("route_id = ?", stored.Id).Delete(&channelSmartScheduleRouteScore{}).Error
	}
	return upsertRouteScoresTx(tx, []channelSmartScheduleRouteScore{{RouteID: stored.Id, Details: details}})
}

// Fetch both parts in one statement so a concurrent full scoring run cannot
// mix an old score with a newer explanation. No per-route lookups.
func loadScoredRouteStates(query *gorm.DB, states *[]ChannelSmartScheduleRouteState) error {
	if routeScoreStorage() == "inline" {
		return query.Find(states).Error
	}
	var rows []struct {
		ChannelSmartScheduleRouteState
		StoredDetails ChannelSmartScheduleScoreDetailsJSON
	}
	if err := query.Model(&ChannelSmartScheduleRouteState{}).
		Select("channel_smart_schedule_route_states.*, scores.details AS stored_details").
		Joins("LEFT JOIN channel_smart_schedule_route_scores AS scores ON scores.route_id = channel_smart_schedule_route_states.id").
		Find(&rows).Error; err != nil {
		return err
	}
	result := make([]ChannelSmartScheduleRouteState, len(rows))
	for i, row := range rows {
		state := row.ChannelSmartScheduleRouteState
		if err := state.resolveScoreDetails(row.StoredDetails); err != nil {
			return err
		}
		result[i] = state
	}
	*states = result
	return nil
}

// Keep the same locked set for both deletes, even if a route is re-created.
func deleteScheduleRouteStatesTx(tx *gorm.DB, condition string, args ...any) (bool, error) {
	if !tx.Migrator().HasTable(&ChannelSmartScheduleRouteState{}) {
		return false, nil
	}
	query := tx.Model(&ChannelSmartScheduleRouteState{}).Where(condition, args...)
	if routeScoreStorage() == "inline" {
		result := query.Delete(&ChannelSmartScheduleRouteState{})
		return result.RowsAffected > 0, result.Error
	}
	var ids []int64
	if err := lockForUpdate(query).Order("id").Pluck("id", &ids).Error; err != nil {
		return false, err
	}
	for batch := range slices.Chunk(ids, 500) {
		if err := tx.Where("route_id IN ?", batch).Delete(&channelSmartScheduleRouteScore{}).Error; err != nil {
			return false, err
		}
		if err := tx.Where("id IN ?", batch).Delete(&ChannelSmartScheduleRouteState{}).Error; err != nil {
			return false, err
		}
	}
	return len(ids) > 0, nil
}
