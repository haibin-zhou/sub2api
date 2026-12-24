//go:build integration

package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

var seatSeq int

type seatEnv struct {
	t        *testing.T
	ctx      context.Context
	client   *dbent.Client
	repo     service.SeatPoolRepository
	svc      *service.SeatPoolService
	settings service.SettingRepository
	idle     map[string]*service.Group
	proxy    *service.Proxy

	groups, accounts []int64
}

func newSeatEnv(t *testing.T) *seatEnv {
	t.Helper()
	e := &seatEnv{t: t, ctx: context.Background(), client: integrationEntClient, idle: map[string]*service.Group{}}
	e.repo = NewSeatPoolRepository(e.client, integrationDB)
	e.settings = NewSettingRepository(e.client)
	e.svc = service.NewSeatPoolService(e.repo, e.settings)
	e.proxy = mustCreateProxy(t, e.client, &service.Proxy{Name: e.unique("proxy"), Password: "proxy-secret"})
	for _, tier := range service.SeatTiers {
		e.idle[tier] = e.group(service.IdleGroupName(tier))
	}
	e.mode("on")
	t.Cleanup(func() {
		e.mode("off")
		// 仅清理本测试自建数据（一次性测试库）。
		e.exec(`DELETE FROM account_groups WHERE account_id = ANY($1) OR group_id = ANY($2)`, pqInts(e.accounts), pqInts(e.groups))
		e.exec(`UPDATE accounts SET deleted_at = NOW() WHERE id = ANY($1)`, pqInts(e.accounts))
		e.exec(`UPDATE user_subscriptions SET deleted_at = NOW() WHERE group_id = ANY($1) AND deleted_at IS NULL`, pqInts(e.groups))
		e.exec(`UPDATE groups SET deleted_at = NOW() WHERE id = ANY($1)`, pqInts(e.groups))
		e.exec(`UPDATE seat_reclaims SET status = 'manual' WHERE group_id = ANY($1) AND status = 'open'`, pqInts(e.groups))
	})
	return e
}

func pqInts(ids []int64) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = fmt.Sprint(id)
	}
	return "{" + strings.Join(parts, ",") + "}"
}

func (e *seatEnv) unique(prefix string) string {
	seatSeq++
	return fmt.Sprintf("%s-%d-%d", prefix, time.Now().UnixNano(), seatSeq)
}

func (e *seatEnv) exec(query string, args ...any) {
	e.t.Helper()
	_, err := integrationDB.ExecContext(e.ctx, query, args...)
	require.NoError(e.t, err, query)
}

func (e *seatEnv) scalar(query string, args ...any) int {
	e.t.Helper()
	var n int
	require.NoError(e.t, integrationDB.QueryRowContext(e.ctx, query, args...).Scan(&n), query)
	return n
}

func (e *seatEnv) mode(m string) {
	require.NoError(e.t, e.settings.Set(e.ctx, service.SettingKeySeatReclaimMode, m))
}

func (e *seatEnv) group(name string, mut ...func(*service.Group)) *service.Group {
	g := &service.Group{Name: name, IsExclusive: true, SubscriptionType: service.SubscriptionTypeSubscription, RateMultiplier: 1}
	for _, m := range mut {
		m(g)
	}
	mustCreateGroup(e.t, e.client, g)
	e.groups = append(e.groups, g.ID)
	return g
}

func (e *seatEnv) account(mut func(*service.Account), groupIDs ...int64) int64 {
	notes := "old note"
	a := &service.Account{Name: e.unique("acc"), ProxyID: &e.proxy.ID, Notes: &notes, Concurrency: 7, Priority: 33,
		Credentials: map[string]any{"access_token": "super-secret-token"}}
	if mut != nil {
		mut(a)
	}
	mustCreateAccount(e.t, e.client, a)
	e.accounts = append(e.accounts, a.ID)
	e.exec(`UPDATE accounts SET notes = $2 WHERE id = $1`, a.ID, *a.Notes)
	for _, gid := range groupIDs {
		e.bind(a.ID, gid)
	}
	return a.ID
}

func (e *seatEnv) pooled(tier string, mut ...func(*service.Account)) int64 {
	var m func(*service.Account)
	if len(mut) > 0 {
		m = mut[0]
	}
	return e.account(m, e.idle[tier].ID)
}

func (e *seatEnv) bind(accountID, groupID int64) {
	e.exec(`INSERT INTO account_groups (account_id, group_id, priority, created_at) VALUES ($1, $2, 1, NOW())`, accountID, groupID)
}

func (e *seatEnv) unbind(accountID, groupID int64) {
	e.exec(`DELETE FROM account_groups WHERE account_id = $1 AND group_id = $2`, accountID, groupID)
}

func (e *seatEnv) accountsOf(groupID int64) []int64 {
	ids, err := seatScanIDs(e.ctx, integrationDB, `SELECT account_id FROM account_groups WHERE group_id = $1 ORDER BY account_id`, groupID)
	require.NoError(e.t, err)
	return ids
}

