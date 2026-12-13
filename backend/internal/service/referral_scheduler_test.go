//go:build unit

package service

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func newRefSchedulerFixture(t *testing.T, now time.Time) (*refFixture, *ReferralScheduler) {
	f := newRefFixture(t)
	f.now = now
	s := NewReferralScheduler(f.rs, nil, nil, time.Minute)
	s.now = func() time.Time { return now }
	return f, s
}

func TestReferralScheduler_TickIssuesAndExpires(t *testing.T) {
	now := time.Date(2026, 12, 13, 10, 5, 0, 0, distributorTZ).UTC()
	f, s := newRefSchedulerFixture(t, now)
	_, invitee := f.pairPaidAt(now.AddDate(0, 0, -60))
	o := f.order(invitee, 1, OrderStatusCompleted, now.AddDate(0, 0, -31))
	r := f.record(o)
	require.NotNil(t, r)
	stale := f.coupon(f.newUser(), SubscriptionCouponStatusAvailable, now.Add(-time.Minute))

	s.tick(f.ctx)
	require.Equal(t, ReferralRewardStatusIssued, f.reload(r).Status)
	require.Equal(t, SubscriptionCouponStatusExpired, f.c.SubscriptionCoupon.GetX(f.ctx, stale.ID).Status)
}

func TestReferralScheduler_BackfillOncePerDayWithinThreeDays(t *testing.T) {
	now := time.Date(2026, 12, 13, 10, 5, 0, 0, distributorTZ).UTC()
	f, s := newRefSchedulerFixture(t, now)
	oldInviter, old := f.newUser(), f.newUser()
	f.order(oldInviter, 1, OrderStatusCompleted, now.Add(-10*24*time.Hour))
	f.aff.inviter[old.ID] = oldInviter.ID
	f.order(old, 1, OrderStatusCompleted, now.Add(-4*24*time.Hour)) // 超出 3 天窗口
	_, b1 := f.pair()
	f.order(b1, 1, OrderStatusCompleted, now.Add(-24*time.Hour))
	s.tick(f.ctx)
	require.Equal(t, 1, f.c.ReferralReward.Query().CountX(f.ctx), "只补 3 天内")

	_, b2 := f.pair()
	f.order(b2, 1, OrderStatusCompleted, now.Add(-time.Hour))
	s.now = func() time.Time { return now.Add(10 * time.Minute) }
	s.tick(f.ctx)
	require.Equal(t, 1, f.c.ReferralReward.Query().CountX(f.ctx), "同一天（UTC+8）不再补算")

	s.now = func() time.Time { return now.Add(14 * time.Hour) } // UTC+8 次日 00:05
	s.tick(f.ctx)
	require.Equal(t, 2, f.c.ReferralReward.Query().CountX(f.ctx), "次日再补算")
}

func TestReferralScheduler_DisabledStillIssuesAndExpiresButSkipsBackfill(t *testing.T) {
	now := time.Date(2026, 12, 13, 10, 5, 0, 0, distributorTZ).UTC()
	f, s := newRefSchedulerFixture(t, now)
	_, invitee := f.pairPaidAt(now.AddDate(0, 0, -60))
	r := f.record(f.order(invitee, 1, OrderStatusCompleted, now.AddDate(0, 0, -31)))
	require.NotNil(t, r)
	_, missed := f.pair()
	f.order(missed, 1, OrderStatusCompleted, now.Add(-time.Hour)) // 漏记
	stale := f.coupon(f.newUser(), SubscriptionCouponStatusAvailable, now.Add(-time.Minute))
	f.setting.values[SettingKeyReferralEnabled] = "false"

	s.tick(f.ctx)
	require.Equal(t, ReferralRewardStatusIssued, f.reload(r).Status, "关闭后存量奖励照常发券")
	require.Equal(t, SubscriptionCouponStatusExpired, f.c.SubscriptionCoupon.GetX(f.ctx, stale.ID).Status, "关闭后仍执行到期")
	require.Equal(t, 1, f.c.ReferralReward.Query().CountX(f.ctx), "关闭后不补算新奖励")
}

func TestReferralScheduler_TickRecoversFromPanic(t *testing.T) {
	f, s := newRefSchedulerFixture(t, time.Now())
	f.rs.settingRepo = &panicSettingRepo{}
	require.NotPanics(t, func() { s.tick(f.ctx) })
}

func TestReferralScheduler_StopIsIdempotentAndNilSafe(t *testing.T) {
	_, s := newRefSchedulerFixture(t, time.Now())
	s.Stop()
	s.Stop()
	var n *ReferralScheduler
	n.Start()
	n.Stop()
}
