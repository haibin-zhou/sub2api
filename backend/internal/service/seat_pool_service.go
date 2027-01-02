package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"strconv"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const seatPoolHookTimeout = 30 * time.Second

// SeatPoolService 闲置账号池。
type SeatPoolService struct {
	repo        SeatPoolRepository
	settingRepo SettingRepository
	now         func() time.Time
	// 提交后失效缓存用；未注入时跳过。
	subscriptionSvc *SubscriptionService
	authCache       APIKeyAuthCacheInvalidator
}

// SetCacheInvalidators 注入订阅与 API Key 认证缓存失效能力。
func (s *SeatPoolService) SetCacheInvalidators(subscriptionSvc *SubscriptionService, authCache APIKeyAuthCacheInvalidator) {
	s.subscriptionSvc, s.authCache = subscriptionSvc, authCache
}

// ProvisionEnabled 自动开通开关；读取失败按关。
func (s *SeatPoolService) ProvisionEnabled(ctx context.Context) bool {
	if s == nil || s.settingRepo == nil {
		return false
	}
	v, err := s.settingRepo.GetValue(ctx, SettingKeySeatProvisionEnabled)
	if err != nil {
		if !errors.Is(err, ErrSettingNotFound) {
			slog.Warn("seat pool: read provision switch failed, treating as off", "error", err)
		}
		return false
	}
	return v == "true"
}

// SetProvisionEnabled 保存自动开通开关。
func (s *SeatPoolService) SetProvisionEnabled(ctx context.Context, enabled bool) error {
	return s.settingRepo.Set(ctx, SettingKeySeatProvisionEnabled, strconv.FormatBool(enabled))
}

// canAllocate 续费补号在「回收 = on」或「自动开通 = 开」任一成立时运行。
// 已付款待开通的席位不受此限制，见 AllocatePending。
func (s *SeatPoolService) canAllocate(ctx context.Context) bool {
	return s.Mode(ctx) == SeatPoolModeOn || s.ProvisionEnabled(ctx)
}

// ProvisionForOrder 占位分组订单的自动开通，返回订单应使用的分组 ID（不需处理时为 0）。
// 调用方在出错时必须回退到现有流程。
func (s *SeatPoolService) ProvisionForOrder(ctx context.Context, order *dbent.PaymentOrder, leaseVersion time.Time, placeholder *Group) (groupID int64, err error) {
	if s == nil || order == nil || placeholder == nil || !s.ProvisionEnabled(ctx) {
		return 0, nil
	}
	tier, seats, ok := SeatPlanOfPlaceholder(placeholder.Name)
	if !ok || !placeholder.IsSubscriptionType() || placeholder.Platform != PlatformAnthropic {
		return 0, nil
	}
	defer func() {
		if r := recover(); r != nil {
			slog.Error("seat pool: provisioning panicked", "order_id", order.ID, "panic", r, "stack", string(debug.Stack()))
			groupID, err = 0, fmt.Errorf("seat provisioning panicked: %v", r)
		}
	}()
	now := s.now()
	paidAt := now
	if order.PaidAt != nil {
		paidAt = *order.PaidAt
	}
	res, err := s.repo.ProvisionSeat(ctx, SeatProvisionInput{
		OrderID: order.ID, UserID: order.UserID, PlaceholderGroupID: placeholder.ID,
		LeaseVersion: leaseVersion, PaidAt: paidAt, Now: now, Seats: seats, Tier: tier,
		Group: newSeatGroup(placeholder.RateMultiplier),
	})
	if err != nil {
		return 0, err
	}
	if s.authCache != nil {
		for _, key := range res.MovedKeys {
			s.authCache.InvalidateAuthCacheByKey(context.WithoutCancel(ctx), key)
		}
	}
	if res.GroupID > 0 {
		slog.Info("seat pool: provisioned", "order_id", order.ID, "group_id", res.GroupID, "created", res.Created, "moved_keys", len(res.MovedKeys))
	}
	return res.GroupID, nil
}

// ProvisioningGroups 供客户订阅列表标记「账号准备中」；查询失败按无。
func (s *SeatPoolService) ProvisioningGroups(ctx context.Context, groupIDs []int64) map[int64]bool {
	if s == nil || len(groupIDs) == 0 {
		return nil
	}
	out, err := s.repo.ProvisioningGroups(ctx, groupIDs)
	if err != nil {
		slog.Warn("seat pool: provisioning lookup failed", "error", err)
		return nil
	}
	return out
}

