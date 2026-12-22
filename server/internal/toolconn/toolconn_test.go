package toolconn

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/moorctl/moorctl/internal/store"
)

func TestValidateToolNameRejectsBuiltinsAndReserved(t *testing.T) {
	cases := map[string]bool{
		"lookup_order":     true,
		"s_1":              true,
		"search_web":       false, // built-in
		"mcp_guest_lookup": false, // reserved prefix
		"UpperCase":        false,
		"x":                false, // too short
		"has space":        false,
		"":                 false,
	}
	for name, wantOK := range cases {
		err := ValidateToolName(name)
		if wantOK && err != nil {
			t.Fatalf("ValidateToolName(%q) unexpected error: %v", name, err)
		}
		if !wantOK && err == nil {
			t.Fatalf("ValidateToolName(%q) should have failed", name)
		}
	}
}

func TestSlugifyAndExposedMCPNames(t *testing.T) {
	cases := map[string]string{
		"Guest Desk":                     "guest_desk",
		"  1Password! ":                  "s_1password",
		"---":                            "server",
		"A":                              "as",
		"Very Long MCP Server Name Here": "very_long_mcp_server",
	}
	for input, want := range cases {
		if got := Slugify(input); got != want {
			t.Fatalf("Slugify(%q) = %q, want %q", input, got, want)
		}
		if err := ValidateSlug(Slugify(input)); err != nil {
			t.Fatalf("derived slug %q invalid: %v", Slugify(input), err)
		}
	}
	discovered := []store.MCPTool{
		{Name: "get-item", Enabled: true},
		{Name: "get_item", Enabled: true},
		{Name: "123 lookup", Enabled: true},
		{Name: strings.Repeat("long_tool_name_", 6), Enabled: true},
	}
	assigned := AssignExposedNames("guest_desk", discovered)
	want := []string{
		"mcp_guest_desk_get_item",
		"mcp_guest_desk_get_item_2",
		"mcp_guest_desk_t_123_lookup",
	}
	for i, prefix := range want {
		if assigned[i].ExposedName != prefix {
			t.Fatalf("tool %d exposed name = %q, want %q", i, assigned[i].ExposedName, prefix)
		}
	}
	if len(assigned[3].ExposedName) > MaxExposedNameLen {
		t.Fatalf("exposed name too long: %d", len(assigned[3].ExposedName))
	}
	seen := map[string]bool{}
	for _, tool := range assigned {
		if seen[tool.ExposedName] {
			t.Fatalf("duplicate exposed name %s", tool.ExposedName)
		}
		seen[tool.ExposedName] = true
	}
}

