//go:build integration

package repository

import (
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

// onPlaceholder 客户已付款，但订阅仍停在占位分组上（自动开通关闭或失败时的结果）。
func (p *provEnv) onPlaceholder(u *service.User, plan string, days int) (orderID, subID int64) {
	p.t.Helper()
	p.provision(false)
	o := p.paidOrder(u, p.placeholders[plan].ID, days)
	require.Equal(p.t, p.placeholders[plan].ID, p.fulfill(o))
	p.provision(true)
	return o.ID, p.sub(u.ID, p.placeholders[plan].ID).id
}

// enter 新账号入池并触发分配。
func (p *provEnv) enter(tier string) (int64, service.SeatPoolFill) {
	p.t.Helper()
	id := p.account(nil)
	_, err := p.svc.MoveToPool(p.ctx, id, tier)
	require.NoError(p.t, err)
	return id, p.svc.OnPoolEntry(p.ctx)
}

func (p *provEnv) orderGroup(orderID int64) int64 {
	id := int64(p.scalar(`SELECT subscription_group_id FROM payment_orders WHERE id = $1`, orderID))
	if !slices.Contains(p.groups, id) {
		p.groups = append(p.groups, id)
	}
	return id
}

func (p *provEnv) ageSub(subID int64, d time.Duration) {
	p.exec(`UPDATE user_subscriptions SET starts_at = starts_at - make_interval(secs => $2), expires_at = expires_at - make_interval(secs => $2) WHERE id = $1`, subID, d.Seconds())
}

func TestSeatPoolEntryServesQueuedCustomerImmediately(t *testing.T) {
	p := newProvEnv(t)
	u := p.customer()
	g := p.buy(u, "Standard", 30)
	require.Equal(t, 1, p.rows(g, "open"))
	p.age(g, 3*24*time.Hour)

	acc, fill := p.enter("standard")

	require.Equal(t, []int64{acc}, p.accountsOf(g))
	require.Equal(t, []service.SeatAssignment{{GroupID: g, GroupName: "Standard:" + u.Email, UserEmail: u.Email, Accounts: 1}}, fill.Assigned)
	require.Empty(t, fill.Review)
	p.requireFreshClock(u.ID, g, 30)
}

func TestSeatPoolEntryProvisionsPaidPlaceholdersByPaymentTime(t *testing.T) {
	p := newProvEnv(t)
	ph := p.placeholders["Standard"].ID
	early, late := p.customer(), p.customer()
	lateOrder, lateSub := p.onPlaceholder(late, "Standard", 30)
	earlyOrder, earlySub := p.onPlaceholder(early, "Standard", 30)
	p.exec(`UPDATE payment_orders SET paid_at = paid_at - INTERVAL '5 days' WHERE id = $1`, earlyOrder)
	p.ageSub(earlySub, 5*24*time.Hour)
	k := p.key(early, ph)

	acc, fill := p.enter("standard")

	g := p.orderGroup(earlyOrder)
	require.Equal(t, "Standard:"+early.Email, p.groupName(g))
	require.Equal(t, []int64{acc}, p.accountsOf(g))
	require.Equal(t, "Standard / "+early.Email, p.notes(acc))
	require.Len(t, fill.Assigned, 1)
	require.Equal(t, early.Email, fill.Assigned[0].UserEmail)
	require.Equal(t, earlySub, p.requireFreshClock(early.ID, g, 30).id, "the subscription is moved, not re-created")
	require.Zero(t, p.scalar(`SELECT COUNT(*) FROM user_subscriptions WHERE user_id = $1 AND group_id = $2`, early.ID, ph))
	require.Equal(t, g, p.keyGroup(k))
	require.Equal(t, []string{k.Key}, p.authCache.keys)
	require.Equal(t, 1, p.scalar(`SELECT COUNT(*) FROM payment_audit_logs WHERE order_id = $1 AND action = 'SEAT_PROVISIONED'`, fmt.Sprint(earlyOrder)))

	// 号不够：后付款的客户进入排队，下一个账号入池时分到
	lateGroup := p.orderGroup(lateOrder)
	require.NotEqual(t, ph, lateGroup)
	require.Empty(t, p.accountsOf(lateGroup))
	require.NotNil(t, p.pendingOf(lateGroup))
	require.True(t, p.svc.ProvisioningGroups(p.ctx, []int64{lateGroup})[lateGroup])
	next, fill := p.enter("standard")
	require.Equal(t, []int64{next}, p.accountsOf(lateGroup))
	require.Equal(t, late.Email, fill.Assigned[0].UserEmail)
	require.Equal(t, lateSub, p.requireFreshClock(late.ID, lateGroup, 30).id)

	// 没有人等号：账号留在池里
	spare, fill := p.enter("standard")
	require.Empty(t, fill.Assigned)
	require.Empty(t, fill.Review)
	require.Equal(t, []int64{spare}, p.accountsOf(p.idle["standard"].ID))
}

func TestSeatPoolEntryProvisionsMultiSeatAndKeepsTiersApart(t *testing.T) {
	p := newProvEnv(t)
	u := p.customer()
	order, _ := p.onPlaceholder(u, "Premium x 2", 30)

	std, fill := p.enter("standard")
	require.Empty(t, fill.Assigned)
	g := p.orderGroup(order)
	require.Equal(t, "Premium x 2:"+u.Email, p.groupName(g))
	require.Equal(t, 2, p.rows(g, "open"))
	require.Equal(t, []int64{std}, p.accountsOf(p.idle["standard"].ID))

	a, _ := p.enter("premium")
	b, fill := p.enter("premium")
	require.ElementsMatch(t, []int64{a, b}, p.accountsOf(g))
	require.Equal(t, 1, fill.Assigned[0].Accounts)
}

func TestSeatPoolEntryLeavesIneligiblePlaceholdersAlone(t *testing.T) {
	for _, tc := range []struct {
		name   string
		setup  func(p *provEnv, u *service.User, orderID, subID int64)
		review string
	}{
		{"switch off", func(p *provEnv, _ *service.User, _, _ int64) { p.provision(false) }, ""},
		{"not paid", func(p *provEnv, _ *service.User, _, subID int64) {
			p.exec(`UPDATE user_subscriptions SET notes = 'gift' WHERE id = $1`, subID)
		}, ""},
		{"refunded", func(p *provEnv, _ *service.User, orderID, _ int64) {
			p.exec(`UPDATE payment_orders SET status = 'REFUNDED' WHERE id = $1`, orderID)
		}, ""},
		{"expired", func(p *provEnv, _ *service.User, _, subID int64) { p.ageSub(subID, 31*24*time.Hour) }, ""},
		{"disabled user", func(p *provEnv, u *service.User, _, _ int64) {
			p.exec(`UPDATE users SET status = 'disabled' WHERE id = $1`, u.ID)
		}, ""},
		{"placeholder has accounts", func(p *provEnv, _ *service.User, _, _ int64) { p.account(nil, p.placeholders["Standard"].ID) }, ""},
		{"refund in progress", func(p *provEnv, _ *service.User, orderID, _ int64) {
			p.exec(`UPDATE payment_orders SET status = 'REFUND_REQUESTED' WHERE id = $1`, orderID)
		}, service.SeatReviewOrderStatus},
		{"two payments", func(p *provEnv, u *service.User, _, _ int64) { p.onPlaceholder(u, "Standard", 30) }, service.SeatReviewMultipleOrders},
		{"expired seat of the same plan", func(p *provEnv, u *service.User, _, _ int64) {
			p.subscribe(u.ID, p.group("Standard:"+u.Email).ID, -time.Hour)
		}, service.SeatReviewExistingSeat},
		{"active seat of another plan", func(p *provEnv, u *service.User, _, _ int64) {
			p.subscribe(u.ID, p.group("Premium:"+u.Email).ID, time.Hour)
		}, service.SeatReviewExistingSeat},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newProvEnv(t)
			ph := p.placeholders["Standard"].ID
			u := p.customer()
			order, sub := p.onPlaceholder(u, "Standard", 30)
			k := p.key(u, ph)
			tc.setup(p, u, order, sub)

			acc, fill := p.enter("standard")

			require.Empty(t, fill.Assigned)
			require.Contains(t, p.accountsOf(p.idle["standard"].ID), acc)
			require.Equal(t, ph, p.orderGroup(order))
			require.Equal(t, ph, p.keyGroup(k))
			require.Equal(t, 1, p.scalar(`SELECT COUNT(*) FROM user_subscriptions WHERE id = $1 AND group_id = $2 AND deleted_at IS NULL`, sub, ph))
			if tc.review == "" {
				require.Empty(t, fill.Review)
				return
			}
			require.Len(t, fill.Review, 1)
			require.Equal(t, u.Email, fill.Review[0].UserEmail)
			require.Equal(t, tc.review, fill.Review[0].Review)
		})
	}
}

