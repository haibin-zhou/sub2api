package service

import (
	"context"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// 闲置账号池（Goreach 专属席位）：订阅到期后把专属分组里的上游账号收回同档位空闲池分组，
// 续费后再从池中补回。本文件放类型与纯规则，事务在 repository/seat_pool_repo.go。

const (
	// SettingKeySeatReclaimMode 三档开关。
	SettingKeySeatReclaimMode = "seat_reclaim_mode"

	SeatPoolModeOff    = "off"
	SeatPoolModeDryRun = "dry_run"
	SeatPoolModeOn     = "on"

	// SettingKeySeatProvisionEnabled 新客户付款后自动开通开关，默认关。
	SettingKeySeatProvisionEnabled = "seat_provision_enabled"

	SeatKindReclaim   = "reclaim"
	SeatKindProvision = "provision"

	SeatTierStandard = "standard"
	SeatTierPremium  = "premium"

	SeatStatusDryRun    = "dry_run"
	SeatStatusOpen      = "open"
	SeatStatusAllocated = "allocated"
	SeatStatusManual    = "manual"

	SeatIdleProblemMissing   = "missing"
	SeatIdleProblemDuplicate = "duplicate"
	SeatIdleProblemInvalid   = "invalid"

	SeatReasonAuthError       = "auth_error"
	SeatReasonDisabled        = "disabled"
	SeatReasonNoProxy         = "no_proxy"
	SeatReasonUnschedulable   = "unschedulable"
	SeatReasonRateLimited     = "rate_limited"
	SeatReasonTempUnavailable = "temp_unavailable"
	SeatReasonMultiGroup      = "multi_group"
)

// SeatTiers 页面与回收按此顺序处理。
var SeatTiers = []string{SeatTierStandard, SeatTierPremium}

// seatPlanPattern 套餐占位分组名：档位，可带席位数，如 Standard、Premium x 2。
var seatPlanPattern = regexp.MustCompile(`^(Standard|Premium)(?: x ([1-9][0-9]?))?$`)

// IdleGroupName 档位对应的空闲池分组名（精确匹配）。
func IdleGroupName(tier string) string {
	if tier == SeatTierPremium {
		return "Idle:Premium"
	}
	return "Idle:Standard"
}

// SeatTierLabel 账号备注中的档位写法。
func SeatTierLabel(tier string) string {
	if tier == SeatTierPremium {
		return "Premium"
	}
	return "Standard"
}

// SeatTierOfGroupName 返回专属席位分组的档位。名称须为「占位分组名:<后缀>」，
// 占位分组名为 Standard / Premium，可带「 x N」（与 isSeatGroupOfPlanGroup 同样的比较方式）。
// 占位分组本身与 Idle:* 一律不识别。
func SeatTierOfGroupName(name string) (string, bool) {
	trimmed := strings.TrimSpace(name)
	idx := strings.Index(trimmed, ":")
	if idx <= 0 {
		return "", false
	}
	plan := trimmed[:idx]
	if !isSeatGroupOfPlanGroup(trimmed, plan) {
		return "", false
	}
	m := seatPlanPattern.FindStringSubmatch(plan)
	if m == nil {
		return "", false
	}
	return seatTierOfPlanName(m[1]), true
}

func seatTierOfPlanName(name string) string {
	if name == "Premium" {
		return SeatTierPremium
	}
	return SeatTierStandard
}

// SeatPlanOfPlaceholder 识别套餐占位分组名，返回档位与席位数。
func SeatPlanOfPlaceholder(name string) (tier string, seats int, ok bool) {
	m := seatPlanPattern.FindStringSubmatch(strings.TrimSpace(name))
	if m == nil {
		return "", 0, false
	}
	seats = 1
	if m[2] != "" {
		seats, _ = strconv.Atoi(m[2])
	}
	return seatTierOfPlanName(m[1]), seats, true
}

// newSeatGroup 专属席位分组。除名称与倍率外，各字段与后台「新建分组」（anthropic、独占、订阅，
// 表单默认值）落库结果一致，由集成测试逐列比对。
func newSeatGroup(rateMultiplier float64) Group {
	return Group{
		Platform:                     PlatformAnthropic,
		RateMultiplier:               rateMultiplier,
		IsExclusive:                  true,
		Status:                       StatusActive,
		SubscriptionType:             SubscriptionTypeSubscription,
		LongContextPricingEnabled:    true,
		ModelPricing:                 []ChannelModelPricing{},
		ImageRateMultiplier:          1,
		BatchImageDiscountMultiplier: defaultBatchImageDiscountMultiplier,
		BatchImageHoldMultiplier:     defaultBatchImageHoldMultiplier,
		VideoRateMultiplier:          1,
		PeakRateMultiplier:           1,
		MCPXMLInject:                 true,
		SupportedModelScopes:         []string{"claude", "gemini_text", "gemini_image"},
		MaxReasoningEffortOverLimit:  "downgrade",
		ReasoningEffortMappings:      []ReasoningEffortMapping{},
	}
}

// SeatProvisionInput 一次自动开通。
type SeatProvisionInput struct {
	OrderID            int64
	UserID             int64
	PlaceholderGroupID int64
	// LeaseVersion 履约租约（订单 updated_at），改订单分组时复核。
	LeaseVersion time.Time
	PaidAt       time.Time
	Now          time.Time
	Seats        int
	Tier         string
	// Group 新分组的模板（名称由仓储在锁内确定，倍率取自占位分组）。
	Group Group
}

// SeatProvisionResult 开通结果；GroupID 为 0 表示本订单无需处理。
type SeatProvisionResult struct {
	GroupID   int64
	Created   bool
	MovedKeys []string
}

// SeatAllocateResult 单个分组一次补号处理的结果。
type SeatAllocateResult struct {
	Allocated int
	// ShiftedUserID 非 0 表示该用户在本分组的订阅起算时间已平移，需失效订阅缓存。
	ShiftedUserID int64
}

// SeatAccountUnavailableReason 池中账号不可分配的原因，空串表示可分配。
// groupCount 为账号绑定的分组数（未分组账号传 0）。
func SeatAccountUnavailableReason(a *Account, hasProxy bool, groupCount int, now time.Time) string {
	switch {
	case a.Status == StatusError:
		return SeatReasonAuthError
	case a.Status != StatusActive:
		return SeatReasonDisabled
	case !hasProxy:
		return SeatReasonNoProxy
	case groupCount > 1:
		return SeatReasonMultiGroup
	case (a.RateLimitResetAt != nil && now.Before(*a.RateLimitResetAt)) || (a.OverloadUntil != nil && now.Before(*a.OverloadUntil)):
		return SeatReasonRateLimited
	case a.TempUnschedulableUntil != nil && now.Before(*a.TempUnschedulableUntil):
		return SeatReasonTempUnavailable
	case !a.IsSchedulable():
		return SeatReasonUnschedulable
	}
	return ""
}

// SeatUsage7dPercent 账号 7 天额度使用率（百分比）；未知返回 nil，窗口已重置记 0。
func SeatUsage7dPercent(extra map[string]any, now time.Time) *float64 {
	if _, ok := extra["passive_usage_7d_utilization"]; !ok || extra["passive_usage_7d_utilization"] == nil {
		return nil
	}
	v := parseExtraFloat64(extra["passive_usage_7d_utilization"]) * 100
	if reset := parseExtraFloat64(extra["passive_usage_7d_reset"]); reset > 0 && !time.Unix(int64(reset), 0).After(now) {
		v = 0
	}
	return &v
}

// SeatPoolCandidate 可分配的池内账号。
type SeatPoolCandidate struct {
	AccountID int64
	Usage7d   *float64
}

// RankSeatCandidates 先选原账号，其余按 7 天使用率从低到高（未知排最后），最后按 ID。
func RankSeatCandidates(c []SeatPoolCandidate, originals map[int64]bool) {
	sort.SliceStable(c, func(i, j int) bool {
		a, b := c[i], c[j]
		if originals[a.AccountID] != originals[b.AccountID] {
			return originals[a.AccountID]
		}
		return seatUsageLess(a.Usage7d, b.Usage7d, a.AccountID, b.AccountID)
	})
}

// seatUsageLess 7 天使用率从低到高，未知排最后，相同按 ID。
func seatUsageLess(a, b *float64, aID, bID int64) bool {
	if (a == nil) != (b == nil) {
		return a != nil
	}
	if a != nil && *a != *b {
		return *a < *b
	}
	return aID < bID
}

// SeatOpenRow 一条待补席位。
type SeatOpenRow struct {
	ID        int64
	AccountID int64
}

// SeatSettlement 由某账号结清某条待补记录。
type SeatSettlement struct {
	RowID     int64
	AccountID int64
}

// PlanManualSettlements 识别管理员手动绑回的账号（当前在分组内、且不在本周期记账中的账号），
// 每个结清一条待补记录（优先原账号对应的那条，否则最早的）。返回结清计划与剩余待补行。
func PlanManualSettlements(open []SeatOpenRow, bound []int64, known map[int64]bool) ([]SeatSettlement, []SeatOpenRow) {
	remaining := append([]SeatOpenRow(nil), open...)
	var manual []int64
	for _, id := range bound {
		if !known[id] {
			manual = append(manual, id)
		}
	}
	var out []SeatSettlement
	take := func(i int, account int64) {
		out = append(out, SeatSettlement{RowID: remaining[i].ID, AccountID: account})
		remaining = append(remaining[:i], remaining[i+1:]...)
	}
	var rest []int64
	for _, account := range manual {
		matched := false
		for i := range remaining {
			if remaining[i].AccountID == account {
				take(i, account)
				matched = true
				break
			}
		}
		if !matched {
			rest = append(rest, account)
		}
	}
	for _, account := range rest {
		if len(remaining) == 0 {
			break
		}
		take(0, account)
	}
	return out, remaining
}

// SeatGroupRef 回收/分配的候选分组。
type SeatGroupRef struct {
	ID   int64
	Name string
}

// SeatReclaimResult 单个分组的回收结果。
type SeatReclaimResult struct {
	Reclaimed int // 解绑账号数（演练时为拟回收数）
	Pooled    int // 移入空闲池的账号数
}

// SeatPoolTier 档位空闲池概况。
type SeatPoolTier struct {
	Tier      string `json:"tier"`
	GroupID   *int64 `json:"group_id"`
	GroupName string `json:"group_name"`
	Problem   string `json:"problem"`
	Total     int    `json:"total"`
	Available int    `json:"available"`
}

// 闲置账号状态：可分配（池中且健康）、暂不可分配（池中但有问题）、未入池（没有任何分组）。
const (
	SeatIdleStateAvailable   = "available"
	SeatIdleStateUnavailable = "unavailable"
	SeatIdleStateUngrouped   = "ungrouped"
)

// SeatIdleAccount 闲置账号（不含任何凭证）。未入池的账号 Tier 为空，Reason 仍说明能否直接使用。
type SeatIdleAccount struct {
	ID             int64      `json:"id"`
	Name           string     `json:"name"`
	Tier           string     `json:"tier"`
	State          string     `json:"state"`
	Notes          string     `json:"notes"`
	Reason         string     `json:"reason"`
	Usage7dPercent *float64   `json:"usage_7d_percent"`
	EnteredAt      *time.Time `json:"entered_at"`
}

// SeatIdleFilter 闲置账号列表筛选；空值表示不限。
type SeatIdleFilter struct {
	State  string
	Tier   string
	Search string
}

func (f SeatIdleFilter) match(a *SeatIdleAccount) bool {
	if (f.State != "" && a.State != f.State) || (f.Tier != "" && a.Tier != f.Tier) {
		return false
	}
	q := strings.ToLower(strings.TrimSpace(f.Search))
	return q == "" || strings.Contains(strings.ToLower(a.Name), q) ||
		strings.Contains(strings.ToLower(a.Notes), q) || strconv.FormatInt(a.ID, 10) == q
}

// SortSeatIdleAccounts 可分配的在前，其次暂不可分配、未入池；同状态按档位，
// 档位内与 RankSeatCandidates 一致，即页面顺序就是系统分配的先后（原账号优先除外）。
func SortSeatIdleAccounts(list []SeatIdleAccount) {
	states := map[string]int{SeatIdleStateAvailable: 0, SeatIdleStateUnavailable: 1, SeatIdleStateUngrouped: 2}
	tiers := map[string]int{SeatTierStandard: 0, SeatTierPremium: 1}
	sort.SliceStable(list, func(i, j int) bool {
		a, b := &list[i], &list[j]
		if a.State != b.State {
			return states[a.State] < states[b.State]
		}
		if a.Tier != b.Tier {
			return tiers[a.Tier] < tiers[b.Tier]
		}
		return seatUsageLess(a.Usage7dPercent, b.Usage7dPercent, a.ID, b.ID)
	})
}

// SeatPoolSummary 号池总览：Total = 使用中 + 闲置（可分配 + 暂不可分配 + 未入池）。
type SeatPoolSummary struct {
	Total       int `json:"total"`
	InUse       int `json:"in_use"`
	Expired     int `json:"expired"` // 使用中的账号里，客户订阅已到期、尚未回收的
	Available   int `json:"available"`
	Unavailable int `json:"unavailable"`
	Ungrouped   int `json:"ungrouped"`
}

// SeatPending 待补席位（分组仍有有效订阅）。
type SeatPending struct {
	GroupID      int64     `json:"group_id"`
	GroupName    string    `json:"group_name"`
	UserID       int64     `json:"user_id"`
	UserEmail    string    `json:"user_email"`
	Tier         string    `json:"tier"`
	Missing      int       `json:"missing"`
	WaitingSince time.Time `json:"waiting_since"`
	Kind         string    `json:"kind"`
}

// 已付款但不能自动开通、需人工核对的原因。
const (
	SeatReviewMultipleOrders = PlaceholderHoldMultipleOrders // 占位订阅记有多笔付款
	SeatReviewExistingSeat   = "existing_seat"               // 客户已有专属席位，可能是续费误落到占位分组
	SeatReviewOrderStatus    = "order_status"                // 订单在退款流程中或已部分退款
)

// SeatPlaceholder 已付款、仍停在占位分组上的订阅。Review 为空表示可以自动开通。
type SeatPlaceholder struct {
	SubscriptionID int64  `json:"subscription_id"`
	UserID         int64  `json:"user_id"`
	UserEmail      string `json:"user_email"`
	GroupName      string `json:"group_name"`
	Review         string `json:"review"`

	GroupID        int64     `json:"-"`
	RateMultiplier float64   `json:"-"`
	OrderID        int64     `json:"-"`
	PaidAt         time.Time `json:"-"`
}

// SeatPlaceholderInput 为一条占位订阅补做开通；归属与付款情况在事务内重新核对。
type SeatPlaceholderInput struct {
	SubscriptionID int64
	UserID         int64
	Now            time.Time
	Group          Group // 新分组模板，同 SeatProvisionInput
}

// SeatAssignment 一个客户本次分到的账号数。
type SeatAssignment struct {
	GroupID   int64  `json:"group_id"`
	GroupName string `json:"group_name"`
	UserEmail string `json:"user_email"`
	Accounts  int    `json:"accounts"`
}

// SeatPoolFill 账号入池后的处理结果。数组字段永不为 null。
type SeatPoolFill struct {
	Assigned []SeatAssignment  `json:"assigned"`
	Review   []SeatPlaceholder `json:"review"`
}

// SeatRecord 回收/分配记录。
type SeatRecord struct {
	ID                    int64      `json:"id"`
	GroupID               int64      `json:"group_id"`
	GroupName             string     `json:"group_name"`
	Tier                  string     `json:"tier"`
	Status                string     `json:"status"`
	Kind                  string     `json:"kind"`
	AccountID             *int64     `json:"account_id"`
	AccountName           string     `json:"account_name"`
	AllocatedAccountID    *int64     `json:"allocated_account_id"`
	AllocatedAccountName  string     `json:"allocated_account_name"`
	SubscriptionExpiresAt *time.Time `json:"subscription_expires_at"`
	SettledAt             *time.Time `json:"settled_at"`
	CreatedAt             time.Time  `json:"created_at"`
}

// SeatPoolOverview 席位池页面数据。数组字段永不为 null。
type SeatPoolOverview struct {
	Mode             string          `json:"mode"`
	CanChangeMode    bool            `json:"can_change_mode"`
	ProvisionEnabled bool            `json:"provision_enabled"`
	Summary          SeatPoolSummary `json:"summary"`
	Tiers            []SeatPoolTier  `json:"tiers"`
	Pending          []SeatPending   `json:"pending"`
	Records          []SeatRecord    `json:"records"`
}

// SeatPoolRepository 每个写方法是单个数据库事务（锁顺序：分组 → 订阅 → 记录 → 账号/绑定），
// 事务内不做任何外部调用。
type SeatPoolRepository interface {
	ListReclaimCandidates(ctx context.Context, now time.Time) ([]SeatGroupRef, error)
	ReclaimGroup(ctx context.Context, groupID int64, now time.Time, dryRun bool) (SeatReclaimResult, error)
	// ListPendingGroups 有待补记录且有有效订阅的分组，先付款/续费的在前。
	ListPendingGroups(ctx context.Context, now time.Time) ([]SeatPending, error)
	HasOpenSeats(ctx context.Context, groupID int64) (bool, error)
	// AllocateGroup 处理一个分组的待补席位：待补期间平移订阅起算时间，结清手动绑定，再从空闲池补号。
	AllocateGroup(ctx context.Context, groupID int64, now time.Time) (SeatAllocateResult, error)
	// ProvisionSeat 单事务完成专属分组、订单指向、待补记录与 Key 迁移。
	ProvisionSeat(ctx context.Context, in SeatProvisionInput) (SeatProvisionResult, error)
	// ListPaidPlaceholders 已付款、仍停在占位分组上且未到期的订阅，含需人工核对的。
	ListPaidPlaceholders(ctx context.Context, now time.Time) ([]SeatPlaceholder, error)
	// ProvisionPlaceholder 单事务把占位订阅转入专属分组并登记待补席位；已不符合条件时返回零值。
	ProvisionPlaceholder(ctx context.Context, in SeatPlaceholderInput) (SeatProvisionResult, error)
	// HasIdleGroup 其中是否有空闲池分组。
	HasIdleGroup(ctx context.Context, groupIDs []int64) (bool, error)
	// RetirePlaceholder 客户已有专属席位订阅后，撤销其同档占位订阅并把占位分组上的 Key 改到专属分组。
	// createdBefore 非 nil 时只撤销在此之前创建的占位订阅。
	RetirePlaceholder(ctx context.Context, userID, seatGroupID int64, createdBefore *time.Time) (PlaceholderRetirement, error)
	// ProvisioningGroups 返回其中仍在等待账号的分组（新开通，或已续费待补号）。
	ProvisioningGroups(ctx context.Context, groupIDs []int64) (map[int64]bool, error)
	// MoveToPool 把无任何分组的 Anthropic 账号绑到档位空闲池，返回空闲池分组 ID。
	MoveToPool(ctx context.Context, accountID int64, tier string) (int64, error)
	Overview(ctx context.Context, now time.Time) (*SeatPoolOverview, error)
	// ListIdleAccounts 全部闲置账号：两个空闲池内的，以及没有任何分组的 Anthropic 账号。
	ListIdleAccounts(ctx context.Context, now time.Time) ([]SeatIdleAccount, error)
}

// PlaceholderHoldMultipleOrders 占位订阅记有多笔付款，可能还有未开通的席位，须人工核对后撤销。
const PlaceholderHoldMultipleOrders = "multiple_orders"

// PlaceholderRetirement 占位订阅的自动撤销结果。
type PlaceholderRetirement struct {
	RevokedSubscriptionIDs []int64  `json:"revoked_subscription_ids"`
	GroupName              string   `json:"group_name"`
	MovedKeyCount          int      `json:"moved_key_count"`
	HoldReason             string   `json:"hold_reason,omitempty"`
	GroupIDs               []int64  `json:"-"`
	MovedKeys              []string `json:"-"`
}

// PlaceholderNameOfSeatGroup 专属席位分组对应的占位分组名，如「Standard:<邮箱>」→「Standard」。
func PlaceholderNameOfSeatGroup(name string) (string, bool) {
	if _, ok := SeatTierOfGroupName(name); !ok {
		return "", false
	}
	plan, _, _ := strings.Cut(strings.TrimSpace(name), ":")
	return plan, true
}

var paymentOrderNotePattern = regexp.MustCompile(`(?m)^\s*payment order [0-9]+\s*$`)

// PaymentOrderNoteIDs 订阅备注中记录的付款订单号，按出现顺序。
func PaymentOrderNoteIDs(notes string) []int64 {
	var out []int64
	for _, line := range paymentOrderNotePattern.FindAllString(notes, -1) {
		if id, err := strconv.ParseInt(strings.TrimPrefix(strings.TrimSpace(line), "payment order "), 10, 64); err == nil {
			out = append(out, id)
		}
	}
	return out
}

// PaymentOrderNoteCount 订阅备注中记录的付款订单数。
func PaymentOrderNoteCount(notes string) int {
	return len(paymentOrderNotePattern.FindAllString(notes, -1))
}
