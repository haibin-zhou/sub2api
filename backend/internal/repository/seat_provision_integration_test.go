//go:build integration

package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type seatAuthCache struct {
	service.APIKeyAuthCacheInvalidator
	mu   sync.Mutex
	keys []string
}

func (c *seatAuthCache) InvalidateAuthCacheByKey(_ context.Context, key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.keys = append(c.keys, key)
}

type provEnv struct {
	*seatEnv
	subSvc       *service.SubscriptionService
	paySvc       *service.PaymentService
	authCache    *seatAuthCache
	placeholders map[string]*service.Group
}

func newProvEnv(t *testing.T) *provEnv {
	t.Helper()
	p := &provEnv{seatEnv: newSeatEnv(t), authCache: &seatAuthCache{}, placeholders: map[string]*service.Group{}}
	groupRepo := NewGroupRepository(p.client, integrationDB)
	p.subSvc = service.NewSubscriptionService(groupRepo, NewUserSubscriptionRepository(p.client), nil, p.client, &config.Config{})
	p.paySvc = service.NewPaymentService(p.client, nil, nil, nil, p.subSvc, nil, nil, groupRepo, nil)
	p.svc.SetCacheInvalidators(p.subSvc, p.authCache)
	p.paySvc.SetSeatPoolService(p.svc)
	p.subSvc.SetSeatPoolService(p.svc)
	for _, name := range []string{"Standard", "Standard x 2", "Premium", "Premium x 2"} {
		p.placeholders[name] = p.group(name, func(g *service.Group) { g.RateMultiplier = 1.5 })
	}
	p.mode("off")
	p.provision(true)
	t.Cleanup(func() { p.provision(false) })
	return p
}

func (p *provEnv) provision(on bool) {
	require.NoError(p.t, p.svc.SetProvisionEnabled(p.ctx, on))
}

func (p *provEnv) customer() *service.User {
	return mustCreateUser(p.t, p.client, &service.User{Email: p.unique("cust") + "@example.com"})
}

func (p *provEnv) key(u *service.User, groupID int64) *service.APIKey {
	k := &service.APIKey{UserID: u.ID, Key: p.unique("sk"), Name: "k", GroupID: &groupID}
	mustCreateApiKey(p.t, p.client, k)
	return k
}

func (p *provEnv) keyGroup(k *service.APIKey) int64 {
	return int64(p.scalar(`SELECT group_id FROM api_keys WHERE id = $1`, k.ID))
}

func (p *provEnv) paidOrder(u *service.User, groupID int64, days int) *dbent.PaymentOrder {
	now := time.Now()
	o := p.order(u.ID, groupID, service.OrderStatusPaid, &now)
	o, err := o.Update().SetSubscriptionDays(days).Save(p.ctx)
	require.NoError(p.t, err)
	return o
}

// fulfill 走真实履约入口，返回订单最终分组。
func (p *provEnv) fulfill(o *dbent.PaymentOrder) int64 {
	p.t.Helper()
	require.NoError(p.t, p.paySvc.ExecuteSubscriptionFulfillment(p.ctx, o.ID))
	fresh, err := p.client.PaymentOrder.Get(p.ctx, o.ID)
	require.NoError(p.t, err)
	require.Equal(p.t, service.OrderStatusCompleted, fresh.Status)
	p.groups = append(p.groups, *fresh.SubscriptionGroupID)
	return *fresh.SubscriptionGroupID
}

func (p *provEnv) buy(u *service.User, plan string, days int) int64 {
	return p.fulfill(p.paidOrder(u, p.placeholders[plan].ID, days))
}

func (p *provEnv) groupName(id int64) string {
	var n string
	require.NoError(p.t, integrationDB.QueryRow(`SELECT name FROM groups WHERE id = $1`, id).Scan(&n))
	return n
}

func (p *provEnv) description(id int64) string {
	var n string
	require.NoError(p.t, integrationDB.QueryRow(`SELECT COALESCE(description, '') FROM groups WHERE id = $1`, id).Scan(&n))
	return n
}

type seatSubState struct {
	id              int64
	status          string
	starts, expires time.Time
}

