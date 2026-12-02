package router

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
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