func (e *seatEnv) notes(accountID int64) string {
	var n string
	require.NoError(e.t, integrationDB.QueryRowContext(e.ctx, `SELECT COALESCE(notes, '') FROM accounts WHERE id = $1`, accountID).Scan(&n))
	return n
}

// seat 建一个客户席位分组 + 订阅 + n 个账号。
func (e *seatEnv) seat(plan string, n int, expiresIn time.Duration) (*service.Group, *service.User, int64, []int64) {
	email := e.unique("cust") + "@example.com"
	u := mustCreateUser(e.t, e.client, &service.User{Email: email})
	g := e.group(plan + ":" + email)
	sub := e.subscribe(u.ID, g.ID, expiresIn)
	var ids []int64
	for range n {
		ids = append(ids, e.account(nil, g.ID))
	}
	return g, u, sub, ids
}

func (e *seatEnv) subscribe(userID, groupID int64, expiresIn time.Duration) int64 {
	status := service.SubscriptionStatusActive
	if expiresIn <= 0 {
		status = service.SubscriptionStatusExpired
	}
	s, err := e.client.UserSubscription.Create().SetUserID(userID).SetGroupID(groupID).
		SetStartsAt(time.Now().Add(-30 * 24 * time.Hour)).SetExpiresAt(time.Now().Add(expiresIn)).SetStatus(status).
		SetAssignedAt(time.Now()).Save(e.ctx)
	require.NoError(e.t, err)
	return s.ID
}

var seatExpirySeq int

// expire 每次给出不同的到期时刻，模拟一个新周期。
func (e *seatEnv) expire(subID int64) {
	seatExpirySeq++
	e.exec(`UPDATE user_subscriptions SET expires_at = $2, status = 'expired' WHERE id = $1`,
		subID, time.Now().Add(-time.Hour+time.Duration(seatExpirySeq)*time.Second))
}

func (e *seatEnv) renew(subID int64) {
	e.exec(`UPDATE user_subscriptions SET expires_at = NOW() + INTERVAL '30 days', status = 'active' WHERE id = $1`, subID)
}

func (e *seatEnv) reclaim() { require.NoError(e.t, e.svc.ReclaimDue(e.ctx)) }

func (e *seatEnv) allocate(groupID int64) int {
	n, err := e.svc.AllocateForGroup(e.ctx, groupID)
	require.NoError(e.t, err)
	return n
}

func (e *seatEnv) rows(groupID int64, status string) int {
	return e.scalar(`SELECT COUNT(*) FROM seat_reclaims WHERE group_id = $1 AND status = $2`, groupID, status)
}

func (e *seatEnv) order(userID, groupID int64, status string, paidAt *time.Time) *dbent.PaymentOrder {
	c := e.client.PaymentOrder.Create().
		SetUserID(userID).SetUserEmail("x@example.com").SetUserName("x").
		SetAmount(10).SetPayAmount(10).SetFeeRate(0).SetRechargeCode(e.unique("code")).SetOutTradeNo(e.unique("out")).
		SetPaymentType("alipay").SetPaymentTradeNo("trade").SetOrderType("subscription").
		SetSubscriptionGroupID(groupID).SetSubscriptionDays(30).SetStatus(status).
		SetExpiresAt(time.Now().Add(time.Hour)).SetClientIP("127.0.0.1").SetSrcHost("example.com")
	if paidAt != nil {
		c.SetPaidAt(*paidAt)
	}
	o, err := c.Save(e.ctx)
	require.NoError(e.t, err)
	return o
}

