package admin

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// DistributorHandler 渠道分销管理端接口：分销商认证、佣金、月度账单、设置与手动结算。
type DistributorHandler struct {
	svc *service.DistributorService
}

func NewDistributorHandler(svc *service.DistributorService) *DistributorHandler {
	return &DistributorHandler{svc: svc}
}

func parsePathID(c *gin.Context, name string) (int64, bool) {
	id, err := strconv.ParseInt(c.Param(name), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid "+name)
		return 0, false
	}
	return id, true
}

func currentAdminID(c *gin.Context) (int64, bool) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok || subject.UserID <= 0 {
		response.Unauthorized(c, "Unauthorized")
		return 0, false
	}
	return subject.UserID, true
}

func optionalInt64Query(c *gin.Context, name string) (*int64, bool) {
	raw := strings.TrimSpace(c.Query(name))
	if raw == "" {
		return nil, true
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || v <= 0 {
		response.BadRequest(c, "Invalid "+name)
		return nil, false
	}
	return &v, true
}

// ListDistributors GET /api/v1/admin/distribution/distributors?page=&page_size=&search=
func (h *DistributorHandler) ListDistributors(c *gin.Context) {
	page, pageSize := response.ParsePagination(c)
	items, total, err := h.svc.ListDistributors(c.Request.Context(), page, pageSize, c.Query("search"))
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Paginated(c, items, int64(total), page, pageSize)
}

type CertifyDistributorRequest struct {
	UserID int64 `json:"user_id"`
	service.DistributorInput
}

// CertifyDistributor POST /api/v1/admin/distribution/distributors
func (h *DistributorHandler) CertifyDistributor(c *gin.Context) {
	adminID, ok := currentAdminID(c)
	if !ok {
		return
	}
	var req CertifyDistributorRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	if req.UserID <= 0 {
		response.BadRequest(c, "user_id is required")
		return
	}
	if _, err := h.svc.Certify(c.Request.Context(), req.UserID, adminID, req.DistributorInput); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	h.respondDistributor(c, req.UserID)
}

// UpdateDistributor PUT /api/v1/admin/distribution/distributors/:id（全量更新，金额传 null 恢复默认）
func (h *DistributorHandler) UpdateDistributor(c *gin.Context) {
	id, ok := parsePathID(c, "id")
	if !ok {
		return
	}
	var req service.DistributorInput
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	if _, err := h.svc.Update(c.Request.Context(), id, req); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	h.respondDistributor(c, id)
}

type SetDistributorStatusRequest struct {
	Status string `json:"status"`
}

// SetDistributorStatus PUT /api/v1/admin/distribution/distributors/:id/status（启用开关，只改状态）
func (h *DistributorHandler) SetDistributorStatus(c *gin.Context) {
	id, ok := parsePathID(c, "id")
	if !ok {
		return
	}
	var req SetDistributorStatusRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	if _, err := h.svc.SetStatus(c.Request.Context(), id, req.Status); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	h.respondDistributor(c, id)
}

func (h *DistributorHandler) respondDistributor(c *gin.Context, id int64) {
	v, err := h.svc.GetDistributor(c.Request.Context(), id)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, v)
}

type BindInviteeRequest struct {
	InviteeUserID int64 `json:"invitee_user_id"`
}

// BindInvitee POST /api/v1/admin/distribution/distributors/:id/bind-invitee
func (h *DistributorHandler) BindInvitee(c *gin.Context) {
	id, ok := parsePathID(c, "id")
	if !ok {
		return
	}
	var req BindInviteeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	if err := h.svc.BindInvitee(c.Request.Context(), id, req.InviteeUserID); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"distributor_id": id, "invitee_user_id": req.InviteeUserID})
}

// ListCommissions GET /api/v1/admin/distribution/commissions?distributor_id=&status=&page=&page_size=
func (h *DistributorHandler) ListCommissions(c *gin.Context) {
	distID, ok := optionalInt64Query(c, "distributor_id")
	if !ok {
		return
	}
	page, pageSize := response.ParsePagination(c)
	items, total, err := h.svc.ListCommissions(c.Request.Context(),
		service.CommissionFilter{DistributorID: distID, Status: strings.TrimSpace(c.Query("status"))}, page, pageSize)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Paginated(c, items, int64(total), page, pageSize)
}

