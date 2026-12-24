//go:build unit

package service

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/stretchr/testify/require"
)

type refFixture struct {
	*distFixture
	rs     *ReferralService
	emails int
}

func newRefFixture(t *testing.T) *refFixture {
	f := newDistFixture(t)
	f.setting.values[SettingKeyReferralEnabled] = "true"
	rs := NewReferralService(f.c, f.setting, f.aff)
	rs.now = func() time.Time { return f.now }
	return &refFixture{distFixture: f, rs: rs}
}

func (f *refFixture) newUser() *dbent.User {
	f.emails++
	return f.user(fmt.Sprintf("u%d@x.com", f.emails))
}

// pair 返回一个已有付款订阅单的老用户（邀请人）和一个已绑定到他的新用户。
func (f *refFixture) pair() (inviter, invitee *dbent.User) {
	return f.pairPaidAt(f.now.Add(-48 * time.Hour))
}

// pairPaidAt 同 pair，邀请人的付款订阅单完成于 paidAt。
func (f *refFixture) pairPaidAt(paidAt time.Time) (inviter, invitee *dbent.User) {
	inviter, invitee = f.newUser(), f.newUser()
	f.order(inviter, 1, OrderStatusCompleted, paidAt)
	f.aff.inviter[invitee.ID] = inviter.ID
	return
}

func (f *refFixture) record(o *dbent.PaymentOrder) *dbent.ReferralReward {
	r, err := f.rs.RecordRewardForOrder(f.ctx, o.ID)
	require.NoError(f.t, err)
	return r
}

// ---- 资格 ----

func TestReferralIsEligibleInviter(t *testing.T) {
	f := newRefFixture(t)
	noOrder, paid, dist, suspended, unpaid := f.newUser(), f.newUser(), f.newUser(), f.newUser(), f.newUser()
	for _, u := range []*dbent.User{paid, dist, suspended} {
		f.order(u, 1, OrderStatusCompleted, f.now.Add(-time.Hour))
	}
	_, err := f.c.PaymentOrder.Create().SetUserID(unpaid.ID).SetUserEmail(unpaid.Email).SetUserName("n").
		SetAmount(350).SetPayAmount(350).SetRechargeCode("RCU").SetPaymentType("stripe").SetPaymentTradeNo("TU").
		SetExpiresAt(f.now).SetClientIP("127.0.0.1").SetSrcHost("goreach.es").SetOrderType("subscription").
		SetPlanID(1).SetStatus(OrderStatusPending).Save(f.ctx)
	require.NoError(t, err)
	_, err = f.certify(dist.ID, 1, DistributorInput{})
	require.NoError(t, err)
	_, err = f.certify(suspended.ID, 1, DistributorInput{Status: DistributorStatusSuspended})
	require.NoError(t, err)

	check := func(u *dbent.User) bool {
		ok, err := f.rs.IsEligibleInviter(f.ctx, u.ID)
		require.NoError(t, err)
		return ok
	}
	require.True(t, check(paid))
	require.False(t, check(noOrder), "没有订阅过")
	require.False(t, check(unpaid), "只有未付款订阅单")
	require.False(t, check(dist), "生效分销商走分销")
	require.False(t, check(suspended), "停用的分销商也不能转为普通邀请人")

	refunded := f.newUser()
	f.order(refunded, 1, OrderStatusRefunded, f.now.Add(-time.Hour))
	require.False(t, check(refunded), "唯一订阅单已全额退款不算订阅过")
	partial := f.newUser()
	f.order(partial, 1, OrderStatusPartiallyRefunded, f.now.Add(-time.Hour))
	require.True(t, check(partial), "部分退款仍算订阅过")

	f.setting.values[SettingKeyReferralEnabled] = "false"
	require.False(t, check(paid), "开关关闭")
}

func TestRecordReward_InviterOnlyRefundedOrderDoesNotQualify(t *testing.T) {
	f := newRefFixture(t)
	inviter, invitee := f.newUser(), f.newUser()
	f.order(inviter, 1, OrderStatusRefunded, f.now.Add(-48*time.Hour))
	f.aff.inviter[invitee.ID] = inviter.ID
	require.Nil(t, f.record(f.order(invitee, 1, OrderStatusCompleted, f.now)))
}