// 曾经持有过别的档位、但已到期的客户，重新购买后照常开通。
func TestSeatPoolEntryIgnoresExpiredSeatOfAnotherPlan(t *testing.T) {
	p := newProvEnv(t)
	u := p.customer()
	p.subscribe(u.ID, p.group("Premium:"+u.Email).ID, -time.Hour)
	order, _ := p.onPlaceholder(u, "Standard", 30)
	acc, _ := p.enter("standard")
	require.Equal(t, []int64{acc}, p.accountsOf(p.orderGroup(order)))
}

// 同名专属分组里已有账号时直接可用，不再占用空闲账号；等待的天数同样补回。
func TestSeatPoolEntryReusesSeatGroupWithAccount(t *testing.T) {
	p := newProvEnv(t)
	u := p.customer()
	order, sub := p.onPlaceholder(u, "Standard", 30)
	p.ageSub(sub, 4*24*time.Hour)
	own := p.group("Standard:" + u.Email)
	bound := p.account(nil, own.ID)

	acc, _ := p.enter("standard")

	require.Equal(t, own.ID, p.orderGroup(order))
	require.Equal(t, []int64{bound}, p.accountsOf(own.ID))
	require.Zero(t, p.rows(own.ID, "open"))
	p.requireFreshClock(u.ID, own.ID, 30)
	require.Equal(t, []int64{acc}, p.accountsOf(p.idle["standard"].ID))
}

