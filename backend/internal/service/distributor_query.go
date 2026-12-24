package service

import (
	"context"
	"math"
	"sort"
	"strings"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/distributor"
	"github.com/Wei-Shaw/sub2api/ent/distributorcommission"
	"github.com/Wei-Shaw/sub2api/ent/distributorstatement"
	"github.com/Wei-Shaw/sub2api/ent/subscriptionplan"
	"github.com/Wei-Shaw/sub2api/ent/user"
	"github.com/Wei-Shaw/sub2api/internal/domain"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

var (
	ErrDistributorForbidden         = infraerrors.Forbidden("DISTRIBUTOR_FORBIDDEN", "current user is not a distributor")
	ErrDistributorSettleDateInvalid = infraerrors.BadRequest("DISTRIBUTOR_SETTLE_DATE_INVALID", "settle_date must be YYYY-MM-DD and not after today")
)

type DistributorView struct {
	UserID           int64     `json:"user_id"`
	Email            string    `json:"email"`
	Username         string    `json:"username"`
	Status           string    `json:"status"`
	Kind             string    `json:"kind"`
	DisplayName      string    `json:"display_name"`
	Notes            string    `json:"notes"`
	LowAmountUSD     *float64  `json:"low_amount_usd"`
	HighAmountUSD    *float64  `json:"high_amount_usd"`
	EffectiveLowUSD  float64   `json:"effective_low_usd"`
	EffectiveHighUSD float64   `json:"effective_high_usd"`
	AffCode          string    `json:"aff_code"`
	InviteeCount     int       `json:"invitee_count"`
	ConvertedCount   int       `json:"converted_count"`
	PendingUSD       float64   `json:"pending_usd"`
	UnpaidUSD        float64   `json:"unpaid_usd"`
	PaidUSD          float64   `json:"paid_usd"`
	CertifiedAt      time.Time `json:"certified_at"`
	// 层级信息
	ParentID          *int64 `json:"parent_id"`
	ParentEmail       string `json:"parent_email"`
	ParentDisplayName string `json:"parent_display_name"`
	Level             int    `json:"level"`
	ChildCount        int    `json:"child_count"`
	SuspendedByAdmin  bool   `json:"suspended_by_admin"`
	// Renewal 自身续订设置（null = 一级跟随默认 / 二级不返）；EffectiveRenewal 实际生效规则。
	Renewal          *RenewalRule `json:"renewal"`
	EffectiveRenewal RenewalRule  `json:"effective_renewal"`
	renewalCount     int
}

type CommissionView struct {
	ID               int64     `json:"id"`
	DistributorID    int64     `json:"distributor_id"`
	DistributorEmail string    `json:"distributor_email"`
	InviteeUserID    int64     `json:"invitee_user_id,omitempty"` // 分销商端不返回
	InviteeEmail     string    `json:"invitee_email"`             // 分销商端脱敏
	OrderID          int64     `json:"order_id,omitempty"`        // 分销商端不返回
	PlanID           *int64    `json:"plan_id"`
	PlanName         string    `json:"plan_name"`
	Tier             string    `json:"tier"`
	AmountUSD        float64   `json:"amount_usd"`
	OrderCompletedAt time.Time `json:"order_completed_at"`
	EligibleAt       time.Time `json:"eligible_at"`
	Status           string    `json:"status"`
	VoidReason       string    `json:"void_reason"`
	StatementID      *int64    `json:"statement_id"`
	StatementPeriod  string    `json:"statement_period"`
	Role             string    `json:"role"`
	// Kind: first 首单；renewal 续订。
	Kind string `json:"kind"`
	// SourceDistributorName parent 行对应的二级（显示名，空则邮箱）；direct 行为空串。
	SourceDistributorName string `json:"source_distributor_name"`
}

type StatementView struct {
	ID               int64                     `json:"id"`
	DistributorID    int64                     `json:"distributor_id"`
	DistributorEmail string                    `json:"distributor_email"`
	Period           string                    `json:"period"`
	SettleDate       string                    `json:"settle_date"`
	CommissionCount  int                       `json:"commission_count"`
	CommissionUSD    float64                   `json:"commission_usd"`
	AdjustmentUSD    float64                   `json:"adjustment_usd"`
	TotalUSD         float64                   `json:"total_usd"`
	Adjustments      []StatementAdjustmentView `json:"adjustments"`
	Status           string                    `json:"status"`
	PaidAt           *time.Time                `json:"paid_at"`
	BalanceRecordID  *int64                    `json:"balance_record_id"`
	Items            []CommissionView          `json:"items,omitempty"`
}

// StatementAdjustmentView 账单调整项视图；分销商端不返回操作人 By。
type StatementAdjustmentView struct {
	AmountUSD float64   `json:"amount_usd"`
	Reason    string    `json:"reason"`
	By        int64     `json:"by,omitempty"`
	At        time.Time `json:"at"`
}

type DistributorOverview struct {
	IsDistributor  bool    `json:"is_distributor"`
	Status         string  `json:"status,omitempty"`
	AffCode        string  `json:"aff_code,omitempty"`
	InviteeCount   int     `json:"invitee_count"`
	ConvertedCount int     `json:"converted_count"`
	PendingUSD     float64 `json:"pending_usd"`
	UnpaidUSD      float64 `json:"unpaid_usd"`
	PaidUSD        float64 `json:"paid_usd"`
	LowUSD         float64 `json:"low_usd"`
	HighUSD        float64 `json:"high_usd"`
	EligibleDays   int     `json:"eligible_days"`
	// 仅分销商返回
	Level             int   `json:"level,omitempty"`
	CanManageChildren *bool `json:"can_manage_children,omitempty"`
	// Renewal 自身实际生效的续订规则；RenewalCount 直接客户的未作废续订佣金笔数。
	Renewal      *RenewalRule `json:"renewal,omitempty"`
	RenewalCount *int         `json:"renewal_count,omitempty"`
}

// CommissionFilter ForDistributor=true 表示分销商端调用：被邀请人邮箱脱敏。
type CommissionFilter struct {
	DistributorID  *int64
	Status         string
	ForDistributor bool
}

// StatementFilter ForDistributor=true 表示分销商端调用：隐藏无佣金且无调整额的空账单。
type StatementFilter struct {
	DistributorID  *int64
	Status         string
	Period         string
	ForDistributor bool
}

// GetSettings 返回分销设置；读取失败时返回错误（管理端不应以默认值覆盖真实配置）。
func (s *DistributorService) GetSettings(ctx context.Context) (DistributorSettings, error) {
	return s.loadSettings(ctx)
}

// IsDistributor 判断用户是否认证过分销商（含已暂停）。
func (s *DistributorService) IsDistributor(ctx context.Context, userID int64) (bool, error) {
	return s.entClient.Distributor.Query().Where(distributor.IDEQ(userID)).Exist(ctx)
}

// ParseSettleDate 解析手动结算日期（UTC+8）；空串为今天，不允许晚于今天。
func (s *DistributorService) ParseSettleDate(raw string) (time.Time, error) {
	now := s.now().In(distributorTZ)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, distributorTZ)
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return today, nil
	}
	d, err := time.ParseInLocation(distributorDateLayout, raw, distributorTZ)
	if err != nil || d.After(today) {
		return time.Time{}, ErrDistributorSettleDateInvalid
	}
	return d, nil
}

