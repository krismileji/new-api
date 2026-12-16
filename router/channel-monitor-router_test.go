package router

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"

	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestRetiredChannelModelDetectionRoutesReturnNotFound(t *testing.T) {
	t.Setenv("FRONTEND_BASE_URL", "")
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	SetRouter(engine, WebAssets{})

	for _, route := range engine.Routes() {
		assert.False(t, strings.HasPrefix(route.Path, "/api/channel_monitor/model_detection"), route.Path)
		assert.False(t, strings.HasPrefix(route.Path, "/internal/model-detector/"), route.Path)
	}
	for _, endpoint := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/channel_monitor/model_detection"},
		{http.MethodPost, "/api/channel_monitor/model_detection/channel/1/run"},
		{http.MethodPost, "/internal/model-detector/v1/responses"},
	} {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(endpoint.method, endpoint.path, nil)
		engine.ServeHTTP(recorder, request)
		assert.Equal(t, http.StatusNotFound, recorder.Code, endpoint.path)
	}
}

func TestChannelMonitorRequestStatsSettingsRequireRootAndDisableCache(t *testing.T) {
	rootToken, commonToken := setupChannelMonitorRouterAuthTest(t)
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	registerChannelMonitorRoutes(engine.Group("/api"))
	const path = "/api/channel_monitor/request-stats/settings"

	for _, test := range []struct {
		name  string
		token string
		want  int
	}{
		{"no session", "", http.StatusUnauthorized},
		{"ordinary account", commonToken, http.StatusForbidden},
		{"root account", rootToken, http.StatusOK},
	} {
		t.Run(test.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodGet, path, nil)
			if test.token != "" {
				request.Header.Set("Authorization", "Bearer "+test.token)
			}
			engine.ServeHTTP(recorder, request)
			require.Equal(t, test.want, recorder.Code, recorder.Body.String())
			if test.want == http.StatusOK {
				assert.Equal(t, "no-store, no-cache, must-revalidate, private, max-age=0", recorder.Header().Get("Cache-Control"))
				assert.Equal(t, "no-cache", recorder.Header().Get("Pragma"))
				assert.Equal(t, "0", recorder.Header().Get("Expires"))
			}
			assert.NotContains(t, recorder.Body.String(), rootToken)
			assert.NotContains(t, recorder.Body.String(), commonToken)
		})
	}
}

