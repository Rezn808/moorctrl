package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/google/uuid"
)

// Job statuses.
const (
	JobQueued    = "queued"
	JobRunning   = "running"
	JobSucceeded = "succeeded"
	JobFailed    = "failed"
	JobDead      = "dead"
)

// Event statuses.
const (
	EventPending    = "pending"
	EventProcessing = "processing"
	EventProcessed  = "processed"
	EventFailed     = "failed"
	EventDead       = "dead"
)

// Event topics recorded by the control plane and runtime.
const (
	TopicProviderCreated = "provider.created"
	TopicProviderUpdated = "provider.updated"
	TopicProviderDeleted = "provider.deleted"
	TopicRunCompleted    = "agent.run.completed"
	TopicRunFailed       = "agent.run.failed"

	TopicChannelMessageReceived = "channel.message.received"
	TopicChannelEvent           = "channel.event"
)

// Built-in job kinds.
const (
	JobKindProviderProbe = "provider.probe"
	JobKindMessageSend   = "message.send"
)

// ErrJobNotRetryable is returned when retrying a job that is not failed or dead.
var ErrJobNotRetryable = errors.New("job is not in a retryable state")

// ErrEventNotReplayable is returned when replaying an event that is pending or processing.
var ErrEventNotReplayable = errors.New("event is not in a replayable state")

// Job is one durable background job.
type Job struct {
	ID          string          `json:"id"`
	OrgID       string          `json:"org_id"`
	Kind        string          `json:"kind"`
	Status      string          `json:"status"`
	Payload     json.RawMessage `json:"payload"`
	Result      json.RawMessage `json:"result"`
	Error       string          `json:"error"`
	Attempts    int             `json:"attempts"`
	MaxAttempts int             `json:"max_attempts"`
	RunAt       time.Time       `json:"run_at"`
	StartedAt   *time.Time      `json:"started_at"`
	FinishedAt  *time.Time      `json:"finished_at"`
	CreatedAt   time.Time       `json:"created_at"`
	UpdatedAt   time.Time       `json:"updated_at"`
}

// Event is one recorded domain event.
type Event struct {
	ID          string          `json:"id"`
	OrgID       string          `json:"org_id"`
	Topic       string          `json:"topic"`
	Status      string          `json:"status"`
	Payload     json.RawMessage `json:"payload"`
	Attempts    int             `json:"attempts"`
	MaxAttempts int             `json:"max_attempts"`
	Error       string          `json:"error"`
	AvailableAt time.Time       `json:"available_at"`
	ProcessedAt *time.Time      `json:"processed_at"`
	CreatedAt   time.Time       `json:"created_at"`
	UpdatedAt   time.Time       `json:"updated_at"`
}

const jobColumns = `id::text, org_id::text, kind, status, payload, result, error, attempts, max_attempts, run_at, started_at, finished_at, created_at, updated_at`
const eventColumns = `id::text, org_id::text, topic, status, payload, attempts, max_attempts, error, available_at, processed_at, created_at, updated_at`

func scanJob(row interface{ Scan(dest ...any) error }) (*Job, error) {
	var j Job
	var started, finished sql.NullTime
	if err := row.Scan(&j.ID, &j.OrgID, &j.Kind, &j.Status, &j.Payload, &j.Result, &j.Error, &j.Attempts, &j.MaxAttempts,
		&j.RunAt, &started, &finished, &j.CreatedAt, &j.UpdatedAt); err != nil {
		return nil, err
	}
	if started.Valid {
		t := started.Time
		j.StartedAt = &t
	}
	if finished.Valid {
		t := finished.Time
		j.FinishedAt = &t
	}
	if len(j.Payload) == 0 {
		j.Payload = json.RawMessage(`{}`)
	}
	if len(j.Result) == 0 {
		j.Result = json.RawMessage(`{}`)
	}
	return &j, nil
}

