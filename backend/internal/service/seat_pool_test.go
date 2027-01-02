//go:build unit

package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/stretchr/testify/require"
)

func TestSeatTierOfGroupName(t *testing.T) {
	for name, want := range map[string]string{
		"Standard:a@b.com": "standard", "Standard x 2:a@b.com": "standard", "Standard x 3:a@b.com": "standard",
		" Standard:a ": "standard", "Premium:a@b.com": "premium", "Premium x 2:a@b.com": "premium", "Premium x 3:a@b.com": "premium",
	} {
		tier, ok := SeatTierOfGroupName(name)
		require.Truef(t, ok, "%q", name)
		require.Equalf(t, want, tier, "%q", name)
	}
	for _, name := range []string{
		"Standard", "Premium", "Standard x 2", "Standard x 3", "Premium x 2", "Standard:", "Premium:", "Idle:Standard", "Idle:Premium",
		"Standardx2:a@b.com", "standard:a", "Premium x 2:", "Premium x 0:a", "Premiumx2:a", "Standard x 0:a", "Standard Plus:a", "Standard :a", "other:a", ":a", "",
	} {
		_, ok := SeatTierOfGroupName(name)
		require.Falsef(t, ok, "%q must not be a seat group", name)
	}
}

func TestSeatAccountUnavailableReason(t *testing.T) {
	now := time.Now()
	future, past := now.Add(time.Hour), now.Add(-time.Hour)
	base := func() *Account { return &Account{Status: StatusActive, Schedulable: true, Platform: PlatformAnthropic} }
	cases := []struct {
		name   string
		mut    func(*Account)
		proxy  bool
		groups int
		want   string
	}{
		{"healthy", func(*Account) {}, true, 1, ""},
		{"past limits", func(a *Account) { a.RateLimitResetAt, a.OverloadUntil, a.TempUnschedulableUntil = &past, &past, &past }, true, 1, ""},
		{"auth error", func(a *Account) { a.Status = StatusError }, true, 1, SeatReasonAuthError},
		{"disabled", func(a *Account) { a.Status = StatusDisabled }, true, 1, SeatReasonDisabled},
		{"no proxy", func(*Account) {}, false, 1, SeatReasonNoProxy},
		{"multi group", func(*Account) {}, true, 2, SeatReasonMultiGroup},
		{"rate limited", func(a *Account) { a.RateLimitResetAt = &future }, true, 1, SeatReasonRateLimited},
		{"overloaded", func(a *Account) { a.OverloadUntil = &future }, true, 1, SeatReasonRateLimited},
		{"temp unschedulable", func(a *Account) { a.TempUnschedulableUntil = &future }, true, 1, SeatReasonTempUnavailable},
		{"not schedulable", func(a *Account) { a.Schedulable = false }, true, 1, SeatReasonUnschedulable},
		{"auto pause expired", func(a *Account) { a.AutoPauseOnExpired, a.ExpiresAt = true, &past }, true, 1, SeatReasonUnschedulable},
	}
	for _, tc := range cases {
		a := base()
		tc.mut(a)
		require.Equal(t, tc.want, SeatAccountUnavailableReason(a, tc.proxy, tc.groups, now), tc.name)
	}
}

func TestSeatUsageAndRanking(t *testing.T) {
	now := time.Now()
	require.Nil(t, SeatUsage7dPercent(nil, now))
	require.Nil(t, SeatUsage7dPercent(map[string]any{"passive_usage_7d_reset": 1.0}, now))
	require.InDelta(t, 42.0, *SeatUsage7dPercent(map[string]any{"passive_usage_7d_utilization": 0.42}, now), 1e-9)
	require.Zero(t, *SeatUsage7dPercent(map[string]any{"passive_usage_7d_utilization": 0.9, "passive_usage_7d_reset": float64(now.Add(-time.Minute).Unix())}, now))

	p := func(v float64) *float64 { return &v }
	c := []SeatPoolCandidate{{1, nil}, {2, p(50)}, {3, p(10)}, {4, p(99)}, {5, p(10)}}
	RankSeatCandidates(c, map[int64]bool{4: true})
	var ids []int64
	for _, x := range c {
		ids = append(ids, x.AccountID)
	}
	require.Equal(t, []int64{4, 3, 5, 2, 1}, ids)
}

