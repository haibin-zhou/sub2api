package admin

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// 受限管理密钥（users.create / users.update）在用户字段上与运营管理员同等受限。
func setupScopedKeyUserRouter(t *testing.T, perms ...string) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	adminSvc := newStubAdminService()
	adminSvc.users = append(adminSvc.users,
		service.User{ID: 2, Email: "admin@example.com", Role: service.RoleAdmin, Status: service.StatusActive},
		service.User{ID: 3, Email: "op@example.com", Role: service.RoleOperator, Status: service.StatusActive},
	)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		// 受限密钥以创建者（管理员）身份进入，角色不是 operator。
		c.Set("user_role", service.RoleAdmin)
		principal := &adminaccess.Principal{KeyID: "k1", Policy: adminaccess.Policy{GlobalPermissions: perms}}
		c.Request = c.Request.WithContext(adminaccess.WithPrincipal(c.Request.Context(), principal))
		c.Next()
	})
	h := NewUserHandler(adminSvc, nil, nil, nil, nil, nil, nil)
	router.POST("/api/v1/admin/users", h.Create)
	router.PUT("/api/v1/admin/users/:id", h.Update)
	return router
}

func TestScopedKeyCanCreateAndEditRegularUser(t *testing.T) {
	router := setupScopedKeyUserRouter(t, "users.create", "users.update", "users.read")
	rec := doJSON(t, router, http.MethodPost, "/api/v1/admin/users", map[string]any{
		"email": "new@example.com", "password": "pass123", "role": "user",
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	rec = doJSON(t, router, http.MethodPut, "/api/v1/admin/users/1", map[string]any{
		"password": "newpass1", "status": "disabled", "allowed_groups": []int64{5},
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
}

func TestScopedKeyUserWriteRestrictions(t *testing.T) {
	router := setupScopedKeyUserRouter(t, "users.create", "users.update")
	for _, role := range []string{"admin", "operator"} {
		rec := doJSON(t, router, http.MethodPost, "/api/v1/admin/users", map[string]any{"email": "x@example.com", "password": "pass123", "role": role})
		require.Equalf(t, http.StatusForbidden, rec.Code, "create role=%s", role)
	}
	rec := doJSON(t, router, http.MethodPost, "/api/v1/admin/users", map[string]any{"email": "x@example.com", "password": "pass123", "balance": 50})
	require.Equal(t, http.StatusForbidden, rec.Code)
	for _, id := range []string{"2", "3"} {
		rec := doJSON(t, router, http.MethodPut, "/api/v1/admin/users/"+id, map[string]any{"password": "hijack1"})
		require.Equalf(t, http.StatusForbidden, rec.Code, "edit id=%s", id)
	}
	for _, payload := range []map[string]any{{"role": "admin"}, {"role": "operator"}, {"balance": 999}, {"group_rates": map[string]any{"5": 0.1}}} {
		rec := doJSON(t, router, http.MethodPut, "/api/v1/admin/users/1", payload)
		require.Equalf(t, http.StatusForbidden, rec.Code, "payload=%v", payload)
	}
}

func TestScopedKeyUserWriteResponseIsTrimmed(t *testing.T) {
	router := setupScopedKeyUserRouter(t, "users.create", "users.read")
	rec := doJSON(t, router, http.MethodPost, "/api/v1/admin/users", map[string]any{"email": "new@example.com", "password": "pass123"})
	require.Equal(t, http.StatusOK, rec.Code)
	var body struct {
		Data map[string]any `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.Equal(t, "new@example.com", body.Data["email"])
	require.NotContains(t, body.Data, "balance", "未授予 users.balance.read 时不得返回余额")
}

func TestUserWritePermissionsRouteAdmission(t *testing.T) {
	p := adminaccess.Policy{GlobalPermissions: []string{"users.create", "users.update"}}
	require.True(t, adminaccess.RouteAllowed(p, "POST", "/api/v1/admin/users"))
	require.True(t, adminaccess.RouteAllowed(p, "PUT", "/api/v1/admin/users/:id"))
	for _, denied := range [][2]string{{"DELETE", "/api/v1/admin/users/:id"}, {"POST", "/api/v1/admin/users/:id/balance"}, {"POST", "/api/v1/admin/users/batch-disable"}} {
		require.Falsef(t, adminaccess.RouteAllowed(p, denied[0], denied[1]), "%v", denied)
	}
}

// 受限密钥的分组写：有 groups.update/delete 才走完整处理器，否则仍只允许单独改模型白名单。
func setupScopedKeyGroupRouter(t *testing.T, perms ...string) (*gin.Engine, *stubAdminService) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	adminSvc := newStubAdminService()
	h := NewGroupHandler(adminSvc, nil, nil)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		principal := &adminaccess.Principal{KeyID: "k1", Policy: adminaccess.Policy{GlobalPermissions: perms}}
		c.Request = c.Request.WithContext(adminaccess.WithPrincipal(c.Request.Context(), principal))
		c.Next()
	})
	groups := router.Group("/api/v1/admin/groups")
	groups.Use(h.ScopedAdminKeyGroupModels)
	groups.PUT("/:id", h.Update)
	groups.DELETE("/:id", h.Delete)
	return router, adminSvc
}

func TestScopedKeyGroupUpdateAndDeleteWithPermission(t *testing.T) {
	router, svc := setupScopedKeyGroupRouter(t, "groups.read", "groups.update", "groups.delete")
	rec := doJSON(t, router, http.MethodPut, "/api/v1/admin/groups/9", map[string]any{"name": "Renamed", "rate_multiplier": 1.5})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Len(t, svc.updatedGroups, 1)
	require.Equal(t, "Renamed", svc.updatedGroups[0].Name)
	rec = doJSON(t, router, http.MethodDelete, "/api/v1/admin/groups/9", nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, []int64{9}, svc.deletedGroupIDs)
}

func TestScopedKeyGroupWriteWithoutPermissionStaysIntercepted(t *testing.T) {
	router, svc := setupScopedKeyGroupRouter(t, "groups.read")
	rec := doJSON(t, router, http.MethodPut, "/api/v1/admin/groups/9", map[string]any{"name": "Renamed"})
	require.NotEqual(t, http.StatusOK, rec.Code)
	rec = doJSON(t, router, http.MethodDelete, "/api/v1/admin/groups/9", nil)
	require.NotEqual(t, http.StatusOK, rec.Code)
	require.Empty(t, svc.updatedGroups)
	require.Empty(t, svc.deletedGroupIDs)
}

func TestGroupWritePermissionsRouteAdmission(t *testing.T) {
	p := adminaccess.Policy{GlobalPermissions: []string{"groups.create", "groups.update", "groups.delete"}}
	for _, ok := range [][2]string{{"POST", "/api/v1/admin/groups"}, {"POST", "/api/v1/admin/groups/:id/duplicate"}, {"PUT", "/api/v1/admin/groups/:id"}, {"PUT", "/api/v1/admin/groups/sort-order"}, {"DELETE", "/api/v1/admin/groups/:id"}, {"PUT", "/api/v1/admin/groups/:id/rate-multipliers"}} {
		require.Truef(t, adminaccess.RouteAllowed(p, ok[0], ok[1]), "%v", ok)
	}
	require.False(t, adminaccess.RouteAllowed(adminaccess.Policy{GlobalPermissions: []string{"groups.update"}}, "DELETE", "/api/v1/admin/groups/:id"))
	require.False(t, adminaccess.RouteAllowed(adminaccess.Policy{GlobalPermissions: []string{"groups.read"}}, "PUT", "/api/v1/admin/groups/:id"))
}
