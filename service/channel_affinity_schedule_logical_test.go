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

func TestStrictLogicalAffinity(t *testing.T) {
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
