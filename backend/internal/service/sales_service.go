package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// 销售管理：客户归属、注册审核与通知。邀请人（user_affiliates）与归属销售分开存放。

const (
	SettingKeySalesRegistration = "sales_registration_settings"

	ReviewStatusPending  = "pending"
	ReviewStatusApproved = "approved"
	ReviewStatusRejected = "rejected"

	OwnerSourceMigrate  = "migrate"
	OwnerSourceRegister = "register"
	OwnerSourceReview   = "review"
	OwnerSourceManager  = "manager"
	OwnerSourceAdmin    = "admin"

	salesWechatMaxRunes = 100
	salesReasonMaxRunes = 200
	salesQRMaxBytes     = 300 * 1024
	salesBatchLimit     = 200
)

var (
	ErrSalesForbidden        = infraerrors.Forbidden("SALES_FORBIDDEN", "no permission for this sales operation")
	ErrSalesCustomerNotFound = infraerrors.NotFound("SALES_CUSTOMER_NOT_FOUND", "customer not found")
	ErrSalesOwnerInvalid     = infraerrors.BadRequest("SALES_OWNER_INVALID", "invalid sales owner")
	ErrSalesOwnerLocked      = infraerrors.BadRequest("SALES_OWNER_LOCKED", "owner of a sub-distributor follows its parent")
	ErrSalesSettingsInvalid  = infraerrors.BadRequest("SALES_SETTINGS_INVALID", "invalid sales settings")
	ErrSalesBatchInvalid     = infraerrors.BadRequest("SALES_BATCH_INVALID", "user_ids must contain 1 to 200 ids")
	ErrReviewReasonRequired  = infraerrors.BadRequest("REVIEW_REASON_REQUIRED", "reject reason is required (max 200 characters)")
	ErrReviewAlreadyHandled  = infraerrors.Conflict("REVIEW_ALREADY_HANDLED", "application already handled")
	ErrReviewOwnerRequired   = infraerrors.BadRequest("REVIEW_OWNER_REQUIRED", "an active sales owner is required")
	ErrReviewNotRejected     = infraerrors.Conflict("REVIEW_NOT_REJECTED", "only rejected applications can be resubmitted")
	ErrInviteCodeRequired    = infraerrors.BadRequest("INVITE_CODE_REQUIRED", "invite code is required")
	ErrInviteCodeInvalid     = infraerrors.BadRequest("INVITE_CODE_INVALID", "invalid invite code")
	ErrWechatRequired        = infraerrors.BadRequest("WECHAT_REQUIRED", "wechat id is required (max 100 characters)")
	ErrUserStatusInReview    = infraerrors.Conflict("USER_PENDING_REVIEW", "用户待审核，请到注册审核处理")
)

// SalesSettings 单个设置项 sales_registration_settings 的内容。
type SalesSettings struct {
	ReviewEnabled   bool     `json:"review_enabled"`
	InviteRequired  bool     `json:"invite_required"`
	AutoApprove     bool     `json:"auto_approve"`
	RemindMinutes   int      `json:"remind_minutes"`
	AdminEmails     []string `json:"admin_emails"`
	ContactWechat   string   `json:"contact_wechat"`
	ContactWechatQR string   `json:"contact_wechat_qr"`
}

// SalesAgent 分销商（销售）。
type SalesAgent struct {
	ID          int64
	ParentID    *int64
	Status      string
	DisplayName string
	Email       string
	Deleted     bool
}

type SalesUser struct {
	ID        int64
	Email     string
	Status    string
	Role      string
	CreatedAt time.Time
}

type OwnerChange struct {
	ID          int64     `json:"id"`
	UserID      int64     `json:"-"`
	FromOwnerID *int64    `json:"from_owner_id"`
	FromName    string    `json:"from_name"`
	ToOwnerID   *int64    `json:"to_owner_id"`
	ToName      string    `json:"to_name"`
	Source      string    `json:"source"`
	ActorID     *int64    `json:"actor_id"`
	ActorName   string    `json:"actor_name"`
	Reason      string    `json:"reason"`
	EffectiveAt time.Time `json:"effective_at"`
	// AtCreation 写入时生效时间取用户注册时间（补初始记录用）。
	AtCreation bool `json:"-"`
}

