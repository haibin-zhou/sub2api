package service

import (
	"context"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/account"
	"github.com/Wei-Shaw/sub2api/ent/paymentorder"
	"github.com/Wei-Shaw/sub2api/ent/usagelog"
	"github.com/Wei-Shaw/sub2api/ent/usersubscription"
)

// 订阅到期提醒页（后台「用户管理 → 到期提醒」）：上方运营统计，下方未来 7 天到期订阅分页列表。
// 全部为只读查询，不改表结构。

const (
	opsExpiringWindow  = 7 * 24 * time.Hour // 到期提醒窗口：未来 7 天
	opsIdleWindow      = 7 * 24 * time.Hour // 闲置判定：最近 7 天零调用
	opsMaxPageSize     = 100
	opsDefaultPageSize = 20
)

// SubscriptionOpsOverview 运营统计。Revenue 仅超级管理员可见（运营管理员为 nil）。
type SubscriptionOpsOverview struct {
	Accounts     OpsAccountStats `json:"accounts"`
	ExpiringSoon int             `json:"expiring_soon"`
	Revenue      *OpsRevenue     `json:"revenue,omitempty"`
}

// OpsAccountStats 上游 Anthropic 账号统计。
type OpsAccountStats struct {
	Total     int     `json:"total"`
	Active    int     `json:"active"`
	Error     int     `json:"error"`
	Disabled  int     `json:"disabled"`
	Idle7d    int     `json:"idle_7d"`
	IdleRatio float64 `json:"idle_ratio"` // 0-1，Total 为 0 时为 0
}

// OpsRevenue 收入统计：支付用户数（去重）与按币种累计净收入（扣除已退款部分）。
type OpsRevenue struct {
	PayingUsers int             `json:"paying_users"`
	PaidOrders  int             `json:"paid_orders"`
	TotalAmount CurrencyAmounts `json:"total_amount"`
}

// ExpiringSubscription 到期提醒列表行。
type ExpiringSubscription struct {
	ID               int64     `json:"id"`
	UserID           int64     `json:"user_id"`
	UserEmail        string    `json:"user_email"`
	Username         string    `json:"username"`
	GroupID          int64     `json:"group_id"`
	GroupName        string    `json:"group_name"`
	StartsAt         time.Time `json:"starts_at"`
	ExpiresAt        time.Time `json:"expires_at"`
	RemainingSeconds int64     `json:"remaining_seconds"`
	WeeklyUsageUSD   float64   `json:"weekly_usage_usd"`
}

// opsRevenueStatuses 曾经支付成功的订单状态（含后续发生退款的），净额 = 实付 - 已退部分。
var opsRevenueStatuses = []string{
	OrderStatusPaid, OrderStatusRecharging, OrderStatusCompleted,
	OrderStatusRefundRequested, OrderStatusRefunding, OrderStatusRefundPending,
	OrderStatusPartiallyRefunded, OrderStatusRefunded, OrderStatusRefundFailed,
}

func (s *SubscriptionService) opsNow() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

