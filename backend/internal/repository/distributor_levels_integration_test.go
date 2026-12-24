//go:build integration

package repository

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/distributorcommission"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

var distSeq int

type distEnv struct {
	t   *testing.T
	ctx context.Context
	svc *service.DistributorService
	aff service.AffiliateRepository
}

func newDistEnv(t *testing.T) *distEnv {
	t.Helper()
	e := &distEnv{t: t, ctx: context.Background()}
	settings := NewSettingRepository(integrationEntClient)
	e.aff = NewAffiliateRepository(integrationEntClient, integrationDB)
	e.svc = service.NewDistributorService(integrationEntClient, settings, e.aff, nil, nil)
	require.NoError(t, settings.Set(e.ctx, service.SettingKeyDistributorEnabled, "true"))
	require.NoError(t, settings.Set(e.ctx, service.SettingKeyDistributorPlanTiers, `{"1":"low","2":"high"}`))
	t.Cleanup(func() { _ = settings.Set(e.ctx, service.SettingKeyDistributorEnabled, "false") })
	return e
}

func (e *distEnv) user() *service.User {
	distSeq++
	return mustCreateUser(e.t, integrationEntClient, &service.User{Email: fmt.Sprintf("dist-%d-%d@example.com", time.Now().UnixNano(), distSeq)})
}

// family 建一级、二级（高档 6 / R=10）。
func (e *distEnv) family() (parent, child *service.User) {
	parent, child = e.user(), e.user()
	_, err := e.svc.Certify(e.ctx, parent.ID, parent.ID, service.DistributorInput{})
	require.NoError(e.t, err)
	_, err = e.aff.BindInviter(e.ctx, child.ID, parent.ID)
	require.NoError(e.t, err)
	low, high := 3.0, 6.0
	_, err = e.svc.CreateChild(e.ctx, parent.ID, service.DistributorChildCreate{Email: " " + child.Email + " ",
		LowAmountUSD: &low, HighAmountUSD: &high})
	require.NoError(e.t, err)
	return parent, child
}

func (e *distEnv) order(inviter *service.User) *dbent.PaymentOrder {
	buyer := e.user()
	_, err := e.aff.BindInviter(e.ctx, buyer.ID, inviter.ID)
	require.NoError(e.t, err)
	now := time.Now().Add(time.Minute)
	distSeq++
	no := fmt.Sprintf("DIST-%d-%d", now.UnixNano(), distSeq)
	o, err := integrationEntClient.PaymentOrder.Create().SetUserID(buyer.ID).SetUserEmail(buyer.Email).SetUserName("n").
		SetAmount(350).SetPayAmount(350).SetRechargeCode(no).SetPaymentType("stripe").SetPaymentTradeNo(no).
		SetExpiresAt(now).SetClientIP("127.0.0.1").SetSrcHost("test").SetOrderType("subscription").SetPlanID(2).
		SetStatus(service.OrderStatusCompleted).SetPaidAt(now).SetCompletedAt(now).Save(e.ctx)
	require.NoError(e.t, err)
	return o
}

func (e *distEnv) rows(orderID int64) []*dbent.DistributorCommission {
	list, err := integrationEntClient.DistributorCommission.Query().Where(distributorcommission.OrderIDEQ(orderID)).
		Order(dbent.Asc(distributorcommission.FieldRole)).All(e.ctx)
	require.NoError(e.t, err)
	return list
}

