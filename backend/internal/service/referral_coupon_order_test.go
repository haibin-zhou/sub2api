//go:build unit

package service

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/paymentauditlog"
	"github.com/Wei-Shaw/sub2api/ent/subscriptioncoupon"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

type couponOrderFixture struct {
	*refFixture
	ps    *PaymentService
	buyer *dbent.User
}

func newCouponOrderFixture(t *testing.T) *couponOrderFixture {
	f := newRefFixture(t)
	ensurePaymentAuditOrderActionUniqueIndex(t, f.ctx, f.c)
	ps := &PaymentService{entClient: f.c}
	ps.SetReferralService(f.rs)
	return &couponOrderFixture{refFixture: f, ps: ps, buyer: f.newUser()}
}

func (f *couponOrderFixture) avail() *dbent.SubscriptionCoupon {
	return f.coupon(f.buyer, SubscriptionCouponStatusAvailable, f.now.Add(60*24*time.Hour))
}

func (f *couponOrderFixture) req(ids ...int64) CreateOrderRequest {
	return CreateOrderRequest{UserID: f.buyer.ID, OrderType: payment.OrderTypeSubscription, CouponIDs: ids,
		ClientIP: "127.0.0.1", SrcHost: "goreach.es"}
}

// quote 模拟 CreateOrder 中建单前的取券与计价（HKD 网关，套餐价 350，无手续费）。
func (f *couponOrderFixture) quote(req CreateOrderRequest) (CreateOrderRequest, float64, error) {
	sel, err := f.ps.loadOrderCoupons(f.ctx, req)
	if err != nil {
		return req, 0, err
	}
	_, pay, quote, err := priceCreateOrder(350, 0, "HKD", req.OrderType, 0, sel)
	if err != nil {
		return req, 0, err
	}
	req.couponQuote = quote
	return req, pay, nil
}

func (f *couponOrderFixture) insert(req CreateOrderRequest, pay float64) (*dbent.PaymentOrder, error) {
	return f.ps.createOrderInTx(f.ctx, req, &User{ID: f.buyer.ID, Email: f.buyer.Email, Username: "buyer"}, nil,
		&PaymentConfig{MaxPendingOrders: 10, OrderTimeoutMin: 30}, 350, 350, 0, pay, 0, nil)
}

func (f *couponOrderFixture) createOrder(ids ...int64) *dbent.PaymentOrder {
	req, pay, err := f.quote(f.req(ids...))
	require.NoError(f.t, err)
	o, err := f.insert(req, pay)
	require.NoError(f.t, err)
	return o
}

func (f *couponOrderFixture) get(c *dbent.SubscriptionCoupon) *dbent.SubscriptionCoupon {
	return f.c.SubscriptionCoupon.GetX(f.ctx, c.ID)
}

func (f *couponOrderFixture) audits(orderID int64, action string) []*dbent.PaymentAuditLog {
	return f.c.PaymentAuditLog.Query().Where(paymentauditlog.OrderIDEQ(strconv.FormatInt(orderID, 10)),
		paymentauditlog.ActionEQ(action)).AllX(f.ctx)
}

func requireAppErrReason(t *testing.T, err error, reason string) {
	t.Helper()
	require.Error(t, err)
	require.Equal(t, reason, infraerrors.Reason(err), "err=%v", err)
}

func faces(n int) []*dbent.SubscriptionCoupon {
	out := make([]*dbent.SubscriptionCoupon, n)
	for i := range out {
		out[i] = &dbent.SubscriptionCoupon{ID: int64(i + 1), FaceUsd: 5}
	}
	return out
}

// ---- 抵扣计算 ----

func TestQuoteOrderCoupons_CurrencyRules(t *testing.T) {
	st := parseReferralSettings(nil)
	cases := []struct {
		name     string
		currency string
		cnyRate  float64
		n        int
		total    float64
	}{
		{"HKD 3 张", "HKD", 0, 3, 117.30},
		{"HKD 1 张", "HKD", 0, 1, 39.10},
		{"CNY 配置汇率", "CNY", 7.2, 2, 72.00},
		{"USD 按 1", "USD", 0, 3, 15.00},
	}
	for _, tc := range cases {
		q, err := quoteOrderCoupons(&orderCouponSelection{coupons: faces(tc.n), settings: st}, tc.currency, tc.cnyRate)
		require.NoError(t, err, tc.name)
		require.InDelta(t, tc.total, q.total, 1e-9, tc.name)
		require.Equal(t, tc.currency, q.currency)
		require.Len(t, q.discounts, tc.n)
	}

	_, err := quoteOrderCoupons(&orderCouponSelection{coupons: faces(1), settings: st}, "CNY", 0)
	requireAppErrReason(t, err, "COUPON_NOT_APPLICABLE")
	_, err = quoteOrderCoupons(&orderCouponSelection{coupons: faces(1), settings: st}, "EUR", 0)
	requireAppErrReason(t, err, "COUPON_NOT_APPLICABLE")

	// 汇率小数多：每张四舍五入 2 位，合计 = 张数×面额×汇率 四舍五入，余差落在最后一张。
	st.HKDPerUSD = 7.1234
	q, err := quoteOrderCoupons(&orderCouponSelection{coupons: faces(3), settings: st}, "HKD", 0)
	require.NoError(t, err)
	require.InDelta(t, 106.85, q.total, 1e-9)
	require.InDelta(t, 35.62, q.discounts[0], 1e-9)
	require.InDelta(t, 35.62, q.discounts[1], 1e-9)
	require.InDelta(t, 35.61, q.discounts[2], 1e-9)
}

