package model

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

func TestChannelModifierRoutingDatabaseMatrix(t *testing.T) {
	for _, engine := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(engine, func(t *testing.T) {
			var dialector gorm.Dialector
			databaseType := common.DatabaseTypeSQLite
			switch engine {
			case "mysql":
				dsn := os.Getenv("SCHEDULE_FIX_MYSQL_DSN")
				if dsn == "" {
					t.Skip("SCHEDULE_FIX_MYSQL_DSN is not set")
				}
				dialector, databaseType = mysql.Open(dsn), common.DatabaseTypeMySQL
			case "postgres":
				dsn := os.Getenv("SCHEDULE_FIX_POSTGRES_DSN")
				if dsn == "" {
					t.Skip("SCHEDULE_FIX_POSTGRES_DSN is not set")
				}
				dialector, databaseType = postgres.Open(dsn), common.DatabaseTypePostgreSQL
			default:
				dialector = sqlite.Open(filepath.Join(t.TempDir(), "modifiers.db"))
			}
			db, err := gorm.Open(dialector, &gorm.Config{NamingStrategy: schema.NamingStrategy{TablePrefix: fmt.Sprintf("mod%x_", time.Now().UnixNano())}})
			require.NoError(t, err)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
			models := []any{&Channel{}, &Ability{}, &ChannelSmartScheduleRouteState{}, &ChannelSmartScheduleGroupPause{}}
			require.NoError(t, db.AutoMigrate(models...))
			t.Cleanup(func() { require.NoError(t, db.Migrator().DropTable(models...)) })
			originalDB, originalCache, originalRedis := DB, common.MemoryCacheEnabled, common.RedisEnabled
			originalMain, originalLog := common.MainDatabaseType(), common.LogDatabaseType()
			originalRoutes, originalChannels := channelSmartScheduleRouteCache, channelsIDM
			DB, common.MemoryCacheEnabled, common.RedisEnabled = db, true, false
			common.SetDatabaseTypes(databaseType, originalLog)
			initCol()
			t.Cleanup(func() {
				DB, common.MemoryCacheEnabled, common.RedisEnabled = originalDB, originalCache, originalRedis
				channelSmartScheduleRouteCache, channelsIDM = originalRoutes, originalChannels
				common.SetDatabaseTypes(originalMain, originalLog)
				initCol()
			})
			t.Setenv(ChannelLogicalGroupGlobalEnableEnv, "false")
			settings := model_setting.GetGlobalSettings()
			originalBlacklist := settings.ThinkingModelBlacklist
			settings.ThinkingModelBlacklist = append(append([]string(nil), originalBlacklist...), "re:.*@sha256:.*")
			t.Cleanup(func() { settings.ThinkingModelBlacklist = originalBlacklist })
			for _, tc := range []struct {
				name, request, base              string
				exact, excludeExact, unavailable bool
			}{
				{name: "effort modifier", request: "gpt-5@effort:high", base: "gpt-5"},
				{name: "thinking modifier", request: "claude-3-7-sonnet@thinking:on", base: "claude-3-7-sonnet"},
				{name: "legacy alias", request: "claude-3-7-sonnet-thinking", base: "claude-3-7-sonnet"},
				{name: "explicit route wins", request: "gpt-5@effort:high", base: "gpt-5", exact: true},
				{name: "excluded explicit route falls back", request: "gpt-5@effort:high", base: "gpt-5", exact: true, excludeExact: true},
				{name: "opaque family name", request: "qwen-max", base: "qwen", unavailable: true},
				{name: "exempt at name", request: "opaque@sha256:deadbeef", base: "opaque", unavailable: true},
				{name: "legacy wildcard", request: "gpt-4o-gizmo-example", base: "gpt-4o-gizmo-*"},
			} {
				t.Run(tc.name, func(t *testing.T) {
					group := strings.ReplaceAll(tc.name, " ", "_")
					priority, weight := int64(10), uint(100)
					base := &Channel{Name: "base", Status: common.ChannelStatusEnabled, Priority: &priority, Weight: &weight, Models: tc.base, Group: group}
					require.NoError(t, db.Create(base).Error)
					channelsIDM = map[int]*Channel{base.Id: base}
					abilities := []*Ability{{ChannelId: base.Id, Group: group, Model: tc.base, Enabled: true, Priority: &priority, Weight: weight}}
					states := []ChannelSmartScheduleRouteState{{ChannelId: base.Id, GroupName: group, ModelName: tc.base, ParticipationSet: true}}
					options := ChannelSelectionOptions{}
					wantID := base.Id
					if tc.exact {
						exact := &Channel{Name: "exact", Status: common.ChannelStatusEnabled, Models: tc.request, Group: group}
						require.NoError(t, db.Create(exact).Error)
						channelsIDM[exact.Id] = exact
						abilities = append(abilities, &Ability{ChannelId: exact.Id, Group: group, Model: tc.request, Enabled: true, Weight: 1})
						states = append(states, ChannelSmartScheduleRouteState{ChannelId: exact.Id, GroupName: group, ModelName: tc.request, ParticipationSet: true})
						wantID = exact.Id
						if tc.excludeExact {
							options.ExcludedChannelIds, wantID = []int{exact.Id}, base.Id
						}
					}
					require.NoError(t, db.Create(&abilities).Error)
					require.NoError(t, db.Create(&states).Error)
					channelSmartScheduleRouteCache = buildChannelSmartScheduleRouteCacheFromStates(abilities, channelsIDM, states)
					if tc.excludeExact {
						t.Run("strict model order never leaks to base", func(t *testing.T) {
							ids := []int{abilities[1].ChannelId}
							raw, err := common.Marshal([]map[string]any{{"group": group, "models": []string{tc.request},
								"fixed_order": map[string]any{"mode": "manual", "allow_fallback": false, "channel_ids": ids}}})
							require.NoError(t, err)
							useChannelSmartScheduleTrafficPolicy(t, true, string(raw))
							selected, err := GetRandomSatisfiedChannel(group, tc.request, 0, nil, options)
							require.NoError(t, err)
							assert.Nil(t, selected)
							assert.NotEqual(t, ChannelSmartScheduleAffinityEligible, ChannelSmartScheduleAffinityEligibility(group, tc.request, base.Id, "", options))
						})
					}
					for _, managed := range []bool{false, true} {
						t.Run(fmt.Sprintf("managed=%t", managed), func(t *testing.T) {
							policies, err := common.Marshal([]map[string]any{{"group": group, "models": []string{tc.base}}})
							require.NoError(t, err)
							useChannelSmartScheduleTrafficPolicy(t, managed, string(policies))
							selected, err := GetRandomSatisfiedChannel(group, tc.request, 0, nil, options)
							require.NoError(t, err)
							if tc.unavailable {
								assert.Nil(t, selected)
								assert.False(t, IsChannelEnabledForGroupModel(group, tc.request, base.Id))
								return
							}
							require.NotNil(t, selected)
							assert.Equal(t, wantID, selected.Id)
							assert.True(t, IsChannelEnabledForGroupModel(group, tc.request, selected.Id))
							assert.Equal(t, ChannelSmartScheduleAffinityEligible, ChannelSmartScheduleAffinityEligibility(group, tc.request, selected.Id, "", options))
						})
					}
				})
			}
			query := "SELECT version()"
			if engine == "sqlite" {
				query = "SELECT sqlite_version()"
			}
			var version string
			require.NoError(t, db.Raw(query).Scan(&version).Error)
			t.Logf("database version: %s", version)
		})
	}
}

