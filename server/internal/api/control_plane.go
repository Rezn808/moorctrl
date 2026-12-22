package api

import (
	"context"
	"log"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/moorctl/moorctl/internal/access"
	"github.com/moorctl/moorctl/internal/agent"
	"github.com/moorctl/moorctl/internal/agent/tools"
	"github.com/moorctl/moorctl/internal/controlplane"
	"github.com/moorctl/moorctl/internal/store"
)

const controlPlaneBindingNote = "Agent definitions, skills, team ceilings and workflow blocks are persisted and enforced by the control plane. Runtime runs are authorized again on every execution, and every external action remains bounded by the agent's autonomy, guardrails and your own approval gates."

func cpSecurityRules() []string {
	return []string{
		"Every control-plane request requires an authenticated operator and an active console permission. Mutations and agent runs require the Agent Operations tab; reads and the simulator are also available to Policies & Permissions, and telemetry reads to Runs & Telemetry.",
		"New agents and teams start as draft with no AI permissions and human approval required. They cannot act until activated.",
		"AI permissions are explicit grants. A delegated operator cannot grant a capability that requires console tabs they do not hold.",
		"execute_auto autonomy and waiving require_human_approval are super-admin only. Content publishing always requires human approval.",
		"A team ceiling can only restrict member permissions (intersection); it never grants capabilities a member does not hold.",
		"Paused, draft and archived agents or teams fail closed in every authorization check and runtime run.",
		"Provider API keys added in Model providers are encrypted at rest (AES-256-GCM) and never returned by the API; they are decrypted only in memory for provider calls. Environment credentials remain the fallback when no connection is configured.",
		"The control plane is necessary but not sufficient: runtime runs only expose tools their effective permissions allow, and external actions remain gated by your approval and guardrail rules.",
		"Every control-plane mutation writes before/after snapshots to the audit log.",
	}
}

// cpOperator is the operator authority block returned in the overview.
type cpOperator struct {
	UserID                 string   `json:"user_id"`
	Email                  string   `json:"email"`
	OrgID                  string   `json:"org_id"`
	OrgName                string   `json:"org_name"`
	OrgSlug                string   `json:"org_slug"`
	IsSuperAdmin           bool     `json:"is_super_admin"`
	CanMutate              bool     `json:"can_mutate"`
	ConsolePermissions     []string `json:"console_permissions"`
	GrantableAIPermissions []string `json:"grantable_ai_permissions"`
}

func operatorFor(actx *authContext) cpOperator {
	op := cpOperator{
		UserID: actx.eff.UserID, Email: actx.eff.Email,
		OrgID:                  actx.orgID.String(),
		IsSuperAdmin:           actx.eff.IsSuperAdmin,
		CanMutate:              actx.eff.CanMutateControlPlane(),
		ConsolePermissions:     append([]string{}, actx.eff.Permissions...),
		GrantableAIPermissions: []string{},
	}
	if actx.membership != nil {
		op.OrgName = actx.membership.Org.Name
		op.OrgSlug = actx.membership.Org.Slug
	}
	for _, perm := range controlplane.AIPermissions() {
		if actx.eff.CanGrantAIPermission(perm.Requires) {
			op.GrantableAIPermissions = append(op.GrantableAIPermissions, perm.Key)
		}
	}
	return op
}

func checkCPPermissionsGrantable(eff access.Effective, keys []string) error {
	for _, key := range keys {
		perm, ok := controlplane.LookupAIPermission(key)
		if !ok {
			return cpBadRequest("Unknown AI permission: %s", key)
		}
		if !eff.CanGrantAIPermission(perm.Requires) {
			return cpForbidden("Granting %s requires operator console access to one of: %s", key, strings.Join(perm.Requires, ", "))
		}
	}
	return nil
}

// runtimeIdentity describes the built-in runtime and its active provider for
// the overview payload. Stored provider connections take precedence over the
// environment fallback.
type runtimeIdentity struct {
	Name                string          `json:"name"`
	Provider            string          `json:"provider"`
	Model               string          `json:"model"`
	PromptVersion       string          `json:"prompt_version"`
	Tools               []tools.Summary `json:"tools"`
	RuntimeCapabilities []string        `json:"runtime_capabilities"`
	MemoryScopes        []string        `json:"memory_scopes"`
	LLMConfigured       bool            `json:"llm_configured"`
	ConnectionID        string          `json:"connection_id,omitempty"`
	ConnectionName      string          `json:"connection_name,omitempty"`
	ProvidersCount      int             `json:"providers_count"`
	FromEnvironment     bool            `json:"from_environment"`
}

