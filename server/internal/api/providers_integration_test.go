package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/moorctl/moorctl/internal/secret"
)

// ── Fake Anthropic Messages API ─────────────────────────────────────────────

type capturedAnthropicRequest struct {
	Path          string
	APIKeyHeader  string
	VersionHeader string
	Model         string
	MaxTokens     int
	System        string
	Messages      []map[string]any
	Tools         []map[string]any
}

type fakeAnthropic struct {
	mu       sync.Mutex
	requests []capturedAnthropicRequest
	apiKey   string
	models   []string
}

func (f *fakeAnthropic) recent() []capturedAnthropicRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]capturedAnthropicRequest{}, f.requests...)
}

func (f *fakeAnthropic) handler(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("x-api-key") != f.apiKey {
		http.Error(w, `{"type":"error","error":{"type":"authentication_error","message":"invalid x-api-key"}}`, http.StatusUnauthorized)
		return
	}
	writeJSON := func(v any) { _ = json.NewEncoder(w).Encode(v) }

	if r.Method == http.MethodGet && (r.URL.Path == "/v1/models" || r.URL.Path == "/v1/v1/models") {
		f.mu.Lock()
		f.requests = append(f.requests, capturedAnthropicRequest{
			Path: r.URL.Path, APIKeyHeader: r.Header.Get("x-api-key"), VersionHeader: r.Header.Get("anthropic-version"),
		})
		models := f.models
		f.mu.Unlock()
		data := []map[string]any{}
		for _, id := range models {
			data = append(data, map[string]any{"id": id, "type": "model"})
		}
		writeJSON(map[string]any{"data": data})
		return
	}
	if r.URL.Path != "/v1/messages" {
		http.NotFound(w, r)
		return
	}
	var req struct {
		Model     string           `json:"model"`
		MaxTokens int              `json:"max_tokens"`
		System    string           `json:"system"`
		Messages  []map[string]any `json:"messages"`
		Tools     []map[string]any `json:"tools"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	f.mu.Lock()
	f.requests = append(f.requests, capturedAnthropicRequest{
		Path: r.URL.Path, APIKeyHeader: r.Header.Get("x-api-key"), VersionHeader: r.Header.Get("anthropic-version"),
		Model: req.Model, MaxTokens: req.MaxTokens, System: req.System, Messages: req.Messages, Tools: req.Tools,
	})
	f.mu.Unlock()

	last := req.Messages[len(req.Messages)-1]
	blocks, _ := last["content"].([]any)
	var lastText, lastToolResult string
	for _, rawBlock := range blocks {
		block, _ := rawBlock.(map[string]any)
		switch block["type"] {
		case "text":
			lastText, _ = block["text"].(string)
		case "tool_result":
			lastToolResult, _ = block["content"].(string)
		}
	}

	if lastToolResult != "" {
		writeJSON(map[string]any{
			"model": req.Model,
			"content": []map[string]any{
				{"type": "text", "text": "Anthropic done: " + lastToolResult},
			},
			"stop_reason": "end_turn",
			"usage":       map[string]any{"input_tokens": 40, "output_tokens": 8},
		})
		return
	}
	if strings.Contains(strings.ToLower(lastText), "remember") {
		writeJSON(map[string]any{
			"model": req.Model,
			"content": []map[string]any{
				{"type": "text", "text": "Sure."},
				{"type": "tool_use", "id": "toolu_01", "name": "store_memory", "input": map[string]any{"key": "preferred_currency", "value": "USD"}},
			},
			"stop_reason": "tool_use",
			"usage":       map[string]any{"input_tokens": 55, "output_tokens": 12},
		})
		return
	}
	writeJSON(map[string]any{
		"model": req.Model,
		"content": []map[string]any{
			{"type": "text", "text": "Anthropic OK: " + lastText},
		},
		"stop_reason": "end_turn",
		"usage":       map[string]any{"input_tokens": 30, "output_tokens": 6},
	})
}

// ── The provider connection scenario ────────────────────────────────────────

func TestProviderConnectionsAndRuns(t *testing.T) {
	e := newTestEnv(t)
	token := e.login("admin@moorctl.test", "super-secret-pass")

	const localKey = "sk-connection-secret-1234"
	const rotatedKey = "sk-rotated-secret-5678"
	const anthropicKey = "sk-ant-connection-secret-9999"

	_, overview := e.do(http.MethodGet, "/api/admin/agent/control-plane", token, nil)
	analystID := findAgentByKey(t, overview, "research-analyst")["id"].(string)
	runtime := mustObject(t, overview, "runtime")
	if runtime["providers_count"].(float64) != 0 || runtime["from_environment"] != true || runtime["connection_name"] != "Environment" {
		t.Fatalf("expected environment fallback runtime before connections exist: %v", runtime)
	}

	// Empty provider list advertises the environment fallback.
	status, listResp := e.do(http.MethodGet, "/api/admin/agent/providers", token, nil)
	if status != http.StatusOK || len(mustArray(t, listResp, "providers")) != 0 {
		t.Fatalf("initial providers = %d %v", status, listResp)
	}
	envInfo := mustObject(t, listResp, "env_fallback")
	if envInfo["configured"] != true || envInfo["kind"] != "openai-compatible" || envInfo["model"] != "gpt-4o-mini" || envInfo["has_api_key"] != true {
		t.Fatalf("unexpected env fallback info: %v", envInfo)
	}

	// ── Validation ──────────────────────────────────────────────────────────
	badBodies := []map[string]any{
		{"name": "Bad kind", "kind": "mystery", "base_url": "https://example.com/v1"},
		{"name": "Bad url", "base_url": "ftp://example.com/v1"},
		{"name": "Creds url", "base_url": "https://user:pass@example.com/v1"},
		{"name": "", "base_url": "https://example.com/v1"},
		{"name": "Bad model", "base_url": "https://example.com/v1", "models": []string{"bad model!"}},
		{"name": "Bad default", "base_url": "https://example.com/v1", "default_model": "bad model!"},
		{"name": "Query url", "base_url": "https://example.com/v1?api-version=1"},
	}
	for _, body := range badBodies {
		if status, resp := e.do(http.MethodPost, "/api/admin/agent/providers", token, body); status != http.StatusBadRequest {
			t.Fatalf("expected 400 for %v, got %d %v", body, status, resp)
		}
	}

	// Fake OpenAI-compatible server for the first connection.
	connFake := &fakeLLM{}
	connServer := httptest.NewServer(http.HandlerFunc(connFake.handler))
	t.Cleanup(connServer.Close)

	// ── Create the first connection ─────────────────────────────────────────
	status, createResp := e.do(http.MethodPost, "/api/admin/agent/providers", token, map[string]any{
		"name": "Local vLLM", "kind": "openai-compatible", "base_url": connServer.URL + "/v1/",
		"api_key": localKey, "models": []string{"conn-model-a"}, "default_model": "conn-model-a",
	})
	if status != http.StatusCreated {
		t.Fatalf("create provider = %d %v", status, createResp)
	}
	localProvider := mustObject(t, createResp, "provider")
	localProviderID := localProvider["id"].(string)
	if localProvider["is_default"] != true || localProvider["has_api_key"] != true || localProvider["api_key_hint"] != "…1234" {
		t.Fatalf("unexpected created provider: %v", localProvider)
	}
	if localProvider["base_url"] != connServer.URL+"/v1" {
		t.Fatalf("base_url should be normalized without a trailing slash: %v", localProvider["base_url"])
	}
	if _, leaked := localProvider["api_key"]; leaked {
		t.Fatal("provider responses must never include api_key")
	}
	encodedCreate, _ := json.Marshal(createResp)
	if strings.Contains(string(encodedCreate), localKey) {
		t.Fatal("create response leaked the plaintext API key")
	}
	if status, resp := e.do(http.MethodPost, "/api/admin/agent/providers", token, map[string]any{
		"name": "local vllm", "base_url": "https://example.com/v1",
	}); status != http.StatusConflict {
		t.Fatalf("duplicate provider name = %d; want 409 (%v)", status, resp)
	}

	// The key is encrypted at rest and can be decrypted by the server box.
	var ciphertext string
	if err := e.st.DB.QueryRow(`SELECT api_key_ciphertext FROM agent_provider_connections WHERE id = $1`, localProviderID).Scan(&ciphertext); err != nil {
		t.Fatalf("read ciphertext: %v", err)
	}
	if ciphertext == "" || strings.Contains(ciphertext, localKey) || strings.Contains(ciphertext, "1234") {
		t.Fatalf("stored API key must be encrypted, got %q", ciphertext)
	}
	box, _ := secret.NewBox("integration-test-secret-key-material")
	if plain, err := box.Open(ciphertext); err != nil || plain != localKey {
		t.Fatalf("stored key should decrypt with the server box: %v", err)
	}

	// Audit snapshots must not contain the key.
	_, auditResp := e.do(http.MethodGet, "/api/admin/agent/audit?limit=50", token, nil)
	encodedAudit, _ := json.Marshal(auditResp)
	if strings.Contains(string(encodedAudit), localKey) {
		t.Fatal("audit log leaked the plaintext API key")
	}
	foundCreateAudit := false
	for _, raw := range mustArray(t, auditResp, "entries") {
		if raw.(map[string]any)["action"] == "provider.create" {
			foundCreateAudit = true
		}
	}
	if !foundCreateAudit {
		t.Fatal("expected a provider.create audit entry")
	}

	// Overview runtime reflects the default connection.
	_, overview = e.do(http.MethodGet, "/api/admin/agent/control-plane", token, nil)
	runtime = mustObject(t, overview, "runtime")
	if runtime["connection_name"] != "Local vLLM" || runtime["connection_id"] != localProviderID ||
		runtime["provider"] != "openai-compatible" || runtime["model"] != "conn-model-a" ||
		runtime["llm_configured"] != true || runtime["from_environment"] != false || runtime["providers_count"].(float64) != 1 {
		t.Fatalf("unexpected runtime identity with a stored connection: %v", runtime)
	}

	// ── Model discovery uses the stored key ─────────────────────────────────
	status, discoverResp := e.do(http.MethodPost, "/api/admin/agent/providers/discover", token, map[string]any{"provider_id": localProviderID})
	if status != http.StatusOK {
		t.Fatalf("discover models = %d %v", status, discoverResp)
	}
	discovered := mustArray(t, discoverResp, "models")
	if len(discovered) != 2 || discovered[0] != "conn-model-a" || discovered[1] != "conn-model-b" {
		t.Fatalf("unexpected discovered models: %v", discovered)
	}
	connFake.mu.Lock()
	usedAuth := connFake.lastModelsGet
	connFake.mu.Unlock()
	if usedAuth != "Bearer "+localKey {
		t.Fatalf("model discovery should use the stored key, got auth %q", usedAuth)
	}

	// ── Runs resolve the default connection and default model ───────────────
	status, run1 := e.do(http.MethodPost, "/api/admin/agent/run", token, map[string]any{
		"agent_id": analystID, "prompt": "Say hello through my connection.",
	})
	if status != http.StatusOK {
		t.Fatalf("run via connection = %d %v", status, run1)
	}
	if run1["connection_name"] != "Local vLLM" || run1["connection_id"] != localProviderID ||
		run1["model"] != "conn-model-a" || run1["provider"] != "openai-compatible" {
		t.Fatalf("unexpected run result provider metadata: %v", run1)
	}
	req := connFake.lastRequest()
	if req.Model != "conn-model-a" || req.Auth != "Bearer "+localKey {
		t.Fatalf("provider should receive the connection model and key: model=%q auth=%q", req.Model, req.Auth)
	}

	// Per-run model override.
	status, run2 := e.do(http.MethodPost, "/api/admin/agent/run", token, map[string]any{
		"agent_id": analystID, "prompt": "Use the other model.", "model": "conn-model-b",
	})
	if status != http.StatusOK || run2["model"] != "conn-model-b" {
		t.Fatalf("model override run = %d %v", status, run2)
	}
	if connFake.lastRequest().Model != "conn-model-b" {
		t.Fatalf("provider should receive the overridden model, got %q", connFake.lastRequest().Model)
	}

	// Invalid model id and unknown connection id are rejected.
	if status, _ := e.do(http.MethodPost, "/api/admin/agent/run", token, map[string]any{
		"agent_id": analystID, "prompt": "bad model", "model": "bad model!",
	}); status != http.StatusBadRequest {
		t.Fatalf("invalid model override = %d; want 400", status)
	}
	if status, _ := e.do(http.MethodPost, "/api/admin/agent/run", token, map[string]any{
		"agent_id": analystID, "prompt": "missing connection", "connection_id": uuid.NewString(),
	}); status != http.StatusBadRequest {
		t.Fatalf("unknown connection_id = %d; want 400", status)
	}

	// ── Update: rotate key, change models and default model ─────────────────
	status, updateResp := e.do(http.MethodPatch, "/api/admin/agent/providers/"+localProviderID, token, map[string]any{
		"api_key": rotatedKey, "models": []string{"conn-model-a", "conn-model-b", "conn-model-c"}, "default_model": "conn-model-b",
	})
	if status != http.StatusOK {
		t.Fatalf("rotate provider key = %d %v", status, updateResp)
	}
	updated := mustObject(t, updateResp, "provider")
	if updated["has_api_key"] != true || updated["api_key_hint"] != "…5678" || updated["default_model"] != "conn-model-b" {
		t.Fatalf("unexpected updated provider: %v", updated)
	}
	if strings.Contains(mustJSON(t, updateResp), rotatedKey) || strings.Contains(mustJSON(t, updateResp), localKey) {
		t.Fatal("update response leaked an API key")
	}
	// Discover without an api_key reuses the rotated stored key.
	if status, _ := e.do(http.MethodPost, "/api/admin/agent/providers/discover", token, map[string]any{"provider_id": localProviderID}); status != http.StatusOK {
		t.Fatalf("discover after rotate = %d", status)
	}
	connFake.mu.Lock()
	usedAuth = connFake.lastModelsGet
	connFake.mu.Unlock()
	if usedAuth != "Bearer "+rotatedKey {
		t.Fatalf("discover should use the rotated key, got %q", usedAuth)
	}
	// A stored key is never forwarded to a different base URL supplied in the
	// discovery form; the caller must provide a key explicitly for a new host.
	otherFake := &fakeLLM{}
	otherServer := httptest.NewServer(http.HandlerFunc(otherFake.handler))
	t.Cleanup(otherServer.Close)
	status, otherDiscover := e.do(http.MethodPost, "/api/admin/agent/providers/discover", token, map[string]any{
		"provider_id": localProviderID, "base_url": otherServer.URL + "/v1",
	})
	if status != http.StatusOK {
		t.Fatalf("discover against another base URL = %d %v", status, otherDiscover)
	}
	otherFake.mu.Lock()
	otherAuth := otherFake.lastModelsGet
	otherFake.mu.Unlock()
	if otherAuth != "" {
		t.Fatalf("stored key must not be sent to a different base URL, got auth %q", otherAuth)
	}
	// The agent's default model now resolves to the new connection default.
	if status, run3 := e.do(http.MethodPost, "/api/admin/agent/run", token, map[string]any{
		"agent_id": analystID, "prompt": "Default model after update.",
	}); status != http.StatusOK || run3["model"] != "conn-model-b" {
		t.Fatalf("run after default change = %d %v", status, run3)
	}

	// Clearing the key removes it; discovery then sends no Authorization header.
	if status, resp := e.do(http.MethodPatch, "/api/admin/agent/providers/"+localProviderID, token, map[string]any{"clear_api_key": true}); status != http.StatusOK ||
		mustObject(t, resp, "provider")["has_api_key"] != false || mustObject(t, resp, "provider")["api_key_hint"] != "" {
		t.Fatalf("clear api key = %d %v", status, resp)
	}
	if status, _ := e.do(http.MethodPost, "/api/admin/agent/providers/discover", token, map[string]any{"provider_id": localProviderID}); status != http.StatusOK {
		t.Fatalf("discover after clear = %d", status)
	}
	connFake.mu.Lock()
	usedAuth = connFake.lastModelsGet
	connFake.mu.Unlock()
	if usedAuth != "" {
		t.Fatalf("discover after clearing key should not send Authorization, got %q", usedAuth)
	}
	if status, _ := e.do(http.MethodPatch, "/api/admin/agent/providers/"+localProviderID, token, map[string]any{
		"api_key": "sk-again-0000", "clear_api_key": true,
	}); status != http.StatusBadRequest {
		t.Fatalf("api_key with clear_api_key = %d; want 400", status)
	}

	// default_model is added to the models list when missing.
	status, autoResp := e.do(http.MethodPost, "/api/admin/agent/providers", token, map[string]any{
		"name": "Auto default", "base_url": "https://example.com/v1", "default_model": "auto-model",
	})
	if status != http.StatusCreated {
		t.Fatalf("create auto-default provider = %d %v", status, autoResp)
	}
	autoProvider := mustObject(t, autoResp, "provider")
	autoID := autoProvider["id"].(string)
	if autoProvider["is_default"] != false || len(autoProvider["models"].([]any)) != 1 || autoProvider["models"].([]any)[0] != "auto-model" {
		t.Fatalf("default_model should be added to models: %v", autoProvider)
	}
	if status, _ := e.do(http.MethodDelete, "/api/admin/agent/providers/"+autoID, token, nil); status != http.StatusOK {
		t.Fatalf("delete auto provider = %d", status)
	}
	if status, _ := e.do(http.MethodDelete, "/api/admin/agent/providers/"+autoID, token, nil); status != http.StatusNotFound {
		t.Fatalf("delete missing provider = %d; want 404", status)
	}

	// ── Anthropic connection with native Messages API + tool use ────────────
	anthFake := &fakeAnthropic{apiKey: anthropicKey, models: []string{"claude-test-small", "claude-sonnet-4-test"}}
	anthServer := httptest.NewServer(http.HandlerFunc(anthFake.handler))
	t.Cleanup(anthServer.Close)

	status, anthResp := e.do(http.MethodPost, "/api/admin/agent/providers", token, map[string]any{
		"name": "Anthropic test", "kind": "anthropic", "base_url": anthServer.URL, "api_key": anthropicKey,
		"models": []string{"claude-sonnet-4-test"}, "default_model": "claude-sonnet-4-test",
	})
	if status != http.StatusCreated {
		t.Fatalf("create anthropic provider = %d %v", status, anthResp)
	}
	anthProvider := mustObject(t, anthResp, "provider")
	anthID := anthProvider["id"].(string)
	if anthProvider["kind"] != "anthropic" || anthProvider["is_default"] != false {
		t.Fatalf("unexpected anthropic provider: %v", anthProvider)
	}
	if strings.Contains(mustJSON(t, anthResp), anthropicKey) {
		t.Fatal("create response leaked the anthropic API key")
	}

	// Discover models through the Anthropic models endpoint.
	status, anthModels := e.do(http.MethodPost, "/api/admin/agent/providers/discover", token, map[string]any{"provider_id": anthID})
	if status != http.StatusOK {
		t.Fatalf("anthropic discover = %d %v", status, anthModels)
	}
	modelsList := mustArray(t, anthModels, "models")
	if len(modelsList) != 2 || modelsList[0] != "claude-sonnet-4-test" || modelsList[1] != "claude-test-small" {
		t.Fatalf("unexpected anthropic models: %v", modelsList)
	}
	anthReqs := anthFake.recent()
	if len(anthReqs) != 1 || anthReqs[0].VersionHeader != "2023-06-01" || anthReqs[0].APIKeyHeader != anthropicKey || anthReqs[0].Path != "/v1/models" {
		t.Fatalf("unexpected anthropic models request: %+v", anthReqs)
	}

	// Make Anthropic the default; the first connection loses the flag.
	status, defResp := e.do(http.MethodPatch, "/api/admin/agent/providers/"+anthID, token, map[string]any{"is_default": true})
	if status != http.StatusOK || mustObject(t, defResp, "provider")["is_default"] != true {
		t.Fatalf("set anthropic default = %d %v", status, defResp)
	}
	_, providersResp := e.do(http.MethodGet, "/api/admin/agent/providers", token, nil)
	providers := mustArray(t, providersResp, "providers")
	if len(providers) != 2 || providers[0].(map[string]any)["id"] != anthID || providers[0].(map[string]any)["is_default"] != true || providers[1].(map[string]any)["is_default"] != false {
		t.Fatalf("default provider should be listed first: %v", providers)
	}
	_, overview = e.do(http.MethodGet, "/api/admin/agent/control-plane", token, nil)
	runtime = mustObject(t, overview, "runtime")
	if runtime["provider"] != "anthropic" || runtime["model"] != "claude-sonnet-4-test" || runtime["connection_name"] != "Anthropic test" || runtime["providers_count"].(float64) != 2 {
		t.Fatalf("runtime should reflect the anthropic default: %v", runtime)
	}

	// Run through the Anthropic transport: tool_use → store_memory → tool_result.
	status, run4 := e.do(http.MethodPost, "/api/admin/agent/run", token, map[string]any{
		"agent_id": analystID, "prompt": "Remember that my preferred currency is USD.",
	})
	if status != http.StatusOK {
		t.Fatalf("anthropic run = %d %v", status, run4)
	}
	if run4["provider"] != "anthropic" || run4["connection_name"] != "Anthropic test" || run4["model"] != "claude-sonnet-4-test" {
		t.Fatalf("unexpected anthropic run metadata: %v", run4)
	}
	if !strings.Contains(run4["response"].(string), `Stored fact "preferred_currency"`) {
		t.Fatalf("anthropic run should answer with the tool result: %v", run4["response"])
	}
	anthropicCalls := mustArray(t, run4, "tool_calls")
	if len(anthropicCalls) != 1 || anthropicCalls[0].(map[string]any)["name"] != "store_memory" || anthropicCalls[0].(map[string]any)["ok"] != true {
		t.Fatalf("unexpected anthropic tool calls: %v", anthropicCalls)
	}
	if run4["tokens_in"].(float64) != 95 || run4["tokens_out"].(float64) != 20 || run4["cost_usd"].(float64) <= 0 {
		t.Fatalf("unexpected anthropic usage/cost: in=%v out=%v cost=%v", run4["tokens_in"], run4["tokens_out"], run4["cost_usd"])
	}

	anthReqs = anthFake.recent()
	if len(anthReqs) != 3 {
		t.Fatalf("expected 2 /v1/messages calls after the models call, got %d", len(anthReqs))
	}
	firstMsg := anthReqs[1]
	if firstMsg.Path != "/v1/messages" || firstMsg.APIKeyHeader != anthropicKey || firstMsg.VersionHeader != "2023-06-01" ||
		firstMsg.Model != "claude-sonnet-4-test" || firstMsg.MaxTokens != 1500 {
		t.Fatalf("unexpected anthropic messages request metadata: %+v", firstMsg)
	}
	if !strings.Contains(firstMsg.System, "You are Analyst, an AI agent registered in moorCtlr") {
		t.Fatalf("anthropic system prompt missing agent identity: %.120q", firstMsg.System)
	}
	toolFound := false
	for _, tool := range firstMsg.Tools {
		if tool["name"] == "store_memory" {
			toolFound = true
			if _, ok := tool["input_schema"].(map[string]any); !ok {
				t.Fatalf("anthropic tool should carry input_schema: %v", tool)
			}
		}
	}
	if !toolFound {
		t.Fatalf("anthropic request should offer store_memory: %v", firstMsg.Tools)
	}
	secondMsg := anthReqs[2]
	// The conversation history replays earlier turns in this session, so the
	// tool_use assistant message and its tool_result user reply are the last two.
	if len(secondMsg.Messages) < 3 {
		t.Fatalf("expected replayed history plus assistant/tool_result messages, got %d: %v", len(secondMsg.Messages), secondMsg.Messages)
	}
	if secondMsg.Messages[0]["role"] != "user" || secondMsg.Messages[len(secondMsg.Messages)-1]["role"] != "user" || secondMsg.Messages[len(secondMsg.Messages)-2]["role"] != "assistant" {
		t.Fatalf("anthropic messages must alternate user/assistant and end with the tool result: %v", secondMsg.Messages)
	}
	assistantMsg := secondMsg.Messages[len(secondMsg.Messages)-2]
	assistantBlocks, _ := assistantMsg["content"].([]any)
	sawToolUse := false
	for _, rawBlock := range assistantBlocks {
		block, _ := rawBlock.(map[string]any)
		if block["type"] == "tool_use" && block["name"] == "store_memory" && block["id"] == "toolu_01" {
			input, _ := block["input"].(map[string]any)
			if input["key"] == "preferred_currency" && input["value"] == "USD" {
				sawToolUse = true
			}
		}
	}
	if !sawToolUse {
		t.Fatalf("anthropic assistant tool_use block missing: %v", assistantBlocks)
	}
	toolMsg := secondMsg.Messages[len(secondMsg.Messages)-1]
	toolBlocks, _ := toolMsg["content"].([]any)
	sawResult := false
	for _, rawBlock := range toolBlocks {
		block, _ := rawBlock.(map[string]any)
		if block["type"] == "tool_result" && block["tool_use_id"] == "toolu_01" {
			text, _ := block["content"].(string)
			if strings.Contains(text, `Stored fact "preferred_currency"`) {
				sawResult = true
			}
		}
	}
	if !sawResult {
		t.Fatalf("anthropic tool_result block missing: %v", toolBlocks)
	}

	// Anthropic without a key is unusable and fails closed.
	status, noKeyResp := e.do(http.MethodPost, "/api/admin/agent/providers", token, map[string]any{
		"name": "Anthropic keyless", "kind": "anthropic", "base_url": anthServer.URL,
		"models": []string{"claude-sonnet-4-test"}, "default_model": "claude-sonnet-4-test",
	})
	if status != http.StatusCreated {
		t.Fatalf("create keyless anthropic provider = %d %v", status, noKeyResp)
	}
	keylessID := mustObject(t, noKeyResp, "provider")["id"].(string)
	if status, resp := e.do(http.MethodPost, "/api/admin/agent/run", token, map[string]any{
		"agent_id": analystID, "connection_id": keylessID, "prompt": "hello",
	}); status != http.StatusServiceUnavailable || !strings.Contains(resp["error"].(string), "API key missing") {
		t.Fatalf("keyless anthropic run = %d %v; want 503 with API key hint", status, resp)
	}
	// Discovery for a keyless anthropic connection fails cleanly too.
	if status, _ := e.do(http.MethodPost, "/api/admin/agent/providers/discover", token, map[string]any{"provider_id": keylessID}); status != http.StatusBadGateway {
		t.Fatalf("keyless anthropic discover = %d; want 502", status)
	}
	if status, _ := e.do(http.MethodDelete, "/api/admin/agent/providers/"+keylessID, token, nil); status != http.StatusOK {
		t.Fatalf("delete keyless provider = %d", status)
	}

	// Explicit connection selection overrides the default (Anthropic).
	status, run5 := e.do(http.MethodPost, "/api/admin/agent/run", token, map[string]any{
		"agent_id": analystID, "connection_id": localProviderID, "prompt": "Use the explicit connection.",
	})
	if status != http.StatusOK || run5["connection_name"] != "Local vLLM" || run5["model"] != "conn-model-b" || run5["provider"] != "openai-compatible" {
		t.Fatalf("explicit connection run = %d %v", status, run5)
	}
	if connFake.lastRequest().Model != "conn-model-b" {
		t.Fatalf("explicit connection should use its default model: %q", connFake.lastRequest().Model)
	}

	// Traces must never contain API keys.
	_, tracesResp := e.do(http.MethodGet, "/api/admin/agent/traces?limit=5", token, nil)
	for _, raw := range mustArray(t, tracesResp, "traces") {
		traceID := raw.(map[string]any)["trace_id"].(string)
		_, detail := e.do(http.MethodGet, "/api/admin/agent/traces/"+traceID, token, nil)
		encoded := mustJSON(t, detail)
		for _, secretValue := range []string{localKey, rotatedKey, anthropicKey} {
			if strings.Contains(encoded, secretValue) {
				t.Fatalf("trace %s leaked an API key", traceID)
			}
		}
	}

	// ── Deleting the default promotes the remaining connection ──────────────
	if status, _ := e.do(http.MethodDelete, "/api/admin/agent/providers/"+anthID, token, nil); status != http.StatusOK {
		t.Fatalf("delete anthropic provider = %d", status)
	}
	_, providersResp = e.do(http.MethodGet, "/api/admin/agent/providers", token, nil)
	providers = mustArray(t, providersResp, "providers")
	if len(providers) != 1 || providers[0].(map[string]any)["id"] != localProviderID || providers[0].(map[string]any)["is_default"] != true {
		t.Fatalf("deleting the default should promote the remaining connection: %v", providers)
	}

	// Deleting the last connection falls back to the environment provider.
	if status, _ := e.do(http.MethodDelete, "/api/admin/agent/providers/"+localProviderID, token, nil); status != http.StatusOK {
		t.Fatalf("delete local provider = %d", status)
	}
	_, overview = e.do(http.MethodGet, "/api/admin/agent/control-plane", token, nil)
	runtime = mustObject(t, overview, "runtime")
	if runtime["providers_count"].(float64) != 0 || runtime["from_environment"] != true || runtime["connection_name"] != "Environment" || runtime["llm_configured"] != true {
		t.Fatalf("runtime should fall back to the environment provider: %v", runtime)
	}
	status, run6 := e.do(http.MethodPost, "/api/admin/agent/run", token, map[string]any{
		"agent_id": analystID, "prompt": "Back to the environment provider.",
	})
	if status != http.StatusOK || run6["connection_name"] != "Environment" || run6["provider"] != "openai-compatible" || run6["model"] != "gpt-4o-mini" {
		t.Fatalf("environment fallback run = %d %v", status, run6)
	}
	if e.llm.lastRequest().Auth != "Bearer test-llm-key" {
		t.Fatalf("environment fallback should use MOORCTL_LLM_API_KEY: %q", e.llm.lastRequest().Auth)
	}
	if strings.Contains(mustJSON(t, run6), "test-llm-key") {
		t.Fatal("run response leaked the environment API key")
	}

	// ── Delegated operators: providers are read-only without Agent Operations ─
	status, opResp := e.do(http.MethodPost, "/api/admin/operators", token, map[string]any{
		"email": "providers-reader@moorctl.test", "password": "reader-pass-123", "console_permissions": []string{"agent:/policies"},
	})
	if status != http.StatusCreated {
		t.Fatalf("create delegated operator = %d %v", status, opResp)
	}
	readerToken := e.login("providers-reader@moorctl.test", "reader-pass-123")
	if status, _ := e.do(http.MethodGet, "/api/admin/agent/providers", readerToken, nil); status != http.StatusOK {
		t.Fatalf("delegated provider read = %d; want 200", status)
	}
	for _, tc := range []struct {
		method, path string
		body         any
	}{
		{http.MethodPost, "/api/admin/agent/providers", map[string]any{"name": "Nope", "base_url": "https://example.com/v1"}},
		{http.MethodPost, "/api/admin/agent/providers/discover", map[string]any{"kind": "openai-compatible", "base_url": "https://example.com/v1"}},
		{http.MethodPatch, "/api/admin/agent/providers/" + uuid.NewString(), map[string]any{"name": "Nope"}},
		{http.MethodDelete, "/api/admin/agent/providers/" + uuid.NewString(), nil},
	} {
		if status, _ := e.do(tc.method, tc.path, readerToken, tc.body); status != http.StatusForbidden {
			t.Fatalf("delegated %s %s = %d; want 403", tc.method, tc.path, status)
		}
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
