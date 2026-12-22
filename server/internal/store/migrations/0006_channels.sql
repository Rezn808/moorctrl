-- Messaging channel connections (SMS / iMessage via Photon and future providers).
--
-- Security notes:
--   * Project API keys and webhook signing secrets are stored encrypted with
--     AES-256-GCM and are never returned by the API; only masked hints are kept.
--   * webhook_token is an unguessable path token used in the public webhook URL.
--     Inbound requests are verified with Standard Webhooks HMAC signatures when
--     a signing secret is configured.

CREATE TABLE IF NOT EXISTS agent_channel_connections (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    provider TEXT NOT NULL DEFAULT 'photon' CHECK (provider IN ('photon')),
    name TEXT NOT NULL CHECK (length(trim(name)) BETWEEN 1 AND 80),
    status TEXT NOT NULL DEFAULT 'configured' CHECK (status IN ('configured', 'disabled')),
    project_id TEXT NOT NULL DEFAULT '' CHECK (length(project_id) <= 120),
    api_key_ciphertext TEXT NOT NULL DEFAULT '',
    api_key_hint TEXT NOT NULL DEFAULT '',
    webhook_secret_ciphertext TEXT NOT NULL DEFAULT '',
    webhook_secret_hint TEXT NOT NULL DEFAULT '',
    webhook_token TEXT NOT NULL DEFAULT '',
    default_sender_id TEXT NOT NULL DEFAULT '' CHECK (length(default_sender_id) <= 120),
    capabilities JSONB NOT NULL DEFAULT '["imessage", "sms"]'::jsonb,
    is_default BOOLEAN NOT NULL DEFAULT FALSE,
    last_event_at TIMESTAMPTZ,
    last_error TEXT NOT NULL DEFAULT '',
    created_by UUID,
    updated_by UUID,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_agent_channel_connections_org_name_ci
    ON agent_channel_connections (org_id, lower(name));
CREATE UNIQUE INDEX IF NOT EXISTS idx_agent_channel_connections_webhook_token
    ON agent_channel_connections (webhook_token) WHERE webhook_token <> '';
CREATE INDEX IF NOT EXISTS idx_agent_channel_connections_org_default
    ON agent_channel_connections (org_id, is_default, created_at);