func TestNormalizeHeadersAndParameters(t *testing.T) {
	headers, names, err := NormalizeHeaders(map[string]string{
		"authorization": "Bearer abc",
		"x-api-key":     "k",
	})
	if err != nil {
		t.Fatal(err)
	}
	if headers["Authorization"] != "Bearer abc" || headers["X-Api-Key"] != "k" {
		t.Fatalf("headers not canonicalized: %v", headers)
	}
	if len(names) != 2 || names[0] != "Authorization" || names[1] != "X-Api-Key" {
		t.Fatalf("unexpected header names: %v", names)
	}
	bad := []map[string]string{
		{"Host": "evil"},
		{"X-Bad": "line1\r\nline2"},
		{"Bad Name": "v"},
		{"X-Empty": "   "},
		{"Authorization": "a", "authorization": "b"},
	}
	for _, input := range bad {
		if _, _, err := NormalizeHeaders(input); err == nil {
			t.Fatalf("NormalizeHeaders(%v) should fail", input)
		}
	}
	params, err := NormalizeParameters(json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"}},"required":["id"]}`))
	if err != nil || !strings.Contains(string(params), `"required":["id"]`) {
		t.Fatalf("NormalizeParameters valid = %s, %v", params, err)
	}
	if _, err := NormalizeParameters(json.RawMessage(`{"type":"array"}`)); err == nil {
		t.Fatal("array schema should be rejected")
	}
	if _, err := NormalizeParameters(json.RawMessage(`{"type":"object","properties":[]}`)); err == nil {
		t.Fatal("non-object properties should be rejected")
	}
	if params, err := NormalizeParameters(nil); err != nil || string(params) != `{"type":"object","properties":{}}` {
		t.Fatalf("default parameters = %s, %v", params, err)
	}
}

func TestCallHTTPToolPOSTAndGET(t *testing.T) {
	var mu sync.Mutex
	var lastAuth, lastBody string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer http-secret" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/post":
			raw, _ := io.ReadAll(r.Body)
			mu.Lock()
			lastAuth = r.Header.Get("Authorization")
			lastBody = string(raw)
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok":true,"order":"ORD-1"}`))
		case "/get":
			_, _ = w.Write([]byte("query:" + r.URL.RawQuery))
		case "/fail":
			http.Error(w, "boom", http.StatusInternalServerError)
		case "/redirect":
			http.Redirect(w, r, "/get", http.StatusTemporaryRedirect)
		case "/huge":
			_, _ = w.Write([]byte(strings.Repeat("x", maxHTTPResponseBytes+100)))
		}
	}))
	defer server.Close()

	headers := map[string]string{"Authorization": "Bearer http-secret"}
	out, err := CallHTTPTool(context.Background(), HTTPToolConfig{
		Method: "POST", URL: server.URL + "/post", Headers: headers, Timeout: 5 * time.Second,
	}, map[string]any{"order_id": "ORD-1"})
	if err != nil {
		t.Fatal(err)
	}
	if out != `{"ok":true,"order":"ORD-1"}` {
		t.Fatalf("POST output = %q", out)
	}
	mu.Lock()
	if lastAuth != "Bearer http-secret" || !strings.Contains(lastBody, `"order_id":"ORD-1"`) {
		t.Fatalf("unexpected POST request auth=%q body=%q", lastAuth, lastBody)
	}
	mu.Unlock()

	out, err = CallHTTPTool(context.Background(), HTTPToolConfig{
		Method: "GET", URL: server.URL + "/get", Headers: headers,
	}, map[string]any{"id": "42", "nested": map[string]any{"a": 1}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "id=42") || !strings.Contains(out, "nested=%7B%22a%22%3A1%7D") {
		t.Fatalf("GET output = %q", out)
	}

	if _, err := CallHTTPTool(context.Background(), HTTPToolConfig{Method: "POST", URL: server.URL + "/fail", Headers: headers}, nil); err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("expected HTTP 500 error, got %v", err)
	}
	if _, err := CallHTTPTool(context.Background(), HTTPToolConfig{Method: "POST", URL: server.URL + "/redirect", Headers: headers}, nil); err == nil || !strings.Contains(err.Error(), "redirect") {
		t.Fatalf("redirects must not be followed, got %v", err)
	}
	if _, err := CallHTTPTool(context.Background(), HTTPToolConfig{Method: "POST", URL: server.URL + "/post"}, nil); err == nil || !strings.Contains(err.Error(), "HTTP 401") {
		t.Fatalf("missing header should fail with 401, got %v", err)
	}
	huge, err := CallHTTPTool(context.Background(), HTTPToolConfig{Method: "GET", URL: server.URL + "/huge", Headers: headers}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(huge, "truncated") {
		t.Fatalf("huge response should be truncated: %q", huge[:80])
	}
	if _, err := CallHTTPTool(context.Background(), HTTPToolConfig{Method: "POST", URL: "ftp://example.com/x"}, nil); err == nil {
		t.Fatal("ftp URL should be rejected")
	}
	if _, err := CallHTTPTool(context.Background(), HTTPToolConfig{Method: "POST", URL: "http://user:pass@example.com/x"}, nil); err == nil {
		t.Fatal("embedded credentials should be rejected")
	}
}

// fakeMCP is a minimal Streamable HTTP MCP server for tests. tools/list and
// tools/call can answer with JSON or SSE based on the request headers.
type fakeMCP struct {
	mu           sync.Mutex
	auth         string
	initCount    int
	tools        []string
	calls        []string
	useSSE       bool
	expireFirst  bool
	failInit     bool
	lastProtocol string
	sessions     map[string]string // session id -> "valid" (or "" for expired)
}

