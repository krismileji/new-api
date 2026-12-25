package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func setupTokenProtectionTest(t *testing.T, dialects ...gorm.Dialector) (*gorm.DB, *model.Token) {
	t.Helper()
	t.Setenv("TOKEN_AUTO_DISABLE_JOURNAL_DIR", t.TempDir())
	var dialect gorm.Dialector = sqlite.Open(t.TempDir() + "/tokens.db")
	if len(dialects) > 0 {
		dialect = dialects[0]
	}
	db, err := gorm.Open(dialect, &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	oldDB, oldManager, redis := model.DB, tokenProtection.Load(), common.RedisEnabled
	model.DB, common.RedisEnabled = db, false
	require.NoError(t, db.AutoMigrate(&model.Token{}, &model.TokenAutoDisableConfig{}, &model.TokenAutoDisableRecord{}, &model.ChannelMonitorRequestStatsDisable{}))
	token := &model.Token{Id: 9001, UserId: 42, Key: "auto-disable-test-key", Name: "测试 Key", Status: common.TokenStatusEnabled, ExpiredTime: -1, RemainQuota: 500}
	require.NoError(t, db.Create(token).Error)
	ctx, cancel := context.WithCancel(context.Background())
	require.NoError(t, InitTokenAutoDisable(ctx))
	t.Cleanup(func() {
		cancel()
		tokenProtection.Store(oldManager)
		model.DB, common.RedisEnabled = oldDB, redis
		sqlDB, err := db.DB()
		require.NoError(t, err)
		require.NoError(t, sqlDB.Close())
	})
	return db, token
}

func tokenProtectionTestSettings() TokenAutoDisableSettings {
	return TokenAutoDisableSettings{Enabled: true, Rules: []TokenAutoDisableRule{{Id: "policy", Name: "内容拒绝", Enabled: true, StatusCodes: []int{403}, Keywords: []string{"policy violation"}, ResponseStatus: 451, ResponseMessage: "此 Key 已被禁用"}}}
}

func TestTokenProtectionTerminationRetainsCorrelatedEvidence(t *testing.T) {
	engine := os.Getenv("TOKEN_PROTECTION_LOG_TEST_ENGINE")
	if engine == "" {
		engine = "sqlite"
	}
	var dialect gorm.Dialector
	switch engine {
	case "sqlite":
		dialect = sqlite.Open(t.TempDir() + "/logs.db")
	case "mysql", "postgres":
		dsn := os.Getenv("TOKEN_PROTECTION_LOG_TEST_DSN")
		// External runs must use the disposable database for this regression.
		require.Contains(t, dsn, "/new_api_token_log_test")
		if engine == "mysql" {
			dialect = mysql.Open(dsn)
		} else {
			dialect = postgres.Open(dsn)
		}
	default:
		t.Fatalf("unsupported test database: %s", engine)
	}
	oldMainType, oldLogType := common.MainDatabaseType(), common.LogDatabaseType()
	common.SetDatabaseTypes(common.DatabaseType(engine), common.DatabaseType(engine))
	t.Cleanup(func() { common.SetDatabaseTypes(oldMainType, oldLogType) })
	for _, settled := range []bool{false, true} {
		t.Run(map[bool]string{false: "before-settlement", true: "after-partial-settlement"}[settled], func(t *testing.T) {
			db, token := setupTokenProtectionTest(t, dialect)
			t.Cleanup(func() {
				require.NoError(t, db.Migrator().DropTable(&model.Log{}, &model.User{}, &model.Token{}, &model.TokenAutoDisableConfig{}, &model.TokenAutoDisableRecord{}, &model.ChannelMonitorRequestStatsDisable{}))
			})
			var version string
			query := "SELECT version()"
			if engine == "sqlite" {
				query = "SELECT sqlite_version()"
			}
			require.NoError(t, db.Raw(query).Scan(&version).Error)
			t.Logf("database=%s version=%s", engine, version)
			require.NoError(t, db.AutoMigrate(&model.Log{}, &model.User{}))
			require.NoError(t, db.Create(&model.User{Id: token.UserId, Username: "owner"}).Error)
			oldLogDB, oldEnabled := model.LOG_DB, constant.ErrorLogEnabled
			model.LOG_DB, constant.ErrorLogEnabled = db, true
			t.Cleanup(func() { model.LOG_DB, constant.ErrorLogEnabled = oldLogDB, oldEnabled })
			writer := newChannelMonitorEventWriter(nil, channelMonitorEventWriterConfig{QueueCapacity: 8, MaxAttempts: 1})
			setChannelMonitorEventWriterForTest(t, writer)
			t.Cleanup(writer.cancelRun)
			_, err := SaveTokenAutoDisableSettings(t.Context(), tokenProtectionTestSettings())
			require.NoError(t, err)
			contexts := make([]*gin.Context, 0, 2)
			for _, id := range []string{"trigger", "peer"} {
				ctx, done, denied := RegisterTokenProtection(t.Context(), token, id)
				t.Cleanup(done)
				require.Nil(t, denied)
				SetTokenProtectionChannel(ctx, 7)
				c, _ := gin.CreateTestContext(httptest.NewRecorder())
				c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil).WithContext(ctx)
				c.Set(common.RequestIdKey, id)
				c.Set("id", token.UserId)
				c.Set("token_id", token.Id)
				c.Set("token_name", token.Name)
				c.Set("original_model", "test-model")
				contexts = append(contexts, c)
			}
			ObserveTokenAutoDisableError(contexts[0].Request.Context(), 7, 403, "policy violation api_key:"+token.Key)
			for _, c := range contexts {
				if settled {
					EmitChannelMonitorSuccessEvent(c, &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 7}, StartTime: time.Now()}, ChannelMonitorSuccessEventInput{})
				}
				FinalizeTokenProtectionRequest(c)
				FinalizeTokenProtectionRequest(c)
			}
			var logs []model.Log
			require.NoError(t, db.Order("id").Find(&logs).Error)
			require.Len(t, logs, 2)
			assert.Equal(t, "trigger", logs[0].RequestId)
			assert.Contains(t, logs[0].Content, "policy violation")
			assert.Contains(t, logs[0].Content, "403")
			assert.Equal(t, "peer", logs[1].RequestId)
			assert.Contains(t, logs[1].Content, "取消")
			assert.NotContains(t, logs[1].Content, "policy violation")
			assert.NotContains(t, logs[0].Other, token.Key)
			assert.NotContains(t, logs[0].Content, token.Key)
			var other map[string]any
			require.NoError(t, common.UnmarshalJsonStr(logs[0].Other, &other))
			adminInfo, ok := other["admin_info"].(map[string]any)
			require.True(t, ok)
			incident, ok := adminInfo["token_auto_disable"].(map[string]any)
			require.True(t, ok)
			assert.Equal(t, "trigger", incident["trigger_request_id"])
			assert.Equal(t, "policy", incident["rule_id"])
			require.Len(t, writer.queue, 2)
			for i := range 2 {
				event := (<-writer.queue).event
				assert.False(t, event.SchedulingEligible)
				assert.False(t, event.RuntimeProtectionEligible)
				assert.NotContains(t, event.ErrorMessage, token.Key)
				if i == 0 {
					assert.Equal(t, "trigger", event.RequestId)
					assert.Equal(t, model.ChannelMonitorEventOutcomeFailure, event.Outcome)
					assert.Equal(t, 403, *event.StatusCode)
					assert.Contains(t, event.ErrorMessage, "policy violation")
				} else {
					assert.Equal(t, "peer", event.RequestId)
					assert.Equal(t, model.ChannelMonitorEventOutcomeCanceled, event.Outcome)
				}
			}
		})
	}
}

