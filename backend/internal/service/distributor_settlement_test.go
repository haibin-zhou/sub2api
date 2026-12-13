//go:build unit

package service

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/ent/distributorcommission"
	"github.com/Wei-Shaw/sub2api/ent/redeemcode"
	"github.com/stretchr/testify/require"
)

// sqlite 测试驱动无法回读带 +08:00 偏移的时间，订单时间统一用 UTC。
func dayUTC(s string) time.Time { return day(s).UTC() }

func TestRunSettlement_BillsEligibleVoidsRefundedKeepsYoung(t *testing.T) {
	f := newDistFixture(t)
	d := f.user("d@x.com")
	_, err := f.certify(d.ID, 1, DistributorInput{})
	require.NoError(t, err)
	settle := day("2026-12-31")

	mk := func(email string, plan int64, completed time.Time, status string) int64 {
		b := f.user(email)
		f.aff.inviter[b.ID] = d.ID
		o := f.order(b, plan, OrderStatusCompleted, completed)
		c, err := f.svc.AccrueForOrder(f.ctx, o.ID)
		require.NoError(t, err)
		if status != OrderStatusCompleted {
			_, err = f.c.PaymentOrder.UpdateOneID(o.ID).SetStatus(status).Save(f.ctx)
			require.NoError(t, err)
		}
		return c.ID
	}
	old := mk("a@x.com", 2, dayUTC("2026-11-20"), OrderStatusCompleted)                    // 满期，高档 10
	edge := mk("b@x.com", 1, dayUTC("2026-12-01").Add(23*time.Hour), OrderStatusCompleted) // 12-31 23:00 满期，5
	young := mk("c@x.com", 1, dayUTC("2026-12-05"), OrderStatusCompleted)                  // 1-04 满期，留下期
	refunded := mk("e@x.com", 1, dayUTC("2026-11-20"), OrderStatusRefunded)
	youngRefunded := mk("g@x.com", 1, dayUTC("2026-12-05"), OrderStatusPartiallyRefunded) // 未满期也要作废

	res, err := f.svc.RunSettlement(f.ctx, settle)
	require.NoError(t, err)
	require.Equal(t, "2026-12", res.Period)
	require.Equal(t, 1, res.Statements)
	require.Equal(t, 2, res.Billed)
	require.Equal(t, 2, res.Voided)

	status := func(id int64) string { return f.c.DistributorCommission.GetX(f.ctx, id).Status }
	require.Equal(t, CommissionStatusBilled, status(old))
	require.Equal(t, CommissionStatusBilled, status(edge))
	require.Equal(t, CommissionStatusPending, status(young))
	require.Equal(t, CommissionStatusVoid, status(refunded))
	require.Equal(t, CommissionStatusVoid, status(youngRefunded))

	st := f.c.DistributorStatement.Query().OnlyX(f.ctx)
	require.Equal(t, 2, st.CommissionCount)
	require.InDelta(t, 15, st.TotalUsd, 1e-9)

	res2, err := f.svc.RunSettlement(f.ctx, settle) // 幂等
	require.NoError(t, err)
	require.Equal(t, 0, res2.Billed)
	require.Equal(t, 0, res2.Voided)
	require.Equal(t, 1, f.c.DistributorStatement.Query().CountX(f.ctx))
	st = f.c.DistributorStatement.Query().OnlyX(f.ctx)
	require.Equal(t, 2, st.CommissionCount)
	require.InDelta(t, 15, st.TotalUsd, 1e-9)
}

