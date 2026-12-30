//go:build integration

package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

type salesMail struct{ to, subject, body string }

type salesMailer struct {
	mu   sync.Mutex
	fail bool
	sent []salesMail
}

func (m *salesMailer) SendEmail(_ context.Context, to, subject, body string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail {
		return errors.New("smtp down")
	}
	m.sent = append(m.sent, salesMail{to, subject, body})
	return nil
}

func (m *salesMailer) to(addr string) (out []salesMail) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, x := range m.sent {
		if x.to == addr {
			out = append(out, x)
		}
	}
	return out
}

type salesEnv struct {
	*distEnv
	sales    *service.SalesService
	auth     *service.AuthService
	aff      *service.AffiliateService
	settings service.SettingRepository
	mail     *salesMailer
}

const salesAdminEmail = "sales-admin@example.com"

func newSalesEnv(t *testing.T) *salesEnv {
	t.Helper()
	d := newDistEnv(t)
	e := &salesEnv{distEnv: d, settings: NewSettingRepository(integrationEntClient), mail: &salesMailer{}}
	cfg := &config.Config{}
	cfg.JWT.Secret = "test-jwt-secret-32bytes-long!!!"
	cfg.JWT.AccessTokenExpireMinutes = 60
	cfg.Default.UserConcurrency = 5
	settingSvc := service.NewSettingService(e.settings, cfg)
	require.NoError(t, e.settings.Set(e.ctx, service.SettingKeyRegistrationEnabled, "true"))
	e.aff = service.NewAffiliateService(d.aff, settingSvc, nil, nil)
	e.aff.SetDistributorChecker(d.svc)
	users := NewUserRepository(integrationEntClient, integrationDB)
	e.auth = service.NewAuthService(integrationEntClient, users, NewRedeemCodeRepository(integrationEntClient),
		NewRefreshTokenCache(integrationRedis), cfg, settingSvc, nil, nil, nil, nil, nil, e.aff, nil)
	e.sales = service.NewSalesService(NewSalesRepository(integrationEntClient), e.settings, e.aff, e.mail, nil, nil)
	e.sales.SetAsyncRunner(func(f func()) { f() })
	e.auth.SetSalesRegistrar(e.sales)
	d.svc.SetSalesOwnership(e.sales)
	e.configure(service.SalesSettings{})
	t.Cleanup(func() {
		_ = e.settings.Set(e.ctx, service.SettingKeySalesRegistration, "")
		// 清掉本用例遗留的待审单，避免影响其他用例的认领。
		_, _ = integrationDB.ExecContext(e.ctx, `UPDATE registration_reviews SET notified_at = NOW(), reminded_at = NOW()`)
	})
	return e
}

func (e *salesEnv) configure(st service.SalesSettings) {
	st.RemindMinutes = 30
	st.AdminEmails = []string{salesAdminEmail}
	_, err := e.sales.SaveSettings(e.ctx, st)
	require.NoError(e.t, err)
}

// manager 认证一个一级分销商。
func (e *salesEnv) manager() *service.User {
	u := e.user()
	_, err := e.svc.Certify(e.ctx, u.ID, u.ID, service.DistributorInput{})
	require.NoError(e.t, err)
	return u
}

func (e *salesEnv) code(u *service.User) string {
	s, err := e.distEnv.aff.EnsureUserAffiliate(e.ctx, u.ID)
	require.NoError(e.t, err)
	return s.AffCode
}

func (e *salesEnv) email() string {
	distSeq++
	return fmt.Sprintf("sales-%d-%d@example.com", time.Now().UnixNano(), distSeq)
}

func (e *salesEnv) register(inviter *service.User) *service.User {
	e.t.Helper()
	code := ""
	if inviter != nil {
		code = e.code(inviter)
	}
	_, u, err := e.auth.RegisterCustomer(e.ctx, e.email(), "password123", "", "", "", code, "wx-customer")
	require.NoError(e.t, err)
	return u
}

func (e *salesEnv) owner(userID int64) int64 {
	id, err := e.sales.CurrentOwner(e.ctx, userID)
	require.NoError(e.t, err)
	if id == nil {
		return 0
	}
	return *id
}

func (e *salesEnv) count(query string, args ...any) (n int) {
	require.NoError(e.t, integrationDB.QueryRowContext(e.ctx, query, args...).Scan(&n))
	return n
}

