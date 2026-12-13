//go:build unit

package service

import (
	"context"
	"encoding/json"
	"strconv"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/stretchr/testify/require"
)

// ListInvitees 测试实现：按 inviter 映射返回被邀请人 ID（邮箱/注册时间由服务从 users 表读取）。
func (f *fakeAffiliateRepo) ListInvitees(_ context.Context, inviterID int64, _ int) ([]AffiliateInvitee, error) {
	var out []AffiliateInvitee
	for uid, inv := range f.inviter {
		if inv == inviterID {
			out = append(out, AffiliateInvitee{UserID: uid})
		}
	}
	return out, nil
}

func (f *refFixture) reward(inviter, invitee *dbent.User, orderID int64, status string, couponID *int64) *dbent.ReferralReward {
	f.aff.inviter[invitee.ID] = inviter.ID
	return f.c.ReferralReward.Create().SetInviterID(inviter.ID).SetInviteeID(invitee.ID).SetOrderID(orderID).
		SetOrderCompletedAt(f.now).SetEligibleAt(f.now.Add(30 * 24 * time.Hour)).SetStatus(status).
		SetNillableCouponID(couponID).SaveX(f.ctx)
}

func TestReferralOverview_IneligibleReasons(t *testing.T) {
	f := newRefFixture(t)
	fresh := f.newUser()
	ov, err := f.rs.Overview(f.ctx, fresh.ID)
	require.NoError(t, err)
	require.True(t, ov.Enabled)
	require.False(t, ov.Eligible)
	require.Equal(t, ReferralIneligibleNotSubscribed, ov.IneligibleReason)
	require.Empty(t, ov.AffCode)
	require.Empty(t, ov.InviteLinkPath)

	dist := f.newUser()
	f.order(dist, 1, OrderStatusCompleted, f.now.Add(-time.Hour))
	f.c.Distributor.Create().SetID(dist.ID).SaveX(f.ctx)
	ov, err = f.rs.Overview(f.ctx, dist.ID)
	require.NoError(t, err)
	require.False(t, ov.Eligible)
	require.Equal(t, ReferralIneligibleDistributor, ov.IneligibleReason)
	require.Empty(t, ov.AffCode)

	f.setting.values[SettingKeyReferralEnabled] = "false"
	ov, err = f.rs.Overview(f.ctx, dist.ID)
	require.NoError(t, err)
	require.False(t, ov.Enabled)
	require.Equal(t, ReferralIneligibleDisabled, ov.IneligibleReason)
}

func TestReferralOverview_EligibleCounts(t *testing.T) {
	f := newRefFixture(t)
	f.setting.values[SettingKeyReferralCouponFaceUSD] = "6"
	f.setting.values[SettingKeyReferralMaxCouponsPerOrder] = "2"
	inviter, _ := f.pair()
	a, b, c := f.newUser(), f.newUser(), f.newUser()
	coupon := f.coupon(inviter, SubscriptionCouponStatusAvailable, f.now.Add(24*time.Hour))
	f.coupon(inviter, SubscriptionCouponStatusAvailable, f.now.Add(-time.Second)) // 已过期未清扫：不计入可用
	f.coupon(inviter, SubscriptionCouponStatusUsed, f.now.Add(24*time.Hour))
	f.reward(inviter, a, 101, ReferralRewardStatusPending, nil)
	f.reward(inviter, b, 102, ReferralRewardStatusIssued, &coupon.ID)
	f.reward(inviter, c, 103, ReferralRewardStatusVoid, nil)

	ov, err := f.rs.Overview(f.ctx, inviter.ID)
	require.NoError(t, err)
	require.True(t, ov.Eligible)
	require.Equal(t, "", ov.IneligibleReason)
	require.Equal(t, "CODE"+strconv.FormatInt(inviter.ID, 10), ov.AffCode)
	require.Equal(t, "/register?aff=CODE"+strconv.FormatInt(inviter.ID, 10), ov.InviteLinkPath)
	require.Equal(t, 4, ov.InvitedCount) // pair 的被邀请人 + a/b/c
	require.Equal(t, 1, ov.RewardsPending)
	require.Equal(t, 1, ov.RewardsIssued)
	require.Equal(t, 1, ov.CouponsAvailable)
	require.Equal(t, 6.0, ov.CouponFaceUSD)
	require.Equal(t, 60, ov.CouponValidDays)
	require.Equal(t, 30, ov.EligibleDays)
	require.Equal(t, 2, ov.MaxCouponsPerOrder)
}

