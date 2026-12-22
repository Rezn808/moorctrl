# HTTP API

Base URL: `http://localhost:8080/api` (configurable via `MOORCTL_ADDR`; the admin console uses `NEXT_PUBLIC_API_URL`).

- Requests and responses are JSON (`Content-Type: application/json`).
- Except for `GET /api/health` and `POST /api/auth/login`, every endpoint requires `Authorization: Bearer <token>`.
- Errors use `{"error": "message"}` with an appropriate HTTP status. Authorization failures return `401`, missing console permissions or policy denials return `403`, validation failures `400`, conflicts `409`, missing resources `404`.
- Request bodies are strictly decoded: unknown fields are rejected, and every body has a size limit.

## Authentication

### `POST /api/auth/login`

```json
{ "email": "admin@moorctl.local", "password": "…", "org_id": "optional-uuid" }
```

`200 OK`

```json
{
  "token": "<jwt>",
  "expires_at": "2026-01-01T00:00:00Z",
  "user": {
    "id": "uuid", "email": "admin@moorctl.local",
    "first_name": "Admin", "last_name": "",
    "is_active": true, "is_super_admin": true,
    "console_permissions": ["agent:/operations", "agent:/policies", "agent:/runs", "agent:/audit"]
  },
  "org": { "id": "uuid", "name": "Default", "slug": "default" },
  "orgs": [
    { "id": "uuid", "name": "Default", "slug": "default", "is_super_admin": true, "is_active": true }
  ]
}
```

Accounts are global identities; console permissions and super-admin status come from the membership in the selected organization. `org_id` is optional: without it the login selects the earliest active membership (ordered by when the account joined the organization). The JWT carries `user_id`, `email` and `org_id`; authorization is still resolved from the database on every request. Failed logins return `401 {"error":"invalid email or password"}`. After 10 failed attempts in 5 minutes for one IP the endpoint returns `429` with `Retry-After`.

### `POST /api/auth/signup`

Public. Creates a new account and a new organization owned by that account (super admin), seeds the built-in control-plane catalog (16 skills + canonical 11-stage workflow), and returns a session ready to use (`201 Created`, same shape as login).

```json
{ "email": "owner@acme.test", "password": "at-least-8-chars", "first_name": "Ada", "last_name": "Owner", "org_name": "Acme Rentals" }
```

- `org_name` is required (1–80 characters); the slug is derived from the name (`acme-rentals`, suffixed `-2`, `-3`… on collision).
- An email that already has an account returns `409` — sign in and create an organization from inside the console instead.
- Rate limited per IP like login. Audited as `org.create`.

### `GET /api/auth/me`

Returns `{"user": { …same user shape as login… }, "org": { "id", "name", "slug" }, "orgs": [OrgMembership]}` for the session's organization.

### `POST /api/auth/switch-org`

```json
{ "org_id": "uuid" }
```

Issues a new session (`token`, `expires_at`, `user`, `org`, `orgs`) for another organization the account is an active member of. Returns `403` for organizations the account does not belong to or where its membership is inactive.

### `GET /api/orgs` · `POST /api/orgs` · `PATCH /api/orgs/{id}`

- `GET /api/orgs` → `{"orgs": [OrgMembership], "current_id": "uuid"}` for the signed-in account.
- `POST /api/orgs` `{"name": "Second Org"}` creates another organization owned by the signed-in account and returns `201` with a session switched to it (same shape as login). Audited as `org.create`.
- `PATCH /api/orgs/{id}` `{"name": "New name"}` renames the current organization (super admin of that organization only). Slugs stay stable after creation. Audited as `org.update`.

### `POST /api/auth/logout`

Stateless acknowledgement: `{"ok": true}`. Clients discard their token.

### `GET /api/health`

Public. `{"status":"ok","service":"moorctl","version":"0.1.0"}`.

## Control plane

All control-plane routes require an authenticated operator. `GET /api/admin/agent/control-plane` and `POST …/authorize` accept any console tab / `operations` or `policies` respectively; every mutation requires `agent:/operations` (see the route matrix in [security-model.md](security-model.md)).

### `GET /api/admin/agent/control-plane`

The complete read model used by the console:

```jsonc
{
  "generated_at": "…",
  "policy_version": "moorctl-policy-v1",
  "binding_note": "…",
  "runtime": {
    "name": "moorctl-runtime", "provider": "openai-compatible",
    "model": "gpt-4o-mini", "prompt_version": "moorctl-agent-v1",
    "tools": [{ "name": "fetch_url", "description": "…", "required_permissions": ["ai:research.web"] }],
    "runtime_capabilities": ["chat", "tool_calling", "…"],
    "memory_scopes": ["conversation", "facts"],
    "llm_configured": true,
    "connection_id": "uuid-of-default-connection",
    "connection_name": "Local vLLM",
    "providers_count": 1,
    "from_environment": false
  },
  "operator": {
    "user_id": "uuid", "email": "…", "is_super_admin": true, "can_mutate": true,
    "console_permissions": ["agent:/operations", "…"],
    "grantable_ai_permissions": ["ai:memory.read", "…"]
  },
  "catalog": {
    "stages": [{ "key": "research", "index": 4, "name": "Research", "label": "04 Research", "description": "…", "span_match": ["memory","retrieval","tool","research"] }],
    "ai_permissions": [{ "key": "ai:message.send", "label": "Send messages", "description": "…", "group": "Messaging", "risk": "high", "external": true, "requires": ["agent:/operations","agent:/policies"] }],
    "autonomy_levels": [{ "key": "execute_auto", "label": "Execute automatically", "description": "…", "requirement": "…", "super_admin_only": true }],
    "orchestration_modes": [{ "key": "sequential", "label": "Sequential handoff", "description": "…" }],
    "block_types": [{ "key": "gate", "label": "Approval gate", "description": "…" }],
    "on_failure_modes": ["stop","continue","escalate"],
    "channels": ["email","chat","slack","sms","social","webhook","system"],
    "action_types": ["send_message","email_send","content_publish","webhook_call"],
    "tool_names": ["calculator","current_time","fetch_url","recall_memory","search_memory","search_web","store_memory"],
    "console_tabs": [{ "key": "agent:/operations", "label": "Agent Operations", "description": "…" }],
    "limits": { "max_workflow_blocks": 64, "max_team_members": 24, "max_actions_per_day": 1000, "max_instructions_len": 16000 }
  },
  "agents": [ /* agent views: stored fields + effective_permissions, skill_details, effective_skills, issues */ ],
  "skills": [ /* stored skills + stage_label, agent_count */ ],
  "teams": [ /* team views: stored fields + members[].scoped_permissions/effective_skills/issues, effective_permissions, issues */ ],
  "workflows": [ /* workflow + blocks, versions, issues, block_count */ ],
  "security": { "rules": ["…"], "totals": { "agents": 2, "agents_active": 2, "sensitive_grants": 0, "…": 0 } }
}
```

`runtime` reflects the active default connection: the default stored provider connection when one exists, otherwise the `MOORCTL_LLM_*` environment fallback (`from_environment: true`, `connection_name: "Environment"`). When no connection is stored **and** the environment fallback is unusable (`llm_configured: false`, for example `api.openai.com` without `MOORCTL_LLM_API_KEY`), `runtime.model` is empty — the fallback model is not advertised as an active default. `GET /api/admin/agent/config` still reports the raw `MOORCTL_LLM_MODEL` value with `model_fallback.configured: false`.

### Agents

#### `POST /api/admin/agent/control-plane/agents`

```json
{
  "key": "optional-stable-key",
  "name": "Analyst",
  "description": "…", "role": "Researcher",
  "instructions": "…",
  "model": "optional-model-override",
  "autonomy": "draft_only",
  "permissions": ["ai:memory.read", "ai:research.web"],
  "skills": ["memory.recall", "web.research"],
  "guardrails": { "require_human_approval": true, "allowed_channels": [], "max_actions_per_day": 10 },
  "workflow_id": "optional-uuid",
  "add_to_workflow": true,
  "block_stage": "research",
  "block_label": "Analyst · 04 Research",
  "change_note": "optional"
}
```