func (e *salesEnv) status(userID int64) (s string) {
	require.NoError(e.t, integrationDB.QueryRowContext(e.ctx, `SELECT status FROM users WHERE id = $1`, userID).Scan(&s))
	return s
}

// paidOrder 为已有用户造一笔已完成的订阅订单。
func (e *salesEnv) paidOrder(buyer *service.User, at time.Time) *dbent.PaymentOrder {
	distSeq++
	no := fmt.Sprintf("SALES-%d-%d", time.Now().UnixNano(), distSeq)
	o, err := integrationEntClient.PaymentOrder.Create().SetUserID(buyer.ID).SetUserEmail(buyer.Email).SetUserName("n").
		SetAmount(350).SetPayAmount(350).SetRechargeCode(no).SetPaymentType("stripe").SetPaymentTradeNo(no).
		SetExpiresAt(at).SetClientIP("127.0.0.1").SetSrcHost("test").SetOrderType("subscription").SetPlanID(2).
		SetStatus(service.OrderStatusCompleted).SetPaidAt(at).SetCompletedAt(at).Save(e.ctx)
	require.NoError(e.t, err)
	return o
}

func (e *salesEnv) accrue(o *dbent.PaymentOrder) int64 {
	c, err := e.svc.AccrueForOrder(e.ctx, o.ID)
	require.NoError(e.t, err)
	if c == nil {
		return 0
	}
	return c.DistributorID
}

func TestSalesMigrationBackfillIsRerunnable(t *testing.T) {
	e := newSalesEnv(t)
	m, plain := e.manager(), e.user()
	b, y := e.user(), e.user()
	_, err := e.distEnv.aff.BindInviter(e.ctx, b.ID, m.ID)
	require.NoError(t, err)
	_, err = e.distEnv.aff.BindInviter(e.ctx, y.ID, plain.ID)
	require.NoError(t, err)

	sqlText, err := migrations.FS.ReadFile("257_customer_ownership.sql")
	require.NoError(t, err)
	for i := 0; i < 2; i++ {
		_, err = integrationDB.ExecContext(e.ctx, string(sqlText))
		require.NoError(t, err)
	}
	require.Equal(t, 1, e.count(`SELECT COUNT(*) FROM customer_owners WHERE user_id = $1 AND owner_id = $2`, b.ID, m.ID))
	require.Equal(t, 1, e.count(`SELECT COUNT(*) FROM customer_owner_changes c JOIN users u ON u.id = c.user_id
		WHERE c.user_id = $1 AND c.source = 'migrate' AND c.effective_at = u.created_at`, b.ID))
	require.Equal(t, 1, e.count(`SELECT COUNT(*) FROM customer_owner_changes WHERE user_id = $1`, b.ID))
	require.Zero(t, e.count(`SELECT COUNT(*) FROM customer_owners WHERE user_id = $1`, y.ID))
}

