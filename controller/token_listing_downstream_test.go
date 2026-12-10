package controller

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestTokenListingDialect(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			var db *gorm.DB
			if dialect == "sqlite" {
				db = openTokenControllerTestDB(t)
			} else {
				dsn := os.Getenv("TEST_" + strings.ToUpper(dialect) + "_DSN")
				if dsn == "" {
					t.Skip("external database DSN not configured")
				}
				var managed *bool
				db, managed = openTokenControllerExternalDB(t, dialect, dsn)
				*managed = true
			}
			require.NoError(t, db.AutoMigrate(&model.Token{}))
			require.NoError(t, db.AutoMigrate(&model.Token{}))
			var version string
			query := "SELECT VERSION()"
			if dialect == "sqlite" {
				query = "SELECT sqlite_version()"
			}
			require.NoError(t, db.Raw(query).Scan(&version).Error)
			t.Logf("database=%s version=%s", dialect, version)
			keys := []*model.Token{
				{UserId: 91, Name: "sort-zeta", Key: "sort-zeta-key", CreatedTime: 30, AccessedTime: 10, ExpiredTime: -1, Status: 1},
				{UserId: 91, Name: "sort-alpha", Key: "sort-alpha-key", CreatedTime: 10, AccessedTime: 30, ExpiredTime: 100, Status: 2},
				{UserId: 91, Name: "sort-bravo", Key: "sort-bravo-key", CreatedTime: 20, AccessedTime: 20, ExpiredTime: 200, Status: 1},
				{UserId: 92, Name: "sort-foreign", Key: "sort-foreign-key"},
				{UserId: 91, Name: "sort-deleted", Key: "sort-deleted-key"},
			}
			for _, key := range keys {
				require.NoError(t, db.Create(key).Error)
			}
			require.NoError(t, db.Delete(keys[4]).Error)
			for _, tc := range []struct {
				by, order string
				indexes   []int
			}{
				{"", "", []int{2, 1, 0}},
				{"name", "asc", []int{1, 2, 0}},
				{"name", "desc", []int{0, 2, 1}},
				{"created_time", "asc", []int{1, 2, 0}},
				{"accessed_time", "desc", []int{1, 2, 0}},
				{"expired_time", "asc", []int{1, 2, 0}},
				{"expired_time", "desc", []int{2, 1, 0}},
				{"status", "asc", []int{2, 0, 1}},
			} {
				for _, search := range []bool{false, true} {
					for page, index := range tc.indexes {
						target := fmt.Sprintf("/api/token/?p=%d&size=1&sort_by=%s&sort_order=%s", page+1, tc.by, tc.order)
						if search {
							target = strings.Replace(target, "/?", "/search?keyword=sort%25&", 1)
						}
						c, recorder := newAuthenticatedContext(t, http.MethodGet, target, nil, 91)
						if search {
							SearchTokens(c)
						} else {
							GetAllTokens(c)
						}
						response := decodeAPIResponse(t, recorder)
						require.True(t, response.Success, recorder.Body.String())
						var data struct {
							Items []model.Token
							Total int
						}
						require.NoError(t, common.Unmarshal(response.Data, &data))
						require.Len(t, data.Items, 1)
						assert.Equal(t, keys[index].Id, data.Items[0].Id, "%s %s page %d search=%t", tc.by, tc.order, page, search)
						assert.Equal(t, 3, data.Total)
						assert.NotEqual(t, keys[index].Key, data.Items[0].Key)
					}
				}
			}
			// The editor always returns all owned keys without exposing credentials.
			c, recorder := newAuthenticatedContext(t, http.MethodGet, "/api/token/display-order", nil, 91)
			GetTokenDisplayOrder(c)
			require.True(t, decodeAPIResponse(t, recorder).Success)
			assert.NotContains(t, recorder.Body.String(), "sort-zeta-key")
			var orderResponse struct {
				Data struct {
					Items []model.TokenDisplayItem `json:"items"`
				} `json:"data"`
			}
			require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &orderResponse))
			require.Len(t, orderResponse.Data.Items, 3)
			assert.Equal(t, []model.TokenDisplayItem{{Id: keys[2].Id, Name: keys[2].Name}, {Id: keys[1].Id, Name: keys[1].Name}, {Id: keys[0].Id, Name: keys[0].Name}}, orderResponse.Data.Items)
			customIDs := []int{keys[0].Id, keys[2].Id, keys[1].Id}
			c, recorder = newAuthenticatedContext(t, http.MethodPut, "/api/token/display-order", map[string]any{"ids": customIDs}, 91)
			UpdateTokenDisplayOrder(c)
			require.True(t, decodeAPIResponse(t, recorder).Success, recorder.Body.String())
			for page, id := range customIDs {
				for _, search := range []bool{false, true} {
					target := fmt.Sprintf("/api/token/?p=%d&size=1", page+1)
					if search {
						target = strings.Replace(target, "/?", "/search?keyword=sort%25&", 1)
					}
					c, recorder = newAuthenticatedContext(t, http.MethodGet, target, nil, 91)
					if search {
						SearchTokens(c)
					} else {
						GetAllTokens(c)
					}
					var response struct{ Data struct{ Items []model.Token } }
					require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
					require.Len(t, response.Data.Items, 1)
					assert.Equal(t, id, response.Data.Items[0].Id)
				}
			}
			// Reject incomplete/stale lists, duplicate IDs, foreign and deleted keys atomically.
			for _, body := range []any{nil, map[string]any{"ids": nil}, map[string]any{"ids": []int{}}, map[string]any{"ids": []int{keys[0].Id}}, map[string]any{"ids": []int{0, keys[2].Id, keys[1].Id}}, map[string]any{"ids": []int{keys[0].Id, keys[0].Id, keys[1].Id}}, map[string]any{"ids": []int{keys[3].Id, keys[2].Id, keys[1].Id}}, map[string]any{"ids": []int{keys[4].Id, keys[2].Id, keys[1].Id}}, map[string]any{"ids": make([]int, model.MaxTokenDisplayOrderCount+1)}} {
				c, recorder = newAuthenticatedContext(t, http.MethodPut, "/api/token/display-order", body, 91)
				UpdateTokenDisplayOrder(c)
				require.False(t, decodeAPIResponse(t, recorder).Success)
				stored, err := model.GetAllUserTokens(91, 0, 10)
				require.NoError(t, err)
				require.Len(t, stored, 3)
				assert.Equal(t, customIDs, []int{stored[0].Id, stored[1].Id, stored[2].Id})
			}
			// New keys follow saved keys; explicit ID sorting remains available.
			added := &model.Token{UserId: 91, Name: "new key", Key: "new-unordered-key"}
			require.NoError(t, db.Create(added).Error)
			stored, err := model.GetAllUserTokens(91, 0, 10)
			require.NoError(t, err)
			require.Len(t, stored, 4)
			assert.Equal(t, added.Id, stored[3].Id)
			stored, err = model.GetAllUserTokens(91, 0, 10, model.TokenSort{By: "id", Desc: true})
			require.NoError(t, err)
			assert.Equal(t, added.Id, stored[0].Id)
			require.NoError(t, db.Delete(added).Error)

			for _, target := range []string{"/?sort_by=name%3BDROP", "/search?sort_by=key", "/?sort_order=invalid"} {
				c, recorder := newAuthenticatedContext(t, http.MethodGet, "/api/token"+target, nil, 91)
				if strings.Contains(target, "search") {
					SearchTokens(c)
				} else {
					GetAllTokens(c)
				}
				assert.False(t, decodeAPIResponse(t, recorder).Success)
			}
			for _, ids := range []string{fmt.Sprint(keys[0].Id), fmt.Sprintf("%d,%d", keys[0].Id, keys[0].Id)} {
				c, recorder := newAuthenticatedContext(t, http.MethodGet, "/api/token/concurrency?ids="+ids, nil, 91)
				GetTokenConcurrency(c)
				assert.True(t, decodeAPIResponse(t, recorder).Success)
				assert.Equal(t, "no-store", recorder.Header().Get("Cache-Control"))
			}
			for _, ids := range []string{"", "0", "abc", "1,-2", fmt.Sprint(keys[3].Id), fmt.Sprint(keys[4].Id), strings.Repeat("1,", 100) + "1", fmt.Sprintf("%d,%d", keys[0].Id, keys[3].Id)} {
				c, recorder := newAuthenticatedContext(t, http.MethodGet, "/api/token/concurrency?ids="+ids, nil, 91)
				GetTokenConcurrency(c)
				assert.False(t, decodeAPIResponse(t, recorder).Success, ids)
			}
		})
	}
}

