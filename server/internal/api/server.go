// Package api exposes the moorCtlr HTTP JSON API: operator authentication, the
// control-plane read/write surface, the permission simulator, the agent run
// endpoint, telemetry and operator management.
package api

import (
	"context"
	"encoding/json"
	"log"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"

	"github.com/moorctl/moorctl/internal/access"
	"github.com/moorctl/moorctl/internal/agent"
	"github.com/moorctl/moorctl/internal/auth"
	"github.com/moorctl/moorctl/internal/config"
	"github.com/moorctl/moorctl/internal/secret"
	"github.com/moorctl/moorctl/internal/store"
	"github.com/moorctl/moorctl/internal/toolconn"
)

// Version is the reported service version. Override with -ldflags "-X ...".
var Version = "0.1.0"

// Server bundles the dependencies shared by the HTTP handlers.
type Server struct {
	cfg          *config.Config
	st           *store.Store
	tokens       *auth.TokenService
	rec          *store.Recorder
	runner       *agent.Runner
	secrets      *secret.Box
	toolConn     *toolconn.Service
	started      time.Time
	loginLimiter *loginLimiter
}

// New builds the API server.
func New(cfg *config.Config, st *store.Store, tokens *auth.TokenService, runner *agent.Runner, secrets *secret.Box) *Server {
	return &Server{
		cfg: cfg, st: st, tokens: tokens, rec: store.NewRecorder(st.DB), runner: runner, secrets: secrets,
		toolConn: toolconn.New(st, secrets), started: time.Now(), loginLimiter: newLoginLimiter(10, 5*time.Minute),
	}
}

