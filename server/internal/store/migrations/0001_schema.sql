-- moorCtlr core schema: operators, agent control plane, audit trail, runtime
-- traces, conversation turns and durable facts.
--
-- Security model notes:
--   * This schema never stores provider credentials, API keys or OAuth tokens.
--   * AI permissions are explicit capability keys evaluated by the service
--     catalog; these tables only store granted key lists.
--   * Every control-plane mutation is written to agent_admin_audit.

-- ── Operators ───────────────────────────────────────────────────────────────

CREATE TABLE IF NOT EXISTS admin_users (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    email TEXT NOT NULL,
    password_hash TEXT NOT NULL,
    first_name TEXT NOT NULL DEFAULT '',
    last_name TEXT NOT NULL DEFAULT '',
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    is_super_admin BOOLEAN NOT NULL DEFAULT FALSE,
    console_permissions JSONB NOT NULL DEFAULT '[]'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_admin_users_email_ci ON admin_users (lower(email));

-- Small key/value store for runtime bookkeeping (for example demo seeding).
CREATE TABLE IF NOT EXISTS agent_meta (
    key TEXT PRIMARY KEY,
    value JSONB NOT NULL DEFAULT '{}'::jsonb,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- ── Skills ──────────────────────────────────────────────────────────────────

CREATE TABLE IF NOT EXISTS agent_skills (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    key TEXT NOT NULL CHECK (length(trim(key)) BETWEEN 1 AND 80),
    name TEXT NOT NULL CHECK (length(trim(name)) BETWEEN 1 AND 80),
    description TEXT NOT NULL DEFAULT '' CHECK (length(description) <= 500),
    category TEXT NOT NULL DEFAULT 'General' CHECK (length(category) <= 60),
    stage TEXT NOT NULL CHECK (stage IN (
        'listen', 'identify', 'classify', 'research', 'match', 'value',
        'draft', 'validate', 'approve', 'execute', 'learn'
    )),
    risk_level TEXT NOT NULL DEFAULT 'low' CHECK (risk_level IN ('low', 'medium', 'high', 'critical')),
    required_permissions JSONB NOT NULL DEFAULT '[]'::jsonb,
    tool_names JSONB NOT NULL DEFAULT '[]'::jsonb,
    external_side_effect BOOLEAN NOT NULL DEFAULT FALSE,
    requires_approval BOOLEAN NOT NULL DEFAULT FALSE,
    builtin BOOLEAN NOT NULL DEFAULT FALSE,
    status TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'disabled')),
    created_by UUID,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_agent_skills_key_ci ON agent_skills (lower(key));
CREATE INDEX IF NOT EXISTS idx_agent_skills_stage ON agent_skills (stage);

-- ── Agents ──────────────────────────────────────────────────────────────────

CREATE TABLE IF NOT EXISTS agent_definitions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    key TEXT NOT NULL CHECK (length(trim(key)) BETWEEN 1 AND 80),
    name TEXT NOT NULL CHECK (length(trim(name)) BETWEEN 1 AND 80),
    description TEXT NOT NULL DEFAULT '' CHECK (length(description) <= 500),
    role TEXT NOT NULL DEFAULT '' CHECK (length(role) <= 80),
    instructions TEXT NOT NULL DEFAULT '' CHECK (length(instructions) <= 16000),
    model TEXT NOT NULL DEFAULT '' CHECK (length(model) <= 80),
    status TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'active', 'paused', 'archived')),
    autonomy TEXT NOT NULL DEFAULT 'suggest' CHECK (autonomy IN (
        'suggest', 'draft_only', 'execute_with_approval', 'execute_auto'
    )),
    permissions JSONB NOT NULL DEFAULT '[]'::jsonb,
    skills JSONB NOT NULL DEFAULT '[]'::jsonb,
    guardrails JSONB NOT NULL DEFAULT '{"require_human_approval": true, "allowed_channels": [], "max_actions_per_day": 10}'::jsonb,
    created_by UUID,
    updated_by UUID,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_agent_definitions_key_ci ON agent_definitions (lower(key));
CREATE INDEX IF NOT EXISTS idx_agent_definitions_status ON agent_definitions (status);

-- ── Teams ───────────────────────────────────────────────────────────────────