type VoidCommissionRequest struct {
	Reason string `json:"reason"`
}

// VoidCommission POST /api/v1/admin/distribution/commissions/:id/void
func (h *DistributorHandler) VoidCommission(c *gin.Context) {
	id, ok := parsePathID(c, "id")
	if !ok {
		return
	}
	var req VoidCommissionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		response.BadRequest(c, "reason is required")
		return
	}
	if err := h.svc.VoidCommission(c.Request.Context(), id, reason); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"id": id, "status": service.CommissionStatusVoid})
}

func statementFilterFromQuery(c *gin.Context) (service.StatementFilter, bool) {
	distID, ok := optionalInt64Query(c, "distributor_id")
	if !ok {
		return service.StatementFilter{}, false
	}
	return service.StatementFilter{DistributorID: distID, Status: strings.TrimSpace(c.Query("status")),
		Period: strings.TrimSpace(c.Query("period"))}, true
}

// ListStatements GET /api/v1/admin/distribution/statements?distributor_id=&status=&period=&page=&page_size=
func (h *DistributorHandler) ListStatements(c *gin.Context) {
	f, ok := statementFilterFromQuery(c)
	if !ok {
		return
	}
	page, pageSize := response.ParsePagination(c)
	items, total, err := h.svc.ListStatements(c.Request.Context(), f, page, pageSize)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Paginated(c, items, int64(total), page, pageSize)
}

// GetStatement GET /api/v1/admin/distribution/statements/:id
func (h *DistributorHandler) GetStatement(c *gin.Context) {
	id, ok := parsePathID(c, "id")
	if !ok {
		return
	}
	h.respondStatement(c, id)
}

func (h *DistributorHandler) respondStatement(c *gin.Context, id int64) {
	v, err := h.svc.GetStatement(c.Request.Context(), id, nil)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, v)
}

type AddAdjustmentRequest struct {
	AmountUSD float64 `json:"amount_usd"`
	Reason    string  `json:"reason"`
}

// AddAdjustment POST /api/v1/admin/distribution/statements/:id/adjustments
func (h *DistributorHandler) AddAdjustment(c *gin.Context) {
	adminID, ok := currentAdminID(c)
	if !ok {
		return
	}
	id, ok := parsePathID(c, "id")
	if !ok {
		return
	}
	var req AddAdjustmentRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	if _, err := h.svc.AddAdjustment(c.Request.Context(), id, adminID, req.AmountUSD, strings.TrimSpace(req.Reason)); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	h.respondStatement(c, id)
}

// ConfirmStatement POST /api/v1/admin/distribution/statements/:id/confirm
func (h *DistributorHandler) ConfirmStatement(c *gin.Context) {
	adminID, ok := currentAdminID(c)
	if !ok {
		return
	}
	id, ok := parsePathID(c, "id")
	if !ok {
		return
	}
	if _, err := h.svc.ConfirmStatement(c.Request.Context(), id, adminID); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	h.respondStatement(c, id)
}

type ConfirmBatchRequest struct {
	IDs []int64 `json:"ids"`
}

type ConfirmBatchItem struct {
	ID       int64   `json:"id"`
	Success  bool    `json:"success"`
	TotalUSD float64 `json:"total_usd,omitempty"`
	Reason   string  `json:"reason,omitempty"`
	Message  string  `json:"message,omitempty"`
}

const maxConfirmBatch = 200

