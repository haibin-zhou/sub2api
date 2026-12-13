package service

import (
	"context"
	"net/url"
	"sort"
	"strings"
	"time"

	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/predicate"
	"github.com/Wei-Shaw/sub2api/ent/referralreward"
	"github.com/Wei-Shaw/sub2api/ent/subscriptioncoupon"
	"github.com/Wei-Shaw/sub2api/ent/user"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

var (
	ErrReferralForbidden     = infraerrors.Forbidden("REFERRAL_FORBIDDEN", "referral invitation is not available for current user")
	ErrReferralStatusInvalid = infraerrors.BadRequest("REFERRAL_STATUS_INVALID", "invalid status filter")
)

const (
	ReferralIneligibleNotSubscribed = "not_subscribed"
	ReferralIneligibleDistributor   = "distributor"
	ReferralIneligibleDisabled      = "disabled"
)

// ReferralOverview 用户端「邀请有礼」概览；登录用户恒可访问。aff_code / invite_link_path 仅在有邀请资格时返回。
type ReferralOverview struct {
	Enabled            bool    `json:"enabled"`
	Eligible           bool    `json:"eligible"`
	IneligibleReason   string  `json:"ineligible_reason"`
	AffCode            string  `json:"aff_code,omitempty"`
	InviteLinkPath     string  `json:"invite_link_path,omitempty"`
	InvitedCount       int     `json:"invited_count"`
	RewardsPending     int     `json:"rewards_pending"`
	RewardsIssued      int     `json:"rewards_issued"`
	CouponsAvailable   int     `json:"coupons_available"`
	CouponFaceUSD      float64 `json:"coupon_face_usd"`
	CouponValidDays    int     `json:"coupon_valid_days"`
	EligibleDays       int     `json:"eligible_days"`
	MaxCouponsPerOrder int     `json:"max_coupons_per_order"`
}

// ReferralInviteeView 用户端被邀请人：邮箱脱敏，不含任何内部 id。reward_status: none|pending|issued|void。
type ReferralInviteeView struct {
	Email        string     `json:"email"`
	RegisteredAt time.Time  `json:"registered_at"`
	RewardStatus string     `json:"reward_status"`
	EligibleAt   *time.Time `json:"eligible_at"`
	IssuedAt     *time.Time `json:"issued_at"`
}

// ReferralCouponView 用户端「我的减免券」；已过期但尚未被定时任务清扫的可用券显示为 expired。
type ReferralCouponView struct {
	ID               int64      `json:"id"`
	FaceUSD          float64    `json:"face_usd"`
	Status           string     `json:"status"`
	ExpiresAt        time.Time  `json:"expires_at"`
	UsedAt           *time.Time `json:"used_at"`
	DiscountAmount   *float64   `json:"discount_amount"`
	DiscountCurrency *string    `json:"discount_currency"`
	CreatedAt        time.Time  `json:"created_at"`
}

type AvailableCouponView struct {
	ID        int64     `json:"id"`
	FaceUSD   float64   `json:"face_usd"`
	ExpiresAt time.Time `json:"expires_at"`
}

type AvailableCouponsView struct {
	Items              []AvailableCouponView `json:"items"`
	MaxCouponsPerOrder int                   `json:"max_coupons_per_order"`
}

type ReferralRewardFilter struct {
	InviterEmail string
	Status       string
}

type SubscriptionCouponFilter struct {
	UserEmail string
	Status    string
}

type ReferralRewardAdminView struct {
	ID               int64     `json:"id"`
	InviterID        int64     `json:"inviter_id"`
	InviterEmail     string    `json:"inviter_email"`
	InviteeID        int64     `json:"invitee_id"`
	InviteeEmail     string    `json:"invitee_email"`
	OrderID          int64     `json:"order_id"`
	OrderCompletedAt time.Time `json:"order_completed_at"`
	EligibleAt       time.Time `json:"eligible_at"`
	Status           string    `json:"status"`
	VoidReason       string    `json:"void_reason"`
	CouponID         *int64    `json:"coupon_id"`
	CreatedAt        time.Time `json:"created_at"`
}

type SubscriptionCouponAdminView struct {
	ID               int64      `json:"id"`
	UserID           int64      `json:"user_id"`
	UserEmail        string     `json:"user_email"`
	Source           string     `json:"source"`
	SourceRefID      *int64     `json:"source_ref_id"`
	FaceUSD          float64    `json:"face_usd"`
	Status           string     `json:"status"`
	ExpiresAt        time.Time  `json:"expires_at"`
	OrderID          *int64     `json:"order_id"`
	DiscountAmount   *float64   `json:"discount_amount"`
	DiscountCurrency *string    `json:"discount_currency"`
	ReservedAt       *time.Time `json:"reserved_at"`
	UsedAt           *time.Time `json:"used_at"`
	VoidReason       string     `json:"void_reason"`
	CreatedAt        time.Time  `json:"created_at"`
}

// referralInviteeListCap 用户端被邀请人列表一次最多读取的绑定记录数（之后在内存中分页）。
const referralInviteeListCap = 5000

var (
	referralRewardStatuses = []string{ReferralRewardStatusPending, ReferralRewardStatusIssued, ReferralRewardStatusVoid}
	couponStatuses         = []string{SubscriptionCouponStatusAvailable, SubscriptionCouponStatusReserved,
		SubscriptionCouponStatusUsed, SubscriptionCouponStatusExpired, SubscriptionCouponStatusVoid}
)

// referralEligibility 返回是否可邀请及不可邀请的原因（disabled → distributor → not_subscribed）。只读。
func (s *ReferralService) referralEligibility(ctx context.Context, userID int64, st ReferralSettings) (bool, string, error) {
	if !st.Enabled {
		return false, ReferralIneligibleDisabled, nil
	}
	if dist, err := s.isActiveDistributor(ctx, userID); err != nil {
		return false, "", err
	} else if dist {
		return false, ReferralIneligibleDistributor, nil
	}
	if ok, err := s.qualifyingSubscriptionQuery(userID).Exist(ctx); err != nil {
		return false, "", err
	} else if !ok {
		return false, ReferralIneligibleNotSubscribed, nil
	}
	return true, "", nil
}

// availableCouponQuery 当前可用（available 且未到期）的本人券。
func (s *ReferralService) availableCouponQuery(userID int64) *dbent.SubscriptionCouponQuery {
	return s.entClient.SubscriptionCoupon.Query().Where(subscriptioncoupon.UserIDEQ(userID),
		subscriptioncoupon.StatusEQ(SubscriptionCouponStatusAvailable), subscriptioncoupon.ExpiresAtGT(s.now()))
}

// Overview 用户端概览。奖励与券的统计不论资格都返回（资格失效后已得的券仍可使用）。
func (s *ReferralService) Overview(ctx context.Context, userID int64) (*ReferralOverview, error) {
	st := s.LoadSettings(ctx)
	eligible, reason, err := s.referralEligibility(ctx, userID, st)
	if err != nil {
		return nil, err
	}
	ov := &ReferralOverview{Enabled: st.Enabled, Eligible: eligible, IneligibleReason: reason,
		CouponFaceUSD: st.CouponFaceUSD, CouponValidDays: st.CouponValidDays, EligibleDays: st.EligibleDays,
		MaxCouponsPerOrder: st.MaxCouponsPerOrder}
	if eligible {
		summary, err := s.affiliateRepo.EnsureUserAffiliate(ctx, userID)
		if err != nil {
			return nil, err
		}
		ov.AffCode, ov.InvitedCount = summary.AffCode, summary.AffCount
		if ov.AffCode != "" {
			ov.InviteLinkPath = "/register?aff=" + url.QueryEscape(ov.AffCode)
		}
	}
	var rows []struct {
		Status string `json:"status"`
		Count  int    `json:"count"`
	}
	if err := s.entClient.ReferralReward.Query().Where(referralreward.InviterIDEQ(userID)).
		GroupBy(referralreward.FieldStatus).Aggregate(dbent.Count()).Scan(ctx, &rows); err != nil {
		return nil, err
	}
	for _, r := range rows {
		switch r.Status {
		case ReferralRewardStatusPending:
			ov.RewardsPending = r.Count
		case ReferralRewardStatusIssued:
			ov.RewardsIssued = r.Count
		}
	}
	if ov.CouponsAvailable, err = s.availableCouponQuery(userID).Count(ctx); err != nil {
		return nil, err
	}
	return ov, nil
}

// ListInvitees 用户端被邀请人列表（仅有邀请资格的用户；否则 REFERRAL_FORBIDDEN）。按注册时间倒序，邮箱脱敏。
func (s *ReferralService) ListInvitees(ctx context.Context, userID int64, page, pageSize int) ([]ReferralInviteeView, int, error) {
	eligible, _, err := s.referralEligibility(ctx, userID, s.LoadSettings(ctx))
	if err != nil {
		return nil, 0, err
	}
	if !eligible {
		return nil, 0, ErrReferralForbidden
	}
	bound, err := s.affiliateRepo.ListInvitees(ctx, userID, referralInviteeListCap)
	if err != nil {
		return nil, 0, err
	}
	ids := make([]int64, 0, len(bound))
	for _, b := range bound {
		ids = append(ids, b.UserID)
	}
	ids = uniqueIDs(ids)
	users := map[int64]*dbent.User{}
	if len(ids) > 0 {
		list, err := s.entClient.User.Query().Where(user.IDIn(ids...)).All(ctx)
		if err != nil {
			return nil, 0, err
		}
		for _, u := range list {
			users[u.ID] = u
		}
	}
	sort.Slice(ids, func(i, j int) bool {
		a, b := users[ids[i]], users[ids[j]]
		if a != nil && b != nil && !a.CreatedAt.Equal(b.CreatedAt) {
			return a.CreatedAt.After(b.CreatedAt)
		}
		return ids[i] > ids[j]
	})
	total := len(ids)
	if offset, limit := pageBounds(page, pageSize); limit > 0 {
		if offset >= len(ids) {
			ids = nil
		} else {
			ids = ids[offset:min(offset+limit, len(ids))]
		}
	}
	rewards := map[int64]*dbent.ReferralReward{}
	var couponIDs []int64
	if len(ids) > 0 {
		list, err := s.entClient.ReferralReward.Query().Where(referralreward.InviterIDEQ(userID), referralreward.InviteeIDIn(ids...)).All(ctx)
		if err != nil {
			return nil, 0, err
		}
		for _, r := range list {
			rewards[r.InviteeID] = r
			if r.CouponID != nil {
				couponIDs = append(couponIDs, *r.CouponID)
			}
		}
	}
	issuedAt := map[int64]time.Time{}
	if len(couponIDs) > 0 {
		list, err := s.entClient.SubscriptionCoupon.Query().Where(subscriptioncoupon.IDIn(couponIDs...)).All(ctx)
		if err != nil {
			return nil, 0, err
		}
		for _, c := range list {
			issuedAt[c.ID] = c.CreatedAt
		}
	}
	out := make([]ReferralInviteeView, 0, len(ids))
	for _, id := range ids {
		v := ReferralInviteeView{RewardStatus: "none"}
		if u := users[id]; u != nil {
			v.Email, v.RegisteredAt = maskEmail(u.Email), u.CreatedAt
		}
		if r := rewards[id]; r != nil {
			v.RewardStatus = r.Status
			eligibleAt := r.EligibleAt
			v.EligibleAt = &eligibleAt
			if r.CouponID != nil {
				if t, ok := issuedAt[*r.CouponID]; ok {
					v.IssuedAt = &t
				}
			}
		}
		out = append(out, v)
	}
	return out, total, nil
}

// ListUserCoupons 本人的减免券（按 id 倒序）。status 为空不筛选；available/expired 以当前时间判定是否已到期。
func (s *ReferralService) ListUserCoupons(ctx context.Context, userID int64, status string, page, pageSize int) ([]ReferralCouponView, int, error) {
	status = strings.TrimSpace(status)
	if status != "" && !containsString(couponStatuses, status) {
		return nil, 0, ErrReferralStatusInvalid
	}
	now := s.now()
	q := s.entClient.SubscriptionCoupon.Query().Where(subscriptioncoupon.UserIDEQ(userID))
	switch status {
	case "":
	case SubscriptionCouponStatusAvailable:
		q = q.Where(subscriptioncoupon.StatusEQ(status), subscriptioncoupon.ExpiresAtGT(now))
	case SubscriptionCouponStatusExpired:
		q = q.Where(subscriptioncoupon.Or(subscriptioncoupon.StatusEQ(status),
			subscriptioncoupon.And(subscriptioncoupon.StatusEQ(SubscriptionCouponStatusAvailable), subscriptioncoupon.ExpiresAtLTE(now))))
	default:
		q = q.Where(subscriptioncoupon.StatusEQ(status))
	}
	total, err := q.Clone().Count(ctx)
	if err != nil {
		return nil, 0, err
	}
	q = q.Order(dbent.Desc(subscriptioncoupon.FieldID))
	if offset, limit := pageBounds(page, pageSize); limit > 0 {
		q = q.Offset(offset).Limit(limit)
	}
	list, err := q.All(ctx)
	if err != nil {
		return nil, 0, err
	}
	out := make([]ReferralCouponView, 0, len(list))
	for _, c := range list {
		st := c.Status
		if st == SubscriptionCouponStatusAvailable && !c.ExpiresAt.After(now) {
			st = SubscriptionCouponStatusExpired
		}
		out = append(out, ReferralCouponView{ID: c.ID, FaceUSD: c.FaceUsd, Status: st, ExpiresAt: c.ExpiresAt,
			UsedAt: c.UsedAt, DiscountAmount: c.DiscountAmount, DiscountCurrency: c.DiscountCurrency, CreatedAt: c.CreatedAt})
	}
	return out, total, nil
}

// ListAvailableCoupons 下单可选的券：available 且未到期，按到期时间升序（同时到期按 id 升序）。
func (s *ReferralService) ListAvailableCoupons(ctx context.Context, userID int64) (*AvailableCouponsView, error) {
	st := s.LoadSettings(ctx)
	list, err := s.availableCouponQuery(userID).
		Order(dbent.Asc(subscriptioncoupon.FieldExpiresAt), dbent.Asc(subscriptioncoupon.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}
	out := &AvailableCouponsView{Items: make([]AvailableCouponView, 0, len(list)), MaxCouponsPerOrder: st.MaxCouponsPerOrder}
	for _, c := range list {
		out.Items = append(out.Items, AvailableCouponView{ID: c.ID, FaceUSD: c.FaceUsd, ExpiresAt: c.ExpiresAt})
	}
	return out, nil
}

// userIDColumnMatchesEmail 返回 `column IN (SELECT id FROM users WHERE email ILIKE %keyword% AND deleted_at IS NULL)`，
// 邮箱模糊匹配（不区分大小写）以子查询下推到数据库，不把命中用户 id 拉回内存再拼 IN 列表；
// 软删除用户不计入（与 User.Query 默认拦截器语义一致）。
func userIDColumnMatchesEmail(column, keyword string) func(*entsql.Selector) {
	return func(s *entsql.Selector) {
		u := entsql.Table(user.Table)
		sub := entsql.Select(u.C(user.FieldID)).From(u).Where(entsql.And(
			entsql.ContainsFold(u.C(user.FieldEmail), keyword),
			entsql.IsNull(u.C(user.FieldDeletedAt)),
		))
		s.Where(entsql.In(s.C(column), sub))
	}
}

func (s *ReferralService) emailsByID(ctx context.Context, ids []int64) (map[int64]string, error) {
	out := map[int64]string{}
	if len(ids) == 0 {
		return out, nil
	}
	list, err := s.entClient.User.Query().Where(user.IDIn(uniqueIDs(ids)...)).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, u := range list {
		out[u.ID] = u.Email
	}
	return out, nil
}

// AdminListRewards 后台奖励明细（按 id 倒序），邮箱不脱敏。
func (s *ReferralService) AdminListRewards(ctx context.Context, f ReferralRewardFilter, page, pageSize int) ([]ReferralRewardAdminView, int, error) {
	q := s.entClient.ReferralReward.Query()
	if st := strings.TrimSpace(f.Status); st != "" {
		if !containsString(referralRewardStatuses, st) {
			return nil, 0, ErrReferralStatusInvalid
		}
		q = q.Where(referralreward.StatusEQ(st))
	}
	if k := strings.TrimSpace(f.InviterEmail); k != "" {
		q = q.Where(predicate.ReferralReward(userIDColumnMatchesEmail(referralreward.FieldInviterID, k)))
	}
	total, err := q.Clone().Count(ctx)
	if err != nil {
		return nil, 0, err
	}
	q = q.Order(dbent.Desc(referralreward.FieldID))
	if offset, limit := pageBounds(page, pageSize); limit > 0 {
		q = q.Offset(offset).Limit(limit)
	}
	list, err := q.All(ctx)
	if err != nil {
		return nil, 0, err
	}
	var uids []int64
	for _, r := range list {
		uids = append(uids, r.InviterID, r.InviteeID)
	}
	emails, err := s.emailsByID(ctx, uids)
	if err != nil {
		return nil, 0, err
	}
	out := make([]ReferralRewardAdminView, 0, len(list))
	for _, r := range list {
		out = append(out, ReferralRewardAdminView{ID: r.ID, InviterID: r.InviterID, InviterEmail: emails[r.InviterID],
			InviteeID: r.InviteeID, InviteeEmail: emails[r.InviteeID], OrderID: r.OrderID, OrderCompletedAt: r.OrderCompletedAt,
			EligibleAt: r.EligibleAt, Status: r.Status, VoidReason: r.VoidReason, CouponID: r.CouponID, CreatedAt: r.CreatedAt})
	}
	return out, total, nil
}

// AdminListCoupons 后台券列表（按 id 倒序）；status 为库内原始状态。
func (s *ReferralService) AdminListCoupons(ctx context.Context, f SubscriptionCouponFilter, page, pageSize int) ([]SubscriptionCouponAdminView, int, error) {
	q := s.entClient.SubscriptionCoupon.Query()
	if st := strings.TrimSpace(f.Status); st != "" {
		if !containsString(couponStatuses, st) {
			return nil, 0, ErrReferralStatusInvalid
		}
		q = q.Where(subscriptioncoupon.StatusEQ(st))
	}
	if k := strings.TrimSpace(f.UserEmail); k != "" {
		q = q.Where(predicate.SubscriptionCoupon(userIDColumnMatchesEmail(subscriptioncoupon.FieldUserID, k)))
	}
	total, err := q.Clone().Count(ctx)
	if err != nil {
		return nil, 0, err
	}
	q = q.Order(dbent.Desc(subscriptioncoupon.FieldID))
	if offset, limit := pageBounds(page, pageSize); limit > 0 {
		q = q.Offset(offset).Limit(limit)
	}
	list, err := q.All(ctx)
	if err != nil {
		return nil, 0, err
	}
	uids := make([]int64, 0, len(list))
	for _, c := range list {
		uids = append(uids, c.UserID)
	}
	emails, err := s.emailsByID(ctx, uids)
	if err != nil {
		return nil, 0, err
	}
	out := make([]SubscriptionCouponAdminView, 0, len(list))
	for _, c := range list {
		out = append(out, SubscriptionCouponAdminView{ID: c.ID, UserID: c.UserID, UserEmail: emails[c.UserID], Source: c.Source,
			SourceRefID: c.SourceRefID, FaceUSD: c.FaceUsd, Status: c.Status, ExpiresAt: c.ExpiresAt, OrderID: c.OrderID,
			DiscountAmount: c.DiscountAmount, DiscountCurrency: c.DiscountCurrency, ReservedAt: c.ReservedAt, UsedAt: c.UsedAt,
			VoidReason: c.VoidReason, CreatedAt: c.CreatedAt})
	}
	return out, total, nil
}

// GetSettings 后台读取设置（越界字段已回落默认值）；读取失败返回错误，避免以默认值覆盖真实配置。
func (s *ReferralService) GetSettings(ctx context.Context) (ReferralSettings, error) {
	return s.loadSettings(ctx)
}

// SaveSettings 校验并保存；总开关由关到开时记录 enabled_since（忽略传入的 EnabledSince）。
func (s *ReferralService) SaveSettings(ctx context.Context, st ReferralSettings) error {
	return SaveReferralSettings(ctx, s.settingRepo, st, s.now())
}