CREATE TABLE IF NOT EXISTS agent_teams (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    key TEXT NOT NULL CHECK (length(trim(key)) BETWEEN 1 AND 80),
    name TEXT NOT NULL CHECK (length(trim(name)) BETWEEN 1 AND 80),
    description TEXT NOT NULL DEFAULT '' CHECK (length(description) <= 500),
    goal TEXT NOT NULL DEFAULT '' CHECK (length(goal) <= 500),
    orchestration_mode TEXT NOT NULL DEFAULT 'sequential' CHECK (orchestration_mode IN (
        'sequential', 'parallel', 'router', 'review'
    )),
    status TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'active', 'paused', 'archived')),
    permissions JSONB NOT NULL DEFAULT '[]'::jsonb,
    guardrails JSONB NOT NULL DEFAULT '{"require_human_approval": true, "allowed_channels": [], "max_actions_per_day": 10}'::jsonb,
    created_by UUID,
    updated_by UUID,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_agent_teams_key_ci ON agent_teams (lower(key));

CREATE TABLE IF NOT EXISTS agent_team_members (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    team_id UUID NOT NULL REFERENCES agent_teams(id) ON DELETE CASCADE,
    agent_id UUID NOT NULL REFERENCES agent_definitions(id) ON DELETE RESTRICT,
    role TEXT NOT NULL DEFAULT 'specialist' CHECK (length(role) <= 80),
    stage TEXT NOT NULL CHECK (stage IN (
        'listen', 'identify', 'classify', 'research', 'match', 'value',
        'draft', 'validate', 'approve', 'execute', 'learn'
    )),
    handoff_rule TEXT NOT NULL DEFAULT '' CHECK (length(handoff_rule) <= 300),
    position INTEGER NOT NULL DEFAULT 0 CHECK (position >= 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (team_id, agent_id)
);
CREATE INDEX IF NOT EXISTS idx_agent_team_members_team ON agent_team_members (team_id, position);
CREATE INDEX IF NOT EXISTS idx_agent_team_members_agent ON agent_team_members (agent_id);

-- ── Workflows ───────────────────────────────────────────────────────────────

CREATE TABLE IF NOT EXISTS agent_workflows (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    key TEXT NOT NULL CHECK (length(trim(key)) BETWEEN 1 AND 80),
    name TEXT NOT NULL CHECK (length(trim(name)) BETWEEN 1 AND 100),
    description TEXT NOT NULL DEFAULT '' CHECK (length(description) <= 500),
    status TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'published', 'archived')),
    builtin BOOLEAN NOT NULL DEFAULT FALSE,
    version INTEGER NOT NULL DEFAULT 1 CHECK (version > 0),
    published_version INTEGER CHECK (published_version IS NULL OR published_version > 0),
    blocks JSONB NOT NULL DEFAULT '[]'::jsonb,
    created_by UUID,
    updated_by UUID,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_agent_workflows_key_ci ON agent_workflows (lower(key));

CREATE TABLE IF NOT EXISTS agent_workflow_versions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workflow_id UUID NOT NULL REFERENCES agent_workflows(id) ON DELETE CASCADE,
    version INTEGER NOT NULL CHECK (version > 0),
    name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    blocks JSONB NOT NULL DEFAULT '[]'::jsonb,
    status TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'published', 'archived')),
    change_note TEXT NOT NULL DEFAULT '' CHECK (length(change_note) <= 300),
    created_by UUID,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (workflow_id, version)
);

-- ── Audit trail ─────────────────────────────────────────────────────────────