- Creates a **draft** agent (status is never set by create; autonomy defaults to `suggest`).
- `key` is derived from `name` when omitted and must be unique (1–80 chars of lowercase letters, digits, `.`, `_`, `-`).
- Every attached skill must be active and satisfied by the supplied permissions.
- When `workflow_id` is supplied (and `add_to_workflow` is not `false`), the agent is appended to that workflow as a new agent block in a new draft version. `block_stage` defaults to the first attached skill's stage.
- `201 Created` → `{"agent": AgentView, "workflow": WorkflowView | null}`.

#### `PATCH /api/admin/agent/control-plane/agents/{id}`

Partial update of the same fields except `key` and workflow-block fields. Active agents are re-validated as if being activated. Archived agents cannot be modified (409). Returns `{"agent": AgentView}`.

#### `POST /api/admin/agent/control-plane/agents/{id}/status`

```json
{ "status": "active", "reason": "optional, max 300 chars" }
```

Allowed transitions: `draft → active | archived`, `active → paused | archived`, `paused → active | archived`. Same-status requests return `{"agent": …, "unchanged": true}`. Activation re-checks every invariant (at least one attached skill, all active and satisfied, grantability, super-admin rules). Returns `{"agent": AgentView}`.

### Skills

#### `POST /api/admin/agent/control-plane/skills`

```json
{
  "name": "Currency conversion check", "key": "optional",
  "description": "…", "category": "Intelligence", "stage": "research",
  "risk_level": "low",
  "required_permissions": ["ai:data.read", "ai:research.web"],
  "tool_names": ["calculator"],
  "external_side_effect": false, "requires_approval": false
}
```

- Creates a custom, active skill. At least one AI permission is required; `tool_names` must be registered runtime tools. `external_side_effect` is immutable after creation.
- Operators may only include permissions they are allowed to grant (403 otherwise).
- `201 Created` → `{"skill": SkillView}`.

#### `PATCH /api/admin/agent/control-plane/skills/{id}`

- Custom skills: partial update (status `active` | `disabled`, etc.). Adding permissions requires grant authority.
- Built-in skills: only `status` may be changed.
- Stage, status or permission changes that would break an attached **active** agent are rejected with 409.
- Returns `{"skill": SkillView}`.

### Teams

#### `POST /api/admin/agent/control-plane/teams`

```json
{
  "key": "optional", "name": "Research pod", "description": "…", "goal": "…",
  "orchestration_mode": "sequential",
  "permissions": ["ai:memory.read", "ai:draft.create"],
  "guardrails": { "require_human_approval": true, "allowed_channels": [], "max_actions_per_day": 10 },
  "members": [
    { "agent_id": "uuid", "role": "researcher", "stage": "research", "handoff_rule": "optional" }
  ],
  "workflow_id": "optional-uuid", "add_to_workflow": true,
  "block_stage": "research", "block_label": "…", "change_note": "…"
}
```

Members must reference existing, non-archived agents, each at most once, each with a valid stage. Creates a draft team; waiving human approval requires super admin. Returns `{"team": TeamView, "workflow": WorkflowView | null, "block": Block | null}`.

#### `PATCH /api/admin/agent/control-plane/teams/{id}`

Partial update; `members` replaces the full member list. Active teams are re-validated as if being activated. Returns `{"team": TeamView}`.

#### `POST /api/admin/agent/control-plane/teams/{id}/status`

Same status body and transitions as agents. Activation requires at least one member, all members active, at least one effective permission, and every member having a satisfied skill inside the ceiling. Returns `{"team": TeamView}`.

### Workflows

#### `POST /api/admin/agent/control-plane/workflows`

```json
{
  "name": "Research brief", "key": "optional", "description": "…",
  "start_canonical": true,
  "blocks": [
    { "id": "optional-block-id", "type": "stage", "stage": "research", "label": "04 Research", "note": "…", "x": 0, "y": 0 },
    { "id": "blk-analyst", "type": "agent", "stage": "research", "agent_id": "uuid", "approval_gate": false, "on_failure": "stop", "x": 0, "y": 110 },
    { "id": "gate-review", "type": "gate", "stage": "approve", "label": "Human review", "approval_gate": true, "x": 40, "y": 220 }
  ],
  "change_note": "Initial version"
}
```

- Block types: `stage`, `agent`, `team`, `gate`. `on_failure` ∈ `stop | continue | escalate` (default `stop`).
- Agent/team blocks created without an explicit `approval_gate` default to requiring one on the `execute` stage.
- Optional canvas coordinates `x` and `y` persist a block's position in the visual sequence composer (`PATCH …/workflows/{id}` and `POST …/blocks` accept them too). Supply both finite numbers in `[-10000, 10000]` or omit both; explicit `0` is preserved. Blocks without coordinates are auto-arranged by the console. Coordinates never affect publish checks.
- If `blocks` is omitted and `start_canonical` is not `false`, the workflow starts with the canonical 11 stage blocks.
- `201 Created` → `{"workflow": WorkflowView}`.

#### `PATCH /api/admin/agent/control-plane/workflows/{id}`

Saves a new version (`name`, `description`, `blocks`, `change_note`). A published workflow moves to `draft` while keeping `published_version`. Returns `{"workflow": WorkflowView}`.

#### `POST /api/admin/agent/control-plane/workflows/{id}/blocks`

Adds one block (same block fields plus optional `position`, `change_note`). Creates a new draft version. Returns `{"workflow": WorkflowView, "block": Block}`.

#### `POST /api/admin/agent/control-plane/workflows/{id}/publish`

Publishes the current version if there are no blocking issues. Blocking issues return `409 {"error": "Workflow has blocking issues and cannot be published", "issues": [...]}`. Publishing an already-published current version returns `{"workflow": …, "unchanged": true}`.

#### `PATCH /api/admin/agent/control-plane/workflows/{id}/signals`

Requires `agent:/operations`. Saves the Signals tab configuration for a workflow without bumping its block version or changing publish status. Body:

```json
{
  "signals_config": {
    "daily_quota": 120,
    "signals": [
      { "key": "inbound_message", "enabled": true, "tracked": ["vip", "late checkout"] },
      { "key": "connected_tool", "enabled": true },
      { "key": "web_research", "enabled": false, "tracked": ["rates"] }
    ]
  }
}
```

- `daily_quota` 1–2000 (default 90). Omitted signals are stored disabled with no tracked sources; empty `signals_config` (`{}` or `null`) resets to the defaults.
- Catalog keys (10): `inbound_message`, `contact_added`, `playbook_run`, `manual_run`, `agent_run`, `connected_tool`, `web_research` (instrumented) and `social_mention`, `webhook_event`, `scheduled_check` (planned / not instrumented). Unknown or duplicate keys → `400`.
- `tracked` accepts up to 20 strings per signal, each ≤ 80 characters; values are trimmed and deduplicated case-insensitively. Labels, categories and descriptions always come from the server catalog (client-supplied copies are ignored).
- Every workflow view includes `signals_config` with the full catalog in canonical order. Saving is audited `control.workflow.signals.update` with before/after snapshots. Returns `{"workflow": WorkflowView}`; `404` for unknown workflows or another organization's workflow; `409` for archived workflows.

#### `GET /api/admin/agent/control-plane/workflows/{id}/signals/telemetry`

Requires `agent:/operations` or `agent:/policies`. Returns last-7-days event counts for the organization's instrumented signals:

```json
{ "telemetry": { "inbound_message": 12, "contact_added": 3, "playbook_run": 0, "manual_run": 0, "agent_run": 5, "connected_tool": 2, "web_research": 1 } }
```

Counts come from inbound `agent_messages`, `agent_contacts`, `agent_playbook_runs` (all and manual), `agent_trace_runs` (`agent.run`), and `agent_trace_spans` matching the organization's currently connected tool names or `search_web` / `fetch_url`. Planned signals are omitted (the console shows “—”). Returns `404` for unknown or other-organization workflows.

### `POST /api/admin/agent/control-plane/authorize`

Pure, explainable decision endpoint (no side effects). Any subset of the targeting fields may be supplied:

```json
{
  "agent_id": "uuid", "team_id": "uuid",
  "skill_key": "web.research", "permission": "ai:research.web",
  "stage": "research", "channel": "slack", "action_type": "send_message"
}
```

Response (`AuthorizationDecision`):