func TestReferralListInvitees_ForbiddenUnlessEligible(t *testing.T) {
	f := newRefFixture(t)
	fresh := f.newUser()
	_, _, err := f.rs.ListInvitees(f.ctx, fresh.ID, 1, 20)
	requireAppErrReason(t, err, "REFERRAL_FORBIDDEN")

	dist := f.newUser()
	f.order(dist, 1, OrderStatusCompleted, f.now.Add(-time.Hour))
	f.c.Distributor.Create().SetID(dist.ID).SaveX(f.ctx)
	_, _, err = f.rs.ListInvitees(f.ctx, dist.ID, 1, 20)
	requireAppErrReason(t, err, "REFERRAL_FORBIDDEN")

	inviter, _ := f.pair()
	f.setting.values[SettingKeyReferralEnabled] = "false"
	_, _, err = f.rs.ListInvitees(f.ctx, inviter.ID, 1, 20)
	requireAppErrReason(t, err, "REFERRAL_FORBIDDEN")
}

func TestReferralListInvitees_MaskedStatusesAndPagination(t *testing.T) {
	f := newRefFixture(t)
	inviter := f.newUser()
	f.order(inviter, 1, OrderStatusCompleted, f.now.Add(-48*time.Hour))
	none, pending, issued, void := f.user("nora@alpha.com"), f.user("paul@beta.com"), f.user("iris@gamma.com"), f.user("victor@delta.com")
	f.aff.inviter[none.ID] = inviter.ID
	f.reward(inviter, pending, 201, ReferralRewardStatusPending, nil)
	coupon := f.coupon(inviter, SubscriptionCouponStatusAvailable, f.now.Add(24*time.Hour))
	f.reward(inviter, issued, 202, ReferralRewardStatusIssued, &coupon.ID)
	f.reward(inviter, void, 203, ReferralRewardStatusVoid, nil)
	stranger := f.newUser() // 他人的被邀请人不出现
	other := f.newUser()
	f.aff.inviter[stranger.ID] = other.ID

	items, total, err := f.rs.ListInvitees(f.ctx, inviter.ID, 1, 20)
	require.NoError(t, err)
	require.Equal(t, 4, total)
	require.Len(t, items, 4)
	byEmail := map[string]ReferralInviteeView{}
	for _, it := range items {
		byEmail[it.Email] = it
	}
	require.Len(t, byEmail, 4, "脱敏邮箱应互不相同（测试数据）")
	for _, u := range []*dbent.User{none, pending, issued, void} {
		_, ok := byEmail[maskEmail(u.Email)]
		require.True(t, ok, "邮箱须脱敏: %s", u.Email)
		require.NotContains(t, byEmail, u.Email)
	}
	require.Equal(t, "none", byEmail[maskEmail(none.Email)].RewardStatus)
	require.Nil(t, byEmail[maskEmail(none.Email)].EligibleAt)
	p := byEmail[maskEmail(pending.Email)]
	require.Equal(t, ReferralRewardStatusPending, p.RewardStatus)
	require.NotNil(t, p.EligibleAt)
	require.Nil(t, p.IssuedAt)
	is := byEmail[maskEmail(issued.Email)]
	require.Equal(t, ReferralRewardStatusIssued, is.RewardStatus)
	require.NotNil(t, is.IssuedAt)
	require.Equal(t, coupon.CreatedAt.Unix(), is.IssuedAt.Unix())
	require.Equal(t, ReferralRewardStatusVoid, byEmail[maskEmail(void.Email)].RewardStatus)
	require.False(t, byEmail[maskEmail(void.Email)].RegisteredAt.IsZero())

	raw, err := json.Marshal(items)
	require.NoError(t, err)
	for _, k := range []string{"user_id", "invitee_id", "order_id", "inviter_id", "coupon_id", `"id"`} {
		require.NotContains(t, string(raw), k, "不得返回内部 id")
	}

	page2, total, err := f.rs.ListInvitees(f.ctx, inviter.ID, 2, 3)
	require.NoError(t, err)
	require.Equal(t, 4, total)
	require.Len(t, page2, 1)
}

