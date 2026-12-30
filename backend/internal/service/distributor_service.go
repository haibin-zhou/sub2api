package service

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"sync"
	"time"
	"unicode/utf8"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/distributor"
	"github.com/Wei-Shaw/sub2api/ent/distributorcommission"
	"github.com/Wei-Shaw/sub2api/ent/paymentorder"
	"github.com/Wei-Shaw/sub2api/ent/user"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	DistributorStatusActive    = "active"
	DistributorStatusSuspended = "suspended"

	CommissionStatusPending = "pending"
	CommissionStatusBilled  = "billed"
	CommissionStatusSettled = "settled"
	CommissionStatusVoid    = "void"

	// CommissionRoleDirect 直接邀请人的佣金；CommissionRoleParent 二级分销时一级分得的部分。
	CommissionRoleDirect = "direct"
	CommissionRoleParent = "parent"

	// CommissionKindFirst 首单佣金；CommissionKindRenewal 续订佣金。
	CommissionKindFirst   = "first"
	CommissionKindRenewal = "renewal"

	distributorDisplayNameMaxRunes = 100
)

var (
	ErrDistributorNotFound              = infraerrors.NotFound("DISTRIBUTOR_NOT_FOUND", "distributor not found")
	ErrDistributorExists                = infraerrors.Conflict("DISTRIBUTOR_EXISTS", "user is already a distributor")
	ErrDistributorInviteeHasOrders      = infraerrors.BadRequest("DISTRIBUTOR_INVITEE_HAS_ORDERS", "invitee already has subscription orders")
	ErrDistributorInviteeBound          = infraerrors.Conflict("DISTRIBUTOR_INVITEE_BOUND", "invitee already has an inviter")
	ErrDistributorInvalidInvitee        = infraerrors.BadRequest("DISTRIBUTOR_INVALID_INVITEE", "invalid invitee")
	ErrDistributorInvalidInput          = infraerrors.BadRequest("DISTRIBUTOR_INVALID_INPUT", "invalid distributor input")
	ErrDistributorUserNotFound          = infraerrors.NotFound("DISTRIBUTOR_USER_NOT_FOUND", "user not found")
	ErrDistributorCommissionNotFound    = infraerrors.NotFound("DISTRIBUTOR_COMMISSION_NOT_FOUND", "commission not found")
	ErrDistributorCommissionNotVoidable = infraerrors.Conflict("DISTRIBUTOR_COMMISSION_NOT_VOIDABLE", "only pending or unpaid-billed commissions can be voided")
	ErrDistributorUserDeleted           = infraerrors.Conflict("DISTRIBUTOR_USER_DELETED", "distributor user has been deleted")
)

var distributorPaidStatuses = []string{OrderStatusPaid, OrderStatusRecharging, OrderStatusCompleted}

type DistributorService struct {
	entClient            *dbent.Client
	settingRepo          SettingRepository
	affiliateRepo        AffiliateRepository
	authCacheInvalidator APIKeyAuthCacheInvalidator
	billingCache         *BillingCacheService
	now                  func() time.Time
	warnMu               sync.Mutex
	warnedRaw            map[string]string // key -> 最近一次已告警的无效原始值
	// beforeSettle 仅测试使用：在每个分销商结算事务开始前调用，用于构造并发交错或注入失败。
	beforeSettle func(ctx context.Context, distID int64) error
	// beforeChildWrite 仅测试使用：在一级写入二级之前调用，用于构造与管理员操作的并发交错。
	beforeChildWrite func()
	// ownership 客户归属；nil 时按邀请人。
	ownership SalesOwnership
}

// SalesOwnership 客户归属解析（SalesService 实现）。
type SalesOwnership interface {
	OwnerAt(ctx context.Context, userID int64, t time.Time) (*int64, error)
	CurrentOwner(ctx context.Context, userID int64) (*int64, error)
	AssignIfUnowned(ctx context.Context, userID, ownerID int64) error
}

func (s *DistributorService) SetSalesOwnership(o SalesOwnership) {
	s.ownership = o
}

