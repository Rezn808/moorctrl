// Package toolconn manages operator-connected runtime tools: custom HTTP
// tools and remote MCP (Model Context Protocol) servers speaking Streamable
// HTTP. Connected tools are organization-scoped, keep secrets encrypted at
// rest and are only exposed to agents whose effective AI permissions include
// every permission the tool requires.
package toolconn

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"github.com/moorctl/moorctl/internal/agent/tools"
	"github.com/moorctl/moorctl/internal/store"
)

const (
	// MCPPrefix is reserved for tools imported from MCP servers.
	MCPPrefix = "mcp_"

	MaxCustomToolNameLen = 48
	MaxExposedNameLen    = 60
	MaxSlugLen           = 20
	MaxDescriptionLen    = 800
	MaxURLLen            = 1000
	MaxParametersBytes   = 16 << 10
	MaxHeaders           = 20
	MaxHeaderValueLen    = 2000
	MaxHeadersBytes      = 8000
	MaxMCPTools          = 100
	MaxMCPToolDescLen    = 500

	DefaultHTTPTimeoutMS = 15000
	MinHTTPTimeoutMS     = 1000
	MaxHTTPTimeoutMS     = 30000
)

var (
	customToolNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{1,47}$`)
	mcpSlugPattern        = regexp.MustCompile(`^[a-z][a-z0-9_]{1,23}$`)
	headerNamePattern     = regexp.MustCompile("^[A-Za-z0-9!#$%&'*+.^_`|~-]{1,64}$")
)

// restrictedHeaders cannot be configured on connected tools; they are managed
// by the HTTP client or the MCP protocol itself.
var restrictedHeaders = map[string]bool{
	"Host": true, "Content-Length": true, "Transfer-Encoding": true, "Connection": true,
	"Upgrade": true, "Keep-Alive": true, "Proxy-Authorization": true, "Proxy-Connection": true,
	"Te": true, "Trailer": true, "Accept-Encoding": true,
}

var mcpManagedHeaders = map[string]bool{
	"Content-Type": true, "Accept": true, "Mcp-Session-Id": true, "Mcp-Protocol-Version": true,
}

// ValidateToolName checks a custom (HTTP) tool name: lowercase snake case,
// not a built-in tool and not inside the reserved mcp_ prefix.
func ValidateToolName(name string) error {
	name = strings.TrimSpace(name)
	if !customToolNamePattern.MatchString(name) || len(name) > MaxCustomToolNameLen {
		return errors.New("tool name must start with a lowercase letter and use 2-48 lowercase letters, digits or underscores")
	}
	if strings.HasPrefix(name, MCPPrefix) {
		return errors.New("tool names starting with mcp_ are reserved for MCP servers")
	}
	for _, builtin := range tools.RegisteredNames() {
		if builtin == name {
			return fmt.Errorf("%q is a built-in tool; choose another name", name)
		}
	}
	return nil
}

// ValidateMethod normalizes an HTTP method for a custom tool.
func ValidateMethod(raw string) (string, error) {
	method := strings.ToUpper(strings.TrimSpace(raw))
	if method == "" {
		method = http.MethodPost
	}
	if method != http.MethodGet && method != http.MethodPost {
		return "", errors.New("method must be GET or POST")
	}
	return method, nil
}

// ValidateURL accepts http(s) URLs without embedded credentials. Connected
// tools may intentionally target loopback or private network services, so
// private address ranges are not blocked (the operator supplies the URL).
func ValidateURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("url is required")
	}
	if len(trimmed) > MaxURLLen {
		return "", fmt.Errorf("url must be %d characters or fewer", MaxURLLen)
	}
	for _, r := range trimmed {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return "", errors.New("url must not contain whitespace or control characters")
		}
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", errors.New("url is not valid")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", errors.New("url must use http or https")
	}
	if parsed.User != nil {
		return "", errors.New("url must not contain embedded credentials; use headers for secrets")
	}
	if strings.TrimSpace(parsed.Hostname()) == "" {
		return "", errors.New("url is missing a host")
	}
	return trimmed, nil
}

// NormalizeHeaders validates outbound header names and values. Names are
// canonicalized (for example Authorization, X-Api-Key) and sorted when
// returned as a name list.
func NormalizeHeaders(in map[string]string) (map[string]string, []string, error) {
	out := map[string]string{}
	if len(in) == 0 {
		return out, []string{}, nil
	}
	if len(in) > MaxHeaders {
		return nil, nil, fmt.Errorf("at most %d headers are allowed", MaxHeaders)
	}
	total := 0
	seen := map[string]string{}
	for rawName, rawValue := range in {
		name := strings.TrimSpace(rawName)
		if !headerNamePattern.MatchString(name) {
			return nil, nil, fmt.Errorf("invalid header name %q", rawName)
		}
		canonical := http.CanonicalHeaderKey(name)
		if restrictedHeaders[canonical] {
			return nil, nil, fmt.Errorf("header %s is managed by the runtime and cannot be set", canonical)
		}
		if prev, dup := seen[strings.ToLower(canonical)]; dup {
			return nil, nil, fmt.Errorf("duplicate header %q (conflicts with %q)", name, prev)
		}
		value := strings.TrimSpace(rawValue)
		if value == "" {
			return nil, nil, fmt.Errorf("header %s has an empty value", canonical)
		}
		if len(value) > MaxHeaderValueLen {
			return nil, nil, fmt.Errorf("header %s value is too long (max %d characters)", canonical, MaxHeaderValueLen)
		}
		for _, r := range value {
			if r == '\r' || r == '\n' || r == 0 || (r < 0x20 && r != '\t') {
				return nil, nil, fmt.Errorf("header %s value contains invalid control characters", canonical)
			}
		}
		total += len(canonical) + len(value)
		if total > MaxHeadersBytes {
			return nil, nil, errors.New("headers are too large")
		}
		seen[strings.ToLower(canonical)] = canonical
		out[canonical] = value
	}
	names := make([]string, 0, len(out))
	for name := range out {
		names = append(names, name)
	}
	sort.Strings(names)
	return out, names, nil
}

