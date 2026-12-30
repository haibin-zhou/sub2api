package service

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// SalesActor 归属与审核操作人；Admin 为超级管理员，否则按分销商身份鉴权。
type SalesActor struct {
	ID    int64
	Admin bool
}

type salesDirectory map[int64]SalesAgent

func (s *SalesService) directory(ctx context.Context, lock bool) (salesDirectory, error) {
	list, err := s.repo.Agents(ctx, lock)
	if err != nil {
		return nil, err
	}
	dir := make(salesDirectory, len(list))
	for _, a := range list {
		dir[a.ID] = a
	}
	return dir, nil
}

// effective 生效分销商：本人启用且未删除，且（无上级或上级生效）。
func (d salesDirectory) effective(id int64) bool {
	a, ok := d[id]
	if !ok || a.Deleted || a.Status != DistributorStatusActive {
		return false
	}
	if a.ParentID == nil {
		return true
	}
	p, ok := d[*a.ParentID]
	return ok && !p.Deleted && p.Status == DistributorStatusActive
}

// manager 负责人：归属为二级时是其上级，否则是归属本人。
func (d salesDirectory) manager(owner *int64) *int64 {
	if owner == nil {
		return nil
	}
	if a, ok := d[*owner]; ok && a.ParentID != nil {
		return a.ParentID
	}
	return owner
}

func (d salesDirectory) isChildOf(id, parent int64) bool {
	a, ok := d[id]
	return ok && a.ParentID != nil && *a.ParentID == parent
}

