//go:build unit

package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/distributor"
	"github.com/Wei-Shaw/sub2api/ent/distributorcommission"
	"github.com/stretchr/testify/require"
)

func amt(v float64) *float64              { return &v }
func strp(v string) *string               { return &v }
func (f *distFixture) longAgo() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }

// parent 认证一级分销商。
func (f *distFixture) parent(email string) *dbent.User {
	u := f.user(email)
	_, err := f.certify(u.ID, 1, DistributorInput{})
	require.NoError(f.t, err)
	return u
}

// child 经 CreateChild 创建二级，并把 active_since 回拨。
func (f *distFixture) child(parent *dbent.User, email string, low, high float64) *dbent.User {
	u := f.user(email)
	f.aff.inviter[u.ID] = parent.ID
	_, err := f.svc.CreateChild(f.ctx, parent.ID, DistributorChildCreate{Email: email, LowAmountUSD: amt(low), HighAmountUSD: amt(high)})
	require.NoError(f.t, err)
	require.NoError(f.t, f.c.Distributor.UpdateOneID(u.ID).SetActiveSince(f.longAgo()).Exec(f.ctx))
	return u
}

// buy 由 inviter 邀请的新客户下一单（plan 2 = 高档，默认 R=10）并记佣。
func (f *distFixture) buy(inviter *dbent.User, email string, planID int64) (*dbent.PaymentOrder, *dbent.DistributorCommission) {
	b := f.user(email)
	f.aff.inviter[b.ID] = inviter.ID
	o := f.order(b, planID, OrderStatusCompleted, f.now)
	c, err := f.svc.AccrueForOrder(f.ctx, o.ID)
	require.NoError(f.t, err)
	return o, c
}

func (f *distFixture) rows(orderID int64) map[string]*dbent.DistributorCommission {
	out := map[string]*dbent.DistributorCommission{}
	for _, c := range f.c.DistributorCommission.Query().Where(distributorcommission.OrderIDEQ(orderID)).AllX(f.ctx) {
		require.NotContains(f.t, out, c.Role)
		out[c.Role] = c
	}
	return out
}

func TestAccrueLevel2_Split(t *testing.T) {
	f := newDistFixture(t)
	p := f.parent("p@x.com")
	c := f.child(p, "c@x.com", 3, 6)

	o, got := f.buy(c, "b1@x.com", 2) // R=10 r=6
	require.Equal(t, "direct", got.Role)
	rows := f.rows(o.ID)
	require.Len(t, rows, 2)
	require.Equal(t, c.ID, rows["direct"].DistributorID)
	require.Equal(t, 6.0, rows["direct"].AmountUsd)
	require.Nil(t, rows["direct"].SourceDistributorID)
	require.Equal(t, p.ID, rows["parent"].DistributorID)
	require.Equal(t, 4.0, rows["parent"].AmountUsd)
	require.Equal(t, c.ID, *rows["parent"].SourceDistributorID)
	require.Equal(t, rows["direct"].InviteeUserID, rows["parent"].InviteeUserID)
	require.Equal(t, rows["direct"].EligibleAt, rows["parent"].EligibleAt)

	o2, _ := f.buy(c, "b2@x.com", 1) // 低档 R=5 r=3
	require.Equal(t, 3.0, f.rows(o2.ID)["direct"].AmountUsd)
	require.Equal(t, 2.0, f.rows(o2.ID)["parent"].AmountUsd)

	// 重复通知与补算不重复记佣
	again, err := f.svc.AccrueForOrder(f.ctx, o.ID)
	require.NoError(t, err)
	require.Equal(t, got.ID, again.ID)
	_, err = f.svc.BackfillRecent(f.ctx, f.now.Add(-time.Hour))
	require.NoError(t, err)
	require.Equal(t, 4, f.c.DistributorCommission.Query().CountX(f.ctx))

	// 续费不计佣
	renewal := f.order(f.c.User.GetX(f.ctx, rows["direct"].InviteeUserID), 2, OrderStatusCompleted, f.now.Add(time.Hour))
	r, err := f.svc.AccrueForOrder(f.ctx, renewal.ID)
	require.NoError(t, err)
	require.Nil(t, r)
	require.Equal(t, 4, f.c.DistributorCommission.Query().CountX(f.ctx))
}

