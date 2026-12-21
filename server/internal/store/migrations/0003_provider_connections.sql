-- Model provider connections configured from the console.
--
-- Security notes:
--   * API keys are stored encrypted with AES-256-GCM (api_key_ciphertext) and
--     are never returned by the API. api_key_hint holds only a masked suffix
--     for display.
--   * Responses are configured with base URLs, model lists and a single
--     default connection. Connections added here take precedence over the
--     MOORCTL_LLM_* fallback environment variables.

CREATE TABLE IF NOT EXISTS agent_provider_connections (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name TEXT NOT NULL CHECK (length(trim(name)) BETWEEN 1 AND 80),
    kind TEXT NOT NULL DEFAULT 'openai-compatible'
        CHECK (kind IN ('openai-compatible', 'anthropic')),
    base_url TEXT NOT NULL CHECK (length(base_url) BETWEEN 1 AND 500),
    api_key_ciphertext TEXT NOT NULL DEFAULT '',
    api_key_hint TEXT NOT NULL DEFAULT '',
    models JSONB NOT NULL DEFAULT '[]'::jsonb,
    default_model TEXT NOT NULL DEFAULT '',
    is_default BOOLEAN NOT NULL DEFAULT FALSE,
    created_by UUID,
    updated_by UUID,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_agent_provider_connections_name_ci
    ON agent_provider_connections (lower(name));
CREATE INDEX IF NOT EXISTS idx_agent_provider_connections_default
    ON agent_provider_connections (is_default, created_at);