func (s *Server) runtimeIdentity(ctx context.Context) runtimeIdentity {
	registry := tools.DefaultRegistry()
	toolSummaries := registry.Summaries()
	if s.toolConn != nil {
		if dynamic, derr := s.toolConn.Summaries(ctx); derr == nil {
			toolSummaries = append(toolSummaries, dynamic...)
		} else {
			log.Printf("[overview] connected tool summaries failed: %v", derr)
		}
	}
	ri := runtimeIdentity{
		Name:            "moorctl-runtime",
		Provider:        agent.KindOpenAICompatible,
		Model:           s.cfg.LLMModel,
		PromptVersion:   agent.PromptVersion,
		Tools:           toolSummaries,
		ConnectionName:  "Environment",
		FromEnvironment: true,
		RuntimeCapabilities: []string{
			"chat", "tool_calling", "approval_gates", "conversation_memory", "durable_facts", "execution_traces",
			"connected_tools", "mcp",
		},
		MemoryScopes:  []string{"conversation", "facts"},
		LLMConfigured: agent.ProviderUsable(agent.KindOpenAICompatible, s.cfg.LLMBaseURL, s.cfg.LLMAPIKey != ""),
	}
	connections, err := s.st.ListProviderConnections(ctx)
	if err != nil || len(connections) == 0 {
		if !ri.LLMConfigured {
			// No stored connection and the environment fallback is unusable
			// (for example api.openai.com without MOORCTL_LLM_API_KEY): do not
			// advertise the fallback model as if it were the active default.
			ri.Model = ""
		}
		return ri
	}
	picked := connections[0]
	for _, candidate := range connections {
		if candidate.IsDefault {
			picked = candidate
			break
		}
	}
	ri.ProvidersCount = len(connections)
	ri.ConnectionID = picked.ID
	ri.ConnectionName = picked.Name
	ri.Provider = agent.NormalizeKind(picked.Kind)
	ri.FromEnvironment = false
	ri.Model = picked.DefaultModel
	if ri.Model == "" && len(picked.Models) > 0 {
		ri.Model = picked.Models[0]
	}
	ri.LLMConfigured = agent.ProviderUsable(picked.Kind, picked.BaseURL, picked.APIKeyCiphertext != "")
	return ri
}

// handleCPOverview returns the complete control-plane read model: catalog,
// agents, skills, teams, workflows, operator authority and security totals.
func (s *Server) handleCPOverview(w http.ResponseWriter, r *http.Request) {
	actx := authFrom(r.Context())
	state, err := store.LoadCPState(r.Context(), s.st.DB)
	if err != nil {
		writeCPError(w, err)
		return
	}
	op := operatorFor(actx)

	totals := map[string]int{
		"agents": len(state.Agents), "skills": len(state.Skills), "teams": len(state.Teams),
		"workflows":     len(state.Workflows),
		"agents_active": 0, "agents_draft": 0, "agents_paused": 0, "agents_archived": 0,
		"custom_skills": 0, "disabled_skills": 0,
		"teams_active": 0, "waived_approval_teams": 0,
		"workflows_published": 0, "workflows_draft": 0,
		"sensitive_grants": 0, "external_grants": 0,
		"auto_execution_agents": 0, "waived_approval_agents": 0,
	}
	for _, a := range state.Agents {
		switch a.Status {
		case "active":
			totals["agents_active"]++
		case "draft":
			totals["agents_draft"]++
		case "paused":
			totals["agents_paused"]++
		case "archived":
			totals["agents_archived"]++
		}
		for _, key := range a.Permissions {
			if perm, ok := controlplane.LookupAIPermission(key); ok && (perm.Risk == "high" || perm.Risk == "critical") {
				totals["sensitive_grants"]++
				if perm.External {
					totals["external_grants"]++
				}
			}
		}
		if a.Autonomy == "execute_auto" {
			totals["auto_execution_agents"]++
		}
		if !a.Guardrails.RequireHumanApproval {
			totals["waived_approval_agents"]++
		}
	}
	for _, sk := range state.Skills {
		if !sk.Builtin {
			totals["custom_skills"]++
		}
		if sk.Status != "active" {
			totals["disabled_skills"]++
		}
	}
	for _, t := range state.Teams {
		if t.Status == "active" {
			totals["teams_active"]++
		}
		if !t.Guardrails.RequireHumanApproval {
			totals["waived_approval_teams"]++
		}
	}
	for _, wf := range state.Workflows {
		if wf.Status == "published" {
			totals["workflows_published"]++
		}
		if wf.Status == "draft" {
			totals["workflows_draft"]++
		}
	}

	// Connected runtime tools (custom HTTP tools and MCP servers) are part of
	// the read model so the Tool Registry and skill editor can show them.
	customTools, err := s.st.ListCustomTools(r.Context())
	if err != nil {
		writeCPError(w, err)
		return
	}
	customViews := make([]customToolView, 0, len(customTools))
	for _, ct := range customTools {
		customViews = append(customViews, customToolViewOf(ct))
	}
	mcpServers, err := s.st.ListMCPServers(r.Context())
	if err != nil {
		writeCPError(w, err)
		return
	}
	mcpViews := make([]mcpServerView, 0, len(mcpServers))
	for _, srv := range mcpServers {
		mcpViews = append(mcpViews, mcpServerViewOf(srv))
	}
	toolNames := controlplane.RegisteredToolNames()
	if s.toolConn != nil {
		if dynamicNames, derr := s.toolConn.ToolNames(r.Context()); derr == nil {
			toolNames = append(toolNames, dynamicNames...)
			sort.Strings(toolNames)
		}
	}

	writeOK(w, map[string]any{
		"generated_at":   time.Now().UTC(),
		"policy_version": controlplane.PolicyVersion,
		"binding_note":   controlPlaneBindingNote,
		"runtime":        s.runtimeIdentity(r.Context()),
		"operator":       op,
		"catalog": map[string]any{
			"stages":              controlplane.Stages(),
			"ai_permissions":      controlplane.AIPermissions(),
			"autonomy_levels":     controlplane.AutonomyLevels(),
			"orchestration_modes": controlplane.OrchestrationModes(),
			"block_types":         controlplane.BlockTypes(),
			"on_failure_modes":    controlplane.OnFailureModes(),
			"channels":            controlplane.Channels(),
			"action_types":        controlplane.ActionTypes(),
			"tool_names":          toolNames,
			"console_tabs":        access.Catalog(),
			"limits": map[string]int{
				"max_workflow_blocks":  controlplane.MaxWorkflowBlocks,
				"max_team_members":     controlplane.MaxTeamMembers,
				"max_actions_per_day":  controlplane.MaxActionsPerDayCap,
				"max_instructions_len": controlplane.MaxInstructionsLen,
			},
		},
		"agents":    state.AgentViews,
		"skills":    state.SkillViews,
		"teams":     state.TeamViews,
		"workflows": state.WorkflowViews,
		"connected_tools": map[string]any{
			"custom_tools": customViews,
			"mcp_servers":  mcpViews,
		},
		"security": map[string]any{
			"rules":  cpSecurityRules(),
			"totals": totals,
		},
	})
}

