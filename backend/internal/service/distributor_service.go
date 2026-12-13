package service

import (
	"context"
	"log/slog"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/distributor"
	"github.com/Wei-Shaw/sub2api/ent/distributorcommission"
	"github.com/Wei-Shaw/sub2api/ent/paymentorder"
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
	ErrDistributorNotFound             = infraerrors.NotFound("DISTRIBUTOR_NOT_FOUND", "distributor not found")
	ErrDistributorExists               = infraerrors.Conflict("DISTRIBUTOR_EXISTS", "user is already a distributor")
	ErrDistributorInviteeHasOrders     = infraerrors.BadRequest("DISTRIBUTOR_INVITEE_HAS_ORDERS", "invitee already has subscription orders")
	ErrDistributorInviteeBound         = infraerrors.Conflict("DISTRIBUTOR_INVITEE_BOUND", "invitee already has an inviter")
	ErrDistributorInvalidInvitee       = infraerrors.BadRequest("DISTRIBUTOR_INVALID_INVITEE", "invalid invitee")
	ErrDistributorCommissionNotPending = infraerrors.Conflict("DISTRIBUTOR_COMMISSION_NOT_PENDING", "only pending commissions can be voided")
)

var distributorPaidStatuses = []string{OrderStatusPaid, OrderStatusRecharging, OrderStatusCompleted}

type DistributorService struct {
	entClient            *dbent.Client
	settingRepo          SettingRepository
	affiliateRepo        AffiliateRepository
	authCacheInvalidator APIKeyAuthCacheInvalidator
	billingCache         *BillingCacheService
	now                  func() time.Time
}

func NewDistributorService(entClient *dbent.Client, settingRepo SettingRepository, affiliateRepo AffiliateRepository,
	authCacheInvalidator APIKeyAuthCacheInvalidator, billingCache *BillingCacheService) *DistributorService {
	return &DistributorService{entClient: entClient, settingRepo: settingRepo, affiliateRepo: affiliateRepo,
		authCacheInvalidator: authCacheInvalidator, billingCache: billingCache, now: time.Now}
}

func (s *DistributorService) LoadSettings(ctx context.Context) DistributorSettings {
	values := map[string]string{}
	if s.settingRepo != nil {
		if m, err := s.settingRepo.GetMultiple(ctx, distributorSettingKeys); err == nil {
			values = m
		}
	}
	return parseDistributorSettings(values)
}

func (s *DistributorService) SaveSettings(ctx context.Context, st DistributorSettings) error {
	if err := validateDistributorSettings(st); err != nil {
		return infraerrors.BadRequest("DISTRIBUTOR_SETTINGS_INVALID", err.Error())
	}
	return s.settingRepo.SetMultiple(ctx, encodeDistributorSettings(st))
}

type DistributorInput struct {
	Status        string   `json:"status"`
	Kind          string   `json:"kind"`
	DisplayName   string   `json:"display_name"`
	Notes         string   `json:"notes"`
	LowAmountUSD  *float64 `json:"low_amount_usd"`
	HighAmountUSD *float64 `json:"high_amount_usd"`
}

func (s *DistributorService) Certify(ctx context.Context, userID, adminID int64, in DistributorInput) (*dbent.Distributor, error) {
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
	d, err := s.entClient.Distributor.Create().SetID(userID).SetStatus(status).SetKind(kind).
		SetDisplayName(in.DisplayName).SetNotes(in.Notes).SetNillableLowAmountUsd(in.LowAmountUSD).
		SetNillableHighAmountUsd(in.HighAmountUSD).SetCertifiedBy(adminID).SetCertifiedAt(s.now()).Save(ctx)
	if dbent.IsConstraintError(err) {
		return nil, ErrDistributorExists
	}
	return d, err
}

// Update 全量更新可编辑字段；金额传 nil 表示恢复默认值。
func (s *DistributorService) Update(ctx context.Context, userID int64, in DistributorInput) (*dbent.Distributor, error) {
	u := s.entClient.Distributor.UpdateOneID(userID).SetNotes(in.Notes).SetDisplayName(in.DisplayName)
	if in.Status != "" {
		u.SetStatus(in.Status)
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
	st := s.LoadSettings(ctx)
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
	c, err := s.entClient.DistributorCommission.Create().SetDistributorID(d.ID).SetInviteeUserID(o.UserID).
		SetOrderID(o.ID).SetPlanID(*o.PlanID).SetTier(tier).SetAmountUsd(st.AmountFor(tier, d)).
		SetOrderCompletedAt(*o.CompletedAt).SetEligibleAt(o.CompletedAt.AddDate(0, 0, st.EligibleDays)).Save(ctx)
	if dbent.IsConstraintError(err) {
		return s.entClient.DistributorCommission.Query().Where(distributorcommission.InviteeUserIDEQ(o.UserID)).Only(ctx)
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

func (s *DistributorService) VoidCommission(ctx context.Context, id int64, reason string) error {
	n, err := s.entClient.DistributorCommission.Update().
		Where(distributorcommission.IDEQ(id), distributorcommission.StatusEQ(CommissionStatusPending)).
		SetStatus(CommissionStatusVoid).SetVoidReason(reason).Save(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrDistributorCommissionNotPending
	}
	return nil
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
