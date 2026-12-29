package controller

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/glebarez/sqlite"
	mysqlDriver "github.com/go-sql-driver/mysql"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func setupImmediateEjectionDatabase(t *testing.T, engine string) *gorm.DB {
	t.Helper()
	var dialector gorm.Dialector
	databaseType := common.DatabaseTypeSQLite
	switch engine {
	case "sqlite":
		dialector = sqlite.Open(filepath.Join(t.TempDir(), "immediate-ejection.db"))
	case "mysql":
		dsn := os.Getenv("IMMEDIATE_EJECTION_MYSQL_DSN")
		if dsn == "" {
			t.Skip("IMMEDIATE_EJECTION_MYSQL_DSN is not set")
		}
		config, err := mysqlDriver.ParseDSN(dsn)
		require.NoError(t, err)
		require.Equal(t, "new_api_immediate_ejection_test", config.DBName)
		require.Equal(t, "tcp", config.Net)
		require.True(t, strings.HasPrefix(config.Addr, "127.0.0.1:"))
		dialector, databaseType = mysql.Open(dsn), common.DatabaseTypeMySQL
	case "postgres":
		dsn := os.Getenv("IMMEDIATE_EJECTION_POSTGRES_DSN")
		if dsn == "" {
			t.Skip("IMMEDIATE_EJECTION_POSTGRES_DSN is not set")
		}
		parsed, err := url.Parse(dsn)
		require.NoError(t, err)
		require.Equal(t, "127.0.0.1", parsed.Hostname())
		require.Equal(t, "/new_api_immediate_ejection_test", parsed.Path)
		dialector = postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: true})
		databaseType = common.DatabaseTypePostgreSQL
	}
	db, err := gorm.Open(dialector, &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, sqlDB.Close()) })
	originalDB, originalLogDB := model.DB, model.LOG_DB
	originalMain, originalLog := common.MainDatabaseType(), common.LogDatabaseType()
	originalCache, originalRedis := common.MemoryCacheEnabled, common.RedisEnabled
	model.DB, model.LOG_DB = db, db
	common.SetDatabaseTypes(databaseType, databaseType)
	common.MemoryCacheEnabled, common.RedisEnabled = false, false
	t.Setenv("LOG_SQL_DSN", "")
	require.NoError(t, model.InitLogDB())
	t.Cleanup(func() {
		model.DB, model.LOG_DB = originalDB, originalLogDB
		common.SetDatabaseTypes(originalMain, originalLog)
		common.MemoryCacheEnabled, common.RedisEnabled = originalCache, originalRedis
	})
	tables := []any{
		&model.Option{}, &model.Channel{}, &model.Ability{}, &model.ChannelRatioMonitor{},
		&model.ChannelSmartScheduleRouteState{}, &model.ChannelSmartScheduleGroupPause{}, &model.ChannelSmartScheduleChannelPrimaryRule{},
		&model.ChannelSmartScheduleModelSampleState{}, &model.ChannelMonitorRedisEffectState{},
		&model.ChannelLogicalSmartScheduleRouteState{}, &model.ChannelLogicalSmartScheduleSampleState{},
		&model.ChannelLogicalGroup{}, &model.ChannelLogicalGroupMember{},
	}
	for _, table := range tables {
		require.False(t, db.Migrator().HasTable(table), "use an empty disposable database")
	}
	t.Cleanup(func() { assert.NoError(t, db.Migrator().DropTable(tables...)) })
	require.NoError(t, db.AutoMigrate(tables...))
	versionQuery := "SELECT version()"
	if engine == "sqlite" {
		versionQuery = "SELECT sqlite_version()"
	}
	var version string
	require.NoError(t, db.Raw(versionQuery).Scan(&version).Error)
	t.Logf("database=%s version=%s", engine, version)
	return db
}

