//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestReferralSchema_UniqueInviteeAndOrder(t *testing.T) {
	ctx := context.Background()
	client := newPaymentConfigServiceTestClient(t)
	now := time.Now()
	mk := func(invitee, order int64) error {
		_, e := client.ReferralReward.Create().SetInviterID(1).SetInviteeID(invitee).SetOrderID(order).
			SetOrderCompletedAt(now).SetEligibleAt(now).Save(ctx)
		return e
	}
	require.NoError(t, mk(10, 100))
	require.Error(t, mk(10, 101), "同一被邀请人只能有一条奖励")
	require.Error(t, mk(11, 100), "同一订单只能有一条奖励")
	require.NoError(t, mk(11, 101))

	one, err := client.ReferralReward.Query().First(ctx)
	require.NoError(t, err)
	require.Equal(t, ReferralRewardStatusPending, one.Status)
	require.Equal(t, "", one.VoidReason)
	require.Nil(t, one.CouponID)
}

func TestSubscriptionCouponSchema_Defaults(t *testing.T) {
	ctx := context.Background()
	client := newPaymentConfigServiceTestClient(t)
	c, err := client.SubscriptionCoupon.Create().SetUserID(1).SetFaceUsd(5).SetExpiresAt(time.Now().Add(time.Hour)).Save(ctx)
	require.NoError(t, err)
	require.Equal(t, SubscriptionCouponSourceReferral, c.Source)
	require.Equal(t, SubscriptionCouponStatusAvailable, c.Status)
	require.Nil(t, c.OrderID)
	require.Nil(t, c.DiscountAmount)
	require.Nil(t, c.ReservedAt)
	require.Equal(t, "", c.VoidReason)
}

func TestPaymentOrder_DiscountAmountDefaultsZero(t *testing.T) {
	ctx := context.Background()
	client := newPaymentConfigServiceTestClient(t)
	u, err := client.User.Create().SetEmail("p@x.com").SetPasswordHash("x").Save(ctx)
	require.NoError(t, err)
	o, err := client.PaymentOrder.Create().SetUserID(u.ID).SetUserEmail("p@x.com").SetUserName("p").
		SetAmount(350).SetPayAmount(350).SetRechargeCode("c1").SetOutTradeNo("o1").SetPaymentType("alipay").
		SetPaymentTradeNo("t").SetOrderType("subscription").SetStatus("PENDING").SetExpiresAt(time.Now()).
		SetClientIP("1.1.1.1").SetSrcHost("h").Save(ctx)
	require.NoError(t, err)
	require.Equal(t, 0.0, o.DiscountAmount)
	o2, err := client.PaymentOrder.UpdateOneID(o.ID).SetDiscountAmount(39.1).Save(ctx)
	require.NoError(t, err)
	require.Equal(t, 39.1, o2.DiscountAmount)
}
