package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
)

// ErrPlaybookKeyExists is returned when an organization already has a playbook
// with the same key.
var ErrPlaybookKeyExists = errors.New("playbook key already exists")

// Playbook is an executable messaging sequence: a trigger plus ordered steps
// (agent, send_message, wait).
type Playbook struct {
	ID            string          `json:"id"`
	Key           string          `json:"key"`
	Name          string          `json:"name"`
	Description   string          `json:"description"`
	TemplateKey   string          `json:"template_key"`
	Vertical      string          `json:"vertical"`
	Status        string          `json:"status"`
	TriggerType   string          `json:"trigger_type"`
	TriggerConfig json.RawMessage `json:"trigger_config"`
	Steps         json.RawMessage `json:"steps"`
	CreatedAt     time.Time       `json:"created_at"`
	UpdatedAt     time.Time       `json:"updated_at"`
}

// PlaybookRun is one durable execution of a playbook.
type PlaybookRun struct {
	ID             string          `json:"id"`
	OrgID          string          `json:"org_id"`
	PlaybookID     string          `json:"playbook_id"`
	PlaybookName   string          `json:"playbook_name"`
	TriggerType    string          `json:"trigger_type"`
	Status         string          `json:"status"`
	ContactID      string          `json:"contact_id"`
	ContactName    string          `json:"contact_name"`
	ContactPhone   string          `json:"contact_phone"`
	ConversationID string          `json:"conversation_id"`
	MessageID      string          `json:"message_id"`
	Steps          json.RawMessage `json:"steps"`
	Context        json.RawMessage `json:"context"`
	CurrentStep    int             `json:"current_step"`
	StepCount      int             `json:"step_count"`
	NextRunAt      *time.Time      `json:"next_run_at"`
	Error          string          `json:"error"`
	StartedAt      *time.Time      `json:"started_at"`
	FinishedAt     *time.Time      `json:"finished_at"`
	CreatedAt      time.Time       `json:"created_at"`
	UpdatedAt      time.Time       `json:"updated_at"`
}

const playbookColumns = `id::text, key, name, description, template_key, vertical, status, trigger_type, trigger_config, steps, created_at, updated_at`

func scanPlaybook(row interface{ Scan(dest ...any) error }) (*Playbook, error) {
	var p Playbook
	var trig, steps []byte
	if err := row.Scan(&p.ID, &p.Key, &p.Name, &p.Description, &p.TemplateKey, &p.Vertical, &p.Status,
		&p.TriggerType, &trig, &steps, &p.CreatedAt, &p.UpdatedAt); err != nil {
		return nil, err
	}
	if len(trig) == 0 {
		trig = []byte(`{}`)
	}
	if len(steps) == 0 {
		steps = []byte(`[]`)
	}
	p.TriggerConfig = json.RawMessage(trig)
	p.Steps = json.RawMessage(steps)
	return &p, nil
}

