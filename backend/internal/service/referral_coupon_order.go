package service

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/paymentauditlog"
	"github.com/Wei-Shaw/sub2api/ent/subscriptioncoupon"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/shopspring/decimal"
)

// 用券下单的错误码（前端按 reason 区分提示）。
const (
	CouponErrInvalid       = "COUPON_INVALID"
	CouponErrLimitExceeded = "COUPON_LIMIT_EXCEEDED"
	CouponErrNotApplicable = "COUPON_NOT_APPLICABLE"

	// auditCouponReserved 建单事务内写入，记录本单预占的券与每张抵扣额；
	// 券释放后 order_id 会被清空，迟到回调救回订单时据此找回本单的券。
	auditCouponReserved = "COUPON_RESERVED"
	// auditCouponReused 救回的订单原有券已被他单占用/已失效，平台承担抵扣（每单一条，汇总所有券）。
	auditCouponReused = "COUPON_REUSED"

	couponDiscountDigits = 2
)

// orderCouponSelection 建单前已校验通过的券（属本人、可用、未过期、张数不超上限）。
type orderCouponSelection struct {
	coupons  []*dbent.SubscriptionCoupon
	settings ReferralSettings
}

// orderCouponQuote 按订单最终网关币种计算的抵扣；discounts 与 coupons 一一对应。
type orderCouponQuote struct {
	coupons   []*dbent.SubscriptionCoupon
	currency  string
	total     float64
	discounts []float64
}

// couponReservationRecord 是 COUPON_RESERVED 审计的 detail。
type couponReservationRecord struct {
	Currency       string                  `json:"currency"`
	DiscountAmount float64                 `json:"discount_amount"`
	Coupons        []couponReservationItem `json:"coupons"`
}

type couponReservationItem struct {
	ID       int64   `json:"id"`
	Discount float64 `json:"discount"`
}

func couponError(reason, message string) *infraerrors.ApplicationError {
	return infraerrors.BadRequest(reason, message)
}

func (s *PaymentService) couponNow() time.Time {
	if s.referralService != nil && s.referralService.now != nil {
		return s.referralService.now()
	}
	return time.Now()
}

// loadOrderCoupons 校验下单请求中的券；未传券返回 nil（不用券，原流程不变）。
func (s *PaymentService) loadOrderCoupons(ctx context.Context, req CreateOrderRequest) (*orderCouponSelection, error) {
	if len(req.CouponIDs) == 0 {
		return nil, nil
	}
	if req.OrderType != payment.OrderTypeSubscription {
		return nil, couponError(CouponErrNotApplicable, "coupons can only be used for subscription orders")
	}
	if s.referralService == nil {
		return nil, couponError(CouponErrNotApplicable, "coupons are not available")
	}
	st := s.referralService.LoadSettings(ctx)
	if len(req.CouponIDs) > st.MaxCouponsPerOrder {
		return nil, infraerrors.BadRequest(CouponErrLimitExceeded, "too many coupons for one order").
			WithMetadata(map[string]string{"max": strconv.Itoa(st.MaxCouponsPerOrder)})
	}
	seen := make(map[int64]bool, len(req.CouponIDs))
	for _, id := range req.CouponIDs {
		if id <= 0 || seen[id] {
			return nil, couponError(CouponErrInvalid, "invalid or duplicate coupon")
		}
		seen[id] = true
	}
	rows, err := s.entClient.SubscriptionCoupon.Query().Where(
		subscriptioncoupon.IDIn(req.CouponIDs...),
		subscriptioncoupon.UserIDEQ(req.UserID),
		subscriptioncoupon.StatusEQ(SubscriptionCouponStatusAvailable),
		subscriptioncoupon.ExpiresAtGT(s.couponNow()),
	).All(ctx)
	if err != nil {
		return nil, fmt.Errorf("load coupons: %w", err)
	}
	byID := make(map[int64]*dbent.SubscriptionCoupon, len(rows))
	for _, c := range rows {
		byID[c.ID] = c
	}
	coupons := make([]*dbent.SubscriptionCoupon, 0, len(req.CouponIDs))
	for _, id := range req.CouponIDs {
		c, ok := byID[id]
		if !ok {
			return nil, couponError(CouponErrInvalid, "coupon is not available").
				WithMetadata(map[string]string{"coupon_id": strconv.FormatInt(id, 10)})
		}
		coupons = append(coupons, c)
	}
	return &orderCouponSelection{coupons: coupons, settings: st}, nil
}