func TestSeatPoolEntryRollsBackFailedCustomerAndServesOthers(t *testing.T) {
	p := newProvEnv(t)
	queued := p.customer()
	g := p.buy(queued, "Standard", 30)
	u := p.customer()
	order, sub := p.onPlaceholder(u, "Standard", 30)
	k := p.key(u, p.placeholders["Standard"].ID)
	p.exec(`CREATE OR REPLACE FUNCTION seatpool_test_fail() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'injected'; END $$`)
	p.exec(`CREATE TRIGGER seatpool_test_fail BEFORE INSERT ON seat_reclaims FOR EACH ROW EXECUTE FUNCTION seatpool_test_fail()`)
	t.Cleanup(func() { p.exec(`DROP TRIGGER IF EXISTS seatpool_test_fail ON seat_reclaims`) })

	acc, fill := p.enter("standard")

	require.Equal(t, []int64{acc}, p.accountsOf(g))
	require.Len(t, fill.Assigned, 1)
	ph := p.placeholders["Standard"].ID
	require.Zero(t, p.seatGroupCount(u))
	require.Equal(t, ph, p.orderGroup(order))
	require.Equal(t, ph, p.keyGroup(k))
	require.Equal(t, sub, p.sub(u.ID, ph).id)
}

func TestSeatPoolEntryConcurrent(t *testing.T) {
	p := newProvEnv(t)
	for round := range 5 {
		u := p.customer()
		order, _ := p.onPlaceholder(u, "Standard", 30)
		acc := p.pooled("standard")
		var wg sync.WaitGroup
		for range 4 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				p.svc.OnPoolEntry(p.ctx)
			}()
		}
		wg.Wait()
		g := p.orderGroup(order)
		require.Equalf(t, 1, p.seatGroupCount(u), "round %d", round)
		require.Equalf(t, []int64{acc}, p.accountsOf(g), "round %d", round)
		require.Equalf(t, 1, p.scalar(`SELECT COUNT(*) FROM seat_reclaims WHERE group_id = $1`, g), "round %d", round)
		p.requireFreshClock(u.ID, g, 30)
	}
}

// 后台新建、编辑、批量编辑账号时直接选空闲池分组，也算入池。
func TestSeatPoolEntryThroughAccountForms(t *testing.T) {
	p := newProvEnv(t)
	adminSvc := service.NewAdminService(nil, nil, NewAdminGroupRepository(p.client, integrationDB), NewAdminAccountRepository(p.client, integrationDB, nil),
		nil, nil, nil, nil, nil, nil, nil, nil, nil, p.client, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	adminSvc.(interface {
		SetSeatPoolService(*service.SeatPoolService)
	}).SetSeatPoolService(p.svc)
	idle := []int64{p.idle["standard"].ID}
	waiting := func() int64 { return p.buy(p.customer(), "Standard", 30) }

	g := waiting()
	created, err := adminSvc.CreateAccount(p.ctx, &service.CreateAccountInput{
		Name: p.unique("new"), Platform: service.PlatformAnthropic, Type: service.AccountTypeOAuth,
		Credentials: map[string]any{"access_token": "t"}, ProxyID: &p.proxy.ID, Concurrency: 1, Priority: 1, GroupIDs: idle,
	})
	require.NoError(t, err)
	p.accounts = append(p.accounts, created.ID)
	require.Equal(t, []int64{created.ID}, p.accountsOf(g), "create")

	g = waiting()
	edited := p.account(nil)
	_, err = adminSvc.UpdateAccount(p.ctx, edited, &service.UpdateAccountInput{GroupIDs: &idle})
	require.NoError(t, err)
	require.Equal(t, []int64{edited}, p.accountsOf(g), "update")

	g = waiting()
	bulk := p.account(nil)
	_, err = adminSvc.BulkUpdateAccounts(p.ctx, &service.BulkUpdateAccountsInput{AccountIDs: []int64{bulk}, GroupIDs: &idle})
	require.NoError(t, err)
	require.Equal(t, []int64{bulk}, p.accountsOf(g), "bulk update")

	// 绑到其他分组不触发
	g = waiting()
	p.pooled("standard")
	other := []int64{p.group(p.unique("other")).ID}
	_, err = adminSvc.UpdateAccount(p.ctx, p.account(nil), &service.UpdateAccountInput{GroupIDs: &other})
	require.NoError(t, err)
	require.Empty(t, p.accountsOf(g))
}