func TestSalesRegistrationSwitches(t *testing.T) {
	e := newSalesEnv(t)
	m := e.manager()

	// 开关全关：直接开通，归属照记，不产生审核单。
	b := e.register(m)
	require.Equal(t, service.StatusActive, b.Status)
	require.Equal(t, m.ID, e.owner(b.ID))
	require.Zero(t, e.count(`SELECT COUNT(*) FROM registration_reviews WHERE user_id = $1`, b.ID))
	require.Equal(t, 1, e.count(`SELECT COUNT(*) FROM customer_owner_changes WHERE user_id = $1 AND source = 'register'`, b.ID))
	require.Zero(t, e.owner(e.register(nil).ID))
	// 老客户介绍新客户归属同一销售；二级同理；邀请人无归属则待分配。
	// 普通客户的邀请码需返利或邀请有礼开启才能绑定（沿用现有规则）。
	require.NoError(t, e.settings.Set(e.ctx, service.SettingKeyAffiliateEnabled, "true"))
	t.Cleanup(func() { _ = e.settings.Set(e.ctx, service.SettingKeyAffiliateEnabled, "false") })
	require.Equal(t, m.ID, e.owner(e.register(b).ID))
	parent, child := e.family()
	cb := e.register(child)
	require.Equal(t, child.ID, e.owner(cb.ID))
	require.Equal(t, child.ID, e.owner(e.register(cb).ID))
	// 未走注册的二级没有归属行，按邀请人回退到上级。
	require.Equal(t, parent.ID, e.owner(child.ID))
	require.Zero(t, e.owner(e.register(e.user()).ID))

	e.configure(service.SalesSettings{InviteRequired: true, ReviewEnabled: true})
	email := e.email()
	for code, want := range map[string]error{"": service.ErrInviteCodeRequired, "NOSUCHCODE99": service.ErrInviteCodeInvalid} {
		_, _, err := e.auth.RegisterCustomer(e.ctx, email, "password123", "", "", "", code, "wx")
		require.ErrorIs(t, err, want)
	}
	_, _, err := e.auth.RegisterCustomer(e.ctx, email, "password123", "", "", "", e.code(m), "  ")
	require.ErrorIs(t, err, service.ErrWechatRequired)
	require.Zero(t, e.count(`SELECT COUNT(*) FROM users WHERE email = $1`, email))

	p := e.register(m)
	require.Equal(t, service.StatusPendingReview, e.status(p.ID))
	require.Equal(t, m.ID, e.owner(p.ID))
	require.Len(t, e.mail.to(m.Email), 1)
	e.sales.DispatchNotices(e.ctx)
	require.Len(t, e.mail.to(m.Email), 1, "已认领的通知不重复发送")
	// 待审核用户可以登录。
	_, _, err = e.auth.Login(e.ctx, p.Email, "password123")
	require.NoError(t, err)

	e.configure(service.SalesSettings{ReviewEnabled: true, AutoApprove: true})
	auto := e.register(m)
	require.Equal(t, service.StatusActive, auto.Status)
	require.Equal(t, service.StatusActive, e.status(auto.ID))
	require.Equal(t, 1, e.count(`SELECT COUNT(*) FROM registration_reviews WHERE user_id = $1 AND status = 'approved' AND auto_approved`, auto.ID))
	require.Equal(t, service.StatusPendingReview, e.register(nil).Status, "没有归属仍进入待审")

	require.NoError(t, e.settings.Set(e.ctx, service.SettingKeySalesRegistration, "{broken"))
	email = e.email()
	_, _, err = e.auth.RegisterCustomer(e.ctx, email, "password123", "", "", "", e.code(m), "wx")
	require.ErrorIs(t, err, service.ErrServiceUnavailable)
	require.Zero(t, e.count(`SELECT COUNT(*) FROM users WHERE email = $1`, email))
}

