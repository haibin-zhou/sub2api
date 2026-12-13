//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

// codeAffiliateRepo 在 fakeAffiliateRepo 之上补充 GetAffiliateByCode，并记录写入调用。
type codeAffiliateRepo struct {
	*fakeAffiliateRepo
	codes    map[string]int64
	ensured  int
	lookedUp int
}

func (r *codeAffiliateRepo) EnsureUserAffiliate(ctx context.Context, uid int64) (*AffiliateSummary, error) {
	r.ensured++
	return r.fakeAffiliateRepo.EnsureUserAffiliate(ctx, uid)
}

func (r *codeAffiliateRepo) GetAffiliateByCode(_ context.Context, code string) (*AffiliateSummary, error) {
	r.lookedUp++
	uid, ok := r.codes[code]
	if !ok {
		return nil, ErrAffiliateProfileNotFound
	}
	return &AffiliateSummary{UserID: uid, AffCode: code}, nil
}

type stubDistChecker struct {
	active map[int64]bool
}

func (c stubDistChecker) IsActiveDistributor(_ context.Context, uid int64) (bool, error) {
	return c.active[uid], nil
}

func newBindFixture(affiliateEnabled bool) (*AffiliateService, *codeAffiliateRepo) {
	repo := &codeAffiliateRepo{
		fakeAffiliateRepo: &fakeAffiliateRepo{inviter: map[int64]int64{}},
		codes:             map[string]int64{"DISTCODE01": 10, "USERCODE01": 20},
	}
	enabled := "false"
	if affiliateEnabled {
		enabled = "true"
	}
	ss := NewSettingService(&paymentConfigSettingRepoStub{values: map[string]string{SettingKeyAffiliateEnabled: enabled}}, &config.Config{})
	svc := NewAffiliateService(repo, ss, nil, nil)
	svc.SetDistributorChecker(stubDistChecker{active: map[int64]bool{10: true}})
	return svc, repo
}

func TestBindInviterByCode_FlagOff_DistributorCodeBinds(t *testing.T) {
	svc, repo := newBindFixture(false)
	require.NoError(t, svc.BindInviterByCode(context.Background(), 99, "distcode01"))
	require.Equal(t, int64(10), repo.inviter[99])
}

func TestBindInviterByCode_FlagOff_NormalUserCodeIgnored(t *testing.T) {
	svc, repo := newBindFixture(false)
	require.NoError(t, svc.BindInviterByCode(context.Background(), 99, "USERCODE01"))
	require.NotContains(t, repo.inviter, int64(99))
	require.Zero(t, repo.ensured, "开关关闭且非分销商：不得写入任何数据")
}

func TestBindInviterByCode_FlagOff_InvalidFormatIsSilent(t *testing.T) {
	svc, repo := newBindFixture(false)
	require.NoError(t, svc.BindInviterByCode(context.Background(), 99, "bad code!"))
	require.Zero(t, repo.ensured)
}

func TestBindInviterByCode_FlagOff_UnknownCodeIsSilent(t *testing.T) {
	svc, repo := newBindFixture(false)
	require.NoError(t, svc.BindInviterByCode(context.Background(), 99, "NOSUCHCODE1"))
	require.NotContains(t, repo.inviter, int64(99))
	require.Zero(t, repo.ensured)
}

func TestBindInviterByCode_FlagOff_NoCheckerKeepsOldBehaviour(t *testing.T) {
	svc, repo := newBindFixture(false)
	svc.SetDistributorChecker(nil)
	require.NoError(t, svc.BindInviterByCode(context.Background(), 99, "DISTCODE01"))
	require.Zero(t, repo.ensured)
	require.Zero(t, repo.lookedUp)
}

func TestBindInviterByCode_FlagOn_NormalUserCodeStillBinds(t *testing.T) {
	svc, repo := newBindFixture(true)
	require.NoError(t, svc.BindInviterByCode(context.Background(), 99, "USERCODE01"))
	require.Equal(t, int64(20), repo.inviter[99])
}

func TestBindInviterByCode_FlagOn_InvalidCodeStillErrors(t *testing.T) {
	svc, _ := newBindFixture(true)
	require.ErrorIs(t, svc.BindInviterByCode(context.Background(), 99, "NOSUCHCODE1"), ErrAffiliateCodeInvalid)
	require.ErrorIs(t, svc.BindInviterByCode(context.Background(), 99, "bad code!"), ErrAffiliateCodeInvalid)
}
