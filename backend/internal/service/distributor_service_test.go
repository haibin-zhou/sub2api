//go:build unit

package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/stretchr/testify/require"
)

// fakeAffiliateRepo 只实现本模块用到的方法，其余方法 panic。
type fakeAffiliateRepo struct {
	AffiliateRepository
	inviter map[int64]int64
}

func (f *fakeAffiliateRepo) EnsureUserAffiliate(_ context.Context, uid int64) (*AffiliateSummary, error) {
	s := &AffiliateSummary{UserID: uid, AffCode: fmt.Sprintf("CODE%d", uid)}
	if inv, ok := f.inviter[uid]; ok {
		s.InviterID = &inv
	}
	for _, inv := range f.inviter {
		if inv == uid {
			s.AffCount++
		}
	}
	return s, nil
}
func (f *fakeAffiliateRepo) BindInviter(_ context.Context, uid, inviter int64) (bool, error) {
	if _, ok := f.inviter[uid]; ok {
		return false, nil
	}
	f.inviter[uid] = inviter
	return true, nil
}

type distFixture struct {
	t       *testing.T
	ctx     context.Context
	c       *dbent.Client
	aff     *fakeAffiliateRepo
	svc     *DistributorService
	setting *paymentConfigSettingRepoStub
	now     time.Time
	seq     int
}

func newDistFixture(t *testing.T) *distFixture {
	c := newPaymentConfigServiceTestClient(t)
	f := &distFixture{t: t, ctx: context.Background(), c: c, aff: &fakeAffiliateRepo{inviter: map[int64]int64{}},
		now: time.Date(2026, 12, 13, 4, 0, 0, 0, time.UTC)}
	f.setting = &paymentConfigSettingRepoStub{values: map[string]string{
		SettingKeyDistributorEnabled:   "true",
		SettingKeyDistributorPlanTiers: `{"1":"low","2":"high","3":"low","4":"low"}`,
	}}
	f.svc = NewDistributorService(c, f.setting, f.aff, nil, nil)
	f.svc.now = func() time.Time { return f.now }
	return f
}

func (f *distFixture) user(email string) *dbent.User {
	u, err := f.c.User.Create().SetEmail(email).SetPasswordHash("x").Save(f.ctx)
	require.NoError(f.t, err)
	return u
}

func (f *distFixture) order(u *dbent.User, planID int64, status string, completedAt time.Time) *dbent.PaymentOrder {
	f.seq++
	b := f.c.PaymentOrder.Create().SetUserID(u.ID).SetUserEmail(u.Email).SetUserName("n").
		SetAmount(350).SetPayAmount(350).SetRechargeCode(fmt.Sprintf("RC%d", f.seq)).SetPaymentType("stripe").
		SetPaymentTradeNo(fmt.Sprintf("T%d", f.seq)).SetExpiresAt(completedAt).SetClientIP("127.0.0.1").SetSrcHost("goreach.es").
		SetOrderType("subscription").SetPlanID(planID).SetStatus(status).SetPaidAt(completedAt).SetCompletedAt(completedAt)
	o, err := b.Save(f.ctx)
	require.NoError(f.t, err)
	return o
}

// certify 认证分销商并把 active_since 回拨到 2026-01-01，便于构造“认证后历史订单”场景。
func (f *distFixture) certify(uid, adminID int64, in DistributorInput) (*dbent.Distributor, error) {
	d, err := f.svc.Certify(f.ctx, uid, adminID, in)
	if err != nil {
		return d, err
	}
	return f.c.Distributor.UpdateOneID(uid).SetActiveSince(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)).Save(f.ctx)
}

func TestAccrueForOrder_FirstSubscriptionOnly(t *testing.T) {
	f := newDistFixture(t)
	d, buyer := f.user("d@x.com"), f.user("b@x.com")
	_, err := f.svc.Certify(f.ctx, d.ID, 1, DistributorInput{})
	require.NoError(t, err)
	f.aff.inviter[buyer.ID] = d.ID

	first := f.order(buyer, 2, OrderStatusCompleted, f.now)
	c, err := f.svc.AccrueForOrder(f.ctx, first.ID)
	require.NoError(t, err)
	require.NotNil(t, c)
	require.Equal(t, DistributorTierHigh, c.Tier)
	require.Equal(t, 10.0, c.AmountUsd)
	require.Equal(t, f.now.Add(30*24*time.Hour).Unix(), c.EligibleAt.Unix())
	require.Equal(t, "pending", c.Status)

	again, err := f.svc.AccrueForOrder(f.ctx, first.ID) // 幂等
	require.NoError(t, err)
	require.Equal(t, c.ID, again.ID)

	renewal := f.order(buyer, 1, OrderStatusCompleted, f.now.Add(time.Hour))
	c2, err := f.svc.AccrueForOrder(f.ctx, renewal.ID)
	require.NoError(t, err)
	require.Nil(t, c2, "续费不计佣")
}