func TestRunSettlement_PaidStatementLeavesNewCommissionPending(t *testing.T) {
	f := newDistFixture(t)
	d, b1, b2 := f.user("d@x.com"), f.user("b1@x.com"), f.user("b2@x.com")
	_, _ = f.certify(d.ID, 1, DistributorInput{})
	f.aff.inviter[b1.ID], f.aff.inviter[b2.ID] = d.ID, d.ID
	_, err := f.svc.AccrueForOrder(f.ctx, f.order(b1, 2, OrderStatusCompleted, dayUTC("2026-11-01")).ID)
	require.NoError(t, err)
	_, err = f.svc.RunSettlement(f.ctx, day("2026-12-31"))
	require.NoError(t, err)
	st := f.c.DistributorStatement.Query().OnlyX(f.ctx)
	_, err = f.svc.ConfirmStatement(f.ctx, st.ID, 1)
	require.NoError(t, err)

	late, err := f.svc.AccrueForOrder(f.ctx, f.order(b2, 1, OrderStatusCompleted, dayUTC("2026-11-02")).ID)
	require.NoError(t, err)
	res, err := f.svc.RunSettlement(f.ctx, day("2026-12-31"))
	require.NoError(t, err)
	require.Equal(t, 0, res.Billed)
	require.Equal(t, CommissionStatusPending, f.c.DistributorCommission.GetX(f.ctx, late.ID).Status)
	require.Equal(t, 1, f.c.DistributorStatement.Query().CountX(f.ctx))
	st = f.c.DistributorStatement.GetX(f.ctx, st.ID)
	require.InDelta(t, 10, st.TotalUsd, 1e-9)

	// 下期结算归入新账单
	res, err = f.svc.RunSettlement(f.ctx, day("2027-01-29"))
	require.NoError(t, err)
	require.Equal(t, "2027-01", res.Period)
	require.Equal(t, 1, res.Billed)
	require.Equal(t, 2, f.c.DistributorStatement.Query().CountX(f.ctx))
}

type recordingInvalidator struct{ ids []int64 }

func (r *recordingInvalidator) InvalidateAuthCacheByUserID(_ context.Context, id int64) {
	r.ids = append(r.ids, id)
}
func (r *recordingInvalidator) InvalidateAuthCacheByKey(context.Context, string)    {}
func (r *recordingInvalidator) InvalidateAuthCacheByGroupID(context.Context, int64) {}

func TestConfirmStatement_CreditsBalanceOnce(t *testing.T) {
	f := newDistFixture(t)
	inv := &recordingInvalidator{}
	f.svc.authCacheInvalidator = inv
	d, b := f.user("d@x.com"), f.user("b@x.com")
	_, _ = f.certify(d.ID, 1, DistributorInput{})
	f.aff.inviter[b.ID] = d.ID
	_, err := f.svc.AccrueForOrder(f.ctx, f.order(b, 2, OrderStatusCompleted, dayUTC("2026-11-01")).ID)
	require.NoError(t, err)
	_, err = f.svc.RunSettlement(f.ctx, day("2026-12-31"))
	require.NoError(t, err)
	st := f.c.DistributorStatement.Query().OnlyX(f.ctx)

	st, err = f.svc.AddAdjustment(f.ctx, st.ID, 1, -2, "扣减测试")
	require.NoError(t, err)
	require.InDelta(t, 8, st.TotalUsd, 1e-9)
	require.Len(t, st.Adjustments, 1)

	paid, err := f.svc.ConfirmStatement(f.ctx, st.ID, 1)
	require.NoError(t, err)
	require.Equal(t, "paid", paid.Status)
	require.NotNil(t, paid.BalanceRecordID)
	require.InDelta(t, 8, f.c.User.GetX(f.ctx, d.ID).Balance, 1e-9)
	require.Equal(t, 1, f.c.RedeemCode.Query().Where(redeemcode.TypeEQ(RedeemTypeDistributor)).CountX(f.ctx))
	require.Equal(t, 1, f.c.DistributorCommission.Query().Where(distributorcommission.StatusEQ(CommissionStatusSettled)).CountX(f.ctx))
	require.Equal(t, []int64{d.ID}, inv.ids)

	_, err = f.svc.ConfirmStatement(f.ctx, st.ID, 1)
	require.ErrorIs(t, err, ErrDistributorStatementNotUnpaid)
	require.InDelta(t, 8, f.c.User.GetX(f.ctx, d.ID).Balance, 1e-9, "不能重复入账")
	require.Equal(t, 1, f.c.RedeemCode.Query().CountX(f.ctx))
	_, err = f.svc.AddAdjustment(f.ctx, st.ID, 1, 1, "x")
	require.ErrorIs(t, err, ErrDistributorStatementNotUnpaid)
}