func TestChannelSmartScheduleFixedOrderProtectionDatabaseMatrix(t *testing.T) {
	for _, engine := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(engine, func(t *testing.T) {
			db := setupImmediateEjectionDatabase(t, engine)
			now := common.GetTimestamp()
			for i, id := range []int{9201, 9202} {
				priority := int64(3 - i)
				require.NoError(t, db.Create(&model.Channel{
					Id: id, Name: "fixed order", Status: common.ChannelStatusEnabled, Group: "vip", Models: "model-a,model-b",
					Type: constant.ChannelTypeOpenAI, Key: "trial-key",
				}).Error)
				for _, name := range []string{"model-a", "model-b"} {
					require.NoError(t, db.Create(&model.Ability{
						ChannelId: id, Group: "vip", Model: name, Enabled: true, Priority: &priority, Weight: 100,
					}).Error)
					require.NoError(t, db.Create(&model.ChannelSmartScheduleRouteState{
						ChannelId: id, GroupName: "vip", ModelName: name, ParticipationSet: true,
						Revision: 1, BaseRank: i + 1, BasePriority: priority, BaseWeight: 100,
					}).Error)
				}
			}
			pin := model.ChannelSmartScheduleRoutePrimaryOptions{DurationMinutes: -1, AllowStabilityDegrade: false}
			_, err := model.SaveChannelSmartScheduleRoutePrimary(9201, "vip", "model-a", pin)
			require.NoError(t, err)

			policy := channelSmartScheduleTestGroupPolicy(
				"vip", channelMonitorSmartScheduleStrategyRatio, true, channelMonitorSmartScheduleApplyPriorityWeight,
				[]string{"model-a", "model-b"}, 3, 80, 30,
			)
			policy.SampleMode = common.GetPointer(channelMonitorSmartScheduleSampleTraffic)
			policy.ModelFixedOrders = map[string]model.ChannelSmartScheduleFixedOrder{
				"model-a": {Mode: "manual", ChannelIDs: []int{9201, 9202}},
			}
			previous, revision := "original", "ordered"
			usePersistedChannelMonitorOptions(t, db, map[string]string{
				channelMonitorSmartScheduleEnabledOption:         "true",
				channelMonitorSmartScheduleControlRevisionOption: previous,
			})
			changed, err := model.UpdateChannelMonitorSettingsOptions(map[string]string{
				channelMonitorSmartScheduleGroupPoliciesOption:   channelSmartScheduleTestGroupPoliciesJSON(t, policy),
				channelMonitorSmartScheduleControlRevisionOption: revision,
			}, true, &previous)
			require.NoError(t, err)
			require.True(t, changed)
			var suspended model.Ability
			require.NoError(t, db.Where(&model.Ability{ChannelId: 9201, Group: "vip", Model: "model-a"}).First(&suspended).Error)
			assert.Equal(t, uint(100), suspended.Weight, "fallback must not inherit a legacy pin's weight")

			// Low samples would allocate exploration traffic in automatic mode.
			conflict, err := refreshChannelSmartScheduleAdaptivePoolWithWindowReader(
				context.Background(), channelSmartScheduleRoutePoolKey{group: "vip", model: "model-a"},
				policy.policy(), revision, db,
				func(context.Context, int, string) (service.ChannelMonitorRedisRouteHealthWindow, bool, error) {
					return healthyScheduleWindow(now, 100, 20), true, nil
				},
				func(context.Context, int, string, string) (int64, error) { return 0, nil }, now, 0,
			)
			require.NoError(t, err)
			require.False(t, conflict)
			var backup model.ChannelSmartScheduleRouteState
			require.NoError(t, db.Where("channel_id = ? AND model_name = ?", 9202, "model-a").First(&backup).Error)
			assert.Empty(t, backup.TemporaryTrafficKind)
			assert.False(t, backup.SamplingCandidate)
			assert.Positive(t, backup.RollingStabilitySampleCount)

			// A suspended legacy pin cannot prevent ejection, nor clear it on edit.
			protected, err := model.ProtectChannelSmartScheduleRouteOnShortTermFailure(9201, "vip", "model-a", now+60, "失败", revision)
			require.NoError(t, err)
			require.True(t, protected.Handled)
			retry := &service.RetryParam{TokenGroup: "vip", ModelName: "model-a", RequestPath: "/v1/chat/completions"}
			assert.Nil(t, newRelayRetryRouting().eligibleSameChannel(retry, 9201, "vip", nil))
			pin.ConfirmStabilityOverride = true
			_, err = model.SaveChannelSmartScheduleRoutePrimary(9201, "vip", "model-a", pin)
			require.ErrorContains(t, err, "手动顺序")
			info, err := model.GetChannelSmartSchedulePrimaryManagement()
			require.NoError(t, err)
			require.Len(t, info.RoutePrimaries, 1)
			assert.True(t, info.RoutePrimaries[0].FixedOrderSuspended)
			_, err = model.SaveChannelSmartScheduleRoutePrimary(9201, "vip", "model-a", model.ChannelSmartScheduleRoutePrimaryOptions{})
			require.NoError(t, err)
			rule, err := model.SaveChannelSmartScheduleChannelPrimaryRule(9201, model.ChannelSmartScheduleChannelPrimaryRuleOptions{
				Group: "vip", DurationMinutes: -1, ConfirmStabilityOverride: true,
			})
			require.NoError(t, err)
			assert.Equal(t, 1, rule.FixedRoutes)
			info, err = model.GetChannelSmartSchedulePrimaryManagement()
			require.NoError(t, err)
			require.Empty(t, info.RoutePrimaries)
			require.Len(t, info.ChannelRules, 1)
			require.Len(t, info.ChannelRules[0].Routes, 2)
			assert.Equal(t, "fixed_order", info.ChannelRules[0].Routes[0].Status)
			assert.Equal(t, "active", info.ChannelRules[0].Routes[1].Status)

			released, err := model.AdvanceExpiredChannelSmartScheduleDegradedRoutes(now+60, revision, []model.ChannelSmartScheduleStabilityReleasePool{
				{Group: "vip", Model: "model-a", StabilityReleaseMaxPromptTokens: 2048},
			})
			require.NoError(t, err)
			require.Len(t, released.Released, 1)
			policy.ModelFixedOrders["model-a"] = model.ChannelSmartScheduleFixedOrder{Mode: "manual", ChannelIDs: []int{9202, 9201}}
			_, err = model.UpdateChannelMonitorSettingsOptions(map[string]string{
				channelMonitorSmartScheduleGroupPoliciesOption:   channelSmartScheduleTestGroupPoliciesJSON(t, policy),
				channelMonitorSmartScheduleControlRevisionOption: "reordered",
			}, true, &revision)
			require.NoError(t, err)
			var trial model.ChannelSmartScheduleRouteState
			require.NoError(t, db.Where("channel_id = ? AND model_name = ?", 9201, "model-a").First(&trial).Error)
			assert.Equal(t, model.ChannelSmartScheduleStabilityProbing, trial.StabilityState)
			assert.Equal(t, now+60, trial.StabilitySince)
			assert.Equal(t, 2048, trial.StabilityReleaseMaxPromptTokens)

			t.Run("recovery trial permits in-request retries only", func(t *testing.T) {
				assert.Equal(t, model.ChannelSmartScheduleAffinityTemporarilyUnavailable,
					model.ChannelSmartScheduleAffinityEligibility("vip", "model-a", 9201, retry.RequestPath))
				for _, credential := range []*relayRetryCredential{nil, {key: "trial-key"}} {
					routing := newRelayRetryRouting()
					routing.retrySameChannel(&model.Channel{Id: 9201}, "vip")
					routing.sameCredential = credential
					selected, group, err := routing.selectChannel(retry)
					require.NoError(t, err)
					require.NotNil(t, selected)
					assert.Equal(t, 9201, selected.Id)
					assert.Equal(t, "vip", group)
				}
				routing := newRelayRetryRouting()
				routing.exclude(9201)
				assert.Nil(t, routing.eligibleSameChannel(retry, 9201, "vip", nil))
				large := *retry
				large.SelectionOptions.EstimatedPromptTokens = 2049
				assert.Nil(t, newRelayRetryRouting().eligibleSameChannel(&large, 9201, "vip", nil))
				service.StartChannelRateLimitCooldown(9201, "model-a", 60)
				t.Cleanup(service.ClearChannelRateLimitCooldowns)
				assert.Nil(t, newRelayRetryRouting().eligibleSameChannel(retry, 9201, "vip", nil))
			})

			_, err = model.ClearChannelSmartScheduleRouteStability(9201, "vip", "model-a", 3, 100)
			require.NoError(t, err)
			policy.ModelFixedOrders = nil
			_, err = model.UpdateChannelMonitorSettingsOptions(map[string]string{
				channelMonitorSmartScheduleGroupPoliciesOption:   channelSmartScheduleTestGroupPoliciesJSON(t, policy),
				channelMonitorSmartScheduleControlRevisionOption: "automatic",
			}, true, common.GetPointer("reordered"))
			require.NoError(t, err)
			var resumed model.Ability
			require.NoError(t, db.Where(&model.Ability{ChannelId: 9201, Group: "vip", Model: "model-a"}).First(&resumed).Error)
			assert.Equal(t, uint(1000), resumed.Weight, "returning to automatic must reactivate the saved channel rule")

			// Editing an unrelated threshold must leave an automatic trial
			// and its original request-size limit intact, just like manual mode.
			protected, err = model.ProtectChannelSmartScheduleRouteOnShortTermFailure(9202, "vip", "model-b", now+120, "失败", "automatic")
			require.NoError(t, err)
			require.True(t, protected.Handled)
			pools := []model.ChannelSmartScheduleStabilityReleasePool{{
				Group: "vip", Model: "model-b", StabilityReleaseMaxPromptTokens: 2000,
			}}
			released, err = model.AdvanceExpiredChannelSmartScheduleDegradedRoutes(now+120, "automatic", pools)
			require.NoError(t, err)
			require.Len(t, released.Released, 1)
			policy.ConsecutiveFailureThreshold = common.GetPointer(4)
			_, err = model.UpdateChannelMonitorSettingsOptions(map[string]string{
				channelMonitorSmartScheduleGroupPoliciesOption:   channelSmartScheduleTestGroupPoliciesJSON(t, policy),
				channelMonitorSmartScheduleControlRevisionOption: "edited",
			}, true, common.GetPointer("automatic"))
			require.NoError(t, err)
			var automatic model.ChannelSmartScheduleRouteState
			require.NoError(t, db.Where("channel_id = ? AND model_name = ?", 9202, "model-b").First(&automatic).Error)
			assert.Equal(t, model.ChannelSmartScheduleStabilityProbing, automatic.StabilityState)
			assert.Equal(t, now+120, automatic.StabilitySince)
			assert.Equal(t, 2000, automatic.StabilityReleaseMaxPromptTokens)
			var probing model.Ability
			require.NoError(t, db.Where(&model.Ability{ChannelId: 9202, Group: "vip", Model: "model-b"}).First(&probing).Error)
			require.NotNil(t, probing.Priority)
			assert.Zero(t, *probing.Priority)
			assert.Equal(t, uint(10), probing.Weight)

			// Reproduce the old settings cleanup, which kept the timer's
			// successful release record but wrote degraded with no deadline.
			require.NoError(t, db.Model(&automatic).Updates(map[string]any{
				"stability_state": model.ChannelSmartScheduleStabilityDegraded, "stability_since": 0,
				"stability_release_max_prompt_tokens": 0, "last_schedule_status": model.ChannelSmartScheduleStatusFailed,
			}).Error)
			require.NoError(t, db.Model(&model.Ability{}).Where(&model.Ability{
				ChannelId: 9202, Group: "vip", Model: "model-b",
			}).Update("weight", 0).Error)
			key := model.ChannelSmartScheduleRouteKey{ChannelId: 9202, Group: "vip", Model: "model-b"}
			expired, err := model.GetExpiredChannelSmartScheduleDegradedRoutes(now + 121)
			require.NoError(t, err)
			assert.NotContains(t, expired, key)
			released, err = model.AdvanceExpiredChannelSmartScheduleDegradedRoutes(now+121, "edited", pools)
			require.NoError(t, err)
			assert.Empty(t, released.Released)
			require.NoError(t, db.Model(&automatic).Update("last_schedule_status", model.ChannelSmartScheduleStatusSucceeded).Error)
			expired, err = model.GetExpiredChannelSmartScheduleDegradedRoutes(now + 121)
			require.NoError(t, err)
			assert.Contains(t, expired, key)
			released, err = model.AdvanceExpiredChannelSmartScheduleDegradedRoutes(now+121, "edited", pools)
			require.NoError(t, err)
			assert.Equal(t, []model.ChannelSmartScheduleRouteKey{key}, released.Released)
			require.NoError(t, db.First(&automatic, automatic.Id).Error)
			assert.Equal(t, model.ChannelSmartScheduleStabilityProbing, automatic.StabilityState)
			assert.Equal(t, 2000, automatic.StabilityReleaseMaxPromptTokens)
			assert.Equal(t, now+121, automatic.StabilitySince)
		})
	}
}

