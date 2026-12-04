package service

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"
)

// 分组内单个订阅账号的额度状态（供用户「我的订阅」页折叠展示）。
const (
	SubscriptionAccountInUse      = "in_use"      // 已有用量且未用完
	SubscriptionAccountExhausted  = "exhausted"   // 5 小时或 7 天窗口达到 100%
	SubscriptionAccountNotStarted = "not_started" // 所有窗口均为 0 或尚无窗口
	SubscriptionAccountUnknown    = "unknown"     // 上游查询失败
)

// groupAccountsUsageConcurrency 限制单个分组内并发查询上游用量的账号数。
const groupAccountsUsageConcurrency = 4

// SubscriptionAccountUsage 分组内单个订阅账号的官方用量。
// 只暴露按调度顺序的编号，不含账号 ID、名称、邮箱或上游错误原文。
type SubscriptionAccountUsage struct {
	Index  int                `json:"index"`
	Status string             `json:"status"`
	Usage  *SubscriptionUsage `json:"usage"`
}

// GetAccountsForGroup 返回分组内全部可用 Anthropic 订阅账号的官方用量与状态，
// 按调度顺序（分组优先级 → 账号优先级 → ID）编号 1..n。
// 停用、异常、手动暂停、凭据冷却中的账号不展示；仅因限流/过载暂不可调度的账号仍展示。
func (s *SubscriptionUsageService) GetAccountsForGroup(ctx context.Context, groupID int64) ([]SubscriptionAccountUsage, error) {
	if groupID <= 0 {
		return nil, ErrSubscriptionUsageNoGroup
	}
	accounts, err := s.accounts.ListByGroup(ctx, groupID)
	if err != nil {
		return nil, fmt.Errorf("list group accounts: %w", err)
	}
	now := time.Now()
	hasSubscription := false
	var visible []*Account
	for i := range accounts {
		a := &accounts[i]
		if a.Platform != PlatformAnthropic || a.Type != AccountTypeOAuth {
			continue
		}
		hasSubscription = true
		if a.IsSchedulable() || isTemporarilyUnschedulableForUsage(a, now) {
			visible = append(visible, a)
		}
	}
	if !hasSubscription {
		return nil, ErrSubscriptionUsageNotSubscriptionGroup
	}
	sortSubscriptionAccounts(visible, groupID)

	out := make([]SubscriptionAccountUsage, len(visible))
	sem := make(chan struct{}, groupAccountsUsageConcurrency)
	var wg sync.WaitGroup
	for i, a := range visible {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, a *Account) {
			defer wg.Done()
			defer func() { <-sem }()
			item := SubscriptionAccountUsage{Index: i + 1}
			info, err := s.usage.GetUsageForAccount(ctx, a)
			if err != nil {
				item.Status = SubscriptionAccountUnknown
			} else {
				item.Usage = toSubscriptionUsage(info)
				item.Status = classifySubscriptionAccount(item.Usage)
			}
			out[i] = item
		}(i, a)
	}
	wg.Wait()
	return out, nil
}

// sortSubscriptionAccounts 按调度顺序排序：分组优先级 → 账号优先级 → ID（与 selectSubscriptionAccount 一致）。
func sortSubscriptionAccounts(list []*Account, groupID int64) {
	sort.SliceStable(list, func(i, j int) bool {
		gi, gj := accountGroupPriority(list[i], groupID), accountGroupPriority(list[j], groupID)
		if gi != gj {
			return gi < gj
		}
		if list[i].Priority != list[j].Priority {
			return list[i].Priority < list[j].Priority
		}
		return list[i].ID < list[j].ID
	})
}

// classifySubscriptionAccount 用完 = 5 小时或 7 天窗口 ≥100%（单模型窗口满不算整号用完）；
// 未开始 = 所有窗口均为 0 或没有窗口；其余为使用中。
func classifySubscriptionAccount(u *SubscriptionUsage) string {
	if u == nil {
		return SubscriptionAccountNotStarted
	}
	for _, w := range []*SubscriptionUsageWindow{u.FiveHour, u.SevenDay} {
		if w != nil && w.Utilization >= 100 {
			return SubscriptionAccountExhausted
		}
	}
	for _, w := range []*SubscriptionUsageWindow{u.FiveHour, u.SevenDay, u.SevenDaySonnet, u.SevenDayFable} {
		if w != nil && w.Utilization > 0 {
			return SubscriptionAccountInUse
		}
	}
	return SubscriptionAccountNotStarted
}