func TestAccrueForOrder_SkipsNonDistributorUnmappedPlanAndSuspended(t *testing.T) {
	f := newDistFixture(t)
	normal, d, b1, b2 := f.user("n@x.com"), f.user("d@x.com"), f.user("b1@x.com"), f.user("b2@x.com")
	_, err := f.svc.Certify(f.ctx, d.ID, 1, DistributorInput{})
	require.NoError(t, err)

	f.aff.inviter[b1.ID] = normal.ID // 邀请人不是分销商
	c, err := f.svc.AccrueForOrder(f.ctx, f.order(b1, 1, OrderStatusCompleted, f.now).ID)
	require.NoError(t, err)
	require.Nil(t, c)

	f.aff.inviter[b2.ID] = d.ID
	c, err = f.svc.AccrueForOrder(f.ctx, f.order(b2, 99, OrderStatusCompleted, f.now).ID) // 未配置档位
	require.NoError(t, err)
	require.Nil(t, c)

	_, err = f.svc.Update(f.ctx, d.ID, DistributorInput{Status: "suspended"})
	require.NoError(t, err)
	b3 := f.user("b3@x.com")
	f.aff.inviter[b3.ID] = d.ID
	c, err = f.svc.AccrueForOrder(f.ctx, f.order(b3, 1, OrderStatusCompleted, f.now).ID) // 分销商已暂停
	require.NoError(t, err)
	require.Nil(t, c)
}

func TestAccrueForOrder_UsesPerDistributorOverride(t *testing.T) {
	f := newDistFixture(t)
	d, b := f.user("d@x.com"), f.user("b@x.com")
	low := 8.0
	_, err := f.svc.Certify(f.ctx, d.ID, 1, DistributorInput{LowAmountUSD: &low})
	require.NoError(t, err)
	f.aff.inviter[b.ID] = d.ID
	c, err := f.svc.AccrueForOrder(f.ctx, f.order(b, 1, OrderStatusCompleted, f.now).ID)
	require.NoError(t, err)
	require.Equal(t, 8.0, c.AmountUsd)
}

func TestBindInvitee_RejectsUsersWithSubscriptionOrders(t *testing.T) {
	f := newDistFixture(t)
	d, fresh, paid := f.user("d@x.com"), f.user("f@x.com"), f.user("p@x.com")
	_, err := f.svc.Certify(f.ctx, d.ID, 1, DistributorInput{})
	require.NoError(t, err)
	require.NoError(t, f.svc.BindInvitee(f.ctx, d.ID, fresh.ID))
	require.Equal(t, d.ID, f.aff.inviter[fresh.ID])

	f.order(paid, 1, OrderStatusCompleted, f.now)
	require.ErrorIs(t, f.svc.BindInvitee(f.ctx, d.ID, paid.ID), ErrDistributorInviteeHasOrders)
	require.Error(t, f.svc.BindInvitee(f.ctx, d.ID, d.ID), "不能绑定自己")
}

func TestVoidCommission_OnlyPending(t *testing.T) {
	f := newDistFixture(t)
	d, b := f.user("d@x.com"), f.user("b@x.com")
	_, err := f.svc.Certify(f.ctx, d.ID, 1, DistributorInput{})
	require.NoError(t, err)
	f.aff.inviter[b.ID] = d.ID
	c, err := f.svc.AccrueForOrder(f.ctx, f.order(b, 1, OrderStatusCompleted, f.now).ID)
	require.NoError(t, err)
	require.NotNil(t, c)
	require.NoError(t, f.svc.VoidCommission(f.ctx, c.ID, "自购"))
	require.ErrorIs(t, f.svc.VoidCommission(f.ctx, c.ID, "x"), ErrDistributorCommissionNotVoidable)
}

