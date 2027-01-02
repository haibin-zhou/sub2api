package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

// 闲置账号池仓储。锁顺序固定为：分组行（ID 升序）→ 订阅行 → seat_reclaims 行 → 账号/绑定行。
//
// lock_timeout 小于 PostgreSQL 默认的 deadlock_timeout（1s）：续费事务对同一订阅行做第二次更新时
// 会触发外键检查去锁分组行，与这里的「先分组后订阅」构成环；让本事务先超时退出并重试，
// 续费（订单履约）不会被选为死锁牺牲者。
const (
	seatPoolLockTimeoutSQL = `SET LOCAL lock_timeout = '500ms'`
	seatPoolTxAttempts     = 4
	seatPoolRecordLimit    = 50
)

type seatPoolRepository struct {
	client *dbent.Client
	db     *sql.DB
}

// NewSeatPoolRepository 创建闲置账号池仓储。
func NewSeatPoolRepository(client *dbent.Client, db *sql.DB) service.SeatPoolRepository {
	return &seatPoolRepository{client: client, db: db}
}

type seatQueryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

type seatExecer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func seatRetryable(err error) bool {
	var pqErr *pq.Error
	if !errors.As(err, &pqErr) {
		return false
	}
	switch pqErr.Code {
	case "55P03", "40P01", "40001":
		return true
	}
	return false
}

func (r *seatPoolRepository) inTx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	return seatRetry(ctx, func() error {
		tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
		if _, err := tx.ExecContext(ctx, seatPoolLockTimeoutSQL); err != nil {
			return err
		}
		if err := fn(tx); err != nil {
			return err
		}
		return tx.Commit()
	})
}

// seatRetry 锁超时/死锁时整事务重试。
func seatRetry(ctx context.Context, attemptTx func() error) error {
	var err error
	for attempt := 0; attempt < seatPoolTxAttempts; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(attempt) * 200 * time.Millisecond):
			}
		}
		err = attemptTx()
		if !seatRetryable(err) {
			return err
		}
	}
	return err
}

func seatScan(ctx context.Context, q seatQueryer, scan func(*sql.Rows) error, query string, args ...any) error {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

func seatScanIDs(ctx context.Context, q seatQueryer, query string, args ...any) ([]int64, error) {
	out := []int64{}
	err := seatScan(ctx, q, func(rows *sql.Rows) error {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return err
		}
		out = append(out, id)
		return nil
	}, query, args...)
	return out, err
}

// ---------- 分组 ----------

type seatGroup struct {
	id        int64
	name      string
	status    string
	platform  string
	subType   string
	exclusive bool
	deleted   bool
}

func (g *seatGroup) isSeatShape() bool {
	return !g.deleted && g.exclusive && g.subType == service.SubscriptionTypeSubscription && g.platform == service.PlatformAnthropic
}

func (g *seatGroup) isValidIdle(name string) bool {
	return g.name == name && g.isSeatShape() && g.status == service.StatusActive
}

const seatGroupSelect = `SELECT id, name, status, platform, COALESCE(subscription_type, ''), is_exclusive, deleted_at IS NOT NULL FROM groups `

func querySeatGroups(ctx context.Context, q seatQueryer, where string, args ...any) ([]seatGroup, error) {
	var out []seatGroup
	err := seatScan(ctx, q, func(rows *sql.Rows) error {
		var g seatGroup
		if err := rows.Scan(&g.id, &g.name, &g.status, &g.platform, &g.subType, &g.exclusive, &g.deleted); err != nil {
			return err
		}
		out = append(out, g)
		return nil
	}, seatGroupSelect+where, args...)
	return out, err
}

// findIdleGroup 按精确名称查找档位空闲池；problem 非空时该档位不可用。
func findIdleGroup(ctx context.Context, q seatQueryer, tier string) (*seatGroup, string, error) {
	name := service.IdleGroupName(tier)
	groups, err := querySeatGroups(ctx, q, `WHERE name = $1 AND deleted_at IS NULL ORDER BY id`, name)
	switch {
	case err != nil:
		return nil, "", err
	case len(groups) == 0:
		return nil, service.SeatIdleProblemMissing, nil
	case len(groups) > 1:
		return nil, service.SeatIdleProblemDuplicate, nil
	case !groups[0].isValidIdle(name):
		return &groups[0], service.SeatIdleProblemInvalid, nil
	}
	return &groups[0], "", nil
}

// lockSeatGroups 按 ID 升序加锁：客户分组 FOR UPDATE（挡住并发新建订阅），空闲池 FOR SHARE。
// 返回锁定后的两行；任一不存在或空闲池不再合规时 ok=false。
func lockSeatGroups(ctx context.Context, tx *sql.Tx, groupID, idleID int64, tier string) (group seatGroup, ok bool, err error) {
	if groupID == idleID {
		return seatGroup{}, false, nil
	}
	ids := []int64{groupID, idleID}
	slices.Sort(ids)
	var idleOK, groupFound bool
	for _, id := range ids {
		mode := " FOR SHARE"
		if id == groupID {
			mode = " FOR UPDATE"
		}
		rows, err := querySeatGroups(ctx, tx, `WHERE id = $1`+mode, id)
		if err != nil {
			return seatGroup{}, false, err
		}
		if len(rows) != 1 {
			continue
		}
		if id == groupID {
			group, groupFound = rows[0], true
		} else {
			idleOK = rows[0].isValidIdle(service.IdleGroupName(tier))
		}
	}
	return group, groupFound && idleOK, nil
}

// prepareSeatTx 识别档位、定位空闲池并加分组锁；ok=false 表示本分组本次不处理。
func prepareSeatTx(ctx context.Context, tx *sql.Tx, groupID int64) (group seatGroup, idleID int64, tier string, ok bool, err error) {
	current, err := querySeatGroups(ctx, tx, `WHERE id = $1`, groupID)
	if err != nil || len(current) != 1 {
		return group, 0, "", false, err
	}
	tier, ok = service.SeatTierOfGroupName(current[0].name)
	if !ok {
		return group, 0, "", false, nil
	}
	idle, problem, err := findIdleGroup(ctx, tx, tier)
	if err != nil || problem != "" {
		return group, 0, "", false, err
	}
	group, ok, err = lockSeatGroups(ctx, tx, groupID, idle.id, tier)
	if err != nil || !ok {
		return group, 0, "", false, err
	}
	lockedTier, recognised := service.SeatTierOfGroupName(group.name)
	if !recognised || lockedTier != tier || !group.isSeatShape() {
		return group, 0, "", false, nil
	}
	return group, idle.id, tier, true, nil
}

// ---------- 订阅与记录 ----------

type seatSubscription struct {
	id        int64
	userID    int64
	status    string
	expiresAt time.Time
	deleted   bool
}

// lockSeatSubscriptions 锁定分组的全部订阅行（含已撤销，串行化恢复操作）。
func lockSeatSubscriptions(ctx context.Context, tx *sql.Tx, groupID int64) ([]seatSubscription, error) {
	var out []seatSubscription
	err := seatScan(ctx, tx, func(rows *sql.Rows) error {
		var s seatSubscription
		if err := rows.Scan(&s.id, &s.userID, &s.status, &s.expiresAt, &s.deleted); err != nil {
			return err
		}
		out = append(out, s)
		return nil
	}, `SELECT id, user_id, status, expires_at, deleted_at IS NOT NULL
		FROM user_subscriptions WHERE group_id = $1 ORDER BY id FOR UPDATE`, groupID)
	return out, err
}

// refundRevokedSubscription 因退款被撤销的订阅及撤销时刻；没有时返回 nil。
func refundRevokedSubscription(ctx context.Context, tx *sql.Tx, groupID int64) (*seatSubscription, time.Time, error) {
	var found *seatSubscription
	var revokedAt time.Time
	err := seatScan(ctx, tx, func(rows *sql.Rows) error {
		found = &seatSubscription{deleted: true}
		return rows.Scan(&found.id, &found.userID, &found.status, &found.expiresAt, &revokedAt)
	}, `SELECT s.id, s.user_id, s.status, s.expires_at, s.deleted_at FROM user_subscriptions s
		WHERE s.group_id = $1 AND `+seatRefundRevokedCondition, groupID)
	return found, revokedAt, err
}

type seatRow struct {
	id        int64
	accountID int64 // 开通待补行没有原账号，记 0
	status    string
	allocated sql.NullInt64
	released  bool
	kind      string
	createdAt time.Time
}

const seatRowColumns = `id, COALESCE(account_id, 0), status, allocated_account_id, released_at IS NOT NULL, kind, created_at`

func scanSeatRow(rows *sql.Rows, s *seatRow, extra ...any) error {
	return rows.Scan(append([]any{&s.id, &s.accountID, &s.status, &s.allocated, &s.released, &s.kind, &s.createdAt}, extra...)...)
}

// seatProvisionSince 最早一条开通待补行的创建时间；零值表示没有。
func seatProvisionSince(rows []seatRow) time.Time {
	var since time.Time
	for _, r := range rows {
		if r.status == service.SeatStatusOpen && r.kind == service.SeatKindProvision && (since.IsZero() || r.createdAt.Before(since)) {
			since = r.createdAt
		}
	}
	return since
}

