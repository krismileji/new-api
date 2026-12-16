package model

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// ChannelMonitorVariableGroup owns requests and their current credentials.
// Channels store only a variable_group_id in their custom configuration.
type ChannelMonitorVariableGroup struct {
	ID             int    `gorm:"primaryKey" json:"id"`
	Name           string `gorm:"size:80;not null" json:"name"`
	BaseURL        string `gorm:"type:text;not null" json:"base_url"`
	Proxy          string `gorm:"type:text" json:"-"`
	RequestTimeout int    `json:"request_timeout"`
	Config         string `gorm:"type:text;not null" json:"-"`
	Revision       int64  `gorm:"not null" json:"revision"`
}

var ErrChannelMonitorVariableGroupChanged = errors.New("共享请求与变量已变更，请重新打开配置后重试")

type variableGroupLeaseConflict struct {
	accountID int
	taskID    string
}

func (conflict *variableGroupLeaseConflict) Error() string {
	if conflict.accountID > 0 {
		return "引用此共享配置的上游账户正在执行，请稍后重试"
	}
	return "引用此共享配置的上游自动任务正在执行，请稍后重试"
}

func (conflict *variableGroupLeaseConflict) leaseUntil(ctx context.Context) (int64, error) {
	if conflict.accountID > 0 {
		account, err := GetChannelMonitorUpstreamAccount(ctx, conflict.accountID)
		return account.LeaseUntil, err
	}
	task, err := GetUpstreamAutomation(ctx, conflict.taskID)
	if err != nil {
		return 0, err
	}
	var state UpstreamAutomationState
	if err := common.UnmarshalJsonStr(task.State, &state); err != nil {
		return 0, err
	}
	return state.LeaseUntil, nil
}

func GetChannelMonitorVariableGroup(ctx context.Context, id int) (ChannelMonitorVariableGroup, error) {
	var group ChannelMonitorVariableGroup
	err := DB.WithContext(ctx).First(&group, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return group, errors.New("共享请求与变量不存在，请重新选择")
	}
	return group, err
}

func ListChannelMonitorVariableGroups(ctx context.Context) ([]ChannelMonitorVariableGroup, error) {
	groups := make([]ChannelMonitorVariableGroup, 0)
	err := DB.WithContext(ctx).Order("id ASC").Find(&groups).Error
	return groups, err
}

func channelMonitorVariableGroupID(raw string) (int, error) {
	if raw == "" {
		return 0, nil
	}
	var config struct {
		VariableGroupID int `json:"variable_group_id"`
	}
	err := common.UnmarshalJsonStr(raw, &config)
	return config.VariableGroupID, err
}

// Lock the referenced group before channel rows, matching the edit/delete lock
// order so a channel cannot acquire a reference to a concurrently deleted group.
func lockChannelMonitorVariableGroupReference(tx *gorm.DB, upstreamType, raw string, revision int64) error {
	if upstreamType != "custom" {
		return nil
	}
	id, err := channelMonitorVariableGroupID(raw)
	if err != nil || id == 0 {
		return err
	}
	var group ChannelMonitorVariableGroup
	if err := lockForUpdate(tx).First(&group, id).Error; err != nil {
		return errors.New("共享请求与变量不存在，请重新选择")
	}
	if revision > 0 && group.Revision != revision {
		return ErrChannelMonitorVariableGroupChanged
	}
	return nil
}

// SaveChannelMonitorVariableGroup compares the full saved row, including
// refreshed values, so an editor cannot overwrite credentials refreshed since
// it read them. validate protects all referencing channels and automations.
func SaveChannelMonitorVariableGroup(ctx context.Context, group *ChannelMonitorVariableGroup, expected *ChannelMonitorVariableGroup, validate func([]ChannelRatioMonitor, []SystemTask) error) error {
	err := commitChannelMonitorVariableGroup(ctx, group, expected, validate)
	var conflict *variableGroupLeaseConflict
	if !errors.As(err, &conflict) {
		return err
	}
	// Wait outside the transaction and channelStatusLock. Poll only the busy
	// reference, then revalidate the original group and all references on commit.
	waitCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-waitCtx.Done():
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return conflict
		case <-ticker.C:
		}
		until, err := conflict.leaseUntil(waitCtx)
		if waitCtx.Err() != nil {
			continue
		}
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if until > common.GetTimestamp() {
			continue
		}
		err = commitChannelMonitorVariableGroup(ctx, group, expected, validate)
		if !errors.As(err, &conflict) {
			return err
		}
	}
}

