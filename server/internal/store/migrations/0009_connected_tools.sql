-- Connected runtime tools: operator-defined HTTP tools and remote MCP servers.
--
-- Security notes:
--   * All tables are organization-scoped (org_id) and accessed through the
--     tenant-aware store layer.
--   * Outbound header values (API keys, bearer tokens) are sealed with
--     AES-256-GCM; API responses only expose header names and presence flags.
--   * Connected tools are offered to an agent only when its effective AI
--     permissions include every permission listed in required_permissions.

CREATE TABLE IF NOT EXISTS agent_custom_tools (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    name TEXT NOT NULL CHECK (name ~ '^[a-z][a-z0-9_]{1,47}$'),
    description TEXT NOT NULL DEFAULT '' CHECK (length(description) <= 800),
    method TEXT NOT NULL DEFAULT 'POST' CHECK (method IN ('GET', 'POST')),
    url TEXT NOT NULL CHECK (length(url) BETWEEN 1 AND 1000),
    headers_ciphertext TEXT NOT NULL DEFAULT '',
    header_names JSONB NOT NULL DEFAULT '[]'::jsonb,
    parameters JSONB NOT NULL DEFAULT '{"type":"object","properties":{}}'::jsonb,
    required_permissions JSONB NOT NULL DEFAULT '[]'::jsonb,
    timeout_ms INTEGER NOT NULL DEFAULT 15000 CHECK (timeout_ms BETWEEN 1000 AND 30000),
    status TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'disabled')),
    last_tested_at TIMESTAMPTZ,
    last_error TEXT NOT NULL DEFAULT '',
    created_by UUID,
    updated_by UUID,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_agent_custom_tools_org_name
    ON agent_custom_tools (org_id, name);
CREATE INDEX IF NOT EXISTS idx_agent_custom_tools_org_created
    ON agent_custom_tools (org_id, created_at);

CREATE TABLE IF NOT EXISTS agent_mcp_servers (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    name TEXT NOT NULL CHECK (length(trim(name)) BETWEEN 1 AND 80),
    slug TEXT NOT NULL CHECK (slug ~ '^[a-z][a-z0-9_]{1,23}$'),
    url TEXT NOT NULL CHECK (length(url) BETWEEN 1 AND 1000),
    headers_ciphertext TEXT NOT NULL DEFAULT '',
    header_names JSONB NOT NULL DEFAULT '[]'::jsonb,
    required_permissions JSONB NOT NULL DEFAULT '[]'::jsonb,
    status TEXT NOT NULL DEFAULT 'connected' CHECK (status IN ('connected', 'error', 'disabled')),
    tools JSONB NOT NULL DEFAULT '[]'::jsonb,
    protocol_version TEXT NOT NULL DEFAULT '',
    server_info JSONB NOT NULL DEFAULT '{}'::jsonb,
    last_refreshed_at TIMESTAMPTZ,
    last_error TEXT NOT NULL DEFAULT '',
    created_by UUID,
    updated_by UUID,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_agent_mcp_servers_org_slug
    ON agent_mcp_servers (org_id, slug);
CREATE UNIQUE INDEX IF NOT EXISTS idx_agent_mcp_servers_org_name_ci
    ON agent_mcp_servers (org_id, lower(name));
CREATE INDEX IF NOT EXISTS idx_agent_mcp_servers_org_created
    ON agent_mcp_servers (org_id, created_at);
