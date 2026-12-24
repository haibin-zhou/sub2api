//go:build integration

package repository

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

const seatDay = 24 * time.Hour

func (e *seatEnv) allocateAt(groupID int64, now time.Time) service.SeatAllocateResult {
	e.t.Helper()
	res, err := e.repo.AllocateGroup(e.ctx, groupID, now)
	require.NoError(e.t, err)
	return res
}

func (e *seatEnv) term(subID int64) *service.UserSubscription {
	e.t.Helper()
	s, err := NewUserSubscriptionRepository(e.client).GetByID(e.ctx, subID)
	require.NoError(e.t, err)
	return s
}

// payRenewal 走真实履约为已有席位续费 30 天。
func (e *seatEnv) payRenewal(userID, groupID int64) {
	e.t.Helper()
	groupRepo := NewGroupRepository(e.client, integrationDB)
	subSvc := service.NewSubscriptionService(groupRepo, NewUserSubscriptionRepository(e.client), nil, e.client, &config.Config{})
	paymentSvc := service.NewPaymentService(e.client, nil, nil, nil, subSvc, nil, nil, groupRepo, nil)
	paymentSvc.SetSeatPoolService(e.svc)
	now := time.Now()
	order := e.order(userID, groupID, service.OrderStatusPaid, &now)
	require.NoError(e.t, paymentSvc.ExecuteSubscriptionFulfillment(e.ctx, order.ID))
}

func (e *seatEnv) preparing(groupID int64) bool {
	e.t.Helper()
	m, err := e.repo.ProvisioningGroups(e.ctx, []int64{groupID})
	require.NoError(e.t, err)
	return m[groupID]
}

func requireNear(t *testing.T, want, got time.Time) {
	t.Helper()
	require.WithinDuration(t, want, got, time.Minute)
}

func TestSeatPoolRenewalWaitDoesNotConsumeDays(t *testing.T) {
	e := newSeatEnv(t)
	g, u, sub, ids := e.seat("Standard", 1, -time.Hour)
	e.reclaim()
	e.exec(`UPDATE accounts SET status = 'disabled' WHERE id = ANY($1)`, pqInts(ids))

	// 未续费：不平移、不显示准备中
	before := e.term(sub)
	require.Zero(t, e.allocateAt(g.ID, time.Now().Add(seatDay)))
	require.True(t, before.ExpiresAt.Equal(e.term(sub).ExpiresAt))
	require.False(t, e.preparing(g.ID))

	e.payRenewal(u.ID, g.ID)
	paid := time.Now()
	require.Empty(t, e.accountsOf(g.ID))
	require.True(t, e.preparing(g.ID))
	requireNear(t, paid.Add(30*seatDay), e.term(sub).ExpiresAt)

	// 等待 3 天、再等 2 天：每次都顺延到完整 30 天，周/月窗口同步
	for _, wait := range []time.Duration{3 * seatDay, 5 * seatDay} {
		now := paid.Add(wait)
		res := e.allocateAt(g.ID, now)
		require.Zero(t, res.Allocated)
		require.Equal(t, u.ID, res.ShiftedUserID)
		s := e.term(sub)
		requireNear(t, now, s.StartsAt)
		requireNear(t, now.Add(30*seatDay), s.ExpiresAt)
		requireNear(t, now, *s.WeeklyWindowStart)
		requireNear(t, now, *s.MonthlyWindowStart)
	}

	// 第 6 天到号：最后一次顺延，此后正常计时
	spare := e.pooled("standard")
	filled := paid.Add(6 * seatDay)
	require.Equal(t, 1, e.allocateAt(g.ID, filled).Allocated)
	require.Equal(t, []int64{spare}, e.accountsOf(g.ID))
	require.False(t, e.preparing(g.ID))
	requireNear(t, filled.Add(30*seatDay), e.term(sub).ExpiresAt)
	require.Zero(t, e.allocateAt(g.ID, filled.Add(4*seatDay)))
	requireNear(t, filled.Add(30*seatDay), e.term(sub).ExpiresAt)
}

func TestSeatPoolRenewalImmediateRefillAddsNoDays(t *testing.T) {
	e := newSeatEnv(t)
	g, u, sub, ids := e.seat("Standard", 1, -time.Hour)
	e.reclaim()
	e.payRenewal(u.ID, g.ID)
	require.Equal(t, ids, e.accountsOf(g.ID))
	requireNear(t, time.Now().Add(30*seatDay), e.term(sub).ExpiresAt)
	require.False(t, e.preparing(g.ID))
}

// 管理员延期不改 starts_at：只补延期之后的等待，不能把上个周期也补进去。
func TestSeatPoolAdminExtensionWaitCountsFromExtension(t *testing.T) {
	e := newSeatEnv(t)
	g, _, sub, ids := e.seat("Standard", 1, -time.Hour)
	e.reclaim()
	e.exec(`UPDATE accounts SET status = 'disabled' WHERE id = ANY($1)`, pqInts(ids))
	subSvc := service.NewSubscriptionService(NewGroupRepository(e.client, integrationDB), NewUserSubscriptionRepository(e.client), nil, e.client, &config.Config{})
	_, err := subSvc.ExtendSubscription(e.ctx, sub, 10)
	require.NoError(t, err)
	extended := time.Now()

	e.allocateAt(g.ID, extended.Add(2*seatDay))
	requireNear(t, extended.Add(12*seatDay), e.term(sub).ExpiresAt)
	e.allocateAt(g.ID, extended.Add(3*seatDay))
	requireNear(t, extended.Add(13*seatDay), e.term(sub).ExpiresAt)
}

func TestSeatPoolRenewalWaitMultiSeatStartsWhenComplete(t *testing.T) {
	e := newSeatEnv(t)
	g, u, sub, ids := e.seat("Standard x 2", 2, -time.Hour)
	e.reclaim()
	e.exec(`UPDATE accounts SET status = 'disabled' WHERE id = $1`, ids[0])
	e.payRenewal(u.ID, g.ID)
	paid := time.Now()
	require.Equal(t, []int64{ids[1]}, e.accountsOf(g.ID))
	require.True(t, e.preparing(g.ID))

	// 第 4 天管理员手动绑上第二个账号
	e.account(nil, g.ID)
	e.allocateAt(g.ID, paid.Add(4*seatDay))
	require.Zero(t, e.rows(g.ID, "open"))
	require.False(t, e.preparing(g.ID))
	requireNear(t, paid.Add(34*seatDay), e.term(sub).ExpiresAt)
}

func TestSeatPoolRenewalWaitSkipsSuspendedAndRevoked(t *testing.T) {
	e := newSeatEnv(t)
	g, u, sub, ids := e.seat("Standard", 1, -time.Hour)
	e.reclaim()
	e.exec(`UPDATE accounts SET status = 'disabled' WHERE id = ANY($1)`, pqInts(ids))
	e.payRenewal(u.ID, g.ID)
	paid := time.Now()
	for _, set := range []string{`status = 'suspended'`, `status = 'active', deleted_at = NOW()`} {
		e.exec(`UPDATE user_subscriptions SET `+set+` WHERE id = $1`, sub)
		require.Zero(t, e.allocateAt(g.ID, paid.Add(3*seatDay)))
		require.False(t, e.preparing(g.ID))
		require.Equal(t, 1, e.scalar(`SELECT COUNT(*) FROM user_subscriptions WHERE id = $1 AND expires_at < NOW() + INTERVAL '30 days 1 minute'`, sub))
	}
}
