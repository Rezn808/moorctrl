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

// Connected-tool store errors.
var (
	ErrToolNameExists     = errors.New("tool name already exists")
	ErrMCPServerNameTaken = errors.New("MCP server name already exists")
	ErrMCPServerSlugTaken = errors.New("MCP server slug already exists")
)

// CustomTool is an operator-defined HTTP tool exposed to agents whose
// effective permissions include all of RequiredPermissions. Header values are
// stored encrypted and never returned by the API.
type CustomTool struct {
	ID                  string          `json:"id"`
	OrgID               string          `json:"-"`
	Name                string          `json:"name"`
	Description         string          `json:"description"`
	Method              string          `json:"method"`
	URL                 string          `json:"url"`
	HeadersCiphertext   string          `json:"-"`
	HeaderNames         []string        `json:"header_names"`
	Parameters          json.RawMessage `json:"parameters"`
	RequiredPermissions []string        `json:"required_permissions"`
	TimeoutMS           int             `json:"timeout_ms"`
	Status              string          `json:"status"`
	LastTestedAt        *time.Time      `json:"last_tested_at"`
	LastError           string          `json:"last_error"`
	CreatedAt           time.Time       `json:"created_at"`
	UpdatedAt           time.Time       `json:"updated_at"`
}

// MCPTool is one tool discovered on a remote MCP server.
type MCPTool struct {
	Name        string          `json:"name"`
	ExposedName string          `json:"exposed_name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"input_schema"`
	Enabled     bool            `json:"enabled"`
}

// MCPServer is a connected remote MCP server (Streamable HTTP). Header values
// (bearer tokens, API keys) are stored encrypted and never returned.
type MCPServer struct {
	ID                  string          `json:"id"`
	OrgID               string          `json:"-"`
	Name                string          `json:"name"`
	Slug                string          `json:"slug"`
	URL                 string          `json:"url"`
	HeadersCiphertext   string          `json:"-"`
	HeaderNames         []string        `json:"header_names"`
	RequiredPermissions []string        `json:"required_permissions"`
	Status              string          `json:"status"`
	Tools               []MCPTool       `json:"tools"`
	ProtocolVersion     string          `json:"protocol_version"`
	ServerInfo          json.RawMessage `json:"server_info"`
	LastRefreshedAt     *time.Time      `json:"last_refreshed_at"`
	LastError           string          `json:"last_error"`
	CreatedAt           time.Time       `json:"created_at"`
	UpdatedAt           time.Time       `json:"updated_at"`
}

const customToolColumns = `id::text, org_id::text, name, description, method, url,
	headers_ciphertext, header_names, parameters, required_permissions, timeout_ms, status,
	last_tested_at, last_error, created_at, updated_at`

func scanCustomTool(row interface{ Scan(dest ...any) error }) (*CustomTool, error) {
	var t CustomTool
	var names, params, perms []byte
	var tested sql.NullTime
	if err := row.Scan(&t.ID, &t.OrgID, &t.Name, &t.Description, &t.Method, &t.URL,
		&t.HeadersCiphertext, &names, &params, &perms, &t.TimeoutMS, &t.Status,
		&tested, &t.LastError, &t.CreatedAt, &t.UpdatedAt); err != nil {
		return nil, err
	}
	t.HeaderNames = decodeJSONStringSlice(names)
	t.RequiredPermissions = decodeJSONStringSlice(perms)
	if len(params) == 0 {
		params = []byte(`{"type":"object","properties":{}}`)
	}
	t.Parameters = json.RawMessage(params)
	if tested.Valid {
		tm := tested.Time
		t.LastTestedAt = &tm
	}
	return &t, nil
}

func decodeJSONStringSlice(raw []byte) []string {
	out := []string{}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &out)
		if out == nil {
			out = []string{}
		}
	}
	return out
}

