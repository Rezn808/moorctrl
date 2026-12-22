package toolconn

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"time"

	"github.com/moorctl/moorctl/internal/agent/tools"
	"github.com/moorctl/moorctl/internal/secret"
	"github.com/moorctl/moorctl/internal/store"
)

// ErrHeaderEncryptionUnavailable is returned when header secrets are supplied
// while no encryption key (MOORCTL_SECRET_KEY) is configured.
var ErrHeaderEncryptionUnavailable = errors.New("tool header encryption is not configured; set MOORCTL_SECRET_KEY")

// Service resolves organization-connected runtime tools (custom HTTP tools
// and MCP server tools) and executes direct test calls for the API.
type Service struct {
	st      *store.Store
	secrets *secret.Box
}

// New builds a connected-tools service.
func New(st *store.Store, secrets *secret.Box) *Service {
	return &Service{st: st, secrets: secrets}
}

// SealHeaders validates and encrypts an outbound header map for storage. It
// returns the ciphertext plus the sorted header names (safe to expose).
func (s *Service) SealHeaders(headers map[string]string) (string, []string, error) {
	normalized, names, err := NormalizeHeaders(headers)
	if err != nil {
		return "", nil, err
	}
	if len(normalized) == 0 {
		return "", []string{}, nil
	}
	if s.secrets == nil {
		return "", nil, ErrHeaderEncryptionUnavailable
	}
	raw, err := json.Marshal(normalized)
	if err != nil {
		return "", nil, errors.New("headers could not be encoded")
	}
	sealed, err := s.secrets.Seal(string(raw))
	if err != nil {
		return "", nil, ErrHeaderEncryptionUnavailable
	}
	return sealed, names, nil
}

// OpenHeaders decrypts stored outbound headers.
func (s *Service) OpenHeaders(ciphertext string) (map[string]string, error) {
	if ciphertext == "" {
		return map[string]string{}, nil
	}
	if s.secrets == nil {
		return nil, errors.New("stored tool headers cannot be decrypted: no encryption key is configured")
	}
	plain, err := s.secrets.Open(ciphertext)
	if err != nil {
		return nil, errors.New("stored tool headers could not be decrypted; re-save the tool")
	}
	out := map[string]string{}
	if err := json.Unmarshal([]byte(plain), &out); err != nil {
		return nil, errors.New("stored tool headers are invalid; re-save the tool")
	}
	return out, nil
}

// DiscoverMCP connects to an MCP server and lists its tools.
func (s *Service) DiscoverMCP(ctx context.Context, target string, headers map[string]string) (*MCPDiscovery, error) {
	return DiscoverMCP(ctx, target, headers, mcpDiscoveryTimeout)
}

// CallMCPTool invokes one tool on an MCP server.
func (s *Service) CallMCPTool(ctx context.Context, target string, headers map[string]string, toolName string, args map[string]any, timeout time.Duration) (string, error) {
	return CallMCPTool(ctx, target, headers, toolName, args, timeout)
}

