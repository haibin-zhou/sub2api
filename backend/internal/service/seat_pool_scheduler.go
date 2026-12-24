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
	seatPoolSchedulerLockKey = "seat_pool:tick:leader"
	seatPoolSchedulerLockTTL = 10 * time.Minute
)

// SeatPoolScheduler 周期性先回收到期席位、再为待补席位补号。
type SeatPoolScheduler struct {
	svc        *SeatPoolService
	lockCache  LeaderLockCache
	db         *sql.DB
	interval   time.Duration
	instanceID string
	stopCh     chan struct{}
}

func NewSeatPoolScheduler(svc *SeatPoolService, lockCache LeaderLockCache, db *sql.DB, interval time.Duration) *SeatPoolScheduler {
	return &SeatPoolScheduler{svc: svc, lockCache: lockCache, db: db, interval: interval,
		instanceID: uuid.NewString(), stopCh: make(chan struct{})}
}

func (s *SeatPoolScheduler) Start() {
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

func (s *SeatPoolScheduler) Stop() {
	if s == nil {
		return
	}
	select {
	case <-s.stopCh:
	default:
		close(s.stopCh)
	}
}

func (s *SeatPoolScheduler) tick(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("seat pool scheduler tick panicked", "panic", r, "stack", string(debug.Stack()))
		}
	}()
	if s.lockCache != nil || s.db != nil {
		release, ok := tryAcquireSingletonLeaderLock(ctx, s.lockCache, s.db, seatPoolSchedulerLockKey, s.instanceID, seatPoolSchedulerLockTTL)
		if !ok {
			return
		}
		defer release()
	}
	if err := s.svc.ReclaimDue(ctx); err != nil {
		slog.Error("seat pool: reclaim due failed", "error", err)
	}
	if err := s.svc.AllocatePending(ctx); err != nil {
		slog.Error("seat pool: allocate pending failed", "error", err)
	}
}
