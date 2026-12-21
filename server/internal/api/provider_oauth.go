package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/moorctl/moorctl/internal/agent"
	"github.com/moorctl/moorctl/internal/store"
)

const (
	defaultOpenRouterAuthURL = "https://openrouter.ai/api/v1/auth/keys"
	defaultOpenRouterAPIBase = "https://openrouter.ai/api/v1"
)

// localProviderTarget is one well-known local OpenAI-compatible server that
// moorCtlr can detect automatically (no API key required).
type localProviderTarget struct {
	Preset  string
	Name    string
	BaseURL string
}

var localProviderTargets = []localProviderTarget{
	{Preset: "ollama", Name: "Ollama (local)", BaseURL: "http://127.0.0.1:11434/v1"},
	{Preset: "lmstudio", Name: "LM Studio (local)", BaseURL: "http://127.0.0.1:1234/v1"},
	{Preset: "vllm", Name: "vLLM (local)", BaseURL: "http://127.0.0.1:8000/v1"},
	{Preset: "llamacpp", Name: "llama.cpp (local)", BaseURL: "http://127.0.0.1:8081/v1"},
}

type localProviderCandidate struct {
	Preset           string   `json:"preset"`
	Name             string   `json:"name"`
	Kind             string   `json:"kind"`
	BaseURL          string   `json:"base_url"`
	Models           []string `json:"models"`
	DefaultModel     string   `json:"default_model"`
	AlreadyConnected bool     `json:"already_connected"`
}

