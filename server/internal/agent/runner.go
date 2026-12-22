// Package agent is the compact moorCtlr agent runtime: a permission-aware
// multi-provider tool-calling loop with conversation turns, durable facts
// and durable execution traces.
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/moorctl/moorctl/internal/agent/tools"
	"github.com/moorctl/moorctl/internal/controlplane"
	"github.com/moorctl/moorctl/internal/secret"
	"github.com/moorctl/moorctl/internal/store"
)

// Runtime sentinel errors mapped to HTTP responses by the API layer.
var (
	ErrNotConfigured   = errors.New("no model provider is configured; add a provider connection in the console or set MOORCTL_LLM_API_KEY")
	ErrUpstream        = errors.New("model provider request failed")
	ErrNoFinalResponse = errors.New("agent reached the maximum number of reasoning steps without a final answer")
)

var (
	sessionIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,79}$`)
	modelIDPattern   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,119}$`)
)

// ValidationError is returned for caller-fixable run request problems.
type ValidationError struct{ Message string }

func (e *ValidationError) Error() string { return e.Message }

func invalidf(format string, args ...any) error {
	return &ValidationError{Message: fmt.Sprintf(format, args...)}
}

// AuthorizationError is returned when the control plane denies a run.
type AuthorizationError struct {
	Reasons  []string
	Decision controlplane.AuthorizationDecision
}

func (e *AuthorizationError) Error() string {
	if len(e.Reasons) == 0 {
		return "agent is not authorized to run"
	}
	return "agent is not authorized to run: " + strings.Join(e.Reasons, "; ")
}

// ProviderEnv is the environment-configured fallback provider. It is used only
// when no provider connections are stored in the database.
type ProviderEnv struct {
	Kind    string
	BaseURL string
	APIKey  string
	Model   string
	Timeout time.Duration
}

// RunRequest describes one agent invocation.
type RunRequest struct {
	AgentID       uuid.UUID
	TeamID        *uuid.UUID
	ConnectionID  *uuid.UUID
	Model         string
	Prompt        string
	SessionID     string
	ActorID       uuid.UUID
	ActorEmail    string
	MaxIterations int
}

// RunToolCall is a compact record of one tool call for the run response.
type RunToolCall struct {
	Name          string `json:"name"`
	Arguments     string `json:"arguments"`
	ResultPreview string `json:"result_preview"`
	OK            bool   `json:"ok"`
	DurationMS    int64  `json:"duration_ms"`
}

// RunResult is returned to the caller after a completed run.
type RunResult struct {
	TraceID              string        `json:"trace_id"`
	Status               string        `json:"status"`
	AgentID              string        `json:"agent_id"`
	AgentKey             string        `json:"agent_key"`
	AgentName            string        `json:"agent_name"`
	TeamID               string        `json:"team_id,omitempty"`
	TeamName             string        `json:"team_name,omitempty"`
	ConnectionID         string        `json:"connection_id,omitempty"`
	ConnectionName       string        `json:"connection_name,omitempty"`
	SessionID            string        `json:"session_id"`
	Response             string        `json:"response"`
	Model                string        `json:"model"`
	Provider             string        `json:"provider"`
	Autonomy             string        `json:"autonomy"`
	ApprovalRequired     bool          `json:"approval_required"`
	EffectivePermissions []string      `json:"effective_permissions"`
	EffectiveSkills      []string      `json:"effective_skills"`
	Iterations           int           `json:"iterations"`
	ToolCalls            []RunToolCall `json:"tool_calls"`
	TokensIn             int           `json:"tokens_in"`
	TokensOut            int           `json:"tokens_out"`
	CostUSD              float64       `json:"cost_usd"`
	DurationMS           int64         `json:"duration_ms"`
}

// DynamicToolSource supplies organization-scoped runtime tools (for example
// connected HTTP tools and MCP server tools) for each run. Connected tools are
// loaded under the run's organization context and filtered by the agent's
// effective permissions exactly like built-in tools.
type DynamicToolSource interface {
	Tools(ctx context.Context) ([]tools.Tool, error)
}

// Runner executes agents through the resolved model provider connection.
type Runner struct {
	st            *store.Store
	rec           *store.Recorder
	registry      *tools.Registry
	env           ProviderEnv
	secrets       *secret.Box
	maxIterations int
	messaging     tools.Messaging
	dynamic       DynamicToolSource
}

