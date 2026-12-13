package service

import (
	"context"
	"database/sql"
	"log/slog"
	"runtime/debug"
	"time"

	"github.com/google/uuid"
)

const (
	distributorSchedulerLockKey = "distributor:settlement:leader"
	distributorSchedulerLockTTL = 10 * time.Minute
	// 补算只兜底履约挂点的偶发失败：每天（UTC+8）最多一次，回看 3 天。
	distributorBackfillWindow = 3 * 24 * time.Hour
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
	// lastBackfillDay 最近一次成功补算的日期（UTC+8，YYYY-MM-DD）；仅 tick 协程读写。
	lastBackfillDay string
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
	defer func() {
		if r := recover(); r != nil {
			slog.Error("distributor scheduler tick panicked", "panic", r, "stack", string(debug.Stack()))
		}
	}()
	enabled := s.svc.LoadSettings(ctx).Enabled
	if s.lockCache != nil || s.db != nil {
		release, ok := tryAcquireSingletonLeaderLock(ctx, s.lockCache, s.db, distributorSchedulerLockKey, s.instanceID, distributorSchedulerLockTTL)
		if !ok {
			return
		}
		defer release()
	}
	now := s.now()
	// 总开关关闭时不再补算新佣金，但存量 pending 佣金仍按期结算/作废。
	if today := now.In(distributorTZ).Format(distributorDateLayout); enabled && s.lastBackfillDay != today {
		if n, err := s.svc.BackfillRecent(ctx, now.Add(-distributorBackfillWindow)); err != nil {
			slog.Warn("distributor backfill failed", "error", err)
		} else {
			s.lastBackfillDay = today
			if n > 0 {
				slog.Info("distributor backfill accrued", "count", n)
			}
		}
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
