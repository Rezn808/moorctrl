package agent

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/moorctl/moorctl/internal/agent/tools"
)

func TestProviderKindHelpers(t *testing.T) {
	if NormalizeKind("") != KindOpenAICompatible || NormalizeKind("openai-compatible") != KindOpenAICompatible {
		t.Fatal("empty/unknown kinds should normalize to openai-compatible")
	}
	if NormalizeKind("anthropic") != KindAnthropic || NormalizeKind(" Anthropic ") != KindAnthropic {
		t.Fatal("anthropic kind should normalize")
	}
	if !ValidKind("openai-compatible") || !ValidKind("anthropic") || ValidKind("mystery") || ValidKind("") {
		t.Fatal("ValidKind returned the wrong result")
	}
	cases := []struct {
		kind, base string
		hasKey     bool
		want       bool
	}{
		{"openai-compatible", "https://api.openai.com/v1", false, false},
		{"openai-compatible", "https://api.openai.com/v1", true, true},
		{"openai-compatible", "http://localhost:11434/v1", false, true},
		{"openai-compatible", "http://localhost:8000/v1", false, true},
		{"openai-compatible", "", true, false},
		{"anthropic", "https://api.anthropic.com", false, false},
		{"anthropic", "https://api.anthropic.com", true, true},
		{"anthropic", "", true, false},
	}
	for _, tc := range cases {
		if got := ProviderUsable(tc.kind, tc.base, tc.hasKey); got != tc.want {
			t.Fatalf("ProviderUsable(%q, %q, %v) = %v; want %v", tc.kind, tc.base, tc.hasKey, got, tc.want)
		}
	}
}