// filterValidModelIDs keeps ids that satisfy the connection model-id rules,
// de-duplicated, capped at limit (0 = unlimited).
func filterValidModelIDs(raw []string, limit int) []string {
	out := make([]string, 0, len(raw))
	seen := map[string]bool{}
	for _, r := range raw {
		m := strings.TrimSpace(r)
		if m == "" || seen[m] || len(m) > maxProviderModelLen || !providerModelRe.MatchString(m) {
			continue
		}
		seen[m] = true
		out = append(out, m)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}

func containsModel(list []string, model string) bool {
	for _, m := range list {
		if m == model {
			return true
		}
	}
	return false
}

// moveModelToFront returns the list with model first, dropping duplicates.
func moveModelToFront(list []string, model string) []string {
	out := make([]string, 0, len(list))
	out = append(out, model)
	for _, m := range list {
		if m != model {
			out = append(out, m)
		}
	}
	return out
}

func normalizeLocalBaseURL(raw string) string {
	u := strings.ToLower(strings.TrimRight(strings.TrimSpace(raw), "/"))
	u = strings.Replace(u, "://localhost", "://127.0.0.1", 1)
	return u
}

func uniqueProviderName(existing []store.ProviderConnection, base string) string {
	taken := map[string]bool{}
	for _, c := range existing {
		taken[strings.ToLower(strings.TrimSpace(c.Name))] = true
	}
	if !taken[strings.ToLower(base)] {
		return base
	}
	for i := 2; i < 1000; i++ {
		candidate := fmt.Sprintf("%s %d", base, i)
		if !taken[strings.ToLower(candidate)] {
			return candidate
		}
	}
	return fmt.Sprintf("%s %s", base, uuid.NewString()[:8])
}

// handleDiscoverLocalProviders probes well-known local OpenAI-compatible
// servers (Ollama, LM Studio, vLLM, llama.cpp) on loopback and returns those
// that answered, with their model lists. Fixed targets only: no user input is
// dialed, and the short timeout keeps the dialog responsive.
func (s *Server) handleDiscoverLocalProviders(w http.ResponseWriter, r *http.Request) {
	existing, err := s.st.ListProviderConnections(r.Context())
	if err != nil {
		writeCPError(w, err)
		return
	}
	connected := map[string]bool{}
	for _, c := range existing {
		connected[normalizeLocalBaseURL(c.BaseURL)] = true
	}

	results := make([]*localProviderCandidate, len(localProviderTargets))
	var wg sync.WaitGroup
	for i, target := range localProviderTargets {
		wg.Add(1)
		go func(i int, target localProviderTarget) {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(r.Context(), 1200*time.Millisecond)
			defer cancel()
			client := agent.NewLLMClient(agent.KindOpenAICompatible, target.BaseURL, "", time.Second)
			models, lerr := client.ListModels(ctx)
			if lerr != nil {
				return
			}
			valid := filterValidModelIDs(models, maxProviderModels)
			cand := &localProviderCandidate{
				Preset: target.Preset, Name: target.Name, Kind: agent.KindOpenAICompatible, BaseURL: target.BaseURL,
				Models: valid, AlreadyConnected: connected[normalizeLocalBaseURL(target.BaseURL)],
			}
			if len(valid) > 0 {
				cand.DefaultModel = valid[0]
			}
			results[i] = cand
		}(i, target)
	}
	wg.Wait()

	out := make([]localProviderCandidate, 0, len(results))
	for _, c := range results {
		if c != nil {
			out = append(out, *c)
		}
	}
	writeOK(w, map[string]any{"candidates": out})
}

// handleOpenRouterOAuthExchange exchanges an OpenRouter OAuth PKCE
// authorization code for a user-controlled API key, stores it encrypted and
// creates an OpenRouter provider connection. The key is never returned.
func (s *Server) handleOpenRouterOAuthExchange(w http.ResponseWriter, r *http.Request) {
	actx := authFrom(r.Context())
	var req struct {
		Code         string `json:"code"`
		CodeVerifier string `json:"code_verifier"`
	}
	if !decodeCPJSON(w, r, &req, 8<<10) {
		return
	}
	code := strings.TrimSpace(req.Code)
	verifier := strings.TrimSpace(req.CodeVerifier)
	if code == "" || len(code) > 500 {
		writeCPError(w, cpBadRequest("code is required"))
		return
	}
	if verifier == "" || len(verifier) > 200 {
		writeCPError(w, cpBadRequest("code_verifier is required"))
		return
	}

	authURL := strings.TrimSpace(s.cfg.OpenRouterAuthURL)
	if authURL == "" {
		authURL = defaultOpenRouterAuthURL
	}
	if u, err := url.Parse(authURL); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		writeCPError(w, &cpError{status: http.StatusInternalServerError, msg: "OpenRouter OAuth endpoint is misconfigured"})
		return
	}
	apiBase := strings.TrimSpace(s.cfg.OpenRouterAPIBaseURL)
	if apiBase == "" {
		apiBase = defaultOpenRouterAPIBase
	}
	apiBase, err := validateProviderBaseURL(apiBase)
	if err != nil {
		writeCPError(w, &cpError{status: http.StatusInternalServerError, msg: "OpenRouter API base URL is misconfigured"})
		return
	}

	payload, _ := json.Marshal(map[string]string{
		"code": code, "code_verifier": verifier, "code_challenge_method": "S256",
	})
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, authURL, bytes.NewReader(payload))
	if err != nil {
		writeCPError(w, &cpError{status: http.StatusBadGateway, msg: "could not build the OpenRouter authorization request"})
		return
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(httpReq)
	if err != nil {
		writeCPError(w, &cpError{status: http.StatusBadGateway, msg: "could not reach OpenRouter to exchange the authorization code"})
		return
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		writeCPError(w, &cpError{status: http.StatusBadGateway, msg: "OpenRouter authorization failed: " + openRouterErrorText(raw, resp.StatusCode)})
		return
	}
	var out struct {
		Key string `json:"key"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		writeCPError(w, &cpError{status: http.StatusBadGateway, msg: "OpenRouter returned an unexpected response"})
		return
	}
	key := strings.TrimSpace(out.Key)
	if key == "" || len(key) > 500 || strings.ContainsAny(key, "\r\n") {
		writeCPError(w, &cpError{status: http.StatusBadGateway, msg: "OpenRouter did not return a usable API key"})
		return
	}

	// Best-effort model discovery so the connection has models immediately; the
	// connection is still created if the list call fails.
	models := []string{}
	mctx, mcancel := context.WithTimeout(r.Context(), 10*time.Second)
	if discovered, derr := agent.NewLLMClient(agent.KindOpenAICompatible, apiBase, key, 10*time.Second).ListModels(mctx); derr == nil {
		models = filterValidModelIDs(discovered, maxProviderModels)
	}
	mcancel()
	defaultModel := ""
	if len(models) > 0 {
		if containsModel(models, "openrouter/auto") {
			defaultModel = "openrouter/auto"
		} else {
			defaultModel = models[0]
		}
		models = moveModelToFront(models, defaultModel)
	}

	ciphertext, hint, err := s.sealProviderKey(key)
	if err != nil {
		writeCPError(w, err)
		return
	}
	existing, err := s.st.ListProviderConnections(r.Context())
	if err != nil {
		writeCPError(w, err)
		return
	}
	name := uniqueProviderName(existing, "OpenRouter")
	created, err := s.st.CreateProviderConnection(r.Context(), store.ProviderConnection{
		Name: name, Kind: agent.KindOpenAICompatible, BaseURL: apiBase, APIKeyCiphertext: ciphertext, APIKeyHint: hint,
		Models: models, DefaultModel: defaultModel, IsDefault: len(existing) == 0,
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

// openRouterErrorText extracts a bounded, human-readable error from an
// OpenRouter error response.
func openRouterErrorText(raw []byte, status int) string {
	var parsed struct {
		Error   json.RawMessage `json:"error"`
		Message string          `json:"message"`
	}
	msg := ""
	if err := json.Unmarshal(raw, &parsed); err == nil {
		if len(parsed.Error) > 0 {
			var obj struct {
				Message string `json:"message"`
			}
			var str string
			if json.Unmarshal(parsed.Error, &obj) == nil && strings.TrimSpace(obj.Message) != "" {
				msg = obj.Message
			} else if json.Unmarshal(parsed.Error, &str) == nil && strings.TrimSpace(str) != "" {
				msg = str
			}
		}
		if msg == "" {
			msg = strings.TrimSpace(parsed.Message)
		}
	}
	if msg == "" {
		msg = http.StatusText(status)
	}
	msg = strings.Join(strings.Fields(msg), " ")
	if len(msg) > 300 {
		msg = msg[:300] + "…"
	}
	return msg
}
