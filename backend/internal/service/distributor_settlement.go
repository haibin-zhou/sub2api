package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/distributorcommission"
	"github.com/Wei-Shaw/sub2api/ent/distributorstatement"
	"github.com/Wei-Shaw/sub2api/ent/user"
	"github.com/Wei-Shaw/sub2api/internal/domain"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	StatementStatusUnpaid = "unpaid"
	StatementStatusPaid   = "paid"
	distributorSettleHour = 10
	// distributorMaxAdjustmentUSD 单笔手动调整额上限（绝对值）。
	distributorMaxAdjustmentUSD = 1000
)

var (
	ErrDistributorStatementNotUnpaid = infraerrors.Conflict("DISTRIBUTOR_STATEMENT_NOT_UNPAID", "statement is not unpaid")
	ErrDistributorStatementNegative  = infraerrors.BadRequest("DISTRIBUTOR_STATEMENT_NEGATIVE", "statement total is negative")
	ErrDistributorStatementNotFound  = infraerrors.NotFound("DISTRIBUTOR_STATEMENT_NOT_FOUND", "statement not found")
	ErrDistributorAdjustmentInvalid  = infraerrors.BadRequest("DISTRIBUTOR_ADJUSTMENT_INVALID", "reason is required and amount must be non-zero within ±1000")
	ErrDistributorStatementEmpty     = infraerrors.Conflict("DISTRIBUTOR_STATEMENT_EMPTY", "statement has no commissions or adjustments")
)

// distributorRefundedStatuses 已退款（含部分退款）：佣金作废。
var distributorRefundedStatuses = []string{OrderStatusPartiallyRefunded, OrderStatusRefunded}

// distributorRefundInProgressStatuses 退款处理中：佣金保持 pending，等退款结果再定（不计入账单也不作废）。
var distributorRefundInProgressStatuses = []string{OrderStatusRefundRequested, OrderStatusRefunding, OrderStatusRefundPending}

type SettlementResult struct {
	Period     string `json:"period"`
	SettleDate string `json:"settle_date"`
	Statements int    `json:"statements"`
	Billed     int    `json:"billed"`
	Voided     int    `json:"voided"`
}

// DueSettlementDay 当 now 为当月最后工作日且已过 10:00（UTC+8）时返回当天 00:00。
func (s *DistributorService) DueSettlementDay(ctx context.Context, now time.Time) (time.Time, bool) {
	st := s.LoadSettings(ctx)
	local := now.In(distributorTZ)
	last := DistributorLastWorkdayOfMonth(local.Year(), local.Month(), st.Holidays, st.ExtraWorkdays)
	if local.Format(distributorDateLayout) != last.Format(distributorDateLayout) || local.Hour() < distributorSettleHour {
		return time.Time{}, false
	}
	return last, true
}

// RunSettlement 把满期佣金归入分销商本期账单、作废已退款订单的佣金。每个分销商一个事务，幂等。
func (s *DistributorService) RunSettlement(ctx context.Context, settleDay time.Time) (*SettlementResult, error) {
	settleDay = settleDay.In(distributorTZ)
	cutoff := time.Date(settleDay.Year(), settleDay.Month(), settleDay.Day(), 23, 59, 59, 0, distributorTZ)
	res := &SettlementResult{Period: DistributorPeriod(settleDay), SettleDate: settleDay.Format(distributorDateLayout)}

	pending, err := s.entClient.DistributorCommission.Query().
		Where(distributorcommission.StatusEQ(CommissionStatusPending)).All(ctx)
	if err != nil {
		return nil, err
	}
	byDist := map[int64][]*dbent.DistributorCommission{}
	var order []int64
	for _, c := range pending {
		if _, ok := byDist[c.DistributorID]; !ok {
			order = append(order, c.DistributorID)
		}
		byDist[c.DistributorID] = append(byDist[c.DistributorID], c)
	}
	var errs []error
	for _, distID := range order {
		var billed, voided int
		err := error(nil)
		if s.beforeSettle != nil {
			err = s.beforeSettle(ctx, distID)
		}
		if err == nil {
			billed, voided, err = s.settleOne(ctx, distID, byDist[distID], res.Period, res.SettleDate, cutoff)
		}
		if err != nil {
			// 单个分销商失败不阻断其余分销商；已回滚的事务不产生部分结果。
			slog.Error("distributor: settle failed", "distributor_id", distID, "error", err)
			errs = append(errs, fmt.Errorf("settle distributor %d: %w", distID, err))
			continue
		}
		res.Billed += billed
		res.Voided += voided
		if billed > 0 {
			res.Statements++
		}
	}
	return res, errors.Join(errs...)
}