// GetOpsOverview 返回运营统计；includeRevenue=false 时不查询也不返回收入数据。
func (s *SubscriptionService) GetOpsOverview(ctx context.Context, includeRevenue bool) (*SubscriptionOpsOverview, error) {
	now := s.opsNow()
	out := &SubscriptionOpsOverview{}

	accounts, err := s.entClient.Account.Query().
		Where(account.PlatformEQ(PlatformAnthropic)).
		Select(account.FieldID, account.FieldStatus).
		All(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(accounts))
	for _, a := range accounts {
		ids = append(ids, a.ID)
		switch a.Status {
		case StatusActive:
			out.Accounts.Active++
		case StatusError:
			out.Accounts.Error++
		case StatusDisabled:
			out.Accounts.Disabled++
		}
	}
	out.Accounts.Total = len(accounts)

	if len(ids) > 0 {
		var used []struct {
			AccountID int64 `json:"account_id"`
		}
		err = s.entClient.UsageLog.Query().
			Where(usagelog.AccountIDIn(ids...), usagelog.CreatedAtGTE(now.Add(-opsIdleWindow))).
			GroupBy(usagelog.FieldAccountID).
			Scan(ctx, &used)
		if err != nil {
			return nil, err
		}
		out.Accounts.Idle7d = len(ids) - len(used)
		out.Accounts.IdleRatio = float64(out.Accounts.Idle7d) / float64(len(ids))
	}

	out.ExpiringSoon, err = s.expiringQuery(now).Count(ctx)
	if err != nil {
		return nil, err
	}

	if includeRevenue {
		out.Revenue, err = s.opsRevenue(ctx)
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *SubscriptionService) opsRevenue(ctx context.Context) (*OpsRevenue, error) {
	orders, err := s.entClient.PaymentOrder.Query().
		Where(paymentorder.StatusIn(opsRevenueStatuses...)).
		All(ctx)
	if err != nil {
		return nil, err
	}
	rev := &OpsRevenue{TotalAmount: make(CurrencyAmounts), PaidOrders: len(orders)}
	users := make(map[int64]struct{})
	for _, o := range orders {
		users[o.UserID] = struct{}{}
		rev.TotalAmount[PaymentOrderCurrency(o)] += netPaidAmount(o)
	}
	rev.PayingUsers = len(users)
	roundCurrencyAmounts(rev.TotalAmount)
	return rev, nil
}

// netPaidAmount 实付金额扣除已退款部分。refund_amount 以订单面额（amount）计，按实付/面额比例折算到实付币种。
func netPaidAmount(o *dbent.PaymentOrder) float64 {
	refunded := 0.0
	if o.Status == OrderStatusRefunded || o.Status == OrderStatusPartiallyRefunded {
		if o.Amount > 0 {
			refunded = o.RefundAmount * o.PayAmount / o.Amount
		} else {
			refunded = o.RefundAmount
		}
	}
	net := o.PayAmount - refunded
	if net < 0 {
		return 0
	}
	return net
}

// expiringQuery 未撤销、状态生效、到期时间落在 (now, now+7d] 的订阅。
func (s *SubscriptionService) expiringQuery(now time.Time) *dbent.UserSubscriptionQuery {
	return s.entClient.UserSubscription.Query().
		Where(
			usersubscription.StatusEQ(SubscriptionStatusActive),
			usersubscription.ExpiresAtGT(now),
			usersubscription.ExpiresAtLTE(now.Add(opsExpiringWindow)),
		)
}

// ListExpiringSubscriptions 未来 7 天到期的订阅，最快到期的排在最前。
func (s *SubscriptionService) ListExpiringSubscriptions(ctx context.Context, page, pageSize int) ([]ExpiringSubscription, int, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = opsDefaultPageSize
	}
	if pageSize > opsMaxPageSize {
		pageSize = opsMaxPageSize
	}
	now := s.opsNow()
	q := s.expiringQuery(now)
	total, err := q.Clone().Count(ctx)
	if err != nil {
		return nil, 0, err
	}
	subs, err := q.
		WithUser().
		WithGroup().
		Order(dbent.Asc(usersubscription.FieldExpiresAt), dbent.Asc(usersubscription.FieldID)).
		Offset((page - 1) * pageSize).
		Limit(pageSize).
		All(ctx)
	if err != nil {
		return nil, 0, err
	}
	items := make([]ExpiringSubscription, 0, len(subs))
	for _, sub := range subs {
		item := ExpiringSubscription{
			ID:               sub.ID,
			UserID:           sub.UserID,
			GroupID:          sub.GroupID,
			StartsAt:         sub.StartsAt,
			ExpiresAt:        sub.ExpiresAt,
			RemainingSeconds: int64(sub.ExpiresAt.Sub(now).Seconds()),
			WeeklyUsageUSD:   sub.WeeklyUsageUsd,
		}
		if u := sub.Edges.User; u != nil {
			item.UserEmail = u.Email
			item.Username = u.Username
		}
		if g := sub.Edges.Group; g != nil {
			item.GroupName = g.Name
		}
		items = append(items, item)
	}
	return items, total, nil
}
