-- Multi-tenant organizations.
--
-- Every tenant-scoped table gets an org_id. Accounts (admin_users) are global
-- identities; per-organization access lives in org_members. Existing
-- single-tenant installs are attached to a deterministic default organization
-- so upgrades keep working without manual steps.

CREATE TABLE IF NOT EXISTS organizations (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name TEXT NOT NULL CHECK (length(trim(name)) BETWEEN 1 AND 80),
    slug TEXT NOT NULL CHECK (length(trim(slug)) BETWEEN 1 AND 60),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_organizations_slug_ci ON organizations (lower(slug));

INSERT INTO organizations (id, name, slug)
VALUES ('00000000-0000-0000-0000-000000000001', 'Default', 'default')
ON CONFLICT DO NOTHING;

CREATE TABLE IF NOT EXISTS org_members (
    org_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES admin_users(id) ON DELETE CASCADE,
    is_super_admin BOOLEAN NOT NULL DEFAULT FALSE,
    console_permissions JSONB NOT NULL DEFAULT '[]'::jsonb,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (org_id, user_id)
);
CREATE INDEX IF NOT EXISTS idx_org_members_user ON org_members (user_id);

INSERT INTO org_members (org_id, user_id, is_super_admin, console_permissions, is_active)
SELECT '00000000-0000-0000-0000-000000000001', id, is_super_admin, console_permissions, is_active
FROM admin_users
ON CONFLICT (org_id, user_id) DO NOTHING;

-- Attach every existing tenant row to the default organization.
DO $$
DECLARE
    t TEXT;
    default_org CONSTANT UUID := '00000000-0000-0000-0000-000000000001';
BEGIN
    FOREACH t IN ARRAY ARRAY[
        'agent_skills', 'agent_definitions', 'agent_teams', 'agent_team_members',
        'agent_workflows', 'agent_workflow_versions', 'agent_admin_audit',
        'agent_trace_runs', 'agent_trace_spans', 'agent_model_calls',
        'agent_turns', 'agent_memories', 'agent_provider_connections',
        'agent_jobs', 'agent_events'
    ] LOOP
        EXECUTE format('ALTER TABLE %I ADD COLUMN IF NOT EXISTS org_id UUID REFERENCES organizations(id) ON DELETE CASCADE', t);
        EXECUTE format('UPDATE %I SET org_id = $1 WHERE org_id IS NULL', t) USING default_org;
        EXECUTE format('ALTER TABLE %I ALTER COLUMN org_id SET NOT NULL', t);
    END LOOP;
END $$;

-- Keys and provider names are unique per organization, not globally.
DROP INDEX IF EXISTS idx_agent_skills_key_ci;
CREATE UNIQUE INDEX IF NOT EXISTS idx_agent_skills_org_key_ci ON agent_skills (org_id, lower(key));
DROP INDEX IF EXISTS idx_agent_definitions_key_ci;
CREATE UNIQUE INDEX IF NOT EXISTS idx_agent_definitions_org_key_ci ON agent_definitions (org_id, lower(key));
DROP INDEX IF EXISTS idx_agent_teams_key_ci;
CREATE UNIQUE INDEX IF NOT EXISTS idx_agent_teams_org_key_ci ON agent_teams (org_id, lower(key));
DROP INDEX IF EXISTS idx_agent_workflows_key_ci;
CREATE UNIQUE INDEX IF NOT EXISTS idx_agent_workflows_org_key_ci ON agent_workflows (org_id, lower(key));
DROP INDEX IF EXISTS idx_agent_provider_connections_name_ci;
CREATE UNIQUE INDEX IF NOT EXISTS idx_agent_provider_connections_org_name_ci ON agent_provider_connections (org_id, lower(name));

CREATE INDEX IF NOT EXISTS idx_agent_admin_audit_org_created ON agent_admin_audit (org_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_agent_trace_runs_org_started ON agent_trace_runs (org_id, started_at DESC);
CREATE INDEX IF NOT EXISTS idx_agent_turns_org_created ON agent_turns (org_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_agent_memories_org_agent ON agent_memories (org_id, agent_id, updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_agent_provider_connections_org ON agent_provider_connections (org_id, is_default, created_at);
CREATE INDEX IF NOT EXISTS idx_agent_jobs_org_created ON agent_jobs (org_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_agent_events_org_created ON agent_events (org_id, created_at DESC);
