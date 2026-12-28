package model

import (
	"strconv"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestScheduleCanReadOptionsDuringPricingRefresh(t *testing.T) {
	setupChannelMonitorOptionTestDB(t, "{}", "{}")
	selfUse := operation_setting.SelfUseModeEnabled
	t.Cleanup(func() { operation_setting.SelfUseModeEnabled = selfUse })
	modes, err := common.Marshal(billing_setting.GetBillingModeCopy())
	require.NoError(t, err)
	for _, option := range []Option{
		{Key: "billing_setting.billing_mode", Value: string(modes)},
		{Key: "SelfUseModeEnabled", Value: strconv.FormatBool(!selfUse)},
	} {
		t.Run(option.Key, func(t *testing.T) {
			// A pricing refresh may be waiting for the channel snapshot writer.
			// That writer must still be able to read the new options.
			updatePricingLock.Lock()
			done := make(chan error, 1)
			go func() { done <- updateOptionMapFromDatabase(option.Key, option.Value) }()
			assert.Eventually(t, func() bool {
				if !common.OptionMapRWMutex.TryRLock() {
					return false
				}
				defer common.OptionMapRWMutex.RUnlock()
				return common.OptionMap[option.Key] == option.Value
			}, 2*time.Second, time.Millisecond)
			updatePricingLock.Unlock()
			require.NoError(t, <-done)
		})
	}
}

func TestUpdateOptionMapFromDatabaseReloadsLatestChannelMonitorValue(t *testing.T) {
	db := setupChannelMonitorOptionTestDB(t, `{"vip":1}`, `{}`)
	const key = ChannelMonitorSmartSchedulePerformanceWindowOption
	require.NoError(t, db.Create(&Option{Key: key, Value: "60"}).Error)
	require.NoError(t, db.Model(&Option{}).Where(&Option{Key: key}).Update("value", "120").Error)

	require.NoError(t, updateOptionMapFromDatabase(key, "60"))
	common.OptionMapRWMutex.RLock()
	value := common.OptionMap[key]
	common.OptionMapRWMutex.RUnlock()
	assert.Equal(t, "120", value)
}

func TestUpdateOptionMapFromDatabaseReloadsLatestGroupRatio(t *testing.T) {
	db := setupChannelMonitorOptionTestDB(t, `{"vip":1}`, `{}`)
	require.NoError(t, db.Model(&Option{}).
		Where(&Option{Key: "GroupRatio"}).
		Update("value", `{"vip":2}`).Error)

	require.NoError(t, updateOptionMapFromDatabase("GroupRatio", `{"vip":1}`))
	assert.Equal(t, 2.0, ratio_setting.GetGroupRatio("vip"))
	common.OptionMapRWMutex.RLock()
	value := common.OptionMap["GroupRatio"]
	common.OptionMapRWMutex.RUnlock()
	assert.JSONEq(t, `{"vip":2}`, value)
}