func TestChannelSmartScheduleFixedOrderGroupProtectionDatabaseMatrix(t *testing.T) {
	const name = "gpt-6-astra"
	for _, engine := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(engine, func(t *testing.T) {
			db := setupImmediateEjectionDatabase(t, engine)
			service.ClearChannelRateLimitCooldowns()
			t.Cleanup(service.ClearChannelRateLimitCooldowns)
			strict := channelSmartScheduleTestGroupPolicy(
				"strict", channelMonitorSmartScheduleStrategyRatio, true,
				channelMonitorSmartScheduleApplyPriorityWeight, []string{name}, 3, 80, 30,
			)
			strict.FixedOrder = &model.ChannelSmartScheduleFixedOrder{Mode: "manual", ChannelIDs: []int{6, 14}}
			strict.ConsecutiveFailureThreshold = common.GetPointer(2)
			strict.BurstFailureThreshold = common.GetPointer(10)
			relaxed := strict
			relaxed.Group = "relaxed"
			relaxed.ConsecutiveFailureThreshold = common.GetPointer(5)
			usePersistedChannelMonitorOptions(t, db, map[string]string{
				channelMonitorSmartScheduleEnabledOption:           "true",
				channelMonitorSmartScheduleGroupPoliciesOption:     channelSmartScheduleTestGroupPoliciesJSON(t, strict, relaxed),
				channelMonitorSmartScheduleControlRevisionOption:   "group-protection",
				channelMonitorSmartScheduleRateLimitCooldownOption: "60",
			})
			for _, id := range strict.FixedOrder.ChannelIDs {
				require.NoError(t, db.Create(&model.Channel{
					Id: id, Name: "shared", Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled,
					Group: "strict,relaxed", Models: name,
				}).Error)
				for _, group := range []string{strict.Group, relaxed.Group} {
					require.NoError(t, db.Create(&model.Ability{
						ChannelId: id, Group: group, Model: name, Enabled: true, Priority: common.GetPointer(int64(3)), Weight: 100,
					}).Error)
					require.NoError(t, db.Create(&model.ChannelSmartScheduleRouteState{
						ChannelId: id, GroupName: group, ModelName: name, ParticipationSet: true, Revision: 1,
					}).Error)
				}
			}

			checkSelection := func(group string, want int) {
				t.Helper()
				ctx, _ := newChannelMonitorControllerContext(t, http.MethodPost, "/v1/responses", nil)
				selected, _, err := service.CacheGetRandomSatisfiedChannel(&service.RetryParam{
					Ctx: ctx, TokenGroup: group, ModelName: name, RequestPath: ctx.Request.URL.Path,
				})
				require.NoError(t, err)
				require.NotNil(t, selected)
				assert.Equal(t, want, selected.Id, "first request in %s", group)
				rows, err := model.GetChannelSmartScheduleRoutePool(group, name)
				require.NoError(t, err)
				limits := service.LoadChannelRateLimitMonitorSnapshot(t.Context())
				views, err := model.GetChannelSmartScheduleRouteRuntimeViewsWithContext(t.Context(), rows, limits.CooldownExclusions(rows))
				require.NoError(t, err)
				order := views[model.ChannelSmartScheduleRouteKey{ChannelId: want, Group: group, Model: name}].FixedOrder
				require.NotNil(t, order)
				assert.True(t, order.Active, "monitor primary in %s", group)
			}
			checkSelection(strict.Group, 6)
			checkSelection(relaxed.Group, 6)
			now := common.GetTimestamp()
			limited := types.NewErrorWithStatusCode(errors.New("upstream rate limited"), types.ErrorCodeBadResponseStatusCode, http.StatusTooManyRequests)
			require.NoError(t, applyChannelSmartScheduleRuntimeFailureWithSource(6, name, limited, false, false, false, nil, false, now, 0))
			checkSelection(strict.Group, 14)
			checkSelection(relaxed.Group, 14)
			service.ClearChannelRateLimitCooldowns()

			health := channelSmartScheduleRuntimeHealthSnapshot{
				CoverageStart: now - 60,
				RequestEvents: []channelSmartScheduleRuntimeRequestEvent{{Timestamp: now - 2, Failure: true}, {Timestamp: now - 1, Failure: true}},
			}
			failure := types.NewErrorWithStatusCode(errors.New("upstream unavailable"), types.ErrorCodeBadResponseStatusCode, http.StatusServiceUnavailable)
			require.NoError(t, applyChannelSmartScheduleRuntimeFailureWithSource(6, name, failure, false, false, false, &health, false, now, 0))
			checkSelection(strict.Group, 14)
			checkSelection(relaxed.Group, 6)
		})
	}
}

