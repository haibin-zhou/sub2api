package service

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"
)

type ReviewItem struct {
	UserID         int64      `json:"user_id"`
	Email          string     `json:"email"`
	Wechat         string     `json:"wechat"`
	Status         string     `json:"status"`
	InviteCode     string     `json:"invite_code"`
	InviterEmail   string     `json:"inviter_email"`
	OwnerID        *int64     `json:"owner_id"`
	OwnerName      string     `json:"owner_name"`
	ManagerID      *int64     `json:"manager_id"`
	ManagerName    string     `json:"manager_name"`
	AutoApproved   bool       `json:"auto_approved"`
	SubmittedAt    time.Time  `json:"submitted_at"`
	ReviewedAt     *time.Time `json:"reviewed_at"`
	ReviewedByName string     `json:"reviewed_by_name"`
	RejectReason   string     `json:"reject_reason"`
}

type ReviewQuery struct {
	Status     string
	Keyword    string
	Unassigned bool // 仅管理员
	Page       int
	PageSize   int
}

// reviewStatus 待审列表以用户状态为准：没有审核单的待审用户视为 pending。
func reviewStatus(r SalesRow) string {
	switch {
	case r.Status != StatusPendingReview:
		return ReviewStatusApproved
	case r.ReviewStatus == ReviewStatusRejected:
		return ReviewStatusRejected
	default:
		return ReviewStatusPending
	}
}

func submittedAt(r SalesRow) time.Time {
	if r.SubmittedAt != nil {
		return *r.SubmittedAt
	}
	return r.RegisteredAt
}

func (s *SalesService) ListReviews(ctx context.Context, actor SalesActor, q ReviewQuery) ([]ReviewItem, int, error) {
	dir, err := s.directory(ctx, false)
	if err != nil {
		return nil, 0, err
	}
	f := SalesListFilter{Status: q.Status, Keyword: strings.TrimSpace(q.Keyword), Unassigned: q.Unassigned && actor.Admin,
		Page: q.Page, PageSize: q.PageSize}
	switch f.Status {
	case ReviewStatusApproved, ReviewStatusRejected:
	default:
		f.Status = ReviewStatusPending
	}
	if !actor.Admin {
		if err := dir.requireManager(actor.ID); err != nil {
			return nil, 0, err
		}
		f.OwnerIDs = dir.team(actor.ID)
		if f.Status == ReviewStatusApproved {
			f.FuzzyOwnerID = &actor.ID
		}
	}
	rows, total, err := s.repo.ListReviews(ctx, f)
	if err != nil {
		return nil, 0, err
	}
	out, err := s.reviewItems(ctx, dir, actor, rows)
	return out, total, err
}

func (s *SalesService) PendingCount(ctx context.Context, actor SalesActor) (int, error) {
	_, total, err := s.ListReviews(ctx, actor, ReviewQuery{Page: 1, PageSize: 1})
	return total, err
}

func (s *SalesService) reviewItems(ctx context.Context, dir salesDirectory, actor SalesActor, rows []SalesRow) ([]ReviewItem, error) {
	var reviewers []int64
	for _, r := range rows {
		if r.ReviewedBy != nil {
			reviewers = append(reviewers, *r.ReviewedBy)
		}
	}
	emails, err := s.repo.UserEmails(ctx, reviewers)
	if err != nil {
		return nil, err
	}
	out := make([]ReviewItem, 0, len(rows))
	for _, r := range rows {
		manager := dir.manager(r.OwnerID)
		v := ReviewItem{UserID: r.UserID, Email: r.Email, Wechat: r.Wechat, Status: reviewStatus(r), InviteCode: r.InviteCode,
			InviterEmail: r.InviterEmail, OwnerID: r.OwnerID, OwnerName: dir.name(r.OwnerID, actor), ManagerID: manager,
			ManagerName: dir.name(manager, actor), AutoApproved: r.AutoApproved, SubmittedAt: submittedAt(r),
			ReviewedAt: r.ReviewedAt, RejectReason: r.RejectReason}
		// 邀请人不是本人时，对销售经理脱敏。
		if !actor.Admin && (r.InviterID == nil || *r.InviterID != actor.ID) {
			v.InviterEmail = maskEmail(v.InviterEmail)
		}
		// 审核完成后，二级名下客户与客户列表同样脱敏。
		if !actor.Admin && v.Status == ReviewStatusApproved && (r.OwnerID == nil || *r.OwnerID != actor.ID) {
			v.Email, v.Wechat = maskEmail(v.Email), ""
		}
		if id := r.ReviewedBy; id != nil {
			switch a, ok := dir[*id]; {
			case ok:
				v.ReviewedByName = dir.name(&a.ID, actor)
			case actor.Admin:
				v.ReviewedByName = emails[*id]
			default:
				v.ReviewedByName = "管理员"
			}
		}
		out = append(out, v)
	}
	return out, nil
}

