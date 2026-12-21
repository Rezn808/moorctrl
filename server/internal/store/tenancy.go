package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// DefaultOrgID is the deterministic organization that owns single-tenant data
// from before multi-tenancy existed. It is created by migration 0005.
var DefaultOrgID = uuid.MustParse("00000000-0000-0000-0000-000000000001")

// ErrNoOrg is returned by tenant-scoped store methods when the context carries
// no organization. Failing closed keeps one tenant's data out of another.
var ErrNoOrg = errors.New("no organization in request context")

// ErrAlreadyMember is returned when an account is already a member of an org.
var ErrAlreadyMember = errors.New("account is already a member of this organization")

type orgContextKey struct{}

// WithOrg attaches the active organization to a context. Every tenant-scoped
// store method reads it to filter or stamp rows.
func WithOrg(ctx context.Context, orgID uuid.UUID) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if orgID == uuid.Nil {
		return ctx
	}
	return context.WithValue(ctx, orgContextKey{}, orgID)
}

// OrgIDFrom returns the active organization from the context.
func OrgIDFrom(ctx context.Context) (uuid.UUID, error) {
	if ctx != nil {
		if id, ok := ctx.Value(orgContextKey{}).(uuid.UUID); ok && id != uuid.Nil {
			return id, nil
		}
	}
	return uuid.Nil, ErrNoOrg
}

// Organization is one tenant.
type Organization struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Slug      string    `json:"slug"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// OrgMembership links a global user account to an organization with per-org
// console access.
type OrgMembership struct {
	Org                Organization `json:"org"`
	IsSuperAdmin       bool         `json:"is_super_admin"`
	ConsolePermissions []string     `json:"console_permissions"`
	IsActive           bool         `json:"is_active"`
}

const orgColumns = `id::text, name, slug, created_at, updated_at`

func scanOrg(row interface{ Scan(dest ...any) error }) (*Organization, error) {
	var o Organization
	if err := row.Scan(&o.ID, &o.Name, &o.Slug, &o.CreatedAt, &o.UpdatedAt); err != nil {
		return nil, err
	}
	return &o, nil
}

// GetOrganization loads one organization by ID.
func (s *Store) GetOrganization(ctx context.Context, id uuid.UUID) (*Organization, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT `+orgColumns+` FROM organizations WHERE id = $1`, id)
	org, err := scanOrg(row)
	if err != nil {
		if IsNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return org, nil
}

