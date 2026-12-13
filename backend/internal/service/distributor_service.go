package service

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"sync"
	"time"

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
func (s *DistributorService) SaveSettings(ctx context.Context, st DistributorSettings) error {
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
	return s.settingRepo.SetMultiple(ctx, values)
}

type DistributorInput struct {
	Status        string   `json:"status"`
	Kind          string   `json:"kind"`
	DisplayName   string   `json:"display_name"`
	Notes         string   `json:"notes"`
	LowAmountUSD  *float64 `json:"low_amount_usd"`
	HighAmountUSD *float64 `json:"high_amount_usd"`
}

func validateDistributorInput(in DistributorInput) error {
	if in.Status != "" && in.Status != DistributorStatusActive && in.Status != DistributorStatusSuspended {
		return ErrDistributorInvalidInput
	}
	if in.Kind != "" && in.Kind != "blogger" && in.Kind != "teacher" && in.Kind != "other" {
		return ErrDistributorInvalidInput
	}
	for _, a := range []*float64{in.LowAmountUSD, in.HighAmountUSD} {
		if a != nil && (math.IsNaN(*a) || math.IsInf(*a, 0) || *a < 0 || *a > 1000) {
			return ErrDistributorInvalidInput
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
	now := s.now()
	d, err := s.entClient.Distributor.Create().SetID(userID).SetStatus(status).SetKind(kind).
		SetDisplayName(in.DisplayName).SetNotes(in.Notes).SetNillableLowAmountUsd(in.LowAmountUSD).
		SetNillableHighAmountUsd(in.HighAmountUSD).SetCertifiedBy(adminID).SetCertifiedAt(now).SetActiveSince(now).Save(ctx)
	if dbent.IsConstraintError(err) {
		if exists, qerr := s.entClient.Distributor.Query().Where(distributor.IDEQ(userID)).Exist(ctx); qerr == nil && exists {
			return nil, ErrDistributorExists
		}
	}
	return d, err
}

// Update 全量更新可编辑字段；金额传 nil 表示恢复默认值。
// 从暂停恢复为启用时刷新 active_since，暂停期间完成的订单不追溯计佣。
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
	u := s.entClient.Distributor.UpdateOneID(userID).SetNotes(in.Notes).SetDisplayName(in.DisplayName)
	if in.Status != "" {
		u.SetStatus(in.Status)
		if cur.Status == DistributorStatusSuspended && in.Status == DistributorStatusActive {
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

func (s *DistributorService) IsActiveDistributor(ctx context.Context, userID int64) (bool, error) {
	return s.entClient.Distributor.Query().Where(distributor.IDEQ(userID), distributor.StatusEQ(DistributorStatusActive)).Exist(ctx)
}

func (s *DistributorService) hasPaidSubscriptionOrder(ctx context.Context, userID int64, beforeOrderID int64) (bool, error) {
	q := s.entClient.PaymentOrder.Query().Where(
		paymentorder.UserIDEQ(userID), paymentorder.OrderTypeEQ(payment.OrderTypeSubscription), paymentorder.PaidAtNotNil())
	if beforeOrderID > 0 {
		q = q.Where(paymentorder.IDLT(beforeOrderID))
	}
	return q.Exist(ctx)
}

func (s *DistributorService) AccrueForOrder(ctx context.Context, orderID int64) (*dbent.DistributorCommission, error) {
	if existing, err := s.entClient.DistributorCommission.Query().Where(distributorcommission.OrderIDEQ(orderID)).Only(ctx); err == nil {
		return existing, nil
	} else if !dbent.IsNotFound(err) {
		return nil, err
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
	summary, err := s.affiliateRepo.EnsureUserAffiliate(ctx, o.UserID)
	if err != nil {
		return nil, err
	}
	if summary.InviterID == nil {
		return nil, nil
	}
	d, err := s.entClient.Distributor.Query().Where(distributor.IDEQ(*summary.InviterID), distributor.StatusEQ(DistributorStatusActive)).Only(ctx)
	if dbent.IsNotFound(err) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	if o.CompletedAt.Before(d.ActiveSince) { // 认证前或暂停期间完成的订单不追溯
		return nil, nil
	}
	if err := s.userExists(ctx, d.ID); errors.Is(err, ErrDistributorUserNotFound) { // 分销商账号已软删除
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	earlier, err := s.hasPaidSubscriptionOrder(ctx, o.UserID, o.ID)
	if err != nil || earlier {
		return nil, err
	}
	if o.PlanID == nil {
		return nil, nil
	}
	tier, ok := st.TierForPlan(*o.PlanID)
	if !ok {
		slog.Warn("distributor: plan has no commission tier", "plan_id", *o.PlanID, "order_id", o.ID)
		return nil, nil
	}
	amount := roundAmount(st.AmountFor(tier, d))
	if amount <= 0 {
		return nil, nil
	}
	c, err := s.entClient.DistributorCommission.Create().SetDistributorID(d.ID).SetInviteeUserID(o.UserID).
		SetOrderID(o.ID).SetPlanID(*o.PlanID).SetTier(tier).SetAmountUsd(amount).
		SetOrderCompletedAt(*o.CompletedAt).SetEligibleAt(o.CompletedAt.AddDate(0, 0, st.EligibleDays)).Save(ctx)
	if dbent.IsConstraintError(err) {
		existing, qerr := s.entClient.DistributorCommission.Query().Where(distributorcommission.InviteeUserIDEQ(o.UserID)).Only(ctx)
		if qerr != nil {
			return nil, qerr
		}
		if existing.OrderID != o.ID {
			return nil, nil
		}
		return existing, nil
	}
	return c, err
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
	paid, err := s.hasPaidSubscriptionOrder(ctx, inviteeID, 0)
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