func TestPlanManualSettlements(t *testing.T) {
	open := []SeatOpenRow{{ID: 1, AccountID: 10}, {ID: 2, AccountID: 20}}

	s, rest := PlanManualSettlements(open, nil, nil)
	require.Empty(t, s)
	require.Len(t, rest, 2)

	// 系统补过的账号不算手动
	s, rest = PlanManualSettlements(open[1:], []int64{30}, map[int64]bool{30: true})
	require.Empty(t, s)
	require.Len(t, rest, 1)

	// 手动绑回 1 个只结清 1 条，优先原账号
	s, rest = PlanManualSettlements(open, []int64{20}, nil)
	require.Equal(t, []SeatSettlement{{RowID: 2, AccountID: 20}}, s)
	require.Equal(t, []SeatOpenRow{open[0]}, rest)

	// 原账号匹配优先于任意账号的顺序结清
	s, rest = PlanManualSettlements(open, []int64{99, 10}, nil)
	require.ElementsMatch(t, []SeatSettlement{{RowID: 1, AccountID: 10}, {RowID: 2, AccountID: 99}}, s)
	require.Empty(t, rest)

	s, _ = PlanManualSettlements(open[:1], []int64{98, 99}, nil)
	require.Len(t, s, 1)
}

type seatModeRepo struct {
	SettingRepository
	value string
	err   error
}

func (r *seatModeRepo) GetValue(context.Context, string) (string, error) { return r.value, r.err }
func (r *seatModeRepo) Set(_ context.Context, _, v string) error         { r.value = v; return nil }

type seatRepoFake struct {
	SeatPoolRepository
	calls   []string
	dryRuns []bool
	hasOpen bool
	// provisioning 追加在续费待补之后的「待开通」分组
	provisioning []SeatPending
	fail         map[int64]bool
	panics       bool
	placeholders []SeatPlaceholder
	idleGroups   map[int64]bool
}

func (f *seatRepoFake) ListPaidPlaceholders(context.Context, time.Time) ([]SeatPlaceholder, error) {
	f.calls = append(f.calls, "placeholders")
	return f.placeholders, nil
}

func (f *seatRepoFake) ProvisionPlaceholder(_ context.Context, in SeatPlaceholderInput) (SeatProvisionResult, error) {
	f.calls = append(f.calls, "provision")
	if f.fail[in.SubscriptionID] {
		return SeatProvisionResult{}, errors.New("boom")
	}
	return SeatProvisionResult{GroupID: in.SubscriptionID}, nil
}

func (f *seatRepoFake) HasIdleGroup(_ context.Context, ids []int64) (bool, error) {
	for _, id := range ids {
		if f.idleGroups[id] {
			return true, nil
		}
	}
	return false, nil
}

func (f *seatRepoFake) ListReclaimCandidates(context.Context, time.Time) ([]SeatGroupRef, error) {
	f.calls = append(f.calls, "list")
	return []SeatGroupRef{{ID: 1, Name: "Standard:a"}, {ID: 2, Name: "nope"}, {ID: 3, Name: "Premium:b"}}, nil
}

func (f *seatRepoFake) ReclaimGroup(_ context.Context, id int64, _ time.Time, dryRun bool) (SeatReclaimResult, error) {
	f.calls = append(f.calls, "reclaim")
	f.dryRuns = append(f.dryRuns, dryRun)
	if f.fail[id] {
		return SeatReclaimResult{}, errors.New("boom")
	}
	return SeatReclaimResult{Reclaimed: 1}, nil
}

func (f *seatRepoFake) ListPendingGroups(context.Context, time.Time) ([]SeatPending, error) {
	f.calls = append(f.calls, "pending")
	return append([]SeatPending{{GroupID: 7, Kind: SeatKindReclaim}, {GroupID: 8, Kind: SeatKindReclaim}}, f.provisioning...), nil
}

func (f *seatRepoFake) HasOpenSeats(context.Context, int64) (bool, error) {
	if f.panics {
		panic("boom")
	}
	return f.hasOpen, nil
}

func (f *seatRepoFake) AllocateGroup(_ context.Context, id int64, _ time.Time) (SeatAllocateResult, error) {
	f.calls = append(f.calls, "allocate")
	if f.fail[id] {
		return SeatAllocateResult{}, errors.New("boom")
	}
	return SeatAllocateResult{Allocated: 1}, nil
}