func (p *provEnv) sub(userID, groupID int64) seatSubState {
	var s seatSubState
	require.NoError(p.t, integrationDB.QueryRow(`SELECT id, status, starts_at, expires_at FROM user_subscriptions
		WHERE user_id = $1 AND group_id = $2 AND deleted_at IS NULL`, userID, groupID).Scan(&s.id, &s.status, &s.starts, &s.expires))
	return s
}

// age 模拟已等待 d：订阅与待补行整体前移。
func (p *provEnv) age(groupID int64, d time.Duration) {
	secs := d.Seconds()
	p.exec(`UPDATE user_subscriptions SET starts_at = starts_at - make_interval(secs => $2), expires_at = expires_at - make_interval(secs => $2) WHERE group_id = $1`, groupID, secs)
	p.exec(`UPDATE seat_reclaims SET created_at = created_at - make_interval(secs => $2), waiting_since = waiting_since - make_interval(secs => $2) WHERE group_id = $1`, groupID, secs)
}

func (p *provEnv) pass() { require.NoError(p.t, p.svc.AllocatePending(p.ctx)) }

func (p *provEnv) requireFreshClock(userID, groupID int64, days int) seatSubState {
	p.t.Helper()
	s := p.sub(userID, groupID)
	require.Equal(p.t, service.SubscriptionStatusActive, s.status)
	require.WithinDuration(p.t, time.Now(), s.starts, 10*time.Second)
	require.WithinDuration(p.t, time.Now().AddDate(0, 0, days), s.expires, 10*time.Second)
	return s
}

func (p *provEnv) pendingOf(groupID int64) *service.SeatPending {
	o, err := p.svc.Overview(p.ctx)
	require.NoError(p.t, err)
	for i := range o.Pending {
		if o.Pending[i].GroupID == groupID {
			return &o.Pending[i]
		}
	}
	return nil
}

func (p *provEnv) seatGroupCount(u *service.User) int {
	return p.scalar(`SELECT COUNT(*) FROM groups WHERE deleted_at IS NULL AND name LIKE '%:' || $1 || '%'`, u.Email)
}

func TestSeatPoolProvisionDisabledKeepsPlaceholderFlow(t *testing.T) {
	p := newProvEnv(t)
	p.provision(false)
	u := p.customer()
	k := p.key(u, p.placeholders["Standard"].ID)
	spare := p.pooled("standard")

	got := p.buy(u, "Standard", 30)
	require.Equal(t, p.placeholders["Standard"].ID, got)
	require.Equal(t, got, p.keyGroup(k))
	require.Zero(t, p.seatGroupCount(u))
	require.Zero(t, p.scalar(`SELECT COUNT(*) FROM seat_reclaims WHERE group_id = $1`, got))
	require.Contains(t, p.accountsOf(p.idle["standard"].ID), spare)
	p.requireFreshClock(u.ID, got, 30)
	require.Empty(t, p.authCache.keys)
}

