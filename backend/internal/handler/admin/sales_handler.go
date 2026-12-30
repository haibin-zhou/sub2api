package admin

import (
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// SalesHandler 超级管理员的注册审核、客户归属与注册设置接口。
type SalesHandler struct {
	svc *service.SalesService
}

func NewSalesHandler(svc *service.SalesService) *SalesHandler {
	return &SalesHandler{svc: svc}
}

func salesAdmin(c *gin.Context) (service.SalesActor, bool) {
	id, ok := currentAdminID(c)
	return service.SalesActor{ID: id, Admin: true}, ok
}

func salesRespond(c *gin.Context, v any, err error) {
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, v)
}

// ListReviews GET /api/v1/admin/sales/reviews
func (h *SalesHandler) ListReviews(c *gin.Context) {
	actor, ok := salesAdmin(c)
	if !ok {
		return
	}
	page, pageSize := response.ParsePagination(c)
	items, total, err := h.svc.ListReviews(c.Request.Context(), actor, service.ReviewQuery{
		Status: strings.TrimSpace(c.Query("status")), Keyword: c.Query("keyword"),
		Unassigned: c.Query("unassigned") == "true", Page: page, PageSize: pageSize})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Paginated(c, items, int64(total), page, pageSize)
}

// PendingCount GET /api/v1/admin/sales/reviews/pending-count
func (h *SalesHandler) PendingCount(c *gin.Context) {
	actor, ok := salesAdmin(c)
	if !ok {
		return
	}
	n, err := h.svc.PendingCount(c.Request.Context(), actor)
	salesRespond(c, gin.H{"count": n}, err)
}

// Approve POST /api/v1/admin/sales/reviews/:user_id/approve
func (h *SalesHandler) Approve(c *gin.Context) {
	actor, ok := salesAdmin(c)
	if !ok {
		return
	}
	id, ok := parsePathID(c, "user_id")
	if !ok {
		return
	}
	var req struct {
		OwnerID *int64 `json:"owner_id"`
	}
	if c.Request.ContentLength != 0 {
		if err := c.ShouldBindJSON(&req); err != nil {
			response.BadRequest(c, "Invalid request: "+err.Error())
			return
		}
	}
	v, err := h.svc.Approve(c.Request.Context(), actor, id, req.OwnerID)
	salesRespond(c, v, err)
}

// Reject POST /api/v1/admin/sales/reviews/:user_id/reject
func (h *SalesHandler) Reject(c *gin.Context) {
	actor, ok := salesAdmin(c)
	if !ok {
		return
	}
	id, ok := parsePathID(c, "user_id")
	if !ok {
		return
	}
	var req struct {
		Reason string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	v, err := h.svc.Reject(c.Request.Context(), actor, id, req.Reason)
	salesRespond(c, v, err)
}

// Owners GET /api/v1/admin/sales/owners
func (h *SalesHandler) Owners(c *gin.Context) {
	v, err := h.svc.Owners(c.Request.Context())
	salesRespond(c, v, err)
}

// ListCustomers GET /api/v1/admin/sales/customers
func (h *SalesHandler) ListCustomers(c *gin.Context) {
	actor, ok := salesAdmin(c)
	if !ok {
		return
	}
	ownerID, ok := optionalInt64Query(c, "owner_id")
	if !ok {
		return
	}
	page, pageSize := response.ParsePagination(c)
	items, total, err := h.svc.ListCustomers(c.Request.Context(), actor, service.CustomerQuery{OwnerID: ownerID,
		Unassigned: c.Query("unassigned") == "true", Keyword: c.Query("keyword"), Page: page, PageSize: pageSize})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Paginated(c, items, int64(total), page, pageSize)
}

// OwnerMap POST /api/v1/admin/sales/customers/owner-map
func (h *SalesHandler) OwnerMap(c *gin.Context) {
	var req struct {
		UserIDs []int64 `json:"user_ids"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	m, err := h.svc.OwnerMap(c.Request.Context(), req.UserIDs)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	out := make(map[string]service.OwnerRef, len(m))
	for id, v := range m {
		out[strconv.FormatInt(id, 10)] = v
	}
	response.Success(c, out)
}

// ChangeOwners PUT /api/v1/admin/sales/customers/owner
func (h *SalesHandler) ChangeOwners(c *gin.Context) {
	actor, ok := salesAdmin(c)
	if !ok {
		return
	}
	var req struct {
		UserIDs []int64 `json:"user_ids"`
		OwnerID *int64  `json:"owner_id"`
		Reason  string  `json:"reason"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	v, err := h.svc.ChangeOwnerBatch(c.Request.Context(), actor.ID, req.UserIDs, req.OwnerID, req.Reason)
	salesRespond(c, v, err)
}

// OwnerChanges GET /api/v1/admin/sales/customers/:user_id/changes
func (h *SalesHandler) OwnerChanges(c *gin.Context) {
	id, ok := parsePathID(c, "user_id")
	if !ok {
		return
	}
	v, err := h.svc.OwnerChanges(c.Request.Context(), id)
	salesRespond(c, v, err)
}

// GetSettings GET /api/v1/admin/sales/settings
func (h *SalesHandler) GetSettings(c *gin.Context) {
	v, err := h.svc.Settings(c.Request.Context())
	salesRespond(c, v, err)
}

// UpdateSettings PUT /api/v1/admin/sales/settings
func (h *SalesHandler) UpdateSettings(c *gin.Context) {
	var req service.SalesSettings
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	v, err := h.svc.SaveSettings(c.Request.Context(), req)
	salesRespond(c, v, err)
}