// commissionOwner 订单佣金归属：付款时刻的归属销售。
func (s *DistributorService) commissionOwner(ctx context.Context, o *dbent.PaymentOrder) (*int64, error) {
	if s.ownership != nil {
		at := o.PaidAt
		if at == nil {
			at = o.CompletedAt
		}
		return s.ownership.OwnerAt(ctx, o.UserID, *at)
	}
	return s.currentOwner(ctx, o.UserID)
}

func (s *DistributorService) currentOwner(ctx context.Context, userID int64) (*int64, error) {
	if s.ownership != nil {
		return s.ownership.CurrentOwner(ctx, userID)
	}
	summary, err := s.affiliateRepo.EnsureUserAffiliate(ctx, userID)
	if err != nil {
		return nil, err
	}
	return summary.InviterID, nil
}

func NewDistributorService(entClient *dbent.Client, settingRepo SettingRepository, affiliateRepo AffiliateRepository,
	authCacheInvalidator APIKeyAuthCacheInvalidator, billingCache *BillingCacheService) *DistributorService {
	return &DistributorService{entClient: entClient, settingRepo: settingRepo, affiliateRepo: affiliateRepo,
		authCacheInvalidator: authCacheInvalidator, billingCache: billingCache, now: time.Now}
}

// LoadSettings 供只读调用方使用；读取失败时记录告警并回落默认值。
func (s *DistributorService) LoadSettings(ctx context.Context) DistributorSettings {
	st, err := s.loadSettings(ctx)
	if err != nil {
		slog.Warn("distributor: load settings failed, using defaults", "error", err)
	}
	return st
}

// loadSettings 返回读取错误，供记佣等不能静默跳过的路径使用。
func (s *DistributorService) loadSettings(ctx context.Context) (DistributorSettings, error) {
	values := map[string]string{}
	if s.settingRepo != nil {
		m, err := s.settingRepo.GetMultiple(ctx, distributorSettingKeys)
		if err != nil {
			return parseDistributorSettings(values), err
		}
		values = m
	}
	s.warnUnparsableDistributorSettings(values)
	return parseDistributorSettings(values), nil
}

// warnUnparsableDistributorSettings 对无法解析的 JSON 设置告警；同一 key 的同一原始值只告警一次，避免每次读取刷屏。
func (s *DistributorService) warnUnparsableDistributorSettings(v map[string]string) {
	check := func(key string, dst any) {
		raw := v[key]
		if raw == "" || json.Unmarshal([]byte(raw), dst) == nil {
			return
		}
		s.warnMu.Lock()
		if s.warnedRaw == nil {
			s.warnedRaw = map[string]string{}
		}
		last, seen := s.warnedRaw[key]
		s.warnedRaw[key] = raw
		s.warnMu.Unlock()
		if !seen || last != raw {
			slog.Warn("distributor: setting value is not valid JSON, ignored", "key", key)
		}
	}
	check(SettingKeyDistributorPlanTiers, &map[string]string{})
	check(SettingKeyDistributorHolidays, &[]string{})
	check(SettingKeyDistributorExtraWorkdays, &[]string{})
}

// SaveSettings 保存设置；总开关由关变开时记录 distributor_enabled_since，关闭期间完成的订单不追溯计佣。
// 续订默认规则由「不返」变为「返」时记录 distributor_renewal_since。
func (s *DistributorService) SaveSettings(ctx context.Context, st DistributorSettings) error {
	renewal, err := normalizeRenewal(st.Renewal)
	if err != nil {
		return err
	}
	st.Renewal = renewal
	if err := validateDistributorSettings(st); err != nil {
		return infraerrors.BadRequest("DISTRIBUTOR_SETTINGS_INVALID", err.Error())
	}
	cur, err := s.loadSettings(ctx)
	if err != nil {
		return err
	}
	values := encodeDistributorSettings(st)
	if st.Enabled && !cur.Enabled {
		values[SettingKeyDistributorEnabledSince] = s.now().UTC().Format(time.RFC3339)
	}
	if st.Renewal.Mode != RenewalModeNone && cur.Renewal.Mode == RenewalModeNone {
		values[SettingKeyDistributorRenewalSince] = s.now().UTC().Format(time.RFC3339)
	}
	return s.settingRepo.SetMultiple(ctx, values)
}

