//go:build unit

package service

import (
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/stretchr/testify/require"
)

func fixedRule(low, high float64) *RenewalRule {
	return &RenewalRule{Mode: RenewalModeFixed, LowUSD: amt(low), HighUSD: amt(high)}
}
func pctRule(p float64) *RenewalRule { return &RenewalRule{Mode: RenewalModePercent, Percent: amt(p)} }
func noneRule() *RenewalRule         { return &RenewalRule{Mode: RenewalModeNone} }

// setGlobalRenewal 经 SaveSettings 写全局默认（顺带记录生效时间）。
func (f *distFixture) setGlobalRenewal(r *RenewalRule) {
	st, err := f.svc.GetSettings(f.ctx)
	require.NoError(f.t, err)
	st.Renewal = *r
	require.NoError(f.t, f.svc.SaveSettings(f.ctx, st))
}

func (f *distFixture) setRenewal(uid int64, r *RenewalRule) {
	d := f.c.Distributor.GetX(f.ctx, uid)
	in := DistributorInput{LowAmountUSD: d.LowAmountUsd, HighAmountUSD: d.HighAmountUsd, Renewal: r}
	_, err := f.svc.Update(f.ctx, uid, in)
	require.NoError(f.t, err)
}

// orderIn 按币种下一笔已完成订单，实付 pay。
func (f *distFixture) orderIn(u *dbent.User, planID int64, currency string, pay float64, at time.Time) *dbent.PaymentOrder {
	o := f.order(u, planID, OrderStatusCompleted, at)
	return f.c.PaymentOrder.UpdateOneID(o.ID).SetPayAmount(pay).
		SetProviderSnapshot(map[string]any{"currency": currency}).SaveX(f.ctx)
}

func (f *distFixture) accrue(o *dbent.PaymentOrder) *dbent.DistributorCommission {
	c, err := f.svc.AccrueForOrder(f.ctx, o.ID)
	require.NoError(f.t, err)
	return c
}

func (f *distFixture) amounts(orderID int64) map[string]float64 {
	out := map[string]float64{}
	for role, c := range f.rows(orderID) {
		require.Equal(f.t, CommissionKindRenewal, c.Kind)
		out[role] = c.AmountUsd
	}
	return out
}

// customer 返回已下过首单（不计佣断言由调用方决定）的客户。
func (f *distFixture) customer(inviter *dbent.User, email string) *dbent.User {
	b := f.user(email)
	f.aff.inviter[b.ID] = inviter.ID
	f.accrue(f.order(b, 2, OrderStatusCompleted, f.now.Add(-time.Hour)))
	return b
}

func TestAccrueRenewal_Split(t *testing.T) {
	cases := []struct {
		name          string
		parent, child *RenewalRule
		want          map[string]float64 // HK$350，套餐 2（高档）
	}{
		{"percent/percent", pctRule(10), pctRule(6), map[string]float64{"direct": 2.69, "parent": 1.79}},
		{"fixed/fixed", fixedRule(4, 8), fixedRule(1, 3), map[string]float64{"direct": 3, "parent": 5}},
		{"fixed/percent", fixedRule(4, 8), pctRule(6), map[string]float64{"direct": 2.69, "parent": 5.31}},
		{"percent/fixed", pctRule(10), fixedRule(1, 3), map[string]float64{"direct": 3, "parent": 1.48}},
		{"cap fixed over percent", pctRule(10), fixedRule(100, 100), map[string]float64{"direct": 4.48}},
		{"cap percent over fixed", fixedRule(1, 2), pctRule(50), map[string]float64{"direct": 2}},
		{"child none", pctRule(10), noneRule(), map[string]float64{"parent": 4.48}},
		{"child unset", pctRule(10), nil, map[string]float64{"parent": 4.48}},
		{"parent none", noneRule(), nil, map[string]float64{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newDistFixture(t)
			p := f.parent("p@x.com")
			c := f.child(p, "c@x.com", 3, 6)
			f.setRenewal(p.ID, tc.parent)
			if tc.child != nil && tc.child.Mode != RenewalModeNone {
				// 直接写库：封顶场景下页面校验会拒绝同方式超额
				rule, err := normalizeRenewal(*tc.child)
				require.NoError(t, err)
				u := f.c.Distributor.UpdateOneID(c.ID)
				setRenewalFields(u.Mutation(), &rule, nil)
				u.SaveX(f.ctx)
			}
			b := f.customer(c, "b@x.com")
			o := f.orderIn(b, 2, "HKD", 350, f.now)
			got := f.accrue(o)
			require.Equal(t, tc.want, f.amounts(o.ID))
			require.Equal(t, len(tc.want) == 0, got == nil)
			for role, row := range f.rows(o.ID) {
				if role == "parent" {
					require.Equal(t, p.ID, row.DistributorID)
					require.Equal(t, c.ID, *row.SourceDistributorID)
				} else {
					require.Equal(t, c.ID, row.DistributorID)
				}
			}
		})
	}
}

