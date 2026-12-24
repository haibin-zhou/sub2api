package service

import (
	"context"
	"log/slog"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/distributor"
	"github.com/Wei-Shaw/sub2api/ent/distributorcommission"
	"github.com/Wei-Shaw/sub2api/ent/predicate"
	"github.com/Wei-Shaw/sub2api/ent/user"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// 一级分销商管理自己的二级。所有读写都以 parent_id = 当前用户 为界。

var (
	ErrDistributorChildForbidden     = infraerrors.Forbidden("DISTRIBUTOR_CHILD_FORBIDDEN", "only level-1 distributors can manage sub-distributors")
	ErrDistributorChildNotInvitee    = infraerrors.BadRequest("DISTRIBUTOR_CHILD_NOT_INVITEE", "user is not one of your invitees")
	ErrDistributorChildAmountInvalid = infraerrors.BadRequest("DISTRIBUTOR_CHILD_AMOUNT_INVALID",
		"amounts are required, must be between 0 and the level-1 rate, with at most 2 decimals")
	ErrDistributorChildNotFound = infraerrors.NotFound("DISTRIBUTOR_CHILD_NOT_FOUND", "sub-distributor not found")
	ErrDistributorLockedByAdmin = infraerrors.Conflict("DISTRIBUTOR_LOCKED_BY_ADMIN", "disabled by administrator")
	ErrDistributorSuspended     = infraerrors.Forbidden("DISTRIBUTOR_SUSPENDED", "distributor is suspended")
	errDistributorChildConflict = infraerrors.Conflict("DISTRIBUTOR_CHILD_CONFLICT", "sub-distributor changed concurrently, please retry")
)

type DistributorChildView struct {
	UserID           int64     `json:"user_id"`
	Email            string    `json:"email"`
	DisplayName      string    `json:"display_name"`
	Status           string    `json:"status"`
	SuspendedByAdmin bool      `json:"suspended_by_admin"`
	LowAmountUSD     *float64  `json:"low_amount_usd"`
	HighAmountUSD    *float64  `json:"high_amount_usd"`
	EffectiveLowUSD  float64   `json:"effective_low_usd"`
	EffectiveHighUSD float64   `json:"effective_high_usd"`
	AffCode          string    `json:"aff_code"`
	InviteeCount     int       `json:"invitee_count"`
	ConvertedCount   int       `json:"converted_count"`
	ParentIncomeUSD  float64   `json:"parent_income_usd"`
	CreatedAt        time.Time `json:"created_at"`
	// Renewal 二级自身的续订设置；未设置为 mode=none。
	Renewal RenewalRule `json:"renewal"`
}

type DistributorChildCreate struct {
	Email         string   `json:"email"`
	DisplayName   string   `json:"display_name"`
	LowAmountUSD  *float64 `json:"low_amount_usd"`
	HighAmountUSD *float64 `json:"high_amount_usd"`
	// Renewal 可选；缺省不返。
	Renewal *RenewalRule `json:"renewal"`
}

// DistributorChildPatch 缺省（nil）字段保持不变。
type DistributorChildPatch struct {
	DisplayName   *string  `json:"display_name"`
	LowAmountUSD  *float64 `json:"low_amount_usd"`
	HighAmountUSD *float64 `json:"high_amount_usd"`
	Status        *string  `json:"status"`
	// Renewal 缺省不变。
	Renewal *RenewalRule `json:"renewal"`
}

// requireParent 校验当前用户是一级分销商；write=true 时还要求启用中。
func (s *DistributorService) requireParent(ctx context.Context, userID int64, write bool) (*dbent.Distributor, error) {
	d, err := s.entClient.Distributor.Get(ctx, userID)
	if dbent.IsNotFound(err) {
		return nil, ErrDistributorChildForbidden
	} else if err != nil {
		return nil, err
	}
	if d.ParentID != nil {
		return nil, ErrDistributorChildForbidden
	}
	if write && d.Status != DistributorStatusActive {
		return nil, ErrDistributorSuspended
	}
	return d, nil
}

// validateChildAmounts 二级金额须在 [0, 一级实际标准] 内且最多两位小数；required=true 时两档必填。
func (s *DistributorService) validateChildAmounts(ctx context.Context, parent *dbent.Distributor, low, high *float64, required bool) error {
	st, err := s.loadSettings(ctx)
	if err != nil {
		return err
	}
	check := func(a *float64, tier string) bool {
		if a == nil {
			return !required
		}
		v := *a
		return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0 && v <= roundAmount(st.AmountFor(tier, parent)) &&
			math.Abs(v*100-math.Round(v*100)) < 1e-7
	}
	if !check(low, DistributorTierLow) || !check(high, DistributorTierHigh) {
		return ErrDistributorChildAmountInvalid
	}
	return nil
}

func childDisplayName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if utf8.RuneCountInString(name) > distributorDisplayNameMaxRunes {
		return "", ErrDistributorInvalidInput
	}
	return name, nil
}