func (f *fakeMCP) handler(w http.ResponseWriter, r *http.Request) {
	if f.auth != "" && r.Header.Get("Authorization") != f.auth {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if r.Method != http.MethodPost || r.URL.Path != "/mcp" {
		http.NotFound(w, r)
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
	f.mu.Lock()
	defer f.mu.Unlock()
	if p := r.Header.Get("Mcp-Protocol-Version"); p != "" {
		f.lastProtocol = p
	}
	writeResult := func(result any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(req.ID), "result": result})
	}
	writeError := func(code int, message string) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(req.ID), "error": map[string]any{"code": code, "message": message}})
	}
	switch req.Method {
	case "initialize":
		if f.failInit {
			http.Error(w, "nope", http.StatusBadGateway)
			return
		}
		f.initCount++
		session := "sess-1"
		if f.expireFirst {
			session = "sess-1"
			if f.initCount > 1 {
				session = "sess-2"
			}
		}
		w.Header().Set("Mcp-Session-Id", session)
		writeResult(map[string]any{
			"protocolVersion": "2025-03-26",
			"serverInfo":      map[string]any{"name": "fake-mcp", "version": "1.0"},
			"capabilities":    map[string]any{"tools": map[string]any{}},
		})
	case "notifications/initialized":
		w.WriteHeader(http.StatusAccepted)
	case "tools/list":
		if r.Header.Get("Mcp-Session-Id") == "" {
			writeError(-32600, "missing session")
			return
		}
		tools := make([]map[string]any, 0, len(f.tools))
		for _, name := range f.tools {
			tools = append(tools, map[string]any{
				"name": name, "description": "Tool " + name,
				"inputSchema": map[string]any{"type": "object", "properties": map[string]any{"msg": map[string]any{"type": "string"}}},
			})
		}
		if f.useSSE {
			w.Header().Set("Content-Type", "text/event-stream")
			payload, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(req.ID), "result": map[string]any{"tools": tools}})
			_, _ = w.Write([]byte("event: message\ndata: " + string(payload) + "\n\n"))
			return
		}
		writeResult(map[string]any{"tools": tools})
	case "tools/call":
		name, _ := req.Params["name"].(string)
		args, _ := req.Params["arguments"].(map[string]any)
		f.calls = append(f.calls, name+":"+argStringTest(args, "msg"))
		if f.expireFirst && r.Header.Get("Mcp-Session-Id") == "sess-1" {
			http.Error(w, "session not found", http.StatusNotFound)
			return
		}
		if name == "explode" {
			writeError(-32602, "explode failed")
			return
		}
		result := map[string]any{"content": []map[string]any{{"type": "text", "text": "echo:" + argStringTest(args, "msg")}}}
		if name == "fail_result" {
			result = map[string]any{"isError": true, "content": []map[string]any{{"type": "text", "text": "tool reported failure"}}}
		}
		if f.useSSE {
			w.Header().Set("Content-Type", "text/event-stream")
			notify, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": "notifications/progress", "params": map[string]any{"progress": 1}})
			payload, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(req.ID), "result": result})
			_, _ = w.Write([]byte("event: message\ndata: " + string(notify) + "\n\nevent: message\ndata: " + string(payload) + "\n\n"))
			return
		}
		writeResult(result)
	default:
		writeError(-32601, "method not found")
	}
}

func argStringTest(args map[string]any, key string) string {
	if v, ok := args[key].(string); ok {
		return v
	}
	return ""
}