func TestAccrueLevel2_ZeroRowsAndCap(t *testing.T) {
	f := newDistFixture(t)
	p := f.parent("p@x.com")
	full := f.child(p, "full@x.com", 5, 10)
	none := f.child(p, "none@x.com", 0, 0)

	o, c := f.buy(full, "b1@x.com", 2) // r=R 只有二级一笔
	require.Equal(t, 10.0, c.AmountUsd)
	require.Len(t, f.rows(o.ID), 1)
	require.Equal(t, full.ID, f.rows(o.ID)["direct"].DistributorID)

	o, c = f.buy(none, "b2@x.com", 2) // r=0 只有一级一笔
	require.Len(t, f.rows(o.ID), 1)
	require.Equal(t, "parent", c.Role)
	require.Equal(t, p.ID, c.DistributorID)
	require.Equal(t, 10.0, c.AmountUsd)
	require.Equal(t, none.ID, *c.SourceDistributorID)
	again, err := f.svc.AccrueForOrder(f.ctx, o.ID)
	require.NoError(t, err)
	require.Equal(t, c.ID, again.ID)

	// 管理员下调一级标准后二级以 R 封顶
	require.NoError(t, f.c.Distributor.UpdateOneID(p.ID).SetHighAmountUsd(4).Exec(f.ctx))
	o, _ = f.buy(full, "b3@x.com", 2)
	require.Len(t, f.rows(o.ID), 1)
	require.Equal(t, 4.0, f.rows(o.ID)["direct"].AmountUsd)

	// R=0：两笔都不写
	require.NoError(t, f.c.Distributor.UpdateOneID(p.ID).SetHighAmountUsd(0).Exec(f.ctx))
	o, c = f.buy(full, "b4@x.com", 2)
	require.Nil(t, c)
	require.Empty(t, f.rows(o.ID))
}

// 同一客户已有佣金（即使角色不同）时，另一订单不得再记。
func TestAccrueLevel2_OneInviteeOnce(t *testing.T) {
	f := newDistFixture(t)
	p := f.parent("p@x.com")
	c := f.child(p, "c@x.com", 0, 0)
	b := f.user("b@x.com")
	f.aff.inviter[b.ID] = c.ID
	o1 := f.order(b, 2, OrderStatusCompleted, f.now) // id 较小，晚到账
	require.NoError(t, f.c.PaymentOrder.UpdateOneID(o1.ID).ClearPaidAt().SetStatus(OrderStatusPending).Exec(f.ctx))
	o2 := f.order(b, 2, OrderStatusCompleted, f.now)
	first, err := f.svc.AccrueForOrder(f.ctx, o2.ID)
	require.NoError(t, err)
	require.Equal(t, "parent", first.Role)

	require.NoError(t, f.c.Distributor.UpdateOneID(c.ID).SetHighAmountUsd(10).Exec(f.ctx)) // 现在只会写 direct
	require.NoError(t, f.c.PaymentOrder.UpdateOneID(o1.ID).SetPaidAt(f.now).SetStatus(OrderStatusCompleted).Exec(f.ctx))
	got, err := f.svc.AccrueForOrder(f.ctx, o1.ID)
	require.NoError(t, err)
	require.Nil(t, got)
	require.Equal(t, 1, f.c.DistributorCommission.Query().CountX(f.ctx))
}

var errInjected = errors.New("injected")

// 第二笔写入失败时第一笔一并回滚。
func TestAccrueLevel2_Atomic(t *testing.T) {
	f := newDistFixture(t)
	p := f.parent("p@x.com")
	c := f.child(p, "c@x.com", 3, 6)
	f.c.DistributorCommission.Use(func(next dbent.Mutator) dbent.Mutator {
		return dbent.MutateFunc(func(ctx context.Context, m dbent.Mutation) (dbent.Value, error) {
			if cm, ok := m.(*dbent.DistributorCommissionMutation); ok {
				if role, _ := cm.Role(); role == "parent" {
					return nil, errInjected
				}
			}
			return next.Mutate(ctx, m)
		})
	})
	b := f.user("b@x.com")
	f.aff.inviter[b.ID] = c.ID
	o := f.order(b, 2, OrderStatusCompleted, f.now)
	_, err := f.svc.AccrueForOrder(f.ctx, o.ID)
	require.ErrorIs(t, err, errInjected)
	require.Empty(t, f.rows(o.ID))
}