// Router builds the HTTP router with middleware.
func (s *Server) Router() http.Handler {
	r := mux.NewRouter()
	r.NotFoundHandler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeErr(w, http.StatusNotFound, "not found")
	})
	r.MethodNotAllowedHandler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
	})

	r.HandleFunc("/api/health", s.handleHealth).Methods(http.MethodGet)
	r.HandleFunc("/api/auth/login", s.handleLogin).Methods(http.MethodPost)
	r.HandleFunc("/api/auth/signup", s.handleSignup).Methods(http.MethodPost)
	// Messaging provider webhooks are authenticated by their unguessable URL
	// token plus Standard Webhooks signatures when a signing secret is saved.
	r.HandleFunc("/api/webhooks/photon/{token}", s.handlePhotonWebhook).Methods(http.MethodPost)

	api := r.PathPrefix("/api").Subrouter()
	api.Use(s.middlewareAuth)
	api.NotFoundHandler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeErr(w, http.StatusNotFound, "not found")
	})
	api.MethodNotAllowedHandler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
	})

	api.HandleFunc("/auth/me", s.handleMe).Methods(http.MethodGet)
	api.HandleFunc("/auth/logout", s.handleLogout).Methods(http.MethodPost)
	api.HandleFunc("/auth/switch-org", s.handleSwitchOrg).Methods(http.MethodPost)
	api.HandleFunc("/orgs", s.handleListOrgs).Methods(http.MethodGet)
	api.HandleFunc("/orgs", s.handleCreateOrg).Methods(http.MethodPost)
	api.HandleFunc("/orgs/{id}", s.handleUpdateOrg).Methods(http.MethodPatch)

	// Control plane read and write surface.
	api.HandleFunc("/admin/agent/control-plane",
		s.requireTabs(s.handleCPOverview, access.TabOperations, access.TabPolicies, access.TabRuns, access.TabAudit)).
		Methods(http.MethodGet)
	api.HandleFunc("/admin/agent/control-plane/authorize",
		s.requireTabs(s.handleCPAuthorize, access.TabOperations, access.TabPolicies)).
		Methods(http.MethodPost)
	api.HandleFunc("/admin/agent/control-plane/agents", s.requireMutate(s.handleCPCreateAgent)).Methods(http.MethodPost)
	api.HandleFunc("/admin/agent/control-plane/agents/{id}", s.requireMutate(s.handleCPUpdateAgent)).Methods(http.MethodPatch)
	api.HandleFunc("/admin/agent/control-plane/agents/{id}/status", s.requireMutate(s.handleCPSetAgentStatus)).Methods(http.MethodPost)
	api.HandleFunc("/admin/agent/control-plane/skills", s.requireMutate(s.handleCPCreateSkill)).Methods(http.MethodPost)
	api.HandleFunc("/admin/agent/control-plane/skills/{id}", s.requireMutate(s.handleCPUpdateSkill)).Methods(http.MethodPatch)
	api.HandleFunc("/admin/agent/control-plane/teams", s.requireMutate(s.handleCPCreateTeam)).Methods(http.MethodPost)
	api.HandleFunc("/admin/agent/control-plane/teams/{id}", s.requireMutate(s.handleCPUpdateTeam)).Methods(http.MethodPatch)
	api.HandleFunc("/admin/agent/control-plane/teams/{id}/status", s.requireMutate(s.handleCPSetTeamStatus)).Methods(http.MethodPost)
	api.HandleFunc("/admin/agent/control-plane/workflows", s.requireMutate(s.handleCPCreateWorkflow)).Methods(http.MethodPost)
	api.HandleFunc("/admin/agent/control-plane/workflows/{id}", s.requireMutate(s.handleCPUpdateWorkflow)).Methods(http.MethodPatch)
	api.HandleFunc("/admin/agent/control-plane/workflows/{id}/blocks", s.requireMutate(s.handleCPAddWorkflowBlock)).Methods(http.MethodPost)
	api.HandleFunc("/admin/agent/control-plane/workflows/{id}/publish", s.requireMutate(s.handleCPPublishWorkflow)).Methods(http.MethodPost)
	api.HandleFunc("/admin/agent/control-plane/workflows/{id}/signals", s.requireMutate(s.handleCPUpdateWorkflowSignals)).Methods(http.MethodPatch)
	api.HandleFunc("/admin/agent/control-plane/workflows/{id}/signals/telemetry",
		s.requireTabs(s.handleCPGetWorkflowSignalTelemetry, access.TabOperations, access.TabPolicies)).Methods(http.MethodGet)

	// Model provider connections: any console tab may list them (API keys are
	// never returned); mutations and model discovery require Agent Operations.
	api.HandleFunc("/admin/agent/providers",
		s.requireTabs(s.handleListProviders, access.TabOperations, access.TabPolicies, access.TabRuns, access.TabAudit)).
		Methods(http.MethodGet)
	api.HandleFunc("/admin/agent/providers", s.requireMutate(s.handleCreateProvider)).Methods(http.MethodPost)
	api.HandleFunc("/admin/agent/providers/discover", s.requireMutate(s.handleDiscoverProviderModels)).Methods(http.MethodPost)
	api.HandleFunc("/admin/agent/providers/local", s.requireMutate(s.handleDiscoverLocalProviders)).Methods(http.MethodGet)
	api.HandleFunc("/admin/agent/providers/oauth/openrouter", s.requireMutate(s.handleOpenRouterOAuthExchange)).Methods(http.MethodPost)
	api.HandleFunc("/admin/agent/providers/{id}", s.requireMutate(s.handleUpdateProvider)).Methods(http.MethodPatch)
	api.HandleFunc("/admin/agent/providers/{id}", s.requireMutate(s.handleDeleteProvider)).Methods(http.MethodDelete)
	api.HandleFunc("/admin/agent/providers/{id}/probe", s.requireMutate(s.handleProbeProvider)).Methods(http.MethodPost)

	// Messaging channels (SMS / iMessage via Photon). Reads accept any tab;
	// connecting, changing or removing channels requires Agent Operations.
	api.HandleFunc("/admin/agent/channels",
		s.requireTabs(s.handleListChannels, access.TabOperations, access.TabPolicies, access.TabRuns, access.TabAudit)).
		Methods(http.MethodGet)
	api.HandleFunc("/admin/agent/channels", s.requireMutate(s.handleCreateChannel)).Methods(http.MethodPost)
	api.HandleFunc("/admin/agent/channels/{id}", s.requireMutate(s.handleUpdateChannel)).Methods(http.MethodPatch)
	api.HandleFunc("/admin/agent/channels/{id}", s.requireMutate(s.handleDeleteChannel)).Methods(http.MethodDelete)

	// Contacts, conversations (inbox) and the outbound message approval queue.
	api.HandleFunc("/admin/agent/contacts",
		s.requireTabs(s.handleListContacts, access.TabOperations, access.TabPolicies, access.TabRuns, access.TabAudit)).
		Methods(http.MethodGet)
	api.HandleFunc("/admin/agent/contacts", s.requireMutate(s.handleCreateContact)).Methods(http.MethodPost)
	api.HandleFunc("/admin/agent/contacts/{id}", s.requireMutate(s.handleUpdateContact)).Methods(http.MethodPatch)
	api.HandleFunc("/admin/agent/contacts/{id}", s.requireMutate(s.handleDeleteContact)).Methods(http.MethodDelete)
	api.HandleFunc("/admin/agent/conversations",
		s.requireTabs(s.handleListConversations, access.TabOperations, access.TabRuns)).
		Methods(http.MethodGet)
	api.HandleFunc("/admin/agent/conversations/{id}",
		s.requireTabs(s.handleGetConversation, access.TabOperations, access.TabRuns)).
		Methods(http.MethodGet)
	api.HandleFunc("/admin/agent/conversations/{id}", s.requireMutate(s.handleUpdateConversation)).Methods(http.MethodPatch)
	api.HandleFunc("/admin/agent/conversations/{id}/messages", s.requireMutate(s.handleSendConversationMessage)).Methods(http.MethodPost)
	api.HandleFunc("/admin/agent/approvals",
		s.requireTabs(s.handleListApprovals, access.TabOperations, access.TabRuns)).
		Methods(http.MethodGet)
	api.HandleFunc("/admin/agent/approvals/{id}/approve", s.requireMutate(s.handleApproveMessage)).Methods(http.MethodPost)
	api.HandleFunc("/admin/agent/approvals/{id}/reject", s.requireMutate(s.handleRejectMessage)).Methods(http.MethodPost)

	// Playbooks: executable messaging sequences and starter templates.
	api.HandleFunc("/admin/agent/playbook-templates",
		s.requireTabs(s.handleListPlaybookTemplates, access.TabOperations, access.TabPolicies)).
		Methods(http.MethodGet)
	api.HandleFunc("/admin/agent/playbook-templates/install", s.requireMutate(s.handleInstallPlaybookTemplates)).Methods(http.MethodPost)
	api.HandleFunc("/admin/agent/playbooks",
		s.requireTabs(s.handleListPlaybooks, access.TabOperations, access.TabPolicies)).
		Methods(http.MethodGet)
	api.HandleFunc("/admin/agent/playbooks", s.requireMutate(s.handleCreatePlaybook)).Methods(http.MethodPost)
	api.HandleFunc("/admin/agent/playbooks/runs",
		s.requireTabs(s.handleListPlaybookRuns, access.TabOperations, access.TabPolicies)).
		Methods(http.MethodGet)
	api.HandleFunc("/admin/agent/playbooks/{id}", s.requireMutate(s.handleUpdatePlaybook)).Methods(http.MethodPatch)
	api.HandleFunc("/admin/agent/playbooks/{id}", s.requireMutate(s.handleDeletePlaybook)).Methods(http.MethodDelete)
	api.HandleFunc("/admin/agent/playbooks/{id}/run", s.requireMutate(s.handleRunPlaybook)).Methods(http.MethodPost)

	// Connected runtime tools: custom HTTP tools and remote MCP servers.
	// Every mutation (including test calls and discovery) requires Agent
	// Operations; the read model is part of the control-plane overview.
	api.HandleFunc("/admin/agent/tools", s.requireMutate(s.handleCreateCustomTool)).Methods(http.MethodPost)
	api.HandleFunc("/admin/agent/tools/mcp", s.requireMutate(s.handleCreateMCPServer)).Methods(http.MethodPost)
	api.HandleFunc("/admin/agent/tools/mcp/{id}", s.requireMutate(s.handleUpdateMCPServer)).Methods(http.MethodPatch)
	api.HandleFunc("/admin/agent/tools/mcp/{id}/refresh", s.requireMutate(s.handleRefreshMCPServer)).Methods(http.MethodPost)
	api.HandleFunc("/admin/agent/tools/mcp/{id}", s.requireMutate(s.handleDeleteMCPServer)).Methods(http.MethodDelete)
	api.HandleFunc("/admin/agent/tools/{id}", s.requireMutate(s.handleUpdateCustomTool)).Methods(http.MethodPatch)
	api.HandleFunc("/admin/agent/tools/{id}", s.requireMutate(s.handleDeleteCustomTool)).Methods(http.MethodDelete)
	api.HandleFunc("/admin/agent/tools/{id}/test", s.requireMutate(s.handleTestCustomTool)).Methods(http.MethodPost)

	// Background jobs, domain events and runtime configuration (read-only,
	// non-secret). Mutations require Agent Operations; reads accept any tab.
	api.HandleFunc("/admin/agent/jobs",
		s.requireTabs(s.handleListJobs, access.TabOperations, access.TabPolicies, access.TabRuns, access.TabAudit)).
		Methods(http.MethodGet)
	api.HandleFunc("/admin/agent/jobs/{id}/retry", s.requireMutate(s.handleRetryJob)).Methods(http.MethodPost)
	api.HandleFunc("/admin/agent/events",
		s.requireTabs(s.handleListEvents, access.TabOperations, access.TabPolicies, access.TabRuns, access.TabAudit)).
		Methods(http.MethodGet)
	api.HandleFunc("/admin/agent/events/{id}/replay", s.requireMutate(s.handleReplayEvent)).Methods(http.MethodPost)
	api.HandleFunc("/admin/agent/config",
		s.requireTabs(s.handleGetConfig, access.TabOperations, access.TabPolicies, access.TabRuns, access.TabAudit)).
		Methods(http.MethodGet)

	// Runtime and telemetry.
	api.HandleFunc("/admin/agent/run", s.requireMutate(s.handleRunAgent)).Methods(http.MethodPost)
	api.HandleFunc("/admin/agent/operations",
		s.requireTabs(s.handleOperations, access.TabOperations, access.TabRuns)).Methods(http.MethodGet)
	api.HandleFunc("/admin/agent/traces",
		s.requireTabs(s.handleListTraces, access.TabOperations, access.TabRuns)).Methods(http.MethodGet)
	api.HandleFunc("/admin/agent/traces/{traceId}",
		s.requireTabs(s.handleGetTrace, access.TabOperations, access.TabRuns)).Methods(http.MethodGet)
	api.HandleFunc("/admin/agent/memories",
		s.requireTabs(s.handleListMemories, access.TabOperations, access.TabRuns)).Methods(http.MethodGet)
	api.HandleFunc("/admin/agent/turns",
		s.requireTabs(s.handleListTurns, access.TabOperations, access.TabRuns)).Methods(http.MethodGet)
	api.HandleFunc("/admin/agent/audit",
		s.requireTabs(s.handleListAudit, access.TabOperations, access.TabAudit)).Methods(http.MethodGet)

	// Operator management is super-admin only.
	api.HandleFunc("/admin/operators", s.requireSuperAdmin(s.handleListOperators)).Methods(http.MethodGet)
	api.HandleFunc("/admin/operators", s.requireSuperAdmin(s.handleCreateOperator)).Methods(http.MethodPost)
	api.HandleFunc("/admin/operators/{id}", s.requireSuperAdmin(s.handleUpdateOperator)).Methods(http.MethodPatch)
	api.HandleFunc("/admin/operators/{id}", s.requireSuperAdmin(s.handleDeleteOperator)).Methods(http.MethodDelete)

	// Outer middleware wraps the whole router so CORS preflight, recovery and
	// request logging also cover unmatched routes and 405 responses.
	return s.middlewareRecover(s.middlewareCORS(s.middlewareLog(r)))
}

