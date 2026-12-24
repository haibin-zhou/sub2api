package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/enttest"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

type distAffRepoStub struct{ service.AffiliateRepository }

func (distAffRepoStub) EnsureUserAffiliate(_ context.Context, uid int64) (*service.AffiliateSummary, error) {
	return &service.AffiliateSummary{UserID: uid, AffCode: fmt.Sprintf("CODE%d", uid)}, nil
}

type distHandlerEnv struct {
	client *dbent.Client
	router *gin.Engine
}

func newDistHandlerEnv(t *testing.T) *distHandlerEnv {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := sql.Open("sqlite", "file:"+strings.ReplaceAll(t.Name(), "/", "_")+"?mode=memory&cache=shared")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec("PRAGMA foreign_keys = ON")
	require.NoError(t, err)
	client := enttest.NewClient(t, enttest.WithOptions(dbent.Driver(entsql.OpenDB(dialect.SQLite, db))))
	t.Cleanup(func() { _ = client.Close() })

	h := NewDistributorHandler(service.NewDistributorService(client, nil, distAffRepoStub{}, nil, nil))
	r := gin.New()
	r.Use(func(c *gin.Context) {
		var uid int64
		_, _ = fmt.Sscan(c.GetHeader("X-Test-User"), &uid)
		c.Set(string(middleware2.ContextKeyUser), middleware2.AuthSubject{UserID: uid})
		c.Next()
	})
	g := r.Group("/api/v1/distributor")
	g.GET("/overview", h.Overview)
	g.GET("/commissions", h.ListCommissions)
	g.GET("/statements", h.ListStatements)
	g.GET("/statements/:id", h.GetStatement)
	g.GET("/children", h.ListChildren)
	g.POST("/children", h.CreateChild)
	g.PUT("/children/:id", h.UpdateChild)
	return &distHandlerEnv{client: client, router: r}
}

func (e *distHandlerEnv) user(t *testing.T, email string) int64 {
	u, err := e.client.User.Create().SetEmail(email).SetPasswordHash("x").Save(context.Background())
	require.NoError(t, err)
	return u.ID
}

func (e *distHandlerEnv) distributor(t *testing.T, uid int64) {
	_, err := e.client.Distributor.Create().SetID(uid).Save(context.Background())
	require.NoError(t, err)
}

func (e *distHandlerEnv) get(t *testing.T, uid int64, path string) (int, map[string]any) {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("X-Test-User", fmt.Sprint(uid))
	rec := httptest.NewRecorder()
	e.router.ServeHTTP(rec, req)
	var body map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body), rec.Body.String())
	return rec.Code, body
}

func TestDistributorEndpoints_NonDistributor(t *testing.T) {
	e := newDistHandlerEnv(t)
	normal := e.user(t, "n@x.com")

	code, body := e.get(t, normal, "/api/v1/distributor/overview")
	require.Equal(t, http.StatusOK, code)
	require.Equal(t, map[string]any{"is_distributor": false, "invitee_count": 0.0, "converted_count": 0.0,
		"pending_usd": 0.0, "unpaid_usd": 0.0, "paid_usd": 0.0, "low_usd": 0.0, "high_usd": 0.0, "eligible_days": 0.0},
		body["data"])

	for _, p := range []string{"/api/v1/distributor/commissions", "/api/v1/distributor/statements", "/api/v1/distributor/statements/1"} {
		code, body = e.get(t, normal, p)
		require.Equal(t, http.StatusForbidden, code, p)
		require.Equal(t, "DISTRIBUTOR_FORBIDDEN", body["reason"], p)
	}
}

func TestDistributorEndpoints_StatementOwnershipAndMasking(t *testing.T) {
	e := newDistHandlerEnv(t)
	ctx := context.Background()
	d1, d2, invitee := e.user(t, "d1@x.com"), e.user(t, "d2@x.com"), e.user(t, "alice@example.com")
	e.distributor(t, d1)
	e.distributor(t, d2)
	st, err := e.client.DistributorStatement.Create().SetDistributorID(d1).SetPeriod("2026-12").SetSettleDate("2026-12-31").
		SetCommissionCount(1).SetCommissionUsd(5).SetTotalUsd(5).Save(ctx)
	require.NoError(t, err)
	now := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	_, err = e.client.DistributorCommission.Create().SetDistributorID(d1).SetInviteeUserID(invitee).SetOrderID(1).
		SetTier("low").SetAmountUsd(5).SetOrderCompletedAt(now).SetEligibleAt(now).SetStatus("billed").
		SetStatementID(st.ID).Save(ctx)
	require.NoError(t, err)

	path := fmt.Sprintf("/api/v1/distributor/statements/%d", st.ID)
	code, body := e.get(t, d2, path)
	require.Equal(t, http.StatusNotFound, code, "他人账单视为不存在")
	require.Equal(t, "DISTRIBUTOR_STATEMENT_NOT_FOUND", body["reason"])

	code, body = e.get(t, d1, path)
	require.Equal(t, http.StatusOK, code)
	items := body["data"].(map[string]any)["items"].([]any)
	require.Len(t, items, 1)
	require.Equal(t, "a***@e***.com", items[0].(map[string]any)["invitee_email"])
	require.NotContains(t, items[0].(map[string]any), "invitee_user_id", "分销商端不暴露被邀请人 ID")
	require.NotContains(t, items[0].(map[string]any), "order_id", "分销商端不暴露订单 ID")

	code, body = e.get(t, d1, "/api/v1/distributor/commissions")
	require.Equal(t, http.StatusOK, code)
	list := body["data"].(map[string]any)["items"].([]any)
	require.Len(t, list, 1)
	require.Equal(t, "a***@e***.com", list[0].(map[string]any)["invitee_email"])

	code, body = e.get(t, d2, "/api/v1/distributor/statements")
	require.Equal(t, http.StatusOK, code)
	require.Equal(t, 0.0, body["data"].(map[string]any)["total"])
}