func TestTokenProtectionRequiresStatusChannelAndError(t *testing.T) {
	_, token := setupTokenProtectionTest(t)
	settings := tokenProtectionTestSettings()
	settings.Rules[0].ChannelIds = []int{7}
	_, err := SaveTokenAutoDisableSettings(t.Context(), settings)
	require.NoError(t, err)
	ctx, done, denied := RegisterTokenProtection(t.Context(), token, "request-a")
	defer done()
	require.Nil(t, denied)
	ObserveTokenAutoDisableError(ctx, 8, 403, "policy violation")
	ObserveTokenAutoDisableError(ctx, 7, 429, "policy violation")
	ObserveTokenAutoDisableError(ctx, 7, 403, "rate limited")
	assert.NoError(t, ctx.Err())
	ObserveTokenAutoDisableError(ctx, 7, 403, "POLICY VIOLATION for this request")
	require.ErrorIs(t, ctx.Err(), context.Canceled)
	assert.Equal(t, 451, TokenAutoDisableError(ctx).StatusCode)
}

func TestTokenProtectionCancelsOnlyThisKeyAndPersistsUntilAdminRelease(t *testing.T) {
	db, token := setupTokenProtectionTest(t)
	_, err := SaveTokenAutoDisableSettings(t.Context(), tokenProtectionTestSettings())
	require.NoError(t, err)
	first, firstDone, _ := RegisterTokenProtection(t.Context(), token, "first")
	defer firstDone()
	second, secondDone, _ := RegisterTokenProtection(t.Context(), token, "second")
	defer secondDone()
	other, otherDone, _ := RegisterTokenProtection(t.Context(), &model.Token{Id: 9002, UserId: token.UserId}, "other")
	defer otherDone()
	ObserveTokenAutoDisableError(first, 7, 403, "policy violation")
	require.NotNil(t, TokenAutoDisableFromContext(first))
	assert.Same(t, TokenAutoDisableFromContext(first), TokenAutoDisableFromContext(second))
	assert.NoError(t, other.Err())
	_, done, denied := RegisterTokenProtection(t.Context(), token, "new")
	done()
	require.NotNil(t, denied)
	assert.Equal(t, 2, denied.Record.CanceledRequests)
	var saved model.Token
	require.NoError(t, db.First(&saved, token.Id).Error)
	assert.Equal(t, common.TokenStatusDisabled, saved.Status)
	assert.Equal(t, 500, saved.RemainQuota)
	saved.Status = common.TokenStatusEnabled
	require.ErrorContains(t, UpdateTokenWithProtection(&saved), "仅管理员")
	settings, err := TokenAutoDisableSettingsSnapshot()
	require.NoError(t, err)
	settings.Enabled = false
	_, err = SaveTokenAutoDisableSettings(t.Context(), settings)
	require.NoError(t, err)
	_, done, denied = RegisterTokenProtection(t.Context(), token, "disabled-switch")
	done()
	require.NotNil(t, denied)
	require.NoError(t, ReleaseTokenProtection(t.Context(), denied.Record.Id, 1))
	next, nextDone, denied := RegisterTokenProtection(t.Context(), token, "released")
	defer nextDone()
	require.Nil(t, denied)
	ObserveTokenAutoDisableError(first, 7, 403, "policy violation")
	assert.NoError(t, next.Err(), "an old request cannot disable a released key")
	assert.ErrorIs(t, second.Err(), context.Canceled, "release does not revive old requests")
	records, total, err := model.ListTokenAutoDisables(t.Context(), 0, 20)
	require.NoError(t, err)
	assert.EqualValues(t, 1, total)
	require.Len(t, records, 1)
	assert.Equal(t, 1, records[0].ReleasedBy)
	assert.Positive(t, records[0].ReleasedAt)
	require.NoError(t, db.First(&saved, token.Id).Error)
	assert.Equal(t, common.TokenStatusEnabled, saved.Status)
}