func NewSeatPoolService(repo SeatPoolRepository, settingRepo SettingRepository) *SeatPoolService {
	return &SeatPoolService{repo: repo, settingRepo: settingRepo, now: time.Now}
}

func validSeatPoolMode(mode string) bool {
	return mode == SeatPoolModeOff || mode == SeatPoolModeDryRun || mode == SeatPoolModeOn
}

// Mode 读取开关；读取失败或值未知一律按 off。
func (s *SeatPoolService) Mode(ctx context.Context) string {
	if s == nil || s.settingRepo == nil {
		return SeatPoolModeOff
	}
	v, err := s.settingRepo.GetValue(ctx, SettingKeySeatReclaimMode)
	if err != nil {
		if !errors.Is(err, ErrSettingNotFound) {
			slog.Warn("seat pool: read mode failed, treating as off", "error", err)
		}
		return SeatPoolModeOff
	}
	if !validSeatPoolMode(v) {
		return SeatPoolModeOff
	}
	return v
}

// SetMode 保存开关。
func (s *SeatPoolService) SetMode(ctx context.Context, mode string) error {
	if !validSeatPoolMode(mode) {
		return infraerrors.BadRequest("SEAT_POOL_MODE_INVALID", "mode must be off, dry_run or on")
	}
	return s.settingRepo.Set(ctx, SettingKeySeatReclaimMode, mode)
}

// ReclaimDue 回收所有到期、或因退款被撤销的席位；单个分组失败只记日志。
func (s *SeatPoolService) ReclaimDue(ctx context.Context) error {
	mode := s.Mode(ctx)
	if mode == SeatPoolModeOff {
		return nil
	}
	now := s.now()
	groups, err := s.repo.ListReclaimCandidates(ctx, now)
	if err != nil {
		return err
	}
	for _, g := range groups {
		if _, ok := SeatTierOfGroupName(g.Name); !ok {
			slog.Warn("seat pool: expired group has no recognisable tier, skipped", "group_id", g.ID, "group_name", g.Name)
			continue
		}
		res, err := s.repo.ReclaimGroup(ctx, g.ID, now, mode == SeatPoolModeDryRun)
		if err != nil {
			slog.Error("seat pool: reclaim failed", "group_id", g.ID, "error", err)
			continue
		}
		if res.Reclaimed > 0 {
			slog.Info("seat pool: reclaimed", "group_id", g.ID, "mode", mode, "accounts", res.Reclaimed, "pooled", res.Pooled)
		}
	}
	return nil
}

// AllocateForGroup 为分组补回缺少的账号；回收 = on 或自动开通 = 开时执行。
func (s *SeatPoolService) AllocateForGroup(ctx context.Context, groupID int64) (int, error) {
	if !s.canAllocate(ctx) {
		return 0, nil
	}
	return s.allocateGroup(ctx, groupID)
}

func (s *SeatPoolService) allocateGroup(ctx context.Context, groupID int64) (int, error) {
	res, err := s.repo.AllocateGroup(ctx, groupID, s.now())
	if res.ShiftedUserID > 0 && s.subscriptionSvc != nil {
		if cacheErr := s.subscriptionSvc.invalidateSubscriptionCaches(res.ShiftedUserID, groupID); cacheErr != nil {
			slog.Warn("seat pool: invalidate subscription cache failed", "group_id", groupID, "error", cacheErr)
		}
	}
	if res.Allocated > 0 {
		slog.Info("seat pool: allocated", "group_id", groupID, "accounts", res.Allocated)
	}
	return res.Allocated, err
}

// AllocatePending 按付款/续费先后为所有待补分组补号；单个分组失败只记日志。
// 两个开关都关时仍处理已付款待开通的分组：关闭自动开通只停止新的开通，不能丢下已在排队的客户。
func (s *SeatPoolService) AllocatePending(ctx context.Context) error {
	_, err := s.allocatePending(ctx)
	return err
}

func (s *SeatPoolService) allocatePending(ctx context.Context) ([]SeatAssignment, error) {
	pending, err := s.repo.ListPendingGroups(ctx, s.now())
	if err != nil {
		return nil, err
	}
	var out []SeatAssignment
	all := s.canAllocate(ctx)
	for _, p := range pending {
		if !all && p.Kind != SeatKindProvision {
			continue
		}
		n, err := s.allocateGroup(ctx, p.GroupID)
		if err != nil {
			slog.Error("seat pool: allocate failed", "group_id", p.GroupID, "error", err)
		}
		if n > 0 {
			out = append(out, SeatAssignment{GroupID: p.GroupID, GroupName: p.GroupName, UserEmail: p.UserEmail, Accounts: n})
		}
	}
	return out, nil
}

