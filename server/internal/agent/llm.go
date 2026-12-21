package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/moorctl/moorctl/internal/agent/tools"
)

// Supported model provider kinds.
const (
	// KindOpenAICompatible covers OpenAI and every OpenAI-compatible endpoint:
	// OpenRouter, Groq, Together, Mistral, DeepSeek, xAI, Google Gemini's
	// OpenAI compatibility layer, vLLM, Ollama, LM Studio, llama.cpp, LiteLLM…
	KindOpenAICompatible = "openai-compatible"
	// KindAnthropic uses the native Anthropic Messages API with tool use.
	KindAnthropic = "anthropic"
)

const anthropicVersion = "2023-06-01"

// NormalizeKind maps empty or unknown kinds to the OpenAI-compatible transport.
func NormalizeKind(kind string) string {
	if strings.EqualFold(strings.TrimSpace(kind), KindAnthropic) {
		return KindAnthropic
	}
	return KindOpenAICompatible
}

// ValidKind reports whether kind is a supported provider kind.
func ValidKind(kind string) bool {
	switch strings.TrimSpace(kind) {
	case KindOpenAICompatible, KindAnthropic:
		return true
	}
	return false
}

// ProviderUsable reports whether a provider configuration has enough
// information to attempt a model call. Keyless local OpenAI-compatible
// servers are allowed; Anthropic and api.openai.com require an API key.
func ProviderUsable(kind, baseURL string, hasAPIKey bool) bool {
	if strings.TrimSpace(baseURL) == "" {
		return false
	}
	if NormalizeKind(kind) == KindAnthropic {
		return hasAPIKey
	}
	if hasAPIKey {
		return true
	}
	return !strings.Contains(strings.ToLower(baseURL), "api.openai.com")
}

// LLMClient talks to one model provider connection. It supports the
// OpenAI-compatible /chat/completions API and the native Anthropic Messages API.
type LLMClient struct {
	Kind    string
	BaseURL string
	APIKey  string
	HTTP    *http.Client
}

// NewLLMClient creates a client for a provider connection.
func NewLLMClient(kind, baseURL, apiKey string, timeout time.Duration) *LLMClient {
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	return &LLMClient{
		Kind:    NormalizeKind(kind),
		BaseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		APIKey:  strings.TrimSpace(apiKey),
		HTTP:    &http.Client{Timeout: timeout},
	}
}

// ToolCall is one function call requested by the model.
type ToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

// ChatUsage is token usage reported by the provider.
type ChatUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

// ChatRequest is a provider-neutral chat completion request. Messages use the
// OpenAI-style role/content shape (system, user, assistant with optional
// tool_calls, tool with tool_call_id); transports translate as needed.
type ChatRequest struct {
	Model       string
	Messages    []map[string]any
	Tools       []tools.Def
	MaxTokens   int
	Temperature float64
}

// ChatResponse is the normalized provider response.
type ChatResponse struct {
	Model     string
	Content   string
	ToolCalls []ToolCall
	Usage     ChatUsage
}

// Chat performs one chat completion call using the client's provider kind.
func (c *LLMClient) Chat(ctx context.Context, req ChatRequest) (*ChatResponse, error) {
	if c == nil || c.HTTP == nil || c.BaseURL == "" {
		return nil, fmt.Errorf("model provider is not configured")
	}
	if c.Kind == KindAnthropic {
		return c.chatAnthropic(ctx, req)
	}
	return c.chatOpenAI(ctx, req)
}

func compactErrorBody(raw []byte) string {
	excerpt := strings.TrimSpace(string(raw))
	if len(excerpt) > 300 {
		excerpt = excerpt[:300] + "…"
	}
	return excerpt
}

// ── OpenAI-compatible transport ─────────────────────────────────────────────

func (c *LLMClient) chatOpenAI(ctx context.Context, req ChatRequest) (*ChatResponse, error) {
	body := map[string]any{
		"model":       req.Model,
		"messages":    req.Messages,
		"temperature": req.Temperature,
	}
	if req.MaxTokens > 0 {
		body["max_tokens"] = req.MaxTokens
	}
	if len(req.Tools) > 0 {
		body["tools"] = req.Tools
		body["tool_choice"] = "auto"
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("encode request: %w", err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/chat/completions", bytes.NewReader(encoded))
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	if c.APIKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+c.APIKey)
	}
	resp, err := c.HTTP.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("provider request failed: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("read provider response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("provider returned HTTP %d: %s", resp.StatusCode, compactErrorBody(raw))
	}
	var parsed struct {
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content   *string    `json:"content"`
				ToolCalls []ToolCall `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
		Usage ChatUsage `json:"usage"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("provider returned an unreadable response")
	}
	if len(parsed.Choices) == 0 {
		return nil, fmt.Errorf("provider returned no choices")
	}
	choice := parsed.Choices[0]
	content := ""
	if choice.Message.Content != nil {
		content = *choice.Message.Content
	}
	for i := range choice.Message.ToolCalls {
		if choice.Message.ToolCalls[i].Type == "" {
			choice.Message.ToolCalls[i].Type = "function"
		}
	}
	return &ChatResponse{
		Model:     parsed.Model,
		Content:   content,
		ToolCalls: choice.Message.ToolCalls,
		Usage:     parsed.Usage,
	}, nil
}

