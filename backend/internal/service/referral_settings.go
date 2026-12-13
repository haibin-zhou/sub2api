package service

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	SettingKeyReferralEnabled = "referral_enabled"
	// SettingKeyReferralEnabledSince 总开关最近一次由关到开的时间（RFC3339），仅服务端维护。
	SettingKeyReferralEnabledSince       = "referral_enabled_since"
	SettingKeyReferralCouponFaceUSD      = "referral_coupon_face_usd"
	SettingKeyReferralCouponValidDays    = "referral_coupon_valid_days"
	SettingKeyReferralEligibleDays       = "referral_eligible_days"
	SettingKeyReferralMaxCouponsPerOrder = "referral_max_coupons_per_order"
	SettingKeyReferralHKDPerUSD          = "referral_hkd_per_usd"

	// 邀请奖励状态
	ReferralRewardStatusPending = "pending"
	ReferralRewardStatusIssued  = "issued"
	ReferralRewardStatusVoid    = "void"

	// 订阅减免券状态
	SubscriptionCouponStatusAvailable = "available"
	SubscriptionCouponStatusReserved  = "reserved"
	SubscriptionCouponStatusUsed      = "used"
	SubscriptionCouponStatusExpired   = "expired"
	SubscriptionCouponStatusVoid      = "void"

	// 订阅减免券来源
	SubscriptionCouponSourceReferral = "referral"
)

var referralSettingKeys = []string{
	SettingKeyReferralEnabled, SettingKeyReferralEnabledSince, SettingKeyReferralCouponFaceUSD,
	SettingKeyReferralCouponValidDays, SettingKeyReferralEligibleDays, SettingKeyReferralMaxCouponsPerOrder,
	SettingKeyReferralHKDPerUSD,
}

type ReferralSettings struct {
	Enabled            bool    `json:"enabled"`
	CouponFaceUSD      float64 `json:"coupon_face_usd"`
	CouponValidDays    int     `json:"coupon_valid_days"`
	EligibleDays       int     `json:"eligible_days"`
	MaxCouponsPerOrder int     `json:"max_coupons_per_order"`
	HKDPerUSD          float64 `json:"hkd_per_usd"`
	// EnabledSince 总开关最近一次开启时间；零值表示未记录（不限制）。只读，保存时由服务端维护。
	EnabledSince time.Time `json:"-"`
}

func parseReferralSettings(v map[string]string) ReferralSettings {
	st := ReferralSettings{CouponFaceUSD: 5, CouponValidDays: 60, EligibleDays: 30, MaxCouponsPerOrder: 3, HKDPerUSD: 7.82}
	st.Enabled = v[SettingKeyReferralEnabled] == "true"
	if t, err := time.Parse(time.RFC3339, v[SettingKeyReferralEnabledSince]); err == nil {
		st.EnabledSince = t
	}
	if f, err := strconv.ParseFloat(v[SettingKeyReferralCouponFaceUSD], 64); err == nil {
		st.CouponFaceUSD = f
	}
	if n, err := strconv.Atoi(v[SettingKeyReferralCouponValidDays]); err == nil {
		st.CouponValidDays = n
	}
	if n, err := strconv.Atoi(v[SettingKeyReferralEligibleDays]); err == nil {
		st.EligibleDays = n
	}
	if n, err := strconv.Atoi(v[SettingKeyReferralMaxCouponsPerOrder]); err == nil {
		st.MaxCouponsPerOrder = n
	}
	if f, err := strconv.ParseFloat(v[SettingKeyReferralHKDPerUSD], 64); err == nil {
		st.HKDPerUSD = f
	}
	return st
}

func validateReferralSettings(st ReferralSettings) error {
	if math.IsNaN(st.CouponFaceUSD) || st.CouponFaceUSD <= 0 || st.CouponFaceUSD > 100 {
		return fmt.Errorf("coupon_face_usd must be > 0 and <= 100")
	}
	if st.CouponValidDays < 1 || st.CouponValidDays > 365 {
		return fmt.Errorf("coupon_valid_days must be within 1-365")
	}
	if st.EligibleDays < 1 || st.EligibleDays > 365 {
		return fmt.Errorf("eligible_days must be within 1-365")
	}
	if st.MaxCouponsPerOrder < 1 || st.MaxCouponsPerOrder > 10 {
		return fmt.Errorf("max_coupons_per_order must be within 1-10")
	}
	if math.IsNaN(st.HKDPerUSD) || st.HKDPerUSD <= 0 || st.HKDPerUSD > 100 {
		return fmt.Errorf("hkd_per_usd must be > 0 and <= 100")
	}
	return nil
}

func encodeReferralSettings(st ReferralSettings) map[string]string {
	out := map[string]string{
		SettingKeyReferralEnabled:            strconv.FormatBool(st.Enabled),
		SettingKeyReferralCouponFaceUSD:      strconv.FormatFloat(st.CouponFaceUSD, 'f', -1, 64),
		SettingKeyReferralCouponValidDays:    strconv.Itoa(st.CouponValidDays),
		SettingKeyReferralEligibleDays:       strconv.Itoa(st.EligibleDays),
		SettingKeyReferralMaxCouponsPerOrder: strconv.Itoa(st.MaxCouponsPerOrder),
		SettingKeyReferralHKDPerUSD:          strconv.FormatFloat(st.HKDPerUSD, 'f', -1, 64),
	}
	if !st.EnabledSince.IsZero() {
		out[SettingKeyReferralEnabledSince] = st.EnabledSince.UTC().Format(time.RFC3339)
	}
	return out
}

// LoadReferralSettings 读取裂变设置；repo 为 nil 时返回默认值。
func LoadReferralSettings(ctx context.Context, repo SettingRepository) (ReferralSettings, error) {
	values := map[string]string{}
	if repo != nil {
		m, err := repo.GetMultiple(ctx, referralSettingKeys)
		if err != nil {
			return parseReferralSettings(values), err
		}
		values = m
	}
	return parseReferralSettings(values), nil
}

// SaveReferralSettings 校验并保存设置；总开关由关变开时记录 referral_enabled_since（now），
// 关闭期间完成的订单不追溯产生奖励。st.EnabledSince 被忽略。
func SaveReferralSettings(ctx context.Context, repo SettingRepository, st ReferralSettings, now time.Time) error {
	if err := validateReferralSettings(st); err != nil {
		return infraerrors.BadRequest("REFERRAL_SETTINGS_INVALID", err.Error())
	}
	cur, err := LoadReferralSettings(ctx, repo)
	if err != nil {
		return err
	}
	st.EnabledSince = time.Time{}
	values := encodeReferralSettings(st)
	if st.Enabled && !cur.Enabled {
		values[SettingKeyReferralEnabledSince] = now.UTC().Format(time.RFC3339)
	}
	return repo.SetMultiple(ctx, values)
}
