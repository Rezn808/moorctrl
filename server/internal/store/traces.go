package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	maxTraceJSONBytes = 32 << 10
	maxTraceString    = 4000
)

// Recorder persists execution traces, spans, model calls and audit entries.
// Persistence failures are logged and never fail the business operation.
type Recorder struct {
	DB *sql.DB
}

// NewRecorder creates a trace recorder over a database handle.
func NewRecorder(db *sql.DB) *Recorder { return &Recorder{DB: db} }

// TraceInput describes a new root trace.
type TraceInput struct {
	ActorID       uuid.UUID
	AgentID       uuid.UUID
	TeamID        uuid.UUID
	Kind          string
	Model         string
	PromptVersion string
	Input         any
}

// Trace is an in-flight root trace.
type Trace struct {
	rec      *Recorder
	ID       string
	orgID    uuid.UUID
	actorID  uuid.UUID
	kind     string
	started  time.Time
	tokens   int
	costUSD  float64
	finished bool
}

// Span is an in-flight trace span.
type Span struct {
	rec           *Recorder
	orgID         uuid.UUID
	ID            uuid.UUID
	TraceID       string
	Stage         string
	Name          string
	started       time.Time
	persisted     bool
	model         string
	promptVersion string
	toolName      string
	toolArgs      json.RawMessage
	tokensIn      int
	tokensOut     int
	costUSD       float64
}

func persistCtx(ctx context.Context) (context.Context, context.CancelFunc) {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
}

func uuidArg(id uuid.UUID) any {
	if id == uuid.Nil {
		return nil
	}
	return id
}

// StartTrace inserts a running root trace and returns its ID and handle.
func (r *Recorder) StartTrace(ctx context.Context, in TraceInput) (string, *Trace) {
	traceID := uuid.NewString()
	org, orgErr := OrgIDFrom(ctx)
	t := &Trace{rec: r, ID: traceID, orgID: org, actorID: in.ActorID, kind: in.Kind, started: time.Now().UTC()}
	if r == nil || r.DB == nil || orgErr != nil {
		return traceID, t
	}
	dbCtx, cancel := persistCtx(ctx)
	defer cancel()
	_, err := r.DB.ExecContext(dbCtx, `INSERT INTO agent_trace_runs
		(org_id, trace_id, actor_id, agent_id, team_id, kind, status, input, model, prompt_version)
		VALUES ($1,$2,$3,$4,$5,$6,'running',$7::jsonb,$8,$9)`,
		org, traceID, uuidArg(in.ActorID), uuidArg(in.AgentID), uuidArg(in.TeamID), in.Kind,
		string(safeJSON(in.Input)), in.Model, in.PromptVersion)
	if err != nil {
		log.Printf("[trace] start trace failed: %v", err)
	}
	return traceID, t
}

// StartSpan inserts a running span under the trace.
func (t *Trace) StartSpan(ctx context.Context, stage, name string, input any) *Span {
	s := &Span{Stage: stage, Name: name, started: time.Now().UTC()}
	if t == nil {
		return s
	}
	s.rec = t.rec
	s.orgID = t.orgID
	s.TraceID = t.ID
	if t.rec == nil || t.rec.DB == nil || t.orgID == uuid.Nil {
		return s
	}
	dbCtx, cancel := persistCtx(ctx)
	defer cancel()
	var id string
	err := t.rec.DB.QueryRowContext(dbCtx, `INSERT INTO agent_trace_spans (org_id, trace_id, stage, name, input)
		VALUES ($5,$1,$2,$3,$4::jsonb) RETURNING id::text`,
		t.ID, stage, name, string(safeJSON(input)), t.orgID).Scan(&id)
	if err != nil {
		log.Printf("[trace] start span failed: %v", err)
		return s
	}
	parsed, err := uuid.Parse(id)
	if err != nil {
		return s
	}
	s.ID = parsed
	s.persisted = true
	return s
}