func TestAccrueLevel2_SuspensionAndNoRetroactive(t *testing.T) {
	f := newDistFixture(t)
	p := f.parent("p@x.com")
	c := f.child(p, "c@x.com", 3, 6)
	active := func(id int64) bool {
		ok, err := f.svc.IsActiveDistributor(f.ctx, id)
		require.NoError(t, err)
		return ok
	}
	noCommission := func(email string) *dbent.PaymentOrder {
		o, got := f.buy(c, email, 2)
		require.Nil(t, got, email)
		require.Empty(t, f.rows(o.ID))
		return o
	}
	require.True(t, active(c.ID))

	// 停用二级：二级和一级都不产生佣金
	_, err := f.svc.UpdateChild(f.ctx, p.ID, c.ID, DistributorChildPatch{Status: strp("suspended")})
	require.NoError(t, err)
	require.False(t, active(c.ID))
	require.True(t, active(p.ID))
	during := noCommission("b1@x.com")
	require.ErrorIs(t, f.svc.BindInvitee(f.ctx, c.ID, f.user("n1@x.com").ID), ErrDistributorNotFound)

	// 恢复后不追溯
	f.now = f.now.Add(time.Hour)
	_, err = f.svc.UpdateChild(f.ctx, p.ID, c.ID, DistributorChildPatch{Status: strp("active")})
	require.NoError(t, err)
	got, err := f.svc.AccrueForOrder(f.ctx, during.ID)
	require.NoError(t, err)
	require.Nil(t, got)
	o, got := f.buy(c, "b2@x.com", 2)
	require.NotNil(t, got)
	require.Len(t, f.rows(o.ID), 2)

	// 停用一级：二级一起停，自身状态不改
	_, err = f.svc.SetStatus(f.ctx, p.ID, "suspended")
	require.NoError(t, err)
	require.False(t, active(c.ID))
	require.Equal(t, "active", f.c.Distributor.GetX(f.ctx, c.ID).Status)
	ov, err := f.svc.Overview(f.ctx, c.ID)
	require.NoError(t, err)
	require.Equal(t, "suspended", ov.Status)
	during = noCommission("b3@x.com")

	f.now = f.now.Add(time.Hour)
	_, err = f.svc.SetStatus(f.ctx, p.ID, "active")
	require.NoError(t, err)
	require.True(t, active(c.ID))
	got, err = f.svc.AccrueForOrder(f.ctx, during.ID) // 一级停用期间的订单不追溯
	require.NoError(t, err)
	require.Nil(t, got)

	// 一级账号软删除 => 不记佣
	require.NoError(t, f.c.User.DeleteOneID(p.ID).Exec(f.ctx))
	noCommission("b4@x.com")
}