// Tools builds the runtime tool definitions for the current organization:
// active custom HTTP tools plus enabled tools from non-disabled MCP servers.
// Each handler decrypts stored headers only when the tool is invoked.
func (s *Service) Tools(ctx context.Context) ([]tools.Tool, error) {
	out := []tools.Tool{}
	seen := map[string]bool{}

	customTools, err := s.st.ListCustomTools(ctx)
	if err != nil {
		return nil, err
	}
	for _, ct := range customTools {
		if ct.Status != "active" || len(ct.RequiredPermissions) == 0 {
			continue
		}
		if err := ValidateToolName(ct.Name); err != nil {
			continue
		}
		if seen[ct.Name] {
			continue
		}
		seen[ct.Name] = true
		ctCopy := ct
		out = append(out, tools.Tool{
			Name:                ctCopy.Name,
			Description:         ctCopy.Description,
			Parameters:          SchemaMap(ctCopy.Parameters),
			RequiredPermissions: append([]string{}, ctCopy.RequiredPermissions...),
			Stage:               "execution",
			Source:              "http",
			Handler: func(tc *tools.ToolContext, args map[string]any) (string, error) {
				return s.runCustomTool(toolContext(tc), ctCopy, args)
			},
		})
	}

	servers, err := s.st.ListMCPServers(ctx)
	if err != nil {
		return nil, err
	}
	for _, srv := range servers {
		if srv.Status == "disabled" || len(srv.RequiredPermissions) == 0 {
			continue
		}
		srvCopy := srv
		for _, mt := range srv.Tools {
			if !mt.Enabled || mt.ExposedName == "" || seen[mt.ExposedName] {
				continue
			}
			seen[mt.ExposedName] = true
			toolName := mt.Name
			out = append(out, tools.Tool{
				Name:                mt.ExposedName,
				Description:         mt.Description,
				Parameters:          SchemaMap(mt.InputSchema),
				RequiredPermissions: append([]string{}, srvCopy.RequiredPermissions...),
				Stage:               "execution",
				Source:              "mcp",
				Handler: func(tc *tools.ToolContext, args map[string]any) (string, error) {
					return s.runMCPTool(toolContext(tc), srvCopy, toolName, args)
				},
			})
		}
	}

	sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Summaries returns connected tool summaries for the runtime identity payload.
func (s *Service) Summaries(ctx context.Context) ([]tools.Summary, error) {
	list, err := s.Tools(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]tools.Summary, 0, len(list))
	for _, tool := range list {
		out = append(out, tools.Summary{
			Name:                tool.Name,
			Description:         tool.Description,
			RequiredPermissions: append([]string{}, tool.RequiredPermissions...),
			Source:              tool.Source,
		})
	}
	return out, nil
}

// ToolNames returns the names of the organization's connected runtime tools.
func (s *Service) ToolNames(ctx context.Context) ([]string, error) {
	list, err := s.Tools(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(list))
	for _, tool := range list {
		out = append(out, tool.Name)
	}
	return out, nil
}

// TestCustomTool executes a stored custom HTTP tool with the supplied args.
func (s *Service) TestCustomTool(ctx context.Context, ct store.CustomTool, args map[string]any) (string, error) {
	return s.runCustomTool(ctx, ct, args)
}

func (s *Service) runCustomTool(ctx context.Context, ct store.CustomTool, args map[string]any) (string, error) {
	headers, err := s.OpenHeaders(ct.HeadersCiphertext)
	if err != nil {
		return "", err
	}
	timeout := time.Duration(ct.TimeoutMS) * time.Millisecond
	if timeout <= 0 {
		timeout = DefaultHTTPTimeoutMS * time.Millisecond
	}
	return CallHTTPTool(ctx, HTTPToolConfig{Method: ct.Method, URL: ct.URL, Headers: headers, Timeout: timeout}, args)
}

func (s *Service) runMCPTool(ctx context.Context, srv store.MCPServer, toolName string, args map[string]any) (string, error) {
	headers, err := s.OpenHeaders(srv.HeadersCiphertext)
	if err != nil {
		return "", err
	}
	return CallMCPTool(ctx, srv.URL, headers, toolName, args, mcpCallTimeout)
}

func toolContext(tc *tools.ToolContext) context.Context {
	if tc != nil && tc.Ctx != nil {
		return tc.Ctx
	}
	return context.Background()
}

// BuildMCPTools converts a discovery into stored tool definitions with
// exposed names. enabled controls per-tool enablement; existing controls the
// previous snapshot (tools not present there default to enabled when
// defaultNew is true). Pass existing=nil on first connect.
func BuildMCPTools(slug string, discovered []MCPRemoteTool, enabled map[string]bool, existing []store.MCPTool, defaultNew bool) []store.MCPTool {
	previous := map[string]bool{}
	for _, tool := range existing {
		previous[tool.Name] = tool.Enabled
	}
	out := make([]store.MCPTool, 0, len(discovered))
	seen := map[string]bool{}
	for _, raw := range discovered {
		clean, ok := NormalizeMCPTool(raw)
		if !ok || seen[clean.Name] || len(out) >= MaxMCPTools {
			continue
		}
		seen[clean.Name] = true
		on := defaultNew
		if prev, existed := previous[clean.Name]; existed {
			on = prev
		}
		if enabled != nil {
			if explicit, given := enabled[clean.Name]; given {
				on = explicit
			}
		}
		out = append(out, store.MCPTool{
			Name: clean.Name, Description: clean.Description, InputSchema: clean.InputSchema, Enabled: on,
		})
	}
	return AssignExposedNames(slug, out)
}