// couponUSDRate 返回 1 美元面额折算到网关币种的汇率；不支持的币种返回 false。
func couponUSDRate(currency string, st ReferralSettings, usdToCNYRate float64) (float64, bool) {
	switch currency {
	case "HKD":
		return st.HKDPerUSD, st.HKDPerUSD > 0
	case "CNY":
		rate := normalizeSubscriptionUSDToCNYRate(usdToCNYRate)
		return rate, rate > 0
	case "USD":
		return 1, true
	default:
		return 0, false
	}
}

// quoteOrderCoupons 计算抵扣：合计 = Σ面额 × 汇率，四舍五入 2 位；每张四舍五入 2 位，余差计入最后一张。
func quoteOrderCoupons(sel *orderCouponSelection, currency string, usdToCNYRate float64) (*orderCouponQuote, error) {
	if sel == nil || len(sel.coupons) == 0 {
		return nil, nil
	}
	rate, ok := couponUSDRate(currency, sel.settings, usdToCNYRate)
	if !ok {
		return nil, infraerrors.BadRequest(CouponErrNotApplicable, "coupons are not supported for this payment currency").
			WithMetadata(map[string]string{"currency": currency})
	}
	r := decimal.NewFromFloat(rate)
	faceSum := decimal.Zero
	for _, c := range sel.coupons {
		faceSum = faceSum.Add(decimal.NewFromFloat(c.FaceUsd))
	}
	total := faceSum.Mul(r).Round(couponDiscountDigits)
	discounts := make([]float64, len(sel.coupons))
	allocated := decimal.Zero
	for i, c := range sel.coupons {
		d := decimal.NewFromFloat(c.FaceUsd).Mul(r).Round(couponDiscountDigits)
		if i == len(sel.coupons)-1 {
			d = total.Sub(allocated)
		}
		allocated = allocated.Add(d)
		discounts[i] = d.InexactFloat64()
	}
	return &orderCouponQuote{coupons: sel.coupons, currency: currency, total: total.InexactFloat64(), discounts: discounts}, nil
}

// priceCreateOrder 计算实付金额。不用券时与 calculateCreateOrderPayAmountForOrderType 完全一致；
// 用券时：网关基数（订阅按既有规则换算）− 抵扣（网关币种）必须 > 0，再按抵扣后基数加手续费。
func priceCreateOrder(limitAmount, feeRate float64, currency, orderType string, usdToCNYRate float64, sel *orderCouponSelection) (string, float64, *orderCouponQuote, error) {
	if sel == nil || len(sel.coupons) == 0 {
		payStr, pay, err := calculateCreateOrderPayAmountForOrderType(limitAmount, feeRate, currency, orderType, usdToCNYRate)
		return payStr, pay, nil, err
	}
	if orderType != payment.OrderTypeSubscription {
		return "", 0, nil, couponError(CouponErrNotApplicable, "coupons can only be used for subscription orders")
	}
	quote, err := quoteOrderCoupons(sel, currency, usdToCNYRate)
	if err != nil {
		return "", 0, nil, err
	}
	base := decimal.NewFromFloat(calculateSubscriptionGatewayBaseAmount(limitAmount, usdToCNYRate, currency)).
		Sub(decimal.NewFromFloat(quote.total))
	if !base.IsPositive() {
		return "", 0, nil, couponError(CouponErrNotApplicable, "coupon discount exceeds the plan price")
	}
	payStr, pay, err := calculateCreateOrderPayAmount(base.InexactFloat64(), feeRate, currency)
	if err != nil {
		return "", 0, nil, err
	}
	return payStr, pay, quote, nil
}

