//go:build unit

package service

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

// paidAndPending 构造：分销商 d 有一张已付 10 的账单 + 一笔 pending 5 的佣金。
func paidAndPending(t *testing.T, f *distFixture) (dID int64, stmtID int64) {
	d, b1, b2 := f.user("dist@x.com"), f.user("alice@x.com"), f.user("bob@x.com")
	_, err := f.certify(d.ID, 1, DistributorInput{DisplayName: "博主D"})
	require.NoError(t, err)
	f.aff.inviter[b1.ID], f.aff.inviter[b2.ID] = d.ID, d.ID
	_, err = f.svc.AccrueForOrder(f.ctx, f.order(b1, 2, OrderStatusCompleted, dayUTC("2026-11-01")).ID)
	require.NoError(t, err)
	_, err = f.svc.RunSettlement(f.ctx, day("2026-12-31"))
	require.NoError(t, err)
	st := f.c.DistributorStatement.Query().OnlyX(f.ctx)
	_, err = f.svc.ConfirmStatement(f.ctx, st.ID, 1)
	require.NoError(t, err)
	_, err = f.svc.AccrueForOrder(f.ctx, f.order(b2, 1, OrderStatusCompleted, dayUTC("2026-12-20")).ID)
	require.NoError(t, err)
	return d.ID, st.ID
}

func TestDistributorOverview(t *testing.T) {
	f := newDistFixture(t)
	normal := f.user("n@x.com")
	ov, err := f.svc.Overview(f.ctx, normal.ID)
	require.NoError(t, err)
	require.False(t, ov.IsDistributor)

	dID, _ := paidAndPending(t, f)
	ov, err = f.svc.Overview(f.ctx, dID)
	require.NoError(t, err)
	require.True(t, ov.IsDistributor)
	require.Equal(t, DistributorStatusActive, ov.Status)
	require.InDelta(t, 5, ov.PendingUSD, 1e-9)
	require.InDelta(t, 0, ov.UnpaidUSD, 1e-9)
	require.InDelta(t, 10, ov.PaidUSD, 1e-9)
	require.Equal(t, 2, ov.InviteeCount)
	require.Equal(t, 2, ov.ConvertedCount)
	require.NotEmpty(t, ov.AffCode)
	require.Equal(t, 5.0, ov.LowUSD)
	require.Equal(t, 10.0, ov.HighUSD)
	require.Equal(t, 30, ov.EligibleDays)
}

func TestListDistributors_AggregatesAndKeyword(t *testing.T) {
	f := newDistFixture(t)
	dID, _ := paidAndPending(t, f)
	other := f.user("other@y.com")
	high := 12.0
	_, err := f.certify(other.ID, 1, DistributorInput{HighAmountUSD: &high, Kind: "teacher"})
	require.NoError(t, err)

	list, total, err := f.svc.ListDistributors(f.ctx, 1, 20, "")
	require.NoError(t, err)
	require.Equal(t, 2, total)
	require.Len(t, list, 2)

	list, total, err = f.svc.ListDistributors(f.ctx, 1, 20, "dist@")
	require.NoError(t, err)
	require.Equal(t, 1, total)
	v := list[0]
	require.Equal(t, dID, v.UserID)
	require.Equal(t, "dist@x.com", v.Email)
	require.Equal(t, "博主D", v.DisplayName)
	require.Equal(t, 2, v.InviteeCount)
	require.Equal(t, 2, v.ConvertedCount)
	require.InDelta(t, 5, v.PendingUSD, 1e-9)
	require.InDelta(t, 10, v.PaidUSD, 1e-9)
	require.Equal(t, 5.0, v.EffectiveLowUSD)

	list, _, err = f.svc.ListDistributors(f.ctx, 1, 20, "博主")
	require.NoError(t, err)
	require.Len(t, list, 1, "keyword 也匹配显示名")

	o, err := f.svc.GetDistributor(f.ctx, other.ID)
	require.NoError(t, err)
	require.Equal(t, 12.0, o.EffectiveHighUSD)
	require.Equal(t, "teacher", o.Kind)
	_, err = f.svc.GetDistributor(f.ctx, 999999)
	require.ErrorIs(t, err, ErrDistributorNotFound)
}