func TestAccrueRenewal_DirectModesAndCurrencies(t *testing.T) {
	cases := []struct {
		name       string
		global     *RenewalRule
		own        *RenewalRule
		plan       int64
		currency   string
		pay, want  float64
		settingKey map[string]string
		wantErr    bool
	}{
		{name: "default off", global: noneRule(), plan: 2, currency: "HKD", pay: 350},
		{name: "follow global percent HKD", global: pctRule(10), plan: 2, currency: "HKD", pay: 350, want: 4.48},
		{name: "custom HKD rate", global: pctRule(10), plan: 2, currency: "HKD", pay: 350, want: 4.38,
			settingKey: map[string]string{SettingKeyReferralHKDPerUSD: "8"}},
		{name: "USD half up", global: pctRule(10), plan: 2, currency: "USD", pay: 10.05, want: 1.01},
		{name: "CNY", global: pctRule(10), plan: 2, currency: "CNY", pay: 350, want: 4.86,
			settingKey: map[string]string{SettingSubscriptionUSDToCNYRate: "7.2"}},
		{name: "CNY without rate", global: pctRule(10), plan: 2, currency: "CNY", pay: 350, wantErr: true},
		{name: "unsupported currency", global: pctRule(10), plan: 2, currency: "EUR", pay: 350, wantErr: true},
		{name: "percent ignores tier", global: pctRule(10), plan: 99, currency: "USD", pay: 100, want: 10},
		{name: "fixed low tier", global: fixedRule(2, 7), plan: 1, currency: "EUR", pay: 350, want: 2},
		{name: "fixed high tier", global: fixedRule(2, 7), plan: 2, currency: "HKD", pay: 350, want: 7},
		{name: "fixed untiered plan", global: fixedRule(2, 7), plan: 99, currency: "HKD", pay: 350},
		{name: "own none beats global", global: pctRule(10), own: noneRule(), plan: 2, currency: "HKD", pay: 350},
		{name: "own beats global none", global: noneRule(), own: pctRule(20), plan: 2, currency: "HKD", pay: 350, want: 8.95},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newDistFixture(t)
			for k, v := range tc.settingKey {
				f.setting.values[k] = v
			}
			p := f.parent("p@x.com")
			b := f.customer(p, "b@x.com")
			f.setGlobalRenewal(tc.global)
			if tc.own != nil {
				f.setRenewal(p.ID, tc.own)
			}
			o := f.orderIn(b, tc.plan, tc.currency, tc.pay, f.now)
			c, err := f.svc.AccrueForOrder(f.ctx, o.ID)
			if tc.wantErr {
				require.Error(t, err)
				require.Empty(t, f.rows(o.ID))
				return
			}
			require.NoError(t, err)
			if tc.want == 0 {
				require.Nil(t, c)
				require.Empty(t, f.rows(o.ID))
				return
			}
			require.Equal(t, map[string]float64{"direct": tc.want}, f.amounts(o.ID))
			require.Equal(t, p.ID, c.DistributorID)
		})
	}
}