// seatReclaimSince 最近一条续费待补行的创建时间，即席位最近一次被收走的时刻；零值表示没有。
func seatReclaimSince(rows []seatRow) time.Time {
	var since time.Time
	for _, r := range rows {
		if r.status == service.SeatStatusOpen && r.kind == service.SeatKindReclaim && r.createdAt.After(since) {
			since = r.createdAt
		}
	}
	return since
}

// seatPendingSubscription 待补分组当前生效的订阅。开通待补时计时未开始：
// 只要订阅未撤销、未暂停且覆盖开通之后的时间即有效（即使等待中已过期）；否则须为未到期的 active。
func seatPendingSubscription(subs []seatSubscription, provisionSince, now time.Time) *seatSubscription {
	var found *seatSubscription
	for i := range subs {
		s := &subs[i]
		if s.deleted {
			continue
		}
		if provisionSince.IsZero() {
			if s.status != service.SubscriptionStatusActive || !s.expiresAt.After(now) {
				continue
			}
		} else if (s.status != service.SubscriptionStatusActive && s.status != service.SubscriptionStatusExpired) || !s.expiresAt.After(provisionSince) {
			continue
		}
		if found == nil || s.expiresAt.After(found.expiresAt) {
			found = s
		}
	}
	return found
}

func lockSeatRows(ctx context.Context, tx *sql.Tx, groupID int64) ([]seatRow, error) {
	var out []seatRow
	err := seatScan(ctx, tx, func(rows *sql.Rows) error {
		var s seatRow
		if err := scanSeatRow(rows, &s); err != nil {
			return err
		}
		out = append(out, s)
		return nil
	}, `SELECT `+seatRowColumns+` FROM seat_reclaims WHERE group_id = $1 AND status <> 'dry_run' ORDER BY id FOR UPDATE`, groupID)
	return out, err
}

func splitSeatRows(rows []seatRow) (open []service.SeatOpenRow, known map[int64]bool) {
	known = map[int64]bool{}
	for _, r := range rows {
		if r.status == service.SeatStatusOpen {
			open = append(open, service.SeatOpenRow{ID: r.id, AccountID: r.accountID})
		}
		if r.allocated.Valid && !r.released {
			known[r.allocated.Int64] = true
		}
	}
	return open, known
}

// settleManualSeats 结清管理员手动绑回的席位，返回仍待补的行。
func settleManualSeats(ctx context.Context, tx *sql.Tx, rows []seatRow, bound []int64) ([]service.SeatOpenRow, error) {
	open, known := splitSeatRows(rows)
	settlements, remaining := service.PlanManualSettlements(open, bound, known)
	for _, s := range settlements {
		if _, err := tx.ExecContext(ctx, `UPDATE seat_reclaims SET status = 'manual', allocated_account_id = $2, settled_at = NOW() WHERE id = $1`,
			s.RowID, s.AccountID); err != nil {
			return nil, err
		}
	}
	return remaining, nil
}

// ---------- 账号绑定 ----------

const seatBoundAccountsSQL = `SELECT a.id FROM accounts a JOIN account_groups ag ON ag.account_id = a.id
	WHERE ag.group_id = $1 AND a.deleted_at IS NULL AND a.platform = $2 ORDER BY a.id`

func lockAccountBindings(ctx context.Context, tx *sql.Tx, accountIDs []int64) (map[int64][]int64, error) {
	out := map[int64][]int64{}
	err := seatScan(ctx, tx, func(rows *sql.Rows) error {
		var accountID, groupID int64
		if err := rows.Scan(&accountID, &groupID); err != nil {
			return err
		}
		out[accountID] = append(out[accountID], groupID)
		return nil
	}, `SELECT account_id, group_id FROM account_groups WHERE account_id = ANY($1) ORDER BY account_id, group_id FOR UPDATE`, pq.Array(accountIDs))
	return out, err
}

func insertSeatBinding(ctx context.Context, tx *sql.Tx, accountID, groupID int64) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO account_groups (account_id, group_id, priority, created_at) VALUES ($1, $2, 1, NOW())`, accountID, groupID)
	return err
}

func deleteSeatBinding(ctx context.Context, tx *sql.Tx, accountID, groupID int64) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM account_groups WHERE account_id = $1 AND group_id = $2`, accountID, groupID)
	return err
}

func enqueueSeatGroupsChanged(ctx context.Context, tx *sql.Tx, accountID int64, oldGroups, newGroups []int64) error {
	return enqueueSchedulerOutbox(ctx, tx, service.SchedulerOutboxEventAccountGroupsChanged, &accountID, nil,
		buildSchedulerGroupPayload(mergeGroupIDs(oldGroups, newGroups)))
}

// ---------- 回收 ----------

const seatPendingOrderCondition = `(o.status IN ('PAID', 'RECHARGING') OR (o.status = 'FAILED' AND o.paid_at IS NOT NULL))`

// seatRefundRevokedCondition 订阅 s 因退款被撤销：是该分组最近一份订阅，撤销由退款造成，且退款已成功
// （渠道仍在处理或失败时不算）。管理员手动撤销的不算，避免误操作后账号已分给别人。
const seatRefundRevokedCondition = `(s.deleted_at IS NOT NULL
	AND s.id = (SELECT MAX(latest.id) FROM user_subscriptions latest WHERE latest.group_id = s.group_id)
	AND EXISTS (SELECT 1 FROM payment_orders o
		JOIN payment_audit_logs l ON l.order_id = o.id::text AND l.action = '` + service.AuditActionRefundSubscriptionRevoked + `'
		WHERE o.subscription_group_id = s.group_id AND o.user_id = s.user_id
		  AND o.status IN ('REFUNDED', 'PARTIALLY_REFUNDED') AND l.created_at >= s.created_at))`

func (r *seatPoolRepository) ListReclaimCandidates(ctx context.Context, now time.Time) ([]service.SeatGroupRef, error) {
	var out []service.SeatGroupRef
	err := seatScan(ctx, r.db, func(rows *sql.Rows) error {
		var g service.SeatGroupRef
		if err := rows.Scan(&g.ID, &g.Name); err != nil {
			return err
		}
		out = append(out, g)
		return nil
	}, `SELECT g.id, g.name FROM groups g
		WHERE g.deleted_at IS NULL AND g.is_exclusive AND g.subscription_type = $2 AND g.platform = $3
		  AND EXISTS (SELECT 1 FROM account_groups ag JOIN accounts a ON a.id = ag.account_id
		              WHERE ag.group_id = g.id AND a.deleted_at IS NULL AND a.platform = $3)
		  AND EXISTS (SELECT 1 FROM user_subscriptions s WHERE s.group_id = g.id
		              AND ((s.deleted_at IS NULL AND s.expires_at <= $1) OR `+seatRefundRevokedCondition+`))
		  AND NOT EXISTS (SELECT 1 FROM user_subscriptions s WHERE s.group_id = g.id AND s.deleted_at IS NULL AND s.expires_at > $1)
		  AND NOT EXISTS (SELECT 1 FROM payment_orders o WHERE o.subscription_group_id = g.id AND `+seatPendingOrderCondition+`)
		ORDER BY g.id`, now, service.SubscriptionTypeSubscription, service.PlatformAnthropic)
	return out, err
}

