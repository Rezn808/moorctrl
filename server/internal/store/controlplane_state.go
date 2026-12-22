package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/moorctl/moorctl/internal/controlplane"
)

// CPDB is the subset of *sql.DB / *sql.Tx used by control-plane loaders so the
// same queries work inside and outside a transaction.
type CPDB interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// ── Stored records ──────────────────────────────────────────────────────────

// CPSkill is a stored skill definition.
type CPSkill struct {
	ID                  string    `json:"id"`
	Key                 string    `json:"key"`
	Name                string    `json:"name"`
	Description         string    `json:"description"`
	Category            string    `json:"category"`
	Stage               string    `json:"stage"`
	RiskLevel           string    `json:"risk_level"`
	RequiredPermissions []string  `json:"required_permissions"`
	ToolNames           []string  `json:"tool_names"`
	ExternalSideEffect  bool      `json:"external_side_effect"`
	RequiresApproval    bool      `json:"requires_approval"`
	Builtin             bool      `json:"builtin"`
	Status              string    `json:"status"`
	CreatedAt           time.Time `json:"created_at"`
	UpdatedAt           time.Time `json:"updated_at"`
}

// CPAgent is a stored agent definition.
type CPAgent struct {
	ID           string                  `json:"id"`
	Key          string                  `json:"key"`
	Name         string                  `json:"name"`
	Description  string                  `json:"description"`
	Role         string                  `json:"role"`
	Instructions string                  `json:"instructions"`
	Model        string                  `json:"model"`
	Status       string                  `json:"status"`
	Autonomy     string                  `json:"autonomy"`
	Permissions  []string                `json:"permissions"`
	Skills       []string                `json:"skills"`
	Guardrails   controlplane.Guardrails `json:"guardrails"`
	CreatedBy    *string                 `json:"created_by"`
	UpdatedBy    *string                 `json:"updated_by"`
	CreatedAt    time.Time               `json:"created_at"`
	UpdatedAt    time.Time               `json:"updated_at"`
}

// CPTeamMember is one stored team membership.
type CPTeamMember struct {
	ID          string `json:"id"`
	AgentID     string `json:"agent_id"`
	Role        string `json:"role"`
	Stage       string `json:"stage"`
	HandoffRule string `json:"handoff_rule"`
	Position    int    `json:"position"`
}

// CPTeam is a stored AI team.
type CPTeam struct {
	ID                string                  `json:"id"`
	Key               string                  `json:"key"`
	Name              string                  `json:"name"`
	Description       string                  `json:"description"`
	Goal              string                  `json:"goal"`
	OrchestrationMode string                  `json:"orchestration_mode"`
	Status            string                  `json:"status"`
	Permissions       []string                `json:"permissions"`
	Guardrails        controlplane.Guardrails `json:"guardrails"`
	Members           []CPTeamMember          `json:"members"`
	CreatedBy         *string                 `json:"created_by"`
	UpdatedBy         *string                 `json:"updated_by"`
	CreatedAt         time.Time               `json:"created_at"`
	UpdatedAt         time.Time               `json:"updated_at"`
}

// CPWorkflowBlock is one block inside a workflow definition.
type CPWorkflowBlock struct {
	ID           string `json:"id"`
	Type         string `json:"type"`
	Label        string `json:"label"`
	Stage        string `json:"stage,omitempty"`
	AgentID      string `json:"agent_id,omitempty"`
	TeamID       string `json:"team_id,omitempty"`
	ApprovalGate bool   `json:"approval_gate"`
	OnFailure    string `json:"on_failure"`
	Note         string `json:"note,omitempty"`
	// Optional canvas coordinates used by the visual sequence composer. Nil
	// means the block has no saved layout and the console auto-arranges it.
	X *float64 `json:"x,omitempty"`
	Y *float64 `json:"y,omitempty"`
}