func TestAccrueRenewal_RepeatedAndIdempotent(t *testing.T) {
	f := newDistFixture(t)
	p := f.parent("p@x.com")
	c := f.child(p, "c@x.com", 3, 6)
	f.setRenewal(p.ID, fixedRule(4, 8))
	f.setRenewal(c.ID, fixedRule(1, 3))
	b := f.customer(c, "b@x.com")

	var ids []int64
	for i := range 3 {
		o := f.orderIn(b, 2, "HKD", 350, f.now.Add(time.Duration(i)*time.Minute))
		first := f.accrue(o)
		require.NotNil(t, first)
		require.Equal(t, first.ID, f.accrue(o).ID)
		require.Len(t, f.rows(o.ID), 2)
		ids = append(ids, o.ID)
	}
	_, err := f.svc.BackfillRecent(f.ctx, f.now.Add(-2*time.Hour))
	require.NoError(t, err)
	require.Equal(t, 2+3*2, f.c.DistributorCommission.Query().CountX(f.ctx))

	// 退款只作废该单
	require.NoError(t, f.c.PaymentOrder.UpdateOneID(ids[1]).SetStatus(OrderStatusRefunded).Exec(f.ctx))
	res, err := f.svc.RunSettlement(f.ctx, day("2027-02-01"))
	require.NoError(t, err)
	require.Equal(t, 2, res.Voided)
	for _, row := range f.c.DistributorCommission.Query().AllX(f.ctx) {
		want := CommissionStatusBilled
		if row.OrderID == ids[1] {
			want = CommissionStatusVoid
		}
		require.Equal(t, want, row.Status, "order %d", row.OrderID)
	}
	totals := map[int64]float64{}
	for _, s := range f.c.DistributorStatement.Query().AllX(f.ctx) {
		totals[s.DistributorID] += s.TotalUsd
	}
	require.InDelta(t, 6+3+3, totals[c.ID], 1e-9)
	require.InDelta(t, 4+5+5, totals[p.ID], 1e-9)
}

func TestAccrueRenewal_Ordering(t *testing.T) {
	f := newDistFixture(t)
	p := f.parent("p@x.com")
	f.setRenewal(p.ID, fixedRule(1, 2))
	b := f.user("b@x.com")
	f.aff.inviter[b.ID] = p.ID
	a := f.order(b, 2, OrderStatusCompleted, f.now.Add(time.Hour)) // id 小、付款晚
	o := f.order(b, 2, OrderStatusCompleted, f.now)
	require.Equal(t, CommissionKindRenewal, f.accrue(a).Kind, "付款晚者即使先处理也是续订")
	got := f.accrue(o)
	require.Equal(t, CommissionKindFirst, got.Kind)
	require.Equal(t, 10.0, got.AmountUsd)

	// 首单已退款：下一单仍是续订，不再给首单佣金
	b2 := f.user("b2@x.com")
	f.aff.inviter[b2.ID] = p.ID
	refunded := f.order(b2, 2, OrderStatusRefunded, f.now)
	require.Nil(t, f.accrue(refunded))
	require.Equal(t, CommissionKindRenewal, f.accrue(f.order(b2, 2, OrderStatusCompleted, f.now.Add(time.Hour))).Kind)
}