func TestOpenAICompatibleChatAndListModels(t *testing.T) {
	var lastPath, lastAuth string
	var lastBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastPath = r.URL.Path
		lastAuth = r.Header.Get("Authorization")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/models":
			_, _ = w.Write([]byte(`{"data":[{"id":"zeta"},{"id":"alpha"},{"id":"alpha"},{"id":"beta"}]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v1/chat/completions":
			_ = json.NewDecoder(r.Body).Decode(&lastBody)
			_, _ = w.Write([]byte(`{"model":"test-model","choices":[{"message":{"role":"assistant","content":"thinking","tool_calls":[{"id":"call_1","type":"function","function":{"name":"calculator","arguments":"{\"expression\":\"1+1\"}"}}]}}],"usage":{"prompt_tokens":10,"completion_tokens":4,"total_tokens":14}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client := NewLLMClient(KindOpenAICompatible, server.URL+"/v1/", "sk-unit-key", 5*time.Second)
	if client.BaseURL != server.URL+"/v1" {
		t.Fatalf("base URL should be trimmed: %q", client.BaseURL)
	}
	resp, err := client.Chat(context.Background(), ChatRequest{
		Model: "test-model", Messages: []map[string]any{{"role": "user", "content": "hi"}},
		Tools:     []tools.Def{{Type: "function", Function: tools.FuncDef{Name: "calculator", Description: "math", Parameters: map[string]any{"type": "object"}}}},
		MaxTokens: 500, Temperature: 0.2,
	})
	if err != nil {
		t.Fatal(err)
	}
	if lastPath != "/v1/chat/completions" || lastAuth != "Bearer sk-unit-key" {
		t.Fatalf("unexpected request path/auth: %q %q", lastPath, lastAuth)
	}
	if lastBody["model"] != "test-model" || lastBody["tool_choice"] != "auto" || lastBody["max_tokens"].(float64) != 500 {
		t.Fatalf("unexpected request body: %v", lastBody)
	}
	if resp.Content != "thinking" || len(resp.ToolCalls) != 1 || resp.ToolCalls[0].Function.Name != "calculator" {
		t.Fatalf("unexpected parsed response: %+v", resp)
	}
	if resp.Usage.TotalTokens != 14 || resp.Model != "test-model" {
		t.Fatalf("unexpected usage/model: %+v", resp)
	}

	models, err := client.ListModels(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 3 || models[0] != "alpha" || models[1] != "beta" || models[2] != "zeta" {
		t.Fatalf("models should be deduped and sorted: %v", models)
	}
	if lastAuth != "Bearer sk-unit-key" {
		t.Fatalf("models request should send the API key: %q", lastAuth)
	}

	// Keyless client must not send an Authorization header.
	keyless := NewLLMClient(KindOpenAICompatible, server.URL+"/v1", "", 5*time.Second)
	lastAuth = "unset"
	if _, err := keyless.ListModels(context.Background()); err != nil {
		t.Fatal(err)
	}
	if lastAuth != "" {
		t.Fatalf("keyless client should not send Authorization, got %q", lastAuth)
	}
}

func TestOpenAICompatibleErrorStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"error":{"message":"invalid api key"}}`, http.StatusUnauthorized)
	}))
	defer server.Close()
	client := NewLLMClient(KindOpenAICompatible, server.URL+"/v1", "bad-key", 5*time.Second)
	_, err := client.Chat(context.Background(), ChatRequest{Model: "m", Messages: []map[string]any{{"role": "user", "content": "x"}}})
	if err == nil || !strings.Contains(err.Error(), "HTTP 401") || !strings.Contains(err.Error(), "invalid api key") {
		t.Fatalf("unexpected error: %v", err)
	}
	if strings.Contains(err.Error(), "bad-key") {
		t.Fatal("errors must not include the API key")
	}
}

func TestConvertAnthropicMessages(t *testing.T) {
	messages := []map[string]any{
		{"role": "system", "content": "System one."},
		{"role": "system", "content": "System two."},
		// Leading assistant turns are dropped because Anthropic requires the
		// first message to be from the user.
		{"role": "assistant", "content": "Old assistant turn."},
		{"role": "user", "content": "Hello"},
		{"role": "assistant", "content": "", "tool_calls": []map[string]any{
			{"id": "call_1", "type": "function", "function": map[string]any{"name": "calculator", "arguments": `{"expression":"2+2"}`}},
			{"id": "call_2", "type": "function", "function": map[string]any{"name": "current_time", "arguments": "not json"}},
		}},
		{"role": "tool", "tool_call_id": "call_1", "content": "4"},
		{"role": "tool", "tool_call_id": "call_2", "content": ""},
		{"role": "assistant", "content": "The answer is 4."},
		{"role": "user", "content": "Thanks"},
	}
	system, converted, err := convertAnthropicMessages(messages)
	if err != nil {
		t.Fatal(err)
	}
	if system != "System one.\n\nSystem two." {
		t.Fatalf("unexpected system text: %q", system)
	}
	if len(converted) != 5 {
		t.Fatalf("expected 5 merged messages, got %d: %+v", len(converted), converted)
	}
	if converted[0].Role != "user" || converted[0].Content[0]["text"] != "Hello" {
		t.Fatalf("first message should be the user turn: %+v", converted[0])
	}
	if converted[1].Role != "assistant" || len(converted[1].Content) != 2 {
		t.Fatalf("assistant should carry two tool_use blocks: %+v", converted[1])
	}
	firstUse := converted[1].Content[0]
	if firstUse["type"] != "tool_use" || firstUse["id"] != "call_1" || firstUse["name"] != "calculator" {
		t.Fatalf("unexpected tool_use block: %+v", firstUse)
	}
	if input, _ := firstUse["input"].(map[string]any); input["expression"] != "2+2" {
		t.Fatalf("tool arguments should be decoded to an input object: %+v", firstUse)
	}
	secondUse := converted[1].Content[1]
	if input, _ := secondUse["input"].(map[string]any); input == nil || len(input) != 0 {
		t.Fatalf("invalid tool arguments should become an empty input object: %+v", secondUse)
	}
	// Consecutive tool results merge into one user message with two tool_result blocks.
	if converted[2].Role != "user" || len(converted[2].Content) != 2 {
		t.Fatalf("tool results should merge into one user message: %+v", converted[2])
	}
	if converted[2].Content[0]["type"] != "tool_result" || converted[2].Content[0]["tool_use_id"] != "call_1" || converted[2].Content[0]["content"] != "4" {
		t.Fatalf("unexpected tool_result block: %+v", converted[2].Content[0])
	}
	if converted[2].Content[1]["content"] != "(no output)" {
		t.Fatalf("empty tool result should have placeholder content: %+v", converted[2].Content[1])
	}
	if converted[3].Role != "assistant" || converted[4].Role != "user" {
		t.Fatalf("roles should alternate: %+v", converted)
	}

	if _, _, err := convertAnthropicMessages([]map[string]any{{"role": "assistant", "content": "only assistant"}}); err == nil {
		t.Fatal("messages without a user turn must be rejected for Anthropic")
	}
}

func TestAnthropicChatAndListModels(t *testing.T) {
	var paths []string
	var lastHeaders http.Header
	var lastBody map[string]any
	var mode string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		lastHeaders = r.Header.Clone()
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(`{"data":[{"id":"claude-b"},{"id":"claude-a"}]}`))
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&lastBody)
		if mode == "final" {
			_, _ = w.Write([]byte(`{"model":"claude-test","content":[{"type":"text","text":"Final answer."}],"stop_reason":"end_turn","usage":{"input_tokens":21,"output_tokens":7}}`))
			return
		}
		_, _ = w.Write([]byte(`{"model":"claude-test","content":[{"type":"text","text":"Let me check."},{"type":"tool_use","id":"toolu_9","name":"calculator","input":{"expression":"6*7"}}],"stop_reason":"tool_use","usage":{"input_tokens":33,"output_tokens":11}}`))
	}))
	defer server.Close()

	// A base URL with and without /v1 both reach /v1/messages.
	for _, base := range []string{server.URL, server.URL + "/v1/"} {
		client := NewLLMClient(KindAnthropic, base, "sk-ant-unit-key", 5*time.Second)
		OpenAI := map[string]any{"question": "answer"}
		resp, err := client.Chat(context.Background(), ChatRequest{
			Model: "claude-test",
			Messages: []map[string]any{
				{"role": "system", "content": "Be helpful."},
				{"role": "user", "content": "What is 6*7?"},
				{"role": "assistant", "content": "", "tool_calls": []map[string]any{
					{"id": "call_1", "type": "function", "function": map[string]any{"name": "calculator", "arguments": `{"expression":"6*7"}`}},
				}},
				{"role": "tool", "tool_call_id": "call_1", "content": "42"},
				{"role": "user", "content": OpenAI["question"].(string)},
			},
			Tools: []tools.Def{{Type: "function", Function: tools.FuncDef{
				Name: "calculator", Description: "Evaluate math", Parameters: map[string]any{"type": "object", "properties": map[string]any{"expression": map[string]any{"type": "string"}}},
			}}},
			MaxTokens: 900, Temperature: 0.2,
		})
		if err != nil {
			t.Fatal(err)
		}
		if paths[len(paths)-1] != "/v1/messages" {
			t.Fatalf("base %q: unexpected path %q", base, paths[len(paths)-1])
		}
		if lastHeaders.Get("x-api-key") != "sk-ant-unit-key" || lastHeaders.Get("anthropic-version") != anthropicVersion {
			t.Fatalf("unexpected anthropic headers: %v", lastHeaders)
		}
		if lastHeaders.Get("Authorization") != "" {
			t.Fatalf("anthropic requests must not send an Authorization header: %v", lastHeaders)
		}
		if lastBody["model"] != "claude-test" || lastBody["max_tokens"].(float64) != 900 || lastBody["system"] != "Be helpful." {
			t.Fatalf("unexpected anthropic body: %v", lastBody)
		}
		// The tool call and tool result cross the wire as tool_use / tool_result blocks.
		msgs := lastBody["messages"].([]any)
		if len(msgs) != 3 {
			t.Fatalf("expected 3 translated messages, got %d: %v", len(msgs), msgs)
		}
		assistantContent := msgs[1].(map[string]any)["content"].([]any)
		if assistantContent[0].(map[string]any)["type"] != "tool_use" {
			t.Fatalf("assistant message should contain tool_use: %v", assistantContent)
		}
		toolContent := msgs[2].(map[string]any)["content"].([]any)
		if toolContent[0].(map[string]any)["type"] != "tool_result" || toolContent[0].(map[string]any)["tool_use_id"] != "call_1" {
			t.Fatalf("tool result should be translated: %v", toolContent)
		}
		toolDefs := lastBody["tools"].([]any)
		if toolDefs[0].(map[string]any)["name"] != "calculator" || toolDefs[0].(map[string]any)["input_schema"] == nil {
			t.Fatalf("tools should use input_schema: %v", toolDefs)
		}
		if resp.Content != "Let me check." || len(resp.ToolCalls) != 1 || resp.ToolCalls[0].ID != "toolu_9" ||
			resp.ToolCalls[0].Function.Name != "calculator" || resp.ToolCalls[0].Function.Arguments != `{"expression":"6*7"}` {
			t.Fatalf("unexpected parsed anthropic response: %+v", resp)
		}
		if resp.Usage.PromptTokens != 33 || resp.Usage.CompletionTokens != 11 || resp.Usage.TotalTokens != 44 {
			t.Fatalf("unexpected anthropic usage: %+v", resp.Usage)
		}
		if resp.Model != "claude-test" {
			t.Fatalf("unexpected model: %q", resp.Model)
		}

		// Final-text responses parse cleanly too.
		mode = "final"
		finalResp, err := client.Chat(context.Background(), ChatRequest{Model: "claude-test", Messages: []map[string]any{{"role": "user", "content": "hi"}}})
		if err != nil {
			t.Fatal(err)
		}
		if finalResp.Content != "Final answer." || len(finalResp.ToolCalls) != 0 || finalResp.Usage.TotalTokens != 28 {
			t.Fatalf("unexpected final response: %+v", finalResp)
		}
		mode = ""

		models, err := client.ListModels(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if len(models) != 2 || models[0] != "claude-a" || models[1] != "claude-b" {
			t.Fatalf("unexpected anthropic models: %v", models)
		}
		if paths[len(paths)-1] != "/v1/models" {
			t.Fatalf("unexpected models path: %q", paths[len(paths)-1])
		}
	}

	// Missing key fails before any HTTP request.
	keyless := NewLLMClient(KindAnthropic, server.URL, "", 5*time.Second)
	before := len(paths)
	if _, err := keyless.Chat(context.Background(), ChatRequest{Model: "claude-test", Messages: []map[string]any{{"role": "user", "content": "hi"}}}); err == nil || !strings.Contains(err.Error(), "API key") {
		t.Fatalf("expected API key error, got %v", err)
	}
	if _, err := keyless.ListModels(context.Background()); err == nil || !strings.Contains(err.Error(), "API key") {
		t.Fatalf("expected API key error for models, got %v", err)
	}
	if len(paths) != before {
		t.Fatal("keyless anthropic client must not make HTTP requests")
	}
}

func TestParseModelIDsVariants(t *testing.T) {
	cases := []struct {
		raw  string
		want []string
	}{
		{`{"data":[{"id":"b"},{"id":"a"},{"id":""}]}`, []string{"a", "b"}},
		{`[{"id":"m2"},{"id":"m1"}]`, []string{"m1", "m2"}},
		{`["z","y","z"]`, []string{"y", "z"}},
		{`{"data":[]}`, []string{}},
	}
	for _, tc := range cases {
		got, err := parseModelIDs([]byte(tc.raw))
		if err != nil {
			t.Fatalf("parseModelIDs(%s): %v", tc.raw, err)
		}
		if strings.Join(got, ",") != strings.Join(tc.want, ",") {
			t.Fatalf("parseModelIDs(%s) = %v; want %v", tc.raw, got, tc.want)
		}
	}
	if _, err := parseModelIDs([]byte(`{"unexpected":true}`)); err == nil {
		t.Fatal("unexpected shape should be rejected")
	}
}

func TestEstimateCostKnownAndUnknownModels(t *testing.T) {
	if got := EstimateCost("gpt-4o-mini", 1_000_000, 1_000_000); got < 0.74 || got > 0.76 {
		t.Fatalf("unexpected gpt-4o-mini cost: %v", got)
	}
	if got := EstimateCost("claude-sonnet-4-5", 1_000_000, 0); got != 3.0 {
		t.Fatalf("unexpected claude-sonnet cost: %v", got)
	}
	if got := EstimateCost("openrouter/anthropic/claude-sonnet-4", 0, 1_000_000); got != 15.0 {
		t.Fatalf("provider prefixes should be stripped: %v", got)
	}
	if got := EstimateCost("llama3.1:8b", 1_000_000, 1_000_000); got != 0 {
		t.Fatalf("local/unknown models should estimate zero cost: %v", got)
	}
}