func TestTokenProtectionRestoresBlockAfterRestart(t *testing.T) {
	_, token := setupTokenProtectionTest(t)
	_, err := SaveTokenAutoDisableSettings(t.Context(), tokenProtectionTestSettings())
	require.NoError(t, err)
	ctx, done, _ := RegisterTokenProtection(t.Context(), token, "trigger")
	defer done()
	ObserveTokenAutoDisableError(ctx, 7, 403, "policy violation")
	restartCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	require.NoError(t, InitTokenAutoDisable(restartCtx))
	_, unregister, denied := RegisterTokenProtection(t.Context(), token, "restart")
	defer unregister()
	require.NotNil(t, denied)
	assert.Equal(t, "此 Key 已被禁用", denied.Record.ResponseMessage)
}

func TestRequestStatsDisabledKeyCanBeRestoredByUserWithoutBypassingExpiry(t *testing.T) {
	db, token := setupTokenProtectionTest(t)
	require.NoError(t, db.Model(&model.Token{}).Where("id = ?", token.Id).Update("status", common.TokenStatusDisabled).Error)
	record := model.ChannelMonitorRequestStatsDisable{
		DayStart: 1_750_000_000, APIKeyId: token.Id, UserId: token.UserId, Reason: "low_input_rate",
		KnownInputRequests: 100, LowInputCount: 80, MailStatus: "sent",
	}
	require.NoError(t, db.Create(&record).Error)

	requested := *token
	requested.Status = common.TokenStatusEnabled
	require.NoError(t, model.UpdateTokenWithRequestStats(&requested, model.RequestStatsTokenMutation{
		StatusOnly: true, RestoreSource: "user",
	}))
	var restored model.ChannelMonitorRequestStatsDisable
	require.NoError(t, db.First(&restored, "api_key_id = ?", token.Id).Error)
	assert.Positive(t, restored.RestoredAt)
	assert.Equal(t, "user", restored.RestoredBy)
	var saved model.Token
	require.NoError(t, db.First(&saved, token.Id).Error)
	assert.Equal(t, common.TokenStatusEnabled, saved.Status)

	require.NoError(t, db.Model(&model.Token{}).Where("id = ?", token.Id).Updates(map[string]any{
		"status": common.TokenStatusDisabled, "expired_time": common.GetTimestamp() - 1,
	}).Error)
	record.DayStart += 24 * 60 * 60
	record.Id = 0
	record.RestoredAt = 0
	record.RestoredBy = ""
	require.NoError(t, db.Create(&record).Error)
	require.ErrorContains(t, model.UpdateTokenWithRequestStats(&requested, model.RequestStatsTokenMutation{
		StatusOnly: true, RestoreSource: "user",
	}), "已过期或额度不足")
	var expiredRecord model.ChannelMonitorRequestStatsDisable
	require.NoError(t, db.First(&expiredRecord, "day_start = ? AND api_key_id = ?", record.DayStart, token.Id).Error)
	assert.Zero(t, expiredRecord.RestoredAt)
	require.NoError(t, db.First(&saved, token.Id).Error)
	assert.Equal(t, common.TokenStatusDisabled, saved.Status)
}

