package api

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/moorctl/moorctl/internal/agent"
	"github.com/moorctl/moorctl/internal/store"
)

const (
	maxProviderModels     = 100
	maxProviderModelLen   = 120
	maxProviderBaseURLLen = 500
	providerModelPattern  = `^[A-Za-z0-9][A-Za-z0-9._:/-]{0,119}$`
)

var providerModelRe = regexp.MustCompile(providerModelPattern)

// providerView is the API representation of a provider connection. API keys
// are write-only: responses only include has_api_key and a masked hint.
type providerView struct {
	ID            string     `json:"id"`
	Name          string     `json:"name"`
	Kind          string     `json:"kind"`
	BaseURL       string     `json:"base_url"`
	HasAPIKey     bool       `json:"has_api_key"`
	APIKeyHint    string     `json:"api_key_hint"`
	Models        []string   `json:"models"`
	DefaultModel  string     `json:"default_model"`
	IsDefault     bool       `json:"is_default"`
	HealthStatus  string     `json:"health_status"`
	HealthError   string     `json:"health_error"`
	LastCheckedAt *time.Time `json:"last_checked_at"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

func providerViewOf(p store.ProviderConnection) providerView {
	models := p.Models
	if models == nil {
		models = []string{}
	}
	return providerView{
		ID: p.ID, Name: p.Name, Kind: agent.NormalizeKind(p.Kind), BaseURL: p.BaseURL,
		HasAPIKey: p.APIKeyCiphertext != "", APIKeyHint: p.APIKeyHint,
		Models: models, DefaultModel: p.DefaultModel, IsDefault: p.IsDefault,
		HealthStatus: p.HealthStatus, HealthError: p.HealthError, LastCheckedAt: p.LastCheckedAt,
		CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	}
}

// envFallbackView describes the MOORCTL_LLM_* fallback provider.
type envFallbackView struct {
	Configured bool   `json:"configured"`
	Kind       string `json:"kind"`
	BaseURL    string `json:"base_url"`
	Model      string `json:"model"`
	HasAPIKey  bool   `json:"has_api_key"`
}

func (s *Server) envFallback() envFallbackView {
	return envFallbackView{
		Configured: agent.ProviderUsable(agent.KindOpenAICompatible, s.cfg.LLMBaseURL, s.cfg.LLMAPIKey != ""),
		Kind:       agent.KindOpenAICompatible, BaseURL: s.cfg.LLMBaseURL,
		Model: s.cfg.LLMModel, HasAPIKey: s.cfg.LLMAPIKey != "",
	}
}

// ── Validation ──────────────────────────────────────────────────────────────

func validateProviderName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", cpBadRequest("name is required")
	}
	if len(name) > 80 {
		return "", cpBadRequest("name is too long (max 80 characters)")
	}
	return name, nil
}

func validateProviderKind(raw string) (string, error) {
	kind := strings.TrimSpace(raw)
	if kind == "" {
		kind = agent.KindOpenAICompatible
	}
	if !agent.ValidKind(kind) {
		return "", cpBadRequest("kind must be openai-compatible or anthropic")
	}
	return kind, nil
}

func validateProviderBaseURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", cpBadRequest("base_url is required")
	}
	if len(trimmed) > maxProviderBaseURLLen {
		return "", cpBadRequest("base_url is too long (max %d characters)", maxProviderBaseURLLen)
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", cpBadRequest("base_url must be a valid http or https URL")
	}
	if parsed.User != nil {
		return "", cpBadRequest("base_url must not contain embedded credentials; use the API key field")
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", cpBadRequest("base_url must not contain a query string or fragment")
	}
	return strings.TrimRight(trimmed, "/"), nil
}

func validateProviderModels(raw []string) ([]string, error) {
	seen := map[string]bool{}
	out := []string{}
	for _, r := range raw {
		m := strings.TrimSpace(r)
		if m == "" {
			continue
		}
		if len(m) > maxProviderModelLen || !providerModelRe.MatchString(m) {
			return nil, cpBadRequest("invalid model id: %q", m)
		}
		if seen[m] {
			continue
		}
		seen[m] = true
		out = append(out, m)
		if len(out) > maxProviderModels {
			return nil, cpBadRequest("at most %d models can be listed per connection", maxProviderModels)
		}
	}
	return out, nil
}

// validateDefaultModel validates default_model and makes sure it is part of
// the models list (adding it when missing).
func validateDefaultModel(raw string, models []string) (string, []string, error) {
	dm := strings.TrimSpace(raw)
	if dm == "" {
		return "", models, nil
	}
	if len(dm) > maxProviderModelLen || !providerModelRe.MatchString(dm) {
		return "", nil, cpBadRequest("invalid default_model: %q", dm)
	}
	for _, m := range models {
		if m == dm {
			return dm, models, nil
		}
	}
	if len(models) >= maxProviderModels {
		return "", nil, cpBadRequest("at most %d models can be listed per connection", maxProviderModels)
	}
	return dm, append(models, dm), nil
}

func validateProviderAPIKey(raw string) (string, error) {
	key := strings.TrimSpace(raw)
	if len(key) > 500 {
		return "", cpBadRequest("api_key is too long (max 500 characters)")
	}
	if strings.ContainsAny(key, "\r\n") {
		return "", cpBadRequest("api_key must be a single line")
	}
	return key, nil
}

func maskAPIKey(key string) string {
	if key == "" {
		return ""
	}
	if len(key) <= 4 {
		return "••••"
	}
	return "…" + key[len(key)-4:]
}

func (s *Server) sealProviderKey(key string) (ciphertext, hint string, err error) {
	if key == "" {
		return "", "", nil
	}
	if s.secrets == nil {
		return "", "", &cpError{status: http.StatusServiceUnavailable, msg: "provider key encryption is not configured; set MOORCTL_SECRET_KEY"}
	}
	sealed, err := s.secrets.Seal(key)
	if err != nil {
		return "", "", err
	}
	return sealed, maskAPIKey(key), nil
}

// ── Handlers ────────────────────────────────────────────────────────────────

// handleListProviders returns provider connections without secrets plus the
// state of the environment fallback.
func (s *Server) handleListProviders(w http.ResponseWriter, r *http.Request) {
	connections, err := s.st.ListProviderConnections(r.Context())
	if err != nil {
		writeCPError(w, err)
		return
	}
	views := make([]providerView, 0, len(connections))
	for _, c := range connections {
		views = append(views, providerViewOf(c))
	}
	writeOK(w, map[string]any{"providers": views, "env_fallback": s.envFallback()})
}

// handleCreateProvider adds a model provider connection.
func (s *Server) handleCreateProvider(w http.ResponseWriter, r *http.Request) {
	actx := authFrom(r.Context())
	var req struct {
		Name         string   `json:"name"`
		Kind         string   `json:"kind"`
		BaseURL      string   `json:"base_url"`
		APIKey       string   `json:"api_key"`
		Models       []string `json:"models"`
		DefaultModel string   `json:"default_model"`
		IsDefault    bool     `json:"is_default"`
		AutoDiscover bool     `json:"auto_discover"`
	}
	if !decodeCPJSON(w, r, &req, 32<<10) {
		return
	}
	name, err := validateProviderName(req.Name)
	if err != nil {
		writeCPError(w, err)
		return
	}
	kind, err := validateProviderKind(req.Kind)
	if err != nil {
		writeCPError(w, err)
		return
	}
	baseURL, err := validateProviderBaseURL(req.BaseURL)
	if err != nil {
		writeCPError(w, err)
		return
	}
	models, err := validateProviderModels(req.Models)
	if err != nil {
		writeCPError(w, err)
		return
	}
	defaultModel, models, err := validateDefaultModel(req.DefaultModel, models)
	if err != nil {
		writeCPError(w, err)
		return
	}
	apiKey, err := validateProviderAPIKey(req.APIKey)
	if err != nil {
		writeCPError(w, err)
		return
	}
	if req.AutoDiscover && len(models) == 0 && defaultModel == "" && agent.ProviderUsable(kind, baseURL, apiKey != "") {
		// Best-effort model discovery so "paste key and connect" works in one
		// step. Failure leaves the connection usable with manual model ids.
		dctx, dcancel := context.WithTimeout(r.Context(), 8*time.Second)
		discovered, derr := agent.NewLLMClient(kind, baseURL, apiKey, 8*time.Second).ListModels(dctx)
		dcancel()
		if derr == nil {
			if valid, verr := validateProviderModels(filterValidModelIDs(discovered, maxProviderModels)); verr == nil && len(valid) > 0 {
				models = valid
				defaultModel = models[0]
			}
		}
	}
	ciphertext, hint, err := s.sealProviderKey(apiKey)
	if err != nil {
		writeCPError(w, err)
		return
	}
	created, err := s.st.CreateProviderConnection(r.Context(), store.ProviderConnection{
		Name: name, Kind: kind, BaseURL: baseURL, APIKeyCiphertext: ciphertext, APIKeyHint: hint,
		Models: models, DefaultModel: defaultModel, IsDefault: req.IsDefault,
	}, actx.claims.UserID)
	if err != nil {
		if errors.Is(err, store.ErrProviderNameExists) {
			writeCPError(w, cpConflict("A provider connection with this name already exists"))
			return
		}
		writeCPError(w, err)
		return
	}
	view := providerViewOf(*created)
	s.cpAudit(r, actx.claims, "provider.create", "provider_connection", created.ID, nil, view, "")
	_ = s.st.AppendEvent(r.Context(), store.TopicProviderCreated, map[string]any{
		"provider_id": view.ID, "name": view.Name, "kind": view.Kind,
	})
	writeJSON(w, http.StatusCreated, map[string]any{"provider": view})
}

// handleUpdateProvider applies a partial update. Omitting api_key keeps the
// stored key; clear_api_key removes it.
func (s *Server) handleUpdateProvider(w http.ResponseWriter, r *http.Request) {
	actx := authFrom(r.Context())
	id, ok := cpPathUUID(w, r, "id")
	if !ok {
		return
	}
	var req struct {
		Name         *string   `json:"name"`
		Kind         *string   `json:"kind"`
		BaseURL      *string   `json:"base_url"`
		APIKey       *string   `json:"api_key"`
		ClearAPIKey  *bool     `json:"clear_api_key"`
		Models       *[]string `json:"models"`
		DefaultModel *string   `json:"default_model"`
		IsDefault    *bool     `json:"is_default"`
	}
	if !decodeCPJSON(w, r, &req, 32<<10) {
		return
	}
	parsedID, err := uuid.Parse(id)
	if err != nil {
		writeCPError(w, cpBadRequest("Invalid id"))
		return
	}
	existing, err := s.st.GetProviderConnection(r.Context(), parsedID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeCPError(w, cpNotFound("Provider connection not found"))
			return
		}
		writeCPError(w, err)
		return
	}
	before := providerViewOf(*existing)

	name, kind, baseURL := existing.Name, existing.Kind, existing.BaseURL
	if req.Name != nil {
		if name, err = validateProviderName(*req.Name); err != nil {
			writeCPError(w, err)
			return
		}
	}
	if req.Kind != nil {
		if kind, err = validateProviderKind(*req.Kind); err != nil {
			writeCPError(w, err)
			return
		}
	}
	if req.BaseURL != nil {
		if baseURL, err = validateProviderBaseURL(*req.BaseURL); err != nil {
			writeCPError(w, err)
			return
		}
	}
	models := existing.Models
	if req.Models != nil {
		if models, err = validateProviderModels(*req.Models); err != nil {
			writeCPError(w, err)
			return
		}
	}
	rawDefault := existing.DefaultModel
	if req.DefaultModel != nil {
		rawDefault = *req.DefaultModel
	}
	defaultModel, models, err := validateDefaultModel(rawDefault, models)
	if err != nil {
		writeCPError(w, err)
		return
	}
	if len(models) > maxProviderModels {
		writeCPError(w, cpBadRequest("at most %d models can be listed per connection", maxProviderModels))
		return
	}

	ciphertext, hint := existing.APIKeyCiphertext, existing.APIKeyHint
	clearKey := req.ClearAPIKey != nil && *req.ClearAPIKey
	newKey := ""
	if req.APIKey != nil {
		newKey, err = validateProviderAPIKey(*req.APIKey)
		if err != nil {
			writeCPError(w, err)
			return
		}
	}
	if clearKey && newKey != "" {
		writeCPError(w, cpBadRequest("provide either api_key or clear_api_key, not both"))
		return
	}
	if clearKey {
		ciphertext, hint = "", ""
	} else if newKey != "" {
		ciphertext, hint, err = s.sealProviderKey(newKey)
		if err != nil {
			writeCPError(w, err)
			return
		}
	}

	makeDefault := req.IsDefault != nil && *req.IsDefault
	updated, err := s.st.UpdateProviderConnection(r.Context(), parsedID, store.ProviderUpdate{
		Name: name, Kind: kind, BaseURL: baseURL, APIKeyCiphertext: ciphertext, APIKeyHint: hint,
		Models: models, DefaultModel: defaultModel, MakeDefault: makeDefault, UpdatedBy: actx.claims.UserID,
	})
	if err != nil {
		if errors.Is(err, store.ErrProviderNameExists) {
			writeCPError(w, cpConflict("A provider connection with this name already exists"))
			return
		}
		if errors.Is(err, store.ErrNotFound) {
			writeCPError(w, cpNotFound("Provider connection not found"))
			return
		}
		writeCPError(w, err)
		return
	}
	after := providerViewOf(*updated)
	s.cpAudit(r, actx.claims, "provider.update", "provider_connection", id, before, after, "")
	_ = s.st.AppendEvent(r.Context(), store.TopicProviderUpdated, map[string]any{
		"provider_id": after.ID, "name": after.Name, "kind": after.Kind,
	})
	writeOK(w, map[string]any{"provider": after})
}

// handleDeleteProvider removes a provider connection.
func (s *Server) handleDeleteProvider(w http.ResponseWriter, r *http.Request) {
	actx := authFrom(r.Context())
	id, ok := cpPathUUID(w, r, "id")
	if !ok {
		return
	}
	parsedID, err := uuid.Parse(id)
	if err != nil {
		writeCPError(w, cpBadRequest("Invalid id"))
		return
	}
	existing, err := s.st.GetProviderConnection(r.Context(), parsedID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeCPError(w, cpNotFound("Provider connection not found"))
			return
		}
		writeCPError(w, err)
		return
	}
	before := providerViewOf(*existing)
	if err := s.st.DeleteProviderConnection(r.Context(), parsedID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeCPError(w, cpNotFound("Provider connection not found"))
			return
		}
		writeCPError(w, err)
		return
	}
	s.cpAudit(r, actx.claims, "provider.delete", "provider_connection", id, before, nil, "")
	_ = s.st.AppendEvent(r.Context(), store.TopicProviderDeleted, map[string]any{
		"provider_id": id, "name": before.Name, "kind": before.Kind,
	})
	writeOK(w, map[string]any{"ok": true})
}

// handleProbeProvider queues a provider health probe job. If an active probe
// job already exists for the connection it is returned with deduplicated=true.
func (s *Server) handleProbeProvider(w http.ResponseWriter, r *http.Request) {
	actx := authFrom(r.Context())
	id, ok := cpPathUUID(w, r, "id")
	if !ok {
		return
	}
	parsedID, err := uuid.Parse(id)
	if err != nil {
		writeCPError(w, cpBadRequest("Invalid id"))
		return
	}
	if _, err := s.st.GetProviderConnection(r.Context(), parsedID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeCPError(w, cpNotFound("Provider connection not found"))
			return
		}
		writeCPError(w, err)
		return
	}
	job, created, err := s.st.EnqueueProviderProbe(r.Context(), parsedID)
	if err != nil {
		writeCPError(w, err)
		return
	}
	s.cpAudit(r, actx.claims, "provider.probe", "provider_connection", id, nil,
		map[string]any{"job_id": job.ID, "deduplicated": !created}, "")
	writeJSON(w, http.StatusAccepted, map[string]any{"job": job, "deduplicated": !created})
}

// handleDiscoverProviderModels asks a provider for its model list. It accepts
// either a saved provider_id (reusing its stored key when api_key is omitted)
// or ad-hoc kind/base_url/api_key values from the connection form.
func (s *Server) handleDiscoverProviderModels(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ProviderID string `json:"provider_id"`
		Kind       string `json:"kind"`
		BaseURL    string `json:"base_url"`
		APIKey     string `json:"api_key"`
	}
	if !decodeCPJSON(w, r, &req, 16<<10) {
		return
	}
	kind := strings.TrimSpace(req.Kind)
	baseURL := strings.TrimSpace(req.BaseURL)
	apiKey := strings.TrimSpace(req.APIKey)
	storedKey := ""
	storedBaseURL := ""
	storedKind := ""

	if rawID := strings.TrimSpace(req.ProviderID); rawID != "" {
		parsedID, err := uuid.Parse(rawID)
		if err != nil {
			writeCPError(w, cpBadRequest("Invalid provider_id"))
			return
		}
		conn, err := s.st.GetProviderConnection(r.Context(), parsedID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				writeCPError(w, cpNotFound("Provider connection not found"))
				return
			}
			writeCPError(w, err)
			return
		}
		if kind == "" {
			kind = conn.Kind
		}
		if baseURL == "" {
			baseURL = conn.BaseURL
		}
		storedBaseURL = strings.TrimRight(conn.BaseURL, "/")
		storedKind = conn.Kind
		if conn.APIKeyCiphertext != "" {
			if s.secrets == nil {
				writeCPError(w, &cpError{status: http.StatusServiceUnavailable, msg: "provider key encryption is not configured; set MOORCTL_SECRET_KEY"})
				return
			}
			plain, err := s.secrets.Open(conn.APIKeyCiphertext)
			if err != nil {
				writeCPError(w, &cpError{status: http.StatusUnprocessableEntity, msg: "the saved API key could not be decrypted; re-save it"})
				return
			}
			storedKey = plain
		}
	}
	kind, err := validateProviderKind(kind)
	if err != nil {
		writeCPError(w, err)
		return
	}
	baseURL, err = validateProviderBaseURL(baseURL)
	if err != nil {
		writeCPError(w, err)
		return
	}
	if apiKey == "" {
		// The saved key is only reused for the connection it belongs to. If the
		// form overrides the base URL or protocol, a key must be entered
		// explicitly so a stored secret is never sent to a different endpoint.
		if storedKey != "" && strings.TrimRight(baseURL, "/") == storedBaseURL && kind == storedKind {
			apiKey = storedKey
		}
	} else if apiKey, err = validateProviderAPIKey(apiKey); err != nil {
		writeCPError(w, err)
		return
	}
	client := agent.NewLLMClient(kind, baseURL, apiKey, 15*time.Second)
	models, err := client.ListModels(r.Context())
	if err != nil {
		writeErr(w, http.StatusBadGateway, "could not list models: "+err.Error())
		return
	}
	if len(models) > maxProviderModels {
		models = models[:maxProviderModels]
	}
	writeOK(w, map[string]any{"models": models})
}
