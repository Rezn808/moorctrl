package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/moorctl/moorctl/internal/controlplane"
	"github.com/moorctl/moorctl/internal/store"
)

// handleCPCreateAgent creates a draft AI agent. When workflow_id is given (and
// add_to_workflow is not false) the agent is also appended to that workflow as
// a new agent block in a new draft version.
func (s *Server) handleCPCreateAgent(w http.ResponseWriter, r *http.Request) {
	actx := authFrom(r.Context())
	eff, op, claims := actx.eff, operatorFor(actx), actx.claims
	var p cpAgentPayload
	if !decodeCPJSON(w, r, &p, 64<<10) {
		return
	}
	if p.Name == nil {
		writeCPError(w, cpBadRequest("name is required"))
		return
	}
	blockRequested, err := cpWantsWorkflowBlock(p.AddToWorkflow, p.WorkflowID)
	if err != nil {
		writeCPError(w, err)
		return
	}
	ctx := r.Context()
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		writeCPError(w, err)
		return
	}
	defer func() { _ = tx.Rollback() }()

	state, err := store.LoadCPState(ctx, tx)
	if err != nil {
		writeCPError(w, err)
		return
	}
	now := time.Now().UTC()
	agent := store.CPAgent{
		Status: "draft", Autonomy: "suggest", Permissions: []string{}, Skills: []string{},
		Guardrails: controlplane.DefaultGuardrails(), CreatedAt: now, UpdatedAt: now,
	}
	if err := cpApplyAgentPayload(&agent, p, state.SkillByKey); err != nil {
		writeCPError(w, err)
		return
	}
	if err := cpValidateAgentState(agent, state.SkillByKey, false); err != nil {
		writeCPError(w, err)
		return
	}
	if err := checkCPPermissionsGrantable(eff, agent.Permissions); err != nil {
		writeCPError(w, err)
		return
	}
	if err := cpCheckAgentSecurity(op, nil, agent); err != nil {
		writeCPError(w, err)
		return
	}
	if err := cpCheckAutonomyEscalation(eff, nil, agent); err != nil {
		writeCPError(w, err)
		return
	}
	key, err := cpResolveCreateKey(ctx, tx, "agent_definitions", "key", p.Key, agent.Name, "agent")
	if err != nil {
		writeCPError(w, err)
		return
	}
	agent.Key = key

	permsJSON, _ := json.Marshal(agent.Permissions)
	skillsJSON, _ := json.Marshal(agent.Skills)
	guardJSON, _ := json.Marshal(agent.Guardrails)
	org, oerr := store.OrgIDFrom(ctx)
	if oerr != nil {
		writeCPError(w, oerr)
		return
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO agent_definitions
		(org_id, key, name, description, role, instructions, model, status, autonomy, permissions, skills, guardrails, created_by, updated_by, created_at, updated_at)
		VALUES ($14,$1,$2,$3,$4,$5,$6,$7,$8,$9::jsonb,$10::jsonb,$11::jsonb,$12,$12,$13,$13)
		RETURNING id::text, created_at, updated_at`,
		agent.Key, agent.Name, agent.Description, agent.Role, agent.Instructions, agent.Model, agent.Status, agent.Autonomy,
		string(permsJSON), string(skillsJSON), string(guardJSON), claims.UserID, now, org).Scan(&agent.ID, &agent.CreatedAt, &agent.UpdatedAt)
	if err != nil {
		writeCPError(w, cpMapUniqueErr(err, "An agent with this key already exists"))
		return
	}

	var workflowBefore, workflowAfter *store.CPWorkflow
	if blockRequested {
		stage, err := cpAgentBlockStage(agent, p.BlockStage, state.SkillByKey)
		if err != nil {
			writeCPError(w, err)
			return
		}
		label := strings.TrimSpace(valueOrEmpty(p.BlockLabel))
		if label == "" {
			label = agent.Name
		}
		block := store.CPWorkflowBlock{
			Type: "agent", Label: label, Stage: stage, AgentID: agent.ID,
			ApprovalGate: stage == "execute", OnFailure: "stop",
		}
		before, after, _, err := cpAppendBlockTx(ctx, tx, strings.TrimSpace(*p.WorkflowID), block, nil, strings.TrimSpace(valueOrEmpty(p.ChangeNote)), claims.UserID)
		if err != nil {
			writeCPError(w, err)
			return
		}
		workflowBefore, workflowAfter = &before, &after
	}
	if err := tx.Commit(); err != nil {
		writeCPError(w, err)
		return
	}

	s.cpAudit(r, claims, "control.agent.create", "agent_definition", agent.ID, nil, cpAuditAgent(agent), "")
	if workflowBefore != nil {
		s.cpAudit(r, claims, "control.workflow.block.add", "agent_workflow", workflowAfter.ID,
			cpAuditWorkflow(*workflowBefore), cpAuditWorkflow(*workflowAfter), "Agent "+agent.Name+" added as workflow block")
	}
	next, err := store.LoadCPState(ctx, s.st.DB)
	if err != nil {
		writeCPError(w, err)
		return
	}
	resp := map[string]any{"agent": next.AgentViewByID[agent.ID]}
	if workflowAfter != nil {
		resp["workflow"] = next.WorkflowViewByID[workflowAfter.ID]
	} else {
		resp["workflow"] = nil
	}
	writeJSON(w, http.StatusCreated, resp)
}

// handleCPUpdateAgent applies a partial update to an existing agent.
func (s *Server) handleCPUpdateAgent(w http.ResponseWriter, r *http.Request) {
	actx := authFrom(r.Context())
	eff, op, claims := actx.eff, operatorFor(actx), actx.claims
	id, ok := cpPathUUID(w, r, "id")
	if !ok {
		return
	}
	var p cpAgentPayload
	if !decodeCPJSON(w, r, &p, 64<<10) {
		return
	}
	if p.Key != nil {
		writeCPError(w, cpBadRequest("Agent key cannot be changed"))
		return
	}
	if p.WorkflowID != nil || p.AddToWorkflow != nil || p.BlockStage != nil || p.BlockLabel != nil {
		writeCPError(w, cpBadRequest("Workflow blocks can only be added when creating an agent or from Workflows"))
		return
	}
	ctx := r.Context()
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		writeCPError(w, err)
		return
	}
	defer func() { _ = tx.Rollback() }()

	state, err := store.LoadCPState(ctx, tx)
	if err != nil {
		writeCPError(w, err)
		return
	}
	existing, found := state.AgentByID[id]
	if !found {
		writeCPError(w, cpNotFound("Agent not found"))
		return
	}
	if existing.Status == "archived" {
		writeCPError(w, cpConflict("Archived agents cannot be modified"))
		return
	}
	next := cpCloneAgent(existing)
	if err := cpApplyAgentPayload(&next, p, state.SkillByKey); err != nil {
		writeCPError(w, err)
		return
	}
	if existing.Status == "active" {
		if err := cpValidateAgentState(next, state.SkillByKey, true); err != nil {
			writeCPError(w, err)
			return
		}
	} else if err := cpValidateAgentState(next, state.SkillByKey, false); err != nil {
		writeCPError(w, err)
		return
	}
	if err := checkCPPermissionsGrantable(eff, cpChangedKeys(next.Permissions, existing.Permissions)); err != nil {
		writeCPError(w, err)
		return
	}
	if err := cpCheckAgentSecurity(op, &existing, next); err != nil {
		writeCPError(w, err)
		return
	}
	if err := cpCheckAutonomyEscalation(eff, &existing, next); err != nil {
		writeCPError(w, err)
		return
	}
	if next.Status == "active" {
		if err := cpCheckActiveSuperAdminRule(op, next); err != nil {
			writeCPError(w, err)
			return
		}
	}

	permsJSON, _ := json.Marshal(next.Permissions)
	skillsJSON, _ := json.Marshal(next.Skills)
	guardJSON, _ := json.Marshal(next.Guardrails)
	_, err = tx.ExecContext(ctx, `UPDATE agent_definitions SET
		name=$2, description=$3, role=$4, instructions=$5, model=$6, autonomy=$7,
		permissions=$8::jsonb, skills=$9::jsonb, guardrails=$10::jsonb, updated_by=$11, updated_at=NOW()
		WHERE id=$1`,
		id, next.Name, next.Description, next.Role, next.Instructions, next.Model, next.Autonomy,
		string(permsJSON), string(skillsJSON), string(guardJSON), claims.UserID)
	if err != nil {
		writeCPError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		writeCPError(w, err)
		return
	}
	s.cpAudit(r, claims, "control.agent.update", "agent_definition", id, cpAuditAgent(existing), cpAuditAgent(next), "")
	reloaded, err := store.LoadCPState(ctx, s.st.DB)
	if err != nil {
		writeCPError(w, err)
		return
	}
	writeOK(w, map[string]any{"agent": reloaded.AgentViewByID[id]})
}

// handleCPSetAgentStatus moves an agent through draft → active ⇄ paused →
// archived. Activation runs every invariant again, fail closed.
func (s *Server) handleCPSetAgentStatus(w http.ResponseWriter, r *http.Request) {
	actx := authFrom(r.Context())
	eff, op, claims := actx.eff, operatorFor(actx), actx.claims
	id, ok := cpPathUUID(w, r, "id")
	if !ok {
		return
	}
	var req struct {
		Status string `json:"status"`
		Reason string `json:"reason"`
	}
	if !decodeCPJSON(w, r, &req, 8<<10) {
		return
	}
	req.Status = strings.TrimSpace(req.Status)
	req.Reason = strings.TrimSpace(req.Reason)
	if len(req.Reason) > controlplane.MaxNoteLen {
		writeCPError(w, cpBadRequest("reason is too long (max %d characters)", controlplane.MaxNoteLen))
		return
	}
	switch req.Status {
	case "draft", "active", "paused", "archived":
	default:
		writeCPError(w, cpBadRequest("status must be draft, active, paused or archived"))
		return
	}
	ctx := r.Context()
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		writeCPError(w, err)
		return
	}
	defer func() { _ = tx.Rollback() }()
	state, err := store.LoadCPState(ctx, tx)
	if err != nil {
		writeCPError(w, err)
		return
	}
	existing, found := state.AgentByID[id]
	if !found {
		writeCPError(w, cpNotFound("Agent not found"))
		return
	}
	if existing.Status == req.Status {
		writeOK(w, map[string]any{"agent": state.AgentViewByID[id], "unchanged": true})
		return
	}
	if !cpValidStatusTransition(existing.Status, req.Status) {
		writeCPError(w, cpConflict("Invalid status transition from %s to %s", existing.Status, req.Status))
		return
	}
	if req.Status == "active" {
		if err := cpValidateAgentState(existing, state.SkillByKey, true); err != nil {
			writeCPError(w, err)
			return
		}
		if err := checkCPPermissionsGrantable(eff, existing.Permissions); err != nil {
			writeCPError(w, err)
			return
		}
		if err := cpCheckActiveSuperAdminRule(op, existing); err != nil {
			writeCPError(w, err)
			return
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE agent_definitions SET status=$2, updated_by=$3, updated_at=NOW() WHERE id=$1`,
		id, req.Status, claims.UserID); err != nil {
		writeCPError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		writeCPError(w, err)
		return
	}
	s.cpAudit(r, claims, "control.agent.status", "agent_definition", id,
		map[string]any{"status": existing.Status}, map[string]any{"status": req.Status}, req.Reason)
	reloaded, err := store.LoadCPState(ctx, s.st.DB)
	if err != nil {
		writeCPError(w, err)
		return
	}
	writeOK(w, map[string]any{"agent": reloaded.AgentViewByID[id]})
}