func TestTokenProtectionUsesRawUpstreamErrorsWithoutMatchingModelOutput(t *testing.T) {
	for _, test := range []struct {
		name    string
		status  int
		stream  bool
		body    string
		blocked bool
	}{
		{"raw error", 403, false, "policy violation", true},
		{"structured error", 403, false, `{"error":{"message":"policy violation"}}`, true},
		{"wrong status", 500, false, "policy violation", false},
		{"ordinary output", 200, false, `{"choices":[{"message":{"content":"policy violation"}}]}`, false},
		{"successful JSON error", 200, false, `{"error":{"message":"policy violation"}}`, true},
		{"ordinary stream text", 200, true, "data: {\"choices\":[{\"delta\":{\"content\":\"policy violation\"}}]}\n\n", false},
		{"stream error", 200, true, "event: error\ndata: {\"type\":\"error\",\"error\":{\"message\":\"policy violation\"}}\n\n", true},
		{"responses failed", 200, true, "data: {\"type\":\"response.failed\",\"response\":{\"error\":{\"message\":\"policy violation\"}}}\n\n", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, token := setupTokenProtectionTest(t)
			settings := tokenProtectionTestSettings()
			settings.Rules[0].StatusCodes = []int{403, 200}
			_, err := SaveTokenAutoDisableSettings(t.Context(), settings)
			require.NoError(t, err)
			ctx, done, _ := RegisterTokenProtection(t.Context(), token, "error")
			defer done()
			resp := &http.Response{StatusCode: test.status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(test.body))}
			if test.stream {
				resp.Header.Set("Content-Type", "text/event-stream")
			}
			ProtectTokenUpstreamResponse(ctx, 7, resp)
			// Split at byte boundaries to exercise partial JSON and SSE frames.
			var output strings.Builder
			_, err = io.CopyBuffer(&output, resp.Body, make([]byte, 1))
			require.NoError(t, err)
			assert.Equal(t, test.body, output.String(), "observation must preserve the upstream body")
			assert.Equal(t, test.blocked, TokenAutoDisableFromContext(ctx) != nil)
		})
	}
}