// CPWorkflowVersion is one immutable workflow version snapshot.
type CPWorkflowVersion struct {
	Version        int       `json:"version"`
	Name           string    `json:"name"`
	Description    string    `json:"description"`
	Status         string    `json:"status"`
	ChangeNote     string    `json:"change_note"`
	CreatedBy      *string   `json:"created_by"`
	CreatedByEmail string    `json:"created_by_email"`
	CreatedAt      time.Time `json:"created_at"`
}

// CPWorkflow is a stored workflow definition with its version history.
type CPWorkflow struct {
	ID               string              `json:"id"`
	Key              string              `json:"key"`
	Name             string              `json:"name"`
	Description      string              `json:"description"`
	Status           string              `json:"status"`
	Builtin          bool                `json:"builtin"`
	Version          int                 `json:"version"`
	PublishedVersion *int                `json:"published_version"`
	Blocks           []CPWorkflowBlock   `json:"blocks"`
	SignalsConfig    json.RawMessage     `json:"signals_config"`
	Versions         []CPWorkflowVersion `json:"versions"`
	CreatedAt        time.Time           `json:"created_at"`
	UpdatedAt        time.Time           `json:"updated_at"`
}

// ── Views ───────────────────────────────────────────────────────────────────

// CPAgentView is an agent with its computed evaluation.
type CPAgentView struct {
	CPAgent
	EffectivePermissions []string                       `json:"effective_permissions"`
	SkillDetails         []controlplane.SkillAssessment `json:"skill_details"`
	EffectiveSkills      []string                       `json:"effective_skills"`
	Issues               []string                       `json:"issues"`
}

// CPSkillView is a skill with display metadata.
type CPSkillView struct {
	CPSkill
	StageLabel string `json:"stage_label"`
	AgentCount int    `json:"agent_count"`
}

// CPTeamMemberView is a team member with scoped permissions and evaluation.
type CPTeamMemberView struct {
	AgentID           string   `json:"agent_id"`
	AgentKey          string   `json:"agent_key"`
	AgentName         string   `json:"agent_name"`
	AgentStatus       string   `json:"agent_status"`
	AgentAutonomy     string   `json:"agent_autonomy"`
	Role              string   `json:"role"`
	Stage             string   `json:"stage"`
	HandoffRule       string   `json:"handoff_rule"`
	Position          int      `json:"position"`
	ScopedPermissions []string `json:"scoped_permissions"`
	EffectiveSkills   []string `json:"effective_skills"`
	Issues            []string `json:"issues"`
}

// CPTeamView is a team with its computed evaluation.
type CPTeamView struct {
	ID                   string                  `json:"id"`
	Key                  string                  `json:"key"`
	Name                 string                  `json:"name"`
	Description          string                  `json:"description"`
	Goal                 string                  `json:"goal"`
	OrchestrationMode    string                  `json:"orchestration_mode"`
	Status               string                  `json:"status"`
	Permissions          []string                `json:"permissions"`
	Guardrails           controlplane.Guardrails `json:"guardrails"`
	Members              []CPTeamMemberView      `json:"members"`
	EffectivePermissions []string                `json:"effective_permissions"`
	Issues               []string                `json:"issues"`
	CreatedBy            *string                 `json:"created_by"`
	UpdatedBy            *string                 `json:"updated_by"`
	CreatedAt            time.Time               `json:"created_at"`
	UpdatedAt            time.Time               `json:"updated_at"`
}