func TestPriceCreateOrder_NoCouponsMatchesExistingCalculation(t *testing.T) {
	for _, tc := range []struct {
		amount, fee float64
		currency    string
		orderType   string
		rate        float64
	}{
		{350, 0, "HKD", payment.OrderTypeSubscription, 0},
		{350, 3, "HKD", payment.OrderTypeSubscription, 7.2},
		{9.99, 0, "CNY", payment.OrderTypeSubscription, 7.15},
		{9.99, 2.5, "CNY", payment.OrderTypeSubscription, 0},
		{100, 1.5, "CNY", payment.OrderTypeBalance, 7.15},
		{20, 0, "USD", payment.OrderTypeSubscription, 7.15},
	} {
		wantStr, want, wantErr := calculateCreateOrderPayAmountForOrderType(tc.amount, tc.fee, tc.currency, tc.orderType, tc.rate)
		gotStr, got, quote, err := priceCreateOrder(tc.amount, tc.fee, tc.currency, tc.orderType, tc.rate, nil)
		require.Equal(t, wantErr, err)
		require.Equal(t, wantStr, gotStr)
		require.Equal(t, want, got)
		require.Nil(t, quote)
	}
}

func TestPriceCreateOrder_WithCoupons(t *testing.T) {
	st := parseReferralSettings(nil)
	sel := func(n int) *orderCouponSelection { return &orderCouponSelection{coupons: faces(n), settings: st} }

	s, pay, q, err := priceCreateOrder(350, 0, "HKD", payment.OrderTypeSubscription, 0, sel(3))
	require.NoError(t, err)
	require.Equal(t, "232.70", s)
	require.InDelta(t, 232.70, pay, 1e-9)
	require.InDelta(t, 117.30, q.total, 1e-9)

	// 手续费按抵扣后的基数计算
	wantStr, want, err := calculateCreateOrderPayAmount(232.70, 3, "HKD")
	require.NoError(t, err)
	s, pay, _, err = priceCreateOrder(350, 3, "HKD", payment.OrderTypeSubscription, 0, sel(3))
	require.NoError(t, err)
	require.Equal(t, wantStr, s)
	require.Equal(t, want, pay)

	// CNY：先按既有汇率换算套餐价，再减人民币抵扣（不重复换算）
	s, pay, q, err = priceCreateOrder(50, 0, "CNY", payment.OrderTypeSubscription, 7.2, sel(1))
	require.NoError(t, err)
	require.Equal(t, "324.00", s)
	require.InDelta(t, 324, pay, 1e-9)
	require.InDelta(t, 36, q.total, 1e-9)

	// 抵扣后必须 > 0
	_, _, _, err = priceCreateOrder(39.10, 0, "HKD", payment.OrderTypeSubscription, 0, sel(1))
	requireAppErrReason(t, err, "COUPON_NOT_APPLICABLE")
	_, _, _, err = priceCreateOrder(30, 0, "HKD", payment.OrderTypeSubscription, 0, sel(1))
	requireAppErrReason(t, err, "COUPON_NOT_APPLICABLE")

	// 币种不支持
	_, _, _, err = priceCreateOrder(350, 0, "CNY", payment.OrderTypeSubscription, 0, sel(1))
	requireAppErrReason(t, err, "COUPON_NOT_APPLICABLE")
}

func TestLoadOrderCoupons_Validation(t *testing.T) {
	f := newCouponOrderFixture(t)
	a, b, c, d := f.avail(), f.avail(), f.avail(), f.avail()

	sel, err := f.ps.loadOrderCoupons(f.ctx, f.req())
	require.NoError(t, err)
	require.Nil(t, sel, "未传券不用券")

	sel, err = f.ps.loadOrderCoupons(f.ctx, f.req(a.ID, b.ID, c.ID))
	require.NoError(t, err)
	require.Len(t, sel.coupons, 3)
	require.Equal(t, []int64{a.ID, b.ID, c.ID}, []int64{sel.coupons[0].ID, sel.coupons[1].ID, sel.coupons[2].ID})

	balance := f.req(a.ID)
	balance.OrderType = payment.OrderTypeBalance
	_, err = f.ps.loadOrderCoupons(f.ctx, balance)
	requireAppErrReason(t, err, "COUPON_NOT_APPLICABLE")

	_, err = f.ps.loadOrderCoupons(f.ctx, f.req(a.ID, b.ID, c.ID, d.ID))
	requireAppErrReason(t, err, "COUPON_LIMIT_EXCEEDED")

	f.setting.values[SettingKeyReferralMaxCouponsPerOrder] = "2"
	_, err = f.ps.loadOrderCoupons(f.ctx, f.req(a.ID, b.ID, c.ID))
	requireAppErrReason(t, err, "COUPON_LIMIT_EXCEEDED")
	delete(f.setting.values, SettingKeyReferralMaxCouponsPerOrder)

	_, err = f.ps.loadOrderCoupons(f.ctx, f.req(a.ID, a.ID))
	requireAppErrReason(t, err, "COUPON_INVALID")

	other := f.coupon(f.newUser(), SubscriptionCouponStatusAvailable, f.now.Add(time.Hour))
	expired := f.coupon(f.buyer, SubscriptionCouponStatusAvailable, f.now)
	reserved := f.coupon(f.buyer, SubscriptionCouponStatusReserved, f.now.Add(time.Hour))
	used := f.coupon(f.buyer, SubscriptionCouponStatusUsed, f.now.Add(time.Hour))
	void := f.coupon(f.buyer, SubscriptionCouponStatusVoid, f.now.Add(time.Hour))
	for name, id := range map[string]int64{"他人的券": other.ID, "已到期": expired.ID, "预占中": reserved.ID,
		"已用": used.ID, "已作废": void.ID, "不存在": 987654, "非法 id": 0} {
		_, err = f.ps.loadOrderCoupons(f.ctx, f.req(a.ID, id))
		requireAppErrReason(t, err, "COUPON_INVALID")
		_ = name
	}

	_, err = (&PaymentService{entClient: f.c}).loadOrderCoupons(f.ctx, f.req(a.ID))
	requireAppErrReason(t, err, "COUPON_NOT_APPLICABLE")
}

