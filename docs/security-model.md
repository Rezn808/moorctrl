# Security model

moorCtlr treats agent governance as a least-privilege problem. Two independent authorization layers are combined:

1. **Human access** — what an operator may do in the console, expressed as console tabs.
2. **AI permissions** — what an AI agent may do, expressed as explicit capability grants on the agent definition.

Neither layer can silently widen the other.

## 1. Operators and authentication

- The first super admin is created on first start from `MOORCTL_ADMIN_EMAIL` and `MOORCTL_ADMIN_PASSWORD` (minimum 8 characters). The password is hashed with bcrypt; it is never logged or stored in plaintext. If the operator table is not empty, the bootstrap variables are ignored.
- Passwords are verified with bcrypt. Login failures return the same generic `invalid email or password` response for unknown email, inactive account and wrong password, so accounts cannot be enumerated.
- The login endpoint is rate limited per client IP (10 failed attempts per 5 minutes, in memory). Successful login resets the counter.
- Access tokens are HS256 JWTs with a configurable TTL (default 12 hours) and are validated with an explicit algorithm allowlist. Tokens only identify the account (`sub` / `user_id` / `email`).
- **Authorization is never trusted from the token.** On every authenticated request the server loads the operator from the database, rejects missing or inactive accounts, and recomputes effective console access. Deactivating an operator locks them out immediately; removing a console tab takes effect on their next request.
- In production (`MOORCTL_APP_ENV=production`) a stable `MOORCTL_JWT_SECRET` (at least 16 characters) is mandatory. In development an ephemeral random secret is generated and a warning is logged.

## 2. Console tabs

| Tab key | Label | Capabilities |
| --- | --- | --- |
| `agent:/operations` | Agent Operations | Read and **mutate** the control plane, run agents, probe providers, retry/replay queues, read telemetry, traces, queues and audit. |
| `agent:/policies` | Policies & Permissions | Read the control plane, providers (no keys), queues, configuration and evaluate the permission simulator. |
| `agent:/runs` | Runs & Telemetry | Read telemetry, traces, memory facts/turns, providers (no keys), queues and configuration. |
| `agent:/audit` | Audit Log | Read audit entries, providers (no keys), queues and configuration. |

Super admins implicitly hold every tab. Non-super-admin accounts hold the normalized, validated subset stored on their record; unknown keys are rejected when operators are created or updated. An inactive account or an account with no tabs fails closed.

### Route matrix (summary)

| Route | Required console tab(s) |
| --- | --- |
| `GET /api/admin/agent/control-plane` | any tab |
| `POST /api/admin/agent/control-plane/authorize` | `agent:/operations` or `agent:/policies` |
| All control-plane mutations (`POST`/`PATCH` agents, skills, teams, workflows, blocks, publish) | `agent:/operations` |
| `GET /api/admin/agent/providers` | any tab |
| `POST|PATCH|DELETE /api/admin/agent/providers…`, `…/providers/discover`, `…/providers/local`, `…/providers/{id}/probe`, `…/providers/oauth/openrouter` | `agent:/operations` |
| `GET /api/admin/agent/channels` | any tab |
| `POST|PATCH|DELETE /api/admin/agent/channels…` | `agent:/operations` |
| `POST /api/webhooks/photon/{token}` | public: unguessable URL token + Standard Webhooks signature when a signing secret is saved |
| `GET /api/admin/agent/contacts` | any tab |
| `POST|PATCH|DELETE /api/admin/agent/contacts…` | `agent:/operations` |
| `GET /api/admin/agent/conversations…`, `GET /api/admin/agent/approvals` | `agent:/operations` or `agent:/runs` |
| `PATCH /api/admin/agent/conversations/{id}`, `POST …/conversations/{id}/messages`, `POST …/approvals/{id}/approve`, `POST …/approvals/{id}/reject` | `agent:/operations` |
| `GET /api/admin/agent/jobs`, `/events`, `/config` | any tab |
| `POST /api/admin/agent/jobs/{id}/retry`, `POST /api/admin/agent/events/{id}/replay` | `agent:/operations` |
| `POST /api/admin/agent/run` | `agent:/operations` |
| `GET /api/admin/agent/operations`, `/traces`, `/traces/{id}`, `/memories`, `/turns` | `agent:/operations` or `agent:/runs` |
| `GET /api/admin/agent/audit` | `agent:/operations` or `agent:/audit` |
| `/api/admin/operators*` | super admin only |

The console sidebar uses the same tab rules: an item is shown when the operator holds a tab accepted by the page's primary read endpoint. Mutating buttons (create/edit/run/probe/retry/replay) are disabled unless the operator holds Agent Operations, and the API enforces the same rule independently.