func TestSeatPoolProvisionSingleSeat(t *testing.T) {
	p := newProvEnv(t)
	ph := p.placeholders["Standard"]
	u, other := p.customer(), p.customer()
	mine, theirs := p.key(u, ph.ID), p.key(other, ph.ID)
	spare := p.pooled("standard")
	outbox := p.scalar(`SELECT COALESCE(MAX(id), 0) FROM scheduler_outbox`)
	order := p.paidOrder(u, ph.ID, 30)

	g := p.fulfill(order)

	require.NotEqual(t, ph.ID, g)
	require.Equal(t, "Standard:"+u.Email, p.groupName(g))
	require.Equal(t, []int64{spare}, p.accountsOf(g))
	require.Equal(t, "Standard / "+u.Email, p.notes(spare))
	var accName string
	require.NoError(t, integrationDB.QueryRow(`SELECT name FROM accounts WHERE id = $1`, spare).Scan(&accName))
	require.Equal(t, "专属席位："+accName, p.description(g))
	require.Equal(t, g, p.keyGroup(mine))
	require.Equal(t, ph.ID, p.keyGroup(theirs))
	require.Equal(t, []string{mine.Key}, p.authCache.keys)
	p.requireFreshClock(u.ID, g, 30)
	require.Zero(t, p.scalar(`SELECT COUNT(*) FROM user_subscriptions WHERE user_id = $1 AND group_id = $2`, u.ID, ph.ID))
	require.Equal(t, 1, p.rows(g, "allocated"))
	require.Zero(t, p.rows(g, "open"))
	require.Equal(t, 1, p.scalar(`SELECT COUNT(*) FROM payment_audit_logs WHERE order_id = $1 AND action = 'SEAT_PROVISIONED'`, fmt.Sprint(order.ID)))
	require.Equal(t, 1, p.scalar(`SELECT COUNT(*) FROM scheduler_outbox WHERE id > $1 AND group_id = $2 AND event_type = 'group_changed'`, outbox, g))
	require.False(t, p.svc.ProvisioningGroups(p.ctx, []int64{g})[g])

	// 重复通知：不再建组、不再续期
	before := p.sub(u.ID, g)
	require.NoError(t, p.paySvc.ExecuteSubscriptionFulfillment(p.ctx, order.ID))
	require.Equal(t, 1, p.seatGroupCount(u))
	require.Equal(t, before.expires, p.sub(u.ID, g).expires)

	// 与后台新建分组逐列一致
	adminSvc := service.NewAdminService(nil, nil, NewAdminGroupRepository(p.client, integrationDB), nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, p.client, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	mcp := true
	admin, err := adminSvc.CreateGroup(p.ctx, &service.CreateGroupInput{
		Name: p.unique("admin"), Platform: service.PlatformAnthropic, RateMultiplier: ph.RateMultiplier, IsExclusive: true,
		SubscriptionType: service.SubscriptionTypeSubscription, LongContextPricingEnabled: true, MCPXMLInject: &mcp,
		SupportedModelScopes: []string{"claude", "gemini_text", "gemini_image"},
	})
	require.NoError(t, err)
	p.groups = append(p.groups, admin.ID)
	row := func(id int64) map[string]any {
		var raw []byte
		require.NoError(t, integrationDB.QueryRow(`SELECT to_jsonb(g) - 'id' - 'name' - 'description' - 'created_at' - 'updated_at' FROM groups g WHERE id = $1`, id).Scan(&raw))
		var m map[string]any
		require.NoError(t, json.Unmarshal(raw, &m))
		return m
	}
	require.Equal(t, row(admin.ID), row(g))
}

func TestSeatPoolProvisionEmptyAndPartialClock(t *testing.T) {
	p := newProvEnv(t)
	u := p.customer()
	g := p.buy(u, "Standard x 2", 30)
	require.Equal(t, "Standard x 2:"+u.Email, p.groupName(g))
	require.Equal(t, 2, p.rows(g, "open"))
	require.True(t, p.svc.ProvisioningGroups(p.ctx, []int64{g})[g])
	pending := p.pendingOf(g)
	require.NotNil(t, pending)
	require.Equal(t, "provision", pending.Kind)
	require.Equal(t, 2, pending.Missing)

	// 客户接口带 provisioning 标记
	list := func() string {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/subscriptions", nil)
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: u.ID})
		h := handler.NewSubscriptionHandler(p.subSvc)
		h.List(c)
		require.Equal(t, http.StatusOK, w.Code)
		a := w.Body.String()
		w = httptest.NewRecorder()
		c, _ = gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/subscriptions/active", nil)
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: u.ID})
		h.GetActive(c)
		require.Equal(t, strings.Contains(a, `"provisioning":true`), strings.Contains(w.Body.String(), `"provisioning":true`))
		return a
	}
	require.Contains(t, list(), `"provisioning":true`)

	p.exec(`UPDATE user_subscriptions SET weekly_usage_usd = 3, weekly_window_start = NOW() WHERE group_id = $1`, g)
	p.age(g, 5*24*time.Hour)
	p.pass()
	first := p.requireFreshClock(u.ID, g, 30)
	p.pass() // 幂等：时长不累加
	require.WithinDuration(t, first.expires, p.sub(u.ID, g).expires, 5*time.Second)
	require.Equal(t, 1, p.scalar(`SELECT COUNT(*) FROM user_subscriptions WHERE id = $1 AND weekly_usage_usd = 3 AND weekly_window_start IS NOT NULL`, first.id))

	a := p.pooled("standard")
	p.age(g, 24*time.Hour)
	p.pass()
	require.Equal(t, []int64{a}, p.accountsOf(g))
	require.Equal(t, 1, p.rows(g, "open"))
	require.Contains(t, list(), `"provisioning":true`)
	p.requireFreshClock(u.ID, g, 30)

	b := p.pooled("standard")
	p.age(g, 24*time.Hour)
	p.pass() // 最后一次平移
	require.ElementsMatch(t, []int64{a, b}, p.accountsOf(g))
	require.Zero(t, p.rows(g, "open"))
	require.Contains(t, p.description(g), "、")
	require.Contains(t, list(), `"provisioning":false`)
	p.requireFreshClock(u.ID, g, 30)

	p.age(g, 3*24*time.Hour)
	p.pass()
	require.WithinDuration(t, time.Now().AddDate(0, 0, 27), p.sub(u.ID, g).expires, time.Minute, "clock runs normally afterwards")
}