func scanEvent(row interface{ Scan(dest ...any) error }) (*Event, error) {
	var e Event
	var processed sql.NullTime
	if err := row.Scan(&e.ID, &e.OrgID, &e.Topic, &e.Status, &e.Payload, &e.Attempts, &e.MaxAttempts, &e.Error,
		&e.AvailableAt, &processed, &e.CreatedAt, &e.UpdatedAt); err != nil {
		return nil, err
	}
	if processed.Valid {
		t := processed.Time
		e.ProcessedAt = &t
	}
	if len(e.Payload) == 0 {
		e.Payload = json.RawMessage(`{}`)
	}
	return &e, nil
}

// ── Events ──────────────────────────────────────────────────────────────────

// AppendEvent records a domain event for asynchronous processing. Failures are
// logged and never fail the originating operation.
func (s *Store) AppendEvent(ctx context.Context, topic string, payload any) error {
	topic = trimSpace(topic)
	if topic == "" || len(topic) > 120 {
		return fmt.Errorf("invalid event topic")
	}
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return oerr
	}
	dbCtx, cancel := persistCtx(ctx)
	defer cancel()
	_, err := s.DB.ExecContext(dbCtx, `INSERT INTO agent_events (org_id, topic, payload) VALUES ($3, $1, $2::jsonb)`,
		topic, string(safeJSON(payload)), org)
	if err != nil {
		log.Printf("[events] append %s failed: %v", topic, err)
		return err
	}
	return nil
}

// ListEvents returns events newest first with optional status/topic filters.
func (s *Store) ListEvents(ctx context.Context, limit int, status, topic string) ([]Event, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return nil, oerr
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT `+eventColumns+` FROM agent_events
		WHERE org_id = $4 AND ($1 = '' OR status = $1) AND ($2 = '' OR topic = $2)
		ORDER BY created_at DESC, id DESC LIMIT $3`, status, topic, limit, org)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Event{}
	for rows.Next() {
		e, err := scanEvent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *e)
	}
	return out, rows.Err()
}

// EventCounts returns counts per event status.
func (s *Store) EventCounts(ctx context.Context) (map[string]int, error) {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return nil, oerr
	}
	var pending, processing, processed, failed, dead int
	row := s.DB.QueryRowContext(ctx, `SELECT
		COUNT(*) FILTER (WHERE status = 'pending'),
		COUNT(*) FILTER (WHERE status = 'processing'),
		COUNT(*) FILTER (WHERE status = 'processed'),
		COUNT(*) FILTER (WHERE status = 'failed'),
		COUNT(*) FILTER (WHERE status = 'dead')
		FROM agent_events WHERE org_id = $1`, org)
	if err := row.Scan(&pending, &processing, &processed, &failed, &dead); err != nil {
		return nil, err
	}
	return map[string]int{
		EventPending: pending, EventProcessing: processing, EventProcessed: processed,
		EventFailed: failed, EventDead: dead,
	}, nil
}

// ReplayEvent resets a processed or failed/dead event so the worker processes it again.
func (s *Store) ReplayEvent(ctx context.Context, id uuid.UUID) (*Event, error) {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return nil, oerr
	}
	row := s.DB.QueryRowContext(ctx, `UPDATE agent_events SET
		status = 'pending', attempts = 0, error = '', available_at = NOW(), processed_at = NULL, updated_at = NOW()
		WHERE id = $1 AND org_id = $2 AND status IN ('processed', 'failed', 'dead')
		RETURNING `+eventColumns, id, org)
	ev, err := scanEvent(row)
	if err != nil {
		if IsNoRows(err) {
			var exists bool
			if qerr := s.DB.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM agent_events WHERE id = $1 AND org_id = $2)`, id, org).Scan(&exists); qerr != nil {
				return nil, qerr
			}
			if exists {
				return nil, ErrEventNotReplayable
			}
			return nil, ErrNotFound
		}
		return nil, err
	}
	return ev, nil
}

// ClaimDueEvents atomically claims due events for processing and increments attempts.
func (s *Store) ClaimDueEvents(ctx context.Context, limit int) ([]Event, error) {
	if limit <= 0 || limit > 50 {
		limit = 10
	}
	rows, err := s.DB.QueryContext(ctx, `UPDATE agent_events SET status = 'processing', attempts = attempts + 1, updated_at = NOW()
		WHERE id IN (
			SELECT id FROM agent_events
			WHERE status IN ('pending', 'failed') AND available_at <= NOW()
			ORDER BY available_at, created_at LIMIT $1 FOR UPDATE SKIP LOCKED
		) RETURNING `+eventColumns, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Event{}
	for rows.Next() {
		e, err := scanEvent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *e)
	}
	return out, rows.Err()
}

