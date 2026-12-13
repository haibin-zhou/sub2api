package service

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/distributor"
	"github.com/Wei-Shaw/sub2api/ent/paymentorder"
	"github.com/Wei-Shaw/sub2api/ent/referralreward"
	"github.com/Wei-Shaw/sub2api/ent/subscriptioncoupon"
	"github.com/Wei-Shaw/sub2api/ent/user"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

var (
	ErrReferralRewardNotFound        = infraerrors.NotFound("REFERRAL_REWARD_NOT_FOUND", "referral reward not found")
	ErrReferralRewardNotVoidable     = infraerrors.Conflict("REFERRAL_REWARD_NOT_VOIDABLE", "only pending rewards can be voided")
	ErrSubscriptionCouponNotFound    = infraerrors.NotFound("SUBSCRIPTION_COUPON_NOT_FOUND", "coupon not found")
	ErrSubscriptionCouponNotVoidable = infraerrors.Conflict("SUBSCRIPTION_COUPON_NOT_VOIDABLE", "only available coupons can be voided")
)

// ReferralService 老用户裂变：邀请资格、记奖励（pending）、满期发券、券到期、管理员作废。
type ReferralService struct {
	entClient     *dbent.Client
	settingRepo   SettingRepository
	affiliateRepo AffiliateRepository
	now           func() time.Time
	warnMu        sync.Mutex
	warnedInvalid string // 最近一次已告警的越界字段列表，避免每次读取刷屏
}

func NewReferralService(entClient *dbent.Client, settingRepo SettingRepository, affiliateRepo AffiliateRepository) *ReferralService {
	return &ReferralService{entClient: entClient, settingRepo: settingRepo, affiliateRepo: affiliateRepo, now: time.Now}
}

// ReferralIssueResult 一次发券任务的结果。
type ReferralIssueResult struct {
	Issued int `json:"issued"`
	Voided int `json:"voided"`
}

// LoadSettings 供只读调用方使用；读取失败时记录告警并回落默认值。
func (s *ReferralService) LoadSettings(ctx context.Context) ReferralSettings {
	st, err := s.loadSettings(ctx)
	if err != nil {
		slog.Warn("referral: load settings failed, using defaults", "error", err)
	}
	return st
}

// loadSettings 读取运行时设置；越界字段回落默认值并告警（不使用越界值）。
func (s *ReferralService) loadSettings(ctx context.Context) (ReferralSettings, error) {
	st, err := LoadReferralSettings(ctx, s.settingRepo)
	st, invalid := sanitizeReferralSettings(st)
	if len(invalid) > 0 {
		key := strings.Join(invalid, ",")
		s.warnMu.Lock()
		seen := s.warnedInvalid == key
		s.warnedInvalid = key
		s.warnMu.Unlock()
		if !seen {
			slog.Warn("referral: setting values out of range, using defaults", "fields", key)
		}
	}
	return st, err
}

// sanitizeReferralSettings 逐字段用 validateReferralSettings 校验，越界字段替换为默认值，返回被替换的字段名。
func sanitizeReferralSettings(st ReferralSettings) (ReferralSettings, []string) {
	def := parseReferralSettings(nil)
	var invalid []string
	fix := func(name string, apply func(*ReferralSettings), reset func(*ReferralSettings)) {
		probe := def
		apply(&probe)
		if validateReferralSettings(probe) != nil {
			reset(&st)
			invalid = append(invalid, name)
		}
	}
	fix("coupon_face_usd", func(p *ReferralSettings) { p.CouponFaceUSD = st.CouponFaceUSD },
		func(p *ReferralSettings) { p.CouponFaceUSD = def.CouponFaceUSD })
	fix("coupon_valid_days", func(p *ReferralSettings) { p.CouponValidDays = st.CouponValidDays },
		func(p *ReferralSettings) { p.CouponValidDays = def.CouponValidDays })
	fix("eligible_days", func(p *ReferralSettings) { p.EligibleDays = st.EligibleDays },
		func(p *ReferralSettings) { p.EligibleDays = def.EligibleDays })
	fix("max_coupons_per_order", func(p *ReferralSettings) { p.MaxCouponsPerOrder = st.MaxCouponsPerOrder },
		func(p *ReferralSettings) { p.MaxCouponsPerOrder = def.MaxCouponsPerOrder })
	fix("hkd_per_usd", func(p *ReferralSettings) { p.HKDPerUSD = st.HKDPerUSD },
		func(p *ReferralSettings) { p.HKDPerUSD = def.HKDPerUSD })
	return st, invalid
}

func (s *ReferralService) isActiveDistributor(ctx context.Context, userID int64) (bool, error) {
	return s.entClient.Distributor.Query().Where(distributor.IDEQ(userID), distributor.StatusEQ(DistributorStatusActive)).Exist(ctx)
}

// paidSubscriptionQuery 用户已付款（paid_at 非空）的订阅订单。
func (s *ReferralService) paidSubscriptionQuery(userID int64) *dbent.PaymentOrderQuery {
	return s.entClient.PaymentOrder.Query().Where(
		paymentorder.UserIDEQ(userID), paymentorder.OrderTypeEQ(payment.OrderTypeSubscription), paymentorder.PaidAtNotNil())
}

