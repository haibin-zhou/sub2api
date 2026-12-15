//go:build unit

package service

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestValidateInviteCode_FlagOff(t *testing.T) {
	ctx := context.Background()

	t.Run("distributor code valid, case/space normalized", func(t *testing.T) {
		svc, repo := newBindFixture(false)
		ok, err := svc.ValidateInviteCode(ctx, "  distcode01 ")
		require.NoError(t, err)
		require.True(t, ok)
		require.Zero(t, repo.ensured)
		require.Empty(t, repo.inviter)
	})

	t.Run("referral eligible code valid", func(t *testing.T) {
		svc, repo := newBindFixture(false)
		svc.SetReferralInviterChecker(stubReferralChecker{eligible: map[int64]bool{20: true}})
		ok, err := svc.ValidateInviteCode(ctx, "USERCODE01")
		require.NoError(t, err)
		require.True(t, ok)
		require.Zero(t, repo.ensured)
	})

	t.Run("user without subscription invalid", func(t *testing.T) {
		svc, repo := newBindFixture(false)
		svc.SetReferralInviterChecker(stubReferralChecker{eligible: map[int64]bool{}})
		ok, err := svc.ValidateInviteCode(ctx, "USERCODE01")
		require.NoError(t, err)
		require.False(t, ok)
		require.Zero(t, repo.ensured)
	})

	t.Run("checker error is false without error", func(t *testing.T) {
		svc, _ := newBindFixture(false)
		svc.SetReferralInviterChecker(stubReferralChecker{err: errors.New("down")})
		ok, err := svc.ValidateInviteCode(ctx, "USERCODE01")
		require.NoError(t, err)
		require.False(t, ok)
	})
}

func TestValidateInviteCode_UnknownAndMalformed(t *testing.T) {
	ctx := context.Background()
	for _, enabled := range []bool{false, true} {
		svc, repo := newBindFixture(enabled)
		for _, code := range []string{"", "   ", "NOSUCHCODE", "bad code!", "A"} {
			ok, err := svc.ValidateInviteCode(ctx, code)
			require.NoError(t, err, code)
			require.False(t, ok, code)
		}
		require.Zero(t, repo.ensured)
	}
}

func TestValidateInviteCode_FlagOn_ExistingCodeValid(t *testing.T) {
	svc, repo := newBindFixture(true)
	ok, err := svc.ValidateInviteCode(context.Background(), "usercode01")
	require.NoError(t, err)
	require.True(t, ok)
	require.Zero(t, repo.ensured)
	require.Empty(t, repo.inviter)
}

func TestValidateInviteCode_NilService(t *testing.T) {
	var svc *AffiliateService
	ok, err := svc.ValidateInviteCode(context.Background(), "USERCODE01")
	require.NoError(t, err)
	require.False(t, ok)
}
