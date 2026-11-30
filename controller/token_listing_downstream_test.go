package controller

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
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
			counts, err := service.GetTokenConcurrency(t.Context(), []int{id, id + 1})
			require.NoError(t, err)
			assert.Equal(t, map[int]int{id: 2, id + 1: 0}, counts)
			first()
			first()
			counts, err = service.GetTokenConcurrency(t.Context(), []int{id})
			require.NoError(t, err)
			assert.Equal(t, 1, counts[id])
			second()
			if backend != "memory" {
				now, err := common.RDB.Time(t.Context()).Result()
				require.NoError(t, err)
				require.NoError(t, common.RDB.ZAdd(t.Context(), "tokenConcurrency:v1:active:1900000001", &redis.Z{Score: float64(now.Add(-3 * time.Minute).UnixMilli()), Member: "crashed-worker"}).Err())
			}
			counts, err = service.GetTokenConcurrency(t.Context(), []int{id})
			require.NoError(t, err)
			assert.Zero(t, counts[id])
			tracker := service.NewTokenGenerationTracker(ctx, id)
			defer tracker.Close()
			for _, event := range []string{`{"type":"session.created"}`, `{"type":"response.created","response":{"id":"r1"}}`, `{"type":"response.created","response":{"id":"r1"}}`, `{"type":"response.created","response":{"id":"vad"}}`, `{"type":"error","error":{"event_id":"unrelated"}}`} {
				tracker.Observe([]byte(event))
			}
			counts, err = service.GetTokenConcurrency(t.Context(), []int{id})
			require.NoError(t, err)
			assert.Equal(t, 2, counts[id])
			tracker.Observe([]byte(`{"type":"response.done","response":{"id":"r1"}}`))
			counts, err = service.GetTokenConcurrency(t.Context(), []int{id})
			require.NoError(t, err)
			assert.Equal(t, 1, counts[id])
			cancel()
			tracker.Close()
			tracker.Close()
			counts, err = service.GetTokenConcurrency(t.Context(), []int{id})
			require.NoError(t, err)
			assert.Zero(t, counts[id])
			if backend != "memory" {
				require.NoError(t, common.RDB.Close())
				_, err = service.GetTokenConcurrency(t.Context(), []int{id})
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