func TestDistributorLevelsMigration(t *testing.T) {
	ctx := context.Background()
	sqlText, err := migrations.FS.ReadFile("256_distributor_levels.sql")
	require.NoError(t, err)
	_, err = integrationDB.ExecContext(ctx, string(sqlText)) // 可重入
	require.NoError(t, err)

	unique := map[string]bool{}
	rs, err := integrationDB.QueryContext(ctx, `SELECT indexname, indexdef LIKE 'CREATE UNIQUE%' FROM pg_indexes
		WHERE tablename IN ('distributors', 'distributor_commissions')`)
	require.NoError(t, err)
	defer func() { _ = rs.Close() }()
	for rs.Next() {
		var name string
		var u bool
		require.NoError(t, rs.Scan(&name, &u))
		unique[name] = u
	}
	require.NoError(t, rs.Err())
	require.True(t, unique["uq_distributor_commissions_invitee_role_first"])
	require.NotContains(t, unique, "uq_distributor_commissions_invitee_role")
	require.True(t, unique["uq_distributor_commissions_order_role"])
	require.Contains(t, unique, "idx_distributors_parent")
	require.NotContains(t, unique, "uq_distributor_commissions_invitee")
	require.NotContains(t, unique, "uq_distributor_commissions_order")
}

func TestDistributorLevelsAtomicInsert(t *testing.T) {
	e := newDistEnv(t)
	parent, child := e.family()
	o := e.order(child)
	// 让数据库拒绝第二笔（parent 行），第一笔必须一并回滚。触发器仅限本测试的一级。
	_, err := integrationDB.ExecContext(e.ctx, fmt.Sprintf(`
CREATE OR REPLACE FUNCTION dist_test_reject() RETURNS trigger AS $$ BEGIN RAISE EXCEPTION 'injected'; END $$ LANGUAGE plpgsql;
CREATE TRIGGER dist_test_reject BEFORE INSERT ON distributor_commissions FOR EACH ROW
WHEN (NEW.role = 'parent' AND NEW.distributor_id = %d) EXECUTE FUNCTION dist_test_reject();`, parent.ID))
	require.NoError(t, err)
	drop := func() {
		_, err := integrationDB.ExecContext(e.ctx, `DROP TRIGGER IF EXISTS dist_test_reject ON distributor_commissions`)
		require.NoError(t, err)
	}
	t.Cleanup(drop)

	_, err = e.svc.AccrueForOrder(e.ctx, o.ID)
	require.ErrorContains(t, err, "injected")
	require.Empty(t, e.rows(o.ID))

	drop()
	c, err := e.svc.AccrueForOrder(e.ctx, o.ID)
	require.NoError(t, err)
	require.Equal(t, child.ID, c.DistributorID)
	require.Len(t, e.rows(o.ID), 2)
}

func TestDistributorLevelsConcurrentAccrue(t *testing.T) {
	e := newDistEnv(t)
	parent, child := e.family()
	run := func(orderID int64) []*dbent.DistributorCommission {
		const n = 8
		var wg sync.WaitGroup
		start := make(chan struct{})
		got := make([]*dbent.DistributorCommission, n)
		errs := make([]error, n)
		for i := range n {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				got[i], errs[i] = e.svc.AccrueForOrder(e.ctx, orderID)
			}()
		}
		close(start)
		wg.Wait()
		for i := range n {
			require.NoError(t, errs[i])
			require.NotNil(t, got[i])
			require.Equal(t, got[0].ID, got[i].ID)
		}
		return e.rows(orderID)
	}
	for range 5 {
		rows := run(e.order(child).ID)
		require.Len(t, rows, 2)
		require.Equal(t, "direct", rows[0].Role)
		require.Equal(t, child.ID, rows[0].DistributorID)
		require.InDelta(t, 6, rows[0].AmountUsd, 1e-9)
		require.Equal(t, "parent", rows[1].Role)
		require.Equal(t, parent.ID, rows[1].DistributorID)
		require.InDelta(t, 4, rows[1].AmountUsd, 1e-9)
		require.Equal(t, child.ID, *rows[1].SourceDistributorID)

		rows = run(e.order(parent).ID) // 一级直邀仍只有一笔
		require.Len(t, rows, 1)
		require.InDelta(t, 10, rows[0].AmountUsd, 1e-9)
	}

	// 列表中的分组汇总在 PostgreSQL 上可执行
	list, total, err := e.svc.ListChildren(e.ctx, parent.ID, 1, 20)
	require.NoError(t, err)
	require.Equal(t, 1, total)
	require.Equal(t, 5, list[0].ConvertedCount)
	require.InDelta(t, 20, list[0].ParentIncomeUSD, 1e-9)
	view, err := e.svc.GetDistributor(e.ctx, parent.ID)
	require.NoError(t, err)
	require.Equal(t, 1, view.ChildCount)
	require.Equal(t, 5, view.ConvertedCount)
}

