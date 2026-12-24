package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// 专属席位续费（Goreach）：
// 套餐绑定的是「占位分组」（如名称 Standard），客户开通后真正使用的是专属分组「Standard:<邮箱>」。
// 名称以「占位分组名 + ":"」开头的订阅类型分组，视为该套餐档位的专属席位分组。
// 下单时据此把订单的 subscription_group_id 指向专属分组，到账后由既有逻辑为该席位顺延。
// 不存在此类命名的分组时，行为与上游完全一致（订单落在套餐分组）。

// isSeatGroupOfPlanGroup 判断 groupName 是否为占位分组 planGroupName 档位的专属席位分组。
func isSeatGroupOfPlanGroup(groupName, planGroupName string) bool {
	prefix := strings.TrimSpace(planGroupName)
	name := strings.TrimSpace(groupName)
	if prefix == "" {
		return false
	}
	prefix += ":"
	return len(name) > len(prefix) && strings.HasPrefix(name, prefix)
}

func usableSeatGroup(g *Group, planGroupName string) bool {
	return g != nil && g.Status == payment.EntityStatusActive && g.IsSubscriptionType() &&
		isSeatGroupOfPlanGroup(g.Name, planGroupName)
}

// UsableSeatGroup 供账号池仓储复用同一套专属席位判定。
func UsableSeatGroup(name, status, subscriptionType, planGroupName string) bool {
	return usableSeatGroup(&Group{Name: name, Status: status, SubscriptionType: subscriptionType}, planGroupName)
}

// HasPaymentSubscriptionOrderNote 订阅备注中是否记有该订单。
func HasPaymentSubscriptionOrderNote(notes string, orderID int64) bool {
	return hasPaymentSubscriptionOrderNote(notes, paymentSubscriptionOrderNote(orderID))
}

// resolveSubscriptionTargetGroup 返回订阅订单应记录的分组：
//   - 显式续费（RenewSubscriptionID>0）：校验归属、未撤销、档位一致、分组可用后返回专属分组；
//   - 未指定：用户恰有 1 个该档位可用专属席位（含已过期、不含已撤销）时自动续到该席位，否则返回套餐分组。
func (s *PaymentService) resolveSubscriptionTargetGroup(ctx context.Context, userID int64, plan *dbent.SubscriptionPlan, renewSubscriptionID int64) (int64, error) {
	if plan == nil {
		return 0, nil
	}
	if s.subscriptionSvc == nil || s.subscriptionSvc.userSubRepo == nil || s.groupRepo == nil {
		if renewSubscriptionID > 0 {
			return 0, errors.New("subscription service is unavailable")
		}
		return plan.GroupID, nil
	}
	planGroup, err := s.groupRepo.GetByID(ctx, plan.GroupID)
	if err != nil || planGroup == nil {
		return 0, infraerrors.NotFound("GROUP_NOT_FOUND", "subscription group is no longer available")
	}

	if renewSubscriptionID > 0 {
		sub, err := s.subscriptionSvc.userSubRepo.GetByID(ctx, renewSubscriptionID)
		if err != nil {
			if errors.Is(err, ErrSubscriptionNotFound) {
				return 0, infraerrors.NotFound("RENEW_SUBSCRIPTION_NOT_FOUND", "subscription to renew not found")
			}
			return 0, fmt.Errorf("get subscription to renew: %w", err)
		}
		if sub == nil || sub.DeletedAt != nil || sub.UserID != userID {
			return 0, infraerrors.NotFound("RENEW_SUBSCRIPTION_NOT_FOUND", "subscription to renew not found")
		}
		if sub.GroupID == plan.GroupID {
			// 直接续套餐分组本身（上游原有语义）
			return plan.GroupID, nil
		}
		g, err := s.groupRepo.GetByID(ctx, sub.GroupID)
		if err != nil || g == nil {
			return 0, infraerrors.BadRequest("RENEW_GROUP_UNAVAILABLE", "seat group is no longer available")
		}
		if !isSeatGroupOfPlanGroup(g.Name, planGroup.Name) {
			return 0, infraerrors.BadRequest("RENEW_TIER_MISMATCH", "plan tier does not match the seat to renew")
		}
		if g.Status != payment.EntityStatusActive || !g.IsSubscriptionType() {
			return 0, infraerrors.BadRequest("RENEW_GROUP_UNAVAILABLE", "seat group is no longer available")
		}
		return g.ID, nil
	}

	subs, err := s.subscriptionSvc.userSubRepo.ListByUserID(ctx, userID)
	if err != nil {
		return 0, fmt.Errorf("list user subscriptions: %w", err)
	}
	var target int64
	matches := 0
	for i := range subs {
		sub := &subs[i]
		if sub.DeletedAt != nil || sub.GroupID == plan.GroupID {
			continue
		}
		g := sub.Group
		if g == nil || g.Name == "" {
			if g, err = s.groupRepo.GetByID(ctx, sub.GroupID); err != nil {
				continue
			}
		}
		if usableSeatGroup(g, planGroup.Name) {
			matches++
			target = g.ID
		}
	}
	if matches == 1 {
		return target, nil
	}
	return plan.GroupID, nil
}