// WithMessaging enables the send_message tool on the runner.
func (r *Runner) WithMessaging(m tools.Messaging) *Runner {
	r.messaging = m
	return r
}

// WithDynamicTools enables organization-connected HTTP and MCP tools. The
// source is queried per run; a lookup failure only withholds connected tools
// (built-in tools remain available).
func (r *Runner) WithDynamicTools(src DynamicToolSource) *Runner {
	r.dynamic = src
	return r
}

// NewRunner builds a runtime runner.
func NewRunner(st *store.Store, rec *store.Recorder, registry *tools.Registry, env ProviderEnv, secrets *secret.Box, maxIterations int) *Runner {
	if maxIterations <= 0 || maxIterations > 20 {
		maxIterations = 6
	}
	if env.Timeout <= 0 {
		env.Timeout = 60 * time.Second
	}
	env.Kind = NormalizeKind(env.Kind)
	env.BaseURL = strings.TrimRight(strings.TrimSpace(env.BaseURL), "/")
	env.APIKey = strings.TrimSpace(env.APIKey)
	return &Runner{
		st: st, rec: rec, registry: registry, env: env, secrets: secrets, maxIterations: maxIterations,
	}
}

type resolvedProvider struct {
	kind           string
	baseURL        string
	apiKey         string
	model          string
	connectionID   string
	connectionName string
	fromEnv        bool
}

// resolveProvider picks the provider connection for one run:
//  1. an explicit connection_id from the run request;
//  2. otherwise the default provider connection (or the first/only one);
//  3. otherwise the environment fallback (MOORCTL_LLM_* variables).
//
// The model is chosen in this order: run request override, agent model
// override, the connection's default model, the environment default model.
func (r *Runner) resolveProvider(ctx context.Context, connectionID *uuid.UUID, reqModel, agentModel string) (*resolvedProvider, error) {
	var conn *store.ProviderConnection
	if connectionID != nil && *connectionID != uuid.Nil {
		loaded, err := r.st.GetProviderConnection(ctx, *connectionID)
		if errors.Is(err, store.ErrNotFound) {
			return nil, invalidf("provider connection not found")
		}
		if err != nil {
			return nil, err
		}
		conn = loaded
	} else {
		connections, err := r.st.ListProviderConnections(ctx)
		if err != nil {
			return nil, err
		}
		if len(connections) > 0 {
			picked := connections[0]
			for _, candidate := range connections {
				if candidate.IsDefault {
					picked = candidate
					break
				}
			}
			conn = &picked
		}
	}

	rp := resolvedProvider{kind: KindOpenAICompatible}
	if conn != nil {
		rp.kind = NormalizeKind(conn.Kind)
		rp.baseURL = conn.BaseURL
		rp.connectionID = conn.ID
		rp.connectionName = conn.Name
		if conn.APIKeyCiphertext != "" {
			if r.secrets == nil {
				return nil, fmt.Errorf("%w: provider connection %q has a saved API key but no encryption key is configured", ErrNotConfigured, conn.Name)
			}
			plain, err := r.secrets.Open(conn.APIKeyCiphertext)
			if err != nil {
				return nil, fmt.Errorf("%w: the saved API key for provider connection %q could not be decrypted; re-save it in Model providers", ErrNotConfigured, conn.Name)
			}
			rp.apiKey = plain
		}
	} else {
		rp.kind = NormalizeKind(r.env.Kind)
		rp.baseURL = r.env.BaseURL
		rp.apiKey = r.env.APIKey
		rp.connectionName = "Environment"
		rp.fromEnv = true
	}

	model := strings.TrimSpace(reqModel)
	if model == "" {
		model = strings.TrimSpace(agentModel)
	}
	if model == "" {
		if conn != nil {
			model = strings.TrimSpace(conn.DefaultModel)
		} else {
			model = strings.TrimSpace(r.env.Model)
		}
	}
	if model == "" {
		return nil, invalidf("no model specified: choose a model in the run request or set a default model on the provider connection")
	}
	if !modelIDPattern.MatchString(model) {
		return nil, invalidf("model must be 1-120 characters of letters, digits, dot, dash, colon, slash or underscore")
	}
	rp.model = model

	if rp.baseURL == "" {
		return nil, fmt.Errorf("%w: provider connection %q has no base URL", ErrNotConfigured, rp.connectionName)
	}
	if rp.kind == KindAnthropic {
		if rp.apiKey == "" {
			return nil, fmt.Errorf("%w: API key missing for provider connection %q (Anthropic)", ErrNotConfigured, rp.connectionName)
		}
	} else if strings.Contains(strings.ToLower(rp.baseURL), "api.openai.com") && rp.apiKey == "" {
		if rp.fromEnv {
			return nil, ErrNotConfigured
		}
		return nil, fmt.Errorf("%w: API key missing for provider connection %q; add it in Model providers", ErrNotConfigured, rp.connectionName)
	}
	return &rp, nil
}