func TestTokenProtectionCaptureAndReviewRequireRootSession(t *testing.T) {
	root, user := setupChannelMonitorRouterAuthTest(t)
	previousLogDB, previousRedis := model.LOG_DB, common.RDB
	previousRead, previousWrite := common.RDBMonitorRead, common.RDBMonitorWrite
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() {
		model.LOG_DB, common.RDB = previousLogDB, previousRedis
		common.RDBMonitorRead, common.RDBMonitorWrite = previousRead, previousWrite
		require.NoError(t, client.Close())
	})
	model.LOG_DB = model.DB
	require.NoError(t, model.DB.AutoMigrate(&model.AuditLog{}, &model.TokenAutoDisableRecord{}, &model.UserAccessToken{}))
	const id = "89e25144-343a-4757-90af-82aa8c768153"
	const path = "/api/channel_monitor/token_protection/records/" + id
	require.NoError(t, model.DB.Create(&model.TokenAutoDisableRecord{Id: id, TokenId: 37}).Error)
	pat := model.AccessTokenPrefix + strings.Repeat("a", 43)
	token := &model.UserAccessToken{Name: "root", TokenHash: model.AccessTokenFingerprint(pat), TokenHint: model.AccessTokenHint(pat)}
	require.NoError(t, token.SetScopes([]string{"log:read", "api_key:write"}))
	require.NoError(t, model.CreateUserAccessToken(97001, token, service.AccessTokenMaxPerUser))
	expired, err := service.CreateLoginSession(97001, "password", "127.0.0.1", "router-test")
	require.NoError(t, err)
	require.NoError(t, model.DB.Model(&model.UserSession{}).Where("sid = ?", expired.Session.SID).Update("expires_at", 1).Error)

	engine := gin.New()
	registerChannelMonitorRoutes(engine.Group("/api"))
	request := func(method, endpoint, credential, body string, want int) string {
		t.Helper()
		req := httptest.NewRequest(method, path+endpoint, strings.NewReader(body))
		if credential != "" {
			req.Header.Set("Authorization", "Bearer "+credential)
		}
		req.Header.Set("Content-Type", "application/json")
		recorder := httptest.NewRecorder()
		engine.ServeHTTP(recorder, req)
		require.Equal(t, want, recorder.Code, recorder.Body.String())
		assert.Contains(t, recorder.Header().Get("Cache-Control"), "no-store")
		return recorder.Body.String()
	}
	request(http.MethodGet, "/capture", root, "", http.StatusServiceUnavailable)
	common.RDB, common.RedisEnabled = client, true
	common.RDBMonitorRead, common.RDBMonitorWrite = client, client
	var capture service.TokenProtectionCapture
	capture.Id = id
	capture.RequestText = "需要保护的输入"
	capture.ExpiresAt = time.Now().Add(time.Minute).Unix()
	require.NoError(t, service.SaveTokenProtectionCapture(t.Context(), capture))
	const review = `{"review_status":"false_positive","review_note":"  人工审核备注 sk-test-credential  ","review_revision":0}`
	for _, tc := range []struct {
		credential string
		status     int
	}{
		{"", http.StatusUnauthorized},
		{expired.AccessToken, http.StatusUnauthorized},
		{user, http.StatusForbidden},
		{pat, http.StatusForbidden},
	} {
		body := request(http.MethodGet, "/capture", tc.credential, "", tc.status)
		assert.NotContains(t, body, capture.RequestText)
		request(http.MethodPut, "/review", tc.credential, review, tc.status)
	}
	assert.Contains(t, request(http.MethodGet, "/capture", root, "", http.StatusOK), capture.RequestText)
	server.FastForward(2 * time.Minute)
	assert.JSONEq(t, `{"success":true,"message":"","data":null}`, request(http.MethodGet, "/capture", root, "", http.StatusOK))

	for _, bad := range []string{
		`{"review_status":"confirmed"}`,
		`{"review_status":"invalid","review_revision":0}`,
		`{"review_status":"confirmed","review_revision":0,"review_note":"` + strings.Repeat("字", 501) + `"}`,
	} {
		request(http.MethodPut, "/review", root, bad, http.StatusBadRequest)
	}
	request(http.MethodPut, "/review", root, review, http.StatusOK)
	request(http.MethodPut, "/review", root, review, http.StatusConflict)
	var record model.TokenAutoDisableRecord
	require.NoError(t, model.DB.First(&record, "id = ?", id).Error)
	assert.Equal(t, "false_positive", record.ReviewStatus)
	assert.Equal(t, "人工审核备注 ***", record.ReviewNote)
	assert.Equal(t, 97001, record.ReviewedBy)
	assert.Zero(t, record.ReleasedAt)

	var logs []model.AuditLog
	require.NoError(t, model.LOG_DB.Where("category = ?", model.AuditCategoryOperation).Order("id").Find(&logs).Error)
	require.Len(t, logs, 2)
	assert.Equal(t, "token_auto_disable_capture", logs[0].Action)
	assert.Equal(t, "token_auto_disable_review", logs[1].Action)
	encoded, err := common.Marshal(logs)
	require.NoError(t, err)
	assert.NotContains(t, string(encoded), capture.RequestText)
	assert.NotContains(t, string(encoded), "人工审核备注")
	assert.NotContains(t, string(encoded), "sk-test-credential")
}

func setupChannelMonitorRouterAuthTest(t *testing.T) (string, string) {
	t.Helper()
	previousDB := model.DB
	previousRedisEnabled := common.RedisEnabled
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "channel-monitor-router.db")), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() {
		model.DB = previousDB
		common.RedisEnabled = previousRedisEnabled
		require.NoError(t, sqlDB.Close())
	})
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.UserSession{}, &model.ChannelMonitorRequestStatsConfig{}))
	model.DB = db
	common.RedisEnabled = false

	users := []model.User{
		{Id: 97001, Username: "monitor-router-root", Role: common.RoleRootUser, Status: common.UserStatusEnabled, Group: "default", AffCode: "monitor-router-root", AuthVersion: 1},
		{Id: 97002, Username: "monitor-router-user", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, Group: "default", AffCode: "monitor-router-user", AuthVersion: 1},
	}
	require.NoError(t, db.Create(&users).Error)
	rootSession, err := service.CreateLoginSession(users[0].Id, "password", "127.0.0.1", "router-test")
	require.NoError(t, err)
	ordinarySession, err := service.CreateLoginSession(users[1].Id, "password", "127.0.0.1", "router-test")
	require.NoError(t, err)
	return rootSession.AccessToken, ordinarySession.AccessToken
}
