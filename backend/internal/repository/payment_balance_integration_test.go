//go:build integration

package repository

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/paymentauditlog"
	"github.com/Wei-Shaw/sub2api/ent/paymentorder"
	"github.com/Wei-Shaw/sub2api/ent/subscriptioncoupon"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// balancePayEnv 用真实 PostgreSQL 与真实用户仓储验证余额支付的扣款与退款。
type balancePayEnv struct {
	*provEnv
	cfg  *service.PaymentConfigService
	pay  *service.PaymentService
	plan *dbent.SubscriptionPlan
}

func newBalancePayEnv(t *testing.T) *balancePayEnv {
	t.Helper()
	e := &balancePayEnv{provEnv: newProvEnv(t)}
	e.setting(service.SettingPaymentEnabled, "true")
	e.setting(service.SettingBalancePayDisabled, "true") // 与线上一致：充值入口关闭
	e.cfg = service.NewPaymentConfigService(e.client, e.settings, nil)
	e.pay = e.service(e.subSvc)
	e.pay.SetSeatPoolService(e.svc)

	inst, err := e.client.PaymentProviderInstance.Create().SetProviderKey(payment.TypeStripe).SetName("stripe").
		SetConfig(`{"currency":"HKD","secretKey":"sk_test_x"}`).SetSupportedTypes("alipay,wxpay").
		SetEnabled(true).SetRefundEnabled(true).Save(e.ctx)
	require.NoError(t, err)
	e.plan, err = e.client.SubscriptionPlan.Create().SetGroupID(e.placeholders["Standard"].ID).SetName("Standard").
		SetPrice(350).SetCurrency("HKD").SetValidityDays(30).SetValidityUnit("day").SetForSale(true).Save(e.ctx)
	require.NoError(t, err)
	t.Cleanup(func() {
		// 仅清理本测试自建数据（一次性测试库）。
		_ = e.client.PaymentProviderInstance.DeleteOneID(inst.ID).Exec(e.ctx)
		_ = e.client.SubscriptionPlan.DeleteOneID(e.plan.ID).Exec(e.ctx)
	})
	return e
}

func (e *balancePayEnv) service(subSvc *service.SubscriptionService) *service.PaymentService {
	return service.NewPaymentService(e.client, payment.NewRegistry(), nil, nil, subSvc, e.cfg,
		NewUserRepository(e.client, integrationDB), NewGroupRepository(e.client, integrationDB), nil)
}

func (e *balancePayEnv) setting(key, value string) {
	e.t.Helper()
	require.NoError(e.t, e.settings.Set(e.ctx, key, value))
	e.t.Cleanup(func() { _ = e.settings.Set(e.ctx, key, "") })
}

func (e *balancePayEnv) buyer(balance float64) *service.User {
	u := e.customer()
	e.exec(`UPDATE users SET balance = $2 WHERE id = $1`, u.ID, balance)
	return u
}

func (e *balancePayEnv) balance(u *service.User) float64 {
	e.t.Helper()
	var b float64
	require.NoError(e.t, integrationDB.QueryRowContext(e.ctx, `SELECT balance FROM users WHERE id = $1`, u.ID).Scan(&b))
	return b
}

func (e *balancePayEnv) req(u *service.User, key string, mut ...func(*service.CreateOrderRequest)) service.CreateOrderRequest {
	r := service.CreateOrderRequest{UserID: u.ID, PaymentType: payment.TypeBalance, OrderType: payment.OrderTypeSubscription,
		PlanID: int64(e.plan.ID), ClientIP: "127.0.0.1", SrcHost: "goreach.es", IdempotencyKey: key}
	for _, m := range mut {
		m(&r)
	}
	return r
}

func (e *balancePayEnv) orders(u *service.User) []*dbent.PaymentOrder {
	e.t.Helper()
	list, err := e.client.PaymentOrder.Query().Where(paymentorder.UserIDEQ(u.ID)).Order(dbent.Asc(paymentorder.FieldID)).All(e.ctx)
	require.NoError(e.t, err)
	for _, o := range list {
		if o.SubscriptionGroupID != nil {
			e.groups = append(e.groups, *o.SubscriptionGroupID)
		}
	}
	return list
}

