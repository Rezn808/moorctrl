package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/moorctl/moorctl/internal/agent"
	"github.com/moorctl/moorctl/internal/agent/tools"
	"github.com/moorctl/moorctl/internal/api"
	"github.com/moorctl/moorctl/internal/auth"
	"github.com/moorctl/moorctl/internal/config"
	"github.com/moorctl/moorctl/internal/messaging"
	"github.com/moorctl/moorctl/internal/secret"
	"github.com/moorctl/moorctl/internal/store"
	"github.com/moorctl/moorctl/internal/toolconn"
)

func newTestRuntimeServer(t *testing.T, e *testEnv, cfg *config.Config) *httptest.Server {
	t.Helper()
	tokens := auth.NewTokenService(cfg.JWTSecret, cfg.TokenTTL)
	rec := store.NewRecorder(e.st.DB)
	box, err := secret.NewBox("integration-test-secret-key-material")
	if err != nil {
		t.Fatal(err)
	}
	env := agent.ProviderEnv{Kind: agent.KindOpenAICompatible, BaseURL: cfg.LLMBaseURL, APIKey: cfg.LLMAPIKey, Model: cfg.LLMModel, Timeout: cfg.LLMTimeout}
	runner := agent.NewRunner(e.st, rec, tools.DefaultRegistry(), env, box, cfg.MaxAgentIterations).WithMessaging(messaging.New(e.st)).WithDynamicTools(toolconn.New(e.st, box))
	httpServer := httptest.NewServer(api.New(cfg, e.st, tokens, runner, box).Router())
	t.Cleanup(httpServer.Close)
	return httpServer
}

func TestProviderAutoDiscoveryOnCreate(t *testing.T) {
	e := newTestEnv(t)
	token := e.login("admin@moorctl.test", "super-secret-pass")

	autoFake := &fakeLLM{apiKey: "auto-key", models: []string{"auto-model-a", "auto-model-b"}}
	autoServer := httptest.NewServer(http.HandlerFunc(autoFake.handler))
	t.Cleanup(autoServer.Close)

	status, resp := e.do(http.MethodPost, "/api/admin/agent/providers", token, map[string]any{
		"name": "Auto discovered", "kind": "openai-compatible",
		"base_url": autoServer.URL + "/v1", "api_key": "auto-key", "auto_discover": true,
	})
	if status != http.StatusCreated {
		t.Fatalf("create with auto_discover = %d %v", status, resp)
	}
	provider := mustObject(t, resp, "provider")
	if provider["default_model"] != "auto-model-a" {
		t.Fatalf("auto discovery should pick the first model as default, got %v", provider["default_model"])
	}
	models, _ := provider["models"].([]any)
	if len(models) != 2 || models[0] != "auto-model-a" || models[1] != "auto-model-b" {
		t.Fatalf("auto discovery should populate models, got %v", provider["models"])
	}

	// Explicit models win; auto_discover must not overwrite them.
	status, resp = e.do(http.MethodPost, "/api/admin/agent/providers", token, map[string]any{
		"name": "Explicit models", "kind": "openai-compatible",
		"base_url": autoServer.URL + "/v1", "api_key": "auto-key",
		"models": []string{"manual-model"}, "default_model": "manual-model", "auto_discover": true,
	})
	if status != http.StatusCreated {
		t.Fatalf("create with explicit models = %d %v", status, resp)
	}
	provider = mustObject(t, resp, "provider")
	if provider["default_model"] != "manual-model" {
		t.Fatalf("explicit default model must be preserved, got %v", provider["default_model"])
	}
	if models, _ := provider["models"].([]any); len(models) != 1 || models[0] != "manual-model" {
		t.Fatalf("explicit models must be preserved, got %v", provider["models"])
	}

	// Unreachable provider: auto discovery fails softly and the connection is still created.
	status, resp = e.do(http.MethodPost, "/api/admin/agent/providers", token, map[string]any{
		"name": "Unreachable", "kind": "openai-compatible",
		"base_url": "http://127.0.0.1:1/v1", "auto_discover": true,
	})
	if status != http.StatusCreated {
		t.Fatalf("create with failing auto discovery = %d %v", status, resp)
	}
}

