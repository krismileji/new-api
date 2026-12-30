package model

import (
	"errors"
	"fmt"
	"slices"
	"sync/atomic"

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

// Only the startup migration can enable split writes in auto mode. Keep
// the configured mode intact so a later process can retry a failed upgrade.
var automaticRouteScoresReady atomic.Bool

func routeScoreStorage() string {
	mode := common.GetEnvOrDefaultString(routeScoreStorageEnv, "inline")
	if mode != "auto" {
		return mode
	}
	if automaticRouteScoresReady.Load() {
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
		automaticRouteScoresReady.Store(false)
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
	err := db.AutoMigrate(&channelSmartScheduleRouteScore{})
	if err == nil {
		err = migrateRouteScores(db, mode)
	}
	if mode != "auto" {
		return err
	}
	if err == nil {
		automaticRouteScoresReady.Store(true)
		common.SysLog("智能调度评分明细已校验，启用分表存储")
		return nil
	}
	// Earlier batches may already have committed, including after a lost
	// COMMIT reply. Restore only references, never copy stale companion
	// values over an inline score or a cleared score.
	if restoreErr := migrateRouteScores(db, "restore"); restoreErr != nil {
		return errors.Join(err, fmt.Errorf("还原智能调度评分明细失败: %w", restoreErr))
	}
	if checkErr := requireInlineRouteScores(db); checkErr != nil {
		return errors.Join(err, checkErr)
	}
	common.SysError("智能调度评分明细自动分表失败，本次继续使用原列: " + err.Error())
	return nil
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
	const batchSize = 128
	var cursor int64
	for {
		var states []ChannelSmartScheduleRouteState
		err := db.Transaction(func(tx *gorm.DB) error {
			query := lockForUpdate(tx).Select("id", "last_schedule_score_details").Where("id > ?", cursor)
			if mode == "restore" {
				query = query.Where("last_schedule_score_details = ?", externalRouteScore)
			}
			if err := query.Order("id").Limit(batchSize).Find(&states).Error; err != nil {
				return err
			}
			if len(states) == 0 {
				return nil
			}
			cursor = states[len(states)-1].Id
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
		if err != nil || len(states) < batchSize {
			return err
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
	if mode == "inline" || details == externalRouteScore {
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