type distAgg struct {
	pending, unpaid, paid float64
	converted, renewals   int
}

// aggregate 按分销商汇总佣金与账单金额。
func (s *DistributorService) aggregate(ctx context.Context, ids []int64) (map[int64]*distAgg, error) {
	out := make(map[int64]*distAgg, len(ids))
	for _, id := range ids {
		out[id] = &distAgg{}
	}
	if len(ids) == 0 {
		return out, nil
	}
	var crows []struct {
		DistributorID int64   `json:"distributor_id"`
		Status        string  `json:"status"`
		Role          string  `json:"role"`
		Kind          string  `json:"kind"`
		Sum           float64 `json:"sum"`
		Count         int     `json:"count"`
	}
	if err := s.entClient.DistributorCommission.Query().Where(distributorcommission.DistributorIDIn(ids...)).
		GroupBy(distributorcommission.FieldDistributorID, distributorcommission.FieldStatus, distributorcommission.FieldRole,
			distributorcommission.FieldKind).
		Aggregate(dbent.Sum(distributorcommission.FieldAmountUsd), dbent.Count()).Scan(ctx, &crows); err != nil {
		return nil, err
	}
	for _, r := range crows {
		a := out[r.DistributorID]
		if a == nil || r.Status == CommissionStatusVoid {
			continue
		}
		if r.Role == CommissionRoleDirect { // 一级分成不是本人直邀客户
			if r.Kind == CommissionKindRenewal {
				a.renewals += r.Count
			} else {
				a.converted += r.Count
			}
		}
		if r.Status == CommissionStatusPending {
			a.pending += r.Sum
		}
	}
	var srows []struct {
		DistributorID int64   `json:"distributor_id"`
		Status        string  `json:"status"`
		Sum           float64 `json:"sum"`
	}
	if err := s.entClient.DistributorStatement.Query().Where(distributorstatement.DistributorIDIn(ids...)).
		GroupBy(distributorstatement.FieldDistributorID, distributorstatement.FieldStatus).
		Aggregate(dbent.Sum(distributorstatement.FieldTotalUsd)).Scan(ctx, &srows); err != nil {
		return nil, err
	}
	for _, r := range srows {
		a := out[r.DistributorID]
		if a == nil {
			continue
		}
		switch r.Status {
		case StatementStatusUnpaid:
			a.unpaid += r.Sum
		case StatementStatusPaid:
			a.paid += r.Sum
		}
	}
	for _, a := range out {
		a.pending, a.unpaid, a.paid = roundAmount(a.pending), roundAmount(a.unpaid), roundAmount(a.paid)
	}
	return out, nil
}