```jsonc
{
  "allowed": true, "decision": "allow",
  "reasons": [],
  "checks": [{ "name": "agent_status", "passed": true, "detail": "Agent Analyst is active" }],
  "agent_id": "uuid", "agent_name": "Analyst", "team_id": null, "team_name": "",
  "effective_permissions": ["ai:memory.read", "ai:memory.write", "ai:research.web"],
  "effective_skills": ["memory.recall", "web.research", "memory.capture"],
  "approval_required": false,
  "autonomy": "draft_only",
  "guardrails": { "require_human_approval": true, "allowed_channels": [], "max_actions_per_day": 10 },
  "policy_version": "moorctl-policy-v1",
  "note": "Control-plane decision only. …"
}
```

## Model providers

Provider connections let operators configure any OpenAI-compatible endpoint or a native Anthropic endpoint from the console. API keys are **write-only**: they are encrypted at rest with AES-256-GCM and never returned — responses only include `has_api_key` and a masked `api_key_hint` (last four characters). Listing requires any console tab; creating, updating, deleting and model discovery require `agent:/operations`. Stored connections take precedence over the `MOORCTL_LLM_*` environment fallback.

Connection object (`Provider`):

```jsonc
{
  "id": "uuid", "name": "Local vLLM",
  "kind": "openai-compatible",          // or "anthropic"
  "base_url": "http://localhost:8000/v1",
  "has_api_key": true, "api_key_hint": "…9876",   // never the key itself
  "models": ["qwen2.5-14b-instruct", "llama-3.1-8b-instruct"],
  "default_model": "qwen2.5-14b-instruct",
  "is_default": true,
  "health_status": "healthy",            // "unknown" | "healthy" | "unhealthy"
  "health_error": "",                    // bounded error text when unhealthy
  "last_checked_at": "2026-01-01T00:00:00Z",   // null until first probe
  "created_at": "…", "updated_at": "…"
}
```

### `GET /api/admin/agent/providers`

```jsonc
{
  "providers": [ /* Provider objects, default first */ ],
  "env_fallback": {
    "configured": true, "kind": "openai-compatible",
    "base_url": "https://api.openai.com/v1", "model": "gpt-4o-mini", "has_api_key": true
  }
}
```

### `POST /api/admin/agent/providers`

```json
{
  "name": "Local vLLM",
  "kind": "openai-compatible",
  "base_url": "http://localhost:8000/v1",
  "api_key": "optional-secret",
  "models": ["qwen2.5-14b-instruct", "llama-3.1-8b-instruct"],
  "default_model": "qwen2.5-14b-instruct",
  "is_default": true
}
```

- `kind`: `openai-compatible` (default) or `anthropic`.
- `base_url` must be an `http(s)` URL without embedded credentials, query string or fragment; trailing slashes are trimmed. For Anthropic, both `https://api.anthropic.com` and `https://api.anthropic.com/v1` work.
- `api_key` is optional (keyless local servers). It is encrypted before storage and never returned. At runtime, Anthropic connections and `api.openai.com` require a key; other OpenAI-compatible endpoints may be keyless.
- `models`: up to 100 unique ids matching `^[A-Za-z0-9][A-Za-z0-9._:/-]{0,119}$`.
- `default_model`: optional; if it is not in `models` it is appended automatically.
- `is_default`: the first connection always becomes the default; setting `true` clears the flag on others.
- `auto_discover`: optional boolean. When `true` and both `models` and `default_model` are omitted, the server fetches the provider's model list (8 s timeout, best effort) and uses it with its first model as the default. Failure does not block creation.
- Names are unique case-insensitively (409 on conflict).
- `201 Created` → `{"provider": Provider}`.

### `PATCH /api/admin/agent/providers/{id}`

Partial update of the same fields plus `clear_api_key`:

- Omit `api_key` to keep the stored key; send a non-empty `api_key` to replace it; send `"clear_api_key": true` to remove it. Sending both a key and `clear_api_key` returns 400.
- `"is_default": true` promotes this connection to default. There is no way to unset the only default directly — deleting the default promotes the oldest remaining connection.
- Returns `{"provider": Provider}`.

### `DELETE /api/admin/agent/providers/{id}`

Deletes the connection. When the default is deleted, the oldest remaining connection becomes the default. Returns `{"ok": true}`; 404 if missing.

### `POST /api/admin/agent/providers/discover`

Asks a provider for its model ids (`GET {base_url}/models` for OpenAI-compatible, `GET /v1/models` for Anthropic), sorted and deduplicated. Nothing is persisted.

```json
{
  "provider_id": "optional-uuid-of-saved-connection",
  "kind": "openai-compatible",
  "base_url": "http://localhost:8000/v1",
  "api_key": "optional-ad-hoc-key"
}
```

- When `provider_id` is supplied, omitted `kind`/`base_url` fall back to the stored connection and an omitted `api_key` reuses the stored (decrypted) key only if the requested `kind` and `base_url` still match the stored connection; for a different endpoint, enter the key explicitly so a saved secret is never sent to another host.
- Returns `{"models": ["…"]}`. Provider errors (bad key, unreachable host, unsupported endpoint) return `502` with an explanatory error.

### `POST /api/admin/agent/providers/{id}/probe`

Queues a `provider.probe` health-probe job for the connection and returns `202 Accepted`:

```json
{ "job": { "id": "uuid", "kind": "provider.probe", "status": "queued", "attempts": 0, "max_attempts": 3, "…": "…" }, "deduplicated": false }
```

- Requires `agent:/operations`; audited as `provider.probe`.
- If a probe for this connection is already queued, running or waiting to retry, the existing job is returned with `"deduplicated": true` and no new job is created.
- The embedded worker performs the probe (`GET {base_url}/models` or `/v1/models` with the stored key) and writes `health_status`, `health_error` and `last_checked_at` back to the connection. A success or HTTP 404/405/501 marks it `healthy`; any other error marks it `unhealthy` with the error recorded.
- Probe jobs are also enqueued automatically by provider `created`/`updated` events, `agent.run.failed` events, the periodic sweep (`MOORCTL_PROVIDER_PROBE_INTERVAL_SECONDS`) and on worker start.

### `GET /api/admin/agent/providers/local`

Requires `agent:/operations`. Probes well-known local OpenAI-compatible servers on loopback (Ollama `127.0.0.1:11434`, LM Studio `:1234`, vLLM `:8000`, llama.cpp `:8081`) with short timeouts and returns those that answered:

```json
{
  "candidates": [
    {
      "preset": "vllm", "name": "vLLM (local)", "kind": "openai-compatible",
      "base_url": "http://127.0.0.1:8000/v1",
      "models": ["qwen2.5-14b-instruct"], "default_model": "qwen2.5-14b-instruct",
      "already_connected": false
    },
    {
      "preset": "ollama", "name": "Ollama (local)", "kind": "openai-compatible",
      "base_url": "http://127.0.0.1:11434/v1",
      "models": [], "default_model": "", "already_connected": false
    }
  ]
}
```

No connection is created by this endpoint; the console calls `POST /api/admin/agent/providers` with the candidate's values for one-click connect (or prefills the form when `models` is empty).

### `POST /api/admin/agent/providers/oauth/openrouter`

Exchanges an OpenRouter OAuth PKCE authorization code for a user-controlled API key, stores it encrypted and creates an OpenRouter connection. Requires `agent:/operations`.

```json
{ "code": "<code from the callback URL>", "code_verifier": "<PKCE verifier kept by the browser>" }
```

- The server posts `{code, code_verifier, code_challenge_method: "S256"}` to `MOORCTL_OPENROUTER_AUTH_URL` (default `https://openrouter.ai/api/v1/auth/keys`) and expects `{"key": "…"}`.
- The key is sealed with AES-256-GCM and never returned. Models are fetched best-effort from `MOORCTL_OPENROUTER_API_BASE_URL` (default `https://openrouter.ai/api/v1`), valid ids only; `openrouter/auto` is preferred as the default model when present.
- The connection is named `OpenRouter` (or `OpenRouter 2`, `OpenRouter 3`… when that name exists) and becomes the default only if it is the first connection.
- `201 Created` → `{"provider": Provider}`. Upstream/authorization failures return `502` with the bounded OpenRouter error message; missing fields return `400`.
- Audited as `provider.create` and emits a `provider.created` event (which queues a health probe).

## Messaging channels (SMS / iMessage)