// ConfirmBatch POST /api/v1/admin/distribution/statements/confirm-batch：逐个确认，单个失败不影响其余。
func (h *DistributorHandler) ConfirmBatch(c *gin.Context) {
	adminID, ok := currentAdminID(c)
	if !ok {
		return
	}
	var req ConfirmBatchRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	if len(req.IDs) == 0 || len(req.IDs) > maxConfirmBatch {
		response.BadRequest(c, fmt.Sprintf("ids must contain 1-%d items", maxConfirmBatch))
		return
	}
	results := make([]ConfirmBatchItem, 0, len(req.IDs))
	succeeded := 0
	seen := map[int64]bool{}
	for _, id := range req.IDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		st, err := h.svc.ConfirmStatement(c.Request.Context(), id, adminID)
		if err != nil {
			results = append(results, ConfirmBatchItem{ID: id, Reason: infraerrors.Reason(err), Message: infraerrors.Message(err)})
			continue
		}
		succeeded++
		results = append(results, ConfirmBatchItem{ID: id, Success: true, TotalUSD: st.TotalUsd})
	}
	response.Success(c, gin.H{"results": results, "succeeded": succeeded, "failed": len(results) - succeeded})
}

var statementStatusLabels = map[string]string{
	service.StatementStatusUnpaid: "未入账",
	service.StatementStatusPaid:   "已入账",
}

// csvSafe 防止 CSV 公式注入（仅用于文本字段）。
func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// ExportStatements GET /api/v1/admin/distribution/statements/export?period=&status=&distributor_id=
func (h *DistributorHandler) ExportStatements(c *gin.Context) {
	f, ok := statementFilterFromQuery(c)
	if !ok {
		return
	}
	items, _, err := h.svc.ListStatements(c.Request.Context(), f, 1, 0)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	var buf bytes.Buffer
	buf.WriteString("\xEF\xBB\xBF") // UTF-8 BOM，Excel 正确识别中文
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"账单号", "分销商邮箱", "期别", "笔数", "佣金(USD)", "调整(USD)", "合计(USD)", "状态", "入账时间"})
	cst := time.FixedZone("UTC+8", 8*3600)
	for _, st := range items {
		paidAt := ""
		if st.PaidAt != nil {
			paidAt = st.PaidAt.In(cst).Format("2006-01-02 15:04:05")
		}
		status := statementStatusLabels[st.Status]
		if status == "" {
			status = st.Status
		}
		_ = w.Write([]string{strconv.FormatInt(st.ID, 10), csvSafe(st.DistributorEmail), st.Period,
			strconv.Itoa(st.CommissionCount), fmt.Sprintf("%.2f", st.CommissionUSD), fmt.Sprintf("%.2f", st.AdjustmentUSD),
			fmt.Sprintf("%.2f", st.TotalUSD), status, paidAt})
	}
	w.Flush()
	if err := w.Error(); err != nil {
		response.InternalError(c, "Failed to export statements: "+err.Error())
		return
	}
	name := "distributor_statements"
	if f.Period != "" {
		name += "_" + strings.Map(func(r rune) rune {
			if (r >= '0' && r <= '9') || r == '-' {
				return r
			}
			return -1
		}, f.Period)
	}
	c.Header("Content-Disposition", "attachment; filename="+name+".csv")
	c.Data(http.StatusOK, "text/csv; charset=utf-8", buf.Bytes())
}

// DistributorSettingsDTO 是设置接口的请求/响应形状：日期集合以升序数组表示，plan_tiers 以字符串 plan_id 为键。
// 作为请求体时所有字段可选，缺省字段保留当前值。
type DistributorSettingsDTO struct {
	Enabled        *bool              `json:"enabled"`
	DefaultLowUSD  *float64           `json:"default_low_usd"`
	DefaultHighUSD *float64           `json:"default_high_usd"`
	EligibleDays   *int               `json:"eligible_days"`
	PlanTiers      *map[string]string `json:"plan_tiers"`
	Holidays       *[]string          `json:"holidays"`
	ExtraWorkdays  *[]string          `json:"extra_workdays"`
	// Renewal 续订返佣默认规则。
	Renewal *service.RenewalRule `json:"renewal"`
	// HKDPerUSD 只读：续订按比例时的 HKD 汇率，PUT 忽略。
	HKDPerUSD *float64 `json:"hkd_per_usd,omitempty"`
}

