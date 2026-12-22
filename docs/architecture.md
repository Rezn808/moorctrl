# Architecture

moorCtlr is a small monorepo with two deployables and no proprietary or heavy infrastructure dependencies:

```
moorCtlr/
├── server/                 Go API + control plane + runtime (single binary)
│   ├── main.go             bootstrap, migrations, HTTP server
│   └── internal/
│       ├── config/         environment configuration
│       ├── auth/           bcrypt passwords + HS256 JWT tokens
│       ├── access/         console tab catalog + effective operator access
│       ├── controlplane/   pure catalog + evaluation engine (no I/O)
│       ├── agent/          multi-provider tool-calling runtime (OpenAI-compatible + Anthropic)
│       │   └── tools/      permissioned built-in tools + SSRF-safe web access
│       ├── secret/         AES-256-GCM encryption for provider API keys
│       ├── store/          PostgreSQL persistence, migrations, traces, telemetry, jobs/events
│       ├── worker/         embedded queue worker: events → jobs, provider health probes
│       └── api/            HTTP handlers, middleware, authorization checks
├── admin/                  Next.js 15 console (React 19, TypeScript)
├── docker-compose.yml      PostgreSQL + server + admin
└── docs/
```

Data flows in one direction: the admin console talks JSON over HTTP to the Go server; the server owns all authorization, persistence and model-provider calls. There is no gRPC surface, no message broker and no external secret store requirement.

## Server components

- **`internal/controlplane`** is pure and deterministic. It owns the static catalogs (11 stages, AI permissions, autonomy levels, orchestration modes, block types, guardrails, channels, action types, built-in skills) and the evaluation rules (`EvaluateAgent`, `EvaluateTeam`, `Authorize`). Because it has no database or HTTP dependency it is heavily unit tested and shared by the simulator, the handlers and the runtime.
- **`internal/access`** models human access as four console tabs: `agent:/operations`, `agent:/policies`, `agent:/runs`, `agent:/audit`. Super admins implicitly hold all tabs. It also decides whether an operator may grant a given AI permission.
- **Tenancy** is organization-based. `admin_users` are global identities; `org_members` holds per-organization super-admin status, console tabs and active state. Every tenant table carries `org_id`. The JWT includes the active `org_id`; middleware loads the membership, rejects inactive memberships, attaches the organization to the request context (`store.WithOrg`), and every store method fails closed (`ErrNoOrg`) when the context has no organization. Background events and jobs carry their `org_id` and the worker re-establishes that context before handling them.
- **`internal/store`** owns the PostgreSQL schema (embedded SQL migrations applied on start), control-plane read/write queries, operator accounts, the audit log, traces/spans/model calls and memory (conversation turns + durable facts).
- **`internal/agent`** is the compact runtime: provider transports for any OpenAI-compatible endpoint (`/chat/completions` with function calling) and for the native Anthropic Messages API (`/v1/messages` with `tool_use` / `tool_result` blocks), a system-prompt builder, a bounded tool-calling loop, model discovery, cost estimation and trace instrumentation. `internal/agent/tools` is the tool registry; each tool declares the AI permissions it requires. `internal/toolconn` resolves organization-connected tools (custom HTTP tools and remote MCP servers) and implements their outbound HTTP and MCP clients.
- **`internal/secret`** is a small AES-256-GCM box used to encrypt provider API keys at rest. Keys are decrypted only in memory when a run, model discovery or a provider probe needs them.
- **`internal/worker`** is the embedded background worker started in the API process (unless `MOORCTL_WORKER_ENABLED=false`). It drains durable events and jobs, turns provider changes and failed runs into `provider.probe` jobs, probes each connection's models endpoint and writes `health_status` / `health_error` / `last_checked_at` back to the connection. It uses `FOR UPDATE SKIP LOCKED`, so running several API instances is safe. See [Background worker](#background-worker-events--jobs--provider-health).
- **`internal/api`** exposes the JSON API. Middleware order (outermost first): panic recovery → CORS → request logging → router. Protected routes additionally run `middlewareAuth`, which validates the JWT and loads the operator's *current* effective access from the database on every request.

## Data model

