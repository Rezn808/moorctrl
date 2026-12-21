package api_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/moorctl/moorctl/internal/agent"
	"github.com/moorctl/moorctl/internal/agent/tools"
	"github.com/moorctl/moorctl/internal/api"
	"github.com/moorctl/moorctl/internal/auth"
	"github.com/moorctl/moorctl/internal/config"
	"github.com/moorctl/moorctl/internal/secret"
	"github.com/moorctl/moorctl/internal/store"
)

// TestRuntimeIdentityWithoutUsableFallback verifies that an unconfigured
// environment fallback (no stored connection, no API key, api.openai.com)
// does not advertise a concrete fallback model as the active runtime default.
func TestRuntimeIdentityWithoutUsableFallback(t *testing.T) {
	e := newTestEnv(t)

	cfg := &config.Config{
		AppEnv: "test", DatabaseURL: "unused", JWTSecret: "integration-test-secret-value",
		SecretKeySource: "dedicated", TokenTTL: time.Hour, AllowedOrigins: []string{"http://localhost:3000"},
		LLMBaseURL: "https://api.openai.com/v1", LLMAPIKey: "", LLMModel: "gpt-4o-mini",
		LLMTimeout: 10 * time.Second, MaxAgentIterations: 4,
		WorkerEnabled: true, WorkerIntervalSeconds: 5, ProviderProbeIntervalSeconds: 900,
	}
	tokens := auth.NewTokenService(cfg.JWTSecret, cfg.TokenTTL)
	rec := store.NewRecorder(e.st.DB)
	box, err := secret.NewBox("integration-test-secret-key-material")
	if err != nil {
		t.Fatal(err)
	}
	env := agent.ProviderEnv{Kind: agent.KindOpenAICompatible, BaseURL: cfg.LLMBaseURL, Model: cfg.LLMModel, Timeout: cfg.LLMTimeout}
	runner := agent.NewRunner(e.st, rec, tools.DefaultRegistry(), env, box, cfg.MaxAgentIterations)
	httpServer := httptest.NewServer(api.New(cfg, e.st, tokens, runner, box).Router())
	t.Cleanup(httpServer.Close)

	status, login := testJSONRequest(t, httpServer, http.MethodPost, "/api/auth/login", "", map[string]any{
		"email": "admin@moorctl.test", "password": "super-secret-pass",
	})
	if status != http.StatusOK {
		t.Fatalf("login = %d %v", status, login)
	}
	token, _ := login["token"].(string)
	if token == "" {
		t.Fatalf("login returned no token: %v", login)
	}

	status, cp := testJSONRequest(t, httpServer, http.MethodGet, "/api/admin/agent/control-plane", token, nil)
	if status != http.StatusOK {
		t.Fatalf("control-plane = %d %v", status, cp)
	}
	runtime := mustObject(t, cp, "runtime")
	if runtime["llm_configured"] != false || runtime["from_environment"] != true || runtime["providers_count"].(float64) != 0 {
		t.Fatalf("unexpected unconfigured runtime flags: %v", runtime)
	}
	if runtime["model"] != "" {
		t.Fatalf("unconfigured fallback must not advertise a model, got %v", runtime["model"])
	}
	if runtime["connection_name"] != "Environment" || runtime["provider"] != "openai-compatible" {
		t.Fatalf("unexpected unconfigured runtime identity: %v", runtime)
	}

	status, cfgResp := testJSONRequest(t, httpServer, http.MethodGet, "/api/admin/agent/config", token, nil)
	if status != http.StatusOK {
		t.Fatalf("config = %d %v", status, cfgResp)
	}
	fallback := mustObject(t, cfgResp, "model_fallback")
	if fallback["configured"] != false || fallback["has_api_key"] != false || fallback["model"] != "gpt-4o-mini" {
		t.Fatalf("config should still report raw env fallback values: %v", fallback)
	}
}

func testJSONRequest(t *testing.T, server *httptest.Server, method, path, token string, body any) (int, map[string]any) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(encoded)
	}
	req, err := http.NewRequest(method, server.URL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	out := map[string]any{}
	if len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("%s %s: non-JSON response (%d): %s", method, path, resp.StatusCode, string(raw))
		}
	}
	return resp.StatusCode, out
}