func TestSalesOAuthSignupEntersReview(t *testing.T) {
	e := newSalesEnv(t)
	m := e.manager()
	e.configure(service.SalesSettings{ReviewEnabled: true, InviteRequired: true})

	email := e.email()
	_, u, err := e.auth.LoginOrRegisterVerifiedEmailOAuthWithSignupCodes(e.ctx, service.EmailOAuthIdentityInput{
		ProviderType: "github", ProviderSubject: email, Email: email, EmailVerified: true}, "", "", "")
	require.NoError(t, err)
	require.Equal(t, service.StatusPendingReview, e.status(u.ID))
	require.Equal(t, 1, e.count(`SELECT COUNT(*) FROM registration_reviews WHERE user_id = $1 AND status = 'pending'`, u.ID))
	require.Zero(t, e.owner(u.ID))
	require.NotEmpty(t, e.mail.to(salesAdminEmail), "待分配通知管理员")

	// 在外部事务内收尾：提交后才写归属与审核单。
	_, v, err := e.auth.RegisterVerifiedOAuthEmailAccount(e.ctx, e.email(), "password123", "", "oidc")
	require.NoError(t, err)
	tx, err := integrationEntClient.Tx(e.ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	require.NoError(t, e.auth.FinalizeOAuthEmailAccount(dbent.NewTxContext(e.ctx, tx), v, "", "oidc", e.code(m)))
	require.Zero(t, e.count(`SELECT COUNT(*) FROM registration_reviews WHERE user_id = $1`, v.ID))
	require.NoError(t, tx.Commit())
	require.Equal(t, 1, e.count(`SELECT COUNT(*) FROM registration_reviews WHERE user_id = $1`, v.ID))
	require.Equal(t, m.ID, e.owner(v.ID))
	require.Equal(t, service.StatusPendingReview, e.status(v.ID))
}

func TestSalesCommissionFollowsOwnerAtPaymentTime(t *testing.T) {
	e := newSalesEnv(t)
	admin := service.SalesActor{ID: e.user().ID, Admin: true}
	m1, m2 := e.manager(), e.manager()
	low, high := 1.0, 2.0
	for _, m := range []*service.User{m1, m2} {
		_, err := e.svc.Update(e.ctx, m.ID, service.DistributorInput{
			Renewal: &service.RenewalRule{Mode: service.RenewalModeFixed, LowUSD: &low, HighUSD: &high}})
		require.NoError(t, err)
	}
	c := e.register(m1)
	before := e.paidOrder(c, time.Now())
	require.NoError(t, e.sales.ChangeOwner(e.ctx, admin, c.ID, &m2.ID, "move"))
	after := e.paidOrder(c, time.Now().Add(time.Second))
	// 补算晚于改归属：旧订单仍归旧归属。
	_, err := e.svc.BackfillRecent(e.ctx, time.Now().Add(-time.Hour))
	require.NoError(t, err)
	require.Equal(t, m1.ID, e.accrue(before))
	require.Equal(t, m2.ID, e.accrue(after))

	// 没有变更记录的用户按邀请人。
	legacy := e.user()
	_, err = e.distEnv.aff.BindInviter(e.ctx, legacy.ID, m1.ID)
	require.NoError(t, err)
	require.Equal(t, m1.ID, e.accrue(e.paidOrder(legacy, time.Now().Add(time.Second))))
	// 首次改归属时补一条注册时间起的初始记录，旧订单不受影响。
	legacy2 := e.user()
	_, err = e.distEnv.aff.BindInviter(e.ctx, legacy2.ID, m1.ID)
	require.NoError(t, err)
	old := e.paidOrder(legacy2, time.Now())
	require.NoError(t, e.sales.ChangeOwner(e.ctx, admin, legacy2.ID, &m2.ID, ""))
	require.Equal(t, m1.ID, e.accrue(old))

	// 待分配期间的订单，以后指定归属也不产生佣金。
	u := e.register(nil)
	unowned := e.paidOrder(u, time.Now())
	require.NoError(t, e.sales.ChangeOwner(e.ctx, admin, u.ID, &m1.ID, ""))
	require.Zero(t, e.accrue(unowned))
}

func TestSalesReferralCouponAndOwnerCommissionCoexist(t *testing.T) {
	e := newSalesEnv(t)
	referral := service.NewReferralService(integrationEntClient, e.settings, e.distEnv.aff)
	require.NoError(t, e.settings.Set(e.ctx, service.SettingKeyReferralEnabled, "true"))
	t.Cleanup(func() { _ = e.settings.Set(e.ctx, service.SettingKeyReferralEnabled, "false") })
	e.aff.SetReferralInviterChecker(referral)
	m := e.manager()
	b := e.register(m)
	e.paidOrder(b, time.Now())
	c := e.register(b)
	o := e.paidOrder(c, time.Now().Add(time.Second))
	require.Equal(t, m.ID, e.accrue(o))
	reward, err := referral.RecordRewardForOrder(e.ctx, o.ID)
	require.NoError(t, err)
	require.NotNil(t, reward)
	require.Equal(t, b.ID, reward.InviterID)
	require.Equal(t, 1, e.count(`SELECT COUNT(*) FROM distributor_commissions WHERE order_id = $1`, o.ID))
}

func TestSalesPermissionMatrix(t *testing.T) {
	e := newSalesEnv(t)
	m1, c1 := e.family()
	m2, c2 := e.family()
	as := func(u *service.User) service.SalesActor { return service.SalesActor{ID: u.ID} }
	admin := service.SalesActor{ID: e.user().ID, Admin: true}
	own, childOwn := e.register(m1), e.register(c1)

	require.ErrorIs(t, e.sales.ChangeOwner(e.ctx, as(m2), own.ID, &m2.ID, ""), service.ErrSalesCustomerNotFound)
	require.ErrorIs(t, e.sales.ChangeOwner(e.ctx, as(c1), childOwn.ID, &c1.ID, ""), service.ErrSalesForbidden)
	require.ErrorIs(t, e.sales.ChangeOwner(e.ctx, as(own), own.ID, &m1.ID, ""), service.ErrSalesForbidden)
	require.ErrorIs(t, e.sales.ChangeOwner(e.ctx, as(m1), own.ID, &c2.ID, ""), service.ErrSalesOwnerInvalid)
	require.ErrorIs(t, e.sales.ChangeOwner(e.ctx, as(m1), own.ID, nil, ""), service.ErrSalesOwnerInvalid)
	require.ErrorIs(t, e.sales.ChangeOwner(e.ctx, as(m1), own.ID, &own.ID, ""), service.ErrSalesOwnerInvalid)
	require.ErrorIs(t, e.sales.ChangeOwner(e.ctx, admin, c1.ID, &m2.ID, ""), service.ErrSalesOwnerLocked)
	require.ErrorIs(t, e.sales.ChangeOwner(e.ctx, admin, e.adminUser().ID, &m1.ID, ""), service.ErrSalesCustomerNotFound)
	require.Equal(t, m1.ID, e.owner(own.ID))

	// 列表：二级名下脱敏且只按完整邮箱匹配；二级只见自己的。
	list, total, err := e.sales.ListCustomers(e.ctx, as(m1), service.CustomerQuery{Page: 1, PageSize: 50})
	require.NoError(t, err)
	require.Equal(t, 3, total) // own、childOwn，以及建 family 时作为客户回退归属的二级本人
	for _, item := range list {
		if item.UserID == childOwn.ID {
			require.True(t, item.EmailMasked)
			require.NotEqual(t, childOwn.Email, item.Email)
			require.Empty(t, item.Wechat)
		}
		if item.UserID == c1.ID {
			require.False(t, item.CanChangeOwner)
		}
	}
	partial := strings.Split(childOwn.Email, "@")[0]
	_, total, err = e.sales.ListCustomers(e.ctx, as(m1), service.CustomerQuery{Keyword: partial, Page: 1, PageSize: 10})
	require.NoError(t, err)
	require.Zero(t, total)
	list, total, err = e.sales.ListCustomers(e.ctx, as(m1), service.CustomerQuery{Keyword: childOwn.Email, Page: 1, PageSize: 10})
	require.NoError(t, err)
	require.Equal(t, 1, total)
	require.True(t, list[0].EmailMasked)
	list, total, err = e.sales.ListCustomers(e.ctx, as(c1), service.CustomerQuery{Page: 1, PageSize: 10})
	require.NoError(t, err)
	require.Equal(t, 1, total)
	require.Equal(t, childOwn.ID, list[0].UserID)
	require.False(t, list[0].CanChangeOwner)
	_, total, err = e.sales.ListCustomers(e.ctx, as(c1), service.CustomerQuery{OwnerID: &m1.ID, Page: 1, PageSize: 10})
	require.NoError(t, err)
	require.Zero(t, total)

	// 转给别的一级后不再可见；老上级不能再把他设为二级。
	require.NoError(t, e.sales.ChangeOwner(e.ctx, as(m1), own.ID, &m2.ID, "handover"))
	item, err := e.sales.Customer(e.ctx, as(m1), own.ID)
	require.NoError(t, err)
	require.Nil(t, item)
	low, high := 1.0, 2.0
	_, err = e.svc.CreateChild(e.ctx, m1.ID, service.DistributorChildCreate{Email: own.Email, LowAmountUSD: &low, HighAmountUSD: &high})
	require.ErrorIs(t, err, service.ErrDistributorChildNotInvitee)
	changes, err := e.sales.OwnerChanges(e.ctx, own.ID)
	require.NoError(t, err)
	require.Len(t, changes, 2)
	require.Equal(t, "manager", changes[0].Source)

	res, err := e.sales.ChangeOwnerBatch(e.ctx, admin.ID, []int64{own.ID, c1.ID}, nil, "")
	require.NoError(t, err)
	require.Equal(t, 1, res.Updated)
	require.Equal(t, "SALES_OWNER_LOCKED", res.Failed[0].Code)
	require.Zero(t, e.owner(own.ID))

	_, err = e.svc.SetStatus(e.ctx, m1.ID, service.DistributorStatusSuspended)
	require.NoError(t, err)
	require.ErrorIs(t, e.sales.ChangeOwner(e.ctx, as(m1), childOwn.ID, &m2.ID, ""), service.ErrSalesForbidden)
	_, _, err = e.sales.ListCustomers(e.ctx, as(c1), service.CustomerQuery{Page: 1, PageSize: 10})
	require.ErrorIs(t, err, service.ErrSalesForbidden)
}

func (e *salesEnv) adminUser() *service.User {
	return mustCreateUser(e.t, integrationEntClient, &service.User{Email: e.email(), Role: service.RoleAdmin})
}

func TestSalesBindInviteeAssignsOwner(t *testing.T) {
	e := newSalesEnv(t)
	m := e.manager()
	u := e.register(nil)
	require.NoError(t, e.svc.BindInvitee(e.ctx, m.ID, u.ID))
	require.Equal(t, m.ID, e.owner(u.ID))
}

func TestSalesReviewFlow(t *testing.T) {
	e := newSalesEnv(t)
	m, other := e.manager(), e.manager()
	admin := service.SalesActor{ID: e.adminUser().ID, Admin: true}
	mgr := service.SalesActor{ID: m.ID}
	e.configure(service.SalesSettings{ReviewEnabled: true, ContactWechat: "admin-wx"})

	p := e.register(m)
	_, err := e.sales.Approve(e.ctx, service.SalesActor{ID: other.ID}, p.ID, nil)
	require.ErrorIs(t, err, service.ErrSalesCustomerNotFound)
	const n = 8
	var wg sync.WaitGroup
	errs := make([]error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = e.sales.Approve(e.ctx, mgr, p.ID, nil)
		}()
	}
	wg.Wait()
	ok := 0
	for _, err := range errs {
		if err == nil {
			ok++
			continue
		}
		require.ErrorIs(t, err, service.ErrReviewAlreadyHandled)
	}
	require.Equal(t, 1, ok)
	require.Equal(t, service.StatusActive, e.status(p.ID))
	require.Len(t, e.mail.to(p.Email), 1)

	u := e.register(nil)
	_, err = e.sales.Approve(e.ctx, admin, u.ID, nil)
	require.ErrorIs(t, err, service.ErrReviewOwnerRequired)
	require.Equal(t, service.StatusPendingReview, e.status(u.ID))
	item, err := e.sales.Approve(e.ctx, admin, u.ID, &m.ID)
	require.NoError(t, err)
	require.Equal(t, "approved", item.Status)
	require.Equal(t, m.ID, *item.OwnerID)

	r := e.register(nil)
	_, err = e.sales.Resubmit(e.ctx, r.ID, "wx2", "")
	require.ErrorIs(t, err, service.ErrReviewNotRejected)
	_, err = e.sales.Reject(e.ctx, admin, r.ID, "  ")
	require.ErrorIs(t, err, service.ErrReviewReasonRequired)
	item, err = e.sales.Reject(e.ctx, admin, r.ID, "<b>缺邀请码</b>")
	require.NoError(t, err)
	require.Equal(t, "rejected", item.Status)
	require.Equal(t, service.StatusPendingReview, e.status(r.ID))
	mails := e.mail.to(r.Email)
	require.Len(t, mails, 1)
	require.NotContains(t, mails[0].body, "<b>")
	mine, err := e.sales.MyReview(e.ctx, r.ID)
	require.NoError(t, err)
	require.Equal(t, "rejected", mine.Status)
	require.Equal(t, "admin-wx", mine.Contact.Wechat)
	require.Equal(t, "客服", mine.Contact.Name)

	_, err = e.sales.Resubmit(e.ctx, r.ID, "wx2", "NOSUCHCODE99")
	require.ErrorIs(t, err, service.ErrInviteCodeInvalid)
	_, err = e.sales.SaveMyContact(e.ctx, m.ID, service.SalesContact{Wechat: "mgr-wx"})
	require.NoError(t, err)
	mine, err = e.sales.Resubmit(e.ctx, r.ID, "wx2", e.code(m))
	require.NoError(t, err)
	require.Equal(t, "pending", mine.Status)
	require.Equal(t, "wx2", mine.Wechat)
	require.Equal(t, "mgr-wx", mine.Contact.Wechat)
	require.Equal(t, m.ID, e.owner(r.ID))

	// 拒绝后仍可直接通过。
	_, err = e.sales.Reject(e.ctx, mgr, r.ID, "再看看")
	require.NoError(t, err)
	_, err = e.sales.Approve(e.ctx, mgr, r.ID, nil)
	require.NoError(t, err)
	require.Equal(t, service.StatusActive, e.status(r.ID))

	// 审核单缺失的待审用户仍可见、可处理。
	orphan := mustCreateUser(t, integrationEntClient, &service.User{Email: e.email(), Status: service.StatusPendingReview})
	rows, total, err := e.sales.ListReviews(e.ctx, admin, service.ReviewQuery{Keyword: orphan.Email, Unassigned: true, Page: 1, PageSize: 10})
	require.NoError(t, err)
	require.Equal(t, 1, total)
	require.Equal(t, "pending", rows[0].Status)
}