func TestAccrueForOrder_SkipsWhenDisabled(t *testing.T) {
	f := newDistFixture(t)
	d, b := f.user("d@x.com"), f.user("b@x.com")
	_, err := f.svc.Certify(f.ctx, d.ID, 1, DistributorInput{})
	require.NoError(t, err)
	f.aff.inviter[b.ID] = d.ID
	f.setting.values[SettingKeyDistributorEnabled] = "false"
	c, err := f.svc.AccrueForOrder(f.ctx, f.order(b, 1, OrderStatusCompleted, f.now).ID)
	require.NoError(t, err)
	require.Nil(t, c)
}

func TestAccrueForOrder_RejectsIneligibleOrders(t *testing.T) {
	f := newDistFixture(t)
	d, b := f.user("d@x.com"), f.user("b@x.com")
	_, err := f.svc.Certify(f.ctx, d.ID, 1, DistributorInput{})
	require.NoError(t, err)
	f.aff.inviter[b.ID] = d.ID

	unpaid := f.order(b, 1, OrderStatusPending, f.now)
	c, err := f.svc.AccrueForOrder(f.ctx, unpaid.ID)
	require.NoError(t, err)
	require.Nil(t, c, "unpaid status")

	noCompleted := f.order(b, 1, OrderStatusCompleted, f.now)
	_, err = f.c.PaymentOrder.UpdateOneID(noCompleted.ID).ClearCompletedAt().Save(f.ctx)
	require.NoError(t, err)
	c, err = f.svc.AccrueForOrder(f.ctx, noCompleted.ID)
	require.NoError(t, err)
	require.Nil(t, c, "nil completed_at")

	balance := f.order(b, 1, OrderStatusCompleted, f.now)
	_, err = f.c.PaymentOrder.UpdateOneID(balance.ID).SetOrderType("balance").Save(f.ctx)
	require.NoError(t, err)
	c, err = f.svc.AccrueForOrder(f.ctx, balance.ID)
	require.NoError(t, err)
	require.Nil(t, c, "non-subscription")
}

func TestAccrueForOrder_ConflictWithOtherOrderReturnsNil(t *testing.T) {
	f := newDistFixture(t)
	d, b := f.user("d@x.com"), f.user("b@x.com")
	_, err := f.svc.Certify(f.ctx, d.ID, 1, DistributorInput{})
	require.NoError(t, err)
	f.aff.inviter[b.ID] = d.ID
	// order A (lower id) is created first but B is accrued first
	a := f.order(b, 1, OrderStatusCompleted, f.now)
	bo := f.order(b, 1, OrderStatusCompleted, f.now)
	_, err = f.c.PaymentOrder.UpdateOneID(a.ID).ClearPaidAt().Save(f.ctx)
	require.NoError(t, err)
	cb, err := f.svc.AccrueForOrder(f.ctx, bo.ID)
	require.NoError(t, err)
	require.NotNil(t, cb)
	_, err = f.c.PaymentOrder.UpdateOneID(a.ID).SetPaidAt(f.now).Save(f.ctx)
	require.NoError(t, err)
	ca, err := f.svc.AccrueForOrder(f.ctx, a.ID)
	require.NoError(t, err)
	require.Nil(t, ca, "must not return another order's commission")
	n, err := f.svc.BackfillRecent(f.ctx, f.now.Add(-time.Hour))
	require.NoError(t, err)
	require.Equal(t, 1, n, "only B counted (already exists), A not")
}

type errSettingGetMultiple struct{ paymentConfigSettingRepoStub }

func (errSettingGetMultiple) GetMultiple(context.Context, []string) (map[string]string, error) {
	return nil, errors.New("db down")
}

func TestAccrueForOrder_SettingsErrorSurfaces(t *testing.T) {
	f := newDistFixture(t)
	d, b := f.user("d@x.com"), f.user("b@x.com")
	_, err := f.svc.Certify(f.ctx, d.ID, 1, DistributorInput{})
	require.NoError(t, err)
	f.aff.inviter[b.ID] = d.ID
	o := f.order(b, 1, OrderStatusCompleted, f.now)
	f.svc.settingRepo = &errSettingGetMultiple{}
	c, err := f.svc.AccrueForOrder(f.ctx, o.ID)
	require.Error(t, err)
	require.Nil(t, c)
}

