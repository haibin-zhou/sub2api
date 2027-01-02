//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/stretchr/testify/require"
)

// 余额币种跟随充值币种：取启用中的支付实例；临时全部停用时不能变成默认币种。
func TestBalanceCurrencyFollowsRechargeCurrency(t *testing.T) {
	type inst struct {
		key, config string
		enabled     bool
	}
	for _, tc := range []struct {
		name      string
		instances []inst
		want      string
		reason    string
	}{
		{name: "启用的 Stripe 收港币", instances: []inst{{payment.TypeStripe, `{"currency":"HKD"}`, true}}, want: "HKD"},
		{name: "停用的实例不影响", instances: []inst{{payment.TypeStripe, `{"currency":"HKD"}`, true}, {payment.TypeStripe, `{"currency":"USD"}`, false}}, want: "HKD"},
		{name: "全部停用时沿用原币种", instances: []inst{{payment.TypeStripe, `{"currency":"HKD"}`, false}}, want: "HKD"},
		{name: "没有支付实例", want: payment.DefaultPaymentCurrency},
		{name: "启用的实例币种不一致", instances: []inst{{payment.TypeStripe, `{"currency":"HKD"}`, true}, {payment.TypeStripe, `{"currency":"USD"}`, true}}, reason: "BALANCE_CURRENCY_CONFLICT"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			client := newPaymentConfigServiceTestClient(t)
			for _, in := range tc.instances {
				client.PaymentProviderInstance.Create().SetProviderKey(in.key).SetName("x").SetConfig(in.config).
					SetSupportedTypes("alipay").SetEnabled(in.enabled).SaveX(ctx)
			}
			svc := NewPaymentConfigService(client, &paymentConfigSettingRepoStub{values: map[string]string{}}, nil)
			got, err := svc.BalanceCurrency(ctx)
			cfg, cfgErr := svc.GetPaymentConfig(ctx)
			require.NoError(t, cfgErr, "币种冲突不能拖垮支付配置接口")
			if tc.reason != "" {
				requireAppErrReason(t, err, tc.reason)
				require.Empty(t, cfg.BalanceCurrency)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
			require.Equal(t, tc.want, cfg.BalanceCurrency)
		})
	}
}

// 余额入账时已按充值规则返利，余额消费不再返一次。
func TestAffiliateRebateSkipsBalancePaidOrders(t *testing.T) {
	f := newCouponOrderFixture(t)
	f.ps.affiliateService = &AffiliateService{}
	o := f.createOrder()
	o.PaymentType = payment.TypeBalance
	require.NoError(t, f.ps.applyAffiliateRebateForOrder(f.ctx, o))
	require.Empty(t, f.audits(o.ID, "AFFILIATE_REBATE_APPLIED"))
	require.Empty(t, f.audits(o.ID, "AFFILIATE_REBATE_SKIPPED"))
}

func TestEasyPayCustomMethodCannotBeNamedBalance(t *testing.T) {
	require.True(t, easyPayCustomMethodTypeConflictsWithBuiltin(payment.TypeBalance))
	require.False(t, easyPayCustomMethodTypeConflictsWithBuiltin("ldc"))
}
