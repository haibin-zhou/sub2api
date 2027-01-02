//go:build integration

package repository

import (
	"strconv"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/paymentproviderinstance"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

// newSeatRefundEnv 与线上一致：到期回收与自动开通都打开。
func newSeatRefundEnv(t *testing.T) *balancePayEnv {
	t.Helper()
	e := newBalancePayEnv(t)
	e.mode("on")
	return e
}

// bought 买一单并完成开通，返回订单与席位分组。gateway 为渠道支付，否则为余额支付。
func (e *balancePayEnv) bought(u *service.User, plan string, gateway bool) (*dbent.PaymentOrder, int64) {
	e.t.Helper()
	if !gateway {
		require.Equal(e.t, "Standard", plan)
		e.exec(`UPDATE users SET balance = balance + 350 WHERE id = $1`, u.ID)
		o := e.paid(u)
		return o, *o.SubscriptionGroupID
	}
	inst, err := e.client.PaymentProviderInstance.Query().Where(paymentproviderinstance.NameEQ("stripe")).Order(dbent.Desc("id")).First(e.ctx)
	require.NoError(e.t, err)
	o := e.paidOrder(u, e.placeholders[plan].ID, 30)
	// 没有渠道流水号时退款不请求网关，其余流程与真实退款相同。
	_, err = o.Update().SetPaymentType("stripe").SetPaymentTradeNo("").SetProviderInstanceID(strconv.FormatInt(int64(inst.ID), 10)).Save(e.ctx)
	require.NoError(e.t, err)
	g := e.fulfill(o)
	fresh, err := e.client.PaymentOrder.Get(e.ctx, o.ID)
	require.NoError(e.t, err)
	return fresh, g
}

func (e *balancePayEnv) refund(o *dbent.PaymentOrder, amount float64, deduct bool) {
	e.t.Helper()
	p, early, err := e.pay.PrepareRefund(e.ctx, o.ID, amount, "客户退款", false, deduct)
	require.NoError(e.t, err)
	require.Nil(e.t, early)
	res, err := e.pay.ExecuteRefund(e.ctx, p)
	require.NoError(e.t, err)
	require.True(e.t, res.Success, res.Warning)
}

// tick 与定时任务相同：先回收，再补号。
func (e *balancePayEnv) tick() {
	e.reclaim()
	e.pass()
}

func TestSeatPoolRefund_ReturnsAccountToPool(t *testing.T) {
	for _, tc := range []struct {
		name    string
		gateway bool
		amount  float64
		status  string
	}{
		{"gateway full refund", true, 0, service.OrderStatusRefunded},
		{"gateway partial refund that ends the subscription", true, 6, service.OrderStatusPartiallyRefunded},
		{"balance full refund", false, 0, service.OrderStatusRefunded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newSeatRefundEnv(t)
			acc := e.pooled("standard")
			u := e.customer()
			o, g := e.bought(u, "Standard", tc.gateway)
			require.Equal(t, []int64{acc}, e.accountsOf(g))

			e.refund(o, tc.amount, true)
			fresh, err := e.client.PaymentOrder.Get(e.ctx, o.ID)
			require.NoError(t, err)
			require.Equal(t, tc.status, fresh.Status)
			e.tick()

			require.Empty(t, e.accountsOf(g))
			require.Equal(t, []int64{acc}, e.accountsOf(e.idle["standard"].ID))
			require.Empty(t, e.notes(acc), "不再标着旧客户")
			require.Nil(t, e.pendingOf(g), "退款客户不再排队")
			require.Equal(t, 1, e.audits(o.ID, "REFUND_SUBSCRIPTION_REVOKED"))

			_, next := e.bought(e.customer(), "Standard", tc.gateway)
			require.Equal(t, []int64{acc}, e.accountsOf(next), "下一位付款客户直接分到")
		})
	}
}