func TestSmartScheduleAutomaticScoreUpgrade(t *testing.T) {
	for _, engine := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(engine, func(t *testing.T) {
			var db *gorm.DB
			if engine == "sqlite" {
				db = setupChannelSmartScheduleRouteTestDB(t)
			}
			db = setupChannelSmartScheduleMonitorSnapshotMatrixDB(t, engine, db)
			require.False(t, db.Migrator().HasTable(&channelSmartScheduleRouteScore{}))
			previous := automaticRouteScoreState.Load()
			t.Cleanup(func() {
				automaticRouteScoreState.Store(previous)
				assert.NoError(t, db.Migrator().DropTable(&channelSmartScheduleRouteScore{}))
			})
			t.Setenv(routeScoreStorageEnv, "auto")
			require.Error(t, initializeRouteScoreStorage(db, false))
			details, err := EncodeChannelSmartScheduleScoreDetails(&ChannelSmartScheduleScoreDetails{
				Version: ChannelSmartScheduleScoreDetailsVersion, Strategy: "自动切换", WindowEnd: 123,
			})
			require.NoError(t, err)
			// Cross the commit boundary so a damaged copy must also undo
			// references already published by the preceding batch.
			routes := make([]ChannelSmartScheduleRouteState, 129)
			for i := range routes {
				routes[i] = ChannelSmartScheduleRouteState{ChannelId: i + 1, GroupName: "vip", ModelName: "model-a",
					LastScheduleScoreDetails: details, Revision: 42, RollingStabilityUpdatedAt: 101}
			}
			require.NoError(t, db.CreateInBatches(&routes, 16).Error)
			last := routes[len(routes)-1].Id
			corrupted := false
			require.NoError(t, db.Callback().Create().After("gorm:create").Register("test:damaged-score", func(tx *gorm.DB) {
				if tx.Statement.Table == "channel_smart_schedule_route_scores" {
					result := tx.Session(&gorm.Session{NewDB: true}).Model(&channelSmartScheduleRouteScore{}).
						Where("route_id = ?", last).UpdateColumn("details", "damaged")
					tx.AddError(result.Error)
					corrupted = result.RowsAffected == 1
				}
			}))
			err = initializeRouteScoreStorage(db, true)
			require.NoError(t, err)
			require.False(t, corrupted)
			var copies int64
			require.NoError(t, db.Model(&channelSmartScheduleRouteScore{}).Count(&copies).Error)
			require.Zero(t, copies, "startup must not wait for historical copies")
			RunAutomaticRouteScoreMigration(t.Context())
			require.NoError(t, db.Callback().Create().Remove("test:damaged-score"))
			require.True(t, corrupted)
			var restored []ChannelSmartScheduleRouteState
			require.NoError(t, db.Order("id").Find(&restored).Error)
			require.Equal(t, routes, restored)
			// A change made while running inline must win over the stale copy.
			routes[0].LastScheduleScoreDetails = ""
			require.NoError(t, saveChannelSmartScheduleRouteStateTx(db, &routes[0]))
			// Interrupt between commits. Both formats must remain readable
			// during shutdown and on restart before the worker resumes.
			require.NoError(t, initializeRouteScoreStorage(db, true))
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			pages := 0
			require.NoError(t, db.Callback().Query().Before("gorm:query").Register("test:interrupt-copy", func(tx *gorm.DB) {
				if _, ok := tx.Statement.Dest.(*[]int64); ok && tx.Statement.Context == ctx {
					pages++
					if pages == 2 {
						cancel()
					}
				}
			}))
			RunAutomaticRouteScoreMigration(ctx)
			require.NoError(t, db.Callback().Query().Remove("test:interrupt-copy"))
			require.ErrorIs(t, ctx.Err(), context.Canceled)
			var references int64
			require.NoError(t, db.Model(&ChannelSmartScheduleRouteState{}).Where("last_schedule_score_details = ?", externalRouteScore).Count(&references).Error)
			require.Positive(t, references)
			require.Less(t, references, int64(len(routes)-1))
			// Rescore an already migrated route and clear a candidate after
			// selection but before the worker locks it. Both edits must win.
			resume, stop := context.WithCancel(t.Context())
			defer stop()
			changed, err := EncodeChannelSmartScheduleScoreDetails(&ChannelSmartScheduleScoreDetails{
				Version: ChannelSmartScheduleScoreDetailsVersion, Strategy: "更新", WindowEnd: 456,
			})
			require.NoError(t, err)
			edited := false
			require.NoError(t, db.Callback().Query().After("gorm:query").Register("test:live-rescore", func(tx *gorm.DB) {
				ids, ok := tx.Statement.Dest.(*[]int64)
				if !ok || edited || tx.Statement.Context != resume || len(*ids) == 0 {
					return
				}
				edited = true
				routes[1].LastScheduleScoreDetails = changed
				routes[1].Revision++
				idx := slices.IndexFunc(routes, func(route ChannelSmartScheduleRouteState) bool { return route.Id == (*ids)[0] })
				require.NotEqual(t, -1, idx)
				routes[idx].LastScheduleScoreDetails = ""
				routes[idx].Revision++
				tx.AddError(db.Transaction(func(edit *gorm.DB) error {
					if err := saveChannelSmartScheduleRouteStateTx(edit, &routes[1]); err != nil {
						return err
					}
					return saveChannelSmartScheduleRouteStateTx(edit, &routes[idx])
				}))
			}))
			for range 2 {
				require.NoError(t, initializeRouteScoreStorage(db, true))
				var loaded []ChannelSmartScheduleRouteState
				require.NoError(t, loadScoredRouteStates(db.Order("id"), &loaded))
				require.Equal(t, routes, loaded)
				RunAutomaticRouteScoreMigration(resume)
				require.True(t, edited)
				require.NoError(t, loadScoredRouteStates(db.Order("id"), &loaded))
				require.Equal(t, routes, loaded)
				require.NoError(t, db.Model(&channelSmartScheduleRouteScore{}).Count(&copies).Error)
				assert.EqualValues(t, len(routes)-2, copies, "cleared scores cannot leave stale copies")
				var lastRoute ChannelSmartScheduleRouteState
				require.NoError(t, db.First(&lastRoute, last).Error)
				assert.Equal(t, externalRouteScore, lastRoute.LastScheduleScoreDetails)
				var rescored ChannelSmartScheduleRouteState
				require.NoError(t, db.First(&rescored, routes[1].Id).Error)
				assert.Equal(t, externalRouteScore, rescored.LastScheduleScoreDetails)
			}
			require.NoError(t, db.Callback().Query().Remove("test:live-rescore"))
			require.NoError(t, db.Delete(&channelSmartScheduleRouteScore{}, last).Error)
			require.ErrorContains(t, initializeRouteScoreStorage(db, true), "分表评分明细缺失")
			var missing ChannelSmartScheduleRouteState
			require.NoError(t, db.First(&missing, last).Error)
			assert.Equal(t, externalRouteScore, missing.LastScheduleScoreDetails)
		})
	}
}