func (r *seatPoolRepository) ReclaimGroup(ctx context.Context, groupID int64, now time.Time, dryRun bool) (service.SeatReclaimResult, error) {
	var res service.SeatReclaimResult
	err := r.inTx(ctx, func(tx *sql.Tx) error {
		res = service.SeatReclaimResult{}
		_, idleID, tier, ok, err := prepareSeatTx(ctx, tx, groupID)
		if err != nil || !ok {
			return err
		}
		subs, err := lockSeatSubscriptions(ctx, tx, groupID)
		if err != nil {
			return err
		}
		var expired *seatSubscription
		for i := range subs {
			s := &subs[i]
			if s.deleted {
				continue
			}
			if s.expiresAt.After(now) {
				return nil
			}
			if expired == nil || s.expiresAt.After(expired.expiresAt) {
				expired = s
			}
		}
		// 只收退款前就在组内的账号：退款后绑上的是管理员为重新开通准备的。
		var boundBefore sql.NullTime
		if expired == nil {
			if expired, boundBefore.Time, err = refundRevokedSubscription(ctx, tx, groupID); err != nil || expired == nil {
				return err
			}
			boundBefore.Valid = true
		}
		var paying bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM payment_orders o WHERE o.subscription_group_id = $1 AND `+
			seatPendingOrderCondition+`)`, groupID).Scan(&paying); err != nil || paying {
			return err
		}
		rows, err := lockSeatRows(ctx, tx, groupID)
		if err != nil {
			return err
		}
		// 开通待补中的席位计时未开始，即使订阅已走过到期时刻也不回收。
		if since := seatProvisionSince(rows); !since.IsZero() && seatPendingSubscription(subs, since, now) != nil {
			return nil
		}
		accountIDs, err := seatScanIDs(ctx, tx, `SELECT id FROM accounts WHERE deleted_at IS NULL AND platform = $2
			AND id IN (SELECT account_id FROM account_groups WHERE group_id = $1 AND ($3::timestamptz IS NULL OR created_at <= $3))
			ORDER BY id FOR UPDATE`, groupID, service.PlatformAnthropic, boundBefore)
		if err != nil || len(accountIDs) == 0 {
			return err
		}
		bindings, err := lockAccountBindings(ctx, tx, accountIDs)
		if err != nil {
			return err
		}
		accountIDs = slices.DeleteFunc(accountIDs, func(id int64) bool { return !slices.Contains(bindings[id], groupID) })
		notes := map[int64]string{}
		if err := seatScan(ctx, tx, func(rows *sql.Rows) error {
			var id int64
			var note string
			if err := rows.Scan(&id, &note); err != nil {
				return err
			}
			notes[id] = note
			return nil
		}, `SELECT id, COALESCE(notes, '') FROM accounts WHERE id = ANY($1)`, pq.Array(accountIDs)); err != nil {
			return err
		}

		const insert = `INSERT INTO seat_reclaims
			(group_id, subscription_id, subscription_expires_at, account_id, tier, status, previous_notes)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
			ON CONFLICT (group_id, account_id, subscription_expires_at, ((status = 'dry_run'))) `
		if dryRun {
			for _, id := range accountIDs {
				result, err := tx.ExecContext(ctx, insert+`DO NOTHING`,
					groupID, expired.id, expired.expiresAt, id, tier, service.SeatStatusDryRun, notes[id])
				if err != nil {
					return err
				}
				n, err := result.RowsAffected()
				if err != nil {
					return err
				}
				res.Reclaimed += int(n)
			}
			return nil
		}

		// 到期期间手动绑回的账号先结清旧的待补行，避免同一席位被记两次。
		if _, err := settleManualSeats(ctx, tx, rows, accountIDs); err != nil {
			return err
		}
		// 分组即将清空：此前记账的在位账号全部失效；待补行进入新一轮周期。
		if _, err := tx.ExecContext(ctx, `UPDATE seat_reclaims SET
				released_at = CASE WHEN allocated_account_id IS NOT NULL THEN COALESCE(released_at, NOW()) ELSE released_at END,
				waiting_since = NULL
			WHERE group_id = $1 AND status <> 'dry_run'`, groupID); err != nil {
			return err
		}
		for _, id := range accountIDs {
			if err := deleteSeatBinding(ctx, tx, id, groupID); err != nil {
				return err
			}
			newGroups := slices.DeleteFunc(slices.Clone(bindings[id]), func(g int64) bool { return g == groupID })
			// 还绑在其他分组的账号只解绑，不入池、备注不动。
			if len(newGroups) == 0 {
				if err := insertSeatBinding(ctx, tx, id, idleID); err != nil {
					return err
				}
				if _, err := tx.ExecContext(ctx, `UPDATE accounts SET notes = '', updated_at = NOW() WHERE id = $1`, id); err != nil {
					return err
				}
				newGroups = []int64{idleID}
				res.Pooled++
			}
			if _, err := tx.ExecContext(ctx, insert+`DO UPDATE SET status = 'open', subscription_id = EXCLUDED.subscription_id,
					previous_notes = EXCLUDED.previous_notes, allocated_account_id = NULL, settled_at = NULL,
					released_at = NULL, waiting_since = NULL, created_at = NOW()`,
				groupID, expired.id, expired.expiresAt, id, tier, service.SeatStatusOpen, notes[id]); err != nil {
				return err
			}
			if err := enqueueSeatGroupsChanged(ctx, tx, id, bindings[id], newGroups); err != nil {
				return err
			}
			res.Reclaimed++
		}
		return nil
	})
	if err != nil {
		return service.SeatReclaimResult{}, err
	}
	return res, nil
}

// ---------- 分配 ----------

// seatPendingGroupsSQL 有待补记录且订阅仍有效的分组及其排队时间。$1 = now。
// 订阅条件与 seatPendingSubscription 一致。
const seatPendingGroupsSQL = `
	WITH open AS (
		SELECT group_id, MIN(created_at) AS first_created, MIN(waiting_since) AS stamp,
		       MIN(created_at) FILTER (WHERE kind = 'provision') AS provision_since
		FROM seat_reclaims WHERE status = 'open' GROUP BY group_id
	)
	SELECT g.id, g.name, s.user_id, COALESCE(u.email, ''),
	       COALESCE(open.stamp,
	                (SELECT MIN(o.paid_at) FROM payment_orders o
	                  WHERE o.subscription_group_id = g.id AND o.paid_at >= open.first_created
	                    AND o.status IN ('PAID', 'RECHARGING', 'COMPLETED')),
	                s.updated_at) AS waiting_since,
	       CASE WHEN open.provision_since IS NULL THEN 'reclaim' ELSE 'provision' END
	FROM open
	JOIN groups g ON g.id = open.group_id AND g.deleted_at IS NULL
	JOIN LATERAL (
		SELECT user_id, updated_at FROM user_subscriptions
		WHERE group_id = g.id AND deleted_at IS NULL AND CASE
			WHEN open.provision_since IS NULL THEN status = 'active' AND expires_at > $1
			ELSE status IN ('active', 'expired') AND expires_at > open.provision_since END
		ORDER BY expires_at DESC, id DESC LIMIT 1
	) s ON TRUE
	LEFT JOIN users u ON u.id = s.user_id
	ORDER BY waiting_since, g.id`

func queryPendingSeatGroups(ctx context.Context, q seatQueryer, now time.Time) ([]service.SeatPending, error) {
	out := []service.SeatPending{}
	err := seatScan(ctx, q, func(rows *sql.Rows) error {
		var p service.SeatPending
		if err := rows.Scan(&p.GroupID, &p.GroupName, &p.UserID, &p.UserEmail, &p.WaitingSince, &p.Kind); err != nil {
			return err
		}
		out = append(out, p)
		return nil
	}, seatPendingGroupsSQL, now)
	return out, err
}

func (r *seatPoolRepository) ListPendingGroups(ctx context.Context, now time.Time) ([]service.SeatPending, error) {
	return queryPendingSeatGroups(ctx, r.db, now)
}

func (r *seatPoolRepository) HasOpenSeats(ctx context.Context, groupID int64) (bool, error) {
	var ok bool
	err := r.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM seat_reclaims WHERE group_id = $1 AND status = 'open')`, groupID).Scan(&ok)
	return ok, err
}

type seatAccount struct {
	account    service.Account
	hasProxy   bool
	groupCount int
	enteredAt  sql.NullTime
}

const seatAccountColumns = `a.id, a.name, COALESCE(a.notes, ''), a.type, a.platform, a.status, a.schedulable,
	a.auto_pause_on_expired, a.expires_at, a.overload_until, a.rate_limit_reset_at, a.temp_unschedulable_until,
	a.extra, a.proxy_id IS NOT NULL, (SELECT COUNT(*) FROM account_groups x WHERE x.account_id = a.id)`

// querySeatAccounts 读取账号的健康状态字段（不读取凭证）。from 需以 "accounts a" 开始。
func querySeatAccounts(ctx context.Context, q seatQueryer, enteredAt, from string, args ...any) ([]seatAccount, error) {
	var out []seatAccount
	err := seatScan(ctx, q, func(rows *sql.Rows) error {
		var (
			s                                    seatAccount
			notes                                string
			extra                                []byte
			expires, overload, rateLimited, temp sql.NullTime
		)
		a := &s.account
		if err := rows.Scan(&a.ID, &a.Name, &notes, &a.Type, &a.Platform, &a.Status, &a.Schedulable,
			&a.AutoPauseOnExpired, &expires, &overload, &rateLimited, &temp,
			&extra, &s.hasProxy, &s.groupCount, &s.enteredAt); err != nil {
			return err
		}
		a.Notes = &notes
		a.ExpiresAt = seatTimePtr(expires)
		a.OverloadUntil = seatTimePtr(overload)
		a.RateLimitResetAt = seatTimePtr(rateLimited)
		a.TempUnschedulableUntil = seatTimePtr(temp)
		if len(extra) > 0 {
			if err := json.Unmarshal(extra, &a.Extra); err != nil {
				return err
			}
		}
		out = append(out, s)
		return nil
	}, `SELECT `+seatAccountColumns+`, `+enteredAt+` FROM `+from, args...)
	return out, err
}

func seatTimePtr(t sql.NullTime) *time.Time {
	if !t.Valid {
		return nil
	}
	return &t.Time
}

func queryPoolAccounts(ctx context.Context, q seatQueryer, idleID int64) ([]seatAccount, error) {
	return querySeatAccounts(ctx, q, "ag.created_at",
		`accounts a JOIN account_groups ag ON ag.account_id = a.id AND ag.group_id = $1
		 WHERE a.deleted_at IS NULL AND a.platform = $2 ORDER BY a.id`, idleID, service.PlatformAnthropic)
}