func TestCertifyUpdate_ValidatesInput(t *testing.T) {
	f := newDistFixture(t)
	u := f.user("d@x.com")
	bad := []DistributorInput{
		{Status: "bogus"}, {Kind: "bogus"},
		{LowAmountUSD: ptrF(-1)}, {HighAmountUSD: ptrF(1000.01)},
		{LowAmountUSD: ptrF(math.NaN())}, {HighAmountUSD: ptrF(math.Inf(1))},
	}
	for _, in := range bad {
		_, err := f.svc.Certify(f.ctx, u.ID, 1, in)
		require.ErrorIs(t, err, ErrDistributorInvalidInput, "%+v", in)
	}
	_, err := f.svc.Certify(f.ctx, u.ID, 1, DistributorInput{Kind: "blogger"})
	require.NoError(t, err)
	for _, in := range bad {
		_, err := f.svc.Update(f.ctx, u.ID, in)
		require.ErrorIs(t, err, ErrDistributorInvalidInput, "%+v", in)
	}
}

func ptrF(v float64) *float64 { return &v }

func TestCertify_DuplicateAndMissingUser(t *testing.T) {
	f := newDistFixture(t)
	u := f.user("d@x.com")
	_, err := f.svc.Certify(f.ctx, u.ID, 1, DistributorInput{})
	require.NoError(t, err)
	_, err = f.svc.Certify(f.ctx, u.ID, 1, DistributorInput{})
	require.ErrorIs(t, err, ErrDistributorExists)
	_, err = f.svc.Certify(f.ctx, 99999, 1, DistributorInput{})
	require.ErrorIs(t, err, ErrDistributorUserNotFound)
}

func TestBindInvitee_BoundSuspendedAndMissing(t *testing.T) {
	f := newDistFixture(t)
	d, other, invitee := f.user("d@x.com"), f.user("o@x.com"), f.user("i@x.com")
	_, err := f.svc.Certify(f.ctx, d.ID, 1, DistributorInput{})
	require.NoError(t, err)
	f.aff.inviter[invitee.ID] = other.ID
	require.ErrorIs(t, f.svc.BindInvitee(f.ctx, d.ID, invitee.ID), ErrDistributorInviteeBound)
	require.ErrorIs(t, f.svc.BindInvitee(f.ctx, d.ID, 99999), ErrDistributorUserNotFound)
	_, err = f.svc.Update(f.ctx, d.ID, DistributorInput{Status: "suspended"})
	require.NoError(t, err)
	require.ErrorIs(t, f.svc.BindInvitee(f.ctx, d.ID, f.user("n@x.com").ID), ErrDistributorNotFound)
}

func TestVoidCommission_NotFound(t *testing.T) {
	f := newDistFixture(t)
	require.ErrorIs(t, f.svc.VoidCommission(f.ctx, 424242, "x"), ErrDistributorCommissionNotFound)
}

func TestPaymentService_AccrueHookIgnoresNilService(t *testing.T) {
	require.NotPanics(t, func() { (&PaymentService{}).accrueDistributorCommission(context.Background(), 1) })
}

// ---- B1：不追溯认证前 / 暂停期 / 关闭期订单 ----

func TestAccrueForOrder_SkipsOrderCompletedBeforeCertification(t *testing.T) {
	f := newDistFixture(t)
	d, b := f.user("d@x.com"), f.user("b@x.com")
	f.aff.inviter[b.ID] = d.ID
	o := f.order(b, 1, OrderStatusCompleted, f.now.Add(-time.Hour))
	dist, err := f.svc.Certify(f.ctx, d.ID, 1, DistributorInput{})
	require.NoError(t, err)
	require.Equal(t, f.now.Unix(), dist.ActiveSince.Unix())
	c, err := f.svc.AccrueForOrder(f.ctx, o.ID)
	require.NoError(t, err)
	require.Nil(t, c, "认证前完成的订单不计佣")
}