func TestSeatPoolModes(t *testing.T) {
	ctx := context.Background()
	settings := &seatModeRepo{}
	svc := NewSeatPoolService(&seatRepoFake{}, settings)

	for value, want := range map[string]string{"": "off", "off": "off", "dry_run": "dry_run", "on": "on", "ON": "off", "yes": "off"} {
		settings.value, settings.err = value, nil
		require.Equalf(t, want, svc.Mode(ctx), "value %q", value)
	}
	settings.value, settings.err = "on", errors.New("db down")
	require.Equal(t, "off", svc.Mode(ctx))
	settings.err = ErrSettingNotFound
	require.Equal(t, "off", svc.Mode(ctx))

	settings.err = nil
	require.Error(t, svc.SetMode(ctx, "maybe"))
	require.NoError(t, svc.SetMode(ctx, "dry_run"))
	require.Equal(t, "dry_run", settings.value)

	_, err := svc.MoveToPool(ctx, 1, "gold")
	require.Error(t, err)
}

func TestSeatPoolModeGatingAndFailureIsolation(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		mode string
		want []string
	}{
		{"off", []string{"pending"}},
		{"dry_run", []string{"list", "reclaim", "reclaim", "pending"}},
		{"on", []string{"list", "reclaim", "reclaim", "pending", "allocate", "allocate"}},
	} {
		repo := &seatRepoFake{fail: map[int64]bool{1: true, 7: true}}
		svc := NewSeatPoolService(repo, &seatModeRepo{value: tc.mode})
		sched := NewSeatPoolScheduler(svc, nil, nil, time.Minute)
		sched.tick(ctx)
		require.Equalf(t, tc.want, repo.calls, "mode %s", tc.mode)
		if tc.mode == "dry_run" {
			require.Equal(t, []bool{true, true}, repo.dryRuns)
			n, err := svc.AllocateForGroup(ctx, 7)
			require.NoError(t, err)
			require.Zero(t, n)
		}
	}
}

func TestSeatPoolPaymentHook(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // 请求 ctx 已取消也照常补号

	repo := &seatRepoFake{}
	NewSeatPoolService(repo, &seatModeRepo{value: "on"}).OnSubscriptionPaid(ctx, 7)
	require.Empty(t, repo.calls, "no open seats, nothing to do")

	repo = &seatRepoFake{hasOpen: true, fail: map[int64]bool{7: true}}
	NewSeatPoolService(repo, &seatModeRepo{value: "on"}).OnSubscriptionPaid(ctx, 7)
	require.Equal(t, []string{"pending", "allocate", "allocate"}, repo.calls)

	for _, mode := range []string{"off", "dry_run"} {
		repo = &seatRepoFake{hasOpen: true}
		NewSeatPoolService(repo, &seatModeRepo{value: mode}).OnSubscriptionPaid(ctx, 7)
		require.Equal(t, []string{"pending"}, repo.calls, mode)

		// 两个开关都不放行时，已付款待开通的分组仍要补，续费的不动
		repo = &seatRepoFake{hasOpen: true, provisioning: []SeatPending{{GroupID: 9, Kind: SeatKindProvision}}}
		NewSeatPoolService(repo, &seatModeRepo{value: mode}).OnSubscriptionPaid(ctx, 7)
		require.Equal(t, []string{"pending", "allocate"}, repo.calls, mode)
	}

	require.NotPanics(t, func() {
		NewSeatPoolService(&seatRepoFake{panics: true}, &seatModeRepo{value: "on"}).OnSubscriptionPaid(ctx, 7)
		var nilSvc *SeatPoolService
		nilSvc.OnSubscriptionPaid(ctx, 7)
	})
}