// Run authorizes and executes one agent invocation. Authorization is resolved
// from the current control-plane state on every run; tools are filtered by the
// agent's effective permissions (team ceiling applied when a team is given).
func (r *Runner) Run(ctx context.Context, req RunRequest) (*RunResult, error) {
	prompt := strings.TrimSpace(req.Prompt)
	if prompt == "" {
		return nil, invalidf("prompt is required")
	}
	if len(prompt) > 8000 {
		return nil, invalidf("prompt is too long (max 8000 characters)")
	}
	sessionID := strings.TrimSpace(req.SessionID)
	if sessionID == "" {
		sessionID = "console"
	}
	if !sessionIDPattern.MatchString(sessionID) {
		return nil, invalidf("session_id must be 1-80 characters of letters, digits, dot, dash, underscore or colon")
	}
	maxIter := r.maxIterations
	if req.MaxIterations > 0 {
		if req.MaxIterations > 12 {
			return nil, invalidf("max_iterations must be between 1 and 12")
		}
		maxIter = req.MaxIterations
	}

	state, err := store.LoadCPState(ctx, r.st.DB)
	if err != nil {
		return nil, fmt.Errorf("load control plane: %w", err)
	}
	agentRecord, ok := state.AgentByID[req.AgentID.String()]
	if !ok {
		decision := controlplane.AuthorizationDecision{
			Allowed: false, Decision: "deny", Reasons: []string{"Agent not found"},
			Checks:        []controlplane.AuthCheck{{Name: "target", Passed: false, Detail: "Agent not found"}},
			PolicyVersion: controlplane.PolicyVersion, Note: authorizationNote,
		}
		return nil, &AuthorizationError{Reasons: decision.Reasons, Decision: decision}
	}

	teamIDStr := ""
	var teamUUID uuid.UUID
	if req.TeamID != nil && *req.TeamID != uuid.Nil {
		teamIDStr = req.TeamID.String()
		teamUUID = *req.TeamID
	}
	decision := controlplane.Authorize(controlplane.AuthorizeInput{
		AgentID: agentRecord.ID, TeamID: teamIDStr,
		Agents: state.ControlAgents, Teams: state.ControlTeams, Skills: state.ControlSkills,
		PolicyVersion: controlplane.PolicyVersion,
	})
	if decision.Allowed && len(decision.EffectiveSkills) == 0 {
		decision.Allowed = false
		decision.Decision = "deny"
		detail := "Agent has no satisfied skill and cannot run"
		decision.Reasons = append(decision.Reasons, detail)
		decision.Checks = append(decision.Checks, controlplane.AuthCheck{Name: "run_readiness", Passed: false, Detail: detail})
	}
	if !decision.Allowed {
		return nil, &AuthorizationError{Reasons: decision.Reasons, Decision: decision}
	}

	rp, err := r.resolveProvider(ctx, req.ConnectionID, req.Model, agentRecord.Model)
	if err != nil {
		return nil, err
	}
	model := rp.model
	providerKind := NormalizeKind(rp.kind)
	client := NewLLMClient(providerKind, rp.baseURL, rp.apiKey, r.env.Timeout)

	// Effective permissions and tool availability.
	permSet := map[string]bool{}
	for _, perm := range decision.EffectivePermissions {
		permSet[perm] = true
	}
	allowedPerm := func(perm string) bool { return permSet[perm] }
	toolDefs := r.registry.Definitions(allowedPerm)
	var dynReg *tools.Registry
	if r.dynamic != nil {
		dynTools, derr := r.dynamic.Tools(ctx)
		if derr != nil {
			log.Printf("[agent] load connected tools failed: %v", derr)
		} else if len(dynTools) > 0 {
			dynReg = tools.NewRegistry()
			for _, t := range dynTools {
				if t.Name == "" || t.Handler == nil || r.registry.Has(t.Name) || dynReg.Has(t.Name) {
					continue
				}
				dynReg.Register(t)
			}
			toolDefs = append(toolDefs, dynReg.Definitions(allowedPerm)...)
		}
	}
	sort.SliceStable(toolDefs, func(i, j int) bool { return toolDefs[i].Function.Name < toolDefs[j].Function.Name })
	allowedTools := map[string]bool{}
	toolSummaries := make([]tools.Def, 0, len(toolDefs))
	for _, def := range toolDefs {
		allowedTools[def.Function.Name] = true
		toolSummaries = append(toolSummaries, def)
	}

	// Effective skills rendered into the prompt.
	skills := make([]PromptSkill, 0, len(decision.EffectiveSkills))
	for _, key := range decision.EffectiveSkills {
		if sk, ok := state.SkillByKey[key]; ok {
			skills = append(skills, PromptSkill{Name: sk.Name, Stage: sk.Stage, Description: sk.Description})
		}
	}

	// Conversation history and relevant facts.
	history, err := r.st.RecentTurns(ctx, req.AgentID, sessionID, 12)
	if err != nil {
		log.Printf("[agent] load conversation turns failed: %v", err)
	}
	facts, err := r.st.SearchFacts(ctx, req.AgentID, prompt, 6)
	if err != nil {
		log.Printf("[agent] load facts failed: %v", err)
	}

	guardrails := controlplane.DefaultGuardrails()
	if decision.Guardrails != nil {
		guardrails = *decision.Guardrails
	}
	systemPrompt := BuildSystemPrompt(PromptInput{
		AgentKey: agentRecord.Key, Name: agentRecord.Name, Role: agentRecord.Role,
		Description: agentRecord.Description, Instructions: agentRecord.Instructions,
		Autonomy: agentRecord.Autonomy, Skills: skills, Guardrails: guardrails,
		Tools: toolSummaries, Facts: facts,
	})

	messages := []map[string]any{{"role": "system", "content": systemPrompt}}
	for _, turn := range history {
		if turn.Role != "user" && turn.Role != "assistant" {
			continue
		}
		messages = append(messages, map[string]any{"role": turn.Role, "content": clip(turn.Content, 6000)})
	}
	messages = append(messages, map[string]any{"role": "user", "content": prompt})

	startedRun := time.Now()
	rec := r.rec
	if rec == nil {
		rec = store.NewRecorder(r.st.DB)
	}
	traceID, trace := rec.StartTrace(ctx, store.TraceInput{
		ActorID: req.ActorID, AgentID: req.AgentID, TeamID: teamUUID, Kind: "agent.run",
		Model: model, PromptVersion: PromptVersion,
		Input: map[string]any{
			"agent_id": agentRecord.ID, "agent_key": agentRecord.Key, "agent_name": agentRecord.Name,
			"team_id": teamIDStr, "session_id": sessionID, "prompt": prompt,
			"provider": providerKind, "connection_id": rp.connectionID, "connection_name": rp.connectionName,
			"skills": decision.EffectiveSkills, "permissions": decision.EffectivePermissions,
		},
	})

	result := &RunResult{
		TraceID: traceID, AgentID: agentRecord.ID, AgentKey: agentRecord.Key, AgentName: agentRecord.Name,
		TeamID: teamIDStr, ConnectionID: rp.connectionID, ConnectionName: rp.connectionName,
		SessionID: sessionID, Model: model, Provider: providerKind,
		Autonomy: agentRecord.Autonomy, ApprovalRequired: decision.ApprovalRequired,
		EffectivePermissions: append([]string{}, decision.EffectivePermissions...),
		EffectiveSkills:      append([]string{}, decision.EffectiveSkills...),
		ToolCalls:            []RunToolCall{},
	}
	if team, ok := state.TeamByID[teamIDStr]; ok {
		result.TeamName = team.Name
	}

	if err := r.st.AppendTurn(ctx, req.AgentID, sessionID, "user", prompt, 0); err != nil {
		log.Printf("[agent] append user turn failed: %v", err)
	}

	toolCtx := &tools.ToolContext{
		Ctx: ctx, AgentID: req.AgentID, RunID: traceID, Memory: r.st, Messaging: r.messaging,
		AgentName: agentRecord.Name, Autonomy: agentRecord.Autonomy,
		RequireApproval: guardrails.RequireHumanApproval, AllowedChannels: guardrails.AllowedChannels,
		MaxActionsPerDay: guardrails.MaxActionsPerDay,
	}
	totalIn, totalOut := 0, 0
	totalCost := 0.0
	iterations := 0
	lastCompletionTokens := 0
	finalText := ""

	for iter := 1; iter <= maxIter; iter++ {
		if err := ctx.Err(); err != nil {
			trace.Finish(ctx, map[string]any{"iterations": iterations}, err)
			r.emitRunEvent(ctx, store.TopicRunFailed, traceID, agentRecord, rp, model, providerKind, iterations, "cancelled", err.Error())
			return nil, err
		}
		iterations = iter
		modelSpan := trace.StartSpan(ctx, "model_call", "model.call", map[string]any{
			"iteration": iter, "message_count": len(messages), "tool_count": len(toolDefs),
			"provider": providerKind, "model": model,
		})
		callStarted := time.Now()
		resp, callErr := client.Chat(ctx, ChatRequest{
			Model: model, Messages: messages, Tools: toolDefs, MaxTokens: 1500, Temperature: 0.2,
		})
		if callErr != nil {
			modelSpan.RecordModelCall(ctx, providerKind, model, PromptVersion, 0, 0, 0, time.Since(callStarted), callErr)
			modelSpan.End(ctx, map[string]any{"error": "model call failed"}, callErr)
			trace.Finish(ctx, map[string]any{"iterations": iterations, "tool_calls": len(result.ToolCalls)}, callErr)
			log.Printf("[agent] model call failed (trace %s): %v", traceID, callErr)
			r.emitRunEvent(ctx, store.TopicRunFailed, traceID, agentRecord, rp, model, providerKind, iterations, "model_call", callErr.Error())
			return nil, fmt.Errorf("%w: %v", ErrUpstream, callErr)
		}
		modelName := strings.TrimSpace(resp.Model)
		if modelName == "" {
			modelName = model
		}
		result.Model = modelName
		cost := EstimateCost(modelName, resp.Usage.PromptTokens, resp.Usage.CompletionTokens)
		modelSpan.RecordModelCall(ctx, providerKind, modelName, PromptVersion,
			resp.Usage.PromptTokens, resp.Usage.CompletionTokens, cost, time.Since(callStarted), nil)
		trace.AddUsage(resp.Usage.TotalTokens, cost)
		modelSpan.End(ctx, map[string]any{
			"content_preview": clip(resp.Content, 400), "tool_calls": len(resp.ToolCalls),
		}, nil)
		totalIn += resp.Usage.PromptTokens
		totalOut += resp.Usage.CompletionTokens
		lastCompletionTokens = resp.Usage.CompletionTokens
		totalCost += cost

		if len(resp.ToolCalls) == 0 {
			finalText = strings.TrimSpace(resp.Content)
			break
		}

		assistantCalls := make([]map[string]any, 0, len(resp.ToolCalls))
		for i := range resp.ToolCalls {
			if resp.ToolCalls[i].ID == "" {
				resp.ToolCalls[i].ID = "call_" + uuid.NewString()
			}
			tc := resp.ToolCalls[i]
			assistantCalls = append(assistantCalls, map[string]any{
				"id": tc.ID, "type": "function",
				"function": map[string]any{"name": tc.Function.Name, "arguments": tc.Function.Arguments},
			})
		}
		messages = append(messages, map[string]any{
			"role": "assistant", "content": resp.Content, "tool_calls": assistantCalls,
		})

		for _, tc := range resp.ToolCalls {
			name := tc.Function.Name
			toolStart := time.Now()
			stage := r.registry.Stage(name)
			if !r.registry.Has(name) && dynReg != nil && dynReg.Has(name) {
				stage = dynReg.Stage(name)
			}
			toolSpan := trace.StartSpan(ctx, stage, name, map[string]any{
				"arguments": clip(tc.Function.Arguments, 1000),
			})
			toolSpan.SetTool(name, rawJSONOrEmpty(tc.Function.Arguments))
			var toolResult string
			var toolErr error
			if !allowedTools[name] {
				toolResult = fmt.Sprintf("Error: tool %s is not available to this agent.", name)
				toolErr = errors.New("tool not permitted for this agent")
			} else {
				var found bool
				if dynReg != nil && dynReg.Has(name) && !r.registry.Has(name) {
					toolResult, found = dynReg.Execute(toolCtx, name, tc.Function.Arguments)
				} else {
					toolResult, found = r.registry.Execute(toolCtx, name, tc.Function.Arguments)
				}
				if !found {
					toolErr = errors.New("unknown tool")
				} else if strings.HasPrefix(toolResult, "Error: ") {
					toolErr = errors.New(strings.TrimPrefix(toolResult, "Error: "))
				}
			}
			toolSpan.End(ctx, map[string]any{"result": clip(toolResult, 1500)}, toolErr)
			messages = append(messages, map[string]any{
				"role": "tool", "tool_call_id": tc.ID, "content": clip(toolResult, 8000),
			})
			result.ToolCalls = append(result.ToolCalls, RunToolCall{
				Name: name, Arguments: clip(tc.Function.Arguments, 300),
				ResultPreview: clip(toolResult, 300), OK: toolErr == nil,
				DurationMS: time.Since(toolStart).Milliseconds(),
			})
		}
	}

	if finalText == "" {
		trace.Finish(ctx, map[string]any{"iterations": iterations, "tool_calls": len(result.ToolCalls)}, ErrNoFinalResponse)
		r.emitRunEvent(ctx, store.TopicRunFailed, traceID, agentRecord, rp, model, providerKind, iterations, "max_iterations", ErrNoFinalResponse.Error())
		return nil, ErrNoFinalResponse
	}

	if err := r.st.AppendTurn(ctx, req.AgentID, sessionID, "assistant", finalText, lastCompletionTokens); err != nil {
		log.Printf("[agent] append assistant turn failed: %v", err)
	}
	result.Response = finalText
	result.Iterations = iterations
	result.TokensIn = totalIn
	result.TokensOut = totalOut
	result.CostUSD = totalCost
	result.DurationMS = time.Since(startedRun).Milliseconds()
	result.Status = "succeeded"
	trace.Finish(ctx, map[string]any{
		"response": finalText, "iterations": iterations,
		"tool_calls": len(result.ToolCalls), "tokens_in": totalIn, "tokens_out": totalOut,
	}, nil)
	_ = r.st.AppendEvent(ctx, store.TopicRunCompleted, map[string]any{
		"trace_id": traceID, "agent_id": agentRecord.ID, "agent_key": agentRecord.Key, "agent_name": agentRecord.Name,
		"team_id": teamIDStr, "connection_id": rp.connectionID, "connection_name": rp.connectionName,
		"provider": providerKind, "model": result.Model, "iterations": iterations,
		"tool_calls": len(result.ToolCalls), "usage": map[string]int{"input": totalIn, "output": totalOut},
		"cost_usd": totalCost, "duration_ms": result.DurationMS,
	})
	return result, nil
}