// handleCPAuthorize evaluates whether an agent (optionally inside a team) may
// use a permission, run a skill or cover a workflow stage. It is a pure
// decision endpoint: nothing is recorded or executed.
func (s *Server) handleCPAuthorize(w http.ResponseWriter, r *http.Request) {
	var req struct {
		AgentID    string `json:"agent_id"`
		TeamID     string `json:"team_id"`
		SkillKey   string `json:"skill_key"`
		Permission string `json:"permission"`
		Stage      string `json:"stage"`
		Channel    string `json:"channel"`
		ActionType string `json:"action_type"`
	}
	if !decodeCPJSON(w, r, &req, 8<<10) {
		return
	}
	req.AgentID = strings.TrimSpace(req.AgentID)
	req.TeamID = strings.TrimSpace(req.TeamID)
	req.SkillKey = strings.ToLower(strings.TrimSpace(req.SkillKey))
	req.Permission = strings.TrimSpace(req.Permission)
	req.Stage = strings.TrimSpace(req.Stage)
	req.Channel = strings.ToLower(strings.TrimSpace(req.Channel))
	req.ActionType = strings.TrimSpace(req.ActionType)

	if req.AgentID == "" && req.TeamID == "" {
		writeCPError(w, cpBadRequest("agent_id or team_id is required"))
		return
	}
	if req.AgentID != "" {
		if _, err := uuid.Parse(req.AgentID); err != nil {
			writeCPError(w, cpBadRequest("Invalid agent_id"))
			return
		}
	}
	if req.TeamID != "" {
		if _, err := uuid.Parse(req.TeamID); err != nil {
			writeCPError(w, cpBadRequest("Invalid team_id"))
			return
		}
	}
	if req.SkillKey != "" && len(req.SkillKey) > 80 {
		writeCPError(w, cpBadRequest("skill_key is too long"))
		return
	}
	if req.Permission != "" {
		if _, ok := controlplane.LookupAIPermission(req.Permission); !ok {
			writeCPError(w, cpBadRequest("Unknown AI permission: %s", req.Permission))
			return
		}
	}
	if req.Stage != "" {
		if _, ok := controlplane.LookupStage(req.Stage); !ok {
			writeCPError(w, cpBadRequest("Unknown workflow stage: %s", req.Stage))
			return
		}
	}
	if req.Channel != "" && !controlplane.ValidChannel(req.Channel) {
		writeCPError(w, cpBadRequest("Unsupported channel: %s", req.Channel))
		return
	}
	if req.ActionType != "" && !controlplane.ValidActionType(req.ActionType) {
		writeCPError(w, cpBadRequest("Unsupported action_type: %s", req.ActionType))
		return
	}

	state, err := store.LoadCPState(r.Context(), s.st.DB)
	if err != nil {
		writeCPError(w, err)
		return
	}
	decision := controlplane.Authorize(controlplane.AuthorizeInput{
		AgentID: req.AgentID, TeamID: req.TeamID, SkillKey: req.SkillKey,
		PermissionKey: req.Permission, Stage: req.Stage, Channel: req.Channel, ActionType: req.ActionType,
		Agents: state.ControlAgents, Teams: state.ControlTeams, Skills: state.ControlSkills,
		PolicyVersion: controlplane.PolicyVersion,
	})
	writeOK(w, decision)
}
