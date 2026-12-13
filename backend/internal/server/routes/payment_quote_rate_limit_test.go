package routes

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	servermiddleware "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

// newQuoteRateLimitTestRouter 的 JWT 中间件按 X-Test-User 头注入认证用户。
func newQuoteRateLimitTestRouter(redisClient *redis.Client) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	v1 := router.Group("/api/v1")
	noop := func(c *gin.Context) { c.Next() }
	jwt := func(c *gin.Context) {
		if id, err := strconv.ParseInt(c.GetHeader("X-Test-User"), 10, 64); err == nil {
			c.Set(string(servermiddleware.ContextKeyUser), servermiddleware.AuthSubject{UserID: id})
		}
		c.Next()
	}
	RegisterPaymentRoutes(v1, &handler.PaymentHandler{}, &handler.PaymentWebhookHandler{}, &admin.PaymentHandler{},
		servermiddleware.JWTAuthMiddleware(jwt), servermiddleware.AdminAuthMiddleware(noop),
		servermiddleware.AuditLogMiddleware(noop), nil, nil, redisClient)
	return router
}

func postSubscriptionQuote(router *gin.Engine, userID string) *httptest.ResponseRecorder {
	// 空 body 在 handler 绑定阶段即 400，不触达 service；非 429 说明请求通过了限流。
	req := httptest.NewRequest(http.MethodPost, "/api/v1/payment/subscription-quote", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Test-User", userID)
	req.RemoteAddr = "198.51.100.30:1234"
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func TestSubscriptionQuoteRateLimitedPerUser(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	router := newQuoteRateLimitTestRouter(rdb)

	for i := 1; i <= subscriptionQuoteRateLimit; i++ {
		w := postSubscriptionQuote(router, "7")
		require.Equal(t, http.StatusBadRequest, w.Code, "request %d should reach the handler", i)
	}
	w := postSubscriptionQuote(router, "7")
	require.Equal(t, http.StatusTooManyRequests, w.Code)
	require.NotEmpty(t, w.Header().Get("Retry-After"))

	// 同一出口 IP 的另一用户有独立额度。
	w = postSubscriptionQuote(router, "8")
	require.Equal(t, http.StatusBadRequest, w.Code)
}

func TestSubscriptionQuoteRateLimitFailsOpenWithoutRedis(t *testing.T) {
	rdb := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", DialTimeout: 50 * time.Millisecond,
		ReadTimeout: 50 * time.Millisecond, WriteTimeout: 50 * time.Millisecond, MaxRetries: -1})
	t.Cleanup(func() { _ = rdb.Close() })
	router := newQuoteRateLimitTestRouter(rdb)
	for i := 0; i <= subscriptionQuoteRateLimit; i++ {
		require.Equal(t, http.StatusBadRequest, postSubscriptionQuote(router, "7").Code)
	}
}
