package api_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/moorctl/moorctl/internal/access"
	"github.com/moorctl/moorctl/internal/agent"
	"github.com/moorctl/moorctl/internal/agent/tools"
	"github.com/moorctl/moorctl/internal/api"
	"github.com/moorctl/moorctl/internal/auth"
	"github.com/moorctl/moorctl/internal/config"
	"github.com/moorctl/moorctl/internal/secret"
	"github.com/moorctl/moorctl/internal/store"
	"github.com/moorctl/moorctl/internal/toolconn"
)

// ── Fake OpenAI-compatible provider ─────────────────────────────────────────

type capturedLLMRequest struct {
	Model     string
	ToolNames []string
	Messages  []map[string]any
	Auth      string
}

type fakeLLM struct {
	mu            sync.Mutex
	requests      []capturedLLMRequest
	apiKey        string
	models        []string
	lastModelsGet string
}

func (f *fakeLLM) lastRequest() capturedLLMRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.requests) == 0 {
		return capturedLLMRequest{}
	}
	return f.requests[len(f.requests)-1]
}

func (f *fakeLLM) handler(w http.ResponseWriter, r *http.Request) {
	if f.apiKey != "" && r.Header.Get("Authorization") != "Bearer "+f.apiKey {
		http.Error(w, `{"error":"bad key"}`, http.StatusUnauthorized)
		return
	}
	if r.Method == http.MethodGet && r.URL.Path == "/v1/models" {
		f.mu.Lock()
		f.lastModelsGet = r.Header.Get("Authorization")
		models := f.models
		f.mu.Unlock()
		if len(models) == 0 {
			models = []string{"conn-model-a", "conn-model-b"}
		}
		data := []map[string]any{}
		for _, id := range models {
			data = append(data, map[string]any{"id": id})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
		return
	}
	if r.URL.Path != "/v1/chat/completions" {
		http.NotFound(w, r)
		return
	}
	var req struct {
		Model    string           `json:"model"`
		Messages []map[string]any `json:"messages"`
		Tools    []struct {
			Function struct {
				Name string `json:"name"`
			} `json:"function"`
		} `json:"tools"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	captured := capturedLLMRequest{Model: req.Model, Messages: req.Messages, Auth: r.Header.Get("Authorization")}
	for _, t := range req.Tools {
		captured.ToolNames = append(captured.ToolNames, t.Function.Name)
	}
	f.mu.Lock()
	f.requests = append(f.requests, captured)
	f.mu.Unlock()

	last := req.Messages[len(req.Messages)-1]
	role, _ := last["role"].(string)
	var lastUser string
	for i := len(req.Messages) - 1; i >= 0; i-- {
		if req.Messages[i]["role"] == "user" {
			lastUser, _ = req.Messages[i]["content"].(string)
			break
		}
	}
	lowerUser := strings.ToLower(lastUser)

	writeFinal := func(content string) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model":   req.Model,
			"choices": []map[string]any{{"message": map[string]any{"role": "assistant", "content": content}}},
			"usage":   map[string]any{"prompt_tokens": 50, "completion_tokens": 10, "total_tokens": 60},
		})
	}
	writeToolCall := func(id, name, args string) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model": req.Model,
			"choices": []map[string]any{{"message": map[string]any{
				"role": "assistant", "content": nil,
				"tool_calls": []map[string]any{{"id": id, "type": "function", "function": map[string]any{"name": name, "arguments": args}}},
			}}},
			"usage": map[string]any{"prompt_tokens": 50, "completion_tokens": 10, "total_tokens": 60},
		})
	}

	if role == "tool" {
		toolContent, _ := last["content"].(string)
		if strings.Contains(toolContent, "not available to this agent") {
			writeFinal("I could not use that tool: " + toolContent)
			return
		}
		writeFinal("Based on the tool result: " + toolContent)
		return
	}

	switch {
	case strings.Contains(lowerUser, "remember"):
		writeToolCall("call_store_1", "store_memory", `{"key":"preferred_currency","value":"EUR"}`)
	case strings.Contains(lowerUser, "what is my preferred currency"):
		writeToolCall("call_recall_1", "recall_memory", `{}`)
	case strings.Contains(lowerUser, "store that"):
		writeToolCall("call_store_2", "store_memory", `{"key":"sky_color","value":"green"}`)
	case strings.Contains(lowerUser, "calculate"):
		writeToolCall("call_calc_1", "calculator", `{"expression":"(2 + 3) * 4"}`)
	case strings.Contains(lowerUser, "look up the order"):
		writeToolCall("call_custom_tool_1", "lookup_order", `{"order_id":"ORD-1001"}`)
	case strings.Contains(lowerUser, "look up the guest"):
		writeToolCall("call_mcp_tool_1", "mcp_guest_desk_guest_lookup", `{"phone":"+15551230001","name":"Alex"}`)
	default:
		writeFinal("OK: " + lastUser)
	}
}

// ── Harness ─────────────────────────────────────────────────────────────────

type testEnv struct {
	t       *testing.T
	baseURL string
	st      *store.Store
	llm     *fakeLLM
	client  *http.Client
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	dbURL := strings.TrimSpace(os.Getenv("MOORCTL_TEST_DATABASE_URL"))
	if dbURL == "" {
		t.Skip("set MOORCTL_TEST_DATABASE_URL to a disposable PostgreSQL database to run integration tests")
	}
	parsed, err := url.Parse(dbURL)
	if err != nil {
		t.Fatalf("invalid MOORCTL_TEST_DATABASE_URL: %v", err)
	}
	if !strings.Contains(strings.ToLower(parsed.Path), "test") {
		t.Fatalf("refusing to reset a database whose name does not contain \"test\": %s", parsed.Path)
	}
	ctx := context.Background()
	// Reset the test database so every run starts from a clean migrated state.
	// Dropping the tables we own works without schema ownership privileges.
	rawDB, err := sql.Open("postgres", dbURL)
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	rows, err := rawDB.QueryContext(ctx, `SELECT tablename FROM pg_tables WHERE schemaname = 'public'`)
	if err != nil {
		t.Fatalf("list test tables: %v", err)
	}
	tables := []string{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("scan table name: %v", err)
		}
		tables = append(tables, name)
	}
	rows.Close()
	for _, name := range tables {
		if _, err := rawDB.ExecContext(ctx, `DROP TABLE IF EXISTS "`+strings.ReplaceAll(name, `"`, `""`)+`" CASCADE`); err != nil {
			t.Fatalf("drop test table %s: %v", name, err)
		}
	}
	_ = rawDB.Close()

	st, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	fake := &fakeLLM{apiKey: "test-llm-key"}
	llmServer := httptest.NewServer(http.HandlerFunc(fake.handler))
	t.Cleanup(llmServer.Close)

	hash, err := auth.HashPassword("super-secret-pass")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateUser(ctx, "admin@moorctl.test", hash, "Super", "Admin", true, access.AllKeys()); err != nil {
		t.Fatalf("create admin: %v", err)
	}
	demoCtx := store.WithOrg(ctx, store.DefaultOrgID)
	if seeded, err := st.SeedDemo(demoCtx); err != nil || !seeded {
		t.Fatalf("seed demo: seeded=%v err=%v", seeded, err)
	}
	// Seeding again must be a no-op.
	if seeded, err := st.SeedDemo(demoCtx); err != nil || seeded {
		t.Fatalf("demo seed must be idempotent: seeded=%v err=%v", seeded, err)
	}

	cfg := &config.Config{
		AppEnv: "test", DatabaseURL: dbURL, JWTSecret: "integration-test-secret-value",
		SecretKeySource: "dedicated", TokenTTL: time.Hour, AllowedOrigins: []string{"http://localhost:3000"},
		LLMBaseURL: llmServer.URL + "/v1", LLMAPIKey: "test-llm-key", LLMModel: "gpt-4o-mini",
		LLMTimeout: 10 * time.Second, MaxAgentIterations: 4,
		WorkerEnabled: true, WorkerIntervalSeconds: 5, ProviderProbeIntervalSeconds: 900,
	}
	tokens := auth.NewTokenService(cfg.JWTSecret, cfg.TokenTTL)
	rec := store.NewRecorder(st.DB)
	box, err := secret.NewBox("integration-test-secret-key-material")
	if err != nil {
		t.Fatal(err)
	}
	env := agent.ProviderEnv{
		Kind: agent.KindOpenAICompatible, BaseURL: cfg.LLMBaseURL, APIKey: cfg.LLMAPIKey,
		Model: cfg.LLMModel, Timeout: cfg.LLMTimeout,
	}
	runner := agent.NewRunner(st, rec, tools.DefaultRegistry(), env, box, cfg.MaxAgentIterations).WithDynamicTools(toolconn.New(st, box))
	server := api.New(cfg, st, tokens, runner, box)
	httpServer := httptest.NewServer(server.Router())
	t.Cleanup(httpServer.Close)

	return &testEnv{t: t, baseURL: httpServer.URL, st: st, llm: fake, client: httpServer.Client()}
}

