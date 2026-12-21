package api

import (
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"

	"github.com/moorctl/moorctl/internal/store"
)

var traceIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,79}$`)

func queryInt(r *http.Request, key string, fallback, min, max int) int {
	raw := strings.TrimSpace(r.URL.Query().Get(key))
	if raw == "" {
		return fallback
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	if n < min {
		return min
	}
	if n > max {
		return max
	}
	return n
}

func queryUUID(r *http.Request, key string) (*uuid.UUID, bool) {
	raw := strings.TrimSpace(r.URL.Query().Get(key))
	if raw == "" {
		return nil, true
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		return nil, false
	}
	return &id, true
}

// handleOperations returns the telemetry summary for the runs and telemetry tab.
func (s *Server) handleOperations(w http.ResponseWriter, r *http.Request) {
	hours := queryInt(r, "hours", 24, 1, 720)
	agentID, ok := queryUUID(r, "agent_id")
	if !ok {
		writeErr(w, http.StatusBadRequest, "agent_id must be a valid UUID")
		return
	}
	data, err := s.st.BuildOperations(r.Context(), hours, agentID)
	if err != nil {
		writeCPError(w, err)
		return
	}
	resp := map[string]any{
		"generated_at": time.Now().UTC(),
		"hours":        hours,
		"service": map[string]any{
			"name": "moorctl", "version": Version, "uptime_seconds": int64(time.Since(s.started).Seconds()),
		},
		"runtime":      s.runtimeIdentity(r.Context()),
		"traces":       data.Traces,
		"kinds":        data.Kinds,
		"stages":       data.Stages,
		"models":       data.Models,
		"tools":        data.Tools,
		"sessions":     data.Sessions,
		"recent_turns": data.RecentTurns,
		"cost_note":    "Cost values are list-price estimates for common hosted models. Local or unknown models are estimated at zero.",
	}
	if auditCount, err := s.st.CountAuditSince(r.Context(), time.Now().Add(-24*time.Hour)); err == nil {
		resp["audit_24h"] = auditCount
	}
	if agentID != nil {
		resp["agent_id"] = agentID.String()
	}
	writeOK(w, resp)
}

// handleListTraces returns recent root traces with optional filters.
func (s *Server) handleListTraces(w http.ResponseWriter, r *http.Request) {
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	switch status {
	case "", "running", "succeeded", "failed", "cancelled":
	default:
		writeErr(w, http.StatusBadRequest, "status must be running, succeeded, failed or cancelled")
		return
	}
	kind := strings.TrimSpace(r.URL.Query().Get("kind"))
	if len(kind) > 80 {
		writeErr(w, http.StatusBadRequest, "kind is too long")
		return
	}
	agentID, ok := queryUUID(r, "agent_id")
	if !ok {
		writeErr(w, http.StatusBadRequest, "agent_id must be a valid UUID")
		return
	}
	traces, err := s.st.ListTraces(r.Context(), store.ListTracesParams{
		Limit: queryInt(r, "limit", 20, 1, 100), Status: status, Kind: kind, AgentID: agentID,
	})
	if err != nil {
		writeCPError(w, err)
		return
	}
	writeOK(w, map[string]any{"traces": traces})
}

// handleGetTrace returns one trace with its spans.
func (s *Server) handleGetTrace(w http.ResponseWriter, r *http.Request) {
	traceID := strings.TrimSpace(mux.Vars(r)["traceId"])
	if !traceIDPattern.MatchString(traceID) {
		writeErr(w, http.StatusBadRequest, "Invalid traceId")
		return
	}
	detail, spans, err := s.st.GetTraceDetail(r.Context(), traceID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeErr(w, http.StatusNotFound, "Trace not found")
			return
		}
		writeCPError(w, err)
		return
	}
	writeOK(w, map[string]any{"trace": detail, "spans": spans})
}

// handleListAudit returns the newest control-plane audit entries.
func (s *Server) handleListAudit(w http.ResponseWriter, r *http.Request) {
	entries, err := s.st.ListAudit(r.Context(), queryInt(r, "limit", 50, 1, 200))
	if err != nil {
		writeCPError(w, err)
		return
	}
	writeOK(w, map[string]any{"entries": entries})
}

// handleListTurns returns the newest conversation turns across agents or for
// one agent.
func (s *Server) handleListTurns(w http.ResponseWriter, r *http.Request) {
	agentID, ok := queryUUID(r, "agent_id")
	if !ok {
		writeErr(w, http.StatusBadRequest, "agent_id must be a valid UUID")
		return
	}
	turns, err := s.st.ListTurns(r.Context(), agentID, queryInt(r, "limit", 30, 1, 100))
	if err != nil {
		writeCPError(w, err)
		return
	}
	writeOK(w, map[string]any{"turns": turns})
}

// handleListMemories returns durable facts for one agent.
func (s *Server) handleListMemories(w http.ResponseWriter, r *http.Request) {
	agentID, ok := queryUUID(r, "agent_id")
	if !ok || agentID == nil {
		writeErr(w, http.StatusBadRequest, "agent_id is required and must be a valid UUID")
		return
	}
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if len(query) > 200 {
		writeErr(w, http.StatusBadRequest, "q is too long (max 200 characters)")
		return
	}
	facts, err := s.st.ListFactsDetailed(r.Context(), *agentID, query, queryInt(r, "limit", 50, 1, 200))
	if err != nil {
		writeCPError(w, err)
		return
	}
	writeOK(w, map[string]any{"facts": facts})
}