func TestChildStatus_AdminLock(t *testing.T) {
	f := newDistFixture(t)
	p := f.parent("p@x.com")
	c := f.child(p, "c@x.com", 3, 6)
	get := func() *dbent.Distributor { return f.c.Distributor.GetX(f.ctx, c.ID) }
	toggle := func(s string) error {
		_, err := f.svc.UpdateChild(f.ctx, p.ID, c.ID, DistributorChildPatch{Status: strp(s)})
		return err
	}
	admin := func(status string) {
		_, err := f.svc.Update(f.ctx, c.ID, DistributorInput{Status: status, LowAmountUSD: amt(3), HighAmountUSD: amt(6)})
		require.NoError(t, err)
	}

	require.NoError(t, toggle("suspended"))
	require.False(t, get().SuspendedByAdmin, "一级停用不置标记")
	admin("suspended") // 表单保存但状态未变
	require.False(t, get().SuspendedByAdmin)
	require.NoError(t, toggle("active"))

	admin("suspended")
	require.True(t, get().SuspendedByAdmin)
	require.ErrorIs(t, toggle("active"), ErrDistributorLockedByAdmin)
	require.NoError(t, toggle("suspended"), "已停用时再停用为无操作")
	_, err := f.svc.UpdateChild(f.ctx, p.ID, c.ID, DistributorChildPatch{Status: strp("active"), LowAmountUSD: amt(1)})
	require.ErrorIs(t, err, ErrDistributorLockedByAdmin)
	require.Equal(t, 3.0, *get().LowAmountUsd, "整个请求被拒")
	admin("") // 不带状态
	admin("suspended")
	require.True(t, get().SuspendedByAdmin)

	before := get().ActiveSince
	f.now = f.now.Add(time.Hour)
	admin("active")
	require.False(t, get().SuspendedByAdmin)
	require.True(t, get().ActiveSince.After(before))

	// 开关接口
	_, err = f.svc.SetStatus(f.ctx, c.ID, "suspended")
	require.NoError(t, err)
	require.True(t, get().SuspendedByAdmin)
	_, err = f.svc.SetStatus(f.ctx, c.ID, "active")
	require.NoError(t, err)
	require.False(t, get().SuspendedByAdmin)
	require.NoError(t, toggle("suspended"))
	_, err = f.svc.SetStatus(f.ctx, c.ID, "suspended") // 管理员对一级已停的二级显式停用 => 锁定
	require.NoError(t, err)
	require.ErrorIs(t, toggle("active"), ErrDistributorLockedByAdmin)

	_, err = f.svc.SetStatus(f.ctx, c.ID, "")
	require.ErrorIs(t, err, ErrDistributorInvalidInput)
	_, err = f.svc.SetStatus(f.ctx, 999999, "active")
	require.ErrorIs(t, err, ErrDistributorNotFound)
}

// 管理员在一级读取之后、写入之前锁定二级：一级不能覆盖。
func TestChildStatus_ParentCannotWinRace(t *testing.T) {
	f := newDistFixture(t)
	p := f.parent("p@x.com")
	c := f.child(p, "c@x.com", 3, 6)
	_, err := f.svc.UpdateChild(f.ctx, p.ID, c.ID, DistributorChildPatch{Status: strp("suspended")})
	require.NoError(t, err)
	f.svc.beforeChildWrite = func() {
		f.svc.beforeChildWrite = nil
		_, err := f.svc.SetStatus(f.ctx, c.ID, "suspended")
		require.NoError(t, err)
	}
	_, err = f.svc.UpdateChild(f.ctx, p.ID, c.ID, DistributorChildPatch{Status: strp("active")})
	require.ErrorIs(t, err, ErrDistributorLockedByAdmin)
	d := f.c.Distributor.GetX(f.ctx, c.ID)
	require.Equal(t, "suspended", d.Status)
	require.True(t, d.SuspendedByAdmin)
}

func TestAdminUpdateChildAmounts(t *testing.T) {
	f := newDistFixture(t)
	p := f.parent("p@x.com")
	c := f.child(p, "c@x.com", 5, 10)
	for _, in := range []DistributorInput{
		{}, {LowAmountUSD: amt(1)}, {HighAmountUSD: amt(1)},
		{LowAmountUSD: amt(5.01), HighAmountUSD: amt(1)}, {LowAmountUSD: amt(1), HighAmountUSD: amt(10.01)},
		{LowAmountUSD: amt(1.001), HighAmountUSD: amt(1)},
	} {
		_, err := f.svc.Update(f.ctx, c.ID, in)
		require.ErrorIs(t, err, ErrDistributorChildAmountInvalid)
	}
	require.NoError(t, f.c.Distributor.UpdateOneID(p.ID).SetHighAmountUsd(2).Exec(f.ctx))
	_, err := f.svc.Update(f.ctx, c.ID, DistributorInput{Status: "suspended", LowAmountUSD: amt(5), HighAmountUSD: amt(10)})
	require.ErrorIs(t, err, ErrDistributorChildAmountInvalid)
	d, err := f.svc.SetStatus(f.ctx, c.ID, "suspended") // 开关接口不受影响、不改其他字段
	require.NoError(t, err)
	require.Equal(t, 10.0, *d.HighAmountUsd)

	_, err = f.svc.Certify(f.ctx, c.ID, 1, DistributorInput{})
	require.ErrorIs(t, err, ErrDistributorExists)
}