func TestConfirmStatement_NegativeTotalRejected(t *testing.T) {
	f := newDistFixture(t)
	d, b := f.user("d@x.com"), f.user("b@x.com")
	_, _ = f.certify(d.ID, 1, DistributorInput{})
	f.aff.inviter[b.ID] = d.ID
	_, err := f.svc.AccrueForOrder(f.ctx, f.order(b, 1, OrderStatusCompleted, dayUTC("2026-11-01")).ID)
	require.NoError(t, err)
	_, err = f.svc.RunSettlement(f.ctx, day("2026-12-31"))
	require.NoError(t, err)
	st := f.c.DistributorStatement.Query().OnlyX(f.ctx)
	_, err = f.svc.AddAdjustment(f.ctx, st.ID, 1, -50, "大额扣减")
	require.NoError(t, err)

	_, err = f.svc.ConfirmStatement(f.ctx, st.ID, 1)
	require.ErrorIs(t, err, ErrDistributorStatementNegative)
	st = f.c.DistributorStatement.GetX(f.ctx, st.ID)
	require.Equal(t, "unpaid", st.Status)
	require.Nil(t, st.PaidAt)
	require.InDelta(t, 0, f.c.User.GetX(f.ctx, d.ID).Balance, 1e-9)
}

func TestAddAdjustment_Validation(t *testing.T) {
	f := newDistFixture(t)
	d, b := f.user("d@x.com"), f.user("b@x.com")
	_, _ = f.certify(d.ID, 1, DistributorInput{})
	f.aff.inviter[b.ID] = d.ID
	_, _ = f.svc.AccrueForOrder(f.ctx, f.order(b, 1, OrderStatusCompleted, dayUTC("2026-11-01")).ID)
	_, _ = f.svc.RunSettlement(f.ctx, day("2026-12-31"))
	st := f.c.DistributorStatement.Query().OnlyX(f.ctx)

	_, err := f.svc.AddAdjustment(f.ctx, st.ID, 1, 3, "")
	require.Error(t, err)
	_, err = f.svc.AddAdjustment(f.ctx, st.ID, 1, 0, "zero")
	require.Error(t, err)
	_, err = f.svc.AddAdjustment(f.ctx, 9999, 1, 1, "x")
	require.ErrorIs(t, err, ErrDistributorStatementNotFound)
	st, err = f.svc.AddAdjustment(f.ctx, st.ID, 1, 3, "a")
	require.NoError(t, err)
	st, err = f.svc.AddAdjustment(f.ctx, st.ID, 1, -1, "b")
	require.NoError(t, err)
	require.Len(t, st.Adjustments, 2)
	require.InDelta(t, 2, st.AdjustmentUsd, 1e-9)
	require.InDelta(t, 7, st.TotalUsd, 1e-9)
}

func TestDueSettlementDay(t *testing.T) {
	f := newDistFixture(t)
	at := func(s string) time.Time { t, _ := time.ParseInLocation("2006-01-02 15:04", s, distributorTZ); return t }
	_, ok := f.svc.DueSettlementDay(f.ctx, at("2026-12-31 09:59"))
	require.False(t, ok)
	d, ok := f.svc.DueSettlementDay(f.ctx, at("2026-12-31 10:00"))
	require.True(t, ok)
	require.Equal(t, day("2026-12-31"), d)
	_, ok = f.svc.DueSettlementDay(f.ctx, at("2026-12-30 12:00"))
	require.False(t, ok)
}

// 并发交错：候选列表算出后、结算事务开始前，一条佣金被管理员作废；结算不得把它计入账单。
func TestRunSettlement_ConcurrentVoidIsNotOverwritten(t *testing.T) {
	f := newDistFixture(t)
	d, b1, b2 := f.user("d@x.com"), f.user("b1@x.com"), f.user("b2@x.com")
	_, _ = f.certify(d.ID, 1, DistributorInput{})
	f.aff.inviter[b1.ID], f.aff.inviter[b2.ID] = d.ID, d.ID
	c1, err := f.svc.AccrueForOrder(f.ctx, f.order(b1, 2, OrderStatusCompleted, dayUTC("2026-11-01")).ID)
	require.NoError(t, err)
	c2, err := f.svc.AccrueForOrder(f.ctx, f.order(b2, 1, OrderStatusCompleted, dayUTC("2026-11-01")).ID)
	require.NoError(t, err)
	f.svc.beforeSettle = func(ctx context.Context, _ int64) error {
		return f.svc.VoidCommission(ctx, c1.ID, "manual")
	}

	res, err := f.svc.RunSettlement(f.ctx, day("2026-12-31"))
	require.NoError(t, err)
	require.Equal(t, 1, res.Billed)
	require.Equal(t, CommissionStatusVoid, f.c.DistributorCommission.GetX(f.ctx, c1.ID).Status)
	require.Equal(t, CommissionStatusBilled, f.c.DistributorCommission.GetX(f.ctx, c2.ID).Status)
	st := f.c.DistributorStatement.Query().OnlyX(f.ctx)
	require.Equal(t, 1, st.CommissionCount)
	require.InDelta(t, 5, st.TotalUsd, 1e-9)
}