| Table | Purpose |
| --- | --- |
| `organizations` | Tenants: name, unique slug. Migration 0005 creates a deterministic `Default` organization for pre-existing single-tenant data. |
| `admin_users` | Global accounts: email (unique), bcrypt hash, display name, account-level active flag. |
| `org_members` | Per-organization membership: super-admin flag, console tab list, active flag. Primary key `(org_id, user_id)`. |
| `agent_skills` | Built-in and custom skills (per organization): stage, risk, required AI permissions, referenced runtime tools, approval flags, status. New organizations are seeded with copies of the 16 built-in skills and the canonical workflow. |
| `agent_definitions` | Agents: key, name, role, instructions, optional model override, status, autonomy, AI permissions, skills, guardrails. |
| `agent_teams`, `agent_team_members` | Teams: orchestration mode, status, permission ceiling, guardrails and ordered members with role/stage/handoff rule. |
| `agent_workflows`, `agent_workflow_versions` | Workflows with JSON blocks (including optional `x`/`y` canvas coordinates for the visual sequence composer), normalized `signals_config` JSONB (daily quota + per-signal enabled/tracked state) and an immutable version snapshot per save. |
| `agent_admin_audit` | Append-only audit trail: actor, action, target, before/after snapshots, reason. |
| `agent_trace_runs` | One row per execution (currently `agent.run`): status, model, tokens, cost estimate, input/output, error. |
| `agent_trace_spans` | Spans within a trace: stage, name, tool, tokens, cost, duration, input/output, error. |
| `agent_model_calls` | One row per provider call with provider/model, token usage, cost estimate, duration, status. |
| `agent_turns` | Conversation turns scoped to an agent and session id. |
| `agent_memories` | Durable facts scoped to an agent, unique by normalized key. |
| `agent_provider_connections` | Model provider connections: name, kind (`openai-compatible` or `anthropic`), base URL, encrypted API key + masked hint, model list, default model, default flag and health (`health_status`, `health_error`, `last_checked_at`). |
| `agent_jobs` | Durable background jobs: kind (`provider.probe`), status (`queued`, `running`, `succeeded`, `failed`, `dead`), payload, result, error, attempts, next run time. |
| `agent_events` | Durable domain events: topic (`provider.created`, `provider.updated`, `provider.deleted`, `agent.run.completed`, `agent.run.failed`), status (`pending`, `processing`, `processed`, `failed`, `dead`), payload, attempts, availability time. |
| `agent_channel_connections` | Messaging channels (Photon): project id, encrypted API key + masked hint, encrypted webhook signing secret + hint, unguessable webhook token, capabilities, default flag, last webhook time. |
| `agent_contacts` | Messaging recipients per organization: name, normalized phone (unique per org), email, tags, notes, consent status (`subscribed`, `pending`, `unsubscribed`), consent source/time, timezone. |
| `agent_conversations` | One thread per contact + channel/platform: Photon `external_space_id` and `provider_sender_id`, status (`open`, `paused`, `closed`), `automation_paused`, last message/inbound timestamps. Reused across messages for the same contact + channel. |
| `agent_messages` | Inbound and outbound messages: direction, status (`received`, `queued`, `awaiting_approval`, `sending`, `sent`, `delivered`, `failed`, `rejected`, `cancelled`), body, platform, provider message id, from/to handles, agent, trace, approval, error, sent/delivered timestamps. |
| `agent_message_approvals` | Approval queue for agent-drafted outbound messages: contact, conversation, agent, trace, recipient, platform, editable body, status (`pending`, `approved`, `rejected`, `sent`, `failed`, `cancelled`), reason, linked message, decision actor/time. |
| `agent_playbooks` | Playbook definitions per organization: key, name, description, template key, vertical, status (`active`, `paused`), trigger type (`inbound_message`, `contact_added`, `manual`) + JSON config (keyword, channel id), JSON steps (`agent`, `send_message`, `wait`). |
| `agent_playbook_runs` | Durable playbook executions: playbook id/name snapshot, trigger, contact, conversation, linked message, JSON steps snapshot, JSON context (trigger + per-step results), `current_step`, status (`queued`, `running`, `waiting`, `succeeded`, `failed`, `cancelled`), `next_run_at`, `error`, started/finished timestamps. |
| `agent_custom_tools` | Operator-defined HTTP tools per organization: name, description, method (`GET`, `POST`), URL, encrypted outbound headers + header-name list, JSON Schema parameters, required AI permissions, timeout, status (`active`, `disabled`), last test time/error. |
| `agent_mcp_servers` | Connected remote MCP servers per organization: name, immutable slug, URL, encrypted headers + header-name list, required AI permissions, status (`connected`, `error`, `disabled`), discovered tools (original + exposed name, description, input schema, enabled flag), protocol version, server info, last refresh time/error. |
| `agent_meta` | Internal bookkeeping (local fallback encryption key in ephemeral development mode, per-org demo seed markers). |