func TestSmartScheduleRoutingDatabaseMatrix(t *testing.T) {
	for _, engine := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(engine, func(t *testing.T) {
			var dialector gorm.Dialector
			databaseType := common.DatabaseTypeSQLite
			switch engine {
			case "mysql":
				dsn := os.Getenv("SCHEDULE_FIX_MYSQL_DSN")
				if dsn == "" {
					t.Skip("SCHEDULE_FIX_MYSQL_DSN is not set")
				}
				dialector, databaseType = mysql.Open(dsn), common.DatabaseTypeMySQL
			case "postgres":
				dsn := os.Getenv("SCHEDULE_FIX_POSTGRES_DSN")
				if dsn == "" {
					t.Skip("SCHEDULE_FIX_POSTGRES_DSN is not set")
				}
				dialector, databaseType = postgres.Open(dsn), common.DatabaseTypePostgreSQL
			default:
				dialector = sqlite.Open(filepath.Join(t.TempDir(), "routing.db"))
			}
			db, err := gorm.Open(dialector, &gorm.Config{})
			require.NoError(t, err)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
			originalDB, originalMemory := DB, common.MemoryCacheEnabled
			originalMain, originalLog := common.MainDatabaseType(), common.LogDatabaseType()
			DB, common.MemoryCacheEnabled = db, false
			common.SetDatabaseTypes(databaseType, originalLog)
			initCol()
			t.Cleanup(func() {
				DB, common.MemoryCacheEnabled = originalDB, originalMemory
				common.SetDatabaseTypes(originalMain, originalLog)
				initCol()
			})
			useChannelSmartScheduleTrafficPolicy(t, true, `[{"group":"vip","models":["model-a"]}]`)
			t.Setenv(ChannelLogicalGroupGlobalEnableEnv, "true")
			require.NoError(t, db.AutoMigrate(&Channel{}, &Ability{}, &ChannelSmartScheduleRouteState{},
				&ChannelSmartScheduleGroupPause{}, &ChannelLogicalGroup{}, &ChannelLogicalGroupMember{},
				&ChannelLogicalSmartScheduleRouteState{}, &ChannelSmartScheduleModelSampleState{}))
			t.Setenv(routeScoreStorageEnv, "inline")
			require.NoError(t, db.AutoMigrate(&channelSmartScheduleRouteScore{}))
			db = db.Begin()
			require.NoError(t, db.Error)
			DB = db
			t.Cleanup(func() { require.NoError(t, db.Rollback().Error) })
			logical := ChannelLogicalGroup{Id: 90000, Name: "routing-consistency", Status: ChannelLogicalGroupStatusEnabled, Revision: 1}
			require.NoError(t, db.Create(&logical).Error)
			channels := []Channel{
				{Name: "member-a", Status: common.ChannelStatusEnabled, LogicalChannelID: &logical.Id},
				{Name: "member-b", Status: common.ChannelStatusEnabled, LogicalChannelID: &logical.Id},
				{Name: "independent", Status: common.ChannelStatusEnabled},
			}
			require.NoError(t, db.Create(&channels).Error)
			require.NoError(t, db.Create(&[]ChannelLogicalGroupMember{
				{LogicalGroupID: logical.Id, ChannelID: channels[0].Id, Weight: 100, AddressFingerprint: strings.Repeat("a", 64)},
				{LogicalGroupID: logical.Id, ChannelID: channels[1].Id, Weight: 0, AddressFingerprint: strings.Repeat("a", 64)},
			}).Error)
			score := 0.84
			details := &ChannelSmartScheduleScoreDetails{
				Version: ChannelSmartScheduleScoreDetailsVersion, FinalScore: &score,
				Decision: ChannelSmartScheduleScoreDecision{SelectedPrimaryChannelId: channels[0].Id},
			}
			encodedDetails, err := EncodeChannelSmartScheduleScoreDetails(details)
			require.NoError(t, err)
			rows := make([]ChannelSmartScheduleRoute, 0, 3)
			for index, channel := range channels {
				priority := int64(100)
				if index == 2 {
					priority = 50
				}
				state := ChannelSmartScheduleRouteState{
					ChannelId: channel.Id, GroupName: "vip", ModelName: "model-a", ParticipationSet: true,
					LastScheduleScoreDetails: encodedDetails,
				}
				require.NoError(t, db.Create(&Ability{ChannelId: channel.Id, Group: "vip", Model: "model-a", Enabled: true, Priority: &priority, Weight: 100}).Error)
				require.NoError(t, db.Create(&state).Error)
				rows = append(rows, ChannelSmartScheduleRoute{ChannelId: channel.Id, Group: "vip", Model: "model-a", Enabled: true,
					ChannelStatus: common.ChannelStatusEnabled, Priority: priority, Weight: 100, State: state})
			}
			var storedState ChannelSmartScheduleRouteState
			require.NoError(t, db.Where("channel_id = ?", channels[0].Id).First(&storedState).Error)
			storedDetails, err := storedState.LastScheduleScoreDetails.Decode()
			require.NoError(t, err)
			assert.Equal(t, details, storedDetails)
			payload, err := common.Marshal(channelLogicalSmartScheduleRoutePayload{
				State:               ChannelSmartScheduleRouteState{ParticipationSet: true, LastScheduleScoreDetails: encodedDetails},
				EffectiveRoutingSet: true, EffectivePriority: 10, EffectiveWeight: 100,
			})
			require.NoError(t, err)
			require.NoError(t, db.Create(&ChannelLogicalSmartScheduleRouteState{LogicalGroupID: logical.Id, LogicalRevision: 1,
				GroupName: "vip", ModelName: "model-a", StateJSON: ChannelSmartScheduleSamplesJSON(payload)}).Error)
			selected, err := GetRandomSatisfiedChannel("vip", "model-a", 0, nil)
			require.NoError(t, err)
			require.NotNil(t, selected)
			assert.Equal(t, channels[2].Id, selected.Id)
			assert.Equal(t, ChannelSmartScheduleAffinityEligible,
				ChannelSmartScheduleAffinityCandidateEligibilityExcluding("vip", "model-a", channels[0].Id, "", nil))
			views, err := GetChannelSmartScheduleRouteRuntimeViewsWithContext(context.Background(), rows)
			require.NoError(t, err)
			assert.Equal(t, int64(10), views[channelSmartScheduleRouteKey(channels[0].Id, "vip", "model-a")].Priority)
			viewState := views[channelSmartScheduleRouteKey(channels[0].Id, "vip", "model-a")].State
			require.NotNil(t, viewState)
			viewDetails, err := viewState.LastScheduleScoreDetails.Decode()
			require.NoError(t, err)
			assert.Equal(t, details, viewDetails)
			selected, err = SelectChannelSmartScheduleAffinityMemberExcluding("vip", "model-a", channels[0].Id, "",
				map[int]struct{}{channels[2].Id: {}})
			require.NoError(t, err)
			require.NotNil(t, selected)
			assert.Equal(t, channels[0].Id, selected.Id)
			t.Run("ordered logical candidates and retry exclusions", func(t *testing.T) {
				raw, err := common.Marshal([]map[string]any{{"group": "vip", "models": []string{"model-a"},
					"fixed_order": map[string]any{"mode": "manual", "channel_ids": []int{channels[1].Id, channels[2].Id}}}})
				require.NoError(t, err)
				useChannelSmartScheduleTrafficPolicy(t, true, string(raw))
				// The listed member has zero weight. Its healthy sibling should
				// serve even though the automatic score favors the independent route.
				a, b, c := channels[0].Id, channels[1].Id, channels[2].Id
				for _, tc := range []struct {
					exclude []int
					want    int
				}{{nil, a}, {[]int{b}, a}, {[]int{a, b}, c}, {nil, a}} {
					options := ChannelSelectionOptions{ExcludedChannelIds: tc.exclude}
					ch, err := GetRandomSatisfiedChannel("vip", "model-a", 0, nil, options)
					require.NoError(t, err)
					require.NotNil(t, ch)
					assert.Equal(t, tc.want, ch.Id)
					assert.Equal(t, ChannelSmartScheduleAffinityEligible, ChannelSmartScheduleAffinityEligibility("vip", "model-a", tc.want, "", options))
				}
				assert.Equal(t, ChannelSmartScheduleAffinityEligible, ChannelSmartScheduleAffinityEligibility("vip", "model-a", c, ""))
				assert.Equal(t, ChannelSmartScheduleAffinityTemporarilyUnavailable, ChannelSmartScheduleAffinityEligibility("vip", "model-a", b, ""))
			})
			t.Run("new logical revision separates trials from healthy members", func(t *testing.T) {
				// The old shared state cannot describe the new membership. The
				// probing member has all the group weight, the healthy one none.
				a, b, c := channels[0].Id, channels[1].Id, channels[2].Id
				raw, err := common.Marshal([]map[string]any{{"group": "vip", "models": []string{"model-a"},
					"fixed_order": map[string]any{"mode": "manual", "channel_ids": []int{a, c}}}})
				require.NoError(t, err)
				useChannelSmartScheduleTrafficPolicy(t, true, string(raw))
				require.NoError(t, db.Model(&logical).Update("revision", 2).Error)
				require.NoError(t, db.Model(&ChannelSmartScheduleRouteState{}).Where("channel_id = ?", a).
					Updates(map[string]any{"stability_state": ChannelSmartScheduleStabilityProbing, "stability_release_max_prompt_tokens": 100}).Error)
				require.NoError(t, db.Model(&Ability{}).Where("channel_id = ?", a).Update("priority", 0).Error)
				oldChannels, oldCache := channelsIDM, channelSmartScheduleRouteCache
				oldRuntime, oldRouting := logicalChannelRuntimeCache, channelLogicalSmartScheduleRoutingCache
				t.Cleanup(func() {
					common.MemoryCacheEnabled = false
					channelsIDM, channelSmartScheduleRouteCache = oldChannels, oldCache
					logicalChannelRuntimeCache, channelLogicalSmartScheduleRoutingCache = oldRuntime, oldRouting
					assert.NoError(t, db.Model(&logical).Update("revision", 1).Error)
					assert.NoError(t, db.Save(&rows[0].State).Error)
					assert.NoError(t, db.Model(&Ability{}).Where("channel_id = ?", a).Update("priority", 100).Error)
				})
				var abilities []*Ability
				require.NoError(t, db.Where("channel_id IN ?", []int{a, b, c}).Find(&abilities).Error)
				channelsIDM = map[int]*Channel{a: &channels[0], b: &channels[1], c: &channels[2]}
				channelSmartScheduleRouteCache = buildChannelSmartScheduleRouteCache(abilities, channelsIDM)
				logicalChannelRuntimeCache, err = buildLogicalChannelRuntimeSnapshot(db)
				require.NoError(t, err)
				channelLogicalSmartScheduleRoutingCache = nil
				current := append([]ChannelSmartScheduleRoute(nil), rows...)
				current[0].State.StabilityState = ChannelSmartScheduleStabilityProbing
				current[0].State.StabilityReleaseMaxPromptTokens = 100
				current[0].Priority = 0
				for _, cached := range []bool{false, true} {
					common.MemoryCacheEnabled = cached
					selected, err := GetRandomSatisfiedChannel("vip", "model-a", 0, nil)
					require.NoError(t, err)
					require.NotNil(t, selected)
					assert.Equal(t, b, selected.Id, "cached=%t", cached)
					bound, status, err := SelectChannelSmartScheduleAffinity("vip", "model-a", b, "", nil, ChannelSelectionOptions{})
					require.NoError(t, err)
					require.NotNil(t, bound)
					assert.Equal(t, ChannelSmartScheduleAffinityEligible, status)
					assert.Equal(t, b, bound.Id, "cached=%t", cached)
					assert.Equal(t, ChannelSmartScheduleAffinityTemporarilyUnavailable,
						ChannelSmartScheduleAffinityEligibility("vip", "model-a", a, ""))
					views, err := GetChannelSmartScheduleRouteRuntimeViewsWithContext(t.Context(), current)
					require.NoError(t, err)
					trial := views[channelSmartScheduleRouteKey(a, "vip", "model-a")]
					require.NotNil(t, trial.FixedOrder)
					require.NotNil(t, trial.State)
					assert.False(t, trial.FixedOrder.Eligible)
					assert.Equal(t, ChannelSmartScheduleStabilityProbing, trial.State.StabilityState)
					assert.Equal(t, logical.Id, trial.LogicalChannelId)
					assert.Equal(t, b, trial.CandidateChannelId)
					assert.Equal(t, []int{b}, trial.LogicalMemberIds)
					assert.Zero(t, trial.Weight)
					// If B cools down, A is still a trial with its input limit.
					selected, err = GetRandomSatisfiedChannel("vip", "model-a", 0, nil, ChannelSelectionOptions{
						ExcludedChannelIds: []int{b}, CooldownChannelIDs: []int{b}, EstimatedPromptTokens: 101,
					})
					require.NoError(t, err)
					require.NotNil(t, selected)
					assert.Equal(t, c, selected.Id, "cached=%t", cached)
				}
			})
			t.Setenv(ChannelLogicalGroupGlobalEnableEnv, "false")
			t.Run("ordered failback changes the default without displacing a healthy binding", func(t *testing.T) {
				a, b, c := channels[2].Id, channels[1].Id, channels[0].Id
				raw, err := common.Marshal([]map[string]any{{"group": "vip", "models": []string{"model-a"},
					"fixed_order": map[string]any{"mode": "manual", "channel_ids": []int{a, b, c}}}})
				require.NoError(t, err)
				useChannelSmartScheduleTrafficPolicy(t, true, string(raw))
				for _, tc := range []struct {
					failed int
					want   int
				}{{0, a}, {a, b}, {0, a}, {b, a}} {
					for _, id := range []int{a, b} {
						state := ""
						if tc.failed == id {
							state = ChannelSmartScheduleStabilityDegraded
						}
						require.NoError(t, db.Model(&ChannelSmartScheduleRouteState{}).Where("channel_id = ?", id).Update("stability_state", state).Error)
					}
					ch, err := GetRandomSatisfiedChannel("vip", "model-a", 0, nil)
					require.NoError(t, err)
					require.NotNil(t, ch)
					assert.Equal(t, tc.want, ch.Id)
					assert.Equal(t, ChannelSmartScheduleAffinityEligible, ChannelSmartScheduleAffinityEligibility("vip", "model-a", tc.want, ""))
					bound, status, err := SelectChannelSmartScheduleAffinity("vip", "model-a", b, "", nil, ChannelSelectionOptions{})
					if tc.failed == b {
						assert.ErrorIs(t, err, ErrLogicalChannelSelectionNoAvailableMembers)
						assert.Nil(t, bound)
						assert.Equal(t, ChannelSmartScheduleAffinityTemporarilyUnavailable, status)
						continue
					}
					require.NoError(t, err)
					require.NotNil(t, bound)
					assert.Equal(t, b, bound.Id)
				}
				require.NoError(t, db.Model(&ChannelSmartScheduleRouteState{}).Where("channel_id = ?", b).Update("stability_state", "").Error)
			})
			views, err = GetChannelSmartScheduleRouteRuntimeViewsWithContext(context.Background(), rows)
			require.NoError(t, err)
			assert.Equal(t, int64(100), views[channelSmartScheduleRouteKey(channels[0].Id, "vip", "model-a")].Priority)
			t.Run("rolling refresh preserves quiet peers and fences older samples", func(t *testing.T) {
				updates := make([]ChannelSmartScheduleRouteResultUpdate, len(rows))
				for i, row := range rows {
					updates[i] = ChannelSmartScheduleRouteResultUpdate{
						ChannelId: row.ChannelId, Group: row.Group, Model: row.Model,
						GuardCurrent: true, ExpectedParticipationSet: true, ExpectedAbilityEnabled: true,
						ExpectedChannelStatus: row.ChannelStatus, ExpectedPriority: row.Priority, ExpectedWeight: row.Weight,
						AdaptiveOverlayOnly: true, RollingStabilitySet: true, RollingStabilityUpdatedAt: 100,
						RollingStabilityScore: &score, RollingStabilitySampleCount: 5,
					}
				}
				active := &updates[2]
				active.AdaptiveHealthSet = true
				active.SamplingStateSet = true
				cleared := *active
				active.AdaptiveHealthState = "healthy"
				active.AdaptiveHealthPressure = 0.25
				active.AdaptiveHealthFirstTokenWarningRequestPercent = 20
				active.AdaptiveHealthSampleCount = 5
				active.AdaptiveHealthLastSampleAt = 99
				active.RollingStabilitySlowCount = 1
				active.RollingStabilityAllowedSlowCount = 2
				active.SamplingDebt = 3
				active.SamplingCandidate = true
				active.SamplingOrder = "ratio"
				active.LastSamplingAt = 97
				active.RoutingSnapshot = &ChannelSmartScheduleRoutingSnapshotUpdate{
					TemporaryTrafficKind:  ChannelSmartScheduleTemporaryTrafficExploration,
					TemporaryTrafficSince: 97, TemporaryTrafficTargetPercent: 5, ExplorationMaxPromptTokens: 512,
				}
				first, err := ApplyChannelSmartScheduleRouteResults(updates)
				require.NoError(t, err)
				require.Len(t, first, len(rows))
				var sampled ChannelSmartScheduleRouteState
				require.NoError(t, db.First(&sampled, rows[2].State.Id).Error)
				assert.Equal(t, active.AdaptiveHealthState, sampled.AdaptiveHealthState)
				assert.Equal(t, active.AdaptiveHealthPressure, sampled.AdaptiveHealthPressure)
				assert.Equal(t, active.AdaptiveHealthFirstTokenWarningRequestPercent, sampled.AdaptiveHealthFirstTokenWarningRequestPercent)
				assert.Equal(t, active.AdaptiveHealthSampleCount, sampled.AdaptiveHealthSampleCount)
				assert.Equal(t, active.AdaptiveHealthLastSampleAt, sampled.AdaptiveHealthLastSampleAt)
				assert.Equal(t, active.RollingStabilityScore, sampled.RollingStabilityScore)
				assert.Equal(t, active.RollingStabilitySlowCount, sampled.RollingStabilitySlowCount)
				assert.Equal(t, active.RollingStabilityAllowedSlowCount, sampled.RollingStabilityAllowedSlowCount)
				assert.Equal(t, active.SamplingDebt, sampled.SamplingDebt)
				assert.True(t, sampled.SamplingCandidate)
				assert.Equal(t, active.SamplingOrder, sampled.SamplingOrder)
				assert.Equal(t, active.LastSamplingAt, sampled.LastSamplingAt)
				assert.Equal(t, active.RoutingSnapshot.TemporaryTrafficKind, sampled.TemporaryTrafficKind)
				assert.Equal(t, active.RoutingSnapshot.TemporaryTrafficSince, sampled.TemporaryTrafficSince)
				assert.Equal(t, active.RoutingSnapshot.TemporaryTrafficTargetPercent, sampled.TemporaryTrafficTargetPercent)
				assert.Equal(t, active.RoutingSnapshot.ExplorationMaxPromptTokens, sampled.ExplorationMaxPromptTokens)

				*active = cleared
				active.RoutingSnapshot = &ChannelSmartScheduleRoutingSnapshotUpdate{}
				for i, outcome := range first {
					require.True(t, outcome.Applied, outcome.ConflictReason)
					updates[i].ExpectedRevision++
					updates[i].RollingStabilityUpdatedAt++
				}
				updates[2].RollingStabilitySampleCount++
				updates[2].RollingStabilityScore = nil
				results, err := ApplyChannelSmartScheduleRouteResults(updates)
				require.NoError(t, err)
				require.Len(t, results, len(rows))
				for i, outcome := range results {
					assert.True(t, outcome.Applied, outcome.ConflictReason)
					assert.False(t, outcome.RoutingChanged)
					var current ChannelSmartScheduleRouteState
					require.NoError(t, db.First(&current, rows[i].State.Id).Error)
					want := rows[i].State
					want.Revision = 2
					want.RollingStabilityUpdatedAt = 101
					want.RollingStabilityScore = updates[i].RollingStabilityScore
					want.RollingStabilitySampleCount = updates[i].RollingStabilitySampleCount
					assert.Equal(t, want, current)
				}
				stale, err := ApplyChannelSmartScheduleRouteResults(updates)
				require.NoError(t, err)
				for _, outcome := range stale {
					assert.False(t, outcome.Applied)
					assert.NotEmpty(t, outcome.ConflictReason)
				}
			})
			t.Run("评分明细分表、局部刷新与回滚", func(t *testing.T) {
				t.Setenv(routeScoreStorageEnv, "dual")
				require.NoError(t, migrateRouteScores(db, "dual"))
				id := rows[0].State.Id
				var original ChannelSmartScheduleRouteState
				require.NoError(t, db.First(&original, id).Error)
				assert.Equal(t, encodedDetails, original.LastScheduleScoreDetails)
				var copyRow channelSmartScheduleRouteScore
				require.NoError(t, db.First(&copyRow, id).Error)
				assert.Equal(t, encodedDetails, copyRow.Details)

				t.Setenv(routeScoreStorageEnv, "split")
				for range 2 {
					require.NoError(t, migrateRouteScores(db, "split"))
				}
				pool, err := GetChannelSmartScheduleRoutePool("vip", "model-a")
				require.NoError(t, err)
				require.Len(t, pool, 3)
				assert.Equal(t, original, pool[0].State)
				require.NoError(t, db.Delete(&copyRow).Error)
				_, err = GetChannelSmartScheduleRouteSummaries()
				require.Error(t, err, "缺失明细必须显式报告")
				require.Error(t, migrateRouteScores(db, "dual"), "不得用空值覆盖丢失的评分")
				hot, err := GetChannelSmartScheduleRoutePoolForRefresh(t.Context(), "vip", "model-a")
				require.NoError(t, err)
				require.Len(t, hot, 3)
				require.NoError(t, db.Create(&copyRow).Error)
				logicalRow, err := seedLogicalSmartScheduleRouteTx(db, ChannelLogicalSmartScheduleRouteState{
					LogicalGroupID: logical.Id, LogicalRevision: 3, GroupName: "vip", ModelName: "model-a",
				}, hot[0].State, 100, 100)
				require.NoError(t, err)
				seeded, err := decodeLogicalSmartScheduleRouteState(logicalRow.StateJSON)
				require.NoError(t, err)
				assert.Equal(t, encodedDetails, seeded.LastScheduleScoreDetails)

				update := ChannelSmartScheduleRouteResultUpdate{
					ChannelId: original.ChannelId, Group: "vip", Model: "model-a",
					AdaptiveOverlayOnly: true, RollingStabilitySet: true, RollingStabilityUpdatedAt: 103,
				}
				_, err = ApplyChannelSmartScheduleRouteResults([]ChannelSmartScheduleRouteResultUpdate{update})
				require.NoError(t, err)
				snapshot, err := loadChannelCacheSnapshot()
				require.NoError(t, err)
				require.Len(t, snapshot.monitorReadModel.Routes, 3)
				assert.Equal(t, encodedDetails, snapshot.monitorReadModel.Routes[0].State.LastScheduleScoreDetails)
				assert.EqualValues(t, 103, snapshot.monitorReadModel.Routes[0].State.RollingStabilityUpdatedAt)

				changed := *details
				changed.WindowEnd = 200
				next, err := EncodeChannelSmartScheduleScoreDetails(&changed)
				require.NoError(t, err)
				full := ChannelSmartScheduleRouteResultUpdate{
					ChannelId: original.ChannelId, Group: "vip", Model: "model-a", Score: &score, ScoreDetails: &changed,
				}
				clearPeer := full
				clearPeer.ChannelId, clearPeer.ScoreDetails = rows[1].ChannelId, nil
				require.ErrorIs(t, db.Transaction(func(tx *gorm.DB) error {
					rolledBack := original
					rolledBack.Revision++
					rolledBack.LastScheduleScoreDetails = next
					if err := saveChannelSmartScheduleRouteStateTx(tx, &rolledBack); err != nil {
						return err
					}
					return assert.AnError
				}), assert.AnError)
				unchanged, err := GetChannelSmartScheduleRoutePool("vip", "model-a")
				require.NoError(t, err)
				require.Len(t, unchanged, 3)
				assert.Equal(t, encodedDetails, unchanged[0].State.LastScheduleScoreDetails)
				assert.Equal(t, original.Revision+1, unchanged[0].State.Revision)
				_, err = ApplyChannelSmartScheduleRouteResults([]ChannelSmartScheduleRouteResultUpdate{full, clearPeer})
				require.NoError(t, err)
				list, err := GetChannelSmartScheduleRouteSummaries()
				require.NoError(t, err)
				require.Len(t, list, 3)
				assert.Equal(t, next, list[0].State.LastScheduleScoreDetails)
				assert.Empty(t, list[1].State.LastScheduleScoreDetails)
				assert.Equal(t, encodedDetails, list[2].State.LastScheduleScoreDetails)

				t.Setenv(routeScoreStorageEnv, "inline")
				require.Error(t, initializeRouteScoreStorage(db, false))
				t.Setenv(routeScoreStorageEnv, "split")
				require.NoError(t, deleteObsoleteChannelSmartScheduleRouteStates(db, rows[2].ChannelId, nil))
				var remaining []channelSmartScheduleRouteScore
				require.NoError(t, db.Find(&remaining).Error)
				require.Len(t, remaining, 1)
				assert.Equal(t, next, remaining[0].Details)

				t.Setenv(routeScoreStorageEnv, "dual")
				for range 2 {
					require.NoError(t, migrateRouteScores(db, "dual"))
				}
				t.Setenv(routeScoreStorageEnv, "inline")
				require.NoError(t, initializeRouteScoreStorage(db, false))
				var restored []ChannelSmartScheduleRouteState
				require.NoError(t, db.Order("id").Find(&restored).Error)
				require.Len(t, restored, 2)
				assert.Equal(t, list[0].State, restored[0])
				assert.Equal(t, list[1].State, restored[1])
			})
			versionQuery := "SELECT version()"
			if engine == "sqlite" {
				versionQuery = "SELECT sqlite_version()"
			}
			var version string
			require.NoError(t, db.Raw(versionQuery).Scan(&version).Error)
			t.Logf("database version: %s", version)
		})
	}
}