// ---- 建单预占 ----

func TestCreateOrderInTx_ReservesCoupons(t *testing.T) {
	f := newCouponOrderFixture(t)
	a, b, c := f.avail(), f.avail(), f.avail()
	o := f.createOrder(a.ID, b.ID, c.ID)

	require.Equal(t, 350.0, o.Amount, "amount 仍为套餐面额")
	require.InDelta(t, 117.30, o.DiscountAmount, 1e-9)
	require.InDelta(t, 232.70, o.PayAmount, 1e-9)
	for _, cp := range []*dbent.SubscriptionCoupon{a, b, c} {
		got := f.get(cp)
		require.Equal(t, SubscriptionCouponStatusReserved, got.Status)
		require.Equal(t, o.ID, *got.OrderID)
		require.InDelta(t, 39.10, *got.DiscountAmount, 1e-9)
		require.Equal(t, "HKD", *got.DiscountCurrency)
		require.NotNil(t, got.ReservedAt)
	}
	require.Len(t, f.audits(o.ID, "COUPON_RESERVED"), 1)
}

func TestCreateOrderInTx_WithoutCouponsHasZeroDiscount(t *testing.T) {
	f := newCouponOrderFixture(t)
	req, pay, err := f.quote(f.req())
	require.NoError(t, err)
	_, wantPay, _ := calculateCreateOrderPayAmountForOrderType(350, 0, "HKD", payment.OrderTypeSubscription, 0)
	require.Equal(t, wantPay, pay)
	o, err := f.insert(req, pay)
	require.NoError(t, err)
	require.Equal(t, 0.0, o.DiscountAmount)
	require.Equal(t, wantPay, o.PayAmount)
	require.Equal(t, 350.0, o.Amount)
	require.Empty(t, f.audits(o.ID, "COUPON_RESERVED"))
}

func TestCreateOrderInTx_ConcurrentReserveOnlyOneSucceeds(t *testing.T) {
	f := newCouponOrderFixture(t)
	a, b := f.avail(), f.avail()
	// 两单都在建单前通过了校验（并发），随后先后进入建单事务。
	r1, pay1, err := f.quote(f.req(a.ID))
	require.NoError(t, err)
	r2, pay2, err := f.quote(f.req(b.ID, a.ID))
	require.NoError(t, err)

	o1, err := f.insert(r1, pay1)
	require.NoError(t, err)
	_, err = f.insert(r2, pay2)
	requireAppErrReason(t, err, "COUPON_INVALID")

	require.Equal(t, 1, f.c.PaymentOrder.Query().CountX(f.ctx), "第二单整体回滚，不建订单")
	require.Equal(t, o1.ID, *f.get(a).OrderID)
	gotB := f.get(b)
	require.Equal(t, SubscriptionCouponStatusAvailable, gotB.Status, "同事务内已预占的另一张券随之回滚")
	require.Nil(t, gotB.OrderID)
}

// ---- 释放 ----

func TestCancelOrder_ReleasesCouponsAndExpiresOverdue(t *testing.T) {
	f := newCouponOrderFixture(t)
	a := f.avail()
	soon := f.coupon(f.buyer, SubscriptionCouponStatusAvailable, f.now.Add(time.Minute))
	o := f.createOrder(a.ID, soon.ID)

	f.now = f.now.Add(2 * time.Minute) // soon 在订单挂起期间到期
	_, err := f.ps.cancelCore(f.ctx, o, OrderStatusCancelled, "user:1", "user cancelled order")
	require.NoError(t, err)

	gotA := f.get(a)
	require.Equal(t, SubscriptionCouponStatusAvailable, gotA.Status)
	require.Nil(t, gotA.OrderID)
	require.Nil(t, gotA.DiscountAmount)
	require.Nil(t, gotA.DiscountCurrency)
	require.Nil(t, gotA.ReservedAt)
	require.Equal(t, SubscriptionCouponStatusExpired, f.get(soon).Status)
}

func TestExpireTimedOutOrders_ReleasesCoupons(t *testing.T) {
	f := newCouponOrderFixture(t)
	a := f.avail()
	o := f.createOrder(a.ID)
	f.c.PaymentOrder.UpdateOneID(o.ID).SetExpiresAt(time.Now().Add(-time.Minute)).ExecX(f.ctx)

	n, err := f.ps.ExpireTimedOutOrders(f.ctx)
	require.NoError(t, err)
	require.Equal(t, 1, n)
	require.Equal(t, SubscriptionCouponStatusAvailable, f.get(a).Status)
}

