package admin

import (
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// SeatPoolHandler 闲置账号池（到期提醒页「席位池」区块）。
type SeatPoolHandler struct {
	svc *service.SeatPoolService
}

func NewSeatPoolHandler(svc *service.SeatPoolService) *SeatPoolHandler {
	return &SeatPoolHandler{svc: svc}
}

// Overview 席位池概况。
// GET /api/v1/admin/subscriptions/ops/seat-pool
func (h *SeatPoolHandler) Overview(c *gin.Context) {
	out, err := h.svc.Overview(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	out.CanChangeMode = !callerIsOperator(c)
	response.Success(c, out)
}

type seatPoolModeRequest struct {
	Mode string `json:"mode" binding:"required"`
}

// SetMode 修改开关；运营管理员由 operatorDeniedRoutes 拦截，这里再校验一次。
// PUT /api/v1/admin/subscriptions/ops/seat-pool/mode
func (h *SeatPoolHandler) SetMode(c *gin.Context) {
	if callerIsOperator(c) {
		response.Forbidden(c, "operator cannot change seat pool mode")
		return
	}
	var req seatPoolModeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	if err := h.svc.SetMode(c.Request.Context(), req.Mode); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"mode": req.Mode})
}

type seatPoolProvisionRequest struct {
	Enabled *bool `json:"enabled" binding:"required"`
}

// SetProvision 修改新客户自动开通开关；仅完整管理员。
// PUT /api/v1/admin/subscriptions/ops/seat-pool/provision
func (h *SeatPoolHandler) SetProvision(c *gin.Context) {
	if callerIsOperator(c) {
		response.Forbidden(c, "operator cannot change seat provisioning")
		return
	}
	var req seatPoolProvisionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	if err := h.svc.SetProvisionEnabled(c.Request.Context(), *req.Enabled); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"enabled": *req.Enabled})
}

type seatPoolMoveRequest struct {
	Tier string `json:"tier" binding:"required"`
}

// MoveAccount 把未分组账号移入空闲池。
// POST /api/v1/admin/subscriptions/ops/seat-pool/accounts/:id
func (h *SeatPoolHandler) MoveAccount(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid account ID")
		return
	}
	var req seatPoolMoveRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	groupID, err := h.svc.MoveToPool(c.Request.Context(), id, req.Tier)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"account_id": id, "group_id": groupID})
}
