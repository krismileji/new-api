package model

import (
	"errors"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// An enabled channel lists a group with no abilities rows, as after a failed
// abilities write or a direct table edit.
func TestInitChannelCacheRoutesGroupMissingFromAbilities(t *testing.T) {
	resetPricingEndpointTestTables(t)
	require.NoError(t, DB.Create(&Channel{
		Id: 1, Key: "k", Status: common.ChannelStatusEnabled,
		Name: "c1", Group: "default,extra", Models: "m",
	}).Error)
	insertPricingEndpointAbility(t, 1, "m")

	require.NotPanics(t, InitChannelCache)

	// Smart scheduling only admits routes backed by an enabled ability.
	assert.True(t, IsChannelEnabledForGroupModel("default", "m", 1))
	assert.False(t, IsChannelEnabledForGroupModel("extra", "m", 1))

	// The fallback cache uses the groups declared on the channel.
	channelSyncLock.Lock()
	smartRoutes := channelSmartScheduleRouteCache
	channelSmartScheduleRouteCache = nil
	channelSyncLock.Unlock()
	t.Cleanup(func() {
		channelSyncLock.Lock()
		channelSmartScheduleRouteCache = smartRoutes
		channelSyncLock.Unlock()
	})
	assert.True(t, IsChannelEnabledForGroupModel("default", "m", 1))
	assert.True(t, IsChannelEnabledForGroupModel("extra", "m", 1))
}

// Channels and abilities share a transaction. A move must become visible
// only after both tables have been read successfully.
func TestInitChannelCacheKeepsCacheWhenAbilitiesQueryFails(t *testing.T) {
	resetPricingEndpointTestTables(t)
	ch := &Channel{Id: 1, Key: "k", Status: common.ChannelStatusEnabled, Name: "c1", Group: "solo", Models: "m"}
	require.NoError(t, ch.Insert())
	InitChannelCache()
	require.True(t, IsChannelEnabledForGroupModel("solo", "m", 1))

	require.NoError(t, (&Channel{Id: 1, Group: "default"}).Update())

	failed := false
	require.NoError(t, DB.Callback().Query().Before("gorm:query").Register("test:fail_abilities", func(db *gorm.DB) {
		if _, ok := db.Statement.Dest.(*[]*Ability); ok && !failed {
			failed = true
			_ = db.AddError(errors.New("abilities read failed"))
		}
	}))
	t.Cleanup(func() { require.NoError(t, DB.Callback().Query().Remove("test:fail_abilities")) })

	require.NotPanics(t, InitChannelCache)
	require.True(t, failed)
	assert.True(t, IsChannelEnabledForGroupModel("solo", "m", 1))
	assert.False(t, IsChannelEnabledForGroupModel("default", "m", 1))

	InitChannelCache()
	assert.False(t, IsChannelEnabledForGroupModel("solo", "m", 1))
	assert.True(t, IsChannelEnabledForGroupModel("default", "m", 1))
}

func TestInitChannelCacheKeepsCacheWhenChannelsQueryFails(t *testing.T) {
	resetPricingEndpointTestTables(t)
	ch := &Channel{Id: 1, Key: "k", Status: common.ChannelStatusEnabled, Name: "c1", Group: "default", Models: "m"}
	require.NoError(t, ch.Insert())
	InitChannelCache()
	require.True(t, IsChannelEnabledForGroupModel("default", "m", 1))

	failed := false
	require.NoError(t, DB.Callback().Query().Before("gorm:query").Register("test:fail_channels", func(db *gorm.DB) {
		if _, ok := db.Statement.Dest.(*[]*Channel); ok {
			failed = true
			_ = db.AddError(errors.New("channels read failed"))
		}
	}))
	t.Cleanup(func() { require.NoError(t, DB.Callback().Query().Remove("test:fail_channels")) })

	require.NotPanics(t, InitChannelCache)
	require.True(t, failed)
	assert.True(t, IsChannelEnabledForGroupModel("default", "m", 1))
}