func TestSeatPoolProvisionWaitBeyondTerm(t *testing.T) {
	p := newProvEnv(t)
	u := p.customer()
	g := p.buy(u, "Standard x 2", 30)
	a := p.pooled("standard")
	p.pass()
	p.age(g, 40*24*time.Hour)
	_, err := NewUserSubscriptionRepository(p.client).BatchUpdateExpiredStatus(p.ctx)
	require.NoError(t, err)
	require.Equal(t, service.SubscriptionStatusExpired, p.sub(u.ID, g).status)

	p.mode("on") // 部分到位的分组即使过了到期时刻也不回收
	p.reclaim()
	require.Equal(t, []int64{a}, p.accountsOf(g))
	p.pass()
	p.requireFreshClock(u.ID, g, 30)
	require.NotNil(t, p.pendingOf(g))

	// 全部到位后到期：正常回收，续费补回
	b := p.pooled("standard")
	p.pass()
	require.Len(t, p.accountsOf(g), 2)
	subID := p.sub(u.ID, g).id
	p.expire(subID)
	p.reclaim()
	require.Empty(t, p.accountsOf(g))
	require.Equal(t, g, p.buy(u, "Standard x 2", 30), "placeholder order re-resolves to the existing seat")
	require.ElementsMatch(t, []int64{a, b}, p.accountsOf(g))
	require.Equal(t, 1, p.seatGroupCount(u))
	p.requireFreshClock(u.ID, g, 30)
}

func TestSeatPoolProvisionRenewWhilePendingAndManualBind(t *testing.T) {
	p := newProvEnv(t)
	u := p.customer()
	g := p.buy(u, "Standard", 30)
	p.age(g, 2*24*time.Hour)
	require.Equal(t, g, p.buy(u, "Standard", 30))
	require.Equal(t, 1, p.seatGroupCount(u))
	require.Equal(t, 1, p.rows(g, "open"))
	p.requireFreshClock(u.ID, g, 60)
	require.Equal(t, g, p.fulfill(p.paidOrder(u, g, 15)), "explicit renewal of the dedicated group")
	p.requireFreshClock(u.ID, g, 75)

	manual := p.account(nil, g)
	p.age(g, 24*time.Hour)
	p.pass()
	require.Equal(t, []int64{manual}, p.accountsOf(g))
	require.Equal(t, 1, p.rows(g, "manual"))
	require.Zero(t, p.rows(g, "open"))
	require.Contains(t, p.description(g), "专属席位：")
	p.requireFreshClock(u.ID, g, 75)
}

