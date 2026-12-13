//go:build unit

package service

import (
	"context"
	"fmt"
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
	t   *testing.T
	ctx context.Context
	c   *dbent.Client
	aff *fakeAffiliateRepo
	svc *DistributorService
	now time.Time
	seq int
}

func newDistFixture(t *testing.T) *distFixture {
	c := newPaymentConfigServiceTestClient(t)
	f := &distFixture{t: t, ctx: context.Background(), c: c, aff: &fakeAffiliateRepo{inviter: map[int64]int64{}},
		now: time.Date(2026, 12, 13, 4, 0, 0, 0, time.UTC)}
	f.svc = NewDistributorService(c, &paymentConfigSettingRepoStub{values: map[string]string{
		SettingKeyDistributorEnabled:   "true",
		SettingKeyDistributorPlanTiers: `{"1":"low","2":"high","3":"low","4":"low"}`,
	}}, f.aff, nil, nil)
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

func TestAccrueForOrder_SkipsNonDistributorUnmappedPlanAndDisabled(t *testing.T) {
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
	_, _ = f.svc.Certify(f.ctx, d.ID, 1, DistributorInput{})
	f.aff.inviter[b.ID] = d.ID
	c, _ := f.svc.AccrueForOrder(f.ctx, f.order(b, 1, OrderStatusCompleted, f.now).ID)
	require.NoError(t, f.svc.VoidCommission(f.ctx, c.ID, "自购"))
	require.ErrorIs(t, f.svc.VoidCommission(f.ctx, c.ID, "x"), ErrDistributorCommissionNotPending)
}
