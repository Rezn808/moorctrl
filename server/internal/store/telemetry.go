package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// ── Telemetry read models ───────────────────────────────────────────────────

// TraceHealth summarizes root traces in a time window.
type TraceHealth struct {
	Total         int     `json:"total"`
	Succeeded     int     `json:"succeeded"`
	Failed        int     `json:"failed"`
	Running       int     `json:"running"`
	AvgDurationMS float64 `json:"avg_duration_ms"`
	TotalTokens   int64   `json:"total_tokens"`
	TotalCostUSD  float64 `json:"total_cost_usd"`
}

// KindStat aggregates root traces by kind.
type KindStat struct {
	Kind          string  `json:"kind"`
	Total         int     `json:"total"`
	Failed        int     `json:"failed"`
	Running       int     `json:"running"`
	AvgDurationMS float64 `json:"avg_duration_ms"`
}

// StageStat aggregates spans by recorded stage.
type StageStat struct {
	Stage         string  `json:"stage"`
	Spans         int     `json:"spans"`
	Failed        int     `json:"failed"`
	AvgDurationMS float64 `json:"avg_duration_ms"`
}

// ModelStat aggregates model calls by provider and model.
type ModelStat struct {
	Provider      string  `json:"provider"`
	Model         string  `json:"model"`
	Calls         int     `json:"calls"`
	Failed        int     `json:"failed"`
	TokensIn      int64   `json:"tokens_in"`
	TokensOut     int64   `json:"tokens_out"`
	CostUSD       float64 `json:"cost_usd"`
	AvgDurationMS float64 `json:"avg_duration_ms"`
}

// ToolStat aggregates tool spans by tool name.
type ToolStat struct {
	ToolName      string  `json:"tool_name"`
	Calls         int     `json:"calls"`
	Failed        int     `json:"failed"`
	AvgDurationMS float64 `json:"avg_duration_ms"`
}

// SessionStats summarizes recorded conversation turns.
type SessionStats struct {
	Sessions   int        `json:"sessions"`
	Turns      int        `json:"turns"`
	Tokens     int64      `json:"tokens"`
	LastTurnAt *time.Time `json:"last_turn_at"`
}

// TurnView is one recorded conversation turn.
type TurnView struct {
	ID             string    `json:"id"`
	AgentID        string    `json:"agent_id"`
	AgentName      string    `json:"agent_name"`
	SessionID      string    `json:"session_id"`
	Role           string    `json:"role"`
	ContentPreview string    `json:"content_preview"`
	TokenCount     int       `json:"token_count"`
	CreatedAt      time.Time `json:"created_at"`
}

// OperationsData is the full telemetry read model for one window.
type OperationsData struct {
	Traces      TraceHealth  `json:"traces"`
	Kinds       []KindStat   `json:"kinds"`
	Stages      []StageStat  `json:"stages"`
	Models      []ModelStat  `json:"models"`
	Tools       []ToolStat   `json:"tools"`
	Sessions    SessionStats `json:"sessions"`
	RecentTurns []TurnView   `json:"recent_turns"`
}

