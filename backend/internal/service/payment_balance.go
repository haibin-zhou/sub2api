package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/paymentorder"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// 余额支付订阅（Goreach）：
//   - 只用于订阅订单，且必须全额从余额支付，不与支付渠道混合；
//   - 余额币种与充值币种一致，不收支付渠道手续费，不占每日充值限额；
//   - 建单、扣款在同一事务内完成，订单直接进入 PAID，再走与渠道支付相同的开通流程；
//   - 订单号由「用户 + 幂等键」推导，靠 out_trade_no 唯一约束保证同一次提交只扣一次；
//   - 扣款后开通失败不退款也不报错，由 RetryPaidBalanceOrders 重试；
//   - 退款退回余额，与订单状态、订阅天数在同一事务内完成。

const (
	balancePayOutTradeNoPrefix = orderIDPrefix + "bal_"
	balancePayFulfillTimeout   = 60 * time.Second

	balancePayRetryDelay  = 5 * time.Minute
	balancePayRetryWindow = 24 * time.Hour
	balancePayRetryLimit  = 20
)

func isBalancePaidOrder(o *dbent.PaymentOrder) bool {
	return o != nil && o.PaymentType == payment.TypeBalance
}

// BalanceCurrency 余额币种，与充值币种一致：取启用中的支付实例；全部停用时沿用已配置实例的币种，
// 避免临时停用渠道就改变已有余额的币种。
func (s *PaymentConfigService) BalanceCurrency(ctx context.Context) (string, error) {
	if s == nil || s.entClient == nil {
		return payment.DefaultPaymentCurrency, nil
	}
	all, err := s.entClient.PaymentProviderInstance.Query().All(ctx)
	if err != nil {
		return "", fmt.Errorf("query provider instances: %w", err)
	}
	instances := make([]*dbent.PaymentProviderInstance, 0, len(all))
	for _, inst := range all {
		if inst.Enabled {
			instances = append(instances, inst)
		}
	}
	if len(instances) == 0 {
		instances = all
	}
	currency, ok := s.pcAggregateMethodCurrency(instances)
	if !ok {
		return "", infraerrors.ServiceUnavailable("BALANCE_CURRENCY_CONFLICT", "payment providers use mixed currencies, balance currency is undefined")
	}
	return currency, nil
}

// balancePayOutTradeNo 同一用户的同一幂等键总是得到同一订单号。
func balancePayOutTradeNo(userID int64, idempotencyKey string) string {
	sum := sha256.Sum256([]byte(strconv.FormatInt(userID, 10) + "\n" + strings.TrimSpace(idempotencyKey)))
	return balancePayOutTradeNoPrefix + hex.EncodeToString(sum[:16])
}

// findBalancePaidOrder 查找同一幂等键已建的订单；没有返回 nil。
func (s *PaymentService) findBalancePaidOrder(ctx context.Context, req CreateOrderRequest) (*dbent.PaymentOrder, error) {
	o, err := s.entClient.PaymentOrder.Query().
		Where(paymentorder.OutTradeNo(balancePayOutTradeNo(req.UserID, req.IdempotencyKey)), paymentorder.UserIDEQ(req.UserID)).
		Only(ctx)
	if dbent.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find balance-paid order: %w", err)
	}
	if o.PlanID == nil || *o.PlanID != req.PlanID {
		return nil, infraerrors.Conflict("IDEMPOTENCY_KEY_CONFLICT", "idempotency key was used for a different plan")
	}
	return o, nil
}

// payOrderWithBalance 建单并扣款，随后开通订阅。扣款成功后不再返回错误，避免用户误以为没付而重复支付。
func (s *PaymentService) payOrderWithBalance(ctx context.Context, req CreateOrderRequest, user *User, plan *dbent.SubscriptionPlan, cfg *PaymentConfig, pr *createOrderPricing) (*CreateOrderResponse, error) {
	req.balanceCurrency = pr.currency
	order, err := s.createOrderInTx(ctx, req, user, plan, cfg, pr.orderAmount, pr.limitAmount, pr.feeRate, pr.payAmount, pr.bonusAmount, nil)
	if err != nil {
		// 并发的同键请求已先建单：返回那一张。本次事务已整体回滚，没有扣款。
		if existing, findErr := s.findBalancePaidOrder(ctx, req); findErr == nil && existing != nil {
			return s.activateBalancePaidOrder(ctx, existing), nil
		}
		return nil, err
	}
	s.invalidateRefundBalanceCache(ctx, order.UserID)
	return s.activateBalancePaidOrder(ctx, order), nil
}

// chargeBalanceInTx 在建单事务内全额扣款；余额不足时返回错误，由调用方回滚整单。
func (s *PaymentService) chargeBalanceInTx(ctx context.Context, tx *dbent.Tx, order *dbent.PaymentOrder) error {
	currency := PaymentOrderCurrency(order)
	change, err := s.userRepo.AdjustBalance(dbent.NewTxContext(ctx, tx), order.UserID, -order.PayAmount)
	if errors.Is(err, ErrBalanceNegative) {
		return infraerrors.BadRequest("BALANCE_NOT_ENOUGH", "balance is not enough to pay for this order").
			WithMetadata(map[string]string{
				"balance":  payment.FormatAmountForCurrency(change.Old, currency),
				"required": payment.FormatAmountForCurrency(order.PayAmount, currency),
				"currency": currency,
			})
	}
	if err != nil {
		return fmt.Errorf("charge balance: %w", err)
	}
	return writeBalancePaymentAudit(ctx, tx, order, "ORDER_PAID", fmt.Sprintf("user:%d", order.UserID), change, order.PayAmount)
}