func TestAccrueRenewal_NotRetroactive(t *testing.T) {
	f := newDistFixture(t)
	d, b := f.user("d@x.com"), f.user("b@x.com")
	f.aff.inviter[b.ID] = d.ID
	f.order(b, 2, OrderStatusCompleted, f.now.Add(-48*time.Hour)) // 认证前的首单
	_, err := f.certify(d.ID, 1, DistributorInput{})
	require.NoError(t, err)
	before := f.order(b, 2, OrderStatusCompleted, f.now.Add(-time.Hour))

	f.setGlobalRenewal(fixedRule(1, 2))
	since := f.setting.values[SettingKeyDistributorRenewalSince]
	require.Equal(t, f.now.Format(time.RFC3339), since)
	require.Nil(t, f.accrue(before), "开启前的续订不补算")
	after := f.order(b, 2, OrderStatusCompleted, f.now.Add(time.Minute))
	require.Equal(t, 2.0, f.accrue(after).AmountUsd, "无首单佣金的客户续订照常返")

	f.now = f.now.Add(24 * time.Hour)
	f.setGlobalRenewal(fixedRule(1, 3))
	require.Equal(t, since, f.setting.values[SettingKeyDistributorRenewalSince], "已在返时改数值不刷新")

	f.setGlobalRenewal(noneRule())
	off := f.order(b, 2, OrderStatusCompleted, f.now)
	f.now = f.now.Add(time.Hour)
	f.setGlobalRenewal(pctRule(10))
	require.Nil(t, f.accrue(off), "关闭期间的续订不追溯")
}

func TestRenewalSince(t *testing.T) {
	now := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	gs, own := now.Add(-48*time.Hour), now.Add(-24*time.Hour)
	on := DistributorSettings{Renewal: *pctRule(1), RenewalSince: gs}
	off := DistributorSettings{Renewal: *noneRule()}
	cases := []struct {
		name     string
		st       DistributorSettings
		child    bool
		old      *RenewalRule
		oldSince *time.Time
		next     *RenewalRule
		want     *time.Time
	}{
		{"follow off -> custom", off, false, nil, nil, pctRule(1), &now},
		{"follow on -> custom inherits global", on, false, nil, nil, pctRule(1), &gs},
		{"follow on -> custom keeps later own", on, false, nil, &own, pctRule(1), &own},
		{"custom none -> custom on", on, false, noneRule(), nil, pctRule(1), &now},
		{"custom on -> custom on", off, false, pctRule(1), &own, fixedRule(1, 1), &own},
		{"custom -> none", on, false, pctRule(1), &own, noneRule(), nil},
		{"custom none -> follow on", on, false, noneRule(), nil, nil, &now},
		{"custom none -> follow off", off, false, noneRule(), nil, nil, nil},
		{"custom on -> follow", on, false, pctRule(1), &own, nil, nil},
		{"follow stays", on, false, nil, &own, nil, &own},
		{"child unset -> on", on, true, nil, nil, pctRule(1), &now},
		{"child on -> on", on, true, pctRule(1), &own, pctRule(2), &own},
		{"child on -> unset", on, true, pctRule(1), &own, nil, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, nextRenewalSince(tc.st, tc.child, tc.old, tc.oldSince, tc.next, now))
		})
	}
}

func TestNormalizeRenewal(t *testing.T) {
	for _, bad := range []RenewalRule{
		{}, {Mode: "x"}, {Mode: RenewalModeFixed}, {Mode: RenewalModeFixed, LowUSD: amt(1)},
		*fixedRule(-1, 1), *fixedRule(1, 1000.01), *fixedRule(1.001, 1),
		{Mode: RenewalModePercent}, *pctRule(-1), *pctRule(100.01), *pctRule(1.234),
	} {
		_, err := normalizeRenewal(bad)
		require.ErrorIs(t, err, ErrDistributorRenewalInvalid, "%+v", bad)
	}
	got, err := normalizeRenewal(RenewalRule{Mode: RenewalModePercent, Percent: amt(100), LowUSD: amt(1), HighUSD: amt(2)})
	require.NoError(t, err)
	require.Equal(t, *pctRule(100), got)
	got, err = normalizeRenewal(RenewalRule{Mode: RenewalModeNone, Percent: amt(5)})
	require.NoError(t, err)
	require.Equal(t, *noneRule(), got)

	f := newDistFixture(t)
	u := f.user("d@x.com")
	_, err = f.svc.Certify(f.ctx, u.ID, 1, DistributorInput{Renewal: pctRule(101)})
	require.ErrorIs(t, err, ErrDistributorRenewalInvalid)
	st, err := f.svc.GetSettings(f.ctx)
	require.NoError(t, err)
	st.Renewal = RenewalRule{Mode: RenewalModeFixed}
	require.ErrorIs(t, f.svc.SaveSettings(f.ctx, st), ErrDistributorRenewalInvalid)
}

