//go:build unit

package service

import (
	"testing"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/stretchr/testify/require"
)

func TestParseDistributorSettings_DefaultsAndTiers(t *testing.T) {
	st := parseDistributorSettings(map[string]string{})
	require.False(t, st.Enabled)
	require.Equal(t, 5.0, st.DefaultLowUSD)
	require.Equal(t, 10.0, st.DefaultHighUSD)
	require.Equal(t, 30, st.EligibleDays)

	st = parseDistributorSettings(map[string]string{
		SettingKeyDistributorEnabled:   "true",
		SettingKeyDistributorPlanTiers: `{"1":"low","2":"high"}`,
		SettingKeyDistributorHolidays:  `["2027-01-01"]`,
	})
	tier, ok := st.TierForPlan(2)
	require.True(t, ok)
	require.Equal(t, "high", tier)
	_, ok = st.TierForPlan(9)
	require.False(t, ok)
	require.True(t, st.Holidays["2027-01-01"])

	low := 8.0
	require.Equal(t, 8.0, st.AmountFor("low", &dbent.Distributor{LowAmountUsd: &low}))
	require.Equal(t, 10.0, st.AmountFor("high", &dbent.Distributor{}))
}

func TestValidateDistributorSettings(t *testing.T) {
	ok := parseDistributorSettings(map[string]string{})
	require.NoError(t, validateDistributorSettings(ok))
	bad := ok
	bad.PlanTiers = map[int64]string{1: "mid"}
	require.Error(t, validateDistributorSettings(bad))
	bad = ok
	bad.DefaultLowUSD = -1
	require.Error(t, validateDistributorSettings(bad))
	bad = ok
	bad.Holidays = map[string]bool{"2027/01/01": true}
	require.Error(t, validateDistributorSettings(bad))
	bad = ok
	bad.EligibleDays = 0
	require.Error(t, validateDistributorSettings(bad), "满期天数至少 1 天")
	bad.EligibleDays = 366
	require.Error(t, validateDistributorSettings(bad))
	good := ok
	good.EligibleDays = 1
	require.NoError(t, validateDistributorSettings(good))
}
