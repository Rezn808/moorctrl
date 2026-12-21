package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/moorctl/moorctl/internal/controlplane"
	"github.com/moorctl/moorctl/internal/store"
)

// handleCPCreateTeam creates a draft AI team and optionally appends it to a
// workflow as a new team block.
func (s *Server) handleCPCreateTeam(w http.ResponseWriter, r *http.Request) {
	actx := authFrom(r.Context())
	eff, op, claims := actx.eff, operatorFor(actx), actx.claims
	var p cpTeamPayload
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
	team := store.CPTeam{
		Status: "draft", OrchestrationMode: "sequential", Permissions: []string{},
		Guardrails: controlplane.DefaultGuardrails(), Members: []store.CPTeamMember{},
		CreatedAt: now, UpdatedAt: now,
	}
	if err := cpApplyTeamPayload(&team, p, state); err != nil {
		writeCPError(w, err)
		return
	}
	if err := checkCPPermissionsGrantable(eff, team.Permissions); err != nil {
		writeCPError(w, err)
		return
	}
	if !team.Guardrails.RequireHumanApproval && !op.IsSuperAdmin {
		writeCPError(w, cpForbidden("Super-admin approval is required to waive human approval in guardrails"))
		return
	}
	key, err := cpResolveCreateKey(ctx, tx, "agent_teams", "key", p.Key, team.Name, "team")
	if err != nil {
		writeCPError(w, err)
		return
	}
	team.Key = key
	permsJSON, _ := json.Marshal(team.Permissions)
	guardJSON, _ := json.Marshal(team.Guardrails)
	org, oerr := store.OrgIDFrom(ctx)
	if oerr != nil {
		writeCPError(w, oerr)
		return
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO agent_teams
		(org_id, key, name, description, goal, orchestration_mode, status, permissions, guardrails, created_by, updated_by, created_at, updated_at)
		VALUES ($11,$1,$2,$3,$4,$5,$6,$7::jsonb,$8::jsonb,$9,$9,$10,$10) RETURNING id::text, created_at, updated_at`,
		team.Key, team.Name, team.Description, team.Goal, team.OrchestrationMode, team.Status,
		string(permsJSON), string(guardJSON), claims.UserID, now, org).Scan(&team.ID, &team.CreatedAt, &team.UpdatedAt)
	if err != nil {
		writeCPError(w, cpMapUniqueErr(err, "A team with this key already exists"))
		return
	}
	if err := cpInsertTeamMembers(ctx, tx, team.ID, team.Members); err != nil {
		writeCPError(w, err)
		return
	}

	var workflowBefore, workflowAfter *store.CPWorkflow
	var addedBlock store.CPWorkflowBlock
	if blockRequested {
		stage, err := cpTeamBlockStage(team, p.BlockStage, state)
		if err != nil {
			writeCPError(w, err)
			return
		}
		label := strings.TrimSpace(valueOrEmpty(p.BlockLabel))
		if label == "" {
			label = team.Name
		}
		block := store.CPWorkflowBlock{
			Type: "team", Label: label, Stage: stage, TeamID: team.ID,
			ApprovalGate: stage == "execute", OnFailure: "stop",
		}
		before, after, added, err := cpAppendBlockTx(ctx, tx, strings.TrimSpace(*p.WorkflowID), block, nil, strings.TrimSpace(valueOrEmpty(p.ChangeNote)), claims.UserID)
		if err != nil {
			writeCPError(w, err)
			return
		}
		workflowBefore, workflowAfter, addedBlock = &before, &after, added
	}
	if err := tx.Commit(); err != nil {
		writeCPError(w, err)
		return
	}
	s.cpAudit(r, claims, "control.team.create", "agent_team", team.ID, nil, cpAuditTeam(team), "")
	if workflowBefore != nil {
		reason := fmt.Sprintf("Team %s added as workflow block %s", team.Name, addedBlock.ID)
		s.cpAudit(r, claims, "control.workflow.block.add", "agent_workflow", workflowAfter.ID,
			cpAuditWorkflow(*workflowBefore), cpAuditWorkflow(*workflowAfter), reason)
	}
	reloaded, err := store.LoadCPState(ctx, s.st.DB)
	if err != nil {
		writeCPError(w, err)
		return
	}
	resp := map[string]any{"team": reloaded.TeamViewByID[team.ID]}
	if workflowAfter != nil {
		resp["workflow"] = reloaded.WorkflowViewByID[workflowAfter.ID]
		resp["block"] = addedBlock
	} else {
		resp["workflow"] = nil
	}
	writeJSON(w, http.StatusCreated, resp)
}

// handleCPUpdateTeam applies a partial update, including the full member list
// when members are supplied.
func (s *Server) handleCPUpdateTeam(w http.ResponseWriter, r *http.Request) {
	actx := authFrom(r.Context())
	eff, op, claims := actx.eff, operatorFor(actx), actx.claims
	id, ok := cpPathUUID(w, r, "id")
	if !ok {
		return
	}
	var p cpTeamPayload
	if !decodeCPJSON(w, r, &p, 64<<10) {
		return
	}
	if p.Key != nil {
		writeCPError(w, cpBadRequest("Team key cannot be changed"))
		return
	}
	if p.WorkflowID != nil || p.AddToWorkflow != nil || p.BlockStage != nil || p.BlockLabel != nil {
		writeCPError(w, cpBadRequest("Workflow blocks can only be added when creating a team or from Workflows"))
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
	existing, found := state.TeamByID[id]
	if !found {
		writeCPError(w, cpNotFound("Team not found"))
		return
	}
	if existing.Status == "archived" {
		writeCPError(w, cpConflict("Archived teams cannot be modified"))
		return
	}
	next := cpCloneTeam(existing)
	if err := cpApplyTeamPayload(&next, p, state); err != nil {
		writeCPError(w, err)
		return
	}
	if existing.Status == "active" {
		if err := cpValidateTeamForActivation(next, state); err != nil {
			writeCPError(w, err)
			return
		}
	}
	if err := checkCPPermissionsGrantable(eff, cpChangedKeys(next.Permissions, existing.Permissions)); err != nil {
		writeCPError(w, err)
		return
	}
	if next.Status == "active" {
		if err := checkCPPermissionsGrantable(eff, cpCollectTeamScopePermissions(next, state)); err != nil {
			writeCPError(w, err)
			return
		}
	}
	if !next.Guardrails.RequireHumanApproval && existing.Guardrails.RequireHumanApproval && !op.IsSuperAdmin {
		writeCPError(w, cpForbidden("Super-admin approval is required to waive human approval in guardrails"))
		return
	}
	if existing.Status == "active" && !next.Guardrails.RequireHumanApproval && !op.IsSuperAdmin {
		writeCPError(w, cpForbidden("Super-admin approval is required to modify an active team that waives human approval"))
		return
	}
	permsJSON, _ := json.Marshal(next.Permissions)
	guardJSON, _ := json.Marshal(next.Guardrails)
	if _, err := tx.ExecContext(ctx, `UPDATE agent_teams SET
		name=$2, description=$3, goal=$4, orchestration_mode=$5, permissions=$6::jsonb,
		guardrails=$7::jsonb, updated_by=$8, updated_at=NOW() WHERE id=$1`,
		id, next.Name, next.Description, next.Goal, next.OrchestrationMode, string(permsJSON), string(guardJSON), claims.UserID); err != nil {
		writeCPError(w, err)
		return
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM agent_team_members WHERE team_id=$1`, id); err != nil {
		writeCPError(w, err)
		return
	}
	if err := cpInsertTeamMembers(ctx, tx, id, next.Members); err != nil {
		writeCPError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		writeCPError(w, err)
		return
	}
	s.cpAudit(r, claims, "control.team.update", "agent_team", id, cpAuditTeam(existing), cpAuditTeam(next), "")
	reloaded, err := store.LoadCPState(ctx, s.st.DB)
	if err != nil {
		writeCPError(w, err)
		return
	}
	writeOK(w, map[string]any{"team": reloaded.TeamViewByID[id]})
}

