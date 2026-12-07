//go:build unit

package service

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// 5h 重置 + 7d 重置的账号（7d 以 Extra.passive_usage_7d_reset 的 unix 秒存储，JSON 解码后为 float64）
func accWithResets(id int64, end5h *time.Time, reset7d *time.Time) accountWithLoad {
	extra := map[string]any{}
	if reset7d != nil {
		extra["passive_usage_7d_reset"] = float64(reset7d.Unix())
	}
	return accountWithLoad{
		account:  &Account{ID: id, Schedulable: true, Status: StatusActive, SessionWindowEnd: end5h, Extra: extra},
		loadInfo: &AccountLoadInfo{AccountID: id},
	}
}

func ids(accs []accountWithLoad) []int64 {
	out := make([]int64, 0, len(accs))
	for _, a := range accs {
		out = append(out, a.account.ID)
	}
	return out
}

func TestSoonestReset_Earlier5hWinsRegardlessOf7d(t *testing.T) {
	now := time.Now().Truncate(time.Minute)
	got := filterBySoonestReset([]accountWithLoad{
		accWithResets(1, testTimePtr(now.Add(3*time.Hour)), testTimePtr(now.Add(24*time.Hour))),
		accWithResets(2, testTimePtr(now.Add(1*time.Hour)), testTimePtr(now.Add(6*24*time.Hour))),
	})
	require.Equal(t, []int64{2}, ids(got), "5h 更早重置的优先，7d 只在 5h 相同时才比较")
}

func TestSoonestReset_Same5hFallsBackToEarliest7d(t *testing.T) {
	// 线上实例：分组 14 的 ana/dani/momo 5h 都在 12:00 重置，7d 分别不同 → 选 7d 最早的 dani
	now := time.Now().Truncate(time.Minute)
	end := now.Add(2 * time.Hour)
	got := filterBySoonestReset([]accountWithLoad{
		accWithResets(10, testTimePtr(end), testTimePtr(now.Add(5*24*time.Hour))),
		accWithResets(11, testTimePtr(end), testTimePtr(now.Add(3*24*time.Hour))),
		accWithResets(5, testTimePtr(end), testTimePtr(now.Add(6*24*time.Hour))),
	})
	require.Equal(t, []int64{11}, ids(got))
}

func TestSoonestReset_5hComparedAtMinutePrecision(t *testing.T) {
	now := time.Now().Truncate(time.Minute)
	end := now.Add(2 * time.Hour)
	jitter := end.Add(-450 * time.Millisecond) // 如 06:49:59.55 与 06:50:00 视为同一时间
	got := filterBySoonestReset([]accountWithLoad{
		accWithResets(1, testTimePtr(end), testTimePtr(now.Add(4*24*time.Hour))),
		accWithResets(2, testTimePtr(jitter), testTimePtr(now.Add(2*24*time.Hour))),
	})
	require.Equal(t, []int64{2}, ids(got), "5h 相差不到 1 分钟视为相同，由 7d 决定")
}

func TestSoonestReset_AccountsWithoutActive5hGoLast(t *testing.T) {
	now := time.Now().Truncate(time.Minute)
	got := filterBySoonestReset([]accountWithLoad{
		accWithResets(1, nil, testTimePtr(now.Add(1*time.Hour))),                                  // 未开始 5h 窗口
		accWithResets(2, testTimePtr(now.Add(-time.Hour)), testTimePtr(now.Add(time.Hour))),       // 5h 已过期
		accWithResets(3, testTimePtr(now.Add(4*time.Hour)), testTimePtr(now.Add(6*24*time.Hour))), // 唯一活跃 5h
	})
	require.Equal(t, []int64{3}, ids(got))
}

func TestSoonestReset_No5hWindowsDecidedBy7d(t *testing.T) {
	now := time.Now().Truncate(time.Minute)
	got := filterBySoonestReset([]accountWithLoad{
		accWithResets(1, nil, testTimePtr(now.Add(5*24*time.Hour))),
		accWithResets(2, nil, testTimePtr(now.Add(2*24*time.Hour))),
		accWithResets(3, nil, nil),
	})
	require.Equal(t, []int64{2}, ids(got), "都没有 5h 窗口时，按 7d 最早")
}

func TestSoonestReset_TieOnBothKeepsAllForLoadAndLRU(t *testing.T) {
	now := time.Now().Truncate(time.Minute)
	end, r7 := now.Add(time.Hour), now.Add(3*24*time.Hour)
	got := filterBySoonestReset([]accountWithLoad{
		accWithResets(1, testTimePtr(end), testTimePtr(r7)),
		accWithResets(2, testTimePtr(end), testTimePtr(r7)),
	})
	require.ElementsMatch(t, []int64{1, 2}, ids(got), "两层都相同则交给负载率与 LRU")
}

func TestSoonestReset_Expired7dIgnored(t *testing.T) {
	now := time.Now().Truncate(time.Minute)
	end := now.Add(time.Hour)
	got := filterBySoonestReset([]accountWithLoad{
		accWithResets(1, testTimePtr(end), testTimePtr(now.Add(-time.Hour))), // 7d 读数已过期
		accWithResets(2, testTimePtr(end), testTimePtr(now.Add(2*24*time.Hour))),
	})
	require.Equal(t, []int64{2}, ids(got))
}