func TestSeatPoolProvisionRefundAndRebuy(t *testing.T) {
	p := newProvEnv(t)

	// 待开通时退款
	u := p.customer()
	g := p.buy(u, "Standard", 30)
	sub := p.sub(u.ID, g)
	require.NoError(t, p.subSvc.RevokeSubscription(p.ctx, sub.id))
	p.exec(`UPDATE user_subscriptions SET starts_at = starts_at - INTERVAL '2 days' WHERE id = $1`, sub.id)
	spare := p.pooled("standard")
	p.pass()
	require.Empty(t, p.accountsOf(g))
	require.Nil(t, p.pendingOf(g))
	require.Equal(t, 1, p.scalar(`SELECT COUNT(*) FROM user_subscriptions WHERE id = $1 AND starts_at < NOW() - INTERVAL '1 day'`, sub.id), "revoked: no shift")

	require.Equal(t, g, p.buy(u, "Standard", 30))
	require.Equal(t, []int64{spare}, p.accountsOf(g))
	require.Equal(t, 1, p.scalar(`SELECT COUNT(*) FROM seat_reclaims WHERE group_id = $1`, g), "no double count")

	// 账号到位后退款再买：账号仍在组里，不再多分配
	require.NoError(t, p.subSvc.RevokeSubscription(p.ctx, p.sub(u.ID, g).id))
	extra := p.pooled("standard")
	require.Equal(t, g, p.buy(u, "Standard", 30))
	p.pass()
	require.Equal(t, []int64{spare}, p.accountsOf(g))
	require.Contains(t, p.accountsOf(p.idle["standard"].ID), extra)
	require.False(t, p.svc.ProvisioningGroups(p.ctx, []int64{g})[g])
}

func TestSeatPoolProvisionPreexistingAccountAndSuspended(t *testing.T) {
	p := newProvEnv(t)
	u := p.customer()
	existing := p.group("Standard x 2:" + u.Email)
	manual := p.account(nil, existing.ID)
	g := p.buy(u, "Standard x 2", 30)
	require.Equal(t, existing.ID, g)
	require.Equal(t, 1, p.rows(g, "open"), "account already bound counts")
	p.pass()
	require.Equal(t, 1, p.rows(g, "open"), "bound account must not settle the second seat")

	sub := p.sub(u.ID, g)
	p.exec(`UPDATE user_subscriptions SET status = 'suspended', starts_at = starts_at - INTERVAL '2 days' WHERE id = $1`, sub.id)
	spare := p.pooled("standard")
	p.pass()
	require.Equal(t, []int64{manual}, p.accountsOf(g))
	require.Contains(t, p.accountsOf(p.idle["standard"].ID), spare)
	require.Equal(t, 1, p.scalar(`SELECT COUNT(*) FROM user_subscriptions WHERE id = $1 AND starts_at < NOW() - INTERVAL '1 day'`, sub.id))
}

func TestSeatPoolProvisionPremiumWarrantyAndCycle(t *testing.T) {
	p := newProvEnv(t)
	u := p.customer()
	acc := p.pooled("premium")
	g := p.buy(u, "Premium", 90) // 质保套餐：同一占位分组、天数不同
	require.Equal(t, "Premium:"+u.Email, p.groupName(g))
	require.Equal(t, []int64{acc}, p.accountsOf(g))
	require.Equal(t, "Premium / "+u.Email, p.notes(acc))
	p.requireFreshClock(u.ID, g, 90)

	p.mode("on")
	sub := p.sub(u.ID, g)
	p.expire(sub.id)
	p.reclaim()
	require.Empty(t, p.accountsOf(g))
	require.Equal(t, g, p.buy(u, "Premium", 30))
	require.Equal(t, []int64{acc}, p.accountsOf(g))
}

func TestSeatPoolProvisionPremiumMultiSeat(t *testing.T) {
	p := newProvEnv(t)
	u := p.customer()
	std := p.pooled("standard")
	a := p.pooled("premium")
	g := p.buy(u, "Premium x 2", 30)
	require.Equal(t, "Premium x 2:"+u.Email, p.groupName(g))
	require.Equal(t, []int64{a}, p.accountsOf(g), "only premium accounts are used")
	require.Equal(t, "Premium / "+u.Email, p.notes(a))
	pending := p.pendingOf(g)
	require.NotNil(t, pending)
	require.Equal(t, service.SeatTierPremium, pending.Tier)
	require.Equal(t, 1, pending.Missing)

	b := p.pooled("premium")
	p.age(g, 24*time.Hour)
	p.pass()
	require.ElementsMatch(t, []int64{a, b}, p.accountsOf(g))
	require.Nil(t, p.pendingOf(g))
	p.requireFreshClock(u.ID, g, 30)
	require.Contains(t, p.accountsOf(p.idle["standard"].ID), std)

	// 单席位与多席位是两份独立订阅
	c := p.pooled("premium")
	single := p.buy(u, "Premium", 30)
	require.Equal(t, "Premium:"+u.Email, p.groupName(single))
	require.Equal(t, []int64{c}, p.accountsOf(single))

	// 到期回收全部账号，续费补回同样数量
	p.mode("on")
	p.expire(p.sub(u.ID, g).id)
	p.reclaim()
	require.Empty(t, p.accountsOf(g))
	require.ElementsMatch(t, []int64{a, b}, p.accountsOf(p.idle["premium"].ID))
	require.Equal(t, g, p.buy(u, "Premium x 2", 30))
	require.ElementsMatch(t, []int64{a, b}, p.accountsOf(g))
	p.requireFreshClock(u.ID, g, 30)
}