| `POST /api/auth/login`, `POST /api/auth/signup` | public (per-IP rate limited) |
| `POST /api/auth/switch-org`, `GET|POST /api/orgs` | any authenticated account |
| `PATCH /api/orgs/{id}` | super admin of that organization |

In addition to the route gate, every mutation handler re-checks `CanMutateControlPlane()` (defence in depth).

## 2a. Organizations and tenant isolation

- **Global accounts, per-org access.** `admin_users` stores email, password hash and display name. Console tabs, super-admin status and active state live in `org_members` per organization. A token is scoped to one organization (`org_id` claim); middleware re-loads the account and that membership on every request, so deactivating a membership or removing a member takes effect on the next request.
- **Fail-closed scoping.** Every tenant table has `org_id`. Store methods read the organization from the request context (`store.WithOrg`) and return `ErrNoOrg` when it is missing; listings filter by `org_id`, inserts stamp it, and mutations match `id` + `org_id` so another tenant's IDs behave as 404. Background events and jobs carry `org_id`; the worker restores that context before processing, and its cross-tenant queue claim is the only query that reads across organizations.
- **No cross-tenant leakage on creation.** Signup creates a fresh organization seeded only with the built-in skill catalog and canonical workflow (no demo data). Slugs are unique case-insensitively. Keys, provider names and workflow/agent/team/skill keys are unique per organization, not globally.
- **Membership management.** Only super admins of an organization can list, add, update or remove its members. New emails create a global account; adding an email that already has an account requires that account's current password, so an org admin cannot attach someone else's identity. The last active super admin of an organization cannot be deactivated, removed or deleted. Self-deactivation/self-deletion is rejected. Removing a member deletes the global account if it has no remaining memberships.
- **Sessions.** `POST /api/auth/login` accepts an optional `org_id`; without it the earliest active membership is selected. `POST /api/auth/switch-org` issues a new token only for organizations where the account has an active membership. Signup and login share the per-IP failure limiter.
- **Audit.** Organization lifecycle actions are audited in the organization: `org.create`, `org.update`; membership changes remain `operator.create`, `operator.update`, `operator.delete`.

## 3. AI permission grants and anti-escalation

Each AI permission declares whether it is `external` (can reach an external system), whether it is an execution permission (authorizes execution autonomy), and which console tabs may grant it:

| Permission | Risk | External | Execution | Console tabs required to grant |
| --- | --- | --- | --- | --- |
| `ai:memory.read` | low | | | none (any control-plane operator) |
| `ai:memory.write` | medium | | | none |
| `ai:research.web` | low | | | none |
| `ai:data.read` | low | | | none |
| `ai:data.write` | medium | | | none |
| `ai:analytics.read` | low | | | none |
| `ai:draft.create` | medium | | | none |
| `ai:message.send` | high | yes | yes | `agent:/operations` or `agent:/policies` |
| `ai:content.publish` | high | yes | yes | `agent:/operations` or `agent:/policies` |
| `ai:workflow.execute` | high | | yes | `agent:/operations` |
| `ai:config.manage` | critical | | | `agent:/operations` or `agent:/policies` |

Rules enforced on every agent create/update/status change:

- **Delegated operators cannot grant beyond their tabs.** A non-super-admin operator may only grant an AI permission if they hold at least one console tab listed in its `requires` (or the permission has no console requirement). Violations return 403 with the required tabs.
- **Execution autonomy requires an execution permission.** `execute_with_approval` and `execute_auto` require the agent to hold `ai:message.send`, `ai:content.publish` or `ai:workflow.execute`. Changing autonomy to an execution level additionally requires the operator to be able to grant one of the held execution permissions (`cpCheckAutonomyEscalation`).
- **Super-admin-only controls**: enabling `execute_auto`, waiving `require_human_approval` (on agents or teams), activating/modifying an active agent with `execute_auto` or waived approval, activating a team with waived approval, and all operator management. `execute_auto` is rejected unless `require_human_approval=false` is set as well.
- **Activation is validated again.** An agent needs at least one attached active skill and every attached skill must be satisfied by the agent's permissions. A skill attached to an active agent cannot be disabled or made stricter in a way that breaks the agent; the change is rejected with 409.
- **Content publishing always requires human approval.** `ai:content.publish` maps to the `content.publish` skill, which is marked `requires_approval`; the authorization engine keeps `approval_required=true` for it even for `execute_auto` agents.

## 4. Agent and team lifecycle

