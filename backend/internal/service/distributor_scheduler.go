package service

import (
	"context"
	"database/sql"
	"log/slog"
	"time"

	"github.com/google/uuid"
)

const (
	distributorSchedulerLockKey = "distributor:settlement:leader"
	distributorSchedulerLockTTL = 10 * time.Minute
	distributorBackfillWindow   = 45 * 24 * time.Hour
)

// DistributorScheduler 周期性补算漏记佣金并在月末最后工作日触发结算。
type DistributorScheduler struct {
	svc        *DistributorService
	lockCache  LeaderLockCache
	db         *sql.DB
	interval   time.Duration
	instanceID string
	stopCh     chan struct{}
	now        func() time.Time
}

func NewDistributorScheduler(svc *DistributorService, lockCache LeaderLockCache, db *sql.DB, interval time.Duration) *DistributorScheduler {
	return &DistributorScheduler{svc: svc, lockCache: lockCache, db: db, interval: interval,
		instanceID: uuid.NewString(), stopCh: make(chan struct{}), now: time.Now}
}

func (s *DistributorScheduler) Start() {
	if s == nil || s.svc == nil || s.interval <= 0 {
		return
	}
	go func() {
		t := time.NewTicker(s.interval)
		defer t.Stop()
		for {
			select {
			case <-s.stopCh:
				return
			case <-t.C:
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
				s.tick(ctx)
				cancel()
			}
		}
	}()
}

func (s *DistributorScheduler) Stop() {
	if s == nil {
		return
	}
	select {
	case <-s.stopCh:
	default:
		close(s.stopCh)
	}
}

func (s *DistributorScheduler) tick(ctx context.Context) {
	if !s.svc.LoadSettings(ctx).Enabled {
		return
	}
	if s.lockCache != nil || s.db != nil {
		release, ok := tryAcquireSingletonLeaderLock(ctx, s.lockCache, s.db, distributorSchedulerLockKey, s.instanceID, distributorSchedulerLockTTL)
		if !ok {
			return
		}
		defer release()
	}
	now := s.now()
	if n, err := s.svc.BackfillRecent(ctx, now.Add(-distributorBackfillWindow)); err != nil {
		slog.Warn("distributor backfill failed", "error", err)
	} else if n > 0 {
		slog.Info("distributor backfill accrued", "count", n)
	}
	if day, ok := s.svc.DueSettlementDay(ctx, now); ok {
		// RunSettlement 在部分分销商失败时仍返回非空的部分结果与错误：两者都要记录。
		res, err := s.svc.RunSettlement(ctx, day)
		if err != nil {
			slog.Error("distributor settlement failed", "error", err)
		}
		if res != nil && (res.Billed > 0 || res.Voided > 0) {
			slog.Info("distributor settlement done", "period", res.Period, "statements", res.Statements, "billed", res.Billed, "voided", res.Voided)
		}
	}
}