func TestReferralListUserCoupons(t *testing.T) {
	f := newRefFixture(t)
	u, other := f.newUser(), f.newUser()
	avail := f.coupon(u, SubscriptionCouponStatusAvailable, f.now.Add(24*time.Hour))
	stale := f.coupon(u, SubscriptionCouponStatusAvailable, f.now.Add(-time.Minute))
	used := f.coupon(u, SubscriptionCouponStatusUsed, f.now.Add(24*time.Hour))
	f.c.SubscriptionCoupon.UpdateOne(used).SetUsedAt(f.now).SetDiscountAmount(39.1).SetDiscountCurrency("HKD").ExecX(f.ctx)
	f.coupon(other, SubscriptionCouponStatusAvailable, f.now.Add(24*time.Hour))

	items, total, err := f.rs.ListUserCoupons(f.ctx, u.ID, "", 1, 20)
	require.NoError(t, err)
	require.Equal(t, 3, total)
	byID := map[int64]ReferralCouponView{}
	for _, it := range items {
		byID[it.ID] = it
	}
	require.Equal(t, SubscriptionCouponStatusAvailable, byID[avail.ID].Status)
	require.Equal(t, SubscriptionCouponStatusExpired, byID[stale.ID].Status, "已过期未清扫的可用券显示为 expired")
	require.Equal(t, SubscriptionCouponStatusUsed, byID[used.ID].Status)
	require.Equal(t, 39.1, *byID[used.ID].DiscountAmount)
	require.Equal(t, "HKD", *byID[used.ID].DiscountCurrency)
	require.NotNil(t, byID[used.ID].UsedAt)

	items, total, err = f.rs.ListUserCoupons(f.ctx, u.ID, SubscriptionCouponStatusAvailable, 1, 20)
	require.NoError(t, err)
	require.Equal(t, 1, total)
	require.Equal(t, avail.ID, items[0].ID)
	items, total, err = f.rs.ListUserCoupons(f.ctx, u.ID, SubscriptionCouponStatusExpired, 1, 20)
	require.NoError(t, err)
	require.Equal(t, 1, total)
	require.Equal(t, stale.ID, items[0].ID)

	_, _, err = f.rs.ListUserCoupons(f.ctx, u.ID, "bogus", 1, 20)
	requireAppErrReason(t, err, "REFERRAL_STATUS_INVALID")
}

func TestReferralListAvailableCoupons(t *testing.T) {
	f := newRefFixture(t)
	u, other := f.newUser(), f.newUser()
	late := f.coupon(u, SubscriptionCouponStatusAvailable, f.now.Add(48*time.Hour))
	early := f.coupon(u, SubscriptionCouponStatusAvailable, f.now.Add(24*time.Hour))
	f.coupon(u, SubscriptionCouponStatusAvailable, f.now) // 恰好到期：不可用
	f.coupon(u, SubscriptionCouponStatusReserved, f.now.Add(24*time.Hour))
	f.coupon(other, SubscriptionCouponStatusAvailable, f.now.Add(24*time.Hour))

	v, err := f.rs.ListAvailableCoupons(f.ctx, u.ID)
	require.NoError(t, err)
	require.Equal(t, 3, v.MaxCouponsPerOrder)
	require.Len(t, v.Items, 2)
	require.Equal(t, early.ID, v.Items[0].ID)
	require.Equal(t, late.ID, v.Items[1].ID)
	require.Equal(t, 5.0, v.Items[0].FaceUSD)

	empty, err := f.rs.ListAvailableCoupons(f.ctx, other.ID+100)
	require.NoError(t, err)
	require.NotNil(t, empty.Items)
	require.Empty(t, empty.Items)
}