func TestCancelCore_NotPendingDoesNotReleaseCoupons(t *testing.T) {
	f := newCouponOrderFixture(t)
	a := f.avail()
	o := f.createOrder(a.ID)
	f.c.PaymentOrder.UpdateOneID(o.ID).SetStatus(OrderStatusPaid).ExecX(f.ctx)

	_, err := f.ps.cancelCore(f.ctx, o, OrderStatusCancelled, "user:1", "user cancelled order")
	require.NoError(t, err)
	require.Equal(t, SubscriptionCouponStatusReserved, f.get(a).Status, "已付款订单的券不释放")
}

func TestMarkCreateOrderFailed_ReleasesCoupons(t *testing.T) {
	f := newCouponOrderFixture(t)
	a := f.avail()
	o := f.createOrder(a.ID)

	f.ps.markCreateOrderFailed(f.ctx, o)
	require.Equal(t, OrderStatusFailed, f.c.PaymentOrder.GetX(f.ctx, o.ID).Status)
	require.Equal(t, SubscriptionCouponStatusAvailable, f.get(a).Status)
}

// ---- 核销 ----

func TestConsumeOrderCoupons_MarksUsed(t *testing.T) {
	f := newCouponOrderFixture(t)
	a, b := f.avail(), f.avail()
	o := f.createOrder(a.ID, b.ID)
	f.now = f.now.Add(61 * 24 * time.Hour) // 预占期间到期的券，订单完成时照常核销

	f.ps.consumeOrderCoupons(f.ctx, o)
	for _, cp := range []*dbent.SubscriptionCoupon{a, b} {
		got := f.get(cp)
		require.Equal(t, SubscriptionCouponStatusUsed, got.Status)
		require.Equal(t, o.ID, *got.OrderID)
		require.NotNil(t, got.UsedAt)
	}
	require.Empty(t, f.audits(o.ID, "COUPON_REUSED"))

	// 幂等
	f.ps.consumeOrderCoupons(f.ctx, o)
	require.Equal(t, 2, f.c.SubscriptionCoupon.Query().Where(subscriptioncoupon.StatusEQ(SubscriptionCouponStatusUsed)).CountX(f.ctx))
}

func TestExecuteSubscriptionFulfillment_ConsumesCoupons(t *testing.T) {
	f := newCouponOrderFixture(t)
	a := f.avail()
	o := f.createOrder(a.ID)
	f.c.PaymentOrder.UpdateOneID(o.ID).SetStatus(OrderStatusPaid).SetPlanID(99).SetSubscriptionGroupID(7).
		SetSubscriptionDays(30).ExecX(f.ctx)
	group := &Group{ID: 7, Status: payment.EntityStatusActive, SubscriptionType: SubscriptionTypeSubscription}
	f.ps.groupRepo = &subscriptionGroupRepoStub{group: group}
	f.ps.subscriptionSvc = NewSubscriptionService(&subscriptionGroupRepoStub{group: group}, newSubscriptionUserSubRepoStub(), nil, nil, nil)

	require.NoError(t, f.ps.ExecuteSubscriptionFulfillment(f.ctx, o.ID))
	require.Equal(t, OrderStatusCompleted, f.c.PaymentOrder.GetX(f.ctx, o.ID).Status)
	require.Equal(t, SubscriptionCouponStatusUsed, f.get(a).Status)
}

func TestConsumeOrderCoupons_NoCouponOrderUntouched(t *testing.T) {
	f := newCouponOrderFixture(t)
	a := f.avail()
	req, pay, err := f.quote(f.req())
	require.NoError(t, err)
	o, err := f.insert(req, pay)
	require.NoError(t, err)
	f.ps.consumeOrderCoupons(f.ctx, o)
	f.ps.releaseOrderCoupons(f.ctx, o)
	require.Equal(t, SubscriptionCouponStatusAvailable, f.get(a).Status)
}

// ---- 迟到回调救回 ----