// findInvitee 按完整邮箱（忽略首尾空格与大小写）查找邀请人为 parentID 的用户。
// 未注册、他人客户、本人、已删除一律返回同一错误，不泄露邮箱是否注册。
func (s *DistributorService) findInvitee(ctx context.Context, parentID int64, email string) (int64, error) {
	norm := strings.ToLower(strings.TrimSpace(email))
	if norm == "" {
		return 0, ErrDistributorChildNotInvitee
	}
	// 用等值比较而非 (I)LIKE，邮箱中的 % 与 _ 不作通配符。
	sameEmail := predicate.User(func(sel *sql.Selector) {
		sel.Where(sql.P(func(b *sql.Builder) {
			b.WriteString("LOWER(TRIM(").Ident(sel.C(user.FieldEmail)).WriteString("))").WriteOp(sql.OpEQ).Arg(norm)
		}))
	})
	ids, err := s.entClient.User.Query().Where(sameEmail, user.IDNEQ(parentID)).IDs(ctx)
	if err != nil {
		return 0, err
	}
	var matches []int64
	for _, id := range ids {
		summary, err := s.affiliateRepo.EnsureUserAffiliate(ctx, id)
		if err != nil {
			return 0, err
		}
		if summary.InviterID != nil && *summary.InviterID == parentID {
			matches = append(matches, id)
		}
	}
	if len(matches) != 1 {
		return 0, ErrDistributorChildNotInvitee
	}
	return matches[0], nil
}

// CreateChild 一级把自己邀请的已注册用户设为二级。
func (s *DistributorService) CreateChild(ctx context.Context, parentID int64, in DistributorChildCreate) (*DistributorChildView, error) {
	parent, err := s.requireParent(ctx, parentID, true)
	if err != nil {
		return nil, err
	}
	if err := s.validateChildAmounts(ctx, parent, in.LowAmountUSD, in.HighAmountUSD, true); err != nil {
		return nil, err
	}
	name, err := childDisplayName(in.DisplayName)
	if err != nil {
		return nil, err
	}
	renewal, err := normalizeRenewalPtr(in.Renewal)
	if err != nil {
		return nil, err
	}
	st, err := s.loadSettings(ctx)
	if err != nil {
		return nil, err
	}
	if renewal != nil {
		if err := validateChildRenewal(st, parent, *renewal); err != nil {
			return nil, err
		}
	}
	childID, err := s.findInvitee(ctx, parentID, in.Email)
	if err != nil {
		return nil, err
	}
	now := s.now()
	b := s.entClient.Distributor.Create().SetID(childID).SetParentID(parentID).SetDisplayName(name).
		SetLowAmountUsd(*in.LowAmountUSD).SetHighAmountUsd(*in.HighAmountUSD).
		SetCertifiedBy(parentID).SetCertifiedAt(now).SetActiveSince(now)
	if renewal != nil {
		setRenewalFields(b.Mutation(), renewal, nextRenewalSince(st, true, nil, nil, renewal, now))
	}
	d, err := b.Save(ctx)
	if dbent.IsConstraintError(err) {
		if exists, qerr := s.entClient.Distributor.Query().Where(distributor.IDEQ(childID)).Exist(ctx); qerr == nil && exists {
			return nil, ErrDistributorExists
		}
	}
	if err != nil {
		return nil, err
	}
	slog.Info("distributor: child created", "actor_id", parentID, "child_id", childID)
	return s.childView(ctx, parent, d)
}