func (e *distHandlerEnv) send(t *testing.T, uid int64, method, path, body string) (int, map[string]any) {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("X-Test-User", fmt.Sprint(uid))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	e.router.ServeHTTP(rec, req)
	var out map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out), rec.Body.String())
	return rec.Code, out
}

func TestDistributorChildren_Authorization(t *testing.T) {
	e := newDistHandlerEnv(t)
	ctx := context.Background()
	p1, p2, child, normal := e.user(t, "p1@x.com"), e.user(t, "p2@x.com"), e.user(t, "c@x.com"), e.user(t, "n@x.com")
	e.distributor(t, p1)
	e.distributor(t, p2)
	_, err := e.client.Distributor.Create().SetID(child).SetParentID(p1).SetLowAmountUsd(1).SetHighAmountUsd(2).Save(ctx)
	require.NoError(t, err)
	childPath := fmt.Sprintf("/api/v1/distributor/children/%d", child)

	for _, uid := range []int64{normal, child} { // 普通用户与二级一律 403
		for _, r := range [][3]string{
			{http.MethodGet, "/api/v1/distributor/children", ""},
			{http.MethodPost, "/api/v1/distributor/children", `{"email":"n@x.com","low_amount_usd":1,"high_amount_usd":1}`},
			{http.MethodPut, childPath, `{"status":"suspended"}`},
		} {
			code, body := e.send(t, uid, r[0], r[1], r[2])
			require.Equal(t, http.StatusForbidden, code, r)
			require.Equal(t, "DISTRIBUTOR_CHILD_FORBIDDEN", body["reason"], r)
		}
	}

	code, body := e.send(t, p2, http.MethodPut, childPath, `{"status":"suspended"}`)
	require.Equal(t, http.StatusNotFound, code)
	require.Equal(t, "DISTRIBUTOR_CHILD_NOT_FOUND", body["reason"])
	code, body = e.send(t, p2, http.MethodGet, "/api/v1/distributor/children", "")
	require.Equal(t, http.StatusOK, code)
	require.Equal(t, 0.0, body["data"].(map[string]any)["total"])
	// distAffRepoStub 不设邀请人：任何人都不是被邀请人
	code, body = e.send(t, p2, http.MethodPost, "/api/v1/distributor/children", `{"email":"c@x.com","low_amount_usd":1,"high_amount_usd":1}`)
	require.Equal(t, http.StatusBadRequest, code)
	require.Equal(t, "DISTRIBUTOR_CHILD_NOT_INVITEE", body["reason"])

	code, body = e.send(t, p1, http.MethodPut, childPath, `{"display_name":"小二","status":"suspended"}`)
	require.Equal(t, http.StatusOK, code, body)
	item := body["data"].(map[string]any)
	for _, k := range []string{"user_id", "email", "display_name", "status", "suspended_by_admin", "low_amount_usd", "high_amount_usd",
		"effective_low_usd", "effective_high_usd", "aff_code", "invitee_count", "converted_count", "parent_income_usd", "created_at", "renewal"} {
		require.Contains(t, item, k)
	}
	require.Len(t, item, 15)
	require.Equal(t, map[string]any{"mode": "none", "low_usd": nil, "high_usd": nil, "percent": nil}, item["renewal"])
	require.Equal(t, "suspended", item["status"])

	code, body = e.send(t, p1, http.MethodGet, "/api/v1/distributor/overview", "")
	require.Equal(t, http.StatusOK, code)
	require.Equal(t, 1.0, body["data"].(map[string]any)["level"])
	require.Equal(t, true, body["data"].(map[string]any)["can_manage_children"])
	_, body = e.send(t, child, http.MethodGet, "/api/v1/distributor/overview", "")
	require.Equal(t, 2.0, body["data"].(map[string]any)["level"])
	require.Equal(t, false, body["data"].(map[string]any)["can_manage_children"])
	require.Equal(t, 0.0, body["data"].(map[string]any)["renewal_count"])

	// 续订规则：二级不能配置；一级不能超过自己的标准（默认不返时只能 none）
	code, body = e.send(t, child, http.MethodPut, childPath, `{"renewal":{"mode":"percent","percent":1}}`)
	require.Equal(t, http.StatusForbidden, code, body)
	code, body = e.send(t, p1, http.MethodPut, childPath, `{"renewal":{"mode":"percent","percent":1}}`)
	require.Equal(t, http.StatusBadRequest, code, body)
	require.Equal(t, "DISTRIBUTOR_CHILD_RENEWAL_EXCEEDED", body["reason"])
	code, body = e.send(t, p1, http.MethodPut, childPath, `{"renewal":{"mode":"fixed","low_usd":1}}`)
	require.Equal(t, http.StatusBadRequest, code, body)
	require.Equal(t, "DISTRIBUTOR_RENEWAL_INVALID", body["reason"])
	code, body = e.send(t, p1, http.MethodPut, childPath, `{"renewal":{"mode":"none"}}`)
	require.Equal(t, http.StatusOK, code, body)
}