func (e *balancePayEnv) activeDays(u *service.User) int {
	return e.scalar(`SELECT COALESCE(ROUND(SUM(EXTRACT(EPOCH FROM expires_at - NOW())) / 86400), 0)::int
		FROM user_subscriptions WHERE user_id = $1 AND deleted_at IS NULL AND status = 'active'`, u.ID)
}

func (e *balancePayEnv) audits(orderID int64, action string) int {
	return e.scalar(`SELECT COUNT(*) FROM payment_audit_logs WHERE order_id = $1::bigint::text AND action = $2`, orderID, action)
}

func requireReason(t *testing.T, err error, reason string) {
	t.Helper()
	require.Error(t, err)
	require.Equal(t, reason, infraerrors.Reason(err), "err=%v", err)
}

func TestBalancePay_ChargesInFullAndActivates(t *testing.T) {
	e := newBalancePayEnv(t)
	e.setting(service.SettingRechargeFeeRate, "3")      // 手续费是支付渠道的成本，余额支付不收
	e.setting(service.SettingDailyRechargeLimit, "100") // 每日限额管的是充值入金
	u := e.buyer(500)

	resp, err := e.pay.CreateOrder(e.ctx, e.req(u, "k1"))
	require.NoError(t, err)
	require.Equal(t, service.OrderStatusCompleted, resp.Status)
	require.Equal(t, payment.TypeBalance, resp.PaymentType)
	require.Equal(t, "HKD", resp.Currency)
	require.InDelta(t, 350, resp.PayAmount, 1e-9)
	require.InDelta(t, 150, e.balance(u), 1e-9)
	require.Equal(t, 30, e.activeDays(u))

	orders := e.orders(u)
	require.Len(t, orders, 1)
	o := orders[0]
	require.Equal(t, resp.OrderID, o.ID)
	require.Equal(t, resp.OutTradeNo, o.OutTradeNo)
	require.Equal(t, service.OrderStatusCompleted, o.Status)
	require.Equal(t, payment.TypeBalance, o.PaymentType)
	require.Equal(t, "HKD", service.PaymentOrderCurrency(o))
	require.Zero(t, o.FeeRate)
	require.NotNil(t, o.PaidAt)
	require.Empty(t, o.PaymentTradeNo)
	require.Equal(t, 1, e.audits(o.ID, "ORDER_PAID"))
}

func TestBalancePay_InsufficientBalanceChangesNothing(t *testing.T) {
	e := newBalancePayEnv(t)
	u := e.buyer(349.99)

	_, err := e.pay.CreateOrder(e.ctx, e.req(u, "k1"))
	requireReason(t, err, "BALANCE_NOT_ENOUGH")
	md := infraerrors.FromError(err).Metadata
	require.Equal(t, "349.99", md["balance"])
	require.Equal(t, "350.00", md["required"])
	require.Equal(t, "HKD", md["currency"])
	require.InDelta(t, 349.99, e.balance(u), 1e-9)
	require.Empty(t, e.orders(u))
	require.Zero(t, e.activeDays(u))

	// 管理员补足余额后，同一次提交可以继续完成。
	e.exec(`UPDATE users SET balance = 350 WHERE id = $1`, u.ID)
	resp, err := e.pay.CreateOrder(e.ctx, e.req(u, "k1"))
	require.NoError(t, err)
	require.Equal(t, service.OrderStatusCompleted, resp.Status)
	require.InDelta(t, 0, e.balance(u), 1e-9)
	e.orders(u)
}

