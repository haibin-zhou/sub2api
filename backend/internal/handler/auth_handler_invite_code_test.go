//go:build unit

package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func postValidateInvite(t *testing.T, h *AuthHandler, body string) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/validate-invite-code", h.ValidateInviteCode)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/validate-invite-code", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	return w
}

func TestValidateInviteCode_Handler(t *testing.T) {
	h := &AuthHandler{}
	w := postValidateInvite(t, h, `{"code":"ABC12345"}`)
	require.Equal(t, http.StatusOK, w.Code)
	require.Contains(t, w.Body.String(), `"valid":false`)

	w = postValidateInvite(t, h, `{}`)
	require.Equal(t, http.StatusBadRequest, w.Code)
}