func commitChannelMonitorVariableGroup(ctx context.Context, group *ChannelMonitorVariableGroup, expected *ChannelMonitorVariableGroup, validate func([]ChannelRatioMonitor, []SystemTask) error) error {
	channelStatusLock.Lock()
	defer channelStatusLock.Unlock()
	return DB.WithContext(ctx).Session(&gorm.Session{Logger: DB.Logger.LogMode(logger.Silent)}).Transaction(func(tx *gorm.DB) error {
		if group.ID == 0 {
			group.Revision = 1
			return tx.Create(group).Error
		}
		var current ChannelMonitorVariableGroup
		if err := lockForUpdate(tx).First(&current, group.ID).Error; err != nil {
			return err
		}
		if expected == nil || current != *expected || group.Revision != current.Revision || current.Revision == math.MaxInt64 {
			return ErrChannelMonitorVariableGroupChanged
		}
		automations, err := upstreamAutomationVariableGroupReferences(tx, group.ID, true)
		if err != nil {
			return err
		}
		monitors, err := channelMonitorVariableGroupReferences(tx, group.ID)
		if err != nil {
			return err
		}
		if err := validate(monitors, automations); err != nil {
			return err
		}
		for _, task := range automations {
			var state UpstreamAutomationState
			if err := common.UnmarshalJsonStr(task.State, &state); err != nil {
				return err
			}
			if state.Revision == math.MaxInt64 {
				return errors.New("引用此共享配置的上游自动任务修订号已达上限")
			}
			if state.LeaseUntil > common.GetTimestamp() {
				return &variableGroupLeaseConflict{taskID: task.TaskID}
			}
			state.Revision++
			state.NextCheck, state.Status, state.Message = 0, "waiting", "共享凭据配置已更新，等待检查"
			encoded, err := common.Marshal(state)
			if err != nil {
				return err
			}
			if err := tx.Model(&task).Updates(map[string]any{"state": string(encoded), "updated_at": common.GetTimestamp()}).Error; err != nil {
				return err
			}
		}
		for _, monitor := range monitors {
			if monitor.ChannelId == 0 {
				continue
			}
			if monitor.UpstreamRevision == math.MaxInt64 {
				return ErrChannelRatioMonitorConfigChanged
			}
			if err := tx.Model(&ChannelRatioMonitor{}).Where("channel_id = ?", monitor.ChannelId).
				Update("upstream_revision", gorm.Expr("upstream_revision + ?", 1)).Error; err != nil {
				return err
			}
		}
		group.Revision++
		return tx.Save(group).Error
	})
}

func channelMonitorVariableGroupReferences(tx *gorm.DB, id int) ([]ChannelRatioMonitor, error) {
	var monitors []ChannelRatioMonitor
	if err := tx.Where("upstream_type = ?", "custom").Find(&monitors).Error; err != nil {
		return nil, err
	}
	references := make([]ChannelRatioMonitor, 0)
	for _, monitor := range monitors {
		groupID, err := channelMonitorVariableGroupID(monitor.CustomUpstreamConfig)
		if err != nil {
			return nil, errors.New("渠道自定义配置无效，无法检查共享变量引用")
		}
		if groupID == id {
			references = append(references, monitor)
		}
	}
	// Also validate the canonical balance request of accounts with no members.
	// These synthetic monitors are only validation inputs, never channel writes.
	if tx.Migrator().HasTable(&ChannelMonitorUpstreamAccount{}) {
		var accounts []ChannelMonitorUpstreamAccount
		if err := tx.Find(&accounts).Error; err != nil {
			return nil, err
		}
		for _, account := range accounts {
			settings, err := account.MonitorSettings()
			if err != nil {
				return nil, err
			}
			groupID, err := channelMonitorVariableGroupID(settings.CustomUpstreamConfig)
			if err != nil {
				return nil, err
			}
			if groupID != id {
				continue
			}
			if account.LeaseUntil > common.GetTimestamp() {
				return nil, &variableGroupLeaseConflict{accountID: account.ID}
			}
			var monitor ChannelRatioMonitor
			if err := settings.Apply(&monitor); err != nil {
				return nil, err
			}
			references = append(references, monitor)
		}
	}
	return references, nil
}

func DeleteChannelMonitorVariableGroup(ctx context.Context, id int, revision int64) error {
	channelStatusLock.Lock()
	defer channelStatusLock.Unlock()
	return DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var group ChannelMonitorVariableGroup
		if err := lockForUpdate(tx).First(&group, id).Error; err != nil {
			return err
		}
		if group.Revision != revision {
			return ErrChannelMonitorVariableGroupChanged
		}
		references, err := channelMonitorVariableGroupReferences(tx, id)
		if err != nil {
			return err
		}
		if len(references) > 0 {
			return errors.New("共享配置仍被渠道引用，请先解除引用后再删除")
		}
		automations, err := upstreamAutomationVariableGroupReferences(tx, id, false)
		if err != nil {
			return err
		}
		if len(automations) > 0 {
			return errors.New("共享配置仍被上游自动任务引用，请先解除引用后再删除")
		}
		return tx.Delete(&group).Error
	})
}

func RefreshChannelMonitorVariableGroup(ctx context.Context, expected ChannelMonitorVariableGroup, config string) error {
	channelStatusLock.Lock()
	defer channelStatusLock.Unlock()
	return DB.WithContext(ctx).Session(&gorm.Session{Logger: DB.Logger.LogMode(logger.Silent)}).Transaction(func(tx *gorm.DB) error {
		var current ChannelMonitorVariableGroup
		if err := lockForUpdate(tx).First(&current, expected.ID).Error; err != nil {
			return err
		}
		if current != expected {
			return ErrChannelMonitorVariableGroupChanged
		}
		return tx.Model(&current).Update("config", config).Error
	})
}