func distributorSettingsToDTO(st service.DistributorSettings) DistributorSettingsDTO {
	tiers := make(map[string]string, len(st.PlanTiers))
	for id, t := range st.PlanTiers {
		tiers[strconv.FormatInt(id, 10)] = t
	}
	holidays, extra := service.SortedDays(st.Holidays), service.SortedDays(st.ExtraWorkdays)
	return DistributorSettingsDTO{Enabled: &st.Enabled, DefaultLowUSD: &st.DefaultLowUSD, DefaultHighUSD: &st.DefaultHighUSD,
		EligibleDays: &st.EligibleDays, PlanTiers: &tiers, Holidays: &holidays, ExtraWorkdays: &extra,
		Renewal: &st.Renewal, HKDPerUSD: &st.HKDPerUSD}
}

// applyTo 把请求中出现的字段覆盖到 st 上。
func (d DistributorSettingsDTO) applyTo(st *service.DistributorSettings) error {
	if d.Enabled != nil {
		st.Enabled = *d.Enabled
	}
	if d.DefaultLowUSD != nil {
		st.DefaultLowUSD = *d.DefaultLowUSD
	}
	if d.DefaultHighUSD != nil {
		st.DefaultHighUSD = *d.DefaultHighUSD
	}
	if d.EligibleDays != nil {
		st.EligibleDays = *d.EligibleDays
	}
	if d.PlanTiers != nil {
		tiers := make(map[int64]string, len(*d.PlanTiers))
		for k, t := range *d.PlanTiers {
			id, err := strconv.ParseInt(strings.TrimSpace(k), 10, 64)
			if err != nil || id <= 0 {
				return fmt.Errorf("invalid plan id %q", k)
			}
			tiers[id] = t
		}
		st.PlanTiers = tiers
	}
	if d.Renewal != nil {
		st.Renewal = *d.Renewal
	}
	toSet := func(days []string) map[string]bool {
		m := make(map[string]bool, len(days))
		for _, d := range days {
			m[strings.TrimSpace(d)] = true
		}
		return m
	}
	if d.Holidays != nil {
		st.Holidays = toSet(*d.Holidays)
	}
	if d.ExtraWorkdays != nil {
		st.ExtraWorkdays = toSet(*d.ExtraWorkdays)
	}
	return nil
}

// GetSettings GET /api/v1/admin/distribution/settings
func (h *DistributorHandler) GetSettings(c *gin.Context) {
	st, err := h.svc.GetSettings(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, distributorSettingsToDTO(st))
}

// UpdateSettings PUT /api/v1/admin/distribution/settings（部分更新，返回保存后的完整设置）
func (h *DistributorHandler) UpdateSettings(c *gin.Context) {
	var req DistributorSettingsDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	st, err := h.svc.GetSettings(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	if err := req.applyTo(&st); err != nil {
		response.ErrorFrom(c, infraerrors.BadRequest("DISTRIBUTOR_SETTINGS_INVALID", err.Error()))
		return
	}
	if err := h.svc.SaveSettings(c.Request.Context(), st); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	h.GetSettings(c)
}

type RunSettlementRequest struct {
	SettleDate string `json:"settle_date"`
}

// RunSettlementResponse 部分分销商结算失败时仍返回已完成部分，并以 error 字段说明失败原因。
type RunSettlementResponse struct {
	*service.SettlementResult
	PartialFailure bool   `json:"partial_failure"`
	Error          string `json:"error,omitempty"`
}

// RunSettlement POST /api/v1/admin/distribution/settlement/run，body 可选 {settle_date:"YYYY-MM-DD"}（≤ 今天，默认今天，UTC+8）
func (h *DistributorHandler) RunSettlement(c *gin.Context) {
	var req RunSettlementRequest
	if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) { // 允许空 body
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	day, err := h.svc.ParseSettleDate(req.SettleDate)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	res, err := h.svc.RunSettlement(c.Request.Context(), day)
	if res == nil {
		if err == nil {
			err = infraerrors.InternalServer("DISTRIBUTOR_SETTLEMENT_FAILED", "settlement failed")
		}
		response.ErrorFrom(c, err)
		return
	}
	out := RunSettlementResponse{SettlementResult: res}
	if err != nil {
		out.PartialFailure = true
		out.Error = err.Error()
	}
	response.Success(c, out)
}