// ListOrganizations returns all organizations ordered by name.
func (s *Store) ListOrganizations(ctx context.Context) ([]Organization, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+orgColumns+` FROM organizations ORDER BY lower(name), id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Organization{}
	for rows.Next() {
		o, err := scanOrg(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *o)
	}
	return out, rows.Err()
}

// UpdateOrganizationName renames an organization.
func (s *Store) UpdateOrganizationName(ctx context.Context, id uuid.UUID, name string) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE organizations SET name=$2, updated_at=NOW() WHERE id=$1`, id, name)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ListOrgsForUser returns every organization the account belongs to, with that
// organization's access flags. Inactive memberships are included so the UI can
// explain why an org is unavailable, but the caller must check IsActive.
func (s *Store) ListOrgsForUser(ctx context.Context, userID uuid.UUID) ([]OrgMembership, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT o.id::text, o.name, o.slug, o.created_at, o.updated_at,
		m.is_super_admin, m.console_permissions, m.is_active
		FROM org_members m JOIN organizations o ON o.id = m.org_id
		WHERE m.user_id = $1 ORDER BY m.created_at ASC, lower(o.name)`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []OrgMembership{}
	for rows.Next() {
		var m OrgMembership
		var permsRaw []byte
		if err := rows.Scan(&m.Org.ID, &m.Org.Name, &m.Org.Slug, &m.Org.CreatedAt, &m.Org.UpdatedAt,
			&m.IsSuperAdmin, &permsRaw, &m.IsActive); err != nil {
			return nil, err
		}
		m.ConsolePermissions = []string{}
		if len(permsRaw) > 0 {
			_ = json.Unmarshal(permsRaw, &m.ConsolePermissions)
			if m.ConsolePermissions == nil {
				m.ConsolePermissions = []string{}
			}
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// GetOrgMembership loads one account's membership in an organization.
func (s *Store) GetOrgMembership(ctx context.Context, orgID, userID uuid.UUID) (*OrgMembership, error) {
	var m OrgMembership
	var permsRaw []byte
	err := s.DB.QueryRowContext(ctx, `SELECT o.id::text, o.name, o.slug, o.created_at, o.updated_at,
		m.is_super_admin, m.console_permissions, m.is_active
		FROM org_members m JOIN organizations o ON o.id = m.org_id
		WHERE m.org_id = $1 AND m.user_id = $2`, orgID, userID).
		Scan(&m.Org.ID, &m.Org.Name, &m.Org.Slug, &m.Org.CreatedAt, &m.Org.UpdatedAt,
			&m.IsSuperAdmin, &permsRaw, &m.IsActive)
	if err != nil {
		if IsNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	m.ConsolePermissions = []string{}
	if len(permsRaw) > 0 {
		_ = json.Unmarshal(permsRaw, &m.ConsolePermissions)
		if m.ConsolePermissions == nil {
			m.ConsolePermissions = []string{}
		}
	}
	return &m, nil
}

// GetUserForOrg loads a global account merged with its membership in orgID.
// IsActive is true only when both the account and the membership are active.
func (s *Store) GetUserForOrg(ctx context.Context, orgID, userID uuid.UUID) (*AdminUser, error) {
	var u AdminUser
	var permsRaw []byte
	err := s.DB.QueryRowContext(ctx, `SELECT u.id::text, u.email, u.password_hash, u.first_name, u.last_name,
		(u.is_active AND m.is_active), m.is_super_admin, m.console_permissions, u.created_at, u.updated_at
		FROM admin_users u JOIN org_members m ON m.user_id = u.id
		WHERE u.id = $1 AND m.org_id = $2`, userID, orgID).
		Scan(&u.ID, &u.Email, &u.PasswordHash, &u.FirstName, &u.LastName,
			&u.IsActive, &u.IsSuperAdmin, &permsRaw, &u.CreatedAt, &u.UpdatedAt)
	if err != nil {
		if IsNoRows(err) {
			return nil, ErrNotFound
		}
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

// AddOrgMembership grants an existing global account access to an organization.
func (s *Store) AddOrgMembership(ctx context.Context, orgID, userID uuid.UUID, isSuperAdmin bool, permissions []string, isActive bool) error {
	if permissions == nil {
		permissions = []string{}
	}
	permsJSON, _ := json.Marshal(permissions)
	res, err := s.DB.ExecContext(ctx, `INSERT INTO org_members (org_id, user_id, is_super_admin, console_permissions, is_active)
		VALUES ($1,$2,$3,$4::jsonb,$5) ON CONFLICT (org_id, user_id) DO NOTHING`,
		orgID, userID, isSuperAdmin, string(permsJSON), isActive)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrAlreadyMember
	}
	return nil
}

// UpdateOrgMembership changes a member's access in an organization and keeps
// the legacy admin_users columns in sync for the default org.
func (s *Store) UpdateOrgMembership(ctx context.Context, orgID, userID uuid.UUID, isActive, isSuperAdmin bool, permissions []string) error {
	if permissions == nil {
		permissions = []string{}
	}
	permsJSON, _ := json.Marshal(permissions)
	res, err := s.DB.ExecContext(ctx, `UPDATE org_members SET is_active=$3, is_super_admin=$4, console_permissions=$5::jsonb, updated_at=NOW()
		WHERE org_id=$1 AND user_id=$2`, orgID, userID, isActive, isSuperAdmin, string(permsJSON))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// RemoveOrgMembership removes an account from an organization. When the
// account has no remaining memberships and no other org where it is the last
// super admin, the global account is deleted so the email can sign up again.
func (s *Store) RemoveOrgMembership(ctx context.Context, orgID, userID uuid.UUID) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `DELETE FROM org_members WHERE org_id=$1 AND user_id=$2`, orgID, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	var remaining int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM org_members WHERE user_id=$1`, userID).Scan(&remaining); err != nil {
		return err
	}
	if remaining == 0 {
		if _, err := tx.ExecContext(ctx, `DELETE FROM admin_users WHERE id=$1`, userID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// CountActiveSuperAdmins counts active super admins of an org other than
// excludeUserID.
func (s *Store) CountActiveSuperAdmins(ctx context.Context, orgID uuid.UUID, excludeUserID uuid.UUID) (int, error) {
	var count int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM org_members m JOIN admin_users u ON u.id = m.user_id
		WHERE m.org_id=$1 AND m.is_active AND u.is_active AND m.is_super_admin AND m.user_id <> $2`, orgID, excludeUserID).Scan(&count)
	return count, err
}

// ListOrgMembers returns the members of an organization with membership flags.
func (s *Store) ListOrgMembers(ctx context.Context, orgID uuid.UUID) ([]AdminUser, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT u.id::text, u.email, u.password_hash, u.first_name, u.last_name,
		(u.is_active AND m.is_active), m.is_super_admin, m.console_permissions, u.created_at, u.updated_at
		FROM org_members m JOIN admin_users u ON u.id = m.user_id
		WHERE m.org_id = $1 ORDER BY lower(u.email)`, orgID)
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

// CreateUserAccount creates a global account without organization membership.
func (s *Store) CreateUserAccount(ctx context.Context, email, passwordHash, firstName, lastName string) (*AdminUser, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	row := s.DB.QueryRowContext(ctx, `INSERT INTO admin_users (email, password_hash, first_name, last_name)
		VALUES ($1,$2,$3,$4) RETURNING `+adminUserColumns, email, passwordHash, firstName, lastName)
	user, err := scanAdminUser(row)
	if err != nil {
		return nil, mapEmailErr(err)
	}
	return user, nil
}

func slugifyOrg(name string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			lastDash = false
		default:
			if !lastDash && b.Len() > 0 {
				b.WriteByte('-')
				lastDash = true
			}
		}
		if b.Len() >= 40 {
			break
		}
	}
	slug := strings.Trim(b.String(), "-")
	if slug == "" {
		slug = "org"
	}
	return slug
}