func TestRecordReward_InviteeEarlierRefundedOrderMeansNotFirst(t *testing.T) {
	f := newRefFixture(t)
	_, invitee := f.pair()
	f.order(invitee, 1, OrderStatusRefunded, f.now.Add(-time.Hour))
	require.Nil(t, f.record(f.order(invitee, 1, OrderStatusCompleted, f.now)), "此前付过款的订阅单即使已退款，本单也不是首单")
}

// ---- 记奖励 ----

func TestRecordReward_FirstOrderCreatesPendingAndIsIdempotent(t *testing.T) {
	f := newRefFixture(t)
	inviter, invitee := f.pair()
	o := f.order(invitee, 1, OrderStatusCompleted, f.now)
	r := f.record(o)
	require.NotNil(t, r)
	require.Equal(t, inviter.ID, r.InviterID)
	require.Equal(t, invitee.ID, r.InviteeID)
	require.Equal(t, o.ID, r.OrderID)
	require.Equal(t, ReferralRewardStatusPending, r.Status)
	require.Equal(t, f.now.Unix(), r.OrderCompletedAt.Unix())
	require.Equal(t, f.now.AddDate(0, 0, 30).Unix(), r.EligibleAt.Unix())
	require.Nil(t, r.CouponID)

	again := f.record(o)
	require.Equal(t, r.ID, again.ID)
	require.Equal(t, 1, f.c.ReferralReward.Query().CountX(f.ctx))
}

func TestRecordReward_RenewalDoesNotReward(t *testing.T) {
	f := newRefFixture(t)
	_, invitee := f.pair()
	first := f.order(invitee, 1, OrderStatusCompleted, f.now)
	renewal := f.order(invitee, 1, OrderStatusCompleted, f.now.Add(time.Hour))
	require.Nil(t, f.record(renewal), "续费不奖励")
	require.NotNil(t, f.record(first))
	require.Equal(t, 1, f.c.ReferralReward.Query().CountX(f.ctx))
}

func TestRecordReward_UsesConfiguredEligibleDays(t *testing.T) {
	f := newRefFixture(t)
	f.setting.values[SettingKeyReferralEligibleDays] = "7"
	_, invitee := f.pair()
	r := f.record(f.order(invitee, 1, OrderStatusCompleted, f.now))
	require.Equal(t, f.now.AddDate(0, 0, 7).Unix(), r.EligibleAt.Unix())
}

func TestRecordReward_SkipsDistributorInviter(t *testing.T) {
	f := newRefFixture(t)
	inviter, invitee := f.pair()
	_, err := f.certify(inviter.ID, 1, DistributorInput{})
	require.NoError(t, err)
	require.Nil(t, f.record(f.order(invitee, 1, OrderStatusCompleted, f.now)))
}

func TestRecordReward_SkipsIneligibleInviter(t *testing.T) {
	f := newRefFixture(t)
	// 邀请人从未付款订阅
	inviter, invitee := f.newUser(), f.newUser()
	f.aff.inviter[invitee.ID] = inviter.ID
	require.Nil(t, f.record(f.order(invitee, 1, OrderStatusCompleted, f.now)))

	// 邀请人的首个付款订阅晚于被邀请人订单完成
	inviter2, invitee2 := f.newUser(), f.newUser()
	f.aff.inviter[invitee2.ID] = inviter2.ID
	o := f.order(invitee2, 1, OrderStatusCompleted, f.now)
	f.order(inviter2, 1, OrderStatusCompleted, f.now.Add(time.Hour))
	require.Nil(t, f.record(o), "邀请人须在本单完成前已付款订阅")

	// 没有邀请人
	solo := f.newUser()
	require.Nil(t, f.record(f.order(solo, 1, OrderStatusCompleted, f.now)))
	require.Zero(t, f.c.ReferralReward.Query().CountX(f.ctx))
}