// SalesListFilter 审核与客户列表共用的筛选条件。
type SalesListFilter struct {
	Status     string  // 审核状态，仅审核列表
	OwnerIDs   []int64 // nil 不限；空切片表示无可见数据
	Unassigned bool
	Keyword    string
	// FuzzyOwnerID 非 nil 时只有该归属的客户支持模糊匹配，其余须完整邮箱，避免绕过脱敏。
	FuzzyOwnerID *int64
	UserID       int64
	Page         int
	PageSize     int
}

// SalesRow 列表原始行。
type SalesRow struct {
	UserID       int64
	Email        string
	Status       string
	RegisteredAt time.Time
	OwnerID      *int64
	InviterID    *int64
	InviterEmail string
	ReviewStatus string // 无审核单为空
	Wechat       string
	InviteCode   string
	AutoApproved bool
	SubmittedAt  *time.Time
	ReviewedAt   *time.Time
	ReviewedBy   *int64
	RejectReason string
	PaidOrders   int
	PaidTotal    float64
	LastPaidAt   *time.Time
}

type SalesSubscription struct {
	Plan      string    `json:"plan"`
	ExpiresAt time.Time `json:"expires_at"`
}

type SalesRepository interface {
	WithTx(ctx context.Context, fn func(ctx context.Context) error) error

	// Agents 全部分销商；lock=true 时对分销商行加共享锁（须在事务内）。
	Agents(ctx context.Context, lock bool) ([]SalesAgent, error)
	// GetUser 未删除的用户，不存在返回 nil；lock=true 时锁用户行。
	GetUser(ctx context.Context, userID int64, lock bool) (*SalesUser, error)
	UserEmails(ctx context.Context, ids []int64) (map[int64]string, error)
	Inviter(ctx context.Context, userID int64) (*int64, error)

	OwnerAt(ctx context.Context, userID int64, t time.Time) (*int64, error)
	CurrentOwners(ctx context.Context, userIDs []int64) (map[int64]int64, error)
	// InsertOwner 无归属行时插入，返回是否插入。
	InsertOwner(ctx context.Context, userID int64, ownerID *int64) (bool, error)
	LockOwner(ctx context.Context, userID int64) (*int64, error)
	SetOwner(ctx context.Context, userID int64, ownerID, actorID *int64) error
	HasOwnerChanges(ctx context.Context, userID int64) (bool, error)
	AddOwnerChange(ctx context.Context, c OwnerChange) error
	ListOwnerChanges(ctx context.Context, userID int64) ([]OwnerChange, error)

	ListReviews(ctx context.Context, f SalesListFilter) ([]SalesRow, int, error)
	ListCustomers(ctx context.Context, f SalesListFilter) ([]SalesRow, int, error)
	Subscriptions(ctx context.Context, userIDs []int64) (map[int64][]SalesSubscription, error)

	// InsertReview 已有审核单时不覆盖。
	InsertReview(ctx context.Context, userID int64, wechat, inviteCode string, autoApproved bool) error
	DecideReview(ctx context.Context, userID int64, status string, reviewerID int64, reason string) error
	// ResubmitReview 审核单回到待审并清空通知标记；inviteCode 为空时保留原值。
	ResubmitReview(ctx context.Context, userID int64, wechat, inviteCode string) error
	ActivateUser(ctx context.Context, userID int64) error

	Contact(ctx context.Context, userID int64) (wechat, qr string, err error)
	SaveContact(ctx context.Context, userID int64, wechat, qr string) error

	// ClaimNewNotices 认领未通知的待审单；userID>0 时只认领该单。
	ClaimNewNotices(ctx context.Context, userID int64, since time.Time) ([]int64, error)
	// ClaimReminders 认领提交时间在 (since, before] 内且未提醒的待审单。
	ClaimReminders(ctx context.Context, since, before time.Time) ([]int64, error)
	ReleaseNotice(ctx context.Context, userID int64, reminder bool) error
}