// ── Anthropic Messages transport ────────────────────────────────────────────

type anthropicMessage struct {
	Role    string           `json:"role"`
	Content []map[string]any `json:"content"`
}

type anthropicTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"input_schema"`
}

// anthropicURL joins a base URL with an API path. Bases may be given with or
// without a trailing /v1 (for example https://api.anthropic.com or
// https://api.anthropic.com/v1).
func anthropicURL(base, path string) string {
	b := strings.TrimRight(strings.TrimSpace(base), "/")
	if strings.HasSuffix(b, "/v1") {
		return b + path
	}
	return b + "/v1" + path
}

type plainToolCall struct {
	ID    string
	Name  string
	Input map[string]any
}

func parsePlainToolCall(m map[string]any) (plainToolCall, bool) {
	fn, _ := m["function"].(map[string]any)
	if fn == nil {
		return plainToolCall{}, false
	}
	name, _ := fn["name"].(string)
	if name == "" {
		return plainToolCall{}, false
	}
	id, _ := m["id"].(string)
	argsStr, _ := fn["arguments"].(string)
	input := map[string]any{}
	if strings.TrimSpace(argsStr) != "" {
		var parsed map[string]any
		if err := json.Unmarshal([]byte(argsStr), &parsed); err == nil && parsed != nil {
			input = parsed
		}
	}
	return plainToolCall{ID: id, Name: name, Input: input}, true
}

func extractPlainToolCalls(raw any) []plainToolCall {
	out := []plainToolCall{}
	switch calls := raw.(type) {
	case []map[string]any:
		for _, c := range calls {
			if p, ok := parsePlainToolCall(c); ok {
				out = append(out, p)
			}
		}
	case []any:
		for _, c := range calls {
			if m, ok := c.(map[string]any); ok {
				if p, ok := parsePlainToolCall(m); ok {
					out = append(out, p)
				}
			}
		}
	}
	return out
}

// convertAnthropicMessages translates the runtime's OpenAI-style message stack
// into Anthropic system text plus alternating user/assistant content blocks.
func convertAnthropicMessages(messages []map[string]any) (string, []anthropicMessage, error) {
	systemParts := []string{}
	out := []anthropicMessage{}
	appendBlocks := func(role string, blocks []map[string]any) {
		if len(blocks) == 0 {
			return
		}
		if n := len(out); n > 0 && out[n-1].Role == role {
			out[n-1].Content = append(out[n-1].Content, blocks...)
			return
		}
		out = append(out, anthropicMessage{Role: role, Content: blocks})
	}

	for _, msg := range messages {
		role, _ := msg["role"].(string)
		content, _ := msg["content"].(string)
		switch role {
		case "system":
			if strings.TrimSpace(content) != "" {
				systemParts = append(systemParts, content)
			}
		case "user":
			if strings.TrimSpace(content) != "" {
				appendBlocks("user", []map[string]any{{"type": "text", "text": content}})
			}
		case "assistant":
			blocks := []map[string]any{}
			if strings.TrimSpace(content) != "" {
				blocks = append(blocks, map[string]any{"type": "text", "text": content})
			}
			for _, tc := range extractPlainToolCalls(msg["tool_calls"]) {
				if tc.ID == "" {
					continue
				}
				blocks = append(blocks, map[string]any{"type": "tool_use", "id": tc.ID, "name": tc.Name, "input": tc.Input})
			}
			appendBlocks("assistant", blocks)
		case "tool":
			callID, _ := msg["tool_call_id"].(string)
			if callID == "" {
				continue
			}
			if content == "" {
				content = "(no output)"
			}
			appendBlocks("user", []map[string]any{{"type": "tool_result", "tool_use_id": callID, "content": content}})
		}
	}
	// The Anthropic Messages API requires the first message to use the user role.
	for len(out) > 0 && out[0].Role != "user" {
		out = out[1:]
	}
	if len(out) == 0 {
		return "", nil, fmt.Errorf("no messages to send")
	}
	return strings.Join(systemParts, "\n\n"), out, nil
}

func (c *LLMClient) chatAnthropic(ctx context.Context, req ChatRequest) (*ChatResponse, error) {
	if c.APIKey == "" {
		return nil, fmt.Errorf("API key is required for the Anthropic provider")
	}
	system, messages, err := convertAnthropicMessages(req.Messages)
	if err != nil {
		return nil, err
	}
	maxTokens := req.MaxTokens
	if maxTokens <= 0 {
		maxTokens = 1500
	}
	body := map[string]any{
		"model":      req.Model,
		"max_tokens": maxTokens,
		"messages":   messages,
	}
	if req.Temperature > 0 {
		body["temperature"] = req.Temperature
	}
	if system != "" {
		body["system"] = system
	}
	if len(req.Tools) > 0 {
		anthropicTools := make([]anthropicTool, 0, len(req.Tools))
		for _, def := range req.Tools {
			params := def.Function.Parameters
			if params == nil {
				params = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			anthropicTools = append(anthropicTools, anthropicTool{
				Name: def.Function.Name, Description: def.Function.Description, InputSchema: params,
			})
		}
		body["tools"] = anthropicTools
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("encode request: %w", err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, anthropicURL(c.BaseURL, "/messages"), bytes.NewReader(encoded))
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("x-api-key", c.APIKey)
	httpReq.Header.Set("anthropic-version", anthropicVersion)
	resp, err := c.HTTP.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("provider request failed: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("read provider response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("provider returned HTTP %d: %s", resp.StatusCode, compactErrorBody(raw))
	}
	var parsed struct {
		Model   string `json:"model"`
		Content []struct {
			Type  string          `json:"type"`
			Text  string          `json:"text"`
			ID    string          `json:"id"`
			Name  string          `json:"name"`
			Input json.RawMessage `json:"input"`
		} `json:"content"`
		StopReason string `json:"stop_reason"`
		Usage      struct {
			InputTokens  int `json:"input_tokens"`
			OutputTokens int `json:"output_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("provider returned an unreadable response")
	}
	if len(parsed.Content) == 0 {
		return nil, fmt.Errorf("provider returned no content")
	}
	textParts := []string{}
	toolCalls := []ToolCall{}
	for _, block := range parsed.Content {
		switch block.Type {
		case "text":
			if block.Text != "" {
				textParts = append(textParts, block.Text)
			}
		case "tool_use":
			args := "{}"
			if len(block.Input) > 0 {
				args = string(block.Input)
			}
			tc := ToolCall{ID: block.ID, Type: "function"}
			tc.Function.Name = block.Name
			tc.Function.Arguments = args
			toolCalls = append(toolCalls, tc)
		}
	}
	return &ChatResponse{
		Model:     parsed.Model,
		Content:   strings.Join(textParts, "\n"),
		ToolCalls: toolCalls,
		Usage: ChatUsage{
			PromptTokens:     parsed.Usage.InputTokens,
			CompletionTokens: parsed.Usage.OutputTokens,
			TotalTokens:      parsed.Usage.InputTokens + parsed.Usage.OutputTokens,
		},
	}, nil
}