func writeBalancePaymentAudit(ctx context.Context, tx *dbent.Tx, order *dbent.PaymentOrder, action, operator string, change BalanceChange, amount float64) error {
	detail, err := json.Marshal(map[string]any{
		"paymentType":    order.PaymentType,
		"currency":       PaymentOrderCurrency(order),
		"amount":         amount,
		"discountAmount": order.DiscountAmount,
		"balanceBefore":  change.Old,
		"balanceAfter":   change.New,
	})
	if err != nil {
		return fmt.Errorf("marshal %s audit: %w", action, err)
	}
	if _, err := tx.PaymentAuditLog.Create().SetOrderID(strconv.FormatInt(order.ID, 10)).SetAction(action).
		SetDetail(string(detail)).SetOperator(operator).Save(ctx); err != nil {
		return fmt.Errorf("write %s audit: %w", action, err)
	}
	return nil
}

// activateBalancePaidOrder 开通已扣款的订单并返回最新状态。客户端断开不影响开通。
func (s *PaymentService) activateBalancePaidOrder(ctx context.Context, order *dbent.PaymentOrder) *CreateOrderResponse {
	runCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), balancePayFulfillTimeout)
	defer cancel()
	switch order.Status {
	case OrderStatusPaid, OrderStatusFailed, OrderStatusRecharging:
		if err := s.executeFulfillment(runCtx, order.ID); err != nil {
			slog.Error("balance-paid order activation failed, will retry", "orderID", order.ID, "userID", order.UserID, "error", err)
		}
		if fresh, err := s.entClient.PaymentOrder.Get(runCtx, order.ID); err == nil {
			order = fresh
		} else {
			slog.Error("reload balance-paid order failed", "orderID", order.ID, "error", err)
		}
	}
	return &CreateOrderResponse{
		OrderID:        order.ID,
		Amount:         order.Amount,
		PayAmount:      order.PayAmount,
		DiscountAmount: order.DiscountAmount,
		FeeRate:        order.FeeRate,
		Status:         order.Status,
		ResultType:     payment.CreatePaymentResultOrderCreated,
		PaymentType:    order.PaymentType,
		OutTradeNo:     order.OutTradeNo,
		Currency:       PaymentOrderCurrency(order),
		ExpiresAt:      order.ExpiresAt,
	}
}

// RetryPaidBalanceOrders 重试已扣余额但未开通的订阅订单，返回本次开通数。渠道支付靠回调重试，
// 余额支付没有回调，必须由定时任务兜底。超过重试期仍失败的留给管理员在订单页处理。
func (s *PaymentService) RetryPaidBalanceOrders(ctx context.Context) (int, error) {
	now := time.Now()
	orders, err := s.entClient.PaymentOrder.Query().
		Where(
			paymentorder.PaymentTypeEQ(payment.TypeBalance),
			paymentorder.StatusIn(OrderStatusPaid, OrderStatusFailed, OrderStatusRecharging),
			paymentorder.PaidAtGTE(now.Add(-balancePayRetryWindow)),
			paymentorder.UpdatedAtLTE(now.Add(-balancePayRetryDelay)),
		).
		Order(dbent.Asc(paymentorder.FieldUpdatedAt)).
		Limit(balancePayRetryLimit).
		All(ctx)
	if err != nil {
		return 0, fmt.Errorf("query unfinished balance-paid orders: %w", err)
	}
	done := 0
	for _, o := range orders {
		if err := s.executeFulfillment(ctx, o.ID); err != nil {
			slog.Error("retry balance-paid order failed", "orderID", o.ID, "userID", o.UserID, "paidAt", o.PaidAt, "error", err)
			continue
		}
		done++
	}
	return done, nil
}

// refundToBalance 把余额支付的订单退回余额。认领状态、收回天数、退款入账在同一事务内，
// 任何一步失败都整体撤销，订单保持原状可再次退款。
func (s *PaymentService) refundToBalance(ctx context.Context, p *RefundPlan) (*RefundResult, error) {
	tx, err := s.entClient.Tx(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin balance refund: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	txCtx := dbent.NewTxContext(ctx, tx)

	claimed, err := tx.PaymentOrder.Update().
		Where(paymentorder.IDEQ(p.OrderID), paymentorder.StatusIn(OrderStatusCompleted, OrderStatusRefundRequested, OrderStatusRefundFailed)).
		SetStatus(OrderStatusRefunding).
		Save(txCtx)
	if err != nil {
		return nil, fmt.Errorf("lock: %w", err)
	}
	if claimed == 0 {
		return nil, infraerrors.Conflict("CONFLICT", "order status changed")
	}
	if err := s.applyRefundFinalDeduction(txCtx, p); err != nil {
		return nil, err
	}
	change, err := s.userRepo.AdjustBalance(txCtx, p.Order.UserID, p.GatewayAmount)
	if err != nil {
		return nil, fmt.Errorf("return balance: %w", err)
	}
	if err := writeBalancePaymentAudit(txCtx, tx, p.Order, "REFUND_TO_BALANCE", "admin", change, p.GatewayAmount); err != nil {
		return nil, err
	}
	result, err := s.markRefundOkTx(txCtx, tx.Client(), p)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit balance refund: %w", err)
	}

	s.invalidateRefundBalanceCache(ctx, p.Order.UserID)
	// 事务内的失效可能被并发读取用旧数据回填，提交后再失效一次。
	if p.SubscriptionID > 0 && p.Order.SubscriptionGroupID != nil {
		if err := s.subscriptionSvc.invalidateSubscriptionCaches(p.Order.UserID, *p.Order.SubscriptionGroupID); err != nil {
			slog.Warn("invalidate subscription cache after balance refund failed", "orderID", p.OrderID, "error", err)
		}
	}
	return result, nil
}