func TestAccrueForOrder_SuspendedPeriodNotRetroactive(t *testing.T) {
	f := newDistFixture(t)
	d, b1, b2 := f.user("d@x.com"), f.user("b1@x.com"), f.user("b2@x.com")
	start := f.now
	_, err := f.svc.Certify(f.ctx, d.ID, 1, DistributorInput{})
	require.NoError(t, err)
	f.aff.inviter[b1.ID], f.aff.inviter[b2.ID] = d.ID, d.ID

	f.now = start.Add(24 * time.Hour)
	_, err = f.svc.Update(f.ctx, d.ID, DistributorInput{Status: DistributorStatusSuspended})
	require.NoError(t, err)
	during := f.order(b1, 1, OrderStatusCompleted, start.Add(48*time.Hour)) // 暂停期间完成

	f.now = start.Add(72 * time.Hour)
	resumed, err := f.svc.Update(f.ctx, d.ID, DistributorInput{Status: DistributorStatusActive})
	require.NoError(t, err)
	require.Equal(t, f.now.Unix(), resumed.ActiveSince.Unix(), "暂停→恢复刷新 active_since")

	c, err := f.svc.AccrueForOrder(f.ctx, during.ID)
	require.NoError(t, err)
	require.Nil(t, c, "暂停期间完成的订单恢复后也不追溯")

	after := f.order(b2, 1, OrderStatusCompleted, start.Add(96*time.Hour))
	c, err = f.svc.AccrueForOrder(f.ctx, after.ID)
	require.NoError(t, err)
	require.NotNil(t, c, "恢复后完成的订单正常计佣")

	f.now = start.Add(120 * time.Hour)
	edited, err := f.svc.Update(f.ctx, d.ID, DistributorInput{Status: DistributorStatusActive, Notes: "edit"})
	require.NoError(t, err)
	require.Equal(t, resumed.ActiveSince.Unix(), edited.ActiveSince.Unix(), "其他编辑不改 active_since")
}

func TestAccrueForOrder_DisabledPeriodNotRetroactive(t *testing.T) {
	f := newDistFixture(t)
	d, b1, b2 := f.user("d@x.com"), f.user("b1@x.com"), f.user("b2@x.com")
	_, err := f.certify(d.ID, 1, DistributorInput{})
	require.NoError(t, err)
	f.aff.inviter[b1.ID], f.aff.inviter[b2.ID] = d.ID, d.ID

	st, err := f.svc.GetSettings(f.ctx)
	require.NoError(t, err)
	st.Enabled = false
	require.NoError(t, f.svc.SaveSettings(f.ctx, st))
	during := f.order(b1, 1, OrderStatusCompleted, f.now.Add(-time.Hour)) // 关闭期间完成

	st.Enabled = true
	require.NoError(t, f.svc.SaveSettings(f.ctx, st))
	require.Equal(t, f.now.Format(time.RFC3339), f.setting.values[SettingKeyDistributorEnabledSince])

	c, err := f.svc.AccrueForOrder(f.ctx, during.ID)
	require.NoError(t, err)
	require.Nil(t, c, "关闭期间完成的订单重新开启后也不追溯")

	c, err = f.svc.AccrueForOrder(f.ctx, f.order(b2, 1, OrderStatusCompleted, f.now.Add(time.Hour)).ID)
	require.NoError(t, err)
	require.NotNil(t, c)

	enabledSince := f.setting.values[SettingKeyDistributorEnabledSince]
	f.now = f.now.Add(48 * time.Hour)
	require.NoError(t, f.svc.SaveSettings(f.ctx, st)) // 已开启时再保存不刷新
	require.Equal(t, enabledSince, f.setting.values[SettingKeyDistributorEnabledSince])
}

// ---- B2：零金额 / 免费订单不计佣；满期天数至少 1 ----

func TestAccrueForOrder_SkipsZeroAmountAndFreeOrders(t *testing.T) {
	f := newDistFixture(t)
	d, b1, b2 := f.user("d@x.com"), f.user("b1@x.com"), f.user("b2@x.com")
	_, err := f.svc.Certify(f.ctx, d.ID, 1, DistributorInput{LowAmountUSD: ptrF(0)})
	require.NoError(t, err)
	f.aff.inviter[b1.ID], f.aff.inviter[b2.ID] = d.ID, d.ID

	c, err := f.svc.AccrueForOrder(f.ctx, f.order(b1, 1, OrderStatusCompleted, f.now).ID) // 低档覆盖为 0
	require.NoError(t, err)
	require.Nil(t, c, "佣金金额为 0 不记录")

	free := f.order(b2, 2, OrderStatusCompleted, f.now)
	_, err = f.c.PaymentOrder.UpdateOneID(free.ID).SetPayAmount(0).Save(f.ctx)
	require.NoError(t, err)
	c, err = f.svc.AccrueForOrder(f.ctx, free.ID)
	require.NoError(t, err)
	require.Nil(t, c, "实付 0 的订单不计佣")
}