// OnSubscriptionPaid 订阅订单完成后的挂点：该分组有待补席位时立即补号。
// 走排队逻辑，避免后付款者插到更早等待者前面。任何错误只记日志，不影响订单。
func (s *SeatPoolService) OnSubscriptionPaid(ctx context.Context, groupID int64) {
	if s == nil {
		return
	}
	defer func() {
		if r := recover(); r != nil {
			slog.Error("seat pool: payment hook panicked", "group_id", groupID, "panic", r, "stack", string(debug.Stack()))
		}
	}()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), seatPoolHookTimeout)
	defer cancel()
	open, err := s.repo.HasOpenSeats(ctx, groupID)
	if err == nil && open {
		err = s.AllocatePending(ctx)
	}
	if err != nil {
		slog.Error("seat pool: payment hook failed", "group_id", groupID, "error", err)
	}
}

// OnPoolEntry 账号进入空闲池后的挂点：先把已付款、仍停在占位分组上的客户转入排队，
// 再按付款先后分配。任何错误只记日志，不影响入池；没分到的由定时任务继续补。
func (s *SeatPoolService) OnPoolEntry(ctx context.Context) (out SeatPoolFill) {
	out = SeatPoolFill{Assigned: []SeatAssignment{}, Review: []SeatPlaceholder{}}
	if s == nil {
		return out
	}
	defer func() {
		if r := recover(); r != nil {
			slog.Error("seat pool: entry hook panicked", "panic", r, "stack", string(debug.Stack()))
		}
	}()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), seatPoolHookTimeout)
	defer cancel()
	if s.ProvisionEnabled(ctx) {
		out.Review = append(out.Review, s.provisionPlaceholders(ctx)...)
	}
	assigned, err := s.allocatePending(ctx)
	if err != nil {
		slog.Error("seat pool: entry hook failed", "error", err)
	}
	out.Assigned = append(out.Assigned, assigned...)
	return out
}

// provisionPlaceholders 为已付款的占位订阅补做开通，返回需人工核对的；单个客户失败只记日志。
func (s *SeatPoolService) provisionPlaceholders(ctx context.Context) []SeatPlaceholder {
	subs, err := s.repo.ListPaidPlaceholders(ctx, s.now())
	if err != nil {
		slog.Error("seat pool: list paid placeholders failed", "error", err)
		return nil
	}
	var review []SeatPlaceholder
	for _, p := range subs {
		if p.Review != "" {
			slog.Warn("seat pool: paid placeholder needs review", "subscription_id", p.SubscriptionID, "user_id", p.UserID, "reason", p.Review)
			review = append(review, p)
			continue
		}
		res, err := s.repo.ProvisionPlaceholder(ctx, SeatPlaceholderInput{
			SubscriptionID: p.SubscriptionID, UserID: p.UserID, Now: s.now(), Group: newSeatGroup(p.RateMultiplier),
		})
		if err != nil {
			slog.Error("seat pool: provision placeholder failed", "subscription_id", p.SubscriptionID, "user_id", p.UserID, "error", err)
			continue
		}
		if res.GroupID == 0 {
			continue
		}
		if s.authCache != nil {
			for _, key := range res.MovedKeys {
				s.authCache.InvalidateAuthCacheByKey(ctx, key)
			}
		}
		if s.subscriptionSvc != nil {
			for _, id := range []int64{p.GroupID, res.GroupID} {
				if err := s.subscriptionSvc.invalidateSubscriptionCaches(p.UserID, id); err != nil {
					slog.Warn("seat pool: invalidate subscription cache failed", "group_id", id, "error", err)
				}
			}
		}
		slog.Info("seat pool: placeholder provisioned", "subscription_id", p.SubscriptionID, "order_id", p.OrderID,
			"group_id", res.GroupID, "created", res.Created, "moved_keys", len(res.MovedKeys))
	}
	return review
}

