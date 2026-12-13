//go:build unit

package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestCreateOrderRequest_BindsCouponIDs(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/", bytes.NewBufferString(
		`{"payment_type":"stripe","order_type":"subscription","plan_id":3,"coupon_ids":[11,12]}`))
	c.Request.Header.Set("Content-Type", "application/json")
	var req CreateOrderRequest
	require.NoError(t, c.ShouldBindJSON(&req))
	require.Equal(t, []int64{11, 12}, req.CouponIDs)
}

func TestApplyWeChatPaymentResumeClaims_CarriesCouponIDs(t *testing.T) {
	req := CreateOrderRequest{PaymentType: payment.TypeWxpay}
	require.NoError(t, applyWeChatPaymentResumeClaims(&req, &service.WeChatPaymentResumeClaims{
		OpenID: "openid-1", PaymentType: payment.TypeWxpay, OrderType: payment.OrderTypeSubscription,
		PlanID: 3, CouponIDs: []int64{11, 12},
	}))
	require.Equal(t, []int64{11, 12}, req.CouponIDs)

	// 令牌里没有券：保留请求体自带的（无券则仍为空）
	req = CreateOrderRequest{PaymentType: payment.TypeWxpay}
	require.NoError(t, applyWeChatPaymentResumeClaims(&req, &service.WeChatPaymentResumeClaims{OpenID: "openid-1"}))
	require.Empty(t, req.CouponIDs)
}

func TestParseWeChatPaymentCouponIDs(t *testing.T) {
	require.Equal(t, []int64{11, 12}, parseWeChatPaymentCouponIDs("11,12"))
	require.Equal(t, []int64{11, 12}, parseWeChatPaymentCouponIDs(" 11 , x, -3, 12 ,"))
	require.Nil(t, parseWeChatPaymentCouponIDs(""))
	require.Len(t, parseWeChatPaymentCouponIDs("1,2,3,4,5,6,7,8,9,10,11,12"), 10, "上限 10 个，防止 cookie 膨胀")
}

func TestWeChatPaymentOAuthStart_StoresCouponIDsInContext(t *testing.T) {
	handler, client := newWeChatOAuthTestHandlerWithSettings(t, false, wechatOAuthTestSettings("mp", "wx-mp-app", "wx-mp-secret", "/auth/wechat/callback"))
	defer client.Close()

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodGet,
		"/api/v1/auth/oauth/wechat/payment/start?payment_type=wxpay&order_type=subscription&plan_id=3&coupon_ids=11%2C12&scope=snsapi_base", nil)
	c.Request.Host = "api.example.com"
	handler.WeChatPaymentOAuthStart(c)

	ck := findCookie(recorder.Result().Cookies(), wechatPaymentOAuthContextName)
	require.NotNil(t, ck, "status=%d body=%s", recorder.Code, recorder.Body.String())
	ctx, err := decodeWeChatPaymentOAuthContext(decodeCookieValueForTest(t, ck.Value))
	require.NoError(t, err)
	require.Equal(t, []int64{11, 12}, ctx.CouponIDs)
}

func TestWeChatPaymentOAuthCallback_CarriesCouponIDsIntoResumeToken(t *testing.T) {
	originalAccessTokenURL := wechatOAuthAccessTokenURL
	t.Cleanup(func() { wechatOAuthAccessTokenURL = originalAccessTokenURL })
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"wechat-access","openid":"openid-123","scope":"snsapi_base"}`))
	}))
	defer upstream.Close()
	wechatOAuthAccessTokenURL = upstream.URL + "/sns/oauth2/access_token"

	handler, client := newWeChatOAuthTestHandlerWithSettings(t, false, wechatOAuthTestSettings("mp", "wx-mp-app", "wx-mp-secret", "/auth/wechat/callback"))
	defer client.Close()
	handler.cfg.Totp.EncryptionKey = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	handler.cfg.Totp.EncryptionKeyConfigured = true

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/oauth/wechat/payment/callback?code=wechat-code&state=state-123", nil)
	req.Host = "api.example.com"
	req.AddCookie(encodedCookie(wechatPaymentOAuthStateName, "state-123"))
	req.AddCookie(encodedCookie(wechatPaymentOAuthRedirect, "/purchase"))
	req.AddCookie(encodedCookie(wechatPaymentOAuthContextName, `{"payment_type":"wxpay","order_type":"subscription","plan_id":3,"coupon_ids":[11,12]}`))
	req.AddCookie(encodedCookie(wechatPaymentOAuthScope, "snsapi_base"))
	c.Request = req
	handler.WeChatPaymentOAuthCallback(c)

	require.Equal(t, http.StatusFound, recorder.Code)
	parsed, err := url.Parse(recorder.Header().Get("Location"))
	require.NoError(t, err)
	fragment, err := url.ParseQuery(parsed.Fragment)
	require.NoError(t, err)
	claims, err := handler.wechatPaymentResumeService().ParseWeChatPaymentResumeToken(fragment.Get("wechat_resume_token"))
	require.NoError(t, err)
	require.Equal(t, []int64{11, 12}, claims.CouponIDs)
}

func TestOrderResponses_IncludeDiscountAmount(t *testing.T) {
	now := time.Now()
	order := &dbent.PaymentOrder{ID: 1, Amount: 350, PayAmount: 310.9, DiscountAmount: 39.1, ExpiresAt: now, CreatedAt: now}

	body, err := json.Marshal(sanitizePaymentOrderForResponse(order))
	require.NoError(t, err)
	require.Contains(t, string(body), `"discount_amount":39.1`)

	body, err = json.Marshal(buildPublicOrderResult(order))
	require.NoError(t, err)
	require.Contains(t, string(body), `"discount_amount":39.1`)

	order.DiscountAmount = 0
	body, err = json.Marshal(sanitizePaymentOrderForResponse(order))
	require.NoError(t, err)
	require.Contains(t, string(body), `"discount_amount":0`)
}
