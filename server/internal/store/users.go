package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
)

// ErrEmailExists is returned when an operator email is already registered.
var ErrEmailExists = errors.New("email already exists")

// AdminUser is an operator account. PasswordHash is never serialized.
type AdminUser struct {
	ID                 string    `json:"id"`
	Email              string    `json:"email"`
	PasswordHash       string    `json:"-"`
	FirstName          string    `json:"first_name"`
	LastName           string    `json:"last_name"`
	IsActive           bool      `json:"is_active"`
	IsSuperAdmin       bool      `json:"is_super_admin"`
	ConsolePermissions []string  `json:"console_permissions"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
}

func scanAdminUser(row interface{ Scan(dest ...any) error }) (*AdminUser, error) {
	var u AdminUser
	var permsRaw []byte
	if err := row.Scan(&u.ID, &u.Email, &u.PasswordHash, &u.FirstName, &u.LastName,
		&u.IsActive, &u.IsSuperAdmin, &permsRaw, &u.CreatedAt, &u.UpdatedAt); err != nil {
		return nil, err
	}
	u.ConsolePermissions = []string{}
	if len(permsRaw) > 0 {
		_ = json.Unmarshal(permsRaw, &u.ConsolePermissions)
		if u.ConsolePermissions == nil {
			u.ConsolePermissions = []string{}
		}
	}
	return &u, nil
}

const adminUserColumns = `id::text, email, password_hash, first_name, last_name, is_active, is_super_admin, console_permissions, created_at, updated_at`

// CountUsers returns the total number of operator accounts.
func (s *Store) CountUsers(ctx context.Context) (int, error) {
	var count int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM admin_users`).Scan(&count)
	return count, err
}

// mapEmailErr turns a unique violation on admin_users.email into ErrEmailExists.
func mapEmailErr(err error) error {
	if err != nil {
		var pqErr *pq.Error
		if errors.As(err, &pqErr) && pqErr.Code == "23505" {
			return ErrEmailExists
		}
	}
	return err
}

// CreateUser inserts a new global operator account and makes it a member of
// the default organization with the supplied access flags. New organizations
// use CreateUserAccount + AddOrgMembership instead.
func (s *Store) CreateUser(ctx context.Context, email, passwordHash, firstName, lastName string, isSuperAdmin bool, permissions []string) (*AdminUser, error) {
	if permissions == nil {
		permissions = []string{}
	}
	permsJSON, _ := json.Marshal(permissions)
	email = strings.ToLower(strings.TrimSpace(email))
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	row := tx.QueryRowContext(ctx, `INSERT INTO admin_users
		(email, password_hash, first_name, last_name, is_super_admin, console_permissions)
		VALUES ($1,$2,$3,$4,$5,$6::jsonb)
		RETURNING `+adminUserColumns,
		email, passwordHash, firstName, lastName, isSuperAdmin, string(permsJSON))
	user, err := scanAdminUser(row)
	if err != nil {
		return nil, mapEmailErr(err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO org_members (org_id, user_id, is_super_admin, console_permissions, is_active)
		VALUES ($1,$2,$3,$4::jsonb,TRUE) ON CONFLICT (org_id, user_id) DO NOTHING`,
		DefaultOrgID, user.ID, isSuperAdmin, string(permsJSON)); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return user, nil
}

// GetUserByEmail loads an operator by case-insensitive email.
func (s *Store) GetUserByEmail(ctx context.Context, email string) (*AdminUser, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT `+adminUserColumns+` FROM admin_users WHERE lower(email) = lower($1)`, strings.TrimSpace(email))
	user, err := scanAdminUser(row)
	if err != nil {
		if IsNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return user, nil
}

// GetUserByID loads an operator by ID.
func (s *Store) GetUserByID(ctx context.Context, id uuid.UUID) (*AdminUser, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT `+adminUserColumns+` FROM admin_users WHERE id = $1`, id)
	user, err := scanAdminUser(row)
	if err != nil {
		if IsNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return user, nil
}

// ListUsers returns all operator accounts ordered by email.
func (s *Store) ListUsers(ctx context.Context) ([]AdminUser, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+adminUserColumns+` FROM admin_users ORDER BY lower(email)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AdminUser{}
	for rows.Next() {
		u, err := scanAdminUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *u)
	}
	return out, rows.Err()
}

// UpdateUserProfile updates an operator's display name.
func (s *Store) UpdateUserProfile(ctx context.Context, id uuid.UUID, firstName, lastName string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE admin_users SET first_name=$2, last_name=$3, updated_at=NOW() WHERE id=$1`, id, firstName, lastName)
	return err
}

// UpdateUserAccess updates active state and console tab permissions.
func (s *Store) UpdateUserAccess(ctx context.Context, id uuid.UUID, isActive bool, permissions []string) error {
	if permissions == nil {
		permissions = []string{}
	}
	permsJSON, _ := json.Marshal(permissions)
	_, err := s.DB.ExecContext(ctx, `UPDATE admin_users SET is_active=$2, console_permissions=$3::jsonb, updated_at=NOW() WHERE id=$1`, id, isActive, string(permsJSON))
	return err
}

// UpdateUserPassword replaces an operator's password hash.
func (s *Store) UpdateUserPassword(ctx context.Context, id uuid.UUID, passwordHash string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE admin_users SET password_hash=$2, updated_at=NOW() WHERE id=$1`, id, passwordHash)
	return err
}

// DeleteUser removes an operator account.
func (s *Store) DeleteUser(ctx context.Context, id uuid.UUID) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM admin_users WHERE id=$1`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// GetMeta reads a JSON value from agent_meta. Missing keys return (nil, false).
func (s *Store) GetMeta(ctx context.Context, key string) (json.RawMessage, bool, error) {
	var raw []byte
	err := s.DB.QueryRowContext(ctx, `SELECT value FROM agent_meta WHERE key = $1`, key).Scan(&raw)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return raw, true, nil
}

// SetMeta writes a JSON value into agent_meta.
func (s *Store) SetMeta(ctx context.Context, key string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = s.DB.ExecContext(ctx, `INSERT INTO agent_meta (key, value, updated_at) VALUES ($1,$2::jsonb,NOW())
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = NOW()`, key, string(raw))
	return err
}