func TestListCommissions_FilterOrderAndMask(t *testing.T) {
	f := newDistFixture(t)
	d1, d2 := f.user("d1@x.com"), f.user("d2@x.com")
	for _, d := range []int64{d1.ID, d2.ID} {
		_, err := f.certify(d, 1, DistributorInput{})
		require.NoError(t, err)
	}
	var mine []int64
	for i, email := range []string{"alice@x.com", "bob@x.com", "carol@x.com"} {
		b := f.user(email)
		inviter := d1.ID
		if i == 1 {
			inviter = d2.ID
		}
		f.aff.inviter[b.ID] = inviter
		c, err := f.svc.AccrueForOrder(f.ctx, f.order(b, 1, OrderStatusCompleted, f.now).ID)
		require.NoError(t, err)
		if inviter == d1.ID {
			mine = append(mine, c.ID)
		}
	}
	list, total, err := f.svc.ListCommissions(f.ctx, CommissionFilter{DistributorID: &d1.ID}, 1, 20)
	require.NoError(t, err)
	require.Equal(t, 2, total)
	require.Equal(t, []int64{mine[1], mine[0]}, []int64{list[0].ID, list[1].ID}, "按 id 倒序")
	require.Equal(t, "carol@x.com", list[0].InviteeEmail, "管理端不脱敏")
	require.Equal(t, "d1@x.com", list[0].DistributorEmail)
	require.Equal(t, DistributorTierLow, list[0].Tier)

	list, _, err = f.svc.ListCommissions(f.ctx, CommissionFilter{DistributorID: &d1.ID, ForDistributor: true}, 1, 20)
	require.NoError(t, err)
	require.Equal(t, maskEmail("carol@x.com"), list[0].InviteeEmail)

	list, total, err = f.svc.ListCommissions(f.ctx, CommissionFilter{Status: CommissionStatusBilled}, 1, 20)
	require.NoError(t, err)
	require.Equal(t, 0, total)
	require.Empty(t, list)
}

func TestGetStatement_OwnershipAndItems(t *testing.T) {
	f := newDistFixture(t)
	dID, stmtID := paidAndPending(t, f)
	other := f.user("o@x.com")
	_, err := f.certify(other.ID, 1, DistributorInput{})
	require.NoError(t, err)

	_, err = f.svc.GetStatement(f.ctx, stmtID, &other.ID)
	require.ErrorIs(t, err, ErrDistributorStatementNotFound)
	_, err = f.svc.GetStatement(f.ctx, 999999, nil)
	require.ErrorIs(t, err, ErrDistributorStatementNotFound)

	v, err := f.svc.GetStatement(f.ctx, stmtID, &dID)
	require.NoError(t, err)
	require.Equal(t, StatementStatusPaid, v.Status)
	require.Equal(t, "2026-12", v.Period)
	require.InDelta(t, 10, v.TotalUSD, 1e-9)
	require.NotNil(t, v.PaidAt)
	require.Len(t, v.Items, 1)
	require.Equal(t, maskEmail("alice@x.com"), v.Items[0].InviteeEmail)
	require.Equal(t, "2026-12", v.Items[0].StatementPeriod)

	adminView, err := f.svc.GetStatement(f.ctx, stmtID, nil)
	require.NoError(t, err)
	require.Equal(t, "alice@x.com", adminView.Items[0].InviteeEmail)
	require.Equal(t, "dist@x.com", adminView.DistributorEmail)
}

func TestListStatements_HidesEmptyForDistributor(t *testing.T) {
	f := newDistFixture(t)
	dID, _ := paidAndPending(t, f)
	_, err := f.c.DistributorStatement.Create().SetDistributorID(dID).SetPeriod("2027-01").SetSettleDate("2027-01-29").Save(f.ctx)
	require.NoError(t, err)

	all, total, err := f.svc.ListStatements(f.ctx, StatementFilter{}, 1, 20)
	require.NoError(t, err)
	require.Equal(t, 2, total, "管理端显示全部")
	require.Equal(t, "2027-01", all[0].Period)

	mine, total, err := f.svc.ListStatements(f.ctx, StatementFilter{DistributorID: &dID, ForDistributor: true}, 1, 20)
	require.NoError(t, err)
	require.Equal(t, 1, total)
	require.Equal(t, "2026-12", mine[0].Period)

	byPeriod, total, err := f.svc.ListStatements(f.ctx, StatementFilter{Period: "2026-12", Status: StatementStatusPaid}, 1, 20)
	require.NoError(t, err)
	require.Equal(t, 1, total)
	require.Equal(t, "dist@x.com", byPeriod[0].DistributorEmail)

	ov, err := f.svc.Overview(f.ctx, dID)
	require.NoError(t, err)
	require.InDelta(t, 0, ov.UnpaidUSD, 1e-9)
}

