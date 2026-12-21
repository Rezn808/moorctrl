package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
)

// ErrProviderNameExists is returned when a provider connection name is taken.
var ErrProviderNameExists = errors.New("a provider connection with this name already exists")

// ProviderConnection is a stored model provider connection. APIKeyCiphertext
// is never serialized; API responses only expose a masked hint.
type ProviderConnection struct {
	ID               string
	Name             string
	Kind             string
	BaseURL          string
	APIKeyCiphertext string
	APIKeyHint       string
	Models           []string
	DefaultModel     string
	IsDefault        bool
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// ProviderUpdate carries the resolved values for updating a connection.
type ProviderUpdate struct {
	Name             string
	Kind             string
	BaseURL          string
	APIKeyCiphertext string
	APIKeyHint       string
	Models           []string
	DefaultModel     string
	MakeDefault      bool
	UpdatedBy        uuid.UUID
}

const providerColumns = `id::text, name, kind, base_url, api_key_ciphertext, api_key_hint, models, default_model, is_default, created_at, updated_at`

func scanProvider(row interface{ Scan(dest ...any) error }) (*ProviderConnection, error) {
	var p ProviderConnection
	var modelsRaw []byte
	if err := row.Scan(&p.ID, &p.Name, &p.Kind, &p.BaseURL, &p.APIKeyCiphertext, &p.APIKeyHint,
		&modelsRaw, &p.DefaultModel, &p.IsDefault, &p.CreatedAt, &p.UpdatedAt); err != nil {
		return nil, err
	}
	p.Models = []string{}
	if len(modelsRaw) > 0 {
		_ = json.Unmarshal(modelsRaw, &p.Models)
		if p.Models == nil {
			p.Models = []string{}
		}
	}
	return &p, nil
}

func mapProviderUniqueErr(err error) error {
	var pqErr *pq.Error
	if errors.As(err, &pqErr) && pqErr.Code == "23505" {
		return ErrProviderNameExists
	}
	return err
}

// ListProviderConnections returns all connections, default first then by name.
func (s *Store) ListProviderConnections(ctx context.Context) ([]ProviderConnection, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+providerColumns+` FROM agent_provider_connections
		ORDER BY is_default DESC, lower(name), created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ProviderConnection{}
	for rows.Next() {
		p, err := scanProvider(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

// GetProviderConnection loads one connection by ID.
func (s *Store) GetProviderConnection(ctx context.Context, id uuid.UUID) (*ProviderConnection, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT `+providerColumns+` FROM agent_provider_connections WHERE id = $1`, id)
	p, err := scanProvider(row)
	if err != nil {
		if IsNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return p, nil
}

// CreateProviderConnection inserts a connection. The first connection always
// becomes the default; requesting default unsets any previous default.
func (s *Store) CreateProviderConnection(ctx context.Context, p ProviderConnection, actorID uuid.UUID) (*ProviderConnection, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var count int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM agent_provider_connections`).Scan(&count); err != nil {
		return nil, err
	}
	makeDefault := p.IsDefault || count == 0
	if makeDefault && count > 0 {
		if _, err := tx.ExecContext(ctx, `UPDATE agent_provider_connections SET is_default = FALSE WHERE is_default = TRUE`); err != nil {
			return nil, err
		}
	}
	models := p.Models
	if models == nil {
		models = []string{}
	}
	modelsJSON, _ := json.Marshal(models)
	row := tx.QueryRowContext(ctx, `INSERT INTO agent_provider_connections
		(name, kind, base_url, api_key_ciphertext, api_key_hint, models, default_model, is_default, created_by, updated_by)
		VALUES ($1,$2,$3,$4,$5,$6::jsonb,$7,$8,$9,$9)
		RETURNING `+providerColumns,
		p.Name, p.Kind, p.BaseURL, p.APIKeyCiphertext, p.APIKeyHint, string(modelsJSON), p.DefaultModel, makeDefault, uuidArg(actorID))
	created, err := scanProvider(row)
	if err != nil {
		return nil, mapProviderUniqueErr(err)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return created, nil
}

// UpdateProviderConnection applies a full update. MakeDefault promotes this
// connection to default and clears the flag on others; the flag is never
// unset directly (a default is promoted on delete instead).
func (s *Store) UpdateProviderConnection(ctx context.Context, id uuid.UUID, u ProviderUpdate) (*ProviderConnection, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	if u.MakeDefault {
		if _, err := tx.ExecContext(ctx, `UPDATE agent_provider_connections SET is_default = FALSE WHERE is_default = TRUE AND id <> $1`, id); err != nil {
			return nil, err
		}
	}
	models := u.Models
	if models == nil {
		models = []string{}
	}
	modelsJSON, _ := json.Marshal(models)
	row := tx.QueryRowContext(ctx, `UPDATE agent_provider_connections SET
		name=$2, kind=$3, base_url=$4, api_key_ciphertext=$5, api_key_hint=$6, models=$7::jsonb,
		default_model=$8, is_default = (is_default OR $9), updated_by=$10, updated_at=NOW()
		WHERE id=$1 RETURNING `+providerColumns,
		id, u.Name, u.Kind, u.BaseURL, u.APIKeyCiphertext, u.APIKeyHint, string(modelsJSON), u.DefaultModel, u.MakeDefault, uuidArg(u.UpdatedBy))
	updated, err := scanProvider(row)
	if err != nil {
		if IsNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, mapProviderUniqueErr(err)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return updated, nil
}

// DeleteProviderConnection removes a connection. When the default is removed,
// the oldest remaining connection is promoted so one default always exists
// while connections remain.
func (s *Store) DeleteProviderConnection(ctx context.Context, id uuid.UUID) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var wasDefault bool
	err = tx.QueryRowContext(ctx, `DELETE FROM agent_provider_connections WHERE id = $1 RETURNING is_default`, id).Scan(&wasDefault)
	if err != nil {
		if IsNoRows(err) {
			return ErrNotFound
		}
		return err
	}
	if wasDefault {
		if _, err := tx.ExecContext(ctx, `UPDATE agent_provider_connections SET is_default = TRUE
			WHERE id = (SELECT id FROM agent_provider_connections ORDER BY created_at ASC, id ASC LIMIT 1)`); err != nil {
			return err
		}
	}
	return tx.Commit()
}