func TestBalancePay_RejectsUnsupportedRequests(t *testing.T) {
	e := newBalancePayEnv(t)
	u := e.buyer(1000)

	_, err := e.pay.CreateOrder(e.ctx, e.req(u, ""))
	requireReason(t, err, "IDEMPOTENCY_KEY_REQUIRED")

	e.setting(service.SettingBalancePayDisabled, "false")
	_, err = e.pay.CreateOrder(e.ctx, e.req(u, "k1", func(r *service.CreateOrderRequest) {
		r.OrderType, r.PlanID, r.Amount = payment.OrderTypeBalance, 0, 100
	}))
	requireReason(t, err, "BALANCE_PAYMENT_UNSUPPORTED")

	e.setting(service.SettingPaymentEnabled, "false")
	_, err = e.pay.CreateOrder(e.ctx, e.req(u, "k1"))
	requireReason(t, err, "PAYMENT_DISABLED")

	require.InDelta(t, 1000, e.balance(u), 1e-9)
	require.Empty(t, e.orders(u))
}

// 连点或网络重发：同一键只扣一次，重复请求都拿到同一张订单。
func TestBalancePay_SameKeyChargesOnce(t *testing.T) {
	e := newBalancePayEnv(t)
	u := e.buyer(2000)

	ids := make([]int64, 8)
	errs := make([]error, len(ids))
	var wg sync.WaitGroup
	for i := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp, err := e.pay.CreateOrder(e.ctx, e.req(u, "same"))
			if errs[i] = err; err == nil {
				ids[i] = resp.OrderID
			}
		}()
	}
	wg.Wait()
	for i := range ids {
		require.NoError(t, errs[i])
		require.Equal(t, ids[0], ids[i])
	}
	require.Len(t, e.orders(u), 1)
	require.InDelta(t, 1650, e.balance(u), 1e-9)
	require.Equal(t, 30, e.activeDays(u))

	// 订单完成后再重发仍是同一张单。
	resp, err := e.pay.CreateOrder(e.ctx, e.req(u, "same"))
	require.NoError(t, err)
	require.Equal(t, ids[0], resp.OrderID)
	require.Equal(t, service.OrderStatusCompleted, resp.Status)
	require.InDelta(t, 1650, e.balance(u), 1e-9)

	// 同一键换了套餐必须拒绝，不能把旧订单当成新购买的结果。
	other, err := e.client.SubscriptionPlan.Create().SetGroupID(e.placeholders["Premium"].ID).SetName("Premium").
		SetPrice(1400).SetCurrency("HKD").SetValidityDays(30).SetValidityUnit("day").Save(e.ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = e.client.SubscriptionPlan.DeleteOneID(other.ID).Exec(e.ctx) })
	_, err = e.pay.CreateOrder(e.ctx, e.req(u, "same", func(r *service.CreateOrderRequest) { r.PlanID = int64(other.ID) }))
	requireReason(t, err, "IDEMPOTENCY_KEY_CONFLICT")
	require.InDelta(t, 1650, e.balance(u), 1e-9)

	// 别的用户用同样的键互不影响。
	u2 := e.buyer(350)
	resp2, err := e.pay.CreateOrder(e.ctx, e.req(u2, "same"))
	require.NoError(t, err)
	require.NotEqual(t, ids[0], resp2.OrderID)
	e.orders(u2)
}

// 余额只够一单时并发两单，只能成功一单，余额不会变负。
func TestBalancePay_ConcurrentOrdersNeverOverdraw(t *testing.T) {
	e := newBalancePayEnv(t)
	u := e.buyer(600)

	errs := make([]error, 6)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = e.pay.CreateOrder(e.ctx, e.req(u, string(rune('a'+i))))
		}()
	}
	wg.Wait()
	ok := 0
	for _, err := range errs {
		if err == nil {
			ok++
			continue
		}
		requireReason(t, err, "BALANCE_NOT_ENOUGH")
	}
	require.Equal(t, 1, ok)
	require.Len(t, e.orders(u), 1)
	require.InDelta(t, 250, e.balance(u), 1e-9)
	require.Equal(t, 30, e.activeDays(u))
}