// reserveOrderCoupons 在建单事务内逐张条件预占（available 且未过期）；任一张失败返回错误，由调用方回滚整个事务。
func (s *PaymentService) reserveOrderCoupons(ctx context.Context, tx *dbent.Tx, order *dbent.PaymentOrder, quote *orderCouponQuote) error {
	if quote == nil || len(quote.coupons) == 0 {
		return nil
	}
	now := s.couponNow()
	rec := couponReservationRecord{Currency: quote.currency, DiscountAmount: quote.total}
	for i, c := range quote.coupons {
		n, err := tx.SubscriptionCoupon.Update().Where(
			subscriptioncoupon.IDEQ(c.ID),
			subscriptioncoupon.UserIDEQ(order.UserID),
			subscriptioncoupon.StatusEQ(SubscriptionCouponStatusAvailable),
			subscriptioncoupon.ExpiresAtGT(now),
		).SetStatus(SubscriptionCouponStatusReserved).
			SetOrderID(order.ID).
			SetDiscountAmount(quote.discounts[i]).
			SetDiscountCurrency(quote.currency).
			SetReservedAt(now).
			Save(ctx)
		if err != nil {
			return fmt.Errorf("reserve coupon %d: %w", c.ID, err)
		}
		if n != 1 {
			return couponError(CouponErrInvalid, "coupon has been used or expired").
				WithMetadata(map[string]string{"coupon_id": strconv.FormatInt(c.ID, 10)})
		}
		rec.Coupons = append(rec.Coupons, couponReservationItem{ID: c.ID, Discount: quote.discounts[i]})
	}
	detail, _ := json.Marshal(rec)
	if _, err := tx.PaymentAuditLog.Create().
		SetOrderID(strconv.FormatInt(order.ID, 10)).
		SetAction(auditCouponReserved).
		SetDetail(string(detail)).
		SetOperator(fmt.Sprintf("user:%d", order.UserID)).
		Save(ctx); err != nil {
		return fmt.Errorf("write coupon reservation audit: %w", err)
	}
	return nil
}

// markCreateOrderFailed 网关建单失败：订单置 FAILED（与原逻辑相同）并释放预占的券。
func (s *PaymentService) markCreateOrderFailed(ctx context.Context, o *dbent.PaymentOrder) {
	_, _ = s.entClient.PaymentOrder.UpdateOneID(o.ID).
		SetStatus(OrderStatusFailed).
		Save(ctx)
	s.releaseOrderCoupons(ctx, o)
}

// releaseOrderCoupons 订单取消/过期/建单失败：本单 reserved 的券退回 available，已过期的置 expired。
// 尽力而为，失败只记日志。
func (s *PaymentService) releaseOrderCoupons(ctx context.Context, o *dbent.PaymentOrder) {
	if o == nil || o.DiscountAmount <= 0 {
		return
	}
	now := s.couponNow()
	release := func(status string, expired bool) int {
		q := s.entClient.SubscriptionCoupon.Update().Where(
			subscriptioncoupon.OrderIDEQ(o.ID),
			subscriptioncoupon.StatusEQ(SubscriptionCouponStatusReserved),
		)
		if expired {
			q = q.Where(subscriptioncoupon.ExpiresAtLTE(now))
		}
		n, err := q.SetStatus(status).
			ClearOrderID().
			ClearDiscountAmount().
			ClearDiscountCurrency().
			ClearReservedAt().
			Save(ctx)
		if err != nil {
			slog.Error("release order coupons failed", "order_id", o.ID, "status", status, "error", err)
		}
		return n
	}
	expired := release(SubscriptionCouponStatusExpired, true)
	available := release(SubscriptionCouponStatusAvailable, false)
	if expired+available > 0 {
		slog.Info("order coupons released", "order_id", o.ID, "available", available, "expired", expired)
	}
}

// consumeOrderCoupons 订单完成后核销：本单 reserved 的券 → used（预占期间到期的也照常核销）。
// 若本单的券曾被释放（迟到回调救回、建单失败后仍支付），仍可用的券直接核销到本单，已被占用/失效的写 COUPON_REUSED。
func (s *PaymentService) consumeOrderCoupons(ctx context.Context, o *dbent.PaymentOrder) {
	if o == nil || o.DiscountAmount <= 0 {
		return
	}
	now := s.couponNow()
	if _, err := s.entClient.SubscriptionCoupon.Update().Where(
		subscriptioncoupon.OrderIDEQ(o.ID),
		subscriptioncoupon.StatusEQ(SubscriptionCouponStatusReserved),
	).SetStatus(SubscriptionCouponStatusUsed).SetUsedAt(now).Save(ctx); err != nil {
		slog.Error("consume order coupons failed", "order_id", o.ID, "error", err)
		return
	}
	s.reattachOrderCoupons(ctx, o, SubscriptionCouponStatusUsed)
}