Channel connections configure a messaging provider for the organization. The first provider is **Photon** (`provider: "photon"`), one project API for iMessage, SMS/RCS, WhatsApp, Telegram and email. Project API keys and webhook signing secrets are **write-only** (AES-256-GCM at rest, only masked hints returned). Listing requires any console tab; creating, updating and deleting require `agent:/operations`.

Channel object (`Channel`):

```jsonc
{
  "id": "uuid", "provider": "photon", "name": "Photon main", "status": "configured",   // or "disabled"
  "project_id": "pho_prj_main",
  "has_api_key": true, "api_key_hint": "…3456",
  "has_webhook_secret": true, "webhook_secret_hint": "…Xz0=",
  "webhook_url": "https://api.example.com/api/webhooks/photon/<token>",
  "default_sender_id": "+15551234567",
  "capabilities": ["imessage", "sms"],          // imessage | sms | whatsapp | telegram | email
  "is_default": true,
  "last_event_at": "2026-01-01T00:00:00Z", "last_error": "",
  "created_at": "…", "updated_at": "…"
}
```

### `GET /api/admin/agent/channels`

Returns `{"channels": [Channel]}` ordered with the default channel first.

### `POST /api/admin/agent/channels`

```json
{
  "provider": "photon",
  "name": "Photon main",
  "project_id": "pho_prj_main",
  "api_key": "pho_sk_…",
  "webhook_secret": "whsec_…",
  "default_sender_id": "+15551234567",
  "capabilities": ["imessage", "sms"],
  "is_default": false
}
```

- `project_id` and `api_key` are required; `webhook_secret` is optional (when saved, inbound webhooks must carry a valid Standard Webhooks signature). `capabilities` defaults to `["imessage","sms"]`; unknown capabilities return `400`.
- The first channel always becomes the default. Setting `is_default: true` clears the flag on others. Names are unique per organization (409 on conflict).
- The webhook is `POST /api/webhooks/photon/<token>` where `<token>` is a random 256-bit value generated on create; the base URL comes from `MOORCTL_PUBLIC_API_URL` or the request host.
- `201 Created` → `{"channel": Channel}`. Audited as `channel.create`.

### `PATCH /api/admin/agent/channels/{id}`

Partial update of `name`, `status` (`configured` | `disabled`), `project_id`, `api_key` (replace), `webhook_secret` (replace), `clear_webhook_secret: true`, `default_sender_id`, `capabilities`, `is_default: true`. Sending both a new secret and `clear_webhook_secret` returns `400`. Returns `{"channel": Channel}`; audited as `channel.update`.

### `DELETE /api/admin/agent/channels/{id}`

Deletes the channel (its webhook URL stops working immediately). When the default is deleted the oldest remaining channel is promoted. Returns `{"ok": true}`; audited as `channel.delete`.

### `POST /api/webhooks/photon/{token}`

Public webhook receiver for Photon. The channel is looked up by its unguessable URL token, then the request is processed in that channel's organization.

- When the channel has a webhook signing secret, requests must include valid Standard Webhooks headers (`webhook-id`, `webhook-timestamp`, `webhook-signature`); signature = HMAC-SHA256 over `<id>.<timestamp>.<body>` with the `whsec_`-prefixed base64 secret, timestamp within ±5 minutes. Invalid or missing signatures return `401`.
- Body limit 256 KiB, JSON only (`400` otherwise). Unknown tokens return `404`. Disabled channels return `200 {"ok": true, "ignored": "channel disabled"}` without recording anything.
- `message.received` events (Photon payload `data.object` with a message id) are recorded as durable domain events `channel.message.received` with normalized fields: `connection_id`, `provider`, `event_id`, `event_type`, `message_id`, `platform`, `from`, `to`, `space_id`, `sent_by_kind`, `summary` (text preview, max 500 chars). Other event types are recorded as `channel.event` with `connection_id`, `provider`, `event_id`, `event_type`.
- Each accepted webhook updates the channel's `last_event_at`. Recorded events are visible in `GET /api/admin/agent/events?topic=channel.message.received`.

## Contacts, conversations & message approvals

The messaging pipeline covers contacts with consent, a shared inbox per contact and the human approval queue for agent-drafted outbound messages. Tenant-scoped like every other resource.

### Contacts

#### `GET /api/admin/agent/contacts?q=&limit=200`

Any console tab. Returns `{"contacts": [Contact]}` ordered by name; `q` searches name, phone, email and notes (max 120 chars).

```jsonc
{
  "id": "uuid", "name": "Guest One", "phone": "+15551230001", "email": "guest@example.com",
  "tags": ["vip"], "notes": "",
  "consent_status": "subscribed",            // subscribed | pending | unsubscribed
  "consent_source": "booking form", "consent_at": "2026-01-01T00:00:00Z",
  "timezone": "", "is_active": true, "created_at": "…", "updated_at": "…"
}
```

#### `POST /api/admin/agent/contacts`

Requires `agent:/operations`. Body: `name`, `phone` (required; normalized to digits with an optional leading `+`, 7–20 digits), `email`, `tags`, `notes`, `consent_status` (default `subscribed`), `consent_source`, `timezone`. Phone numbers are unique per organization (`409` on duplicate). `201` → `{"contact": Contact}`; audited `contact.create`.

#### `PATCH /api/admin/agent/contacts/{id}`

Partial update of the same fields plus `is_active`. Returns `{"contact": Contact}`; audited `contact.update`. Use `consent_status: "unsubscribed"` to record an opt-out or `"subscribed"` to record consent again.

#### `DELETE /api/admin/agent/contacts/{id}`

Deletes the contact, its conversations and messages. Returns `{"ok": true}`; audited `contact.delete`.

### Conversations (inbox)

#### `GET /api/admin/agent/conversations?limit=100`

Requires `agent:/operations` or `agent:/runs`. Returns `{"conversations": [Conversation]}` ordered by latest activity. Each conversation includes `contact_id`, `contact_name`, `contact_phone`, `channel_connection_id`, `channel_name`, `platform`, `external_space_id`, `provider_sender_id`, `status` (`open | paused | closed`), `automation_paused`, `last_message_at`, `last_inbound_at`, `last_message_preview`, `last_message_direction`.

#### `GET /api/admin/agent/conversations/{id}?limit=200`

Returns `{"conversation": Conversation, "messages": [Message]}` with messages in chronological order. `Message`: `id`, `conversation_id`, `contact_id`, `channel_connection_id`, `direction` (`inbound | outbound`), `status` (`received | queued | awaiting_approval | sending | sent | delivered | failed | rejected | cancelled`), `body`, `platform`, `provider_message_id`, `from_handle`, `to_handle`, `agent_id`, `agent_name`, `trace_id`, `approval_id`, `error`, `sent_at`, `delivered_at`, `created_at`, `updated_at`.

#### `PATCH /api/admin/agent/conversations/{id}`

Requires `agent:/operations`. Body `{ "automation_paused": true }` and/or `{ "status": "open|paused|closed" }`. Returns `{"conversation": Conversation}`; audited `conversation.update`.

#### `POST /api/admin/agent/conversations/{id}/messages`

Requires `agent:/operations`. Manual human reply; bypasses the agent approval queue but still enforces contact consent (unsubscribed → `409`), an enabled channel and a Photon conversation space before delivery.

```json
{ "body": "See you Friday!" }
```

`201 Created` → `{"message": Message}` (status `queued`). A `message.send` job is enqueued immediately; audited as `message.send` with the conversation as target.

### Approvals

#### `GET /api/admin/agent/approvals?status=&limit=100`

Requires `agent:/operations` or `agent:/runs`. Returns `{"approvals": [Approval]}` with pending items first. `status` ∈ `pending | approved | rejected | sent | failed | cancelled`.

```jsonc
{
  "id": "uuid", "conversation_id": "uuid", "contact_id": "uuid", "contact_name": "Guest One", "contact_phone": "+15551230001",
  "agent_id": "uuid", "agent_name": "Analyst", "trace_id": "…",
  "to_handle": "+15551230001", "platform": "imessage", "body": "Hi Guest One, your room is ready for Friday!",
  "status": "pending", "reason": "Agent guardrails require human approval", "message_id": "uuid",
  "decided_by": "", "decided_at": null, "created_at": "…", "updated_at": "…"
}
```

#### `POST /api/admin/agent/approvals/{id}/approve`