func TestMCPDiscoverAndCall(t *testing.T) {
	fake := &fakeMCP{auth: "Bearer mcp-unit", tools: []string{"echo", "explode", "fail_result"}}
	server := httptest.NewServer(http.HandlerFunc(fake.handler))
	defer server.Close()

	discovery, err := DiscoverMCP(context.Background(), server.URL+"/mcp", map[string]string{"Authorization": "Bearer mcp-unit"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if discovery.ProtocolVersion != "2025-03-26" || len(discovery.Tools) != 3 {
		t.Fatalf("unexpected discovery: %+v", discovery)
	}
	if !strings.Contains(string(discovery.ServerInfo), "fake-mcp") {
		t.Fatalf("server info missing: %s", discovery.ServerInfo)
	}
	if fake.lastProtocol != "2025-03-26" {
		t.Fatalf("protocol version header not sent: %q", fake.lastProtocol)
	}

	out, err := CallMCPTool(context.Background(), server.URL+"/mcp", map[string]string{"Authorization": "Bearer mcp-unit"}, "echo", map[string]any{"msg": "hello"}, 0)
	if err != nil || out != "echo:hello" {
		t.Fatalf("CallMCPTool echo = %q, %v", out, err)
	}
	if _, err := CallMCPTool(context.Background(), server.URL+"/mcp", map[string]string{"Authorization": "Bearer mcp-unit"}, "explode", nil, 0); err == nil || !strings.Contains(err.Error(), "MCP error -32602") {
		t.Fatalf("expected JSON-RPC error, got %v", err)
	}
	if _, err := CallMCPTool(context.Background(), server.URL+"/mcp", map[string]string{"Authorization": "Bearer mcp-unit"}, "fail_result", nil, 0); err == nil || !strings.Contains(err.Error(), "tool reported failure") {
		t.Fatalf("expected isError to surface, got %v", err)
	}
	if _, err := CallMCPTool(context.Background(), server.URL+"/mcp", map[string]string{"Authorization": "Bearer wrong"}, "echo", nil, 0); err == nil || !strings.Contains(err.Error(), "HTTP 401") {
		t.Fatalf("expected 401 error, got %v", err)
	}
	if _, err := DiscoverMCP(context.Background(), server.URL+"/mcp", map[string]string{"Authorization": "Bearer mcp-unit"}, 0); err != nil {
		t.Fatal(err)
	}
	// Authorization header should not leak to unrelated servers when wrong.
	if _, err := DiscoverMCP(context.Background(), "ftp://example.com/mcp", nil, 0); err == nil {
		t.Fatal("non-http MCP URL should be rejected")
	}
}

func TestMCPEventStreamAndSessionRetry(t *testing.T) {
	fake := &fakeMCP{tools: []string{"echo"}, useSSE: true}
	server := httptest.NewServer(http.HandlerFunc(fake.handler))
	defer server.Close()
	discovery, err := DiscoverMCP(context.Background(), server.URL+"/mcp", nil, 0)
	if err != nil || len(discovery.Tools) != 1 {
		t.Fatalf("SSE discovery = %+v, %v", discovery, err)
	}
	out, err := CallMCPTool(context.Background(), server.URL+"/mcp", nil, "echo", map[string]any{"msg": "sse"}, 0)
	if err != nil || out != "echo:sse" {
		t.Fatalf("SSE call = %q, %v", out, err)
	}

	expiring := &fakeMCP{tools: []string{"echo"}, expireFirst: true}
	expiringServer := httptest.NewServer(http.HandlerFunc(expiring.handler))
	defer expiringServer.Close()
	out, err = CallMCPTool(context.Background(), expiringServer.URL+"/mcp", nil, "echo", map[string]any{"msg": "retry"}, 0)
	if err != nil || out != "echo:retry" {
		t.Fatalf("expired session retry = %q, %v", out, err)
	}
	if expiring.initCount < 2 {
		t.Fatalf("expected a second initialize after session expiry, got %d", expiring.initCount)
	}
}

func TestBuildMCPToolsPreservesEnabledOnRefresh(t *testing.T) {
	discovered := []MCPRemoteTool{
		{Name: "a", Description: "A", InputSchema: json.RawMessage(`{"type":"object","properties":{"x":{"type":"string"}}}`)},
		{Name: "b", Description: "B"},
		{Name: "a", Description: "duplicate"},
	}
	prev := []store.MCPTool{{Name: "a", Enabled: false}}
	tools := BuildMCPTools("my_srv", discovered, nil, prev, true)
	if len(tools) != 2 {
		t.Fatalf("expected 2 unique tools, got %d", len(tools))
	}
	if tools[0].Name != "a" || tools[0].Enabled || tools[0].ExposedName != "mcp_my_srv_a" {
		t.Fatalf("existing disabled flag should be preserved: %+v", tools[0])
	}
	if tools[1].Name != "b" || !tools[1].Enabled || tools[1].ExposedName != "mcp_my_srv_b" {
		t.Fatalf("new tool should default enabled: %+v", tools[1])
	}
	if !strings.Contains(string(tools[1].InputSchema), `"type":"object"`) {
		t.Fatalf("missing input schema should default: %s", tools[1].InputSchema)
	}
	explicit := BuildMCPTools("my_srv", discovered, map[string]bool{"b": false, "a": true}, prev, true)
	if !explicit[0].Enabled || explicit[1].Enabled {
		t.Fatalf("explicit enabled map not applied: %+v", explicit)
	}
}
