-- Messaging core: contacts with consent, conversations, messages and the
-- human approval queue for agent-drafted outbound messages.
--
-- Security notes:
--   * All tables are organization-scoped (org_id) and accessed through the
--     tenant-aware store layer.
--   * Outbound messages are only executed by the message.send worker job after
--     guardrail checks (consent, channel allowlist, daily cap, approval gate).

CREATE TABLE IF NOT EXISTS agent_contacts (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    name TEXT NOT NULL DEFAULT '' CHECK (length(name) <= 120),
    phone TEXT NOT NULL CHECK (length(trim(phone)) BETWEEN 7 AND 32),
    email TEXT NOT NULL DEFAULT '' CHECK (length(email) <= 254),
    tags JSONB NOT NULL DEFAULT '[]'::jsonb,
    notes TEXT NOT NULL DEFAULT '' CHECK (length(notes) <= 1000),
    consent_status TEXT NOT NULL DEFAULT 'subscribed' CHECK (consent_status IN ('subscribed', 'pending', 'unsubscribed')),
    consent_source TEXT NOT NULL DEFAULT '' CHECK (length(consent_source) <= 200),
    consent_at TIMESTAMPTZ,
    timezone TEXT NOT NULL DEFAULT '' CHECK (length(timezone) <= 60),
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_agent_contacts_org_phone ON agent_contacts (org_id, phone);
CREATE INDEX IF NOT EXISTS idx_agent_contacts_org_created ON agent_contacts (org_id, created_at DESC);

CREATE TABLE IF NOT EXISTS agent_conversations (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    contact_id UUID NOT NULL REFERENCES agent_contacts(id) ON DELETE CASCADE,
    channel_connection_id UUID REFERENCES agent_channel_connections(id) ON DELETE SET NULL,
    platform TEXT NOT NULL DEFAULT 'sms' CHECK (platform IN ('imessage', 'sms', 'whatsapp', 'telegram', 'email')),
    external_space_id TEXT NOT NULL DEFAULT '' CHECK (length(external_space_id) <= 200),
    provider_sender_id TEXT NOT NULL DEFAULT '' CHECK (length(provider_sender_id) <= 200),
    status TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'paused', 'closed')),
    automation_paused BOOLEAN NOT NULL DEFAULT FALSE,
    last_message_at TIMESTAMPTZ,
    last_inbound_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_agent_conversations_org_activity ON agent_conversations (org_id, last_message_at DESC NULLS LAST, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_agent_conversations_contact ON agent_conversations (org_id, contact_id);

CREATE TABLE IF NOT EXISTS agent_messages (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    conversation_id UUID NOT NULL REFERENCES agent_conversations(id) ON DELETE CASCADE,
    contact_id UUID REFERENCES agent_contacts(id) ON DELETE SET NULL,
    channel_connection_id UUID,
    direction TEXT NOT NULL CHECK (direction IN ('inbound', 'outbound')),
    status TEXT NOT NULL DEFAULT 'queued' CHECK (status IN (
        'received', 'queued', 'awaiting_approval', 'sending', 'sent', 'delivered', 'failed', 'rejected', 'cancelled'
    )),
    body TEXT NOT NULL DEFAULT '' CHECK (length(body) <= 8000),
    platform TEXT NOT NULL DEFAULT 'sms' CHECK (platform IN ('imessage', 'sms', 'whatsapp', 'telegram', 'email')),
    provider_message_id TEXT NOT NULL DEFAULT '',
    from_handle TEXT NOT NULL DEFAULT '',
    to_handle TEXT NOT NULL DEFAULT '',
    agent_id UUID,
    trace_id TEXT NOT NULL DEFAULT '',
    approval_id UUID,
    error TEXT NOT NULL DEFAULT '',
    sent_at TIMESTAMPTZ,
    delivered_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_agent_messages_conversation ON agent_messages (conversation_id, created_at ASC);
CREATE INDEX IF NOT EXISTS idx_agent_messages_org_created ON agent_messages (org_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_agent_messages_agent_created ON agent_messages (org_id, agent_id, created_at DESC);

CREATE TABLE IF NOT EXISTS agent_message_approvals (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    conversation_id UUID REFERENCES agent_conversations(id) ON DELETE SET NULL,
    contact_id UUID,
    channel_connection_id UUID,
    agent_id UUID,
    trace_id TEXT NOT NULL DEFAULT '',
    to_handle TEXT NOT NULL DEFAULT '',
    platform TEXT NOT NULL DEFAULT 'sms',
    body TEXT NOT NULL CHECK (length(body) BETWEEN 1 AND 8000),
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'rejected', 'sent', 'failed', 'cancelled')),
    reason TEXT NOT NULL DEFAULT '' CHECK (length(reason) <= 500),
    message_id UUID REFERENCES agent_messages(id) ON DELETE SET NULL,
    decided_by UUID,
    decided_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_agent_message_approvals_org_status ON agent_message_approvals (org_id, status, created_at DESC);