func TestChildRenewal_Limits(t *testing.T) {
	cases := []struct {
		name          string
		parent, child *RenewalRule
		ok            bool
	}{
		{"parent off, none", noneRule(), noneRule(), true},
		{"parent off, percent", noneRule(), pctRule(1), false},
		{"percent equal", pctRule(10), pctRule(10), true},
		{"percent over", pctRule(10), pctRule(10.01), false},
		{"fixed within", fixedRule(4, 8), fixedRule(4, 8), true},
		{"fixed low over", fixedRule(4, 8), fixedRule(4.01, 1), false},
		{"fixed high over", fixedRule(4, 8), fixedRule(1, 8.01), false},
		{"different modes", fixedRule(1, 1), pctRule(100), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newDistFixture(t)
			p := f.parent("p@x.com")
			c := f.child(p, "c@x.com", 3, 6)
			f.setRenewal(p.ID, tc.parent)
			n := f.user("n@x.com")
			f.aff.inviter[n.ID] = p.ID
			check := func(err error) {
				if tc.ok {
					require.NoError(t, err)
				} else {
					require.ErrorIs(t, err, ErrDistributorChildRenewalExceeded)
				}
			}
			_, err := f.svc.UpdateChild(f.ctx, p.ID, c.ID, DistributorChildPatch{Renewal: tc.child})
			check(err)
			_, err = f.svc.Update(f.ctx, c.ID, DistributorInput{LowAmountUSD: amt(3), HighAmountUSD: amt(6), Renewal: tc.child})
			check(err)
			_, err = f.svc.CreateChild(f.ctx, p.ID, DistributorChildCreate{Email: n.Email, LowAmountUSD: amt(1),
				HighAmountUSD: amt(1), Renewal: tc.child})
			check(err)
		})
	}
}

func TestChildRenewal_UpdateSemantics(t *testing.T) {
	f := newDistFixture(t)
	p := f.parent("p@x.com")
	c := f.child(p, "c@x.com", 3, 6)
	get := func() *dbent.Distributor { return f.c.Distributor.GetX(f.ctx, c.ID) }
	f.setRenewal(p.ID, pctRule(10))

	v, err := f.svc.UpdateChild(f.ctx, p.ID, c.ID, DistributorChildPatch{Renewal: pctRule(8)})
	require.NoError(t, err)
	require.Equal(t, *pctRule(8), v.Renewal)
	since := *get().RenewalSince
	require.Equal(t, f.now.Unix(), since.Unix())

	f.setRenewal(p.ID, pctRule(5)) // 一级下调不改二级记录，也不妨碍改名
	require.Equal(t, 8.0, *get().RenewalPercent)
	f.now = f.now.Add(time.Hour)
	_, err = f.svc.UpdateChild(f.ctx, p.ID, c.ID, DistributorChildPatch{DisplayName: strp("x"), Renewal: pctRule(8)})
	require.NoError(t, err)
	_, err = f.svc.Update(f.ctx, c.ID, DistributorInput{DisplayName: "y", LowAmountUSD: amt(3), HighAmountUSD: amt(6), Renewal: pctRule(8)})
	require.NoError(t, err)
	v, err = f.svc.UpdateChild(f.ctx, p.ID, c.ID, DistributorChildPatch{DisplayName: strp("z")})
	require.NoError(t, err)
	require.Equal(t, *pctRule(8), v.Renewal, "缺省不变")
	require.Equal(t, since.Unix(), get().RenewalSince.Unix())
	_, err = f.svc.UpdateChild(f.ctx, p.ID, c.ID, DistributorChildPatch{Renewal: pctRule(7)})
	require.ErrorIs(t, err, ErrDistributorChildRenewalExceeded)

	// 并发：一级读取后管理员改了续订方式，一级的写入须基于最新记录重算生效时间
	f.svc.beforeChildWrite = func() {
		f.svc.beforeChildWrite = nil
		f.setRenewal(c.ID, noneRule())
	}
	f.now = f.now.Add(time.Hour)
	_, err = f.svc.UpdateChild(f.ctx, p.ID, c.ID, DistributorChildPatch{Renewal: pctRule(4)})
	require.NoError(t, err)
	require.Equal(t, f.now.Unix(), get().RenewalSince.Unix())

	_, err = f.svc.Update(f.ctx, c.ID, DistributorInput{LowAmountUSD: amt(3), HighAmountUSD: amt(6)}) // 管理端缺省=不返
	require.NoError(t, err)
	require.Nil(t, get().RenewalMode)
	require.Nil(t, get().RenewalSince)
}