// pickPoolAccount 从空闲池挑一个健康账号并锁定；被他人锁住的跳过。锁定后用新语句复核。
func pickPoolAccount(ctx context.Context, tx *sql.Tx, idleID int64, originals map[int64]bool, now time.Time) (int64, bool, error) {
	accounts, err := queryPoolAccounts(ctx, tx, idleID)
	if err != nil {
		return 0, false, err
	}
	var candidates []service.SeatPoolCandidate
	for i := range accounts {
		a := &accounts[i]
		if service.SeatAccountUnavailableReason(&a.account, a.hasProxy, a.groupCount, now) != "" {
			continue
		}
		candidates = append(candidates, service.SeatPoolCandidate{AccountID: a.account.ID, Usage7d: service.SeatUsage7dPercent(a.account.Extra, now)})
	}
	service.RankSeatCandidates(candidates, originals)
	for _, c := range candidates {
		locked, err := seatScanIDs(ctx, tx, `SELECT id FROM accounts WHERE id = $1 AND deleted_at IS NULL FOR UPDATE SKIP LOCKED`, c.AccountID)
		if err != nil {
			return 0, false, err
		}
		if len(locked) == 0 {
			continue
		}
		bindings, err := lockAccountBindings(ctx, tx, []int64{c.AccountID})
		if err != nil {
			return 0, false, err
		}
		if !slices.Equal(bindings[c.AccountID], []int64{idleID}) {
			continue
		}
		fresh, err := querySeatAccounts(ctx, tx, "NULL::timestamptz", `accounts a WHERE a.id = $1`, c.AccountID)
		if err != nil {
			return 0, false, err
		}
		if len(fresh) != 1 || service.SeatAccountUnavailableReason(&fresh[0].account, fresh[0].hasProxy, fresh[0].groupCount, now) != "" {
			continue
		}
		return c.AccountID, true, nil
	}
	return 0, false, nil
}

// shiftSeatSubscription 待补期间计时不走：订阅整体平移到当前时间，周/月用量窗口同步平移。
// 续费待补时传入席位被收走的时刻 since：续费会重置 starts_at，从续费时起算；管理员延期不改 starts_at，
// 此时从最近一次修改订阅起算，不能把上个周期也补进去。开通待补传零值，始终从 starts_at 起算。
func shiftSeatSubscription(ctx context.Context, tx seatExecer, id int64, since, now time.Time) (bool, error) {
	result, err := tx.ExecContext(ctx, `WITH base AS (
			SELECT id, CASE WHEN starts_at >= $4::timestamptz THEN starts_at ELSE GREATEST(updated_at, $4::timestamptz) END AS at
			FROM user_subscriptions WHERE id = $1
		)
		UPDATE user_subscriptions s SET
			starts_at = $2,
			expires_at = LEAST($3::timestamptz, s.expires_at + ($2::timestamptz - base.at)),
			weekly_window_start = LEAST($2::timestamptz, s.weekly_window_start + ($2::timestamptz - base.at)),
			monthly_window_start = LEAST($2::timestamptz, s.monthly_window_start + ($2::timestamptz - base.at)),
			status = CASE WHEN s.status = 'expired' THEN 'active' ELSE s.status END,
			updated_at = $2
		FROM base WHERE s.id = base.id AND base.at < $2`, id, now, service.MaxExpiresAt, since)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n > 0, err
}

