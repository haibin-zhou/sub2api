//go:build unit

package service

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type salesSettingRepoStub struct {
	SettingRepository
	value string
	err   error
}

func (s *salesSettingRepoStub) GetValue(context.Context, string) (string, error) {
	if s.err != nil {
		return "", s.err
	}
	if s.value == "" {
		return "", ErrSettingNotFound
	}
	return s.value, nil
}

func (s *salesSettingRepoStub) Set(_ context.Context, _, v string) error {
	s.value = v
	return nil
}

func TestSalesSettingsDefaultsAndFailClosed(t *testing.T) {
	ctx := context.Background()
	repo := &salesSettingRepoStub{}
	svc := NewSalesService(nil, repo, nil, nil, nil, nil)

	st, err := svc.Settings(ctx)
	require.NoError(t, err)
	require.Equal(t, SalesSettings{RemindMinutes: 30, AdminEmails: []string{}}, st)

	repo.value = "{broken"
	_, err = svc.Settings(ctx)
	require.ErrorIs(t, err, ErrServiceUnavailable)
	repo.value, repo.err = "", errors.New("db down")
	_, err = svc.CheckRegistration(ctx, "", "")
	require.ErrorIs(t, err, ErrServiceUnavailable)
}

func TestSalesSettingsValidation(t *testing.T) {
	ctx := context.Background()
	svc := NewSalesService(nil, &salesSettingRepoStub{}, nil, nil, nil, nil)
	uri := func(mime string, b []byte) string {
		return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(b)
	}
	png := []byte("\x89PNG\r\n\x1a\nxxxx")
	ok := SalesSettings{ReviewEnabled: true, RemindMinutes: 30, AdminEmails: []string{" a@x.com ", ""}}
	for _, qr := range []string{"", uri("image/png", png), uri("image/jpeg", []byte{0xff, 0xd8, 0xff, 0}), uri("image/webp", []byte("RIFF0000WEBPVP8 "))} {
		in := ok
		in.ContactWechatQR = qr
		saved, err := svc.SaveSettings(ctx, in)
		require.NoError(t, err)
		require.Equal(t, []string{"a@x.com"}, saved.AdminEmails)
	}
	bad := map[string]func(*SalesSettings){
		"review without email": func(s *SalesSettings) { s.AdminEmails = nil },
		"bad email":            func(s *SalesSettings) { s.AdminEmails = []string{"nope"} },
		"display name email":   func(s *SalesSettings) { s.AdminEmails = []string{"A <a@x.com>"} },
		"remind low":           func(s *SalesSettings) { s.RemindMinutes = 4 },
		"remind high":          func(s *SalesSettings) { s.RemindMinutes = 1441 },
		"long wechat":          func(s *SalesSettings) { s.ContactWechat = strings.Repeat("w", 101) },
		"svg":                  func(s *SalesSettings) { s.ContactWechatQR = uri("image/svg+xml", []byte("<svg/>")) },
		"header mismatch":      func(s *SalesSettings) { s.ContactWechatQR = uri("image/jpeg", png) },
		"too large": func(s *SalesSettings) {
			s.ContactWechatQR = uri("image/png", append(append([]byte{}, png...), make([]byte, salesQRMaxBytes)...))
		},
		"url": func(s *SalesSettings) { s.ContactWechatQR = "https://evil.example/x.png" },
	}
	for name, mutate := range bad {
		in := ok
		mutate(&in)
		_, err := svc.SaveSettings(ctx, in)
		require.ErrorIs(t, err, ErrSalesSettingsInvalid, name)
	}
}

func TestUserCanSignIn(t *testing.T) {
	for status, want := range map[string][2]bool{
		StatusActive: {true, true}, StatusPendingReview: {false, true}, StatusDisabled: {false, false}, "": {false, false},
	} {
		u := &User{Status: status}
		require.Equal(t, want[0], u.IsActive(), status)
		require.Equal(t, want[1], u.CanSignIn(), status)
	}
}

func TestSalesDirectory(t *testing.T) {
	p := func(v int64) *int64 { return &v }
	dir := salesDirectory{
		1: {ID: 1, Status: DistributorStatusActive, Email: "m1@x.com"},
		2: {ID: 2, ParentID: p(1), Status: DistributorStatusActive, Email: "c1@x.com"},
		3: {ID: 3, Status: DistributorStatusSuspended, DisplayName: "老三"},
		4: {ID: 4, ParentID: p(3), Status: DistributorStatusActive},
		5: {ID: 5, Status: DistributorStatusActive, Email: "m5@x.com"},
	}
	require.True(t, dir.effective(2))
	require.False(t, dir.effective(4), "上级停用时二级失效")
	require.False(t, dir.effective(99))
	require.Equal(t, int64(1), *dir.manager(p(2)))
	require.Equal(t, int64(5), *dir.manager(p(5)))
	require.Nil(t, dir.manager(nil))
	require.Equal(t, []int64{1, 2}, dir.team(1))
	require.NoError(t, dir.requireManager(1))
	for _, id := range []int64{2, 3, 99} {
		require.ErrorIs(t, dir.requireManager(id), ErrSalesForbidden)
	}
	viewer := SalesActor{ID: 1}
	require.Equal(t, "c1@x.com", dir.name(p(2), viewer))
	require.Equal(t, "分销商 #5", dir.name(p(5), viewer), "其他销售不泄露邮箱")
	require.Equal(t, "m5@x.com", dir.name(p(5), SalesActor{Admin: true}))
	require.Equal(t, "老三", dir.name(p(3), viewer))
}

func TestSalesMailEscapesUserInput(t *testing.T) {
	svc := NewSalesService(nil, &salesSettingRepoStub{}, nil, nil, nil, nil)
	_, body := svc.mailContent(context.Background(), "标题", "/distributor",
		[2]string{"邮箱", `"<img src=x>"@x.com`}, [2]string{"原因", `<script>alert(1)</script>`})
	require.NotContains(t, body, "<script>")
	require.NotContains(t, body, "<img")
	require.Contains(t, body, "&lt;script&gt;")
}

func TestAdminUpdateUserKeepsPendingReviewStatus(t *testing.T) {
	newRepo := func() *userRepoStub {
		return &userRepoStub{user: &User{ID: 7, Email: "p@x.com", Role: RoleUser, Status: StatusPendingReview}}
	}
	for _, status := range []string{StatusActive, StatusDisabled} {
		repo := newRepo()
		_, err := (&adminServiceImpl{userRepo: repo}).UpdateUser(context.Background(), 7, &UpdateUserInput{Status: status})
		require.ErrorIs(t, err, ErrUserStatusInReview)
		require.Empty(t, repo.updated)
	}
	// 其他字段照常；原样提交 pending_review 视为不改状态。
	repo := newRepo()
	name := "新名字"
	_, err := (&adminServiceImpl{userRepo: repo}).UpdateUser(context.Background(), 7,
		&UpdateUserInput{Status: StatusPendingReview, Username: &name})
	require.NoError(t, err)
	require.Equal(t, StatusPendingReview, repo.user.Status)
	require.Equal(t, name, repo.user.Username)

	active := &userRepoStub{user: &User{ID: 8, Email: "a@x.com", Role: RoleUser, Status: StatusActive}}
	_, err = (&adminServiceImpl{userRepo: active}).UpdateUser(context.Background(), 8, &UpdateUserInput{Status: StatusPendingReview})
	require.ErrorIs(t, err, ErrUserStatusInReview)
}
