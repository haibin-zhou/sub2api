package admin

import (
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// ReferralHandler 邀请裂变管理端接口（仅超级管理员）：奖励明细、减免券、设置。
type ReferralHandler struct {
	svc *service.ReferralService
}

func NewReferralHandler(svc *service.ReferralService) *ReferralHandler {
	return &ReferralHandler{svc: svc}
}

// ListRewards GET /api/v1/admin/referral/rewards?inviter_email=&status=&page=&page_size=
func (h *ReferralHandler) ListRewards(c *gin.Context) {
	page, pageSize := response.ParsePagination(c)
	items, total, err := h.svc.AdminListRewards(c.Request.Context(), service.ReferralRewardFilter{
		InviterEmail: c.Query("inviter_email"), Status: c.Query("status")}, page, pageSize)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Paginated(c, items, int64(total), page, pageSize)
}

// ListCoupons GET /api/v1/admin/referral/coupons?user_email=&status=&page=&page_size=
func (h *ReferralHandler) ListCoupons(c *gin.Context) {
	page, pageSize := response.ParsePagination(c)
	items, total, err := h.svc.AdminListCoupons(c.Request.Context(), service.SubscriptionCouponFilter{
		UserEmail: c.Query("user_email"), Status: c.Query("status")}, page, pageSize)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Paginated(c, items, int64(total), page, pageSize)
}

type ReferralVoidRequest struct {
	Reason string `json:"reason"`
}

// bindVoid 解析路径 id 与必填的作废原因。
func bindVoid(c *gin.Context) (int64, string, bool) {
	id, ok := parsePathID(c, "id")
	if !ok {
		return 0, "", false
	}
	var req ReferralVoidRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return 0, "", false
	}
	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		response.BadRequest(c, "reason is required")
		return 0, "", false
	}
	return id, reason, true
}

// VoidReward POST /api/v1/admin/referral/rewards/:id/void {reason}（仅 pending 可作废）
func (h *ReferralHandler) VoidReward(c *gin.Context) {
	id, reason, ok := bindVoid(c)
	if !ok {
		return
	}
	if err := h.svc.VoidReward(c.Request.Context(), id, reason); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"id": id, "status": service.ReferralRewardStatusVoid})
}

// VoidCoupon POST /api/v1/admin/referral/coupons/:id/void {reason}（仅 available 可作废）
func (h *ReferralHandler) VoidCoupon(c *gin.Context) {
	id, reason, ok := bindVoid(c)
	if !ok {
		return
	}
	if err := h.svc.VoidCoupon(c.Request.Context(), id, reason); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"id": id, "status": service.SubscriptionCouponStatusVoid})
}

// ReferralSettingsRequest 设置部分更新：字段均可选，缺省保留当前值；enabled_since 只读，不接受写入。
type ReferralSettingsRequest struct {
	Enabled            *bool    `json:"enabled"`
	CouponFaceUSD      *float64 `json:"coupon_face_usd"`
	CouponValidDays    *int     `json:"coupon_valid_days"`
	EligibleDays       *int     `json:"eligible_days"`
	MaxCouponsPerOrder *int     `json:"max_coupons_per_order"`
	HKDPerUSD          *float64 `json:"hkd_per_usd"`
}

func (r ReferralSettingsRequest) applyTo(st *service.ReferralSettings) {
	if r.Enabled != nil {
		st.Enabled = *r.Enabled
	}
	if r.CouponFaceUSD != nil {
		st.CouponFaceUSD = *r.CouponFaceUSD
	}
	if r.CouponValidDays != nil {
		st.CouponValidDays = *r.CouponValidDays
	}
	if r.EligibleDays != nil {
		st.EligibleDays = *r.EligibleDays
	}
	if r.MaxCouponsPerOrder != nil {
		st.MaxCouponsPerOrder = *r.MaxCouponsPerOrder
	}
	if r.HKDPerUSD != nil {
		st.HKDPerUSD = *r.HKDPerUSD
	}
}

// ReferralSettingsResponse 设置响应；enabled_since 为总开关最近一次开启时间（只读，未记录为 null）。
type ReferralSettingsResponse struct {
	service.ReferralSettings
	EnabledSince *time.Time `json:"enabled_since"`
}

func referralSettingsResponse(st service.ReferralSettings) ReferralSettingsResponse {
	out := ReferralSettingsResponse{ReferralSettings: st}
	if !st.EnabledSince.IsZero() {
		t := st.EnabledSince.UTC()
		out.EnabledSince = &t
	}
	return out
}

// GetSettings GET /api/v1/admin/referral/settings
func (h *ReferralHandler) GetSettings(c *gin.Context) {
	st, err := h.svc.GetSettings(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, referralSettingsResponse(st))
}

// UpdateSettings PUT /api/v1/admin/referral/settings（部分更新，返回保存后的完整设置）
func (h *ReferralHandler) UpdateSettings(c *gin.Context) {
	var req ReferralSettingsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	st, err := h.svc.GetSettings(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	req.applyTo(&st)
	if err := h.svc.SaveSettings(c.Request.Context(), st); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	h.GetSettings(c)
}
