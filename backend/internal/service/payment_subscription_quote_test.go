//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/paymentorder"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/stretchr/testify/require"
)

// quoteTestLoadBalancer 固定返回一个 HKD 网关实例（Airwallex 配置缺密钥：建单后调用网关必然失败，订单留存为 FAILED，
// 用于比对报价与真实建单写入的 pay_amount）。
type quoteTestLoadBalancer struct{ currency string }

func (quoteTestLoadBalancer) GetInstanceConfig(context.Context, int64) (map[string]string, error) {
	return map[string]string{}, nil
}

func (lb quoteTestLoadBalancer) SelectInstance(context.Context, string, payment.PaymentType, payment.Strategy, float64) (*payment.InstanceSelection, error) {
	return &payment.InstanceSelection{InstanceID: "1", ProviderKey: payment.TypeAirwallex,
		Config: map[string]string{"currency": lb.currency}}, nil
}

type quoteFixture struct {
	*couponOrderFixture
	plan *dbent.SubscriptionPlan
}

func newQuoteFixture(t *testing.T, currency string) *quoteFixture {
	f := newCouponOrderFixture(t)
	f.setting.values[SettingPaymentEnabled] = "true"
	f.setting.values[SettingRechargeFeeRate] = "1.5"
	plan, err := f.c.SubscriptionPlan.Create().SetGroupID(7).SetName("Standard").SetPrice(350).Save(f.ctx)
	require.NoError(t, err)
	f.ps.configService = &PaymentConfigService{entClient: f.c, settingRepo: f.setting}
	f.ps.loadBalancer = quoteTestLoadBalancer{currency: currency}
	f.ps.groupRepo = &subscriptionGroupRepoStub{group: &Group{ID: 7, Status: payment.EntityStatusActive, SubscriptionType: SubscriptionTypeSubscription}}
	f.ps.userRepo = &mockUserRepo{getByIDUser: &User{ID: f.buyer.ID, Email: f.buyer.Email, Status: payment.EntityStatusActive}}
	return &quoteFixture{couponOrderFixture: f, plan: plan}
}

func (f *quoteFixture) quoteReq(ids ...int64) SubscriptionQuoteRequest {
	return SubscriptionQuoteRequest{UserID: f.buyer.ID, PlanID: f.plan.ID, PaymentType: payment.TypeAirwallex, CouponIDs: ids}
}

// createFailedOrder 走完整 CreateOrder：建单（含预占券）后网关创建失败，返回留存的订单。
func (f *quoteFixture) createFailedOrder(ids ...int64) *dbent.PaymentOrder {
	_, err := f.ps.CreateOrder(f.ctx, CreateOrderRequest{UserID: f.buyer.ID, PaymentType: payment.TypeAirwallex,
		OrderType: payment.OrderTypeSubscription, PlanID: f.plan.ID, CouponIDs: ids, ClientIP: "127.0.0.1", SrcHost: "goreach.es"})
	requireAppErrReason(f.t, err, "PAYMENT_PROVIDER_MISCONFIGURED")
	return f.c.PaymentOrder.Query().Where(paymentorder.UserIDEQ(f.buyer.ID)).Order(dbent.Desc(paymentorder.FieldID)).FirstX(f.ctx)
}

func (f *quoteFixture) orderCount() int {
	return f.c.PaymentOrder.Query().Where(paymentorder.UserIDEQ(f.buyer.ID)).CountX(f.ctx)
}

func TestQuoteSubscription_MatchesCreatedOrderWithCoupons(t *testing.T) {
	f := newQuoteFixture(t, "HKD")
	c1, c2, c3 := f.avail(), f.avail(), f.avail()

	q, err := f.ps.QuoteSubscription(f.ctx, f.quoteReq(c3.ID, c1.ID, c2.ID))
	require.NoError(t, err)
	require.Equal(t, "HKD", q.Currency)
	require.Equal(t, 350.0, q.PlanPrice)
	require.Equal(t, 350.0, q.OriginalAmount)
	require.Equal(t, 117.30, q.DiscountAmount)
	require.Equal(t, []int64{c1.ID, c2.ID, c3.ID}, q.CouponsApplied)
	require.Equal(t, 3, q.MaxCoupons)
	require.Equal(t, 5.0, q.CouponFaceUSD)
	// 报价不建单、不预占券
	require.Equal(t, 0, f.orderCount())
	for _, c := range []*dbent.SubscriptionCoupon{c1, c2, c3} {
		require.Equal(t, SubscriptionCouponStatusAvailable, f.get(c).Status)
	}

	o := f.createFailedOrder(c1.ID, c2.ID, c3.ID)
	require.Equal(t, o.PayAmount, q.PayAmount, "报价实付须等于随后同参数建单的 pay_amount")
	require.Equal(t, o.DiscountAmount, q.DiscountAmount)
	require.InDelta(t, q.PayAmount-(q.OriginalAmount-q.DiscountAmount), q.FeeAmount, 1e-9)
	require.Greater(t, q.FeeAmount, 0.0)
}

