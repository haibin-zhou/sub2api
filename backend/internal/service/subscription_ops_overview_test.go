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

type opsFixture struct {
	t      *testing.T
	ctx    context.Context
	client *dbent.Client
	now    time.Time
	seq    int
}

func newOpsFixture(t *testing.T) *opsFixture {
	return &opsFixture{
		t:      t,
		ctx:    context.Background(),
		client: newPaymentConfigServiceTestClient(t),
		now:    time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC),
	}
}

func (f *opsFixture) svc() *SubscriptionService {
	return &SubscriptionService{entClient: f.client, now: func() time.Time { return f.now }}
}

func (f *opsFixture) user(email string) *dbent.User {
	u, err := f.client.User.Create().SetEmail(email).SetPasswordHash("x").Save(f.ctx)
	require.NoError(f.t, err)
	return u
}

func (f *opsFixture) group(name string) *dbent.Group {
	g, err := f.client.Group.Create().SetName(name).Save(f.ctx)
	require.NoError(f.t, err)
	return g
}

func (f *opsFixture) account(platform, status string) *dbent.Account {
	f.seq++
	a, err := f.client.Account.Create().
		SetName(fmt.Sprintf("acc-%d", f.seq)).SetPlatform(platform).SetType("oauth").SetStatus(status).
		Save(f.ctx)
	require.NoError(f.t, err)
	return a
}

func (f *opsFixture) usage(u *dbent.User, a *dbent.Account, at time.Time) {
	f.seq++
	key, err := f.client.APIKey.Create().SetUserID(u.ID).SetKey(fmt.Sprintf("k-%d", f.seq)).SetName("k").Save(f.ctx)
	require.NoError(f.t, err)
	_, err = f.client.UsageLog.Create().
		SetUserID(u.ID).SetAPIKeyID(key.ID).SetAccountID(a.ID).
		SetRequestID(fmt.Sprintf("r-%d", f.seq)).SetModel("claude").SetCreatedAt(at).
		Save(f.ctx)
	require.NoError(f.t, err)
}

func (f *opsFixture) sub(u *dbent.User, g *dbent.Group, expiresIn time.Duration, status string) *dbent.UserSubscription {
	s, err := f.client.UserSubscription.Create().
		SetUserID(u.ID).SetGroupID(g.ID).
		SetStartsAt(f.now.Add(-30 * 24 * time.Hour)).SetExpiresAt(f.now.Add(expiresIn)).
		SetStatus(status).SetWeeklyUsageUsd(1.5).
		Save(f.ctx)
	require.NoError(f.t, err)
	return s
}

func (f *opsFixture) order(u *dbent.User, status string, amount, payAmount, refund float64) {
	f.seq++
	_, err := f.client.PaymentOrder.Create().
		SetUserID(u.ID).SetUserEmail(u.Email).SetUserName("n").
		SetAmount(amount).SetPayAmount(payAmount).SetRefundAmount(refund).
		SetRechargeCode(fmt.Sprintf("RC-%d", f.seq)).SetPaymentType("stripe").
		SetPaymentTradeNo(fmt.Sprintf("T-%d", f.seq)).SetExpiresAt(f.now).
		SetClientIP("127.0.0.1").SetSrcHost("goreach.es").SetStatus(status).
		Save(f.ctx)
	require.NoError(f.t, err)
}