func TestBalancePay_IgnoresPendingGatewayOrders(t *testing.T) {
	e := newBalancePayEnv(t)
	u := e.buyer(350)
	for range 3 {
		e.order(u.ID, e.placeholders["Standard"].ID, service.OrderStatusPending, nil)
	}
	resp, err := e.pay.CreateOrder(e.ctx, e.req(u, "k1"))
	require.NoError(t, err)
	require.Equal(t, service.OrderStatusCompleted, resp.Status)
	e.orders(u)
}

func TestBalancePay_RenewsChosenSeat(t *testing.T) {
	e := newBalancePayEnv(t)
	g, u, sub, _ := e.seat("Standard", 1, 10*24*time.Hour)
	e.exec(`UPDATE users SET balance = 350 WHERE id = $1`, u.ID)

	resp, err := e.pay.CreateOrder(e.ctx, e.req(u, "k1", func(r *service.CreateOrderRequest) { r.RenewSubscriptionID = sub }))
	require.NoError(t, err)
	require.Equal(t, service.OrderStatusCompleted, resp.Status)
	require.Equal(t, g.ID, *e.orders(u)[0].SubscriptionGroupID)
	require.Equal(t, 40, e.activeDays(u))
	require.InDelta(t, 0, e.balance(u), 1e-9)
}

func TestBalancePay_CouponReducesCharge(t *testing.T) {
	e := newBalancePayEnv(t)
	e.pay.SetReferralService(service.NewReferralService(e.client, e.settings, nil))
	u := e.buyer(320)
	coupon, err := e.client.SubscriptionCoupon.Create().SetUserID(u.ID).SetFaceUsd(5).
		SetStatus(service.SubscriptionCouponStatusAvailable).SetExpiresAt(time.Now().Add(24 * time.Hour)).Save(e.ctx)
	require.NoError(t, err)
	withCoupon := func(r *service.CreateOrderRequest) { r.CouponIDs = []int64{coupon.ID} }

	quote, err := e.pay.QuoteSubscription(e.ctx, service.SubscriptionQuoteRequest{UserID: u.ID, PlanID: int64(e.plan.ID),
		PaymentType: payment.TypeBalance, CouponIDs: []int64{coupon.ID}})
	require.NoError(t, err)
	require.Equal(t, "HKD", quote.Currency)
	require.Zero(t, quote.FeeAmount)
	require.InDelta(t, 310.90, quote.PayAmount, 1e-9)

	resp, err := e.pay.CreateOrder(e.ctx, e.req(u, "k1", withCoupon))
	require.NoError(t, err)
	require.InDelta(t, quote.PayAmount, resp.PayAmount, 1e-9)
	require.InDelta(t, 39.10, resp.DiscountAmount, 1e-9)
	require.InDelta(t, 9.10, e.balance(u), 1e-9)
	used, err := e.client.SubscriptionCoupon.Query().Where(subscriptioncoupon.IDEQ(coupon.ID)).Only(e.ctx)
	require.NoError(t, err)
	require.Equal(t, service.SubscriptionCouponStatusUsed, used.Status)

	// 券已用掉后重发同一请求仍返回原订单，而不是报券无效。
	again, err := e.pay.CreateOrder(e.ctx, e.req(u, "k1", withCoupon))
	require.NoError(t, err)
	require.Equal(t, resp.OrderID, again.OrderID)

	// 用券的单全额退款只退实付。
	e.orders(u)
	p, early, err := e.pay.PrepareRefund(e.ctx, resp.OrderID, 0, "", false, true)
	require.NoError(t, err)
	require.Nil(t, early)
	_, err = e.pay.ExecuteRefund(e.ctx, p)
	require.NoError(t, err)
	require.InDelta(t, 320, e.balance(u), 1e-9)
}

