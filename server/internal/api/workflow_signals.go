package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/moorctl/moorctl/internal/controlplane"
	"github.com/moorctl/moorctl/internal/store"
)

// handleCPUpdateWorkflowSignals saves the Signals tab configuration (daily
// quota plus enabled/tracked state for every catalog signal) for one workflow.
// It is an operational configuration change: the workflow block version is
// not bumped, but the change is audited as control.workflow.signals.update.
func (s *Server) handleCPUpdateWorkflowSignals(w http.ResponseWriter, r *http.Request) {
	actx := authFrom(r.Context())
	claims := actx.claims
	id, ok := cpPathUUID(w, r, "id")
	if !ok {
		return
	}
	if _, err := uuid.Parse(id); err != nil {
		writeCPError(w, cpBadRequest("Invalid id"))
		return
	}
	var req struct {
		SignalsConfig json.RawMessage `json:"signals_config"`
	}
	if !decodeCPJSON(w, r, &req, 64<<10) {
		return
	}
	if len(strings.TrimSpace(string(req.SignalsConfig))) == 0 {
		writeCPError(w, cpBadRequest("signals_config is required"))
		return
	}
	cfg, err := controlplane.NormalizeSignalsConfig(req.SignalsConfig)
	if err != nil {
		writeCPError(w, cpBadRequest("%s", err.Error()))
		return
	}
	normRaw, err := json.Marshal(cfg)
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
	before, err := store.LockCPWorkflow(ctx, tx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeCPError(w, cpNotFound("Workflow not found"))
			return
		}
		writeCPError(w, err)
		return
	}
	if before.Status == "archived" {
		writeCPError(w, cpConflict("Archived workflows cannot be modified"))
		return
	}
	org, oerr := store.OrgIDFrom(ctx)
	if oerr != nil {
		writeCPError(w, oerr)
		return
	}
	var updatedAt time.Time
	if err := tx.QueryRowContext(ctx, `UPDATE agent_workflows
		SET signals_config = $3::jsonb, updated_at = NOW(), updated_by = $4
		WHERE id = $1 AND org_id = $2 RETURNING updated_at`,
		id, org, string(normRaw), claims.UserID).Scan(&updatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeCPError(w, cpNotFound("Workflow not found"))
			return
		}
		writeCPError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		writeCPError(w, err)
		return
	}
	after := before
	after.SignalsConfig = json.RawMessage(normRaw)
	after.UpdatedAt = updatedAt
	s.cpAudit(r, claims, "control.workflow.signals.update", "agent_workflow", id,
		cpAuditWorkflow(before), cpAuditWorkflow(after), "")
	state, err := store.LoadCPState(ctx, s.st.DB)
	if err != nil {
		writeCPError(w, err)
		return
	}
	writeOK(w, map[string]any{"workflow": state.WorkflowViewByID[id]})
}

// handleCPGetWorkflowSignalTelemetry returns last-7-days event counts for the
// instrumented workflow signals in the current organization. Planned signals
// are absent from the map and render as "—" in the console.
func (s *Server) handleCPGetWorkflowSignalTelemetry(w http.ResponseWriter, r *http.Request) {
	id, ok := cpPathUUID(w, r, "id")
	if !ok {
		return
	}
	if _, err := uuid.Parse(id); err != nil {
		writeCPError(w, cpBadRequest("Invalid id"))
		return
	}
	ctx := r.Context()
	org, oerr := store.OrgIDFrom(ctx)
	if oerr != nil {
		writeCPError(w, oerr)
		return
	}
	var exists bool
	if err := s.st.DB.QueryRowContext(ctx,
		`SELECT EXISTS(SELECT 1 FROM agent_workflows WHERE id = $1 AND org_id = $2)`, id, org).Scan(&exists); err != nil {
		writeCPError(w, err)
		return
	}
	if !exists {
		writeCPError(w, cpNotFound("Workflow not found"))
		return
	}
	toolNames, terr := s.toolConn.ToolNames(ctx)
	if terr != nil {
		toolNames = nil
	}
	telemetry, err := s.st.WorkflowSignalTelemetry(ctx, toolNames)
	if err != nil {
		writeCPError(w, err)
		return
	}
	writeOK(w, map[string]any{"telemetry": telemetry})
}
