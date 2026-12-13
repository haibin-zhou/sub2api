package admin

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/enttest"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

func newReferralAdminRouter(t *testing.T, repo *distSettingRepoStub) (*gin.Engine, *dbent.Client) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := sql.Open("sqlite", "file:"+strings.ReplaceAll(t.Name(), "/", "_")+"?mode=memory&cache=shared")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec("PRAGMA foreign_keys = ON")
	require.NoError(t, err)
	client := enttest.NewClient(t, enttest.WithOptions(dbent.Driver(entsql.OpenDB(dialect.SQLite, db))))
	t.Cleanup(func() { _ = client.Close() })

	h := NewReferralHandler(service.NewReferralService(client, repo, nil))
	r := gin.New()
	g := r.Group("/api/v1/admin/referral")
	g.GET("/rewards", h.ListRewards)
	g.POST("/rewards/:id/void", h.VoidReward)
	g.GET("/coupons", h.ListCoupons)
	g.POST("/coupons/:id/void", h.VoidCoupon)
	g.GET("/settings", h.GetSettings)
	g.PUT("/settings", h.UpdateSettings)
	return r, client
}

func TestReferralAdminSettings_PartialUpdate(t *testing.T) {
	repo := &distSettingRepoStub{values: map[string]string{service.SettingKeyReferralCouponValidDays: "45"}}
	r, _ := newReferralAdminRouter(t, repo)

	rec, env := doDistJSON(t, r, http.MethodGet, "/api/v1/admin/referral/settings", "")
	require.Equal(t, http.StatusOK, rec.Code)
	var got map[string]any
	require.NoError(t, json.Unmarshal(env.Data, &got))
	require.Equal(t, map[string]any{"enabled": false, "coupon_face_usd": 5.0, "coupon_valid_days": 45.0, "eligible_days": 30.0,
		"max_coupons_per_order": 3.0, "hkd_per_usd": 7.82, "enabled_since": nil}, got)

	rec, env = doDistJSON(t, r, http.MethodPut, "/api/v1/admin/referral/settings",
		`{"enabled":true,"max_coupons_per_order":2,"enabled_since":"2020-01-01T00:00:00Z"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NoError(t, json.Unmarshal(env.Data, &got))
	require.Equal(t, true, got["enabled"])
	require.Equal(t, 2.0, got["max_coupons_per_order"])
	require.Equal(t, 45.0, got["coupon_valid_days"], "未提交的字段保留原值")
	require.Equal(t, 7.82, got["hkd_per_usd"])
	since, err := time.Parse(time.RFC3339, got["enabled_since"].(string))
	require.NoError(t, err)
	require.WithinDuration(t, time.Now(), since, time.Minute, "enabled_since 由服务端维护，忽略请求值")

	_, env = doDistJSON(t, r, http.MethodGet, "/api/v1/admin/referral/settings", "")
	var again map[string]any
	require.NoError(t, json.Unmarshal(env.Data, &again))
	require.Equal(t, got, again, "保存后可原样读回")
}

func TestReferralAdminSettings_RejectsInvalid(t *testing.T) {
	repo := &distSettingRepoStub{values: map[string]string{}}
	r, _ := newReferralAdminRouter(t, repo)
	for _, body := range []string{
		`{"max_coupons_per_order":0}`,
		`{"max_coupons_per_order":11}`,
		`{"coupon_face_usd":0}`,
		`{"hkd_per_usd":-1}`,
		`{"eligible_days":400}`,
		`{"coupon_valid_days":0}`,
	} {
		rec, env := doDistJSON(t, r, http.MethodPut, "/api/v1/admin/referral/settings", body)
		require.Equal(t, http.StatusBadRequest, rec.Code, body)
		require.Equal(t, "REFERRAL_SETTINGS_INVALID", env.Reason, body)
	}
	rec, _ := doDistJSON(t, r, http.MethodPut, "/api/v1/admin/referral/settings", `{"max_coupons_per_order":"x"}`)
	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.Empty(t, repo.values, "非法请求不得写入")
}

func TestReferralAdminVoid(t *testing.T) {
	r, client := newReferralAdminRouter(t, &distSettingRepoStub{values: map[string]string{}})
	ctx := context.Background()
	now := time.Now()
	pending := client.ReferralReward.Create().SetInviterID(1).SetInviteeID(2).SetOrderID(10).SetOrderCompletedAt(now).
		SetEligibleAt(now).SetStatus(service.ReferralRewardStatusPending).SaveX(ctx)
	issued := client.ReferralReward.Create().SetInviterID(1).SetInviteeID(3).SetOrderID(11).SetOrderCompletedAt(now).
		SetEligibleAt(now).SetStatus(service.ReferralRewardStatusIssued).SaveX(ctx)
	avail := client.SubscriptionCoupon.Create().SetUserID(1).SetFaceUsd(5).SetExpiresAt(now.Add(time.Hour)).SaveX(ctx)
	used := client.SubscriptionCoupon.Create().SetUserID(1).SetFaceUsd(5).SetStatus(service.SubscriptionCouponStatusUsed).
		SetExpiresAt(now.Add(time.Hour)).SaveX(ctx)

	for _, kind := range []string{"rewards", "coupons"} {
		for _, body := range []string{`{}`, `{"reason":"   "}`} {
			rec, _ := doDistJSON(t, r, http.MethodPost, fmt.Sprintf("/api/v1/admin/referral/%s/%d/void", kind, 1), body)
			require.Equal(t, http.StatusBadRequest, rec.Code, kind+body)
		}
		rec, _ := doDistJSON(t, r, http.MethodPost, "/api/v1/admin/referral/"+kind+"/abc/void", `{"reason":"x"}`)
		require.Equal(t, http.StatusBadRequest, rec.Code)
	}
	require.Equal(t, service.ReferralRewardStatusPending, client.ReferralReward.GetX(ctx, pending.ID).Status, "缺原因不得作废")

	rec, env := doDistJSON(t, r, http.MethodPost, fmt.Sprintf("/api/v1/admin/referral/rewards/%d/void", pending.ID), `{"reason":"fraud"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := client.ReferralReward.GetX(ctx, pending.ID)
	require.Equal(t, service.ReferralRewardStatusVoid, got.Status)
	require.Equal(t, "fraud", got.VoidReason)
	var data map[string]any
	require.NoError(t, json.Unmarshal(env.Data, &data))
	require.Equal(t, "void", data["status"])

	rec, env = doDistJSON(t, r, http.MethodPost, fmt.Sprintf("/api/v1/admin/referral/rewards/%d/void", issued.ID), `{"reason":"x"}`)
	require.Equal(t, http.StatusConflict, rec.Code)
	require.Equal(t, "REFERRAL_REWARD_NOT_VOIDABLE", env.Reason)
	rec, env = doDistJSON(t, r, http.MethodPost, "/api/v1/admin/referral/rewards/9999/void", `{"reason":"x"}`)
	require.Equal(t, http.StatusNotFound, rec.Code)
	require.Equal(t, "REFERRAL_REWARD_NOT_FOUND", env.Reason)

	rec, _ = doDistJSON(t, r, http.MethodPost, fmt.Sprintf("/api/v1/admin/referral/coupons/%d/void", avail.ID), `{"reason":"abuse"}`)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, service.SubscriptionCouponStatusVoid, client.SubscriptionCoupon.GetX(ctx, avail.ID).Status)
	rec, env = doDistJSON(t, r, http.MethodPost, fmt.Sprintf("/api/v1/admin/referral/coupons/%d/void", used.ID), `{"reason":"x"}`)
	require.Equal(t, http.StatusConflict, rec.Code)
	require.Equal(t, "SUBSCRIPTION_COUPON_NOT_VOIDABLE", env.Reason)
}

func TestReferralAdminLists(t *testing.T) {
	r, client := newReferralAdminRouter(t, &distSettingRepoStub{values: map[string]string{}})
	ctx := context.Background()
	alice := client.User.Create().SetEmail("alice@corp.com").SetPasswordHash("x").SaveX(ctx)
	bob := client.User.Create().SetEmail("bob@corp.com").SetPasswordHash("x").SaveX(ctx)
	now := time.Now()
	client.ReferralReward.Create().SetInviterID(alice.ID).SetInviteeID(bob.ID).SetOrderID(77).SetOrderCompletedAt(now).
		SetEligibleAt(now).SaveX(ctx)
	client.SubscriptionCoupon.Create().SetUserID(bob.ID).SetFaceUsd(5).SetExpiresAt(now.Add(time.Hour)).SaveX(ctx)

	rec, env := doDistJSON(t, r, http.MethodGet, "/api/v1/admin/referral/rewards?inviter_email=alice&status=pending", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var page struct {
		Items []map[string]any `json:"items"`
		Total int              `json:"total"`
	}
	require.NoError(t, json.Unmarshal(env.Data, &page))
	require.Equal(t, 1, page.Total)
	require.Equal(t, "alice@corp.com", page.Items[0]["inviter_email"])
	require.Equal(t, "bob@corp.com", page.Items[0]["invitee_email"], "后台显示完整邮箱")
	require.Equal(t, 77.0, page.Items[0]["order_id"])

	rec, env = doDistJSON(t, r, http.MethodGet, "/api/v1/admin/referral/coupons?user_email=bob&status=available", "")
	require.Equal(t, http.StatusOK, rec.Code)
	require.NoError(t, json.Unmarshal(env.Data, &page))
	require.Equal(t, 1, page.Total)
	require.Equal(t, "bob@corp.com", page.Items[0]["user_email"])

	rec, env = doDistJSON(t, r, http.MethodGet, "/api/v1/admin/referral/coupons?status=bogus", "")
	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.Equal(t, "REFERRAL_STATUS_INVALID", env.Reason)
}