// ---- B3：作废 billed 佣金 ----

func TestVoidCommission_BilledInUnpaidStatement(t *testing.T) {
	f := newDistFixture(t)
	d, b1, b2 := f.user("d@x.com"), f.user("b1@x.com"), f.user("b2@x.com")
	_, err := f.certify(d.ID, 1, DistributorInput{})
	require.NoError(t, err)
	f.aff.inviter[b1.ID], f.aff.inviter[b2.ID] = d.ID, d.ID
	c1, err := f.svc.AccrueForOrder(f.ctx, f.order(b1, 2, OrderStatusCompleted, dayUTC("2026-11-01")).ID)
	require.NoError(t, err)
	c2, err := f.svc.AccrueForOrder(f.ctx, f.order(b2, 1, OrderStatusCompleted, dayUTC("2026-11-01")).ID)
	require.NoError(t, err)
	_, err = f.svc.RunSettlement(f.ctx, day("2026-12-31"))
	require.NoError(t, err)
	st := f.c.DistributorStatement.Query().OnlyX(f.ctx)
	require.InDelta(t, 15, st.TotalUsd, 1e-9)

	require.NoError(t, f.svc.VoidCommission(f.ctx, c1.ID, "作弊"))
	got := f.c.DistributorCommission.GetX(f.ctx, c1.ID)
	require.Equal(t, CommissionStatusVoid, got.Status)
	require.Equal(t, "作弊", got.VoidReason)
	require.Nil(t, got.StatementID, "作废后脱离账单")
	st = f.c.DistributorStatement.GetX(f.ctx, st.ID)
	require.Equal(t, 1, st.CommissionCount)
	require.InDelta(t, 5, st.TotalUsd, 1e-9, "账单重算")

	_, err = f.svc.ConfirmStatement(f.ctx, st.ID, 1)
	require.NoError(t, err)
	require.ErrorIs(t, f.svc.VoidCommission(f.ctx, c2.ID, "x"), ErrDistributorCommissionNotVoidable, "settled 不可作废")
	require.Equal(t, CommissionStatusSettled, f.c.DistributorCommission.GetX(f.ctx, c2.ID).Status)
}

func TestVoidCommission_BilledInPaidStatementRejected(t *testing.T) {
	f := newDistFixture(t)
	d, b := f.user("d@x.com"), f.user("b@x.com")
	_, err := f.certify(d.ID, 1, DistributorInput{})
	require.NoError(t, err)
	f.aff.inviter[b.ID] = d.ID
	c, err := f.svc.AccrueForOrder(f.ctx, f.order(b, 1, OrderStatusCompleted, dayUTC("2026-11-01")).ID)
	require.NoError(t, err)
	_, err = f.svc.RunSettlement(f.ctx, day("2026-12-31"))
	require.NoError(t, err)
	st := f.c.DistributorStatement.Query().OnlyX(f.ctx)
	// 构造异常数据：账单已 paid 但佣金仍为 billed。
	_, err = f.c.DistributorStatement.UpdateOneID(st.ID).SetStatus(StatementStatusPaid).Save(f.ctx)
	require.NoError(t, err)
	require.ErrorIs(t, f.svc.VoidCommission(f.ctx, c.ID, "x"), ErrDistributorCommissionNotVoidable)
	require.Equal(t, CommissionStatusBilled, f.c.DistributorCommission.GetX(f.ctx, c.ID).Status)
}

// ---- B5：分销商用户已软删除 ----

func TestAccrueForOrder_SkipsSoftDeletedDistributorUser(t *testing.T) {
	f := newDistFixture(t)
	d, b := f.user("d@x.com"), f.user("b@x.com")
	_, err := f.svc.Certify(f.ctx, d.ID, 1, DistributorInput{})
	require.NoError(t, err)
	f.aff.inviter[b.ID] = d.ID
	require.NoError(t, f.c.User.DeleteOneID(d.ID).Exec(f.ctx))
	c, err := f.svc.AccrueForOrder(f.ctx, f.order(b, 1, OrderStatusCompleted, f.now).ID)
	require.NoError(t, err)
	require.Nil(t, c)
}
