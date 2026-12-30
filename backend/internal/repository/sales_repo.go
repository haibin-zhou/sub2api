package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

type salesRepository struct {
	client *dbent.Client
}

// NewSalesRepository 创建销售归属与注册审核仓储。
func NewSalesRepository(client *dbent.Client) service.SalesRepository {
	return &salesRepository{client: client}
}

// salesFrom 用户及其当前归属：有归属行取归属行，否则邀请人是分销商时取邀请人。
const (
	salesFrom = ` FROM users u
LEFT JOIN customer_owners co ON co.user_id = u.id
LEFT JOIN user_affiliates ua ON ua.user_id = u.id
LEFT JOIN distributors fb ON fb.id = ua.inviter_id
LEFT JOIN registration_reviews rr ON rr.user_id = u.id`
	salesOwnerExpr = `(CASE WHEN co.user_id IS NOT NULL THEN co.owner_id ELSE fb.id END)`
)

func (r *salesRepository) WithTx(ctx context.Context, fn func(ctx context.Context) error) error {
	if dbent.TxFromContext(ctx) != nil {
		return fn(ctx)
	}
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return fmt.Errorf("begin sales transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(dbent.NewTxContext(ctx, tx)); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *salesRepository) query(ctx context.Context, scan func(*sql.Rows) error, query string, args ...any) error {
	rows, err := clientFromContext(ctx, r.client).QueryContext(ctx, query, args...)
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

func (r *salesRepository) exec(ctx context.Context, query string, args ...any) (int64, error) {
	res, err := clientFromContext(ctx, r.client).ExecContext(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (r *salesRepository) Agents(ctx context.Context, lock bool) ([]service.SalesAgent, error) {
	q := `SELECT d.id, d.parent_id, d.status, d.display_name, u.email, u.deleted_at IS NOT NULL
FROM distributors d JOIN users u ON u.id = d.id ORDER BY d.id`
	if lock {
		q += ` FOR SHARE OF d`
	}
	var out []service.SalesAgent
	err := r.query(ctx, func(rows *sql.Rows) error {
		var a service.SalesAgent
		if err := rows.Scan(&a.ID, &a.ParentID, &a.Status, &a.DisplayName, &a.Email, &a.Deleted); err != nil {
			return err
		}
		out = append(out, a)
		return nil
	}, q)
	return out, err
}

func (r *salesRepository) GetUser(ctx context.Context, userID int64, lock bool) (*service.SalesUser, error) {
	q := `SELECT id, email, status, role, created_at FROM users WHERE id = $1 AND deleted_at IS NULL`
	if lock {
		// NO KEY UPDATE 不阻塞归属表外键的 KEY SHARE，避免与改归属事务死锁。
		q += ` FOR NO KEY UPDATE`
	}
	var out *service.SalesUser
	err := r.query(ctx, func(rows *sql.Rows) error {
		out = &service.SalesUser{}
		return rows.Scan(&out.ID, &out.Email, &out.Status, &out.Role, &out.CreatedAt)
	}, q, userID)
	return out, err
}

func (r *salesRepository) UserEmails(ctx context.Context, ids []int64) (map[int64]string, error) {
	out := map[int64]string{}
	if len(ids) == 0 {
		return out, nil
	}
	err := r.query(ctx, func(rows *sql.Rows) error {
		var id int64
		var email string
		if err := rows.Scan(&id, &email); err != nil {
			return err
		}
		out[id] = email
		return nil
	}, `SELECT id, email FROM users WHERE id = ANY($1)`, pq.Array(ids))
	return out, err
}

func (r *salesRepository) optionalID(ctx context.Context, query string, args ...any) (*int64, error) {
	var out *int64
	err := r.query(ctx, func(rows *sql.Rows) error { return rows.Scan(&out) }, query, args...)
	return out, err
}

func (r *salesRepository) Inviter(ctx context.Context, userID int64) (*int64, error) {
	return r.optionalID(ctx, `SELECT inviter_id FROM user_affiliates WHERE user_id = $1`, userID)
}

func (r *salesRepository) OwnerAt(ctx context.Context, userID int64, t time.Time) (*int64, error) {
	return r.optionalID(ctx, `
SELECT CASE WHEN EXISTS (SELECT 1 FROM customer_owner_changes WHERE user_id = $1)
  THEN (SELECT to_owner_id FROM customer_owner_changes WHERE user_id = $1 AND effective_at <= $2
        ORDER BY effective_at DESC, id DESC LIMIT 1)
  ELSE (SELECT d.id FROM user_affiliates ua JOIN distributors d ON d.id = ua.inviter_id WHERE ua.user_id = $1)
END`, userID, t)
}

func (r *salesRepository) CurrentOwners(ctx context.Context, userIDs []int64) (map[int64]int64, error) {
	out := map[int64]int64{}
	if len(userIDs) == 0 {
		return out, nil
	}
	err := r.query(ctx, func(rows *sql.Rows) error {
		var id int64
		var owner *int64
		if err := rows.Scan(&id, &owner); err != nil {
			return err
		}
		if owner != nil {
			out[id] = *owner
		}
		return nil
	}, `SELECT u.id, `+salesOwnerExpr+salesFrom+` WHERE u.id = ANY($1) AND u.deleted_at IS NULL`, pq.Array(userIDs))
	return out, err
}

func (r *salesRepository) InsertOwner(ctx context.Context, userID int64, ownerID *int64) (bool, error) {
	n, err := r.exec(ctx, `INSERT INTO customer_owners (user_id, owner_id) VALUES ($1, $2) ON CONFLICT (user_id) DO NOTHING`,
		userID, ownerID)
	return n > 0, err
}

func (r *salesRepository) LockOwner(ctx context.Context, userID int64) (*int64, error) {
	return r.optionalID(ctx, `SELECT owner_id FROM customer_owners WHERE user_id = $1 FOR UPDATE`, userID)
}

func (r *salesRepository) SetOwner(ctx context.Context, userID int64, ownerID, actorID *int64) error {
	_, err := r.exec(ctx, `UPDATE customer_owners SET owner_id = $2, updated_by = $3, updated_at = NOW() WHERE user_id = $1`,
		userID, ownerID, actorID)
	return err
}

func (r *salesRepository) HasOwnerChanges(ctx context.Context, userID int64) (bool, error) {
	var has bool
	err := r.query(ctx, func(rows *sql.Rows) error { return rows.Scan(&has) },
		`SELECT EXISTS (SELECT 1 FROM customer_owner_changes WHERE user_id = $1)`, userID)
	return has, err
}

func (r *salesRepository) AddOwnerChange(ctx context.Context, c service.OwnerChange) error {
	// 生效时间用 clock_timestamp()：拿到行锁的先后即生效先后，不受事务开始时间影响。
	effective := `clock_timestamp()`
	if c.AtCreation {
		effective = `(SELECT created_at FROM users WHERE id = $1)`
	}
	_, err := r.exec(ctx, `INSERT INTO customer_owner_changes (user_id, from_owner_id, to_owner_id, source, actor_id, reason, effective_at)
VALUES ($1, $2, $3, $4, $5, $6, `+effective+`)`, c.UserID, c.FromOwnerID, c.ToOwnerID, c.Source, c.ActorID, c.Reason)
	return err
}

func (r *salesRepository) ListOwnerChanges(ctx context.Context, userID int64) ([]service.OwnerChange, error) {
	out := []service.OwnerChange{}
	err := r.query(ctx, func(rows *sql.Rows) error {
		c := service.OwnerChange{UserID: userID}
		if err := rows.Scan(&c.ID, &c.FromOwnerID, &c.ToOwnerID, &c.Source, &c.ActorID, &c.Reason, &c.EffectiveAt); err != nil {
			return err
		}
		out = append(out, c)
		return nil
	}, `SELECT id, from_owner_id, to_owner_id, source, actor_id, reason, effective_at
FROM customer_owner_changes WHERE user_id = $1 ORDER BY effective_at DESC, id DESC`, userID)
	return out, err
}

func (r *salesRepository) ListReviews(ctx context.Context, f service.SalesListFilter) ([]service.SalesRow, int, error) {
	where := []string{`u.role = 'user'`}
	order := `COALESCE(rr.submitted_at, u.created_at) DESC, u.id DESC`
	switch f.Status {
	case service.ReviewStatusPending:
		where = append(where, `u.status = 'pending_review' AND COALESCE(rr.status, 'pending') <> 'rejected'`)
		order = `COALESCE(rr.submitted_at, u.created_at), u.id`
	case service.ReviewStatusRejected:
		where = append(where, `u.status = 'pending_review' AND rr.status = 'rejected'`)
	case service.ReviewStatusApproved:
		where = append(where, `u.status <> 'pending_review' AND rr.status IS NOT NULL`)
	}
	return r.list(ctx, f, where, order)
}

func (r *salesRepository) ListCustomers(ctx context.Context, f service.SalesListFilter) ([]service.SalesRow, int, error) {
	where := []string{`u.role = 'user'`}
	if f.Unassigned {
		where = append(where, `NOT EXISTS (SELECT 1 FROM distributors self WHERE self.id = u.id)`)
	}
	return r.list(ctx, f, where, `u.id DESC`)
}

func (r *salesRepository) list(ctx context.Context, f service.SalesListFilter, where []string, order string) ([]service.SalesRow, int, error) {
	var args []any
	arg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}
	where = append(where, `u.deleted_at IS NULL`)
	if f.UserID > 0 {
		where = append(where, `u.id = `+arg(f.UserID))
	}
	if f.OwnerIDs != nil {
		where = append(where, salesOwnerExpr+` = ANY(`+arg(pq.Array(f.OwnerIDs))+`)`)
	}
	if f.Unassigned {
		where = append(where, salesOwnerExpr+` IS NULL`)
	}
	if f.Keyword != "" {
		like := arg("%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(f.Keyword) + "%")
		cond := `(u.email ILIKE ` + like + ` OR rr.wechat ILIKE ` + like + `)`
		if f.FuzzyOwnerID != nil {
			cond = `((` + salesOwnerExpr + ` = ` + arg(*f.FuzzyOwnerID) + ` AND ` + cond + `) OR LOWER(u.email) = LOWER(` + arg(f.Keyword) + `))`
		}
		where = append(where, cond)
	}
	cond := ` WHERE ` + strings.Join(where, " AND ")
	var total int
	if err := r.query(ctx, func(rows *sql.Rows) error { return rows.Scan(&total) },
		`SELECT COUNT(*)`+salesFrom+cond, args...); err != nil {
		return nil, 0, err
	}
	limit := ""
	if f.PageSize > 0 {
		page := max(f.Page, 1)
		limit = ` LIMIT ` + arg(f.PageSize) + ` OFFSET ` + arg((page-1)*f.PageSize)
	}
	out := []service.SalesRow{}
	err := r.query(ctx, func(rows *sql.Rows) error {
		var v service.SalesRow
		if err := rows.Scan(&v.UserID, &v.Email, &v.Status, &v.RegisteredAt, &v.OwnerID, &v.InviterID, &v.InviterEmail,
			&v.ReviewStatus, &v.Wechat, &v.InviteCode, &v.AutoApproved, &v.SubmittedAt, &v.ReviewedAt, &v.ReviewedBy,
			&v.RejectReason, &v.PaidOrders, &v.PaidTotal, &v.LastPaidAt); err != nil {
			return err
		}
		out = append(out, v)
		return nil
	}, `SELECT u.id, u.email, u.status, u.created_at, `+salesOwnerExpr+`, ua.inviter_id, COALESCE(iv.email, ''),
  COALESCE(rr.status, ''), COALESCE(rr.wechat, ''), COALESCE(rr.invite_code, ''), COALESCE(rr.auto_approved, FALSE),
  rr.submitted_at, rr.reviewed_at, rr.reviewed_by, COALESCE(rr.reject_reason, ''), po.n, po.total, po.last_at`+
		salesFrom+`
LEFT JOIN users iv ON iv.id = ua.inviter_id
LEFT JOIN LATERAL (
  SELECT COUNT(*) AS n, COALESCE(SUM(pay_amount - refund_amount), 0)::double precision AS total, MAX(paid_at) AS last_at
  FROM payment_orders WHERE user_id = u.id AND order_type = 'subscription' AND paid_at IS NOT NULL
) po ON TRUE`+cond+` ORDER BY `+order+limit, args...)
	return out, total, err
}

func (r *salesRepository) Subscriptions(ctx context.Context, userIDs []int64) (map[int64][]service.SalesSubscription, error) {
	out := map[int64][]service.SalesSubscription{}
	if len(userIDs) == 0 {
		return out, nil
	}
	err := r.query(ctx, func(rows *sql.Rows) error {
		var id int64
		var v service.SalesSubscription
		if err := rows.Scan(&id, &v.Plan, &v.ExpiresAt); err != nil {
			return err
		}
		out[id] = append(out[id], v)
		return nil
	}, `SELECT s.user_id, split_part(g.name, ':', 1), s.expires_at
FROM user_subscriptions s JOIN groups g ON g.id = s.group_id
WHERE s.user_id = ANY($1) AND s.deleted_at IS NULL AND s.status = 'active' AND s.expires_at > NOW()
ORDER BY s.expires_at`, pq.Array(userIDs))
	return out, err
}

func (r *salesRepository) InsertReview(ctx context.Context, userID int64, wechat, inviteCode string, autoApproved bool) error {
	status := service.ReviewStatusPending
	if autoApproved {
		status = service.ReviewStatusApproved
	}
	_, err := r.exec(ctx, `INSERT INTO registration_reviews (user_id, status, wechat, invite_code, auto_approved, reviewed_at)
VALUES ($1, $2, $3, $4, $5, CASE WHEN $5 THEN NOW() END) ON CONFLICT (user_id) DO NOTHING`,
		userID, status, wechat, inviteCode, autoApproved)
	return err
}

func (r *salesRepository) DecideReview(ctx context.Context, userID int64, status string, reviewerID int64, reason string) error {
	_, err := r.exec(ctx, `INSERT INTO registration_reviews (user_id, status, reviewed_at, reviewed_by, reject_reason, submitted_at)
VALUES ($1, $2, NOW(), $3, $4, (SELECT created_at FROM users WHERE id = $1))
ON CONFLICT (user_id) DO UPDATE SET status = EXCLUDED.status, reviewed_at = NOW(), reviewed_by = EXCLUDED.reviewed_by,
  reject_reason = EXCLUDED.reject_reason, updated_at = NOW()`, userID, status, reviewerID, reason)
	return err
}

func (r *salesRepository) ResubmitReview(ctx context.Context, userID int64, wechat, inviteCode string) error {
	_, err := r.exec(ctx, `UPDATE registration_reviews SET status = 'pending', wechat = $2,
  invite_code = COALESCE(NULLIF($3, ''), invite_code), submitted_at = NOW(), reviewed_at = NULL, reviewed_by = NULL,
  reject_reason = '', notified_at = NULL, reminded_at = NULL, updated_at = NOW() WHERE user_id = $1`,
		userID, wechat, inviteCode)
	return err
}

func (r *salesRepository) ActivateUser(ctx context.Context, userID int64) error {
	n, err := r.exec(ctx, `UPDATE users SET status = 'active', updated_at = NOW()
WHERE id = $1 AND status = 'pending_review' AND deleted_at IS NULL`, userID)
	if err == nil && n == 0 {
		return errors.New("activate user: not pending review")
	}
	return err
}

func (r *salesRepository) Contact(ctx context.Context, userID int64) (string, string, error) {
	var wechat, qr string
	err := r.query(ctx, func(rows *sql.Rows) error { return rows.Scan(&wechat, &qr) },
		`SELECT wechat, wechat_qr FROM sales_contacts WHERE user_id = $1`, userID)
	return wechat, qr, err
}

func (r *salesRepository) SaveContact(ctx context.Context, userID int64, wechat, qr string) error {
	_, err := r.exec(ctx, `INSERT INTO sales_contacts (user_id, wechat, wechat_qr) VALUES ($1, $2, $3)
ON CONFLICT (user_id) DO UPDATE SET wechat = EXCLUDED.wechat, wechat_qr = EXCLUDED.wechat_qr, updated_at = NOW()`,
		userID, wechat, qr)
	return err
}

// claim 原子认领待审单并返回用户 ID。
func (r *salesRepository) claim(ctx context.Context, column, cond string, args ...any) ([]int64, error) {
	var out []int64
	err := r.query(ctx, func(rows *sql.Rows) error {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return err
		}
		out = append(out, id)
		return nil
	}, `UPDATE registration_reviews r SET `+column+` = NOW() FROM users u
WHERE u.id = r.user_id AND u.status = 'pending_review' AND u.deleted_at IS NULL
  AND r.status = 'pending' AND r.`+column+` IS NULL AND `+cond+` RETURNING r.user_id`, args...)
	return out, err
}

func (r *salesRepository) ClaimNewNotices(ctx context.Context, userID int64, since time.Time) ([]int64, error) {
	return r.claim(ctx, "notified_at", `r.submitted_at > $1 AND ($2 = 0 OR r.user_id = $2)`, since, userID)
}

func (r *salesRepository) ClaimReminders(ctx context.Context, since, before time.Time) ([]int64, error) {
	return r.claim(ctx, "reminded_at", `r.submitted_at > $1 AND r.submitted_at <= $2`, since, before)
}

func (r *salesRepository) ReleaseNotice(ctx context.Context, userID int64, reminder bool) error {
	column := "notified_at"
	if reminder {
		column = "reminded_at"
	}
	_, err := r.exec(ctx, `UPDATE registration_reviews SET `+column+` = NULL WHERE user_id = $1`, userID)
	return err
}