// BuildOperations reads the telemetry summary for the last N hours, optionally
// scoped to one agent.
func (s *Store) BuildOperations(ctx context.Context, hours int, agentID *uuid.UUID) (*OperationsData, error) {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return nil, oerr
	}
	out := &OperationsData{
		Kinds: []KindStat{}, Stages: []StageStat{}, Models: []ModelStat{},
		Tools: []ToolStat{}, RecentTurns: []TurnView{},
	}
	var agentArg any
	agentText := ""
	if agentID != nil {
		agentArg = *agentID
		agentText = agentID.String()
	}

	// Root trace health.
	if err := s.DB.QueryRowContext(ctx, `SELECT
		COUNT(*),
		COUNT(*) FILTER (WHERE status = 'succeeded'),
		COUNT(*) FILTER (WHERE status = 'failed'),
		COUNT(*) FILTER (WHERE status = 'running'),
		COALESCE(AVG(duration_ms) FILTER (WHERE status IN ('succeeded','failed')), 0),
		COALESCE(SUM(total_tokens), 0),
		COALESCE(SUM(total_cost_usd), 0)
		FROM agent_trace_runs
		WHERE org_id = $3 AND started_at >= NOW() - ($1 * INTERVAL '1 hour')
		  AND ($2::uuid IS NULL OR agent_id = $2)`,
		hours, agentArg, org).Scan(&out.Traces.Total, &out.Traces.Succeeded, &out.Traces.Failed, &out.Traces.Running,
		&out.Traces.AvgDurationMS, &out.Traces.TotalTokens, &out.Traces.TotalCostUSD); err != nil {
		return nil, err
	}

	rows, err := s.DB.QueryContext(ctx, `SELECT kind, COUNT(*),
		COUNT(*) FILTER (WHERE status = 'failed'),
		COUNT(*) FILTER (WHERE status = 'running'),
		COALESCE(AVG(duration_ms), 0)
		FROM agent_trace_runs
		WHERE org_id = $3 AND started_at >= NOW() - ($1 * INTERVAL '1 hour')
		  AND ($2::uuid IS NULL OR agent_id = $2)
		GROUP BY kind ORDER BY COUNT(*) DESC, kind`, hours, agentArg, org)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var k KindStat
		if err := rows.Scan(&k.Kind, &k.Total, &k.Failed, &k.Running, &k.AvgDurationMS); err != nil {
			rows.Close()
			return nil, err
		}
		out.Kinds = append(out.Kinds, k)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Recorded span stages (telemetry only, never inferred).
	rows, err = s.DB.QueryContext(ctx, `SELECT sp.stage, COUNT(*),
		COUNT(*) FILTER (WHERE sp.status = 'failed'),
		COALESCE(AVG(sp.duration_ms), 0)
		FROM agent_trace_spans sp
		JOIN agent_trace_runs t ON t.trace_id = sp.trace_id
		WHERE t.org_id = $3 AND t.started_at >= NOW() - ($1 * INTERVAL '1 hour')
		  AND ($2::uuid IS NULL OR t.agent_id = $2)
		GROUP BY sp.stage ORDER BY COUNT(*) DESC, sp.stage`, hours, agentArg, org)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var st StageStat
		if err := rows.Scan(&st.Stage, &st.Spans, &st.Failed, &st.AvgDurationMS); err != nil {
			rows.Close()
			return nil, err
		}
		out.Stages = append(out.Stages, st)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Model usage.
	rows, err = s.DB.QueryContext(ctx, `SELECT m.provider, m.model, COUNT(*),
		COUNT(*) FILTER (WHERE m.status = 'failed'),
		COALESCE(SUM(m.tokens_in), 0), COALESCE(SUM(m.tokens_out), 0),
		COALESCE(SUM(m.cost_usd), 0), COALESCE(AVG(m.duration_ms), 0)
		FROM agent_model_calls m
		JOIN agent_trace_runs t ON t.trace_id = m.trace_id
		WHERE t.org_id = $3 AND t.started_at >= NOW() - ($1 * INTERVAL '1 hour')
		  AND ($2::uuid IS NULL OR t.agent_id = $2)
		GROUP BY m.provider, m.model ORDER BY COUNT(*) DESC, m.model`, hours, agentArg, org)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var m ModelStat
		if err := rows.Scan(&m.Provider, &m.Model, &m.Calls, &m.Failed, &m.TokensIn, &m.TokensOut, &m.CostUSD, &m.AvgDurationMS); err != nil {
			rows.Close()
			return nil, err
		}
		out.Models = append(out.Models, m)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Tool reliability.
	rows, err = s.DB.QueryContext(ctx, `SELECT sp.tool_name, COUNT(*),
		COUNT(*) FILTER (WHERE sp.status = 'failed'),
		COALESCE(AVG(sp.duration_ms), 0)
		FROM agent_trace_spans sp
		JOIN agent_trace_runs t ON t.trace_id = sp.trace_id
		WHERE t.org_id = $3 AND t.started_at >= NOW() - ($1 * INTERVAL '1 hour')
		  AND ($2::uuid IS NULL OR t.agent_id = $2)
		  AND sp.tool_name <> ''
		GROUP BY sp.tool_name ORDER BY COUNT(*) DESC, sp.tool_name`, hours, agentArg, org)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var tl ToolStat
		if err := rows.Scan(&tl.ToolName, &tl.Calls, &tl.Failed, &tl.AvgDurationMS); err != nil {
			rows.Close()
			return nil, err
		}
		out.Tools = append(out.Tools, tl)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Conversation memory stats (scoped to the agent when filtering).
	var last sql.NullTime
	if err := s.DB.QueryRowContext(ctx, `SELECT
		COUNT(DISTINCT (agent_id::text || ':' || session_id)),
		COUNT(*), COALESCE(SUM(token_count), 0), MAX(created_at)
		FROM agent_turns
		WHERE org_id = $2 AND ($1 = '' OR agent_id::text = $1)`, agentText, org).
		Scan(&out.Sessions.Sessions, &out.Sessions.Turns, &out.Sessions.Tokens, &last); err != nil {
		return nil, err
	}
	if last.Valid {
		t := last.Time
		out.Sessions.LastTurnAt = &t
	}

	rows, err = s.DB.QueryContext(ctx, `SELECT tu.id::text, tu.agent_id::text, COALESCE(a.name, ''), tu.session_id, tu.role,
		left(tu.content, 240), tu.token_count, tu.created_at
		FROM agent_turns tu
		LEFT JOIN agent_definitions a ON a.id = tu.agent_id
		WHERE tu.org_id = $2 AND ($1::uuid IS NULL OR tu.agent_id = $1)
		ORDER BY tu.created_at DESC, tu.id DESC LIMIT 15`, agentArg, org)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var tv TurnView
		if err := rows.Scan(&tv.ID, &tv.AgentID, &tv.AgentName, &tv.SessionID, &tv.Role, &tv.ContentPreview, &tv.TokenCount, &tv.CreatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		out.RecentTurns = append(out.RecentTurns, tv)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// ── Trace archive ───────────────────────────────────────────────────────────

// TraceSummary is one row in the trace archive.
type TraceSummary struct {
	TraceID       string     `json:"trace_id"`
	Kind          string     `json:"kind"`
	Status        string     `json:"status"`
	AgentID       string     `json:"agent_id"`
	AgentName     string     `json:"agent_name"`
	TeamID        string     `json:"team_id"`
	TeamName      string     `json:"team_name"`
	Model         string     `json:"model"`
	PromptVersion string     `json:"prompt_version"`
	StartedAt     time.Time  `json:"started_at"`
	FinishedAt    *time.Time `json:"finished_at"`
	DurationMS    int64      `json:"duration_ms"`
	TotalTokens   int        `json:"total_tokens"`
	TotalCostUSD  float64    `json:"total_cost_usd"`
	Error         string     `json:"error"`
}

// TraceDetail is a trace with its stored input and output payloads.
type TraceDetail struct {
	TraceSummary
	Input  json.RawMessage `json:"input"`
	Output json.RawMessage `json:"output"`
}

// TraceSpanView is one stored span.
type TraceSpanView struct {
	ID            string          `json:"id"`
	Stage         string          `json:"stage"`
	Name          string          `json:"name"`
	Status        string          `json:"status"`
	StartedAt     time.Time       `json:"started_at"`
	DurationMS    int64           `json:"duration_ms"`
	Model         string          `json:"model"`
	PromptVersion string          `json:"prompt_version"`
	ToolName      string          `json:"tool_name"`
	ToolArgs      json.RawMessage `json:"tool_args"`
	Input         json.RawMessage `json:"input"`
	Output        json.RawMessage `json:"output"`
	TokensIn      int             `json:"tokens_in"`
	TokensOut     int             `json:"tokens_out"`
	CostUSD       float64         `json:"cost_usd"`
	Error         string          `json:"error"`
}

// ListTracesParams filters the trace archive.
type ListTracesParams struct {
	Limit   int
	Status  string
	Kind    string
	AgentID *uuid.UUID
}

// ListTraces returns recent traces matching the filters.
func (s *Store) ListTraces(ctx context.Context, p ListTracesParams) ([]TraceSummary, error) {
	if p.Limit <= 0 || p.Limit > 100 {
		p.Limit = 20
	}
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return nil, oerr
	}
	var agentArg any
	if p.AgentID != nil {
		agentArg = *p.AgentID
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT t.trace_id, t.kind, t.status,
		COALESCE(t.agent_id::text, ''), COALESCE(a.name, ''),
		COALESCE(t.team_id::text, ''), COALESCE(tm.name, ''),
		t.model, t.prompt_version, t.started_at, t.finished_at, t.duration_ms,
		t.total_tokens, t.total_cost_usd, t.error
		FROM agent_trace_runs t
		LEFT JOIN agent_definitions a ON a.id = t.agent_id
		LEFT JOIN agent_teams tm ON tm.id = t.team_id
		WHERE t.org_id = $5 AND ($1 = '' OR t.status = $1)
		  AND ($2 = '' OR t.kind = $2)
		  AND ($3::uuid IS NULL OR t.agent_id = $3)
		ORDER BY t.started_at DESC, t.id DESC LIMIT $4`,
		p.Status, p.Kind, agentArg, p.Limit, org)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TraceSummary{}
	for rows.Next() {
		var t TraceSummary
		var finished sql.NullTime
		if err := rows.Scan(&t.TraceID, &t.Kind, &t.Status, &t.AgentID, &t.AgentName, &t.TeamID, &t.TeamName,
			&t.Model, &t.PromptVersion, &t.StartedAt, &finished, &t.DurationMS,
			&t.TotalTokens, &t.TotalCostUSD, &t.Error); err != nil {
			return nil, err
		}
		if finished.Valid {
			f := finished.Time
			t.FinishedAt = &f
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// GetTraceDetail loads one trace and its spans.
func (s *Store) GetTraceDetail(ctx context.Context, traceID string) (*TraceDetail, []TraceSpanView, error) {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return nil, nil, oerr
	}
	var d TraceDetail
	var finished sql.NullTime
	err := s.DB.QueryRowContext(ctx, `SELECT t.trace_id, t.kind, t.status,
		COALESCE(t.agent_id::text, ''), COALESCE(a.name, ''),
		COALESCE(t.team_id::text, ''), COALESCE(tm.name, ''),
		t.model, t.prompt_version, t.started_at, t.finished_at, t.duration_ms,
		t.total_tokens, t.total_cost_usd, t.error, t.input, t.output
		FROM agent_trace_runs t
		LEFT JOIN agent_definitions a ON a.id = t.agent_id
		LEFT JOIN agent_teams tm ON tm.id = t.team_id
		WHERE t.trace_id = $1 AND t.org_id = $2`, traceID, org).
		Scan(&d.TraceID, &d.Kind, &d.Status, &d.AgentID, &d.AgentName, &d.TeamID, &d.TeamName,
			&d.Model, &d.PromptVersion, &d.StartedAt, &finished, &d.DurationMS,
			&d.TotalTokens, &d.TotalCostUSD, &d.Error, &d.Input, &d.Output)
	if err != nil {
		if IsNoRows(err) {
			return nil, nil, ErrNotFound
		}
		return nil, nil, err
	}
	if finished.Valid {
		f := finished.Time
		d.FinishedAt = &f
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id::text, stage, name, status, started_at, duration_ms,
		model, prompt_version, tool_name, tool_args, input, output, tokens_in, tokens_out, cost_usd, error
		FROM agent_trace_spans WHERE org_id = $2 AND trace_id = $1 ORDER BY started_at, id`, traceID, org)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	spans := []TraceSpanView{}
	for rows.Next() {
		var sp TraceSpanView
		if err := rows.Scan(&sp.ID, &sp.Stage, &sp.Name, &sp.Status, &sp.StartedAt, &sp.DurationMS,
			&sp.Model, &sp.PromptVersion, &sp.ToolName, &sp.ToolArgs, &sp.Input, &sp.Output,
			&sp.TokensIn, &sp.TokensOut, &sp.CostUSD, &sp.Error); err != nil {
			return nil, nil, err
		}
		if len(sp.ToolArgs) == 0 {
			sp.ToolArgs = json.RawMessage(`{}`)
		}
		if len(sp.Input) == 0 {
			sp.Input = json.RawMessage(`{}`)
		}
		if len(sp.Output) == 0 {
			sp.Output = json.RawMessage(`{}`)
		}
		spans = append(spans, sp)
	}
	return &d, spans, rows.Err()
}

