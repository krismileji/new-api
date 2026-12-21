package model

import (
	"context"
	"fmt"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

	"gorm.io/gorm"
)

const ChannelMonitorEconomicRevisionOption = "ChannelMonitorEconomicRevision"

type ChannelSmartScheduleEconomicSnapshot struct {
	Revision    string
	Monitors    []ChannelRatioMonitor
	GroupRatios map[string]float64
}

type channelMonitorEconomicRevisionLock struct {
	available bool
}

func lockChannelMonitorEconomicRevisionTx(tx *gorm.DB) (channelMonitorEconomicRevisionLock, error) {
	if !hasChannelSmartScheduleOptionTable(tx) {
		return channelMonitorEconomicRevisionLock{}, nil
	}
	_, err := lockChannelMonitorOptionsTx(tx, map[string]string{
		ChannelMonitorEconomicRevisionOption: "",
	})
	if err != nil {
		return channelMonitorEconomicRevisionLock{}, err
	}
	return channelMonitorEconomicRevisionLock{available: true}, nil
}

func (lock channelMonitorEconomicRevisionLock) bump(tx *gorm.DB) error {
	if !lock.available {
		return nil
	}
	return saveLockedChannelMonitorOptionsTx(tx, map[string]string{
		ChannelMonitorEconomicRevisionOption: common.GetUUID(),
	})
}

func lockChannelSmartScheduleRevisionsTx(tx *gorm.DB) (controlRevision string, economicRevision string, err error) {
	if !hasChannelSmartScheduleOptionTable(tx) {
		return "", "", nil
	}
	options, err := lockChannelMonitorOptionsTx(tx, map[string]string{
		ChannelMonitorEconomicRevisionOption:      "",
		ChannelSmartScheduleControlRevisionOption: "",
	})
	if err != nil {
		return "", "", err
	}
	return options[ChannelSmartScheduleControlRevisionOption].Value,
		options[ChannelMonitorEconomicRevisionOption].Value,
		nil
}

func GetChannelMonitorEconomicRevision() (string, error) {
	if !hasChannelSmartScheduleOptionTable(DB) {
		return "", nil
	}
	revision := ""
	err := DB.Transaction(func(tx *gorm.DB) error {
		options, lockErr := lockChannelMonitorOptionsTx(tx, map[string]string{
			ChannelMonitorEconomicRevisionOption: "",
		})
		if lockErr != nil {
			return lockErr
		}
		revision = options[ChannelMonitorEconomicRevisionOption].Value
		return nil
	})
	if err != nil {
		return "", err
	}
	return revision, nil
}

func UpdateChannelMonitorGroupRatioOption(value string) error {
	if err := ratio_setting.CheckGroupRatio(value); err != nil {
		return err
	}
	channelMonitorOptionMu.Lock()
	defer channelMonitorOptionMu.Unlock()

	committedValues := map[string]string{"GroupRatio": value}
	err := DB.Transaction(func(tx *gorm.DB) error {
		options, lockErr := lockChannelMonitorOptionsTx(tx, map[string]string{
			ChannelMonitorEconomicRevisionOption: "",
			"GroupRatio":                         ratio_setting.GroupRatio2JSONString(),
		})
		if lockErr != nil {
			return lockErr
		}
		if options["GroupRatio"].Value != value {
			committedValues[ChannelMonitorEconomicRevisionOption] = common.GetUUID()
		}
		return saveLockedChannelMonitorOptionsTx(tx, committedValues)
	})
	if err != nil {
		return err
	}
	if err := refreshChannelMonitorOptions(committedValues); err != nil {
		return err
	}
	InvalidateChannelSmartScheduleReadModel()
	return nil
}

func GetChannelSmartScheduleEconomicSnapshot() (snapshot ChannelSmartScheduleEconomicSnapshot, err error) {
	return GetChannelSmartScheduleEconomicSnapshotWithContext(context.Background())
}

func GetChannelSmartScheduleEconomicSnapshotWithContext(
	ctx context.Context,
) (snapshot ChannelSmartScheduleEconomicSnapshot, err error) {
	if channelSmartScheduleUseSharedReadModel() {
		return channelSmartScheduleSharedEconomics()
	}
	return GetChannelSmartScheduleEconomicSnapshotForRefresh(ctx)
}

// GetChannelSmartScheduleEconomicSnapshotForRefresh bypasses the published
// read model when calculating a new guarded scheduling update. Pool refreshes
// can restrict the monitors without narrowing the global revision guard.
func GetChannelSmartScheduleEconomicSnapshotForRefresh(ctx context.Context, channelIDs ...int) (snapshot ChannelSmartScheduleEconomicSnapshot, err error) {
	if ctx == nil {
		ctx = context.Background()
	}
	db := DB.WithContext(ctx)
	ratioSeed, err := common.Marshal(ratio_setting.GetGroupRatioCopy())
	if err != nil {
		return snapshot, err
	}
	loadMonitors := func(tx *gorm.DB) error {
		query := tx.Select("channel_id", "ratio", "cost_conversion", "updated_time")
		if channelIDs != nil {
			query = query.Where("channel_id IN ?", channelIDs)
		}
		return query.Find(&snapshot.Monitors).Error
	}
	if !hasChannelSmartScheduleOptionTable(db) {
		snapshot.GroupRatios = ratio_setting.GetGroupRatioCopy()
		err = loadMonitors(db)
		return snapshot, err
	}

	err = db.Transaction(func(tx *gorm.DB) error {
		options, lockErr := lockChannelMonitorOptionsTx(tx, map[string]string{
			ChannelMonitorEconomicRevisionOption: "",
			"GroupRatio":                         string(ratioSeed),
		})
		if lockErr != nil {
			return lockErr
		}
		snapshot.Revision = options[ChannelMonitorEconomicRevisionOption].Value
		if unmarshalErr := common.UnmarshalJsonStr(options["GroupRatio"].Value, &snapshot.GroupRatios); unmarshalErr != nil {
			return fmt.Errorf("解析 GroupRatio 失败: %w", unmarshalErr)
		}
		if snapshot.GroupRatios == nil {
			snapshot.GroupRatios = map[string]float64{}
		}
		return loadMonitors(tx)
	})
	return snapshot, err
}