type DistributorInput struct {
	Status        string   `json:"status"`
	Kind          string   `json:"kind"`
	DisplayName   string   `json:"display_name"`
	Notes         string   `json:"notes"`
	LowAmountUSD  *float64 `json:"low_amount_usd"`
	HighAmountUSD *float64 `json:"high_amount_usd"`
	// Renewal 续订返佣；nil 表示一级跟随默认、二级不返（全量更新语义）。
	Renewal *RenewalRule `json:"renewal"`
}

func validateDistributorInput(in DistributorInput) error {
	if in.Status != "" && in.Status != DistributorStatusActive && in.Status != DistributorStatusSuspended {
		return ErrDistributorInvalidInput
	}
	if in.Kind != "" && in.Kind != "blogger" && in.Kind != "teacher" && in.Kind != "other" {
		return ErrDistributorInvalidInput
	}
	if utf8.RuneCountInString(in.DisplayName) > distributorDisplayNameMaxRunes {
		return ErrDistributorInvalidInput
	}
	for _, a := range []*float64{in.LowAmountUSD, in.HighAmountUSD} {
		if a != nil && (math.IsNaN(*a) || math.IsInf(*a, 0) || *a < 0 || *a > 1000) {
			return ErrDistributorInvalidInput
		}
	}
	if in.Renewal != nil {
		if _, err := normalizeRenewal(*in.Renewal); err != nil {
			return err
		}
	}
	return nil
}

func (s *DistributorService) userExists(ctx context.Context, id int64) error {
	ok, err := s.entClient.User.Query().Where(user.IDEQ(id)).Exist(ctx)
	if err != nil {
		return err
	}
	if !ok {
		return ErrDistributorUserNotFound
	}
	return nil
}

func (s *DistributorService) Certify(ctx context.Context, userID, adminID int64, in DistributorInput) (*dbent.Distributor, error) {
	if err := validateDistributorInput(in); err != nil {
		return nil, err
	}
	if err := s.userExists(ctx, userID); err != nil {
		return nil, err
	}
	if _, err := s.affiliateRepo.EnsureUserAffiliate(ctx, userID); err != nil {
		return nil, err
	}
	status := in.Status
	if status == "" {
		status = DistributorStatusActive
	}
	kind := in.Kind
	if kind == "" {
		kind = "other"
	}
	renewal, err := normalizeRenewalPtr(in.Renewal)
	if err != nil {
		return nil, err
	}
	now := s.now()
	b := s.entClient.Distributor.Create().SetID(userID).SetStatus(status).SetKind(kind).
		SetDisplayName(in.DisplayName).SetNotes(in.Notes).SetNillableLowAmountUsd(in.LowAmountUSD).
		SetNillableHighAmountUsd(in.HighAmountUSD).SetCertifiedBy(adminID).SetCertifiedAt(now).SetActiveSince(now)
	if renewal != nil {
		var since *time.Time
		if renewal.Mode != RenewalModeNone {
			since = &now
		}
		setRenewalFields(b.Mutation(), renewal, since)
	}
	d, err := b.Save(ctx)
	if dbent.IsConstraintError(err) {
		if exists, qerr := s.entClient.Distributor.Query().Where(distributor.IDEQ(userID)).Exist(ctx); qerr == nil && exists {
			return nil, ErrDistributorExists
		}
	}
	return d, err
}

