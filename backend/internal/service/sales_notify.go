package service

import (
	"context"
	"fmt"
	"html"
	"log/slog"
	"runtime/debug"
	"strings"
	"time"
)

// 邮件通知：一律在事务提交后发送，发送期间不持有数据库连接。

const (
	salesNotifyWindow = 24 * time.Hour
	salesMailTimeout  = 2 * time.Minute
	salesTickTimeout  = 5 * time.Minute
)

func (s *SalesService) notifyNewAsync(userID int64) {
	s.spawn(func() {
		ctx, cancel := context.WithTimeout(context.Background(), salesMailTimeout)
		defer cancel()
		st, err := s.Settings(ctx)
		if err != nil {
			return
		}
		s.sendNewNotices(ctx, st, userID)
	})
}

// DispatchNotices 定时兜底：新申请通知与超时提醒。
func (s *SalesService) DispatchNotices(ctx context.Context) {
	st, err := s.Settings(ctx)
	if err != nil {
		return
	}
	s.sendNewNotices(ctx, st, 0)
	now := s.now()
	wait := time.Duration(st.RemindMinutes) * time.Minute
	ids, err := s.repo.ClaimReminders(ctx, now.Add(-wait-salesNotifyWindow), now.Add(-wait))
	if err != nil {
		slog.Warn("sales: claim reminders failed", "error", err)
		return
	}
	for _, id := range ids {
		s.sendApplication(ctx, st, id, true)
	}
}

func (s *SalesService) sendNewNotices(ctx context.Context, st SalesSettings, userID int64) {
	ids, err := s.repo.ClaimNewNotices(ctx, userID, s.now().Add(-salesNotifyWindow))
	if err != nil {
		slog.Warn("sales: claim notices failed", "error", err)
		return
	}
	for _, id := range ids {
		s.sendApplication(ctx, st, id, false)
	}
}

// sendApplication 新申请发给负责人（待分配发管理员收件人），超时提醒发管理员收件人。失败则退回认领。
func (s *SalesService) sendApplication(ctx context.Context, st SalesSettings, userID int64, reminder bool) {
	sent := false
	defer func() {
		if sent {
			return
		}
		if err := s.repo.ReleaseNotice(context.WithoutCancel(ctx), userID, reminder); err != nil {
			slog.Warn("sales: release notice failed", "user_id", userID, "error", err)
		}
	}()
	row, err := s.reviewRow(ctx, userID)
	if err != nil || row == nil {
		slog.Warn("sales: load application failed", "user_id", userID, "error", err)
		return
	}
	to, path := st.AdminEmails, "/admin/distribution/reviews"
	if !reminder {
		dir, err := s.directory(ctx, false)
		if err != nil {
			slog.Warn("sales: load distributors failed", "error", err)
			return
		}
		if m := dir.manager(row.OwnerID); m != nil && dir.effective(*m) && dir[*m].Email != "" {
			to, path = []string{dir[*m].Email}, "/distributor"
		}
	}
	title := "新的注册申请待审核"
	if reminder {
		title = "注册申请超时未处理"
	}
	subject, body := s.mailContent(ctx, title, path,
		[2]string{"邮箱", row.Email}, [2]string{"微信号", row.Wechat},
		[2]string{"提交时间", submittedAt(*row).In(distributorTZ).Format("2006-01-02 15:04")})
	for _, addr := range to {
		if err := s.send(ctx, addr, subject, body); err != nil {
			slog.Warn("sales: send application mail failed", "user_id", userID, "error", err)
			continue
		}
		sent = true
	}
}

func (s *SalesService) notifyDecisionAsync(userID int64, approved bool, reason string) {
	s.spawn(func() {
		ctx, cancel := context.WithTimeout(context.Background(), salesMailTimeout)
		defer cancel()
		u, err := s.repo.GetUser(ctx, userID, false)
		if err != nil || u == nil || isReservedEmail(u.Email) {
			return
		}
		title, path, lines := "账号审核已通过", "/purchase?tab=subscription", [][2]string{{"账号", u.Email}}
		if !approved {
			title, path, lines = "账号审核未通过", "/pending-review", append(lines, [2]string{"原因", reason})
		}
		subject, body := s.mailContent(ctx, title, path, lines...)
		if err := s.send(ctx, u.Email, subject, body); err != nil {
			slog.Warn("sales: send decision mail failed", "user_id", userID, "error", err)
		}
	})
}

func (s *SalesService) send(ctx context.Context, to, subject, body string) error {
	if s.mailer == nil {
		return ErrServiceUnavailable
	}
	return s.mailer.SendEmail(ctx, to, subject, body)
}

// mailContent 所有字段值做 HTML 转义；path 为处理页面的站内路径。
func (s *SalesService) mailContent(ctx context.Context, title, path string, lines ...[2]string) (string, string) {
	site, link := DefaultSiteName, ""
	if s.settingService != nil {
		site, link = s.settingService.GetSiteName(ctx), strings.TrimRight(strings.TrimSpace(s.settingService.GetFrontendURL(ctx)), "/")
	}
	var b strings.Builder
	_, _ = fmt.Fprintf(&b, "<h3>%s</h3>", html.EscapeString(title))
	for _, l := range lines {
		_, _ = fmt.Fprintf(&b, "<p>%s：%s</p>", html.EscapeString(l[0]), html.EscapeString(l[1]))
	}
	if link != "" {
		_, _ = fmt.Fprintf(&b, `<p><a href="%s">%s</a></p>`, html.EscapeString(link+path), html.EscapeString(site))
	}
	return fmt.Sprintf("[%s] %s", site, title), b.String()
}

// SalesScheduler 每分钟补发通知与超时提醒。认领语句本身保证不重复发送，不需要 leader lock；
// 也避免锁退化到数据库连接时在持有连接期间发信。
type SalesScheduler struct {
	svc      *SalesService
	interval time.Duration
	stopCh   chan struct{}
}

func NewSalesScheduler(svc *SalesService, interval time.Duration) *SalesScheduler {
	return &SalesScheduler{svc: svc, interval: interval, stopCh: make(chan struct{})}
}

func (s *SalesScheduler) Start() {
	if s == nil || s.svc == nil || s.interval <= 0 {
		return
	}
	go func() {
		t := time.NewTicker(s.interval)
		defer t.Stop()
		for {
			select {
			case <-s.stopCh:
				return
			case <-t.C:
				ctx, cancel := context.WithTimeout(context.Background(), salesTickTimeout)
				s.tick(ctx)
				cancel()
			}
		}
	}()
}

func (s *SalesScheduler) Stop() {
	if s == nil {
		return
	}
	select {
	case <-s.stopCh:
	default:
		close(s.stopCh)
	}
}

func (s *SalesScheduler) tick(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("sales scheduler tick panicked", "panic", r, "stack", string(debug.Stack()))
		}
	}()
	s.svc.DispatchNotices(ctx)
}