// ── Context helpers ─────────────────────────────────────────────────────────

type ctxKey int

const ctxKeyAuth ctxKey = iota

// authContext is the per-request authenticated operator snapshot.
type authContext struct {
	claims     *auth.Claims
	user       *store.AdminUser
	eff        access.Effective
	orgID      uuid.UUID
	membership *store.OrgMembership
}

func authFrom(ctx context.Context) *authContext {
	a, _ := ctx.Value(ctxKeyAuth).(*authContext)
	return a
}

// ── Middleware ──────────────────────────────────────────────────────────────

func (s *Server) middlewareAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := strings.TrimSpace(r.Header.Get("Authorization"))
		if len(header) < 8 || !strings.EqualFold(header[:7], "Bearer ") {
			writeErr(w, http.StatusUnauthorized, "authentication required")
			return
		}
		claims, err := s.tokens.Validate(strings.TrimSpace(header[7:]))
		if err != nil {
			writeErr(w, http.StatusUnauthorized, "invalid or expired session")
			return
		}
		orgID := claims.OrgID
		if orgID == uuid.Nil {
			// Tokens minted before multi-tenancy fall back to the first active
			// organization the account belongs to.
			if orgs, oerr := s.st.ListOrgsForUser(r.Context(), claims.UserID); oerr == nil {
				for _, m := range orgs {
					if m.IsActive {
						if parsed, perr := uuid.Parse(m.Org.ID); perr == nil {
							orgID = parsed
							break
						}
					}
				}
			}
		}
		if orgID == uuid.Nil {
			writeErr(w, http.StatusUnauthorized, "no active organization membership")
			return
		}
		user, err := s.st.GetUserForOrg(r.Context(), orgID, claims.UserID)
		if err != nil {
			writeErr(w, http.StatusUnauthorized, "invalid or expired session")
			return
		}
		eff := effectiveFor(user)
		if !eff.IsActive {
			writeErr(w, http.StatusUnauthorized, "account is inactive")
			return
		}
		membership, err := s.st.GetOrgMembership(r.Context(), orgID, claims.UserID)
		if err != nil || !membership.IsActive {
			writeErr(w, http.StatusUnauthorized, "organization membership is inactive")
			return
		}
		claims.OrgID = orgID
		ctx := store.WithOrg(r.Context(), orgID)
		ctx = context.WithValue(ctx, ctxKeyAuth, &authContext{claims: claims, user: user, eff: eff, orgID: orgID, membership: membership})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func effectiveFor(user *store.AdminUser) access.Effective {
	return access.BuildEffective(access.UserRecord{
		ID: mustUUID(user.ID), Email: user.Email, FirstName: user.FirstName, LastName: user.LastName,
		IsActive: user.IsActive, IsSuperAdmin: user.IsSuperAdmin, Permissions: user.ConsolePermissions,
	})
}