func TestRecordReward_SkipsZeroPayNonSubscriptionAndIncomplete(t *testing.T) {
	f := newRefFixture(t)
	_, b1 := f.pair()
	o := f.order(b1, 1, OrderStatusCompleted, f.now)
	f.c.PaymentOrder.UpdateOneID(o.ID).SetPayAmount(0).ExecX(f.ctx)
	require.Nil(t, f.record(o), "pay_amount<=0")

	_, b2 := f.pair()
	o = f.order(b2, 1, OrderStatusCompleted, f.now)
	f.c.PaymentOrder.UpdateOneID(o.ID).SetOrderType("balance").ExecX(f.ctx)
	require.Nil(t, f.record(o), "非订阅单")

	_, b3 := f.pair()
	o = f.order(b3, 1, OrderStatusCompleted, f.now)
	f.c.PaymentOrder.UpdateOneID(o.ID).ClearCompletedAt().SetStatus(OrderStatusPaid).ExecX(f.ctx)
	require.Nil(t, f.record(o), "未完成")

	_, b4 := f.pair()
	require.Nil(t, f.record(f.order(b4, 1, OrderStatusRefunded, f.now)), "已退款")
	require.Zero(t, f.c.ReferralReward.Query().CountX(f.ctx))
}

func TestRecordReward_DisabledOrBeforeEnabledSince(t *testing.T) {
	f := newRefFixture(t)
	_, b1 := f.pair()
	o1 := f.order(b1, 1, OrderStatusCompleted, f.now.Add(-2*time.Hour))
	f.setting.values[SettingKeyReferralEnabledSince] = f.now.Add(-time.Hour).UTC().Format(time.RFC3339)
	require.Nil(t, f.record(o1), "开关开启前完成的订单不追溯")

	_, b2 := f.pair()
	o2 := f.order(b2, 1, OrderStatusCompleted, f.now)
	f.setting.values[SettingKeyReferralEnabled] = "false"
	require.Nil(t, f.record(o2), "开关关闭不记新奖励")
	f.setting.values[SettingKeyReferralEnabled] = "true"
	require.NotNil(t, f.record(o2))
}

func TestRecordReward_ConflictWithOtherOrderReturnsNil(t *testing.T) {
	f := newRefFixture(t)
	inviter, invitee := f.pair()
	o := f.order(invitee, 1, OrderStatusCompleted, f.now)
	other := f.order(f.newUser(), 1, OrderStatusCompleted, f.now)
	f.c.ReferralReward.Create().SetInviterID(inviter.ID).SetInviteeID(invitee.ID).SetOrderID(other.ID).
		SetOrderCompletedAt(f.now).SetEligibleAt(f.now).SaveX(f.ctx)
	r, err := f.rs.RecordRewardForOrder(f.ctx, o.ID)
	require.NoError(t, err)
	require.Nil(t, r)
}

func TestPaymentService_ReferralHook(t *testing.T) {
	require.NotPanics(t, func() { (&PaymentService{}).recordReferralReward(context.Background(), 1) })
	f := newRefFixture(t)
	_, invitee := f.pair()
	o := f.order(invitee, 1, OrderStatusCompleted, f.now)
	ps := &PaymentService{}
	ps.SetReferralService(f.rs)
	ps.recordReferralReward(f.ctx, o.ID)
	require.Equal(t, 1, f.c.ReferralReward.Query().CountX(f.ctx))
	ps.recordReferralReward(f.ctx, 987654) // 订单不存在：只记日志
}

// ---- 发券 / 作废 / 到期 ----

func (f *refFixture) pendingReward() (*dbent.ReferralReward, *dbent.PaymentOrder) {
	_, invitee := f.pair()
	o := f.order(invitee, 1, OrderStatusCompleted, f.now)
	r := f.record(o)
	require.NotNil(f.t, r)
	return r, o
}

func (f *refFixture) reload(r *dbent.ReferralReward) *dbent.ReferralReward {
	return f.c.ReferralReward.GetX(f.ctx, r.ID)
}

