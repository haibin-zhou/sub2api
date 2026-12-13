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

type refSettingRepoStub struct {
	service.SettingRepository
	values map[string]string
}

func (s *refSettingRepoStub) GetMultiple(_ context.Context, keys []string) (map[string]string, error) {
	out := map[string]string{}
	for _, k := range keys {
		if v, ok := s.values[k]; ok {
			out[k] = v
		}
	}
	return out, nil
}

type refAffRepoStub struct {
	service.AffiliateRepository
	inviter map[int64]int64
}

func (r *refAffRepoStub) EnsureUserAffiliate(_ context.Context, uid int64) (*service.AffiliateSummary, error) {
	s := &service.AffiliateSummary{UserID: uid, AffCode: fmt.Sprintf("CODE%d", uid)}
	for _, inv := range r.inviter {
		if inv == uid {
			s.AffCount++
		}
	}
	return s, nil
}

func (r *refAffRepoStub) ListInvitees(_ context.Context, inviterID int64, _ int) ([]service.AffiliateInvitee, error) {
	var out []service.AffiliateInvitee
	for uid, inv := range r.inviter {
		if inv == inviterID {
			out = append(out, service.AffiliateInvitee{UserID: uid, Email: "leak@raw.com"})
		}
	}
	return out, nil
}

type refHandlerEnv struct {
	client *dbent.Client
	aff    *refAffRepoStub
	router *gin.Engine
	seq    int
}

func newRefHandlerEnv(t *testing.T) *refHandlerEnv {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := sql.Open("sqlite", "file:"+strings.ReplaceAll(t.Name(), "/", "_")+"?mode=memory&cache=shared")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec("PRAGMA foreign_keys = ON")
	require.NoError(t, err)
	client := enttest.NewClient(t, enttest.WithOptions(dbent.Driver(entsql.OpenDB(dialect.SQLite, db))))
	t.Cleanup(func() { _ = client.Close() })

	aff := &refAffRepoStub{inviter: map[int64]int64{}}
	repo := &refSettingRepoStub{values: map[string]string{service.SettingKeyReferralEnabled: "true"}}
	h := NewReferralHandler(service.NewReferralService(client, repo, aff))
	r := gin.New()
	r.Use(func(c *gin.Context) {
		var uid int64
		_, _ = fmt.Sscan(c.GetHeader("X-Test-User"), &uid)
		c.Set(string(middleware2.ContextKeyUser), middleware2.AuthSubject{UserID: uid})
		c.Next()
	})
	g := r.Group("/api/v1/referral")
	g.GET("/overview", h.Overview)
	g.GET("/invitees", h.ListInvitees)
	g.GET("/coupons", h.ListCoupons)
	g.GET("/coupons/available", h.ListAvailableCoupons)
	return &refHandlerEnv{client: client, aff: aff, router: r}
}

func (e *refHandlerEnv) user(t *testing.T, email string) int64 {
	u, err := e.client.User.Create().SetEmail(email).SetPasswordHash("x").Save(context.Background())
	require.NoError(t, err)
	return u.ID
}

func (e *refHandlerEnv) paidSubscription(t *testing.T, uid int64) {
	e.seq++
	at := time.Now().Add(-48 * time.Hour)
	_, err := e.client.PaymentOrder.Create().SetUserID(uid).SetUserEmail("x@x.com").SetUserName("n").
		SetAmount(350).SetPayAmount(350).SetRechargeCode(fmt.Sprintf("RC%d", e.seq)).SetPaymentType("stripe").
		SetPaymentTradeNo(fmt.Sprintf("T%d", e.seq)).SetExpiresAt(at).SetClientIP("127.0.0.1").SetSrcHost("goreach.es").
		SetOrderType("subscription").SetPlanID(1).SetStatus(service.OrderStatusCompleted).SetPaidAt(at).SetCompletedAt(at).
		Save(context.Background())
	require.NoError(t, err)
}

func (e *refHandlerEnv) coupon(t *testing.T, uid int64, status string, expires time.Time) int64 {
	c, err := e.client.SubscriptionCoupon.Create().SetUserID(uid).SetFaceUsd(5).SetStatus(status).SetExpiresAt(expires).
		Save(context.Background())
	require.NoError(t, err)
	return c.ID
}

func (e *refHandlerEnv) get(t *testing.T, uid int64, path string) (int, map[string]any, string) {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("X-Test-User", fmt.Sprint(uid))
	rec := httptest.NewRecorder()
	e.router.ServeHTTP(rec, req)
	var body map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body), rec.Body.String())
	return rec.Code, body, rec.Body.String()
}