func TestCreateChild_Rules(t *testing.T) {
	f := newDistFixture(t)
	p1, p2 := f.parent("p1@x.com"), f.parent("p2@x.com")
	mine := f.user("Mine_1@X.com")
	theirs, stranger, gone := f.user("theirs@x.com"), f.user("stranger@x.com"), f.user("gone@x.com")
	f.user("mineX1@x.com") // 若用 LIKE，"_" 会误匹配
	f.aff.inviter[mine.ID], f.aff.inviter[theirs.ID], f.aff.inviter[gone.ID] = p1.ID, p2.ID, p1.ID
	require.NoError(t, f.c.User.DeleteOneID(gone.ID).Exec(f.ctx))
	_ = stranger
	create := func(parent int64, email string, low, high *float64, name string) error {
		_, err := f.svc.CreateChild(f.ctx, parent, DistributorChildCreate{Email: email, DisplayName: name, LowAmountUSD: low, HighAmountUSD: high})
		return err
	}
	for _, email := range []string{"nobody@x.com", "theirs@x.com", "stranger@x.com", "p1@x.com", "gone@x.com", "", "mine%@x.com", "%", "mine_1@x.co"} {
		require.ErrorIs(t, create(p1.ID, email, amt(1), amt(1), ""), ErrDistributorChildNotInvitee, "email=%q", email)
	}
	for _, a := range [][2]*float64{{nil, amt(1)}, {amt(1), nil}, {amt(-1), amt(1)}, {amt(5.01), amt(1)}, {amt(1), amt(10.01)}, {amt(0.001), amt(1)}} {
		require.ErrorIs(t, create(p1.ID, "mine_1@x.com", a[0], a[1], ""), ErrDistributorChildAmountInvalid)
	}
	require.ErrorIs(t, create(p1.ID, "mine_1@x.com", amt(1), amt(1), strings.Repeat("名", 101)), ErrDistributorInvalidInput)
	require.ErrorIs(t, create(mine.ID, "mine_1@x.com", amt(1), amt(1), ""), ErrDistributorChildForbidden, "非分销商")

	require.NoError(t, create(p1.ID, "  mINE_1@x.COM ", amt(4.99), amt(10), strings.Repeat("名", 100)))
	d := f.c.Distributor.GetX(f.ctx, mine.ID)
	require.Equal(t, p1.ID, *d.ParentID)
	require.Equal(t, "active", d.Status)
	require.ErrorIs(t, create(p1.ID, "mine_1@x.com", amt(1), amt(1), ""), ErrDistributorExists)

	// 二级不能建下级
	grand := f.user("grand@x.com")
	f.aff.inviter[grand.ID] = mine.ID
	require.ErrorIs(t, create(mine.ID, "grand@x.com", amt(1), amt(1), ""), ErrDistributorChildForbidden)
	_, _, err := f.svc.ListChildren(f.ctx, mine.ID, 1, 20)
	require.ErrorIs(t, err, ErrDistributorChildForbidden)
	_, err = f.svc.UpdateChild(f.ctx, mine.ID, grand.ID, DistributorChildPatch{})
	require.ErrorIs(t, err, ErrDistributorChildForbidden)
	require.Equal(t, 1, f.c.Distributor.Query().Where(distributor.ParentIDNotNil()).CountX(f.ctx))

	// 另一个一级看不到、改不了
	_, err = f.svc.UpdateChild(f.ctx, p2.ID, mine.ID, DistributorChildPatch{Status: strp("suspended")})
	require.ErrorIs(t, err, ErrDistributorChildNotFound)
	_, err = f.svc.UpdateChild(f.ctx, p2.ID, p1.ID, DistributorChildPatch{Status: strp("suspended")})
	require.ErrorIs(t, err, ErrDistributorChildNotFound)
	list, total, err := f.svc.ListChildren(f.ctx, p2.ID, 1, 20)
	require.NoError(t, err)
	require.Zero(t, total)
	require.Empty(t, list)

	// 一级停用后只能查看
	_, err = f.svc.SetStatus(f.ctx, p1.ID, "suspended")
	require.NoError(t, err)
	require.ErrorIs(t, create(p1.ID, "nobody@x.com", amt(1), amt(1), ""), ErrDistributorSuspended)
	_, err = f.svc.UpdateChild(f.ctx, p1.ID, mine.ID, DistributorChildPatch{DisplayName: strp("x")})
	require.ErrorIs(t, err, ErrDistributorSuspended)
	_, total, err = f.svc.ListChildren(f.ctx, p1.ID, 1, 20)
	require.NoError(t, err)
	require.Equal(t, 1, total)
}