func TestIssueDueRewards_IssuesAtBoundaryWithCoupon(t *testing.T) {
	f := newRefFixture(t)
	f.setting.values[SettingKeyReferralCouponFaceUSD] = "8"
	f.setting.values[SettingKeyReferralCouponValidDays] = "10"
	r, _ := f.pendingReward()

	before := r.EligibleAt.Add(-time.Second)
	res, err := f.rs.IssueDueRewards(f.ctx, before)
	require.NoError(t, err)
	require.Zero(t, res.Issued)
	require.Equal(t, ReferralRewardStatusPending, f.reload(r).Status, "未满期")

	at := r.EligibleAt
	res, err = f.rs.IssueDueRewards(f.ctx, at)
	require.NoError(t, err)
	require.Equal(t, 1, res.Issued)
	got := f.reload(r)
	require.Equal(t, ReferralRewardStatusIssued, got.Status)
	require.NotNil(t, got.CouponID)
	c := f.c.SubscriptionCoupon.GetX(f.ctx, *got.CouponID)
	require.Equal(t, r.InviterID, c.UserID)
	require.Equal(t, 8.0, c.FaceUsd)
	require.Equal(t, SubscriptionCouponStatusAvailable, c.Status)
	require.Equal(t, SubscriptionCouponSourceReferral, c.Source)
	require.NotNil(t, c.SourceRefID)
	require.Equal(t, r.ID, *c.SourceRefID)
	require.Equal(t, at.AddDate(0, 0, 10).Unix(), c.ExpiresAt.Unix(), "有效期自发券时起算")

	res, err = f.rs.IssueDueRewards(f.ctx, at.Add(time.Hour)) // 幂等
	require.NoError(t, err)
	require.Zero(t, res.Issued)
	require.Equal(t, 1, f.c.SubscriptionCoupon.Query().CountX(f.ctx))
}

func TestIssueDueRewards_RefundStatuses(t *testing.T) {
	f := newRefFixture(t)
	cases := map[string]string{
		OrderStatusRefunded:          ReferralRewardStatusVoid,
		OrderStatusPartiallyRefunded: ReferralRewardStatusVoid,
		OrderStatusRefundRequested:   ReferralRewardStatusPending,
		OrderStatusRefunding:         ReferralRewardStatusPending,
		OrderStatusRefundPending:     ReferralRewardStatusPending,
		OrderStatusRefundFailed:      ReferralRewardStatusIssued,  // 退款失败，订单成立
		OrderStatusFailed:            ReferralRewardStatusPending, // 异常状态：不发不作废
	}
	rewards := map[string]*dbent.ReferralReward{}
	for st := range cases {
		r, o := f.pendingReward()
		f.c.PaymentOrder.UpdateOneID(o.ID).SetStatus(st).ExecX(f.ctx)
		rewards[st] = r
	}
	res, err := f.rs.IssueDueRewards(f.ctx, f.now.AddDate(0, 0, 31)) // 已满期
	require.NoError(t, err)
	require.Equal(t, 2, res.Voided)
	require.Equal(t, 1, res.Issued)
	for st, want := range cases {
		got := f.reload(rewards[st])
		require.Equal(t, want, got.Status, st)
		if want == ReferralRewardStatusVoid {
			require.Equal(t, "refunded", got.VoidReason)
		}
	}
	require.Equal(t, 1, f.c.SubscriptionCoupon.Query().CountX(f.ctx))

	// 未满期的已退款奖励同样作废
	r, o := f.pendingReward()
	f.c.PaymentOrder.UpdateOneID(o.ID).SetStatus(OrderStatusRefunded).ExecX(f.ctx)
	_, err = f.rs.IssueDueRewards(f.ctx, f.now)
	require.NoError(t, err)
	require.Equal(t, ReferralRewardStatusVoid, f.reload(r).Status)
}

func TestIssueDueRewards_IssuedCouponNotClawedBackOnLaterRefund(t *testing.T) {
	f := newRefFixture(t)
	r, o := f.pendingReward()
	_, err := f.rs.IssueDueRewards(f.ctx, r.EligibleAt)
	require.NoError(t, err)
	f.c.PaymentOrder.UpdateOneID(o.ID).SetStatus(OrderStatusRefunded).ExecX(f.ctx)
	res, err := f.rs.IssueDueRewards(f.ctx, r.EligibleAt.Add(time.Hour))
	require.NoError(t, err)
	require.Zero(t, res.Voided)
	got := f.reload(r)
	require.Equal(t, ReferralRewardStatusIssued, got.Status)
	require.Equal(t, SubscriptionCouponStatusAvailable, f.c.SubscriptionCoupon.GetX(f.ctx, *got.CouponID).Status)
}