func TestSeatPoolRefund_KeepsAccount(t *testing.T) {
	var (
		e *balancePayEnv
		u *service.User
		o *dbent.PaymentOrder
		g int64
	)
	status := func(s string) { e.exec(`UPDATE payment_orders SET status = $2 WHERE id = $1`, o.ID, s) }
	revoke := func() { require.NoError(e.t, e.subSvc.RevokeSubscription(e.ctx, e.sub(u.ID, g).id)) }
	for _, tc := range []struct {
		name string
		act  func()
	}{
		{"refund still pending at the gateway", func() { e.refund(o, 0, true); status(service.OrderStatusRefundPending) }},
		{"refund failed", func() { e.refund(o, 0, true); status(service.OrderStatusRefundFailed) }},
		{"refund that keeps the subscription", func() { e.refund(o, 5, false) }},
		{"refund that keeps the subscription, then admin revoked", func() { e.refund(o, 5, false); revoke() }},
		{"one of two paid terms refunded", func() {
			e.bought(u, "Standard", true)
			e.refund(o, 0, true)
			require.Equal(e.t, 30, e.activeDays(u))
		}},
		{"admin revoked without a refund", func() { revoke() }},
		{"bought again before the next run", func() { e.refund(o, 0, true); e.bought(u, "Standard", true) }},
		{"bought again, then admin revoked", func() {
			e.refund(o, 0, true)
			e.bought(u, "Standard", true)
			revoke()
		}},
		{"reclaim switched off", func() { e.mode("off"); e.refund(o, 0, true) }},
		{"dry run", func() { e.mode("dry_run"); e.refund(o, 0, true) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e = newSeatRefundEnv(t)
			acc := e.pooled("standard")
			u = e.customer()
			o, g = e.bought(u, "Standard", true)
			require.Equal(t, []int64{acc}, e.accountsOf(g))
			tc.act()
			e.tick()
			require.Equal(t, []int64{acc}, e.accountsOf(g))
		})
	}
}

func TestSeatPoolRefund_LeavesAccountsBoundAfterwards(t *testing.T) {
	e := newSeatRefundEnv(t)
	acc := e.pooled("standard")
	o, g := e.bought(e.customer(), "Standard", true)
	e.refund(o, 0, true)
	e.tick()
	require.Equal(t, []int64{acc}, e.accountsOf(e.idle["standard"].ID))

	// 管理员为重新开通提前绑好账号，不能被下一轮又收走。
	prepared := e.account(nil, g)
	e.tick()
	require.Equal(t, []int64{prepared}, e.accountsOf(g))
}

func TestSeatPoolRefund_MultiSeatAndBuyAgain(t *testing.T) {
	e := newSeatRefundEnv(t)
	a, b := e.pooled("standard"), e.pooled("standard")
	u := e.customer()
	o, g := e.bought(u, "Standard x 2", true)
	require.Equal(t, []int64{a, b}, e.accountsOf(g))
	e.refund(o, 0, true)
	e.tick()
	require.Empty(t, e.accountsOf(g))
	require.ElementsMatch(t, []int64{a, b}, e.accountsOf(e.idle["standard"].ID))

	e.pooled("standard")
	_, again := e.bought(u, "Standard x 2", true)
	e.tick()
	require.Equal(t, g, again)
	require.Len(t, e.accountsOf(g), 2, "重新购买仍是 2 个席位，不多不少")
	require.Len(t, e.accountsOf(e.idle["standard"].ID), 1)
	require.Zero(t, e.rows(g, "open"))
}

func TestSeatPoolRefund_WhileStillWaitingForASeat(t *testing.T) {
	e := newSeatRefundEnv(t)
	a := e.pooled("standard")
	u := e.customer()
	o, g := e.bought(u, "Standard x 2", true)
	require.Equal(t, []int64{a}, e.accountsOf(g))
	require.NotNil(t, e.pendingOf(g))
	e.refund(o, 0, true)
	e.tick()
	require.Empty(t, e.accountsOf(g))
	require.Equal(t, []int64{a}, e.accountsOf(e.idle["standard"].ID))
	require.Nil(t, e.pendingOf(g))

	e.pooled("standard")
	e.pooled("standard")
	e.bought(u, "Standard x 2", true)
	e.tick()
	require.Len(t, e.accountsOf(g), 2)
	require.Zero(t, e.rows(g, "open"))
}

func TestSeatPoolRefund_RestoredSubscriptionGetsASeatAgain(t *testing.T) {
	e := newSeatRefundEnv(t)
	acc := e.pooled("standard")
	u := e.customer()
	o, g := e.bought(u, "Standard", true)
	subID := e.sub(u.ID, g).id
	e.refund(o, 0, true)
	e.tick()
	require.Empty(t, e.accountsOf(g))

	_, err := e.subSvc.RestoreSubscription(e.ctx, subID)
	require.NoError(t, err)
	e.tick()
	require.Equal(t, []int64{acc}, e.accountsOf(g))
	require.WithinDuration(t, time.Now().Add(30*24*time.Hour), e.sub(u.ID, g).expires, time.Hour)
}