func (s *DistributorService) usersByID(ctx context.Context, ids []int64) (map[int64]*dbent.User, error) {
	out := map[int64]*dbent.User{}
	if len(ids) == 0 {
		return out, nil
	}
	users, err := s.entClient.User.Query().Where(user.IDIn(uniqueIDs(ids)...)).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, u := range users {
		out[u.ID] = u
	}
	return out, nil
}

func uniqueIDs(ids []int64) []int64 {
	seen := make(map[int64]bool, len(ids))
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

func pageBounds(page, pageSize int) (offset, limit int) {
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 {
		return 0, 0
	}
	return (page - 1) * pageSize, pageSize
}

func (s *DistributorService) buildDistributorViews(ctx context.Context, list []*dbent.Distributor) ([]DistributorView, error) {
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
	parents, childCounts, err := s.hierarchy(ctx, list)
	if err != nil {
		return nil, err
	}
	for id := range parents {
		ids = append(ids, id)
	}
	parentUsers, err := s.usersByID(ctx, ids[len(list):])
	if err != nil {
		return nil, err
	}
	st := s.LoadSettings(ctx)
	out := make([]DistributorView, 0, len(list))
	for _, d := range list {
		summary, err := s.affiliateRepo.EnsureUserAffiliate(ctx, d.ID)
		if err != nil {
			return nil, err
		}
		v := DistributorView{UserID: d.ID, Status: d.Status, Kind: d.Kind, DisplayName: d.DisplayName, Notes: d.Notes,
			LowAmountUSD: d.LowAmountUsd, HighAmountUSD: d.HighAmountUsd,
			AffCode: summary.AffCode, InviteeCount: summary.AffCount, CertifiedAt: d.CertifiedAt,
			ParentID: d.ParentID, Level: 1, ChildCount: childCounts[d.ID], SuspendedByAdmin: d.SuspendedByAdmin}
		var parent *dbent.Distributor
		if d.ParentID != nil {
			v.Level = 2
			if parent = parents[*d.ParentID]; parent != nil {
				v.ParentDisplayName = parent.DisplayName
			}
			if u := parentUsers[*d.ParentID]; u != nil {
				v.ParentEmail = u.Email
			}
		}
		v.EffectiveLowUSD = effectiveAmount(st, DistributorTierLow, d, parent)
		v.EffectiveHighUSD = effectiveAmount(st, DistributorTierHigh, d, parent)
		v.Renewal = distributorRenewal(d)
		v.EffectiveRenewal = displayRenewal(st, d, parent)
		if u := users[d.ID]; u != nil {
			v.Email, v.Username = u.Email, u.Username
		}
		if a := agg[d.ID]; a != nil {
			v.ConvertedCount, v.PendingUSD, v.UnpaidUSD, v.PaidUSD = a.converted, a.pending, a.unpaid, a.paid
			v.renewalCount = a.renewals
		}
		out = append(out, v)
	}
	return out, nil
}

// effectiveAmount 实际生效金额：二级以一级的标准封顶。
func effectiveAmount(st DistributorSettings, tier string, d, parent *dbent.Distributor) float64 {
	a := st.AmountFor(tier, d)
	if parent != nil {
		a = math.Min(a, st.AmountFor(tier, parent))
	}
	return a
}

// hierarchy 批量读取列表中二级的上级记录，以及各分销商名下的二级数量。
func (s *DistributorService) hierarchy(ctx context.Context, list []*dbent.Distributor) (map[int64]*dbent.Distributor, map[int64]int, error) {
	parents, counts := map[int64]*dbent.Distributor{}, map[int64]int{}
	ids := make([]int64, 0, len(list))
	var parentIDs []int64
	for _, d := range list {
		ids = append(ids, d.ID)
		if d.ParentID != nil {
			parentIDs = append(parentIDs, *d.ParentID)
		}
	}
	if len(parentIDs) > 0 {
		ps, err := s.entClient.Distributor.Query().Where(distributor.IDIn(uniqueIDs(parentIDs)...)).All(ctx)
		if err != nil {
			return nil, nil, err
		}
		for _, p := range ps {
			parents[p.ID] = p
		}
	}
	if len(ids) > 0 {
		var rows []struct {
			ParentID int64 `json:"parent_id"`
			Count    int   `json:"count"`
		}
		if err := s.entClient.Distributor.Query().Where(distributor.ParentIDIn(ids...)).
			GroupBy(distributor.FieldParentID).Aggregate(dbent.Count()).Scan(ctx, &rows); err != nil {
			return nil, nil, err
		}
		for _, r := range rows {
			counts[r.ParentID] = r.Count
		}
	}
	return parents, counts, nil
}

// sourceNames parent 行对应二级的名称：显示名，空则邮箱。
func (s *DistributorService) sourceNames(ctx context.Context, ids []int64, users map[int64]*dbent.User) (map[int64]string, error) {
	names := map[int64]string{}
	if len(ids) == 0 {
		return names, nil
	}
	list, err := s.entClient.Distributor.Query().Where(distributor.IDIn(uniqueIDs(ids)...)).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, d := range list {
		names[d.ID] = d.DisplayName
	}
	for _, id := range ids {
		if u := users[id]; names[id] == "" && u != nil {
			names[id] = u.Email
		}
	}
	return names, nil
}

// ListDistributors 分页列出分销商；keyword 匹配邮箱、用户名或显示名。
func (s *DistributorService) ListDistributors(ctx context.Context, page, pageSize int, keyword string) ([]DistributorView, int, error) {
	q := s.entClient.Distributor.Query()
	if k := strings.TrimSpace(keyword); k != "" {
		// 分销商为人工认证，数量有限：先取全部分销商 ID，再在其中按邮箱/用户名匹配。
		allIDs, err := s.entClient.Distributor.Query().IDs(ctx)
		if err != nil {
			return nil, 0, err
		}
		var userIDs []int64
		if len(allIDs) > 0 {
			userIDs, err = s.entClient.User.Query().Where(user.IDIn(allIDs...),
				user.Or(user.EmailContainsFold(k), user.UsernameContainsFold(k))).IDs(ctx)
			if err != nil {
				return nil, 0, err
			}
		}
		q = q.Where(distributor.Or(distributor.DisplayNameContainsFold(k), distributor.IDIn(userIDs...)))
	}
	total, err := q.Clone().Count(ctx)
	if err != nil {
		return nil, 0, err
	}
	q = q.Order(dbent.Desc(distributor.FieldCertifiedAt), dbent.Desc(distributor.FieldID))
	if offset, limit := pageBounds(page, pageSize); limit > 0 {
		q = q.Offset(offset).Limit(limit)
	}
	list, err := q.All(ctx)
	if err != nil {
		return nil, 0, err
	}
	views, err := s.buildDistributorViews(ctx, list)
	return views, total, err
}

func (s *DistributorService) GetDistributor(ctx context.Context, userID int64) (*DistributorView, error) {
	d, err := s.entClient.Distributor.Get(ctx, userID)
	if dbent.IsNotFound(err) {
		return nil, ErrDistributorNotFound
	} else if err != nil {
		return nil, err
	}
	views, err := s.buildDistributorViews(ctx, []*dbent.Distributor{d})
	if err != nil {
		return nil, err
	}
	return &views[0], nil
}

func (s *DistributorService) buildCommissionViews(ctx context.Context, list []*dbent.DistributorCommission, mask bool) ([]CommissionView, error) {
	var userIDs, planIDs, stmtIDs, sourceIDs []int64
	for _, c := range list {
		userIDs = append(userIDs, c.DistributorID, c.InviteeUserID)
		if c.SourceDistributorID != nil {
			userIDs = append(userIDs, *c.SourceDistributorID)
			sourceIDs = append(sourceIDs, *c.SourceDistributorID)
		}
		if c.PlanID != nil {
			planIDs = append(planIDs, *c.PlanID)
		}
		if c.StatementID != nil {
			stmtIDs = append(stmtIDs, *c.StatementID)
		}
	}
	users, err := s.usersByID(ctx, userIDs)
	if err != nil {
		return nil, err
	}
	plans := map[int64]string{}
	if len(planIDs) > 0 {
		ps, err := s.entClient.SubscriptionPlan.Query().Where(subscriptionplan.IDIn(uniqueIDs(planIDs)...)).All(ctx)
		if err != nil {
			return nil, err
		}
		for _, p := range ps {
			plans[p.ID] = p.Name
		}
	}
	periods := map[int64]string{}
	if len(stmtIDs) > 0 {
		ss, err := s.entClient.DistributorStatement.Query().Where(distributorstatement.IDIn(uniqueIDs(stmtIDs)...)).All(ctx)
		if err != nil {
			return nil, err
		}
		for _, st := range ss {
			periods[st.ID] = st.Period
		}
	}
	sources, err := s.sourceNames(ctx, sourceIDs, users)
	if err != nil {
		return nil, err
	}
	email := func(id int64) string {
		if u := users[id]; u != nil {
			return u.Email
		}
		return ""
	}
	out := make([]CommissionView, 0, len(list))
	for _, c := range list {
		v := CommissionView{ID: c.ID, DistributorID: c.DistributorID, DistributorEmail: email(c.DistributorID),
			InviteeUserID: c.InviteeUserID, InviteeEmail: email(c.InviteeUserID), OrderID: c.OrderID, PlanID: c.PlanID,
			Tier: c.Tier, AmountUSD: c.AmountUsd, OrderCompletedAt: c.OrderCompletedAt, EligibleAt: c.EligibleAt,
			Status: c.Status, VoidReason: c.VoidReason, StatementID: c.StatementID, Role: c.Role, Kind: c.Kind}
		if c.SourceDistributorID != nil {
			v.SourceDistributorName = sources[*c.SourceDistributorID]
		}
		if mask {
			v.InviteeEmail = maskEmail(v.InviteeEmail)
			v.InviteeUserID, v.OrderID = 0, 0
		}
		if c.PlanID != nil {
			v.PlanName = plans[*c.PlanID]
		}
		if c.StatementID != nil {
			v.StatementPeriod = periods[*c.StatementID]
		}
		out = append(out, v)
	}
	return out, nil
}

// ListCommissions 按 id 倒序分页列出佣金。
func (s *DistributorService) ListCommissions(ctx context.Context, f CommissionFilter, page, pageSize int) ([]CommissionView, int, error) {
	q := s.entClient.DistributorCommission.Query()
	if f.DistributorID != nil {
		q = q.Where(distributorcommission.DistributorIDEQ(*f.DistributorID))
	}
	if f.Status != "" {
		q = q.Where(distributorcommission.StatusEQ(f.Status))
	}
	total, err := q.Clone().Count(ctx)
	if err != nil {
		return nil, 0, err
	}
	q = q.Order(dbent.Desc(distributorcommission.FieldID))
	if offset, limit := pageBounds(page, pageSize); limit > 0 {
		q = q.Offset(offset).Limit(limit)
	}
	list, err := q.All(ctx)
	if err != nil {
		return nil, 0, err
	}
	views, err := s.buildCommissionViews(ctx, list, f.ForDistributor)
	return views, total, err
}

// buildStatementViews forDistributor=true 时隐藏调整项操作人。
func (s *DistributorService) buildStatementViews(ctx context.Context, list []*dbent.DistributorStatement, forDistributor bool) ([]StatementView, error) {
	ids := make([]int64, len(list))
	for i, st := range list {
		ids[i] = st.DistributorID
	}
	users, err := s.usersByID(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]StatementView, 0, len(list))
	for _, st := range list {
		v := StatementView{ID: st.ID, DistributorID: st.DistributorID, Period: st.Period, SettleDate: st.SettleDate,
			CommissionCount: st.CommissionCount, CommissionUSD: st.CommissionUsd, AdjustmentUSD: st.AdjustmentUsd,
			TotalUSD: st.TotalUsd, Adjustments: adjustmentViews(st.Adjustments, forDistributor), Status: st.Status,
			PaidAt: st.PaidAt, BalanceRecordID: st.BalanceRecordID}
		if u := users[st.DistributorID]; u != nil {
			v.DistributorEmail = u.Email
		}
		out = append(out, v)
	}
	return out, nil
}