// reattachOrderCoupons 把本单（按 COUPON_RESERVED 记录）未挂在本单上的券重新挂回：
// 仍 available 且未过期 → target（reserved / used）；否则汇总写一条 COUPON_REUSED 审计，平台承担，不阻断履约。
func (s *PaymentService) reattachOrderCoupons(ctx context.Context, o *dbent.PaymentOrder, target string) {
	if o == nil || o.DiscountAmount <= 0 {
		return
	}
	rec, ok := s.loadCouponReservation(ctx, o.ID)
	if !ok {
		return
	}
	now := s.couponNow()
	var lost []map[string]any
	for _, item := range rec.Coupons {
		c, err := s.entClient.SubscriptionCoupon.Get(ctx, item.ID)
		if err != nil {
			slog.Error("load order coupon failed", "order_id", o.ID, "coupon_id", item.ID, "error", err)
			continue
		}
		if c.OrderID != nil && *c.OrderID == o.ID &&
			(c.Status == SubscriptionCouponStatusReserved || c.Status == SubscriptionCouponStatusUsed) {
			continue
		}
		upd := s.entClient.SubscriptionCoupon.Update().Where(
			subscriptioncoupon.IDEQ(item.ID),
			subscriptioncoupon.UserIDEQ(o.UserID),
			subscriptioncoupon.StatusEQ(SubscriptionCouponStatusAvailable),
			subscriptioncoupon.ExpiresAtGT(now),
		).SetStatus(target).
			SetOrderID(o.ID).
			SetDiscountAmount(item.Discount).
			SetDiscountCurrency(rec.Currency).
			SetReservedAt(now)
		if target == SubscriptionCouponStatusUsed {
			upd = upd.SetUsedAt(now)
		}
		n, err := upd.Save(ctx)
		if err != nil {
			slog.Error("reattach order coupon failed", "order_id", o.ID, "coupon_id", item.ID, "error", err)
			continue
		}
		if n == 1 {
			slog.Info("order coupon reattached", "order_id", o.ID, "coupon_id", item.ID, "status", target)
			continue
		}
		cur, err := s.entClient.SubscriptionCoupon.Get(ctx, item.ID)
		if err != nil {
			cur = c
		}
		entry := map[string]any{"coupon_id": item.ID, "coupon_status": cur.Status, "discount": item.Discount}
		if cur.OrderID != nil {
			entry["coupon_order_id"] = *cur.OrderID
		}
		lost = append(lost, entry)
	}
	if len(lost) == 0 {
		return
	}
	slog.Warn("order coupons reused or no longer available, platform absorbs discount", "order_id", o.ID, "coupons", lost)
	if s.hasAuditLog(ctx, o.ID, auditCouponReused) {
		return
	}
	s.writeAuditLog(ctx, o.ID, auditCouponReused, "system", map[string]any{
		"currency": rec.Currency,
		"coupons":  lost,
	})
}

func (s *PaymentService) loadCouponReservation(ctx context.Context, orderID int64) (couponReservationRecord, bool) {
	var rec couponReservationRecord
	log, err := s.entClient.PaymentAuditLog.Query().Where(
		paymentauditlog.OrderIDEQ(strconv.FormatInt(orderID, 10)),
		paymentauditlog.ActionEQ(auditCouponReserved),
	).First(ctx)
	if err != nil {
		slog.Error("load coupon reservation audit failed", "order_id", orderID, "error", err)
		return rec, false
	}
	if err := json.Unmarshal([]byte(log.Detail), &rec); err != nil {
		slog.Error("parse coupon reservation audit failed", "order_id", orderID, "error", err)
		return rec, false
	}
	return rec, true
}

// formatCouponIDs 把券 id 编成逗号分隔串（微信 OAuth 跳转参数）。
func formatCouponIDs(ids []int64) string {
	out := ""
	for i, id := range ids {
		if i > 0 {
			out += ","
		}
		out += strconv.FormatInt(id, 10)
	}
	return out
}
