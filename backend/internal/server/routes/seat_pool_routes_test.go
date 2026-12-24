//go:build unit

package routes

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type seatRouteSettings struct {
	service.SettingRepository
	mode, provision string
}

func (s *seatRouteSettings) GetValue(_ context.Context, key string) (string, error) {
	if key == service.SettingKeySeatProvisionEnabled {
		return s.provision, nil
	}
	return s.mode, nil
}

func (s *seatRouteSettings) Set(_ context.Context, key, v string) error {
	if key == service.SettingKeySeatProvisionEnabled {
		s.provision = v
	} else {
		s.mode = v
	}
	return nil
}

type seatRouteRepo struct{ service.SeatPoolRepository }

func (seatRouteRepo) Overview(context.Context, time.Time) (*service.SeatPoolOverview, error) {
	return &service.SeatPoolOverview{
		Tiers: []service.SeatPoolTier{}, Accounts: []service.SeatPoolAccount{}, Ungrouped: []service.SeatUngroupedAccount{},
		Pending: []service.SeatPending{}, Records: []service.SeatRecord{},
	}, nil
}

func (seatRouteRepo) MoveToPool(context.Context, int64, string) (int64, error) { return 9, nil }

func TestSeatPoolRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	settings := &seatRouteSettings{}
	h := &handler.Handlers{Admin: &handler.AdminHandlers{
		Subscription: admin.NewSubscriptionHandler(nil),
		SeatPool:     admin.NewSeatPoolHandler(service.NewSeatPoolService(seatRouteRepo{}, settings)),
	}}
	call := func(role, method, path, body string) (int, string) {
		r := gin.New()
		group := r.Group("/api/v1/admin", func(c *gin.Context) { c.Set(string(middleware.ContextKeyUserRole), role) })
		registerSubscriptionRoutes(group, h)
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/api/v1/admin/subscriptions/ops/seat-pool"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)
		return w.Code, w.Body.String()
	}

	code, body := call(service.RoleAdmin, http.MethodGet, "", "")
	require.Equal(t, http.StatusOK, code)
	require.Contains(t, body, `"mode":"off","can_change_mode":true,"provision_enabled":false,"tiers":[],"accounts":[],"ungrouped":[],"pending":[],"records":[]`)
	_, body = call(service.RoleOperator, http.MethodGet, "", "")
	require.Contains(t, body, `"can_change_mode":false`)

	code, _ = call(service.RoleOperator, http.MethodPut, "/mode", `{"mode":"on"}`)
	require.Equal(t, http.StatusForbidden, code)
	code, _ = call(service.RoleAdmin, http.MethodPut, "/mode", `{"mode":"always"}`)
	require.Equal(t, http.StatusBadRequest, code)
	require.Empty(t, settings.mode)
	code, body = call(service.RoleAdmin, http.MethodPut, "/mode", `{"mode":"dry_run"}`)
	require.Equal(t, http.StatusOK, code)
	require.Contains(t, body, `"mode":"dry_run"`)

	code, _ = call(service.RoleOperator, http.MethodPut, "/provision", `{"enabled":true}`)
	require.Equal(t, http.StatusForbidden, code)
	for _, bad := range []string{`{}`, `{"enabled":null}`, `{"enabled":"yes"}`} {
		code, _ = call(service.RoleAdmin, http.MethodPut, "/provision", bad)
		require.Equalf(t, http.StatusBadRequest, code, bad)
	}
	require.Empty(t, settings.provision)
	for _, enabled := range []string{"true", "false"} {
		code, body = call(service.RoleAdmin, http.MethodPut, "/provision", `{"enabled":`+enabled+`}`)
		require.Equal(t, http.StatusOK, code)
		require.Contains(t, body, `"enabled":`+enabled)
		require.Equal(t, enabled, settings.provision)
	}

	code, body = call(service.RoleOperator, http.MethodPost, "/accounts/7", `{"tier":"premium"}`)
	require.Equal(t, http.StatusOK, code)
	require.Contains(t, body, `"account_id":7,"group_id":9`)
	code, _ = call(service.RoleAdmin, http.MethodPost, "/accounts/7", `{"tier":"gold"}`)
	require.Equal(t, http.StatusBadRequest, code)
}