func (s *DistributorService) settleOne(ctx context.Context, distID int64, list []*dbent.DistributorCommission,
	period, settleDate string, cutoff time.Time) (billed, voided int, err error) {
	tx, err := s.entClient.Tx(ctx)
	if err != nil {
		return 0, 0, err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	var stmt *dbent.DistributorStatement
	for _, c := range list {
		// 候选列表可能已过期（并发作废等）：下面两处状态写入都带 status=pending 条件，
		// 影响 0 行即表示已被他人处理，跳过且不计数。
		cur := c
		o, e := tx.PaymentOrder.Get(ctx, cur.OrderID)
		if e != nil {
			return 0, 0, e
		}
		if containsString(distributorRefundInProgressStatuses, o.Status) {
			continue
		}
		if containsString(distributorRefundedStatuses, o.Status) {
			var n int
			n, err = tx.DistributorCommission.Update().
				Where(distributorcommission.IDEQ(cur.ID), distributorcommission.StatusEQ(CommissionStatusPending)).
				SetStatus(CommissionStatusVoid).SetVoidReason("refunded").Save(ctx)
			if err != nil {
				return
			}
			if n > 0 {
				voided++
			}
			continue
		}
		if cur.EligibleAt.After(cutoff) {
			continue
		}
		if stmt == nil {
			stmt, err = tx.DistributorStatement.Query().
				Where(distributorstatement.DistributorIDEQ(distID), distributorstatement.PeriodEQ(period)).Only(ctx)
			if err == nil {
				stmt, err = lockStatement(ctx, tx.Client(), stmt.ID)
			} else if dbent.IsNotFound(err) {
				stmt, err = tx.DistributorStatement.Create().SetDistributorID(distID).SetPeriod(period).SetSettleDate(settleDate).Save(ctx)
			}
			if err != nil {
				return
			}
		}
		if stmt.Status != StatementStatusUnpaid {
			continue // 本期账单已入账，留到下期
		}
		var n int
		n, err = tx.DistributorCommission.Update().
			Where(distributorcommission.IDEQ(cur.ID), distributorcommission.StatusEQ(CommissionStatusPending)).
			SetStatus(CommissionStatusBilled).SetStatementID(stmt.ID).Save(ctx)
		if err != nil {
			return
		}
		if n > 0 {
			billed++
		}
	}
	if billed > 0 {
		if _, err = recalcStatement(ctx, tx.Client(), stmt); err != nil {
			return
		}
	}
	err = tx.Commit()
	return
}

// lockStatement 用一次写取得账单行锁（该写会顺带刷新 updated_at，属已知且可接受的副作用）取得账单行锁（Postgres 下持锁至事务结束）并返回锁后的最新行。
// 不用 SELECT ... FOR UPDATE，是为了在 SQLite 单测中同样可运行。
func lockStatement(ctx context.Context, c *dbent.Client, id int64) (*dbent.DistributorStatement, error) {
	n, err := c.DistributorStatement.Update().Where(distributorstatement.IDEQ(id)).AddCommissionCount(0).Save(ctx)
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, &dbent.NotFoundError{}
	}
	return c.DistributorStatement.Get(ctx, id)
}

// recalcStatement 依据账单下 billed 佣金与 adjustments 重算汇总字段。
func recalcStatement(ctx context.Context, c *dbent.Client, stmt *dbent.DistributorStatement) (*dbent.DistributorStatement, error) {
	items, err := c.DistributorCommission.Query().
		Where(distributorcommission.StatementIDEQ(stmt.ID), distributorcommission.StatusEQ(CommissionStatusBilled)).All(ctx)
	if err != nil {
		return nil, err
	}
	sum := 0.0
	for _, it := range items {
		sum += it.AmountUsd
	}
	adj := 0.0
	for _, a := range stmt.Adjustments {
		adj += a.AmountUSD
	}
	return c.DistributorStatement.UpdateOneID(stmt.ID).SetCommissionCount(len(items)).SetCommissionUsd(roundAmount(sum)).
		SetAdjustmentUsd(roundAmount(adj)).SetTotalUsd(roundAmount(sum + adj)).Save(ctx)
}

