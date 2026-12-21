-- Built-in skills and the canonical 11-stage workflow. These mirror
-- internal/controlplane/catalog.go; tests assert the two stay in sync.

INSERT INTO agent_skills
    (key, name, description, category, stage, risk_level, required_permissions, tool_names, external_side_effect, requires_approval, builtin, status)
VALUES
    ('signal.collect', 'Signal intake', 'Collect and normalise signals from connected channels, integrations and events.', 'Discovery', 'listen', 'low', '["ai:data.read"]'::jsonb, '[]'::jsonb, FALSE, FALSE, TRUE, 'active'),
    ('identity.resolve', 'Identity resolution', 'Resolve who or what an observation is about and link known identities.', 'Discovery', 'identify', 'low', '["ai:data.read"]'::jsonb, '[]'::jsonb, FALSE, FALSE, TRUE, 'active'),
    ('signal.classify', 'Signal classification', 'Classify intent, type and relevance from fresh evidence.', 'Intelligence', 'classify', 'low', '["ai:data.read", "ai:memory.read"]'::jsonb, '[]'::jsonb, FALSE, FALSE, TRUE, 'active'),
    ('memory.recall', 'Memory recall', 'Recall stored facts and conversation memory relevant to the current request.', 'Memory', 'research', 'low', '["ai:memory.read"]'::jsonb, '["recall_memory", "search_memory"]'::jsonb, FALSE, FALSE, TRUE, 'active'),
    ('web.research', 'Web research', 'Run read-only web research to enrich context without inventing facts.', 'Intelligence', 'research', 'low', '["ai:research.web"]'::jsonb, '["search_web", "fetch_url"]'::jsonb, FALSE, FALSE, TRUE, 'active'),
    ('data.analyze', 'Data analysis', 'Analyse structured data and numbers to support a decision.', 'Intelligence', 'research', 'low', '["ai:data.read", "ai:analytics.read"]'::jsonb, '["calculator"]'::jsonb, FALSE, FALSE, TRUE, 'active'),
    ('evidence.match', 'Option matching', 'Match a request with the most relevant records, options or owners.', 'Intelligence', 'match', 'medium', '["ai:data.read", "ai:memory.read"]'::jsonb, '["search_memory"]'::jsonb, FALSE, FALSE, TRUE, 'active'),
    ('value.evaluate', 'Value & policy evaluation', 'Evaluate whether acting has real value and passes policy checks.', 'Governance', 'value', 'low', '["ai:analytics.read", "ai:data.read"]'::jsonb, '[]'::jsonb, FALSE, FALSE, TRUE, 'active'),
    ('response.draft', 'Response drafting', 'Draft a response, message or next action for review.', 'Content', 'draft', 'medium', '["ai:memory.read", "ai:data.read", "ai:draft.create"]'::jsonb, '[]'::jsonb, FALSE, FALSE, TRUE, 'active'),
    ('draft.review', 'Draft validation', 'Validate a draft against policy, safety and quality rules.', 'Governance', 'validate', 'medium', '["ai:draft.create", "ai:analytics.read"]'::jsonb, '[]'::jsonb, FALSE, FALSE, TRUE, 'active'),
    ('approval.route', 'Approval routing', 'Prepare an action for the human approval gate. Never approves on its own.', 'Governance', 'approve', 'low', '["ai:draft.create"]'::jsonb, '[]'::jsonb, FALSE, FALSE, TRUE, 'active'),
    ('message.send', 'Approved message send', 'Send an approved message to an external channel. Human approval depends on the agent autonomy and guardrails.', 'Messaging', 'execute', 'high', '["ai:message.send"]'::jsonb, '[]'::jsonb, TRUE, FALSE, TRUE, 'active'),
    ('content.publish', 'Content publishing', 'Publish content through a connected provider. Always requires explicit human approval.', 'Content', 'execute', 'high', '["ai:content.publish"]'::jsonb, '[]'::jsonb, TRUE, TRUE, TRUE, 'active'),
    ('workflow.execute', 'Workflow orchestration', 'Trigger and coordinate workflow runs. Every outbound action still passes guardrails.', 'Automation', 'execute', 'high', '["ai:workflow.execute", "ai:data.read"]'::jsonb, '[]'::jsonb, FALSE, FALSE, TRUE, 'active'),
    ('memory.capture', 'Memory capture & curation', 'Store and curate durable facts from completed work.', 'Memory', 'learn', 'medium', '["ai:memory.write"]'::jsonb, '["store_memory"]'::jsonb, FALSE, FALSE, TRUE, 'active'),
    ('outcome.learn', 'Outcome learning & analytics', 'Review recorded outcomes, traces and evaluations to improve later stages.', 'Analytics', 'learn', 'low', '["ai:analytics.read"]'::jsonb, '[]'::jsonb, FALSE, FALSE, TRUE, 'active')