// 扣款后开通失败：不报错、不退款、不重复扣，后台重试直到开通。
func TestBalancePay_FailedActivationIsRetriedWithoutChargingAgain(t *testing.T) {
	e := newBalancePayEnv(t)
	u := e.buyer(1000)
	broken := e.service(nil)

	resp, err := broken.CreateOrder(e.ctx, e.req(u, "k1"))
	require.NoError(t, err, "已扣款时不能返回错误，否则用户会再付一次")
	require.Equal(t, service.OrderStatusFailed, resp.Status)
	require.InDelta(t, 650, e.balance(u), 1e-9)

	n, err := e.pay.RetryPaidBalanceOrders(e.ctx)
	require.NoError(t, err)
	require.Zero(t, n, "刚失败的订单先等一会再重试")

	e.exec(`UPDATE payment_orders SET updated_at = NOW() - INTERVAL '10 minutes' WHERE id = $1`, resp.OrderID)
	n, err = e.pay.RetryPaidBalanceOrders(e.ctx)
	require.NoError(t, err)
	require.Equal(t, 1, n)
	o := e.orders(u)
	require.Len(t, o, 1)
	require.Equal(t, service.OrderStatusCompleted, o[0].Status)
	require.InDelta(t, 650, e.balance(u), 1e-9)
	require.Equal(t, 30, e.activeDays(u))

	// 进程在扣款后崩溃，订单停在 PAID，也要能补上；过期与查单任务不能动它。
	u2 := e.buyer(350)
	resp, err = broken.CreateOrder(e.ctx, e.req(u2, "k2"))
	require.NoError(t, err)
	e.exec(`UPDATE payment_orders SET status = 'PAID', expires_at = NOW() - INTERVAL '1 hour', updated_at = NOW() - INTERVAL '10 minutes' WHERE id = $1`, resp.OrderID)
	_, err = e.pay.ExpireTimedOutOrders(e.ctx)
	require.NoError(t, err)
	_, err = e.pay.RetryPaidBalanceOrders(e.ctx)
	require.NoError(t, err)
	require.Equal(t, service.OrderStatusCompleted, e.orders(u2)[0].Status)
	require.InDelta(t, 0, e.balance(u2), 1e-9)
}

// 用户用同一键重试未开通的订单时，直接补开通。
func TestBalancePay_ReplayFinishesActivation(t *testing.T) {
	e := newBalancePayEnv(t)
	u := e.buyer(350)
	first, err := e.service(nil).CreateOrder(e.ctx, e.req(u, "k1"))
	require.NoError(t, err)
	require.NotEqual(t, service.OrderStatusCompleted, first.Status)

	again, err := e.pay.CreateOrder(e.ctx, e.req(u, "k1"))
	require.NoError(t, err)
	require.Equal(t, first.OrderID, again.OrderID)
	require.Equal(t, service.OrderStatusCompleted, again.Status)
	require.InDelta(t, 0, e.balance(u), 1e-9)
	require.Equal(t, 30, e.activeDays(u))
	e.orders(u)
}

func (e *balancePayEnv) paid(u *service.User) *dbent.PaymentOrder {
	e.t.Helper()
	_, err := e.pay.CreateOrder(e.ctx, e.req(u, e.unique("key")))
	require.NoError(e.t, err)
	orders := e.orders(u)
	return orders[len(orders)-1]
}

func TestBalanceRefund_ReturnsToBalanceOnce(t *testing.T) {
	e := newBalancePayEnv(t)
	u := e.buyer(400)
	o := e.paid(u)
	recharged := e.scalar(`SELECT total_recharged::int FROM users WHERE id = $1`, u.ID)

	plans := make([]*service.RefundPlan, 4)
	for i := range plans {
		p, early, err := e.pay.PrepareRefund(e.ctx, o.ID, 0, "客户退款", false, true)
		require.NoError(t, err)
		require.Nil(t, early)
		plans[i] = p
	}
	errs := make([]error, len(plans))
	var wg sync.WaitGroup
	for i := range plans {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = e.pay.ExecuteRefund(e.ctx, plans[i])
		}()
	}
	wg.Wait()
	ok := 0
	for _, err := range errs {
		if err == nil {
			ok++
			continue
		}
		requireReason(t, err, "CONFLICT")
	}
	require.Equal(t, 1, ok)
	require.InDelta(t, 400, e.balance(u), 1e-9)
	require.Zero(t, e.activeDays(u), "整单退款收回订阅天数")
	fresh := e.orders(u)[0]
	require.Equal(t, service.OrderStatusRefunded, fresh.Status)
	require.InDelta(t, 350, fresh.RefundAmount, 1e-9)
	require.Equal(t, 1, e.audits(o.ID, "REFUND_SUCCESS"))
	require.Zero(t, e.audits(o.ID, "REFUND_NO_TRADE_NO"))
	require.Equal(t, recharged, e.scalar(`SELECT total_recharged::int FROM users WHERE id = $1`, u.ID), "退款不算新充值")

	_, _, err := e.pay.PrepareRefund(e.ctx, o.ID, 0, "", false, true)
	requireReason(t, err, "INVALID_STATUS")
}

