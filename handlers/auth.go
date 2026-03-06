package handlers

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/sessions"
	"github.com/rs/zerolog"
	"golang.org/x/crypto/bcrypt"
)

type loginAttempt struct {
	Count    int
	LastFail time.Time
}

type AuthHandler struct {
	db       *sql.DB
	store    *sessions.CookieStore
	log      zerolog.Logger
	mu       sync.Mutex
	attempts map[string]*loginAttempt
}

func NewAuthHandler(db *sql.DB, sessionSecret string, log zerolog.Logger) *AuthHandler {
	store := sessions.NewCookieStore([]byte(sessionSecret))
	store.Options = &sessions.Options{
		Path:     "/",
		MaxAge:   43200,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	}
	return &AuthHandler{
		db:       db,
		store:    store,
		log:      log,
		attempts: make(map[string]*loginAttempt),
	}
}

func clientIP(r *http.Request) string {
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return ip
}

func (h *AuthHandler) rateLimitDelay(count int) time.Duration {
	switch {
	case count >= 20:
		return 60 * time.Second
	case count >= 15:
		return 30 * time.Second
	case count >= 10:
		return 5 * time.Second
	case count >= 5:
		return 1 * time.Second
	default:
		return 0
	}
}

func (h *AuthHandler) checkRateLimit(ip string) (bool, time.Duration) {
	h.mu.Lock()
	defer h.mu.Unlock()

	now := time.Now()
	for k, v := range h.attempts {
		if now.Sub(v.LastFail) > 15*time.Minute {
			delete(h.attempts, k)
		}
	}

	if len(h.attempts) > 10000 {
		return true, 60 * time.Second
	}

	a, ok := h.attempts[ip]
	if !ok {
		return false, 0
	}

	delay := h.rateLimitDelay(a.Count)
	if delay == 0 {
		return false, 0
	}

	elapsed := now.Sub(a.LastFail)
	if elapsed < delay {
		return true, delay - elapsed
	}
	return false, 0
}

func (h *AuthHandler) recordFailure(ip string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	a, ok := h.attempts[ip]
	if !ok {
		a = &loginAttempt{}
		h.attempts[ip] = a
	}
	a.Count++
	a.LastFail = time.Now()
}

func (h *AuthHandler) resetAttempts(ip string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.attempts, ip)
}

func generateCSRFToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func (h *AuthHandler) passwordExists() bool {
	var hash string
	err := h.db.QueryRow("SELECT value FROM site_content WHERE key = 'admin_password_hash'").Scan(&hash)
	return err == nil && hash != ""
}

func (h *AuthHandler) SetupPassword(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)

	limited, retryAfter := h.checkRateLimit(ip)
	if limited {
		h.log.Warn().Str("ip", ip).Dur("retry_after", retryAfter).Msg("setup rate limited")
		w.Header().Set("Retry-After", fmt.Sprintf("%d", int(retryAfter.Seconds())+1))
		jsonError(w, "too many attempts, try again later", http.StatusTooManyRequests)
		return
	}

	if h.passwordExists() {
		h.recordFailure(ip)
		jsonError(w, "password already configured", http.StatusForbidden)
		return
	}

	var req struct {
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, "invalid request", http.StatusBadRequest)
		return
	}

	if req.Password == "" || len(req.Password) > 128 {
		jsonError(w, "password must be between 1 and 128 characters", http.StatusBadRequest)
		return
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		jsonError(w, "internal error", http.StatusInternalServerError)
		return
	}

	_, err = h.db.Exec(
		"INSERT OR REPLACE INTO site_content (key, value) VALUES ('admin_password_hash', ?)",
		string(hash),
	)
	if err != nil {
		jsonError(w, "internal error", http.StatusInternalServerError)
		return
	}

	h.log.Info().Str("ip", ip).Msg("initial password configured")
	jsonResponse(w, map[string]bool{"ok": true})
}