Requires `agent:/operations`. Body `{ "body": "optional edited text" }`. Approving moves the linked message to `queued` (with the edited body when supplied) and enqueues a `message.send` job. `200 OK` → `{"approval": Approval, "job": Job}`. `409` when the approval is no longer pending; `404` for other organizations. Audited `approval.approve`.

#### `POST /api/admin/agent/approvals/{id}/reject`

Requires `agent:/operations`. Body `{ "reason": "optional, max 500 chars" }`. Marks the approval and its message `rejected`; nothing is sent. Returns `{"approval": Approval}`; audited `approval.reject`.

### `send_message` runtime tool and `message.send` jobs

Agents holding `ai:message.send` can call `send_message` with `{"to": "+15551230001" | "<contact uuid>", "body": "…"}`. The server resolves the contact, refuses inactive/non-subscribed contacts, picks the latest conversation's channel/platform (or the organization's default configured channel), enforces the agent's allowed channels (`sms` covers SMS + iMessage, `chat` covers WhatsApp/Telegram) and `max_actions_per_day` (outbound messages in the last 24h), then either parks the draft in Approvals (`awaiting_approval`) or queues `message.send` directly (`execute_auto` with no approval requirement). Inbound Photon `message.received` webhooks create/refresh the contact, conversation and inbound message automatically and apply `STOP`/`START` keywords.

`message.send` jobs call `POST {MOORCTL_PHOTON_API_BASE_URL}/v1/projects/{project_id}/messages` with `Authorization: Bearer <decrypted channel key>`, `Idempotency-Key: <message id>` and body `{"spaceId": conversation.external_space_id, "senderId": conversation.provider_sender_id || channel.default_sender_id, "content": {"type": "text", "format": "plain", "text": body}}`. Success records `sent`, `sent_at` and `provider_message_id` (and marks the approval `sent`); failures mark the message `failed` with a bounded error and retry with the job backoff.

## Playbooks and starter templates

Playbooks are executable messaging sequences. A playbook has a trigger, an ordered list of steps and a status (`active` to start automatically, `paused` to stop triggers while keeping manual runs available). Tenant-scoped like every other resource; mutations require `agent:/operations`.

```json
{
  "id": "uuid",
  "key": "shopify.fulfilment-updates",
  "name": "Shopify fulfilment updates",
  "description": "…",
  "template_key": "shopify.fulfilment-updates",
  "vertical": "shopify",
  "status": "active",
  "trigger_type": "inbound_message | contact_added | manual",
  "trigger_config": { "keyword": "optional substring", "channel_id": "optional channel uuid" },
  "steps": [
    { "id": "reply", "type": "agent", "agent_id": "uuid", "prompt": "…" },
    { "id": "shipped", "type": "send_message", "body": "Hi {{contact.name}}…", "approval_required": true },
    { "id": "wait_delivery", "type": "wait", "seconds": 259200 }
  ]
}
```

**Steps** (1–20 per playbook, `id` must match `^[a-z0-9][a-z0-9._-]{0,39}$`, unique):

- `agent` — runs the referenced active agent (`agent_id`; `agent_key` is resolved at template install) through the runtime in session `playbook-<run id>` with the rendered `prompt` (max 4000 chars). The agent's own tools, permissions and guardrails apply — for example it calls `send_message` and the draft still lands in Approvals unless the agent is allowed to auto-send.
- `send_message` — queues a message with the rendered `body` (max 4000 chars) for the run's contact. `approval_required` defaults to `true`: the message is parked as `awaiting_approval` with reason `"Playbook step requires human approval"` and the run waits. `false` queues `message.send` immediately, still subject to consent, channel availability and daily caps.
- `wait` — pauses the run for `seconds` (1–2592000, i.e. up to 30 days) via `next_run_at`.

**Template variables** rendered into `prompt` and `body`: `{{contact.name}}`, `{{contact.first_name}}`, `{{contact.last_name}}`, `{{contact.phone}}`, `{{contact.email}}`, `{{trigger.text}}`, `{{trigger.platform}}`, `{{trigger.type}}`, `{{trigger.message_id}}`, `{{playbook.name}}`.

**Runs** snapshot the playbook's steps and contact at start (`agent_playbook_runs`). Status is `queued`, `running`, `waiting` (delay, pending approval or a queued delivery; `next_run_at` says when the worker re-checks), `succeeded`, `failed` (with `error`) or `cancelled`. A run fails if a `send_message` step's message is rejected, failed or cancelled, or its approval is rejected. `message.send` failures therefore halt the run instead of continuing silently. Triggers: `inbound_message` fires from the Photon webhook only when the contact is `subscribed`, the conversation is not closed and `automation_paused` is false; `contact_added` fires when a subscribed contact is created (manually or by an inbound message); `manual` runs through the run endpoint.

### `GET /api/admin/agent/playbook-templates`

Requires `agent:/operations` or `agent:/policies`. Returns `{"templates": [Template], "setup": SetupStatus}`. Each template has `key`, `name`, `description`, `vertical`, `trigger_type`, `agents`, `steps` (labels) and `installed`. `setup` counts the organization's `providers`, configured `channels`, `contacts`, `agents`, `playbooks` and `active_playbooks` — the onboarding wizard reads it to tick off setup steps. Built-in templates:

| Key | Trigger | Steps | Agent created |
| --- | --- | --- | --- |
| `hotel.guest-concierge` | `inbound_message` | agent reply | **Hotel Concierge** (guest concierge; approval-gated `send_message`) |
| `airbnb.stay-assistant` | `inbound_message` | agent reply | **Stay Assistant** (short-term rental host assistant; approval-gated `send_message`) |
| `shopify.fulfilment-updates` | `manual` | shipped update (approval) → wait 3 days → delivery follow-up (approval) | — |

### `POST /api/admin/agent/playbook-templates/install`

Requires `agent:/operations`. Body `{ "keys": ["hotel.guest-concierge"] }` — omit or send an empty list to install all templates. Idempotent: playbooks whose key (or template key) already exists are skipped, and existing template agents are reused. New agents are created `active` with autonomy `execute_with_approval`, permissions `ai:memory.read` + `ai:message.send`, skills `memory.recall` + `message.send`, and guardrails (`require_human_approval: true`, `allowed_channels: ["sms"]`, `max_actions_per_day: 20`). Returns `201 {"installed": [Playbook], "playbooks": [Playbook]}`. Audited `playbook.install`.

### `GET /api/admin/agent/playbooks`

Requires `agent:/operations` or `agent:/policies`. Returns `{"playbooks": [Playbook]}`.

### `POST /api/admin/agent/playbooks`

Requires `agent:/operations`. Body: `name` (1–100), optional `key` (normalized from the name when omitted), `description` (≤500), `status` (`paused` default, or `active`), `trigger_type` (`manual` default; `inbound_message`, `contact_added`, `manual`), `trigger_config` (`{keyword?, channel_id?}`), and `steps` (validated as above; agent steps must reference an agent in the organization). Returns `201 {"playbook": Playbook}`; `409` on duplicate key. Audited `playbook.create`.

### `PATCH /api/admin/agent/playbooks/{id}`

Requires `agent:/operations`. Any of `name`, `description`, `status`, `trigger_type`, `trigger_config`, `steps`. Existing runs keep their snapshotted steps. Returns `{"playbook": Playbook}`. Audited `playbook.update`.

### `DELETE /api/admin/agent/playbooks/{id}`

Requires `agent:/operations`. Deletes the playbook; run history is kept (runs keep `playbook_name`). Returns `{"ok": true}`. Audited `playbook.delete`.

### `POST /api/admin/agent/playbooks/{id}/run`

Requires `agent:/operations`. Body `{ "contact_id": "uuid" }` — the contact must exist in the organization (any playbook can be run manually, regardless of its configured trigger). Queues a `manual` run and returns `201 {"run": Run}`. Audited `playbook.run`.

### `GET /api/admin/agent/playbooks/runs?playbook_id=&limit=50`

Requires `agent:/operations` or `agent:/policies`. Returns `{"runs": [Run]}` newest first (limit 1–200). Each run includes `playbook_id`, `playbook_name`, `trigger_type`, `status`, `contact_id`, `contact_name`, `contact_phone`, `conversation_id`, `message_id`, `steps`, `context` (trigger, per-step results such as `trace_id`, `message_id`, `approval_id`, `response`), `current_step`, `step_count`, `next_run_at`, `error`, `started_at`, `finished_at`.

