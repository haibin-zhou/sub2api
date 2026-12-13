package handler

import (
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// ReferralHandler 用户端「邀请有礼」只读接口：概览、被邀请人（脱敏）、我的减免券、下单可选券。
type ReferralHandler struct {
	svc *service.ReferralService
}

func NewReferralHandler(svc *service.ReferralService) *ReferralHandler {
	return &ReferralHandler{svc: svc}
}

// Overview GET /api/v1/referral/overview（登录用户恒 200，无资格时 eligible=false 并给出原因）
func (h *ReferralHandler) Overview(c *gin.Context) {
	uid, ok := currentUserID(c)
	if !ok {
		return
	}
	ov, err := h.svc.Overview(c.Request.Context(), uid)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, ov)
}

// ListInvitees GET /api/v1/referral/invitees?page=&page_size=（无邀请资格 403 REFERRAL_FORBIDDEN）
func (h *ReferralHandler) ListInvitees(c *gin.Context) {
	uid, ok := currentUserID(c)
	if !ok {
		return
	}
	page, pageSize := response.ParsePagination(c)
	items, total, err := h.svc.ListInvitees(c.Request.Context(), uid, page, pageSize)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Paginated(c, items, int64(total), page, pageSize)
}

// ListCoupons GET /api/v1/referral/coupons?status=&page=&page_size=（仅本人）
func (h *ReferralHandler) ListCoupons(c *gin.Context) {
	uid, ok := currentUserID(c)
	if !ok {
		return
	}
	page, pageSize := response.ParsePagination(c)
	items, total, err := h.svc.ListUserCoupons(c.Request.Context(), uid, strings.TrimSpace(c.Query("status")), page, pageSize)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Paginated(c, items, int64(total), page, pageSize)
}

// ListAvailableCoupons GET /api/v1/referral/coupons/available（下单可选券，按到期时间升序）
func (h *ReferralHandler) ListAvailableCoupons(c *gin.Context) {
	uid, ok := currentUserID(c)
	if !ok {
		return
	}
	v, err := h.svc.ListAvailableCoupons(c.Request.Context(), uid)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, v)
}