func (s *DistributorService) AddAdjustment(ctx context.Context, statementID, adminID int64, amountUSD float64, reason string) (*dbent.DistributorStatement, error) {
	if reason == "" || math.IsNaN(amountUSD) || math.IsInf(amountUSD, 0) {
		return nil, ErrDistributorAdjustmentInvalid
	}
	amountUSD = roundAmount(amountUSD)
	if amountUSD == 0 || math.Abs(amountUSD) > distributorMaxAdjustmentUSD {
		return nil, ErrDistributorAdjustmentInvalid
	}
	tx, err := s.entClient.Tx(ctx)
	if err != nil {
		return nil, err
	}
	// 行锁串行化并发调整，避免读-改-写丢失。
	stmt, err := lockStatement(ctx, tx.Client(), statementID)
	if err != nil {
		_ = tx.Rollback()
		if dbent.IsNotFound(err) {
			return nil, ErrDistributorStatementNotFound
		}
		return nil, err
	}
	if stmt.Status != StatementStatusUnpaid {
		_ = tx.Rollback()
		return nil, ErrDistributorStatementNotUnpaid
	}
	adjs := make([]domain.StatementAdjustment, 0, len(stmt.Adjustments)+1)
	adjs = append(adjs, stmt.Adjustments...)
	adjs = append(adjs, domain.StatementAdjustment{AmountUSD: amountUSD, Reason: reason, By: adminID, At: s.now()})
	stmt, err = tx.DistributorStatement.UpdateOneID(statementID).SetAdjustments(adjs).Save(ctx)
	if err != nil {
		_ = tx.Rollback()
		return nil, err
	}
	out, err := recalcStatement(ctx, tx.Client(), stmt)
	if err != nil {
		_ = tx.Rollback()
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return out, nil
}

// ConfirmStatement 确认入账：账单置 paid、总额记入分销商余额并写一条 redeem 记录、佣金置 settled。
// 缓存失效在事务提交之后执行。
func (s *DistributorService) ConfirmStatement(ctx context.Context, statementID, adminID int64) (*dbent.DistributorStatement, error) {
	tx, err := s.entClient.Tx(ctx)
	if err != nil {
		return nil, err
	}
	fail := func(e error) (*dbent.DistributorStatement, error) { _ = tx.Rollback(); return nil, e }

	// 状态守卫：只有 unpaid 才能被更新为 paid，并发/重复确认只会有一个生效。
	now := s.now()
	n, err := tx.DistributorStatement.Update().
		Where(distributorstatement.IDEQ(statementID), distributorstatement.StatusEQ(StatementStatusUnpaid)).
		SetStatus(StatementStatusPaid).SetPaidAt(now).SetPaidBy(adminID).Save(ctx)
	if err != nil {
		return fail(err)
	}
	if n == 0 {
		exists, err := tx.DistributorStatement.Query().Where(distributorstatement.IDEQ(statementID)).Exist(ctx)
		if err != nil {
			return fail(err)
		}
		if !exists {
			return fail(ErrDistributorStatementNotFound)
		}
		return fail(ErrDistributorStatementNotUnpaid)
	}
	// 更新已持有行锁；在锁内重读并重算，保证入账金额与账单明细一致。
	stmt, err := tx.DistributorStatement.Get(ctx, statementID)
	if err != nil {
		return fail(err)
	}
	if stmt, err = recalcStatement(ctx, tx.Client(), stmt); err != nil {
		return fail(err)
	}
	if stmt.CommissionCount == 0 && len(stmt.Adjustments) == 0 {
		return fail(ErrDistributorStatementEmpty)
	}
	if stmt.TotalUsd < 0 {
		return fail(ErrDistributorStatementNegative)
	}
	if stmt.TotalUsd > 0 {
		// 默认查询会过滤软删除用户：账号已删除则拒绝入账，避免把佣金记到已删除账户。
		alive, err := tx.User.Query().Where(user.IDEQ(stmt.DistributorID)).Exist(ctx)
		if err != nil {
			return fail(err)
		}
		if !alive {
			return fail(ErrDistributorUserDeleted)
		}
		if _, err := tx.User.UpdateOneID(stmt.DistributorID).AddBalance(stmt.TotalUsd).Save(ctx); err != nil {
			return fail(err)
		}
		code, err := GenerateRedeemCode()
		if err != nil {
			return fail(err)
		}
		rc, err := tx.RedeemCode.Create().SetCode(code).SetType(RedeemTypeDistributor).SetValue(stmt.TotalUsd).
			SetStatus(StatusUsed).SetUsedBy(stmt.DistributorID).SetUsedAt(now).
			SetNotes(fmt.Sprintf("分销佣金 %s 账单#%d", stmt.Period, stmt.ID)).Save(ctx)
		if err != nil {
			return fail(err)
		}
		if _, err := tx.DistributorStatement.UpdateOneID(statementID).SetBalanceRecordID(rc.ID).Save(ctx); err != nil {
			return fail(err)
		}
	}
	if _, err := tx.DistributorCommission.Update().
		Where(distributorcommission.StatementIDEQ(statementID), distributorcommission.StatusEQ(CommissionStatusBilled)).
		SetStatus(CommissionStatusSettled).Save(ctx); err != nil {
		return fail(err)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	if stmt.TotalUsd > 0 {
		if s.authCacheInvalidator != nil {
			s.authCacheInvalidator.InvalidateAuthCacheByUserID(ctx, stmt.DistributorID)
		}
		if s.billingCache != nil {
			_ = s.billingCache.InvalidateUserBalance(ctx, stmt.DistributorID)
		}
	}
	return s.entClient.DistributorStatement.Get(ctx, statementID)
}