func TestOpenRouterOAuthExchange(t *testing.T) {
	e := newTestEnv(t)

	orFake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/auth/keys":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["code"] != "good-code" || body["code_verifier"] != "good-verifier" || body["code_challenge_method"] != "S256" {
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"error":{"message":"Invalid code or code_verifier"}}`))
				return
			}
			_, _ = w.Write([]byte(`{"key":"or-secret-test-key-1234"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/models":
			if r.Header.Get("Authorization") != "Bearer or-secret-test-key-1234" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":"bad key"}`))
				return
			}
			_, _ = w.Write([]byte(`{"data":[{"id":"~weird/model"},{"id":"openai/gpt-4o-mini"},{"id":"openrouter/auto"},{"id":"meta/llama-3.1"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(orFake.Close)

	cfg := &config.Config{
		AppEnv: "test", DatabaseURL: "unused", JWTSecret: "integration-test-secret-value",
		SecretKeySource: "dedicated", TokenTTL: time.Hour, AllowedOrigins: []string{"http://localhost:3000"},
		LLMBaseURL: "https://api.openai.com/v1", LLMModel: "gpt-4o-mini", LLMTimeout: 10 * time.Second, MaxAgentIterations: 4,
		WorkerEnabled: true, WorkerIntervalSeconds: 5, ProviderProbeIntervalSeconds: 900,
		OpenRouterAuthURL: orFake.URL + "/api/v1/auth/keys", OpenRouterAPIBaseURL: orFake.URL + "/api/v1",
	}
	orServer := newTestRuntimeServer(t, e, cfg)

	status, login := testJSONRequest(t, orServer, http.MethodPost, "/api/auth/login", "", map[string]any{
		"email": "admin@moorctl.test", "password": "super-secret-pass",
	})
	if status != http.StatusOK {
		t.Fatalf("login = %d %v", status, login)
	}
	token := login["token"].(string)

	// Invalid verifier surfaces the upstream error without creating anything.
	status, bad := testJSONRequest(t, orServer, http.MethodPost, "/api/admin/agent/providers/oauth/openrouter", token, map[string]any{
		"code": "good-code", "code_verifier": "wrong-verifier",
	})
	if status != http.StatusBadGateway || !strings.Contains(bad["error"].(string), "Invalid code or code_verifier") {
		t.Fatalf("invalid verifier = %d %v", status, bad)
	}
	status, _ = testJSONRequest(t, orServer, http.MethodPost, "/api/admin/agent/providers/oauth/openrouter", token, map[string]any{"code": "good-code"})
	if status != http.StatusBadRequest {
		t.Fatalf("missing verifier = %d, want 400", status)
	}

	// Valid exchange creates the first connection as default with openrouter/auto.
	status, resp := testJSONRequest(t, orServer, http.MethodPost, "/api/admin/agent/providers/oauth/openrouter", token, map[string]any{
		"code": "good-code", "code_verifier": "good-verifier",
	})
	if status != http.StatusCreated {
		t.Fatalf("oauth exchange = %d %v", status, resp)
	}
	if strings.Contains(mustJSON(t, resp), "or-secret-test-key-1234") {
		t.Fatal("oauth exchange response leaked the API key")
	}
	provider := mustObject(t, resp, "provider")
	if provider["name"] != "OpenRouter" || provider["kind"] != "openai-compatible" || provider["base_url"] != orFake.URL+"/api/v1" {
		t.Fatalf("unexpected provider: %v", provider)
	}
	if provider["has_api_key"] != true || provider["is_default"] != true || provider["default_model"] != "openrouter/auto" {
		t.Fatalf("unexpected oauth provider flags: %v", provider)
	}
	models, _ := provider["models"].([]any)
	if len(models) != 3 || models[0] != "openrouter/auto" {
		t.Fatalf("expected 3 valid models with openrouter/auto first, got %v", provider["models"])
	}
	for _, m := range models {
		if m == "~weird/model" {
			t.Fatal("invalid model id should be filtered out")
		}
	}

	// A second exchange gets a unique name and is not default.
	status, resp = testJSONRequest(t, orServer, http.MethodPost, "/api/admin/agent/providers/oauth/openrouter", token, map[string]any{
		"code": "good-code", "code_verifier": "good-verifier",
	})
	if status != http.StatusCreated {
		t.Fatalf("second oauth exchange = %d %v", status, resp)
	}
	provider = mustObject(t, resp, "provider")
	if provider["name"] != "OpenRouter 2" || provider["is_default"] != false {
		t.Fatalf("second connection should be OpenRouter 2 and not default: %v", provider)
	}

	// Listing never exposes the key; audit has provider.create entries.
	status, list := testJSONRequest(t, orServer, http.MethodGet, "/api/admin/agent/providers", token, nil)
	if status != http.StatusOK || strings.Contains(mustJSON(t, list), "or-secret-test-key-1234") {
		t.Fatalf("provider list = %d (or leaked key)", status)
	}
	if providers, _ := list["providers"].([]any); len(providers) != 2 {
		t.Fatalf("expected 2 providers, got %v", list["providers"])
	}
	status, audit := testJSONRequest(t, orServer, http.MethodGet, "/api/admin/agent/audit?limit=20", token, nil)
	if status != http.StatusOK {
		t.Fatalf("audit = %d %v", status, audit)
	}
	entries, _ := audit["entries"].([]any)
	creates := 0
	for _, raw := range entries {
		entry, _ := raw.(map[string]any)
		if entry["action"] == "provider.create" && entry["target_type"] == "provider_connection" {
			creates++
			if strings.Contains(mustJSON(t, entry), "or-secret-test-key-1234") {
				t.Fatal("audit entry leaked the API key")
			}
		}
	}
	if creates != 2 {
		t.Fatalf("expected 2 provider.create audit entries, got %d", creates)
	}
}