func TestLateRevival_ReattachesFreeCouponsAndAuditsReused(t *testing.T) {
	f := newCouponOrderFixture(t)
	a, b, c := f.avail(), f.avail(), f.avail()
	o := f.createOrder(a.ID, b.ID, c.ID)
	_, err := f.ps.cancelCore(f.ctx, o, OrderStatusCancelled, "user:1", "user cancelled order")
	require.NoError(t, err)

	// 取消后：a 被另一单预占，c 已到期（到期任务置 expired），b 仍可用。
	other := f.createOrder(a.ID)
	f.c.SubscriptionCoupon.UpdateOneID(c.ID).SetStatus(SubscriptionCouponStatusExpired).ExecX(f.ctx)

	// 迟到的支付成功回调：订单被救回，履约照常（这里没有订阅分组，履约本身报错，与券无关）。
	_ = f.ps.toPaid(f.ctx, f.c.PaymentOrder.GetX(f.ctx, o.ID), "late-trade", o.PayAmount, payment.TypeAlipay)
	require.Equal(t, OrderStatusPaid, f.c.PaymentOrder.GetX(f.ctx, o.ID).Status)

	gotB := f.get(b)
	require.Equal(t, SubscriptionCouponStatusReserved, gotB.Status, "未被占用的券重新挂回本单")
	require.Equal(t, o.ID, *gotB.OrderID)
	require.InDelta(t, 39.10, *gotB.DiscountAmount, 1e-9)
	require.Equal(t, other.ID, *f.get(a).OrderID, "别人的预占不受影响")

	reused := f.audits(o.ID, "COUPON_REUSED")
	require.Len(t, reused, 1)
	require.Contains(t, reused[0].Detail, strconv.FormatInt(a.ID, 10))
	require.Contains(t, reused[0].Detail, strconv.FormatInt(c.ID, 10))

	// 完成核销：b → used；a、c 不变，审计不重复写。
	f.ps.consumeOrderCoupons(f.ctx, f.c.PaymentOrder.GetX(f.ctx, o.ID))
	require.Equal(t, SubscriptionCouponStatusUsed, f.get(b).Status)
	require.Equal(t, SubscriptionCouponStatusReserved, f.get(a).Status)
	require.Equal(t, other.ID, *f.get(a).OrderID)
	require.Equal(t, SubscriptionCouponStatusExpired, f.get(c).Status)
	require.Len(t, f.audits(o.ID, "COUPON_REUSED"), 1)
}

func TestConsume_ReattachesReleasedCouponWithoutRevival(t *testing.T) {
	// 建单失败（FAILED，券已释放）后网关仍回调支付成功：履约时直接把仍可用的券核销到本单。
	f := newCouponOrderFixture(t)
	a, b := f.avail(), f.avail()
	o := f.createOrder(a.ID, b.ID)
	f.ps.markCreateOrderFailed(f.ctx, o)
	f.c.SubscriptionCoupon.UpdateOneID(b.ID).SetStatus(SubscriptionCouponStatusUsed).SetOrderID(424242).ExecX(f.ctx)

	f.ps.consumeOrderCoupons(f.ctx, o)
	gotA := f.get(a)
	require.Equal(t, SubscriptionCouponStatusUsed, gotA.Status)
	require.Equal(t, o.ID, *gotA.OrderID)
	reused := f.audits(o.ID, "COUPON_REUSED")
	require.Len(t, reused, 1)
	require.Contains(t, reused[0].Detail, "424242")
}

// ---- 响应 ----

func TestBuildCreateOrderResponse_IncludesDiscount(t *testing.T) {
	resp := buildCreateOrderResponse(&dbent.PaymentOrder{ID: 1, Amount: 350, DiscountAmount: 39.1, PayAmount: 310.9},
		CreateOrderRequest{}, 310.9, &payment.InstanceSelection{}, &payment.CreatePaymentResponse{}, payment.CreatePaymentResultOrderCreated)
	require.InDelta(t, 39.1, resp.DiscountAmount, 1e-9)
}

func TestBuildWeChatPaymentOAuthStartURL_CarriesCouponIDs(t *testing.T) {
	u, err := buildWeChatPaymentOAuthStartURL(CreateOrderRequest{PaymentType: payment.TypeWxpay,
		OrderType: payment.OrderTypeSubscription, PlanID: 3, CouponIDs: []int64{11, 12}}, "snsapi_base")
	require.NoError(t, err)
	require.Contains(t, u, "coupon_ids=11%2C12")

	u, err = buildWeChatPaymentOAuthStartURL(CreateOrderRequest{PaymentType: payment.TypeWxpay, Amount: 12.5}, "snsapi_base")
	require.NoError(t, err)
	require.NotContains(t, u, "coupon_ids")
}

// ---- Fix round 1 ----

func TestLoadOrderCoupons_SortsIDsAscending(t *testing.T) {
	f := newCouponOrderFixture(t)
	a, b, c := f.avail(), f.avail(), f.avail()
	sel, err := f.ps.loadOrderCoupons(f.ctx, f.req(c.ID, a.ID, b.ID))
	require.NoError(t, err)
	require.Equal(t, []int64{a.ID, b.ID, c.ID}, []int64{sel.coupons[0].ID, sel.coupons[1].ID, sel.coupons[2].ID})

	o := f.createOrder(c.ID, a.ID, b.ID)
	require.InDelta(t, 117.30, o.DiscountAmount, 1e-9)
	for _, cp := range []*dbent.SubscriptionCoupon{a, b, c} {
		require.Equal(t, o.ID, *f.get(cp).OrderID)
	}
}

func TestCreateOrderPricing_ProvisionalCurrencyUnsupportedFinalHKDApplies(t *testing.T) {
	sel := &orderCouponSelection{coupons: faces(1), settings: parseReferralSettings(nil)}
	// 方法币种回落为 CNY 且未配置订阅汇率：暂定价不用券、不报错，供选实例用。
	s, pay, quote, err := priceCreateOrderProvisional(350, 0, "CNY", payment.OrderTypeSubscription, 0, sel)
	require.NoError(t, err)
	require.Nil(t, quote)
	require.Equal(t, "350.00", s)
	require.InDelta(t, 350, pay, 1e-9)

	// 最终实例为 HKD：按 HKD 计算并校验抵扣。
	s, pay, quote, err = priceCreateOrderFinal(350, 0, "CNY", "HKD", payment.OrderTypeSubscription, 0, sel, s, pay, quote)
	require.NoError(t, err)
	require.NotNil(t, quote)
	require.Equal(t, "HKD", quote.currency)
	require.Equal(t, "310.90", s)
	require.InDelta(t, 310.90, pay, 1e-9)

	// 最终币种仍为不支持的 CNY：此时才拒绝。
	ps, pp, pq, err := priceCreateOrderProvisional(350, 0, "CNY", payment.OrderTypeSubscription, 0, sel)
	require.NoError(t, err)
	_, _, _, err = priceCreateOrderFinal(350, 0, "CNY", "CNY", payment.OrderTypeSubscription, 0, sel, ps, pp, pq)
	requireAppErrReason(t, err, "COUPON_NOT_APPLICABLE")
}