func TestReferralEndpoints_IneligibleUser(t *testing.T) {
	e := newRefHandlerEnv(t)
	fresh := e.user(t, "fresh@x.com")

	code, body, _ := e.get(t, fresh, "/api/v1/referral/overview")
	require.Equal(t, http.StatusOK, code, "登录用户恒 200")
	data := body["data"].(map[string]any)
	require.Equal(t, false, data["eligible"])
	require.Equal(t, "not_subscribed", data["ineligible_reason"])
	require.NotContains(t, data, "aff_code")
	require.NotContains(t, data, "invite_link_path")

	code, body, _ = e.get(t, fresh, "/api/v1/referral/invitees")
	require.Equal(t, http.StatusForbidden, code)
	require.Equal(t, "REFERRAL_FORBIDDEN", body["reason"])

	dist := e.user(t, "dist@x.com")
	e.paidSubscription(t, dist)
	_, err := e.client.Distributor.Create().SetID(dist).Save(context.Background())
	require.NoError(t, err)
	code, body, _ = e.get(t, dist, "/api/v1/referral/invitees")
	require.Equal(t, http.StatusForbidden, code, "分销商不可用裂变邀请")
	require.Equal(t, "REFERRAL_FORBIDDEN", body["reason"])
	code, body, _ = e.get(t, dist, "/api/v1/referral/overview")
	require.Equal(t, http.StatusOK, code)
	require.Equal(t, "distributor", body["data"].(map[string]any)["ineligible_reason"])

	// 无资格用户仍可查看自己的券
	code, _, _ = e.get(t, fresh, "/api/v1/referral/coupons")
	require.Equal(t, http.StatusOK, code)
	code, _, _ = e.get(t, fresh, "/api/v1/referral/coupons/available")
	require.Equal(t, http.StatusOK, code)
}

func TestReferralEndpoints_EligibleInviteesMasked(t *testing.T) {
	e := newRefHandlerEnv(t)
	inviter := e.user(t, "old@x.com")
	e.paidSubscription(t, inviter)
	invitee := e.user(t, "alice@example.com")
	e.aff.inviter[invitee] = inviter

	code, body, _ := e.get(t, inviter, "/api/v1/referral/overview")
	require.Equal(t, http.StatusOK, code)
	data := body["data"].(map[string]any)
	require.Equal(t, true, data["eligible"])
	require.Equal(t, fmt.Sprintf("CODE%d", inviter), data["aff_code"])
	require.Equal(t, fmt.Sprintf("/register?aff=CODE%d", inviter), data["invite_link_path"])
	require.Equal(t, 1.0, data["invited_count"])

	code, body, raw := e.get(t, inviter, "/api/v1/referral/invitees?page=1&page_size=10")
	require.Equal(t, http.StatusOK, code)
	items := body["data"].(map[string]any)["items"].([]any)
	require.Len(t, items, 1)
	it := items[0].(map[string]any)
	require.Equal(t, "a***@e***.com", it["email"])
	require.Equal(t, "none", it["reward_status"])
	require.NotContains(t, raw, "alice@example.com")
	require.NotContains(t, raw, "leak@raw.com")
	require.NotContains(t, raw, "user_id")
	require.NotContains(t, raw, "order_id")
	require.NotContains(t, raw, fmt.Sprintf(`"id":%d`, invitee))
}

func TestReferralEndpoints_CouponsOwnOnlyAndFilter(t *testing.T) {
	e := newRefHandlerEnv(t)
	u, other := e.user(t, "u@x.com"), e.user(t, "o@x.com")
	later := e.coupon(t, u, service.SubscriptionCouponStatusAvailable, time.Now().Add(48*time.Hour))
	sooner := e.coupon(t, u, service.SubscriptionCouponStatusAvailable, time.Now().Add(24*time.Hour))
	used := e.coupon(t, u, service.SubscriptionCouponStatusUsed, time.Now().Add(24*time.Hour))
	e.coupon(t, other, service.SubscriptionCouponStatusAvailable, time.Now().Add(24*time.Hour))

	code, body, _ := e.get(t, u, "/api/v1/referral/coupons")
	require.Equal(t, http.StatusOK, code)
	data := body["data"].(map[string]any)
	require.Equal(t, 3.0, data["total"])

	code, body, _ = e.get(t, u, "/api/v1/referral/coupons?status=used")
	require.Equal(t, http.StatusOK, code)
	items := body["data"].(map[string]any)["items"].([]any)
	require.Len(t, items, 1)
	require.Equal(t, float64(used), items[0].(map[string]any)["id"])

	code, body, _ = e.get(t, u, "/api/v1/referral/coupons?status=bogus")
	require.Equal(t, http.StatusBadRequest, code)
	require.Equal(t, "REFERRAL_STATUS_INVALID", body["reason"])

	code, body, _ = e.get(t, u, "/api/v1/referral/coupons/available")
	require.Equal(t, http.StatusOK, code)
	data = body["data"].(map[string]any)
	require.Equal(t, 3.0, data["max_coupons_per_order"])
	avail := data["items"].([]any)
	require.Len(t, avail, 2)
	require.Equal(t, float64(sooner), avail[0].(map[string]any)["id"], "按到期时间升序")
	require.Equal(t, float64(later), avail[1].(map[string]any)["id"])
}

func TestPaymentQuoteSubscription_RequiresPlanAndPaymentType(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := NewPaymentHandler(nil, nil)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set(string(middleware2.ContextKeyUser), middleware2.AuthSubject{UserID: 1})
		c.Next()
	})
	r.POST("/api/v1/payment/subscription-quote", h.QuoteSubscription)
	for _, body := range []string{`{"payment_type":"alipay"}`, `{"plan_id":1}`, `{"plan_id":1,"payment_type":"alipay","coupon_ids":"x"}`} {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/payment/subscription-quote", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		require.Equal(t, http.StatusBadRequest, rec.Code, body)
	}
}
