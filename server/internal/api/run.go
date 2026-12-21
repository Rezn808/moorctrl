package api

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/moorctl/moorctl/internal/agent"
)

// handleRunAgent executes an active agent (optionally inside a team) through
// the built-in runtime using the selected provider connection (or the default
// connection / environment fallback). The run is authorized by the control
// plane first, and tools are filtered by the agent's effective permissions.
func (s *Server) handleRunAgent(w http.ResponseWriter, r *http.Request) {
	actx := authFrom(r.Context())
	var req struct {
		AgentID       string `json:"agent_id"`
		TeamID        string `json:"team_id"`
		ConnectionID  string `json:"connection_id"`
		Model         string `json:"model"`
		Prompt        string `json:"prompt"`
		SessionID     string `json:"session_id"`
		MaxIterations int    `json:"max_iterations"`
	}
	if !decodeCPJSON(w, r, &req, 16<<10) {
		return
	}
	agentID, err := uuid.Parse(strings.TrimSpace(req.AgentID))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "agent_id must be a valid UUID")
		return
	}
	var teamID *uuid.UUID
	if raw := strings.TrimSpace(req.TeamID); raw != "" {
		parsed, err := uuid.Parse(raw)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "team_id must be a valid UUID")
			return
		}
		teamID = &parsed
	}
	var connectionID *uuid.UUID
	if raw := strings.TrimSpace(req.ConnectionID); raw != "" {
		parsed, err := uuid.Parse(raw)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "connection_id must be a valid UUID")
			return
		}
		connectionID = &parsed
	}
	result, err := s.runner.Run(r.Context(), agent.RunRequest{
		AgentID: agentID, TeamID: teamID, ConnectionID: connectionID, Model: req.Model,
		Prompt: req.Prompt, SessionID: req.SessionID,
		ActorID: actx.claims.UserID, ActorEmail: actx.claims.Email, MaxIterations: req.MaxIterations,
	})
	if err != nil {
		var authz *agent.AuthorizationError
		var invalid *agent.ValidationError
		switch {
		case errors.As(err, &authz):
			writeJSON(w, http.StatusForbidden, map[string]any{
				"error": "agent is not authorized to run", "reasons": authz.Reasons, "decision": authz.Decision,
			})
		case errors.As(err, &invalid):
			writeErr(w, http.StatusBadRequest, invalid.Message)
		case errors.Is(err, agent.ErrNotConfigured):
			writeErr(w, http.StatusServiceUnavailable, err.Error())
		case errors.Is(err, agent.ErrUpstream):
			writeErr(w, http.StatusBadGateway, err.Error())
		case errors.Is(err, agent.ErrNoFinalResponse):
			writeErr(w, http.StatusUnprocessableEntity, agent.ErrNoFinalResponse.Error())
		case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
			writeErr(w, http.StatusRequestTimeout, "agent run was cancelled or timed out")
		default:
			log.Printf("[agent] run failed: %v", err)
			writeErr(w, http.StatusInternalServerError, "agent run failed")
		}
		return
	}
	writeOK(w, result)
}
