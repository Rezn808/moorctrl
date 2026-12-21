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
| `agent:/operations` | Agent Operations | Read and **mutate** the control plane, run agents, read telemetry, traces and audit. |
| `agent:/policies` | Policies & Permissions | Read the control plane and evaluate the permission simulator. |
| `agent:/runs` | Runs & Telemetry | Read telemetry, traces and memory facts. |
| `agent:/audit` | Audit Log | Read audit entries. |

Super admins implicitly hold every tab. Non-super-admin accounts hold the normalized, validated subset stored on their record; unknown keys are rejected when operators are created or updated. An inactive account or an account with no tabs fails closed.

### Route matrix (summary)

| Route | Required console tab(s) |
| --- | --- |
| `GET /api/admin/agent/control-plane` | any tab |
| `POST /api/admin/agent/control-plane/authorize` | `agent:/operations` or `agent:/policies` |
| All control-plane mutations (`POST`/`PATCH` agents, skills, teams, workflows, blocks, publish) | `agent:/operations` |
| `POST /api/admin/agent/run` | `agent:/operations` |
| `GET /api/admin/agent/operations`, `/traces`, `/traces/{id}`, `/memories` | `agent:/operations` or `agent:/runs` |
| `GET /api/admin/agent/audit` | `agent:/operations` or `agent:/audit` |
| `/api/admin/operators*` | super admin only |

In addition to the route gate, every mutation handler re-checks `CanMutateControlPlane()` (defence in depth).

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
- Provider credentials are read from environment variables only (`MOORCTL_LLM_API_KEY`, `MOORCTL_LLM_BASE_URL`). They are never stored in the database, returned by the API, or written to traces. The API only reports whether a provider is configured.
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

## 7. Data protection and input handling

- **No secrets in the database.** The schema has no columns for API keys or OAuth tokens. Operator password hashes are excluded from JSON serialization.
- **Redaction.** Trace inputs/outputs and audit snapshots pass through a redactor that masks keys containing `password`, `secret`, `token`, `authorization`, `api_key`, `apikey`, `cookie`, `private_key` or `credential`, truncates long strings at 4,000 characters and truncates JSON payloads at 32 KiB.
- **Strict request decoding.** Control-plane, run and operator payloads use `DisallowUnknownFields`, `http.MaxBytesReader` limits (4 KiB–128 KiB) and explicit length validation on every string field. UUIDs in paths and filters are parsed and validated.
- **SQL injection.** All queries use PostgreSQL placeholders. The only dynamic identifiers (`table`, `column` in key-uniqueness checks) are compile-time constants supplied by callers.
- **CORS.** Only origins listed in `MOORCTL_ALLOWED_ORIGINS` receive CORS headers; credentials are not used (tokens are sent as `Authorization` headers).
- **Response headers.** API responses are JSON with `X-Content-Type-Options: nosniff` and `Cache-Control: no-store`.
- **Errors.** Unexpected errors are logged server-side and returned as generic messages; client errors carry only safe validation text.

## 8. Audit trail

Every control-plane mutation writes an `agent_admin_audit` row with the actor (user id + email), action, target type/id, before/after snapshots and reason:

- `control.agent.create`, `control.agent.update`, `control.agent.status`
- `control.skill.create`, `control.skill.update`
- `control.team.create`, `control.team.update`, `control.team.status`
- `control.workflow.create`, `control.workflow.update`, `control.workflow.block.add`, `control.workflow.publish`
- `operator.create`, `operator.update`, `operator.delete`

Read-only decisions (the simulator) and agent runs are intentionally not audit rows; runs are recorded as traces. Audit writes happen after the transaction commits.

## 9. Operator account rails

- Operator management is super admin only.
- You cannot delete or deactivate your own account.
- The last active super admin cannot be deactivated or deleted.
- Emails are unique case-insensitively and validated; passwords must be 8–200 characters; console tab keys are validated against the catalog.
- Deleting an operator removes the account immediately; existing tokens can no longer authenticate because the account lookup fails.

## 10. Deployment checklist

- Set `MOORCTL_APP_ENV=production` and a strong `MOORCTL_JWT_SECRET`.
- Replace the bootstrap admin password; create individual operator accounts rather than sharing the super admin.
- Restrict `MOORCTL_ALLOWED_ORIGINS` to your console origin.
- Serve the API and console over HTTPS (terminate TLS at a reverse proxy). Because JWTs are sent as `Authorization` headers, keep the proxy from logging headers.
- Set `MOORCTL_SEED_DEMO=false` unless you want the demo workspace.
- Use a dedicated PostgreSQL role that owns only the moorCtlr database.
- If you add connectors or executors that perform external actions, keep human approval and channel guardrails enforced in that executor — the control plane decision is necessary but not sufficient.

## 11. Explicit non-goals and limitations

- moorCtlr does not execute outbound actions (message send, content publish, workflow execution). Those skills and permissions exist so you can model, evaluate and simulate them; real execution requires your connector with its own approval gate.
- The built-in runtime is single-tenant by design: one deployment, one PostgreSQL database, agents share the process's network identity. It is not a sandbox for untrusted code.
- Traces store prompts, tool arguments, tool results and responses so operators can debug runs. Treat the database as sensitive; redaction covers common secret key names but cannot detect secrets pasted into prompt text.
- The login limiter is per-process and in-memory.
- Browser tokens are kept in `localStorage`; protect the console origin against XSS with a strict CSP at your proxy and keep dependencies patched.