// ── Audit log ───────────────────────────────────────────────────────────────

// AuditEntry is one stored control-plane audit row.
type AuditEntry struct {
	ID          string          `json:"id"`
	ActorUserID *string         `json:"actor_user_id"`
	ActorEmail  string          `json:"actor_email"`
	Action      string          `json:"action"`
	TargetType  string          `json:"target_type"`
	TargetID    string          `json:"target_id"`
	Before      json.RawMessage `json:"before"`
	After       json.RawMessage `json:"after"`
	Reason      string          `json:"reason"`
	CreatedAt   time.Time       `json:"created_at"`
}

// ListAudit returns the newest audit entries first.
func (s *Store) ListAudit(ctx context.Context, limit int) ([]AuditEntry, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return nil, oerr
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id::text, actor_user_id::text, actor_email, action, target_type, target_id,
		before, after, reason, created_at FROM agent_admin_audit WHERE org_id = $2 ORDER BY created_at DESC, id DESC LIMIT $1`, limit, org)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AuditEntry{}
	for rows.Next() {
		var e AuditEntry
		var actor sql.NullString
		if err := rows.Scan(&e.ID, &actor, &e.ActorEmail, &e.Action, &e.TargetType, &e.TargetID,
			&e.Before, &e.After, &e.Reason, &e.CreatedAt); err != nil {
			return nil, err
		}
		if actor.Valid && actor.String != "" {
			v := actor.String
			e.ActorUserID = &v
		}
		if len(e.Before) == 0 {
			e.Before = json.RawMessage(`{}`)
		}
		if len(e.After) == 0 {
			e.After = json.RawMessage(`{}`)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// ListTurns returns the newest conversation turns (optionally for one agent).
func (s *Store) ListTurns(ctx context.Context, agentID *uuid.UUID, limit int) ([]TurnView, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return nil, oerr
	}
	var agentArg any
	if agentID != nil {
		agentArg = *agentID
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT tu.id::text, tu.agent_id::text, COALESCE(a.name, ''), tu.session_id, tu.role,
		tu.content, tu.token_count, tu.created_at
		FROM agent_turns tu
		LEFT JOIN agent_definitions a ON a.id = tu.agent_id
		WHERE tu.org_id = $3 AND ($1::uuid IS NULL OR tu.agent_id = $1)
		ORDER BY tu.created_at DESC, tu.id DESC LIMIT $2`, agentArg, limit, org)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TurnView{}
	for rows.Next() {
		var tv TurnView
		if err := rows.Scan(&tv.ID, &tv.AgentID, &tv.AgentName, &tv.SessionID, &tv.Role, &tv.ContentPreview, &tv.TokenCount, &tv.CreatedAt); err != nil {
			return nil, err
		}
		if len(tv.ContentPreview) > 600 {
			tv.ContentPreview = tv.ContentPreview[:600] + "…"
		}
		out = append(out, tv)
	}
	return out, rows.Err()
}
