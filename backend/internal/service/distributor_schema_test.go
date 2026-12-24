//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestDistributorSchema_UniqueInviteeAndPeriod(t *testing.T) {
	ctx := context.Background()
	client := newPaymentConfigServiceTestClient(t)
	u, err := client.User.Create().SetEmail("d@x.com").SetPasswordHash("x").Save(ctx)
	require.NoError(t, err)
	_, err = client.Distributor.Create().SetID(u.ID).Save(ctx)
	require.NoError(t, err)

	_, err = client.DistributorStatement.Create().SetDistributorID(u.ID).SetPeriod("2026-12").SetSettleDate("2026-12-31").Save(ctx)
	require.NoError(t, err)
	_, err = client.DistributorStatement.Create().SetDistributorID(u.ID).SetPeriod("2026-12").SetSettleDate("2026-12-31").Save(ctx)
	require.Error(t, err, "同一分销商同一期只能有一张账单")

	now := time.Now()
	mk := func(orderID int64) error {
		_, e := client.DistributorCommission.Create().SetDistributorID(u.ID).SetInviteeUserID(u.ID).SetOrderID(orderID).
			SetTier("low").SetAmountUsd(5).SetOrderCompletedAt(now).SetEligibleAt(now).Save(ctx)
		return e
	}
	require.NoError(t, mk(1))
	require.Error(t, mk(2), "同一被邀请人只能有一条首单佣金")
	renew := func(orderID int64) error {
		_, e := client.DistributorCommission.Create().SetDistributorID(u.ID).SetInviteeUserID(u.ID).SetOrderID(orderID).
			SetKind(CommissionKindRenewal).SetTier("low").SetAmountUsd(5).SetOrderCompletedAt(now).SetEligibleAt(now).Save(ctx)
		return e
	}
	require.NoError(t, renew(3))
	require.NoError(t, renew(4))
	require.Error(t, renew(4), "每单每角色一条")
}