// ValidateTimeoutMS bounds a custom tool timeout.
func ValidateTimeoutMS(ms int) (int, error) {
	if ms == 0 {
		return DefaultHTTPTimeoutMS, nil
	}
	if ms < MinHTTPTimeoutMS || ms > MaxHTTPTimeoutMS {
		return 0, fmt.Errorf("timeout_ms must be between %d and %d", MinHTTPTimeoutMS, MaxHTTPTimeoutMS)
	}
	return ms, nil
}

// NormalizeParameters validates a JSON Schema object for tool parameters and
// returns its compact JSON form. Empty input yields an empty object schema.
func NormalizeParameters(raw json.RawMessage) (json.RawMessage, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return json.RawMessage(`{"type":"object","properties":{}}`), nil
	}
	if len(trimmed) > MaxParametersBytes {
		return nil, fmt.Errorf("parameters schema is too large (max %d bytes)", MaxParametersBytes)
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(trimmed), &obj); err != nil || obj == nil {
		return nil, errors.New("parameters must be a JSON Schema object")
	}
	if t, ok := obj["type"]; ok {
		if s, isStr := t.(string); !isStr || s != "object" {
			return nil, errors.New(`parameters.type must be "object"`)
		}
	}
	if props, ok := obj["properties"]; ok {
		if _, isMap := props.(map[string]any); !isMap {
			return nil, errors.New("parameters.properties must be an object")
		}
	}
	if required, ok := obj["required"]; ok {
		list, isList := required.([]any)
		if !isList {
			return nil, errors.New("parameters.required must be an array of property names")
		}
		for _, item := range list {
			if _, isStr := item.(string); !isStr {
				return nil, errors.New("parameters.required must contain only strings")
			}
		}
	}
	out, err := json.Marshal(obj)
	if err != nil {
		return nil, errors.New("parameters is not valid JSON")
	}
	return json.RawMessage(out), nil
}

// SchemaMap converts stored schema JSON into the map form used by the tool
// registry. Invalid or missing schemas fall back to an empty object schema.
func SchemaMap(raw json.RawMessage) map[string]any {
	out := map[string]any{"type": "object", "properties": map[string]any{}}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return out
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil || parsed == nil {
		return out
	}
	if _, ok := parsed["type"]; !ok {
		parsed["type"] = "object"
	}
	return parsed
}

// Slugify derives a stable MCP server slug from a display name. The result is
// lowercase snake case and is used to prefix imported tool names.
func Slugify(name string) string {
	lower := strings.ToLower(strings.TrimSpace(name))
	var b strings.Builder
	lastUnderscore := true
	for _, r := range lower {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastUnderscore = false
		} else if !lastUnderscore {
			b.WriteRune('_')
			lastUnderscore = true
		}
	}
	slug := strings.Trim(b.String(), "_")
	if slug == "" {
		slug = "server"
	}
	if slug[0] < 'a' || slug[0] > 'z' {
		slug = "s_" + slug
	}
	if len(slug) > MaxSlugLen {
		slug = strings.TrimRight(slug[:MaxSlugLen], "_")
	}
	if len(slug) < 2 {
		slug += "s"
	}
	return slug
}

// ValidateSlug validates an MCP server slug.
func ValidateSlug(raw string) error {
	slug := strings.TrimSpace(raw)
	if !mcpSlugPattern.MatchString(slug) || len(slug) > MaxSlugLen {
		return errors.New("server slug must start with a lowercase letter and use 2-20 lowercase letters, digits or underscores")
	}
	return nil
}

func sanitizeToolSegment(raw string) string {
	raw = strings.ToLower(strings.TrimSpace(raw))
	var b strings.Builder
	lastUnderscore := false
	for _, r := range raw {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastUnderscore = false
		} else if !lastUnderscore {
			b.WriteRune('_')
			lastUnderscore = true
		}
	}
	seg := strings.Trim(b.String(), "_")
	if seg == "" {
		seg = "tool"
	}
	if seg[0] >= '0' && seg[0] <= '9' {
		seg = "t_" + seg
	}
	return seg
}

// ExposedMCPToolName builds the runtime tool name for one MCP tool:
// mcp_<slug>_<sanitized tool name>, bounded to 60 characters.
func ExposedMCPToolName(slug, rawTool string, attempt int) string {
	prefix := MCPPrefix + slug + "_"
	seg := sanitizeToolSegment(rawTool)
	if attempt > 0 {
		seg = fmt.Sprintf("%s_%d", seg, attempt+1)
	}
	maxSeg := MaxExposedNameLen - len(prefix)
	if maxSeg < 1 {
		maxSeg = 1
	}
	if len(seg) > maxSeg {
		seg = strings.TrimRight(seg[:maxSeg], "_")
		if seg == "" {
			seg = "tool"
		}
	}
	return prefix + seg
}

// AssignExposedNames fills ExposedName for every discovered MCP tool, keeping
// collisions (for example "get-item" and "get_item") unique.
func AssignExposedNames(slug string, discovered []store.MCPTool) []store.MCPTool {
	out := make([]store.MCPTool, len(discovered))
	used := map[string]bool{}
	for i, tool := range discovered {
		attempt := 0
		name := ExposedMCPToolName(slug, tool.Name, attempt)
		for used[name] {
			attempt++
			name = ExposedMCPToolName(slug, tool.Name, attempt)
		}
		used[name] = true
		tool.ExposedName = name
		out[i] = tool
	}
	return out
}