func TestTokenProtectionRuleValidationAndPriority(t *testing.T) {
	settings := tokenProtectionTestSettings()
	settings.CaptureRetentionDays = 31
	require.ErrorContains(t, settings.Validate(), "保留天数")
	settings.CaptureRetentionDays = 7
	settings.CaptureMaxBodyKB = 257
	require.ErrorContains(t, settings.Validate(), "保存上限")
	settings.CaptureMaxBodyKB = 64
	settings.Rules[0].Keywords = []string{" "}
	require.Error(t, settings.Validate())
	settings = tokenProtectionTestSettings()
	settings.Rules[0].ResponseStatus = 200
	require.Error(t, settings.Validate())
	rule := tokenProtectionTestSettings().Rules[0]
	rule.Keywords = []string{"policy", "violation"}
	rule.MatchAll = true
	assert.False(t, rule.matches(7, 403, "policy"))
	assert.True(t, rule.matches(7, 403, "POLICY VIOLATION"))
	rule.CaseSensitive = true
	assert.False(t, rule.matches(7, 403, "POLICY VIOLATION"))
	_, token := setupTokenProtectionTest(t)
	settings = tokenProtectionTestSettings()
	secondRule := settings.Rules[0]
	secondRule.Id = "second"
	secondRule.ResponseStatus = 403
	settings.Rules = append(settings.Rules, secondRule)
	_, err := SaveTokenAutoDisableSettings(t.Context(), settings)
	require.NoError(t, err)
	_, err = SaveTokenAutoDisableSettings(t.Context(), settings)
	require.ErrorIs(t, err, model.ErrTokenAutoDisableConflict)
	ctx, done, _ := RegisterTokenProtection(t.Context(), token, "priority")
	defer done()
	ObserveTokenAutoDisableError(ctx, 7, 403, "policy violation")
	assert.Equal(t, "policy", TokenAutoDisableFromContext(ctx).Record.RuleId)
}

func TestTokenProtectionRejectsRulesTooLargeForAllDatabases(t *testing.T) {
	settings := tokenProtectionTestSettings()
	settings.Rules[0].ResponseMessage = strings.Repeat("x", 4096)
	for index := 0; index < 32; index++ {
		rule := settings.Rules[0]
		rule.Id = strings.Repeat("x", index+1)
		settings.Rules = append(settings.Rules, rule)
	}
	require.ErrorContains(t, settings.Validate(), "总大小")
}

func TestTokenProtectionRecoversPendingDisableAfterDatabaseFailure(t *testing.T) {
	db, token := setupTokenProtectionTest(t)
	previous := tokenAutoDisableNotifier.Load()
	t.Cleanup(func() { tokenAutoDisableNotifier.Store(previous) })
	var notifications []string
	RegisterTokenAutoDisableNotifier(func(record model.TokenAutoDisableRecord) {
		notifications = append(notifications, record.Id)
	})
	_, err := SaveTokenAutoDisableSettings(t.Context(), tokenProtectionTestSettings())
	require.NoError(t, err)
	require.NoError(t, db.Callback().Create().Before("gorm:create").Register("test:database-unavailable", func(tx *gorm.DB) { tx.AddError(errors.New("database unavailable")) }))
	ctx, done, _ := RegisterTokenProtection(t.Context(), token, "database-failure")
	defer done()
	ObserveTokenAutoDisableError(ctx, 7, 403, "policy violation")
	require.Len(t, PendingTokenAutoDisables(), 1)
	assert.Empty(t, notifications)
	_, unregister, denied := RegisterTokenProtection(t.Context(), token, "denied-during-outage")
	unregister()
	require.NotNil(t, denied)
	require.NoError(t, db.Callback().Create().Remove("test:database-unavailable"))
	restart, stop := context.WithCancel(context.Background())
	defer stop()
	require.NoError(t, InitTokenAutoDisable(restart))
	_, unregister, denied = RegisterTokenProtection(t.Context(), token, "recovered")
	unregister()
	require.NotNil(t, denied)
	tokenProtection.Load().persist(token.Id)
	assert.Empty(t, PendingTokenAutoDisables())
	records, total, err := model.ListTokenAutoDisables(t.Context(), 0, 20)
	require.NoError(t, err)
	assert.EqualValues(t, 1, total)
	require.Len(t, records, 1)
	assert.Equal(t, denied.Record.Id, records[0].Id)
	tokenProtection.Load().persist(token.Id)
	require.NoError(t, InitTokenAutoDisable(restart))
	assert.Equal(t, []string{denied.Record.Id}, notifications)
}

