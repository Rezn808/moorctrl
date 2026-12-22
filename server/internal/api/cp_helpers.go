package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/gorilla/mux"

	"github.com/moorctl/moorctl/internal/access"
	"github.com/moorctl/moorctl/internal/auth"
	"github.com/moorctl/moorctl/internal/controlplane"
	"github.com/moorctl/moorctl/internal/store"
)

// ── Errors ──────────────────────────────────────────────────────────────────

// cpError carries an HTTP status alongside a client-safe message.
type cpError struct {
	status int
	msg    string
}

func (e *cpError) Error() string { return e.msg }

func cpBadRequest(format string, args ...any) error {
	return &cpError{status: http.StatusBadRequest, msg: fmt.Sprintf(format, args...)}
}
func cpForbidden(format string, args ...any) error {
	return &cpError{status: http.StatusForbidden, msg: fmt.Sprintf(format, args...)}
}
func cpNotFound(format string, args ...any) error {
	return &cpError{status: http.StatusNotFound, msg: fmt.Sprintf(format, args...)}
}
func cpConflict(format string, args ...any) error {
	return &cpError{status: http.StatusConflict, msg: fmt.Sprintf(format, args...)}
}

func writeCPError(w http.ResponseWriter, err error) {
	var ce *cpError
	if errors.As(err, &ce) {
		writeErr(w, ce.status, ce.msg)
		return
	}
	log.Printf("[control-plane] unexpected error: %v", err)
	writeErr(w, http.StatusInternalServerError, "Control plane operation failed")
}

// ── Payloads ────────────────────────────────────────────────────────────────

type cpGuardrailsPayload struct {
	RequireHumanApproval *bool     `json:"require_human_approval"`
	AllowedChannels      *[]string `json:"allowed_channels"`
	MaxActionsPerDay     *int      `json:"max_actions_per_day"`
}

type cpAgentPayload struct {
	Key           *string              `json:"key"`
	Name          *string              `json:"name"`
	Description   *string              `json:"description"`
	Role          *string              `json:"role"`
	Instructions  *string              `json:"instructions"`
	Model         *string              `json:"model"`
	Autonomy      *string              `json:"autonomy"`
	Permissions   *[]string            `json:"permissions"`
	Skills        *[]string            `json:"skills"`
	Guardrails    *cpGuardrailsPayload `json:"guardrails"`
	WorkflowID    *string              `json:"workflow_id"`
	AddToWorkflow *bool                `json:"add_to_workflow"`
	BlockStage    *string              `json:"block_stage"`
	BlockLabel    *string              `json:"block_label"`
	ChangeNote    *string              `json:"change_note"`
}

type cpSkillPayload struct {
	Key                 *string   `json:"key"`
	Name                *string   `json:"name"`
	Description         *string   `json:"description"`
	Category            *string   `json:"category"`
	Stage               *string   `json:"stage"`
	RiskLevel           *string   `json:"risk_level"`
	RequiredPermissions *[]string `json:"required_permissions"`
	ToolNames           *[]string `json:"tool_names"`
	ExternalSideEffect  *bool     `json:"external_side_effect"`
	RequiresApproval    *bool     `json:"requires_approval"`
	Status              *string   `json:"status"`
}

type cpTeamMemberPayload struct {
	AgentID     string `json:"agent_id"`
	Role        string `json:"role"`
	Stage       string `json:"stage"`
	HandoffRule string `json:"handoff_rule"`
}

type cpTeamPayload struct {
	Key               *string                `json:"key"`
	Name              *string                `json:"name"`
	Description       *string                `json:"description"`
	Goal              *string                `json:"goal"`
	OrchestrationMode *string                `json:"orchestration_mode"`
	Permissions       *[]string              `json:"permissions"`
	Guardrails        *cpGuardrailsPayload   `json:"guardrails"`
	Members           *[]cpTeamMemberPayload `json:"members"`
	WorkflowID        *string                `json:"workflow_id"`
	AddToWorkflow     *bool                  `json:"add_to_workflow"`
	BlockStage        *string                `json:"block_stage"`
	BlockLabel        *string                `json:"block_label"`
	ChangeNote        *string                `json:"change_note"`
}

type cpBlockPayload struct {
	ID           *string  `json:"id"`
	Type         string   `json:"type"`
	Stage        *string  `json:"stage"`
	AgentID      *string  `json:"agent_id"`
	TeamID       *string  `json:"team_id"`
	Label        *string  `json:"label"`
	ApprovalGate *bool    `json:"approval_gate"`
	OnFailure    *string  `json:"on_failure"`
	Note         *string  `json:"note"`
	X            *float64 `json:"x"`
	Y            *float64 `json:"y"`
	Position     *int     `json:"position"`
	ChangeNote   *string  `json:"change_note"`
}

type cpWorkflowCreatePayload struct {
	Key            *string           `json:"key"`
	Name           *string           `json:"name"`
	Description    *string           `json:"description"`
	StartCanonical *bool             `json:"start_canonical"`
	Blocks         *[]cpBlockPayload `json:"blocks"`
	ChangeNote     *string           `json:"change_note"`
}