// UpdateChild 一级修改自己的二级。停用不置管理员标记；管理员停用的二级不能重新启用。
func (s *DistributorService) UpdateChild(ctx context.Context, parentID, childID int64, in DistributorChildPatch) (*DistributorChildView, error) {
	parent, err := s.requireParent(ctx, parentID, true)
	if err != nil {
		return nil, err
	}
	own := []predicate.Distributor{distributor.IDEQ(childID), distributor.ParentIDEQ(parentID)}
	load := func() (*dbent.Distributor, error) {
		d, err := s.entClient.Distributor.Query().Where(own...).Only(ctx)
		if dbent.IsNotFound(err) {
			return nil, ErrDistributorChildNotFound
		}
		return d, err
	}
	cur, err := load()
	if err != nil {
		return nil, err
	}
	if in.Status != nil && *in.Status != DistributorStatusActive && *in.Status != DistributorStatusSuspended {
		return nil, ErrDistributorInvalidInput
	}
	var name string
	if in.DisplayName != nil {
		if name, err = childDisplayName(*in.DisplayName); err != nil {
			return nil, err
		}
	}
	if err := s.validateChildAmounts(ctx, parent, in.LowAmountUSD, in.HighAmountUSD, false); err != nil {
		return nil, err
	}
	renewal, err := normalizeRenewalPtr(in.Renewal)
	if err != nil {
		return nil, err
	}
	var st DistributorSettings
	if renewal != nil {
		if st, err = s.loadSettings(ctx); err != nil {
			return nil, err
		}
	}
	// 条件更新：写入时状态、管理员标记与续订方式须与读到的一致，否则重读后再判断。
	for attempt := 0; attempt < 3; attempt++ {
		u := s.entClient.Distributor.Update().Where(own...).Where(distributor.StatusEQ(cur.Status))
		if in.Status != nil {
			switch {
			case *in.Status == DistributorStatusActive:
				if cur.SuspendedByAdmin {
					return nil, ErrDistributorLockedByAdmin
				}
				u.Where(distributor.SuspendedByAdminEQ(false))
				if cur.Status == DistributorStatusSuspended {
					u.SetStatus(DistributorStatusActive).SetActiveSince(s.now())
				}
			case cur.Status == DistributorStatusActive:
				u.SetStatus(DistributorStatusSuspended)
			}
		}
		if in.DisplayName != nil {
			u.SetDisplayName(name)
		}
		if in.LowAmountUSD != nil {
			u.SetLowAmountUsd(*in.LowAmountUSD)
		}
		if in.HighAmountUSD != nil {
			u.SetHighAmountUsd(*in.HighAmountUSD)
		}
		// 续订规则未变化时不写也不校验，避免一级标准下调后无法改名。
		if renewal != nil && !renewal.equal(childRenewal(cur)) {
			if err := validateChildRenewal(st, parent, *renewal); err != nil {
				return nil, err
			}
			if cur.RenewalMode == nil {
				u.Where(distributor.RenewalModeIsNil())
			} else {
				u.Where(distributor.RenewalModeEQ(*cur.RenewalMode))
			}
			setRenewalFields(u.Mutation(), renewal,
				nextRenewalSince(st, true, distributorRenewal(cur), cur.RenewalSince, renewal, s.now()))
		}
		if s.beforeChildWrite != nil {
			s.beforeChildWrite()
		}
		n, err := u.Save(ctx)
		if err != nil {
			return nil, err
		}
		if cur, err = load(); err != nil {
			return nil, err
		}
		if n > 0 {
			event := "distributor: child updated"
			if in.Status != nil {
				event = "distributor: child toggled"
			}
			slog.Info(event, "actor_id", parentID, "child_id", childID, "status", cur.Status)
			return s.childView(ctx, parent, cur)
		}
	}
	return nil, errDistributorChildConflict
}

