package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/moorctl/moorctl/internal/access"
	"github.com/moorctl/moorctl/internal/auth"
	"github.com/moorctl/moorctl/internal/store"
)

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeOK(w, map[string]any{
		"status":  "ok",
		"service": "moorctl",
		"version": Version,
	})
}

// loginLimiter is a small in-memory per-IP failure limiter for the login
// endpoint. It slows down credential stuffing without external dependencies.
type loginLimiter struct {
	mu       sync.Mutex
	max      int
	window   time.Duration
	attempts map[string]*loginAttempt
}

type loginAttempt struct {
	count   int
	resetAt time.Time
}

func newLoginLimiter(max int, window time.Duration) *loginLimiter {
	return &loginLimiter{max: max, window: window, attempts: map[string]*loginAttempt{}}
}

func (l *loginLimiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	entry, ok := l.attempts[key]
	if !ok {
		return true
	}
	if time.Now().After(entry.resetAt) {
		delete(l.attempts, key)
		return true
	}
	return entry.count < l.max
}

func (l *loginLimiter) fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.attempts) > 10000 {
		now := time.Now()
		for k, v := range l.attempts {
			if now.After(v.resetAt) {
				delete(l.attempts, k)
			}
		}
	}
	entry, ok := l.attempts[key]
	if !ok || time.Now().After(entry.resetAt) {
		l.attempts[key] = &loginAttempt{count: 1, resetAt: time.Now().Add(l.window)}
		return
	}
	entry.count++
}

func (l *loginLimiter) reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.attempts, key)
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if !s.loginLimiter.allow(ip) {
		w.Header().Set("Retry-After", "300")
		writeErr(w, http.StatusTooManyRequests, "too many failed login attempts; try again later")
		return
	}
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid request body")
		return
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	if email == "" || req.Password == "" {
		writeErr(w, http.StatusBadRequest, "email and password are required")
		return
	}
	user, err := s.st.GetUserByEmail(r.Context(), email)
	if err != nil || !user.IsActive || !auth.CheckPassword(user.PasswordHash, req.Password) {
		s.loginLimiter.fail(ip)
		// Deliberately identical response for unknown email, inactive account
		// and wrong password so accounts cannot be enumerated.
		writeErr(w, http.StatusUnauthorized, "invalid email or password")
		return
	}
	userID, err := uuid.Parse(user.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "account record is invalid")
		return
	}
	token, expiresAt, err := s.tokens.Generate(userID, user.Email)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "unable to issue session")
		return
	}
	s.loginLimiter.reset(ip)
	writeOK(w, map[string]any{
		"token":      token,
		"expires_at": expiresAt,
		"user":       userView(user, effectiveFor(user)),
	})
}

type userViewPayload struct {
	ID                 string   `json:"id"`
	Email              string   `json:"email"`
	FirstName          string   `json:"first_name"`
	LastName           string   `json:"last_name"`
	IsActive           bool     `json:"is_active"`
	IsSuperAdmin       bool     `json:"is_super_admin"`
	ConsolePermissions []string `json:"console_permissions"`
}

func userView(user *store.AdminUser, eff access.Effective) userViewPayload {
	return userViewPayload{
		ID: user.ID, Email: user.Email, FirstName: user.FirstName, LastName: user.LastName,
		IsActive: user.IsActive, IsSuperAdmin: user.IsSuperAdmin,
		ConsolePermissions: append([]string{}, eff.Permissions...),
	}
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	actx := authFrom(r.Context())
	if actx == nil {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	writeOK(w, map[string]any{"user": userView(actx.user, actx.eff)})
}

// handleLogout is a no-op for stateless JWTs; the client discards its token.
// It exists so clients have a stable endpoint to call on sign-out.
func (s *Server) handleLogout(w http.ResponseWriter, _ *http.Request) {
	writeOK(w, map[string]any{"ok": true})
}