// ── Skill handlers ──────────────────────────────────────────────────────────

// handleCPCreateSkill registers a custom skill validated against the AI
// permission catalog and the registered runtime tools.
func (s *Server) handleCPCreateSkill(w http.ResponseWriter, r *http.Request) {
	actx := authFrom(r.Context())
	eff, claims := actx.eff, actx.claims
	var p cpSkillPayload
	if !decodeCPJSON(w, r, &p, 32<<10) {
		return
	}
	if p.Name == nil {
		writeCPError(w, cpBadRequest("name is required"))
		return
	}
	ctx := r.Context()
	skill := store.CPSkill{Status: "active", Builtin: false, RequiredPermissions: []string{}, ToolNames: []string{}}
	dynamicToolNames, _ := s.toolConn.ToolNames(ctx)
	if err := cpApplySkillPayload(&skill, p, true, dynamicToolNames...); err != nil {
		writeCPError(w, err)
		return
	}
	if err := checkCPPermissionsGrantable(eff, skill.RequiredPermissions); err != nil {
		writeCPError(w, err)
		return
	}
	key, err := cpResolveCreateKey(ctx, s.st.DB, "agent_skills", "key", p.Key, skill.Name, "skill")
	if err != nil {
		writeCPError(w, err)
		return
	}
	skill.Key = key
	permsJSON, _ := json.Marshal(skill.RequiredPermissions)
	toolsJSON, _ := json.Marshal(skill.ToolNames)
	org, oerr := store.OrgIDFrom(ctx)
	if oerr != nil {
		writeCPError(w, oerr)
		return
	}
	err = s.st.DB.QueryRowContext(ctx, `INSERT INTO agent_skills
		(org_id, key, name, description, category, stage, risk_level, required_permissions, tool_names, external_side_effect, requires_approval, builtin, status, created_by)
		VALUES ($13,$1,$2,$3,$4,$5,$6,$7::jsonb,$8::jsonb,$9,$10,FALSE,$11,$12)
		RETURNING id::text, created_at, updated_at`,
		skill.Key, skill.Name, skill.Description, skill.Category, skill.Stage, skill.RiskLevel,
		string(permsJSON), string(toolsJSON), skill.ExternalSideEffect, skill.RequiresApproval, skill.Status, claims.UserID, org).
		Scan(&skill.ID, &skill.CreatedAt, &skill.UpdatedAt)
	if err != nil {
		writeCPError(w, cpMapUniqueErr(err, "A skill with this key already exists"))
		return
	}
	s.cpAudit(r, claims, "control.skill.create", "agent_skill", skill.ID, nil, cpAuditSkill(skill), "")
	state, err := store.LoadCPState(ctx, s.st.DB)
	if err != nil {
		writeCPError(w, err)
		return
	}
	var view any
	for _, sv := range state.SkillViews {
		if sv.ID == skill.ID {
			view = sv
		}
	}
	writeJSON(w, http.StatusCreated, map[string]any{"skill": view})
}