// ListPlaybooks returns all playbooks in the organization.
func (s *Store) ListPlaybooks(ctx context.Context) ([]Playbook, error) {
	org, err := OrgIDFrom(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT `+playbookColumns+` FROM agent_playbooks
		WHERE org_id = $1 ORDER BY created_at ASC, lower(name)`, org)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Playbook{}
	for rows.Next() {
		p, err := scanPlaybook(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

// GetPlaybook loads one playbook in the organization.
func (s *Store) GetPlaybook(ctx context.Context, id uuid.UUID) (*Playbook, error) {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return nil, oerr
	}
	row := s.DB.QueryRowContext(ctx, `SELECT `+playbookColumns+` FROM agent_playbooks WHERE id=$1 AND org_id=$2`, id, org)
	p, err := scanPlaybook(row)
	if err != nil {
		if IsNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return p, nil
}

// CreatePlaybook inserts a playbook; keys are unique per organization.
func (s *Store) CreatePlaybook(ctx context.Context, p Playbook, actorID uuid.UUID) (*Playbook, error) {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return nil, oerr
	}
	if len(p.Steps) == 0 {
		p.Steps = json.RawMessage(`[]`)
	}
	if len(p.TriggerConfig) == 0 {
		p.TriggerConfig = json.RawMessage(`{}`)
	}
	if p.Status == "" {
		p.Status = "paused"
	}
	if p.TriggerType == "" {
		p.TriggerType = "manual"
	}
	row := s.DB.QueryRowContext(ctx, `INSERT INTO agent_playbooks
		(org_id, key, name, description, template_key, vertical, status, trigger_type, trigger_config, steps, created_by, updated_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9::jsonb,$10::jsonb,$11,$11) RETURNING `+playbookColumns,
		org, p.Key, p.Name, p.Description, p.TemplateKey, p.Vertical, p.Status, p.TriggerType,
		string(p.TriggerConfig), string(p.Steps), uuidArg(actorID))
	created, err := scanPlaybook(row)
	if err != nil {
		var pqErr *pq.Error
		if errors.As(err, &pqErr) && pqErr.Code == "23505" {
			return nil, ErrPlaybookKeyExists
		}
		return nil, err
	}
	return created, nil
}

// UpdatePlaybook replaces the editable playbook fields.
func (s *Store) UpdatePlaybook(ctx context.Context, id uuid.UUID, p Playbook, actorID uuid.UUID) (*Playbook, error) {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return nil, oerr
	}
	if len(p.Steps) == 0 {
		p.Steps = json.RawMessage(`[]`)
	}
	if len(p.TriggerConfig) == 0 {
		p.TriggerConfig = json.RawMessage(`{}`)
	}
	row := s.DB.QueryRowContext(ctx, `UPDATE agent_playbooks SET
		name=$3, description=$4, status=$5, trigger_type=$6, trigger_config=$7::jsonb, steps=$8::jsonb,
		updated_by=$9, updated_at=NOW()
		WHERE id=$1 AND org_id=$2 RETURNING `+playbookColumns,
		id, org, p.Name, p.Description, p.Status, p.TriggerType, string(p.TriggerConfig), string(p.Steps), uuidArg(actorID))
	updated, err := scanPlaybook(row)
	if err != nil {
		if IsNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return updated, nil
}

// DeletePlaybook removes a playbook (runs keep their name snapshot).
func (s *Store) DeletePlaybook(ctx context.Context, id uuid.UUID) error {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return oerr
	}
	res, err := s.DB.ExecContext(ctx, `DELETE FROM agent_playbooks WHERE id=$1 AND org_id=$2`, id, org)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

const playbookRunColumns = `r.id::text, r.org_id::text, COALESCE(r.playbook_id::text, ''), r.playbook_name, r.trigger_type, r.status,
	COALESCE(r.contact_id::text, ''), COALESCE(ct.name, ''), COALESCE(ct.phone, ''), COALESCE(r.conversation_id::text, ''),
	COALESCE(r.message_id::text, ''), r.steps, r.context, r.current_step, r.next_run_at, r.error, r.started_at, r.finished_at,
	r.created_at, r.updated_at
	FROM agent_playbook_runs r LEFT JOIN agent_contacts ct ON ct.id = r.contact_id`

func scanPlaybookRun(row interface{ Scan(dest ...any) error }) (*PlaybookRun, error) {
	var r PlaybookRun
	var steps, ctxRaw []byte
	var nextRun, started, finished sql.NullTime
	if err := row.Scan(&r.ID, &r.OrgID, &r.PlaybookID, &r.PlaybookName, &r.TriggerType, &r.Status,
		&r.ContactID, &r.ContactName, &r.ContactPhone, &r.ConversationID, &r.MessageID,
		&steps, &ctxRaw, &r.CurrentStep, &nextRun, &r.Error, &started, &finished, &r.CreatedAt, &r.UpdatedAt); err != nil {
		return nil, err
	}
	if len(steps) == 0 {
		steps = []byte(`[]`)
	}
	if len(ctxRaw) == 0 {
		ctxRaw = []byte(`{}`)
	}
	r.Steps = json.RawMessage(steps)
	r.Context = json.RawMessage(ctxRaw)
	var parsedSteps []map[string]any
	if json.Unmarshal(steps, &parsedSteps) == nil {
		r.StepCount = len(parsedSteps)
	}
	if nextRun.Valid {
		t := nextRun.Time
		r.NextRunAt = &t
	}
	if started.Valid {
		t := started.Time
		r.StartedAt = &t
	}
	if finished.Valid {
		t := finished.Time
		r.FinishedAt = &t
	}
	return &r, nil
}

// CreatePlaybookRun stores a queued run with a snapshot of the playbook steps.
func (s *Store) CreatePlaybookRun(ctx context.Context, run PlaybookRun) (*PlaybookRun, error) {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return nil, oerr
	}
	if len(run.Steps) == 0 {
		run.Steps = json.RawMessage(`[]`)
	}
	if len(run.Context) == 0 {
		run.Context = json.RawMessage(`{}`)
	}
	row := s.DB.QueryRowContext(ctx, `INSERT INTO agent_playbook_runs
		(org_id, playbook_id, playbook_name, trigger_type, status, contact_id, conversation_id, steps, context, next_run_at)
		VALUES ($1,$2,$3,$4,'queued',$5,$6,$7::jsonb,$8::jsonb,NOW())
		RETURNING id::text`,
		org, uuidArg(uuidOrNil(run.PlaybookID)), run.PlaybookName, run.TriggerType,
		uuidArg(uuidOrNil(run.ContactID)), uuidArg(uuidOrNil(run.ConversationID)), string(run.Steps), string(run.Context))
	var id string
	if err := row.Scan(&id); err != nil {
		return nil, err
	}
	return s.GetPlaybookRun(ctx, uuid.MustParse(id))
}

// GetPlaybookRun loads one run in the organization.
func (s *Store) GetPlaybookRun(ctx context.Context, id uuid.UUID) (*PlaybookRun, error) {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return nil, oerr
	}
	row := s.DB.QueryRowContext(ctx, `SELECT `+playbookRunColumns+` WHERE r.id=$1 AND r.org_id=$2`, id, org)
	r, err := scanPlaybookRun(row)
	if err != nil {
		if IsNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return r, nil
}

// ListPlaybookRuns returns recent runs (optionally for one playbook) newest first.
func (s *Store) ListPlaybookRuns(ctx context.Context, playbookID *uuid.UUID, limit int) ([]PlaybookRun, error) {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return nil, oerr
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var pbArg any
	if playbookID != nil {
		pbArg = *playbookID
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT `+playbookRunColumns+`
		WHERE r.org_id=$1 AND ($2::uuid IS NULL OR r.playbook_id=$2)
		ORDER BY r.created_at DESC, r.id DESC LIMIT $3`, org, pbArg, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PlaybookRun{}
	for rows.Next() {
		r, err := scanPlaybookRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}

// UpdatePlaybookRun persists the run's progress.
func (s *Store) UpdatePlaybookRun(ctx context.Context, run *PlaybookRun) error {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return oerr
	}
	res, err := s.DB.ExecContext(ctx, `UPDATE agent_playbook_runs SET
		status=$3, context=$4::jsonb, current_step=$5, next_run_at=$6, error=$7, message_id=$8,
		conversation_id = COALESCE($9, conversation_id),
		started_at = COALESCE(started_at, $10), finished_at = $11, updated_at=NOW()
		WHERE id=$1 AND org_id=$2`,
		run.ID, org, run.Status, string(run.Context), run.CurrentStep, run.NextRunAt,
		truncateString(run.Error, 1000), uuidArg(uuidOrNil(run.MessageID)), uuidArg(uuidOrNil(run.ConversationID)),
		run.StartedAt, run.FinishedAt)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ClaimDuePlaybookRuns atomically claims queued, running or waiting runs that
// are due, across all organizations (worker only). The worker restores each
// run's organization context before executing it.
func (s *Store) ClaimDuePlaybookRuns(ctx context.Context, limit int) ([]PlaybookRun, error) {
	if limit <= 0 || limit > 50 {
		limit = 10
	}
	rows, err := s.DB.QueryContext(ctx, `UPDATE agent_playbook_runs r SET
		status='running', started_at=COALESCE(r.started_at, NOW()), updated_at=NOW()
		WHERE r.id IN (
			SELECT id FROM agent_playbook_runs
			WHERE status IN ('queued', 'running', 'waiting') AND (next_run_at IS NULL OR next_run_at <= NOW())
			ORDER BY COALESCE(next_run_at, created_at), created_at LIMIT $1 FOR UPDATE SKIP LOCKED
		) RETURNING r.id::text, r.org_id::text, COALESCE(r.playbook_id::text, ''), r.playbook_name, r.trigger_type, r.status,
		COALESCE(r.contact_id::text, ''), '', '', COALESCE(r.conversation_id::text, ''),
		COALESCE(r.message_id::text, ''), r.steps, r.context, r.current_step, r.next_run_at, r.error, r.started_at, r.finished_at,
		r.created_at, r.updated_at`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PlaybookRun{}
	for rows.Next() {
		r, serr := scanPlaybookRun(rows)
		if serr != nil {
			return nil, serr
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}

// CreateAgentFromTemplate inserts an active agent definition used by an
// installed playbook template. It is idempotent on key: an existing agent with
// the same key is returned unchanged.
func (s *Store) CreateAgentFromTemplate(ctx context.Context, a CPAgent) (*CPAgent, error) {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return nil, oerr
	}
	existing, err := LoadCPAgents(ctx, s.DB)
	if err != nil {
		return nil, err
	}
	for i := range existing {
		if existing[i].Key == a.Key {
			return &existing[i], nil
		}
	}
	perms := a.Permissions
	if perms == nil {
		perms = []string{}
	}
	skills := a.Skills
	if skills == nil {
		skills = []string{}
	}
	permsJSON, _ := json.Marshal(perms)
	skillsJSON, _ := json.Marshal(skills)
	guardJSON, _ := json.Marshal(a.Guardrails)
	if a.Autonomy == "" {
		a.Autonomy = "draft_only"
	}
	row := s.DB.QueryRowContext(ctx, `INSERT INTO agent_definitions
		(org_id, key, name, description, role, instructions, model, status, autonomy, permissions, skills, guardrails)
		VALUES ($1,$2,$3,$4,$5,$6,'','active',$7,$8::jsonb,$9::jsonb,$10::jsonb) RETURNING id::text`,
		org, a.Key, a.Name, a.Description, a.Role, a.Instructions, a.Autonomy, string(permsJSON), string(skillsJSON), string(guardJSON))
	var id string
	if err := row.Scan(&id); err != nil {
		return nil, err
	}
	agents, err := LoadCPAgents(ctx, s.DB)
	if err != nil {
		return nil, err
	}
	for i := range agents {
		if agents[i].ID == id {
			return &agents[i], nil
		}
	}
	return nil, ErrNotFound
}