// writeSeatDescription 分组描述写当前席位账号。
func writeSeatDescription(ctx context.Context, tx *sql.Tx, groupID int64) error {
	var names []string
	if err := seatScan(ctx, tx, func(rows *sql.Rows) error {
		var name string
		if err := rows.Scan(&name); err != nil {
			return err
		}
		names = append(names, name)
		return nil
	}, `SELECT a.name FROM accounts a JOIN account_groups ag ON ag.account_id = a.id
		WHERE ag.group_id = $1 AND a.deleted_at IS NULL AND a.platform = $2 ORDER BY ag.created_at, a.id`,
		groupID, service.PlatformAnthropic); err != nil || len(names) == 0 {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE groups SET description = $2, updated_at = NOW() WHERE id = $1`,
		groupID, "专属席位："+strings.Join(names, "、"))
	return err
}

func (r *seatPoolRepository) AllocateGroup(ctx context.Context, groupID int64, now time.Time) (service.SeatAllocateResult, error) {
	var res service.SeatAllocateResult
	err := r.inTx(ctx, func(tx *sql.Tx) error {
		res = service.SeatAllocateResult{}
		current, err := querySeatGroups(ctx, tx, `WHERE id = $1`, groupID)
		if err != nil || len(current) != 1 {
			return err
		}
		tier, ok := service.SeatTierOfGroupName(current[0].name)
		if !ok {
			return nil
		}
		// 空闲池不可用时仍要处理起算时间平移与手动绑定。
		idle, problem, err := findIdleGroup(ctx, tx, tier)
		if err != nil {
			return err
		}
		var idleID int64
		lockIDs := []int64{groupID}
		if problem == "" && idle.id != groupID {
			idleID = idle.id
			lockIDs = append(lockIDs, idleID)
		}
		slices.Sort(lockIDs)
		var group seatGroup
		idleOK := false
		for _, id := range lockIDs {
			mode := " FOR SHARE"
			if id == groupID {
				mode = " FOR UPDATE"
			}
			rows, err := querySeatGroups(ctx, tx, `WHERE id = $1`+mode, id)
			if err != nil {
				return err
			}
			if len(rows) != 1 {
				continue
			}
			if id == groupID {
				group = rows[0]
			} else {
				idleOK = rows[0].isValidIdle(service.IdleGroupName(tier))
			}
		}
		if lockedTier, ok := service.SeatTierOfGroupName(group.name); !ok || lockedTier != tier || !group.isSeatShape() {
			return nil
		}
		subs, err := lockSeatSubscriptions(ctx, tx, groupID)
		if err != nil {
			return err
		}
		rows, err := lockSeatRows(ctx, tx, groupID)
		if err != nil {
			return err
		}
		if open, _ := splitSeatRows(rows); len(open) == 0 {
			return nil
		}
		provisionSince := seatProvisionSince(rows)
		valid := seatPendingSubscription(subs, provisionSince, now)
		if valid == nil {
			return nil
		}
		// 有待补行的每次处理都平移，包括补齐席位的最后一次。
		var shiftSince time.Time
		if provisionSince.IsZero() {
			shiftSince = seatReclaimSince(rows)
		}
		shifted, err := shiftSeatSubscription(ctx, tx, valid.id, shiftSince, now)
		if err != nil {
			return err
		}
		if shifted {
			res.ShiftedUserID = valid.userID
		}
		bound, err := seatScanIDs(ctx, tx, seatBoundAccountsSQL+` FOR SHARE OF ag`, groupID, service.PlatformAnthropic)
		if err != nil {
			return err
		}
		before, _ := splitSeatRows(rows)
		open, err := settleManualSeats(ctx, tx, rows, bound)
		if err != nil {
			return err
		}
		settled := len(before) - len(open)
		if len(open) > 0 && idleOK && group.status == service.StatusActive {
			if _, err := tx.ExecContext(ctx, `UPDATE seat_reclaims SET waiting_since = COALESCE(waiting_since,
					(SELECT MIN(o.paid_at) FROM payment_orders o WHERE o.subscription_group_id = $1
					  AND o.paid_at >= seat_reclaims.created_at AND o.status IN ('PAID', 'RECHARGING', 'COMPLETED')), $2)
				WHERE group_id = $1 AND status = 'open'`, groupID, now); err != nil {
				return err
			}
			var email string
			if err := tx.QueryRowContext(ctx, `SELECT email FROM users WHERE id = $1`, valid.userID).Scan(&email); err != nil {
				return err
			}
			note := service.SeatTierLabel(tier) + " / " + email
			for len(open) > 0 {
				originals := map[int64]bool{}
				for _, row := range open {
					originals[row.AccountID] = true
				}
				accountID, found, err := pickPoolAccount(ctx, tx, idleID, originals, now)
				if err != nil {
					return err
				}
				if !found {
					break
				}
				index := max(slices.IndexFunc(open, func(row service.SeatOpenRow) bool { return row.AccountID == accountID }), 0)
				if err := deleteSeatBinding(ctx, tx, accountID, idleID); err != nil {
					return err
				}
				if err := insertSeatBinding(ctx, tx, accountID, groupID); err != nil {
					return err
				}
				if _, err := tx.ExecContext(ctx, `UPDATE accounts SET notes = $2, updated_at = NOW() WHERE id = $1`, accountID, note); err != nil {
					return err
				}
				if _, err := tx.ExecContext(ctx, `UPDATE seat_reclaims SET status = 'allocated', allocated_account_id = $2, settled_at = NOW() WHERE id = $1`,
					open[index].ID, accountID); err != nil {
					return err
				}
				if err := enqueueSeatGroupsChanged(ctx, tx, accountID, []int64{idleID}, []int64{groupID}); err != nil {
					return err
				}
				open = slices.Delete(open, index, index+1)
				res.Allocated++
			}
		}
		if res.Allocated+settled > 0 {
			return writeSeatDescription(ctx, tx, groupID)
		}
		return nil
	})
	if err != nil {
		return service.SeatAllocateResult{}, err
	}
	return res, nil
}

// ---------- 自动开通 ----------

const seatGroupNameLimit = 100

var errSeatProvisionLeaseLost = errors.New("payment order changed during seat provisioning")

// findUsableSeat 与 resolveSubscriptionTargetGroup 同样的规则：该用户恰有 1 个此档位可用专属席位时返回它。
func findUsableSeat(ctx context.Context, q seatQueryer, userID, placeholderID int64, placeholderName string) (int64, error) {
	var found []int64
	err := seatScan(ctx, q, func(rows *sql.Rows) error {
		var id int64
		var name, status, subType string
		if err := rows.Scan(&id, &name, &status, &subType); err != nil {
			return err
		}
		if service.UsableSeatGroup(name, status, subType, placeholderName) {
			found = append(found, id)
		}
		return nil
	}, `SELECT g.id, g.name, g.status, COALESCE(g.subscription_type, '') FROM user_subscriptions s
		JOIN groups g ON g.id = s.group_id AND g.deleted_at IS NULL
		WHERE s.user_id = $1 AND s.deleted_at IS NULL AND g.id <> $2`, userID, placeholderID)
	if err != nil || len(found) != 1 {
		return 0, err
	}
	return found[0], nil
}

// pickSeatGroupName 返回要复用的分组 ID，或可用的新名称。
func pickSeatGroupName(ctx context.Context, q seatQueryer, userID int64, placeholderName, email string) (int64, string, error) {
	base := strings.TrimSpace(placeholderName) + ":" + email
	for n := 1; n <= 20; n++ {
		name := base
		if n > 1 {
			name = base + "#" + strconv.Itoa(n)
		}
		if len(name) > seatGroupNameLimit {
			return 0, "", errors.New("seat group name exceeds " + strconv.Itoa(seatGroupNameLimit) + " characters")
		}
		existing, err := querySeatGroups(ctx, q, `WHERE lower(name) = lower($1) AND deleted_at IS NULL ORDER BY (name = $1) DESC, id`, name)
		if err != nil {
			return 0, "", err
		}
		if len(existing) == 0 {
			return 0, name, nil
		}
		for _, g := range existing {
			if !g.isSeatShape() || !service.UsableSeatGroup(g.name, g.status, g.subType, placeholderName) {
				continue
			}
			var others bool
			if err := seatScan(ctx, q, func(rows *sql.Rows) error { return rows.Scan(&others) },
				`SELECT EXISTS (SELECT 1 FROM user_subscriptions WHERE group_id = $1 AND user_id <> $2)
				     OR EXISTS (SELECT 1 FROM api_keys WHERE group_id = $1 AND user_id <> $2 AND deleted_at IS NULL)`,
				g.id, userID); err != nil {
				return 0, "", err
			}
			if !others {
				return g.id, g.name, nil
			}
		}
	}
	return 0, "", errors.New("no free seat group name for " + base)
}

func (r *seatPoolRepository) ProvisionSeat(ctx context.Context, in service.SeatProvisionInput) (service.SeatProvisionResult, error) {
	return r.inProvisionTx(ctx, func(ctx context.Context, c *dbent.Client, res *service.SeatProvisionResult) error {
		return provisionSeatTx(ctx, c, in, res)
	})
}

// inProvisionTx 开通事务：fn 未给出分组时视为无需处理，不提交。
func (r *seatPoolRepository) inProvisionTx(ctx context.Context, fn func(context.Context, *dbent.Client, *service.SeatProvisionResult) error) (service.SeatProvisionResult, error) {
	var res service.SeatProvisionResult
	err := seatRetry(ctx, func() error {
		res = service.SeatProvisionResult{}
		tx, err := r.client.Tx(ctx)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback() }()
		txCtx := dbent.NewTxContext(ctx, tx)
		c := tx.Client()
		if _, err := c.ExecContext(txCtx, seatPoolLockTimeoutSQL); err != nil {
			return err
		}
		if err := fn(txCtx, c, &res); err != nil {
			return err
		}
		if res.GroupID == 0 {
			return nil
		}
		return tx.Commit()
	})
	if err != nil {
		return service.SeatProvisionResult{}, err
	}
	return res, nil
}

// lockSeatUser 串行化同一客户的开通。FOR NO KEY UPDATE 不挡其他事务的外键检查。
func lockSeatUser(ctx context.Context, q seatQueryer, userID int64) (string, error) {
	var email string
	if err := seatScan(ctx, q, func(rows *sql.Rows) error { return rows.Scan(&email) },
		`SELECT email FROM users WHERE id = $1 AND deleted_at IS NULL FOR NO KEY UPDATE`, userID); err != nil {
		return "", err
	}
	if email = strings.TrimSpace(email); email == "" {
		return "", errors.New("order user not found")
	}
	return email, nil
}

// seatGroupSlot 开通要用的专属分组，以及组内已有的席位记录与账号。
type seatGroupSlot struct {
	id      int64
	created bool
	rows    []seatRow
	bound   []int64
}

// openSeatGroup 复用或新建客户的专属分组并加锁。锁顺序：分组 → 订阅 → 记录 → 账号绑定。
func openSeatGroup(ctx context.Context, c *dbent.Client, userID int64, placeholderName, email string, group service.Group) (seatGroupSlot, error) {
	id, name, err := pickSeatGroupName(ctx, c, userID, placeholderName, email)
	if err != nil {
		return seatGroupSlot{}, err
	}
	slot := seatGroupSlot{id: id}
	if id > 0 {
		locked, err := querySeatGroups(ctx, c, `WHERE id = $1 FOR UPDATE`, id)
		if err != nil || len(locked) != 1 || !locked[0].isSeatShape() || locked[0].status != service.StatusActive {
			return seatGroupSlot{}, errors.Join(errors.New("seat group changed during provisioning"), err)
		}
	} else {
		group.Name = name
		if err := createGroupRecord(ctx, c, &group); err != nil {
			return seatGroupSlot{}, err
		}
		if err := enqueueSchedulerOutbox(ctx, c, service.SchedulerOutboxEventGroupChanged, nil, &group.ID, nil); err != nil {
			return seatGroupSlot{}, err
		}
		slot.id, slot.created = group.ID, true
	}
	if _, err := seatScanIDs(ctx, c, `SELECT id FROM user_subscriptions WHERE group_id = $1 ORDER BY id FOR UPDATE`, slot.id); err != nil {
		return seatGroupSlot{}, err
	}
	if err := seatScan(ctx, c, func(r *sql.Rows) error {
		var s seatRow
		if err := scanSeatRow(r, &s); err != nil {
			return err
		}
		slot.rows = append(slot.rows, s)
		return nil
	}, `SELECT `+seatRowColumns+` FROM seat_reclaims WHERE group_id = $1 AND status <> 'dry_run' ORDER BY id FOR UPDATE`, slot.id); err != nil {
		return seatGroupSlot{}, err
	}
	slot.bound, err = seatScanIDs(ctx, c, seatBoundAccountsSQL+` FOR SHARE OF ag`, slot.id, service.PlatformAnthropic)
	return slot, err
}

// moveSeatKeys 把客户绑在占位分组上的 Key 改到专属分组，返回改动的 Key。
func moveSeatKeys(ctx context.Context, q seatQueryer, userID int64, from []int64, to int64) ([]string, error) {
	var out []string
	err := seatScan(ctx, q, func(rows *sql.Rows) error {
		var key string
		if err := rows.Scan(&key); err != nil {
			return err
		}
		out = append(out, key)
		return nil
	}, `UPDATE api_keys SET group_id = $3, updated_at = NOW()
		WHERE user_id = $1 AND group_id = ANY($2) AND deleted_at IS NULL RETURNING key`, userID, pq.Array(from), to)
	return out, err
}

func auditSeatProvisioned(ctx context.Context, c *dbent.Client, orderID int64, detail map[string]any) error {
	raw, err := json.Marshal(detail)
	if err != nil {
		return err
	}
	_, err = c.PaymentAuditLog.Create().SetOrderID(strconv.FormatInt(orderID, 10)).SetAction("SEAT_PROVISIONED").
		SetDetail(string(raw)).SetOperator("system").Save(ctx)
	return err
}

// provisionSeatTx 锁顺序：用户 → 分组 → 订阅 → 记录 → 账号绑定 → Key。
func provisionSeatTx(ctx context.Context, c *dbent.Client, in service.SeatProvisionInput, res *service.SeatProvisionResult) error {
	email, err := lockSeatUser(ctx, c, in.UserID)
	if err != nil {
		return err
	}
	var assigned bool
	if err := seatScan(ctx, c, func(rows *sql.Rows) error { return rows.Scan(&assigned) },
		`SELECT EXISTS (SELECT 1 FROM payment_audit_logs WHERE order_id = $1
			AND action IN ('SUBSCRIPTION_ASSIGNED', 'SUBSCRIPTION_SUCCESS', 'SEAT_PROVISIONED'))`,
		strconv.FormatInt(in.OrderID, 10)); err != nil || assigned {
		return err
	}
	// 历史订单可能只在占位订阅备注里留下了发放痕迹，改开专属分组会重复发放。
	noted := false
	if err := seatScan(ctx, c, func(rows *sql.Rows) error {
		var notes string
		if err := rows.Scan(&notes); err != nil {
			return err
		}
		noted = noted || service.HasPaymentSubscriptionOrderNote(notes, in.OrderID)
		return nil
	}, `SELECT COALESCE(notes, '') FROM user_subscriptions WHERE user_id = $1 AND group_id = $2 AND deleted_at IS NULL`,
		in.UserID, in.PlaceholderGroupID); err != nil || noted {
		return err
	}

	placeholders, err := querySeatGroups(ctx, c, `WHERE id = $1 AND deleted_at IS NULL`, in.PlaceholderGroupID)
	if err != nil || len(placeholders) != 1 {
		return errors.Join(errors.New("placeholder group not found"), err)
	}
	placeholderName := placeholders[0].name

	groupID, err := findUsableSeat(ctx, c, in.UserID, in.PlaceholderGroupID, placeholderName)
	if err != nil {
		return err
	}
	reuseSeat := groupID > 0
	var slot seatGroupSlot
	if !reuseSeat {
		if slot, err = openSeatGroup(ctx, c, in.UserID, placeholderName, email, in.Group); err != nil {
			return err
		}
		groupID, res.Created = slot.id, slot.created
	}

	updated, err := c.ExecContext(ctx, `UPDATE payment_orders SET subscription_group_id = $2
		WHERE id = $1 AND subscription_group_id = $3 AND status = 'RECHARGING' AND updated_at = $4`,
		in.OrderID, groupID, in.PlaceholderGroupID, in.LeaseVersion)
	if err != nil {
		return err
	}
	if n, err := updated.RowsAffected(); err != nil || n != 1 {
		return errors.Join(errSeatProvisionLeaseLost, err)
	}
	if err := auditSeatProvisioned(ctx, c, in.OrderID, map[string]any{"groupID": groupID, "placeholderGroupID": in.PlaceholderGroupID,
		"created": res.Created, "existingSeat": reuseSeat}); err != nil {
		return err
	}
	if !reuseSeat {
		if err := insertProvisionRows(ctx, c, in, groupID, slot.rows, slot.bound); err != nil {
			return err
		}
	}
	if res.MovedKeys, err = moveSeatKeys(ctx, c, in.UserID, []int64{in.PlaceholderGroupID}, groupID); err != nil {
		return err
	}
	res.GroupID = groupID
	return nil
}

// insertProvisionRows 席位数扣除已有待补行与已在组内的账号。组内未记账的账号先结清旧待补行，
// 其余补一条 manual 记录，避免之后的补号处理把它们再当作新的手动绑定。
func insertProvisionRows(ctx context.Context, c *dbent.Client, in service.SeatProvisionInput, groupID int64, rows []seatRow, bound []int64) error {
	open, known := splitSeatRows(rows)
	settlements, remaining := service.PlanManualSettlements(open, bound, known)
	for _, s := range settlements {
		if _, err := c.ExecContext(ctx, `UPDATE seat_reclaims SET status = 'manual', allocated_account_id = $2, settled_at = $3 WHERE id = $1`,
			s.RowID, s.AccountID, in.Now); err != nil {
			return err
		}
		known[s.AccountID] = true
	}
	for _, id := range bound {
		if known[id] {
			continue
		}
		if _, err := c.ExecContext(ctx, `INSERT INTO seat_reclaims (group_id, kind, tier, status, allocated_account_id, settled_at, created_at)
			VALUES ($1, 'provision', $2, 'manual', $3, $4, $4)`, groupID, in.Tier, id, in.Now); err != nil {
			return err
		}
	}
	for range max(in.Seats-len(bound)-len(remaining), 0) {
		if _, err := c.ExecContext(ctx, `INSERT INTO seat_reclaims (group_id, kind, tier, status, waiting_since, created_at)
			VALUES ($1, 'provision', $2, 'open', $3, $4)`, groupID, in.Tier, in.PaidAt, in.Now); err != nil {
			return err
		}
	}
	return nil
}

// RetirePlaceholder 锁顺序与 provisionSeatTx 一致：用户 → 订阅 → Key。
func (r *seatPoolRepository) RetirePlaceholder(ctx context.Context, userID, seatGroupID int64, createdBefore *time.Time) (service.PlaceholderRetirement, error) {
	var res service.PlaceholderRetirement
	err := r.inTx(ctx, func(tx *sql.Tx) error {
		res = service.PlaceholderRetirement{RevokedSubscriptionIDs: []int64{}} // 重试时重新统计
		return retirePlaceholderTx(ctx, tx, userID, seatGroupID, createdBefore, &res)
	})
	if err != nil {
		return service.PlaceholderRetirement{}, err
	}
	return res, nil
}

func retirePlaceholderTx(ctx context.Context, tx *sql.Tx, userID, seatGroupID int64, createdBefore *time.Time, res *service.PlaceholderRetirement) error {
	if _, err := seatScanIDs(ctx, tx, `SELECT id FROM users WHERE id = $1 AND deleted_at IS NULL FOR NO KEY UPDATE`, userID); err != nil {
		return err
	}
	seats, err := querySeatGroups(ctx, tx, `WHERE id = $1 AND deleted_at IS NULL`, seatGroupID)
	if err != nil || len(seats) != 1 {
		return err
	}
	name, ok := service.PlaceholderNameOfSeatGroup(seats[0].name)
	if !ok || !service.UsableSeatGroup(seats[0].name, seats[0].status, seats[0].subType, name) {
		return nil
	}
	active, err := seatScanIDs(ctx, tx, `SELECT id FROM user_subscriptions WHERE user_id = $1 AND group_id = $2
		AND deleted_at IS NULL AND status = 'active' AND expires_at > NOW()`, userID, seatGroupID)
	if err != nil || len(active) == 0 {
		return err
	}
	// 绑有账号的同名分组能正常使用，不是占位分组。
	groups, err := seatScanIDs(ctx, tx, `SELECT g.id FROM groups g WHERE btrim(g.name) = $1 AND g.deleted_at IS NULL
		AND g.subscription_type = 'subscription' AND g.id <> $2
		AND NOT EXISTS (SELECT 1 FROM account_groups ag WHERE ag.group_id = g.id) ORDER BY g.id`, name, seatGroupID)
	if err != nil || len(groups) == 0 {
		return err
	}
	res.GroupName, res.GroupIDs = name, groups

	type row struct {
		id      int64
		notes   string
		created time.Time
	}
	var subs []row
	if err := seatScan(ctx, tx, func(rows *sql.Rows) error {
		var s row
		if err := rows.Scan(&s.id, &s.notes, &s.created); err != nil {
			return err
		}
		subs = append(subs, s)
		return nil
	}, `SELECT id, COALESCE(notes, ''), created_at FROM user_subscriptions
		WHERE user_id = $1 AND group_id = ANY($2) AND deleted_at IS NULL ORDER BY id FOR UPDATE`, userID, pq.Array(groups)); err != nil {
		return err
	}
	for _, s := range subs {
		if createdBefore != nil && !s.created.Before(*createdBefore) {
			continue
		}
		if service.PaymentOrderNoteCount(s.notes) > 1 {
			res.HoldReason = service.PlaceholderHoldMultipleOrders
			continue
		}
		if _, err := tx.ExecContext(ctx, `UPDATE user_subscriptions SET deleted_at = NOW(), updated_at = NOW(),
			notes = btrim(COALESCE(notes, '') || E'\n' || $2, E'\n') WHERE id = $1`,
			s.id, "auto revoked: replaced by seat group "+strconv.FormatInt(seatGroupID, 10)); err != nil {
			return err
		}
		res.RevokedSubscriptionIDs = append(res.RevokedSubscriptionIDs, s.id)
	}
	// 占位分组没有账号，绑在上面的 Key 本来就不可用，一律改到专属分组。
	if res.MovedKeys, err = moveSeatKeys(ctx, tx, userID, groups, seatGroupID); err != nil {
		return err
	}
	res.MovedKeyCount = len(res.MovedKeys)
	return nil
}

func (r *seatPoolRepository) ProvisioningGroups(ctx context.Context, groupIDs []int64) (map[int64]bool, error) {
	// 续费待补须已有生效订阅；仅到期被回收、尚未续费的不算准备中。
	ids, err := seatScanIDs(ctx, r.db, `SELECT DISTINCT r.group_id FROM seat_reclaims r
		WHERE r.status = 'open' AND r.group_id = ANY($1) AND (r.kind = 'provision' OR EXISTS (
			SELECT 1 FROM user_subscriptions s WHERE s.group_id = r.group_id AND s.deleted_at IS NULL
			  AND s.status = 'active' AND s.expires_at > NOW()))`, pq.Array(groupIDs))
	if err != nil {
		return nil, err
	}
	out := make(map[int64]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

// ---------- 占位订阅补开通 ----------

// paidPlaceholderOrderStatuses 付款仍有效的订单状态；履约中的订单不算，由付款流程自己开通。
var paidPlaceholderOrderStatuses = []string{
	service.OrderStatusCompleted, service.OrderStatusRefundRequested, service.OrderStatusRefunding,
	service.OrderStatusRefundPending, service.OrderStatusRefundFailed, service.OrderStatusPartiallyRefunded,
}

// queryPaidPlaceholders 已付款、仍停在占位分组上且未到期的订阅；subscriptionID 为 0 表示全部。
func queryPaidPlaceholders(ctx context.Context, q seatQueryer, now time.Time, subscriptionID int64) ([]service.SeatPlaceholder, error) {
	type candidate struct {
		service.SeatPlaceholder
		orderIDs []int64
	}
	var candidates []candidate
	if err := seatScan(ctx, q, func(rows *sql.Rows) error {
		var (
			c     candidate
			notes string
		)
		if err := rows.Scan(&c.SubscriptionID, &c.UserID, &c.UserEmail, &c.GroupID, &c.GroupName, &c.RateMultiplier, &notes); err != nil {
			return err
		}
		c.orderIDs = service.PaymentOrderNoteIDs(notes)
		if _, _, ok := service.SeatPlanOfPlaceholder(c.GroupName); ok && len(c.orderIDs) > 0 {
			candidates = append(candidates, c)
		}
		return nil
	}, `SELECT s.id, s.user_id, u.email, g.id, btrim(g.name), g.rate_multiplier, COALESCE(s.notes, '')
		FROM user_subscriptions s
		JOIN users u ON u.id = s.user_id AND u.deleted_at IS NULL AND u.status = 'active'
		JOIN groups g ON g.id = s.group_id AND g.deleted_at IS NULL AND g.platform = $2 AND g.subscription_type = 'subscription'
		WHERE s.deleted_at IS NULL AND s.status = 'active' AND s.expires_at > $1 AND ($3::bigint = 0 OR s.id = $3)
		  AND NOT EXISTS (SELECT 1 FROM account_groups ag WHERE ag.group_id = g.id)
		ORDER BY s.id`, now, service.PlatformAnthropic, subscriptionID); err != nil {
		return nil, err
	}
	var out []service.SeatPlaceholder
	for _, c := range candidates {
		p := c.SeatPlaceholder
		completed := true
		if err := seatScan(ctx, q, func(rows *sql.Rows) error {
			var status string
			if err := rows.Scan(&p.OrderID, &p.PaidAt, &status); err != nil {
				return err
			}
			completed = completed && status == service.OrderStatusCompleted
			return nil
		}, `SELECT id, paid_at, status FROM payment_orders WHERE id = ANY($1) AND user_id = $2 AND subscription_group_id = $3
			AND paid_at IS NOT NULL AND status = ANY($4) ORDER BY id`,
			pq.Array(c.orderIDs), p.UserID, p.GroupID, pq.Array(paidPlaceholderOrderStatuses)); err != nil {
			return nil, err
		}
		if p.OrderID == 0 {
			continue
		}
		hasSeat, err := holdsSeat(ctx, q, p.UserID, p.GroupName, now)
		if err != nil {
			return nil, err
		}
		switch {
		case len(c.orderIDs) > 1:
			p.Review = service.SeatReviewMultipleOrders
		case !completed:
			p.Review = service.SeatReviewOrderStatus
		case hasSeat:
			p.Review = service.SeatReviewExistingSeat
		}
		out = append(out, p)
	}
	return out, nil
}

// holdsSeat 客户是否已有专属席位：同套餐的不论是否到期，其他套餐的只看有效期内的。
func holdsSeat(ctx context.Context, q seatQueryer, userID int64, plan string, now time.Time) (bool, error) {
	found := false
	err := seatScan(ctx, q, func(rows *sql.Rows) error {
		var (
			name   string
			active bool
		)
		if err := rows.Scan(&name, &active); err != nil {
			return err
		}
		seatPlan, ok := service.PlaceholderNameOfSeatGroup(name)
		found = found || (ok && (active || seatPlan == plan))
		return nil
	}, `SELECT g.name, s.status = 'active' AND s.expires_at > $2 FROM user_subscriptions s
		JOIN groups g ON g.id = s.group_id AND g.deleted_at IS NULL
		WHERE s.user_id = $1 AND s.deleted_at IS NULL`, userID, now)
	return found, err
}

func (r *seatPoolRepository) ListPaidPlaceholders(ctx context.Context, now time.Time) ([]service.SeatPlaceholder, error) {
	return queryPaidPlaceholders(ctx, r.db, now, 0)
}

func (r *seatPoolRepository) ProvisionPlaceholder(ctx context.Context, in service.SeatPlaceholderInput) (service.SeatProvisionResult, error) {
	return r.inProvisionTx(ctx, func(ctx context.Context, c *dbent.Client, res *service.SeatProvisionResult) error {
		return provisionPlaceholderTx(ctx, c, in, res)
	})
}

// provisionPlaceholderTx 沿用原订阅（ID、备注、付款记录不变），只换到专属分组。锁顺序同 provisionSeatTx。
func provisionPlaceholderTx(ctx context.Context, c *dbent.Client, in service.SeatPlaceholderInput, res *service.SeatProvisionResult) error {
	email, err := lockSeatUser(ctx, c, in.UserID)
	if err != nil {
		return err
	}
	if _, err := seatScanIDs(ctx, c, `SELECT id FROM user_subscriptions WHERE id = $1 FOR UPDATE`, in.SubscriptionID); err != nil {
		return err
	}
	// 加锁后重新核对：可能已被并发处理、退款或撤销。
	current, err := queryPaidPlaceholders(ctx, c, in.Now, in.SubscriptionID)
	if err != nil || len(current) != 1 || current[0].Review != "" || current[0].UserID != in.UserID {
		return err
	}
	p := current[0]
	tier, seats, _ := service.SeatPlanOfPlaceholder(p.GroupName)
	slot, err := openSeatGroup(ctx, c, in.UserID, p.GroupName, email, in.Group)
	if err != nil {
		return err
	}
	// 退款按订单分组查找订阅，两者须一起改；期间订单状态变化则整个放弃。
	updated, err := c.ExecContext(ctx, `UPDATE payment_orders SET subscription_group_id = $2
		WHERE id = $1 AND subscription_group_id = $3 AND status = $4`, p.OrderID, slot.id, p.GroupID, service.OrderStatusCompleted)
	if err != nil {
		return err
	}
	if n, err := updated.RowsAffected(); err != nil || n != 1 {
		return errors.Join(errSeatProvisionLeaseLost, err)
	}
	if err := auditSeatProvisioned(ctx, c, p.OrderID, map[string]any{"groupID": slot.id, "placeholderGroupID": p.GroupID,
		"created": slot.created, "subscriptionID": p.SubscriptionID, "source": "pool_entry"}); err != nil {
		return err
	}
	if _, err := c.ExecContext(ctx, `UPDATE user_subscriptions SET group_id = $2 WHERE id = $1`, p.SubscriptionID, slot.id); err != nil {
		return err
	}
	// 在占位分组上等待的时间不算使用，从现在起计时；之后继续等号由补号处理顺延。
	if _, err := shiftSeatSubscription(ctx, c, p.SubscriptionID, time.Time{}, in.Now); err != nil {
		return err
	}
	if err := insertProvisionRows(ctx, c, service.SeatProvisionInput{Tier: tier, Seats: seats, PaidAt: p.PaidAt, Now: in.Now},
		slot.id, slot.rows, slot.bound); err != nil {
		return err
	}
	if res.MovedKeys, err = moveSeatKeys(ctx, c, in.UserID, []int64{p.GroupID}, slot.id); err != nil {
		return err
	}
	res.GroupID, res.Created = slot.id, slot.created
	return nil
}

func (r *seatPoolRepository) HasIdleGroup(ctx context.Context, groupIDs []int64) (bool, error) {
	names := make([]string, 0, len(service.SeatTiers))
	for _, tier := range service.SeatTiers {
		names = append(names, service.IdleGroupName(tier))
	}
	var ok bool
	err := r.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM groups WHERE id = ANY($1) AND name = ANY($2) AND deleted_at IS NULL)`,
		pq.Array(groupIDs), pq.Array(names)).Scan(&ok)
	return ok, err
}