// SalesMailer 发信（EmailService 实现）。
type SalesMailer interface {
	SendEmail(ctx context.Context, to, subject, body string) error
}

type SalesService struct {
	repo           SalesRepository
	settingRepo    SettingRepository
	affiliate      *AffiliateService
	mailer         SalesMailer
	settingService *SettingService
	invalidator    APIKeyAuthCacheInvalidator
	now            func() time.Time
	// spawn 提交后异步发信；测试可改为同步。
	spawn func(func())
}

func NewSalesService(repo SalesRepository, settingRepo SettingRepository, affiliate *AffiliateService,
	mailer SalesMailer, settingService *SettingService, invalidator APIKeyAuthCacheInvalidator) *SalesService {
	return &SalesService{repo: repo, settingRepo: settingRepo, affiliate: affiliate, mailer: mailer,
		settingService: settingService, invalidator: invalidator, now: time.Now, spawn: func(f func()) { go f() }}
}

// SetAsyncRunner 替换提交后发信的执行方式（测试用同步执行）。
func (s *SalesService) SetAsyncRunner(run func(func())) {
	s.spawn = run
}

func defaultSalesSettings() SalesSettings {
	return SalesSettings{RemindMinutes: 30, AdminEmails: []string{}}
}

// Settings 读取失败时返回错误，调用方不得按默认值放行。
func (s *SalesService) Settings(ctx context.Context) (SalesSettings, error) {
	st := defaultSalesSettings()
	raw, err := s.settingRepo.GetValue(ctx, SettingKeySalesRegistration)
	if errors.Is(err, ErrSettingNotFound) || (err == nil && strings.TrimSpace(raw) == "") {
		return st, nil
	}
	if err == nil {
		err = json.Unmarshal([]byte(raw), &st)
	}
	if err != nil {
		slog.Error("sales: load settings failed", "error", err)
		return defaultSalesSettings(), ErrServiceUnavailable.WithCause(err)
	}
	if st.AdminEmails == nil {
		st.AdminEmails = []string{}
	}
	return st, nil
}

func (s *SalesService) SaveSettings(ctx context.Context, st SalesSettings) (SalesSettings, error) {
	emails := []string{}
	for _, e := range st.AdminEmails {
		if e = strings.TrimSpace(e); e == "" {
			continue
		}
		if a, err := mail.ParseAddress(e); err != nil || a.Address != e {
			return st, ErrSalesSettingsInvalid
		}
		emails = append(emails, e)
	}
	st.AdminEmails = emails
	st.ContactWechat = strings.TrimSpace(st.ContactWechat)
	if (st.ReviewEnabled && len(emails) == 0) || len(emails) > 20 || st.RemindMinutes < 5 || st.RemindMinutes > 1440 ||
		utf8.RuneCountInString(st.ContactWechat) > salesWechatMaxRunes || !validWechatQR(st.ContactWechatQR) {
		return st, ErrSalesSettingsInvalid
	}
	raw, err := json.Marshal(st)
	if err != nil {
		return st, err
	}
	return st, s.settingRepo.Set(ctx, SettingKeySalesRegistration, string(raw))
}

// validWechatQR 空串或 png/jpeg/webp 的 base64 data URI（解码后不超过 300KB，文件头须与类型一致）；不接受 SVG。
func validWechatQR(v string) bool {
	if v == "" {
		return true
	}
	head, data, ok := strings.Cut(v, ";base64,")
	if !ok || len(data) > base64.StdEncoding.EncodedLen(salesQRMaxBytes) {
		return false
	}
	b, err := base64.StdEncoding.DecodeString(data)
	if err != nil || len(b) > salesQRMaxBytes {
		return false
	}
	switch head {
	case "data:image/png":
		return bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n"))
	case "data:image/jpeg":
		return bytes.HasPrefix(b, []byte{0xff, 0xd8, 0xff})
	case "data:image/webp":
		return len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP"
	}
	return false
}