func adjustmentViews(list []domain.StatementAdjustment, hideBy bool) []StatementAdjustmentView {
	out := make([]StatementAdjustmentView, 0, len(list))
	for _, a := range list {
		v := StatementAdjustmentView{AmountUSD: a.AmountUSD, Reason: a.Reason, By: a.By, At: a.At}
		if hideBy {
			v.By = 0
		}
		out = append(out, v)
	}
	return out
}

// ListStatements 按 id 倒序分页列出账单；pageSize<=0 表示不分页（仅供导出使用）。
func (s *DistributorService) ListStatements(ctx context.Context, f StatementFilter, page, pageSize int) ([]StatementView, int, error) {
	q := s.entClient.DistributorStatement.Query()
	if f.DistributorID != nil {
		q = q.Where(distributorstatement.DistributorIDEQ(*f.DistributorID))
	}
	if f.Status != "" {
		q = q.Where(distributorstatement.StatusEQ(f.Status))
	}
	if f.Period != "" {
		q = q.Where(distributorstatement.PeriodEQ(f.Period))
	}
	if f.ForDistributor {
		// 结算可能留下空的 $0 未付账单，分销商端不展示。
		q = q.Where(distributorstatement.Or(distributorstatement.CommissionCountGT(0), distributorstatement.AdjustmentUsdNEQ(0)))
	}
	total, err := q.Clone().Count(ctx)
	if err != nil {
		return nil, 0, err
	}
	q = q.Order(dbent.Desc(distributorstatement.FieldID))
	if offset, limit := pageBounds(page, pageSize); limit > 0 {
		q = q.Offset(offset).Limit(limit)
	}
	list, err := q.All(ctx)
	if err != nil {
		return nil, 0, err
	}
	views, err := s.buildStatementViews(ctx, list, f.ForDistributor)
	return views, total, err
}