func TestSalesReviewMasksChildCustomersAfterApproval(t *testing.T) {
	e := newSalesEnv(t)
	m, c := e.family()
	mgr := service.SalesActor{ID: m.ID}
	e.configure(service.SalesSettings{ReviewEnabled: true, ContactWechat: "admin-wx"})
	u := e.register(c)
	list := func(status, keyword string) []service.ReviewItem {
		items, _, err := e.sales.ListReviews(e.ctx, mgr, service.ReviewQuery{Status: status, Keyword: keyword, Page: 1, PageSize: 50})
		require.NoError(t, err)
		return items
	}
	pending := list("pending", u.Email)
	require.Len(t, pending, 1)
	require.Equal(t, u.Email, pending[0].Email, "待审时负责人需要完整联系方式")
	require.Equal(t, "wx-customer", pending[0].Wechat)

	_, err := e.sales.Approve(e.ctx, mgr, u.ID, nil)
	require.NoError(t, err)
	approved := list("approved", u.Email)
	require.Len(t, approved, 1)
	require.NotEqual(t, u.Email, approved[0].Email)
	require.Empty(t, approved[0].Wechat)
	require.Empty(t, list("approved", strings.Split(u.Email, "@")[0]), "不能用部分邮箱绕过脱敏")

	// 只上传二维码、未填微信号时，客户看到的是销售的二维码。
	const qr = "data:image/png;base64,iVBORw0KGgo="
	_, err = e.sales.SaveMyContact(e.ctx, m.ID, service.SalesContact{WechatQR: qr})
	require.NoError(t, err)
	mine, err := e.sales.MyReview(e.ctx, u.ID)
	require.NoError(t, err)
	require.Empty(t, mine.Contact.Wechat)
	require.Equal(t, qr, mine.Contact.WechatQR)
}