func TestRenewalViews(t *testing.T) {
	f := newDistFixture(t)
	p := f.parent("p@x.com")
	c := f.child(p, "c@x.com", 3, 6)
	f.setGlobalRenewal(pctRule(10))
	cv, err := f.svc.GetDistributor(f.ctx, c.ID)
	require.NoError(t, err)
	require.Nil(t, cv.Renewal)
	require.Equal(t, *noneRule(), cv.EffectiveRenewal)
	list, _, err := f.svc.ListChildren(f.ctx, p.ID, 1, 20)
	require.NoError(t, err)
	require.Equal(t, *noneRule(), list[0].Renewal)
	pv, err := f.svc.GetDistributor(f.ctx, p.ID)
	require.NoError(t, err)
	require.Nil(t, pv.Renewal)
	require.Equal(t, *pctRule(10), pv.EffectiveRenewal)

	f.setRenewal(c.ID, pctRule(6))
	b := f.customer(p, "b1@x.com")  // 一级直邀：首单
	b2 := f.customer(c, "b2@x.com") // 二级直邀：首单
	for _, u := range []*dbent.User{b, b2} {
		f.accrue(f.orderIn(u, 2, "HKD", 350, f.now))
	}
	ov, err := f.svc.Overview(f.ctx, p.ID)
	require.NoError(t, err)
	require.Equal(t, *pctRule(10), *ov.Renewal)
	require.Equal(t, 1, *ov.RenewalCount, "仅直接客户")
	require.Equal(t, 1, ov.ConvertedCount)
	ov, err = f.svc.Overview(f.ctx, c.ID)
	require.NoError(t, err)
	require.Equal(t, *pctRule(6), *ov.Renewal)
	require.Equal(t, 1, *ov.RenewalCount)

	// 同方式按一级封顶；一级不返则二级不返
	f.setRenewal(p.ID, pctRule(2))
	ov, err = f.svc.Overview(f.ctx, c.ID)
	require.NoError(t, err)
	require.Equal(t, *pctRule(2), *ov.Renewal)
	f.setRenewal(p.ID, noneRule())
	ov, err = f.svc.Overview(f.ctx, c.ID)
	require.NoError(t, err)
	require.Equal(t, *noneRule(), *ov.Renewal)

	items, _, err := f.svc.ListCommissions(f.ctx, CommissionFilter{DistributorID: &p.ID, ForDistributor: true}, 1, 20)
	require.NoError(t, err)
	kinds := map[string]int{}
	for _, it := range items {
		kinds[it.Role+"/"+it.Kind]++
	}
	require.Equal(t, map[string]int{"direct/first": 1, "direct/renewal": 1, "parent/first": 1, "parent/renewal": 1}, kinds)
}