// handleCPSetTeamStatus moves a team through draft → active ⇄ paused →
// archived. Activation requires active members with satisfied skills.
func (s *Server) handleCPSetTeamStatus(w http.ResponseWriter, r *http.Request) {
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
	existing, found := state.TeamByID[id]
	if !found {
		writeCPError(w, cpNotFound("Team not found"))
		return
	}
	if existing.Status == req.Status {
		writeOK(w, map[string]any{"team": state.TeamViewByID[id], "unchanged": true})
		return
	}
	if !cpValidStatusTransition(existing.Status, req.Status) {
		writeCPError(w, cpConflict("Invalid status transition from %s to %s", existing.Status, req.Status))
		return
	}
	if req.Status == "active" {
		if err := cpValidateTeamForActivation(existing, state); err != nil {
			writeCPError(w, err)
			return
		}
		if err := checkCPPermissionsGrantable(eff, cpCollectTeamScopePermissions(existing, state)); err != nil {
			writeCPError(w, err)
			return
		}
		if !existing.Guardrails.RequireHumanApproval && !op.IsSuperAdmin {
			writeCPError(w, cpForbidden("Super-admin approval is required to activate a team that waives human approval"))
			return
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE agent_teams SET status=$2, updated_by=$3, updated_at=NOW() WHERE id=$1`,
		id, req.Status, claims.UserID); err != nil {
		writeCPError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		writeCPError(w, err)
		return
	}
	s.cpAudit(r, claims, "control.team.status", "agent_team", id,
		map[string]any{"status": existing.Status}, map[string]any{"status": req.Status}, req.Reason)
	reloaded, err := store.LoadCPState(ctx, s.st.DB)
	if err != nil {
		writeCPError(w, err)
		return
	}
	writeOK(w, map[string]any{"team": reloaded.TeamViewByID[id]})
}

// ── Workflow handlers ───────────────────────────────────────────────────────

// handleCPCreateWorkflow creates a draft workflow. By default it starts from
// the canonical 11-stage pipeline; pass start_canonical=false for a blank
// workflow or supply explicit blocks.
func (s *Server) handleCPCreateWorkflow(w http.ResponseWriter, r *http.Request) {
	actx := authFrom(r.Context())
	claims := actx.claims
	var p cpWorkflowCreatePayload
	if !decodeCPJSON(w, r, &p, 128<<10) {
		return
	}
	if p.Name == nil {
		writeCPError(w, cpBadRequest("name is required"))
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
	wf := store.CPWorkflow{Status: "draft", Version: 1, Blocks: []store.CPWorkflowBlock{}}
	if err := cpSetString(&wf.Name, p.Name, "name", 100, true); err != nil {
		writeCPError(w, err)
		return
	}
	if err := cpSetString(&wf.Description, p.Description, "description", controlplane.MaxDescriptionLen, false); err != nil {
		writeCPError(w, err)
		return
	}
	changeNote := strings.TrimSpace(valueOrEmpty(p.ChangeNote))
	if len(changeNote) > controlplane.MaxNoteLen {
		writeCPError(w, cpBadRequest("change_note is too long (max %d characters)", controlplane.MaxNoteLen))
		return
	}
	switch {
	case p.Blocks != nil:
		blocks, err := cpNormalizeBlocks(*p.Blocks, state)
		if err != nil {
			writeCPError(w, err)
			return
		}
		wf.Blocks = blocks
	case p.StartCanonical == nil || *p.StartCanonical:
		wf.Blocks = cpCanonicalBlocks()
	}
	key, err := cpResolveCreateKey(ctx, tx, "agent_workflows", "key", p.Key, wf.Name, "workflow")
	if err != nil {
		writeCPError(w, err)
		return
	}
	wf.Key = key
	blocksJSON, _ := json.Marshal(wf.Blocks)
	org, oerr := store.OrgIDFrom(ctx)
	if oerr != nil {
		writeCPError(w, oerr)
		return
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO agent_workflows
		(org_id, key, name, description, status, builtin, version, blocks, created_by, updated_by)
		VALUES ($6,$1,$2,$3,'draft',FALSE,1,$4::jsonb,$5,$5) RETURNING id::text, created_at, updated_at`,
		wf.Key, wf.Name, wf.Description, string(blocksJSON), claims.UserID, org).Scan(&wf.ID, &wf.CreatedAt, &wf.UpdatedAt)
	if err != nil {
		writeCPError(w, cpMapUniqueErr(err, "A workflow with this key already exists"))
		return
	}
	if changeNote == "" {
		changeNote = "Initial version"
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO agent_workflow_versions
		(org_id, workflow_id, version, name, description, blocks, status, change_note, created_by)
		VALUES ($7,$1,1,$2,$3,$4::jsonb,'draft',$5,$6)`,
		wf.ID, wf.Name, wf.Description, string(blocksJSON), changeNote, claims.UserID, org); err != nil {
		writeCPError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		writeCPError(w, err)
		return
	}
	after := cpAuditWorkflow(wf)
	after["change_note"] = changeNote
	s.cpAudit(r, claims, "control.workflow.create", "agent_workflow", wf.ID, nil, after, "")
	reloaded, err := store.LoadCPState(ctx, s.st.DB)
	if err != nil {
		writeCPError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"workflow": reloaded.WorkflowViewByID[wf.ID]})
}

// handleCPUpdateWorkflow saves a new workflow version. Editing a published
// workflow moves it to draft (pending publish) while keeping published_version.
func (s *Server) handleCPUpdateWorkflow(w http.ResponseWriter, r *http.Request) {
	actx := authFrom(r.Context())
	claims := actx.claims
	id, ok := cpPathUUID(w, r, "id")
	if !ok {
		return
	}
	var p cpWorkflowUpdatePayload
	if !decodeCPJSON(w, r, &p, 128<<10) {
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
	before, err := store.LockCPWorkflow(ctx, tx, id)
	if errors.Is(err, sql.ErrNoRows) {
		writeCPError(w, cpNotFound("Workflow not found"))
		return
	}
	if err != nil {
		writeCPError(w, err)
		return
	}
	if before.Status == "archived" {
		writeCPError(w, cpConflict("Archived workflows cannot be modified"))
		return
	}
	next := before
	if err := cpSetString(&next.Name, p.Name, "name", 100, true); err != nil {
		writeCPError(w, err)
		return
	}
	if err := cpSetString(&next.Description, p.Description, "description", controlplane.MaxDescriptionLen, false); err != nil {
		writeCPError(w, err)
		return
	}
	if p.Blocks != nil {
		blocks, err := cpNormalizeBlocks(*p.Blocks, state)
		if err != nil {
			writeCPError(w, err)
			return
		}
		next.Blocks = blocks
	}
	changeNote := strings.TrimSpace(valueOrEmpty(p.ChangeNote))
	if len(changeNote) > controlplane.MaxNoteLen {
		writeCPError(w, cpBadRequest("change_note is too long (max %d characters)", controlplane.MaxNoteLen))
		return
	}
	next.Version = before.Version + 1
	if next.Status == "published" {
		next.Status = "draft"
	}
	blocksJSON, _ := json.Marshal(next.Blocks)
	if err := tx.QueryRowContext(ctx, `UPDATE agent_workflows SET name=$2, description=$3, blocks=$4::jsonb,
		version=$5, status=$6, updated_by=$7, updated_at=NOW() WHERE id=$1 RETURNING updated_at`,
		id, next.Name, next.Description, string(blocksJSON), next.Version, next.Status, claims.UserID).Scan(&next.UpdatedAt); err != nil {
		writeCPError(w, err)
		return
	}
	if changeNote == "" {
		changeNote = fmt.Sprintf("Saved version %d", next.Version)
	}
	org, oerr := store.OrgIDFrom(ctx)
	if oerr != nil {
		writeCPError(w, oerr)
		return
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO agent_workflow_versions
		(org_id, workflow_id, version, name, description, blocks, status, change_note, created_by)
		VALUES ($8,$1,$2,$3,$4,$5::jsonb,'draft',$6,$7)`,
		id, next.Version, next.Name, next.Description, string(blocksJSON), changeNote, claims.UserID, org); err != nil {
		writeCPError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		writeCPError(w, err)
		return
	}
	after := cpAuditWorkflow(next)
	after["change_note"] = changeNote
	s.cpAudit(r, claims, "control.workflow.update", "agent_workflow", id, cpAuditWorkflow(before), after, "")
	reloaded, err := store.LoadCPState(ctx, s.st.DB)
	if err != nil {
		writeCPError(w, err)
		return
	}
	writeOK(w, map[string]any{"workflow": reloaded.WorkflowViewByID[id]})
}

// handleCPAddWorkflowBlock adds one stage, agent, team or approval-gate block
// to a workflow, producing a new draft version.
func (s *Server) handleCPAddWorkflowBlock(w http.ResponseWriter, r *http.Request) {
	actx := authFrom(r.Context())
	claims := actx.claims
	id, ok := cpPathUUID(w, r, "id")
	if !ok {
		return
	}
	var p cpBlockPayload
	if !decodeCPJSON(w, r, &p, 32<<10) {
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
	block, err := cpNormalizeBlockPayload(p, state)
	if err != nil {
		writeCPError(w, err)
		return
	}
	var position *int
	if p.Position != nil {
		pos := *p.Position
		if pos < 0 || pos > controlplane.MaxWorkflowBlocks {
			writeCPError(w, cpBadRequest("position is out of range"))
			return
		}
		position = &pos
	}
	before, after, added, err := cpAppendBlockTx(ctx, tx, id, block, position, strings.TrimSpace(valueOrEmpty(p.ChangeNote)), claims.UserID)
	if err != nil {
		writeCPError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		writeCPError(w, err)
		return
	}
	s.cpAudit(r, claims, "control.workflow.block.add", "agent_workflow", id,
		cpAuditWorkflow(before), cpAuditWorkflow(after), "Added block "+added.ID)
	reloaded, err := store.LoadCPState(ctx, s.st.DB)
	if err != nil {
		writeCPError(w, err)
		return
	}
	writeOK(w, map[string]any{"workflow": reloaded.WorkflowViewByID[id], "block": added})
}

// handleCPPublishWorkflow publishes the current version once every block
// resolves to active agents/teams with satisfied skills for its stage.
func (s *Server) handleCPPublishWorkflow(w http.ResponseWriter, r *http.Request) {
	actx := authFrom(r.Context())
	claims := actx.claims
	id, ok := cpPathUUID(w, r, "id")
	if !ok {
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
	before, err := store.LockCPWorkflow(ctx, tx, id)
	if errors.Is(err, sql.ErrNoRows) {
		writeCPError(w, cpNotFound("Workflow not found"))
		return
	}
	if err != nil {
		writeCPError(w, err)
		return
	}
	if before.Status == "archived" {
		writeCPError(w, cpConflict("Archived workflows cannot be published"))
		return
	}
	issues := store.BuildWorkflowIssues(before, state.AgentViewByID, state.TeamViewByID, state.Skills)
	blocking := make([]store.CPWorkflowIssue, 0)
	for _, issue := range issues {
		if issue.Severity == "error" {
			blocking = append(blocking, issue)
		}
	}
	if len(blocking) > 0 {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error":  "Workflow has blocking issues and cannot be published",
			"issues": blocking,
		})
		return
	}
	if before.Status == "published" && before.PublishedVersion != nil && *before.PublishedVersion == before.Version {
		writeOK(w, map[string]any{"workflow": state.WorkflowViewByID[id], "unchanged": true})
		return
	}
	publishedVersion := before.Version
	after := before
	after.Status = "published"
	after.PublishedVersion = &publishedVersion
	if err := tx.QueryRowContext(ctx, `UPDATE agent_workflows SET status='published', published_version=$2,
		updated_by=$3, updated_at=NOW() WHERE id=$1 RETURNING updated_at`,
		id, publishedVersion, claims.UserID).Scan(&after.UpdatedAt); err != nil {
		writeCPError(w, err)
		return
	}
	if _, err := tx.ExecContext(ctx, `UPDATE agent_workflow_versions SET status='published'
		WHERE workflow_id=$1 AND version=$2`, id, publishedVersion); err != nil {
		writeCPError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		writeCPError(w, err)
		return
	}
	s.cpAudit(r, claims, "control.workflow.publish", "agent_workflow", id,
		cpAuditWorkflow(before), cpAuditWorkflow(after), fmt.Sprintf("Published version %d", publishedVersion))
	reloaded, err := store.LoadCPState(ctx, s.st.DB)
	if err != nil {
		writeCPError(w, err)
		return
	}
	writeOK(w, map[string]any{"workflow": reloaded.WorkflowViewByID[id]})
}