func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)

	limited, retryAfter := h.checkRateLimit(ip)
	if limited {
		h.log.Warn().Str("ip", ip).Dur("retry_after", retryAfter).Msg("login rate limited")
		w.Header().Set("Retry-After", fmt.Sprintf("%d", int(retryAfter.Seconds())+1))
		jsonError(w, "too many attempts, try again later", http.StatusTooManyRequests)
		return
	}

	var req struct {
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, "invalid request", http.StatusBadRequest)
		return
	}

	if len(req.Password) > 128 {
		jsonError(w, "authentication failed", http.StatusUnauthorized)
		return
	}

	var hash string
	err := h.db.QueryRow("SELECT value FROM site_content WHERE key = 'admin_password_hash'").Scan(&hash)
	if err != nil {
		h.recordFailure(ip)
		h.log.Warn().Str("ip", ip).Msg("login failed")
		jsonError(w, "authentication failed", http.StatusUnauthorized)
		return
	}

	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(req.Password)) != nil {
		h.recordFailure(ip)
		h.log.Warn().Str("ip", ip).Msg("login failed")
		jsonError(w, "authentication failed", http.StatusUnauthorized)
		return
	}

	csrfToken, err := generateCSRFToken()
	if err != nil {
		jsonError(w, "internal error", http.StatusInternalServerError)
		return
	}

	session, _ := h.store.Get(r, "artportfolio")
	session.Values["authenticated"] = true
	session.Values["csrf_token"] = csrfToken
	if err := session.Save(r, w); err != nil {
		jsonError(w, "internal error", http.StatusInternalServerError)
		return
	}

	h.resetAttempts(ip)
	h.log.Info().Str("ip", ip).Msg("login success")

	jsonResponse(w, map[string]interface{}{
		"ok":         true,
		"csrf_token": csrfToken,
	})
}

func (h *AuthHandler) Logout(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)

	session, _ := h.store.Get(r, "artportfolio")
	session.Values["authenticated"] = false
	session.Values["csrf_token"] = ""
	session.Options.MaxAge = -1
	if err := session.Save(r, w); err != nil {
		jsonError(w, "internal error", http.StatusInternalServerError)
		return
	}

	h.log.Info().Str("ip", ip).Msg("logout")
	jsonResponse(w, map[string]bool{"ok": true})
}

func (h *AuthHandler) CheckSession(w http.ResponseWriter, r *http.Request) {
	if !h.passwordExists() {
		jsonResponse(w, map[string]interface{}{
			"authenticated": false,
			"needs_setup":   true,
		})
		return
	}

	session, _ := h.store.Get(r, "artportfolio")
	auth, ok := session.Values["authenticated"].(bool)

	if ok && auth {
		csrfToken, _ := session.Values["csrf_token"].(string)
		jsonResponse(w, map[string]interface{}{
			"authenticated": true,
			"csrf_token":    csrfToken,
		})
	} else {
		jsonResponse(w, map[string]interface{}{
			"authenticated": false,
		})
	}
}

func (h *AuthHandler) ChangePassword(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)

	var req struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonError(w, "invalid request", http.StatusBadRequest)
		return
	}

	if len(req.CurrentPassword) > 128 || len(req.NewPassword) > 128 {
		jsonError(w, "password must be at most 128 characters", http.StatusBadRequest)
		return
	}

	if req.NewPassword == "" {
		jsonError(w, "new password cannot be empty", http.StatusBadRequest)
		return
	}

	var hash string
	err := h.db.QueryRow("SELECT value FROM site_content WHERE key = 'admin_password_hash'").Scan(&hash)
	if err != nil {
		jsonError(w, "internal error", http.StatusInternalServerError)
		return
	}

	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(req.CurrentPassword)) != nil {
		jsonError(w, "authentication failed", http.StatusUnauthorized)
		return
	}

	newHash, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		jsonError(w, "internal error", http.StatusInternalServerError)
		return
	}

	_, err = h.db.Exec("UPDATE site_content SET value = ? WHERE key = 'admin_password_hash'", string(newHash))
	if err != nil {
		jsonError(w, "internal error", http.StatusInternalServerError)
		return
	}

	h.log.Info().Str("ip", ip).Msg("password changed")
	jsonResponse(w, map[string]bool{"ok": true})
}

func (h *AuthHandler) RequireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		session, _ := h.store.Get(r, "artportfolio")
		auth, ok := session.Values["authenticated"].(bool)
		if !ok || !auth {
			jsonError(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (h *AuthHandler) RequireCSRF(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		session, _ := h.store.Get(r, "artportfolio")
		csrfToken, _ := session.Values["csrf_token"].(string)
		headerToken := r.Header.Get("X-CSRF-Token")

		if csrfToken == "" || headerToken != csrfToken {
			jsonError(w, "invalid CSRF token", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}