func (s *Server) requireTabs(handler http.HandlerFunc, tabs ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		actx := authFrom(r.Context())
		if actx == nil {
			writeErr(w, http.StatusUnauthorized, "authentication required")
			return
		}
		if !actx.eff.HasAny(tabs...) {
			writeErr(w, http.StatusForbidden, "missing required console permission: one of "+strings.Join(tabs, " or "))
			return
		}
		handler(w, r)
	}
}

func (s *Server) requireMutate(handler http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		actx := authFrom(r.Context())
		if actx == nil {
			writeErr(w, http.StatusUnauthorized, "authentication required")
			return
		}
		if !actx.eff.CanMutateControlPlane() {
			writeErr(w, http.StatusForbidden, "Agent Operations permission is required to change the control plane")
			return
		}
		handler(w, r)
	}
}

func (s *Server) requireSuperAdmin(handler http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		actx := authFrom(r.Context())
		if actx == nil {
			writeErr(w, http.StatusUnauthorized, "authentication required")
			return
		}
		if !actx.eff.IsSuperAdmin {
			writeErr(w, http.StatusForbidden, "super-admin access required")
			return
		}
		handler(w, r)
	}
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (sr *statusRecorder) WriteHeader(code int) {
	sr.status = code
	sr.ResponseWriter.WriteHeader(code)
}