// MarkEventProcessed completes an event.
func (s *Store) MarkEventProcessed(ctx context.Context, id uuid.UUID) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE agent_events SET status = 'processed', processed_at = NOW(), error = '', updated_at = NOW() WHERE id = $1`, id)
	return err
}

// FailEvent records an event processing failure; the event becomes dead once
// attempts reach maxAttempts.
func (s *Store) FailEvent(ctx context.Context, id uuid.UUID, attempts, maxAttempts int, errText string, backoff time.Duration) error {
	status := EventFailed
	availableAt := time.Now().Add(backoff)
	if attempts >= maxAttempts {
		status = EventDead
		availableAt = time.Now()
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE agent_events SET status = $2, error = $3, available_at = $4, updated_at = NOW() WHERE id = $1`,
		id, status, truncateString(errText, 1000), availableAt)
	return err
}

// ── Jobs ────────────────────────────────────────────────────────────────────

// EnqueueJob inserts a new queued job.
func (s *Store) EnqueueJob(ctx context.Context, kind string, payload any, maxAttempts int) (*Job, error) {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return nil, oerr
	}
	if maxAttempts <= 0 || maxAttempts > 10 {
		maxAttempts = 3
	}
	row := s.DB.QueryRowContext(ctx, `INSERT INTO agent_jobs (org_id, kind, payload, max_attempts)
		VALUES ($4, $1, $2::jsonb, $3) RETURNING `+jobColumns, kind, string(safeJSON(payload)), maxAttempts, org)
	j, err := scanJob(row)
	if err != nil {
		return nil, err
	}
	return j, nil
}

// EnqueueProviderProbe queues a provider.probe job unless an active (queued,
// running or waiting-to-retry) probe already exists for the connection. The
// boolean reports whether a new job was created.
func (s *Store) EnqueueProviderProbe(ctx context.Context, providerID uuid.UUID) (*Job, bool, error) {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return nil, false, oerr
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = tx.Rollback() }()

	row := tx.QueryRowContext(ctx, `SELECT `+jobColumns+` FROM agent_jobs
		WHERE org_id = $2 AND kind = 'provider.probe' AND status IN ('queued', 'running', 'failed')
		  AND payload->>'provider_id' = $1
		ORDER BY created_at DESC LIMIT 1`, providerID.String(), org)
	if existing, err := scanJob(row); err == nil {
		return existing, false, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, false, err
	}

	inserted, err := scanJob(tx.QueryRowContext(ctx, `INSERT INTO agent_jobs (org_id, kind, payload, max_attempts)
		VALUES ($2, 'provider.probe', $1::jsonb, 3) RETURNING `+jobColumns,
		fmt.Sprintf(`{"provider_id":%q}`, providerID.String()), org))
	if err != nil {
		return nil, false, err
	}
	if err := tx.Commit(); err != nil {
		return nil, false, err
	}
	return inserted, true, nil
}

