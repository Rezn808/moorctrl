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

// ErrChannelNameExists is returned when an organization already has a channel
// connection with the same name.
var ErrChannelNameExists = errors.New("channel connection name already exists")

// ChannelConnection is one messaging channel connection (for example a Photon
// project used for iMessage and SMS). Secret material is stored encrypted.
type ChannelConnection struct {
	ID                      string     `json:"id"`
	OrgID                   string     `json:"org_id"`
	Provider                string     `json:"provider"`
	Name                    string     `json:"name"`
	Status                  string     `json:"status"`
	ProjectID               string     `json:"project_id"`
	APIKeyCiphertext        string     `json:"-"`
	APIKeyHint              string     `json:"api_key_hint"`
	WebhookSecretCiphertext string     `json:"-"`
	WebhookSecretHint       string     `json:"webhook_secret_hint"`
	WebhookToken            string     `json:"-"`
	DefaultSenderID         string     `json:"default_sender_id"`
	Capabilities            []string   `json:"capabilities"`
	IsDefault               bool       `json:"is_default"`
	LastEventAt             *time.Time `json:"last_event_at"`
	LastError               string     `json:"last_error"`
	CreatedAt               time.Time  `json:"created_at"`
	UpdatedAt               time.Time  `json:"updated_at"`
}

// ChannelUpdate is a full update of a channel connection.
type ChannelUpdate struct {
	Name                    string
	Status                  string
	ProjectID               string
	APIKeyCiphertext        string
	APIKeyHint              string
	WebhookSecretCiphertext string
	WebhookSecretHint       string
	DefaultSenderID         string
	Capabilities            []string
	IsDefault               bool
	ClearWebhookSecret      bool
	UpdatedBy               uuid.UUID
}

const channelColumns = `id::text, org_id::text, provider, name, status, project_id,
	api_key_ciphertext, api_key_hint, webhook_secret_ciphertext, webhook_secret_hint, webhook_token,
	default_sender_id, capabilities, is_default, last_event_at, last_error, created_at, updated_at`

func scanChannel(row interface{ Scan(dest ...any) error }) (*ChannelConnection, error) {
	var c ChannelConnection
	var capsRaw []byte
	var lastEvent sql.NullTime
	if err := row.Scan(&c.ID, &c.OrgID, &c.Provider, &c.Name, &c.Status, &c.ProjectID,
		&c.APIKeyCiphertext, &c.APIKeyHint, &c.WebhookSecretCiphertext, &c.WebhookSecretHint, &c.WebhookToken,
		&c.DefaultSenderID, &capsRaw, &c.IsDefault, &lastEvent, &c.LastError, &c.CreatedAt, &c.UpdatedAt); err != nil {
		return nil, err
	}
	c.Capabilities = []string{}
	if len(capsRaw) > 0 {
		_ = json.Unmarshal(capsRaw, &c.Capabilities)
		if c.Capabilities == nil {
			c.Capabilities = []string{}
		}
	}
	if lastEvent.Valid {
		t := lastEvent.Time
		c.LastEventAt = &t
	}
	return &c, nil
}

func mapChannelUniqueErr(err error) error {
	if err != nil {
		var pqErr *pq.Error
		if errors.As(err, &pqErr) && pqErr.Code == "23505" {
			return ErrChannelNameExists
		}
	}
	return err
}