func TestSeatPoolReclaimBasic(t *testing.T) {
	e := newSeatEnv(t)
	g, u, sub, ids := e.seat("Standard", 1, -time.Hour)
	pg, _, _, premium := e.seat("Premium", 1, -time.Hour)
	key := &service.APIKey{UserID: u.ID, Key: e.unique("sk"), Name: "k", GroupID: &g.ID}
	mustCreateApiKey(t, e.client, key)
	outboxBefore := e.scalar(`SELECT COALESCE(MAX(id), 0) FROM scheduler_outbox`)
	e.seat("Standard", 1, time.Hour) // 未到期，不计入「已到期未回收」
	before, err := e.svc.Overview(e.ctx)
	require.NoError(t, err)
	require.GreaterOrEqual(t, before.Summary.Expired, 2)

	e.reclaim()

	after, err := e.svc.Overview(e.ctx)
	require.NoError(t, err)
	require.Equal(t, before.Summary.Total, after.Summary.Total)
	require.Equal(t, before.Summary.Expired-2, after.Summary.Expired)
	require.Equal(t, before.Summary.InUse-2, after.Summary.InUse)
	require.Equal(t, before.Summary.Available+2, after.Summary.Available)

	require.Empty(t, e.accountsOf(g.ID))
	require.Equal(t, ids, e.accountsOf(e.idle["standard"].ID))
	require.Equal(t, premium, e.accountsOf(e.idle["premium"].ID))
	require.Empty(t, e.accountsOf(pg.ID))
	require.Equal(t, "", e.notes(ids[0]))
	require.Equal(t, 1, e.rows(g.ID, "open"))
	require.Equal(t, 1, e.scalar(`SELECT COUNT(*) FROM seat_reclaims WHERE group_id=$1 AND previous_notes='old note' AND tier='standard' AND subscription_id=$2 AND account_id=$3`, g.ID, sub, ids[0]))
	// 账号配置、Key、订阅都不动
	require.Equal(t, 1, e.scalar(`SELECT COUNT(*) FROM accounts WHERE id=$1 AND proxy_id=$2 AND concurrency=7 AND priority=33 AND status='active' AND schedulable AND deleted_at IS NULL AND credentials->>'access_token'='super-secret-token'`, ids[0], e.proxy.ID))
	require.Equal(t, 1, e.scalar(`SELECT COUNT(*) FROM api_keys WHERE id=$1 AND group_id=$2 AND deleted_at IS NULL`, key.ID, g.ID))
	require.Equal(t, 1, e.scalar(`SELECT COUNT(*) FROM user_subscriptions WHERE id=$1 AND group_id=$2 AND deleted_at IS NULL`, sub, g.ID))

	var payload []byte
	require.NoError(t, integrationDB.QueryRow(`SELECT payload FROM scheduler_outbox WHERE id > $1 AND account_id = $2 AND event_type = $3`,
		outboxBefore, ids[0], service.SchedulerOutboxEventAccountGroupsChanged).Scan(&payload))
	var decoded struct {
		GroupIDs []int64 `json:"group_ids"`
	}
	require.NoError(t, json.Unmarshal(payload, &decoded))
	require.ElementsMatch(t, []int64{g.ID, e.idle["standard"].ID}, decoded.GroupIDs)

	// 重复执行不重复回收
	e.reclaim()
	require.Equal(t, 1, e.rows(g.ID, "open"))
	require.Equal(t, 1, e.scalar(`SELECT COUNT(*) FROM seat_reclaims WHERE group_id=$1`, g.ID))
}

func TestSeatPoolReclaimCandidateConditions(t *testing.T) {
	e := newSeatEnv(t)
	past := time.Now().Add(-time.Hour)
	email := func() string { return e.unique("c") + "@example.com" }
	type tc struct {
		name    string
		group   string
		mut     func(*service.Group)
		setup   func(userID, groupID int64)
		noSub   bool
		reclaim bool
	}
	cases := []tc{
		{name: "baseline", reclaim: true},
		{name: "double seat name", group: "Standard x 2:" + email(), reclaim: true},
		{name: "not exclusive", mut: func(g *service.Group) { g.IsExclusive = false }},
		{name: "standard type", mut: func(g *service.Group) { g.SubscriptionType = service.SubscriptionTypeStandard }},
		{name: "not anthropic", mut: func(g *service.Group) { g.Platform = service.PlatformOpenAI }},
		{name: "unknown tier", group: "Gold:" + email()},
		{name: "compact tier typo", group: "Standardx2:" + email()},
		{name: "placeholder", group: "Standard x 3"},
		{name: "idle-like", group: "Idle:Other"},
		{name: "no subscription", noSub: true},
		{name: "only revoked expired", noSub: true, setup: func(u, g int64) {
			id := e.subscribe(u, g, -time.Hour)
			e.exec(`UPDATE user_subscriptions SET deleted_at = NOW() WHERE id = $1`, id)
		}},
		{name: "other unexpired", setup: func(_, g int64) {
			e.subscribe(mustCreateUser(t, e.client, &service.User{Email: email()}).ID, g, time.Hour)
		}},
		{name: "suspended unexpired", setup: func(_, g int64) {
			id := e.subscribe(mustCreateUser(t, e.client, &service.User{Email: email()}).ID, g, time.Hour)
			e.exec(`UPDATE user_subscriptions SET status = 'suspended' WHERE id = $1`, id)
		}},
		{name: "revoked unexpired does not block", reclaim: true, setup: func(_, g int64) {
			id := e.subscribe(mustCreateUser(t, e.client, &service.User{Email: email()}).ID, g, time.Hour)
			e.exec(`UPDATE user_subscriptions SET deleted_at = NOW() WHERE id = $1`, id)
		}},
		{name: "paid order", setup: func(u, g int64) { e.order(u, g, service.OrderStatusPaid, &past) }},
		{name: "recharging order", setup: func(u, g int64) { e.order(u, g, service.OrderStatusRecharging, &past) }},
		{name: "paid failed order", setup: func(u, g int64) { e.order(u, g, service.OrderStatusFailed, &past) }},
		{name: "unpaid failed order", reclaim: true, setup: func(u, g int64) { e.order(u, g, service.OrderStatusFailed, nil) }},
		{name: "completed and pending orders", reclaim: true, setup: func(u, g int64) {
			e.order(u, g, service.OrderStatusCompleted, &past)
			e.order(u, g, service.OrderStatusPending, nil)
		}},
	}
	groups := map[string]int64{}
	for _, c := range cases {
		name := c.group
		if name == "" {
			name = "Standard:" + email()
		}
		var muts []func(*service.Group)
		if c.mut != nil {
			muts = append(muts, c.mut)
		}
		g := e.group(name, muts...)
		u := mustCreateUser(t, e.client, &service.User{Email: email()})
		if !c.noSub {
			e.subscribe(u.ID, g.ID, -time.Hour)
		}
		if c.setup != nil {
			c.setup(u.ID, g.ID)
		}
		e.account(nil, g.ID)
		groups[c.name] = g.ID
	}
	e.reclaim()
	for _, c := range cases {
		id := groups[c.name]
		if c.reclaim {
			require.Emptyf(t, e.accountsOf(id), "%s should be reclaimed", c.name)
			require.Equalf(t, 1, e.rows(id, "open"), c.name)
		} else {
			require.Lenf(t, e.accountsOf(id), 1, "%s must keep its account", c.name)
			require.Zerof(t, e.scalar(`SELECT COUNT(*) FROM seat_reclaims WHERE group_id=$1`, id), c.name)
			// 锁内复核同样拒绝
			res, err := e.repo.ReclaimGroup(e.ctx, id, time.Now(), false)
			require.NoError(t, err)
			require.Zerof(t, res.Reclaimed, c.name)
		}
	}
}