func TestMaskEmailForDistributor(t *testing.T) {
	// 复用 affiliate 的 maskEmail：本地段与域名段各保留首字符。
	require.Equal(t, "a***@x***.com", maskEmail("alice@x.com"))
	require.Equal(t, "a***@x***.com", maskEmail("a@x.com"))
}

func TestSettleDateParsing(t *testing.T) {
	f := newDistFixture(t) // now = 2026-12-13 12:00 (UTC+8)
	d, err := f.svc.ParseSettleDate("")
	require.NoError(t, err)
	require.Equal(t, "2026-12-13", d.Format("2006-01-02"))
	d, err = f.svc.ParseSettleDate("2026-11-30")
	require.NoError(t, err)
	require.Equal(t, "2026-11-30", d.In(distributorTZ).Format("2006-01-02"))
	_, err = f.svc.ParseSettleDate("2026-12-14")
	require.ErrorIs(t, err, ErrDistributorSettleDateInvalid)
	_, err = f.svc.ParseSettleDate("12/31")
	require.ErrorIs(t, err, ErrDistributorSettleDateInvalid)
}

// ---- B9：分销商端视图不含被邀请人 ID、订单 ID、调整操作人 ----

func TestDistributorViews_OmitInternalIDs(t *testing.T) {
	f := newDistFixture(t)
	dID, stmtID := paidAndPending(t, f)
	_, err := f.c.DistributorStatement.Create().SetDistributorID(dID).SetPeriod("2027-01").SetSettleDate("2027-01-29").Save(f.ctx)
	require.NoError(t, err)
	st2 := f.c.DistributorStatement.Query().Where().AllX(f.ctx)
	var unpaidID int64
	for _, s := range st2 {
		if s.ID != stmtID {
			unpaidID = s.ID
		}
	}
	_, err = f.svc.AddAdjustment(f.ctx, unpaidID, 7, 2, "补发")
	require.NoError(t, err)

	keys := func(v any) map[string]any {
		b, err := json.Marshal(v)
		require.NoError(t, err)
		var m map[string]any
		require.NoError(t, json.Unmarshal(b, &m))
		return m
	}

	mineC, _, err := f.svc.ListCommissions(f.ctx, CommissionFilter{DistributorID: &dID, ForDistributor: true}, 1, 20)
	require.NoError(t, err)
	for _, c := range mineC {
		m := keys(c)
		require.NotContains(t, m, "invitee_user_id")
		require.NotContains(t, m, "order_id")
		require.Contains(t, m, "invitee_email")
	}
	adminC, _, err := f.svc.ListCommissions(f.ctx, CommissionFilter{DistributorID: &dID}, 1, 20)
	require.NoError(t, err)
	require.Contains(t, keys(adminC[0]), "invitee_user_id")
	require.Contains(t, keys(adminC[0]), "order_id")

	mineS, _, err := f.svc.ListStatements(f.ctx, StatementFilter{DistributorID: &dID, ForDistributor: true}, 1, 20)
	require.NoError(t, err)
	var withAdj map[string]any
	for _, s := range mineS {
		if s.ID == unpaidID {
			withAdj = keys(s)
		}
	}
	require.NotNil(t, withAdj)
	adj := withAdj["adjustments"].([]any)[0].(map[string]any)
	require.NotContains(t, adj, "by")
	require.Equal(t, "补发", adj["reason"])

	detail, err := f.svc.GetStatement(f.ctx, unpaidID, &dID)
	require.NoError(t, err)
	require.NotContains(t, keys(detail)["adjustments"].([]any)[0].(map[string]any), "by")
	paidDetail, err := f.svc.GetStatement(f.ctx, stmtID, &dID)
	require.NoError(t, err)
	item := keys(paidDetail)["items"].([]any)[0].(map[string]any)
	require.NotContains(t, item, "invitee_user_id")
	require.NotContains(t, item, "order_id")

	adminDetail, err := f.svc.GetStatement(f.ctx, unpaidID, nil)
	require.NoError(t, err)
	require.Equal(t, 7.0, keys(adminDetail)["adjustments"].([]any)[0].(map[string]any)["by"])
	adminPaid, err := f.svc.GetStatement(f.ctx, stmtID, nil)
	require.NoError(t, err)
	require.Contains(t, keys(adminPaid)["items"].([]any)[0].(map[string]any), "order_id")
}