func normalizeWechat(raw string) (string, error) {
	v := strings.TrimSpace(raw)
	if v == "" || utf8.RuneCountInString(v) > salesWechatMaxRunes {
		return "", ErrWechatRequired
	}
	return v, nil
}

// CheckRegistration 邮箱注册在创建用户之前的校验。
func (s *SalesService) CheckRegistration(ctx context.Context, affCode, wechat string) (SalesSettings, error) {
	st, err := s.Settings(ctx)
	if err != nil {
		return st, err
	}
	if st.InviteRequired {
		if strings.TrimSpace(affCode) == "" {
			return st, ErrInviteCodeRequired
		}
		if err := s.checkInvite(ctx, affCode); err != nil {
			return st, err
		}
	}
	if st.ReviewEnabled {
		if _, err := normalizeWechat(wechat); err != nil {
			return st, err
		}
	}
	return st, nil
}

func (s *SalesService) checkInvite(ctx context.Context, code string) error {
	if s.affiliate == nil {
		return ErrServiceUnavailable
	}
	ok, err := s.affiliate.CheckInviteCode(ctx, code)
	if err != nil {
		return ErrServiceUnavailable.WithCause(err)
	}
	if !ok {
		return ErrInviteCodeInvalid
	}
	return nil
}

// OnRegistered 自助注册（邀请人绑定之后）写归属与审核单；失败只记日志。自动通过时把 user.Status 置为 active。
func (s *SalesService) OnRegistered(ctx context.Context, user *User, wechat, affCode string, st SalesSettings) {
	if user == nil || user.ID <= 0 {
		return
	}
	ctx = context.WithoutCancel(ctx)
	pending := user.Status == StatusPendingReview
	wechat = truncateRunes(strings.TrimSpace(wechat), salesWechatMaxRunes)
	code := truncateRunes(strings.ToUpper(strings.TrimSpace(affCode)), 32)
	auto := false
	err := s.repo.WithTx(ctx, func(ctx context.Context) error {
		dir, err := s.directory(ctx, true)
		if err != nil {
			return err
		}
		inviter, err := s.repo.Inviter(ctx, user.ID)
		if err != nil {
			return err
		}
		owner, err := s.resolveNewOwner(ctx, dir, user.ID, inviter)
		if err != nil {
			return err
		}
		inserted, err := s.repo.InsertOwner(ctx, user.ID, owner)
		if err != nil {
			return err
		}
		if inserted {
			err = s.repo.AddOwnerChange(ctx, OwnerChange{UserID: user.ID, ToOwnerID: owner, Source: OwnerSourceRegister})
		} else {
			owner, err = s.repo.LockOwner(ctx, user.ID)
		}
		if err != nil || !pending {
			return err
		}
		auto = st.AutoApprove && owner != nil && dir.effective(*owner)
		if err := s.repo.InsertReview(ctx, user.ID, wechat, code, auto); err != nil || !auto {
			return err
		}
		return s.repo.ActivateUser(ctx, user.ID)
	})
	if err != nil {
		slog.Error("sales: record registration failed", "user_id", user.ID, "error", err)
		return
	}
	if auto {
		user.Status = StatusActive
		s.invalidate(ctx, user.ID)
		return
	}
	if pending {
		s.notifyNewAsync(user.ID)
	}
}

func truncateRunes(v string, n int) string {
	if r := []rune(v); len(r) > n {
		return string(r[:n])
	}
	return v
}

func (s *SalesService) invalidate(ctx context.Context, userID int64) {
	if s.invalidator != nil {
		s.invalidator.InvalidateAuthCacheByUserID(ctx, userID)
	}
}