func TestIssueDueRewards_AbnormalStatusesWarnOncePerRun(t *testing.T) {
	f := newRefFixture(t)
	r1, o1 := f.pendingReward()
	r2, o2 := f.pendingReward()
	f.c.PaymentOrder.UpdateOneID(o1.ID).SetStatus(OrderStatusCancelled).ExecX(f.ctx)
	f.c.PaymentOrder.UpdateOneID(o2.ID).SetStatus(OrderStatusPaid).ExecX(f.ctx)
	buf := captureSlog(t)
	res, err := f.rs.IssueDueRewards(f.ctx, f.now.AddDate(0, 0, 31))
	require.NoError(t, err)
	require.Zero(t, res.Issued)
	require.Zero(t, res.Voided)
	require.Equal(t, ReferralRewardStatusPending, f.reload(r1).Status)
	require.Equal(t, ReferralRewardStatusPending, f.reload(r2).Status)
	require.Zero(t, f.c.SubscriptionCoupon.Query().CountX(f.ctx))
	require.Equal(t, 1, strings.Count(buf.String(), "unexpected order status"), "每次运行只告警一次")
}

// 扫描后、发券前奖励被并发作废：issueOne 条件更新影响 0 行 → 回滚，不建券，奖励保持 void。
func TestIssueOne_RollsBackWhenRewardNoLongerPending(t *testing.T) {
	f := newRefFixture(t)
	stale, _ := f.pendingReward()
	require.NoError(t, f.rs.VoidReward(f.ctx, stale.ID, "manual"))
	ok, err := f.rs.issueOne(f.ctx, stale, f.rs.LoadSettings(f.ctx), stale.EligibleAt)
	require.NoError(t, err)
	require.False(t, ok)
	require.Zero(t, f.c.SubscriptionCoupon.Query().CountX(f.ctx), "事务回滚，不留孤儿券")
	got := f.reload(stale)
	require.Equal(t, ReferralRewardStatusVoid, got.Status)
	require.Nil(t, got.CouponID)
}

func TestIssueDueRewards_SkipsVoidedReward(t *testing.T) {
	f := newRefFixture(t)
	r, _ := f.pendingReward()
	require.NoError(t, f.rs.VoidReward(f.ctx, r.ID, "fraud"))
	res, err := f.rs.IssueDueRewards(f.ctx, r.EligibleAt)
	require.NoError(t, err)
	require.Zero(t, res.Issued)
	require.Zero(t, f.c.SubscriptionCoupon.Query().CountX(f.ctx))
}

func (f *refFixture) coupon(u *dbent.User, status string, expires time.Time) *dbent.SubscriptionCoupon {
	return f.c.SubscriptionCoupon.Create().SetUserID(u.ID).SetFaceUsd(5).SetStatus(status).SetExpiresAt(expires).SaveX(f.ctx)
}

func TestExpireCoupons(t *testing.T) {
	f := newRefFixture(t)
	u := f.newUser()
	due := f.coupon(u, SubscriptionCouponStatusAvailable, f.now)
	past := f.coupon(u, SubscriptionCouponStatusAvailable, f.now.Add(-time.Hour))
	future := f.coupon(u, SubscriptionCouponStatusAvailable, f.now.Add(time.Second))
	reserved := f.coupon(u, SubscriptionCouponStatusReserved, f.now.Add(-time.Hour))
	used := f.coupon(u, SubscriptionCouponStatusUsed, f.now.Add(-time.Hour))

	n, err := f.rs.ExpireCoupons(f.ctx, f.now)
	require.NoError(t, err)
	require.Equal(t, 2, n)
	status := func(c *dbent.SubscriptionCoupon) string { return f.c.SubscriptionCoupon.GetX(f.ctx, c.ID).Status }
	require.Equal(t, SubscriptionCouponStatusExpired, status(due), "到期边界：expires_at == now")
	require.Equal(t, SubscriptionCouponStatusExpired, status(past))
	require.Equal(t, SubscriptionCouponStatusAvailable, status(future))
	require.Equal(t, SubscriptionCouponStatusReserved, status(reserved), "预占中的券由下单流程释放")
	require.Equal(t, SubscriptionCouponStatusUsed, status(used))
}