// ---------- 手动移入 ----------

func (r *seatPoolRepository) MoveToPool(ctx context.Context, accountID int64, tier string) (int64, error) {
	var idleID int64
	err := r.inTx(ctx, func(tx *sql.Tx) error {
		unavailable := infraerrors.BadRequest("SEAT_POOL_UNAVAILABLE", "idle pool group "+service.IdleGroupName(tier)+" is unavailable")
		idle, problem, err := findIdleGroup(ctx, tx, tier)
		if err != nil {
			return err
		}
		if problem != "" {
			return unavailable
		}
		locked, err := querySeatGroups(ctx, tx, `WHERE id = $1 FOR SHARE`, idle.id)
		if err != nil {
			return err
		}
		if len(locked) != 1 || !locked[0].isValidIdle(service.IdleGroupName(tier)) {
			return unavailable
		}
		idleID = idle.id
		var platform string
		err = tx.QueryRowContext(ctx, `SELECT platform FROM accounts WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`, accountID).Scan(&platform)
		if errors.Is(err, sql.ErrNoRows) {
			return service.ErrAccountNotFound
		}
		if err != nil {
			return err
		}
		if platform != service.PlatformAnthropic {
			return infraerrors.BadRequest("SEAT_POOL_PLATFORM", "only anthropic accounts can join the seat pool")
		}
		bindings, err := lockAccountBindings(ctx, tx, []int64{accountID})
		if err != nil {
			return err
		}
		if len(bindings[accountID]) > 0 {
			return infraerrors.Conflict("SEAT_POOL_ACCOUNT_GROUPED", "account already belongs to a group")
		}
		if err := insertSeatBinding(ctx, tx, accountID, idleID); err != nil {
			return err
		}
		return enqueueSeatGroupsChanged(ctx, tx, accountID, nil, []int64{idleID})
	})
	if err != nil {
		return 0, err
	}
	return idleID, nil
}

