package service

import (
	"context"
	"fmt"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/shopspring/decimal"
)

// SubscriptionQuoteRequest 订阅下单前的报价请求（与 CreateOrder 的订阅入参一致，不含续费目标）。
type SubscriptionQuoteRequest struct {
	UserID          int64
	PlanID          int64
	PaymentType     string
	CouponIDs       []int64
	OpenID          string
	IsWeChatBrowser bool
}

// SubscriptionQuote 订阅报价。金额字段除 plan_price / coupon_face_usd 外均为网关币种 currency：
// original_amount = 套餐价换算到网关币种（CNY 按订阅汇率），pay_amount = original_amount − discount_amount + fee_amount。
type SubscriptionQuote struct {
	Currency       string  `json:"currency"`
	PlanPrice      float64 `json:"plan_price"`
	OriginalAmount float64 `json:"original_amount"`
	DiscountAmount float64 `json:"discount_amount"`
	FeeAmount      float64 `json:"fee_amount"`
	PayAmount      float64 `json:"pay_amount"`
	CouponsApplied []int64 `json:"coupons_applied"`
	MaxCoupons     int     `json:"max_coupons"`
	CouponFaceUSD  float64 `json:"coupon_face_usd"`
}

// QuoteSubscription 按与 CreateOrder 相同的计价路径（priceOrderRequest，含选实例与最终币种重算）计算订阅实付，
// 不建单、不预占券。校验错误码与下单一致（PAYMENT_DISABLED、PLAN_NOT_AVAILABLE、COUPON_* 等）。
// 注：轮询策略下选实例会推进负载均衡计数；同一支付方式的实例币种已由 ValidateMethodCurrencyConsistency 保证一致。
func (s *PaymentService) QuoteSubscription(ctx context.Context, in SubscriptionQuoteRequest) (*SubscriptionQuote, error) {
	req := CreateOrderRequest{UserID: in.UserID, PaymentType: in.PaymentType, OrderType: payment.OrderTypeSubscription,
		PlanID: in.PlanID, CouponIDs: in.CouponIDs, OpenID: in.OpenID, IsWeChatBrowser: in.IsWeChatBrowser}
	if normalized := NormalizeVisibleMethod(req.PaymentType); normalized != "" {
		req.PaymentType = normalized
	}
	cfg, err := s.configService.GetPaymentConfig(ctx)
	if err != nil {
		return nil, fmt.Errorf("get payment config: %w", err)
	}
	if !cfg.Enabled {
		return nil, infraerrors.Forbidden("PAYMENT_DISABLED", "payment system is disabled")
	}
	plan, err := s.validateOrderInput(ctx, req, cfg)
	if err != nil {
		return nil, err
	}
	pr, err := s.priceOrderRequest(ctx, req, cfg, plan)
	if err != nil {
		return nil, err
	}
	original := calculateSubscriptionGatewayBaseAmount(pr.limitAmount, cfg.SubscriptionUSDToCNYRate, pr.currency)
	q := &SubscriptionQuote{Currency: pr.currency, PlanPrice: plan.Price, OriginalAmount: original,
		PayAmount: pr.payAmount, CouponsApplied: []int64{}}
	if pr.couponQuote != nil {
		q.DiscountAmount = pr.couponQuote.total
		for _, c := range pr.couponQuote.coupons {
			q.CouponsApplied = append(q.CouponsApplied, c.ID)
		}
	}
	q.FeeAmount = decimal.NewFromFloat(pr.payAmount).
		Sub(decimal.NewFromFloat(original).Sub(decimal.NewFromFloat(q.DiscountAmount))).
		Round(int32(payment.CurrencyMaxFractionDigits(pr.currency))).InexactFloat64()
	if s.referralService != nil {
		st := s.referralService.LoadSettings(ctx)
		q.MaxCoupons, q.CouponFaceUSD = st.MaxCouponsPerOrder, st.CouponFaceUSD
	}
	return q, nil
}