// 反向交错：候选是 pending 的退款佣金，事务开始前已被他人结算为 billed/settled，不得被改回 void。
func TestRunSettlement_ConcurrentSettleNotVoided(t *testing.T) {
	f := newDistFixture(t)
	d, b := f.user("d@x.com"), f.user("b@x.com")
	_, _ = f.certify(d.ID, 1, DistributorInput{})
	f.aff.inviter[b.ID] = d.ID
	o := f.order(b, 1, OrderStatusCompleted, dayUTC("2026-11-01"))
	c, err := f.svc.AccrueForOrder(f.ctx, o.ID)
	require.NoError(t, err)
	_, err = f.c.PaymentOrder.UpdateOneID(o.ID).SetStatus(OrderStatusRefunded).Save(f.ctx)
	require.NoError(t, err)
	f.svc.beforeSettle = func(ctx context.Context, _ int64) error {
		_, err := f.c.DistributorCommission.UpdateOneID(c.ID).SetStatus(CommissionStatusSettled).Save(ctx)
		return err
	}
	res, err := f.svc.RunSettlement(f.ctx, day("2026-12-31"))
	require.NoError(t, err)
	require.Equal(t, 0, res.Voided)
	require.Equal(t, CommissionStatusSettled, f.c.DistributorCommission.GetX(f.ctx, c.ID).Status)
}

func TestRunSettlement_OneDistributorFailureDoesNotBlockOthers(t *testing.T) {
	f := newDistFixture(t)
	d1, d2, b1, b2 := f.user("d1@x.com"), f.user("d2@x.com"), f.user("b1@x.com"), f.user("b2@x.com")
	for _, d := range []int64{d1.ID, d2.ID} {
		_, err := f.certify(d, 1, DistributorInput{})
		require.NoError(t, err)
	}
	f.aff.inviter[b1.ID], f.aff.inviter[b2.ID] = d1.ID, d2.ID
	_, err := f.svc.AccrueForOrder(f.ctx, f.order(b1, 1, OrderStatusCompleted, dayUTC("2026-11-01")).ID)
	require.NoError(t, err)
	_, err = f.svc.AccrueForOrder(f.ctx, f.order(b2, 1, OrderStatusCompleted, dayUTC("2026-11-01")).ID)
	require.NoError(t, err)
	f.svc.beforeSettle = func(_ context.Context, id int64) error {
		if id == d1.ID {
			return errors.New("boom")
		}
		return nil
	}
	res, err := f.svc.RunSettlement(f.ctx, day("2026-12-31"))
	require.Error(t, err)
	require.NotNil(t, res)
	require.Equal(t, 1, res.Billed)
	require.Equal(t, 1, res.Statements)
	st := f.c.DistributorStatement.Query().OnlyX(f.ctx)
	require.Equal(t, d2.ID, st.DistributorID)
	// 失败的分销商下次运行可补结
	f.svc.beforeSettle = nil
	res, err = f.svc.RunSettlement(f.ctx, day("2026-12-31"))
	require.NoError(t, err)
	require.Equal(t, 1, res.Billed)
}

type stubBillingCache struct {
	BillingCache
	invalidated []int64
}

func (s *stubBillingCache) InvalidateUserBalance(_ context.Context, id int64) error {
	s.invalidated = append(s.invalidated, id)
	return nil
}