// renewOrder 为首单订单的客户再下一单。
func (e *distEnv) renewOrder(first *dbent.PaymentOrder) *dbent.PaymentOrder {
	distSeq++
	now := first.PaidAt.Add(time.Duration(distSeq) * time.Second)
	no := fmt.Sprintf("DIST-R-%d-%d", now.UnixNano(), distSeq)
	o, err := integrationEntClient.PaymentOrder.Create().SetUserID(first.UserID).SetUserEmail(first.UserEmail).SetUserName("n").
		SetAmount(350).SetPayAmount(350).SetRechargeCode(no).SetPaymentType("stripe").SetPaymentTradeNo(no).
		SetExpiresAt(now).SetClientIP("127.0.0.1").SetSrcHost("test").SetOrderType("subscription").SetPlanID(2).
		SetProviderSnapshot(map[string]any{"currency": "HKD"}).
		SetStatus(service.OrderStatusCompleted).SetPaidAt(now).SetCompletedAt(now).Save(e.ctx)
	require.NoError(e.t, err)
	return o
}

func TestDistributorLevelsRenewal(t *testing.T) {
	e := newDistEnv(t)
	parent, child := e.family()
	pct := func(v float64) *service.RenewalRule {
		return &service.RenewalRule{Mode: service.RenewalModePercent, Percent: &v}
	}
	_, err := e.svc.Update(e.ctx, parent.ID, service.DistributorInput{Renewal: pct(10)})
	require.NoError(t, err)
	_, err = e.svc.UpdateChild(e.ctx, parent.ID, child.ID, service.DistributorChildPatch{Renewal: pct(6)})
	require.NoError(t, err)

	first := e.order(child)
	_, err = e.svc.AccrueForOrder(e.ctx, first.ID)
	require.NoError(t, err)

	// 同一客户两笔续订可写；并发记同一订单不重复
	for range 2 {
		o := e.renewOrder(first)
		const n = 8
		var wg sync.WaitGroup
		start := make(chan struct{})
		errs := make([]error, n)
		for i := range n {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				_, errs[i] = e.svc.AccrueForOrder(e.ctx, o.ID)
			}()
		}
		close(start)
		wg.Wait()
		for i := range n {
			require.NoError(t, errs[i])
		}
		rows := e.rows(o.ID)
		require.Len(t, rows, 2)
		require.Equal(t, service.CommissionKindRenewal, rows[0].Kind)
		require.InDelta(t, 2.69, rows[0].AmountUsd, 1e-9)
		require.InDelta(t, 1.79, rows[1].AmountUsd, 1e-9)
	}

	// 一级直邀续订（无二级行锁）并发
	direct := e.order(parent)
	o := e.renewOrder(direct)
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = e.svc.AccrueForOrder(e.ctx, o.ID)
		}()
	}
	wg.Wait()
	for _, err := range errs {
		require.NoError(t, err)
	}
	require.Len(t, e.rows(o.ID), 1)

	// 同一客户第二笔 first 被唯一索引拒绝
	_, err = integrationEntClient.DistributorCommission.Create().SetDistributorID(child.ID).SetInviteeUserID(first.UserID).
		SetOrderID(e.renewOrder(first).ID).SetTier("high").SetAmountUsd(1).SetOrderCompletedAt(time.Now()).
		SetEligibleAt(time.Now()).Save(e.ctx)
	require.True(t, dbent.IsConstraintError(err), "%v", err)
}