// handleCPUpdateSkill edits a custom skill, or enables/disables a built-in
// skill. Skill changes that would break an active agent are rejected.
func (s *Server) handleCPUpdateSkill(w http.ResponseWriter, r *http.Request) {
	actx := authFrom(r.Context())
	eff, claims := actx.eff, actx.claims
	id, ok := cpPathUUID(w, r, "id")
	if !ok {
		return
	}
	var p cpSkillPayload
	if !decodeCPJSON(w, r, &p, 32<<10) {
		return
	}
	if p.Key != nil {
		writeCPError(w, cpBadRequest("Skill key cannot be changed"))
		return
	}
	ctx := r.Context()
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		writeCPError(w, err)
		return
	}
	defer func() { _ = tx.Rollback() }()
	state, err := store.LoadCPState(ctx, tx)
	if err != nil {
		writeCPError(w, err)
		return
	}
	var existing *store.CPSkill
	for i := range state.Skills {
		if state.Skills[i].ID == id {
			existing = &state.Skills[i]
			break
		}
	}
	if existing == nil {
		writeCPError(w, cpNotFound("Skill not found"))
		return
	}
	next := *existing
	if existing.Builtin {
		// Built-in skills keep their definition; only status may change.
		if p.Name != nil || p.Description != nil || p.Category != nil || p.Stage != nil || p.RiskLevel != nil ||
			p.RequiredPermissions != nil || p.ToolNames != nil || p.ExternalSideEffect != nil || p.RequiresApproval != nil {
			writeCPError(w, cpBadRequest("Built-in skills only allow enabling or disabling status"))
			return
		}
		if p.Status != nil {
			status := strings.TrimSpace(*p.Status)
			if status != "active" && status != "disabled" {
				writeCPError(w, cpBadRequest("status must be active or disabled"))
				return
			}
			next.Status = status
		}
	} else {
		dynamicToolNames, _ := s.toolConn.ToolNames(r.Context())
		if err := cpApplySkillPayload(&next, p, false, dynamicToolNames...); err != nil {
			writeCPError(w, err)
			return
		}
	}
	// Newly added required permissions must be grantable by this operator.
	if added := cpChangedKeys(next.RequiredPermissions, existing.RequiredPermissions); len(added) > 0 {
		if err := checkCPPermissionsGrantable(eff, added); err != nil {
			writeCPError(w, err)
			return
		}
	}
	// Reject changes that leave an attached agent unable to run a skill it
	// already relies on.
	skillChanged := next.Stage != existing.Stage || next.Status != existing.Status || len(cpChangedKeys(existing.RequiredPermissions, next.RequiredPermissions)) > 0
	if skillChanged {
		for _, agent := range state.Agents {
			if agent.Status != "active" {
				continue
			}
			attached := false
			for _, key := range agent.Skills {
				if key == next.Key {
					attached = true
					break
				}
			}
			if !attached {
				continue
			}
			if next.Status != "active" {
				writeCPError(w, cpConflict("Skill is attached to active agent %s; pause or detach it first", agent.Name))
				return
			}
			if missing := controlplane.Missing(next.RequiredPermissions, agent.Permissions); len(missing) > 0 {
				writeCPError(w, cpConflict("Change would break active agent %s: missing AI permissions %s", agent.Name, strings.Join(missing, ", ")))
				return
			}
		}
	}
	permsJSON, _ := json.Marshal(next.RequiredPermissions)
	toolsJSON, _ := json.Marshal(next.ToolNames)
	if _, err := tx.ExecContext(ctx, `UPDATE agent_skills SET
		name=$2, description=$3, category=$4, stage=$5, risk_level=$6, required_permissions=$7::jsonb,
		tool_names=$8::jsonb, requires_approval=$9, status=$10, updated_at=NOW()
		WHERE id=$1`,
		id, next.Name, next.Description, next.Category, next.Stage, next.RiskLevel,
		string(permsJSON), string(toolsJSON), next.RequiresApproval, next.Status); err != nil {
		writeCPError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		writeCPError(w, err)
		return
	}
	s.cpAudit(r, claims, "control.skill.update", "agent_skill", id, cpAuditSkill(*existing), cpAuditSkill(next), "")
	reloaded, err := store.LoadCPState(ctx, s.st.DB)
	if err != nil {
		writeCPError(w, err)
		return
	}
	var view any
	for _, sv := range reloaded.SkillViews {
		if sv.ID == id {
			view = sv
		}
	}
	writeOK(w, map[string]any{"skill": view})
}