func TestSeatPoolProvisionOnlyAllocatesRenewalRows(t *testing.T) {
	p := newProvEnv(t)
	g, _, sub, ids := p.seat("Standard", 1, -time.Hour)
	p.mode("on")
	p.reclaim()
	p.renew(sub)
	p.provision(false)
	p.mode("dry_run")
	p.pass()
	require.Empty(t, p.accountsOf(g.ID))
	p.provision(true)
	p.pass()
	require.Equal(t, ids, p.accountsOf(g.ID))
}

func TestSeatPoolProvisionConcurrentOrders(t *testing.T) {
	p := newProvEnv(t)
	for round := range 6 {
		u := p.customer()
		k := p.key(u, p.placeholders["Standard"].ID)
		orders := []*dbent.PaymentOrder{p.paidOrder(u, p.placeholders["Standard"].ID, 30), p.paidOrder(u, p.placeholders["Standard"].ID, 30)}
		var wg sync.WaitGroup
		errs := make([]error, 2)
		for i := range orders {
			wg.Add(1)
			go func() {
				defer wg.Done()
				errs[i] = p.paySvc.ExecuteSubscriptionFulfillment(p.ctx, orders[i].ID)
			}()
		}
		wg.Wait()
		require.NoErrorf(t, errs[0], "round %d", round)
		require.NoErrorf(t, errs[1], "round %d", round)
		g := p.fulfill(orders[0])
		require.Equalf(t, g, p.fulfill(orders[1]), "round %d", round)
		require.Equalf(t, 1, p.seatGroupCount(u), "round %d", round)
		require.Equal(t, 1, p.rows(g, "open"))
		require.Equal(t, g, p.keyGroup(k))
		p.requireFreshClock(u.ID, g, 60)
		p.exec(`UPDATE seat_reclaims SET status = 'manual' WHERE group_id = $1 AND status = 'open'`, g)
	}
}

func TestSeatPoolProvisionRetryAfterInterruption(t *testing.T) {
	p := newProvEnv(t)
	ph := p.placeholders["Standard"]
	u := p.customer()
	order := p.paidOrder(u, ph.ID, 30)
	order, err := order.Update().SetStatus(service.OrderStatusRecharging).Save(p.ctx)
	require.NoError(t, err)

	// 租约不符：整个开通事务不落任何东西
	_, err = p.svc.ProvisionForOrder(p.ctx, order, order.UpdatedAt.Add(-time.Second), ph)
	require.ErrorContains(t, err, "changed during seat provisioning")
	require.Zero(t, p.seatGroupCount(u))

	// 开通已提交、订阅未分配时中断
	g, err := p.svc.ProvisionForOrder(p.ctx, order, order.UpdatedAt, ph)
	require.NoError(t, err)
	require.NotZero(t, g)
	p.pass() // 订阅尚未分配：不补号
	require.Equal(t, 1, p.rows(g, "open"))
	p.exec(`UPDATE payment_orders SET status = 'FAILED' WHERE id = $1`, order.ID)
	require.Equal(t, g, p.fulfill(order))
	require.Equal(t, 1, p.seatGroupCount(u))
	require.Equal(t, 1, p.scalar(`SELECT COUNT(*) FROM seat_reclaims WHERE group_id = $1`, g))
	p.requireFreshClock(u.ID, g, 30)
}

