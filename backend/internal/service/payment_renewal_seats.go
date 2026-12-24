package service

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/paymentorder"
	"github.com/Wei-Shaw/sub2api/internal/payment"
)

// RenewalSeat 客户可续费的专属席位及默认续费套餐（金额按套餐当前售价，不沿用历史成交价）。
type RenewalSeat struct {
	SubscriptionID int64 `json:"subscription_id"`
	GroupID        int64 `json:"group_id"`
	// PlanGroupID 同档位套餐所在的占位分组；该分组下的在售套餐都可用于续费本席位。
	PlanGroupID int64 `json:"plan_group_id"`
	// PlanID 默认续费套餐：上次付款的套餐；无付款记录或已下架时为普通版。
	PlanID int64 `json:"plan_id"`
	// LastPlanID 上次付款且仍在售的套餐，没有时为 0。
	LastPlanID   int64     `json:"last_plan_id"`
	Expired      bool      `json:"expired"`
	Provisioning bool      `json:"provisioning"`
	ExpiresAt    time.Time `json:"expires_at"`
}

// 视为有效成交的订单状态；全额退款（含退款中）的不作为「上次购买」。
var renewalPaidOrderStatuses = []string{
	payment.OrderStatusPaid, payment.OrderStatusRecharging, payment.OrderStatusCompleted,
	payment.OrderStatusRefundRequested, payment.OrderStatusPartiallyRefunded, payment.OrderStatusRefundFailed,
}

// warrantyPlanMarker 质保版套餐名的约定后缀，与前端 planMatrix.ts 一致。
const warrantyPlanMarker = "质保"

// ListRenewalSeats 返回客户可续费的专属席位（含已到期，不含已撤销和已停用），未到期的在前。
func (s *PaymentService) ListRenewalSeats(ctx context.Context, userID int64, plans []*dbent.SubscriptionPlan) ([]RenewalSeat, error) {
	out := []RenewalSeat{}
	if len(plans) == 0 || s.subscriptionSvc == nil || s.subscriptionSvc.userSubRepo == nil || s.groupRepo == nil {
		return out, nil
	}
	subs, err := s.subscriptionSvc.userSubRepo.ListByUserID(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list user subscriptions: %w", err)
	}
	if len(subs) == 0 {
		return out, nil
	}
	planGroupNames := map[int64]string{}
	for _, p := range plans {
		if _, ok := planGroupNames[p.GroupID]; ok {
			continue
		}
		g, err := s.groupRepo.GetByID(ctx, p.GroupID)
		if err != nil || g == nil {
			continue
		}
		planGroupNames[p.GroupID] = g.Name
	}
	now := time.Now()
	groupIDs := []int64{}
	for i := range subs {
		sub := &subs[i]
		if sub.DeletedAt != nil || (sub.Status != SubscriptionStatusActive && sub.Status != SubscriptionStatusExpired) {
			continue
		}
		for planGroupID, name := range planGroupNames {
			if usableSeatGroup(sub.Group, name) {
				out = append(out, RenewalSeat{
					SubscriptionID: sub.ID, GroupID: sub.GroupID, PlanGroupID: planGroupID, ExpiresAt: sub.ExpiresAt,
					Expired: sub.Status == SubscriptionStatusExpired || !sub.ExpiresAt.After(now),
				})
				groupIDs = append(groupIDs, sub.GroupID)
				break
			}
		}
	}
	if len(out) == 0 {
		return out, nil
	}
	orders, err := s.entClient.PaymentOrder.Query().Where(
		paymentorder.UserIDEQ(userID),
		paymentorder.OrderTypeEQ(payment.OrderTypeSubscription),
		paymentorder.PaidAtNotNil(),
		paymentorder.PlanIDNotNil(),
		paymentorder.SubscriptionGroupIDNotNil(),
		paymentorder.StatusIn(renewalPaidOrderStatuses...),
	).Order(dbent.Desc(paymentorder.FieldPaidAt, paymentorder.FieldID)).All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list paid subscription orders: %w", err)
	}
	pending := s.subscriptionSvc.ProvisioningGroups(ctx, groupIDs)
	seatsPerTier := map[int64]int{}
	for i := range out {
		seatsPerTier[out[i].PlanGroupID]++
	}
	for i := range out {
		seat := &out[i]
		seat.Provisioning = pending[seat.GroupID]
		// 等号期间天数顺延，状态可能已是 expired，但席位并未到期
		seat.Expired = seat.Expired && !seat.Provisioning
		seat.LastPlanID = lastPaidPlanOfSeat(seat, seatsPerTier[seat.PlanGroupID] > 1, orders, plans)
		if seat.PlanID = seat.LastPlanID; seat.PlanID == 0 {
			seat.PlanID = defaultRenewalPlan(seat.PlanGroupID, plans)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return !out[i].Expired && out[j].Expired })
	return out, nil
}

// lastPaidPlanOfSeat 本席位最近一次付款的套餐。人工开通的席位，付款订单记在占位分组上：
// 同档只有一个席位时两类订单按时间取最近；有多个席位时优先采用明确记在本席位上的订单。
// 最近一次的套餐已下架或已改到其他档位时返回 0，不再往前找更早的套餐。
func lastPaidPlanOfSeat(seat *RenewalSeat, multipleSeats bool, orders []*dbent.PaymentOrder, plans []*dbent.SubscriptionPlan) int64 {
	find := func(match func(groupID int64) bool) *dbent.PaymentOrder {
		for _, o := range orders {
			if match(*o.SubscriptionGroupID) {
				return o
			}
		}
		return nil
	}
	var last *dbent.PaymentOrder
	if multipleSeats {
		last = find(func(id int64) bool { return id == seat.GroupID })
	}
	if last == nil {
		last = find(func(id int64) bool { return id == seat.GroupID || id == seat.PlanGroupID })
	}
	if last == nil {
		return 0
	}
	for _, p := range plans {
		if p.ID == *last.PlanID && p.GroupID == seat.PlanGroupID {
			return p.ID
		}
	}
	return 0
}

// defaultRenewalPlan 同档位的普通版套餐；只有质保版在售时取质保版。
func defaultRenewalPlan(planGroupID int64, plans []*dbent.SubscriptionPlan) int64 {
	var best *dbent.SubscriptionPlan
	less := func(a, b *dbent.SubscriptionPlan) bool {
		aw, bw := strings.Contains(a.Name, warrantyPlanMarker), strings.Contains(b.Name, warrantyPlanMarker)
		if aw != bw {
			return !aw
		}
		if a.SortOrder != b.SortOrder {
			return a.SortOrder < b.SortOrder
		}
		return a.ID < b.ID
	}
	for _, p := range plans {
		if p.GroupID == planGroupID && (best == nil || less(p, best)) {
			best = p
		}
	}
	if best == nil {
		return 0
	}
	return best.ID
}
