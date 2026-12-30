//go:build unit

package routes

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type salesRouteUsers struct {
	service.UserRepository
	user *service.User
}

func (r salesRouteUsers) GetByID(context.Context, int64) (*service.User, error) {
	u := *r.user
	return &u, nil
}
func (r salesRouteUsers) GetUserAvatar(context.Context, int64) (*service.UserAvatar, error) {
	return nil, nil
}
func (r salesRouteUsers) UpdateUserLastActiveAt(context.Context, int64, time.Time) error { return nil }

// 待审核用户经真实路由表：只有少数接口放行，其余（含下单、建 Key）一律 403 USER_PENDING_REVIEW。
func TestPendingReviewUserRouteAllowList(t *testing.T) {
	gin.SetMode(gin.TestMode)
	user := &service.User{ID: 7, Email: "p@x.com", Role: service.RoleUser, Status: service.StatusPendingReview}
	cfg := &config.Config{}
	cfg.JWT.Secret = "test-jwt-secret-32bytes-long!!!"
	cfg.JWT.AccessTokenExpireMinutes = 60
	repo := salesRouteUsers{user: user}
	auth := service.NewAuthService(nil, repo, nil, nil, cfg, nil, nil, nil, nil, nil, nil, nil, nil)
	jwt := middleware.NewJWTAuthMiddleware(auth, service.NewUserService(repo, nil, nil, nil), nil, nil)
	token, err := auth.GenerateToken(context.Background(), user)
	require.NoError(t, err)

	r := gin.New()
	r.Use(gin.Recovery()) // 放行的请求会走到空 handler，只关心是否被中间件拦截
	v1 := r.Group("/api/v1")
	h := &handler.Handlers{Admin: &handler.AdminHandlers{}}
	pass := middleware.AuditLogMiddleware(func(c *gin.Context) { c.Next() })
	RegisterUserRoutes(v1, h, jwt, pass, nil, nil)
	authenticated := v1.Group("", gin.HandlerFunc(jwt))
	ok := func(c *gin.Context) { c.Status(http.StatusNoContent) }
	authenticated.GET("/auth/me", ok)
	authenticated.POST("/auth/revoke-all-sessions", ok)
	authenticated.POST("/payment/orders", ok)

	call := func(method, path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, strings.NewReader("{}"))
		req.Header.Set("Authorization", "Bearer "+token)
		r.ServeHTTP(w, req)
		return w
	}
	allowed := map[string]bool{
		"GET /api/v1/auth/me": true, "POST /api/v1/auth/revoke-all-sessions": true,
		"GET /api/v1/user/registration-review": true, "POST /api/v1/user/registration-review/resubmit": true,
	}
	seen := map[string]bool{}
	for _, route := range r.Routes() {
		key := route.Method + " " + route.Path
		path := strings.NewReplacer(":id", "1", ":user_id", "1", ":provider", "x").Replace(route.Path)
		w := call(route.Method, path)
		if allowed[key] {
			seen[key] = true
			require.NotEqual(t, http.StatusForbidden, w.Code, key)
			continue
		}
		require.Equal(t, http.StatusForbidden, w.Code, key)
		require.Contains(t, w.Body.String(), "USER_PENDING_REVIEW", key)
	}
	require.Equal(t, allowed, seen)
	for _, key := range []string{"POST /api/v1/keys", "POST /api/v1/payment/orders", "GET /api/v1/distributor/customers"} {
		parts := strings.SplitN(key, " ", 2)
		require.Equal(t, http.StatusForbidden, call(parts[0], parts[1]).Code, key)
	}

	user.Status = service.StatusDisabled
	require.Equal(t, http.StatusUnauthorized, call(http.MethodGet, "/api/v1/auth/me").Code)
}

func TestOperatorCannotAccessSalesRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	registerSalesRoutes(r.Group("/api/v1/admin"), &handler.Handlers{Admin: &handler.AdminHandlers{}})
	require.Len(t, r.Routes(), 11)
	for _, route := range r.Routes() {
		require.False(t, middleware.OperatorRouteAllowed(route.Method, route.Path), route.Method+" "+route.Path)
	}
}