// ListChannelConnections returns the organization's channels, default first.
func (s *Store) ListChannelConnections(ctx context.Context) ([]ChannelConnection, error) {
	org, err := OrgIDFrom(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT `+channelColumns+` FROM agent_channel_connections
		WHERE org_id = $1 ORDER BY is_default DESC, lower(name), created_at`, org)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ChannelConnection{}
	for rows.Next() {
		c, err := scanChannel(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}

// GetChannelConnection loads one channel connection in the context's org.
func (s *Store) GetChannelConnection(ctx context.Context, id uuid.UUID) (*ChannelConnection, error) {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return nil, oerr
	}
	row := s.DB.QueryRowContext(ctx, `SELECT `+channelColumns+` FROM agent_channel_connections WHERE id = $1 AND org_id = $2`, id, org)
	c, err := scanChannel(row)
	if err != nil {
		if IsNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return c, nil
}

// CreateChannelConnection inserts a channel. The first channel always becomes
// the default; requesting default unsets any previous default.
func (s *Store) CreateChannelConnection(ctx context.Context, c ChannelConnection, actorID uuid.UUID) (*ChannelConnection, error) {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return nil, oerr
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var count int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM agent_channel_connections WHERE org_id = $1`, org).Scan(&count); err != nil {
		return nil, err
	}
	makeDefault := c.IsDefault || count == 0
	if makeDefault && count > 0 {
		if _, err := tx.ExecContext(ctx, `UPDATE agent_channel_connections SET is_default = FALSE WHERE is_default = TRUE AND org_id = $1`, org); err != nil {
			return nil, err
		}
	}
	caps := c.Capabilities
	if caps == nil {
		caps = []string{}
	}
	capsJSON, _ := json.Marshal(caps)
	row := tx.QueryRowContext(ctx, `INSERT INTO agent_channel_connections
		(org_id, provider, name, status, project_id, api_key_ciphertext, api_key_hint,
		 webhook_secret_ciphertext, webhook_secret_hint, webhook_token, default_sender_id, capabilities, is_default, created_by, updated_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12::jsonb,$13,$14,$14)
		RETURNING `+channelColumns,
		org, c.Provider, c.Name, c.Status, c.ProjectID, c.APIKeyCiphertext, c.APIKeyHint,
		c.WebhookSecretCiphertext, c.WebhookSecretHint, c.WebhookToken, c.DefaultSenderID, string(capsJSON), makeDefault, uuidArg(actorID))
	created, err := scanChannel(row)
	if err != nil {
		return nil, mapChannelUniqueErr(err)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return created, nil
}

// UpdateChannelConnection applies a full update. MakeDefault promotes this
// channel to default and clears the flag on others.
func (s *Store) UpdateChannelConnection(ctx context.Context, id uuid.UUID, u ChannelUpdate) (*ChannelConnection, error) {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return nil, oerr
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	if u.IsDefault {
		if _, err := tx.ExecContext(ctx, `UPDATE agent_channel_connections SET is_default = FALSE WHERE is_default = TRUE AND org_id = $2 AND id <> $1`, id, org); err != nil {
			return nil, err
		}
	}
	caps := u.Capabilities
	if caps == nil {
		caps = []string{}
	}
	capsJSON, _ := json.Marshal(caps)
	clearSecret := u.ClearWebhookSecret
	row := tx.QueryRowContext(ctx, `UPDATE agent_channel_connections SET
		name=$2, status=$3, project_id=$4, api_key_ciphertext=$5, api_key_hint=$6,
		webhook_secret_ciphertext = CASE WHEN $7 THEN '' ELSE $8 END,
		webhook_secret_hint = CASE WHEN $7 THEN '' ELSE $9 END,
		default_sender_id=$10, capabilities=$11::jsonb, is_default = (is_default OR $12),
		updated_by=$13, updated_at=NOW()
		WHERE id=$1 AND org_id=$14 RETURNING `+channelColumns,
		id, u.Name, u.Status, u.ProjectID, u.APIKeyCiphertext, u.APIKeyHint,
		clearSecret, u.WebhookSecretCiphertext, u.WebhookSecretHint,
		u.DefaultSenderID, string(capsJSON), u.IsDefault, uuidArg(u.UpdatedBy), org)
	updated, err := scanChannel(row)
	if err != nil {
		if IsNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, mapChannelUniqueErr(err)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return updated, nil
}

// DeleteChannelConnection removes a channel. When the default is removed the
// oldest remaining channel is promoted.
func (s *Store) DeleteChannelConnection(ctx context.Context, id uuid.UUID) error {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return oerr
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var wasDefault bool
	err = tx.QueryRowContext(ctx, `DELETE FROM agent_channel_connections WHERE id = $1 AND org_id = $2 RETURNING is_default`, id, org).Scan(&wasDefault)
	if err != nil {
		if IsNoRows(err) {
			return ErrNotFound
		}
		return err
	}
	if wasDefault {
		if _, err := tx.ExecContext(ctx, `UPDATE agent_channel_connections SET is_default = TRUE
			WHERE org_id = $1 AND id = (SELECT id FROM agent_channel_connections WHERE org_id = $1 ORDER BY created_at ASC, id ASC LIMIT 1)`, org); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// GetChannelByWebhookToken finds a channel by its unguessable webhook token
// across organizations. Used only by the public webhook receiver, which then
// scopes subsequent writes to the channel's organization.
func (s *Store) GetChannelByWebhookToken(ctx context.Context, token string) (*ChannelConnection, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT `+channelColumns+` FROM agent_channel_connections WHERE webhook_token = $1`, token)
	c, err := scanChannel(row)
	if err != nil {
		if IsNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return c, nil
}

// TouchChannelEvent records that a webhook event was received for a channel.
func (s *Store) TouchChannelEvent(ctx context.Context, id uuid.UUID, errText string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE agent_channel_connections
		SET last_event_at = NOW(), last_error = $2, updated_at = updated_at
		WHERE id = $1`, id, truncateString(errText, 500))
	return err
}
