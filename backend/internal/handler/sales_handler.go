package handler

import (
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// SalesHandler 注册选项、客户审核状态与销售经理端接口。
type SalesHandler struct {
	svc *service.SalesService
}

func NewSalesHandler(svc *service.SalesService) *SalesHandler {
	return &SalesHandler{svc: svc}
}

func salesActor(c *gin.Context) (service.SalesActor, bool) {
	uid, ok := currentUserID(c)
	return service.SalesActor{ID: uid}, ok
}

func salesUserID(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("user_id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid user_id")
		return 0, false
	}
	return id, true
}

func salesRespond(c *gin.Context, v any, err error) {
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, v)
}

// RegistrationOptions GET /api/v1/auth/registration-options
func (h *SalesHandler) RegistrationOptions(c *gin.Context) {
	st, err := h.svc.Settings(c.Request.Context())
	salesRespond(c, gin.H{"invite_required": st.InviteRequired, "review_enabled": st.ReviewEnabled}, err)
}

// MyReview GET /api/v1/user/registration-review
func (h *SalesHandler) MyReview(c *gin.Context) {
	uid, ok := currentUserID(c)
	if !ok {
		return
	}
	v, err := h.svc.MyReview(c.Request.Context(), uid)
	salesRespond(c, v, err)
}

// Resubmit POST /api/v1/user/registration-review/resubmit
func (h *SalesHandler) Resubmit(c *gin.Context) {
	uid, ok := currentUserID(c)
	if !ok {
		return
	}
	var req struct {
		Wechat     string `json:"wechat"`
		InviteCode string `json:"invite_code"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	v, err := h.svc.Resubmit(c.Request.Context(), uid, req.Wechat, req.InviteCode)
	salesRespond(c, v, err)
}

// ListReviews GET /api/v1/distributor/reviews
func (h *SalesHandler) ListReviews(c *gin.Context) {
	actor, ok := salesActor(c)
	if !ok {
		return
	}
	page, pageSize := response.ParsePagination(c)
	items, total, err := h.svc.ListReviews(c.Request.Context(), actor, service.ReviewQuery{
		Status: strings.TrimSpace(c.Query("status")), Keyword: c.Query("keyword"), Page: page, PageSize: pageSize})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Paginated(c, items, int64(total), page, pageSize)
}

// PendingCount GET /api/v1/distributor/reviews/pending-count
func (h *SalesHandler) PendingCount(c *gin.Context) {
	actor, ok := salesActor(c)
	if !ok {
		return
	}
	n, err := h.svc.PendingCount(c.Request.Context(), actor)
	salesRespond(c, gin.H{"count": n}, err)
}

// Approve POST /api/v1/distributor/reviews/:user_id/approve
func (h *SalesHandler) Approve(c *gin.Context) {
	actor, ok := salesActor(c)
	if !ok {
		return
	}
	id, ok := salesUserID(c)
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

// Reject POST /api/v1/distributor/reviews/:user_id/reject
func (h *SalesHandler) Reject(c *gin.Context) {
	actor, ok := salesActor(c)
	if !ok {
		return
	}
	id, ok := salesUserID(c)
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

// ListCustomers GET /api/v1/distributor/customers
func (h *SalesHandler) ListCustomers(c *gin.Context) {
	actor, ok := salesActor(c)
	if !ok {
		return
	}
	var ownerID *int64
	if raw := c.Query("owner_id"); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			response.BadRequest(c, "Invalid owner_id")
			return
		}
		ownerID = &id
	}
	page, pageSize := response.ParsePagination(c)
	items, total, err := h.svc.ListCustomers(c.Request.Context(), actor, service.CustomerQuery{
		OwnerID: ownerID, Keyword: c.Query("keyword"), Page: page, PageSize: pageSize})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Paginated(c, items, int64(total), page, pageSize)
}

// ChangeOwner PUT /api/v1/distributor/customers/:user_id/owner（转出团队后返回 null）
func (h *SalesHandler) ChangeOwner(c *gin.Context) {
	actor, ok := salesActor(c)
	if !ok {
		return
	}
	id, ok := salesUserID(c)
	if !ok {
		return
	}
	var req struct {
		OwnerID *int64 `json:"owner_id"`
		Reason  string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	if err := h.svc.ChangeOwner(c.Request.Context(), actor, id, req.OwnerID, req.Reason); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	v, err := h.svc.Customer(c.Request.Context(), actor, id)
	salesRespond(c, v, err)
}

// OwnerOptions GET /api/v1/distributor/owner-options
func (h *SalesHandler) OwnerOptions(c *gin.Context) {
	uid, ok := currentUserID(c)
	if !ok {
		return
	}
	v, err := h.svc.OwnerOptions(c.Request.Context(), uid)
	salesRespond(c, v, err)
}

// GetContact GET /api/v1/distributor/contact
func (h *SalesHandler) GetContact(c *gin.Context) {
	uid, ok := currentUserID(c)
	if !ok {
		return
	}
	v, err := h.svc.MyContact(c.Request.Context(), uid)
	salesRespond(c, v, err)
}

// SaveContact PUT /api/v1/distributor/contact
func (h *SalesHandler) SaveContact(c *gin.Context) {
	uid, ok := currentUserID(c)
	if !ok {
		return
	}
	var req service.SalesContact
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	v, err := h.svc.SaveMyContact(c.Request.Context(), uid, req)
	salesRespond(c, v, err)
}
