//go:build unit

package service

import (
	"testing"
	"time"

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
	_, err := f.svc.Certify(f.ctx, d.ID, 1, DistributorInput{})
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
	_, err := f.svc.Certify(f.ctx, d.ID, 1, DistributorInput{})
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
