-- Workflow signal listening configuration.
--
-- Each workflow stores its Signals tab configuration (daily quota and the
-- enabled/tracked state of every catalog signal) as JSONB. Saving signals is
-- an operational configuration change audited as
-- control.workflow.signals.update; it does not create a workflow block
-- version. Existing workflows default to '{}' and are normalized to the
-- default signal catalog by the server.

ALTER TABLE agent_workflows
    ADD COLUMN IF NOT EXISTS signals_config JSONB NOT NULL DEFAULT '{}'::jsonb;
