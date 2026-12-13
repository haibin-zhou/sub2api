package handler

import (
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// SubscriptionQuoteRequest 订阅报价请求。
type SubscriptionQuoteRequest struct {
	PlanID      int64   `json:"plan_id" binding:"required"`
	PaymentType string  `json:"payment_type" binding:"required"`
	CouponIDs   []int64 `json:"coupon_ids"`
	OpenID      string  `json:"openid"`
}

// QuoteSubscription POST /api/v1/payment/subscription-quote
// 与下单同一计价路径（含选实例、最终币种、券抵扣与手续费），不建单、不预占券。
func (h *PaymentHandler) QuoteSubscription(c *gin.Context) {
	subject, ok := requireAuth(c)
	if !ok {
		return
	}
	var req SubscriptionQuoteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	q, err := h.paymentService.QuoteSubscription(c.Request.Context(), service.SubscriptionQuoteRequest{
		UserID:          subject.UserID,
		PlanID:          req.PlanID,
		PaymentType:     strings.TrimSpace(req.PaymentType),
		CouponIDs:       req.CouponIDs,
		OpenID:          strings.TrimSpace(req.OpenID),
		IsWeChatBrowser: isWeChatBrowser(c),
	})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, q)
}