Migrations live in `server/internal/store/migrations/` and are applied in filename order inside individual transactions. Applied versions are recorded in `schema_migrations`.

## Control-plane evaluation

### Agents

`EvaluateAgent(agent, skills)` computes:

- **Effective permissions** — the explicit permission keys stored on the agent, validated against the catalog and returned in catalog order.
- **Skill assessments** — for each attached skill: `satisfied` only when the skill exists, is `active`, and every required permission is granted. Missing permissions are listed.
- **Effective skills** — the satisfied skills.
- **Issues** — unknown permissions, unregistered/disabled skills, missing permissions.

### Teams

`EvaluateTeam(team, agents, skills)` computes each member's **scoped permissions** as `member permissions ∩ team ceiling`, re-evaluates that member's skills under the scoped set, and derives the team's **effective permissions** as `union(member permissions) ∩ team ceiling`. A ceiling can only restrict; it can never grant a capability. Issues are raised for missing, inactive or duplicated members, unknown permissions, duplicate agents and members without satisfied skills.

### Authorization decisions

`Authorize(AuthorizeInput)` returns an explainable `AuthorizationDecision` (`allowed`, `decision`, `reasons`, ordered `checks`, effective permissions/skills, approval requirement, guardrails):

1. **target** — agent and/or team exist; unknown permissions are denied.
2. **team_membership** — when both an agent and a team are supplied, the agent must be a member.
3. **team_member** — a team-only request picks the first active member that satisfies the requested skill/permission.
4. **agent_status** / **team_status** — only `active` targets pass; everything else fails closed.
5. **permission** — the requested permission must be in the team-scoped effective set; a distinct message is returned when the member holds it but the team ceiling excludes it.
6. **skill** / **skill_stage** — the skill must be registered, active, attached, fully permitted and (if requested) in the requested stage.
7. **stage_coverage** — at least one effective skill must belong to the requested stage.
8. **autonomy** — `suggest` cannot draft; external execution requires `execute_with_approval` or `execute_auto`.
9. **channel_guardrail** — external execution requires the channel to be in the combined allowlist; an empty allowlist fails closed.

For external actions, `approval_required` is true when either the agent or team requires human approval, when the autonomy is not `execute_auto`, or when the skill itself is marked `requires_approval`.

## Runtime: a run from start to finish

`POST /api/admin/agent/run` calls `Runner.Run`:

1. **Request validation** — prompt required, ≤ 8,000 characters; session id ≤ 80 characters; iterations bounded.
2. **Fresh authorization** — the runner loads the current control-plane snapshot and calls `Authorize` with the agent (and optional team). The run is denied unless the target is active, any team context is active, and the agent has at least one effective skill.
3. **Tool filtering** — the runtime builds the model-facing tool list from the registry, including a tool only when every required permission is in the decision's effective permission set.
4. **Provider resolution** — the run picks a provider connection: an explicit `connection_id`, otherwise the default stored connection, otherwise the environment fallback (`MOORCTL_LLM_*`). The model comes from the run request override, then the agent's model override, then the connection's default model, then the environment default model. A stored connection's API key is decrypted in memory; unusable configurations fail closed with HTTP 503.
5. **Context assembly** — the system prompt combines the agent's role/description/instructions, effective skills, autonomy + combined guardrails, available tools, and relevant durable facts. The last 12 conversation turns for the agent + session are replayed as chat history. Facts matching the prompt's keywords are injected.
6. **Trace start** — a durable root trace (`kind=agent.run`) is opened and the user turn is stored. The trace input records the provider kind, connection id/name, model and prompt — never credentials.
7. **Tool-calling loop** (bounded by `MOORCTL_MAX_AGENT_ITERATIONS`):
   - Each provider call creates a `model_call` span and a model-call row with token usage and estimated cost.
   - If the model returns tool calls, the assistant message is appended and each call runs under its own span (stage `tool`, `retrieval` or `learning`). A tool that was not offered is refused even if the model asks for it. Tool panics are recovered; errors are returned to the model as `Error: …` text.
   - When the model returns a final message without tool calls, the loop ends.