func TestReferralAdminListRewardsAndCoupons(t *testing.T) {
	f := newRefFixture(t)
	alice := f.user("alice@corp.com")
	bob := f.user("bob@corp.com")
	x, y := f.newUser(), f.newUser()
	r1 := f.reward(alice, x, 301, ReferralRewardStatusPending, nil)
	f.reward(bob, y, 302, ReferralRewardStatusVoid, nil)

	items, total, err := f.rs.AdminListRewards(f.ctx, ReferralRewardFilter{InviterEmail: "ALICE"}, 1, 20)
	require.NoError(t, err)
	require.Equal(t, 1, total)
	require.Equal(t, r1.ID, items[0].ID)
	require.Equal(t, "alice@corp.com", items[0].InviterEmail)
	require.Equal(t, x.Email, items[0].InviteeEmail, "后台不脱敏")
	require.Equal(t, int64(301), items[0].OrderID)
	require.Equal(t, x.ID, items[0].InviteeID)

	_, total, err = f.rs.AdminListRewards(f.ctx, ReferralRewardFilter{Status: ReferralRewardStatusVoid}, 1, 20)
	require.NoError(t, err)
	require.Equal(t, 1, total)
	_, total, err = f.rs.AdminListRewards(f.ctx, ReferralRewardFilter{InviterEmail: "nobody"}, 1, 20)
	require.NoError(t, err)
	require.Equal(t, 0, total)
	_, _, err = f.rs.AdminListRewards(f.ctx, ReferralRewardFilter{Status: "bogus"}, 1, 20)
	requireAppErrReason(t, err, "REFERRAL_STATUS_INVALID")

	ca := f.coupon(alice, SubscriptionCouponStatusAvailable, f.now.Add(24*time.Hour))
	f.coupon(bob, SubscriptionCouponStatusUsed, f.now.Add(24*time.Hour))
	cs, total, err := f.rs.AdminListCoupons(f.ctx, SubscriptionCouponFilter{UserEmail: "alice"}, 1, 20)
	require.NoError(t, err)
	require.Equal(t, 1, total)
	require.Equal(t, ca.ID, cs[0].ID)
	require.Equal(t, "alice@corp.com", cs[0].UserEmail)
	_, total, err = f.rs.AdminListCoupons(f.ctx, SubscriptionCouponFilter{Status: SubscriptionCouponStatusUsed}, 1, 20)
	require.NoError(t, err)
	require.Equal(t, 1, total)
}

// 邮箱筛选以子查询实现：多人命中、组合状态筛选、软删除用户不计入（与原 User.Query 语义一致）。
func TestReferralAdminEmailFilterSubquery(t *testing.T) {
	f := newRefFixture(t)
	alice, bob := f.user("alice@corp.com"), f.user("bob@corp.com")
	gone := f.user("gone@corp.com")
	other := f.user("eve@else.org")
	x := f.newUser()
	f.reward(alice, x, 401, ReferralRewardStatusPending, nil)
	f.reward(bob, f.newUser(), 402, ReferralRewardStatusVoid, nil)
	f.reward(gone, f.newUser(), 403, ReferralRewardStatusPending, nil)
	f.reward(other, f.newUser(), 404, ReferralRewardStatusPending, nil)
	for _, u := range []*dbent.User{alice, bob, gone, other} {
		f.coupon(u, SubscriptionCouponStatusAvailable, f.now.Add(24*time.Hour))
	}
	require.NoError(t, f.c.User.DeleteOneID(gone.ID).Exec(f.ctx))

	_, total, err := f.rs.AdminListRewards(f.ctx, ReferralRewardFilter{InviterEmail: "CORP.com"}, 1, 20)
	require.NoError(t, err)
	require.Equal(t, 2, total)
	_, total, err = f.rs.AdminListRewards(f.ctx, ReferralRewardFilter{InviterEmail: "corp", Status: ReferralRewardStatusVoid}, 1, 20)
	require.NoError(t, err)
	require.Equal(t, 1, total)

	cs, total, err := f.rs.AdminListCoupons(f.ctx, SubscriptionCouponFilter{UserEmail: "@corp"}, 1, 20)
	require.NoError(t, err)
	require.Equal(t, 2, total)
	for _, c := range cs {
		require.Contains(t, []int64{alice.ID, bob.ID}, c.UserID)
	}
	_, total, err = f.rs.AdminListCoupons(f.ctx, SubscriptionCouponFilter{UserEmail: "nobody"}, 1, 20)
	require.NoError(t, err)
	require.Zero(t, total)
}

func TestReferralSaveSettings_RecordsEnabledSince(t *testing.T) {
	f := newRefFixture(t)
	f.setting.values[SettingKeyReferralEnabled] = "false"
	st, err := f.rs.GetSettings(f.ctx)
	require.NoError(t, err)
	st.Enabled = true
	st.MaxCouponsPerOrder = 2
	require.NoError(t, f.rs.SaveSettings(f.ctx, st))
	got, err := f.rs.GetSettings(f.ctx)
	require.NoError(t, err)
	require.True(t, got.Enabled)
	require.Equal(t, 2, got.MaxCouponsPerOrder)
	require.Equal(t, f.now.Unix(), got.EnabledSince.Unix())

	st.MaxCouponsPerOrder = 11
	requireAppErrReason(t, f.rs.SaveSettings(f.ctx, st), "REFERRAL_SETTINGS_INVALID")
}