// do sends a JSON request and decodes the JSON response.
func (e *testEnv) do(method, path, token string, body any) (int, map[string]any) {
	e.t.Helper()
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			e.t.Fatal(err)
		}
		reader = bytes.NewReader(encoded)
	}
	req, err := http.NewRequest(method, e.baseURL+path, reader)
	if err != nil {
		e.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	out := map[string]any{}
	if len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, &out); err != nil {
			e.t.Fatalf("%s %s: non-JSON response (%d): %s", method, path, resp.StatusCode, string(raw))
		}
	}
	return resp.StatusCode, out
}

func (e *testEnv) login(email, password string) string {
	e.t.Helper()
	status, resp := e.do(http.MethodPost, "/api/auth/login", "", map[string]any{"email": email, "password": password})
	if status != http.StatusOK {
		e.t.Fatalf("login %s failed: %d %v", email, status, resp)
	}
	token, _ := resp["token"].(string)
	if token == "" {
		e.t.Fatal("login returned no token")
	}
	return token
}

func mustObject(t *testing.T, parent map[string]any, key string) map[string]any {
	t.Helper()
	v, ok := parent[key].(map[string]any)
	if !ok {
		t.Fatalf("expected object at %q in %v", key, parent)
	}
	return v
}

func mustArray(t *testing.T, parent map[string]any, key string) []any {
	t.Helper()
	v, ok := parent[key].([]any)
	if !ok {
		t.Fatalf("expected array at %q in %v", key, parent)
	}
	return v
}