// ---- 管理员作废 ----

func TestVoidReward(t *testing.T) {
	f := newRefFixture(t)
	r, _ := f.pendingReward()
	require.NoError(t, f.rs.VoidReward(f.ctx, r.ID, "manual"))
	got := f.reload(r)
	require.Equal(t, ReferralRewardStatusVoid, got.Status)
	require.Equal(t, "manual", got.VoidReason)
	require.ErrorIs(t, f.rs.VoidReward(f.ctx, r.ID, "again"), ErrReferralRewardNotVoidable)
	require.ErrorIs(t, f.rs.VoidReward(f.ctx, 424242, "x"), ErrReferralRewardNotFound)

	r2, _ := f.pendingReward()
	_, err := f.rs.IssueDueRewards(f.ctx, r2.EligibleAt)
	require.NoError(t, err)
	require.ErrorIs(t, f.rs.VoidReward(f.ctx, r2.ID, "x"), ErrReferralRewardNotVoidable, "已发券不可作废")
}

func TestVoidCoupon(t *testing.T) {
	f := newRefFixture(t)
	u := f.newUser()
	c := f.coupon(u, SubscriptionCouponStatusAvailable, f.now.Add(time.Hour))
	require.NoError(t, f.rs.VoidCoupon(f.ctx, c.ID, "manual"))
	got := f.c.SubscriptionCoupon.GetX(f.ctx, c.ID)
	require.Equal(t, SubscriptionCouponStatusVoid, got.Status)
	require.Equal(t, "manual", got.VoidReason, "作废原因落库")
	require.ErrorIs(t, f.rs.VoidCoupon(f.ctx, c.ID, "x"), ErrSubscriptionCouponNotVoidable)
	require.Equal(t, "manual", f.c.SubscriptionCoupon.GetX(f.ctx, c.ID).VoidReason, "重复作废不覆盖原因")
	views, _, err := f.rs.AdminListCoupons(f.ctx, SubscriptionCouponFilter{Status: SubscriptionCouponStatusVoid}, 1, 20)
	require.NoError(t, err)
	require.Len(t, views, 1)
	require.Equal(t, "manual", views[0].VoidReason, "后台券列表返回作废原因")
	used := f.coupon(u, SubscriptionCouponStatusUsed, f.now.Add(time.Hour))
	require.ErrorIs(t, f.rs.VoidCoupon(f.ctx, used.ID, "x"), ErrSubscriptionCouponNotVoidable)
	reserved := f.coupon(u, SubscriptionCouponStatusReserved, f.now.Add(time.Hour))
	require.ErrorIs(t, f.rs.VoidCoupon(f.ctx, reserved.ID, "x"), ErrSubscriptionCouponNotVoidable)
	require.ErrorIs(t, f.rs.VoidCoupon(f.ctx, 424242, "x"), ErrSubscriptionCouponNotFound)
}

// ---- 运行时设置：越界值回落默认 ----

func TestReferralService_LoadSettingsFallsBackOnInvalidFields(t *testing.T) {
	f := newRefFixture(t)
	f.setting.values[SettingKeyReferralCouponFaceUSD] = "500"
	f.setting.values[SettingKeyReferralCouponValidDays] = "0"
	f.setting.values[SettingKeyReferralEligibleDays] = "10"
	f.setting.values[SettingKeyReferralMaxCouponsPerOrder] = "99"
	f.setting.values[SettingKeyReferralHKDPerUSD] = "-1"
	st := f.rs.LoadSettings(f.ctx)
	require.True(t, st.Enabled)
	require.Equal(t, 5.0, st.CouponFaceUSD)
	require.Equal(t, 60, st.CouponValidDays)
	require.Equal(t, 10, st.EligibleDays, "合法值保留")
	require.Equal(t, 3, st.MaxCouponsPerOrder)
	require.Equal(t, 7.82, st.HKDPerUSD)
}