8. **Completion** — the assistant turn is stored, the trace is finished with totals and output, an `agent.run.completed` event is recorded (usage only, no prompt text) and the result is returned with the trace id, connection/provider/model, response, tool calls, tokens, cost estimate and duration. Cancelled runs, provider failures, exhausted iteration limits and unexpected panics finish the trace as failed, emit `agent.run.failed` (stage, error, connection id) and are also returned as errors.

### Provider transports

The runtime keeps one provider-neutral message stack (`system`, `user`, `assistant` with optional tool calls, `tool` results) and translates it per connection kind:

- **OpenAI-compatible** sends the messages as-is with `tools` / `tool_choice: "auto"` to `{base_url}/chat/completions`, and lists models from `{base_url}/models`. This covers OpenAI, OpenRouter, Groq, Together, Mistral, DeepSeek, xAI, Google Gemini's OpenAI-compatible layer, vLLM, Ollama, LM Studio, llama.cpp and LiteLLM.
- **Anthropic** converts messages to alternating `user` / `assistant` content blocks with a top-level `system` prompt: assistant tool calls become `tool_use` blocks, tool results become `tool_result` blocks in a following user turn, tools are sent with `input_schema`, and `tool_use` response blocks are normalized back into tool calls. It calls `{base_url}/v1/messages` with `x-api-key` and `anthropic-version` headers and lists models from `/v1/models`.

Both transports report token usage and an estimated cost (list-price estimates for common hosted models; local/unknown models estimate at zero).

Provider failures mark the trace and span as failed and return HTTP 502. Reaching the iteration limit without a final answer marks the trace failed and returns HTTP 422.

### Span stages and the 11-stage view

The telemetry view never infers work that was not recorded. It maps recorded span stage names onto the canonical 11 workflow stages using each stage's `span_match` list:

| Recorded span stage | Workflow stage |
| --- | --- |
| `model_call` | 07 Draft |
| `tool` | 04 Research |
| `retrieval` | 04 Research |
| `learning` | 11 Learn |
| `ingest`, `identity`, `classification`, `matching`, `policy`/`decision`, `draft`, `validate`/`review`, `approve`, `execution`/`action` | reserved for your own executors |

The built-in runtime executes safe, read-only or memory tools plus `send_message` (stage `execution` → 10 Execute). `send_message` is the only real outbound executor: it sends SMS/iMessage through a connected Photon channel after enforcing consent, allowed channels, the daily cap and human approval. `content.publish` and `workflow.execute` remain governance definitions — connect your own executor and emit spans with the reserved stage names to show those steps in the workflow view.

## Messaging pipeline (SMS / iMessage)

