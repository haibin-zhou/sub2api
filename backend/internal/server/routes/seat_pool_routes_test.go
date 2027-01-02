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
		Tiers:   []service.SeatPoolTier{},
		Pending: []service.SeatPending{}, Records: []service.SeatRecord{},
	}, nil
}

func (seatRouteRepo) ListIdleAccounts(context.Context, time.Time) ([]service.SeatIdleAccount, error) {
	return []service.SeatIdleAccount{
		{ID: 1, Name: "a@x.com", Tier: "standard", State: "available"},
		{ID: 2, Name: "b@x.com", Tier: "premium", State: "available"},
		{ID: 3, Name: "c@x.com", State: "ungrouped"},
	}, nil
}

func (seatRouteRepo) MoveToPool(context.Context, int64, string) (int64, error) { return 9, nil }

func (seatRouteRepo) ListPendingGroups(context.Context, time.Time) ([]service.SeatPending, error) {
	return []service.SeatPending{{GroupID: 3, GroupName: "Premium:a@x.com", UserEmail: "a@x.com", Kind: service.SeatKindProvision}}, nil
}

func (seatRouteRepo) AllocateGroup(context.Context, int64, time.Time) (service.SeatAllocateResult, error) {
	return service.SeatAllocateResult{Allocated: 1}, nil
}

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
	require.Contains(t, body, `"mode":"off","can_change_mode":true,"provision_enabled":false,"summary":{"total":0,"in_use":0,"expired":0,"available":0,"unavailable":0,"ungrouped":0},"tiers":[],"pending":[],"records":[]`)
	_, body = call(service.RoleOperator, http.MethodGet, "", "")
	require.Contains(t, body, `"can_change_mode":false`)

	code, body = call(service.RoleOperator, http.MethodGet, "/accounts?page=2&page_size=2", "")
	require.Equal(t, http.StatusOK, code)
	require.Contains(t, body, `"id":3`)
	require.NotContains(t, body, `"id":1,`)
	require.Contains(t, body, `"total":3,"page":2,"page_size":2,"pages":2`)
	_, body = call(service.RoleAdmin, http.MethodGet, "/accounts?state=available&tier=premium&search=B@x", "")
	require.Contains(t, body, `"id":2`)
	require.Contains(t, body, `"total":1`)
	for _, bad := range []string{"state=gone", "tier=gold"} {
		code, _ = call(service.RoleAdmin, http.MethodGet, "/accounts?"+bad, "")
		require.Equalf(t, http.StatusBadRequest, code, bad)
	}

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
	require.Contains(t, body, `"account_id":7,"assigned":[{"group_id":3,"group_name":"Premium:a@x.com","user_email":"a@x.com","accounts":1}],"group_id":9,"review":[]`)
	code, _ = call(service.RoleAdmin, http.MethodPost, "/accounts/7", `{"tier":"gold"}`)
	require.Equal(t, http.StatusBadRequest, code)
}
