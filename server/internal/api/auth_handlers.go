package api

import (
	"encoding/json"
	"errors"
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

type userViewPayload struct {
	ID                 string   `json:"id"`
	Email              string   `json:"email"`
	FirstName          string   `json:"first_name"`
	LastName           string   `json:"last_name"`
	IsActive           bool     `json:"is_active"`
	IsSuperAdmin       bool     `json:"is_super_admin"`
	ConsolePermissions []string `json:"console_permissions"`
}

type orgViewPayload struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Slug string `json:"slug"`
}

type orgMembershipPayload struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Slug         string `json:"slug"`
	IsSuperAdmin bool   `json:"is_super_admin"`
	IsActive     bool   `json:"is_active"`
}

func userView(user *store.AdminUser, eff access.Effective) userViewPayload {
	return userViewPayload{
		ID: user.ID, Email: user.Email, FirstName: user.FirstName, LastName: user.LastName,
		IsActive: user.IsActive, IsSuperAdmin: user.IsSuperAdmin,
		ConsolePermissions: append([]string{}, eff.Permissions...),
	}
}

func orgMembershipViews(orgs []store.OrgMembership) []orgMembershipPayload {
	out := make([]orgMembershipPayload, 0, len(orgs))
	for _, m := range orgs {
		out = append(out, orgMembershipPayload{ID: m.Org.ID, Name: m.Org.Name, Slug: m.Org.Slug, IsSuperAdmin: m.IsSuperAdmin, IsActive: m.IsActive})
	}
	return out
}

func sessionPayload(token string, expiresAt time.Time, user *store.AdminUser, eff access.Effective, membership *store.OrgMembership, orgs []store.OrgMembership) map[string]any {
	return map[string]any{
		"token":      token,
		"expires_at": expiresAt,
		"user":       userView(user, eff),
		"org":        orgViewPayload{ID: membership.Org.ID, Name: membership.Org.Name, Slug: membership.Org.Slug},
		"orgs":       orgMembershipViews(orgs),
	}
}

// handleLogin authenticates a global account and issues a session for one of
// its organizations (the requested org_id, or the first active membership).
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
		OrgID    string `json:"org_id"`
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
	orgs, err := s.st.ListOrgsForUser(r.Context(), userID)
	if err != nil {
		writeCPError(w, err)
		return
	}
	var membership *store.OrgMembership
	requestedOrg := strings.TrimSpace(req.OrgID)
	for i := range orgs {
		m := &orgs[i]
		if !m.IsActive {
			continue
		}
		if requestedOrg != "" && m.Org.ID != requestedOrg {
			continue
		}
		membership = m
		break
	}
	if membership == nil {
		if requestedOrg != "" {
			writeErr(w, http.StatusForbidden, "you are not an active member of that organization")
			return
		}
		s.loginLimiter.fail(ip)
		writeErr(w, http.StatusUnauthorized, "account has no active organization membership")
		return
	}
	orgID, err := uuid.Parse(membership.Org.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "organization record is invalid")
		return
	}
	account, err := s.st.GetUserForOrg(r.Context(), orgID, userID)
	if err != nil || !account.IsActive {
		writeErr(w, http.StatusUnauthorized, "account is inactive")
		return
	}
	token, expiresAt, err := s.tokens.Generate(userID, account.Email, orgID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "unable to issue session")
		return
	}
	s.loginLimiter.reset(ip)
	writeOK(w, sessionPayload(token, expiresAt, account, effectiveFor(account), membership, orgs))
}