func TestTokenProtectionConcurrentAdmissionCannotMissRevocation(t *testing.T) {
	_, token := setupTokenProtectionTest(t)
	_, err := SaveTokenAutoDisableSettings(t.Context(), tokenProtectionTestSettings())
	require.NoError(t, err)
	trigger, finish, _ := RegisterTokenProtection(t.Context(), token, "trigger")
	defer finish()
	start := make(chan struct{})
	var workers sync.WaitGroup
	var admitted context.Context
	var unregister func()
	var denied *TokenAutoDisableCause
	workers.Add(2)
	go func() {
		defer workers.Done()
		<-start
		admitted, unregister, denied = RegisterTokenProtection(t.Context(), token, "concurrent")
	}()
	go func() {
		defer workers.Done()
		<-start
		ObserveTokenAutoDisableError(trigger, 7, 403, "policy violation")
	}()
	close(start)
	workers.Wait()
	defer unregister()
	if denied == nil {
		require.NotNil(t, TokenAutoDisableFromContext(admitted), "a registered request must receive the cancellation even when admission races the trigger")
	}
	_, unregister, denied = RegisterTokenProtection(t.Context(), token, "after")
	unregister()
	require.NotNil(t, denied)
}

func TestMaskTokenProtectionText(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{"policy violation sk-proj-demo_123 Bearer demo.c+d==", "policy violation *** ***"},
		{"AIza" + strings.Repeat("a", 35), "***"},
		{"nap_example_123", "***"},
		{"PEM -----BEGIN RSA PRIVATE KEY-----\nexample\n-----END RSA PRIVATE KEY----- end", "PEM *** end"},
		{`OPENAI_API_KEY=demo {"password":"cut\`, `OPENAI_API_KEY=*** {"password":"***"`},
		{"Authorization: Basic dGVzdA==\nCookie: a=one; b=two\n原因", "Authorization: ***\nCookie: ***\n原因"},
		{`error {"password":"a \"quoted\" value","access_token":"abc","code":403} here`, `error {"password":"***","access_token":"***","code":403} here`},
		{`API key = 'abc def' token=xyz X-API-Key: xyz`, `API key = '***' token=*** X-API-Key: ***`},
		{"https://user:pass@host.invalid/test?key=value via 192.0.2.1", "https://***@host.invalid/test?key=*** via ***.***.***.***"},
		{"该用户在问 API key 和 max_tokens=128 的区别", "该用户在问 API key 和 max_tokens=128 的区别"},
	} {
		assert.Equal(t, tc.want, MaskTokenProtectionText(tc.input))
	}
}

func TestMaskTokenProtectionJSON(t *testing.T) {
	input := []byte(`{
		"messages":[{"content":"please check sk-test_123"}],
		"metadata":{"X-API-Key":"one","accessToken":"two","client_secret":"three","headers":{"X-Custom":"four"}},
		"max_tokens":128,"token_count":0,"stream":false
	}`)
	assert.JSONEq(t, `{
		"messages":[{"content":"please check ***"}],
		"metadata":{"X-API-Key":"***","accessToken":"***","client_secret":"***","headers":"***"},
		"max_tokens":128,"token_count":0,"stream":false
	}`, MaskTokenProtectionJSON(input))
	assert.Empty(t, MaskTokenProtectionJSON([]byte(`{"token":"incomplete`)))
	assert.Empty(t, MaskTokenProtectionJSON([]byte(`{"ok":1} {"token":"tail"}`)))
}