func TestConfirmStatement_ZeroTotalNoCredit(t *testing.T) {
	f := newDistFixture(t)
	inv, bc := &recordingInvalidator{}, &stubBillingCache{}
	f.svc.authCacheInvalidator = inv
	f.svc.billingCache = &BillingCacheService{cache: bc}
	d, b := f.user("d@x.com"), f.user("b@x.com")
	_, _ = f.certify(d.ID, 1, DistributorInput{})
	f.aff.inviter[b.ID] = d.ID
	_, err := f.svc.AccrueForOrder(f.ctx, f.order(b, 1, OrderStatusCompleted, dayUTC("2026-11-01")).ID)
	require.NoError(t, err)
	_, err = f.svc.RunSettlement(f.ctx, day("2026-12-31"))
	require.NoError(t, err)
	st := f.c.DistributorStatement.Query().OnlyX(f.ctx)
	_, err = f.svc.AddAdjustment(f.ctx, st.ID, 1, -5, "抵消")
	require.NoError(t, err)

	paid, err := f.svc.ConfirmStatement(f.ctx, st.ID, 1)
	require.NoError(t, err)
	require.Equal(t, "paid", paid.Status)
	require.Nil(t, paid.BalanceRecordID)
	require.InDelta(t, 0, f.c.User.GetX(f.ctx, d.ID).Balance, 1e-9)
	require.Equal(t, 0, f.c.RedeemCode.Query().CountX(f.ctx))
	require.Empty(t, inv.ids)
	require.Empty(t, bc.invalidated)
	require.Equal(t, 1, f.c.DistributorCommission.Query().Where(distributorcommission.StatusEQ(CommissionStatusSettled)).CountX(f.ctx))
}

func TestConfirmStatement_InvalidatesBillingCacheAfterCredit(t *testing.T) {
	f := newDistFixture(t)
	bc := &stubBillingCache{}
	f.svc.billingCache = &BillingCacheService{cache: bc}
	d, b := f.user("d@x.com"), f.user("b@x.com")
	_, _ = f.certify(d.ID, 1, DistributorInput{})
	f.aff.inviter[b.ID] = d.ID
	_, _ = f.svc.AccrueForOrder(f.ctx, f.order(b, 1, OrderStatusCompleted, dayUTC("2026-11-01")).ID)
	_, _ = f.svc.RunSettlement(f.ctx, day("2026-12-31"))
	st := f.c.DistributorStatement.Query().OnlyX(f.ctx)
	paid, err := f.svc.ConfirmStatement(f.ctx, st.ID, 1)
	require.NoError(t, err)
	require.Equal(t, []int64{d.ID}, bc.invalidated)
	rc := f.c.RedeemCode.Query().OnlyX(f.ctx)
	require.NotNil(t, paid.PaidAt)
	require.True(t, paid.PaidAt.Equal(*rc.UsedAt), "paid_at 与 used_at 同一时刻")
}

// ---- B4：退款中间态保持 pending ----

func TestRunSettlement_RefundInProgressKeepsPending(t *testing.T) {
	f := newDistFixture(t)
	d := f.user("d@x.com")
	_, err := f.certify(d.ID, 1, DistributorInput{})
	require.NoError(t, err)
	ids := map[string]int64{}
	for i, st := range []string{OrderStatusRefundRequested, OrderStatusRefunding, OrderStatusRefundPending} {
		b := f.user(fmt.Sprintf("b%d@x.com", i))
		f.aff.inviter[b.ID] = d.ID
		o := f.order(b, 1, OrderStatusCompleted, dayUTC("2026-11-01")) // 已满期
		c, err := f.svc.AccrueForOrder(f.ctx, o.ID)
		require.NoError(t, err)
		_, err = f.c.PaymentOrder.UpdateOneID(o.ID).SetStatus(st).Save(f.ctx)
		require.NoError(t, err)
		ids[st] = c.ID
	}
	res, err := f.svc.RunSettlement(f.ctx, day("2026-12-31"))
	require.NoError(t, err)
	require.Equal(t, 0, res.Billed)
	require.Equal(t, 0, res.Voided)
	for st, id := range ids {
		c := f.c.DistributorCommission.GetX(f.ctx, id)
		require.Equal(t, CommissionStatusPending, c.Status, st)
		require.Nil(t, c.StatementID, st)
	}
}

// ---- B5：确认入账时分销商用户已软删除 ----