func TestSeatPoolAccountBoundElsewhere(t *testing.T) {
	e := newSeatEnv(t)
	g, _, sub, ids := e.seat("Standard", 1, -time.Hour)
	other := e.group(e.unique("shared"))
	e.bind(ids[0], other.ID)
	spare := e.pooled("standard")
	e.bind(spare, other.ID) // 池中多分组账号不可分配

	e.reclaim()
	require.Empty(t, e.accountsOf(g.ID))
	require.Equal(t, []int64{spare}, e.accountsOf(e.idle["standard"].ID))
	require.Contains(t, e.accountsOf(other.ID), ids[0])
	require.Equal(t, "old note", e.notes(ids[0]))
	require.Equal(t, 1, e.rows(g.ID, "open"))

	e.renew(sub)
	require.Zero(t, e.allocate(g.ID))
	require.Equal(t, 1, e.rows(g.ID, "open"))
}

func TestSeatPoolIdleGroupProblems(t *testing.T) {
	e := newSeatEnv(t)
	g, _, _, _ := e.seat("Standard", 1, -time.Hour)
	pg, _, _, _ := e.seat("Premium", 1, -time.Hour)
	e.exec(`UPDATE groups SET status = 'disabled' WHERE id = $1`, e.idle["standard"].ID)
	e.reclaim()
	require.Len(t, e.accountsOf(g.ID), 1, "invalid idle group: tier untouched")
	require.Empty(t, e.accountsOf(pg.ID), "other tier unaffected")

	o, err := e.svc.Overview(e.ctx)
	require.NoError(t, err)
	require.Equal(t, "invalid", o.Tiers[0].Problem)
	require.Zero(t, o.Tiers[0].Available)

	e.exec(`UPDATE groups SET name = $2 WHERE id = $1`, e.idle["standard"].ID, e.unique("renamed"))
	e.reclaim()
	require.Len(t, e.accountsOf(g.ID), 1)
	o, err = e.svc.Overview(e.ctx)
	require.NoError(t, err)
	require.Equal(t, "missing", o.Tiers[0].Problem)
	require.Nil(t, o.Tiers[0].GroupID)
	require.Equal(t, "Idle:Standard", o.Tiers[0].GroupName)

	free := e.account(nil)
	_, err = e.svc.MoveToPool(e.ctx, free, "standard")
	require.ErrorContains(t, err, "unavailable")
}

func TestSeatPoolModesOffAndDryRun(t *testing.T) {
	e := newSeatEnv(t)
	g, _, sub, ids := e.seat("Standard", 2, -time.Hour)
	outbox := e.scalar(`SELECT COALESCE(MAX(id), 0) FROM scheduler_outbox`)
	unchanged := func() {
		require.Equal(t, ids, e.accountsOf(g.ID))
		require.Equal(t, "old note", e.notes(ids[0]))
		require.Equal(t, outbox, e.scalar(`SELECT COALESCE(MAX(id), 0) FROM scheduler_outbox`))
	}
	e.mode("off")
	e.reclaim()
	unchanged()
	require.Zero(t, e.scalar(`SELECT COUNT(*) FROM seat_reclaims WHERE group_id=$1`, g.ID))

	e.mode("dry_run")
	e.reclaim()
	e.reclaim()
	unchanged()
	require.Equal(t, 2, e.rows(g.ID, "dry_run"))
	require.Equal(t, 2, e.scalar(`SELECT COUNT(*) FROM seat_reclaims WHERE group_id=$1`, g.ID))

	// 演练记录不影响正式执行
	e.mode("on")
	e.reclaim()
	require.Empty(t, e.accountsOf(g.ID))
	require.Equal(t, 2, e.rows(g.ID, "open"))
	require.Equal(t, 2, e.rows(g.ID, "dry_run"))

	// 切回 off：停止分配，已回收的保持在池中
	e.renew(sub)
	for _, m := range []string{"off", "dry_run", "garbage"} {
		e.mode(m)
		require.Zero(t, e.allocate(g.ID), m)
		require.NoError(t, e.svc.AllocatePending(e.ctx))
		e.svc.OnSubscriptionPaid(e.ctx, g.ID)
	}
	require.Empty(t, e.accountsOf(g.ID))
}