// RecordModelCall stores a model invocation and its token usage. It is safe to
// call even when the span could not be persisted.
func (s *Span) RecordModelCall(ctx context.Context, provider, model, promptVersion string, tokensIn, tokensOut int, costUSD float64, duration time.Duration, callErr error) {
	if s == nil {
		return
	}
	s.model = model
	s.promptVersion = promptVersion
	s.tokensIn = tokensIn
	s.tokensOut = tokensOut
	s.costUSD = costUSD
	if s.rec == nil || s.rec.DB == nil || s.TraceID == "" || s.orgID == uuid.Nil {
		return
	}
	status := "succeeded"
	errText := ""
	if callErr != nil {
		status = "failed"
		errText = truncateString(callErr.Error(), maxTraceString)
	}
	var spanID any
	if s.persisted {
		spanID = s.ID
	}
	dbCtx, cancel := persistCtx(ctx)
	defer cancel()
	if _, err := s.rec.DB.ExecContext(dbCtx, `INSERT INTO agent_model_calls
		(org_id, trace_id, span_id, provider, model, prompt_version, tokens_in, tokens_out, cost_usd, duration_ms, status, error)
		VALUES ($12,$1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
		s.TraceID, spanID, provider, model, promptVersion, tokensIn, tokensOut,
		fmt.Sprintf("%.6f", costUSD), duration.Milliseconds(), status, errText, s.orgID); err != nil {
		log.Printf("[trace] record model call failed: %v", err)
	}
}

// SetTool marks the span as a tool call with its arguments.
func (s *Span) SetTool(name string, args any) {
	if s == nil {
		return
	}
	s.toolName = name
	s.toolArgs = safeJSON(args)
}

// End finishes the span with an output and optional error.
func (s *Span) End(ctx context.Context, output any, callErr error) {
	if s == nil || s.rec == nil || s.rec.DB == nil || !s.persisted {
		return
	}
	status := "succeeded"
	errText := ""
	if callErr != nil {
		status = "failed"
		errText = truncateString(callErr.Error(), maxTraceString)
	}
	toolArgs := s.toolArgs
	if len(toolArgs) == 0 {
		toolArgs = json.RawMessage(`{}`)
	}
	dbCtx, cancel := persistCtx(ctx)
	defer cancel()
	if _, err := s.rec.DB.ExecContext(dbCtx, `UPDATE agent_trace_spans SET
		status=$2, finished_at=NOW(), duration_ms=$3, output=$4::jsonb, model=$5, prompt_version=$6,
		tool_name=$7, tool_args=$8::jsonb, tokens_in=$9, tokens_out=$10, cost_usd=$11, error=$12
		WHERE id=$1`,
		s.ID, status, time.Since(s.started).Milliseconds(), string(safeJSON(output)),
		s.model, s.promptVersion, s.toolName, string(toolArgs),
		s.tokensIn, s.tokensOut, fmt.Sprintf("%.6f", s.costUSD), errText); err != nil {
		log.Printf("[trace] finish span failed: %v", err)
	}
}

// AddUsage accumulates token and cost totals on the trace.
func (t *Trace) AddUsage(tokens int, costUSD float64) {
	if t == nil {
		return
	}
	t.tokens += tokens
	t.costUSD += costUSD
}

// Finish completes the trace and stores final status, totals and output.
func (t *Trace) Finish(ctx context.Context, output any, callErr error) {
	if t == nil || t.finished {
		return
	}
	t.finished = true
	if t.rec == nil || t.rec.DB == nil {
		return
	}
	status := "succeeded"
	errText := ""
	if callErr != nil {
		status = "failed"
		errText = truncateString(callErr.Error(), maxTraceString)
	}
	dbCtx, cancel := persistCtx(ctx)
	defer cancel()
	if _, err := t.rec.DB.ExecContext(dbCtx, `UPDATE agent_trace_runs SET
		status=$2, finished_at=NOW(), duration_ms=$3, output=$4::jsonb, error=$5,
		total_tokens=$6, total_cost_usd=$7 WHERE trace_id=$1`,
		t.ID, status, time.Since(t.started).Milliseconds(), string(safeJSON(output)),
		errText, t.tokens, fmt.Sprintf("%.6f", t.costUSD)); err != nil {
		log.Printf("[trace] finish trace failed: %v", err)
	}
}

// Audit appends one control-plane audit entry with before/after snapshots.
func (r *Recorder) Audit(ctx context.Context, actorID uuid.UUID, actorEmail, action, targetType, targetID string, before, after any, traceID, reason string) {
	if r == nil || r.DB == nil {
		return
	}
	if traceID == "" && ctx != nil {
		// Trace IDs are optional on audit entries.
		traceID = ""
	}
	dbCtx, cancel := persistCtx(ctx)
	defer cancel()
	org, orgErr := OrgIDFrom(ctx)
	if orgErr != nil {
		log.Printf("[audit] skipped %s: no organization in context", action)
		return
	}
	if _, err := r.DB.ExecContext(dbCtx, `INSERT INTO agent_admin_audit
		(org_id, actor_user_id, actor_email, action, target_type, target_id, before, after, trace_id, reason)
		VALUES ($10,$1,$2,$3,$4,$5,$6::jsonb,$7::jsonb,$8,$9)`,
		uuidArg(actorID), actorEmail, action, targetType, targetID,
		string(safeJSON(before)), string(safeJSON(after)), traceID, reason, org); err != nil {
		log.Printf("[audit] write failed: %v", err)
	}
}

// ── JSON redaction helpers ──────────────────────────────────────────────────

var sensitiveKeys = []string{
	"password", "secret", "token", "authorization", "api_key", "apikey",
	"cookie", "refresh_token", "access_token", "private_key", "credential",
}

func safeJSON(v any) json.RawMessage {
	if v == nil {
		return json.RawMessage(`{}`)
	}
	if raw, ok := v.(json.RawMessage); ok {
		if len(raw) == 0 {
			return json.RawMessage(`{}`)
		}
		return truncateJSON(raw)
	}
	b, err := json.Marshal(v)
	if err != nil {
		return json.RawMessage(`{"error":"unserializable"}`)
	}
	return truncateJSON(b)
}

func truncateJSON(b []byte) json.RawMessage {
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		return json.RawMessage(fmt.Sprintf(`{"preview":%q}`, truncateString(string(b), maxTraceString)))
	}
	v = redactJSON(v)
	out, err := json.Marshal(v)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	if len(out) > maxTraceJSONBytes {
		return json.RawMessage(fmt.Sprintf(`{"truncated":true,"preview":%q}`, truncateString(string(out), maxTraceJSONBytes)))
	}
	return out
}

func redactJSON(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			lower := strings.ToLower(k)
			redacted := false
			for _, sensitive := range sensitiveKeys {
				if strings.Contains(lower, sensitive) {
					out[k] = "[redacted]"
					redacted = true
					break
				}
			}
			if !redacted {
				out[k] = redactJSON(val)
			}
		}
		return out
	case []any:
		for i := range x {
			x[i] = redactJSON(x[i])
		}
		return x
	case string:
		return truncateString(x, maxTraceString)
	default:
		return v
	}
}

func truncateString(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "…"
}