// CPWorkflowIssue is a publish-check finding.
type CPWorkflowIssue struct {
	BlockID  string `json:"block_id,omitempty"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
}

// CPWorkflowView is a workflow with publish-check issues.
type CPWorkflowView struct {
	CPWorkflow
	Issues     []CPWorkflowIssue `json:"issues"`
	BlockCount int               `json:"block_count"`
}

// ── Decode helpers ──────────────────────────────────────────────────────────

func cpNullStrPtr(v sql.NullString) *string {
	if !v.Valid || strings.TrimSpace(v.String) == "" {
		return nil
	}
	s := v.String
	return &s
}

func cpDecodeStringSlice(raw []byte) []string {
	out := []string{}
	if len(raw) == 0 {
		return out
	}
	if err := json.Unmarshal(raw, &out); err != nil || out == nil {
		return []string{}
	}
	return out
}

func cpDecodeGuardrails(raw []byte) controlplane.Guardrails {
	g := controlplane.DefaultGuardrails()
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &g); err != nil {
			return controlplane.DefaultGuardrails()
		}
	}
	if norm, err := controlplane.NormalizeGuardrails(g); err == nil {
		return norm
	}
	return controlplane.DefaultGuardrails()
}

func cpNormalizeStoredStrings(in []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, raw := range in {
		v := strings.ToLower(strings.TrimSpace(raw))
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

func cpNormalizeStoredPermissions(in []string) []string {
	norm, err := controlplane.NormalizePermissionKeys(in)
	if err != nil {
		valid := make([]string, 0, len(in))
		for _, raw := range in {
			if key := strings.TrimSpace(raw); key != "" {
				if _, ok := controlplane.LookupAIPermission(key); ok {
					valid = append(valid, key)
				}
			}
		}
		norm, _ = controlplane.NormalizePermissionKeys(valid)
	}
	return norm
}

// ── Loaders ─────────────────────────────────────────────────────────────────

// LoadCPSkills loads all skills ordered by stage pipeline position then key.
func LoadCPSkills(ctx context.Context, q CPDB) ([]CPSkill, error) {
	org, err := OrgIDFrom(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := q.QueryContext(ctx, `SELECT id, key, name, description, category, stage, risk_level,
		required_permissions, tool_names, external_side_effect, requires_approval, builtin, status, created_at, updated_at
		FROM agent_skills WHERE org_id = $1`, org)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CPSkill{}
	for rows.Next() {
		var s CPSkill
		var permsRaw, toolsRaw []byte
		if err := rows.Scan(&s.ID, &s.Key, &s.Name, &s.Description, &s.Category, &s.Stage, &s.RiskLevel,
			&permsRaw, &toolsRaw, &s.ExternalSideEffect, &s.RequiresApproval, &s.Builtin, &s.Status, &s.CreatedAt, &s.UpdatedAt); err != nil {
			return nil, err
		}
		s.Key = strings.ToLower(strings.TrimSpace(s.Key))
		s.RequiredPermissions = cpNormalizeStoredPermissions(cpDecodeStringSlice(permsRaw))
		s.ToolNames = cpNormalizeStoredStrings(cpDecodeStringSlice(toolsRaw))
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	SortSkillsForDisplay(out)
	return out, nil
}

// SortSkillsForDisplay orders skills by stage pipeline position then key.
func SortSkillsForDisplay(skills []CPSkill) {
	for i := 1; i < len(skills); i++ {
		for j := i; j > 0 && cpSkillLess(skills[j], skills[j-1]); j-- {
			skills[j], skills[j-1] = skills[j-1], skills[j]
		}
	}
}

func cpSkillLess(a, b CPSkill) bool {
	ai, bi := controlplane.StageOrder(a.Stage), controlplane.StageOrder(b.Stage)
	if ai != bi {
		return ai < bi
	}
	return a.Key < b.Key
}

// LoadCPAgents loads all agent definitions.
func LoadCPAgents(ctx context.Context, q CPDB) ([]CPAgent, error) {
	org, err := OrgIDFrom(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := q.QueryContext(ctx, `SELECT id, key, name, description, role, instructions, model, status, autonomy,
		permissions, skills, guardrails, created_by::text, updated_by::text, created_at, updated_at
		FROM agent_definitions WHERE org_id = $1 ORDER BY lower(name), id`, org)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CPAgent{}
	for rows.Next() {
		var a CPAgent
		var permsRaw, skillsRaw, guardrailsRaw []byte
		var createdBy, updatedBy sql.NullString
		if err := rows.Scan(&a.ID, &a.Key, &a.Name, &a.Description, &a.Role, &a.Instructions, &a.Model,
			&a.Status, &a.Autonomy, &permsRaw, &skillsRaw, &guardrailsRaw, &createdBy, &updatedBy, &a.CreatedAt, &a.UpdatedAt); err != nil {
			return nil, err
		}
		a.Key = strings.ToLower(strings.TrimSpace(a.Key))
		a.Permissions = cpNormalizeStoredPermissions(cpDecodeStringSlice(permsRaw))
		a.Skills = cpNormalizeStoredStrings(cpDecodeStringSlice(skillsRaw))
		a.Guardrails = cpDecodeGuardrails(guardrailsRaw)
		a.CreatedBy = cpNullStrPtr(createdBy)
		a.UpdatedBy = cpNullStrPtr(updatedBy)
		out = append(out, a)
	}
	return out, rows.Err()
}

// LoadCPTeams loads all teams with their members.
func LoadCPTeams(ctx context.Context, q CPDB) ([]CPTeam, error) {
	org, err := OrgIDFrom(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := q.QueryContext(ctx, `SELECT id, key, name, description, goal, orchestration_mode, status,
		permissions, guardrails, created_by::text, updated_by::text, created_at, updated_at
		FROM agent_teams WHERE org_id = $1 ORDER BY lower(name), id`, org)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	teams := []CPTeam{}
	byID := map[string]int{}
	for rows.Next() {
		var t CPTeam
		var permsRaw, guardrailsRaw []byte
		var createdBy, updatedBy sql.NullString
		if err := rows.Scan(&t.ID, &t.Key, &t.Name, &t.Description, &t.Goal, &t.OrchestrationMode, &t.Status,
			&permsRaw, &guardrailsRaw, &createdBy, &updatedBy, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, err
		}
		t.Key = strings.ToLower(strings.TrimSpace(t.Key))
		t.Permissions = cpNormalizeStoredPermissions(cpDecodeStringSlice(permsRaw))
		t.Guardrails = cpDecodeGuardrails(guardrailsRaw)
		t.Members = []CPTeamMember{}
		t.CreatedBy = cpNullStrPtr(createdBy)
		t.UpdatedBy = cpNullStrPtr(updatedBy)
		byID[t.ID] = len(teams)
		teams = append(teams, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	memberRows, err := q.QueryContext(ctx, `SELECT id, team_id, agent_id, role, stage, handoff_rule, position
		FROM agent_team_members WHERE org_id = $1 ORDER BY team_id, position, created_at`, org)
	if err != nil {
		return nil, err
	}
	defer memberRows.Close()
	for memberRows.Next() {
		var m CPTeamMember
		var teamID string
		if err := memberRows.Scan(&m.ID, &teamID, &m.AgentID, &m.Role, &m.Stage, &m.HandoffRule, &m.Position); err != nil {
			return nil, err
		}
		if idx, ok := byID[teamID]; ok {
			teams[idx].Members = append(teams[idx].Members, m)
		}
	}
	return teams, memberRows.Err()
}

// LoadCPWorkflows loads all workflows with version history.
func LoadCPWorkflows(ctx context.Context, q CPDB) ([]CPWorkflow, error) {
	org, err := OrgIDFrom(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := q.QueryContext(ctx, `SELECT id, key, name, description, status, builtin, version, published_version,
		blocks, signals_config, created_at, updated_at
		FROM agent_workflows WHERE org_id = $1 ORDER BY builtin DESC, lower(name), id`, org)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	workflows := []CPWorkflow{}
	byID := map[string]int{}
	for rows.Next() {
		var wf CPWorkflow
		var published sql.NullInt32
		var blocksRaw, signalsRaw []byte
		if err := rows.Scan(&wf.ID, &wf.Key, &wf.Name, &wf.Description, &wf.Status, &wf.Builtin, &wf.Version,
			&published, &blocksRaw, &signalsRaw, &wf.CreatedAt, &wf.UpdatedAt); err != nil {
			return nil, err
		}
		wf.Key = strings.ToLower(strings.TrimSpace(wf.Key))
		if published.Valid {
			v := int(published.Int32)
			wf.PublishedVersion = &v
		}
		wf.Blocks = []CPWorkflowBlock{}
		if len(blocksRaw) > 0 {
			if err := json.Unmarshal(blocksRaw, &wf.Blocks); err != nil {
				return nil, fmt.Errorf("workflow %s has invalid blocks JSON: %w", wf.Key, err)
			}
		}
		if wf.Blocks == nil {
			wf.Blocks = []CPWorkflowBlock{}
		}
		wf.SignalsConfig = controlplane.EnsureSignalsConfig(signalsRaw)
		wf.Versions = []CPWorkflowVersion{}
		byID[wf.ID] = len(workflows)
		workflows = append(workflows, wf)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	versionRows, err := q.QueryContext(ctx, `SELECT v.workflow_id, v.version, v.name, v.description, v.status,
		v.change_note, v.created_by::text, COALESCE(u.email, ''), v.created_at
		FROM agent_workflow_versions v
		LEFT JOIN admin_users u ON u.id = v.created_by
		WHERE v.org_id = $1
		ORDER BY v.workflow_id, v.version DESC`, org)
	if err != nil {
		return nil, err
	}
	defer versionRows.Close()
	for versionRows.Next() {
		var workflowID string
		var v CPWorkflowVersion
		var createdBy sql.NullString
		if err := versionRows.Scan(&workflowID, &v.Version, &v.Name, &v.Description, &v.Status,
			&v.ChangeNote, &createdBy, &v.CreatedByEmail, &v.CreatedAt); err != nil {
			return nil, err
		}
		v.CreatedBy = cpNullStrPtr(createdBy)
		if idx, ok := byID[workflowID]; ok {
			workflows[idx].Versions = append(workflows[idx].Versions, v)
		}
	}
	return workflows, versionRows.Err()
}

// LockCPWorkflow loads one workflow inside the caller's transaction and locks
// the row for update.
func LockCPWorkflow(ctx context.Context, q CPDB, workflowID string) (CPWorkflow, error) {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return CPWorkflow{}, oerr
	}
	var wf CPWorkflow
	var published sql.NullInt32
	var blocksRaw, signalsRaw []byte
	err := q.QueryRowContext(ctx, `SELECT id, key, name, description, status, builtin, version, published_version,
		blocks, signals_config, created_at, updated_at FROM agent_workflows WHERE id=$1 AND org_id=$2 FOR UPDATE`, workflowID, org).
		Scan(&wf.ID, &wf.Key, &wf.Name, &wf.Description, &wf.Status, &wf.Builtin, &wf.Version, &published,
			&blocksRaw, &signalsRaw, &wf.CreatedAt, &wf.UpdatedAt)
	if err != nil {
		return CPWorkflow{}, err
	}
	if published.Valid {
		v := int(published.Int32)
		wf.PublishedVersion = &v
	}
	wf.Blocks = []CPWorkflowBlock{}
	if len(blocksRaw) > 0 {
		if err := json.Unmarshal(blocksRaw, &wf.Blocks); err != nil {
			return CPWorkflow{}, err
		}
	}
	if wf.Blocks == nil {
		wf.Blocks = []CPWorkflowBlock{}
	}
	wf.SignalsConfig = controlplane.EnsureSignalsConfig(signalsRaw)
	return wf, nil
}

// ── Conversions & views ─────────────────────────────────────────────────────

// CPSkillCatalog converts stored skills into the pure evaluation map.
func CPSkillCatalog(skills []CPSkill) map[string]controlplane.Skill {
	out := make(map[string]controlplane.Skill, len(skills))
	for _, s := range skills {
		out[s.Key] = s.Control()
	}
	return out
}

// Control converts a stored skill to its control-plane view.
func (s CPSkill) Control() controlplane.Skill {
	return controlplane.Skill{
		ID: s.ID, Key: s.Key, Name: s.Name, Description: s.Description, Category: s.Category,
		Stage: s.Stage, RiskLevel: s.RiskLevel, RequiredPermissions: s.RequiredPermissions,
		ToolNames: s.ToolNames, ExternalSideEffect: s.ExternalSideEffect,
		RequiresApproval: s.RequiresApproval, Builtin: s.Builtin, Status: s.Status,
	}
}

// Control converts a stored agent to its control-plane view.
func (a CPAgent) Control() controlplane.Agent {
	return controlplane.Agent{
		ID: a.ID, Key: a.Key, Name: a.Name, Status: a.Status, Autonomy: a.Autonomy,
		Permissions: a.Permissions, Skills: a.Skills, Guardrails: a.Guardrails,
	}
}

// Control converts a stored team to its control-plane view.
func (t CPTeam) Control() controlplane.Team {
	members := make([]controlplane.TeamMember, 0, len(t.Members))
	for _, m := range t.Members {
		members = append(members, controlplane.TeamMember{
			AgentID: m.AgentID, Role: m.Role, Stage: m.Stage, HandoffRule: m.HandoffRule, Position: m.Position,
		})
	}
	return controlplane.Team{
		ID: t.ID, Key: t.Key, Name: t.Name, Status: t.Status, OrchestrationMode: t.OrchestrationMode,
		Permissions: t.Permissions, Guardrails: t.Guardrails, Members: members,
	}
}

// CPState is a consistent snapshot of the control-plane read model.
type CPState struct {
	Skills           []CPSkill
	SkillByKey       map[string]CPSkill
	ControlSkills    map[string]controlplane.Skill
	Agents           []CPAgent
	AgentByID        map[string]CPAgent
	ControlAgents    map[string]controlplane.Agent
	AgentViews       []CPAgentView
	AgentViewByID    map[string]CPAgentView
	SkillViews       []CPSkillView
	Teams            []CPTeam
	TeamByID         map[string]CPTeam
	ControlTeams     map[string]controlplane.Team
	TeamViews        []CPTeamView
	TeamViewByID     map[string]CPTeamView
	Workflows        []CPWorkflow
	WorkflowByID     map[string]CPWorkflow
	WorkflowViews    []CPWorkflowView
	WorkflowViewByID map[string]CPWorkflowView
}

// BuildAgentViews evaluates every agent against the skill catalog.
func BuildAgentViews(agents []CPAgent, controlSkills map[string]controlplane.Skill) ([]CPAgentView, map[string]CPAgentView) {
	views := make([]CPAgentView, 0, len(agents))
	byID := make(map[string]CPAgentView, len(agents))
	for _, agent := range agents {
		eval := controlplane.EvaluateAgent(agent.Control(), controlSkills)
		view := CPAgentView{
			CPAgent: agent, EffectivePermissions: eval.EffectivePermissions,
			SkillDetails: eval.Skills, EffectiveSkills: eval.EffectiveSkills, Issues: eval.Issues,
		}
		if view.EffectivePermissions == nil {
			view.EffectivePermissions = []string{}
		}
		if view.SkillDetails == nil {
			view.SkillDetails = []controlplane.SkillAssessment{}
		}
		if view.EffectiveSkills == nil {
			view.EffectiveSkills = []string{}
		}
		if view.Issues == nil {
			view.Issues = []string{}
		}
		views = append(views, view)
		byID[view.ID] = view
	}
	return views, byID
}

// BuildTeamViews evaluates every team against the agent and skill catalogs.
func BuildTeamViews(teams []CPTeam, controlAgents map[string]controlplane.Agent, controlSkills map[string]controlplane.Skill) ([]CPTeamView, map[string]CPTeamView) {
	views := make([]CPTeamView, 0, len(teams))
	byID := make(map[string]CPTeamView, len(teams))
	for _, team := range teams {
		eval := controlplane.EvaluateTeam(team.Control(), controlAgents, controlSkills)
		members := make([]CPTeamMemberView, 0, len(eval.Members))
		for _, m := range eval.Members {
			issues := m.Issues
			if issues == nil {
				issues = []string{}
			}
			skills := m.EffectiveSkills
			if skills == nil {
				skills = []string{}
			}
			scoped := m.ScopedPermissions
			if scoped == nil {
				scoped = []string{}
			}
			members = append(members, CPTeamMemberView{
				AgentID: m.AgentID, AgentKey: m.AgentKey, AgentName: m.AgentName,
				AgentStatus: m.AgentStatus, AgentAutonomy: m.AgentAutonomy,
				Role: m.Role, Stage: m.Stage, HandoffRule: m.HandoffRule, Position: m.Position,
				ScopedPermissions: scoped, EffectiveSkills: skills, Issues: issues,
			})
		}
		issues := eval.Issues
		if issues == nil {
			issues = []string{}
		}
		eff := eval.EffectivePermissions
		if eff == nil {
			eff = []string{}
		}
		view := CPTeamView{
			ID: team.ID, Key: team.Key, Name: team.Name, Description: team.Description, Goal: team.Goal,
			OrchestrationMode: team.OrchestrationMode, Status: team.Status, Permissions: team.Permissions,
			Guardrails: team.Guardrails, Members: members, EffectivePermissions: eff, Issues: issues,
			CreatedBy: team.CreatedBy, UpdatedBy: team.UpdatedBy, CreatedAt: team.CreatedAt, UpdatedAt: team.UpdatedAt,
		}
		views = append(views, view)
		byID[view.ID] = view
	}
	return views, byID
}

// BuildWorkflowIssues computes publish-check findings for a workflow.
func BuildWorkflowIssues(wf CPWorkflow, agentViews map[string]CPAgentView, teamViews map[string]CPTeamView, skills []CPSkill) []CPWorkflowIssue {
	issues := []CPWorkflowIssue{}
	add := func(blockID, severity, msg string) {
		issues = append(issues, CPWorkflowIssue{BlockID: blockID, Severity: severity, Message: msg})
	}
	skillStage := make(map[string]string, len(skills))
	for _, s := range skills {
		skillStage[s.Key] = s.Stage
	}
	if len(wf.Blocks) == 0 {
		add("", "error", "Workflow has no blocks")
	}
	seen := map[string]bool{}
	for _, block := range wf.Blocks {
		switch {
		case block.ID == "":
			add("", "error", "Block is missing an id")
		case seen[block.ID]:
			add(block.ID, "error", "Duplicate block id: "+block.ID)
		}
		seen[block.ID] = true
		if _, ok := controlplane.LookupBlockType(block.Type); !ok {
			add(block.ID, "error", "Unknown block type: "+block.Type)
			continue
		}
		switch block.Type {
		case "stage":
			if _, ok := controlplane.LookupStage(block.Stage); !ok {
				add(block.ID, "error", "Stage block has an unknown stage: "+block.Stage)
			}
		case "gate":
			if block.Stage != "" {
				if _, ok := controlplane.LookupStage(block.Stage); !ok {
					add(block.ID, "error", "Approval gate has an unknown stage: "+block.Stage)
				}
			}
		case "agent":
			if _, ok := controlplane.LookupStage(block.Stage); !ok {
				add(block.ID, "error", "Agent block needs a valid stage")
			}
			av, ok := agentViews[block.AgentID]
			if !ok {
				add(block.ID, "error", "Agent block references an agent that no longer exists")
				break
			}
			if av.Status != "active" {
				add(block.ID, "error", fmt.Sprintf("Agent %s is not active (status: %s)", av.Name, av.Status))
			}
			covered := false
			for _, detail := range av.SkillDetails {
				if detail.Satisfied && detail.Stage == block.Stage {
					covered = true
					break
				}
			}
			if !covered {
				add(block.ID, "error", fmt.Sprintf("Agent %s has no satisfied skill for stage %s", av.Name, block.Stage))
			}
			if av.Autonomy == "execute_auto" {
				add(block.ID, "warning", fmt.Sprintf("Agent %s can execute automatically; confirm the guardrail waiver is intended", av.Name))
			}
		case "team":
			if _, ok := controlplane.LookupStage(block.Stage); !ok {
				add(block.ID, "error", "Team block needs a valid stage")
			}
			tv, ok := teamViews[block.TeamID]
			if !ok {
				add(block.ID, "error", "Team block references a team that no longer exists")
				break
			}
			if tv.Status != "active" {
				add(block.ID, "error", fmt.Sprintf("Team %s is not active (status: %s)", tv.Name, tv.Status))
			}
			covered := false
			for _, member := range tv.Members {
				if member.AgentStatus != "active" {
					continue
				}
				for _, key := range member.EffectiveSkills {
					if skillStage[key] == block.Stage {
						covered = true
					}
				}
			}
			if !covered {
				add(block.ID, "error", fmt.Sprintf("Team %s has no active member with a satisfied skill for stage %s", tv.Name, block.Stage))
			}
		}
		if (block.Type == "agent" || block.Type == "team") && block.Stage == "execute" && !block.ApprovalGate {
			add(block.ID, "warning", "Execute block has no approval gate; runtime guardrails still gate external actions")
		}
	}
	return issues
}

// LoadCPState loads the complete control-plane read model.
func LoadCPState(ctx context.Context, q CPDB) (*CPState, error) {
	skills, err := LoadCPSkills(ctx, q)
	if err != nil {
		return nil, err
	}
	agents, err := LoadCPAgents(ctx, q)
	if err != nil {
		return nil, err
	}
	teams, err := LoadCPTeams(ctx, q)
	if err != nil {
		return nil, err
	}
	workflows, err := LoadCPWorkflows(ctx, q)
	if err != nil {
		return nil, err
	}
	state := &CPState{
		Skills: skills, SkillByKey: map[string]CPSkill{}, ControlSkills: CPSkillCatalog(skills),
		Agents: agents, AgentByID: map[string]CPAgent{}, ControlAgents: map[string]controlplane.Agent{},
		Teams: teams, TeamByID: map[string]CPTeam{}, ControlTeams: map[string]controlplane.Team{},
		Workflows: workflows, WorkflowByID: map[string]CPWorkflow{},
		WorkflowViewByID: map[string]CPWorkflowView{},
	}
	for _, s := range skills {
		state.SkillByKey[s.Key] = s
	}
	for _, a := range agents {
		state.AgentByID[a.ID] = a
		state.ControlAgents[a.ID] = a.Control()
	}
	for _, t := range teams {
		state.TeamByID[t.ID] = t
		state.ControlTeams[t.ID] = t.Control()
	}
	state.AgentViews, state.AgentViewByID = BuildAgentViews(agents, state.ControlSkills)
	state.TeamViews, state.TeamViewByID = BuildTeamViews(teams, state.ControlAgents, state.ControlSkills)
	state.SkillViews = make([]CPSkillView, 0, len(skills))
	for _, s := range skills {
		count := 0
		for _, a := range agents {
			for _, key := range a.Skills {
				if key == s.Key {
					count++
					break
				}
			}
		}
		state.SkillViews = append(state.SkillViews, CPSkillView{CPSkill: s, StageLabel: controlplane.StageLabel(s.Stage), AgentCount: count})
	}
	state.WorkflowViews = make([]CPWorkflowView, 0, len(workflows))
	for _, wf := range workflows {
		state.WorkflowByID[wf.ID] = wf
		issues := BuildWorkflowIssues(wf, state.AgentViewByID, state.TeamViewByID, skills)
		view := CPWorkflowView{CPWorkflow: wf, Issues: issues, BlockCount: len(wf.Blocks)}
		state.WorkflowViews = append(state.WorkflowViews, view)
		state.WorkflowViewByID[wf.ID] = view
	}
	return state, nil
}

// IsNoRows reports whether an error is sql.ErrNoRows.
func IsNoRows(err error) bool { return errors.Is(err, sql.ErrNoRows) }