func TestBalanceRefund_PartialKeepsSubscriptionWhenNotDeducting(t *testing.T) {
	e := newBalancePayEnv(t)
	u := e.buyer(350)
	o := e.paid(u)

	p, early, err := e.pay.PrepareRefund(e.ctx, o.ID, 100, "", false, false)
	require.NoError(t, err)
	require.Nil(t, early)
	res, err := e.pay.ExecuteRefund(e.ctx, p)
	require.NoError(t, err)
	require.True(t, res.Success)
	require.InDelta(t, 100, e.balance(u), 1e-9)
	require.Equal(t, 30, e.activeDays(u))
	require.Equal(t, service.OrderStatusPartiallyRefunded, e.orders(u)[0].Status)
}

// 退款中途失败必须整体撤销：钱没退，天数也不能少，状态可再次退款。
func TestBalanceRefund_RollsBackAsAWhole(t *testing.T) {
	e := newBalancePayEnv(t)
	u := e.buyer(350)
	o := e.paid(u)
	p, _, err := e.pay.PrepareRefund(e.ctx, o.ID, 0, "", false, true)
	require.NoError(t, err)

	// 预先占用退款成功的审计记录，迫使事务最后一步失败。
	block, err := e.client.PaymentAuditLog.Create().SetOrderID(strconv.FormatInt(o.ID, 10)).
		SetAction("REFUND_SUCCESS").SetDetail("{}").SetOperator("test").Save(e.ctx)
	require.NoError(t, err)
	_, err = e.pay.ExecuteRefund(e.ctx, p)
	require.Error(t, err)
	require.InDelta(t, 0, e.balance(u), 1e-9)
	require.Equal(t, 30, e.activeDays(u))
	require.Equal(t, service.OrderStatusCompleted, e.orders(u)[0].Status)

	require.NoError(t, e.client.PaymentAuditLog.DeleteOne(block).Exec(e.ctx))
	_, err = e.pay.ExecuteRefund(e.ctx, p)
	require.NoError(t, err)
	require.InDelta(t, 350, e.balance(u), 1e-9)
	require.Zero(t, e.activeDays(u))
}

// 渠道支付的订单仍必须走原渠道，不能被退进余额。
func TestBalanceRefund_GatewayOrdersStillNeedTheirProvider(t *testing.T) {
	e := newBalancePayEnv(t)
	u := e.buyer(0)
	now := time.Now()
	o := e.order(u.ID, e.placeholders["Standard"].ID, service.OrderStatusCompleted, &now)
	_, _, err := e.pay.PrepareRefund(e.ctx, o.ID, 0, "", true, false)
	requireReason(t, err, "REFUND_DISABLED")
	require.InDelta(t, 0, e.balance(u), 1e-9)
}

