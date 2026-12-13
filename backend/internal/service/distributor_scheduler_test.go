//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/stretchr/testify/require"
)

func newSchedulerFixture(t *testing.T, now time.Time) (*distFixture, *DistributorScheduler) {
	f := newDistFixture(t)
	s := NewDistributorScheduler(f.svc, nil, nil, time.Minute)
	s.now = func() time.Time { return now }
	return f, s
}

func seedPendingCommission(t *testing.T, f *distFixture, completed time.Time) {
	d, b := f.user("d@x.com"), f.user("b@x.com")
	_, err := f.certify(d.ID, 1, DistributorInput{})
	require.NoError(t, err)
	f.aff.inviter[b.ID] = d.ID
	o := f.order(b, 2, OrderStatusCompleted, completed)
	_, err = f.svc.AccrueForOrder(f.ctx, o.ID)
	require.NoError(t, err)
}

func TestDistributorScheduler_TickSettlesOnLastWorkday(t *testing.T) {
	now := time.Date(2026, 12, 31, 10, 5, 0, 0, distributorTZ).UTC()
	f, s := newSchedulerFixture(t, now)
	f.now = now
	seedPendingCommission(t, f, now.Add(-40*24*time.Hour)) // 已满期
	s.tick(f.ctx)
	require.Equal(t, 1, f.c.DistributorStatement.Query().CountX(f.ctx))
}

func TestDistributorScheduler_TickNotDueDoesNothing(t *testing.T) {
	now := time.Date(2026, 12, 30, 10, 5, 0, 0, distributorTZ).UTC()
	f, s := newSchedulerFixture(t, now)
	f.now = now
	seedPendingCommission(t, f, now.Add(-40*24*time.Hour))
	s.tick(f.ctx)
	require.Equal(t, 0, f.c.DistributorStatement.Query().CountX(f.ctx))
}

func TestDistributorScheduler_TickBackfillsMissedCommission(t *testing.T) {
	now := time.Date(2026, 12, 13, 10, 5, 0, 0, distributorTZ).UTC()
	f, s := newSchedulerFixture(t, now)
	f.now = now
	d, b := f.user("d@x.com"), f.user("b@x.com")
	_, err := f.certify(d.ID, 1, DistributorInput{})
	require.NoError(t, err)
	f.aff.inviter[b.ID] = d.ID
	f.order(b, 2, OrderStatusCompleted, now.Add(-24*time.Hour)) // 未记佣
	require.Equal(t, 0, f.c.DistributorCommission.Query().CountX(f.ctx))
	s.tick(f.ctx)
	require.Equal(t, 1, f.c.DistributorCommission.Query().CountX(f.ctx))
}

func TestDistributorScheduler_StopIsIdempotentAndNilSafe(t *testing.T) {
	_, s := newSchedulerFixture(t, time.Now())
	s.Stop()
	s.Stop()
	var n *DistributorScheduler
	n.Start()
	n.Stop()
}

// ---- B1：补算每天最多一次，窗口 3 天 ----

func TestDistributorScheduler_BackfillOncePerDayWithinThreeDays(t *testing.T) {
	now := time.Date(2026, 12, 13, 10, 5, 0, 0, distributorTZ).UTC()
	f, s := newSchedulerFixture(t, now)
	f.now = now
	d := f.user("d@x.com")
	_, err := f.certify(d.ID, 1, DistributorInput{})
	require.NoError(t, err)
	buyer := func(email string) *dbent.User {
		b := f.user(email)
		f.aff.inviter[b.ID] = d.ID
		return b
	}
	f.order(buyer("old@x.com"), 2, OrderStatusCompleted, now.Add(-4*24*time.Hour)) // 超出 3 天窗口
	f.order(buyer("b1@x.com"), 2, OrderStatusCompleted, now.Add(-24*time.Hour))
	s.tick(f.ctx)
	require.Equal(t, 1, f.c.DistributorCommission.Query().CountX(f.ctx), "只补 3 天内")

	f.order(buyer("b2@x.com"), 2, OrderStatusCompleted, now.Add(-time.Hour))
	s.now = func() time.Time { return now.Add(10 * time.Minute) }
	s.tick(f.ctx)
	require.Equal(t, 1, f.c.DistributorCommission.Query().CountX(f.ctx), "同一天（UTC+8）不再补算")

	s.now = func() time.Time { return now.Add(14 * time.Hour) } // UTC+8 次日 00:05
	s.tick(f.ctx)
	require.Equal(t, 2, f.c.DistributorCommission.Query().CountX(f.ctx), "次日再补算")
}

// ---- B8：总开关关闭时仍结算存量 pending；tick 不因 panic 崩溃 ----

func TestDistributorScheduler_DisabledStillSettlesButSkipsBackfill(t *testing.T) {
	now := time.Date(2026, 12, 31, 10, 5, 0, 0, distributorTZ).UTC()
	f, s := newSchedulerFixture(t, now)
	f.now = now
	seedPendingCommission(t, f, now.Add(-40*24*time.Hour)) // 已满期
	d := f.c.Distributor.Query().OnlyX(f.ctx)
	missed := f.user("m@x.com")
	f.aff.inviter[missed.ID] = d.ID
	f.order(missed, 2, OrderStatusCompleted, now.Add(-time.Hour)) // 漏记
	f.setting.values[SettingKeyDistributorEnabled] = "false"

	s.tick(f.ctx)
	require.Equal(t, 1, f.c.DistributorStatement.Query().CountX(f.ctx), "关闭后仍结算存量")
	require.Equal(t, 1, f.c.DistributorCommission.Query().CountX(f.ctx), "关闭后不补算")
}

type panicSettingRepo struct{ paymentConfigSettingRepoStub }

func (panicSettingRepo) GetMultiple(context.Context, []string) (map[string]string, error) {
	panic("boom")
}

func TestDistributorScheduler_TickRecoversFromPanic(t *testing.T) {
	f, s := newSchedulerFixture(t, time.Now())
	f.svc.settingRepo = &panicSettingRepo{}
	require.NotPanics(t, func() { s.tick(f.ctx) })
}
