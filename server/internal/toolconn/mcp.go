package toolconn

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	mcpProtocolVersion   = "2025-03-26"
	mcpDiscoveryTimeout  = 12 * time.Second
	mcpCallTimeout       = 15 * time.Second
	maxMCPResponseBytes  = 4 << 20 // 4 MiB read cap per response
	maxMCPErrorBodyBytes = 1024
	maxMCPPages          = 10
	maxMCPSSEEvents      = 500
)

var errMCPSessionExpired = errors.New("MCP session expired")

// MCPRemoteTool is one tool advertised by an MCP server.
type MCPRemoteTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

// MCPDiscovery is the result of initialize + tools/list on an MCP server.
type MCPDiscovery struct {
	ProtocolVersion string
	ServerInfo      json.RawMessage
	Tools           []MCPRemoteTool
}

type mcpRPCError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

func (e *mcpRPCError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("MCP error %d", e.Code)
	}
	return fmt.Sprintf("MCP error %d: %s", e.Code, ClipRunes(e.Message, 300))
}

type mcpEnvelope struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *mcpRPCError    `json:"error"`
	Method  string          `json:"method"`
}

func mcpIDMatches(raw json.RawMessage, want int) bool {
	if len(raw) == 0 {
		return false
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return false
	}
	switch typed := value.(type) {
	case float64:
		return int(typed) == want && typed == float64(want)
	case string:
		return typed == strconv.Itoa(want)
	}
	return false
}

// matchMCPPayload extracts the JSON-RPC response for wantID from a single
// response object or batch array. The bool reports whether a matching
// response was found.
func matchMCPPayload(raw []byte, wantID int) (json.RawMessage, bool, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, false, nil
	}
	if trimmed[0] == '[' {
		var batch []mcpEnvelope
		if err := json.Unmarshal(trimmed, &batch); err != nil {
			return nil, false, errors.New("MCP server returned an invalid JSON-RPC batch")
		}
		for i := range batch {
			env := batch[i]
			if env.ID != nil && mcpIDMatches(env.ID, wantID) {
				if env.Error != nil {
					return nil, true, env.Error
				}
				return env.Result, true, nil
			}
		}
		return nil, false, nil
	}
	var env mcpEnvelope
	if err := json.Unmarshal(trimmed, &env); err != nil {
		return nil, false, errors.New("MCP server returned invalid JSON")
	}
	if env.ID != nil && mcpIDMatches(env.ID, wantID) {
		if env.Error != nil {
			return nil, true, env.Error
		}
		return env.Result, true, nil
	}
	return nil, false, nil
}

// parseMCPEventStream reads a text/event-stream response until the JSON-RPC
// response matching wantID arrives.
func parseMCPEventStream(body io.Reader, wantID int) (json.RawMessage, error) {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 64<<10), 1<<20)
	var data []string
	events := 0
	dispatch := func() (json.RawMessage, bool, error) {
		if len(data) == 0 {
			return nil, false, nil
		}
		payload := strings.TrimSpace(strings.Join(data, "\n"))
		data = nil
		events++
		if events > maxMCPSSEEvents {
			return nil, false, errors.New("MCP event stream sent too many events")
		}
		if payload == "" || payload == "[DONE]" {
			return nil, false, nil
		}
		return matchMCPPayload([]byte(payload), wantID)
	}
	for scanner.Scan() {
		line := strings.TrimSuffix(scanner.Text(), "\r")
		if line == "" {
			if result, done, err := dispatch(); done || err != nil {
				return result, err
			}
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		field, value, found := strings.Cut(line, ":")
		if !found {
			field, value = line, ""
		} else if strings.HasPrefix(value, " ") {
			value = value[1:]
		}
		if field == "data" {
			data = append(data, value)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("reading MCP event stream failed: %s", clipErrText(err))
	}
	if result, done, err := dispatch(); done || err != nil {
		return result, err
	}
	return nil, errors.New("MCP event stream ended before a response arrived")
}

type mcpSession struct {
	url             string
	headers         map[string]string
	client          *http.Client
	sessionID       string
	protocolVersion string
	nextID          int
	initResult      mcpInitResult
}

type mcpInitResult struct {
	ProtocolVersion string          `json:"protocolVersion"`
	ServerInfo      json.RawMessage `json:"serverInfo"`
	Capabilities    json.RawMessage `json:"capabilities"`
}

func newMCPSession(target string, headers map[string]string, timeout time.Duration) *mcpSession {
	return &mcpSession{
		url:     target,
		headers: headers,
		client:  ToolHTTPClient(timeout),
	}
}

func (s *mcpSession) post(ctx context.Context, payload []byte, expectResponse bool, wantID int) (json.RawMessage, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.url, bytes.NewReader(payload))
	if err != nil {
		return nil, errors.New("could not build the MCP request")
	}
	for name, value := range s.headers {
		canonical := http.CanonicalHeaderKey(name)
		if mcpManagedHeaders[canonical] {
			continue
		}
		req.Header.Set(canonical, value)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if s.sessionID != "" {
		req.Header.Set("Mcp-Session-Id", s.sessionID)
	}
	if s.protocolVersion != "" {
		req.Header.Set("Mcp-Protocol-Version", s.protocolVersion)
	}

	resp, err := s.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("MCP request failed: %s", clipErrText(err))
	}
	defer resp.Body.Close()
	if header := strings.TrimSpace(resp.Header.Get("Mcp-Session-Id")); header != "" {
		s.sessionID = header
	}
	if !expectResponse {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, fmt.Errorf("MCP server returned HTTP %d for a notification", resp.StatusCode)
		}
		return nil, nil
	}
	if resp.StatusCode == http.StatusNotFound && s.sessionID != "" {
		return nil, errMCPSessionExpired
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, maxMCPErrorBodyBytes))
		msg := strings.TrimSpace(string(raw))
		if msg == "" {
			return nil, fmt.Errorf("MCP server returned HTTP %d", resp.StatusCode)
		}
		return nil, fmt.Errorf("MCP server returned HTTP %d: %s", resp.StatusCode, ClipRunes(msg, maxErrorBodyChars))
	}
	contentType := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.Contains(contentType, "text/event-stream") {
		result, err := parseMCPEventStream(resp.Body, wantID)
		if err != nil {
			return nil, err
		}
		return result, nil
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxMCPResponseBytes))
	if err != nil {
		return nil, fmt.Errorf("reading the MCP response failed: %s", clipErrText(err))
	}
	result, found, merr := matchMCPPayload(raw, wantID)
	if merr != nil {
		return nil, merr
	}
	if !found {
		return nil, errors.New("MCP server returned a response without a matching JSON-RPC id")
	}
	return result, nil
}