func TestQuoteSubscription_NoCouponsMatchesCurrentPricing(t *testing.T) {
	f := newQuoteFixture(t, "HKD")
	q, err := f.ps.QuoteSubscription(f.ctx, f.quoteReq())
	require.NoError(t, err)
	_, want, err := calculateCreateOrderPayAmountForOrderType(350, 1.5, "HKD", payment.OrderTypeSubscription, 0)
	require.NoError(t, err)
	require.Equal(t, want, q.PayAmount)
	require.Equal(t, 0.0, q.DiscountAmount)
	require.Empty(t, q.CouponsApplied)
	require.NotNil(t, q.CouponsApplied, "无券时返回空数组而非 null")

	o := f.createFailedOrder()
	require.Equal(t, o.PayAmount, q.PayAmount)
}

func TestQuoteSubscription_CNYConversionMatchesOrder(t *testing.T) {
	f := newQuoteFixture(t, "CNY")
	f.setting.values[SettingSubscriptionUSDToCNYRate] = "7.2"
	f.plan = f.c.SubscriptionPlan.UpdateOne(f.plan).SetPrice(50).SaveX(f.ctx)
	c := f.avail()
	q, err := f.ps.QuoteSubscription(f.ctx, f.quoteReq(c.ID))
	require.NoError(t, err)
	require.Equal(t, "CNY", q.Currency)
	require.Equal(t, 50.0, q.PlanPrice)
	require.Equal(t, 360.0, q.OriginalAmount)
	require.Equal(t, 36.0, q.DiscountAmount)
	o := f.createFailedOrder(c.ID)
	require.Equal(t, o.PayAmount, q.PayAmount)
}

func TestQuoteSubscription_ValidationErrorsMatchCreateOrder(t *testing.T) {
	f := newQuoteFixture(t, "HKD")
	other := f.newUser()
	foreign := f.coupon(other, SubscriptionCouponStatusAvailable, f.now.Add(24*time.Hour))
	used := f.coupon(f.buyer, SubscriptionCouponStatusUsed, f.now.Add(24*time.Hour))
	a, b, c, d := f.avail(), f.avail(), f.avail(), f.avail()

	_, err := f.ps.QuoteSubscription(f.ctx, f.quoteReq(a.ID, b.ID, c.ID, d.ID))
	requireAppErrReason(t, err, CouponErrLimitExceeded)
	_, err = f.ps.QuoteSubscription(f.ctx, f.quoteReq(foreign.ID))
	requireAppErrReason(t, err, CouponErrInvalid)
	_, err = f.ps.QuoteSubscription(f.ctx, f.quoteReq(used.ID))
	requireAppErrReason(t, err, CouponErrInvalid)

	// 不支持的网关币种
	f.ps.loadBalancer = quoteTestLoadBalancer{currency: "EUR"}
	_, err = f.ps.QuoteSubscription(f.ctx, f.quoteReq(a.ID))
	requireAppErrReason(t, err, CouponErrNotApplicable)
	f.ps.loadBalancer = quoteTestLoadBalancer{currency: "HKD"}

	// 抵扣不小于套餐价
	f.plan = f.c.SubscriptionPlan.UpdateOne(f.plan).SetPrice(30).SaveX(f.ctx)
	_, err = f.ps.QuoteSubscription(f.ctx, f.quoteReq(a.ID))
	requireAppErrReason(t, err, CouponErrNotApplicable)

	// 套餐错误与建单相同
	req := f.quoteReq()
	req.PlanID = 9999
	_, err = f.ps.QuoteSubscription(f.ctx, req)
	requireAppErrReason(t, err, "PLAN_NOT_AVAILABLE")
	req.PlanID = 0
	_, err = f.ps.QuoteSubscription(f.ctx, req)
	requireAppErrReason(t, err, "INVALID_INPUT")
	f.c.SubscriptionPlan.UpdateOne(f.plan).SetForSale(false).ExecX(f.ctx)
	_, err = f.ps.QuoteSubscription(f.ctx, f.quoteReq())
	requireAppErrReason(t, err, "PLAN_NOT_AVAILABLE")

	f.setting.values[SettingPaymentEnabled] = "false"
	_, err = f.ps.QuoteSubscription(f.ctx, f.quoteReq())
	requireAppErrReason(t, err, "PAYMENT_DISABLED")
	require.Equal(t, 0, f.orderCount())
}