func TestUpdateChild_PartialAndValidation(t *testing.T) {
	f := newDistFixture(t)
	p := f.parent("p@x.com")
	c := f.child(p, "c@x.com", 3, 6)
	v, err := f.svc.UpdateChild(f.ctx, p.ID, c.ID, DistributorChildPatch{DisplayName: strp(" 小二 ")})
	require.NoError(t, err)
	require.Equal(t, "小二", v.DisplayName)
	require.Equal(t, 3.0, *v.LowAmountUSD)
	v, err = f.svc.UpdateChild(f.ctx, p.ID, c.ID, DistributorChildPatch{HighAmountUSD: amt(7.5)})
	require.NoError(t, err)
	require.Equal(t, 7.5, *v.HighAmountUSD)
	require.Equal(t, 3.0, *v.LowAmountUSD)
	require.Equal(t, "小二", v.DisplayName)

	for _, patch := range []DistributorChildPatch{{LowAmountUSD: amt(5.5)}, {HighAmountUSD: amt(-1)}, {HighAmountUSD: amt(1.005)}} {
		_, err = f.svc.UpdateChild(f.ctx, p.ID, c.ID, patch)
		require.ErrorIs(t, err, ErrDistributorChildAmountInvalid)
	}
	_, err = f.svc.UpdateChild(f.ctx, p.ID, c.ID, DistributorChildPatch{Status: strp("x")})
	require.ErrorIs(t, err, ErrDistributorInvalidInput)
	_, err = f.svc.UpdateChild(f.ctx, p.ID, c.ID, DistributorChildPatch{DisplayName: strp(strings.Repeat("a", 101))})
	require.ErrorIs(t, err, ErrDistributorInvalidInput)
}