func TestSeatPoolEntry(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // 请求 ctx 已取消也照常分配
	on := func() *seatSwitchRepo {
		return &seatSwitchRepo{values: map[string]string{SettingKeySeatProvisionEnabled: "true"}}
	}

	// 单个客户失败不影响其他客户；需人工核对的只上报、不开通
	repo := &seatRepoFake{
		placeholders: []SeatPlaceholder{{SubscriptionID: 21}, {SubscriptionID: 22, Review: SeatReviewExistingSeat}, {SubscriptionID: 23}},
		provisioning: []SeatPending{{GroupID: 23, GroupName: "Standard:c@x.com", UserEmail: "c@x.com", Kind: SeatKindProvision}},
		fail:         map[int64]bool{21: true, 7: true},
	}
	fill := NewSeatPoolService(repo, on()).OnPoolEntry(ctx)
	require.Equal(t, []string{"placeholders", "provision", "provision", "pending", "allocate", "allocate", "allocate"}, repo.calls)
	require.Equal(t, []SeatPlaceholder{{SubscriptionID: 22, Review: SeatReviewExistingSeat}}, fill.Review)
	require.Len(t, fill.Assigned, 2)
	require.Equal(t, SeatAssignment{GroupID: 23, GroupName: "Standard:c@x.com", UserEmail: "c@x.com", Accounts: 1}, fill.Assigned[1])

	// 自动开通关闭：不动占位客户，已在排队的新客户照常补号
	repo = &seatRepoFake{placeholders: []SeatPlaceholder{{SubscriptionID: 21}}, provisioning: []SeatPending{{GroupID: 9, Kind: SeatKindProvision}}}
	fill = NewSeatPoolService(repo, &seatSwitchRepo{}).OnPoolEntry(ctx)
	require.Equal(t, []string{"pending", "allocate"}, repo.calls)
	require.Len(t, fill.Assigned, 1)

	// 只有绑到空闲池分组才算入池
	repo = &seatRepoFake{idleGroups: map[int64]bool{41: true}}
	svc := NewSeatPoolService(repo, on())
	svc.OnAccountGroupsBound(ctx, []int64{5, 6})
	svc.OnAccountGroupsBound(ctx, nil)
	require.Empty(t, repo.calls)
	svc.OnAccountGroupsBound(ctx, []int64{5, 41})
	require.Equal(t, []string{"placeholders", "pending", "allocate", "allocate"}, repo.calls)

	// 出错时页面仍拿到空数组；未注入时不做任何事
	require.NotPanics(t, func() {
		fill = NewSeatPoolService(struct{ SeatPoolRepository }{}, on()).OnPoolEntry(ctx)
		var nilSvc *SeatPoolService
		nilSvc.OnPoolEntry(ctx)
		nilSvc.OnAccountGroupsBound(ctx, []int64{41})
	})
	require.NotNil(t, fill.Assigned)
	require.NotNil(t, fill.Review)
}

func TestPaymentOrderNoteIDs(t *testing.T) {
	require.Equal(t, []int64{65, 7}, PaymentOrderNoteIDs("payment order 65\r\nfoo payment order 9\n  payment order 7  \npayment order x"))
	require.Empty(t, PaymentOrderNoteIDs("gift"))
}

func TestSeatPlanOfPlaceholder(t *testing.T) {
	for name, want := range map[string]int{"Standard": 1, "Standard x 2": 2, "Standard x 3": 3, "Premium": 1, "Premium x 2": 2, "Premium x 3": 3} {
		tier, seats, ok := SeatPlanOfPlaceholder(name)
		require.True(t, ok, name)
		require.Equal(t, want, seats, name)
		require.Equal(t, strings.HasPrefix(name, "Premium"), tier == SeatTierPremium, name)
	}
	for _, name := range []string{"Standard:a", "Premium x 0", "Premium x2", "Standard x 0", "Idle:Standard", "standard", "", "Gold"} {
		_, _, ok := SeatPlanOfPlaceholder(name)
		require.False(t, ok, name)
	}
}

type seatSwitchRepo struct {
	SettingRepository
	values map[string]string
	err    error
}

func (r *seatSwitchRepo) GetValue(_ context.Context, key string) (string, error) {
	return r.values[key], r.err
}

