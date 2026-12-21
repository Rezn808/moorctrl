// Package agent is the compact moorCtlr agent runtime: a permission-aware
// OpenAI-compatible tool-calling loop with conversation turns, durable facts
// and durable execution traces.
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/moorctl/moorctl/internal/agent/tools"
	"github.com/moorctl/moorctl/internal/controlplane"
	"github.com/moorctl/moorctl/internal/store"
)

// Runtime sentinel errors mapped to HTTP responses by the API layer.
var (
	ErrNotConfigured   = errors.New("the agent runtime is not configured with a model provider; set MOORCTL_LLM_API_KEY (and MOORCTL_LLM_BASE_URL / MOORCTL_LLM_MODEL as needed)")
	ErrUpstream        = errors.New("model provider request failed")
	ErrNoFinalResponse = errors.New("agent reached the maximum number of reasoning steps without a final answer")
)

var sessionIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,79}$`)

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

// RunRequest describes one agent invocation.
type RunRequest struct {
	AgentID       uuid.UUID
	TeamID        *uuid.UUID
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

// Runner executes agents through the configured model provider.
type Runner struct {
	st            *store.Store
	rec           *store.Recorder
	llm           *LLMClient
	registry      *tools.Registry
	defaultModel  string
	maxIterations int
}

// NewRunner builds a runtime runner.
func NewRunner(st *store.Store, rec *store.Recorder, llm *LLMClient, registry *tools.Registry, defaultModel string, maxIterations int) *Runner {
	if maxIterations <= 0 || maxIterations > 20 {
		maxIterations = 6
	}
	return &Runner{
		st: st, rec: rec, llm: llm, registry: registry,
		defaultModel: strings.TrimSpace(defaultModel), maxIterations: maxIterations,
	}
}

func (r *Runner) provider() string { return "openai-compatible" }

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

	model := strings.TrimSpace(agentRecord.Model)
	if model == "" {
		model = r.defaultModel
	}
	if model == "" || r.llm == nil || r.llm.HTTP == nil || r.llm.BaseURL == "" {
		return nil, ErrNotConfigured
	}
	if strings.Contains(r.llm.BaseURL, "api.openai.com") && r.llm.APIKey == "" {
		return nil, ErrNotConfigured
	}

	// Effective permissions and tool availability.
	permSet := map[string]bool{}
	for _, perm := range decision.EffectivePermissions {
		permSet[perm] = true
	}
	toolDefs := r.registry.Definitions(func(perm string) bool { return permSet[perm] })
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
			"skills": decision.EffectiveSkills, "permissions": decision.EffectivePermissions,
		},
	})

	result := &RunResult{
		TraceID: traceID, AgentID: agentRecord.ID, AgentKey: agentRecord.Key, AgentName: agentRecord.Name,
		TeamID: teamIDStr, SessionID: sessionID, Model: model, Provider: r.provider(),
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

	toolCtx := &tools.ToolContext{Ctx: ctx, AgentID: req.AgentID, RunID: traceID, Memory: r.st}
	totalIn, totalOut := 0, 0
	totalCost := 0.0
	iterations := 0
	lastCompletionTokens := 0
	finalText := ""

	for iter := 1; iter <= maxIter; iter++ {
		if err := ctx.Err(); err != nil {
			trace.Finish(ctx, map[string]any{"iterations": iterations}, err)
			return nil, err
		}
		iterations = iter
		modelSpan := trace.StartSpan(ctx, "model_call", "model.call", map[string]any{
			"iteration": iter, "message_count": len(messages), "tool_count": len(toolDefs),
		})
		callStarted := time.Now()
		resp, callErr := r.llm.Chat(ctx, ChatRequest{
			Model: model, Messages: messages, Tools: toolDefs, MaxTokens: 1500, Temperature: 0.2,
		})
		if callErr != nil {
			modelSpan.RecordModelCall(ctx, r.provider(), model, PromptVersion, 0, 0, 0, time.Since(callStarted), callErr)
			modelSpan.End(ctx, map[string]any{"error": "model call failed"}, callErr)
			trace.Finish(ctx, map[string]any{"iterations": iterations, "tool_calls": len(result.ToolCalls)}, callErr)
			log.Printf("[agent] model call failed (trace %s): %v", traceID, callErr)
			return nil, fmt.Errorf("%w: %v", ErrUpstream, callErr)
		}
		modelName := strings.TrimSpace(resp.Model)
		if modelName == "" {
			modelName = model
		}
		result.Model = modelName
		cost := EstimateCost(modelName, resp.Usage.PromptTokens, resp.Usage.CompletionTokens)
		modelSpan.RecordModelCall(ctx, r.provider(), modelName, PromptVersion,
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
			toolSpan := trace.StartSpan(ctx, r.registry.Stage(name), name, map[string]any{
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
				toolResult, found = r.registry.Execute(toolCtx, name, tc.Function.Arguments)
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
	return result, nil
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