type cpWorkflowUpdatePayload struct {
	Name        *string           `json:"name"`
	Description *string           `json:"description"`
	Blocks      *[]cpBlockPayload `json:"blocks"`
	ChangeNote  *string           `json:"change_note"`
}

// ── Decode & small helpers ──────────────────────────────────────────────────

func decodeCPJSON(w http.ResponseWriter, r *http.Request, dst any, max int64) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, max))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		writeCPError(w, cpBadRequest("Invalid request body"))
		return false
	}
	return true
}

func cpPathUUID(w http.ResponseWriter, r *http.Request, key string) (string, bool) {
	id, err := uuid.Parse(strings.TrimSpace(mux.Vars(r)[key]))
	if err != nil {
		writeCPError(w, cpBadRequest("Invalid %s", key))
		return "", false
	}
	return id.String(), true
}

func valueOrEmpty(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func cpApplyGuardrails(base controlplane.Guardrails, p *cpGuardrailsPayload) (controlplane.Guardrails, error) {
	out := base
	if p != nil {
		if p.RequireHumanApproval != nil {
			out.RequireHumanApproval = *p.RequireHumanApproval
		}
		if p.AllowedChannels != nil {
			out.AllowedChannels = append([]string{}, (*p.AllowedChannels)...)
		}
		if p.MaxActionsPerDay != nil {
			out.MaxActionsPerDay = *p.MaxActionsPerDay
		}
	}
	norm, err := controlplane.NormalizeGuardrails(out)
	if err != nil {
		return controlplane.Guardrails{}, cpBadRequest("%s", err.Error())
	}
	return norm, nil
}

func cpResolveCreateKey(ctx context.Context, q store.CPDB, table, column string, explicit *string, name, label string) (string, error) {
	if explicit != nil && strings.TrimSpace(*explicit) != "" {
		key, err := cpNormalizeKey(*explicit, name)
		if err != nil {
			return "", err
		}
		exists, err := cpKeyExists(ctx, q, table, column, key, "")
		if err != nil {
			return "", err
		}
		if exists {
			return "", cpConflict("A %s with this key already exists", label)
		}
		return key, nil
	}
	base, err := cpNormalizeKey("", name)
	if err != nil {
		return "", err
	}
	return cpAllocateKey(ctx, q, table, column, base)
}

func cpMapUniqueErr(err error, msg string) error {
	if err == nil {
		return nil
	}
	lower := strings.ToLower(err.Error())
	if strings.Contains(lower, "duplicate key") || strings.Contains(lower, "unique constraint") {
		return cpConflict("%s", msg)
	}
	return err
}

func cpChangedKeys(next, previous []string) []string {
	have := map[string]bool{}
	for _, key := range previous {
		have[key] = true
	}
	out := []string{}
	for _, key := range next {
		if !have[key] {
			out = append(out, key)
		}
	}
	return out
}

func cpCloneAgent(a store.CPAgent) store.CPAgent {
	out := a
	out.Permissions = append([]string{}, a.Permissions...)
	out.Skills = append([]string{}, a.Skills...)
	out.Guardrails.AllowedChannels = append([]string{}, a.Guardrails.AllowedChannels...)
	return out
}

func cpCloneTeam(t store.CPTeam) store.CPTeam {
	out := t
	out.Permissions = append([]string{}, t.Permissions...)
	out.Guardrails.AllowedChannels = append([]string{}, t.Guardrails.AllowedChannels...)
	out.Members = append([]store.CPTeamMember{}, t.Members...)
	return out
}

// ── Audit ───────────────────────────────────────────────────────────────────

func cpAuditAgent(a store.CPAgent) map[string]any {
	return map[string]any{
		"key": a.Key, "name": a.Name, "role": a.Role, "status": a.Status, "autonomy": a.Autonomy,
		"permissions": a.Permissions, "skills": a.Skills, "guardrails": a.Guardrails, "model": a.Model,
	}
}

func cpAuditSkill(s store.CPSkill) map[string]any {
	return map[string]any{
		"key": s.Key, "name": s.Name, "stage": s.Stage, "risk_level": s.RiskLevel,
		"required_permissions": s.RequiredPermissions, "tool_names": s.ToolNames,
		"external_side_effect": s.ExternalSideEffect, "requires_approval": s.RequiresApproval,
		"builtin": s.Builtin, "status": s.Status,
	}
}

func cpAuditTeam(t store.CPTeam) map[string]any {
	members := make([]map[string]any, 0, len(t.Members))
	for _, m := range t.Members {
		members = append(members, map[string]any{
			"agent_id": m.AgentID, "role": m.Role, "stage": m.Stage,
			"handoff_rule": m.HandoffRule, "position": m.Position,
		})
	}
	return map[string]any{
		"key": t.Key, "name": t.Name, "status": t.Status, "orchestration_mode": t.OrchestrationMode,
		"permissions": t.Permissions, "guardrails": t.Guardrails, "members": members,
	}
}

func cpAuditWorkflow(wf store.CPWorkflow) map[string]any {
	var published any
	if wf.PublishedVersion != nil {
		published = *wf.PublishedVersion
	}
	return map[string]any{
		"key": wf.Key, "name": wf.Name, "status": wf.Status, "version": wf.Version,
		"published_version": published, "blocks": wf.Blocks,
		"signals_config": json.RawMessage(controlplane.EnsureSignalsConfig(wf.SignalsConfig)), "change_note": "",
	}
}

func (s *Server) cpAudit(r *http.Request, claims *auth.Claims, action, targetType, targetID string, before, after any, reason string) {
	if claims == nil {
		return
	}
	s.rec.Audit(r.Context(), claims.UserID, claims.Email, action, targetType, targetID, before, after, "", reason)
}

func cpValidStatusTransition(from, to string) bool {
	switch from {
	case "draft":
		return to == "active" || to == "archived"
	case "active":
		return to == "paused" || to == "archived"
	case "paused":
		return to == "active" || to == "archived"
	}
	return false
}

// ── Agent validation ────────────────────────────────────────────────────────

func cpApplyAgentPayload(a *store.CPAgent, p cpAgentPayload, registered map[string]store.CPSkill) error {
	if err := cpSetString(&a.Name, p.Name, "name", controlplane.MaxNameLen, true); err != nil {
		return err
	}
	if err := cpSetString(&a.Description, p.Description, "description", controlplane.MaxDescriptionLen, false); err != nil {
		return err
	}
	if err := cpSetString(&a.Role, p.Role, "role", controlplane.MaxRoleLen, false); err != nil {
		return err
	}
	if err := cpSetString(&a.Instructions, p.Instructions, "instructions", controlplane.MaxInstructionsLen, false); err != nil {
		return err
	}
	if err := cpSetString(&a.Model, p.Model, "model", controlplane.MaxModelLen, false); err != nil {
		return err
	}
	if a.Model != "" && !cpModelPattern.MatchString(a.Model) {
		return cpBadRequest("model must be a model identifier using letters, digits, dot, dash, colon or slash")
	}
	if p.Autonomy != nil {
		v := strings.TrimSpace(*p.Autonomy)
		if _, ok := controlplane.LookupAutonomy(v); !ok {
			return cpBadRequest("Unknown autonomy level: %s", v)
		}
		a.Autonomy = v
	}
	if p.Permissions != nil {
		norm, err := controlplane.NormalizePermissionKeys(*p.Permissions)
		if err != nil {
			return cpBadRequest("%s", err.Error())
		}
		a.Permissions = norm
	}
	if p.Skills != nil {
		keys, _, err := cpNormalizeSkillsForAttach(*p.Skills, registered)
		if err != nil {
			return err
		}
		a.Skills = keys
	}
	if p.Guardrails != nil {
		g, err := cpApplyGuardrails(a.Guardrails, p.Guardrails)
		if err != nil {
			return err
		}
		a.Guardrails = g
	}
	return nil
}

func cpValidateAgentState(a store.CPAgent, registered map[string]store.CPSkill, forActivation bool) error {
	if _, ok := controlplane.LookupAutonomy(a.Autonomy); !ok {
		return cpBadRequest("Unknown autonomy level: %s", a.Autonomy)
	}
	if controlplane.IsExecuteAutonomy(a.Autonomy) && !controlplane.HasExecutionPermission(a.Permissions) {
		return cpBadRequest("Autonomy %s requires an execution AI permission (ai:message.send, ai:content.publish or ai:workflow.execute)", a.Autonomy)
	}
	if a.Autonomy == "execute_auto" && a.Guardrails.RequireHumanApproval {
		return cpBadRequest("Autonomy execute_auto requires require_human_approval=false in guardrails")
	}
	attached := make([]store.CPSkill, 0, len(a.Skills))
	for _, key := range a.Skills {
		sk, ok := registered[key]
		if !ok {
			return cpBadRequest("Unknown skill: %s", key)
		}
		if forActivation && sk.Status != "active" {
			return cpBadRequest("Skill %s is disabled; detach it or enable the skill before activation", sk.Key)
		}
		if !forActivation && sk.Status != "active" {
			continue
		}
		attached = append(attached, sk)
	}
	if err := cpCheckSkillsSatisfied(attached, a.Permissions); err != nil {
		return err
	}
	if forActivation && len(a.Skills) == 0 {
		return cpBadRequest("Agent needs at least one attached skill before activation")
	}
	return nil
}

func cpCheckAgentSecurity(op cpOperator, existing *store.CPAgent, next store.CPAgent) error {
	if op.IsSuperAdmin {
		return nil
	}
	if next.Autonomy == "execute_auto" && (existing == nil || existing.Autonomy != "execute_auto") {
		return cpForbidden("Super-admin approval is required to enable execute_auto autonomy")
	}
	if !next.Guardrails.RequireHumanApproval {
		waivedBefore := existing != nil && !existing.Guardrails.RequireHumanApproval
		if !waivedBefore {
			return cpForbidden("Super-admin approval is required to waive human approval in guardrails")
		}
	}
	return nil
}

// cpCheckAutonomyEscalation stops a delegated operator from moving an agent
// into an execution autonomy unless they can grant one of its execution
// permissions themselves.
func cpCheckAutonomyEscalation(eff access.Effective, existing *store.CPAgent, next store.CPAgent) error {
	if eff.IsSuperAdmin || !controlplane.IsExecuteAutonomy(next.Autonomy) {
		return nil
	}
	if existing != nil && existing.Autonomy == next.Autonomy {
		return nil
	}
	for _, key := range next.Permissions {
		if !controlplane.IsExecutionPermission(key) {
			continue
		}
		if perm, ok := controlplane.LookupAIPermission(key); ok && eff.CanGrantAIPermission(perm.Requires) {
			return nil
		}
	}
	return cpForbidden("Changing autonomy to %s requires operator console access to an execution permission", next.Autonomy)
}

func cpCheckActiveSuperAdminRule(op cpOperator, a store.CPAgent) error {
	if op.IsSuperAdmin {
		return nil
	}
	if a.Autonomy == "execute_auto" || !a.Guardrails.RequireHumanApproval {
		return cpForbidden("Super-admin approval is required to activate or modify an active agent that can execute automatically or waive human approval")
	}
	return nil
}

func cpWantsWorkflowBlock(addTo *bool, workflowID *string) (bool, error) {
	if addTo != nil && !*addTo {
		return false, nil
	}
	if addTo != nil && *addTo {
		if workflowID == nil || strings.TrimSpace(*workflowID) == "" {
			return false, cpBadRequest("workflow_id is required when add_to_workflow is true")
		}
		return true, nil
	}
	if workflowID != nil && strings.TrimSpace(*workflowID) != "" {
		return true, nil
	}
	return false, nil
}

func cpAgentBlockStage(agent store.CPAgent, requested *string, registered map[string]store.CPSkill) (string, error) {
	stage := strings.TrimSpace(valueOrEmpty(requested))
	if stage == "" {
		for _, key := range agent.Skills {
			if sk, ok := registered[key]; ok {
				stage = sk.Stage
				break
			}
		}
	}
	if _, ok := controlplane.LookupStage(stage); !ok {
		return "", cpBadRequest("block_stage is required to add an agent block (the agent has no attached skill to infer a stage from)")
	}
	return stage, nil
}

// ── Skill validation ────────────────────────────────────────────────────────

func cpApplySkillPayload(s *store.CPSkill, p cpSkillPayload, isCreate bool, extraToolNames ...string) error {
	if err := cpSetString(&s.Name, p.Name, "name", controlplane.MaxNameLen, true); err != nil {
		return err
	}
	if err := cpSetString(&s.Description, p.Description, "description", controlplane.MaxDescriptionLen, false); err != nil {
		return err
	}
	if err := cpSetString(&s.Category, p.Category, "category", 60, false); err != nil {
		return err
	}
	if s.Category == "" {
		s.Category = "General"
	}
	if p.Stage != nil {
		stage := strings.TrimSpace(*p.Stage)
		if _, ok := controlplane.LookupStage(stage); !ok {
			return cpBadRequest("Unknown workflow stage: %s", stage)
		}
		s.Stage = stage
	}
	if s.Stage == "" {
		return cpBadRequest("stage is required")
	}
	if p.RiskLevel != nil {
		risk := strings.TrimSpace(*p.RiskLevel)
		if !controlplane.ValidRiskLevel(risk) {
			return cpBadRequest("risk_level must be low, medium, high or critical")
		}
		s.RiskLevel = risk
	}
	if s.RiskLevel == "" {
		s.RiskLevel = "low"
	}
	if p.RequiredPermissions != nil {
		norm, err := controlplane.NormalizePermissionKeys(*p.RequiredPermissions)
		if err != nil {
			return cpBadRequest("%s", err.Error())
		}
		if len(norm) == 0 {
			return cpBadRequest("A skill must require at least one AI permission")
		}
		s.RequiredPermissions = norm
	}
	if len(s.RequiredPermissions) == 0 {
		return cpBadRequest("A skill must require at least one AI permission")
	}
	if p.ToolNames != nil {
		norm, err := controlplane.NormalizeToolNamesWith(*p.ToolNames, extraToolNames...)
		if err != nil {
			return cpBadRequest("%s", err.Error())
		}
		s.ToolNames = norm
	}
	if p.RequiresApproval != nil {
		s.RequiresApproval = *p.RequiresApproval
	}
	if isCreate {
		if p.ExternalSideEffect != nil {
			s.ExternalSideEffect = *p.ExternalSideEffect
		}
	} else if p.ExternalSideEffect != nil {
		return cpBadRequest("external_side_effect cannot be changed after creation")
	}
	if p.Status != nil {
		status := strings.TrimSpace(*p.Status)
		if status != "active" && status != "disabled" {
			return cpBadRequest("status must be active or disabled")
		}
		s.Status = status
	}
	return nil
}

// ── Team validation ─────────────────────────────────────────────────────────

func cpNormalizeTeamMembers(raw []cpTeamMemberPayload, state *store.CPState) ([]store.CPTeamMember, error) {
	if len(raw) > controlplane.MaxTeamMembers {
		return nil, cpBadRequest("A team can have at most %d members", controlplane.MaxTeamMembers)
	}
	out := make([]store.CPTeamMember, 0, len(raw))
	seen := map[string]bool{}
	for i, m := range raw {
		agentID := strings.TrimSpace(m.AgentID)
		if _, err := uuid.Parse(agentID); err != nil {
			return nil, cpBadRequest("members[%d].agent_id is invalid", i)
		}
		agent, ok := state.AgentByID[agentID]
		if !ok {
			return nil, cpBadRequest("members[%d] references an agent that does not exist", i)
		}
		if agent.Status == "archived" {
			return nil, cpBadRequest("Archived agent %s cannot be added to a team", agent.Name)
		}
		if seen[agentID] {
			return nil, cpBadRequest("Agent %s is listed more than once", agent.Name)
		}
		seen[agentID] = true
		role := strings.TrimSpace(m.Role)
		if role == "" {
			role = "specialist"
		}
		if len(role) > controlplane.MaxRoleLen {
			return nil, cpBadRequest("Member role is too long (max %d characters)", controlplane.MaxRoleLen)
		}
		stage := strings.TrimSpace(m.Stage)
		if _, ok := controlplane.LookupStage(stage); !ok {
			return nil, cpBadRequest("Member %s needs a valid workflow stage", agent.Name)
		}
		rule := strings.TrimSpace(m.HandoffRule)
		if len(rule) > controlplane.MaxHandoffRuleLen {
			return nil, cpBadRequest("Member handoff_rule is too long (max %d characters)", controlplane.MaxHandoffRuleLen)
		}
		out = append(out, store.CPTeamMember{AgentID: agentID, Role: role, Stage: stage, HandoffRule: rule, Position: i})
	}
	return out, nil
}

func cpApplyTeamPayload(t *store.CPTeam, p cpTeamPayload, state *store.CPState) error {
	if err := cpSetString(&t.Name, p.Name, "name", controlplane.MaxNameLen, true); err != nil {
		return err
	}
	if err := cpSetString(&t.Description, p.Description, "description", controlplane.MaxDescriptionLen, false); err != nil {
		return err
	}
	if err := cpSetString(&t.Goal, p.Goal, "goal", controlplane.MaxDescriptionLen, false); err != nil {
		return err
	}
	if p.OrchestrationMode != nil {
		mode := strings.TrimSpace(*p.OrchestrationMode)
		if _, ok := controlplane.LookupOrchestrationMode(mode); !ok {
			return cpBadRequest("Unknown orchestration_mode: %s", mode)
		}
		t.OrchestrationMode = mode
	}
	if p.Permissions != nil {
		norm, err := controlplane.NormalizePermissionKeys(*p.Permissions)
		if err != nil {
			return cpBadRequest("%s", err.Error())
		}
		t.Permissions = norm
	}
	if p.Guardrails != nil {
		g, err := cpApplyGuardrails(t.Guardrails, p.Guardrails)
		if err != nil {
			return err
		}
		t.Guardrails = g
	}
	if p.Members != nil {
		members, err := cpNormalizeTeamMembers(*p.Members, state)
		if err != nil {
			return err
		}
		t.Members = members
	}
	return nil
}

func cpCollectTeamScopePermissions(t store.CPTeam, state *store.CPState) []string {
	all := append([]string{}, t.Permissions...)
	for _, m := range t.Members {
		if agent, ok := state.AgentByID[m.AgentID]; ok {
			all = append(all, agent.Permissions...)
		}
	}
	norm, err := controlplane.NormalizePermissionKeys(all)
	if err != nil {
		return all
	}
	return norm
}

func cpValidateTeamForActivation(t store.CPTeam, state *store.CPState) error {
	if len(t.Members) == 0 {
		return cpBadRequest("Team needs at least one member before activation")
	}
	for _, m := range t.Members {
		agent, ok := state.AgentByID[m.AgentID]
		if !ok {
			return cpBadRequest("Team references an agent that no longer exists")
		}
		if agent.Status != "active" {
			return cpBadRequest("Member %s is not active (status: %s); activate it first", agent.Name, agent.Status)
		}
	}
	eval := controlplane.EvaluateTeam(t.Control(), state.ControlAgents, state.ControlSkills)
	if len(eval.EffectivePermissions) == 0 {
		return cpBadRequest("Team has no effective permissions: its ceiling must overlap the permissions its members hold")
	}
	for _, m := range eval.Members {
		if len(m.EffectiveSkills) == 0 {
			return cpBadRequest("Member %s has no satisfied skill inside the team ceiling", m.AgentName)
		}
	}
	return nil
}

func cpTeamBlockStage(t store.CPTeam, requested *string, state *store.CPState) (string, error) {
	stage := strings.TrimSpace(valueOrEmpty(requested))
	if stage == "" {
		for _, m := range t.Members {
			if _, ok := controlplane.LookupStage(m.Stage); ok {
				stage = m.Stage
				break
			}
		}
	}
	if _, ok := controlplane.LookupStage(stage); !ok {
		return "", cpBadRequest("block_stage is required to add a team block (the team has no member stage to infer from)")
	}
	return stage, nil
}

func cpInsertTeamMembers(ctx context.Context, q store.CPDB, teamID string, members []store.CPTeamMember) error {
	org, err := store.OrgIDFrom(ctx)
	if err != nil {
		return err
	}
	for i, m := range members {
		if _, err := q.ExecContext(ctx, `INSERT INTO agent_team_members (org_id, team_id, agent_id, role, stage, handoff_rule, position)
			VALUES ($7,$1,$2,$3,$4,$5,$6)`, teamID, m.AgentID, m.Role, m.Stage, m.HandoffRule, i, org); err != nil {
			return err
		}
	}
	return nil
}

// ── Workflow validation ─────────────────────────────────────────────────────

var cpBlockIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

func cpTruncateLabel(label, fallback string) string {
	label = strings.TrimSpace(label)
	if label == "" {
		label = fallback
	}
	if len(label) > controlplane.MaxBlockLabelLen {
		label = strings.TrimSpace(label[:controlplane.MaxBlockLabelLen])
	}
	if label == "" {
		label = "Block"
	}
	return label
}

func cpCanonicalBlocks() []store.CPWorkflowBlock {
	stages := controlplane.Stages()
	out := make([]store.CPWorkflowBlock, 0, len(stages))
	for _, stage := range stages {
		out = append(out, store.CPWorkflowBlock{
			ID: "stage-" + stage.Key, Type: "stage", Label: stage.Label, Stage: stage.Key,
			ApprovalGate: false, OnFailure: "stop", Note: stage.Description,
		})
	}
	return out
}

// cpNormalizeBlockPayload validates one block payload against the stage, agent
// and team registries. Server-side defaults are fail-closed: execute blocks
// created without an explicit approval_gate default to requiring one.
func cpNormalizeBlockPayload(p cpBlockPayload, state *store.CPState) (store.CPWorkflowBlock, error) {
	b := store.CPWorkflowBlock{Type: strings.ToLower(strings.TrimSpace(p.Type)), OnFailure: "stop"}
	if _, ok := controlplane.LookupBlockType(b.Type); !ok {
		return b, cpBadRequest("Unknown block type: %s", p.Type)
	}
	if p.ID != nil && strings.TrimSpace(*p.ID) != "" {
		rawID := strings.TrimSpace(*p.ID)
		if !cpBlockIDPattern.MatchString(rawID) {
			return b, cpBadRequest("Block id must be 1-64 characters of letters, digits, dot, dash or underscore")
		}
		b.ID = rawID
	} else {
		b.ID = "blk-" + uuid.NewString()
	}
	b.Stage = strings.TrimSpace(valueOrEmpty(p.Stage))
	b.AgentID = strings.TrimSpace(valueOrEmpty(p.AgentID))
	b.TeamID = strings.TrimSpace(valueOrEmpty(p.TeamID))
	b.Label = strings.TrimSpace(valueOrEmpty(p.Label))
	b.Note = strings.TrimSpace(valueOrEmpty(p.Note))
	if p.OnFailure != nil && strings.TrimSpace(*p.OnFailure) != "" {
		b.OnFailure = strings.ToLower(strings.TrimSpace(*p.OnFailure))
	}
	if !controlplane.ValidOnFailure(b.OnFailure) {
		return b, cpBadRequest("on_failure must be stop, continue or escalate")
	}
	if len(b.Label) > controlplane.MaxBlockLabelLen {
		return b, cpBadRequest("Block label is too long (max %d characters)", controlplane.MaxBlockLabelLen)
	}
	if len(b.Note) > controlplane.MaxNoteLen {
		return b, cpBadRequest("Block note is too long (max %d characters)", controlplane.MaxNoteLen)
	}
	if p.X != nil || p.Y != nil {
		if p.X == nil || p.Y == nil {
			return b, cpBadRequest("Block canvas coordinates need both x and y")
		}
		if math.IsNaN(*p.X) || math.IsInf(*p.X, 0) || math.IsNaN(*p.Y) || math.IsInf(*p.Y, 0) ||
			*p.X < -10000 || *p.X > 10000 || *p.Y < -10000 || *p.Y > 10000 {
			return b, cpBadRequest("Block canvas coordinates must be finite numbers between -10000 and 10000")
		}
		x, y := *p.X, *p.Y
		b.X, b.Y = &x, &y
	}
	explicitGate := p.ApprovalGate

	switch b.Type {
	case "stage":
		if _, ok := controlplane.LookupStage(b.Stage); !ok {
			return b, cpBadRequest("Stage block requires a valid stage")
		}
		b.AgentID, b.TeamID = "", ""
		b.Label = cpTruncateLabel(b.Label, controlplane.StageLabel(b.Stage))
		b.ApprovalGate = explicitGate != nil && *explicitGate
	case "gate":
		if b.Stage != "" {
			if _, ok := controlplane.LookupStage(b.Stage); !ok {
				return b, cpBadRequest("Approval gate has an unknown stage: %s", b.Stage)
			}
		}
		b.AgentID, b.TeamID = "", ""
		b.Label = cpTruncateLabel(b.Label, "Approval gate")
		b.ApprovalGate = true
	case "agent":
		if _, ok := controlplane.LookupStage(b.Stage); !ok {
			return b, cpBadRequest("Agent block requires a valid stage")
		}
		if _, err := uuid.Parse(b.AgentID); err != nil {
			return b, cpBadRequest("Agent block requires a valid agent_id")
		}
		agent, ok := state.AgentByID[b.AgentID]
		if !ok {
			return b, cpBadRequest("Agent block references an agent that does not exist")
		}
		b.TeamID = ""
		if b.Label == "" {
			b.Label = fmt.Sprintf("%s · %s", agent.Name, controlplane.StageLabel(b.Stage))
		}
		b.Label = cpTruncateLabel(b.Label, agent.Name)
		if explicitGate != nil {
			b.ApprovalGate = *explicitGate
		} else {
			b.ApprovalGate = b.Stage == "execute"
		}
	case "team":
		if _, ok := controlplane.LookupStage(b.Stage); !ok {
			return b, cpBadRequest("Team block requires a valid stage")
		}
		if _, err := uuid.Parse(b.TeamID); err != nil {
			return b, cpBadRequest("Team block requires a valid team_id")
		}
		team, ok := state.TeamByID[b.TeamID]
		if !ok {
			return b, cpBadRequest("Team block references a team that does not exist")
		}
		b.AgentID = ""
		if b.Label == "" {
			b.Label = fmt.Sprintf("%s · %s", team.Name, controlplane.StageLabel(b.Stage))
		}
		b.Label = cpTruncateLabel(b.Label, team.Name)
		if explicitGate != nil {
			b.ApprovalGate = *explicitGate
		} else {
			b.ApprovalGate = b.Stage == "execute"
		}
	}
	return b, nil
}

func cpNormalizeBlocks(payloads []cpBlockPayload, state *store.CPState) ([]store.CPWorkflowBlock, error) {
	if len(payloads) > controlplane.MaxWorkflowBlocks {
		return nil, cpBadRequest("A workflow can have at most %d blocks", controlplane.MaxWorkflowBlocks)
	}
	out := make([]store.CPWorkflowBlock, 0, len(payloads))
	seen := map[string]bool{}
	for i, payload := range payloads {
		block, err := cpNormalizeBlockPayload(payload, state)
		if err != nil {
			return nil, cpBadRequest("blocks[%d]: %s", i, err.Error())
		}
		if seen[block.ID] {
			return nil, cpBadRequest("Duplicate block id: %s", block.ID)
		}
		seen[block.ID] = true
		out = append(out, block)
	}
	return out, nil
}

// cpAppendBlockTx appends (or inserts) one block into a workflow inside the
// caller's transaction, bumps the workflow version and records a draft version
// snapshot. A published workflow becomes draft (pending publish) after a
// change. It returns the before and after workflow snapshots plus the block.
func cpAppendBlockTx(ctx context.Context, tx store.CPDB, workflowID string, block store.CPWorkflowBlock, position *int, changeNote string, actorID uuid.UUID) (store.CPWorkflow, store.CPWorkflow, store.CPWorkflowBlock, error) {
	if _, err := uuid.Parse(workflowID); err != nil {
		return store.CPWorkflow{}, store.CPWorkflow{}, block, cpBadRequest("Invalid workflow_id")
	}
	if len(strings.TrimSpace(changeNote)) > controlplane.MaxNoteLen {
		return store.CPWorkflow{}, store.CPWorkflow{}, block, cpBadRequest("change_note is too long (max %d characters)", controlplane.MaxNoteLen)
	}
	before, err := store.LockCPWorkflow(ctx, tx, workflowID)
	if errors.Is(err, sql.ErrNoRows) {
		return store.CPWorkflow{}, store.CPWorkflow{}, block, cpNotFound("Workflow not found")
	}
	if err != nil {
		return store.CPWorkflow{}, store.CPWorkflow{}, block, err
	}
	if before.Status == "archived" {
		return store.CPWorkflow{}, store.CPWorkflow{}, block, cpConflict("Archived workflows cannot be modified")
	}
	if len(before.Blocks) >= controlplane.MaxWorkflowBlocks {
		return store.CPWorkflow{}, store.CPWorkflow{}, block, cpBadRequest("A workflow can have at most %d blocks", controlplane.MaxWorkflowBlocks)
	}
	if block.ID == "" {
		block.ID = "blk-" + uuid.NewString()
	}
	for _, existing := range before.Blocks {
		if existing.ID == block.ID {
			return store.CPWorkflow{}, store.CPWorkflow{}, block, cpConflict("Duplicate block id: %s", block.ID)
		}
	}
	if block.OnFailure == "" {
		block.OnFailure = "stop"
	}
	idx := len(before.Blocks)
	if position != nil {
		idx = *position
		if idx < 0 {
			idx = 0
		}
		if idx > len(before.Blocks) {
			idx = len(before.Blocks)
		}
	}
	blocks := make([]store.CPWorkflowBlock, 0, len(before.Blocks)+1)
	blocks = append(blocks, before.Blocks[:idx]...)
	blocks = append(blocks, block)
	blocks = append(blocks, before.Blocks[idx:]...)

	after := before
	after.Blocks = blocks
	after.Version = before.Version + 1
	if after.Status == "published" {
		after.Status = "draft"
	}
	blocksJSON, _ := json.Marshal(blocks)
	if err := tx.QueryRowContext(ctx, `UPDATE agent_workflows SET blocks=$2::jsonb, version=$3, status=$4,
		updated_by=$5, updated_at=NOW() WHERE id=$1 RETURNING updated_at`,
		before.ID, string(blocksJSON), after.Version, after.Status, actorID).Scan(&after.UpdatedAt); err != nil {
		return store.CPWorkflow{}, store.CPWorkflow{}, block, err
	}
	note := strings.TrimSpace(changeNote)
	if note == "" {
		note = "Added block " + block.ID
	}
	org, oerr := store.OrgIDFrom(ctx)
	if oerr != nil {
		return store.CPWorkflow{}, store.CPWorkflow{}, block, oerr
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO agent_workflow_versions
		(org_id, workflow_id, version, name, description, blocks, status, change_note, created_by)
		VALUES ($8,$1,$2,$3,$4,$5::jsonb,'draft',$6,$7)`,
		before.ID, after.Version, after.Name, after.Description, string(blocksJSON), note, actorID, org); err != nil {
		return store.CPWorkflow{}, store.CPWorkflow{}, block, err
	}
	return before, after, block, nil
}

// ── Key & field helpers ─────────────────────────────────────────────────────

var cpKeyPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,79}$`)
var cpModelPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,79}$`)

func cpSlugify(s string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		isAlnum := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
		if isAlnum {
			b.WriteRune(r)
			lastDash = false
			continue
		}
		if !lastDash && b.Len() > 0 {
			b.WriteByte('-')
			lastDash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 64 {
		out = strings.TrimRight(out[:64], "-")
	}
	if out == "" {
		out = "item"
	}
	return out
}

func cpNormalizeKey(raw, fallback string) (string, error) {
	key := strings.ToLower(strings.TrimSpace(raw))
	if key == "" {
		key = cpSlugify(fallback)
	}
	if !cpKeyPattern.MatchString(key) {
		return "", cpBadRequest("Key must be 1-80 characters of lowercase letters, digits, dot, dash or underscore")
	}
	return key, nil
}

func cpKeyExists(ctx context.Context, q store.CPDB, table, column, key, excludeID string) (bool, error) {
	org, err := store.OrgIDFrom(ctx)
	if err != nil {
		return false, err
	}
	// table and column are compile-time constants supplied by callers only.
	query := fmt.Sprintf(`SELECT EXISTS (SELECT 1 FROM %s WHERE org_id = $3 AND lower(%s) = lower($1) AND ($2 = '' OR id::text <> $2))`, table, column)
	var exists bool
	if err := q.QueryRowContext(ctx, query, key, excludeID, org).Scan(&exists); err != nil {
		return false, err
	}
	return exists, nil
}

func cpAllocateKey(ctx context.Context, q store.CPDB, table, column, base string) (string, error) {
	for i := 0; i < 100; i++ {
		candidate := base
		if i > 0 {
			candidate = fmt.Sprintf("%s-%d", base, i+1)
		}
		if len(candidate) > 80 {
			candidate = strings.TrimRight(candidate[:80], "-._")
		}
		exists, err := cpKeyExists(ctx, q, table, column, candidate, "")
		if err != nil {
			return "", err
		}
		if !exists {
			return candidate, nil
		}
	}
	return "", cpConflict("Unable to allocate a unique key; provide an explicit key")
}

func cpSetString(dst *string, p *string, label string, max int, required bool) error {
	if p == nil {
		return nil
	}
	v := strings.TrimSpace(*p)
	if required && v == "" {
		return cpBadRequest("%s is required", label)
	}
	if len(v) > max {
		return cpBadRequest("%s is too long (max %d characters)", label, max)
	}
	*dst = v
	return nil
}

func cpNormalizeSkillsForAttach(raw []string, registered map[string]store.CPSkill) ([]string, []store.CPSkill, error) {
	keys := []string{}
	skills := []store.CPSkill{}
	seen := map[string]bool{}
	for _, r := range raw {
		key := strings.ToLower(strings.TrimSpace(r))
		if key == "" || seen[key] {
			continue
		}
		sk, ok := registered[key]
		if !ok {
			return nil, nil, cpBadRequest("Unknown skill: %s", r)
		}
		if sk.Status != "active" {
			return nil, nil, cpBadRequest("Skill %s is disabled and cannot be attached", sk.Key)
		}
		seen[key] = true
		keys = append(keys, sk.Key)
		skills = append(skills, sk)
	}
	store.SortSkillsForDisplay(skills)
	ordered := make([]string, 0, len(skills))
	for _, s := range skills {
		ordered = append(ordered, s.Key)
	}
	return ordered, skills, nil
}

func cpCheckSkillsSatisfied(skills []store.CPSkill, permissions []string) error {
	for _, sk := range skills {
		missing := controlplane.Missing(sk.RequiredPermissions, permissions)
		if len(missing) > 0 {
			return cpBadRequest("Skill %s requires AI permissions that are not granted: %s", sk.Key, strings.Join(missing, ", "))
		}
	}
	return nil
}