```
draft ──▶ active ──▶ paused ──▶ active
  │          │          │
  └──────────┴──────────┴──▶ archived   (terminal)
```

- New agents and teams start as `draft` with no permissions/skills or members, `suggest` autonomy, and `DefaultGuardrails()` (`require_human_approval=true`, no allowed channels, 10 actions/day).
- Only `draft → active`, `draft → archived`, `active → paused`, `active → archived`, `paused → active`, `paused → archived` are allowed. Anything else is rejected with 409.
- Archived agents and teams cannot be modified, added to a team, or used. Archived workflows cannot be modified or published.
- Paused, draft and archived targets fail closed in the simulator and in runtime runs.

## 5. Team ceilings and guardrail combination

- **Permission ceiling** — team effective permissions are `union(member permissions) ∩ ceiling`; each member's scoped permissions are `member permissions ∩ ceiling`. The ceiling never grants anything.
- **Guardrails** — `StricterGuardrails(agent, team)` combines by taking the stricter bound: human approval is required if either requires it, allowed channels are intersected (an empty agent list allows nothing), and the daily cap is the lower positive bound.
- **Team activation** requires at least one member; every member must be active; the ceiling must overlap the members' permissions; and every member must have at least one satisfied skill inside the ceiling.
- When an operator activates or edits an active team, the operator must be able to grant every permission in the team's scope (ceiling plus member permissions).

## 6. Runtime enforcement

- Every run reloads the control-plane snapshot and calls the pure authorization engine. Agent status, team status and membership are checked before any model call.
- An agent must have at least one effective skill to run.
- The model is only sent tool definitions whose required permissions are all in the effective (team-scoped) permission set. If a model asks for any other tool anyway, the call is refused, recorded as a failed span, and returned to the model as an error string.
- An empty tool set is valid: the agent answers without tools.
- **Provider resolution** happens on every run: an explicit `connection_id` from the request, otherwise the default provider connection (or the first/only one), otherwise the environment fallback (`MOORCTL_LLM_BASE_URL`, `MOORCTL_LLM_API_KEY`, `MOORCTL_LLM_MODEL`). The model is chosen from the run request override, then the agent's model override, then the connection's default model, then the environment default model. Unknown connection ids and invalid model ids are rejected with 400 before any network call.
- **Provider credentials** are resolved server-side only. API keys saved in a connection are decrypted in memory for the provider call; the environment key is read from the process environment. Neither is ever returned by the API or written to traces, audit entries or logs. The API only reports `has_api_key`, a masked hint (last four characters) and whether the active provider is usable.
- **Unusable configurations fail closed**: Anthropic connections require an API key, and OpenAI-compatible connections pointing at `api.openai.com` require one too; keyless local OpenAI-compatible servers (Ollama, vLLM, LM Studio…) are allowed. Runs without a usable provider return 503 with an explanatory message.
- **Run events** (`agent.run.completed`, `agent.run.failed`) record identifiers, status, stage, error text and numeric usage only — never prompt text, model output or credentials. Attempting to enqueue events/jobs with keys such as `token`, `secret`, `password`, `api_key`, `authorization` or `cookie` causes them to be stored with the value `[redacted]` (the runtime uses `usage.input` / `usage.output`).
- Conversation turns and facts are scoped by agent id; facts are further keyed by agent. The memory explorer and run endpoint require `agent:/operations` or `agent:/runs`.

### Built-in tool hardening

| Tool | Required permission | Notes |
| --- | --- | --- |
| `current_time` | none | IANA timezone lookup only. |
| `calculator` | none | Bounded recursive-descent arithmetic parser (≤ 200 chars); no `eval`. Rejects division by zero and non-finite results. |
| `recall_memory` | `ai:memory.read` | Lists up to 50 facts for the agent. |
| `search_memory` | `ai:memory.read` | Keyword search over the agent's facts; LIKE wildcards are escaped and the number of patterns is capped. |
| `store_memory` | `ai:memory.write` | Normalizes keys (lowercase, whitespace collapsed), key ≤ 80 chars, value ≤ 2,000 chars. |
| `search_web` | `ai:research.web` | Read-only DuckDuckGo Instant Answer query through the safe HTTP client. |
| `fetch_url` | `ai:research.web` | Public `http(s)` only; see below. |

`fetch_url` and `search_web` share an SSRF-safe HTTP client:

- only `http`/`https`; URLs with embedded credentials are rejected;
- `localhost`, `*.localhost`, `*.local`, `*.internal` and literal private IPs are rejected up front;
- at dial time the hostname is resolved and **every** resolved IP is checked against blocked ranges (`0.0.0.0/8`, `10/8`, `100.64/10`, `127/8`, `169.254/16`, `172.16/12`, `192.0.0/24`, `192.168/16`, `198.18/15`, `224/4`, `240/4`, `::/128`, `::1/128`, `fc00::/7`, `fe80::/10`, `ff00::/8`); the connection is made to the vetted IP directly, preventing DNS rebinding;
- environment proxies are ignored, redirects are capped at 3 and re-checked, and only common text content types up to 400 KiB are read;
- HTML is reduced to text (scripts, styles, SVG and templates removed) and truncated before returning to the model.

### Model provider connection security

Provider connections (`agent_provider_connections`) let operators configure any OpenAI-compatible endpoint (OpenAI, OpenRouter, Groq, Together, Mistral, DeepSeek, xAI, Google Gemini's OpenAI-compatible layer, vLLM, Ollama, LM Studio, …) or a native Anthropic endpoint from the console.

- **Encryption at rest.** API keys are sealed with AES-256-GCM before storage (`api_key_ciphertext`); only a masked suffix is stored in clear text (`api_key_hint`, e.g. `…9876`). Key material comes from `MOORCTL_SECRET_KEY`; when unset, the server falls back to an explicitly configured `MOORCTL_JWT_SECRET`, and in ephemeral development mode to a random key persisted in `agent_meta`. Production deployments should set a dedicated `MOORCTL_SECRET_KEY`.
- **Write-only secrets.** Create/update payloads accept `api_key`; it is never accepted back. Responses, list endpoints, audit snapshots and traces expose only `has_api_key` and `api_key_hint`. Omitting `api_key` on update keeps the stored key; `clear_api_key: true` removes it. Sending both is rejected.
- **Permissions.** Listing connections (without secrets) is available to any console tab. Creating, editing, deleting and model discovery require `agent:/operations`. Audit actions `provider.create`, `provider.update` and `provider.delete` record metadata snapshots without keys.
- **Input validation.** Names are 1–80 characters and unique case-insensitively; kinds are `openai-compatible` or `anthropic`; base URLs must be `http(s)` URLs without embedded credentials, query strings or fragments (max 500 characters); model ids match `^[A-Za-z0-9][A-Za-z0-9._:/-]{0,119}$` with at most 100 per connection; `default_model` is validated and kept inside the models list; API keys must be single-line and ≤ 500 characters.
- **Default management.** The first connection becomes the default automatically. Setting another connection as default clears the previous flag in the same transaction. Deleting the default promotes the oldest remaining connection, so exactly one default exists while connections remain.
- **Model discovery** (`POST /api/admin/agent/providers/discover`) performs a short-timeout server-side `GET` against the provider's models endpoint. A stored key is reused for a saved `provider_id` only when the request's `kind` and `base_url` match that connection; overriding the endpoint requires an explicit key, so a saved secret is never forwarded to a different host. Discovery requires Agent Operations and returns the discovered ids without persisting them.
- **Trust boundary.** Base URLs are operator-chosen, so the server will connect to whatever host the operator enters (including internal hosts). Treat the Agent Operations tab as privileged configuration access. Anthropic requests use the `x-api-key` and `anthropic-version` headers; OpenAI-compatible requests use `Authorization: Bearer` only when a key is present.
- **OpenRouter OAuth PKCE.** The browser generates a random `code_verifier` and S256 `code_challenge` with Web Crypto (the verifier stays in `sessionStorage` for the round trip and is removed on return), redirects to OpenRouter with `callback_url=<console origin>/oauth/openrouter`, and the callback page posts `code` + `code_verifier` to `POST /api/admin/agent/providers/oauth/openrouter`. The server exchanges them at the configured token endpoint (`MOORCTL_OPENROUTER_AUTH_URL`, default `https://openrouter.ai/api/v1/auth/keys`), validates the returned key, discovers the model list (best effort), encrypts the key with AES-256-GCM and creates the connection (audited as `provider.create`). The key is never returned to the browser, written to audit/events, or logged. OAuth state is checked against the value stored at sign-in start. Both OpenRouter endpoints (`MOORCTL_OPENROUTER_AUTH_URL`, `MOORCTL_OPENROUTER_API_BASE_URL`) are server-side configuration; treat them as privileged like any other provider URL.
- **Local provider detection.** `GET /api/admin/agent/providers/local` only dials the fixed loopback targets `127.0.0.1:11434`, `:1234`, `:8000` and `:8081` (no user-supplied hosts), with ~1 second timeouts, and returns the model list reported by whichever servers answered. It requires Agent Operations because the result is used to create connections.
- **Auto-discovery on create.** `auto_discover: true` (used by the console when no models were picked) makes the create handler call the submitted provider's models endpoint once with an 8-second timeout before storing the connection. It uses the same operator-supplied URL and key as model discovery and fails softly (the connection is still created, without models) on any error.
- **Health probes.** `provider.probe` jobs are run by the embedded worker against the saved connection: the stored key is decrypted in memory, sent only to the saved base URL, and the response is reduced to a health status and a bounded error string. The probe never returns model data or key material to the API response. `POST …/providers/{id}/probe` only enqueues the job (audited as `provider.probe`) and requires Agent Operations.
- **Durable queues.** `agent_jobs` and `agent_events` hold metadata and redacted payloads only; job results carry counts/timeouts or a bounded error. `POST …/jobs/{id}/retry` and `POST …/events/{id}/replay` require Agent Operations, are limited to failed/dead jobs or processed/failed/dead events, and are audited as `job.retry` / `event.replay`. `GET /api/admin/agent/config` accepts any tab but exposes only non-secret settings (presence flags for keys, never values).

### Messaging channel connection security

Channel connections (`agent_channel_connections`, currently provider `photon`) hold the credentials for sending and receiving SMS / iMessage and other Photon channels.

- **Encryption at rest and write-only secrets.** The Photon project API key and optional webhook signing secret are sealed with AES-256-GCM (same key material as provider connections); responses only expose `has_api_key` / `api_key_hint` and `has_webhook_secret` / `webhook_secret_hint`. Audit snapshots are built from the non-secret view. Secrets are decrypted only to verify inbound webhooks (signing secret); API keys are only decrypted for sending in future message jobs.
- **Webhook endpoint.** Each channel gets a 256-bit random `webhook_token` embedded in `POST /api/webhooks/photon/{token}`. The token is never listed in API responses except through the channel's own `webhook_url`. When a signing secret is saved, every request must carry valid Standard Webhooks headers (`webhook-id`, `webhook-timestamp`, `webhook-signature`): HMAC-SHA256 over `id.timestamp.body`, constant-time comparison, `v1` scheme, ±5 minute timestamp window, `whsec_` base64 secret accepted. Requests with missing/invalid signatures are rejected with 401. Without a saved signing secret the unguessable URL token is the only authentication (the dialog warns about this).
- **Scoping.** Webhook bodies are size-limited (256 KiB) and must be valid JSON. The handler looks the channel up by token, then performs all writes in that channel's organization context. Disabled channels acknowledge webhooks with 200 but record nothing. Inbound events store only normalized fields (event/message id, platform, from/to handles, space id, sender kind, a truncated text preview) through the secret-key redactor — never credentials.
- **Trust boundary.** Photon project IDs, API keys and webhook secrets are operator-supplied; treat Agent Operations as privileged configuration access. The webhook URL must be reachable from Photon: set `MOORCTL_PUBLIC_API_URL` when running behind a reverse proxy or in containers.

### Messaging execution and guardrails

- **Consent is enforced in the service.** Only contacts with `consent_status = subscribed` and `is_active = true` can be messaged, by agents or by manual replies. Stop keywords (`STOP`, `STOPALL`, `UNSUBSCRIBE`, `CANCEL`, `END`, `QUIT`) in an inbound webhook set the contact to `unsubscribed`; `START`, `UNSTOP`, `YES` restore `subscribed`. Agents cannot change consent.
- **Guardrails are enforced server-side.** `send_message` requires `ai:message.send`; the runtime only offers the tool to agents holding that permission. The messaging service then checks the run's combined guardrails: the platform must map to an allowed channel (`sms` for SMS + iMessage, `chat` for WhatsApp/Telegram, `email` for email; an empty allowlist allows nothing) and the agent's outbound message count in the last 24 hours must be below `max_actions_per_day`.
- **Human approval by default.** Unless the agent's autonomy is `execute_auto` *and* its guardrails do not require human approval, the draft is parked as `awaiting_approval` and only a human approving it can queue the `message.send` job. Approval decisions require `agent:/operations`, are audited (`approval.approve`, `approval.reject`), and can only be applied while the approval is `pending` (second decision → 409). The approver may edit the message body; the edited text replaces the draft.
- **Inbound events.** Inbound Photon messages (human/user senders only; agent/bot senders are ignored to prevent loops) are recorded as inbound messages plus a `channel.message.received` event with a truncated text preview. Bodies are stored up to database limits; never credentials.
- **Worker delivery.** `message.send` jobs are claimed with `FOR UPDATE SKIP LOCKED` and processed in the message's organization context. The Photon API key is decrypted only in memory for the request; the `Idempotency-Key` header is the message id so retries cannot duplicate sends at Photon. Failures are recorded on the message (bounded error text) and on the job. Outbound messages without a Photon conversation space fail closed (the contact must message first).
- **Manual inbox replies** are human actions and bypass the agent approval gate, but still require Agent Operations, a subscribed contact and an enabled channel; they are audited as `message.send` on the conversation.
- **Tenant isolation.** Contacts, conversations, messages, approvals and their endpoints are organization-scoped; other organizations' ids behave as 404. Assets locked behind the unguessable webhook token resolve to that channel's organization only.

### Playbooks

- **No bypass of messaging guardrails.** Playbook `send_message` steps and agent steps both go through the same `messaging` service and `send_message` tool as the rest of the console: subscribed active contacts only, allowed channels, daily caps and the approval gate. `send_message` steps default to `approval_required: true`; setting it to `false` only skips the playbook's own gate and still enforces consent, channel allowlist, delivery availability and any limits in the service. Template agents are created with `require_human_approval: true`, autonomy `execute_with_approval`, allowed channels `["sms"]` and a 20 actions/day cap.
- **Trigger suppression.** Inbound triggers only fire for subscribed contacts in open conversations with automation not paused; `STOP` messages unsubscribe the contact before the playbook check, so opt-outs cannot trigger auto-replies. Pausing a playbook stops automatic triggers immediately (manual runs remain available to operators). Outbound sends require an existing Photon conversation space, so a newly added contact with no conversation fails closed.
- **Origin and validation.** Mutations and manual runs require `agent:/operations` and are audited (`playbook.*`). Steps are validated server-side (allowlisted types, bounded ids, prompts and bodies, 1–20 steps, waits 1 s–30 days, agent ids must belong to the organization); runs snapshot steps so later edits do not change in-flight executions. `{{contact.*}}` / `{{trigger.*}}` interpolation is literal text substitution — it never evaluates code — and rendered bodies are visible to approvers before sending.
- **Tenant isolation.** Playbooks, runs and template installs are organization-scoped; the worker claims due runs across organizations and restores each run's organization context before advancing it. Template installs create agents only in the caller's organization. Another organization's playbook, contact or run ids behave as 404.

## 7. Data protection and input handling

- **Secrets in the database.** The only stored third-party secret is a provider API key, which is always encrypted with AES-256-GCM as described above. Operator passwords are bcrypt-hashed and excluded from JSON serialization. No OAuth tokens, cloud credentials or message-provider secrets are stored by moorCtlr.
- **Redaction.** Trace inputs/outputs and audit snapshots pass through a redactor that masks keys containing `password`, `secret`, `token`, `authorization`, `api_key`, `apikey`, `cookie`, `private_key` or `credential`, truncates long strings at 4,000 characters and truncates JSON payloads at 32 KiB. Provider audit snapshots are constructed explicitly and never include the key or ciphertext.
- **Strict request decoding.** Control-plane, run and operator payloads use `DisallowUnknownFields`, `http.MaxBytesReader` limits (4 KiB–128 KiB) and explicit length validation on every string field. UUIDs in paths and filters are parsed and validated.
- **SQL injection.** All queries use PostgreSQL placeholders. The only dynamic identifiers (`table`, `column` in key-uniqueness checks) are compile-time constants supplied by callers.
- **CORS.** Only origins listed in `MOORCTL_ALLOWED_ORIGINS` receive CORS headers; credentials are not used (tokens are sent as `Authorization` headers).
- **Response headers.** API responses are JSON with `X-Content-Type-Options: nosniff` and `Cache-Control: no-store`.
- **Errors.** Unexpected errors are logged server-side and returned as generic messages; client errors carry only safe validation text.

### Connected tools (custom HTTP tools and MCP servers)

- **Privileged configuration.** The Tool Registry's connected tools (custom HTTP tools and remote MCP servers) are configured only by operators holding `agent:/operations` (`requireMutate` on every create/update/delete/test/refresh route, including discovery and test calls). Any console tab with control-plane read access receives the non-secret `connected_tools` view for the organization. Mutation responses and audit snapshots use explicit views that never contain header values.
- **Write-only encrypted headers.** Outbound headers (bearer tokens, API keys) are canonicalized and validated (≤ 20 headers, ≤ 2000 characters per value, ≤ 8000 total, no CR/LF or control characters, managed hop-by-hop headers such as `Host`, `Content-Length`, `Transfer-Encoding`, `Connection`, `Upgrade`, `Proxy-Authorization`, `Te`, `Trailer`, `Accept-Encoding` rejected). Values are sealed with AES-256-GCM using the same `MOORCTL_SECRET_KEY` as provider connections. Stored ciphertext is never returned; views expose only `header_names` and `has_headers`. Headers are decrypted in memory immediately before an outbound call. Omitting `headers` on update keeps the saved values; `{}` clears them.
- **Explicit permission gate.** Every connected tool must declare at least one AI permission from the catalog (the Tool Registry defaults to the new **Call connected tools** `ai:tool.invoke`, which is marked external and execution-capable). The runtime loads connected tools only under the run's organization context and offers a tool to the model only when every required permission is in the agent's effective (team-scoped) permissions — the same `toolAllowed` predicate as built-in tools. Calls arriving for any other tool are refused and recorded as failed spans. Creating a skill that references a connected tool still requires the skill's own required permissions and operator grant authority to be satisfied; listing a tool in `tool_names` never grants access.
- **Network trust boundary (deliberate SSRF surface).** Unlike `fetch_url`, connected tool URLs may target loopback and private network services because local MCP servers and internal HTTP APIs are the intended use case (same policy as model-provider base URLs). Treat Agent Operations — and the ability to run agents with `ai:tool.invoke` — as privileged. Outbound requests: require `http`/`https` with no embedded credentials; never follow redirects (`3xx` returns an error so stored headers are not forwarded cross-host); ignore environment proxies only for the built-in web tools (connected tools use Go's default proxy handling); use bounded timeouts (1–30 s custom tools, 12 s MCP discovery, 15 s MCP calls); cap reads (256 KiB custom HTTP, 4 MiB per MCP response, 8000-character tool output); and never forward stored headers on MCP protocol-managed headers (`Content-Type`, `Accept`, `Mcp-Session-Id`, `Mcp-Protocol-Version` are overwritten by the client). Test calls (`POST …/tools/{id}/test`) perform a real request with the stored headers and are audited `tool.test`.
- **Validation and naming.** Custom tool names are lowercase snake_case (2–48 chars), must not match built-in tools and must not start with the reserved `mcp_` prefix; they are unique per organization and immutable after creation. MCP tools are exposed as `mcp_<slug>_<sanitized name>` (≤ 60 chars, collision-suffixed) with a unique, immutable server slug. Parameter schemas must be JSON Schema objects (≤ 16 KiB). Discovery is bounded (10 pages, 100 tools, descriptions ≤ 500 chars). Tool headers and tool configuration are tenant-scoped: cross-organization ids return 404, and names/slugs are unique per organization rather than globally.
- **Runtime errors fail closed.** Unknown tools, disabled tools, revoked permissions, missing or expired MCP sessions, undecryptable headers, redirects, non-2xx responses, timeouts and JSON-RPC tool errors are returned to the model as `Error: …` strings and recorded on failed spans; they never crash the run. A failed MCP refresh stores `status: "error"` with `last_error` but keeps cached tools; disabling the server or a tool removes it from subsequent runs immediately. Deleting a tool/server removes it from subsequent runs.
- **No per-call approval queue for connected tools.** The human approval queue applies to outbound messaging (agents, playbooks and manual replies). Connected tools execute when an authorized agent calls them during an approved run; guardrails are the required AI permissions, agent autonomy (execution autonomy requires an execution permission), team ceilings/guardrails, and keeping high-risk tools out of autonomous agents. Only remote MCP over Streamable HTTP with static header auth is supported (no stdio process spawning, no MCP OAuth flow).

### Workflow signals configuration

- **Workflow signals config.** `signals_config` on each workflow is validated against the server-side catalog (10 known keys, daily quota 1–2000, tracked sources trimmed/deduplicated, max 20 per signal, each ≤ 80 chars); labels, categories and descriptions cannot be spoofed by the client. Saving requires Agent Operations, is tenant-scoped (other organizations' workflow ids return 404) and is audited `control.workflow.signals.update` with before/after snapshots. Signal telemetry is read-only for Agent Operations or Policies tabs and counts only the caller's organization. Signals config is stored intent for the workflow; planned signals are not executed by any runtime yet and enabling them only records a planned rule (the console marks them “Not instrumented”).

## 8. Audit trail

Every control-plane mutation writes an `agent_admin_audit` row with the actor (user id + email), action, target type/id, before/after snapshots and reason:

- `control.agent.create`, `control.agent.update`, `control.agent.status`
- `control.skill.create`, `control.skill.update`
- `control.team.create`, `control.team.update`, `control.team.status`
- `control.workflow.create`, `control.workflow.update`, `control.workflow.block.add`, `control.workflow.publish`, `control.workflow.signals.update`
- `provider.create`, `provider.update`, `provider.delete`
- `operator.create`, `operator.update`, `operator.delete`

- `job.retry`, `event.replay`, `provider.probe`
- `channel.create`, `channel.update`, `channel.delete`
- `contact.create`, `contact.update`, `contact.delete`
- `conversation.update`, `message.send` (manual inbox reply)
- `approval.approve`, `approval.reject`
- `playbook.install`, `playbook.create`, `playbook.update`, `playbook.delete`, `playbook.run`
- `tool.create`, `tool.update`, `tool.delete`, `tool.test`
- `tool.mcp.connect`, `tool.mcp.update`, `tool.mcp.refresh`, `tool.mcp.delete`

Read-only decisions (the simulator) and agent runs are intentionally not audit rows; runs are recorded as traces and run events. Audit writes happen after the transaction commits. Listing jobs/events/configuration requires any tab and is not audited; retrying jobs, replaying events and queueing probes require Agent Operations and are audited.

## 9. Operator account rails

- Operator management is super admin only and scoped to the current organization.
- You cannot delete or deactivate your own account.
- The last active super admin cannot be deactivated or deleted.
- Emails are unique case-insensitively and validated; passwords must be 8–200 characters; console tab keys are validated against the catalog.
- Deleting an operator removes the account immediately; existing tokens can no longer authenticate because the account lookup fails.

## 10. Deployment checklist

- Set `MOORCTL_APP_ENV=production`, a strong `MOORCTL_JWT_SECRET` and a dedicated `MOORCTL_SECRET_KEY` (both via `openssl rand -hex 32`). Changing `MOORCTL_SECRET_KEY` later requires re-entering saved provider API keys.
- Replace the bootstrap admin password; create individual operator accounts rather than sharing the super admin.
- Restrict `MOORCTL_ALLOWED_ORIGINS` to your console origin.
- Serve the API and console over HTTPS (terminate TLS at a reverse proxy). Because JWTs are sent as `Authorization` headers, keep the proxy from logging headers.
- Set `MOORCTL_SEED_DEMO=false` unless you want the demo workspace.
- Set `MOORCTL_PUBLIC_API_URL` to the externally reachable API base (for example `https://api.example.com/api`) so generated channel webhook URLs point at your public host behind a proxy.
- Keep the embedded worker enabled (`MOORCTL_WORKER_ENABLED=true`) so provider probes and run-failure follow-ups are processed; it is safe with several API replicas (row-locked claims). Lower `MOORCTL_PROVIDER_PROBE_INTERVAL_SECONDS` if you want tighter health detection than the 15-minute default.
- Use a dedicated PostgreSQL role that owns only the moorCtlr database.
- If you add connectors or executors that perform external actions, keep human approval and channel guardrails enforced in that executor — the control plane decision is necessary but not sufficient.

## 11. Explicit non-goals and limitations

- moorCtlr executes outbound messages (SMS/iMessage through Photon `send_message`) with consent, channel allowlists, daily caps and human approval enforced server-side, and runs playbooks that combine agent replies, approval-gated sends and delays. It does not publish content or run arbitrary external workflows — `content.publish` and `workflow.execute` remain governance definitions for your own executor with its own approval gate. Delivery receipts from Photon (`delivered`/`failed` callbacks), quiet hours and SMS-level opt-out compliance beyond STOP/START keywords are not implemented yet; outbound messages require an existing Photon conversation space. Operators are responsible for consent records and local messaging regulations. Connected HTTP/MCP tools have no per-call approval queue — they rely on AI permission grants, agent autonomy and team guardrails. Only remote MCP servers over Streamable HTTP with static header authentication are supported.
- The built-in runtime shares one process's network identity across organizations: tenant isolation is enforced in the store, API and worker contexts, not by sandboxing each agent. It is not a sandbox for untrusted code.
- Traces store prompts, tool arguments, tool results and responses so operators can debug runs. Treat the database as sensitive; redaction covers common secret key names but cannot detect secrets pasted into prompt text.
- Provider connection base URLs can point at any host reachable from the server. This is intentional (self-hosted vLLM/Ollama, internal gateways) and is why mutations and model discovery require the Agent Operations tab.
- The login limiter is per-process and in-memory.
- Browser tokens are kept in `localStorage`; protect the console origin against XSS with a strict CSP at your proxy and keep dependencies patched.
