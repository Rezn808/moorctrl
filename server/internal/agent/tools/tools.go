// Package tools contains the tool registry and the safe built-in tools exposed
// to the moorCtlr agent runtime. Every tool declares the AI permissions it
// requires; the runtime only offers a tool when the agent's effective
// permissions include all of them.
package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Def is an OpenAI-compatible function tool definition.
type Def struct {
	Type     string  `json:"type"`
	Function FuncDef `json:"function"`
}

// FuncDef describes one function tool.
type FuncDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

// Summary describes a registered tool for the runtime identity payload.
type Summary struct {
	Name                string   `json:"name"`
	Description         string   `json:"description"`
	RequiredPermissions []string `json:"required_permissions"`
	// Source is "builtin" for the default registry and "http" or "mcp" for
	// organization-connected tools.
	Source string `json:"source,omitempty"`
}

// MemoryFact is one durable fact stored for an agent.
type MemoryFact struct {
	Key       string    `json:"key"`
	Content   string    `json:"content"`
	UpdatedAt time.Time `json:"updated_at"`
}

// MemoryStore is the persistence surface the memory tools depend on. It is
// implemented by the store package.
type MemoryStore interface {
	ListFacts(ctx context.Context, agentID uuid.UUID, limit int) ([]MemoryFact, error)
	SearchFacts(ctx context.Context, agentID uuid.UUID, query string, limit int) ([]MemoryFact, error)
	UpsertFact(ctx context.Context, agentID uuid.UUID, key, content string) error
}

// ToolContext carries the per-call state passed to tool handlers.
type ToolContext struct {
	Ctx     context.Context
	AgentID uuid.UUID
	RunID   string
	Memory  MemoryStore
	// Messaging enables send_message; the remaining fields carry the run's
	// effective agent policy so the messaging service can enforce guardrails.
	Messaging        Messaging
	AgentName        string
	Autonomy         string
	RequireApproval  bool
	AllowedChannels  []string
	MaxActionsPerDay int
}

func (tc *ToolContext) context() context.Context {
	if tc != nil && tc.Ctx != nil {
		return tc.Ctx
	}
	return context.Background()
}

// Handler executes a tool with decoded JSON arguments.
type Handler func(tc *ToolContext, args map[string]any) (string, error)

// Tool is one registered runtime tool.
type Tool struct {
	Name                string
	Description         string
	Parameters          map[string]any
	RequiredPermissions []string
	// Stage is the trace span stage recorded when the tool runs. It maps to
	// the canonical workflow stages through the control-plane catalog.
	Stage string
	// Source labels where the tool came from: empty/builtin for the default
	// registry, or http / mcp for organization-connected tools.
	Source  string
	Handler Handler
}

// Def converts a tool to its model-facing definition.
func (t Tool) Def() Def {
	params := t.Parameters
	if params == nil {
		params = map[string]any{"type": "object", "properties": map[string]any{}}
	}
	return Def{
		Type: "function",
		Function: FuncDef{
			Name:        t.Name,
			Description: t.Description,
			Parameters:  params,
		},
	}
}

// Registry holds the tools available to the runtime.
type Registry struct {
	byName map[string]*Tool
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry {
	return &Registry{byName: map[string]*Tool{}}
}

// Register adds a tool. It panics on duplicate or invalid registrations since
// these are programmer errors in the built-in catalog.
func (r *Registry) Register(t Tool) {
	if t.Name == "" || t.Handler == nil {
		panic("tools: tool name and handler are required")
	}
	if _, exists := r.byName[t.Name]; exists {
		panic("tools: duplicate tool " + t.Name)
	}
	if t.Stage == "" {
		t.Stage = "tool"
	}
	copyTool := t
	r.byName[t.Name] = &copyTool
}

func (r *Registry) sorted() []*Tool {
	out := make([]*Tool, 0, len(r.byName))
	for _, t := range r.byName {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Names returns registered tool names in sorted order.
func (r *Registry) Names() []string {
	tools := r.sorted()
	out := make([]string, 0, len(tools))
	for _, t := range tools {
		out = append(out, t.Name)
	}
	return out
}

// Summaries returns registered tool metadata in sorted order.
func (r *Registry) Summaries() []Summary {
	tools := r.sorted()
	out := make([]Summary, 0, len(tools))
	for _, t := range tools {
		perms := append([]string{}, t.RequiredPermissions...)
		source := t.Source
		if source == "" {
			source = "builtin"
		}
		out = append(out, Summary{Name: t.Name, Description: t.Description, RequiredPermissions: perms, Source: source})
	}
	return out
}

// Definitions returns the model-facing tool definitions the permission
// predicate allows. A tool with required permissions is included only when
// every required permission is allowed.
func (r *Registry) Definitions(allowed func(permission string) bool) []Def {
	out := []Def{}
	for _, t := range r.sorted() {
		if !toolAllowed(t, allowed) {
			continue
		}
		out = append(out, t.Def())
	}
	return out
}

// Has reports whether a tool with this name is registered.
func (r *Registry) Has(name string) bool {
	_, ok := r.byName[name]
	return ok
}

// Stage returns the trace stage for a tool, defaulting to "tool".
func (r *Registry) Stage(name string) string {
	if t, ok := r.byName[name]; ok {
		return t.Stage
	}
	return "tool"
}

// RequiredPermissions returns the permissions required by a tool.
func (r *Registry) RequiredPermissions(name string) []string {
	if t, ok := r.byName[name]; ok {
		return append([]string{}, t.RequiredPermissions...)
	}
	return nil
}

// Execute runs a tool by name with raw JSON arguments. The boolean reports
// whether the tool exists. Handler panics are recovered and returned as an
// error string so one bad tool call cannot crash a run.
func (r *Registry) Execute(tc *ToolContext, name, rawArgs string) (result string, found bool) {
	t, ok := r.byName[name]
	if !ok {
		return fmt.Sprintf("Unknown tool: %s", name), false
	}
	found = true
	args := map[string]any{}
	if strings.TrimSpace(rawArgs) != "" {
		if err := json.Unmarshal([]byte(rawArgs), &args); err != nil || args == nil {
			return "Error: invalid tool arguments; expected a JSON object.", true
		}
	}
	defer func() {
		if rec := recover(); rec != nil {
			result = fmt.Sprintf("Error: tool %s failed safely.", name)
		}
	}()
	out, err := t.Handler(tc, args)
	if err != nil {
		return "Error: " + err.Error(), true
	}
	return out, true
}

func toolAllowed(t *Tool, allowed func(permission string) bool) bool {
	if len(t.RequiredPermissions) == 0 {
		return true
	}
	if allowed == nil {
		return false
	}
	for _, perm := range t.RequiredPermissions {
		if !allowed(perm) {
			return false
		}
	}
	return true
}

// argString extracts a trimmed string argument.
func argString(args map[string]any, key string) string {
	v, ok := args[key]
	if !ok || v == nil {
		return ""
	}
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case float64:
		return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%f", x), "0"), ".")
	default:
		return strings.TrimSpace(fmt.Sprint(x))
	}
}