func TestConfirmStatement_RejectsSoftDeletedDistributor(t *testing.T) {
	f := newDistFixture(t)
	d, b := f.user("d@x.com"), f.user("b@x.com")
	_, _ = f.certify(d.ID, 1, DistributorInput{})
	f.aff.inviter[b.ID] = d.ID
	_, err := f.svc.AccrueForOrder(f.ctx, f.order(b, 1, OrderStatusCompleted, dayUTC("2026-11-01")).ID)
	require.NoError(t, err)
	_, err = f.svc.RunSettlement(f.ctx, day("2026-12-31"))
	require.NoError(t, err)
	st := f.c.DistributorStatement.Query().OnlyX(f.ctx)
	require.NoError(t, f.c.User.DeleteOneID(d.ID).Exec(f.ctx))

	_, err = f.svc.ConfirmStatement(f.ctx, st.ID, 1)
	require.ErrorIs(t, err, ErrDistributorUserDeleted)
	st = f.c.DistributorStatement.GetX(f.ctx, st.ID)
	require.Equal(t, StatementStatusUnpaid, st.Status)
	require.Equal(t, 0, f.c.RedeemCode.Query().CountX(f.ctx))
	require.Equal(t, CommissionStatusBilled, f.c.DistributorCommission.Query().OnlyX(f.ctx).Status)
}

// ---- B6：调整额上限与两位小数 ----

func TestAddAdjustment_BoundsAndRounding(t *testing.T) {
	f := newDistFixture(t)
	d, b := f.user("d@x.com"), f.user("b@x.com")
	_, _ = f.certify(d.ID, 1, DistributorInput{})
	f.aff.inviter[b.ID] = d.ID
	_, _ = f.svc.AccrueForOrder(f.ctx, f.order(b, 1, OrderStatusCompleted, dayUTC("2026-11-01")).ID)
	_, _ = f.svc.RunSettlement(f.ctx, day("2026-12-31"))
	st := f.c.DistributorStatement.Query().OnlyX(f.ctx)

	for _, amt := range []float64{1000.01, -1000.5, 5000, 0.004} {
		_, err := f.svc.AddAdjustment(f.ctx, st.ID, 1, amt, "x")
		require.ErrorIs(t, err, ErrDistributorAdjustmentInvalid, "%v", amt)
	}
	st, err := f.svc.AddAdjustment(f.ctx, st.ID, 1, 1.236, "round")
	require.NoError(t, err)
	require.Equal(t, 1.24, st.Adjustments[0].AmountUSD)
	st, err = f.svc.AddAdjustment(f.ctx, st.ID, 1, -1000, "max")
	require.NoError(t, err)
	require.Len(t, st.Adjustments, 2)
	require.InDelta(t, -998.76, st.AdjustmentUsd, 1e-9)
}

// ---- B7：空账单不可确认 ----

func TestConfirmStatement_RejectsEmptyStatement(t *testing.T) {
	f := newDistFixture(t)
	d := f.user("d@x.com")
	_, _ = f.certify(d.ID, 1, DistributorInput{})
	st, err := f.c.DistributorStatement.Create().SetDistributorID(d.ID).SetPeriod("2026-12").SetSettleDate("2026-12-31").Save(f.ctx)
	require.NoError(t, err)
	_, err = f.svc.ConfirmStatement(f.ctx, st.ID, 1)
	require.ErrorIs(t, err, ErrDistributorStatementEmpty)
	require.Equal(t, StatementStatusUnpaid, f.c.DistributorStatement.GetX(f.ctx, st.ID).Status)

	// 有调整额（即使无佣金）则允许确认。
	_, err = f.svc.AddAdjustment(f.ctx, st.ID, 1, 3, "补发")
	require.NoError(t, err)
	paid, err := f.svc.ConfirmStatement(f.ctx, st.ID, 1)
	require.NoError(t, err)
	require.Equal(t, StatementStatusPaid, paid.Status)
	require.InDelta(t, 3, f.c.User.GetX(f.ctx, d.ID).Balance, 1e-9)
}

func TestConfirmStatement_RejectsStatementEmptiedByVoid(t *testing.T) {
	f := newDistFixture(t)
	d, b := f.user("d@x.com"), f.user("b@x.com")
	_, _ = f.certify(d.ID, 1, DistributorInput{})
	f.aff.inviter[b.ID] = d.ID
	c, err := f.svc.AccrueForOrder(f.ctx, f.order(b, 1, OrderStatusCompleted, dayUTC("2026-11-01")).ID)
	require.NoError(t, err)
	_, err = f.svc.RunSettlement(f.ctx, day("2026-12-31"))
	require.NoError(t, err)
	require.NoError(t, f.svc.VoidCommission(f.ctx, c.ID, "x"))
	st := f.c.DistributorStatement.Query().OnlyX(f.ctx)
	_, err = f.svc.ConfirmStatement(f.ctx, st.ID, 1)
	require.ErrorIs(t, err, ErrDistributorStatementEmpty)
}