// qualifyingSubscriptionQuery 能作为邀请人资格的订阅单：已付款且未全额退款（部分退款仍算）。
func (s *ReferralService) qualifyingSubscriptionQuery(userID int64) *dbent.PaymentOrderQuery {
	return s.paidSubscriptionQuery(userID).Where(paymentorder.StatusNEQ(OrderStatusRefunded))
}

// IsEligibleInviter 裂变开启、非生效分销商、有过已付款且未全额退款的订阅订单。只读，不写任何数据。
func (s *ReferralService) IsEligibleInviter(ctx context.Context, userID int64) (bool, error) {
	if s == nil || userID <= 0 {
		return false, nil
	}
	st, err := s.loadSettings(ctx)
	if err != nil {
		return false, err
	}
	if !st.Enabled {
		return false, nil
	}
	if dist, err := s.isActiveDistributor(ctx, userID); err != nil || dist {
		return false, err
	}
	return s.qualifyingSubscriptionQuery(userID).Exist(ctx)
}

// RecordRewardForOrder 订阅订单完成后为邀请人记一条 pending 奖励（spec 三.3）；不满足条件返回 (nil, nil)。幂等。
func (s *ReferralService) RecordRewardForOrder(ctx context.Context, orderID int64) (*dbent.ReferralReward, error) {
	if existing, err := s.entClient.ReferralReward.Query().Where(referralreward.OrderIDEQ(orderID)).Only(ctx); err == nil {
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
	if o.PayAmount <= 0 {
		return nil, nil
	}
	if !st.EnabledSince.IsZero() && o.CompletedAt.Before(st.EnabledSince) { // 开关开启前完成的订单不追溯
		return nil, nil
	}
	// 被邀请人首单：不存在 id 更小的已付款订阅单
	if earlier, err := s.paidSubscriptionQuery(o.UserID).Where(paymentorder.IDLT(o.ID)).Exist(ctx); err != nil || earlier {
		return nil, err
	}
	summary, err := s.affiliateRepo.EnsureUserAffiliate(ctx, o.UserID)
	if err != nil {
		return nil, err
	}
	if summary.InviterID == nil || *summary.InviterID == o.UserID {
		return nil, nil
	}
	inviterID := *summary.InviterID
	if dist, err := s.isActiveDistributor(ctx, inviterID); err != nil || dist { // 分销商优先，走佣金
		return nil, err
	}
	if ok, err := s.entClient.User.Query().Where(user.IDEQ(inviterID)).Exist(ctx); err != nil || !ok { // 邀请人已删除
		return nil, err
	}
	// 邀请人须在本单完成前已有已付款（未全额退款）订阅单
	if ok, err := s.qualifyingSubscriptionQuery(inviterID).Where(paymentorder.PaidAtLT(*o.CompletedAt)).Exist(ctx); err != nil || !ok {
		return nil, err
	}
	r, err := s.entClient.ReferralReward.Create().SetInviterID(inviterID).SetInviteeID(o.UserID).SetOrderID(o.ID).
		SetOrderCompletedAt(*o.CompletedAt).SetEligibleAt(o.CompletedAt.AddDate(0, 0, st.EligibleDays)).
		SetStatus(ReferralRewardStatusPending).Save(ctx)
	if dbent.IsConstraintError(err) {
		existing, qerr := s.entClient.ReferralReward.Query().Where(referralreward.InviteeIDEQ(o.UserID)).Only(ctx)
		if qerr != nil {
			return nil, qerr
		}
		if existing.OrderID != o.ID {
			return nil, nil
		}
		return existing, nil
	}
	return r, err
}

// BackfillRecent 补记 since 之后完成的订阅订单的奖励（履约挂点失败时兜底）。
func (s *ReferralService) BackfillRecent(ctx context.Context, since time.Time) (int, error) {
	ids, err := s.entClient.PaymentOrder.Query().Where(
		paymentorder.OrderTypeEQ(payment.OrderTypeSubscription), paymentorder.StatusIn(distributorPaidStatuses...),
		paymentorder.CompletedAtGTE(since)).IDs(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, id := range ids {
		r, err := s.RecordRewardForOrder(ctx, id)
		if err != nil {
			slog.Warn("referral: backfill record failed", "order_id", id, "error", err)
			continue
		}
		if r != nil {
			n++
		}
	}
	return n, nil
}

// IssueDueRewards 处理 pending 奖励（spec 三.4）：订单已退款（含部分退款）→ 作废；退款处理中 → 保持；
// 满期且订单为 COMPLETED / REFUND_FAILED → 同一事务建券并置 issued；其他状态保持 pending 并每次运行汇总告警一次。每条奖励独立处理，单条失败不阻断其余。
// 开关关闭时仍执行：开启期间获得的奖励照常兑现。
func (s *ReferralService) IssueDueRewards(ctx context.Context, now time.Time) (*ReferralIssueResult, error) {
	res := &ReferralIssueResult{}
	st, err := s.loadSettings(ctx)
	if err != nil {
		return res, err
	}
	pending, err := s.entClient.ReferralReward.Query().Where(referralreward.StatusEQ(ReferralRewardStatusPending)).
		Order(dbent.Asc(referralreward.FieldID)).All(ctx)
	if err != nil {
		return res, err
	}
	var errs []error
	var abnormal []int64
	for _, r := range pending {
		o, err := s.entClient.PaymentOrder.Get(ctx, r.OrderID)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		switch {
		case containsString(distributorRefundInProgressStatuses, o.Status):
			continue
		case containsString(distributorRefundedStatuses, o.Status):
			n, err := s.voidPendingReward(ctx, r.ID, "refunded")
			if err != nil {
				errs = append(errs, err)
			}
			res.Voided += n
		case !referralIssuableStatus(o.Status):
			abnormal = append(abnormal, r.ID) // 异常状态：不发券也不作废，留待人工处理
		case !r.EligibleAt.After(now):
			ok, err := s.issueOne(ctx, r, st, now)
			if err != nil {
				slog.Error("referral: issue coupon failed", "reward_id", r.ID, "error", err)
				errs = append(errs, err)
			} else if ok {
				res.Issued++
			}
		}
	}
	if len(abnormal) > 0 {
		slog.Warn("referral: pending rewards with unexpected order status, kept pending", "reward_ids", abnormal)
	}
	return res, errors.Join(errs...)
}

// referralIssuableStatus 订单仍成立、可发券：已完成，或退款失败（退款未发生）。
func referralIssuableStatus(status string) bool {
	return status == OrderStatusCompleted || status == OrderStatusRefundFailed
}

func (s *ReferralService) voidPendingReward(ctx context.Context, id int64, reason string) (int, error) {
	return s.entClient.ReferralReward.Update().
		Where(referralreward.IDEQ(id), referralreward.StatusEQ(ReferralRewardStatusPending)).
		SetStatus(ReferralRewardStatusVoid).SetVoidReason(reason).Save(ctx)
}

// issueOne 同一事务内建券并把奖励置为 issued；奖励已被他人处理（影响 0 行）时回滚并返回 false。
func (s *ReferralService) issueOne(ctx context.Context, r *dbent.ReferralReward, st ReferralSettings, now time.Time) (ok bool, err error) {
	tx, err := s.entClient.Tx(ctx)
	if err != nil {
		return false, err
	}
	defer func() {
		if err != nil || !ok {
			_ = tx.Rollback()
		}
	}()
	c, err := tx.SubscriptionCoupon.Create().SetUserID(r.InviterID).SetSource(SubscriptionCouponSourceReferral).
		SetSourceRefID(r.ID).SetFaceUsd(st.CouponFaceUSD).SetStatus(SubscriptionCouponStatusAvailable).
		SetExpiresAt(now.AddDate(0, 0, st.CouponValidDays)).Save(ctx)
	if err != nil {
		return false, err
	}
	n, err := tx.ReferralReward.Update().
		Where(referralreward.IDEQ(r.ID), referralreward.StatusEQ(ReferralRewardStatusPending)).
		SetStatus(ReferralRewardStatusIssued).SetCouponID(c.ID).Save(ctx)
	if err != nil || n == 0 {
		return false, err
	}
	if err = tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

// ExpireCoupons 把 expires_at ≤ now 的可用券置为 expired；预占中的券由下单流程释放时处理。
func (s *ReferralService) ExpireCoupons(ctx context.Context, now time.Time) (int, error) {
	return s.entClient.SubscriptionCoupon.Update().
		Where(subscriptioncoupon.StatusEQ(SubscriptionCouponStatusAvailable), subscriptioncoupon.ExpiresAtLTE(now)).
		SetStatus(SubscriptionCouponStatusExpired).Save(ctx)
}

// VoidReward 管理员作废 pending 奖励。
func (s *ReferralService) VoidReward(ctx context.Context, id int64, reason string) error {
	n, err := s.voidPendingReward(ctx, id, reason)
	if err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	if ok, err := s.entClient.ReferralReward.Query().Where(referralreward.IDEQ(id)).Exist(ctx); err != nil {
		return err
	} else if !ok {
		return ErrReferralRewardNotFound
	}
	return ErrReferralRewardNotVoidable
}

// VoidCoupon 管理员作废可用券（券表无原因字段，原因只记日志）。
func (s *ReferralService) VoidCoupon(ctx context.Context, id int64, reason string) error {
	n, err := s.entClient.SubscriptionCoupon.Update().
		Where(subscriptioncoupon.IDEQ(id), subscriptioncoupon.StatusEQ(SubscriptionCouponStatusAvailable)).
		SetStatus(SubscriptionCouponStatusVoid).SetVoidReason(reason).Save(ctx)
	if err != nil {
		return err
	}
	if n > 0 {
		slog.Info("referral: coupon voided", "coupon_id", id, "reason", reason)
		return nil
	}
	if ok, err := s.entClient.SubscriptionCoupon.Query().Where(subscriptioncoupon.IDEQ(id)).Exist(ctx); err != nil {
		return err
	} else if !ok {
		return ErrSubscriptionCouponNotFound
	}
	return ErrSubscriptionCouponNotVoidable
}