// team 本人及其二级。
func (d salesDirectory) team(id int64) []int64 {
	out := []int64{id}
	for cid := range d {
		if d.isChildOf(cid, id) {
			out = append(out, cid)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func (d salesDirectory) inTeam(owner *int64, id int64) bool {
	return owner != nil && (*owner == id || d.isChildOf(*owner, id))
}

// name 显示名；为空时仅对管理员、本人及其上级展示邮箱。
func (d salesDirectory) name(id *int64, viewer SalesActor) string {
	if id == nil {
		return ""
	}
	a, ok := d[*id]
	if !ok {
		return fmt.Sprintf("分销商 #%d", *id)
	}
	if a.DisplayName != "" {
		return a.DisplayName
	}
	if viewer.Admin || *id == viewer.ID || d.isChildOf(*id, viewer.ID) {
		return a.Email
	}
	return fmt.Sprintf("分销商 #%d", *id)
}

// requireManager 销售经理：生效中的一级分销商。
func (d salesDirectory) requireManager(id int64) error {
	if a, ok := d[id]; !ok || a.ParentID != nil || !d.effective(id) {
		return ErrSalesForbidden
	}
	return nil
}

func sameOwner(a, b *int64) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

// OwnerAt 某时刻的归属（记佣用）。
func (s *SalesService) OwnerAt(ctx context.Context, userID int64, t time.Time) (*int64, error) {
	return s.repo.OwnerAt(ctx, userID, t)
}

// CurrentOwner 当前归属；没有归属记录的用户按「邀请人是分销商则取邀请人」。
func (s *SalesService) CurrentOwner(ctx context.Context, userID int64) (*int64, error) {
	m, err := s.repo.CurrentOwners(ctx, []int64{userID})
	if err != nil {
		return nil, err
	}
	if id, ok := m[userID]; ok {
		return &id, nil
	}
	return nil, nil
}

func (s *SalesService) resolveNewOwner(ctx context.Context, dir salesDirectory, userID int64, inviter *int64) (*int64, error) {
	if inviter == nil || *inviter == userID {
		return nil, nil
	}
	if dir.effective(*inviter) {
		return inviter, nil
	}
	owner, err := s.CurrentOwner(ctx, *inviter)
	if err != nil || owner == nil || *owner == userID || !dir.effective(*owner) {
		return nil, err
	}
	return owner, nil
}

// lockOwner 在事务内锁定归属行；没有变更记录时先按注册时间补一条初始记录。
func (s *SalesService) lockOwner(ctx context.Context, userID int64) (*int64, error) {
	fallback, err := s.CurrentOwner(ctx, userID)
	if err != nil {
		return nil, err
	}
	return s.lockOwnerFrom(ctx, userID, fallback)
}

func (s *SalesService) lockOwnerFrom(ctx context.Context, userID int64, fallback *int64) (*int64, error) {
	if _, err := s.repo.InsertOwner(ctx, userID, fallback); err != nil {
		return nil, err
	}
	owner, err := s.repo.LockOwner(ctx, userID)
	if err != nil {
		return nil, err
	}
	has, err := s.repo.HasOwnerChanges(ctx, userID)
	if err != nil || has {
		return owner, err
	}
	return owner, s.repo.AddOwnerChange(ctx, OwnerChange{UserID: userID, ToOwnerID: owner, Source: OwnerSourceMigrate, AtCreation: true})
}

func (s *SalesService) writeOwner(ctx context.Context, userID int64, from, to, actorID *int64, source, reason string) error {
	if err := s.repo.SetOwner(ctx, userID, to, actorID); err != nil {
		return err
	}
	return s.repo.AddOwnerChange(ctx, OwnerChange{UserID: userID, FromOwnerID: from, ToOwnerID: to,
		Source: source, ActorID: actorID, Reason: reason})
}

// changeLocked 事务内改归属：按锁内的当前归属复核权限，再校验目标。
func (s *SalesService) changeLocked(ctx context.Context, dir salesDirectory, actor SalesActor, userID int64, target *int64, source, reason string) error {
	current, err := s.lockOwner(ctx, userID)
	if err != nil {
		return err
	}
	if !actor.Admin && !dir.inTeam(current, actor.ID) {
		return ErrSalesCustomerNotFound
	}
	if sameOwner(current, target) {
		return nil
	}
	if a, ok := dir[userID]; ok && a.ParentID != nil {
		return ErrSalesOwnerLocked
	}
	if target == nil {
		if !actor.Admin {
			return ErrSalesOwnerInvalid
		}
	} else {
		t, ok := dir[*target]
		if !ok || !dir.effective(*target) || *target == userID || dir.isChildOf(*target, userID) {
			return ErrSalesOwnerInvalid
		}
		// 销售经理只能分给自己、自己的二级或其他一级。
		if !actor.Admin && t.ParentID != nil && *t.ParentID != actor.ID {
			return ErrSalesOwnerInvalid
		}
	}
	return s.writeOwner(ctx, userID, current, target, &actor.ID, source, reason)
}

// customer 只允许操作 role=user 且未删除的用户。
func (s *SalesService) customer(ctx context.Context, userID int64, lock bool) (*SalesUser, error) {
	u, err := s.repo.GetUser(ctx, userID, lock)
	if err != nil {
		return nil, err
	}
	if u == nil || u.Role != RoleUser {
		return nil, ErrSalesCustomerNotFound
	}
	return u, nil
}

// ChangeOwner 改归属（销售经理或超级管理员）。
func (s *SalesService) ChangeOwner(ctx context.Context, actor SalesActor, userID int64, target *int64, reason string) error {
	source := OwnerSourceManager
	if actor.Admin {
		source = OwnerSourceAdmin
	}
	reason = truncateRunes(strings.TrimSpace(reason), salesReasonMaxRunes)
	err := s.repo.WithTx(ctx, func(ctx context.Context) error {
		dir, err := s.directory(ctx, true)
		if err != nil {
			return err
		}
		if !actor.Admin {
			if err := dir.requireManager(actor.ID); err != nil {
				return err
			}
		}
		if _, err := s.customer(ctx, userID, false); err != nil {
			return err
		}
		return s.changeLocked(ctx, dir, actor, userID, target, source, reason)
	})
	if err == nil {
		slog.Info("sales: owner changed", "actor_id", actor.ID, "user_id", userID, "owner_id", target)
	}
	return err
}

type OwnerFailure struct {
	UserID  int64  `json:"user_id"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type BatchOwnerResult struct {
	Updated int            `json:"updated"`
	Failed  []OwnerFailure `json:"failed"`
}

// ChangeOwnerBatch 管理员批量改归属，逐个处理。
func (s *SalesService) ChangeOwnerBatch(ctx context.Context, adminID int64, userIDs []int64, target *int64, reason string) (*BatchOwnerResult, error) {
	if len(userIDs) == 0 || len(userIDs) > salesBatchLimit {
		return nil, ErrSalesBatchInvalid
	}
	res := &BatchOwnerResult{Failed: []OwnerFailure{}}
	for _, id := range uniqueIDs(userIDs) {
		if err := s.ChangeOwner(ctx, SalesActor{ID: adminID, Admin: true}, id, target, reason); err != nil {
			code, msg := infraerrors.Reason(err), infraerrors.Message(err)
			if code == "" {
				slog.Error("sales: change owner failed", "user_id", id, "error", err)
				code, msg = "INTERNAL_ERROR", "internal error"
			}
			res.Failed = append(res.Failed, OwnerFailure{UserID: id, Code: code, Message: msg})
			continue
		}
		res.Updated++
	}
	return res, nil
}

// AssignIfUnowned 管理员补绑邀请人后，当前无归属则同时设归属。
func (s *SalesService) AssignIfUnowned(ctx context.Context, userID, ownerID int64) error {
	return s.repo.WithTx(ctx, func(ctx context.Context) error {
		dir, err := s.directory(ctx, true)
		if err != nil {
			return err
		}
		u, err := s.repo.GetUser(ctx, userID, false)
		if err != nil || u == nil || u.Role != RoleUser || !dir.effective(ownerID) {
			return err
		}
		if a, ok := dir[userID]; ok && a.ParentID != nil {
			return nil
		}
		// 补绑前没有邀请人，没有归属行的用户此前即无归属。
		current, err := s.lockOwnerFrom(ctx, userID, nil)
		if err != nil || current != nil {
			return err
		}
		return s.writeOwner(ctx, userID, nil, &ownerID, nil, OwnerSourceAdmin, "bind invitee")
	})
}

type CustomerItem struct {
	UserID         int64               `json:"user_id"`
	Email          string              `json:"email"`
	EmailMasked    bool                `json:"email_masked"`
	Wechat         string              `json:"wechat"`
	Status         string              `json:"status"`
	RegisteredAt   time.Time           `json:"registered_at"`
	OwnerID        *int64              `json:"owner_id"`
	OwnerName      string              `json:"owner_name"`
	ManagerID      *int64              `json:"manager_id"`
	ManagerName    string              `json:"manager_name"`
	CanChangeOwner bool                `json:"can_change_owner"`
	PaidOrders     int                 `json:"paid_orders"`
	PaidTotalHKD   float64             `json:"paid_total_hkd"`
	LastPaidAt     *time.Time          `json:"last_paid_at"`
	Subscriptions  []SalesSubscription `json:"subscriptions"`
}

type CustomerQuery struct {
	OwnerID    *int64
	Unassigned bool
	Keyword    string
	Page       int
	PageSize   int
}

// ListCustomers 管理员看全部；销售经理看自己与二级名下（二级名下脱敏）；二级只看自己的。
func (s *SalesService) ListCustomers(ctx context.Context, actor SalesActor, q CustomerQuery) ([]CustomerItem, int, error) {
	return s.listCustomers(ctx, actor, q, 0)
}

func (s *SalesService) listCustomers(ctx context.Context, actor SalesActor, q CustomerQuery, userID int64) ([]CustomerItem, int, error) {
	dir, err := s.directory(ctx, false)
	if err != nil {
		return nil, 0, err
	}
	f := SalesListFilter{Keyword: strings.TrimSpace(q.Keyword), Unassigned: q.Unassigned, UserID: userID,
		Page: q.Page, PageSize: q.PageSize}
	if actor.Admin {
		if q.OwnerID != nil {
			f.OwnerIDs = dir.team(*q.OwnerID)
		}
	} else {
		if !dir.effective(actor.ID) {
			return nil, 0, ErrSalesForbidden
		}
		f.OwnerIDs, f.FuzzyOwnerID, f.Unassigned = dir.team(actor.ID), &actor.ID, false
		if q.OwnerID != nil {
			f.OwnerIDs = []int64{}
			if dir.inTeam(q.OwnerID, actor.ID) {
				f.OwnerIDs = []int64{*q.OwnerID}
			}
		}
	}
	rows, total, err := s.repo.ListCustomers(ctx, f)
	if err != nil {
		return nil, 0, err
	}
	ids := make([]int64, len(rows))
	for i := range rows {
		ids[i] = rows[i].UserID
	}
	subs, err := s.repo.Subscriptions(ctx, ids)
	if err != nil {
		return nil, 0, err
	}
	out := make([]CustomerItem, 0, len(rows))
	for _, r := range rows {
		manager := dir.manager(r.OwnerID)
		v := CustomerItem{UserID: r.UserID, Email: r.Email, Wechat: r.Wechat, Status: r.Status, RegisteredAt: r.RegisteredAt,
			OwnerID: r.OwnerID, OwnerName: dir.name(r.OwnerID, actor), ManagerID: manager, ManagerName: dir.name(manager, actor),
			PaidOrders: r.PaidOrders, PaidTotalHKD: roundAmount(r.PaidTotal), LastPaidAt: r.LastPaidAt,
			Subscriptions: subs[r.UserID]}
		if v.Subscriptions == nil {
			v.Subscriptions = []SalesSubscription{}
		}
		a, isAgent := dir[r.UserID]
		locked := isAgent && a.ParentID != nil
		v.CanChangeOwner = !locked && (actor.Admin || dir.requireManager(actor.ID) == nil)
		if !actor.Admin && (r.OwnerID == nil || *r.OwnerID != actor.ID) {
			v.Email, v.EmailMasked, v.Wechat = maskEmail(r.Email), true, ""
		}
		out = append(out, v)
	}
	return out, total, nil
}

// Customer 改归属后的单条结果；已不在可见范围返回 nil。
func (s *SalesService) Customer(ctx context.Context, actor SalesActor, userID int64) (*CustomerItem, error) {
	list, _, err := s.listCustomers(ctx, actor, CustomerQuery{Page: 1, PageSize: 1}, userID)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

type OwnerOption struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Level  int    `json:"level"`
	IsSelf bool   `json:"is_self"`
	IsMine bool   `json:"is_mine"`
}

func agentLevel(a SalesAgent) int {
	if a.ParentID != nil {
		return 2
	}
	return 1
}

// OwnerOptions 分销商端可选目标：本人、自己的二级、其他一级（仅生效中）；二级只返回本人。
func (s *SalesService) OwnerOptions(ctx context.Context, userID int64) ([]OwnerOption, error) {
	dir, err := s.directory(ctx, false)
	if err != nil {
		return nil, err
	}
	me, ok := dir[userID]
	if !ok || !dir.effective(userID) {
		return nil, ErrSalesForbidden
	}
	viewer := SalesActor{ID: userID}
	out := []OwnerOption{}
	for id, a := range dir {
		self, mine := id == userID, id == userID || dir.isChildOf(id, userID)
		if !dir.effective(id) || (!self && (me.ParentID != nil || (!mine && a.ParentID != nil))) {
			continue
		}
		id := id
		out = append(out, OwnerOption{ID: id, Name: dir.name(&id, viewer), Level: agentLevel(a), IsSelf: self, IsMine: mine})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

type SalesOwner struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Email    string `json:"email"`
	Level    int    `json:"level"`
	ParentID *int64 `json:"parent_id"`
	Status   string `json:"status"`
}

// Owners 管理员端全部分销商。
func (s *SalesService) Owners(ctx context.Context) ([]SalesOwner, error) {
	dir, err := s.directory(ctx, false)
	if err != nil {
		return nil, err
	}
	out := []SalesOwner{}
	for id, a := range dir {
		if a.Deleted {
			continue
		}
		id := id
		status := a.Status
		if !dir.effective(id) {
			status = DistributorStatusSuspended
		}
		out = append(out, SalesOwner{ID: id, Name: dir.name(&id, SalesActor{Admin: true}), Email: a.Email,
			Level: agentLevel(a), ParentID: a.ParentID, Status: status})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

type OwnerRef struct {
	OwnerID     int64  `json:"owner_id"`
	OwnerName   string `json:"owner_name"`
	ManagerID   int64  `json:"manager_id"`
	ManagerName string `json:"manager_name"`
}

// OwnerMap 批量查询归属；无归属的不返回。
func (s *SalesService) OwnerMap(ctx context.Context, userIDs []int64) (map[int64]OwnerRef, error) {
	if len(userIDs) > salesBatchLimit {
		return nil, ErrSalesBatchInvalid
	}
	out := map[int64]OwnerRef{}
	owners, err := s.repo.CurrentOwners(ctx, userIDs)
	if err != nil {
		return nil, err
	}
	dir, err := s.directory(ctx, false)
	if err != nil {
		return nil, err
	}
	admin := SalesActor{Admin: true}
	for uid, owner := range owners {
		owner := owner
		m := dir.manager(&owner)
		out[uid] = OwnerRef{OwnerID: owner, OwnerName: dir.name(&owner, admin), ManagerID: *m, ManagerName: dir.name(m, admin)}
	}
	return out, nil
}

// OwnerChanges 归属变更记录（管理员）。
func (s *SalesService) OwnerChanges(ctx context.Context, userID int64) ([]OwnerChange, error) {
	list, err := s.repo.ListOwnerChanges(ctx, userID)
	if err != nil {
		return nil, err
	}
	dir, err := s.directory(ctx, false)
	if err != nil {
		return nil, err
	}
	var actors []int64
	for _, c := range list {
		if c.ActorID != nil {
			actors = append(actors, *c.ActorID)
		}
	}
	emails, err := s.repo.UserEmails(ctx, actors)
	if err != nil {
		return nil, err
	}
	admin := SalesActor{Admin: true}
	for i := range list {
		c := &list[i]
		c.FromName, c.ToName = dir.name(c.FromOwnerID, admin), dir.name(c.ToOwnerID, admin)
		if c.ActorID != nil {
			if c.ActorName = dir[*c.ActorID].DisplayName; c.ActorName == "" {
				c.ActorName = emails[*c.ActorID]
			}
		}
	}
	return list, nil
}

type SalesContact struct {
	Name     string `json:"name,omitempty"`
	Wechat   string `json:"wechat"`
	WechatQR string `json:"wechat_qr"`
}

// MyContact / SaveMyContact 销售经理的微信联系方式。
func (s *SalesService) MyContact(ctx context.Context, userID int64) (*SalesContact, error) {
	dir, err := s.directory(ctx, false)
	if err != nil {
		return nil, err
	}
	if err := dir.requireManager(userID); err != nil {
		return nil, err
	}
	w, qr, err := s.repo.Contact(ctx, userID)
	if err != nil {
		return nil, err
	}
	return &SalesContact{Wechat: w, WechatQR: qr}, nil
}

func (s *SalesService) SaveMyContact(ctx context.Context, userID int64, in SalesContact) (*SalesContact, error) {
	if _, err := s.MyContact(ctx, userID); err != nil {
		return nil, err
	}
	in.Name, in.Wechat = "", strings.TrimSpace(in.Wechat)
	if len([]rune(in.Wechat)) > salesWechatMaxRunes || !validWechatQR(in.WechatQR) {
		return nil, ErrSalesSettingsInvalid
	}
	if err := s.repo.SaveContact(ctx, userID, in.Wechat, in.WechatQR); err != nil {
		return nil, err
	}
	slog.Info("sales: contact saved", "actor_id", userID)
	return &in, nil
}