func TestTokenConcurrencyLifecycle(t *testing.T) {
	previousEnabled, previousClient := common.RedisEnabled, common.RDB
	previousRead, previousWrite := common.RDBMonitorRead, common.RDBMonitorWrite
	t.Cleanup(func() {
		common.RedisEnabled, common.RDB = previousEnabled, previousClient
		common.RDBMonitorRead, common.RDBMonitorWrite = previousRead, previousWrite
	})
	common.RDBMonitorRead, common.RDBMonitorWrite = nil, nil
	for _, backend := range []string{"memory", "redis", "real-redis"} {
		t.Run(backend, func(t *testing.T) {
			common.RedisEnabled = backend != "memory"
			if backend != "memory" {
				addr := os.Getenv("TEST_TOKEN_CONCURRENCY_REDIS_ADDR")
				if backend == "redis" {
					addr = miniredis.RunT(t).Addr()
				}
				if addr == "" {
					t.Skip("real Redis address not configured")
				}
				client := redis.NewClient(&redis.Options{Addr: addr})
				common.RDB = client
				t.Cleanup(func() { _ = client.Close() })
			}
			id := 1900000001
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			first := service.TrackTokenConcurrency(ctx, id)
			defer first()
			if backend != "memory" {
				// A separate gateway connection must see and contribute to the same count.
				options := *common.RDB.Options()
				otherClient := redis.NewClient(&options)
				common.RDB = otherClient
				t.Cleanup(func() { _ = otherClient.Close() })
			}
			second := service.TrackTokenConcurrency(t.Context(), id)
			defer second()
			require.Eventually(t, func() bool {
				counts, err := service.GetTokenConcurrency(t.Context(), []int{id, id + 1})
				return err == nil && counts[id] == 2 && counts[id+1] == 0
			}, time.Second, time.Millisecond)
			first()
			first()
			require.Eventually(t, func() bool {
				counts, err := service.GetTokenConcurrency(t.Context(), []int{id})
				return err == nil && counts[id] == 1
			}, time.Second, time.Millisecond)
			second()
			if backend != "memory" {
				now, err := common.RDB.Time(t.Context()).Result()
				require.NoError(t, err)
				require.NoError(t, common.RDB.ZAdd(t.Context(), "tokenConcurrency:v1:active:1900000001", &redis.Z{Score: float64(now.Add(-3 * time.Minute).UnixMilli()), Member: "crashed-worker"}).Err())
			}
			require.Eventually(t, func() bool {
				counts, err := service.GetTokenConcurrency(t.Context(), []int{id})
				return err == nil && counts[id] == 0
			}, time.Second, time.Millisecond)
			tracker := service.NewTokenGenerationTracker(ctx, id)
			defer tracker.Close()
			for _, event := range []string{`{"type":"session.created"}`, `{"type":"response.created","response":{"id":"r1"}}`, `{"type":"response.created","response":{"id":"r1"}}`, `{"type":"response.created","response":{"id":"vad"}}`, `{"type":"error","error":{"event_id":"unrelated"}}`} {
				tracker.Observe([]byte(event))
			}
			require.Eventually(t, func() bool {
				counts, err := service.GetTokenConcurrency(t.Context(), []int{id})
				return err == nil && counts[id] == 2
			}, time.Second, time.Millisecond)
			tracker.Observe([]byte(`{"type":"response.done","response":{"id":"r1"}}`))
			require.Eventually(t, func() bool {
				counts, err := service.GetTokenConcurrency(t.Context(), []int{id})
				return err == nil && counts[id] == 1
			}, time.Second, time.Millisecond)
			cancel()
			tracker.Close()
			tracker.Close()
			require.Eventually(t, func() bool {
				counts, err := service.GetTokenConcurrency(t.Context(), []int{id})
				return err == nil && counts[id] == 0
			}, time.Second, time.Millisecond)
			if backend != "memory" {
				require.NoError(t, common.RDB.Close())
				_, err := service.GetTokenConcurrency(t.Context(), []int{id})
				assert.Error(t, err)
			}
		})
	}
}