1. **Inbound** — `POST /api/webhooks/photon/{token}` verifies the Standard Webhooks signature (when a signing secret is saved), records a `channel.message.received` domain event, then upserts the contact (unknown senders become `subscribed` contacts), applies `STOP`/`START` opt-out keywords, finds or creates the conversation (storing Photon `space.id` and `receivedBy.id` as the provider sender) and inserts the inbound message.
2. **Agent intent** — the runtime's `send_message` tool calls the messaging service with the run's effective policy (autonomy, `require_human_approval`, allowed channels, daily cap). The service resolves the recipient contact (phone or id), refuses inactive / non-subscribed contacts, picks the latest conversation's platform/channel or the default configured channel, checks the channel allowlist (`sms` covers SMS + iMessage, `chat` covers WhatsApp/Telegram) and counts the agent's outbound messages in the last 24 hours against `max_actions_per_day`. It then creates (or reuses) the conversation and inserts a draft message.
3. **Approval gate** — when the agent's combined guardrails require human approval or its autonomy is not `execute_auto`, the message is stored as `awaiting_approval` and an approval row is created. Otherwise a `message.send` job is queued immediately. Operators can edit the body on approval; rejecting marks the message and approval `rejected` and never queues a job.
4. **Delivery** — the worker's `message.send` job loads the message, conversation and channel, decrypts the Photon project API key, calls `POST {MOORCTL_PHOTON_API_BASE_URL}/v1/projects/{project_id}/messages` with `Authorization: Bearer <key>`, `Idempotency-Key: <message id>` and `{spaceId, senderId, content:{type:"text",format:"plain",text}}`, then records `sent` + provider message id (and marks the linked approval `sent`). Failures mark the message `failed` and retry with the job's bounded backoff. Outbound messages need a Photon conversation space (the contact must have messaged in first, or replied in an existing thread).
5. **Manual replies** — the Conversations inbox lets an operator reply in a thread; manual replies queue immediately (no agent approval gate) but still respect opt-out and channel availability.

## Playbooks

Playbooks (`server/internal/playbook`, `admin/components/pages/PlaybooksPage.tsx`) turn the messaging pipeline into executable sequences:

1. **Templates.** `Templates()` defines **Hotel guest concierge** (`hotel.guest-concierge`), **Airbnb stay assistant** (`airbnb.stay-assistant`) and **Shopify fulfilment updates** (`shopify.fulfilment-updates`). `InstallTemplates` creates the template's agents (active, `execute_with_approval`, `ai:memory.read` + `ai:message.send`) and playbook idempotently in the organization.
2. **Triggers.** `TriggerInbound` starts active `inbound_message` playbooks (honouring optional keyword/channel filters) from the Photon webhook handler when the contact is subscribed and the conversation is open with automation not paused. `TriggerContactAdded` starts `contact_added` playbooks for new subscribed contacts. `StartManual` queues a run for a chosen contact.
3. **Runs.** A run snapshots the steps and contact. The embedded worker claims due runs (`ClaimDuePlaybookRuns`, `FOR UPDATE SKIP LOCKED`) after events and jobs and calls `Engine.Advance` in the run's organization context:
   - `wait` increments the step and sets `next_run_at = now + seconds`;
   - `agent` renders the prompt template and calls `Runner.Run` (`SessionID = playbook-<run id>`) so the agent's tools, approval gate and guardrails apply; the trace id is recorded in the run context;
   - `send_message` calls `messaging.QueuePlaybookMessage` (consent, channel, daily cap, approval gate; `approval_required` defaults to true), then parks the run in `waiting` and re-checks the linked message every ~5 s. `sent`/`delivered` advances; `failed`/`rejected`/`cancelled` fails the run.
4. **Completion.** After the last step the run becomes `succeeded`. Missing contacts/agents, invalid steps or failed deliveries fail closed with a bounded `error`.

## Connected tools (Tool Registry)

`internal/toolconn` lets an organization extend the runtime without code changes. Connected tools are resolved per run under the run's organization context and treated exactly like built-ins for permission filtering:

1. **Custom HTTP tools** (`agent_custom_tools`) send model arguments as a JSON body (POST) or query string (GET) to an operator-supplied URL with decrypted headers. Redirects are not followed, non-2xx responses fail, the response is read with a 256 KiB cap and clipped to 8000 characters for the model. A test endpoint performs a real call with stored headers and records `last_tested_at`/`last_error`.
2. **Remote MCP servers** (`agent_mcp_servers`) speak the Streamable HTTP transport. Discovery runs `initialize` → `notifications/initialized` → `tools/list` (paginated, max 10 pages / 100 tools); tool calls run a fresh session and `tools/call`, handling both `application/json` and `text/event-stream` responses and retrying once if the server expires a session (`404`). Discovered tools get exposed names `mcp_<slug>_<sanitized tool name>` (≤ 60 chars, collision-suffixed), are prefixed in the model definition, and can be enabled or disabled per tool. Refreshing preserves existing enabled flags and enables new tools. A failed refresh marks the server `error` with `last_error` while keeping cached tools; disabling hides all its tools.
3. **Secrets.** Header values are validated (blocked hop-by-hop and protocol headers, no CR/LF) and sealed with AES-256-GCM using the same key material as provider connections. API views carry only canonical header names and `has_headers`; headers are decrypted in memory immediately before an outbound call.
4. **Runtime enforcement.** `Runner.WithDynamicTools(toolconn.Service)` loads the organization's active custom tools and enabled tools of non-disabled MCP servers once per run. They are filtered with the same predicate as built-ins (all `required_permissions` must be in the agent's effective, team-scoped permission set) and exposed in the model's tool list with `source: "http"` / `"mcp"` in the overview. Calls are recorded as spans with stage `execution` (→ 10 Execute) and name equal to the tool name; denied calls fail as spans. The new catalog permission `ai:tool.invoke` (**Call connected tools**) is marked external and execution-capable; any catalog permissions may be required by a connected tool, but `required_permissions` must be non-empty. Connected tools are offered to an agent only via permissions; skills may additionally list them in `tool_names` (validated against built-ins plus the organization's connected tools).
5. **Validation and errors.** Tool names are snake_case 2–48, cannot shadow built-ins and cannot use the reserved `mcp_` prefix. Parameter schemas must be JSON Schema objects (≤ 16 KiB). MCP server slugs are unique per organization and immutable. Mutations require Agent Operations and are audited (`tool.*`, `tool.mcp.*`).

## Background worker: events → jobs → provider health

moorCtlr keeps its queues in PostgreSQL and processes them in-process — no broker, cron or sidecar.

1. **Events** are recorded before side effects. Provider create/update/delete append `provider.created`, `provider.updated` and `provider.deleted`; runtime runs append `agent.run.completed` or `agent.run.failed` (payloads carry usage numbers under `usage`, never prompt or response text).
2. **Processing.** Every `MOORCTL_WORKER_INTERVAL_SECONDS` (default 5s) the worker claims due events (`FOR UPDATE SKIP LOCKED`), handles them, marks them `processed`, or schedules a retry with backoff (`failed` → `dead` after `max_attempts`). Provider lifecycle events and `agent.run.failed` enqueue a deduplicated `provider.probe` job for the affected connection.
3. **Jobs.** Workers claim due jobs, run the handler, and store `result` or `error`. Failed jobs retry with backoff before becoming `dead`. Operators can **Retry** failed/dead jobs and **Replay** processed/failed/dead events from **Jobs & Events** (both require Agent Operations and are audited as `job.retry` / `event.replay`).
4. **Provider probes.** `provider.probe` calls the connection's models endpoint with the stored (decrypted) key and a short timeout. A successful list — or an HTTP 404/405/501 (endpoint has no model list, but the host answered) — marks the connection `healthy`. Other statuses, auth errors, timeouts and unreachable hosts mark it `unhealthy` with the error recorded on the connection. The worker also sweeps every `MOORCTL_PROVIDER_PROBE_INTERVAL_SECONDS` (default 900s) and at startup for connections whose health is missing or stale.

Health is stored on the connection and exposed in the Model Providers table, the Command Centre, `/api/admin/agent/providers`, and `/api/admin/agent/config` (worker settings). `GET /api/admin/agent/operations` includes `audit_24h` for dashboards.

## Workflow publish checks

`BuildWorkflowIssues` produces blocking errors and warnings:

- empty workflows, missing or duplicate block ids, unknown block types or stages;
- agent blocks referencing a missing or inactive agent, or an agent without a satisfied skill for the block's stage;
- team blocks referencing a missing or inactive team, or a team with no active member covering the stage;
- warnings for `execute_auto` agents and for execute-stage agent/team blocks without an approval gate.