// ListJobs returns jobs newest first with optional status/kind filters.
func (s *Store) ListJobs(ctx context.Context, limit int, status, kind string) ([]Job, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return nil, oerr
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT `+jobColumns+` FROM agent_jobs
		WHERE org_id = $4 AND ($1 = '' OR status = $1) AND ($2 = '' OR kind = $2)
		ORDER BY created_at DESC, id DESC LIMIT $3`, status, kind, limit, org)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Job{}
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *j)
	}
	return out, rows.Err()
}

// JobCounts returns counts per job status.
func (s *Store) JobCounts(ctx context.Context) (map[string]int, error) {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return nil, oerr
	}
	var queued, running, succeeded, failed, dead int
	row := s.DB.QueryRowContext(ctx, `SELECT
		COUNT(*) FILTER (WHERE status = 'queued'),
		COUNT(*) FILTER (WHERE status = 'running'),
		COUNT(*) FILTER (WHERE status = 'succeeded'),
		COUNT(*) FILTER (WHERE status = 'failed'),
		COUNT(*) FILTER (WHERE status = 'dead')
		FROM agent_jobs WHERE org_id = $1`, org)
	if err := row.Scan(&queued, &running, &succeeded, &failed, &dead); err != nil {
		return nil, err
	}
	return map[string]int{
		JobQueued: queued, JobRunning: running, JobSucceeded: succeeded,
		JobFailed: failed, JobDead: dead,
	}, nil
}

// ClaimDueJobs atomically claims queued or retry-waiting jobs that are due and
// increments their attempt counter.
func (s *Store) ClaimDueJobs(ctx context.Context, limit int) ([]Job, error) {
	if limit <= 0 || limit > 50 {
		limit = 10
	}
	rows, err := s.DB.QueryContext(ctx, `UPDATE agent_jobs SET
		status = 'running', attempts = attempts + 1, started_at = NOW(), finished_at = NULL, updated_at = NOW()
		WHERE id IN (
			SELECT id FROM agent_jobs
			WHERE status IN ('queued', 'failed') AND run_at <= NOW()
			ORDER BY run_at, created_at LIMIT $1 FOR UPDATE SKIP LOCKED
		) RETURNING `+jobColumns, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Job{}
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *j)
	}
	return out, rows.Err()
}

// CompleteJob marks a job succeeded with its result payload.
func (s *Store) CompleteJob(ctx context.Context, id uuid.UUID, result any) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE agent_jobs SET status = 'succeeded', result = $2::jsonb, error = '',
		finished_at = NOW(), updated_at = NOW() WHERE id = $1`, id, string(safeJSON(result)))
	return err
}

// FailJob records a failed attempt. Once attempts reach maxAttempts the job
// becomes dead; otherwise it stays failed and is retried after backoff.
func (s *Store) FailJob(ctx context.Context, id uuid.UUID, attempts, maxAttempts int, errText string, backoff time.Duration) error {
	status := JobFailed
	runAt := time.Now().Add(backoff)
	finished := any(nil)
	if attempts >= maxAttempts {
		status = JobDead
		runAt = time.Now()
		finished = time.Now()
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE agent_jobs SET status = $2, error = $3, run_at = $4,
		finished_at = $5, updated_at = NOW() WHERE id = $1`, id, status, truncateString(errText, 1000), runAt, finished)
	return err
}

// RetryJob resets a failed or dead job so it runs again immediately.
func (s *Store) RetryJob(ctx context.Context, id uuid.UUID) (*Job, error) {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return nil, oerr
	}
	row := s.DB.QueryRowContext(ctx, `UPDATE agent_jobs SET status = 'queued', attempts = 0, error = '',
		result = '{}'::jsonb, run_at = NOW(), started_at = NULL, finished_at = NULL, updated_at = NOW()
		WHERE id = $1 AND org_id = $2 AND status IN ('failed', 'dead') RETURNING `+jobColumns, id, org)
	j, err := scanJob(row)
	if err != nil {
		if IsNoRows(err) {
			var exists bool
			if qerr := s.DB.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM agent_jobs WHERE id = $1 AND org_id = $2)`, id, org).Scan(&exists); qerr != nil {
				return nil, qerr
			}
			if exists {
				return nil, ErrJobNotRetryable
			}
			return nil, ErrNotFound
		}
		return nil, err
	}
	return j, nil
}

// CountAuditSince counts audit entries created at or after the given time.
func (s *Store) CountAuditSince(ctx context.Context, since time.Time) (int, error) {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return 0, oerr
	}
	var count int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM agent_admin_audit WHERE org_id = $2 AND created_at >= $1`, since, org).Scan(&count)
	return count, err
}

func trimSpace(v string) string {
	start, end := 0, len(v)
	for start < end && (v[start] == ' ' || v[start] == '\t' || v[start] == '\n' || v[start] == '\r') {
		start++
	}
	for end > start && (v[end-1] == ' ' || v[end-1] == '\t' || v[end-1] == '\n' || v[end-1] == '\r') {
		end--
	}
	return v[start:end]
}