func TestChannelSmartScheduleSingleMemberFailoverDatabaseMatrix(t *testing.T) {
	holdChannelSmartScheduleAdaptiveRefreshQueue(t)
	t.Setenv(model.ChannelLogicalGroupGlobalEnableEnv, "true")
	const exact = "gemini-2.5-pro-thinking-2048"
	const wildcard = "gemini-2.5-pro-thinking-*"
	for _, engine := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(engine, func(t *testing.T) {
			db := setupImmediateEjectionDatabase(t, engine)
			group := model.ChannelLogicalGroup{Id: 9800, Name: "single", Status: model.ChannelLogicalGroupStatusEnabled, Revision: 2}
			require.NoError(t, db.Create(&group).Error)
			models := []string{"model-a", exact, wildcard}
			policy := channelSmartScheduleTestGroupPolicy(
				"vip", channelMonitorSmartScheduleStrategyRatio, true, channelMonitorSmartScheduleApplyPriorityWeight,
				append(models, "pinned"), 3, 80, 30,
			)
			policy.ImmediateEjectionEnabled = common.GetPointer(true)
			policy.ConsecutiveFailureThreshold = common.GetPointer(2)
			policy.RecoverySuccessThreshold = common.GetPointer(1)
			policy.FixedOrder = &model.ChannelSmartScheduleFixedOrder{Mode: "manual", ChannelIDs: []int{9802, 9901}}
			policy.ModelFixedOrders = map[string]model.ChannelSmartScheduleFixedOrder{
				wildcard: {Mode: "manual", ChannelIDs: []int{9802}, AllowFallback: common.GetPointer(false)},
				"pinned": {Mode: "auto"},
			}
			usePersistedChannelMonitorOptions(t, db, map[string]string{
				channelMonitorSmartScheduleEnabledOption:           "true",
				channelMonitorSmartScheduleGroupPoliciesOption:     channelSmartScheduleTestGroupPoliciesJSON(t, policy),
				channelMonitorSmartScheduleControlRevisionOption:   "single",
				channelMonitorSmartScheduleRateLimitCooldownOption: "0",
			})
			for _, id := range policy.FixedOrder.ChannelIDs {
				ch := model.Channel{Id: id, Name: "member", Status: common.ChannelStatusEnabled, Group: "vip", Models: strings.Join(models, ",")}
				if id == 9802 {
					ch.LogicalChannelID = &group.Id
					ch.Models += ",pinned"
				}
				require.NoError(t, db.Create(&ch).Error)
				for _, name := range ch.GetModels() {
					require.NoError(t, db.Create(&model.Ability{
						ChannelId: id, Group: "vip", Model: name, Enabled: true, Priority: common.GetPointer(int64(3)), Weight: 100,
					}).Error)
					require.NoError(t, db.Create(&model.ChannelSmartScheduleRouteState{
						ChannelId: id, GroupName: "vip", ModelName: name, ParticipationSet: true, Revision: 1,
						Excluded: id == 9802 && (name == wildcard || name == "pinned"),
					}).Error)
				}
			}
			require.NoError(t, db.Create(&model.ChannelLogicalGroupMember{
				LogicalGroupID: group.Id, ChannelID: 9802, Weight: 100, AddressFingerprint: strings.Repeat("a", 64),
			}).Error)

			// Existing shared records were seeded while the member was excluded.
			// Both participation APIs must take effect without a membership edit.
			for _, name := range []string{"pinned", wildcard} {
				rows, err := model.GetChannelSmartScheduleRoutePool("vip", name)
				require.NoError(t, err)
				_, err = model.CoalesceChannelSmartScheduleSchedulingRoutes(rows, "single")
				require.NoError(t, err)
			}
			_, _, err := model.SaveChannelSmartScheduleRouteConfig(9802, "vip", "pinned", false)
			require.NoError(t, err)
			first, err := model.GetRandomSatisfiedChannel("vip", "pinned", 0, nil)
			require.NoError(t, err)
			require.NotNil(t, first)
			assert.Equal(t, 9802, first.Id)
			_, err = model.SaveChannelSmartScheduleChannelConfig(9802, false)
			require.NoError(t, err)
			pin := model.ChannelSmartScheduleRoutePrimaryOptions{DurationMinutes: -1, AllowStabilityDegrade: false}
			_, err = model.SaveChannelSmartScheduleRoutePrimary(9802, "vip", "pinned", pin)
			require.NoError(t, err)
			routes, err := model.GetChannelSmartScheduleRoutePool("vip", "pinned")
			require.NoError(t, err)
			routes, err = model.CoalesceChannelSmartScheduleSchedulingRoutes(routes, "single")
			require.NoError(t, err)
			require.Len(t, routes, 1)
			assert.True(t, routes[0].State.Participates())
			assert.Greater(t, routes[0].State.ManualPrimaryUntil, common.GetTimestamp())
			until := common.GetTimestamp() + 600
			protected, err := model.ProtectChannelSmartScheduleRouteOnShortTermFailure(9802, "vip", "pinned", until, "失败", "single")
			require.NoError(t, err)
			assert.False(t, protected.Handled)
			_, err = model.SaveChannelSmartScheduleRoutePrimary(9802, "vip", "pinned", model.ChannelSmartScheduleRoutePrimaryOptions{})
			require.NoError(t, err)
			protected, err = model.ProtectChannelSmartScheduleRouteOnShortTermFailure(9802, "vip", "pinned", until, "失败", "single")
			require.NoError(t, err)
			require.True(t, protected.Handled)
			_, err = model.SaveChannelSmartScheduleRoutePrimary(9802, "vip", "pinned", pin)
			require.ErrorIs(t, err, model.ErrChannelSmartScheduleRouteStabilityProtected)
			cleared, err := model.ClearChannelSmartScheduleRouteStability(9802, "vip", "pinned", 3, 100)
			require.NoError(t, err)
			assert.True(t, cleared.Cleared)
			assert.Positive(t, cleared.ObservationSince)
			runtime, err := model.GetChannelSmartScheduleRuntimeRoutes(9802, "pinned")
			require.NoError(t, err)
			require.Contains(t, runtime, "vip")
			assert.Empty(t, runtime["vip"].StabilityState)
			_, err = model.ProtectChannelSmartScheduleRouteOnShortTermFailure(9802, "vip", "pinned", until, "失败", "single")
			require.NoError(t, err)
			rule := model.ChannelSmartScheduleChannelPrimaryRuleOptions{Group: "vip", DurationMinutes: -1}
			_, err = model.SaveChannelSmartScheduleChannelPrimaryRule(9802, rule)
			require.ErrorIs(t, err, model.ErrChannelSmartScheduleChannelPrimaryRuleStabilityProtected)
			rule.ConfirmStabilityOverride = true
			fixed, err := model.SaveChannelSmartScheduleChannelPrimaryRule(9802, rule)
			require.NoError(t, err)
			assert.Equal(t, 1, fixed.FixedRoutes)
			runtime, err = model.GetChannelSmartScheduleRuntimeRoutes(9802, "pinned")
			require.NoError(t, err)
			require.Contains(t, runtime, "vip")
			assert.Empty(t, runtime["vip"].StabilityState)

			for _, cached := range []bool{false, true} {
				common.MemoryCacheEnabled = cached
				if cached {
					model.InitChannelCache()
				}
				now := common.GetTimestamp()
				health := channelSmartScheduleRuntimeHealthSnapshot{
					CoverageStart: now - 60,
					RequestEvents: []channelSmartScheduleRuntimeRequestEvent{{Timestamp: now - 2, Failure: true}, {Timestamp: now - 1, Failure: true}},
				}
				failure := types.NewErrorWithStatusCode(errors.New("上游返回 503"), types.ErrorCodeGetChannelFailed, 503)
				require.NoError(t, applyChannelSmartScheduleRuntimeFailureWithSource(
					9802, exact, failure, false, false, false, &health, false, now, 0,
				))
				selected, err := model.GetRandomSatisfiedChannel("vip", exact, 0, nil)
				require.NoError(t, err)
				require.NotNil(t, selected)
				assert.Equal(t, 9901, selected.Id, "cached=%t", cached)
				selected, err = model.GetRandomSatisfiedChannel("vip", "gemini-2.5-pro-thinking-4096", 0, nil)
				require.NoError(t, err)
				require.NotNil(t, selected)
				assert.Equal(t, 9802, selected.Id, "wildcard must remain healthy, cached=%t", cached)

				// Even a scheduling run scoped to one route must see the same protection.
				route, member, found, err := model.LookupChannelSmartScheduleProbeRoute(9802, "vip", exact)
				require.NoError(t, err)
				require.True(t, found)
				routes, err := model.CoalesceChannelSmartScheduleSchedulingRoutes([]model.ChannelSmartScheduleRoute{route}, "single")
				require.NoError(t, err)
				require.Len(t, routes, 1)
				assert.Equal(t, group.Id, routes[0].LogicalChannelId)
				assert.Equal(t, model.ChannelSmartScheduleStabilityDegraded, routes[0].State.StabilityState)
				recorded, reason := recordManualChannelSmartScheduleProbeResult(member, testResult{
					requestDispatched: true, originalModelName: exact,
				}, 100)
				require.True(t, recorded, reason)
				selected, err = model.GetRandomSatisfiedChannel("vip", exact, 0, nil)
				require.NoError(t, err)
				require.NotNil(t, selected)
				assert.Equal(t, 9802, selected.Id, "cached=%t", cached)
			}

			// A newly grouped, already protected member may be probed before
			// the first schedule has created the shared route for its revision.
			policy.RecoverySuccessThreshold = common.GetPointer(2)
			useChannelMonitorOptionMap(t, map[string]string{
				channelMonitorSmartScheduleEnabledOption:         "true",
				channelMonitorSmartScheduleGroupPoliciesOption:   channelSmartScheduleTestGroupPoliciesJSON(t, policy),
				channelMonitorSmartScheduleControlRevisionOption: "single",
			})
			require.NoError(t, db.Model(&model.ChannelSmartScheduleRouteState{}).
				Where("channel_id = ? AND model_name = ?", 9802, "model-a").Updates(map[string]any{
				"stability_state": model.ChannelSmartScheduleStabilityDegraded, "stability_until": common.GetTimestamp() + 600,
				"stability_saved_priority": 3, "stability_saved_weight": 100,
			}).Error)
			require.NoError(t, db.Model(&model.Ability{}).Where(&model.Ability{ChannelId: 9802, Group: "vip", Model: "model-a"}).
				Updates(map[string]any{"priority": 0, "weight": 0}).Error)
			var member model.Channel
			require.NoError(t, db.First(&member, 9802).Error)
			for i, cached := range []bool{false, true} {
				require.NoError(t, db.Model(&group).Update("revision", 3+i).Error)
				common.MemoryCacheEnabled = cached
				if cached {
					model.InitChannelCache()
				}
				for _, expected := range []int{9901, 9802} {
					recorded, reason := recordManualChannelSmartScheduleProbeResult(&member, testResult{
						requestDispatched: true, originalModelName: "model-a",
					}, 100)
					require.True(t, recorded, reason)
					selected, err := model.GetRandomSatisfiedChannel("vip", "model-a", 0, nil)
					require.NoError(t, err)
					require.NotNil(t, selected)
					assert.Equal(t, expected, selected.Id, "cached=%t", cached)
				}
			}
		})
	}
}