func TestCreateOrderPricing_NoCouponsUnchanged(t *testing.T) {
	ws, w, _ := calculateCreateOrderPayAmountForOrderType(9.99, 2.5, "CNY", payment.OrderTypeSubscription, 7.15)
	s, pay, q, err := priceCreateOrderProvisional(9.99, 2.5, "CNY", payment.OrderTypeSubscription, 7.15, nil)
	require.NoError(t, err)
	require.Nil(t, q)
	require.Equal(t, ws, s)
	require.Equal(t, w, pay)
	// 币种相同、无券：沿用暂定结果
	s2, pay2, q2, err := priceCreateOrderFinal(9.99, 2.5, "CNY", "CNY", payment.OrderTypeSubscription, 7.15, nil, s, pay, q)
	require.NoError(t, err)
	require.Equal(t, s, s2)
	require.Equal(t, pay, pay2)
	require.Nil(t, q2)
	// 币种不同、无券：与原逻辑一样按所选币种重算
	ws, w, _ = calculateCreateOrderPayAmountForOrderType(9.99, 2.5, "USD", payment.OrderTypeSubscription, 7.15)
	s3, pay3, _, err := priceCreateOrderFinal(9.99, 2.5, "CNY", "USD", payment.OrderTypeSubscription, 7.15, nil, s, pay, q)
	require.NoError(t, err)
	require.Equal(t, ws, s3)
	require.Equal(t, w, pay3)
}

func TestFulfillmentMarkFailed_LeavesCouponsReserved(t *testing.T) {
	f := newCouponOrderFixture(t)
	a := f.avail()
	o := f.createOrder(a.ID)
	f.c.PaymentOrder.UpdateOneID(o.ID).SetStatus(OrderStatusPaid).SetPaidAt(f.now).SetPlanID(99).
		SetSubscriptionGroupID(7).SetSubscriptionDays(30).ExecX(f.ctx)
	f.ps.groupRepo = &subscriptionGroupRepoStub{group: &Group{ID: 7, Status: "disabled", SubscriptionType: SubscriptionTypeSubscription}}

	require.Error(t, f.ps.ExecuteSubscriptionFulfillment(f.ctx, o.ID))
	require.Equal(t, OrderStatusFailed, f.c.PaymentOrder.GetX(f.ctx, o.ID).Status)
	got := f.get(a)
	require.Equal(t, SubscriptionCouponStatusReserved, got.Status, "已付款订单履约失败可重试，券不释放")
	require.Equal(t, o.ID, *got.OrderID)
}

// stuckOrder 建一张带券订单并把订单置为 status，券的 reserved_at 回拨到 grace 之前。
func (f *couponOrderFixture) stuckOrder(status string, paid bool, coupons ...*dbent.SubscriptionCoupon) *dbent.PaymentOrder {
	ids := make([]int64, len(coupons))
	for i, c := range coupons {
		ids[i] = c.ID
	}
	o := f.createOrder(ids...)
	upd := f.c.PaymentOrder.UpdateOneID(o.ID).SetStatus(status)
	if paid {
		upd = upd.SetPaidAt(f.now.Add(-time.Hour))
	}
	// 网关会话早已过了 expires_at+24h 的宽限，CANCELLED/EXPIRED 的券可被清扫。
	upd = upd.SetExpiresAt(f.now.Add(-referralGatewaySessionGrace - time.Hour))
	upd.ExecX(f.ctx)
	f.c.SubscriptionCoupon.Update().Where(subscriptioncoupon.OrderIDEQ(o.ID)).SetReservedAt(f.now.Add(-10 * time.Minute)).ExecX(f.ctx)
	return o
}

