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
	referralSchedulerLockKey = "referral:issue:leader"
	referralSchedulerLockTTL = 10 * time.Minute
	// 补算只兜底履约挂点的偶发失败：每天（UTC+8）最多一次，回看 3 天。
	referralBackfillWindow = 3 * 24 * time.Hour
)

// ReferralScheduler 周期性补记漏记奖励、发放满期奖励的减免券、把到期券置为 expired。
type ReferralScheduler struct {
	svc        *ReferralService
	lockCache  LeaderLockCache
	db         *sql.DB
	interval   time.Duration
	instanceID string
	stopCh     chan struct{}
	now        func() time.Time
	// lastBackfillDay 最近一次成功补算的日期（UTC+8，YYYY-MM-DD）；仅 tick 协程读写。
	lastBackfillDay string
}

func NewReferralScheduler(svc *ReferralService, lockCache LeaderLockCache, db *sql.DB, interval time.Duration) *ReferralScheduler {
	return &ReferralScheduler{svc: svc, lockCache: lockCache, db: db, interval: interval,
		instanceID: uuid.NewString(), stopCh: make(chan struct{}), now: time.Now}
}

func (s *ReferralScheduler) Start() {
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

func (s *ReferralScheduler) Stop() {
	if s == nil {
		return
	}
	select {
	case <-s.stopCh:
	default:
		close(s.stopCh)
	}
}

func (s *ReferralScheduler) tick(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("referral scheduler tick panicked", "panic", r, "stack", string(debug.Stack()))
		}
	}()
	enabled := s.svc.LoadSettings(ctx).Enabled
	if s.lockCache != nil || s.db != nil {
		release, ok := tryAcquireSingletonLeaderLock(ctx, s.lockCache, s.db, referralSchedulerLockKey, s.instanceID, referralSchedulerLockTTL)
		if !ok {
			return
		}
		defer release()
	}
	now := s.now()
	// 总开关关闭时不再补记新奖励，但存量 pending 奖励照常发券/作废，券照常到期。
	if today := now.In(distributorTZ).Format(distributorDateLayout); enabled && s.lastBackfillDay != today {
		if n, err := s.svc.BackfillRecent(ctx, now.Add(-referralBackfillWindow)); err != nil {
			slog.Warn("referral backfill failed", "error", err)
		} else {
			s.lastBackfillDay = today
			if n > 0 {
				slog.Info("referral backfill recorded", "count", n)
			}
		}
	}
	res, err := s.svc.IssueDueRewards(ctx, now)
	if err != nil {
		slog.Error("referral issue rewards failed", "error", err)
	}
	if res != nil && (res.Issued > 0 || res.Voided > 0) {
		slog.Info("referral issue rewards done", "issued", res.Issued, "voided", res.Voided)
	}
	if n, err := s.svc.ExpireCoupons(ctx, now); err != nil {
		slog.Error("referral expire coupons failed", "error", err)
	} else if n > 0 {
		slog.Info("referral coupons expired", "count", n)
	}
	if _, err := s.svc.SweepStuckCoupons(ctx, now); err != nil {
		slog.Error("referral sweep stuck coupons failed", "error", err)
	}
}