Publishing fails with HTTP 409 and the list of blocking issues. Editing a published workflow (save or add block) creates a new draft version while keeping `published_version` intact. Blocks may carry optional canvas coordinates (`x`, `y`, both or neither, finite numbers in ±10000) for the visual sequence composer; coordinates are stored in the block JSON, validated like other block fields and ignored by publish checks. Workflows also store a normalized `signals_config` (daily quota 1–2000, 10-signal catalog with per-signal `enabled`/`tracked` state) updated by a dedicated Signals endpoint: catalog labels/categories/descriptions always come from the server, tracked sources are trimmed/deduplicated/bounded (max 20 per signal, 80 chars), and saving signals is audited (`control.workflow.signals.update`) without bumping the workflow version. Live signal telemetry counts recorded org events from the last 7 days (`agent_messages` inbound, `agent_contacts`, `agent_playbook_runs`, `agent_trace_runs`, connected-tool and web-research spans) and omits planned signals.

## Memory

- **Conversation turns** (`agent_turns`) are stored per agent + session and replayed into the prompt. The run console defaults to the `console` session.
- **Durable facts** (`agent_memories`) are written by the `store_memory` tool (requires `ai:memory.write`) and are available through `recall_memory` / `search_memory` (requires `ai:memory.read`). Facts are upserted by normalized key and are also injected into the prompt when they match the prompt's keywords.
- Memory is deliberately database-only: no vector database or embedding provider is required.

## Admin console

The Next.js 15 App Router app is a multi-page console. A persistent root layout (`AppFrame` + `Sidebar` + `ConsoleContext`) handles authentication, loads the control-plane read model once and renders the grouped sidebar. Every page is a thin route under `admin/app/` backed by a component in `admin/components/pages/`:

| Sidebar group | Pages |
| --- | --- |
| **Command** | Command Centre (`/`), Agent Operations (`/operations`), Execution Traces (`/traces`), Jobs & Events (`/jobs`) |
| **Intelligence** | Memory Explorer (`/memory`), Tool Registry (`/tools`) |
| **Orchestration** | AI Agents (`/operations?tab=agents`), Skills Registry (`?tab=skills`), AI Teams (`?tab=teams`), Workflows & Sequences (`?tab=workflows`), Playbooks (`/playbooks`) |
| **Execution** | Run Console (`/run`), Model Providers (`/providers`) |
| **Governance & Insights** | Policies & Permissions (`/policies`), Analytics & Outcomes (`/analytics`), Audit & Debug (`/audit`), Configuration (`/config`) |
| **Guides** | Get started (`/onboarding`), Framework Guide (`/guide`), How to Use (`/how-to-use`) |

Accounts can belong to several organizations; the sidebar header shows the current organization as a switcher (`+ New organization…` creates and switches to a fresh org). The sign-in form has a **Create an organization** mode that signs up a new account + organization in one step. Existing single-tenant installs land in the `Default` organization after migration.

A **Messaging** sidebar group adds **Contacts** (`/contacts`), **Conversations** (`/inbox`) and **Approvals** (`/approvals`). The Command Centre shows the channel card, a pending-approvals counter in Operational state, and the shared inbox/approval queue is polled while open.

Sidebar items are filtered by the operator's console tabs (for example, Jobs & Events and Execution Traces need Agent Operations or Runs & Telemetry; Configuration accepts any tab). What each page shows:

- **Command Centre** — an operational/degraded badge computed from failed 24h traces, dead jobs/events and unhealthy providers; a **Connect SMS / iMessage** card next to the model card that shows the connected Photon channel (name, default flag, capabilities, last webhook) or offers to connect one, opening a channel dialog (Photon project ID, write-only API key, optional webhook signing secret, capabilities, default sender ID, default channel; connected channel list with copyable webhook URL, Make default, Disable/Enable and Delete); a leading model card that shows the connected provider, default model, default flag and health (or offers to connect one) and opens an inline connect dialog (preset, base URL, write-only key, model discovery, default selection, connected-model list, make-default and probe) without leaving the page; quick actions; runtime identity strip; priority workspace cards for orchestration and model providers; rolling 24h counters; operational state; an agent-runtime evidence table; recent traces, jobs and events.
- **Agent Operations** — tabbed control plane: AI Agents, Skills, AI Teams and Workflows & Sequences with live evaluation and publish checks (legacy `?tab=security` redirects to `/policies`). **Workflows & Sequences** uses a campaign-style workflow composer: a workflow selector, summary badges and Save new version / Publish / Discard actions above four tabs — **Overview** (details, Drafting/Execution/Review assignment cards, Signals & sequence summary, publish checks and version history), **Signals** (daily signal quota slider/number, grouped signal catalog with enable checkboxes, tracked-source chips, “Not instrumented” warnings for planned signals and live 7-day recorded checks; Save signals persists via the signals endpoint without bumping the workflow version), **Sequence** (visual dot-grid canvas: draggable nodes with optional persisted `x`/`y` positions, curved SVG connectors labelled approved/reviewed, a template toolbar with Require-review-on-execute toggle and Fit, a block library with drag/drop and planned previews, and an Inspect panel editing label, stage, agent/team owner, human approval, on-failure mode, note, next-block ordering and delete) and **AI & Team** (stage ownership cards and available agents/teams).
- **Execution Traces** — filterable trace archive, deep-linkable `?trace=<id>`, 11-stage workflow path for the selected trace, per-stage span detail with input/output, full span table and trace input/output JSON.
- **Jobs & Events** — job and event status counters, job table with payload/result, **Retry**, event table with **Replay**, and a **Probe providers** action; auto-refreshes every 5 seconds.
- **Memory Explorer** — durable facts per agent with keyword search, plus conversation turns across agents / for one agent.
- **Tool Registry** — built-in runtime tools, **connected tools** (custom HTTP tools and remote MCP servers) with add/edit/test modals, encrypted write-only headers, permission chips, per-MCP-tool enable checkboxes, Refresh, Disable/Enable, Delete and agent-offer chips; the permission → tool → agent matrix covers built-in and connected tools. Read-only operators can inspect everything; changes require Agent Operations.
- **Run Console** — invoke an active agent with a chosen provider connection, model, optional team context and session; recent runs list with trace links.
- **Model Providers** — connection manager with presets (OpenAI, Anthropic, Gemini, OpenRouter, Groq, Together, Mistral, DeepSeek, xAI, Ollama, vLLM, LM Studio, llama.cpp, custom), base URL, write-only API key, model discovery, manual model chips, default model, default connection, health status with **Probe**, and environment fallback status. The Command Centre connect dialog adds three quick paths: **Sign in with OpenRouter** (OAuth PKCE — browser generates a verifier/S256 challenge, OpenRouter redirects back to `/oauth/openrouter` with a code, the server exchanges it at `MOORCTL_OPENROUTER_AUTH_URL`, encrypts the returned key, fetches models and prefers `openrouter/auto` as default); **local detection** (`GET /api/admin/agent/providers/local` probes fixed loopback targets for Ollama `:11434`, LM Studio `:1234`, vLLM `:8000` and llama.cpp `:8081`, offering one-click connect or prefill); and **auto-discovery on create** (`auto_discover: true` fetches the provider's model list and picks the first model when no models were supplied).
- **Policies & Permissions**, **Analytics & Outcomes**, **Audit & Debug**, **Configuration** — simulator + catalog + operators; trace health, model usage, tool reliability, sessions and stage topology; runtime debug info + audit trail; read-only non-secret configuration (fallback, encryption key source, worker settings, limits).
- **Playbooks** — installable starter templates (Hotel, Airbnb, Shopify), installed playbooks with step outlines, trigger badges, activate/pause, delete, **Run now** for a subscribed contact, and a live-polling recent-runs table showing status, step progress, next check/finish time and errors (links to Approvals and Conversations).
- **Get started** — onboarding wizard: auto-ticking checklist (starter templates installed, model connected, SMS / iMessage channel configured, contacts added), template picker that installs selected/all templates, per-step guidance with deep links to the Command Centre dialogs, and a live setup-status panel. New organizations land here after signup.
- **Framework Guide** and **How to Use** — a reference for the authorization model, provider protocols, lifecycle, signals → sequences → execution, plus a step-by-step walkthrough with links.

The console is a pure client of the JSON API; it never receives database credentials or model-provider keys.