func mapCustomToolErr(err error) error {
	var pqErr *pq.Error
	if errors.As(err, &pqErr) && pqErr.Code == "23505" {
		return ErrToolNameExists
	}
	return err
}

// ListCustomTools returns the organization's HTTP tools ordered by name.
func (s *Store) ListCustomTools(ctx context.Context) ([]CustomTool, error) {
	org, err := OrgIDFrom(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT `+customToolColumns+` FROM agent_custom_tools
		WHERE org_id = $1 ORDER BY name`, org)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CustomTool{}
	for rows.Next() {
		t, err := scanCustomTool(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

// GetCustomTool loads one HTTP tool in the organization.
func (s *Store) GetCustomTool(ctx context.Context, id uuid.UUID) (*CustomTool, error) {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return nil, oerr
	}
	row := s.DB.QueryRowContext(ctx, `SELECT `+customToolColumns+` FROM agent_custom_tools WHERE id = $1 AND org_id = $2`, id, org)
	t, err := scanCustomTool(row)
	if err != nil {
		if IsNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return t, nil
}

// CreateCustomTool inserts an HTTP tool. Names are unique per organization.
func (s *Store) CreateCustomTool(ctx context.Context, t CustomTool, actorID uuid.UUID) (*CustomTool, error) {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return nil, oerr
	}
	if len(t.Parameters) == 0 {
		t.Parameters = json.RawMessage(`{"type":"object","properties":{}}`)
	}
	if t.HeaderNames == nil {
		t.HeaderNames = []string{}
	}
	if t.RequiredPermissions == nil {
		t.RequiredPermissions = []string{}
	}
	if t.TimeoutMS <= 0 {
		t.TimeoutMS = 15000
	}
	if t.Status == "" {
		t.Status = "active"
	}
	namesJSON, _ := json.Marshal(t.HeaderNames)
	permsJSON, _ := json.Marshal(t.RequiredPermissions)
	row := s.DB.QueryRowContext(ctx, `INSERT INTO agent_custom_tools
		(org_id, name, description, method, url, headers_ciphertext, header_names, parameters,
		 required_permissions, timeout_ms, status, created_by, updated_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb,$8::jsonb,$9::jsonb,$10,$11,$12,$12)
		RETURNING `+customToolColumns,
		org, t.Name, t.Description, t.Method, t.URL, t.HeadersCiphertext, string(namesJSON), string(t.Parameters),
		string(permsJSON), t.TimeoutMS, t.Status, uuidArg(actorID))
	created, err := scanCustomTool(row)
	if err != nil {
		return nil, mapCustomToolErr(err)
	}
	return created, nil
}

// UpdateCustomTool replaces an HTTP tool definition (name is immutable).
func (s *Store) UpdateCustomTool(ctx context.Context, id uuid.UUID, t CustomTool, actorID uuid.UUID) (*CustomTool, error) {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return nil, oerr
	}
	if len(t.Parameters) == 0 {
		t.Parameters = json.RawMessage(`{"type":"object","properties":{}}`)
	}
	if t.HeaderNames == nil {
		t.HeaderNames = []string{}
	}
	if t.RequiredPermissions == nil {
		t.RequiredPermissions = []string{}
	}
	namesJSON, _ := json.Marshal(t.HeaderNames)
	permsJSON, _ := json.Marshal(t.RequiredPermissions)
	row := s.DB.QueryRowContext(ctx, `UPDATE agent_custom_tools SET
		description = $3, method = $4, url = $5, headers_ciphertext = $6, header_names = $7::jsonb,
		parameters = $8::jsonb, required_permissions = $9::jsonb, timeout_ms = $10, status = $11,
		updated_by = $12, updated_at = NOW()
		WHERE id = $1 AND org_id = $2
		RETURNING `+customToolColumns,
		id, org, t.Description, t.Method, t.URL, t.HeadersCiphertext, string(namesJSON),
		string(t.Parameters), string(permsJSON), t.TimeoutMS, t.Status, uuidArg(actorID))
	updated, err := scanCustomTool(row)
	if err != nil {
		if IsNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, mapCustomToolErr(err)
	}
	return updated, nil
}

// DeleteCustomTool removes an HTTP tool in the organization.
func (s *Store) DeleteCustomTool(ctx context.Context, id uuid.UUID) error {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return oerr
	}
	res, err := s.DB.ExecContext(ctx, `DELETE FROM agent_custom_tools WHERE id = $1 AND org_id = $2`, id, org)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// RecordCustomToolTest stores the outcome of a test call on the tool row.
func (s *Store) RecordCustomToolTest(ctx context.Context, id uuid.UUID, errText string) error {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return oerr
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE agent_custom_tools SET last_tested_at = NOW(), last_error = $3
		WHERE id = $1 AND org_id = $2`, id, org, clipError(errText))
	return err
}