func (s *SalesService) reviewRow(ctx context.Context, userID int64) (*SalesRow, error) {
	rows, _, err := s.repo.ListReviews(ctx, SalesListFilter{UserID: userID, Page: 1, PageSize: 1})
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return &rows[0], nil
}

func (s *SalesService) reviewItem(ctx context.Context, actor SalesActor, userID int64) (*ReviewItem, error) {
	row, err := s.reviewRow(ctx, userID)
	if err != nil || row == nil {
		return nil, err
	}
	dir, err := s.directory(ctx, false)
	if err != nil {
		return nil, err
	}
	items, err := s.reviewItems(ctx, dir, actor, []SalesRow{*row})
	if err != nil {
		return nil, err
	}
	return &items[0], nil
}

// lockReview 事务内锁用户行与归属行，复核权限与待审状态，返回当前归属。
func (s *SalesService) lockReview(ctx context.Context, dir salesDirectory, actor SalesActor, userID int64) (*int64, error) {
	if !actor.Admin {
		if err := dir.requireManager(actor.ID); err != nil {
			return nil, err
		}
	}
	u, err := s.customer(ctx, userID, true)
	if err != nil {
		return nil, err
	}
	owner, err := s.lockOwner(ctx, userID)
	if err != nil {
		return nil, err
	}
	if !actor.Admin && !dir.inTeam(owner, actor.ID) {
		return nil, ErrSalesCustomerNotFound
	}
	if u.Status != StatusPendingReview {
		return nil, ErrReviewAlreadyHandled
	}
	return owner, nil
}

// Approve 通过申请，可同时指定归属。
func (s *SalesService) Approve(ctx context.Context, actor SalesActor, userID int64, ownerID *int64) (*ReviewItem, error) {
	err := s.repo.WithTx(ctx, func(ctx context.Context) error {
		dir, err := s.directory(ctx, true)
		if err != nil {
			return err
		}
		owner, err := s.lockReview(ctx, dir, actor, userID)
		if err != nil {
			return err
		}
		if ownerID != nil {
			if err := s.changeLocked(ctx, dir, actor, userID, ownerID, OwnerSourceReview, ""); err != nil {
				return err
			}
			owner = ownerID
		}
		if owner == nil || !dir.effective(*owner) {
			return ErrReviewOwnerRequired
		}
		if err := s.repo.ActivateUser(ctx, userID); err != nil {
			return err
		}
		return s.repo.DecideReview(ctx, userID, ReviewStatusApproved, actor.ID, "")
	})
	if err != nil {
		return nil, err
	}
	slog.Info("sales: review approved", "actor_id", actor.ID, "user_id", userID)
	s.invalidate(ctx, userID)
	s.notifyDecisionAsync(userID, true, "")
	// 通过后归属可能转给别的团队，仍按操作人视角返回。
	return s.reviewItem(ctx, actor, userID)
}

// Reject 拒绝申请；用户保持待审核，仍可重新提交或被直接通过。
func (s *SalesService) Reject(ctx context.Context, actor SalesActor, userID int64, reason string) (*ReviewItem, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" || utf8.RuneCountInString(reason) > salesReasonMaxRunes {
		return nil, ErrReviewReasonRequired
	}
	err := s.repo.WithTx(ctx, func(ctx context.Context) error {
		dir, err := s.directory(ctx, true)
		if err != nil {
			return err
		}
		if _, err := s.lockReview(ctx, dir, actor, userID); err != nil {
			return err
		}
		row, err := s.reviewRow(ctx, userID)
		if err != nil {
			return err
		}
		if row == nil || row.ReviewStatus == ReviewStatusRejected {
			return ErrReviewAlreadyHandled
		}
		return s.repo.DecideReview(ctx, userID, ReviewStatusRejected, actor.ID, reason)
	})
	if err != nil {
		return nil, err
	}
	slog.Info("sales: review rejected", "actor_id", actor.ID, "user_id", userID)
	s.notifyDecisionAsync(userID, false, reason)
	return s.reviewItem(ctx, actor, userID)
}