// Update 全量更新可编辑字段；金额传 nil 表示恢复默认值。二级的金额必填且不超过一级标准。
// 续订规则仅在变化时对二级做上限校验。
// 只有状态发生变化时才写状态与管理员停用标记：停用置位，启用清除并刷新 active_since（暂停期间的订单不追溯）。
func (s *DistributorService) Update(ctx context.Context, userID int64, in DistributorInput) (*dbent.Distributor, error) {
	if err := validateDistributorInput(in); err != nil {
		return nil, err
	}
	cur, err := s.entClient.Distributor.Get(ctx, userID)
	if dbent.IsNotFound(err) {
		return nil, ErrDistributorNotFound
	} else if err != nil {
		return nil, err
	}
	renewal, err := normalizeRenewalPtr(in.Renewal)
	if err != nil {
		return nil, err
	}
	st, err := s.loadSettings(ctx)
	if err != nil {
		return nil, err
	}
	isChild := cur.ParentID != nil
	if isChild {
		parent, err := s.entClient.Distributor.Get(ctx, *cur.ParentID)
		if err != nil {
			return nil, err
		}
		if err := s.validateChildAmounts(ctx, parent, in.LowAmountUSD, in.HighAmountUSD, true); err != nil {
			return nil, err
		}
		if renewal != nil && !renewal.equal(childRenewal(cur)) {
			if err := validateChildRenewal(st, parent, *renewal); err != nil {
				return nil, err
			}
		}
	}
	u := s.entClient.Distributor.UpdateOneID(userID).SetNotes(in.Notes).SetDisplayName(in.DisplayName)
	setRenewalFields(u.Mutation(), renewal,
		nextRenewalSince(st, isChild, distributorRenewal(cur), cur.RenewalSince, renewal, s.now()))
	if in.Status != "" && in.Status != cur.Status {
		u.SetStatus(in.Status).SetSuspendedByAdmin(in.Status == DistributorStatusSuspended)
		if in.Status == DistributorStatusActive {
			u.SetActiveSince(s.now())
		}
	}
	if in.Kind != "" {
		u.SetKind(in.Kind)
	}
	if in.LowAmountUSD != nil {
		u.SetLowAmountUsd(*in.LowAmountUSD)
	} else {
		u.ClearLowAmountUsd()
	}
	if in.HighAmountUSD != nil {
		u.SetHighAmountUsd(*in.HighAmountUSD)
	} else {
		u.ClearHighAmountUsd()
	}
	d, err := u.Save(ctx)
	if dbent.IsNotFound(err) {
		return nil, ErrDistributorNotFound
	}
	return d, err
}

// SetStatus 管理员启用开关：只改状态相关字段。停用同时置管理员停用标记（已被一级停用的二级也会被锁定）。
func (s *DistributorService) SetStatus(ctx context.Context, userID int64, status string) (*dbent.Distributor, error) {
	if status != DistributorStatusActive && status != DistributorStatusSuspended {
		return nil, ErrDistributorInvalidInput
	}
	u := s.entClient.Distributor.Update().Where(distributor.IDEQ(userID))
	switch status {
	case DistributorStatusSuspended:
		u.SetStatus(status).SetSuspendedByAdmin(true)
	case DistributorStatusActive:
		// 仅停用 -> 启用时刷新 active_since；本已启用则无需写入。
		u.Where(distributor.StatusEQ(DistributorStatusSuspended)).
			SetStatus(status).SetSuspendedByAdmin(false).SetActiveSince(s.now())
	}
	if _, err := u.Save(ctx); err != nil {
		return nil, err
	}
	d, err := s.entClient.Distributor.Get(ctx, userID)
	if dbent.IsNotFound(err) {
		return nil, ErrDistributorNotFound
	}
	return d, err
}

// isActiveDistributorID 生效分销商的唯一判定：本人启用，且（无上级或上级启用）。
func isActiveDistributorID(ctx context.Context, c *dbent.Client, userID int64) (bool, error) {
	d, err := c.Distributor.Query().Where(distributor.IDEQ(userID), distributor.StatusEQ(DistributorStatusActive)).Only(ctx)
	if dbent.IsNotFound(err) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	if d.ParentID == nil {
		return true, nil
	}
	return c.Distributor.Query().Where(distributor.IDEQ(*d.ParentID), distributor.StatusEQ(DistributorStatusActive)).Exist(ctx)
}

func (s *DistributorService) IsActiveDistributor(ctx context.Context, userID int64) (bool, error) {
	return isActiveDistributorID(ctx, s.entClient, userID)
}

func (s *DistributorService) hasPaidSubscriptionOrder(ctx context.Context, userID int64) (bool, error) {
	return s.entClient.PaymentOrder.Query().Where(paymentorder.UserIDEQ(userID),
		paymentorder.OrderTypeEQ(payment.OrderTypeSubscription), paymentorder.PaidAtNotNil()).Exist(ctx)
}

// isRenewalOrder 同一客户是否有付款更早的已付款订阅订单（付款时间相同比订单号）。
func (s *DistributorService) isRenewalOrder(ctx context.Context, o *dbent.PaymentOrder) (bool, error) {
	paidAt := o.PaidAt
	if paidAt == nil {
		paidAt = o.CompletedAt
	}
	return s.entClient.PaymentOrder.Query().Where(
		paymentorder.UserIDEQ(o.UserID), paymentorder.OrderTypeEQ(payment.OrderTypeSubscription), paymentorder.IDNEQ(o.ID),
		paymentorder.Or(paymentorder.PaidAtLT(*paidAt),
			paymentorder.And(paymentorder.PaidAtEQ(*paidAt), paymentorder.IDLT(o.ID)))).Exist(ctx)
}