// emitRunEvent records a failed (or cancelled) run as a domain event. Failures
// to record the event are ignored so the original run error is preserved.
func (r *Runner) emitRunEvent(ctx context.Context, topic, traceID string, agentRecord store.CPAgent, rp *resolvedProvider, model, providerKind string, iterations int, stage, errText string) {
	if len(errText) > 500 {
		errText = errText[:500]
	}
	_ = r.st.AppendEvent(ctx, topic, map[string]any{
		"trace_id": traceID, "agent_id": agentRecord.ID, "agent_key": agentRecord.Key, "agent_name": agentRecord.Name,
		"connection_id": rp.connectionID, "connection_name": rp.connectionName,
		"provider": providerKind, "model": model, "iterations": iterations,
		"stage": stage, "error": errText,
	})
}

// authorizationNote mirrors the pure decision note for early target errors.
const authorizationNote = "Control-plane decision only. Actions that reach an external system must still pass runtime approval and guardrail checks before anything is sent."

func rawJSONOrEmpty(raw string) json.RawMessage {
	if strings.TrimSpace(raw) == "" || !json.Valid([]byte(raw)) {
		return json.RawMessage(`{}`)
	}
	return json.RawMessage(raw)
}

func clip(value string, max int) string {
	runes := []rune(value)
	if len(runes) <= max {
		return value
	}
	return string(runes[:max]) + "…"
}