// handleSignup creates a global account and a brand-new organization owned by
// that account (super admin), seeding the built-in control-plane catalog, and
// returns a ready-to-use session.
func (s *Server) handleSignup(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if !s.loginLimiter.allow(ip) {
		w.Header().Set("Retry-After", "300")
		writeErr(w, http.StatusTooManyRequests, "too many attempts; try again later")
		return
	}
	var req struct {
		Email     string `json:"email"`
		Password  string `json:"password"`
		FirstName string `json:"first_name"`
		LastName  string `json:"last_name"`
		OrgName   string `json:"org_name"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid request body")
		return
	}
	email, firstName, lastName, err := validateOperatorFields(req.Email, req.FirstName, req.LastName)
	if err != nil {
		writeCPError(w, err)
		return
	}
	if err := validatePassword(req.Password); err != nil {
		writeCPError(w, err)
		return
	}
	orgName := strings.TrimSpace(req.OrgName)
	if orgName == "" || len(orgName) > 80 {
		writeErr(w, http.StatusBadRequest, "organization name must be 1-80 characters")
		return
	}
	if _, gerr := s.st.GetUserByEmail(r.Context(), email); gerr == nil {
		writeErr(w, http.StatusConflict, "An account with this email already exists. Sign in instead.")
		return
	} else if !errors.Is(gerr, store.ErrNotFound) {
		writeCPError(w, gerr)
		return
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		writeCPError(w, err)
		return
	}
	user, err := s.st.CreateUserAccount(r.Context(), email, hash, firstName, lastName)
	if err != nil {
		if errors.Is(err, store.ErrEmailExists) {
			writeErr(w, http.StatusConflict, "An account with this email already exists. Sign in instead.")
			return
		}
		writeCPError(w, err)
		return
	}
	userID, _ := uuid.Parse(user.ID)
	org, err := s.st.CreateOrganizationWithOwner(r.Context(), orgName, userID)
	if err != nil {
		s.loginLimiter.fail(ip)
		writeErr(w, http.StatusInternalServerError, "could not create the organization")
		return
	}
	orgID, _ := uuid.Parse(org.ID)
	account, err := s.st.GetUserForOrg(r.Context(), orgID, userID)
	if err != nil {
		writeCPError(w, err)
		return
	}
	orgs, err := s.st.ListOrgsForUser(r.Context(), userID)
	if err != nil {
		writeCPError(w, err)
		return
	}
	membership := &store.OrgMembership{Org: *org, IsSuperAdmin: true, ConsolePermissions: []string{}, IsActive: true}
	token, expiresAt, err := s.tokens.Generate(userID, account.Email, orgID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "unable to issue session")
		return
	}
	s.loginLimiter.reset(ip)
	s.rec.Audit(store.WithOrg(r.Context(), orgID), userID, account.Email, "org.create", "organization", org.ID, nil,
		map[string]any{"name": org.Name, "slug": org.Slug, "via": "signup"}, "", "")
	writeJSON(w, http.StatusCreated, sessionPayload(token, expiresAt, account, effectiveFor(account), membership, orgs))
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	actx := authFrom(r.Context())
	if actx == nil {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	orgs, err := s.st.ListOrgsForUser(r.Context(), actx.claims.UserID)
	if err != nil {
		writeCPError(w, err)
		return
	}
	writeOK(w, map[string]any{
		"user": userView(actx.user, actx.eff),
		"org":  orgViewPayload{ID: actx.membership.Org.ID, Name: actx.membership.Org.Name, Slug: actx.membership.Org.Slug},
		"orgs": orgMembershipViews(orgs),
	})
}

// handleSwitchOrg issues a new session token scoped to another organization
// the account is an active member of.
func (s *Server) handleSwitchOrg(w http.ResponseWriter, r *http.Request) {
	actx := authFrom(r.Context())
	if actx == nil {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	var req struct {
		OrgID string `json:"org_id"`
	}
	if !decodeCPJSON(w, r, &req, 4<<10) {
		return
	}
	orgID, err := uuid.Parse(strings.TrimSpace(req.OrgID))
	if err != nil {
		writeCPError(w, cpBadRequest("org_id must be a valid UUID"))
		return
	}
	userID := actx.claims.UserID
	membership, err := s.st.GetOrgMembership(r.Context(), orgID, userID)
	if err != nil || !membership.IsActive {
		writeErr(w, http.StatusForbidden, "you are not an active member of that organization")
		return
	}
	account, err := s.st.GetUserForOrg(r.Context(), orgID, userID)
	if err != nil || !account.IsActive {
		writeErr(w, http.StatusForbidden, "account is inactive in that organization")
		return
	}
	orgs, err := s.st.ListOrgsForUser(r.Context(), userID)
	if err != nil {
		writeCPError(w, err)
		return
	}
	token, expiresAt, err := s.tokens.Generate(userID, account.Email, orgID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "unable to issue session")
		return
	}
	writeOK(w, sessionPayload(token, expiresAt, account, effectiveFor(account), membership, orgs))
}

func (s *Server) handleListOrgs(w http.ResponseWriter, r *http.Request) {
	actx := authFrom(r.Context())
	orgs, err := s.st.ListOrgsForUser(r.Context(), actx.claims.UserID)
	if err != nil {
		writeCPError(w, err)
		return
	}
	writeOK(w, map[string]any{
		"orgs":       orgMembershipViews(orgs),
		"current_id": actx.orgID.String(),
	})
}

// handleCreateOrg creates a new organization owned by the signed-in account
// and returns a session switched to it.
func (s *Server) handleCreateOrg(w http.ResponseWriter, r *http.Request) {
	actx := authFrom(r.Context())
	if actx == nil {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if !decodeCPJSON(w, r, &req, 4<<10) {
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || len(name) > 80 {
		writeCPError(w, cpBadRequest("organization name must be 1-80 characters"))
		return
	}
	userID := actx.claims.UserID
	org, err := s.st.CreateOrganizationWithOwner(r.Context(), name, userID)
	if err != nil {
		writeCPError(w, err)
		return
	}
	orgID, _ := uuid.Parse(org.ID)
	account, err := s.st.GetUserForOrg(r.Context(), orgID, userID)
	if err != nil {
		writeCPError(w, err)
		return
	}
	orgs, err := s.st.ListOrgsForUser(r.Context(), userID)
	if err != nil {
		writeCPError(w, err)
		return
	}
	membership := &store.OrgMembership{Org: *org, IsSuperAdmin: true, ConsolePermissions: []string{}, IsActive: true}
	token, expiresAt, err := s.tokens.Generate(userID, account.Email, orgID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "unable to issue session")
		return
	}
	s.rec.Audit(store.WithOrg(r.Context(), orgID), userID, account.Email, "org.create", "organization", org.ID, nil,
		map[string]any{"name": org.Name, "slug": org.Slug}, "", "")
	writeJSON(w, http.StatusCreated, sessionPayload(token, expiresAt, account, effectiveFor(account), membership, orgs))
}

// handleUpdateOrg renames the current organization (super admin only).
func (s *Server) handleUpdateOrg(w http.ResponseWriter, r *http.Request) {
	actx := authFrom(r.Context())
	if actx == nil {
		writeErr(w, http.StatusUnauthorized, "authentication required")
		return
	}
	id, ok := cpPathUUID(w, r, "id")
	if !ok {
		return
	}
	if id != actx.orgID.String() {
		writeErr(w, http.StatusForbidden, "you can only change your current organization")
		return
	}
	if !actx.eff.IsSuperAdmin {
		writeErr(w, http.StatusForbidden, "super-admin access required")
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if !decodeCPJSON(w, r, &req, 4<<10) {
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || len(name) > 80 {
		writeCPError(w, cpBadRequest("organization name must be 1-80 characters"))
		return
	}
	before := map[string]any{"name": actx.membership.Org.Name}
	if err := s.st.UpdateOrganizationName(r.Context(), actx.orgID, name); err != nil {
		writeCPError(w, err)
		return
	}
	s.cpAudit(r, actx.claims, "org.update", "organization", actx.orgID.String(), before, map[string]any{"name": name}, "")
	writeOK(w, map[string]any{"org": orgViewPayload{ID: actx.orgID.String(), Name: name, Slug: actx.membership.Org.Slug}})
}

// handleLogout is a no-op for stateless JWTs; the client discards its token.
// It exists so clients have a stable endpoint to call on sign-out.
func (s *Server) handleLogout(w http.ResponseWriter, _ *http.Request) {
	writeOK(w, map[string]any{"ok": true})
}