func TestSeatProvisionSwitch(t *testing.T) {
	ctx := context.Background()
	settings := &seatSwitchRepo{values: map[string]string{SettingKeySeatProvisionEnabled: "true"}}
	repo := &seatRepoFake{hasOpen: true}
	svc := NewSeatPoolService(repo, settings)

	require.True(t, svc.ProvisionEnabled(ctx))
	// 回收 off、开通开：定时任务只补号不回收
	NewSeatPoolScheduler(svc, nil, nil, time.Minute).tick(ctx)
	require.Equal(t, []string{"pending", "allocate", "allocate"}, repo.calls)
	repo.calls = nil
	svc.OnSubscriptionPaid(ctx, 7)
	require.Equal(t, []string{"pending", "allocate", "allocate"}, repo.calls)

	placeholder := &Group{ID: 1, Name: "Standard", Platform: PlatformAnthropic, SubscriptionType: SubscriptionTypeSubscription}
	order := &dbent.PaymentOrder{ID: 1}
	// 非占位分组不处理（repo 未实现 ProvisionSeat，调用即 panic 并转为错误）
	id, err := svc.ProvisionForOrder(ctx, order, time.Now(), &Group{Name: "Standard:a", Platform: PlatformAnthropic, SubscriptionType: SubscriptionTypeSubscription})
	require.NoError(t, err)
	require.Zero(t, id)
	_, err = svc.ProvisionForOrder(ctx, order, time.Now(), placeholder)
	require.ErrorContains(t, err, "panicked")

	settings.err = errors.New("db down")
	require.False(t, svc.ProvisionEnabled(ctx))
	id, err = svc.ProvisionForOrder(ctx, order, time.Now(), placeholder)
	require.NoError(t, err)
	require.Zero(t, id)

	require.Nil(t, svc.ProvisioningGroups(ctx, nil))
	var nilSvc *SeatPoolService
	require.False(t, nilSvc.ProvisioningGroups(ctx, []int64{1})[1])
}

type seatIdleRepoStub struct {
	SeatPoolRepository
	list []SeatIdleAccount
}

func (s seatIdleRepoStub) ListIdleAccounts(context.Context, time.Time) ([]SeatIdleAccount, error) {
	return s.list, nil
}

func TestListIdleAccountsFiltersSortsAndPages(t *testing.T) {
	usage := func(v float64) *float64 { return &v }
	svc := NewSeatPoolService(seatIdleRepoStub{list: []SeatIdleAccount{
		{ID: 1, Name: "free@x.com", State: SeatIdleStateUngrouped, Notes: "Premium / Someone"},
		{ID: 2, Name: "broken@x.com", Tier: SeatTierStandard, State: SeatIdleStateUnavailable, Reason: SeatReasonNoProxy},
		{ID: 3, Name: "p@x.com", Tier: SeatTierPremium, State: SeatIdleStateAvailable, Usage7dPercent: usage(1)},
		{ID: 4, Name: "unknown@x.com", Tier: SeatTierStandard, State: SeatIdleStateAvailable},
		{ID: 5, Name: "high@x.com", Tier: SeatTierStandard, State: SeatIdleStateAvailable, Usage7dPercent: usage(80)},
		{ID: 6, Name: "low@x.com", Tier: SeatTierStandard, State: SeatIdleStateAvailable, Usage7dPercent: usage(20)},
	}}, nil)
	run := func(f SeatIdleFilter, page, size int) ([]int64, int) {
		out, total, err := svc.ListIdleAccounts(context.Background(), f, page, size)
		require.NoError(t, err)
		require.NotNil(t, out)
		ids := []int64{}
		for _, a := range out {
			ids = append(ids, a.ID)
		}
		return ids, total
	}
	for _, tc := range []struct {
		filter     SeatIdleFilter
		page, size int
		want       []int64
		total      int
	}{
		{SeatIdleFilter{}, 1, 20, []int64{6, 5, 4, 3, 2, 1}, 6},
		{SeatIdleFilter{}, 2, 4, []int64{2, 1}, 6},
		{SeatIdleFilter{}, 3, 4, []int64{}, 6},
		{SeatIdleFilter{}, int(^uint(0) >> 1), 1000, []int64{}, 6},
		{SeatIdleFilter{State: SeatIdleStateAvailable, Tier: SeatTierStandard}, 1, 2, []int64{6, 5}, 3},
		{SeatIdleFilter{Search: " SOMEONE "}, 1, 20, []int64{1}, 1},
		{SeatIdleFilter{Search: "5"}, 1, 20, []int64{5}, 1},
	} {
		ids, total := run(tc.filter, tc.page, tc.size)
		require.Equal(t, tc.want, ids, "%+v", tc)
		require.Equal(t, tc.total, total)
	}
}
