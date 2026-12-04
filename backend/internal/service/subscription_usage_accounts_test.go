package service

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type perAccountUsageFetcher struct {
	mu   sync.Mutex
	info map[int64]*UsageInfo
	errs map[int64]error
	hits map[int64]int
}

func (f *perAccountUsageFetcher) GetUsageForAccount(_ context.Context, account *Account, _ ...bool) (*UsageInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.hits == nil {
		f.hits = map[int64]int{}
	}
	f.hits[account.ID]++
	if err := f.errs[account.ID]; err != nil {
		return nil, err
	}
	return f.info[account.ID], nil
}

func win(util float64) *UsageProgress {
	reset := time.Date(2026, 12, 8, 6, 0, 0, 0, time.UTC)
	return &UsageProgress{Utilization: util, ResetsAt: &reset, RemainingSeconds: 3600}
}

func TestGroupAccountsUsage_ClassifiesAndNumbersAccounts(t *testing.T) {
	disabled := subAcc(9, 1, 1)
	disabled.Status = StatusDisabled
	paused := subAcc(10, 1, 1)
	paused.Schedulable = false
	apiKeyAcc := subAcc(11, 1, 1)
	apiKeyAcc.Type = AccountTypeAPIKey
	limited := subAcc(6, 30, 1)
	future := time.Now().Add(time.Hour)
	limited.RateLimitResetAt = &future // 限流中仍展示（通常即"已用完"）

	l := &fakeSubUsageLister{accounts: []Account{
		subAcc(5, 20, 1),  // 账号 2：使用中
		subAcc(3, 10, 1),  // 账号 1：已用完（5h 100%）
		limited,           // 账号 3：已用完（7d 100%）
		subAcc(8, 40, 1),  // 账号 4：未开始（全部 0）
		subAcc(7, 50, 1),  // 账号 5：未开始（无窗口）
		subAcc(12, 60, 1), // 账号 6：查询失败
		disabled, paused, apiKeyAcc,
	}}
	f := &perAccountUsageFetcher{
		info: map[int64]*UsageInfo{
			3: {FiveHour: win(100), SevenDay: win(40)},
			5: {FiveHour: win(78), SevenDay: win(31)},
			6: {FiveHour: win(12), SevenDay: win(100)},
			8: {FiveHour: win(0), SevenDay: win(0), SevenDaySonnet: win(0)},
			7: {},
		},
		errs: map[int64]error{12: errors.New("boom secret detail")},
	}
	svc := &SubscriptionUsageService{accounts: l, usage: f}

	got, err := svc.GetAccountsForGroup(context.Background(), 7)
	require.NoError(t, err)
	require.Len(t, got, 6)

	wantStatus := []string{
		SubscriptionAccountExhausted, SubscriptionAccountInUse, SubscriptionAccountExhausted,
		SubscriptionAccountNotStarted, SubscriptionAccountNotStarted, SubscriptionAccountUnknown,
	}
	for i, item := range got {
		require.Equal(t, i+1, item.Index, "accounts numbered 1..n by scheduling order")
		require.Equal(t, wantStatus[i], item.Status, "account #%d", item.Index)
	}
	require.Equal(t, 78.0, got[1].Usage.FiveHour.Utilization)
	require.Nil(t, got[5].Usage)

	// 响应不得泄露账号 ID、名称、邮箱或上游错误原文
	raw, err := json.Marshal(got)
	require.NoError(t, err)
	for _, leak := range []string{"secret-name", "boom secret detail", `"id"`, `"account_id"`} {
		require.NotContains(t, string(raw), leak)
	}
	// 停用、手动暂停、非 OAuth 账号不查询
	for _, id := range []int64{9, 10, 11} {
		require.Zero(t, f.hits[id])
	}
}

func TestGroupAccountsUsage_NotSubscriptionGroup(t *testing.T) {
	acc := subAcc(1, 1, 1)
	acc.Type = AccountTypeAPIKey
	svc := &SubscriptionUsageService{accounts: &fakeSubUsageLister{accounts: []Account{acc}}, usage: &perAccountUsageFetcher{}}
	_, err := svc.GetAccountsForGroup(context.Background(), 7)
	require.ErrorIs(t, err, ErrSubscriptionUsageNotSubscriptionGroup)
}

func TestClassifySubscriptionAccount(t *testing.T) {
	cases := []struct {
		name string
		in   *SubscriptionUsage
		want string
	}{
		{"nil", nil, SubscriptionAccountNotStarted},
		{"no windows", &SubscriptionUsage{}, SubscriptionAccountNotStarted},
		{"all zero", &SubscriptionUsage{FiveHour: &SubscriptionUsageWindow{}, SevenDay: &SubscriptionUsageWindow{}}, SubscriptionAccountNotStarted},
		{"5h full", &SubscriptionUsage{FiveHour: &SubscriptionUsageWindow{Utilization: 100}}, SubscriptionAccountExhausted},
		{"7d over", &SubscriptionUsage{SevenDay: &SubscriptionUsageWindow{Utilization: 103}}, SubscriptionAccountExhausted},
		{"model window full only", &SubscriptionUsage{FiveHour: &SubscriptionUsageWindow{Utilization: 10}, SevenDaySonnet: &SubscriptionUsageWindow{Utilization: 100}}, SubscriptionAccountInUse},
		{"partial", &SubscriptionUsage{SevenDay: &SubscriptionUsageWindow{Utilization: 0.4}}, SubscriptionAccountInUse},
	}
	for _, tc := range cases {
		require.Equal(t, tc.want, classifySubscriptionAccount(tc.in), tc.name)
	}
}