CREATE TABLE IF NOT EXISTS agent_admin_audit (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    actor_user_id UUID,
    actor_email TEXT NOT NULL DEFAULT '',
    action TEXT NOT NULL,
    target_type TEXT NOT NULL DEFAULT '',
    target_id TEXT NOT NULL DEFAULT '',
    before JSONB NOT NULL DEFAULT '{}'::jsonb,
    after JSONB NOT NULL DEFAULT '{}'::jsonb,
    trace_id TEXT NOT NULL DEFAULT '',
    reason TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_agent_admin_audit_created ON agent_admin_audit (created_at DESC);
CREATE INDEX IF NOT EXISTS idx_agent_admin_audit_actor ON agent_admin_audit (actor_user_id, created_at DESC);

-- ── Execution traces ────────────────────────────────────────────────────────

CREATE TABLE IF NOT EXISTS agent_trace_runs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    trace_id TEXT NOT NULL UNIQUE,
    actor_id UUID,
    agent_id UUID,
    team_id UUID,
    kind TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'running'
        CHECK (status IN ('running', 'succeeded', 'failed', 'cancelled')),
    started_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    finished_at TIMESTAMPTZ,
    duration_ms BIGINT NOT NULL DEFAULT 0,
    input JSONB NOT NULL DEFAULT '{}'::jsonb,
    output JSONB NOT NULL DEFAULT '{}'::jsonb,
    error TEXT NOT NULL DEFAULT '',
    model TEXT NOT NULL DEFAULT '',
    prompt_version TEXT NOT NULL DEFAULT '',
    total_tokens INTEGER NOT NULL DEFAULT 0,
    total_cost_usd NUMERIC(12, 6) NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_agent_trace_runs_started ON agent_trace_runs (started_at DESC);
CREATE INDEX IF NOT EXISTS idx_agent_trace_runs_agent_started ON agent_trace_runs (agent_id, started_at DESC);
CREATE INDEX IF NOT EXISTS idx_agent_trace_runs_kind_status ON agent_trace_runs (kind, status, started_at DESC);

CREATE TABLE IF NOT EXISTS agent_trace_spans (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    trace_id TEXT NOT NULL,
    stage TEXT NOT NULL,
    name TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'running'
        CHECK (status IN ('running', 'succeeded', 'failed', 'skipped')),
    started_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    finished_at TIMESTAMPTZ,
    duration_ms BIGINT NOT NULL DEFAULT 0,
    input JSONB NOT NULL DEFAULT '{}'::jsonb,
    output JSONB NOT NULL DEFAULT '{}'::jsonb,
    model TEXT NOT NULL DEFAULT '',
    prompt_version TEXT NOT NULL DEFAULT '',
    tool_name TEXT NOT NULL DEFAULT '',
    tool_args JSONB NOT NULL DEFAULT '{}'::jsonb,
    tokens_in INTEGER NOT NULL DEFAULT 0,
    tokens_out INTEGER NOT NULL DEFAULT 0,
    cost_usd NUMERIC(12, 6) NOT NULL DEFAULT 0,
    error TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_agent_trace_spans_trace ON agent_trace_spans (trace_id, started_at);
CREATE INDEX IF NOT EXISTS idx_agent_trace_spans_stage_status ON agent_trace_spans (stage, status, started_at DESC);

CREATE TABLE IF NOT EXISTS agent_model_calls (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    trace_id TEXT NOT NULL,
    span_id UUID,
    provider TEXT NOT NULL DEFAULT 'openai-compatible',
    model TEXT NOT NULL DEFAULT '',
    prompt_version TEXT NOT NULL DEFAULT '',
    tokens_in INTEGER NOT NULL DEFAULT 0,
    tokens_out INTEGER NOT NULL DEFAULT 0,
    cost_usd NUMERIC(12, 6) NOT NULL DEFAULT 0,
    duration_ms BIGINT NOT NULL DEFAULT 0,
    status TEXT NOT NULL DEFAULT 'succeeded',
    error TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_agent_model_calls_trace ON agent_model_calls (trace_id);
CREATE INDEX IF NOT EXISTS idx_agent_model_calls_created ON agent_model_calls (created_at DESC);

-- ── Conversation turns and durable facts ────────────────────────────────────

CREATE TABLE IF NOT EXISTS agent_turns (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    agent_id UUID NOT NULL REFERENCES agent_definitions(id) ON DELETE CASCADE,
    session_id TEXT NOT NULL DEFAULT 'console' CHECK (length(session_id) BETWEEN 1 AND 80),
    role TEXT NOT NULL CHECK (role IN ('user', 'assistant', 'system')),
    content TEXT NOT NULL,
    token_count INTEGER NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_agent_turns_scope ON agent_turns (agent_id, session_id, created_at);
CREATE INDEX IF NOT EXISTS idx_agent_turns_created ON agent_turns (created_at DESC);

CREATE TABLE IF NOT EXISTS agent_memories (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    agent_id UUID NOT NULL REFERENCES agent_definitions(id) ON DELETE CASCADE,
    memory_key TEXT NOT NULL CHECK (length(memory_key) BETWEEN 1 AND 80),
    content TEXT NOT NULL CHECK (length(content) BETWEEN 1 AND 4000),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (agent_id, memory_key)
);
CREATE INDEX IF NOT EXISTS idx_agent_memories_agent_updated ON agent_memories (agent_id, updated_at DESC);