func (s *mcpSession) request(ctx context.Context, method string, params any) (json.RawMessage, error) {
	s.nextID++
	id := s.nextID
	message := map[string]any{"jsonrpc": "2.0", "id": id, "method": method}
	if params != nil {
		message["params"] = params
	}
	payload, err := json.Marshal(message)
	if err != nil {
		return nil, errors.New("could not encode the MCP request")
	}
	return s.post(ctx, payload, true, id)
}

func (s *mcpSession) notify(ctx context.Context, method string) error {
	message := map[string]any{"jsonrpc": "2.0", "method": method}
	payload, err := json.Marshal(message)
	if err != nil {
		return errors.New("could not encode the MCP notification")
	}
	_, err = s.post(ctx, payload, false, 0)
	return err
}

func (s *mcpSession) initialize(ctx context.Context) error {
	raw, err := s.request(ctx, "initialize", map[string]any{
		"protocolVersion": mcpProtocolVersion,
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "moorctl", "version": "0.1.0"},
	})
	if err != nil {
		return err
	}
	_ = json.Unmarshal(raw, &s.initResult)
	if strings.TrimSpace(s.initResult.ProtocolVersion) != "" {
		s.protocolVersion = strings.TrimSpace(s.initResult.ProtocolVersion)
	} else {
		s.protocolVersion = mcpProtocolVersion
	}
	if len(s.initResult.ServerInfo) == 0 || !json.Valid(s.initResult.ServerInfo) {
		s.initResult.ServerInfo = json.RawMessage(`{}`)
	}
	return s.notify(ctx, "notifications/initialized")
}

// NormalizeMCPTool validates and clips a discovered MCP tool.
func NormalizeMCPTool(tool MCPRemoteTool) (MCPRemoteTool, bool) {
	name := strings.TrimSpace(tool.Name)
	if name == "" || len(name) > 200 {
		return MCPRemoteTool{}, false
	}
	desc := strings.TrimSpace(tool.Description)
	if len(desc) > MaxMCPToolDescLen {
		desc = ClipRunes(desc, MaxMCPToolDescLen)
	}
	schema := json.RawMessage(`{"type":"object","properties":{}}`)
	raw := strings.TrimSpace(string(tool.InputSchema))
	if raw != "" && len(raw) <= MaxParametersBytes {
		var obj map[string]any
		if err := json.Unmarshal([]byte(raw), &obj); err == nil && obj != nil {
			if _, ok := obj["type"]; !ok {
				obj["type"] = "object"
			}
			if normalized, err := json.Marshal(obj); err == nil {
				schema = json.RawMessage(normalized)
			}
		}
	}
	return MCPRemoteTool{Name: name, Description: desc, InputSchema: schema}, true
}

func (s *mcpSession) listTools(ctx context.Context) ([]MCPRemoteTool, error) {
	out := []MCPRemoteTool{}
	seen := map[string]bool{}
	cursor := ""
	for page := 0; page < maxMCPPages; page++ {
		params := map[string]any{}
		if cursor != "" {
			params["cursor"] = cursor
		}
		raw, err := s.request(ctx, "tools/list", params)
		if err != nil {
			return nil, err
		}
		var result struct {
			Tools      []MCPRemoteTool `json:"tools"`
			NextCursor string          `json:"nextCursor"`
		}
		if err := json.Unmarshal(raw, &result); err != nil {
			return nil, errors.New("MCP tools/list returned invalid JSON")
		}
		for _, tool := range result.Tools {
			clean, ok := NormalizeMCPTool(tool)
			if !ok || seen[clean.Name] {
				continue
			}
			seen[clean.Name] = true
			out = append(out, clean)
			if len(out) >= MaxMCPTools {
				return out, nil
			}
		}
		cursor = strings.TrimSpace(result.NextCursor)
		if cursor == "" {
			break
		}
	}
	return out, nil
}

