//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestParseReferralSettings_Defaults(t *testing.T) {
	st := parseReferralSettings(map[string]string{})
	require.False(t, st.Enabled)
	require.Equal(t, 5.0, st.CouponFaceUSD)
	require.Equal(t, 60, st.CouponValidDays)
	require.Equal(t, 30, st.EligibleDays)
	require.Equal(t, 3, st.MaxCouponsPerOrder)
	require.Equal(t, 7.82, st.HKDPerUSD)
	require.True(t, st.EnabledSince.IsZero())
	require.NoError(t, validateReferralSettings(st))
}

func TestReferralSettings_RoundTrip(t *testing.T) {
	st := ReferralSettings{Enabled: true, CouponFaceUSD: 7.5, CouponValidDays: 90, EligibleDays: 14, MaxCouponsPerOrder: 2, HKDPerUSD: 7.8}
	got := parseReferralSettings(encodeReferralSettings(st))
	require.Equal(t, st, got)
}

func TestValidateReferralSettings(t *testing.T) {
	ok := parseReferralSettings(nil)
	mut := func(f func(*ReferralSettings)) error { s := ok; f(&s); return validateReferralSettings(s) }
	require.Error(t, mut(func(s *ReferralSettings) { s.CouponFaceUSD = -1 }))
	require.Error(t, mut(func(s *ReferralSettings) { s.CouponFaceUSD = 0 }), "面额必须 > 0")
	require.NoError(t, mut(func(s *ReferralSettings) { s.CouponFaceUSD = 0.01 }))
	require.Error(t, mut(func(s *ReferralSettings) { s.CouponFaceUSD = 100.01 }))
	require.NoError(t, mut(func(s *ReferralSettings) { s.CouponFaceUSD = 100 }))
	require.Error(t, mut(func(s *ReferralSettings) { s.CouponValidDays = 0 }))
	require.Error(t, mut(func(s *ReferralSettings) { s.CouponValidDays = 366 }))
	require.Error(t, mut(func(s *ReferralSettings) { s.EligibleDays = 0 }))
	require.Error(t, mut(func(s *ReferralSettings) { s.EligibleDays = 366 }))
	require.Error(t, mut(func(s *ReferralSettings) { s.MaxCouponsPerOrder = 0 }))
	require.Error(t, mut(func(s *ReferralSettings) { s.MaxCouponsPerOrder = 11 }))
	require.NoError(t, mut(func(s *ReferralSettings) { s.MaxCouponsPerOrder = 10 }))
	require.Error(t, mut(func(s *ReferralSettings) { s.HKDPerUSD = 0 }))
	require.Error(t, mut(func(s *ReferralSettings) { s.HKDPerUSD = 100.5 }))
	require.NoError(t, mut(func(s *ReferralSettings) { s.HKDPerUSD = 100 }))
}

func TestSaveReferralSettings_StampsEnabledSinceOnOffToOn(t *testing.T) {
	ctx := context.Background()
	repo := &paymentConfigSettingRepoStub{values: map[string]string{}}
	t1 := time.Date(2026, 12, 13, 1, 2, 3, 0, time.UTC)
	t2 := t1.Add(time.Hour)

	st := parseReferralSettings(nil)
	require.NoError(t, SaveReferralSettings(ctx, repo, st, t1))
	require.Empty(t, repo.values[SettingKeyReferralEnabledSince], "关->关不打时间戳")

	st.Enabled = true
	require.NoError(t, SaveReferralSettings(ctx, repo, st, t1))
	got, err := LoadReferralSettings(ctx, repo)
	require.NoError(t, err)
	require.True(t, got.Enabled)
	require.True(t, got.EnabledSince.Equal(t1))

	require.NoError(t, SaveReferralSettings(ctx, repo, st, t2))
	got, _ = LoadReferralSettings(ctx, repo)
	require.True(t, got.EnabledSince.Equal(t1), "开->开不刷新")

	st.Enabled = false
	require.NoError(t, SaveReferralSettings(ctx, repo, st, t2))
	st.Enabled = true
	require.NoError(t, SaveReferralSettings(ctx, repo, st, t2))
	got, _ = LoadReferralSettings(ctx, repo)
	require.True(t, got.EnabledSince.Equal(t2), "再次由关到开刷新")

	bad := st
	bad.HKDPerUSD = 0
	require.Error(t, SaveReferralSettings(ctx, repo, bad, t2))
}