func TestChannelSmartScheduleLogicalStabilityReleaseDatabaseMatrix(t *testing.T) {
	holdChannelSmartScheduleAdaptiveRefreshQueue(t)
	for _, engine := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(engine, func(t *testing.T) {
			db := setupImmediateEjectionDatabase(t, engine)
			t.Setenv(model.ChannelLogicalGroupGlobalEnableEnv, "true")
			setupChannelSmartScheduleNotificationRedis(t)
			oldRead := common.RDBMonitorRead
			common.RDBMonitorRead, common.RedisEnabled = common.RDBMonitorWrite, true
			t.Cleanup(func() { common.RDBMonitorRead = oldRead })
			group := model.ChannelLogicalGroup{Name: "trial", Status: model.ChannelLogicalGroupStatusEnabled, Revision: 3}
			require.NoError(t, db.Create(&group).Error)
			names := []string{"due", "protected", "pending", "excluded", "no-deadline"}
			policy := channelSmartScheduleTestGroupPolicy(
				"vip", channelMonitorSmartScheduleStrategyRatio, true, channelMonitorSmartScheduleApplyPriorityWeight,
				names, 3, 80, 30,
			)
			policy.StabilityReleaseMaxPromptTokens = common.GetPointer(2000)
			policy.RecoverySuccessThreshold = common.GetPointer(2)
			policy.ImmediateEjectionEnabled = common.GetPointer(false)
			usePersistedChannelMonitorOptions(t, db, map[string]string{
				channelMonitorSmartScheduleEnabledOption:           "true",
				channelMonitorSmartScheduleGroupPoliciesOption:     channelSmartScheduleTestGroupPoliciesJSON(t, policy),
				channelMonitorSmartScheduleRateLimitCooldownOption: "0",
			})
			for _, id := range []int{9301, 9302} {
				require.NoError(t, db.Create(&model.Channel{
					Id: id, Name: "trial", Status: common.ChannelStatusEnabled, LogicalChannelID: &group.Id,
					Group: "vip", Models: strings.Join(names, ","), Type: constant.ChannelTypeOpenAI, Key: "trial-key",
				}).Error)
				require.NoError(t, db.Create(&model.ChannelLogicalGroupMember{
					LogicalGroupID: group.Id, ChannelID: id, Weight: 1, AddressFingerprint: strings.Repeat("a", 64),
				}).Error)
				for _, name := range names {
					require.NoError(t, db.Create(&model.Ability{
						ChannelId: id, Group: "vip", Model: name, Enabled: true, Priority: common.GetPointer(int64(3)), Weight: 100,
					}).Error)
					require.NoError(t, db.Create(&model.ChannelSmartScheduleRouteState{
						ChannelId: id, GroupName: "vip", ModelName: name, ParticipationSet: true, Excluded: name == "excluded", Revision: 1,
					}).Error)
				}
			}
			now := common.GetTimestamp()
			for _, name := range names {
				state := model.ChannelSmartScheduleRouteState{
					ParticipationSet: true, StabilityState: model.ChannelSmartScheduleStabilityDegraded,
					StabilityUntil: now - 1, StabilitySavedPriority: 3, StabilitySavedWeight: 100,
				}
				switch name {
				case "protected":
					state.RuntimeProtectionUntil = now + 3600
				case "pending":
					state.StabilityUntil = now + 3600
				case "no-deadline":
					state.StabilityUntil = 0
				}
				raw, err := common.Marshal(map[string]any{"state": state, "effective_routing_set": true})
				require.NoError(t, err)
				require.NoError(t, db.Create(&model.ChannelLogicalSmartScheduleRouteState{
					LogicalGroupID: group.Id, LogicalRevision: group.Revision, GroupName: "vip", ModelName: name,
					StateRevision: 2, StateJSON: model.ChannelSmartScheduleSamplesJSON(raw),
				}).Error)
			}
			stale := getChannelMonitorSettings()
			stale.SmartScheduleControlRevision = "stale"
			result, err := runChannelSmartScheduleByRouteOnce(context.Background(), func(int, int) {}, false, stale, channelSmartScheduleTaskResult{})
			require.NoError(t, err)
			assert.Zero(t, result.Updated, "a stale settings snapshot cannot release the group")
			_, err = runChannelSmartScheduleOnce(context.Background(), nil, false)
			require.NoError(t, err)
			for _, name := range names {
				routes, err := model.GetChannelSmartScheduleRoutePool("vip", name)
				require.NoError(t, err)
				routes, err = model.CoalesceChannelSmartScheduleSchedulingRoutes(routes, "")
				require.NoError(t, err)
				require.Len(t, routes, 1)
				route := routes[0]
				if name != "due" {
					assert.Equal(t, model.ChannelSmartScheduleStabilityDegraded, route.State.StabilityState, name)
					assert.Zero(t, route.Weight, name)
					continue
				}
				assert.Equal(t, model.ChannelSmartScheduleStabilityProbing, route.State.StabilityState)
				assert.GreaterOrEqual(t, route.State.StabilitySince, now)
				assert.Zero(t, route.State.StabilityUntil)
				assert.Equal(t, 2000, route.State.StabilityReleaseMaxPromptTokens)
				assert.Equal(t, int64(3), route.State.StabilitySavedPriority)
				assert.Equal(t, uint(100), route.State.StabilitySavedWeight)
				assert.Zero(t, route.Priority)
				assert.Equal(t, uint(10), route.Weight)
			}

			// Only the logical candidate is probing. A single business failure
			// must stop the trial even with ordinary immediate ejection disabled.
			runtime, err := model.GetChannelSmartScheduleRuntimeRoutes(9302, "due")
			require.NoError(t, err)
			require.Equal(t, model.ChannelSmartScheduleStabilityProbing, runtime["vip"].StabilityState)
			assert.GreaterOrEqual(t, runtime["vip"].SampleSince, now)
			// A success before the failed trial cannot count toward the next recovery.
			var member model.Channel
			require.NoError(t, db.First(&member, 9301).Error)
			recorded, reason := recordManualChannelSmartScheduleProbeResult(&member, testResult{
				requestDispatched: true, originalModelName: "due",
			}, 100)
			require.True(t, recorded, reason)
			runtimeError := types.NewErrorWithStatusCode(errors.New("上游返回 503"), types.ErrorCodeGetChannelFailed, 503)
			require.NoError(t, applyChannelSmartScheduleRuntimeFailureWithSource(
				9302, "due", runtimeError, false, false, true, &channelSmartScheduleRuntimeHealthSnapshot{}, false, now, 1,
			))
			runtime, err = model.GetChannelSmartScheduleRuntimeRoutes(9301, "due")
			require.NoError(t, err)
			require.Equal(t, model.ChannelSmartScheduleStabilityDegraded, runtime["vip"].StabilityState)
			// A retried status-probe result is one success. The next distinct
			// manual probe is still required to meet the threshold of two.
			for range 2 {
				recorded, reason := recordChannelStatusProbeSmartScheduleResult(&member, testResult{
					requestDispatched: true, originalModelName: "due",
				}, 100, "status-probe-1", now)
				require.True(t, recorded, reason)
			}
			runtime, err = model.GetChannelSmartScheduleRuntimeRoutes(9302, "due")
			require.NoError(t, err)
			require.Equal(t, model.ChannelSmartScheduleStabilityDegraded, runtime["vip"].StabilityState)
			recorded, reason = recordManualChannelSmartScheduleProbeResult(&member, testResult{
				requestDispatched: true, originalModelName: "due",
			}, 100)
			require.True(t, recorded, reason)
			routes, err := model.GetChannelSmartScheduleRoutePool("vip", "due")
			require.NoError(t, err)
			routes, err = model.CoalesceChannelSmartScheduleSchedulingRoutes(routes, "")
			require.NoError(t, err)
			require.Len(t, routes, 1)
			assert.Empty(t, routes[0].State.StabilityState)
			assert.Equal(t, int64(3), routes[0].Priority)
			assert.Equal(t, uint(100), routes[0].Weight)

			// A paused pin on a sibling cannot prevent protection of the live route.
			_, err = model.SaveChannelSmartScheduleRoutePrimary(9302, "vip", "due",
				model.ChannelSmartScheduleRoutePrimaryOptions{DurationMinutes: -1, AllowStabilityDegrade: false})
			require.NoError(t, err)
			_, err = model.SaveChannelSmartScheduleGroupPause(9302, "vip", "due", 10)
			require.NoError(t, err)
			members, err := model.GetChannelSmartScheduleRoutePoolForRefresh(t.Context(), "vip", "due")
			require.NoError(t, err)
			require.Len(t, members, 2)
			require.Greater(t, members[1].State.ManualPrimaryUntil, now)
			routes, err = model.CoalesceChannelSmartScheduleSchedulingRoutes(members, "")
			require.NoError(t, err)
			require.Len(t, routes, 1)
			assert.Equal(t, 9301, routes[0].ChannelId)
			assert.Zero(t, routes[0].State.ManualPrimaryUntil)
			protected, err := model.ProtectChannelSmartScheduleRouteOnShortTermFailure(9301, "vip", "due", now+600, "失败", "")
			require.NoError(t, err)
			assert.True(t, protected.Handled)

			// An excluded sibling cannot lend its availability to a paused or disabled member.
			members[0].State.Excluded = true
			routes, err = model.CoalesceChannelSmartScheduleSchedulingRoutes(members, "")
			require.NoError(t, err)
			require.Len(t, routes, 1)
			assert.True(t, routes[0].TrafficPaused(now))
			assert.Equal(t, []int{9301, 9302}, routes[0].LogicalMemberIds)
			members[1].TrafficPausedUntil, members[1].Enabled = 0, false
			routes, err = model.CoalesceChannelSmartScheduleSchedulingRoutes(members, "")
			require.NoError(t, err)
			require.Len(t, routes, 1)
			assert.False(t, routes[0].Enabled)

			require.NoError(t, service.DeleteLogicalChannelGroup(group.Id, group.Revision))
			var detached []model.Channel
			require.NoError(t, db.Where("id IN ?", []int{9301, 9302}).Find(&detached).Error)
			require.Len(t, detached, 2)
			for _, channel := range detached {
				assert.Nil(t, channel.LogicalChannelID)
			}
		})
	}
}