func TestTokenConcurrencyRelayAndResponsesWS(t *testing.T) {
	_, token := setupResponsesWSRequestTest(t)
	for _, path := range []string{"/v1/chat/completions", "/v1/models", "/api/usage/token", "/mj/task/list-by-condition"} {
		engine := gin.New()
		method := http.MethodPost
		if path == "/v1/models" || path == "/api/usage/token" {
			method = http.MethodGet
		}
		engine.Handle(method, path, middleware.TokenAuth(), func(c *gin.Context) {
			counts, err := service.GetTokenConcurrency(c.Request.Context(), []int{token.Id})
			require.NoError(t, err)
			expected := 0
			if path == "/v1/chat/completions" {
				expected = 1
			}
			assert.Equal(t, expected, counts[token.Id])
			c.Status(http.StatusOK)
		})
		request := httptest.NewRequest(method, path, nil)
		request.Header.Set("Authorization", "Bearer sk-"+token.Key)
		recorder := httptest.NewRecorder()
		engine.ServeHTTP(recorder, request)
		require.Equal(t, http.StatusOK, recorder.Code)
		counts, err := service.GetTokenConcurrency(t.Context(), []int{token.Id})
		require.NoError(t, err)
		assert.Zero(t, counts[token.Id])
	}
	// The real Responses WS runner authenticates every generation separately.
	runner, _ := newResponsesWSTestRunner(t, token)
	counts, err := service.GetTokenConcurrency(t.Context(), []int{token.Id})
	require.NoError(t, err)
	assert.Zero(t, counts[token.Id], "idle handshake")
	require.Nil(t, runner(httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"input":"hi"}`)), "generation", func(c *gin.Context) *types.NewAPIError {
		counts, err := service.GetTokenConcurrency(c.Request.Context(), []int{token.Id})
		require.NoError(t, err)
		assert.Equal(t, 1, counts[token.Id])
		return nil
	}))
	counts, err = service.GetTokenConcurrency(t.Context(), []int{token.Id})
	require.NoError(t, err)
	assert.Zero(t, counts[token.Id])
}

func TestTokenConcurrencyStreamingDisconnectAndPanic(t *testing.T) {
	_, token := setupResponsesWSRequestTest(t)
	done := make(chan struct{})
	engine := gin.New()
	engine.Use(gin.Recovery())
	engine.POST("/v1/chat/completions", func(c *gin.Context) {
		defer close(done)
		c.Next()
	}, middleware.TokenAuth(), func(c *gin.Context) {
		c.Header("Content-Type", "text/event-stream")
		c.String(http.StatusOK, "data: started\n\n")
		c.Writer.Flush()
		<-c.Request.Context().Done()
	})
	server := httptest.NewServer(engine)
	t.Cleanup(server.Close)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+"/v1/chat/completions", nil)
	require.NoError(t, err)
	request.Header.Set("Authorization", "Bearer sk-"+token.Key)
	response, err := http.DefaultClient.Do(request)
	require.NoError(t, err)
	defer response.Body.Close()
	payload := make([]byte, len("data: started\n\n"))
	_, err = io.ReadFull(response.Body, payload)
	require.NoError(t, err)
	counts, err := service.GetTokenConcurrency(t.Context(), []int{token.Id})
	require.NoError(t, err)
	assert.Equal(t, 1, counts[token.Id], "an open stream stays active after its first output")
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("stream did not stop after client disconnect")
	}
	counts, err = service.GetTokenConcurrency(t.Context(), []int{token.Id})
	require.NoError(t, err)
	assert.Zero(t, counts[token.Id])

	panicking := gin.New()
	panicking.Use(gin.CustomRecoveryWithWriter(io.Discard, func(c *gin.Context, _ any) { c.AbortWithStatus(http.StatusInternalServerError) }))
	panicking.POST("/v1/responses", middleware.TokenAuth(), func(c *gin.Context) { panic("test panic") })
	for _, credential := range []string{"sk-" + token.Key, "sk-invalid", ""} {
		request := httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
		if credential != "" {
			request.Header.Set("Authorization", "Bearer "+credential)
		}
		recorder := httptest.NewRecorder()
		panicking.ServeHTTP(recorder, request)
		if credential == "sk-"+token.Key {
			assert.Equal(t, http.StatusInternalServerError, recorder.Code)
		} else {
			assert.Equal(t, http.StatusUnauthorized, recorder.Code)
		}
		counts, err = service.GetTokenConcurrency(t.Context(), []int{token.Id})
		require.NoError(t, err)
		assert.Zero(t, counts[token.Id])
	}
}

func TestTokenDisplayOrderMigration(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			var db *gorm.DB
			if dialect == "sqlite" {
				db = openTokenControllerTestDB(t)
			} else {
				dsn := os.Getenv("TEST_" + strings.ToUpper(dialect) + "_DSN")
				if dsn == "" {
					t.Skip("external database DSN not configured")
				}
				var managed *bool
				db, managed = openTokenControllerExternalDB(t, dialect, dsn)
				*managed = true
			}
			require.NoError(t, db.AutoMigrate(&releasedDisplayOrderToken{}))
			require.False(t, db.Migrator().HasColumn(&model.Token{}, "display_order"))
			for _, id := range []int{41, 42} {
				require.NoError(t, db.Table("tokens").Create(map[string]any{"id": id, "user_id": 7, "key": fmt.Sprintf("released-key-%d", id), "name": fmt.Sprintf("released-%d", id), "remain_quota": 100 + id}).Error)
			}
			for migration := range 2 {
				require.NoError(t, db.AutoMigrate(&model.Token{}))
				var keys []model.Token
				require.NoError(t, db.Order("id").Find(&keys).Error)
				require.Len(t, keys, 2)
				assert.Equal(t, "released-key-41", keys[0].Key)
				assert.Equal(t, 141, keys[0].RemainQuota)
				if migration == 0 {
					fresh := &model.Token{UserId: 7, Name: "new after upgrade", Key: "fresh-after-upgrade"}
					require.NoError(t, db.Create(fresh).Error)
					initial, err := model.GetAllUserTokens(7, 0, 10)
					require.NoError(t, err)
					require.Len(t, initial, 3)
					expected := []int{41, 42, fresh.Id}
					slices.Sort(expected)
					slices.Reverse(expected)
					assert.Equal(t, expected, []int{initial[0].Id, initial[1].Id, initial[2].Id}, "NULL and zero ranks share the same default order")
					require.NoError(t, db.Delete(fresh).Error)
				} else {
					assert.Equal(t, 1, keys[0].DisplayOrder, "a second migration preserves saved order")
					assert.Equal(t, 2, keys[1].DisplayOrder)
				}
				require.NoError(t, model.UpdateTokenDisplayOrder(7, []int{41, 42}))
				ordered, err := model.GetAllUserTokens(7, 0, 10)
				require.NoError(t, err)
				assert.Equal(t, 41, ordered[0].Id)
				require.True(t, db.Migrator().HasIndex(&model.Token{}, "Key"))
				require.True(t, db.Migrator().HasIndex(&model.Token{}, "UserId"))
				require.True(t, db.Migrator().HasIndex(&model.Token{}, "DeletedAt"))
				duplicate := &model.Token{UserId: 8, Key: "released-key-41"}
				require.Error(t, db.Create(duplicate).Error, "unique credential constraint survives migration")
			}
		})
	}
}

// Stored token schema from v1.0.0-rc.46, independent of future model additions.
type releasedDisplayOrderToken struct {
	Id                 int            `json:"id"`
	UserId             int            `json:"user_id" gorm:"index"`
	Key                string         `json:"key" gorm:"type:varchar(128);uniqueIndex"`
	Status             int            `json:"status" gorm:"default:1"`
	Name               string         `json:"name" gorm:"index" `
	CreatedTime        int64          `json:"created_time" gorm:"bigint"`
	AccessedTime       int64          `json:"accessed_time" gorm:"bigint"`
	ExpiredTime        int64          `json:"expired_time" gorm:"bigint;default:-1"` // -1 means never expired
	RemainQuota        int            `json:"remain_quota" gorm:"default:0"`
	UnlimitedQuota     bool           `json:"unlimited_quota"`
	ModelLimitsEnabled bool           `json:"model_limits_enabled"`
	ModelLimits        string         `json:"model_limits" gorm:"type:text"`
	AllowIps           *string        `json:"allow_ips" gorm:"default:''"`
	UsedQuota          int            `json:"used_quota" gorm:"default:0"` // used quota
	Group              string         `json:"group" gorm:"default:''"`
	CrossGroupRetry    bool           `json:"cross_group_retry"` // 跨分组重试，仅auto分组有效
	AutoGroups         string         `json:"-" gorm:"type:text"`
	DeletedAt          gorm.DeletedAt `gorm:"index"`
	// 允许用此令牌查询所属用户的额度；新建令牌默认开启，已有令牌升级后保持关闭
	AllowUserQuotaQuery bool `json:"allow_user_quota_query"`
}

func (releasedDisplayOrderToken) TableName() string { return "tokens" }