ON CONFLICT DO NOTHING;

-- Canonical 11-stage workflow. Agents and teams can be added as blocks in a
-- new draft version and published once every block resolves.
INSERT INTO agent_workflows
    (key, name, description, status, builtin, version, published_version, blocks)
VALUES (
    'core.default',
    'Core 11-stage workflow',
    'Canonical 11-stage agentic workflow: listen → identify → classify → research → match → evaluate value → draft → validate → approve → execute → learn. Add AI agents and AI teams as new blocks in a draft version, then publish.',
    'published',
    TRUE,
    1,
    1,
    '[
      {"id":"stage-listen","type":"stage","label":"01 Listen","stage":"listen","approval_gate":false,"on_failure":"stop","note":"Ingest signals from connected channels, integrations, webhooks and events."},
      {"id":"stage-identify","type":"stage","label":"02 Identify","stage":"identify","approval_gate":false,"on_failure":"stop","note":"Resolve who or what the signal is about and link known identities."},
      {"id":"stage-classify","type":"stage","label":"03 Classify","stage":"classify","approval_gate":false,"on_failure":"stop","note":"Classify intent, type and relevance."},
      {"id":"stage-research","type":"stage","label":"04 Research","stage":"research","approval_gate":false,"on_failure":"stop","note":"Retrieve memory, context and evidence needed to act."},
      {"id":"stage-match","type":"stage","label":"05 Match","stage":"match","approval_gate":false,"on_failure":"stop","note":"Match the request to the right people, records or options."},
      {"id":"stage-value","type":"stage","label":"06 Evaluate value","stage":"value","approval_gate":false,"on_failure":"stop","note":"Evaluate value, policy and whether acting is warranted."},
      {"id":"stage-draft","type":"stage","label":"07 Draft","stage":"draft","approval_gate":false,"on_failure":"stop","note":"Draft the next action, message or response for review."},
      {"id":"stage-validate","type":"stage","label":"08 Validate","stage":"validate","approval_gate":false,"on_failure":"stop","note":"Validate the draft against policy, safety and quality checks."},
      {"id":"stage-approve","type":"stage","label":"09 Approve","stage":"approve","approval_gate":false,"on_failure":"stop","note":"Route the action to an authorized human approval gate."},
      {"id":"stage-execute","type":"stage","label":"10 Execute","stage":"execute","approval_gate":false,"on_failure":"stop","note":"Execute approved actions against connected providers."},
      {"id":"stage-learn","type":"stage","label":"11 Learn","stage":"learn","approval_gate":false,"on_failure":"stop","note":"Record outcomes and feed learning back into memory and quality."}
    ]'::jsonb
)
ON CONFLICT DO NOTHING;

INSERT INTO agent_workflow_versions
    (workflow_id, version, name, description, blocks, status, change_note)
SELECT id, 1, name, description, blocks, 'published', 'Seeded canonical 11-stage workflow'
FROM agent_workflows
WHERE lower(key) = 'core.default'
ON CONFLICT (workflow_id, version) DO NOTHING;
