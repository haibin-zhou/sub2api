//go:build integration

package repository

import (
	"fmt"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

// 关闭自动开通：付款落占位订阅，由管理员手动分配专属席位。
func newManualEnv(t *testing.T) *provEnv {
	p := newProvEnv(t)
	p.provision(false)
	return p
}

func (p *provEnv) seatGroupFor(u *service.User, plan string) *service.Group {
	return p.group(plan+":"+u.Email, func(g *service.Group) { g.IsExclusive = true })
}

func (p *provEnv) assign(u *service.User, g *service.Group) *service.UserSubscription {
	p.t.Helper()
	sub, err := p.subSvc.AssignSubscription(p.ctx, &service.AssignSubscriptionInput{UserID: u.ID, GroupID: g.ID, ValidityDays: 30})
	require.NoError(p.t, err)
	return sub
}

func (p *provEnv) live(userID, groupID int64) int {
	return p.scalar(`SELECT COUNT(*) FROM user_subscriptions WHERE user_id = $1 AND group_id = $2 AND deleted_at IS NULL`, userID, groupID)
}

func TestRetirePlaceholder_OnManualAssign(t *testing.T) {
	p := newManualEnv(t)
	u, other := p.customer(), p.customer()
	std, prem := p.placeholders["Standard"], p.placeholders["Premium"]
	require.Equal(t, std.ID, p.buy(u, "Standard", 30))
	p.buy(other, "Standard", 30)
	p.buy(u, "Premium", 30)
	oldSub := p.sub(u.ID, std.ID).id
	k1, k2, kPrem, kOther := p.key(u, std.ID), p.key(u, std.ID), p.key(u, prem.ID), p.key(other, std.ID)

	seat := p.seatGroupFor(u, "Standard")
	got := p.assign(u, seat).PlaceholderRetirement
	require.NotNil(t, got)
	require.Equal(t, []int64{oldSub}, got.RevokedSubscriptionIDs)
	require.Equal(t, "Standard", got.GroupName)
	require.Equal(t, 2, got.MovedKeyCount)
	require.Empty(t, got.HoldReason)
	require.Zero(t, p.live(u.ID, std.ID))
	require.Equal(t, 1, p.live(u.ID, seat.ID))
	require.Equal(t, seat.ID, p.keyGroup(k1))
	require.Equal(t, seat.ID, p.keyGroup(k2))
	require.ElementsMatch(t, []string{k1.Key, k2.Key}, p.authCache.keys)
	require.Equal(t, 1, p.scalar(`SELECT COUNT(*) FROM user_subscriptions WHERE id = $1 AND deleted_at IS NOT NULL
		AND notes LIKE 'payment order %' AND notes LIKE $2`, oldSub, fmt.Sprintf("%%replaced by seat group %d", seat.ID)))

	// 其他档位、其他客户不受影响
	require.Equal(t, 1, p.live(u.ID, prem.ID))
	require.Equal(t, prem.ID, p.keyGroup(kPrem))
	require.Equal(t, 1, p.live(other.ID, std.ID))
	require.Equal(t, std.ID, p.keyGroup(kOther))

	// 误撤可在后台恢复
	_, err := p.subSvc.RestoreSubscription(p.ctx, oldSub)
	require.NoError(t, err)
	require.Equal(t, 1, p.live(u.ID, std.ID))
}

func TestRetirePlaceholder_MultipleOrdersHeld(t *testing.T) {
	p := newManualEnv(t)
	u, std := p.customer(), p.placeholders["Standard"]
	p.buy(u, "Standard", 30)
	p.buy(u, "Standard", 30)
	k := p.key(u, std.ID)
	seat := p.seatGroupFor(u, "Standard")
	got := p.assign(u, seat).PlaceholderRetirement
	require.Equal(t, service.PlaceholderHoldMultipleOrders, got.HoldReason)
	require.Empty(t, got.RevokedSubscriptionIDs)
	require.Equal(t, 1, p.live(u.ID, std.ID), "可能还有一席未开通，不能撤")
	require.Equal(t, seat.ID, p.keyGroup(k), "占位分组没有账号，Key 仍改到可用的专属分组")
}

func TestRetirePlaceholder_RepeatedAssign(t *testing.T) {
	p := newManualEnv(t)
	u, std := p.customer(), p.placeholders["Standard"]
	seat := p.seatGroupFor(u, "Standard")
	p.buy(u, "Standard", 30)
	p.assign(u, seat)
	require.Nil(t, p.assign(u, seat).PlaceholderRetirement, "没有可处理的内容")

	// 分配之后新付款产生的占位订阅代表新席位，重复提交旧分配不得撤销
	id := p.subscribe(u.ID, std.ID, 30*24*time.Hour)
	require.Nil(t, p.assign(u, seat).PlaceholderRetirement)
	require.Equal(t, id, p.sub(u.ID, std.ID).id)

	// 上次收尾未完成：占位订阅早于分配，重复提交时补做
	p.exec(`UPDATE user_subscriptions SET created_at = created_at - interval '1 day' WHERE id = $1`, id)
	require.Equal(t, []int64{id}, p.assign(u, seat).PlaceholderRetirement.RevokedSubscriptionIDs)
}

func TestRetirePlaceholder_NotApplicable(t *testing.T) {
	p := newManualEnv(t)
	std, two := p.placeholders["Standard"], p.placeholders["Standard x 2"]

	// 分配占位分组本身、非席位分组：不处理
	u := p.customer()
	p.buy(u, "Standard x 2", 30)
	require.Nil(t, p.assign(u, std).PlaceholderRetirement)
	require.Nil(t, p.assign(u, p.group("Idle:Standard-"+p.unique("x"))).PlaceholderRetirement)
	require.Equal(t, 1, p.live(u.ID, two.ID))

	// 单席位不能顶掉双席位占位
	require.NotNil(t, p.assign(u, p.seatGroupFor(u, "Standard")).PlaceholderRetirement)
	require.Zero(t, p.live(u.ID, std.ID))
	require.Equal(t, 1, p.live(u.ID, two.ID))
	require.Len(t, p.assign(u, p.seatGroupFor(u, "Standard x 2")).PlaceholderRetirement.RevokedSubscriptionIDs, 1)

	// 同名分组绑有账号时能正常使用，不当作占位
	v, prem := p.customer(), p.placeholders["Premium"]
	p.buy(v, "Premium", 30)
	k := p.key(v, prem.ID)
	p.account(nil, prem.ID)
	require.Nil(t, p.assign(v, p.seatGroupFor(v, "Premium")).PlaceholderRetirement)
	require.Equal(t, 1, p.live(v.ID, prem.ID))
	require.Equal(t, prem.ID, p.keyGroup(k))
}
