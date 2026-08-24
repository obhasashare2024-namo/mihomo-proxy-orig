package api

import (
	"net/http"
	"strings"

	"mihomo-proxy/internal/service"
)

type adminLoginRequest struct {
	Key string `json:"key"`
}

func NewAdminAuthMiddleware(next http.Handler, auth *service.AdminAuthService) http.Handler {
	if auth == nil || !auth.Enabled() {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimSpace(r.URL.Path)
		if path == "/healthz" ||
			path == "/api/v1/admin/auth/status" ||
			path == "/api/v1/admin/auth/login" ||
			path == "/api/v1/admin/auth/logout" ||
			path == "/admin" ||
			path == "/admin/" ||
			strings.HasPrefix(path, "/admin/assets/") {
			next.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(path, "/api/v1/admin/") && !auth.IsAuthenticated(r) {
			writeErr(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (h *ControlHandler) authStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":       h.auth.Enabled(),
		"authenticated": h.auth.IsAuthenticated(r),
	})
}

func (h *ControlHandler) authLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if !h.auth.Enabled() {
		writeJSON(w, http.StatusOK, map[string]any{
			"enabled":       false,
			"authenticated": true,
		})
		return
	}

	var req adminLoginRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if !h.auth.ValidateKey(req.Key) {
		writeErr(w, http.StatusUnauthorized, "admin key invalid")
		return
	}
	h.auth.SetSessionCookie(w)
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":       true,
		"authenticated": true,
	})
}

func (h *ControlHandler) authLogout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	h.auth.ClearSessionCookie(w)
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":       h.auth.Enabled(),
		"authenticated": false,
	})
}
