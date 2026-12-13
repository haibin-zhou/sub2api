//go:build unit

package service

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func day(s string) time.Time { t, _ := time.ParseInLocation("2006-01-02", s, distributorTZ); return t }

func TestDistributorLastWorkdayOfMonth(t *testing.T) {
	none := map[string]bool{}
	// 2026-12-31 周四
	require.Equal(t, day("2026-12-31"), DistributorLastWorkdayOfMonth(2026, time.December, none, none))
	// 2027-01-31 周日 → 1-29 周五
	require.Equal(t, day("2027-01-29"), DistributorLastWorkdayOfMonth(2027, time.January, none, none))
	// 月末是节假日 → 往前
	require.Equal(t, day("2026-12-30"), DistributorLastWorkdayOfMonth(2026, time.December, map[string]bool{"2026-12-31": true}, none))
	// 周六调休上班 → 选周六（2027-01-30 周六）
	require.Equal(t, day("2027-01-30"), DistributorLastWorkdayOfMonth(2027, time.January, none, map[string]bool{"2027-01-30": true}))
}

func TestDistributorIsWorkday_UsesUTC8Date(t *testing.T) {
	// UTC 2026-12-31 20:00 = 北京时间 2027-01-01 04:00（周五，但元旦假期）
	utc := time.Date(2026, 12, 31, 20, 0, 0, 0, time.UTC)
	require.False(t, DistributorIsWorkday(utc, map[string]bool{"2027-01-01": true}, nil))
	require.True(t, DistributorIsWorkday(utc, nil, nil))
}