const mcpServerColumns = `id::text, org_id::text, name, slug, url,
	headers_ciphertext, header_names, required_permissions, status, tools,
	protocol_version, server_info, last_refreshed_at, last_error, created_at, updated_at`

func scanMCPServer(row interface{ Scan(dest ...any) error }) (*MCPServer, error) {
	var m MCPServer
	var names, perms, toolsRaw, info []byte
	var refreshed sql.NullTime
	if err := row.Scan(&m.ID, &m.OrgID, &m.Name, &m.Slug, &m.URL,
		&m.HeadersCiphertext, &names, &perms, &m.Status, &toolsRaw,
		&m.ProtocolVersion, &info, &refreshed, &m.LastError, &m.CreatedAt, &m.UpdatedAt); err != nil {
		return nil, err
	}
	m.HeaderNames = decodeJSONStringSlice(names)
	m.RequiredPermissions = decodeJSONStringSlice(perms)
	m.Tools = []MCPTool{}
	if len(toolsRaw) > 0 {
		_ = json.Unmarshal(toolsRaw, &m.Tools)
		if m.Tools == nil {
			m.Tools = []MCPTool{}
		}
	}
	for i := range m.Tools {
		if len(m.Tools[i].InputSchema) == 0 {
			m.Tools[i].InputSchema = json.RawMessage(`{"type":"object","properties":{}}`)
		}
	}
	if len(info) == 0 {
		info = []byte(`{}`)
	}
	m.ServerInfo = json.RawMessage(info)
	if refreshed.Valid {
		t := refreshed.Time
		m.LastRefreshedAt = &t
	}
	return &m, nil
}

func mapMCPServerErr(err error) error {
	var pqErr *pq.Error
	if errors.As(err, &pqErr) && pqErr.Code == "23505" {
		switch pqErr.Constraint {
		case "idx_agent_mcp_servers_org_slug":
			return ErrMCPServerSlugTaken
		case "idx_agent_mcp_servers_org_name_ci":
			return ErrMCPServerNameTaken
		}
	}
	return err
}

func marshalMCPTools(tools []MCPTool) string {
	if tools == nil {
		tools = []MCPTool{}
	}
	raw, _ := json.Marshal(tools)
	return string(raw)
}