func TestLevel2_ViewsSettlementRefund(t *testing.T) {
	f := newDistFixture(t)
	p := f.parent("p@x.com")
	c := f.child(p, "child@x.com", 3, 6)
	_, err := f.svc.UpdateChild(f.ctx, p.ID, c.ID, DistributorChildPatch{DisplayName: strp("小二")})
	require.NoError(t, err)
	f.now = dayUTC("2026-11-20")
	o1, _ := f.buy(c, "b1@x.com", 2)
	o2, _ := f.buy(c, "b2@x.com", 2)
	f.buy(p, "b3@x.com", 2) // 一级直邀
	require.NoError(t, f.c.PaymentOrder.UpdateOneID(o2.ID).SetStatus(OrderStatusRefunded).Exec(f.ctx))

	list, total, err := f.svc.ListChildren(f.ctx, p.ID, 1, 20)
	require.NoError(t, err)
	require.Equal(t, 1, total)
	v := list[0]
	require.Equal(t, c.ID, v.UserID)
	require.Equal(t, "child@x.com", v.Email)
	require.Equal(t, "active", v.Status)
	require.Equal(t, 2, v.InviteeCount)
	require.Equal(t, 2, v.ConvertedCount)
	require.Equal(t, 8.0, v.ParentIncomeUSD)
	require.Equal(t, 3.0, v.EffectiveLowUSD)
	require.NotEmpty(t, v.AffCode)
	require.False(t, v.CreatedAt.IsZero())

	res, err := f.svc.RunSettlement(f.ctx, day("2026-12-31"))
	require.NoError(t, err)
	require.Equal(t, 2, res.Statements)
	require.Equal(t, 2, res.Voided, "退款两笔都作废")
	require.Equal(t, CommissionStatusVoid, f.rows(o2.ID)["direct"].Status)
	require.Equal(t, CommissionStatusVoid, f.rows(o2.ID)["parent"].Status)
	require.Equal(t, CommissionStatusBilled, f.rows(o1.ID)["parent"].Status)

	list, _, err = f.svc.ListChildren(f.ctx, p.ID, 1, 20)
	require.NoError(t, err)
	require.Equal(t, 4.0, list[0].ParentIncomeUSD)
	require.Equal(t, 1, list[0].ConvertedCount)

	pv, err := f.svc.GetDistributor(f.ctx, p.ID)
	require.NoError(t, err)
	require.Equal(t, 1, pv.Level)
	require.Equal(t, 1, pv.ChildCount)
	require.Nil(t, pv.ParentID)
	require.Equal(t, 1, pv.ConvertedCount, "parent 分成不计入转化数")
	cv, err := f.svc.GetDistributor(f.ctx, c.ID)
	require.NoError(t, err)
	require.Equal(t, 2, cv.Level)
	require.Equal(t, p.ID, *cv.ParentID)
	require.Equal(t, "p@x.com", cv.ParentEmail)

	items, _, err := f.svc.ListCommissions(f.ctx, CommissionFilter{DistributorID: &p.ID, ForDistributor: true}, 1, 20)
	require.NoError(t, err)
	seen := map[string]int{}
	for _, it := range items {
		seen[it.Role+"/"+it.SourceDistributorName]++
		require.Contains(t, it.InviteeEmail, "***")
	}
	require.Equal(t, map[string]int{"direct/": 1, "parent/小二": 2}, seen)

	require.NoError(t, f.c.Distributor.UpdateOneID(c.ID).SetDisplayName("").Exec(f.ctx))
	all, _, err := f.svc.ListStatements(f.ctx, StatementFilter{}, 1, 20)
	require.NoError(t, err)
	want := map[int64]float64{p.ID: 14, c.ID: 6}
	for _, s := range all {
		require.Equal(t, want[s.DistributorID], s.TotalUSD)
		paid, err := f.svc.ConfirmStatement(f.ctx, s.ID, 1)
		require.NoError(t, err)
		require.Equal(t, want[s.DistributorID], f.c.User.GetX(f.ctx, s.DistributorID).Balance)
		detail, err := f.svc.GetStatement(f.ctx, paid.ID, &s.DistributorID)
		require.NoError(t, err)
		for _, it := range detail.Items {
			if it.Role == "parent" {
				require.Equal(t, "child@x.com", it.SourceDistributorName)
			}
		}
	}

	ov, err := f.svc.Overview(f.ctx, p.ID)
	require.NoError(t, err)
	require.Equal(t, 1, ov.Level)
	require.True(t, *ov.CanManageChildren)
	require.NoError(t, f.c.Distributor.UpdateOneID(p.ID).SetHighAmountUsd(4).Exec(f.ctx))
	ov, err = f.svc.Overview(f.ctx, c.ID)
	require.NoError(t, err)
	require.Equal(t, 2, ov.Level)
	require.False(t, *ov.CanManageChildren)
	require.Equal(t, 4.0, ov.HighUSD, "封顶后的有效金额")
	require.Equal(t, 3.0, ov.LowUSD)
}

// 停用后不再是生效分销商，同时也不能转为「邀请有礼」的普通邀请人。
func TestSuspendedDistributorNeitherActiveNorReferral(t *testing.T) {
	f := newDistFixture(t)
	p := f.parent("p@x.com")
	c := f.child(p, "c@x.com", 3, 6)
	ref := &ReferralService{entClient: f.c}
	check := func(active bool) {
		t.Helper()
		ok, err := f.svc.IsActiveDistributor(f.ctx, c.ID)
		require.NoError(t, err)
		require.Equal(t, active, ok)
		ok, err = ref.isDistributor(f.ctx, c.ID)
		require.NoError(t, err)
		require.True(t, ok)
	}
	check(true)
	_, err := f.svc.SetStatus(f.ctx, p.ID, "suspended")
	require.NoError(t, err)
	check(false)
}