func (s *mcpSession) callTool(ctx context.Context, toolName string, args map[string]any) (string, error) {
	if args == nil {
		args = map[string]any{}
	}
	raw, err := s.request(ctx, "tools/call", map[string]any{"name": toolName, "arguments": args})
	if err != nil {
		return "", err
	}
	return formatMCPCallResult(raw)
}

func formatMCPCallResult(raw json.RawMessage) (string, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return "(no content)", nil
	}
	var result struct {
		Content []struct {
			Type     string `json:"type"`
			Text     string `json:"text"`
			MimeType string `json:"mimeType"`
			URI      string `json:"uri"`
			Resource *struct {
				URI      string `json:"uri"`
				MimeType string `json:"mimeType"`
				Text     string `json:"text"`
			} `json:"resource"`
		} `json:"content"`
		StructuredContent json.RawMessage `json:"structuredContent"`
		IsError           bool            `json:"isError"`
	}
	if err := json.Unmarshal([]byte(trimmed), &result); err != nil {
		// Some servers return a bare value; surface it as text so the model
		// still gets a useful tool result.
		return clipOutput(trimmed), nil
	}
	parts := make([]string, 0, len(result.Content))
	for _, item := range result.Content {
		switch item.Type {
		case "text":
			parts = append(parts, item.Text)
		case "image", "audio":
			mime := item.MimeType
			if mime == "" {
				mime = "binary"
			}
			parts = append(parts, fmt.Sprintf("[%s: %s]", item.Type, mime))
		case "resource":
			if item.Resource != nil {
				if item.Resource.Text != "" {
					parts = append(parts, item.Resource.Text)
				} else if item.Resource.URI != "" {
					parts = append(parts, fmt.Sprintf("[resource: %s]", item.Resource.URI))
				}
			} else if item.URI != "" {
				parts = append(parts, fmt.Sprintf("[resource: %s]", item.URI))
			}
		case "resource_link":
			if item.URI != "" {
				parts = append(parts, fmt.Sprintf("[resource link: %s]", item.URI))
			}
		default:
			if item.Text != "" {
				parts = append(parts, item.Text)
			}
		}
	}
	text := strings.TrimSpace(strings.Join(parts, "\n"))
	if text == "" {
		structured := strings.TrimSpace(string(result.StructuredContent))
		if structured != "" && structured != "null" {
			text = structured
		}
	}
	if text == "" {
		text = "(no content)"
	}
	text = clipOutput(text)
	if result.IsError {
		return "", errors.New("MCP tool error: " + ClipRunes(text, 500))
	}
	return text, nil
}

// DiscoverMCP connects to a remote MCP server using the Streamable HTTP
// transport (initialize → notifications/initialized → tools/list).
func DiscoverMCP(ctx context.Context, target string, headers map[string]string, timeout time.Duration) (*MCPDiscovery, error) {
	validated, err := ValidateURL(target)
	if err != nil {
		return nil, err
	}
	if timeout <= 0 {
		timeout = mcpDiscoveryTimeout
	}
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	session := newMCPSession(validated, headers, timeout)
	if err := session.initialize(callCtx); err != nil {
		return nil, err
	}
	tools, err := session.listTools(callCtx)
	if err != nil {
		return nil, err
	}
	return &MCPDiscovery{
		ProtocolVersion: session.initResult.ProtocolVersion,
		ServerInfo:      session.initResult.ServerInfo,
		Tools:           tools,
	}, nil
}

// CallMCPTool invokes one tool on a remote MCP server. A fresh session is
// initialized per call; if the server expired a session mid-call it is
// re-initialized once.
func CallMCPTool(ctx context.Context, target string, headers map[string]string, toolName string, args map[string]any, timeout time.Duration) (string, error) {
	validated, err := ValidateURL(target)
	if err != nil {
		return "", err
	}
	toolName = strings.TrimSpace(toolName)
	if toolName == "" {
		return "", errors.New("MCP tool name is required")
	}
	if timeout <= 0 {
		timeout = mcpCallTimeout
	}
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for attempt := 0; attempt < 2; attempt++ {
		session := newMCPSession(validated, headers, timeout)
		if err := session.initialize(callCtx); err != nil {
			return "", err
		}
		out, callErr := session.callTool(callCtx, toolName, args)
		if errors.Is(callErr, errMCPSessionExpired) && attempt == 0 {
			continue
		}
		return out, callErr
	}
	return "", errors.New("MCP session could not be established")
}
