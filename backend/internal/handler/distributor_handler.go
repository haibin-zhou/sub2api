package handler

import (
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// DistributorHandler 分销商端接口：概览、本人佣金与账单（被邀请人邮箱脱敏），以及一级管理自己的二级。
type DistributorHandler struct {
	svc *service.DistributorService
}

func NewDistributorHandler(svc *service.DistributorService) *DistributorHandler {
	return &DistributorHandler{svc: svc}
}

func currentUserID(c *gin.Context) (int64, bool) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok || subject.UserID <= 0 {
		response.Unauthorized(c, "User not authenticated")
		return 0, false
	}
	return subject.UserID, true
}

// requireDistributor 返回当前分销商用户 ID；非分销商写 403 DISTRIBUTOR_FORBIDDEN。
func (h *DistributorHandler) requireDistributor(c *gin.Context) (int64, bool) {
	uid, ok := currentUserID(c)
	if !ok {
		return 0, false
	}
	is, err := h.svc.IsDistributor(c.Request.Context(), uid)
	if err != nil {
		response.ErrorFrom(c, err)
		return 0, false
	}
	if !is {
		response.ErrorFrom(c, service.ErrDistributorForbidden)
		return 0, false
	}
	return uid, true
}

// Overview GET /api/v1/distributor/overview（非分销商返回 {is_distributor:false}）
func (h *DistributorHandler) Overview(c *gin.Context) {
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

// ListCommissions GET /api/v1/distributor/commissions?status=&page=&page_size=
func (h *DistributorHandler) ListCommissions(c *gin.Context) {
	uid, ok := h.requireDistributor(c)
	if !ok {
		return
	}
	page, pageSize := response.ParsePagination(c)
	items, total, err := h.svc.ListCommissions(c.Request.Context(), service.CommissionFilter{
		DistributorID: &uid, Status: strings.TrimSpace(c.Query("status")), ForDistributor: true}, page, pageSize)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Paginated(c, items, int64(total), page, pageSize)
}

// ListStatements GET /api/v1/distributor/statements?status=&period=&page=&page_size=
func (h *DistributorHandler) ListStatements(c *gin.Context) {
	uid, ok := h.requireDistributor(c)
	if !ok {
		return
	}
	page, pageSize := response.ParsePagination(c)
	items, total, err := h.svc.ListStatements(c.Request.Context(), service.StatementFilter{
		DistributorID: &uid, Status: strings.TrimSpace(c.Query("status")), Period: strings.TrimSpace(c.Query("period")),
		ForDistributor: true}, page, pageSize)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Paginated(c, items, int64(total), page, pageSize)
}

// GetStatement GET /api/v1/distributor/statements/:id（非本人账单返回 404）
func (h *DistributorHandler) GetStatement(c *gin.Context) {
	uid, ok := h.requireDistributor(c)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid id")
		return
	}
	v, err := h.svc.GetStatement(c.Request.Context(), id, &uid)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, v)
}

// ListChildren GET /api/v1/distributor/children?page=&page_size=（仅一级分销商）
func (h *DistributorHandler) ListChildren(c *gin.Context) {
	uid, ok := currentUserID(c)
	if !ok {
		return
	}
	page, pageSize := response.ParsePagination(c)
	items, total, err := h.svc.ListChildren(c.Request.Context(), uid, page, pageSize)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Paginated(c, items, int64(total), page, pageSize)
}

// CreateChild POST /api/v1/distributor/children
func (h *DistributorHandler) CreateChild(c *gin.Context) {
	uid, ok := currentUserID(c)
	if !ok {
		return
	}
	var req service.DistributorChildCreate
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	v, err := h.svc.CreateChild(c.Request.Context(), uid, req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, v)
}

// UpdateChild PUT /api/v1/distributor/children/:id（缺省字段不变；他人的二级返回 404）
func (h *DistributorHandler) UpdateChild(c *gin.Context) {
	uid, ok := currentUserID(c)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid id")
		return
	}
	var req service.DistributorChildPatch
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	v, err := h.svc.UpdateChild(c.Request.Context(), uid, id, req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, v)
}