func TestBalancePay_ClientDisconnectAfterChargeStillActivates(t *testing.T) {
	e := newBalancePayEnv(t)
	u := e.buyer(350)
	ctx, cancel := context.WithCancel(e.ctx)
	defer cancel()
	// 扣款审计写入即视为已扣款；此刻客户端断开。
	e.client.PaymentAuditLog.Use(func(next dbent.Mutator) dbent.Mutator {
		return dbent.MutateFunc(func(c context.Context, m dbent.Mutation) (dbent.Value, error) {
			v, err := next.Mutate(c, m)
			if a, ok := m.(*dbent.PaymentAuditLogMutation); ok && ctx.Err() == nil {
				if action, _ := a.Action(); action == "SUBSCRIPTION_ASSIGNED" {
					cancel()
				}
			}
			return v, err
		})
	})
	resp, err := e.pay.CreateOrder(ctx, e.req(u, "k1"))
	require.NoError(t, err)
	require.Equal(t, service.OrderStatusCompleted, resp.Status)
	n, err := e.client.PaymentAuditLog.Query().Where(paymentauditlog.ActionEQ("FULFILLMENT_FAILED"),
		paymentauditlog.OrderIDEQ(strconv.FormatInt(resp.OrderID, 10))).Count(e.ctx)
	require.NoError(t, err)
	require.Zero(t, n)
	e.orders(u)
}

// 走真实 HTTP 接口：幂等键取自请求头，结算页与支付配置都下发余额币种。
func TestBalancePay_HTTPContract(t *testing.T) {
	e := newBalancePayEnv(t)
	u := e.buyer(1000)
	gin.SetMode(gin.TestMode)
	h := handler.NewPaymentHandler(e.pay, e.cfg)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: u.ID})
	})
	r.POST("/orders", h.CreateOrder)
	r.GET("/checkout-info", h.GetCheckoutInfo)
	r.GET("/config", h.GetPaymentConfig)
	call := func(method, path, key string) (int, map[string]any, string) {
		body := `{"payment_type":"balance","order_type":"subscription","plan_id":` + strconv.FormatInt(int64(e.plan.ID), 10) + `}`
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		var out struct {
			Data   map[string]any `json:"data"`
			Reason string         `json:"reason"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out), w.Body.String())
		return w.Code, out.Data, out.Reason
	}

	for _, path := range []string{"/checkout-info", "/config"} {
		code, data, _ := call(http.MethodGet, path, "")
		require.Equal(t, http.StatusOK, code)
		require.Equal(t, "HKD", data["balance_currency"], path)
	}
	code, _, reason := call(http.MethodPost, "/orders", "")
	require.Equal(t, http.StatusBadRequest, code)
	require.Equal(t, "IDEMPOTENCY_KEY_REQUIRED", reason)

	code, first, _ := call(http.MethodPost, "/orders", "http-1")
	require.Equal(t, http.StatusOK, code)
	require.Equal(t, service.OrderStatusCompleted, first["status"])
	require.Equal(t, "HKD", first["currency"])
	_, second, _ := call(http.MethodPost, "/orders", "http-1")
	require.Equal(t, first["order_id"], second["order_id"])
	require.Len(t, e.orders(u), 1)
	require.InDelta(t, 650, e.balance(u), 1e-9)
}

func TestBalancePay_SchedulerFinishesActivation(t *testing.T) {
	e := newBalancePayEnv(t)
	u := e.buyer(350)
	resp, err := e.service(nil).CreateOrder(e.ctx, e.req(u, "k1"))
	require.NoError(t, err)
	e.exec(`UPDATE payment_orders SET updated_at = NOW() - INTERVAL '10 minutes' WHERE id = $1`, resp.OrderID)

	// 定时任务会先查渠道的待支付单，本测试没有真实渠道，先收掉其他用例遗留的单（一次性测试库）。
	e.exec(`UPDATE payment_orders SET status = 'CANCELLED' WHERE status = 'PENDING'`)
	job := service.NewPaymentOrderExpiryService(e.pay, time.Hour)
	job.Start()
	defer job.Stop()
	require.Eventually(t, func() bool {
		o, err := e.client.PaymentOrder.Get(e.ctx, resp.OrderID)
		return err == nil && o.Status == service.OrderStatusCompleted
	}, 10*time.Second, 50*time.Millisecond)
	e.orders(u)
	require.InDelta(t, 0, e.balance(u), 1e-9)
}