// OnAccountGroupsBound 账号改绑分组后的挂点：绑到空闲池分组时等同入池。
func (s *SeatPoolService) OnAccountGroupsBound(ctx context.Context, groupIDs []int64) {
	if s == nil || len(groupIDs) == 0 {
		return
	}
	idle, err := s.repo.HasIdleGroup(context.WithoutCancel(ctx), groupIDs)
	if err != nil {
		slog.Error("seat pool: idle group lookup failed", "error", err)
	}
	if idle {
		s.OnPoolEntry(ctx)
	}
}

// Overview 席位池页面数据。
func (s *SeatPoolService) Overview(ctx context.Context) (*SeatPoolOverview, error) {
	out, err := s.repo.Overview(ctx, s.now())
	if err != nil {
		return nil, err
	}
	out.Mode = s.Mode(ctx)
	out.ProvisionEnabled = s.ProvisionEnabled(ctx)
	return out, nil
}

// ListIdleAccounts 分页查询闲置账号。能否分配由账号实时状态推算，无法用 SQL 表达；
// 闲置账号数量有限，因此读出后在内存中筛选分页。
func (s *SeatPoolService) ListIdleAccounts(ctx context.Context, f SeatIdleFilter, page, pageSize int) ([]SeatIdleAccount, int, error) {
	switch f.State {
	case "", SeatIdleStateAvailable, SeatIdleStateUnavailable, SeatIdleStateUngrouped:
	default:
		return nil, 0, infraerrors.BadRequest("SEAT_POOL_STATE_INVALID", "state must be available, unavailable or ungrouped")
	}
	if f.Tier != "" && f.Tier != SeatTierStandard && f.Tier != SeatTierPremium {
		return nil, 0, infraerrors.BadRequest("SEAT_POOL_TIER_INVALID", "tier must be standard or premium")
	}
	all, err := s.repo.ListIdleAccounts(ctx, s.now())
	if err != nil {
		return nil, 0, err
	}
	matched := make([]SeatIdleAccount, 0, len(all))
	for i := range all {
		if f.match(&all[i]) {
			matched = append(matched, all[i])
		}
	}
	SortSeatIdleAccounts(matched)
	total := len(matched)
	if page < 1 || pageSize < 1 || page-1 >= (total+pageSize-1)/pageSize {
		return []SeatIdleAccount{}, total, nil
	}
	start := (page - 1) * pageSize
	return matched[start:min(start+pageSize, total)], total, nil
}

// MoveToPool 手动把未分组账号移入空闲池（任何模式下可用）。
func (s *SeatPoolService) MoveToPool(ctx context.Context, accountID int64, tier string) (int64, error) {
	if tier != SeatTierStandard && tier != SeatTierPremium {
		return 0, infraerrors.BadRequest("SEAT_POOL_TIER_INVALID", "tier must be standard or premium")
	}
	return s.repo.MoveToPool(ctx, accountID, tier)
}

// RetirePlaceholder 手动分配专属席位后的收尾，避免客户创建 Key 时误选没有账号的占位分组。
// 失败只记日志，不影响已完成的分配；没有可处理的内容时返回 nil。
func (s *SeatPoolService) RetirePlaceholder(ctx context.Context, userID int64, seatGroup *Group, createdBefore *time.Time) *PlaceholderRetirement {
	if s == nil || seatGroup == nil {
		return nil
	}
	if _, ok := PlaceholderNameOfSeatGroup(seatGroup.Name); !ok {
		return nil
	}
	ctx = context.WithoutCancel(ctx)
	res, err := s.repo.RetirePlaceholder(ctx, userID, seatGroup.ID, createdBefore)
	if err != nil {
		slog.Error("seat pool: retire placeholder failed", "user_id", userID, "group_id", seatGroup.ID, "error", err)
		return nil
	}
	if s.authCache != nil {
		for _, key := range res.MovedKeys {
			s.authCache.InvalidateAuthCacheByKey(ctx, key)
		}
	}
	if s.subscriptionSvc != nil {
		for _, id := range res.GroupIDs {
			if err := s.subscriptionSvc.invalidateSubscriptionCaches(userID, id); err != nil {
				slog.Warn("seat pool: invalidate subscription cache failed", "group_id", id, "error", err)
			}
		}
	}
	if len(res.RevokedSubscriptionIDs) == 0 && res.MovedKeyCount == 0 && res.HoldReason == "" {
		return nil
	}
	slog.Info("seat pool: placeholder retired", "user_id", userID, "group_id", seatGroup.ID,
		"revoked", res.RevokedSubscriptionIDs, "moved_keys", res.MovedKeyCount, "hold", res.HoldReason)
	return &res
}