func TestSeatPoolTwoCyclesSystemRefill(t *testing.T) {
	e := newSeatEnv(t)
	g, u, sub, ids := e.seat("Standard", 1, -time.Hour)
	e.reclaim()
	// 原账号已不可用，系统补另一个
	e.exec(`UPDATE accounts SET status = 'error' WHERE id = $1`, ids[0])
	spare := e.pooled("standard")
	e.renew(sub)
	require.Equal(t, 1, e.allocate(g.ID))
	require.Equal(t, []int64{spare}, e.accountsOf(g.ID))
	require.Equal(t, "Standard / "+u.Email, e.notes(spare))
	require.Zero(t, e.allocate(g.ID))

	e.expire(sub)
	e.reclaim()
	require.Empty(t, e.accountsOf(g.ID))
	require.Equal(t, 1, e.rows(g.ID, "open"))
	e.renew(sub)
	require.Equal(t, 1, e.allocate(g.ID))
	require.Equal(t, []int64{spare}, e.accountsOf(g.ID), "this cycle's original account")
	require.Zero(t, e.rows(g.ID, "open"))
}

func TestSeatPoolTwoCyclesAdminRefill(t *testing.T) {
	e := newSeatEnv(t)
	g, _, sub, ids := e.seat("Standard", 1, -time.Hour)
	spare := e.pooled("standard")
	e.reclaim()
	e.renew(sub)
	require.Equal(t, 1, e.allocate(g.ID))
	require.Equal(t, ids, e.accountsOf(g.ID), "original preferred")

	// 第二周期：管理员手动绑回上一周期系统分配过的账号
	e.expire(sub)
	e.reclaim()
	e.renew(sub)
	e.unbind(ids[0], e.idle["standard"].ID)
	e.bind(ids[0], g.ID)

	o, err := e.svc.Overview(e.ctx)
	require.NoError(t, err)
	require.False(t, slices.ContainsFunc(o.Pending, func(p service.SeatPending) bool { return p.GroupID == g.ID }))

	require.Zero(t, e.allocate(g.ID))
	require.Equal(t, ids, e.accountsOf(g.ID))
	require.Contains(t, e.accountsOf(e.idle["standard"].ID), spare)
	require.Zero(t, e.rows(g.ID, "open"))
	require.Equal(t, 1, e.rows(g.ID, "manual"))

	// 手动绑回后又清空：不再补
	e.unbind(ids[0], g.ID)
	require.Zero(t, e.allocate(g.ID))
	require.NoError(t, e.svc.AllocatePending(e.ctx))
	require.Empty(t, e.accountsOf(g.ID))
}

func TestSeatPoolManualRebindWhileStillExpired(t *testing.T) {
	e := newSeatEnv(t)
	g, _, sub, _ := e.seat("Standard", 1, -time.Hour)
	e.reclaim()
	other := e.account(nil, g.ID) // 到期期间管理员又绑了别的账号
	e.reclaim()
	require.Empty(t, e.accountsOf(g.ID))
	require.Equal(t, 1, e.rows(g.ID, "open"), "one seat must stay one")
	// 同一账号在同一到期周期被绑回后再次回收
	e.unbind(other, e.idle["standard"].ID)
	e.bind(other, g.ID)
	e.reclaim()
	require.Empty(t, e.accountsOf(g.ID))
	require.Equal(t, 1, e.rows(g.ID, "open"))
	e.renew(sub)
	require.Equal(t, 1, e.allocate(g.ID))
	require.Len(t, e.accountsOf(g.ID), 1)
}

