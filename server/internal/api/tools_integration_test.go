package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// fakeConnectorMCP is a small Streamable HTTP MCP server used by the connected
// tools integration test. It requires a bearer token, lists tools including a
// dynamically added one after extraTool flips, and records tool calls.
type fakeConnectorMCP struct {
	mu        sync.Mutex
	extraTool bool
	down      bool
	calls     []string
	token     string
}

func (f *fakeConnectorMCP) handler(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/mcp" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if r.Header.Get("Authorization") != f.token {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	f.mu.Lock()
	down := f.down
	f.mu.Unlock()
	if down {
		http.Error(w, "temporarily unavailable", http.StatusServiceUnavailable)
		return
	}
	var req struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id"`
		Method  string          `json:"method"`
		Params  map[string]any  `json:"params"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	reply := func(result any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(req.ID), "result": result})
	}
	switch req.Method {
	case "initialize":
		w.Header().Set("Mcp-Session-Id", "connector-session-1")
		reply(map[string]any{
			"protocolVersion": "2025-03-26",
			"serverInfo":      map[string]any{"name": "connector-mcp", "version": "1.2.0"},
			"capabilities":    map[string]any{"tools": map[string]any{}},
		})
	case "notifications/initialized":
		w.WriteHeader(http.StatusAccepted)
	case "tools/list":
		tools := []map[string]any{
			{
				"name": "guest_lookup", "description": "Look up a guest profile by phone number.",
				"inputSchema": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"phone": map[string]any{"type": "string", "description": "E.164 phone number"},
						"name":  map[string]any{"type": "string", "description": "Guest name"},
					},
					"required": []string{"phone"},
				},
			},
			{
				"name": "create_note", "description": "Add a note to a guest profile.",
				"inputSchema": map[string]any{
					"type":       "object",
					"properties": map[string]any{"note": map[string]any{"type": "string"}},
					"required":   []string{"note"},
				},
			},
		}
		f.mu.Lock()
		if f.extraTool {
			tools = append(tools, map[string]any{
				"name": "order_status", "description": "Look up an order status.",
				"inputSchema": map[string]any{
					"type":       "object",
					"properties": map[string]any{"order_id": map[string]any{"type": "string"}},
				},
			})
		}
		f.mu.Unlock()
		reply(map[string]any{"tools": tools})
	case "tools/call":
		name, _ := req.Params["name"].(string)
		args, _ := req.Params["arguments"].(map[string]any)
		phone, _ := args["phone"].(string)
		guestName, _ := args["name"].(string)
		f.mu.Lock()
		f.calls = append(f.calls, name+"|"+phone+"|"+guestName)
		f.mu.Unlock()
		switch name {
		case "guest_lookup":
			if phone == "" {
				reply(map[string]any{"isError": true, "content": []map[string]any{{"type": "text", "text": "phone is required"}}})
				return
			}
			reply(map[string]any{"content": []map[string]any{{"type": "text", "text": fmt.Sprintf("Guest %s at %s · VIP", guestName, phone)}}})
		case "order_status":
			reply(map[string]any{"content": []map[string]any{{"type": "text", "text": "Order " + fmt.Sprint(args["order_id"]) + " is in transit"}}})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0", "id": json.RawMessage(req.ID),
				"error": map[string]any{"code": -32601, "message": "unknown tool"},
			})
		}
	default:
		_ = json.NewEncoder(w).Encode(map[string]any{
			"jsonrpc": "2.0", "id": json.RawMessage(req.ID),
			"error": map[string]any{"code": -32601, "message": "method not found"},
		})
	}
}

func TestConnectedToolsCustomAndMCP(t *testing.T) {
	e := newTestEnv(t)
	token := e.login("admin@moorctl.test", "super-secret-pass")

	// ── Fake custom HTTP endpoint ──────────────────────────────────────────
	var customMu sync.Mutex
	customAuth := []string{}
	customServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer custom-tool-secret" || r.Header.Get("X-Team") != "ops" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		customMu.Lock()
		customAuth = append(customAuth, r.Header.Get("Authorization"))
		customMu.Unlock()
		switch r.URL.Path {
		case "/lookup":
			var args map[string]any
			_ = json.NewDecoder(r.Body).Decode(&args)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"order_id": args["order_id"], "status": "shipped", "carrier": "DHL",
			})
		case "/fail":
			http.Error(w, "upstream exploded", http.StatusInternalServerError)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(customServer.Close)

	// ── Fake MCP server ────────────────────────────────────────────────────
	mcpFake := &fakeConnectorMCP{token: "Bearer mcp-tool-secret"}
	mcpServer := httptest.NewServer(http.HandlerFunc(mcpFake.handler))
	t.Cleanup(mcpServer.Close)

	// ── Custom HTTP tool validation ────────────────────────────────────────
	baseTool := func(over map[string]any) map[string]any {
		tool := map[string]any{
			"name": "lookup_order", "description": "Look up an order's fulfilment status by order id.",
			"method": "POST", "url": customServer.URL + "/lookup",
			"headers":              map[string]string{"Authorization": "Bearer custom-tool-secret", "X-Team": "ops"},
			"parameters":           map[string]any{"type": "object", "properties": map[string]any{"order_id": map[string]any{"type": "string"}}, "required": []string{"order_id"}},
			"required_permissions": []string{"ai:tool.invoke"},
			"timeout_ms":           5000,
		}
		for k, v := range over {
			if v == nil {
				delete(tool, k)
			} else {
				tool[k] = v
			}
		}
		return tool
	}
	for name, body := range map[string]map[string]any{
		"builtin name":     baseTool(map[string]any{"name": "search_web"}),
		"reserved prefix":  baseTool(map[string]any{"name": "mcp_custom"}),
		"no permissions":   baseTool(map[string]any{"required_permissions": []string{}}),
		"unknown perm":     baseTool(map[string]any{"required_permissions": []string{"ai:nope"}}),
		"array schema":     baseTool(map[string]any{"parameters": map[string]any{"type": "array"}}),
		"restricted hdr":   baseTool(map[string]any{"headers": map[string]string{"Host": "evil.example"}}),
		"ftp url":          baseTool(map[string]any{"url": "ftp://example.com/x"}),
		"bad method":       baseTool(map[string]any{"method": "DELETE"}),
		"missing describe": baseTool(map[string]any{"description": ""}),
	} {
		if status, resp := e.do(http.MethodPost, "/api/admin/agent/tools", token, body); status != http.StatusBadRequest {
			t.Fatalf("%s: expected 400, got %d %v", name, status, resp)
		}
	}

	status, created := e.do(http.MethodPost, "/api/admin/agent/tools", token, baseTool(nil))
	if status != http.StatusCreated {
		t.Fatalf("create custom tool = %d %v", status, created)
	}
	toolView := mustObject(t, created, "tool")
	customID := toolView["id"].(string)
	if toolView["name"] != "lookup_order" || toolView["status"] != "active" || toolView["method"] != "POST" {
		t.Fatalf("unexpected custom tool view: %v", toolView)
	}
	if toolView["has_headers"] != true {
		t.Fatalf("has_headers should be true: %v", toolView)
	}
	names := toolView["header_names"].([]any)
	if len(names) != 2 || !hasString(names, "Authorization") || !hasString(names, "X-Team") {
		t.Fatalf("unexpected header names: %v", names)
	}
	if strings.Contains(toolJSONString(t, created), "custom-tool-secret") {
		t.Fatalf("custom tool response leaked a header value: %v", created)
	}
	if status, resp := e.do(http.MethodPost, "/api/admin/agent/tools", token, baseTool(nil)); status != http.StatusConflict {
		t.Fatalf("duplicate custom tool = %d %v", status, resp)
	}

	// Test call (POST with headers) and a failing tool.
	status, testResp := e.do(http.MethodPost, "/api/admin/agent/tools/"+customID+"/test", token, map[string]any{"args": map[string]any{"order_id": "ORD-1001"}})
	if status != http.StatusOK || testResp["ok"] != true {
		t.Fatalf("test custom tool = %d %v", status, testResp)
	}
	if result, _ := testResp["result"].(string); !strings.Contains(result, `"ORD-1001"`) || !strings.Contains(result, `"shipped"`) {
		t.Fatalf("unexpected test result: %q", result)
	}
	if tested := mustObject(t, testResp, "tool"); tested["last_tested_at"] == nil || tested["last_error"] != "" {
		t.Fatalf("test timestamp not recorded: %v", tested)
	}
	brokenBody := baseTool(map[string]any{"name": "broken_tool", "url": customServer.URL + "/fail", "parameters": map[string]any{"type": "object", "properties": map[string]any{}}})
	status, brokenResp := e.do(http.MethodPost, "/api/admin/agent/tools", token, brokenBody)
	if status != http.StatusCreated {
		t.Fatalf("create broken tool = %d %v", status, brokenResp)
	}
	brokenID := mustObject(t, brokenResp, "tool")["id"].(string)
	status, failTest := e.do(http.MethodPost, "/api/admin/agent/tools/"+brokenID+"/test", token, map[string]any{"args": map[string]any{}})
	if status != http.StatusOK || failTest["ok"] != false || !strings.Contains(fmt.Sprint(failTest["error"]), "HTTP 500") {
		t.Fatalf("failing test call = %d %v", status, failTest)
	}
	if failedTool := mustObject(t, failTest, "tool"); !strings.Contains(fmt.Sprint(failedTool["last_error"]), "HTTP 500") {
		t.Fatalf("last_error not recorded: %v", failedTool)
	}

	// Update: rename rejected, description/headers/timeout updatable, disabled toggle works.
	if status, resp := e.do(http.MethodPatch, "/api/admin/agent/tools/"+customID, token, map[string]any{"name": "renamed_tool"}); status != http.StatusBadRequest {
		t.Fatalf("rename custom tool = %d %v", status, resp)
	}
	status, updResp := e.do(http.MethodPatch, "/api/admin/agent/tools/"+customID, token, map[string]any{
		"description": "Look up an order's fulfilment status.", "timeout_ms": 8000, "method": "POST",
	})
	if status != http.StatusOK {
		t.Fatalf("update custom tool = %d %v", status, updResp)
	}
	updTool := mustObject(t, updResp, "tool")
	if updTool["description"] != "Look up an order's fulfilment status." || updTool["timeout_ms"].(float64) != 8000 {
		t.Fatalf("update not applied: %v", updTool)
	}
	if updTool["has_headers"] != true {
		t.Fatalf("omitting headers must keep saved headers: %v", updTool)
	}

	// ── MCP server validation and connect ──────────────────────────────────
	for name, body := range map[string]map[string]any{
		"bad url":        {"name": "Bad", "url": "ftp://example.com/mcp", "required_permissions": []string{"ai:tool.invoke"}},
		"bad slug":       {"name": "Bad", "slug": "Bad Slug!", "url": mcpServer.URL + "/mcp", "required_permissions": []string{"ai:tool.invoke"}},
		"no permissions": {"name": "Bad", "url": mcpServer.URL + "/mcp", "required_permissions": []string{}},
		"bad header":     {"name": "Bad", "url": mcpServer.URL + "/mcp", "headers": map[string]string{"X-Bad": "a\nb"}, "required_permissions": []string{"ai:tool.invoke"}},
	} {
		if status, resp := e.do(http.MethodPost, "/api/admin/agent/tools/mcp", token, body); status != http.StatusBadRequest {
			t.Fatalf("%s: expected 400, got %d %v", name, status, resp)
		}
	}
	status, unauthResp := e.do(http.MethodPost, "/api/admin/agent/tools/mcp", token, map[string]any{
		"name": "Wrong Auth", "url": mcpServer.URL + "/mcp",
		"headers": map[string]string{"Authorization": "Bearer wrong"}, "required_permissions": []string{"ai:tool.invoke"},
	})
	if status != http.StatusBadGateway || !strings.Contains(fmt.Sprint(unauthResp["error"]), "401") {
		t.Fatalf("unauthorized MCP connect = %d %v", status, unauthResp)
	}

	mcpBody := map[string]any{
		"name": "Guest Desk", "url": mcpServer.URL + "/mcp",
		"headers":              map[string]string{"Authorization": "Bearer mcp-tool-secret"},
		"required_permissions": []string{"ai:tool.invoke"},
	}
	status, mcpResp := e.do(http.MethodPost, "/api/admin/agent/tools/mcp", token, mcpBody)
	if status != http.StatusCreated {
		t.Fatalf("connect MCP = %d %v", status, mcpResp)
	}
	mcpView := mustObject(t, mcpResp, "server")
	mcpID := mcpView["id"].(string)
	if mcpView["slug"] != "guest_desk" || mcpView["status"] != "connected" || mcpView["protocol_version"] != "2025-03-26" {
		t.Fatalf("unexpected MCP view: %v", mcpView)
	}
	if strings.Contains(toolJSONString(t, mcpResp), "mcp-tool-secret") {
		t.Fatalf("MCP response leaked a header value: %v", mcpResp)
	}
	mcpTools := mcpView["tools"].([]any)
	if len(mcpTools) != 2 {
		t.Fatalf("expected 2 discovered MCP tools, got %v", mcpTools)
	}
	exposed := map[string]bool{}
	for _, raw := range mcpTools {
		tool := raw.(map[string]any)
		exposed[tool["exposed_name"].(string)] = tool["enabled"].(bool)
	}
	if !exposed["mcp_guest_desk_guest_lookup"] || !exposed["mcp_guest_desk_create_note"] {
		t.Fatalf("unexpected exposed MCP tools: %v", exposed)
	}
	if status, resp := e.do(http.MethodPost, "/api/admin/agent/tools/mcp", token, mcpBody); status != http.StatusConflict {
		t.Fatalf("duplicate MCP name = %d %v", status, resp)
	}
	if status, resp := e.do(http.MethodPost, "/api/admin/agent/tools/mcp", token, map[string]any{
		"name": "Other Desk", "slug": "guest_desk", "url": mcpServer.URL + "/mcp",
		"headers": map[string]string{"Authorization": "Bearer mcp-tool-secret"}, "required_permissions": []string{"ai:tool.invoke"},
	}); status != http.StatusConflict {
		t.Fatalf("duplicate MCP slug = %d %v", status, resp)
	}

	// Per-tool enable/disable.
	status, toggled := e.do(http.MethodPatch, "/api/admin/agent/tools/mcp/"+mcpID, token, map[string]any{"enabled_tools": []string{"guest_lookup"}})
	if status != http.StatusOK {
		t.Fatalf("toggle MCP tools = %d %v", status, toggled)
	}
	for _, raw := range mustObject(t, toggled, "server")["tools"].([]any) {
		tool := raw.(map[string]any)
		if tool["name"] == "guest_lookup" && tool["enabled"] != true {
			t.Fatalf("guest_lookup should be enabled: %v", tool)
		}
		if tool["name"] == "create_note" && tool["enabled"] != false {
			t.Fatalf("create_note should be disabled: %v", tool)
		}
	}
	if status, _ := e.do(http.MethodPatch, "/api/admin/agent/tools/mcp/"+mcpID, token, map[string]any{"enabled_tools": []string{"nope"}}); status != http.StatusBadRequest {
		t.Fatalf("unknown enabled_tools entry = %d, want 400", status)
	}

	// Refresh discovers a newly added tool while preserving existing flags.
	mcpFake.mu.Lock()
	mcpFake.extraTool = true
	mcpFake.mu.Unlock()
	status, refreshed := e.do(http.MethodPost, "/api/admin/agent/tools/mcp/"+mcpID+"/refresh", token, map[string]any{})
	if status != http.StatusOK {
		t.Fatalf("refresh MCP = %d %v", status, refreshed)
	}
	flags := map[string]bool{}
	for _, raw := range mustObject(t, refreshed, "server")["tools"].([]any) {
		tool := raw.(map[string]any)
		flags[tool["name"].(string)] = tool["enabled"].(bool)
	}
	if flags["guest_lookup"] != true || flags["create_note"] != false || flags["order_status"] != true {
		t.Fatalf("refresh flags wrong: %v", flags)
	}

	// A failed refresh marks the server error and keeps cached tools.
	mcpFake.mu.Lock()
	mcpFake.down = true
	mcpFake.mu.Unlock()
	status, failRefresh := e.do(http.MethodPost, "/api/admin/agent/tools/mcp/"+mcpID+"/refresh", token, map[string]any{})
	if status != http.StatusBadGateway || !strings.Contains(fmt.Sprint(failRefresh["error"]), "MCP refresh failed") {
		t.Fatalf("failed refresh = %d %v", status, failRefresh)
	}
	_, overview := e.do(http.MethodGet, "/api/admin/agent/control-plane", token, nil)
	mcpAfterFail := findServerByID(t, overview, mcpID)
	if mcpAfterFail["status"] != "error" || !strings.Contains(fmt.Sprint(mcpAfterFail["last_error"]), "503") || len(mcpAfterFail["tools"].([]any)) != 3 {
		t.Fatalf("server should be error with cached tools: %v", mcpAfterFail)
	}
	mcpFake.mu.Lock()
	mcpFake.down = false
	mcpFake.mu.Unlock()
	status, recovered := e.do(http.MethodPost, "/api/admin/agent/tools/mcp/"+mcpID+"/refresh", token, map[string]any{})
	if status != http.StatusOK || mustObject(t, recovered, "server")["status"] != "connected" || mustObject(t, recovered, "server")["last_error"] != "" {
		t.Fatalf("refresh recovery = %d %v", status, recovered)
	}

	// ── Overview read model ────────────────────────────────────────────────
	status, overviewResp := e.do(http.MethodGet, "/api/admin/agent/control-plane", token, nil)
	if status != http.StatusOK {
		t.Fatalf("overview = %d %v", status, overviewResp)
	}
	if strings.Contains(toolJSONString(t, overviewResp), "custom-tool-secret") || strings.Contains(toolJSONString(t, overviewResp), "mcp-tool-secret") {
		t.Fatalf("overview leaked a connected tool secret")
	}
	runtime := mustObject(t, overviewResp, "runtime")
	sourceByName := map[string]string{}
	for _, raw := range runtime["tools"].([]any) {
		tool := raw.(map[string]any)
		sourceByName[tool["name"].(string)] = fmt.Sprint(tool["source"])
	}
	if sourceByName["lookup_order"] != "http" || sourceByName["mcp_guest_desk_guest_lookup"] != "mcp" || sourceByName["mcp_guest_desk_order_status"] != "mcp" {
		t.Fatalf("connected tools missing from runtime.tools: %v", sourceByName)
	}
	if _, present := sourceByName["mcp_guest_desk_create_note"]; present {
		t.Fatalf("disabled MCP tool should not be exposed: %v", sourceByName)
	}
	if sourceByName["search_web"] != "builtin" || len(sourceByName) < 11 {
		t.Fatalf("builtin tools should remain present with source builtin: %v", sourceByName)
	}
	connected := mustObject(t, overviewResp, "connected_tools")
	if len(connected["custom_tools"].([]any)) < 1 || len(connected["mcp_servers"].([]any)) != 1 {
		t.Fatalf("unexpected connected_tools: %v", connected)
	}
	catalog := mustObject(t, overviewResp, "catalog")
	toolNames := catalog["tool_names"].([]any)
	for _, want := range []string{"lookup_order", "mcp_guest_desk_guest_lookup", "mcp_guest_desk_order_status", "search_web"} {
		if !hasString(toolNames, want) {
			t.Fatalf("catalog.tool_names missing %s: %v", want, toolNames)
		}
	}
	perms := catalog["ai_permissions"].([]any)
	foundToolPerm := false
	for _, raw := range perms {
		perm := raw.(map[string]any)
		if perm["key"] == "ai:tool.invoke" {
			foundToolPerm = true
		}
	}
	if !foundToolPerm {
		t.Fatal("ai:tool.invoke permission missing from catalog")
	}

	// A custom skill can reference connected tools, but still rejects unknown ones.
	status, skillResp := e.do(http.MethodPost, "/api/admin/agent/control-plane/skills", token, map[string]any{
		"name": "Connected lookup", "stage": "execute", "risk_level": "medium",
		"required_permissions": []string{"ai:tool.invoke"},
		"tool_names":           []string{"lookup_order", "mcp_guest_desk_guest_lookup"},
	})
	if status != http.StatusCreated {
		t.Fatalf("create skill with connected tools = %d %v", status, skillResp)
	}
	if status, _ := e.do(http.MethodPost, "/api/admin/agent/control-plane/skills", token, map[string]any{
		"name": "Bad tool skill", "stage": "execute", "required_permissions": []string{"ai:tool.invoke"},
		"tool_names": []string{"never_registered"},
	}); status != http.StatusBadRequest {
		t.Fatalf("skill with unknown tool = %d, want 400", status)
	}

	// ── Runtime: tools require the AI permission ───────────────────────────
	agentsByKey := map[string]map[string]any{}
	for _, raw := range overviewResp["agents"].([]any) {
		a := raw.(map[string]any)
		agentsByKey[a["key"].(string)] = a
	}
	analyst := agentsByKey["research-analyst"]
	if analyst == nil {
		t.Fatal("seeded analyst agent missing")
	}
	analystID := analyst["id"].(string)

	// Without ai:tool.invoke the scripted tool calls are refused.
	status, deniedRun := e.do(http.MethodPost, "/api/admin/agent/run", token, map[string]any{
		"agent_id": analystID, "prompt": "Please look up the order status", "session_id": "tools-denied",
	})
	if status != http.StatusOK {
		t.Fatalf("denied run = %d %v", status, deniedRun)
	}
	deniedCalls := deniedRun["tool_calls"].([]any)
	if len(deniedCalls) != 1 || deniedCalls[0].(map[string]any)["ok"] != false {
		t.Fatalf("unpermitted connected tool call should fail: %v", deniedCalls)
	}
	if !strings.Contains(fmt.Sprint(deniedRun["response"]), "not available to this agent") {
		t.Fatalf("denied run response should mention unavailable tool: %v", deniedRun["response"])
	}
	for _, name := range e.llm.lastRequest().ToolNames {
		if name == "lookup_order" || strings.HasPrefix(name, "mcp_guest_desk_") {
			t.Fatalf("connected tool %s offered without permission", name)
		}
	}

	// Grant ai:tool.invoke to the analyst, then run both connected tool kinds.
	permsList := []string{}
	for _, raw := range analyst["permissions"].([]any) {
		permsList = append(permsList, fmt.Sprint(raw))
	}
	permsList = append(permsList, "ai:tool.invoke")
	status, patched := e.do(http.MethodPatch, "/api/admin/agent/control-plane/agents/"+analystID, token, map[string]any{"permissions": permsList})
	if status != http.StatusOK {
		t.Fatalf("grant ai:tool.invoke = %d %v", status, patched)
	}

	status, customRun := e.do(http.MethodPost, "/api/admin/agent/run", token, map[string]any{
		"agent_id": analystID, "prompt": "Please look up the order status for ORD-1001", "session_id": "tools-custom",
	})
	if status != http.StatusOK {
		t.Fatalf("custom tool run = %d %v", status, customRun)
	}
	calls := customRun["tool_calls"].([]any)
	if len(calls) != 1 {
		t.Fatalf("expected one tool call, got %v", calls)
	}
	call := calls[0].(map[string]any)
	if call["name"] != "lookup_order" || call["ok"] != true || !strings.Contains(fmt.Sprint(call["result_preview"]), "shipped") {
		t.Fatalf("unexpected custom tool call: %v", call)
	}
	if !strings.Contains(fmt.Sprint(customRun["response"]), "Based on the tool result") || !strings.Contains(fmt.Sprint(customRun["response"]), "shipped") {
		t.Fatalf("final response missing tool result: %v", customRun["response"])
	}
	assertSpanStage(t, e, fmt.Sprint(customRun["trace_id"]), "lookup_order", "execution")

	offered := map[string]bool{}
	for _, name := range e.llm.lastRequest().ToolNames {
		offered[name] = true
	}
	if !offered["lookup_order"] || !offered["mcp_guest_desk_guest_lookup"] || !offered["mcp_guest_desk_order_status"] {
		t.Fatalf("connected tools should be offered after grant: %v", offered)
	}
	if offered["mcp_guest_desk_create_note"] {
		t.Fatalf("disabled MCP tool must not be offered: %v", offered)
	}

	status, mcpRun := e.do(http.MethodPost, "/api/admin/agent/run", token, map[string]any{
		"agent_id": analystID, "prompt": "Please look up the guest by phone", "session_id": "tools-mcp",
	})
	if status != http.StatusOK {
		t.Fatalf("MCP tool run = %d %v", status, mcpRun)
	}
	mcpCalls := mcpRun["tool_calls"].([]any)
	if len(mcpCalls) != 1 {
		t.Fatalf("expected one MCP tool call, got %v", mcpCalls)
	}
	mcpCall := mcpCalls[0].(map[string]any)
	if mcpCall["name"] != "mcp_guest_desk_guest_lookup" || mcpCall["ok"] != true || !strings.Contains(fmt.Sprint(mcpCall["result_preview"]), "VIP") {
		t.Fatalf("unexpected MCP tool call: %v", mcpCall)
	}
	if !strings.Contains(fmt.Sprint(mcpRun["response"]), "VIP") {
		t.Fatalf("final response missing MCP result: %v", mcpRun["response"])
	}
	assertSpanStage(t, e, fmt.Sprint(mcpRun["trace_id"]), "mcp_guest_desk_guest_lookup", "execution")
	mcpFake.mu.Lock()
	if len(mcpFake.calls) != 1 || !strings.HasPrefix(mcpFake.calls[0], "guest_lookup|+15551230001|Alex") {
		t.Fatalf("unexpected MCP server call log: %v", mcpFake.calls)
	}
	mcpFake.mu.Unlock()

	// Disabling a connected tool removes it from the offered tools.
	if status, resp := e.do(http.MethodPatch, "/api/admin/agent/tools/"+customID, token, map[string]any{"status": "disabled"}); status != http.StatusOK {
		t.Fatalf("disable custom tool = %d %v", status, resp)
	}
	status, disabledRun := e.do(http.MethodPost, "/api/admin/agent/run", token, map[string]any{
		"agent_id": analystID, "prompt": "Please look up the order again", "session_id": "tools-disabled",
	})
	if status != http.StatusOK || disabledRun["tool_calls"].([]any)[0].(map[string]any)["ok"] != false {
		t.Fatalf("disabled custom tool should not run: %d %v", status, disabledRun)
	}
	for _, name := range e.llm.lastRequest().ToolNames {
		if name == "lookup_order" {
			t.Fatal("disabled custom tool offered to the model")
		}
	}
	if status, _ := e.do(http.MethodPatch, "/api/admin/agent/tools/"+customID, token, map[string]any{"status": "active"}); status != http.StatusOK {
		t.Fatalf("re-enable custom tool = %d", status)
	}

	// Disabling an MCP server hides all its tools.
	if status, _ := e.do(http.MethodPatch, "/api/admin/agent/tools/mcp/"+mcpID, token, map[string]any{"status": "disabled"}); status != http.StatusOK {
		t.Fatalf("disable MCP server failed")
	}
	_, afterDisable := e.do(http.MethodGet, "/api/admin/agent/control-plane", token, nil)
	for _, raw := range mustObject(t, afterDisable, "runtime")["tools"].([]any) {
		if strings.HasPrefix(fmt.Sprint(raw.(map[string]any)["name"]), "mcp_guest_desk_") {
			t.Fatalf("disabled MCP server tools should not be listed: %v", raw)
		}
	}
	if status, _ := e.do(http.MethodPatch, "/api/admin/agent/tools/mcp/"+mcpID, token, map[string]any{"status": "connected"}); status != http.StatusOK {
		t.Fatalf("re-enable MCP server failed")
	}

	// ── Audit trail ────────────────────────────────────────────────────────
	for _, action := range []string{"tool.create", "tool.test", "tool.update", "tool.mcp.connect", "tool.mcp.refresh", "tool.mcp.update"} {
		var count int
		if err := e.st.DB.QueryRow(`SELECT COUNT(*) FROM agent_admin_audit WHERE action = $1`, action).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count == 0 {
			t.Fatalf("expected audit rows for %s", action)
		}
	}

	// ── Cross-organization isolation ───────────────────────────────────────
	status, signup := e.do(http.MethodPost, "/api/auth/signup", "", map[string]any{
		"email": "owner@tools-other.test", "password": "other-password-1", "org_name": "Other Tools Co",
	})
	if status != http.StatusCreated {
		t.Fatalf("signup = %d %v", status, signup)
	}
	otherToken := signup["token"].(string)
	status, otherOverview := e.do(http.MethodGet, "/api/admin/agent/control-plane", otherToken, nil)
	if status != http.StatusOK {
		t.Fatalf("other overview = %d", status)
	}
	otherConnected := mustObject(t, otherOverview, "connected_tools")
	if len(otherConnected["custom_tools"].([]any)) != 0 || len(otherConnected["mcp_servers"].([]any)) != 0 {
		t.Fatalf("other org should see no connected tools: %v", otherConnected)
	}
	for _, raw := range mustObject(t, otherOverview, "runtime")["tools"].([]any) {
		if src := fmt.Sprint(raw.(map[string]any)["source"]); src == "http" || src == "mcp" {
			t.Fatalf("other org runtime.tools leaked connected tools: %v", raw)
		}
	}
	for _, tc := range []struct {
		method, path string
		body         any
	}{
		{http.MethodPatch, "/api/admin/agent/tools/" + customID, map[string]any{"status": "disabled"}},
		{http.MethodDelete, "/api/admin/agent/tools/" + customID, nil},
		{http.MethodPost, "/api/admin/agent/tools/" + customID + "/test", map[string]any{"args": map[string]any{}}},
		{http.MethodPatch, "/api/admin/agent/tools/mcp/" + mcpID, map[string]any{"status": "disabled"}},
		{http.MethodPost, "/api/admin/agent/tools/mcp/" + mcpID + "/refresh", map[string]any{}},
		{http.MethodDelete, "/api/admin/agent/tools/mcp/" + mcpID, nil},
	} {
		if status, _ := e.do(tc.method, tc.path, otherToken, tc.body); status != http.StatusNotFound {
			t.Fatalf("cross-org %s %s = %d, want 404", tc.method, tc.path, status)
		}
	}
	// Same names/slugs are allowed in another organization.
	status, otherCreate := e.do(http.MethodPost, "/api/admin/agent/tools", otherToken, baseTool(nil))
	if status != http.StatusCreated {
		t.Fatalf("other org create same tool name = %d %v", status, otherCreate)
	}
	status, otherMCP := e.do(http.MethodPost, "/api/admin/agent/tools/mcp", otherToken, mcpBody)
	if status != http.StatusCreated {
		t.Fatalf("other org create same MCP server = %d %v", status, otherMCP)
	}
	// The original organization still sees exactly its own connected tools.
	_, again := e.do(http.MethodGet, "/api/admin/agent/control-plane", token, nil)
	if len(mustObject(t, again, "connected_tools")["custom_tools"].([]any)) != 2 {
		t.Fatalf("original org custom tools changed unexpectedly: %v", mustObject(t, again, "connected_tools"))
	}

	// ── Operators without Agent Operations cannot mutate ───────────────────
	status, opResp := e.do(http.MethodPost, "/api/admin/operators", token, map[string]any{
		"email": "tools-reader@moorctl.test", "password": "reader-pass-123",
		"console_permissions": []string{"agent:/policies"},
	})
	if status != http.StatusCreated {
		t.Fatalf("create read-only operator = %d %v", status, opResp)
	}
	readerToken := e.login("tools-reader@moorctl.test", "reader-pass-123")
	if status, _ := e.do(http.MethodPost, "/api/admin/agent/tools", readerToken, baseTool(map[string]any{"name": "reader_tool"})); status != http.StatusForbidden {
		t.Fatalf("read-only operator create tool = %d, want 403", status)
	}
	if status, _ := e.do(http.MethodPost, "/api/admin/agent/tools/mcp", readerToken, mcpBody); status != http.StatusForbidden {
		t.Fatalf("read-only operator connect MCP = %d, want 403", status)
	}
	if status, _ := e.do(http.MethodPost, "/api/admin/agent/tools/"+customID+"/test", readerToken, map[string]any{"args": map[string]any{}}); status != http.StatusForbidden {
		t.Fatalf("read-only operator test tool = %d, want 403", status)
	}
	status, readerOverview := e.do(http.MethodGet, "/api/admin/agent/control-plane", readerToken, nil)
	if status != http.StatusOK || len(mustObject(t, readerOverview, "connected_tools")["custom_tools"].([]any)) != 2 {
		t.Fatalf("read-only operator should still see connected tools: %d", status)
	}

	// ── Deletion ───────────────────────────────────────────────────────────
	if status, _ := e.do(http.MethodDelete, "/api/admin/agent/tools/"+brokenID, token, nil); status != http.StatusOK {
		t.Fatalf("delete broken tool failed: %d", status)
	}
	if status, _ := e.do(http.MethodDelete, "/api/admin/agent/tools/"+customID, token, nil); status != http.StatusOK {
		t.Fatalf("delete custom tool failed: %d", status)
	}
	if status, _ := e.do(http.MethodDelete, "/api/admin/agent/tools/mcp/"+mcpID, token, nil); status != http.StatusOK {
		t.Fatalf("delete MCP server failed: %d", status)
	}
	_, afterDelete := e.do(http.MethodGet, "/api/admin/agent/control-plane", token, nil)
	emptyConnected := mustObject(t, afterDelete, "connected_tools")
	if len(emptyConnected["custom_tools"].([]any)) != 0 || len(emptyConnected["mcp_servers"].([]any)) != 0 {
		t.Fatalf("connected tools should be empty after deletion: %v", emptyConnected)
	}
}

func findServerByID(t *testing.T, overview map[string]any, id string) map[string]any {
	t.Helper()
	for _, raw := range mustObject(t, overview, "connected_tools")["mcp_servers"].([]any) {
		srv := raw.(map[string]any)
		if srv["id"] == id {
			return srv
		}
	}
	t.Fatalf("MCP server %s not found in overview", id)
	return nil
}

func assertSpanStage(t *testing.T, e *testEnv, traceID, spanName, wantStage string) {
	t.Helper()
	var stage string
	err := e.st.DB.QueryRowContext(context.Background(),
		`SELECT stage FROM agent_trace_spans WHERE trace_id = $1 AND name = $2 ORDER BY started_at LIMIT 1`,
		traceID, spanName).Scan(&stage)
	if err != nil {
		t.Fatalf("span %s for trace %s not found: %v", spanName, traceID, err)
	}
	if stage != wantStage {
		t.Fatalf("span %s stage = %q, want %q", spanName, stage, wantStage)
	}
}

func toolJSONString(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