### Worker execution

The embedded worker claims due runs (`status IN (queued, running, waiting)` and `next_run_at IS NULL OR <= NOW()`, `FOR UPDATE SKIP LOCKED`) after processing events and jobs each tick and calls `Advance` in the run's organization context. Sends are re-checked every ~5 s until the linked message is `sent`/`delivered` (advance), or `failed`/`rejected`/`cancelled` (fail the run).

## Connected runtime tools (custom HTTP & MCP)

Operators extend the runtime from **Intelligence → Tool Registry** (`/tools`). Connected tools are organization-scoped, declared with AI permissions like built-ins and recorded as `execution` spans when called. The read model is part of `GET /api/admin/agent/control-plane`:

- `runtime.tools[]` — every offered tool including connected ones, with `source` = `builtin`, `http` or `mcp` (connected tools add `lookup_order` etc. after the built-ins).
- `catalog.tool_names` — built-in + connected tool names, valid for skill `tool_names`.
- `connected_tools.custom_tools[]` and `connected_tools.mcp_servers[]` — full management views. Header values are write-only: responses expose `header_names` (canonical names) and `has_headers`, never the values.
- `catalog.ai_permissions[]` includes **Call connected tools** (`ai:tool.invoke`, risk `medium`, external, an execution permission requiring `agent:/operations` or `agent:/policies` to grant).

All mutations, test calls and MCP discovery require `agent:/operations` (the same `requireMutate` guard as other control-plane mutations); read-only console tabs can list connections without secrets. Cross-organization IDs behave as 404. Audited actions: `tool.create`, `tool.update`, `tool.delete`, `tool.test`, `tool.mcp.connect`, `tool.mcp.update`, `tool.mcp.refresh`, `tool.mcp.delete` (snapshots never include header values).

### Custom HTTP tools

#### `POST /api/admin/agent/tools`

Requires `agent:/operations`. Body (max 64 KiB):

```json
{
  "name": "lookup_order",
  "description": "Look up an order's fulfilment status by order id.",
  "method": "POST",
  "url": "https://api.example.com/orders/lookup",
  "headers": { "Authorization": "Bearer …", "X-Team": "ops" },
  "parameters": {
    "type": "object",
    "properties": { "order_id": { "type": "string" } },
    "required": ["order_id"]
  },
  "required_permissions": ["ai:tool.invoke"],
  "timeout_ms": 15000
}
```

- `name` — 2–48 lowercase letters, digits or underscores starting with a letter; cannot match a built-in tool or start with the reserved `mcp_` prefix. Names are unique per organization and immutable after creation.
- `description` — 1–800 characters (sent to the model).
- `method` — `POST` (default; arguments become the JSON request body) or `GET` (arguments become query parameters; strings/bools/numbers verbatim, nested values JSON-encoded).
- `url` — `http` or `https`, no embedded credentials, ≤ 1000 chars. Loopback and private hosts are allowed by design (internal APIs); the API's outbound HTTP client never follows redirects (`3xx` → error). `timeout_ms` must be 1000–30000 (default 15000).
- `headers` — optional JSON object of header names to values (≤ 20 headers, values ≤ 2000 chars, total ≤ 8000, no CR/LF/control chars, canonicalized). Managed hop-by-hop headers (`Host`, `Content-Length`, `Transfer-Encoding`, `Connection`, `Keep-Alive`, `Upgrade`, `Proxy-Authorization`, `Proxy-Connection`, `Te`, `Trailer`, `Accept-Encoding`) are rejected. Values are sealed with AES-256-GCM (same `MOORCTL_SECRET_KEY` as provider keys); `503` if no encryption key is configured. Sending `{}` clears stored headers; omitting `headers` on update keeps them.
- `parameters` — JSON Schema object (≤ 16 KiB) sent as the function parameters; defaults to `{"type":"object","properties":{}}`. `type` must be `"object"` when present; `properties` must be an object; `required` must be an array of strings.
- `required_permissions` — non-empty list of catalog AI permissions (normalized). The tool is offered to an agent only when its effective permissions include all of them.
- `status` — `active` (default) or `disabled`.

Returns `201 {"tool": CustomTool}`; `409` on a duplicate name; `400` for validation errors; `429`? No. Response view fields: `id`, `name`, `description`, `method`, `url`, `header_names`, `has_headers`, `parameters`, `required_permissions`, `timeout_ms`, `status`, `last_tested_at`, `last_error`, `created_at`, `updated_at`.

#### `PATCH /api/admin/agent/tools/{id}`

Requires `agent:/operations`. Partial update of `description`, `method`, `url`, `headers` (omit to keep, `{}` to clear), `parameters`, `required_permissions`, `timeout_ms`, `status`. Sending a different `name` → `400` (`Tool name cannot be changed after creation`). Returns `{"tool": CustomTool}`; `404` when unknown or another organization's.

#### `DELETE /api/admin/agent/tools/{id}`

Requires `agent:/operations`. Returns `{"ok": true}`; `404` when unknown. Removes the tool from subsequent runs immediately.

#### `POST /api/admin/agent/tools/{id}/test`

Requires `agent:/operations`. Body `{ "args": { "order_id": "ORD-1001" } }` (optional; defaults to `{}`; max 32 KiB). Performs a real HTTP call with the stored headers (even while the tool is disabled), records `last_tested_at` and `last_error` on the tool, and returns `200`:

```json
{ "ok": true, "result": "{\"order_id\":\"ORD-1001\",\"status\":\"shipped\"}", "error": "", "duration_ms": 14, "tool": CustomTool }
```

Non-2xx responses, redirects, timeouts and connection errors return `200` with `"ok": false` and a bounded `"error"` (for example `HTTP 500: …` or `HTTP 302 redirect to … was not followed`). Responses are capped at 256 KiB read and 8000 characters returned to the model.

#### Runtime execution

When an agent holding all `required_permissions` calls the tool, the runtime sends the model arguments with the decrypted headers. Returned text becomes the tool result; errors are prefixed `Error:` and recorded on the failed span. A tool that is disabled or whose permissions are not all in the agent's effective set is not sent to the model; a forced call is refused with `tool <name> is not available to this agent`.

### Remote MCP servers

MCP connections use the **Streamable HTTP** transport (current MCP spec) at a single `http`/`https` endpoint. moorCtlr performs `initialize` (`protocolVersion: "2025-03-26"`, captures `Mcp-Session-Id`), `notifications/initialized`, then `tools/list` (paginated up to 10 pages / 100 tools) or `tools/call`. Responses may be `application/json` or `text/event-stream` (SSE events are parsed until the matching JSON-RPC response arrives; JSON-RPC errors and `isError: true` results surface as tool errors). On a `404` for a session, the client re-initializes once. Stdio servers are not launched. Use static headers (for example `Authorization: Bearer …`) for authentication; OAuth is not implemented.

Configured tools are exposed as `mcp_<slug>_<sanitized tool name>` (lowercase snake, ≤ 60 chars, collision-suffixed `_2`, `_3`, …). `<slug>` is 2–20 lowercase letters/digits/underscores derived from the server name (or supplied explicitly on create) and is immutable afterwards. Tools discovered as image/audio/resource content are summarised as text markers; text content is joined and capped at 8000 characters.

- **`POST /api/admin/agent/tools/mcp`** — requires `agent:/operations`. Body `{"name": "Guest Desk", "slug": "optional", "url": "https://mcp.example.com/mcp", "headers": {"Authorization": "Bearer …"}, "required_permissions": ["ai:tool.invoke"]}`. Connects and runs discovery before saving; discovery failure (bad auth, unreachable host, invalid MCP response) returns `502` and nothing is stored. On success all discovered tools are enabled and the server is saved as `connected`. Returns `201 {"server": MCPServer}`; `409` for a duplicate name or slug.
- **`PATCH /api/admin/agent/tools/mcp/{id}`** — requires `agent:/operations`. Partial update of `name`, `url`, `headers` (omit to keep, `{}` to clear), `required_permissions`, `status` (`connected` or `disabled`), and `enabled_tools` (array of original MCP tool names; every listed name must exist, others are disabled). Changing `url` or `headers` re-runs discovery on save (failure → `502`, nothing saved) and refreshes the tool list; sending only `enabled_tools` updates the flags without contacting the server. Returns `{"server": MCPServer}`.
- **`POST /api/admin/agent/tools/mcp/{id}/refresh`** — requires `agent:/operations`. Re-runs discovery with the stored headers. Existing tools keep their enabled flag; newly discovered tools default to enabled; tools that disappeared are dropped. Updates `tools`, `protocol_version`, `server_info`, `last_refreshed_at`, `status` and `last_error`. Discovery failure persists `status: "error"` + `last_error` (cached tools remain listed and usable) and returns `502` with `MCP refresh failed: …`. Success returns `{"server": MCPServer}`.
- **`DELETE /api/admin/agent/tools/mcp/{id}`** — requires `agent:/operations`. Returns `{"ok": true}`.