func TestSweepStuckCoupons(t *testing.T) {
	f := newCouponOrderFixture(t)
	cancelled, expiredOrder, failedUnpaid := f.avail(), f.avail(), f.avail()
	overdue := f.coupon(f.buyer, SubscriptionCouponStatusAvailable, f.now.Add(time.Minute))
	failedPaid, pending, completed, refunded := f.avail(), f.avail(), f.avail(), f.avail()
	fresh := f.avail()

	f.stuckOrder(OrderStatusCancelled, false, cancelled, overdue)
	f.stuckOrder(OrderStatusExpired, false, expiredOrder)
	f.stuckOrder(OrderStatusFailed, false, failedUnpaid)
	failedPaidOrder := f.stuckOrder(OrderStatusFailed, true, failedPaid)
	f.stuckOrder(OrderStatusPending, false, pending)
	completedOrder := f.stuckOrder(OrderStatusCompleted, true, completed)
	refundedOrder := f.stuckOrder(OrderStatusRefunded, true, refunded)
	// 刚预占（grace 内）的券即使订单已取消也不动，避免与进行中的状态迁移竞争
	freshOrder := f.createOrder(fresh.ID)
	f.c.PaymentOrder.UpdateOneID(freshOrder.ID).SetStatus(OrderStatusCancelled).
		SetExpiresAt(f.now.Add(-referralGatewaySessionGrace - time.Hour)).ExecX(f.ctx)
	f.c.SubscriptionCoupon.UpdateOneID(fresh.ID).SetReservedAt(f.now.Add(-time.Minute)).ExecX(f.ctx)

	f.now = f.now.Add(2 * time.Minute) // overdue 已过期
	res, err := f.rs.SweepStuckCoupons(f.ctx, f.now)
	require.NoError(t, err)
	require.Equal(t, CouponSweepResult{Released: 3, Expired: 1, Used: 2}, res)

	for _, c := range []*dbent.SubscriptionCoupon{cancelled, expiredOrder, failedUnpaid} {
		got := f.get(c)
		require.Equal(t, SubscriptionCouponStatusAvailable, got.Status)
		require.Nil(t, got.OrderID)
	}
	require.Equal(t, SubscriptionCouponStatusExpired, f.get(overdue).Status)
	require.Equal(t, SubscriptionCouponStatusReserved, f.get(failedPaid).Status, "已付款的 FAILED 订单不释放")
	require.Equal(t, failedPaidOrder.ID, *f.get(failedPaid).OrderID)
	require.Equal(t, SubscriptionCouponStatusReserved, f.get(pending).Status)
	require.Equal(t, SubscriptionCouponStatusReserved, f.get(fresh).Status)
	for c, oid := range map[*dbent.SubscriptionCoupon]int64{completed: completedOrder.ID, refunded: refundedOrder.ID} {
		got := f.get(c)
		require.Equal(t, SubscriptionCouponStatusUsed, got.Status)
		require.Equal(t, oid, *got.OrderID)
		require.NotNil(t, got.UsedAt)
	}

	// 幂等
	res, err = f.rs.SweepStuckCoupons(f.ctx, f.now)
	require.NoError(t, err)
	require.Equal(t, CouponSweepResult{}, res)
}

func TestReferralScheduler_TickSweepsStuckCouponsEvenWhenDisabled(t *testing.T) {
	f := newCouponOrderFixture(t)
	a := f.avail()
	f.stuckOrder(OrderStatusCancelled, false, a)
	f.setting.values[SettingKeyReferralEnabled] = "false"
	s := NewReferralScheduler(f.rs, nil, nil, time.Minute)
	s.now = func() time.Time { return f.now }
	s.tick(f.ctx)
	require.Equal(t, SubscriptionCouponStatusAvailable, f.get(a).Status)
}

// ---- 取消后迟到支付（B1）：仅在网关确认关单后立即释放券 ----

// nonCancelableProvider 不实现 CancelableProvider 的网关。
type nonCancelableProvider struct{ inner *paymentOrderLifecycleQueryProvider }

func (p nonCancelableProvider) Name() string                          { return p.inner.Name() }
func (p nonCancelableProvider) ProviderKey() string                   { return p.inner.ProviderKey() }
func (p nonCancelableProvider) SupportedTypes() []payment.PaymentType { return p.inner.SupportedTypes() }
func (p nonCancelableProvider) CreatePayment(ctx context.Context, r payment.CreatePaymentRequest) (*payment.CreatePaymentResponse, error) {
	return p.inner.CreatePayment(ctx, r)
}
func (p nonCancelableProvider) QueryOrder(ctx context.Context, tradeNo string) (*payment.QueryOrderResponse, error) {
	return p.inner.QueryOrder(ctx, tradeNo)
}
func (p nonCancelableProvider) VerifyNotification(ctx context.Context, raw string, h map[string]string) (*payment.PaymentNotification, error) {
	return p.inner.VerifyNotification(ctx, raw, h)
}
func (p nonCancelableProvider) Refund(ctx context.Context, r payment.RefundRequest) (*payment.RefundResponse, error) {
	return p.inner.Refund(ctx, r)
}

// gatewayOrder 建一张带券、已有网关会话（payment_type=alipay）的订单，并给 PaymentService 挂上网关 prov。
func (f *couponOrderFixture) gatewayOrder(prov payment.Provider, coupons ...*dbent.SubscriptionCoupon) *dbent.PaymentOrder {
	ids := make([]int64, len(coupons))
	for i, c := range coupons {
		ids[i] = c.ID
	}
	o := f.createOrder(ids...)
	f.c.PaymentOrder.UpdateOneID(o.ID).SetPaymentType(payment.TypeAlipay).ExecX(f.ctx)
	reg := payment.NewRegistry()
	reg.Register(prov)
	f.ps.registry = reg
	f.ps.providersLoaded = true
	return f.c.PaymentOrder.GetX(f.ctx, o.ID)
}

func pendingQueryProvider() *paymentOrderLifecycleQueryProvider {
	return &paymentOrderLifecycleQueryProvider{resp: &payment.QueryOrderResponse{Status: payment.ProviderStatusPending}}
}