func hasString(list []any, target string) bool {
	for _, v := range list {
		if s, ok := v.(string); ok && s == target {
			return true
		}
	}
	return false
}

func findAgentByKey(t *testing.T, overview map[string]any, key string) map[string]any {
	t.Helper()
	for _, raw := range mustArray(t, overview, "agents") {
		agent := raw.(map[string]any)
		if agent["key"] == key {
			return agent
		}
	}
	t.Fatalf("agent %s not found", key)
	return nil
}

func toolNamesContain(names []string, target string) bool {
	for _, n := range names {
		if n == target {
			return true
		}
	}
	return false
}

// ── The end-to-end scenario ─────────────────────────────────────────────────

func TestControlPlaneAndRuntimeEndToEnd(t *testing.T) {
	e := newTestEnv(t)

	// Health is public; protected routes require a token.
	if status, _ := e.do(http.MethodGet, "/api/health", "", nil); status != http.StatusOK {
		t.Fatalf("health = %d", status)
	}
	if status, _ := e.do(http.MethodGet, "/api/admin/agent/control-plane", "", nil); status != http.StatusUnauthorized {
		t.Fatalf("unauthenticated overview = %d; want 401", status)
	}
	if status, _ := e.do(http.MethodPost, "/api/auth/login", "", map[string]any{"email": "admin@moorctl.test", "password": "wrong-password"}); status != http.StatusUnauthorized {
		t.Fatalf("wrong password login = %d; want 401", status)
	}
	token := e.login("admin@moorctl.test", "super-secret-pass")

	// /auth/me reflects the operator.
	status, me := e.do(http.MethodGet, "/api/auth/me", token, nil)
	if status != http.StatusOK {
		t.Fatalf("/auth/me = %d", status)
	}
	meUser := mustObject(t, me, "user")
	if meUser["is_super_admin"] != true || meUser["email"] != "admin@moorctl.test" {
		t.Fatalf("unexpected /auth/me user: %v", meUser)
	}

	// Overview read model.
	status, overview := e.do(http.MethodGet, "/api/admin/agent/control-plane", token, nil)
	if status != http.StatusOK {
		t.Fatalf("overview = %d %v", status, overview)
	}
	catalog := mustObject(t, overview, "catalog")
	if len(mustArray(t, catalog, "stages")) != 11 {
		t.Fatalf("expected 11 stages")
	}
	if len(mustArray(t, catalog, "console_tabs")) != 4 {
		t.Fatalf("expected 4 console tabs in catalog")
	}
	if len(mustArray(t, overview, "skills")) != 16 {
		t.Fatalf("expected 16 seeded skills, got %d", len(mustArray(t, overview, "skills")))
	}
	if len(mustArray(t, overview, "agents")) != 2 || len(mustArray(t, overview, "teams")) != 1 {
		t.Fatalf("expected 2 demo agents and 1 demo team")
	}
	if overview["policy_version"] != "moorctl-policy-v1" {
		t.Fatalf("unexpected policy version: %v", overview["policy_version"])
	}
	runtime := mustObject(t, overview, "runtime")
	if runtime["llm_configured"] != true {
		t.Fatalf("runtime should report llm_configured=true in tests")
	}
	operator := mustObject(t, overview, "operator")
	if operator["is_super_admin"] != true || operator["can_mutate"] != true {
		t.Fatalf("unexpected operator: %v", operator)
	}
	totals := mustObject(t, mustObject(t, overview, "security"), "totals")
	if totals["agents_active"].(float64) != 2 || totals["workflows_published"].(float64) != 2 {
		t.Fatalf("unexpected totals: %v", totals)
	}
	analyst := findAgentByKey(t, overview, "research-analyst")
	writer := findAgentByKey(t, overview, "brief-writer")
	analystID := analyst["id"].(string)
	writerID := writer["id"].(string)

	// ── Run 1: store a fact through a permissioned tool ─────────────────────
	status, run1 := e.do(http.MethodPost, "/api/admin/agent/run", token, map[string]any{
		"agent_id": analystID, "session_id": "test-session", "prompt": "Remember that my preferred currency is EUR.",
	})
	if status != http.StatusOK {
		t.Fatalf("run 1 = %d %v", status, run1)
	}
	if run1["status"] != "succeeded" || run1["response"] != "Based on the tool result: Stored fact \"preferred_currency\"." {
		t.Fatalf("unexpected run 1 result: %v", run1)
	}
	if len(run1["effective_permissions"].([]any)) != 3 {
		t.Fatalf("unexpected effective permissions: %v", run1["effective_permissions"])
	}
	toolCalls := run1["tool_calls"].([]any)
	if len(toolCalls) != 1 || toolCalls[0].(map[string]any)["name"] != "store_memory" || toolCalls[0].(map[string]any)["ok"] != true {
		t.Fatalf("unexpected run 1 tool calls: %v", toolCalls)
	}
	firstReq := e.llm.lastRequest()
	if !toolNamesContain(firstReq.ToolNames, "store_memory") || !toolNamesContain(firstReq.ToolNames, "fetch_url") {
		t.Fatalf("analyst should be offered memory write and web tools: %v", firstReq.ToolNames)
	}
	if firstReq.Model != "gpt-4o-mini" {
		t.Fatalf("unexpected model sent to provider: %s", firstReq.Model)
	}
	traceID1 := run1["trace_id"].(string)

	// ── Run 2: recall the stored fact (same session history + tool) ─────────
	status, run2 := e.do(http.MethodPost, "/api/admin/agent/run", token, map[string]any{
		"agent_id": analystID, "session_id": "test-session", "prompt": "What is my preferred currency?",
	})
	if status != http.StatusOK {
		t.Fatalf("run 2 = %d %v", status, run2)
	}
	if !strings.Contains(run2["response"].(string), "EUR") {
		t.Fatalf("run 2 should recall EUR: %v", run2["response"])
	}
	if run2["tool_calls"].([]any)[0].(map[string]any)["name"] != "recall_memory" {
		t.Fatalf("run 2 should call recall_memory: %v", run2["tool_calls"])
	}
	// The provider must have received the earlier turns as conversation history.
	secondReq := e.llm.lastRequest()
	historyFound := false
	for _, m := range secondReq.Messages {
		if m["role"] == "user" && strings.Contains(fmt.Sprint(m["content"]), "Remember that my preferred currency") {
			historyFound = true
		}
	}
	if !historyFound {
		t.Fatalf("second run should replay conversation history: %v", secondReq.Messages)
	}

	// Facts are visible through the memory endpoint.
	status, memories := e.do(http.MethodGet, "/api/admin/agent/memories?agent_id="+analystID+"&q=currency", token, nil)
	if status != http.StatusOK {
		t.Fatalf("memories = %d %v", status, memories)
	}
	facts := mustArray(t, memories, "facts")
	if len(facts) != 1 || facts[0].(map[string]any)["key"] != "preferred_currency" {
		t.Fatalf("unexpected facts: %v", facts)
	}

	// ── Run 3: a tool outside the agent's permissions is never offered ──────
	status, run3 := e.do(http.MethodPost, "/api/admin/agent/run", token, map[string]any{
		"agent_id": writerID, "prompt": "Store that the sky is green.",
	})
	if status != http.StatusOK {
		t.Fatalf("run 3 = %d %v", status, run3)
	}
	writerCalls := run3["tool_calls"].([]any)
	if len(writerCalls) != 1 || writerCalls[0].(map[string]any)["ok"] != false {
		t.Fatalf("writer must not be able to call store_memory: %v", writerCalls)
	}
	if !strings.Contains(writerCalls[0].(map[string]any)["result_preview"].(string), "not available") {
		t.Fatalf("unexpected refusal preview: %v", writerCalls[0])
	}
	writerReq := e.llm.lastRequest()
	if toolNamesContain(writerReq.ToolNames, "store_memory") || toolNamesContain(writerReq.ToolNames, "search_web") || toolNamesContain(writerReq.ToolNames, "fetch_url") {
		t.Fatalf("writer was offered tools outside its permissions: %v", writerReq.ToolNames)
	}
	for _, allowed := range []string{"recall_memory", "search_memory", "current_time", "calculator"} {
		if !toolNamesContain(writerReq.ToolNames, allowed) {
			t.Fatalf("writer should be offered %s: %v", allowed, writerReq.ToolNames)
		}
	}
	// The writer's turn is stored in its own scope, not the analyst's.
	var factCount int
	if err := e.st.DB.QueryRow(`SELECT COUNT(*) FROM agent_memories WHERE agent_id = $1`, writerID).Scan(&factCount); err != nil || factCount != 0 {
		t.Fatalf("writer must not have stored facts: count=%d err=%v", factCount, err)
	}

	// ── Draft agents fail closed until activated ────────────────────────────
	status, created := e.do(http.MethodPost, "/api/admin/agent/control-plane/agents", token, map[string]any{
		"name": "Draft tester", "skills": []string{"memory.recall"}, "permissions": []string{"ai:memory.read"},
	})
	if status != http.StatusCreated {
		t.Fatalf("create agent = %d %v", status, created)
	}
	draftAgent := mustObject(t, created, "agent")
	draftID := draftAgent["id"].(string)
	if draftAgent["status"] != "draft" || draftAgent["key"] != "draft-tester" {
		t.Fatalf("unexpected draft agent: %v", draftAgent)
	}
	status, denied := e.do(http.MethodPost, "/api/admin/agent/run", token, map[string]any{"agent_id": draftID, "prompt": "hello"})
	if status != http.StatusForbidden {
		t.Fatalf("running a draft agent = %d; want 403 (%v)", status, denied)
	}
	if decision := mustObject(t, denied, "decision"); decision["decision"] != "deny" {
		t.Fatalf("expected deny decision: %v", denied)
	}
	// Activation validates invariants: a draft agent with no skills cannot activate.
	status, noSkill := e.do(http.MethodPost, "/api/admin/agent/control-plane/agents", token, map[string]any{"name": "No skills"})
	noSkillID := mustObject(t, noSkill, "agent")["id"].(string)
	if status != http.StatusCreated {
		t.Fatalf("create no-skill agent = %d", status)
	}
	if status, _ := e.do(http.MethodPost, "/api/admin/agent/control-plane/agents/"+noSkillID+"/status", token, map[string]any{"status": "active"}); status != http.StatusBadRequest {
		t.Fatalf("activating a skill-less agent = %d; want 400", status)
	}
	if status, _ := e.do(http.MethodPost, "/api/admin/agent/control-plane/agents/"+draftID+"/status", token, map[string]any{"status": "active"}); status != http.StatusOK {
		t.Fatalf("activating draft tester = %d; want 200", status)
	}
	status, run4 := e.do(http.MethodPost, "/api/admin/agent/run", token, map[string]any{"agent_id": draftID, "prompt": "Say hello"})
	if status != http.StatusOK || run4["response"] != "OK: Say hello" {
		t.Fatalf("run active draft tester = %d %v", status, run4)
	}
	// Canonical free tools are offered even with only memory.read.
	calcReq := e.llm.lastRequest()
	if !toolNamesContain(calcReq.ToolNames, "calculator") || !toolNamesContain(calcReq.ToolNames, "recall_memory") || toolNamesContain(calcReq.ToolNames, "fetch_url") {
		t.Fatalf("unexpected tool set for memory-only agent: %v", calcReq.ToolNames)
	}
	// Unknown AI permission and unknown fields are rejected.
	if status, _ := e.do(http.MethodPost, "/api/admin/agent/control-plane/agents", token, map[string]any{"name": "Bad perm", "permissions": []string{"ai:root"}}); status != http.StatusBadRequest {
		t.Fatalf("unknown AI permission must be rejected, got %d", status)
	}
	if status, _ := e.do(http.MethodPost, "/api/admin/agent/control-plane/agents", token, map[string]any{"name": "Bad field", "hacked": true}); status != http.StatusBadRequest {
		t.Fatalf("unknown JSON fields must be rejected, got %d", status)
	}

	// ── Team ceiling scopes tools at runtime ────────────────────────────────
	status, teamResp := e.do(http.MethodPost, "/api/admin/agent/control-plane/teams", token, map[string]any{
		"name": "Read-only pod", "permissions": []string{"ai:memory.read"},
		"members": []map[string]any{{"agent_id": analystID, "role": "researcher", "stage": "research"}},
	})
	if status != http.StatusCreated {
		t.Fatalf("create team = %d %v", status, teamResp)
	}
	readOnlyTeam := mustObject(t, teamResp, "team")
	teamID := readOnlyTeam["id"].(string)
	if status, resp := e.do(http.MethodPost, "/api/admin/agent/control-plane/teams/"+teamID+"/status", token, map[string]any{"status": "active"}); status != http.StatusOK {
		t.Fatalf("activate read-only team = %d %v", status, resp)
	}
	status, run5 := e.do(http.MethodPost, "/api/admin/agent/run", token, map[string]any{
		"agent_id": analystID, "team_id": teamID, "prompt": "Calculate something with your tools.",
	})
	if status != http.StatusOK {
		t.Fatalf("team run = %d %v", status, run5)
	}
	if len(run5["effective_permissions"].([]any)) != 1 || run5["effective_permissions"].([]any)[0] != "ai:memory.read" {
		t.Fatalf("team ceiling must scope effective permissions: %v", run5["effective_permissions"])
	}
	teamReq := e.llm.lastRequest()
	for _, name := range teamReq.ToolNames {
		if name != "current_time" && name != "calculator" && name != "recall_memory" && name != "search_memory" {
			t.Fatalf("team-scoped run was offered out-of-scope tool %s: %v", name, teamReq.ToolNames)
		}
	}
	if !toolNamesContain(teamReq.ToolNames, "calculator") {
		t.Fatalf("calculator should still be offered: %v", teamReq.ToolNames)
	}
	// ── Permission simulator ────────────────────────────────────────────────
	status, decision := e.do(http.MethodPost, "/api/admin/agent/control-plane/authorize", token, map[string]any{
		"agent_id": analystID, "skill_key": "web.research", "stage": "research",
	})
	if status != http.StatusOK || decision["allowed"] != true || decision["decision"] != "allow" {
		t.Fatalf("simulator allow = %d %v", status, decision)
	}
	status, decision = e.do(http.MethodPost, "/api/admin/agent/control-plane/authorize", token, map[string]any{
		"agent_id": writerID, "permission": "ai:memory.write",
	})
	if status != http.StatusOK || decision["allowed"] != false {
		t.Fatalf("simulator must deny missing permission: %d %v", status, decision)
	}
	status, decision = e.do(http.MethodPost, "/api/admin/agent/control-plane/authorize", token, map[string]any{
		"agent_id": analystID, "team_id": teamID, "permission": "ai:memory.write",
	})
	if status != http.StatusOK || decision["allowed"] != false {
		t.Fatalf("simulator must apply the team ceiling: %d %v", status, decision)
	}

	// ── Workflow publish checks ─────────────────────────────────────────────
	status, emptyWF := e.do(http.MethodPost, "/api/admin/agent/control-plane/workflows", token, map[string]any{
		"name": "Empty workflow", "start_canonical": false,
	})
	if status != http.StatusCreated {
		t.Fatalf("create empty workflow = %d %v", status, emptyWF)
	}
	emptyWFID := mustObject(t, emptyWF, "workflow")["id"].(string)
	if status, resp := e.do(http.MethodPost, "/api/admin/agent/control-plane/workflows/"+emptyWFID+"/publish", token, nil); status != http.StatusConflict {
		t.Fatalf("publishing an empty workflow = %d; want 409 (%v)", status, resp)
	}
	status, canonWF := e.do(http.MethodPost, "/api/admin/agent/control-plane/workflows", token, map[string]any{"name": "Canonical copy"})
	if status != http.StatusCreated {
		t.Fatalf("create canonical workflow = %d %v", status, canonWF)
	}
	canonID := mustObject(t, canonWF, "workflow")["id"].(string)
	if status, resp := e.do(http.MethodPost, "/api/admin/agent/control-plane/workflows/"+canonID+"/publish", token, nil); status != http.StatusOK {
		t.Fatalf("publishing a canonical workflow = %d %v", status, resp)
	}
	// A published workflow becomes draft when a new block is added. The draft
	// tester only covers the research stage, so an execute block cannot publish.
	status, blocked := e.do(http.MethodPost, "/api/admin/agent/control-plane/workflows/"+canonID+"/blocks", token, map[string]any{
		"type": "agent", "stage": "execute", "agent_id": draftID,
	})
	if status != http.StatusOK {
		t.Fatalf("add block = %d %v", status, blocked)
	}
	wfView := mustObject(t, blocked, "workflow")
	if wfView["status"] != "draft" || wfView["published_version"].(float64) != 1 {
		t.Fatalf("adding a block must move a published workflow to draft: %v", wfView)
	}
	if status, resp := e.do(http.MethodPost, "/api/admin/agent/control-plane/workflows/"+canonID+"/publish", token, nil); status != http.StatusConflict {
		t.Fatalf("publishing with an unsatisfied agent block = %d; want 409 (%v)", status, resp)
	}

	// ── Telemetry, traces, audit ────────────────────────────────────────────
	status, ops := e.do(http.MethodGet, "/api/admin/agent/operations?hours=24", token, nil)
	if status != http.StatusOK {
		t.Fatalf("operations = %d %v", status, ops)
	}
	traceHealth := mustObject(t, ops, "traces")
	if traceHealth["total"].(float64) < 5 || traceHealth["succeeded"].(float64) < 5 || traceHealth["failed"].(float64) != 0 {
		t.Fatalf("unexpected trace health: %v", traceHealth)
	}
	if traceHealth["total_tokens"].(float64) <= 0 {
		t.Fatalf("expected token usage to be recorded: %v", traceHealth)
	}
	stages := map[string]bool{}
	for _, raw := range mustArray(t, ops, "stages") {
		stages[raw.(map[string]any)["stage"].(string)] = true
	}
	for _, stage := range []string{"model_call", "learning", "retrieval"} {
		if !stages[stage] {
			t.Fatalf("expected recorded span stage %s, got %v", stage, stages)
		}
	}
	toolNames := map[string]bool{}
	for _, raw := range mustArray(t, ops, "tools") {
		toolNames[raw.(map[string]any)["tool_name"].(string)] = true
	}
	if !toolNames["store_memory"] || !toolNames["recall_memory"] {
		t.Fatalf("expected tool telemetry for memory tools: %v", toolNames)
	}
	if len(mustArray(t, ops, "recent_turns")) == 0 || mustObject(t, ops, "sessions")["turns"].(float64) < 2 {
		t.Fatalf("expected recorded conversation turns: %v", ops["recent_turns"])
	}

	// Agent-scoped telemetry only counts that agent's runs.
	status, opsWriter := e.do(http.MethodGet, "/api/admin/agent/operations?hours=24&agent_id="+writerID, token, nil)
	if status != http.StatusOK || mustObject(t, opsWriter, "traces")["total"].(float64) != 1 {
		t.Fatalf("agent-scoped operations = %d %v", status, opsWriter["traces"])
	}

	status, tracesResp := e.do(http.MethodGet, "/api/admin/agent/traces?limit=10", token, nil)
	if status != http.StatusOK {
		t.Fatalf("traces = %d %v", status, tracesResp)
	}
	traces := mustArray(t, tracesResp, "traces")
	if len(traces) < 5 {
		t.Fatalf("expected at least 5 traces, got %d", len(traces))
	}
	if traces[0].(map[string]any)["agent_name"] == "" {
		t.Fatalf("trace summaries should include agent names: %v", traces[0])
	}
	status, traceDetail := e.do(http.MethodGet, "/api/admin/agent/traces/"+traceID1, token, nil)
	if status != http.StatusOK {
		t.Fatalf("trace detail = %d %v", status, traceDetail)
	}
	spans := mustArray(t, traceDetail, "spans")
	if len(spans) < 2 {
		t.Fatalf("expected model and tool spans, got %d", len(spans))
	}
	spanStages := map[string]bool{}
	for _, raw := range spans {
		spanStages[raw.(map[string]any)["stage"].(string)] = true
	}
	if !spanStages["model_call"] || !spanStages["learning"] {
		t.Fatalf("unexpected trace span stages: %v", spanStages)
	}
	if detail := mustObject(t, traceDetail, "trace"); detail["agent_name"] != "Analyst" || detail["status"] != "succeeded" {
		t.Fatalf("unexpected trace detail: %v", detail)
	}
	if status, _ := e.do(http.MethodGet, "/api/admin/agent/traces/does-not-exist", token, nil); status != http.StatusNotFound {
		t.Fatalf("unknown trace = %d; want 404", status)
	}

	status, auditResp := e.do(http.MethodGet, "/api/admin/agent/audit?limit=100", token, nil)
	if status != http.StatusOK {
		t.Fatalf("audit = %d %v", status, auditResp)
	}
	actions := map[string]bool{}
	for _, raw := range mustArray(t, auditResp, "entries") {
		actions[raw.(map[string]any)["action"].(string)] = true
	}
	for _, want := range []string{"control.agent.create", "control.agent.status", "control.team.create", "control.workflow.block.add", "control.workflow.publish"} {
		if !actions[want] {
			t.Fatalf("expected audit action %s, got %v", want, actions)
		}
	}

	// ── Operator delegation and anti-escalation ─────────────────────────────
	status, opResp := e.do(http.MethodPost, "/api/admin/operators", token, map[string]any{
		"email": "policies@moorctl.test", "password": "policies-pass-123", "first_name": "Polly",
		"console_permissions": []string{"agent:/policies"},
	})
	if status != http.StatusCreated {
		t.Fatalf("create delegated operator = %d %v", status, opResp)
	}
	delegatedID := mustObject(t, opResp, "operator")["id"].(string)
	// Weak passwords and duplicate emails are rejected.
	if status, _ := e.do(http.MethodPost, "/api/admin/operators", token, map[string]any{"email": "weak@moorctl.test", "password": "short"}); status != http.StatusBadRequest {
		t.Fatalf("weak password = %d; want 400", status)
	}
	if status, _ := e.do(http.MethodPost, "/api/admin/operators", token, map[string]any{"email": "policies@moorctl.test", "password": "another-pass-123"}); status != http.StatusConflict {
		t.Fatalf("duplicate operator = %d; want 409", status)
	}

	delegatedToken := e.login("policies@moorctl.test", "policies-pass-123")
	status, delegOverview := e.do(http.MethodGet, "/api/admin/agent/control-plane", delegatedToken, nil)
	if status != http.StatusOK {
		t.Fatalf("delegated overview = %d %v", status, delegOverview)
	}
	delegOp := mustObject(t, delegOverview, "operator")
	if delegOp["can_mutate"] != false || delegOp["is_super_admin"] != false {
		t.Fatalf("delegated operator must be read-only: %v", delegOp)
	}
	grantable := delegOp["grantable_ai_permissions"].([]any)
	if hasString(grantable, "ai:workflow.execute") {
		t.Fatalf("policies-only operator must not be able to grant operations-only capabilities: %v", grantable)
	}
	if !hasString(grantable, "ai:message.send") || !hasString(grantable, "ai:memory.read") {
		t.Fatalf("policies-only operator should be able to grant policies-gated and free capabilities: %v", grantable)
	}
	// Read-only operators can simulate but cannot mutate or run agents.
	if status, resp := e.do(http.MethodPost, "/api/admin/agent/control-plane/authorize", delegatedToken, map[string]any{"agent_id": analystID, "permission": "ai:memory.write"}); status != http.StatusOK {
		t.Fatalf("delegated simulator = %d %v", status, resp)
	}
	for _, tc := range []struct {
		method, path string
		body         any
	}{
		{http.MethodPost, "/api/admin/agent/control-plane/agents", map[string]any{"name": "Should fail"}},
		{http.MethodPost, "/api/admin/agent/run", map[string]any{"agent_id": analystID, "prompt": "hi"}},
		{http.MethodGet, "/api/admin/agent/audit", nil},
		{http.MethodGet, "/api/admin/operators", nil},
	} {
		if status, _ := e.do(tc.method, tc.path, delegatedToken, tc.body); status != http.StatusForbidden {
			t.Fatalf("delegated %s %s = %d; want 403", tc.method, tc.path, status)
		}
	}

	// An operations-only operator can mutate the control plane, but not
	// escalate to super-admin-only settings.
	status, opsOp := e.do(http.MethodPost, "/api/admin/operators", token, map[string]any{
		"email": "ops@moorctl.test", "password": "operations-pass-123",
		"console_permissions": []string{"agent:/operations"},
	})
	if status != http.StatusCreated {
		t.Fatalf("create ops operator = %d %v", status, opsOp)
	}
	opsToken := e.login("ops@moorctl.test", "operations-pass-123")
	// execute_auto is super-admin only.
	if status, resp := e.do(http.MethodPost, "/api/admin/agent/control-plane/agents", opsToken, map[string]any{
		"name": "Auto agent", "skills": []string{"message.send"}, "permissions": []string{"ai:message.send"},
		"autonomy": "execute_auto", "guardrails": map[string]any{"require_human_approval": false},
	}); status != http.StatusForbidden {
		t.Fatalf("delegated execute_auto = %d; want 403 (%v)", status, resp)
	}
	// Waiving human approval is super-admin only.
	if status, resp := e.do(http.MethodPost, "/api/admin/agent/control-plane/agents", opsToken, map[string]any{
		"name": "Waived agent", "skills": []string{"memory.recall"}, "permissions": []string{"ai:memory.read"},
		"guardrails": map[string]any{"require_human_approval": false},
	}); status != http.StatusForbidden {
		t.Fatalf("delegated approval waiver = %d; want 403 (%v)", status, resp)
	}
	// A normal draft agent can be created by the operations operator.
	status, opsAgent := e.do(http.MethodPost, "/api/admin/agent/control-plane/agents", opsToken, map[string]any{
		"name": "Ops created agent", "skills": []string{"memory.recall"}, "permissions": []string{"ai:memory.read"},
	})
	if status != http.StatusCreated {
		t.Fatalf("ops operator create agent = %d %v", status, opsAgent)
	}

	// Super-admin safety rails.
	if status, _ := e.do(http.MethodDelete, "/api/admin/operators/"+delegatedID, token, nil); status != http.StatusOK {
		t.Fatalf("delete delegated operator = %d; want 200", status)
	}
	status, me = e.do(http.MethodGet, "/api/auth/me", token, nil)
	selfID := mustObject(t, me, "user")["id"].(string)
	if status, _ := e.do(http.MethodDelete, "/api/admin/operators/"+selfID, token, nil); status != http.StatusBadRequest {
		t.Fatalf("deleting yourself = %d; want 400", status)
	}
	if status, _ := e.do(http.MethodPatch, "/api/admin/operators/"+selfID, token, map[string]any{"is_active": false}); status != http.StatusBadRequest {
		t.Fatalf("deactivating yourself = %d; want 400", status)
	}
	// The deleted operator can no longer authenticate.
	if status, _ := e.do(http.MethodPost, "/api/auth/login", "", map[string]any{"email": "policies@moorctl.test", "password": "policies-pass-123"}); status != http.StatusUnauthorized {
		t.Fatalf("deleted operator login = %d; want 401", status)
	}

	// ── Custom skills and agent creation with workflow blocks ───────────────
	status, skillResp := e.do(http.MethodPost, "/api/admin/agent/control-plane/skills", token, map[string]any{
		"name": "Currency conversion check", "stage": "research", "risk_level": "low",
		"required_permissions": []string{"ai:data.read", "ai:research.web"}, "tool_names": []string{"calculator"},
	})
	if status != http.StatusCreated {
		t.Fatalf("create skill = %d %v", status, skillResp)
	}
	customSkill := mustObject(t, skillResp, "skill")
	if customSkill["builtin"] != false || customSkill["key"] != "currency-conversion-check" {
		t.Fatalf("unexpected custom skill: %v", customSkill)
	}
	if status, _ := e.do(http.MethodPost, "/api/admin/agent/control-plane/skills", token, map[string]any{
		"name": "Bad tool skill", "stage": "research", "required_permissions": []string{"ai:data.read"}, "tool_names": []string{"rm_rf"},
	}); status != http.StatusBadRequest {
		t.Fatalf("unknown runtime tool must be rejected, got %d", status)
	}
	// Built-in skills cannot be redefined, only enabled/disabled.
	var builtinSkillID string
	for _, raw := range mustArray(t, overview, "skills") {
		sk := raw.(map[string]any)
		if sk["key"] == "signal.collect" {
			builtinSkillID = sk["id"].(string)
		}
	}
	if status, _ := e.do(http.MethodPatch, "/api/admin/agent/control-plane/skills/"+builtinSkillID, token, map[string]any{"name": "Renamed"}); status != http.StatusBadRequest {
		t.Fatalf("renaming a builtin skill = %d; want 400", status)
	}
	// Disabling a skill attached to an active agent is rejected.
	if status, _ := e.do(http.MethodPatch, "/api/admin/agent/control-plane/skills/"+builtinSkillID, token, map[string]any{"status": "disabled"}); status != http.StatusOK {
		t.Fatalf("disabling an unused builtin skill = %d; want 200", status)
	}
	status, skillState := e.do(http.MethodGet, "/api/admin/agent/control-plane", token, nil)
	var memoryRecallID string
	for _, raw := range mustArray(t, skillState, "skills") {
		sk := raw.(map[string]any)
		if sk["key"] == "memory.recall" {
			memoryRecallID = sk["id"].(string)
		}
	}
	if status != http.StatusOK {
		t.Fatalf("overview after skill edit = %d", status)
	}
	if status, _ := e.do(http.MethodPatch, "/api/admin/agent/control-plane/skills/"+memoryRecallID, token, map[string]any{"status": "disabled"}); status != http.StatusConflict {
		t.Fatalf("disabling a skill attached to active agents = %d; want 409", status)
	}

	// Creating an agent with add_to_workflow appends a new draft block.
	status, withBlock := e.do(http.MethodPost, "/api/admin/agent/control-plane/agents", token, map[string]any{
		"name": "Workflow helper", "skills": []string{"memory.recall"}, "permissions": []string{"ai:memory.read"},
		"workflow_id": emptyWFID, "block_stage": "research",
	})
	if status != http.StatusCreated {
		t.Fatalf("create agent with workflow block = %d %v", status, withBlock)
	}
	if wf := mustObject(t, withBlock, "workflow"); wf["block_count"].(float64) != 1 || wf["status"] != "draft" {
		t.Fatalf("expected a draft workflow with one block: %v", wf)
	}
	// CORS preflight for an allowed origin.
	req, _ := http.NewRequest(http.MethodOptions, e.baseURL+"/api/auth/login", nil)
	req.Header.Set("Origin", "http://localhost:3000")
	req.Header.Set("Access-Control-Request-Method", "POST")
	resp, err := e.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent || resp.Header.Get("Access-Control-Allow-Origin") != "http://localhost:3000" {
		t.Fatalf("unexpected CORS preflight: %d %q", resp.StatusCode, resp.Header.Get("Access-Control-Allow-Origin"))
	}

}
