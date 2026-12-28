package service

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/cachex"
	"github.com/QuantumNous/new-api/setting/operation_setting"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func setupLogicalAffinityCooldownTest(t *testing.T, dialects ...gorm.Dialector) *gorm.DB {
	t.Helper()
	originalDB := model.DB
	originalLogDB := model.LOG_DB
	originalMemoryCacheEnabled := common.MemoryCacheEnabled
	originalMainDatabaseType := common.MainDatabaseType()
	originalLogDatabaseType := common.LogDatabaseType()
	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	var dialect gorm.Dialector = sqlite.Open(dsn)
	if len(dialects) > 0 {
		dialect = dialects[0]
	}
	db, err := gorm.Open(dialect, &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	t.Setenv(model.ChannelLogicalGroupGlobalEnableEnv, "true")
	require.NoError(t, db.AutoMigrate(
		&model.Channel{},
		&model.Ability{},
		&model.ChannelSmartScheduleRouteState{},
		&model.ChannelSmartScheduleGroupPause{},
		&model.ChannelLogicalGroup{},
		&model.ChannelLogicalGroupMember{},
	))
	if dialect.Name() != "sqlite" {
		db = db.Begin()
		require.NoError(t, db.Error)
		t.Cleanup(func() { require.NoError(t, db.Rollback().Error) })
	}
	model.DB, model.LOG_DB = db, db
	common.MemoryCacheEnabled = false
	dbType := common.DatabaseType(dialect.Name())
	common.SetDatabaseTypes(dbType, dbType)

	common.OptionMapRWMutex.Lock()
	if common.OptionMap == nil {
		common.OptionMap = make(map[string]string)
	}
	originalEnabled, hadEnabled := common.OptionMap["ChannelMonitorSmartScheduleEnabled"]
	originalPolicies, hadPolicies := common.OptionMap[model.ChannelMonitorSmartScheduleGroupPoliciesOption]
	common.OptionMap["ChannelMonitorSmartScheduleEnabled"] = "true"
	common.OptionMap[model.ChannelMonitorSmartScheduleGroupPoliciesOption] = `[{"group":"vip","models":["model-a"]}]`
	common.OptionMapRWMutex.Unlock()
	ClearChannelRateLimitCooldowns()

	t.Cleanup(func() {
		ClearChannelRateLimitCooldowns()
		common.OptionMapRWMutex.Lock()
		if hadEnabled {
			common.OptionMap["ChannelMonitorSmartScheduleEnabled"] = originalEnabled
		} else {
			delete(common.OptionMap, "ChannelMonitorSmartScheduleEnabled")
		}
		if hadPolicies {
			common.OptionMap[model.ChannelMonitorSmartScheduleGroupPoliciesOption] = originalPolicies
		} else {
			delete(common.OptionMap, model.ChannelMonitorSmartScheduleGroupPoliciesOption)
		}
		common.OptionMapRWMutex.Unlock()
		model.DB = originalDB
		model.LOG_DB = originalLogDB
		common.MemoryCacheEnabled = originalMemoryCacheEnabled
		common.SetDatabaseTypes(originalMainDatabaseType, originalLogDatabaseType)
	})
	// Initialize dialect-specific column names for uncached channel selection.
	t.Setenv("LOG_SQL_DSN", "")
	require.NoError(t, model.InitLogDB())
	return db
}

func seedLogicalAffinityCooldownTest(t *testing.T, db *gorm.DB, firstStability string) {
	t.Helper()
	logicalID := int64(9800)
	priority := int64(100)
	require.NoError(t, db.Create(&model.ChannelLogicalGroup{
		Id: logicalID, Name: "affinity-cooldown",
		Status: model.ChannelLogicalGroupStatusEnabled, Revision: 1,
	}).Error)
	require.NoError(t, db.Create(&[]model.Channel{
		{Id: 9801, Name: "preferred-a", Group: "vip", Models: "model-a", Status: common.ChannelStatusEnabled, LogicalChannelID: &logicalID},
		{Id: 9802, Name: "member-b", Group: "vip", Models: "model-a", Status: common.ChannelStatusEnabled, LogicalChannelID: &logicalID},
	}).Error)
	fingerprint := strings.Repeat("a", 64)
	require.NoError(t, db.Create(&[]model.ChannelLogicalGroupMember{
		{LogicalGroupID: logicalID, ChannelID: 9801, Weight: 100, AddressFingerprint: fingerprint},
		{LogicalGroupID: logicalID, ChannelID: 9802, Weight: 0, AddressFingerprint: fingerprint},
	}).Error)
	require.NoError(t, db.Create(&[]model.Ability{
		{ChannelId: 9801, Group: "vip", Model: "model-a", Enabled: true, Priority: &priority, Weight: 100},
		{ChannelId: 9802, Group: "vip", Model: "model-a", Enabled: true, Priority: &priority, Weight: 100},
	}).Error)
	require.NoError(t, db.Create(&[]model.ChannelSmartScheduleRouteState{
		{
			ChannelId: 9801, GroupName: "vip", ModelName: "model-a",
			ParticipationSet: true, StabilityState: firstStability,
		},
		{ChannelId: 9802, GroupName: "vip", ModelName: "model-a", ParticipationSet: true},
	}).Error)
}

func setupLogicalAffinityDatabase(t *testing.T) *gorm.DB {
	t.Helper()
	var dialects []gorm.Dialector
	switch os.Getenv("TEST_TASK_DB_DIALECT") {
	case "", "sqlite":
	case "mysql":
		require.NotEmpty(t, os.Getenv("TEST_MYSQL_DSN"))
		dialects = append(dialects, mysql.Open(os.Getenv("TEST_MYSQL_DSN")))
	case "postgres":
		require.NotEmpty(t, os.Getenv("TEST_POSTGRES_DSN"))
		dialects = append(dialects, postgres.Open(os.Getenv("TEST_POSTGRES_DSN")))
	default:
		t.Fatal("unsupported TEST_TASK_DB_DIALECT")
	}
	db := setupLogicalAffinityCooldownTest(t, dialects...)
	query := "SELECT version()"
	if db.Dialector.Name() == "sqlite" {
		query = "SELECT sqlite_version()"
	}
	var version string
	require.NoError(t, db.Raw(query).Scan(&version).Error)
	t.Logf("database version: %s", version)
	seedLogicalAffinityCooldownTest(t, db, "")
	return db
}

func TestStrictLogicalAffinity(t *testing.T) {
	db := setupLogicalAffinityDatabase(t)
	require.NoError(t, db.Model(&model.Channel{}).Where("id = ?", 9801).Update("setting", `{"stream_only":true}`).Error)
	require.NoError(t, db.Create(&model.Channel{Id: 9803, Name: "outside", Group: "vip", Models: "model-a", Status: common.ChannelStatusEnabled}).Error)
	require.NoError(t, db.Create(&model.Ability{ChannelId: 9803, Group: "vip", Model: "model-a", Enabled: true, Priority: common.GetPointer(int64(100)), Weight: 100}).Error)
	require.NoError(t, db.Create(&model.ChannelSmartScheduleRouteState{ChannelId: 9803, GroupName: "vip", ModelName: "model-a", ParticipationSet: true}).Error)
	setting := operation_setting.GetChannelAffinitySetting()
	previous := *setting
	t.Cleanup(func() { *setting = previous })
	rule := operation_setting.ChannelAffinityRule{
		Name: t.Name(), ModelRegex: []string{"^model-a$"},
		KeySources:  []operation_setting.ChannelAffinityKeySource{{Type: "request_header", Key: "X-Session"}},
		SessionMode: "strict", IncludeRuleName: true,
	}
	setting.Enabled = true
	setting.Rules = []operation_setting.ChannelAffinityRule{rule}
	cache := getChannelAffinityCache()
	for _, cached := range []bool{false, true} {
		common.MemoryCacheEnabled = cached
		if cached {
			model.InitChannelCache()
		}
		for _, tc := range []struct {
			name                   string
			pinned, excludeSibling bool
			status                 int
		}{
			{name: "filtered preferred selects sibling"},
			{name: "no eligible sibling", excludeSibling: true, status: http.StatusServiceUnavailable},
			{name: "explicit physical pin stays fixed", pinned: true, status: http.StatusBadRequest},
		} {
			t.Run(fmt.Sprintf("cache=%t/%s", cached, tc.name), func(t *testing.T) {
				key := buildChannelAffinityCacheKeySuffix(rule, "model-a", "vip", t.Name())
				require.NoError(t, cache.SetWithTTL(key, cachex.VersionedID{ID: 9801}, time.Minute))
				t.Cleanup(func() { _, err := cache.DeleteMany([]string{key}); assert.NoError(t, err) })
				ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
				ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
				ctx.Request.Header.Set("X-Session", t.Name())
				constraints := GetChannelConstraints(ctx)
				constraints.AddFilter(dto.ChannelFilter{Kind: dto.FilterNonStreamingRequest})
				if tc.pinned {
					constraints.AddPin(dto.ChannelPin{ChannelId: 9801, Source: dto.PinSourceToken, Rank: dto.PinRankToken, RetryMode: dto.PinRetrySingleAttempt})
				}
				retry := &RetryParam{Ctx: ctx, TokenGroup: "vip", ModelName: "model-a", RequestPath: ctx.Request.URL.Path, SelectionOptions: ChannelSelectionOptionsForRequest(ctx, 0)}
				if tc.excludeSibling {
					retry.SelectionOptions.ExcludedChannelIds = []int{9802}
				}
				channel, group, selectionErr := SelectChannelForRequest(ctx, "model-a", retry)
				if tc.status != 0 {
					require.NotNil(t, selectionErr)
					assert.Equal(t, tc.status, selectionErr.StatusCode)
					assert.Nil(t, channel)
					return
				}
				require.Nil(t, selectionErr)
				require.NotNil(t, channel)
				assert.Equal(t, 9802, channel.Id)
				assert.Equal(t, "vip", group)
				// Saturation cannot send a bound request to the unrelated channel.
				alternative, _, err := CacheGetRandomSatisfiedChannel(retry, model.ChannelSelectionOptions{ExcludedChannelIds: []int{9802}})
				require.NoError(t, err)
				assert.Nil(t, alternative)
			})
		}
	}
}

func TestLogicalAffinityFollowsOriginalGroupAfterMemberMove(t *testing.T) {
	for _, cached := range []bool{false, true} {
		t.Run(fmt.Sprintf("cache=%t", cached), func(t *testing.T) {
			db := setupLogicalAffinityDatabase(t)
			const original, destination int64 = 9800, 9900
			require.NoError(t, db.Create(&model.ChannelLogicalGroup{
				Id: destination, Name: "destination", Status: model.ChannelLogicalGroupStatusEnabled, Revision: 1,
			}).Error)
			for _, member := range []model.ChannelLogicalGroupMember{
				{LogicalGroupID: original, ChannelID: 9803},
				{LogicalGroupID: destination, ChannelID: 9901, Weight: 100},
				{LogicalGroupID: destination, ChannelID: 9902},
			} {
				member.AddressFingerprint = strings.Repeat("a", 64)
				require.NoError(t, db.Create(&model.Channel{
					Id: member.ChannelID, Name: fmt.Sprint(member.ChannelID), Group: "vip", Models: "model-a",
					Status: common.ChannelStatusEnabled, LogicalChannelID: &member.LogicalGroupID,
				}).Error)
				require.NoError(t, db.Create(&member).Error)
				require.NoError(t, db.Create(&model.Ability{
					ChannelId: member.ChannelID, Group: "vip", Model: "model-a", Enabled: true, Priority: common.GetPointer(int64(100)), Weight: 100,
				}).Error)
				require.NoError(t, db.Create(&model.ChannelSmartScheduleRouteState{
					ChannelId: member.ChannelID, GroupName: "vip", ModelName: "model-a", ParticipationSet: true,
				}).Error)
			}
			common.OptionMapRWMutex.Lock()
			common.OptionMap[model.ChannelMonitorSmartScheduleGroupPoliciesOption] = `[{"group":"vip","models":["model-a"],"fixed_order":{"mode":"manual","channel_ids":[9802,9901]}}]`
			common.OptionMapRWMutex.Unlock()
			common.MemoryCacheEnabled = cached
			if cached {
				model.InitChannelCache()
			}
			setting := operation_setting.GetChannelAffinitySetting()
			previous := *setting
			t.Cleanup(func() { *setting = previous })
			setting.Enabled, setting.SwitchOnSuccess = true, false
			rule := operation_setting.ChannelAffinityRule{
				Name: t.Name(), ModelRegex: []string{"^model-a$"}, SessionMode: "strict", IncludeRuleName: true,
				KeySources: []operation_setting.ChannelAffinityKeySource{{Type: "request_header", Key: "X-Session"}},
			}
			setting.Rules = []operation_setting.ChannelAffinityRule{rule}
			key := buildChannelAffinityCacheKeySuffix(rule, "model-a", "vip", t.Name())
			cache := getChannelAffinityCache()
			inFlightKey := buildChannelAffinityCacheKeySuffix(rule, "model-a", "vip", "in-flight")
			t.Cleanup(func() { _, err := cache.DeleteMany([]string{key, inFlightKey}); assert.NoError(t, err) })
			selectMember := func(session string, exclude ...int) (*gin.Context, *model.Channel, *ChannelSelectError) {
				c, _ := gin.CreateTestContext(httptest.NewRecorder())
				c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
				c.Request.Header.Set("X-Session", session)
				options := ChannelSelectionOptionsForRequest(c, 0)
				options.ExcludedChannelIds = exclude
				ch, _, selectionErr := SelectChannelForRequest(c, "model-a", &RetryParam{
					Ctx: c, TokenGroup: "vip", ModelName: "model-a", RequestPath: c.Request.URL.Path, SelectionOptions: options,
				})
				return c, ch, selectionErr
			}
			// The legacy member has zero weight. Its sibling can renew the
			// original group even with cross-group handoff disabled.
			require.NoError(t, cache.SetWithTTL(key, cachex.VersionedID{ID: 9802}, time.Minute))
			initial, first, err := selectMember(t.Name())
			require.Nil(t, err)
			require.NotNil(t, first)
			require.Equal(t, 9801, first.Id)
			RecordChannelAffinity(initial, first.Id)
			upgraded, found, cacheErr := cache.Get(key)
			require.NoError(t, cacheErr)
			require.True(t, found)
			require.Equal(t, original, upgraded.GroupID)
			require.Equal(t, first.Id, upgraded.ID)
			ongoing, started, err := selectMember("in-flight")
			require.Nil(t, err)
			require.NotNil(t, started)
			require.Equal(t, 9801, started.Id)
			require.NoError(t, db.Model(&model.Channel{}).Where("id = ?", 9801).Update("logical_channel_id", destination).Error)
			require.NoError(t, db.Model(&model.ChannelLogicalGroupMember{}).Where("channel_id = ?", 9801).
				Update("logical_group_id", destination).Error)
			require.NoError(t, db.Model(&model.ChannelLogicalGroup{}).Where("id IN ?", []int64{original, destination}).Update("revision", 2).Error)
			if cached {
				model.InitChannelCache()
			}
			// The member is healthy in its new group, but its in-flight
			// response cannot establish a binding on behalf of that group.
			RecordChannelAffinity(ongoing, started.Id)
			_, found, cacheErr = cache.Get(inFlightKey)
			require.NoError(t, cacheErr)
			assert.False(t, found)
			sameGroup, sibling, err := selectMember(t.Name(), 9803)
			require.Nil(t, err)
			require.NotNil(t, sibling)
			require.Equal(t, 9802, sibling.Id)
			RecordChannelAffinity(sameGroup, sibling.Id)
			updated, found, cacheErr := cache.Get(key)
			require.NoError(t, cacheErr)
			require.True(t, found)
			assert.Equal(t, original, updated.GroupID)
			assert.Equal(t, sibling.Id, updated.ID)
			_, blocked, err := selectMember(t.Name(), 9802, 9803)
			require.Nil(t, blocked)
			require.NotNil(t, err)
			assert.Equal(t, http.StatusServiceUnavailable, err.StatusCode)
			setting.Rules[0].SessionMode = "prefer"
			next, fallback, err := selectMember(t.Name(), 9801, 9802, 9803)
			require.Nil(t, err)
			require.NotNil(t, fallback)
			assert.Equal(t, 9901, fallback.Id)
			RecordChannelAffinity(next, fallback.Id)
			kept, found, cacheErr := cache.Get(key)
			require.NoError(t, cacheErr)
			require.True(t, found)
			assert.Equal(t, updated, kept, "switch disabled must preserve the logical group")
		})
	}
}

func TestLogicalAffinitySelectsSiblingWhenPreferredMemberIsCoolingDown(t *testing.T) {
	db := setupLogicalAffinityCooldownTest(t)
	seedLogicalAffinityCooldownTest(t, db, "")
	StartChannelRateLimitCooldown(9801, "model-a", 60)

	assert.Equal(t, model.ChannelSmartScheduleAffinityEligible, PreferredChannelAffinityStatus(
		"vip", "model-a", 9801, "/v1/chat/completions",
	))
	selected, err := SelectPreferredChannelAffinityMember(
		"vip", "model-a", 9801, "/v1/chat/completions",
	)
	require.NoError(t, err)
	require.NotNil(t, selected)
	assert.Equal(t, 9802, selected.Id)
}

func TestLogicalAffinitySelectsEligibleSiblingInsidePinnedCandidate(t *testing.T) {
	db := setupLogicalAffinityCooldownTest(t)
	seedLogicalAffinityCooldownTest(t, db, model.ChannelSmartScheduleStabilityDegraded)

	assert.Equal(t, model.ChannelSmartScheduleAffinityEligible, PreferredChannelAffinityStatus(
		"vip", "model-a", 9801, "/v1/chat/completions",
	))
	selected, err := SelectPreferredChannelAffinityMember(
		"vip", "model-a", 9801, "/v1/chat/completions",
	)
	require.NoError(t, err)
	require.NotNil(t, selected)
	assert.Equal(t, 9802, selected.Id)
}

func TestLogicalAffinityDoesNotSelectCoolingSibling(t *testing.T) {
	db := setupLogicalAffinityCooldownTest(t)
	seedLogicalAffinityCooldownTest(t, db, "")
	StartChannelRateLimitCooldown(9802, "model-a", 60)

	assert.Equal(t, model.ChannelSmartScheduleAffinityEligible, PreferredChannelAffinityStatus(
		"vip", "model-a", 9801, "/v1/chat/completions",
	))
	selected, err := SelectPreferredChannelAffinityMember(
		"vip", "model-a", 9801, "/v1/chat/completions",
	)
	require.NoError(t, err)
	require.NotNil(t, selected)
	assert.Equal(t, 9801, selected.Id)
}

func TestLogicalAffinityIsUnavailableWhenEveryMemberIsCoolingDown(t *testing.T) {
	db := setupLogicalAffinityCooldownTest(t)
	seedLogicalAffinityCooldownTest(t, db, "")
	StartChannelRateLimitCooldown(9801, "model-a", 60)
	StartChannelRateLimitCooldown(9802, "model-a", 60)

	assert.Equal(t, model.ChannelSmartScheduleAffinityTemporarilyUnavailable, PreferredChannelAffinityStatus(
		"vip", "model-a", 9801, "/v1/chat/completions",
	))
	selected, err := SelectPreferredChannelAffinityMember(
		"vip", "model-a", 9801, "/v1/chat/completions",
	)
	assert.ErrorIs(t, err, model.ErrLogicalChannelSelectionNoAvailableMembers)
	assert.Nil(t, selected)
}
