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
	require.ErrorIs(t, f.svc.VoidCommission(f.ctx, c.ID, "x"), ErrDistributorCommissionNotPending)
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