func TestCancelCore_CancelConfirmedReleasesCouponsImmediately(t *testing.T) {
	f := newCouponOrderFixture(t)
	a := f.avail()
	prov := pendingQueryProvider()
	o := f.gatewayOrder(prov, a)

	outcome, err := f.ps.cancelCore(f.ctx, o, OrderStatusCancelled, "user:1", "user cancelled order")
	require.NoError(t, err)
	require.Equal(t, checkPaidResultCancelled, outcome)
	require.Equal(t, 1, prov.cancelCalls)
	require.Equal(t, SubscriptionCouponStatusAvailable, f.get(a).Status, "网关确认关单后立即释放")
}

func TestCancelCore_CancelFailedKeepsCouponsReserved(t *testing.T) {
	f := newCouponOrderFixture(t)
	a := f.avail()
	prov := pendingQueryProvider()
	prov.cancelErr = errors.New("stripe: cannot cancel")
	o := f.gatewayOrder(prov, a)

	_, err := f.ps.cancelCore(f.ctx, o, OrderStatusCancelled, "user:1", "user cancelled order")
	require.NoError(t, err)
	require.Equal(t, OrderStatusCancelled, f.c.PaymentOrder.GetX(f.ctx, o.ID).Status)
	got := f.get(a)
	require.Equal(t, SubscriptionCouponStatusReserved, got.Status, "关单未确认：会话可能仍可支付，券保持预占")
	require.Equal(t, o.ID, *got.OrderID)
}

func TestCancelCore_NonCancelableProviderKeepsCouponsReserved(t *testing.T) {
	f := newCouponOrderFixture(t)
	a := f.avail()
	o := f.gatewayOrder(nonCancelableProvider{inner: pendingQueryProvider()}, a)

	_, err := f.ps.cancelCore(f.ctx, o, OrderStatusCancelled, "user:1", "user cancelled order")
	require.NoError(t, err)
	require.Equal(t, SubscriptionCouponStatusReserved, f.get(a).Status)
}

func TestCancelCore_QueryFailedKeepsCouponsReserved(t *testing.T) {
	f := newCouponOrderFixture(t)
	a := f.avail()
	prov := pendingQueryProvider()
	prov.queryErr = errors.New("connection reset")
	o := f.gatewayOrder(prov, a)

	_, err := f.ps.cancelCore(f.ctx, o, OrderStatusCancelled, "user:1", "user cancelled order")
	require.NoError(t, err)
	require.Equal(t, OrderStatusCancelled, f.c.PaymentOrder.GetX(f.ctx, o.ID).Status)
	require.Zero(t, prov.cancelCalls)
	require.Equal(t, SubscriptionCouponStatusReserved, f.get(a).Status)
}

func TestSweepStuckCoupons_UnconfirmedCancelWaitsForSessionGrace(t *testing.T) {
	f := newCouponOrderFixture(t)
	a := f.avail()
	prov := pendingQueryProvider()
	prov.cancelErr = errors.New("cannot cancel")
	o := f.gatewayOrder(prov, a)
	expiresAt := f.now.Add(30 * time.Minute)
	f.c.PaymentOrder.UpdateOneID(o.ID).SetExpiresAt(expiresAt).ExecX(f.ctx)
	_, err := f.ps.cancelCore(f.ctx, f.c.PaymentOrder.GetX(f.ctx, o.ID), OrderStatusCancelled, "user:1", "user cancelled order")
	require.NoError(t, err)

	// reserved_at 早已超过 5 分钟，但未到 expires_at+24h：不释放。
	f.now = expiresAt.Add(referralGatewaySessionGrace - time.Second)
	res, err := f.rs.SweepStuckCoupons(f.ctx, f.now)
	require.NoError(t, err)
	require.Equal(t, CouponSweepResult{}, res)
	require.Equal(t, SubscriptionCouponStatusReserved, f.get(a).Status)

	f.now = expiresAt.Add(referralGatewaySessionGrace)
	res, err = f.rs.SweepStuckCoupons(f.ctx, f.now)
	require.NoError(t, err)
	require.Equal(t, CouponSweepResult{Released: 1}, res)
	require.Equal(t, SubscriptionCouponStatusAvailable, f.get(a).Status)
}

func TestLatePaymentWithinGrace_ConsumesReservedCouponsWithoutReuse(t *testing.T) {
	f := newCouponOrderFixture(t)
	a, b := f.avail(), f.avail()
	prov := pendingQueryProvider()
	prov.cancelErr = errors.New("cannot cancel")
	o := f.gatewayOrder(prov, a, b)
	_, err := f.ps.cancelCore(f.ctx, o, OrderStatusCancelled, "user:1", "user cancelled order")
	require.NoError(t, err)

	// 券仍预占在本单，别人拿不到。
	_, _, err = f.quote(f.req(a.ID))
	requireAppErrReason(t, err, CouponErrInvalid)

	_ = f.ps.toPaid(f.ctx, f.c.PaymentOrder.GetX(f.ctx, o.ID), "late-trade", o.PayAmount, payment.TypeAlipay)
	require.Equal(t, OrderStatusPaid, f.c.PaymentOrder.GetX(f.ctx, o.ID).Status)
	f.ps.consumeOrderCoupons(f.ctx, f.c.PaymentOrder.GetX(f.ctx, o.ID))
	for _, c := range []*dbent.SubscriptionCoupon{a, b} {
		got := f.get(c)
		require.Equal(t, SubscriptionCouponStatusUsed, got.Status)
		require.Equal(t, o.ID, *got.OrderID)
	}
	require.Empty(t, f.audits(o.ID, "COUPON_REUSED"))
}