// ListChildren 分页列出当前一级的二级；一级停用时仍可查看。
func (s *DistributorService) ListChildren(ctx context.Context, parentID int64, page, pageSize int) ([]DistributorChildView, int, error) {
	parent, err := s.requireParent(ctx, parentID, false)
	if err != nil {
		return nil, 0, err
	}
	q := s.entClient.Distributor.Query().Where(distributor.ParentIDEQ(parentID))
	total, err := q.Clone().Count(ctx)
	if err != nil {
		return nil, 0, err
	}
	q = q.Order(dbent.Desc(distributor.FieldCreatedAt), dbent.Desc(distributor.FieldID))
	if offset, limit := pageBounds(page, pageSize); limit > 0 {
		q = q.Offset(offset).Limit(limit)
	}
	list, err := q.All(ctx)
	if err != nil {
		return nil, 0, err
	}
	views, err := s.buildChildViews(ctx, parent, list)
	return views, total, err
}

func (s *DistributorService) childView(ctx context.Context, parent, child *dbent.Distributor) (*DistributorChildView, error) {
	views, err := s.buildChildViews(ctx, parent, []*dbent.Distributor{child})
	if err != nil {
		return nil, err
	}
	return &views[0], nil
}

// parentIncome 一级从各二级得到的未作废分成合计。
func (s *DistributorService) parentIncome(ctx context.Context, parentID int64, childIDs []int64) (map[int64]float64, error) {
	out := map[int64]float64{}
	if len(childIDs) == 0 {
		return out, nil
	}
	var rows []struct {
		SourceDistributorID int64   `json:"source_distributor_id"`
		Sum                 float64 `json:"sum"`
	}
	if err := s.entClient.DistributorCommission.Query().Where(
		distributorcommission.DistributorIDEQ(parentID), distributorcommission.RoleEQ(CommissionRoleParent),
		distributorcommission.SourceDistributorIDIn(childIDs...), distributorcommission.StatusNEQ(CommissionStatusVoid)).
		GroupBy(distributorcommission.FieldSourceDistributorID).
		Aggregate(dbent.Sum(distributorcommission.FieldAmountUsd)).Scan(ctx, &rows); err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[r.SourceDistributorID] = roundAmount(r.Sum)
	}
	return out, nil
}

func (s *DistributorService) buildChildViews(ctx context.Context, parent *dbent.Distributor, list []*dbent.Distributor) ([]DistributorChildView, error) {
	ids := make([]int64, len(list))
	for i, d := range list {
		ids[i] = d.ID
	}
	users, err := s.usersByID(ctx, ids)
	if err != nil {
		return nil, err
	}
	agg, err := s.aggregate(ctx, ids)
	if err != nil {
		return nil, err
	}
	income, err := s.parentIncome(ctx, parent.ID, ids)
	if err != nil {
		return nil, err
	}
	st := s.LoadSettings(ctx)
	out := make([]DistributorChildView, 0, len(list))
	for _, d := range list {
		summary, err := s.affiliateRepo.EnsureUserAffiliate(ctx, d.ID)
		if err != nil {
			return nil, err
		}
		v := DistributorChildView{UserID: d.ID, DisplayName: d.DisplayName, Status: d.Status, SuspendedByAdmin: d.SuspendedByAdmin,
			LowAmountUSD: d.LowAmountUsd, HighAmountUSD: d.HighAmountUsd,
			EffectiveLowUSD:  effectiveAmount(st, DistributorTierLow, d, parent),
			EffectiveHighUSD: effectiveAmount(st, DistributorTierHigh, d, parent),
			AffCode:          summary.AffCode, InviteeCount: summary.AffCount, ParentIncomeUSD: income[d.ID], CreatedAt: d.CreatedAt,
			Renewal: childRenewal(d)}
		if u := users[d.ID]; u != nil {
			v.Email = u.Email
		}
		if a := agg[d.ID]; a != nil {
			v.ConvertedCount = a.converted
		}
		out = append(out, v)
	}
	return out, nil
}