func TestSeatPoolMultiSeatPartialAndCarryOver(t *testing.T) {
	e := newSeatEnv(t)
	g, u, sub, ids := e.seat("Standard x 2", 2, -time.Hour)
	e.reclaim()
	e.exec(`UPDATE accounts SET status = 'disabled' WHERE id = ANY($1)`, pqInts(ids))
	first := e.pooled("standard")
	e.renew(sub)
	require.Equal(t, 1, e.allocate(g.ID), "pool only has one")
	require.Equal(t, 1, e.rows(g.ID, "open"))
	o, err := e.svc.Overview(e.ctx)
	require.NoError(t, err)
	i := slices.IndexFunc(o.Pending, func(p service.SeatPending) bool { return p.GroupID == g.ID })
	require.GreaterOrEqual(t, i, 0)
	require.Equal(t, 1, o.Pending[i].Missing)
	require.Equal(t, u.Email, o.Pending[i].UserEmail)
	require.Equal(t, "standard", o.Pending[i].Tier)

	// 缺一个的情况下再次到期、续费：仍应是 2 个席位
	e.expire(sub)
	e.reclaim()
	require.Equal(t, 2, e.rows(g.ID, "open"))
	e.renew(sub)
	require.Equal(t, 1, e.allocate(g.ID))
	second := e.pooled("standard")
	require.Equal(t, 1, e.allocate(g.ID), "second seat still filled later")
	require.ElementsMatch(t, []int64{first, second}, e.accountsOf(g.ID))
	third := e.pooled("standard")
	require.Zero(t, e.allocate(g.ID))
	require.Contains(t, e.accountsOf(e.idle["standard"].ID), third)

	// 下一周期手动绑回 1 个只补 1 个
	e.expire(sub)
	e.reclaim()
	e.renew(sub)
	e.unbind(first, e.idle["standard"].ID)
	e.bind(first, g.ID)
	require.Equal(t, 1, e.allocate(g.ID))
	require.Len(t, e.accountsOf(g.ID), 2)
	require.Zero(t, e.rows(g.ID, "open"))
}

func TestSeatPoolPickOrderAndSkips(t *testing.T) {
	e := newSeatEnv(t)
	g, _, sub, ids := e.seat("Premium", 1, -time.Hour)
	e.reclaim()
	e.exec(`UPDATE accounts SET status = 'error' WHERE id = $1`, ids[0])

	bad := []int64{}
	for _, set := range []string{
		`status = 'disabled'`, `status = 'error'`, `schedulable = FALSE`, `proxy_id = NULL`,
		`rate_limit_reset_at = NOW() + INTERVAL '1 hour'`, `overload_until = NOW() + INTERVAL '1 hour'`,
		`temp_unschedulable_until = NOW() + INTERVAL '1 hour'`,
		`auto_pause_on_expired = TRUE, expires_at = NOW() - INTERVAL '1 hour'`,
	} {
		id := e.pooled("premium")
		e.exec(`UPDATE accounts SET `+set+` WHERE id = $1`, id)
		bad = append(bad, id)
	}
	e.pooled("premium") // 使用率未知
	high := e.pooled("premium")
	low := e.pooled("premium")
	e.exec(`UPDATE accounts SET extra = '{"passive_usage_7d_utilization": 0.8}' WHERE id = $1`, high)
	e.exec(`UPDATE accounts SET extra = '{"passive_usage_7d_utilization": 0.2}' WHERE id = $1`, low)

	o, err := e.svc.Overview(e.ctx)
	require.NoError(t, err)
	require.Equal(t, 3, o.Tiers[1].Available)
	require.Equal(t, 12, o.Tiers[1].Total)
	reasons := map[int64]string{}
	idle, _, err := e.svc.ListIdleAccounts(e.ctx, service.SeatIdleFilter{Tier: "premium"}, 1, 1000)
	require.NoError(t, err)
	order := []int64{}
	for _, a := range idle {
		reasons[a.ID] = a.Reason
		if a.State == service.SeatIdleStateAvailable {
			order = append(order, a.ID)
		}
	}
	require.Len(t, idle, 12)
	require.Equal(t, []int64{low, high}, order[:2], "list order equals allocation order")
	require.Equal(t, []string{"auth_error", "disabled", "auth_error", "unschedulable", "no_proxy", "rate_limited", "rate_limited", "temp_unavailable", "unschedulable"},
		func() (out []string) {
			for _, id := range append([]int64{ids[0]}, bad...) {
				out = append(out, reasons[id])
			}
			return out
		}())

	e.renew(sub)
	require.Equal(t, 1, e.allocate(g.ID))
	require.Equal(t, []int64{low}, e.accountsOf(g.ID))

	g2, _, sub2, ids2 := e.seat("Premium", 1, -time.Hour)
	e.reclaim()
	e.exec(`UPDATE accounts SET status = 'error' WHERE id = $1`, ids2[0])
	e.renew(sub2)
	require.Equal(t, 1, e.allocate(g2.ID))
	require.Equal(t, []int64{high}, e.accountsOf(g2.ID), "unknown usage sorts last")
}

func TestSeatPoolAllocationRequiresValidSubscription(t *testing.T) {
	e := newSeatEnv(t)
	g, _, sub, _ := e.seat("Standard", 1, -time.Hour)
	e.reclaim()
	require.Zero(t, e.allocate(g.ID), "expired")
	e.renew(sub)
	e.exec(`UPDATE user_subscriptions SET status = 'suspended' WHERE id = $1`, sub)
	require.Zero(t, e.allocate(g.ID), "suspended")
	e.renew(sub)
	e.exec(`UPDATE user_subscriptions SET deleted_at = NOW() WHERE id = $1`, sub)
	require.Zero(t, e.allocate(g.ID), "revoked")
	e.exec(`UPDATE user_subscriptions SET deleted_at = NULL WHERE id = $1`, sub)
	require.Equal(t, 1, e.allocate(g.ID))
}