type MyReview struct {
	Status       string       `json:"status"`
	SubmittedAt  *time.Time   `json:"submitted_at"`
	RejectReason string       `json:"reject_reason"`
	Wechat       string       `json:"wechat"`
	Contact      SalesContact `json:"contact"`
}

// MyReview 客户查看自己的审核状态与联系人（负责人，未填微信则用管理员设置）。
func (s *SalesService) MyReview(ctx context.Context, userID int64) (*MyReview, error) {
	st, err := s.Settings(ctx)
	if err != nil {
		return nil, err
	}
	row, err := s.reviewRow(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := &MyReview{Status: "none", Contact: SalesContact{Name: "客服", Wechat: st.ContactWechat, WechatQR: st.ContactWechatQR}}
	if row == nil {
		return out, nil
	}
	if row.ReviewStatus != "" || row.Status == StatusPendingReview {
		out.Status, out.Wechat, out.RejectReason = reviewStatus(*row), row.Wechat, row.RejectReason
		at := submittedAt(*row)
		out.SubmittedAt = &at
	}
	dir, err := s.directory(ctx, false)
	if err != nil {
		return nil, err
	}
	if m := dir.manager(row.OwnerID); m != nil && dir.effective(*m) {
		if name := dir[*m].DisplayName; name != "" {
			out.Contact.Name = name
		}
		w, qr, err := s.repo.Contact(ctx, *m)
		if err != nil {
			return nil, err
		}
		if w != "" || qr != "" {
			out.Contact.Wechat, out.Contact.WechatQR = w, qr
		}
	}
	return out, nil
}

// Resubmit 被拒后重新提交；邀请码仅在当前没有邀请人时绑定，且只为无归属的客户补归属。
func (s *SalesService) Resubmit(ctx context.Context, userID int64, wechat, inviteCode string) (*MyReview, error) {
	wechat, err := normalizeWechat(wechat)
	if err != nil {
		return nil, err
	}
	rejected := func(ctx context.Context) error {
		row, err := s.reviewRow(ctx, userID)
		if err != nil {
			return err
		}
		if row == nil || row.Status != StatusPendingReview || row.ReviewStatus != ReviewStatusRejected {
			return ErrReviewNotRejected
		}
		return nil
	}
	if err := rejected(ctx); err != nil {
		return nil, err
	}
	code, bound := strings.ToUpper(strings.TrimSpace(inviteCode)), false
	inviter, err := s.repo.Inviter(ctx, userID)
	if err != nil {
		return nil, err
	}
	if inviter == nil && code != "" {
		if err := s.checkInvite(ctx, code); err != nil {
			return nil, err
		}
		if err := s.affiliate.BindInviterByCode(ctx, userID, code); err != nil && !errors.Is(err, ErrAffiliateAlreadyBound) {
			if errors.Is(err, ErrAffiliateCodeInvalid) {
				return nil, ErrInviteCodeInvalid
			}
			return nil, err
		}
		bound = true
	}
	err = s.repo.WithTx(ctx, func(ctx context.Context) error {
		dir, err := s.directory(ctx, true)
		if err != nil {
			return err
		}
		if _, err := s.customer(ctx, userID, true); err != nil {
			return err
		}
		if err := rejected(ctx); err != nil {
			return err
		}
		stored := ""
		if bound {
			stored = truncateRunes(code, 32)
			inviter, err := s.repo.Inviter(ctx, userID)
			if err != nil {
				return err
			}
			current, err := s.lockOwner(ctx, userID)
			if err != nil {
				return err
			}
			owner, err := s.resolveNewOwner(ctx, dir, userID, inviter)
			if err != nil {
				return err
			}
			if current == nil && owner != nil {
				if err := s.writeOwner(ctx, userID, nil, owner, &userID, OwnerSourceRegister, ""); err != nil {
					return err
				}
			}
		}
		return s.repo.ResubmitReview(ctx, userID, wechat, stored)
	})
	if err != nil {
		return nil, err
	}
	s.notifyNewAsync(userID)
	return s.MyReview(ctx, userID)
}