// ListMCPServers returns the organization's connected MCP servers.
func (s *Store) ListMCPServers(ctx context.Context) ([]MCPServer, error) {
	org, err := OrgIDFrom(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT `+mcpServerColumns+` FROM agent_mcp_servers
		WHERE org_id = $1 ORDER BY lower(name), created_at`, org)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MCPServer{}
	for rows.Next() {
		m, err := scanMCPServer(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *m)
	}
	return out, rows.Err()
}

// GetMCPServer loads one MCP server in the organization.
func (s *Store) GetMCPServer(ctx context.Context, id uuid.UUID) (*MCPServer, error) {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return nil, oerr
	}
	row := s.DB.QueryRowContext(ctx, `SELECT `+mcpServerColumns+` FROM agent_mcp_servers WHERE id = $1 AND org_id = $2`, id, org)
	m, err := scanMCPServer(row)
	if err != nil {
		if IsNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return m, nil
}

// CreateMCPServer inserts an MCP server with its first discovery snapshot.
func (s *Store) CreateMCPServer(ctx context.Context, m MCPServer, actorID uuid.UUID) (*MCPServer, error) {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return nil, oerr
	}
	if m.HeaderNames == nil {
		m.HeaderNames = []string{}
	}
	if m.RequiredPermissions == nil {
		m.RequiredPermissions = []string{}
	}
	if len(m.ServerInfo) == 0 {
		m.ServerInfo = json.RawMessage(`{}`)
	}
	namesJSON, _ := json.Marshal(m.HeaderNames)
	permsJSON, _ := json.Marshal(m.RequiredPermissions)
	row := s.DB.QueryRowContext(ctx, `INSERT INTO agent_mcp_servers
		(org_id, name, slug, url, headers_ciphertext, header_names, required_permissions, status,
		 tools, protocol_version, server_info, last_refreshed_at, last_error, created_by, updated_by)
		VALUES ($1,$2,$3,$4,$5,$6::jsonb,$7::jsonb,$8,$9::jsonb,$10,$11::jsonb,NOW(),$12,$13,$13)
		RETURNING `+mcpServerColumns,
		org, m.Name, m.Slug, m.URL, m.HeadersCiphertext, string(namesJSON), string(permsJSON), m.Status,
		marshalMCPTools(m.Tools), m.ProtocolVersion, string(m.ServerInfo), clipError(m.LastError), uuidArg(actorID))
	created, err := scanMCPServer(row)
	if err != nil {
		return nil, mapMCPServerErr(err)
	}
	return created, nil
}

// UpdateMCPServer replaces an MCP server's editable fields and discovery state.
func (s *Store) UpdateMCPServer(ctx context.Context, id uuid.UUID, m MCPServer, actorID uuid.UUID) (*MCPServer, error) {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return nil, oerr
	}
	if m.HeaderNames == nil {
		m.HeaderNames = []string{}
	}
	if m.RequiredPermissions == nil {
		m.RequiredPermissions = []string{}
	}
	if len(m.ServerInfo) == 0 {
		m.ServerInfo = json.RawMessage(`{}`)
	}
	namesJSON, _ := json.Marshal(m.HeaderNames)
	permsJSON, _ := json.Marshal(m.RequiredPermissions)
	row := s.DB.QueryRowContext(ctx, `UPDATE agent_mcp_servers SET
		name = $3, url = $4, headers_ciphertext = $5, header_names = $6::jsonb,
		required_permissions = $7::jsonb, status = $8, tools = $9::jsonb,
		protocol_version = $10, server_info = $11::jsonb, last_refreshed_at = $12,
		last_error = $13, updated_by = $14, updated_at = NOW()
		WHERE id = $1 AND org_id = $2
		RETURNING `+mcpServerColumns,
		id, org, m.Name, m.URL, m.HeadersCiphertext, string(namesJSON), string(permsJSON), m.Status,
		marshalMCPTools(m.Tools), m.ProtocolVersion, string(m.ServerInfo), m.LastRefreshedAt,
		clipError(m.LastError), uuidArg(actorID))
	updated, err := scanMCPServer(row)
	if err != nil {
		if IsNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, mapMCPServerErr(err)
	}
	return updated, nil
}

// DeleteMCPServer removes an MCP server in the organization.
func (s *Store) DeleteMCPServer(ctx context.Context, id uuid.UUID) error {
	org, oerr := OrgIDFrom(ctx)
	if oerr != nil {
		return oerr
	}
	res, err := s.DB.ExecContext(ctx, `DELETE FROM agent_mcp_servers WHERE id = $1 AND org_id = $2`, id, org)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func clipError(s string) string {
	const max = 500
	if len(s) > max {
		return s[:max]
	}
	return s
}