func TestChannelSmartScheduleImmediateEjectionDatabaseMatrix(t *testing.T) {
	for _, engine := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(engine, func(t *testing.T) {
			db := setupImmediateEjectionDatabase(t, engine)
			cases := []struct {
				name             string
				enabled          *bool
				stabilityOff     bool
				windowRate       bool
				legacyThreshold  bool
				temporaryTraffic bool
				initialState     string
				scheduledProbe   bool
				wantProtection   bool
			}{
				{name: "legacy policy retains consecutive ejection", wantProtection: true},
				{name: "enabled consecutive failures eject", enabled: common.GetPointer(true), wantProtection: true},
				{name: "disabled consecutive failures preserve routing", enabled: common.GetPointer(false)},
				{name: "enabled failure rate ejects across successes", enabled: common.GetPointer(true), windowRate: true, wantProtection: true},
				{name: "disabled failure rate preserves routing", enabled: common.GetPointer(false), windowRate: true},
				{name: "disabled legacy failure count preserves routing", enabled: common.GetPointer(false), legacyThreshold: true},
				{name: "normal traffic still requires stability", enabled: common.GetPointer(true), stabilityOff: true},
				{name: "temporary traffic requires stability", enabled: common.GetPointer(true), stabilityOff: true, temporaryTraffic: true},
				{name: "temporary failure rate requires stability", enabled: common.GetPointer(true), stabilityOff: true, temporaryTraffic: true, windowRate: true},
				{name: "enabled temporary traffic ejects", enabled: common.GetPointer(true), temporaryTraffic: true, wantProtection: true},
				{name: "disabled stability does not renew trial protection", enabled: common.GetPointer(true), stabilityOff: true, initialState: model.ChannelSmartScheduleStabilityProbing},
				{name: "disabled temporary traffic preserves routing", enabled: common.GetPointer(false), stabilityOff: true, temporaryTraffic: true},
				{name: "disabled ejection preserves trial failure protection", enabled: common.GetPointer(false), initialState: model.ChannelSmartScheduleStabilityProbing, wantProtection: true},
				{name: "disabled ejection preserves degraded probe renewal", enabled: common.GetPointer(false), initialState: model.ChannelSmartScheduleStabilityDegraded, scheduledProbe: true, wantProtection: true},
			}
			for index, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					policy := channelSmartScheduleTestGroupPolicy(
						"vip", channelMonitorSmartScheduleStrategyRatio, !tc.stabilityOff,
						channelMonitorSmartScheduleApplyPriorityWeight, []string{"model-a"}, 100, 80, 30,
					)
					policy.ImmediateEjectionEnabled = tc.enabled
					policy.ConsecutiveFailureThreshold = common.GetPointer(2)
					policy.BurstFailureWindowMinutes = common.GetPointer(1)
					policy.BurstFailureWindowRequests = common.GetPointer(3)
					policy.BurstFailureThresholdPercent = common.GetPointer(100.0)
					policy.BurstFailureWindowSeconds, policy.BurstFailureThreshold = nil, nil
					policy.DegradedProbeEnabled = common.GetPointer(true)
					if tc.windowRate {
						policy.ConsecutiveFailureThreshold = common.GetPointer(3)
						policy.BurstFailureThresholdPercent = common.GetPointer(50.0)
					}
					if tc.legacyThreshold {
						policy.ConsecutiveFailureThreshold = common.GetPointer(100)
						policy.BurstFailureThresholdPercent = nil
						policy.BurstFailureThreshold = common.GetPointer(1)
					}
					usePersistedChannelMonitorOptions(t, db, map[string]string{
						channelMonitorSmartScheduleEnabledOption:           "true",
						channelMonitorSmartScheduleGroupPoliciesOption:     channelSmartScheduleTestGroupPoliciesJSON(t, policy),
						channelMonitorSmartScheduleControlRevisionOption:   "ejection-test",
						channelMonitorSmartScheduleRateLimitCooldownOption: "0",
					})
					var saved model.Option
					require.NoError(t, db.Where(&model.Option{Key: channelMonitorSmartScheduleGroupPoliciesOption}).First(&saved).Error)
					var decoded []channelSmartScheduleGroupPolicy
					require.NoError(t, common.UnmarshalJsonStr(saved.Value, &decoded))
					require.Len(t, decoded, 1)
					wantEnabled := tc.enabled == nil || *tc.enabled
					assert.Equal(t, wantEnabled, decoded[0].policy().ImmediateEjectionEnabled)
					normalized, err := normalizeChannelSmartScheduleGroupPolicies(decoded)
					require.NoError(t, err)
					require.NotNil(t, normalized[0].ImmediateEjectionEnabled)
					assert.Equal(t, wantEnabled, *normalized[0].ImmediateEjectionEnabled)

					channelID, now := 9100+index, common.GetTimestamp()
					priority, weight := int64(100), uint(40)
					require.NoError(t, db.Create(&model.Channel{
						Id: channelID, Name: tc.name, Status: common.ChannelStatusEnabled,
						Group: "vip", Models: "model-a", Priority: &priority, Weight: &weight,
					}).Error)
					ability := model.Ability{ChannelId: channelID, Group: "vip", Model: "model-a", Enabled: true, Priority: &priority, Weight: weight}
					state := model.ChannelSmartScheduleRouteState{
						ChannelId: channelID, GroupName: "vip", ModelName: "model-a", ParticipationSet: true,
						Revision: 1, BaseRank: 1, BasePriority: priority, BaseWeight: weight, StabilityState: tc.initialState,
					}
					if tc.temporaryTraffic {
						state.TemporaryTrafficKind = model.ChannelSmartScheduleTemporaryTrafficExploration
						state.TemporaryTrafficSince = now - 30
					}
					if tc.initialState != "" {
						state.StabilitySince, state.StabilityUntil = now-30, now+60
						state.StabilitySavedPriority, state.StabilitySavedWeight = priority, weight
						ability.Priority, ability.Weight = common.GetPointer(int64(0)), 0
					}
					require.NoError(t, db.Create(&ability).Error)
					require.NoError(t, db.Create(&state).Error)
					health := channelSmartScheduleRuntimeHealthSnapshot{
						CoverageStart: now - 60,
						RequestEvents: []channelSmartScheduleRuntimeRequestEvent{
							{Timestamp: now - 3}, {Timestamp: now - 2, Failure: true}, {Timestamp: now - 1, Failure: true},
						},
					}
					if tc.windowRate {
						health.RequestEvents[0].Failure, health.RequestEvents[1].Failure = true, false
					}
					if tc.initialState != "" {
						health.RequestEvents = []channelSmartScheduleRuntimeRequestEvent{{Timestamp: now - 1, Failure: true}}
						request, err := channelSmartScheduleProbeRecoveryRequest(channelID, "model-a", now, tc.scheduledProbe, "")
						require.NoError(t, err)
						if tc.stabilityOff {
							assert.Nil(t, request)
						} else {
							require.NotNil(t, request, "disabling ejection must still allow recovery of existing protection")
							require.Len(t, request.Routes, 1)
							assert.Equal(t, *policy.RecoverySuccessThreshold, request.Routes[0].RecoverySuccessThreshold)
						}
					}
					runtimeError := types.NewErrorWithStatusCode(errors.New("上游返回 503"), types.ErrorCodeGetChannelFailed, 503)
					require.NoError(t, applyChannelSmartScheduleRuntimeFailureWithSource(
						channelID, "model-a", runtimeError, tc.scheduledProbe, false, false, &health, false, now, 0,
					))
					var actualState model.ChannelSmartScheduleRouteState
					var actualAbility model.Ability
					require.NoError(t, db.First(&actualState, state.Id).Error)
					require.NoError(t, db.Where(&model.Ability{ChannelId: channelID, Group: "vip", Model: "model-a"}).First(&actualAbility).Error)
					require.NotNil(t, actualAbility.Priority)
					if !tc.wantProtection {
						assert.Equal(t, state, actualState)
						assert.Equal(t, *ability.Priority, *actualAbility.Priority)
						assert.Equal(t, ability.Weight, actualAbility.Weight)
						return
					}
					assert.Equal(t, model.ChannelSmartScheduleStabilityDegraded, actualState.StabilityState)
					assert.Equal(t, now+30*60, actualState.StabilityUntil)
					assert.Empty(t, actualState.TemporaryTrafficKind)
					assert.Zero(t, *actualAbility.Priority)
					assert.Zero(t, actualAbility.Weight)
				})
			}
		})
	}
}