func TestSalesNotificationClaimAndRetry(t *testing.T) {
	e := newSalesEnv(t)
	m := e.manager()
	e.configure(service.SalesSettings{ReviewEnabled: true})
	e.mail.fail = true
	p := e.register(m)
	require.Equal(t, 1, e.count(`SELECT COUNT(*) FROM registration_reviews WHERE user_id = $1 AND notified_at IS NULL`, p.ID))
	e.mail.fail = false
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			e.sales.DispatchNotices(e.ctx)
		}()
	}
	wg.Wait()
	mentions := func(addr string) (n int) {
		for _, x := range e.mail.to(addr) {
			if strings.Contains(x.body, p.Email) {
				n++
			}
		}
		return n
	}
	require.Equal(t, 1, mentions(m.Email))
	require.Zero(t, mentions(salesAdminEmail), "未超时不提醒")

	_, err := integrationDB.ExecContext(e.ctx, `UPDATE registration_reviews SET submitted_at = NOW() - INTERVAL '31 minutes' WHERE user_id = $1`, p.ID)
	require.NoError(t, err)
	e.sales.DispatchNotices(e.ctx)
	e.sales.DispatchNotices(e.ctx)
	require.Equal(t, 1, mentions(salesAdminEmail), "超时提醒每单一次")

	// 超过 24 小时不再重试。
	_, err = integrationDB.ExecContext(e.ctx, `UPDATE registration_reviews SET notified_at = NULL, submitted_at = NOW() - INTERVAL '25 hours' WHERE user_id = $1`, p.ID)
	require.NoError(t, err)
	e.sales.DispatchNotices(e.ctx)
	require.Equal(t, 1, mentions(m.Email))
}