// ---------- 页面 ----------

// loadIdle 读取两个档位的空闲池概况与全部闲置账号。
func (r *seatPoolRepository) loadIdle(ctx context.Context, now time.Time) ([]service.SeatPoolTier, []service.SeatIdleAccount, error) {
	tiers := []service.SeatPoolTier{}
	idle := []service.SeatIdleAccount{}
	add := func(a *seatAccount, tier, state, reason string) {
		idle = append(idle, service.SeatIdleAccount{
			ID: a.account.ID, Name: a.account.Name, Tier: tier, State: state, Notes: *a.account.Notes, Reason: reason,
			Usage7dPercent: service.SeatUsage7dPercent(a.account.Extra, now),
			EnteredAt:      seatTimePtr(a.enteredAt),
		})
	}
	for _, tier := range service.SeatTiers {
		item := service.SeatPoolTier{Tier: tier, GroupName: service.IdleGroupName(tier)}
		group, problem, err := findIdleGroup(ctx, r.db, tier)
		if err != nil {
			return nil, nil, err
		}
		item.Problem = problem
		if group != nil {
			id := group.id
			item.GroupID = &id
			accounts, err := queryPoolAccounts(ctx, r.db, id)
			if err != nil {
				return nil, nil, err
			}
			for i := range accounts {
				a := &accounts[i]
				reason := service.SeatAccountUnavailableReason(&a.account, a.hasProxy, a.groupCount, now)
				if reason == "" && problem != "" {
					reason = service.SeatReasonUnschedulable
				}
				state := service.SeatIdleStateUnavailable
				item.Total++
				if reason == "" {
					state = service.SeatIdleStateAvailable
					item.Available++
				}
				add(a, tier, state, reason)
			}
		}
		tiers = append(tiers, item)
	}

	ungrouped, err := querySeatAccounts(ctx, r.db, "NULL::timestamptz",
		`accounts a WHERE a.deleted_at IS NULL AND a.platform = $1
		 AND NOT EXISTS (SELECT 1 FROM account_groups ag WHERE ag.account_id = a.id) ORDER BY a.id`, service.PlatformAnthropic)
	if err != nil {
		return nil, nil, err
	}
	for i := range ungrouped {
		a := &ungrouped[i]
		add(a, "", service.SeatIdleStateUngrouped, service.SeatAccountUnavailableReason(&a.account, a.hasProxy, a.groupCount, now))
	}
	return tiers, idle, nil
}