func TestSeatPoolPendingOrderedByPayment(t *testing.T) {
	e := newSeatEnv(t)
	g1, u1, sub1, ids1 := e.seat("Standard", 1, -time.Hour)
	g2, u2, sub2, ids2 := e.seat("Standard", 1, -time.Hour)
	e.reclaim()
	e.exec(`UPDATE accounts SET status = 'disabled' WHERE id = ANY($1)`, pqInts(append(ids1, ids2...)))
	// g2（ID 较大）先付款
	early, late := time.Now(), time.Now().Add(time.Minute)
	e.renew(sub2)
	e.order(u2.ID, g2.ID, service.OrderStatusCompleted, &early)
	e.renew(sub1)
	e.order(u1.ID, g1.ID, service.OrderStatusCompleted, &late)
	spare := e.pooled("standard")

	// 后付款者的挂点不能插队
	e.svc.OnSubscriptionPaid(e.ctx, g1.ID)
	require.Equal(t, []int64{spare}, e.accountsOf(g2.ID))
	require.Empty(t, e.accountsOf(g1.ID))
}

func TestSeatPoolMoveToPool(t *testing.T) {
	e := newSeatEnv(t)
	e.mode("off")
	free := e.account(nil)
	o, err := e.svc.Overview(e.ctx)
	require.NoError(t, err)
	require.Positive(t, o.Summary.Ungrouped)
	before := o.Summary
	list := func(f service.SeatIdleFilter) []service.SeatIdleAccount {
		f.Search = strconv.FormatInt(free, 10)
		out, _, err := e.svc.ListIdleAccounts(e.ctx, f, 1, 1000)
		require.NoError(t, err)
		return slices.DeleteFunc(out, func(a service.SeatIdleAccount) bool { return a.ID != free })
	}
	got := list(service.SeatIdleFilter{State: service.SeatIdleStateUngrouped})
	require.Len(t, got, 1)
	require.Empty(t, got[0].Reason)
	require.Empty(t, got[0].Tier)

	groupID, err := e.svc.MoveToPool(e.ctx, free, "premium")
	require.NoError(t, err)
	require.Equal(t, e.idle["premium"].ID, groupID)
	require.Equal(t, []int64{free}, e.accountsOf(groupID))
	require.Equal(t, 1, e.scalar(`SELECT COUNT(*) FROM scheduler_outbox WHERE account_id=$1 AND event_type='account_groups_changed'`, free))

	_, err = e.svc.MoveToPool(e.ctx, free, "standard")
	require.ErrorContains(t, err, "already belongs")
	openai := e.account(func(a *service.Account) { a.Platform = service.PlatformOpenAI })
	_, err = e.svc.MoveToPool(e.ctx, openai, "standard")
	require.ErrorContains(t, err, "anthropic")
	_, err = e.svc.MoveToPool(e.ctx, 999999999, "standard")
	require.ErrorIs(t, err, service.ErrAccountNotFound)

	o, err = e.svc.Overview(e.ctx)
	require.NoError(t, err)
	raw, err := json.Marshal(o)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "super-secret-token")
	require.NotContains(t, string(raw), "proxy-secret")
	require.Equal(t, before.Ungrouped-1, o.Summary.Ungrouped)
	require.Equal(t, before.Available+1, o.Summary.Available)
	require.Equal(t, before.Total, o.Summary.Total, "openai accounts are not counted")
	require.Empty(t, list(service.SeatIdleFilter{State: service.SeatIdleStateUngrouped}))
	got = list(service.SeatIdleFilter{State: service.SeatIdleStateAvailable, Tier: "premium"})
	require.Len(t, got, 1)
	require.NotNil(t, got[0].EnteredAt)
	raw, err = json.Marshal(got)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "super-secret-token")
	require.NotContains(t, string(raw), "proxy-secret")
}

func TestSeatPoolConcurrentLastAccount(t *testing.T) {
	e := newSeatEnv(t)
	for round := range 8 {
		g1, _, sub1, a1 := e.seat("Standard", 1, -time.Hour)
		g2, _, sub2, a2 := e.seat("Standard", 1, -time.Hour)
		e.reclaim()
		e.exec(`UPDATE accounts SET status = 'disabled' WHERE id = ANY($1)`, pqInts(append(a1, a2...)))
		spare := e.pooled("standard")
		e.renew(sub1)
		e.renew(sub2)

		var wg sync.WaitGroup
		start := make(chan struct{})
		results := make([]int, 2)
		errs := make([]error, 2)
		for i, gid := range []int64{g1.ID, g2.ID} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				var res service.SeatAllocateResult
				res, errs[i] = e.repo.AllocateGroup(e.ctx, gid, time.Now())
				results[i] = res.Allocated
			}()
		}
		close(start)
		wg.Wait()
		require.NoError(t, errs[0])
		require.NoError(t, errs[1])
		require.Equalf(t, 1, results[0]+results[1], "round %d", round)
		require.Equal(t, 1, e.scalar(`SELECT COUNT(*) FROM account_groups WHERE account_id = $1`, spare))
		require.Equal(t, 1, len(e.accountsOf(g1.ID))+len(e.accountsOf(g2.ID)))
		// 清场，避免影响下一轮
		e.exec(`UPDATE seat_reclaims SET status = 'manual' WHERE group_id IN ($1, $2) AND status = 'open'`, g1.ID, g2.ID)
	}
}

