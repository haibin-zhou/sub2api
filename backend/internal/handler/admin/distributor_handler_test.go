package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type distSettingRepoStub struct {
	service.SettingRepository
	values map[string]string
}

func (s *distSettingRepoStub) GetMultiple(_ context.Context, keys []string) (map[string]string, error) {
	out := map[string]string{}
	for _, k := range keys {
		if v, ok := s.values[k]; ok {
			out[k] = v
		}
	}
	return out, nil
}

func (s *distSettingRepoStub) SetMultiple(_ context.Context, values map[string]string) error {
	for k, v := range values {
		s.values[k] = v
	}
	return nil
}

type distEnvelope struct {
	Code   int             `json:"code"`
	Reason string          `json:"reason"`
	Data   json.RawMessage `json:"data"`
}

func distSettingsRouter(repo *distSettingRepoStub) *gin.Engine {
	gin.SetMode(gin.TestMode)
	h := NewDistributorHandler(service.NewDistributorService(nil, repo, nil, nil, nil))
	r := gin.New()
	r.GET("/settings", h.GetSettings)
	r.PUT("/settings", h.UpdateSettings)
	return r
}

func doDistJSON(t *testing.T, r *gin.Engine, method, path, body string) (*httptest.ResponseRecorder, distEnvelope) {
	t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	var env distEnvelope
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &env), rec.Body.String())
	return rec, env
}

func TestDistributorSettingsDTORoundTrip(t *testing.T) {
	repo := &distSettingRepoStub{values: map[string]string{
		service.SettingKeyDistributorHolidays: `["2026-10-02","2026-10-01"]`,
	}}
	r := distSettingsRouter(repo)

	rec, env := doDistJSON(t, r, http.MethodGet, "/settings", "")
	require.Equal(t, http.StatusOK, rec.Code)
	var got map[string]any
	require.NoError(t, json.Unmarshal(env.Data, &got))
	require.Equal(t, []any{"2026-10-01", "2026-10-02"}, got["holidays"], "日期升序")
	require.Equal(t, []any{}, got["extra_workdays"])
	require.Equal(t, map[string]any{}, got["plan_tiers"])
	require.Equal(t, false, got["enabled"])
	require.Equal(t, 5.0, got["default_low_usd"])
	require.Equal(t, 30.0, got["eligible_days"])

	rec, env = doDistJSON(t, r, http.MethodPut, "/settings",
		`{"enabled":true,"plan_tiers":{"3":"high","1":"low"},"extra_workdays":["2026-09-28"],"default_high_usd":12}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NoError(t, json.Unmarshal(env.Data, &got))
	require.Equal(t, true, got["enabled"])
	require.Equal(t, map[string]any{"1": "low", "3": "high"}, got["plan_tiers"])
	require.Equal(t, []any{"2026-10-01", "2026-10-02"}, got["holidays"], "未提交的字段保留原值")
	require.Equal(t, []any{"2026-09-28"}, got["extra_workdays"])
	require.Equal(t, 12.0, got["default_high_usd"])
	require.Equal(t, 5.0, got["default_low_usd"])

	_, env = doDistJSON(t, r, http.MethodGet, "/settings", "")
	var again map[string]any
	require.NoError(t, json.Unmarshal(env.Data, &again))
	require.Equal(t, got, again, "保存后可原样读回")
}

func TestDistributorSettingsRejectsInvalid(t *testing.T) {
	repo := &distSettingRepoStub{values: map[string]string{}}
	r := distSettingsRouter(repo)
	for _, body := range []string{
		`{"plan_tiers":{"abc":"low"}}`,
		`{"plan_tiers":{"1":"mid"}}`,
		`{"holidays":["2026/10/01"]}`,
		`{"eligible_days":-1}`,
		`{"eligible_days":0}`,
	} {
		rec, env := doDistJSON(t, r, http.MethodPut, "/settings", body)
		require.Equal(t, http.StatusBadRequest, rec.Code, body)
		require.Equal(t, "DISTRIBUTOR_SETTINGS_INVALID", env.Reason, body)
	}
	require.Empty(t, repo.values, "非法请求不得写入")
}

func TestDistributorVoidRequiresReason(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := NewDistributorHandler(service.NewDistributorService(nil, nil, nil, nil, nil))
	r := gin.New()
	r.POST("/commissions/:id/void", h.VoidCommission)
	rec, _ := doDistJSON(t, r, http.MethodPost, "/commissions/1/void", `{"reason":"  "}`)
	require.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestDistributorStatusEndpointRejectsBadInput(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := NewDistributorHandler(service.NewDistributorService(nil, &distSettingRepoStub{}, nil, nil, nil))
	r := gin.New()
	r.PUT("/distributors/:id/status", h.SetDistributorStatus)
	for _, c := range [][2]string{{"/distributors/x/status", `{"status":"active"}`}, {"/distributors/1/status", `{`},
		{"/distributors/1/status", `{}`}, {"/distributors/1/status", `{"status":"deleted"}`}} {
		rec, _ := doDistJSON(t, r, http.MethodPut, c[0], c[1])
		require.Equal(t, http.StatusBadRequest, rec.Code, c)
	}
}

func TestDistributorSettingsRenewal(t *testing.T) {
	repo := &distSettingRepoStub{values: map[string]string{}}
	r := distSettingsRouter(repo)
	get := func(method, body string) map[string]any {
		rec, env := doDistJSON(t, r, method, "/settings", body)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var got map[string]any
		require.NoError(t, json.Unmarshal(env.Data, &got))
		return got
	}
	got := get(http.MethodGet, "")
	require.Equal(t, map[string]any{"mode": "none", "low_usd": nil, "high_usd": nil, "percent": nil}, got["renewal"])
	require.Equal(t, 7.82, got["hkd_per_usd"])

	want := map[string]any{"mode": "percent", "low_usd": nil, "high_usd": nil, "percent": 10.0}
	got = get(http.MethodPut, `{"renewal":{"mode":"percent","percent":10,"low_usd":3},"hkd_per_usd":1}`)
	require.Equal(t, want, got["renewal"])
	require.Equal(t, 7.82, got["hkd_per_usd"], "只读")
	require.NotEmpty(t, repo.values[service.SettingKeyDistributorRenewalSince])
	require.Equal(t, want, get(http.MethodPut, `{"eligible_days":15}`)["renewal"], "缺省不变")

	for _, body := range []string{`{"renewal":{"mode":"x"}}`, `{"renewal":{"mode":"fixed","low_usd":1}}`,
		`{"renewal":{"mode":"percent","percent":100.5}}`} {
		rec, env := doDistJSON(t, r, http.MethodPut, "/settings", body)
		require.Equal(t, http.StatusBadRequest, rec.Code, body)
		require.Equal(t, "DISTRIBUTOR_RENEWAL_INVALID", env.Reason, body)
	}
}