func (s *Server) middlewareLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		log.Printf("%s %s %d %s", r.Method, r.URL.Path, rec.status, time.Since(started).Round(time.Millisecond))
	})
}

func (s *Server) middlewareRecover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("[panic] %s %s: %v", r.Method, r.URL.Path, rec)
				writeErr(w, http.StatusInternalServerError, "internal server error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (s *Server) originAllowed(origin string) bool {
	origin = strings.TrimRight(strings.TrimSpace(origin), "/")
	for _, allowed := range s.cfg.AllowedOrigins {
		candidate := strings.TrimRight(strings.TrimSpace(allowed), "/")
		if candidate == "*" || strings.EqualFold(candidate, origin) {
			return true
		}
	}
	return false
}

func (s *Server) middlewareCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" && s.originAllowed(origin) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Add("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, PUT, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Max-Age", "600")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// ── Response helpers ────────────────────────────────────────────────────────

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if data != nil {
		_ = json.NewEncoder(w).Encode(data)
	}
}

func writeOK(w http.ResponseWriter, data any) { writeJSON(w, http.StatusOK, data) }

func writeErr(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil && host != "" {
		return host
	}
	return r.RemoteAddr
}

func mustUUID(raw string) uuid.UUID {
	id, err := uuid.Parse(strings.TrimSpace(raw))
	if err != nil {
		return uuid.Nil
	}
	return id
}
