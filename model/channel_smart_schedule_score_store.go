package model

import (
	"errors"
	"fmt"
	"slices"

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

func routeScoreStorage() string {
	return common.GetEnvOrDefaultString(routeScoreStorageEnv, "inline")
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
	mode := routeScoreStorage()
	switch mode {
	case "inline":
		if !db.Migrator().HasTable(&ChannelSmartScheduleRouteState{}) {
			return nil
		}
		var refs []int64
		if err := db.Model(&ChannelSmartScheduleRouteState{}).
			Where("last_schedule_score_details = ?", externalRouteScore).Limit(1).Pluck("id", &refs).Error; err != nil {
			return err
		}
		if len(refs) > 0 {
			return errors.New("智能调度评分明细已分表，请先使用双写模式还原旧列")
		}
		return nil
	case "dual", "split":
	default:
		return fmt.Errorf("%s 只允许 inline、dual 或 split", routeScoreStorageEnv)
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

func migrateRouteScores(db *gorm.DB, mode string) error {
	// Each batch is independently reversible. Never change the route revision,
	// score time or eligibility when moving its explanation between tables.
	const batchSize = 128
	var cursor int64
	for {
		var states []ChannelSmartScheduleRouteState
		err := db.Transaction(func(tx *gorm.DB) error {
			if err := lockForUpdate(tx).Select("id", "last_schedule_score_details").
				Where("id > ?", cursor).Order("id").Limit(batchSize).Find(&states).Error; err != nil {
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
			var splitIDs []int64
			for _, state := range states {
				if state.LastScheduleScoreDetails == externalRouteScore {
					if err := state.resolveScoreDetails(stored[state.Id]); err != nil {
						return err
					}
					if mode == "dual" {
						if err := tx.Model(&state).UpdateColumn("last_schedule_score_details", state.LastScheduleScoreDetails).Error; err != nil {
							return err
						}
					}
					continue
				}
				if state.LastScheduleScoreDetails != stored[state.Id] {
					if err := storeRouteScoreTx(tx, state.Id, state.LastScheduleScoreDetails); err != nil {
						return err
					}
				}
				if mode == "split" && state.LastScheduleScoreDetails != "" {
					splitIDs = append(splitIDs, state.Id)
				}
			}
			if len(splitIDs) > 0 {
				return tx.Model(&ChannelSmartScheduleRouteState{}).Where("id IN ?", splitIDs).
					UpdateColumn("last_schedule_score_details", externalRouteScore).Error
			}
			return nil
		})
		if err != nil || len(states) < batchSize {
			return err
		}
	}
}

func storeRouteScoreTx(tx *gorm.DB, id int64, details ChannelSmartScheduleScoreDetailsJSON) error {
	if details == "" {
		return tx.Where("route_id = ?", id).Delete(&channelSmartScheduleRouteScore{}).Error
	}
	return tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "route_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"details"}),
	}).Create(&channelSmartScheduleRouteScore{RouteID: id, Details: details}).Error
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
	return storeRouteScoreTx(tx, stored.Id, details)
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