// ── Model discovery ─────────────────────────────────────────────────────────

// ListModels asks the provider for its available model IDs. Some gateways do
// not implement a models endpoint; callers should treat failures as advisory.
func (c *LLMClient) ListModels(ctx context.Context) ([]string, error) {
	if c == nil || c.HTTP == nil || c.BaseURL == "" {
		return nil, fmt.Errorf("model provider is not configured")
	}
	if c.Kind == KindAnthropic {
		return c.listAnthropicModels(ctx)
	}
	return c.listOpenAIModels(ctx)
}

func dedupeSortedModels(models []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(models))
	for _, raw := range models {
		id := strings.TrimSpace(raw)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	sort.Strings(out)
	if len(out) > 500 {
		out = out[:500]
	}
	return out
}

func parseModelIDs(raw []byte) ([]string, error) {
	// Standard shape: {"data":[{"id":"..."}]} (an empty data array is valid).
	var envelope struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &envelope); err == nil && len(envelope.Data) > 0 {
		var items []struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(envelope.Data, &items); err == nil {
			ids := make([]string, 0, len(items))
			for _, m := range items {
				ids = append(ids, m.ID)
			}
			return dedupeSortedModels(ids), nil
		}
		var plain []string
		if err := json.Unmarshal(envelope.Data, &plain); err == nil {
			return dedupeSortedModels(plain), nil
		}
	}
	// Some gateways return a bare array of ids or of objects.
	var objects []struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(raw, &objects); err == nil {
		ids := make([]string, 0, len(objects))
		for _, m := range objects {
			ids = append(ids, m.ID)
		}
		return dedupeSortedModels(ids), nil
	}
	var stringsList []string
	if err := json.Unmarshal(raw, &stringsList); err == nil {
		return dedupeSortedModels(stringsList), nil
	}
	return nil, fmt.Errorf("provider returned an unreadable model list")
}

func (c *LLMClient) listOpenAIModels(ctx context.Context) ([]string, error) {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/models", nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	httpReq.Header.Set("Accept", "application/json")
	if c.APIKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+c.APIKey)
	}
	resp, err := c.HTTP.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("provider request failed: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, fmt.Errorf("read provider response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("provider returned HTTP %d: %s", resp.StatusCode, compactErrorBody(raw))
	}
	return parseModelIDs(raw)
}

func (c *LLMClient) listAnthropicModels(ctx context.Context) ([]string, error) {
	if c.APIKey == "" {
		return nil, fmt.Errorf("API key is required for the Anthropic provider")
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, anthropicURL(c.BaseURL, "/models?limit=1000"), nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set("x-api-key", c.APIKey)
	httpReq.Header.Set("anthropic-version", anthropicVersion)
	resp, err := c.HTTP.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("provider request failed: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, fmt.Errorf("read provider response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("provider returned HTTP %d: %s", resp.StatusCode, compactErrorBody(raw))
	}
	return parseModelIDs(raw)
}
