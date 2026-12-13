//go:build unit

package service

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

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

// captureSlog 把默认 slog 输出重定向到缓冲区，测试结束时恢复。
func captureSlog(t *testing.T) *bytes.Buffer {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

// ---- B10：邀请人为活跃分销商时不再发放百分比返利 ----

type rebateAffiliateRepo struct {
	*codeAffiliateRepo
	accrued []int64
}

func (r *rebateAffiliateRepo) EnsureUserAffiliate(ctx context.Context, uid int64) (*AffiliateSummary, error) {
	s, err := r.codeAffiliateRepo.EnsureUserAffiliate(ctx, uid)
	if s != nil {
		s.CreatedAt = time.Now()
	}
	return s, err
}

func (r *rebateAffiliateRepo) AccrueQuota(_ context.Context, inviterID, _ int64, _ float64, _ int, _ *int64) (bool, error) {
	r.accrued = append(r.accrued, inviterID)
	return true, nil
}

func TestAccrueInviteRebate_SkipsActiveDistributorInviter(t *testing.T) {
	svc, base := newBindFixture(true)
	repo := &rebateAffiliateRepo{codeAffiliateRepo: base}
	svc.repo = repo
	base.inviter[99] = 10 // 10 为活跃分销商
	base.inviter[98] = 20 // 20 为普通用户

	rebate, err := svc.AccrueInviteRebateForOrder(context.Background(), 99, 100, nil)
	require.NoError(t, err)
	require.Zero(t, rebate, "分销商邀请的用户不再产生百分比返利")
	require.Empty(t, repo.accrued)

	rebate, err = svc.AccrueInviteRebateForOrder(context.Background(), 98, 100, nil)
	require.NoError(t, err)
	require.Greater(t, rebate, 0.0)
	require.Equal(t, []int64{20}, repo.accrued)
}

// ---- B11：开关关闭时，非 not-found 错误要告警 ----

type errLookupRepo struct{ *codeAffiliateRepo }

func (errLookupRepo) GetAffiliateByCode(context.Context, string) (*AffiliateSummary, error) {
	return nil, errors.New("db down")
}

type errDistChecker struct{}

func (errDistChecker) IsActiveDistributor(context.Context, int64) (bool, error) {
	return false, errors.New("checker down")
}

func TestBindInviterByCode_FlagOff_LogsLookupErrors(t *testing.T) {
	buf := captureSlog(t)
	svc, base := newBindFixture(false)
	svc.repo = errLookupRepo{base}
	require.NoError(t, svc.BindInviterByCode(context.Background(), 99, "DISTCODE01"))
	require.Contains(t, buf.String(), "db down")

	buf.Reset()
	svc, _ = newBindFixture(false)
	svc.SetDistributorChecker(errDistChecker{})
	require.NoError(t, svc.BindInviterByCode(context.Background(), 99, "DISTCODE01"))
	require.Contains(t, buf.String(), "checker down")

	buf.Reset()
	svc, _ = newBindFixture(false)
	require.NoError(t, svc.BindInviterByCode(context.Background(), 99, "NOSUCHCODE1"))
	require.NotContains(t, buf.String(), "level=WARN", "邀请码不存在不告警")
}

func TestDistributorSettings_ParseWarningOncePerRawValue(t *testing.T) {
	buf := captureSlog(t)
	f := newDistFixture(t)
	f.setting.values[SettingKeyDistributorPlanTiers] = "{bad"
	f.svc.LoadSettings(f.ctx)
	f.svc.LoadSettings(f.ctx)
	require.Equal(t, 1, strings.Count(buf.String(), "not valid JSON"))
	f.setting.values[SettingKeyDistributorPlanTiers] = "{bad2"
	f.svc.LoadSettings(f.ctx)
	f.svc.LoadSettings(f.ctx)
	require.Equal(t, 2, strings.Count(buf.String(), "not valid JSON"))
}
