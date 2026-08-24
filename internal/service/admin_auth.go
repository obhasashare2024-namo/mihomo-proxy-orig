package service

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"strings"
)

const AdminSessionCookieName = "admin_session"

type AdminAuthService struct {
	key         string
	sessionHash string
}

func NewAdminAuthService(key string) *AdminAuthService {
	key = strings.TrimSpace(key)
	return &AdminAuthService{
		key:         key,
		sessionHash: hashAdminSession(key),
	}
}

func (s *AdminAuthService) Enabled() bool {
	return s != nil && strings.TrimSpace(s.key) != ""
}

func (s *AdminAuthService) ValidateKey(key string) bool {
	if !s.Enabled() {
		return true
	}
	return subtle.ConstantTimeCompare([]byte(strings.TrimSpace(key)), []byte(s.key)) == 1
}

func (s *AdminAuthService) IsAuthenticated(r *http.Request) bool {
	if !s.Enabled() {
		return true
	}
	cookie, err := r.Cookie(AdminSessionCookieName)
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(strings.TrimSpace(cookie.Value)), []byte(s.sessionHash)) == 1
}

func (s *AdminAuthService) SetSessionCookie(w http.ResponseWriter) {
	if !s.Enabled() {
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     AdminSessionCookieName,
		Value:    s.sessionHash,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

func (s *AdminAuthService) ClearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     AdminSessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

func hashAdminSession(key string) string {
	if strings.TrimSpace(key) == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(strings.TrimSpace(key)))
	return hex.EncodeToString(sum[:])
}