`MCPServer` view fields: `id`, `name`, `slug`, `url`, `header_names`, `has_headers`, `required_permissions`, `status` (`connected`, `error`, `disabled`), `tools[]` (`name`, `exposed_name`, `description`, `input_schema`, `enabled`), `protocol_version`, `server_info`, `last_refreshed_at`, `last_error`, `created_at`, `updated_at`. Runtime calls use the server's `required_permissions` for every enabled tool; `disabled` servers expose no tools, while `error` servers keep offering cached enabled tools until calls fail or the server is disabled. Per-tool runtime calls preserve the original tool name and send `tools/call` to the server URL with stored headers.

Timeouts: MCP discovery 12 s, runtime `tools/call` 15 s per attempt; HTTP requests to MCP servers never follow redirects; responses are read with a 4 MiB cap and bounded tool output (8000 chars). `Content-Type`, `Accept`, `Mcp-Session-Id` and `Mcp-Protocol-Version` are managed by the client and cannot be overridden by stored headers.

## Runtime

### `POST /api/admin/agent/run`

Requires `agent:/operations`.

```json
{
  "agent_id": "uuid",
  "team_id": "optional-uuid",
  "connection_id": "optional-uuid",
  "model": "optional-model-id",
  "prompt": "Remember that my preferred currency is EUR.",
  "session_id": "console",
  "max_iterations": 6
}
```

Provider and model resolution on every run:

1. Provider: `connection_id` when supplied → otherwise the default stored connection → otherwise the environment fallback (`MOORCTL_LLM_*`).
2. Model: request `model` → agent's model override → connection's default model → environment default model.

```jsonc
{
  "trace_id": "uuid", "status": "succeeded",
  "agent_id": "uuid", "agent_key": "research-analyst", "agent_name": "Analyst",
  "team_id": "uuid", "team_name": "Research pod",
  "connection_id": "uuid", "connection_name": "Local vLLM",
  "session_id": "console",
  "response": "Done. Stored fact \"preferred_currency\".",
  "model": "qwen2.5-14b-instruct", "provider": "openai-compatible",
  "autonomy": "draft_only", "approval_required": false,
  "effective_permissions": ["ai:memory.read", "ai:memory.write", "ai:research.web"],
  "effective_skills": ["memory.recall", "web.research", "memory.capture"],
  "iterations": 2,
  "tool_calls": [
    { "name": "store_memory", "arguments": "{\"key\":\"preferred_currency\",\"value\":\"EUR\"}",
      "result_preview": "Stored fact \"preferred_currency\".", "ok": true, "duration_ms": 2 }
  ],
  "tokens_in": 1000, "tokens_out": 90, "cost_usd": 0.000204, "duration_ms": 820
}
```

Error responses:

| Status | Meaning |
| --- | --- |
| `400` | Invalid JSON/UUID, empty or oversized prompt, invalid session id or iteration count, unknown `connection_id`, invalid `model`, or no model could be resolved. |
| `403` | Control-plane authorization denied. Body: `{"error": "agent is not authorized to run", "reasons": [...], "decision": AuthorizationDecision}`. |
| `502` | The model provider request failed. The trace is marked failed. |
| `503` | No usable provider (none configured, missing API key, or a saved key that cannot be decrypted). The error message explains which connection needs attention. |
| `422` | The agent reached the maximum number of reasoning steps without a final answer. |
| `408` | The run was cancelled or timed out. |

Every finished run emits a durable event: `agent.run.completed` (payload includes `{"usage":{"input":N,"output":M}}`) or `agent.run.failed` (payload includes `stage`, `error` and `connection_id` when resolved). Prompt and response text are never included in event payloads.


## Telemetry, traces, memory and audit

### `GET /api/admin/agent/operations?hours=24&agent_id=<uuid>`

Requires `agent:/operations` or `agent:/runs`. `hours` ∈ 1–720 (default 24).

```jsonc
{
  "generated_at": "…", "hours": 24, "agent_id": "optional uuid",
  "service": { "name": "moorctl", "version": "0.1.0", "uptime_seconds": 123 },
  "runtime": { /* runtime identity */ },
  "traces": { "total": 5, "succeeded": 5, "failed": 0, "running": 0, "avg_duration_ms": 650, "total_tokens": 5100, "total_cost_usd": 0.00102 },
  "kinds": [{ "kind": "agent.run", "total": 5, "failed": 0, "running": 0, "avg_duration_ms": 650 }],
  "stages": [{ "stage": "model_call", "spans": 10, "failed": 0, "avg_duration_ms": 310 }],
  "models": [{ "provider": "openai-compatible", "model": "gpt-4o-mini", "calls": 10, "failed": 0, "tokens_in": 900, "tokens_out": 120, "cost_usd": 0.0002, "avg_duration_ms": 310 }],
  "tools": [{ "tool_name": "store_memory", "calls": 1, "failed": 0, "avg_duration_ms": 2 }],
  "sessions": { "sessions": 1, "turns": 4, "tokens": 24, "last_turn_at": "…" },
  "recent_turns": [{ "id": "…", "agent_id": "…", "agent_name": "Analyst", "session_id": "console", "role": "user", "content_preview": "…", "token_count": 0, "created_at": "…" }],
  "audit_24h": 3,
  "cost_note": "Cost values are list-price estimates for common hosted models. Local or unknown models are estimated at zero."
}
```

### `GET /api/admin/agent/traces?limit=20&status=&kind=&agent_id=`

Returns `{"traces": [TraceSummary]}` ordered newest first. `limit` ∈ 1–100. Each summary includes `trace_id`, `kind`, `status`, `agent_id`, `agent_name`, `team_id`, `team_name`, `model`, `prompt_version`, `started_at`, `finished_at`, `duration_ms`, `total_tokens`, `total_cost_usd`, `error`.

### `GET /api/admin/agent/traces/{traceId}`

Returns `{"trace": TraceDetail, "spans": [TraceSpan]}`. `TraceDetail` adds `input` and `output`. Spans include `id`, `stage`, `name`, `status`, `started_at`, `duration_ms`, `model`, `prompt_version`, `tool_name`, `tool_args`, `input`, `output`, `tokens_in`, `tokens_out`, `cost_usd`, `error`.

### `GET /api/admin/agent/memories?agent_id=<uuid>&q=&limit=50`

Returns `{"facts": [{ "id", "agent_id", "key", "content", "created_at", "updated_at" }]}`. `q` performs a keyword search (max 200 characters).

### `GET /api/admin/agent/turns?agent_id=<uuid>&limit=30`

Requires `agent:/operations` or `agent:/runs`. Returns `{"turns": [{ "id", "agent_id", "agent_name", "session_id", "role", "content_preview", "token_count", "created_at" }]}` newest first (`limit` 1–100). Omit `agent_id` for all agents.

### `GET /api/admin/agent/audit?limit=50`

Requires `agent:/operations` or `agent:/audit`. Returns `{"entries": [{ "id", "actor_user_id", "actor_email", "action", "target_type", "target_id", "before", "after", "reason", "created_at" }]}` newest first (limit 1–200).

## Jobs, events and configuration

Reads accept any console tab; mutations require `agent:/operations`.

### `GET /api/admin/agent/jobs?status=&kind=&limit=30`

Returns durable background jobs newest first along with `counts` per status:

```jsonc
{
  "jobs": [{
    "id": "uuid", "kind": "provider.probe", "status": "succeeded",  // queued | running | succeeded | failed | dead
    "payload": { "provider_id": "uuid" }, "result": { "models": 3, "status": "healthy" },
    "error": "", "attempts": 1, "max_attempts": 3,
    "run_at": "…", "started_at": "…", "finished_at": "…", "created_at": "…", "updated_at": "…"
  }],
  "counts": { "queued": 0, "running": 0, "succeeded": 4, "failed": 0, "dead": 0 }
}
```

`status` ∈ `queued | running | succeeded | failed | dead`; `limit` ∈ 1–100. Invalid filters return `400`.

### `POST /api/admin/agent/jobs/{id}/retry`

Resets a `failed` or `dead` job to `queued` (clears the error, keeps attempt history bounded) so the worker runs it again. Returns `{"job": Job}`. Returns `404` if missing and `409` if the job is not in a retryable state. Audited as `job.retry`.

### `GET /api/admin/agent/events?status=&topic=&limit=30`

Returns durable domain events newest first plus `counts` per status. `status` ∈ `pending | processing | processed | failed | dead`; `topic` is an exact match such as `provider.updated` or `agent.run.failed`.

```jsonc
{
  "events": [{
    "id": "uuid", "topic": "agent.run.completed", "status": "processed",
    "payload": { "agent_id": "…", "trace_id": "…", "status": "succeeded", "usage": { "input": 920, "output": 66 } },
    "attempts": 1, "max_attempts": 5, "error": "",
    "available_at": "…", "processed_at": "…", "created_at": "…", "updated_at": "…"
  }],
  "counts": { "pending": 0, "processing": 0, "processed": 12, "failed": 0, "dead": 0 }
}
```

Topics currently emitted: `provider.created`, `provider.updated`, `provider.deleted`, `agent.run.completed`, `agent.run.failed`. Payloads pass through the secret-key redactor before storage.

### `POST /api/admin/agent/events/{id}/replay`

Queues a `processed`, `failed` or `dead` event for processing again by the worker (handlers are idempotent — for example a provider event re-ensures a probe job). Returns `{"event": Event}`. Returns `404` if missing and `409` if the event is `pending` or `processing`. Audited as `event.replay`.

### `GET /api/admin/agent/config`

Non-secret runtime configuration used by the Configuration page. Requires any console tab.

```jsonc
{
  "service": { "name": "moorctl", "version": "0.1.0", "app_env": "development", "uptime_seconds": 123 },
  "policy_version": "moorctl-policy-v1",
  "runtime": { /* same runtime identity as control-plane.runtime */ },
  "model_fallback": {
    "kind": "openai-compatible", "base_url": "https://api.openai.com/v1", "model": "gpt-4o-mini",
    "has_api_key": true, "configured": true, "timeout_seconds": 60, "max_agent_iterations": 6
  },
  "secret_encryption": { "algorithm": "AES-256-GCM", "key_source": "dedicated" },  // dedicated | jwt-secret-fallback | local-generated
  "worker": { "enabled": true, "interval_seconds": 5, "provider_probe_interval_seconds": 900 },
  "limits": { "max_workflow_blocks": 64, "max_team_members": 24, "max_actions_per_day": 1000, "max_instructions_len": 16000, "max_provider_models": 100, "max_prompt_chars": 8000, "max_agent_iterations": 6 },
  "catalogs": { "stages": 11, "ai_permissions": 11, "builtin_skills": 16, "tools": 7, "console_tabs": 4, "provider_connections": 1 }
}
```

## Operators (organization members, super admin only)

Operator endpoints manage membership in the session's organization. Accounts are global; permissions are per organization.

### `GET /api/admin/operators`

Returns `{"operators": [UserView]}` — the members of the current organization with their effective console permissions and membership `is_active` state.

### `POST /api/admin/operators`

```json
{
  "email": "policies@example.com", "first_name": "Polly", "last_name": "Policy",
  "password": "at-least-8-chars",
  "is_super_admin": false,
  "console_permissions": ["agent:/policies"]
}
```

- New email: creates a global account with the password and adds it to the current organization.
- Existing account: the supplied `password` must match that account's current password; it is then added to the organization without changing the account's password or name. A wrong password or an existing membership returns `409`.
- Super admins implicitly receive all tabs. `201 Created` → `{"operator": UserView}`. Invalid tab or weak password → `400`. Audited as `operator.create`.

### `PATCH /api/admin/operators/{id}`

Partial update of a member of the current organization: `first_name`, `last_name`, `password`, `is_active`, `console_permissions`. You cannot deactivate yourself, and the last active super admin of the organization cannot be deactivated. Returns `{"operator": UserView}`.

### `DELETE /api/admin/operators/{id}`

Removes the member from the current organization; the global account is deleted when it has no remaining memberships. You cannot delete yourself or the last active super admin. Returns `{"ok": true}`.

### Organization scoping

Every resource endpoint below is scoped to the organization in the session token. IDs from another organization behave as if they do not exist (404), listings only return the current organization's rows, and background jobs/events always run in the organization that produced them.

## Catalog reference

- **Stages**: `listen`, `identify`, `classify`, `research`, `match`, `value`, `draft`, `validate`, `approve`, `execute`, `learn`.
- **AI permissions**: `ai:memory.read`, `ai:memory.write`, `ai:research.web`, `ai:tool.invoke`, `ai:data.read`, `ai:data.write`, `ai:analytics.read`, `ai:draft.create`, `ai:message.send`, `ai:content.publish`, `ai:workflow.execute`, `ai:config.manage`.
- **Autonomy**: `suggest`, `draft_only`, `execute_with_approval`, `execute_auto`.
- **Orchestration modes**: `sequential`, `parallel`, `router`, `review`.
- **Block types**: `stage`, `agent`, `team`, `gate`.
- **Channels**: `email`, `chat`, `slack`, `sms`, `social`, `webhook`, `system`.
- **Action types**: `send_message`, `email_send`, `content_publish`, `webhook_call`.

## curl walkthrough

```bash
API=http://localhost:8080/api

TOKEN=$(curl -s -X POST $API/auth/login -H 'Content-Type: application/json' \
  -d '{"email":"admin@moorctl.local","password":"moorctl-dev-password"}' | jq -r .token)

# Overview
curl -s $API/admin/agent/control-plane -H "Authorization: Bearer $TOKEN" | jq '.agents[].name'

# Add a keyless local vLLM connection and discover its models
PROVIDER_ID=$(curl -s -X POST $API/admin/agent/providers -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' -d '{
    "name": "Local vLLM", "kind": "openai-compatible",
    "base_url": "http://localhost:8000/v1", "models": ["qwen2.5-14b-instruct"], "default_model": "qwen2.5-14b-instruct"
  }' | jq -r '.provider.id')
curl -s -X POST $API/admin/agent/providers/discover -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' -d "{\"provider_id\":\"$PROVIDER_ID\"}" | jq '.models'

# Run an agent with a specific connection and model
curl -s -X POST $API/admin/agent/run -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' -d "{
    \"agent_id\": \"<agent-uuid>\", \"connection_id\": \"$PROVIDER_ID\",
    \"model\": \"qwen2.5-14b-instruct\", \"prompt\": \"Say hello\"
  }" | jq '{response, model, provider, connection_name}'

# Queue a provider health probe and watch the worker process events and jobs
curl -s -X POST $API/admin/agent/providers/$PROVIDER_ID/probe -H "Authorization: Bearer $TOKEN" | jq '{id: .job.id, deduplicated}'
sleep 6
curl -s "$API/admin/agent/jobs?limit=5" -H "Authorization: Bearer $TOKEN" | jq '.counts'
curl -s "$API/admin/agent/events?limit=5" -H "Authorization: Bearer $TOKEN" | jq '.events[] | {topic, status}'
curl -s "$API/admin/agent/providers" -H "Authorization: Bearer $TOKEN" | jq '.providers[] | {name, health_status, last_checked_at}'

# Create a draft agent
curl -s -X POST $API/admin/agent/control-plane/agents -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' -d '{
    "name": "Scout", "skills": ["memory.recall"], "permissions": ["ai:memory.read"]
  }' | jq '.agent | {id, key, status}'

# Permission simulator
curl -s -X POST $API/admin/agent/control-plane/authorize -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' -d '{"agent_id":"<agent-uuid>","skill_key":"memory.recall","stage":"research"}' | jq '{allowed, decision, reasons}'
```