func TestSeatPoolConcurrentSameGroup(t *testing.T) {
	e := newSeatEnv(t)
	g, _, sub, _ := e.seat("Standard", 1, -time.Hour)
	e.reclaim()
	e.pooled("standard")
	e.pooled("standard")
	e.renew(sub)
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := e.repo.AllocateGroup(e.ctx, g.ID, time.Now())
			require.NoError(t, err)
		}()
	}
	wg.Wait()
	require.Len(t, e.accountsOf(g.ID), 1)
}

// 续费事务持有订阅行锁，并对同一行做第二次更新（触发外键检查去锁分组行）：
// 回收不能让续费死锁失败，续费提交后不得回收。
func TestSeatPoolRenewalHoldingLockVsReclaim(t *testing.T) {
	e := newSeatEnv(t)
	g, _, sub, ids := e.seat("Standard", 1, -time.Hour)

	tx, err := integrationDB.BeginTx(e.ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	_, err = tx.Exec(`SELECT id FROM user_subscriptions WHERE id = $1 FOR UPDATE`, sub)
	require.NoError(t, err)

	done := make(chan error, 1)
	go func() {
		_, err := e.repo.ReclaimGroup(e.ctx, g.ID, time.Now(), false)
		done <- err
	}()
	time.Sleep(1100 * time.Millisecond) // 晚于回收方的死锁检测（1s），未设 lock_timeout 时续费会被选为牺牲者
	_, err = tx.Exec(`UPDATE user_subscriptions SET expires_at = NOW() + INTERVAL '30 days', status = 'active' WHERE id = $1`, sub)
	require.NoError(t, err)
	_, err = tx.Exec(`UPDATE user_subscriptions SET notes = 'renewed' WHERE id = $1`, sub)
	require.NoError(t, err, "renewal must not be the deadlock victim")
	require.NoError(t, tx.Commit())
	require.NoError(t, <-done)
	require.Equal(t, ids, e.accountsOf(g.ID), "renewed seat must not be reclaimed")
	require.Zero(t, e.rows(g.ID, "open"))
}

// 真实续费服务与回收随机交错：最终要么没被收走，要么被收走后能补回。
func TestSeatPoolConcurrentRenewalServiceVsReclaim(t *testing.T) {
	e := newSeatEnv(t)
	subSvc := service.NewSubscriptionService(NewGroupRepository(e.client, integrationDB), NewUserSubscriptionRepository(e.client), nil, e.client, &config.Config{})
	for round := range 12 {
		g, u, _, ids := e.seat("Standard", 1, -time.Hour)
		var wg sync.WaitGroup
		var renewErr, reclaimErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			time.Sleep(time.Duration(round%4) * time.Millisecond)
			_, _, renewErr = subSvc.AssignOrExtendSubscription(e.ctx, &service.AssignSubscriptionInput{UserID: u.ID, GroupID: g.ID, ValidityDays: 30, Notes: "renew"})
		}()
		go func() {
			defer wg.Done()
			_, reclaimErr = e.repo.ReclaimGroup(e.ctx, g.ID, time.Now(), false)
		}()
		wg.Wait()
		require.NoError(t, renewErr)
		require.NoError(t, reclaimErr)
		e.allocate(g.ID)
		require.Equalf(t, ids, e.accountsOf(g.ID), "round %d: renewed customer ends with the account", round)
		require.Zero(t, e.rows(g.ID, "open"))
	}
}

// 完整链路：到期回收 → 订单履约续费 → 挂点立即补回。
func TestSeatPoolPaymentFulfillmentRefills(t *testing.T) {
	e := newSeatEnv(t)
	g, u, sub, ids := e.seat("Standard", 1, -time.Hour)
	e.reclaim()
	require.Empty(t, e.accountsOf(g.ID))

	groupRepo := NewGroupRepository(e.client, integrationDB)
	subSvc := service.NewSubscriptionService(groupRepo, NewUserSubscriptionRepository(e.client), nil, e.client, &config.Config{})
	paymentSvc := service.NewPaymentService(e.client, nil, nil, nil, subSvc, nil, nil, groupRepo, nil)
	paymentSvc.SetSeatPoolService(e.svc)
	now := time.Now()
	order := e.order(u.ID, g.ID, service.OrderStatusPaid, &now)

	require.NoError(t, paymentSvc.ExecuteSubscriptionFulfillment(e.ctx, order.ID))
	require.Equal(t, ids, e.accountsOf(g.ID))
	require.Equal(t, 1, e.scalar(`SELECT COUNT(*) FROM user_subscriptions WHERE id=$1 AND expires_at > NOW() + INTERVAL '29 days'`, sub))
	require.Equal(t, 1, e.rows(g.ID, "allocated"))
}
