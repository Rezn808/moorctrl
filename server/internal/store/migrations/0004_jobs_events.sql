-- Durable background jobs, domain events and provider health tracking.
--
-- Security notes:
--   * Job payloads and event payloads follow the same redaction rules as
--     traces and audit entries: never include API keys or credentials.
--   * Events drive follow-up work (for example probing a provider after it is
--     created or after a run fails); jobs execute the work with bounded retries.

ALTER TABLE agent_provider_connections
    ADD COLUMN IF NOT EXISTS health_status TEXT NOT NULL DEFAULT 'unknown'
        CHECK (health_status IN ('unknown', 'healthy', 'unhealthy')),
    ADD COLUMN IF NOT EXISTS health_error TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS last_checked_at TIMESTAMPTZ;

CREATE TABLE IF NOT EXISTS agent_jobs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    kind TEXT NOT NULL CHECK (length(trim(kind)) BETWEEN 1 AND 80),
    status TEXT NOT NULL DEFAULT 'queued'
        CHECK (status IN ('queued', 'running', 'succeeded', 'failed', 'dead')),
    payload JSONB NOT NULL DEFAULT '{}'::jsonb,
    result JSONB NOT NULL DEFAULT '{}'::jsonb,
    error TEXT NOT NULL DEFAULT '',
    attempts INTEGER NOT NULL DEFAULT 0,
    max_attempts INTEGER NOT NULL DEFAULT 3 CHECK (max_attempts BETWEEN 1 AND 10),
    run_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    started_at TIMESTAMPTZ,
    finished_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_agent_jobs_claim ON agent_jobs (status, run_at);
CREATE INDEX IF NOT EXISTS idx_agent_jobs_created ON agent_jobs (created_at DESC);
CREATE INDEX IF NOT EXISTS idx_agent_jobs_kind ON agent_jobs (kind, created_at DESC);

CREATE TABLE IF NOT EXISTS agent_events (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    topic TEXT NOT NULL CHECK (length(trim(topic)) BETWEEN 1 AND 120),
    payload JSONB NOT NULL DEFAULT '{}'::jsonb,
    status TEXT NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'processing', 'processed', 'failed', 'dead')),
    attempts INTEGER NOT NULL DEFAULT 0,
    max_attempts INTEGER NOT NULL DEFAULT 5 CHECK (max_attempts BETWEEN 1 AND 10),
    error TEXT NOT NULL DEFAULT '',
    available_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    processed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_agent_events_claim ON agent_events (status, available_at);
CREATE INDEX IF NOT EXISTS idx_agent_events_created ON agent_events (created_at DESC);
CREATE INDEX IF NOT EXISTS idx_agent_events_topic ON agent_events (topic, created_at DESC);
