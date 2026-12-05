package admin

import (
	"net/http"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// 运营管理员在用户管理上的字段级限制：只能新建/编辑普通用户，不能授予后台角色、不能改余额与专属倍率。
func setupOperatorUserRouter(t *testing.T) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	router := gin.New()
	adminSvc := newStubAdminService()
	adminSvc.users = append(adminSvc.users,
		service.User{ID: 2, Email: "admin@example.com", Role: service.RoleAdmin, Status: service.StatusActive},
		service.User{ID: 3, Email: "op@example.com", Role: service.RoleOperator, Status: service.StatusActive},
	)
	router.Use(func(c *gin.Context) { c.Set("user_role", service.RoleOperator); c.Next() })
	h := NewUserHandler(adminSvc, nil, nil, nil, nil, nil, nil)
	router.POST("/api/v1/admin/users", h.Create)
	router.PUT("/api/v1/admin/users/:id", h.Update)
	return router
}

func TestOperatorCanCreateRegularUser(t *testing.T) {
	router := setupOperatorUserRouter(t)
	rec := doJSON(t, router, http.MethodPost, "/api/v1/admin/users", map[string]any{
		"email": "new@example.com", "password": "pass123", "role": "user",
	})
	require.Equal(t, http.StatusOK, rec.Code)
}

func TestOperatorCannotCreatePrivilegedUser(t *testing.T) {
	router := setupOperatorUserRouter(t)
	for _, role := range []string{"admin", "operator"} {
		rec := doJSON(t, router, http.MethodPost, "/api/v1/admin/users", map[string]any{
			"email": "x@example.com", "password": "pass123", "role": role,
		})
		require.Equalf(t, http.StatusForbidden, rec.Code, "role=%s", role)
	}
}

func TestOperatorCannotCreateUserWithBalance(t *testing.T) {
	router := setupOperatorUserRouter(t)
	rec := doJSON(t, router, http.MethodPost, "/api/v1/admin/users", map[string]any{
		"email": "x@example.com", "password": "pass123", "balance": 100,
	})
	require.Equal(t, http.StatusForbidden, rec.Code)
}

func TestOperatorCanEditRegularUser(t *testing.T) {
	router := setupOperatorUserRouter(t)
	rec := doJSON(t, router, http.MethodPut, "/api/v1/admin/users/1", map[string]any{
		"email": "u@example.com", "role": "user", "concurrency": 3, "password": "newpass1",
	})
	require.Equal(t, http.StatusOK, rec.Code)
	rec = doJSON(t, router, http.MethodPut, "/api/v1/admin/users/1", map[string]any{"status": "disabled"})
	require.Equal(t, http.StatusOK, rec.Code)
}

func TestOperatorCannotEditPrivilegedAccounts(t *testing.T) {
	router := setupOperatorUserRouter(t)
	for _, id := range []string{"2", "3"} {
		rec := doJSON(t, router, http.MethodPut, "/api/v1/admin/users/"+id, map[string]any{"password": "hijack1"})
		require.Equalf(t, http.StatusForbidden, rec.Code, "id=%s", id)
	}
}

func TestOperatorCannotPromoteOrChangeMoney(t *testing.T) {
	router := setupOperatorUserRouter(t)
	cases := []map[string]any{
		{"role": "admin"},
		{"role": "operator"},
		{"balance": 999},
		{"group_rates": map[string]any{"5": 0.1}},
	}
	for _, payload := range cases {
		rec := doJSON(t, router, http.MethodPut, "/api/v1/admin/users/1", payload)
		require.Equalf(t, http.StatusForbidden, rec.Code, "payload=%v", payload)
	}
}

func TestGroupRatesChanged(t *testing.T) {
	r := func(v float64) *float64 { return &v }
	cur := map[int64]float64{5: 0.8}
	require.False(t, groupRatesChanged(cur, nil))
	require.False(t, groupRatesChanged(cur, map[int64]*float64{5: r(0.8)}))
	require.False(t, groupRatesChanged(nil, map[int64]*float64{6: nil}))
	require.True(t, groupRatesChanged(cur, map[int64]*float64{5: r(0.5)}))
	require.True(t, groupRatesChanged(cur, map[int64]*float64{5: nil}))
	require.True(t, groupRatesChanged(cur, map[int64]*float64{6: r(1)}))
}