func TestListExpiringSubscriptions_WindowAndOrder(t *testing.T) {
	f := newOpsFixture(t)
	u1, u2 := f.user("a@x.com"), f.user("b@x.com")
	g := f.group("Standard:a@x.com")

	later := f.sub(u1, g, 6*24*time.Hour, SubscriptionStatusActive)
	soonest := f.sub(u2, g, 2*time.Hour, SubscriptionStatusActive)
	f.sub(u1, g, 8*24*time.Hour, SubscriptionStatusActive)  // 超出 7 天窗口
	f.sub(u1, g, -1*time.Hour, SubscriptionStatusActive)    // 已过期
	f.sub(u2, g, 24*time.Hour, SubscriptionStatusSuspended) // 非生效
	revoked := f.sub(u2, g, 3*24*time.Hour, SubscriptionStatusActive)
	require.NoError(t, f.client.UserSubscription.DeleteOne(revoked).Exec(f.ctx)) // 撤销=软删除

	items, total, err := f.svc().ListExpiringSubscriptions(f.ctx, 1, 20)
	require.NoError(t, err)
	require.Equal(t, 2, total)
	require.Len(t, items, 2)
	require.Equal(t, soonest.ID, items[0].ID)
	require.Equal(t, later.ID, items[1].ID)
	require.Equal(t, "b@x.com", items[0].UserEmail)
	require.Equal(t, "Standard:a@x.com", items[0].GroupName)
	require.Equal(t, int64(2*3600), items[0].RemainingSeconds)
	require.InDelta(t, 1.5, items[0].WeeklyUsageUSD, 1e-9)

	page2, total, err := f.svc().ListExpiringSubscriptions(f.ctx, 2, 1)
	require.NoError(t, err)
	require.Equal(t, 2, total)
	require.Len(t, page2, 1)
	require.Equal(t, later.ID, page2[0].ID)
}

func TestGetOpsOverview_AccountsIdleAndRevenue(t *testing.T) {
	f := newOpsFixture(t)
	u1, u2, u3 := f.user("a@x.com"), f.user("b@x.com"), f.user("c@x.com")

	used := f.account(PlatformAnthropic, StatusActive)
	idleOld := f.account(PlatformAnthropic, StatusActive)
	f.account(PlatformAnthropic, StatusError)
	f.account(PlatformAnthropic, StatusDisabled)
	other := f.account(PlatformOpenAI, StatusActive) // 非 Anthropic 不计入
	f.usage(u1, used, f.now.Add(-time.Hour))
	f.usage(u1, idleOld, f.now.Add(-8*24*time.Hour)) // 7 天前的调用不算
	f.usage(u1, other, f.now.Add(-time.Hour))

	g := f.group("Premium:a@x.com")
	f.sub(u1, g, 3*24*time.Hour, SubscriptionStatusActive)

	f.order(u1, OrderStatusCompleted, 350, 350, 0)
	f.order(u1, OrderStatusCompleted, 700, 700, 0)
	f.order(u2, OrderStatusPartiallyRefunded, 700, 700, 350) // 净 350
	f.order(u3, OrderStatusRefunded, 350, 350, 350)          // 净 0，但算支付用户
	f.order(u3, OrderStatusPending, 999, 999, 0)             // 未支付
	f.order(u3, OrderStatusCancelled, 999, 999, 0)

	ov, err := f.svc().GetOpsOverview(f.ctx, true)
	require.NoError(t, err)
	require.Equal(t, OpsAccountStats{Total: 4, Active: 2, Error: 1, Disabled: 1, Idle7d: 3, IdleRatio: 0.75}, ov.Accounts)
	require.Equal(t, 1, ov.ExpiringSoon)
	require.NotNil(t, ov.Revenue)
	require.Equal(t, 3, ov.Revenue.PayingUsers)
	require.Equal(t, 4, ov.Revenue.PaidOrders)
	total := 0.0
	for _, v := range ov.Revenue.TotalAmount {
		total += v
	}
	require.InDelta(t, 1400, total, 1e-9)

	noRev, err := f.svc().GetOpsOverview(f.ctx, false)
	require.NoError(t, err)
	require.Nil(t, noRev.Revenue)
	require.Equal(t, ov.Accounts, noRev.Accounts)
}

func TestNetPaidAmount_ConvertsRefundByPayRatio(t *testing.T) {
	o := &dbent.PaymentOrder{Status: OrderStatusPartiallyRefunded, Amount: 100, PayAmount: 700, RefundAmount: 50}
	require.InDelta(t, 350, netPaidAmount(o), 1e-9)
	o.Status = OrderStatusCompleted
	require.InDelta(t, 700, netPaidAmount(o), 1e-9)
}