func (r *seatPoolRepository) ListIdleAccounts(ctx context.Context, now time.Time) ([]service.SeatIdleAccount, error) {
	_, idle, err := r.loadIdle(ctx, now)
	return idle, err
}

// overviewSummary 账号按「使用中 / 闲置」归类，每个账号只计一次。
func (r *seatPoolRepository) overviewSummary(ctx context.Context, now time.Time, tiers []service.SeatPoolTier, idle []service.SeatIdleAccount) (service.SeatPoolSummary, error) {
	var out service.SeatPoolSummary
	seen := map[int64]bool{}
	for i := range idle {
		if seen[idle[i].ID] {
			continue
		}
		seen[idle[i].ID] = true
		switch idle[i].State {
		case service.SeatIdleStateAvailable:
			out.Available++
		case service.SeatIdleStateUnavailable:
			out.Unavailable++
		default:
			out.Ungrouped++
		}
	}
	idleIDs := []int64{}
	for _, t := range tiers {
		if t.GroupID != nil {
			idleIDs = append(idleIDs, *t.GroupID)
		}
	}
	candidates, err := r.ListReclaimCandidates(ctx, now)
	if err != nil {
		return out, err
	}
	expiredIDs := []int64{}
	for _, g := range candidates {
		if _, ok := service.SeatTierOfGroupName(g.Name); ok {
			expiredIDs = append(expiredIDs, g.ID)
		}
	}
	err = r.db.QueryRowContext(ctx, `SELECT COUNT(*), COUNT(*) FILTER (WHERE EXISTS (
				SELECT 1 FROM account_groups ag WHERE ag.account_id = a.id AND ag.group_id = ANY($3)))
		FROM accounts a WHERE a.deleted_at IS NULL AND a.platform = $1
		  AND EXISTS (SELECT 1 FROM account_groups ag WHERE ag.account_id = a.id)
		  AND NOT EXISTS (SELECT 1 FROM account_groups ag WHERE ag.account_id = a.id AND ag.group_id = ANY($2))`,
		service.PlatformAnthropic, pq.Array(idleIDs), pq.Array(expiredIDs)).Scan(&out.InUse, &out.Expired)
	out.Total = out.InUse + out.Available + out.Unavailable + out.Ungrouped
	return out, err
}

func (r *seatPoolRepository) Overview(ctx context.Context, now time.Time) (*service.SeatPoolOverview, error) {
	tiers, idle, err := r.loadIdle(ctx, now)
	if err != nil {
		return nil, err
	}
	out := &service.SeatPoolOverview{
		Tiers:   tiers,
		Pending: []service.SeatPending{},
		Records: []service.SeatRecord{},
	}
	if out.Summary, err = r.overviewSummary(ctx, now, tiers, idle); err != nil {
		return nil, err
	}

	if err := r.overviewPending(ctx, now, out); err != nil {
		return nil, err
	}

	err = seatScan(ctx, r.db, func(rows *sql.Rows) error {
		var (
			rec                service.SeatRecord
			account, allocated sql.NullInt64
			settled, expires   sql.NullTime
		)
		if err := rows.Scan(&rec.ID, &rec.GroupID, &rec.GroupName, &rec.Tier, &rec.Status, &account, &rec.AccountName,
			&allocated, &rec.AllocatedAccountName, &expires, &settled, &rec.CreatedAt, &rec.Kind); err != nil {
			return err
		}
		if allocated.Valid {
			rec.AllocatedAccountID = &allocated.Int64
		}
		if account.Valid {
			rec.AccountID = &account.Int64
		}
		rec.SettledAt = seatTimePtr(settled)
		rec.SubscriptionExpiresAt = seatTimePtr(expires)
		out.Records = append(out.Records, rec)
		return nil
	}, `SELECT r.id, r.group_id, COALESCE(g.name, ''), r.tier, r.status, r.account_id, COALESCE(a.name, ''),
			r.allocated_account_id, COALESCE(b.name, ''), r.subscription_expires_at, r.settled_at, r.created_at, r.kind
		FROM seat_reclaims r
		LEFT JOIN groups g ON g.id = r.group_id
		LEFT JOIN accounts a ON a.id = r.account_id
		LEFT JOIN accounts b ON b.id = r.allocated_account_id
		ORDER BY r.created_at DESC, r.id DESC LIMIT $1`, seatPoolRecordLimit)
	if err != nil {
		return nil, err
	}
	return out, nil
}

// overviewPending 缺口 = 待补行数 - 已手动绑回但尚未结清的账号数。
func (r *seatPoolRepository) overviewPending(ctx context.Context, now time.Time, out *service.SeatPoolOverview) error {
	pending, err := queryPendingSeatGroups(ctx, r.db, now)
	if err != nil {
		return err
	}
	for _, p := range pending {
		var rows []seatRow
		var tier string
		if err := seatScan(ctx, r.db, func(res *sql.Rows) error {
			var s seatRow
			if err := scanSeatRow(res, &s, &tier); err != nil {
				return err
			}
			rows = append(rows, s)
			return nil
		}, `SELECT `+seatRowColumns+`, tier
			FROM seat_reclaims WHERE group_id = $1 AND status <> 'dry_run' ORDER BY id`, p.GroupID); err != nil {
			return err
		}
		bound, err := seatScanIDs(ctx, r.db, seatBoundAccountsSQL, p.GroupID, service.PlatformAnthropic)
		if err != nil {
			return err
		}
		open, known := splitSeatRows(rows)
		_, remaining := service.PlanManualSettlements(open, bound, known)
		if len(remaining) == 0 {
			continue
		}
		p.Missing = len(remaining)
		p.Tier = tier
		if t, ok := service.SeatTierOfGroupName(p.GroupName); ok {
			p.Tier = t
		}
		out.Pending = append(out.Pending, p)
	}
	return nil
}