func TestSeatPoolProvisionNames(t *testing.T) {
	p := newProvEnv(t)

	u := p.customer()
	stranger := p.customer()
	taken := p.group("Standard:" + u.Email)
	p.subscribe(stranger.ID, taken.ID, time.Hour)
	g := p.buy(u, "Standard", 30)
	require.Equal(t, "Standard:"+u.Email+"#2", p.groupName(g))

	u = p.customer()
	keyOwned := p.group("Standard:" + u.Email)
	p.key(stranger, keyOwned.ID)
	require.Equal(t, "Standard:"+u.Email+"#2", p.groupName(p.buy(u, "Standard", 30)))

	u = p.customer()
	deleted := p.group("Standard:" + u.Email)
	p.exec(`UPDATE groups SET deleted_at = NOW() WHERE id = $1`, deleted.ID)
	g = p.buy(u, "Standard", 30)
	require.NotEqual(t, deleted.ID, g)
	require.Equal(t, "Standard:"+u.Email, p.groupName(g))

	u = p.customer()
	cased := p.group("Standard:" + strings.ToUpper(u.Email))
	require.Equal(t, cased.ID, p.buy(u, "Standard", 30))

	long := mustCreateUser(t, p.client, &service.User{Email: strings.Repeat("a", 90) + p.unique("x") + "@example.com"})
	require.Equal(t, p.placeholders["Standard"].ID, p.buy(long, "Standard", 30), "name too long falls back")
}

func TestSeatPoolProvisionFailureFallsBack(t *testing.T) {
	p := newProvEnv(t)
	ph := p.placeholders["Standard"]
	u := p.customer()
	k := p.key(u, ph.ID)
	// 在事务靠后的步骤制造失败：建组、改订单都已执行过。
	p.exec(`CREATE OR REPLACE FUNCTION seatpool_test_fail() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'injected'; END $$`)
	p.exec(`CREATE TRIGGER seatpool_test_fail BEFORE INSERT ON seat_reclaims FOR EACH ROW EXECUTE FUNCTION seatpool_test_fail()`)
	t.Cleanup(func() { p.exec(`DROP TRIGGER IF EXISTS seatpool_test_fail ON seat_reclaims`) })
	order := p.paidOrder(u, ph.ID, 30)

	require.Equal(t, ph.ID, p.fulfill(order))
	require.Zero(t, p.seatGroupCount(u))
	require.Equal(t, ph.ID, p.keyGroup(k))
	require.Zero(t, p.scalar(`SELECT COUNT(*) FROM payment_audit_logs WHERE order_id = $1 AND action = 'SEAT_PROVISIONED'`, fmt.Sprint(order.ID)))
	require.Empty(t, p.authCache.keys)
	p.requireFreshClock(u.ID, ph.ID, 30)
}

func TestSeatPoolProvisionRecords(t *testing.T) {
	p := newProvEnv(t)
	u := p.customer()
	g := p.buy(u, "Standard", 30)
	o, err := p.svc.Overview(p.ctx)
	require.NoError(t, err)
	require.True(t, o.ProvisionEnabled)
	i := slices.IndexFunc(o.Records, func(r service.SeatRecord) bool { return r.GroupID == g })
	require.GreaterOrEqual(t, i, 0)
	raw, err := json.Marshal(o.Records[i])
	require.NoError(t, err)
	for _, want := range []string{`"kind":"provision"`, `"account_id":null`, `"account_name":""`, `"subscription_expires_at":null`} {
		require.Contains(t, string(raw), want)
	}
}

// 关闭自动开通只停止新的开通：已付款排队的客户继续补号，等待期间计时不走，即使关闭时间超过订阅期限。
func TestSeatPoolProvisionSwitchedOffStillServesQueue(t *testing.T) {
	p := newProvEnv(t)
	u := p.customer()
	g := p.buy(u, "Standard", 30)
	require.Equal(t, 1, p.rows(g, "open"))
	p.provision(false)

	later := p.customer()
	require.Equal(t, p.placeholders["Standard"].ID, p.buy(later, "Standard", 30), "new orders use the old flow")

	p.age(g, 10*24*time.Hour)
	p.pass()
	p.requireFreshClock(u.ID, g, 30)

	p.age(g, 45*24*time.Hour)
	a := p.pooled("standard")
	p.pass()
	require.Equal(t, []int64{a}, p.accountsOf(g))
	require.Zero(t, p.rows(g, "open"))
	p.requireFreshClock(u.ID, g, 30)
}
