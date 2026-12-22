-- Playbooks: executable messaging sequences (agent, send_message and wait
-- steps) with triggers (inbound message, contact added, manual) and durable
-- run history executed by the embedded worker.

CREATE TABLE IF NOT EXISTS agent_playbooks (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    key TEXT NOT NULL CHECK (length(trim(key)) BETWEEN 1 AND 80),
    name TEXT NOT NULL CHECK (length(trim(name)) BETWEEN 1 AND 100),
    description TEXT NOT NULL DEFAULT '' CHECK (length(description) <= 500),
    template_key TEXT NOT NULL DEFAULT '' CHECK (length(template_key) <= 80),
    vertical TEXT NOT NULL DEFAULT '' CHECK (length(vertical) <= 40),
    status TEXT NOT NULL DEFAULT 'paused' CHECK (status IN ('active', 'paused')),
    trigger_type TEXT NOT NULL DEFAULT 'manual' CHECK (trigger_type IN ('inbound_message', 'contact_added', 'manual')),
    trigger_config JSONB NOT NULL DEFAULT '{}'::jsonb,
    steps JSONB NOT NULL DEFAULT '[]'::jsonb,
    created_by UUID,
    updated_by UUID,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_agent_playbooks_org_key ON agent_playbooks (org_id, lower(key));
CREATE INDEX IF NOT EXISTS idx_agent_playbooks_org_trigger ON agent_playbooks (org_id, status, trigger_type);

CREATE TABLE IF NOT EXISTS agent_playbook_runs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    playbook_id UUID REFERENCES agent_playbooks(id) ON DELETE SET NULL,
    playbook_name TEXT NOT NULL DEFAULT '',
    trigger_type TEXT NOT NULL DEFAULT 'manual',
    status TEXT NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'running', 'waiting', 'succeeded', 'failed', 'cancelled')),
    contact_id UUID REFERENCES agent_contacts(id) ON DELETE SET NULL,
    conversation_id UUID REFERENCES agent_conversations(id) ON DELETE SET NULL,
    message_id UUID,
    steps JSONB NOT NULL DEFAULT '[]'::jsonb,
    context JSONB NOT NULL DEFAULT '{}'::jsonb,
    current_step INTEGER NOT NULL DEFAULT 0,
    next_run_at TIMESTAMPTZ,
    error TEXT NOT NULL DEFAULT '',
    started_at TIMESTAMPTZ,
    finished_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_agent_playbook_runs_org_created ON agent_playbook_runs (org_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_agent_playbook_runs_due ON agent_playbook_runs (status, next_run_at);
