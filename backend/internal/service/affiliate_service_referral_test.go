//go:build unit

package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

type stubReferralChecker struct {
	eligible map[int64]bool
	err      error
}

func (c stubReferralChecker) IsEligibleInviter(_ context.Context, uid int64) (bool, error) {
	return c.eligible[uid], c.err
}

func TestBindInviterByCode_FlagOff_ReferralEligibleCodeBinds(t *testing.T) {
	svc, repo := newBindFixture(false)
	svc.SetReferralInviterChecker(stubReferralChecker{eligible: map[int64]bool{20: true}})
	require.NoError(t, svc.BindInviterByCode(context.Background(), 99, "USERCODE01"))
	require.Equal(t, int64(20), repo.inviter[99])
}

func TestBindInviterByCode_FlagOff_ReferralIneligibleWritesNothing(t *testing.T) {
	svc, repo := newBindFixture(false)
	svc.SetReferralInviterChecker(stubReferralChecker{eligible: map[int64]bool{}})
	require.NoError(t, svc.BindInviterByCode(context.Background(), 99, "USERCODE01"))
	require.NotContains(t, repo.inviter, int64(99))
	require.Zero(t, repo.ensured)
}

func TestBindInviterByCode_FlagOff_ReferralCheckerErrorIsLoggedAndSilent(t *testing.T) {
	buf := captureSlog(t)
	svc, repo := newBindFixture(false)
	svc.SetReferralInviterChecker(stubReferralChecker{err: errors.New("referral down")})
	require.NoError(t, svc.BindInviterByCode(context.Background(), 99, "USERCODE01"))
	require.Zero(t, repo.ensured)
	require.Contains(t, buf.String(), "referral down")
}

func TestBindInviterByCode_FlagOff_OnlyReferralChecker(t *testing.T) {
	svc, repo := newBindFixture(false)
	svc.SetDistributorChecker(nil)
	svc.SetReferralInviterChecker(stubReferralChecker{eligible: map[int64]bool{20: true}})
	require.NoError(t, svc.BindInviterByCode(context.Background(), 99, "USERCODE01"))
	require.Equal(t, int64(20), repo.inviter[99])
	require.NoError(t, svc.BindInviterByCode(context.Background(), 98, "DISTCODE01"))
	require.NotContains(t, repo.inviter, int64(98))
}

func TestBindInviterByCode_FlagOn_IgnoresReferralChecker(t *testing.T) {
	svc, repo := newBindFixture(true)
	svc.SetReferralInviterChecker(stubReferralChecker{eligible: map[int64]bool{}})
	require.NoError(t, svc.BindInviterByCode(context.Background(), 99, "USERCODE01"))
	require.Equal(t, int64(20), repo.inviter[99])
}

// 与真实 ReferralService 组合：开关关闭时，老订阅用户的邀请码生效；无订阅用户的邀请码静默忽略。
func TestBindInviterByCode_FlagOff_WithReferralService(t *testing.T) {
	f := newRefFixture(t)
	old, fresh := f.newUser(), f.newUser()
	f.order(old, 1, OrderStatusCompleted, f.now.Add(-time.Hour))
	repo := &codeAffiliateRepo{fakeAffiliateRepo: f.aff,
		codes: map[string]int64{"OLDCODE001": old.ID, "NEWCODE001": fresh.ID}}
	ss := NewSettingService(&paymentConfigSettingRepoStub{values: map[string]string{SettingKeyAffiliateEnabled: "false"}}, &config.Config{})
	svc := NewAffiliateService(repo, ss, nil, nil)
	svc.SetDistributorChecker(f.svc)
	svc.SetReferralInviterChecker(f.rs)

	a, b := f.newUser(), f.newUser()
	require.NoError(t, svc.BindInviterByCode(f.ctx, a.ID, "OLDCODE001"))
	require.Equal(t, old.ID, f.aff.inviter[a.ID])

	require.NoError(t, svc.BindInviterByCode(f.ctx, b.ID, "NEWCODE001"))
	require.NotContains(t, f.aff.inviter, b.ID)

	f.setting.values[SettingKeyReferralEnabled] = "false"
	c := f.newUser()
	require.NoError(t, svc.BindInviterByCode(f.ctx, c.ID, "OLDCODE001"))
	require.NotContains(t, f.aff.inviter, c.ID, "裂变关闭时普通老用户邀请码不再生效")
}