// CreateOrganizationWithOwner creates an organization, makes userID its first
// super admin and seeds the organization's built-in control-plane catalog
// (16 built-in skills and the canonical 11-stage workflow).
func (s *Store) CreateOrganizationWithOwner(ctx context.Context, name string, userID uuid.UUID) (*Organization, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 80 {
		return nil, fmt.Errorf("organization name must be 1-80 characters")
	}
	base := slugifyOrg(name)
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var org *Organization
	for attempt := 0; attempt < 50; attempt++ {
		slug := base
		if attempt > 0 {
			slug = fmt.Sprintf("%s-%d", base, attempt+1)
		}
		var exists bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM organizations WHERE lower(slug) = lower($1))`, slug).Scan(&exists); err != nil {
			return nil, err
		}
		if exists {
			continue
		}
		row := tx.QueryRowContext(ctx, `INSERT INTO organizations (name, slug) VALUES ($1,$2) RETURNING `+orgColumns, name, slug)
		org, err = scanOrg(row)
		if err != nil {
			return nil, err
		}
		break
	}
	if org == nil {
		return nil, fmt.Errorf("could not allocate an organization slug")
	}
	orgID, err := uuid.Parse(org.ID)
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO org_members (org_id, user_id, is_super_admin, console_permissions, is_active)
		VALUES ($1,$2,TRUE,'[]'::jsonb,TRUE)`, orgID, userID); err != nil {
		return nil, err
	}
	if err := seedOrgControlPlaneTx(ctx, tx, orgID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return org, nil
}

// SeedOrgControlPlane copies the built-in skills and the canonical workflow
// from the default organization into orgID. Idempotent.
func (s *Store) SeedOrgControlPlane(ctx context.Context, orgID uuid.UUID) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := seedOrgControlPlaneTx(ctx, tx, orgID); err != nil {
		return err
	}
	return tx.Commit()
}

func seedOrgControlPlaneTx(ctx context.Context, tx *sql.Tx, orgID uuid.UUID) error {
	if orgID == DefaultOrgID {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO agent_skills
		(org_id, key, name, description, category, stage, risk_level, required_permissions, tool_names, external_side_effect, requires_approval, builtin, status)
		SELECT $1, key, name, description, category, stage, risk_level, required_permissions, tool_names, external_side_effect, requires_approval, TRUE, 'active'
		FROM agent_skills WHERE org_id = $2 AND builtin = TRUE
		ON CONFLICT DO NOTHING`, orgID, DefaultOrgID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO agent_workflows
		(org_id, key, name, description, status, builtin, version, published_version, blocks)
		SELECT $1, key, name, description, 'published', TRUE, 1, 1, blocks
		FROM agent_workflows WHERE org_id = $2 AND builtin = TRUE
		ON CONFLICT DO NOTHING`, orgID, DefaultOrgID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO agent_workflow_versions
		(org_id, workflow_id, version, name, description, blocks, status, change_note)
		SELECT w.org_id, w.id, 1, w.name, w.description, w.blocks, 'published', 'Seeded canonical 11-stage workflow'
		FROM agent_workflows w
		WHERE w.org_id = $1 AND w.builtin = TRUE
		ON CONFLICT (workflow_id, version) DO NOTHING`, orgID); err != nil {
		return err
	}
	return nil
}