// GetStatement 返回账单及其明细；distributorID 非 nil 时校验归属（不属于则视为不存在），且明细邮箱脱敏。
func (s *DistributorService) GetStatement(ctx context.Context, id int64, distributorID *int64) (*StatementView, error) {
	q := s.entClient.DistributorStatement.Query().Where(distributorstatement.IDEQ(id))
	if distributorID != nil {
		q = q.Where(distributorstatement.DistributorIDEQ(*distributorID))
	}
	st, err := q.Only(ctx)
	if dbent.IsNotFound(err) {
		return nil, ErrDistributorStatementNotFound
	} else if err != nil {
		return nil, err
	}
	views, err := s.buildStatementViews(ctx, []*dbent.DistributorStatement{st}, distributorID != nil)
	if err != nil {
		return nil, err
	}
	items, err := s.entClient.DistributorCommission.Query().Where(distributorcommission.StatementIDEQ(id)).
		Order(dbent.Desc(distributorcommission.FieldID)).All(ctx)
	if err != nil {
		return nil, err
	}
	v := views[0]
	if v.Items, err = s.buildCommissionViews(ctx, items, distributorID != nil); err != nil {
		return nil, err
	}
	return &v, nil
}

// Overview 分销商端汇总；非分销商返回 IsDistributor=false。
func (s *DistributorService) Overview(ctx context.Context, userID int64) (*DistributorOverview, error) {
	d, err := s.entClient.Distributor.Get(ctx, userID)
	if dbent.IsNotFound(err) {
		return &DistributorOverview{IsDistributor: false}, nil
	} else if err != nil {
		return nil, err
	}
	views, err := s.buildDistributorViews(ctx, []*dbent.Distributor{d})
	if err != nil {
		return nil, err
	}
	v := views[0]
	st := s.LoadSettings(ctx)
	if d.ParentID != nil && v.Status == DistributorStatusActive { // 一级停用时二级一并视为停用
		active, err := s.IsActiveDistributor(ctx, userID)
		if err != nil {
			return nil, err
		}
		if !active {
			v.Status = DistributorStatusSuspended
		}
	}
	canManage := v.Level == 1 && v.Status == DistributorStatusActive
	return &DistributorOverview{IsDistributor: true, Level: v.Level, CanManageChildren: &canManage, Status: v.Status, AffCode: v.AffCode, InviteeCount: v.InviteeCount,
		ConvertedCount: v.ConvertedCount, PendingUSD: v.PendingUSD, UnpaidUSD: v.UnpaidUSD, PaidUSD: v.PaidUSD,
		LowUSD: v.EffectiveLowUSD, HighUSD: v.EffectiveHighUSD, EligibleDays: st.EligibleDays,
		Renewal: &v.EffectiveRenewal, RenewalCount: &v.renewalCount}, nil
}

// SortedDays 把日期集合转为升序切片（设置接口 DTO 使用）。
func SortedDays(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for d, ok := range m {
		if ok {
			out = append(out, d)
		}
	}
	sort.Strings(out)
	return out
}