// commissionForOrder 返回订单已记的佣金（优先 direct 行）；没有则返回 (nil, nil)。
func (s *DistributorService) commissionForOrder(ctx context.Context, orderID int64) (*dbent.DistributorCommission, error) {
	c, err := s.entClient.DistributorCommission.Query().Where(distributorcommission.OrderIDEQ(orderID)).
		Order(dbent.Asc(distributorcommission.FieldRole)).First(ctx)
	if dbent.IsNotFound(err) {
		return nil, nil
	}
	return c, err
}

// accruingDistributor 返回可为 completedAt 完成的订单记佣的分销商；停用、认证/恢复前完成、账号已删除时返回 (nil, nil)。
func (s *DistributorService) accruingDistributor(ctx context.Context, id int64, completedAt time.Time) (*dbent.Distributor, error) {
	d, err := s.entClient.Distributor.Query().Where(distributor.IDEQ(id), distributor.StatusEQ(DistributorStatusActive)).Only(ctx)
	if dbent.IsNotFound(err) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	if completedAt.Before(d.ActiveSince) { // 认证前或暂停期间完成的订单不追溯
		return nil, nil
	}
	if err := s.userExists(ctx, d.ID); errors.Is(err, ErrDistributorUserNotFound) { // 分销商账号已软删除
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	return d, nil
}

type commissionShare struct {
	distributorID int64
	role          string
	sourceID      *int64
	amount        float64
}

// AccrueForOrder 为订阅首单或续订记佣，返回直接邀请人的佣金行（其金额为 0 时返回一级分成行）。
func (s *DistributorService) AccrueForOrder(ctx context.Context, orderID int64) (*dbent.DistributorCommission, error) {
	if existing, err := s.commissionForOrder(ctx, orderID); err != nil || existing != nil {
		return existing, err
	}
	st, err := s.loadSettings(ctx)
	if err != nil {
		return nil, err
	}
	if !st.Enabled {
		return nil, nil
	}
	o, err := s.entClient.PaymentOrder.Get(ctx, orderID)
	if err != nil {
		return nil, err
	}
	if o.OrderType != payment.OrderTypeSubscription || o.CompletedAt == nil || !containsString(distributorPaidStatuses, o.Status) {
		return nil, nil
	}
	if o.PayAmount <= 0 { // 免费 / 全额抵扣订单不计佣
		return nil, nil
	}
	if !st.EnabledSince.IsZero() && o.CompletedAt.Before(st.EnabledSince) { // 总开关关闭期间完成的订单不追溯
		return nil, nil
	}
	owner, err := s.commissionOwner(ctx, o)
	if err != nil || owner == nil {
		return nil, err
	}
	d, err := s.accruingDistributor(ctx, *owner, *o.CompletedAt)
	if err != nil || d == nil {
		return nil, err
	}
	var parent *dbent.Distributor
	if d.ParentID != nil {
		if parent, err = s.accruingDistributor(ctx, *d.ParentID, *o.CompletedAt); err != nil || parent == nil {
			return nil, err
		}
	}
	renewal, err := s.isRenewalOrder(ctx, o)
	if err != nil {
		return nil, err
	}
	var tier string
	var tierOK bool
	if o.PlanID != nil {
		tier, tierOK = st.TierForPlan(*o.PlanID)
	}
	kind := CommissionKindFirst
	var total, childAmount float64
	if renewal {
		kind = CommissionKindRenewal
		if total, childAmount, err = renewalAmounts(st, o, tier, tierOK, d, parent); err != nil {
			slog.Error("distributor: renewal commission not computed", "order_id", o.ID, "error", err)
			return nil, err
		}
	} else {
		if o.PlanID == nil {
			return nil, nil
		}
		if !tierOK {
			slog.Warn("distributor: plan has no commission tier", "plan_id", *o.PlanID, "order_id", o.ID)
			return nil, nil
		}
		if parent != nil {
			total, childAmount = roundAmount(st.AmountFor(tier, parent)), roundAmount(st.AmountFor(tier, d))
		} else {
			total = roundAmount(st.AmountFor(tier, d))
		}
	}
	shares := []commissionShare{{distributorID: d.ID, role: CommissionRoleDirect, amount: total}}
	if parent != nil {
		// 从一级标准 R 中拆分：二级得 min(二级金额, R)，一级得余额。
		shares[0].amount = math.Min(childAmount, total)
		shares = append(shares, commissionShare{distributorID: parent.ID, role: CommissionRoleParent, sourceID: &d.ID,
			amount: roundAmount(total - shares[0].amount)})
	}
	n := 0
	for _, sh := range shares {
		if sh.amount > 0 {
			shares[n] = sh
			n++
		}
	}
	if n == 0 {
		return nil, nil
	}
	var lockID int64
	if parent != nil {
		lockID = d.ID
	}
	return s.insertCommissions(ctx, o, tier, kind, st.EligibleDays, lockID, shares[:n])
}

// insertCommissions 在一个事务内写入订单的全部佣金行。首单按客户去重：已有任一角色的首单行时，
// 同一订单返回已有行，其他订单返回 (nil, nil)；续订只按订单去重。lockDistributorID>0（二级）时先锁该二级的行，
// 串行化并发记佣，避免两个订单各写不同角色而绕过按角色划分的唯一索引。
func (s *DistributorService) insertCommissions(ctx context.Context, o *dbent.PaymentOrder, tier, kind string, eligibleDays int,
	lockDistributorID int64, shares []commissionShare) (*dbent.DistributorCommission, error) {
	tx, err := s.entClient.Tx(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }() // 提交后再回滚为无操作
	if lockDistributorID > 0 {
		if _, err := tx.Distributor.Update().Where(distributor.IDEQ(lockDistributorID)).SetUpdatedAt(s.now()).Save(ctx); err != nil {
			return nil, err
		}
	}
	dedup := distributorcommission.OrderIDEQ(o.ID)
	if kind == CommissionKindFirst {
		dedup = distributorcommission.And(distributorcommission.InviteeUserIDEQ(o.UserID),
			distributorcommission.KindEQ(CommissionKindFirst))
	}
	existing, err := tx.DistributorCommission.Query().Where(dedup).
		Order(dbent.Asc(distributorcommission.FieldRole)).All(ctx)
	if err != nil {
		return nil, err
	}
	if len(existing) > 0 {
		_ = tx.Rollback()
		if existing[0].OrderID != o.ID {
			return nil, nil
		}
		return s.commissionForOrder(ctx, o.ID)
	}
	var first *dbent.DistributorCommission
	for _, sh := range shares {
		c, err := tx.DistributorCommission.Create().SetDistributorID(sh.distributorID).SetInviteeUserID(o.UserID).
			SetOrderID(o.ID).SetNillablePlanID(o.PlanID).SetTier(tier).SetAmountUsd(sh.amount).SetRole(sh.role).SetKind(kind).
			SetNillableSourceDistributorID(sh.sourceID).SetOrderCompletedAt(*o.CompletedAt).
			SetEligibleAt(o.CompletedAt.AddDate(0, 0, eligibleDays)).Save(ctx)
		if dbent.IsConstraintError(err) {
			_ = tx.Rollback()
			return s.resolveCommissionConflict(ctx, o, kind, err)
		}
		if err != nil {
			return nil, err
		}
		if first == nil {
			first = c
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return first.Unwrap(), nil
}

// resolveCommissionConflict 并发写入撞唯一索引后：同一订单返回已有行，首单撞到其他订单返回 nil；
// 查不到任何行说明并非唯一冲突，原样返回错误。
func (s *DistributorService) resolveCommissionConflict(ctx context.Context, o *dbent.PaymentOrder, kind string, cause error) (*dbent.DistributorCommission, error) {
	if c, err := s.commissionForOrder(ctx, o.ID); err != nil || c != nil {
		return c, err
	}
	if kind != CommissionKindFirst {
		return nil, cause
	}
	taken, err := s.entClient.DistributorCommission.Query().Where(distributorcommission.InviteeUserIDEQ(o.UserID),
		distributorcommission.KindEQ(CommissionKindFirst)).Exist(ctx)
	if err != nil {
		return nil, err
	}
	if !taken {
		return nil, cause
	}
	return nil, nil
}

// BackfillRecent 补算 since 之后完成的订阅订单（履约挂点失败时兜底）。
func (s *DistributorService) BackfillRecent(ctx context.Context, since time.Time) (int, error) {
	ids, err := s.entClient.PaymentOrder.Query().Where(
		paymentorder.OrderTypeEQ(payment.OrderTypeSubscription), paymentorder.StatusIn(distributorPaidStatuses...),
		paymentorder.CompletedAtGTE(since)).IDs(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, id := range ids {
		c, err := s.AccrueForOrder(ctx, id)
		if err != nil {
			slog.Warn("distributor: backfill accrue failed", "order_id", id, "error", err)
			continue
		}
		if c != nil {
			n++
		}
	}
	return n, nil
}

// VoidCommission 作废佣金：pending 直接作废；billed 仅当所属账单未入账时作废，并脱离账单、重算账单汇总。
// settled 或所属账单已入账的佣金不可作废。
func (s *DistributorService) VoidCommission(ctx context.Context, id int64, reason string) (err error) {
	tx, err := s.entClient.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	c, err := tx.DistributorCommission.Get(ctx, id)
	if dbent.IsNotFound(err) {
		return ErrDistributorCommissionNotFound
	} else if err != nil {
		return err
	}
	switch {
	case c.Status == CommissionStatusPending:
		var n int
		n, err = tx.DistributorCommission.Update().
			Where(distributorcommission.IDEQ(id), distributorcommission.StatusEQ(CommissionStatusPending)).
			SetStatus(CommissionStatusVoid).SetVoidReason(reason).Save(ctx)
		if err != nil {
			return err
		}
		if n == 0 { // 并发被结算/作废
			return ErrDistributorCommissionNotVoidable
		}
	case c.Status == CommissionStatusBilled && c.StatementID != nil:
		var stmt *dbent.DistributorStatement
		if stmt, err = lockStatement(ctx, tx.Client(), *c.StatementID); err != nil {
			return err
		}
		if stmt.Status != StatementStatusUnpaid {
			return ErrDistributorCommissionNotVoidable
		}
		var n int
		n, err = tx.DistributorCommission.Update().
			Where(distributorcommission.IDEQ(id), distributorcommission.StatusEQ(CommissionStatusBilled),
				distributorcommission.StatementIDEQ(stmt.ID)).
			SetStatus(CommissionStatusVoid).SetVoidReason(reason).ClearStatementID().Save(ctx)
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrDistributorCommissionNotVoidable
		}
		if _, err = recalcStatement(ctx, tx.Client(), stmt); err != nil {
			return err
		}
	default:
		return ErrDistributorCommissionNotVoidable
	}
	return tx.Commit()
}

func (s *DistributorService) BindInvitee(ctx context.Context, distributorID, inviteeID int64) error {
	if distributorID == inviteeID || inviteeID <= 0 {
		return ErrDistributorInvalidInvitee
	}
	ok, err := s.IsActiveDistributor(ctx, distributorID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrDistributorNotFound
	}
	if err := s.userExists(ctx, inviteeID); err != nil {
		return err
	}
	paid, err := s.hasPaidSubscriptionOrder(ctx, inviteeID)
	if err != nil {
		return err
	}
	if paid {
		return ErrDistributorInviteeHasOrders
	}
	summary, err := s.affiliateRepo.EnsureUserAffiliate(ctx, inviteeID)
	if err != nil {
		return err
	}
	if summary.InviterID != nil {
		return ErrDistributorInviteeBound
	}
	bound, err := s.affiliateRepo.BindInviter(ctx, inviteeID, distributorID)
	if err != nil {
		return err
	}
	if !bound {
		return ErrDistributorInviteeBound
	}
	if s.ownership != nil {
		// 绑定已生效，归属写入失败只记日志。
		if err := s.ownership.AssignIfUnowned(ctx, inviteeID, distributorID); err != nil {
			slog.Warn("distributor: assign owner after bind failed", "invitee_id", inviteeID, "error", err)
		}
	}
	return nil
}

func containsString(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
