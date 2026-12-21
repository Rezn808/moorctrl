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
│       ├── agent/          OpenAI-compatible tool-calling runtime
│       │   └── tools/      permissioned built-in tools + SSRF-safe web access
│       ├── store/          PostgreSQL persistence, migrations, traces, telemetry
│       └── api/            HTTP handlers, middleware, authorization checks
├── admin/                  Next.js 15 console (React 19, TypeScript)
├── docker-compose.yml      PostgreSQL + server + admin
└── docs/
```

Data flows in one direction: the admin console talks JSON over HTTP to the Go server; the server owns all authorization, persistence and model-provider calls. There is no gRPC surface, no message broker and no external secret store requirement.

## Server components

- **`internal/controlplane`** is pure and deterministic. It owns the static catalogs (11 stages, AI permissions, autonomy levels, orchestration modes, block types, guardrails, channels, action types, built-in skills) and the evaluation rules (`EvaluateAgent`, `EvaluateTeam`, `Authorize`). Because it has no database or HTTP dependency it is heavily unit tested and shared by the simulator, the handlers and the runtime.
- **`internal/access`** models human access as four console tabs: `agent:/operations`, `agent:/policies`, `agent:/runs`, `agent:/audit`. Super admins implicitly hold all tabs. It also decides whether an operator may grant a given AI permission.
- **`internal/store`** owns the PostgreSQL schema (embedded SQL migrations applied on start), control-plane read/write queries, operator accounts, the audit log, traces/spans/model calls and memory (conversation turns + durable facts).
- **`internal/agent`** is the compact runtime: an OpenAI-compatible `/chat/completions` client, a system-prompt builder, a bounded tool-calling loop, cost estimation and trace instrumentation. `internal/agent/tools` is the tool registry; each tool declares the AI permissions it requires.
- **`internal/api`** exposes the JSON API. Middleware order (outermost first): panic recovery → CORS → request logging → router. Protected routes additionally run `middlewareAuth`, which validates the JWT and loads the operator's *current* effective access from the database on every request.

## Data model

| Table | Purpose |
| --- | --- |
| `admin_users` | Operator accounts: email, bcrypt hash, active flag, super-admin flag, console tab list. |
| `agent_skills` | Built-in and custom skills: stage, risk, required AI permissions, referenced runtime tools, approval flags, status. |
| `agent_definitions` | Agents: key, name, role, instructions, optional model override, status, autonomy, AI permissions, skills, guardrails. |
| `agent_teams`, `agent_team_members` | Teams: orchestration mode, status, permission ceiling, guardrails and ordered members with role/stage/handoff rule. |
| `agent_workflows`, `agent_workflow_versions` | Workflows with JSON blocks and an immutable version snapshot per save. |
| `agent_admin_audit` | Append-only audit trail: actor, action, target, before/after snapshots, reason. |
| `agent_trace_runs` | One row per execution (currently `agent.run`): status, model, tokens, cost estimate, input/output, error. |
| `agent_trace_spans` | Spans within a trace: stage, name, tool, tokens, cost, duration, input/output, error. |
| `agent_model_calls` | One row per provider call with provider/model, token usage, cost estimate, duration, status. |
| `agent_turns` | Conversation turns scoped to an agent and session id. |
| `agent_memories` | Durable facts scoped to an agent, unique by normalized key. |
| `agent_meta` | Internal bookkeeping (for example whether the demo workspace was seeded). |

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
4. **Context assembly** — the system prompt combines the agent's role/description/instructions, effective skills, autonomy + combined guardrails, available tools, and relevant durable facts. The last 12 conversation turns for the agent + session are replayed as chat history. Facts matching the prompt's keywords are injected.
5. **Trace start** — a durable root trace (`kind=agent.run`) is opened and the user turn is stored.
6. **Tool-calling loop** (bounded by `MOORCTL_MAX_AGENT_ITERATIONS`):
   - Each provider call creates a `model_call` span and a model-call row with token usage and estimated cost.
   - If the model returns tool calls, the assistant message is appended and each call runs under its own span (stage `tool`, `retrieval` or `learning`). A tool that was not offered is refused even if the model asks for it. Tool panics are recovered; errors are returned to the model as `Error: …` text.
   - When the model returns a final message without tool calls, the loop ends.
7. **Completion** — the assistant turn is stored, the trace is finished with totals and output, and the result is returned with the trace id, response, tool calls, tokens, cost estimate and duration.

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

The built-in runtime only executes safe, read-only or memory tools. Skills with external side effects (`message.send`, `content.publish`, `workflow.execute`) are governance definitions: moorCtlr stores, evaluates and simulates them, but it does not send messages or publish content itself. Connect your own executor and emit spans with the reserved stage names to show those steps in the workflow view.

## Workflow publish checks

`BuildWorkflowIssues` produces blocking errors and warnings:

- empty workflows, missing or duplicate block ids, unknown block types or stages;
- agent blocks referencing a missing or inactive agent, or an agent without a satisfied skill for the block's stage;
- team blocks referencing a missing or inactive team, or a team with no active member covering the stage;
- warnings for `execute_auto` agents and for execute-stage agent/team blocks without an approval gate.

Publishing fails with HTTP 409 and the list of blocking issues. Editing a published workflow (save or add block) creates a new draft version while keeping `published_version` intact.

## Memory

- **Conversation turns** (`agent_turns`) are stored per agent + session and replayed into the prompt. The run console defaults to the `console` session.
- **Durable facts** (`agent_memories`) are written by the `store_memory` tool (requires `ai:memory.write`) and are available through `recall_memory` / `search_memory` (requires `ai:memory.read`). Facts are upserted by normalized key and are also injected into the prompt when they match the prompt's keywords.
- Memory is deliberately database-only: no vector database or embedding provider is required.

## Admin console

The Next.js app is a single console page (`/`) with seven tabs driven by the operator's console tabs:

- **Runs & telemetry** — run console, trace health, workflow stage view for a selected trace, topology, model/tool telemetry, trace archive, sessions/turns, memory explorer and the runtime tool list.
- **AI agents**, **Skills**, **AI teams**, **Workflows & blocks** — the control plane editors with live evaluation and publish checks.
- **Security & AI permissions** — operator authority, permission simulator, AI permission catalog, security rules and (for super admins) operator management.
- **Audit log** — filterable audit trail with before/after snapshots.

The console is a pure client of the JSON API; it never receives database credentials or model-provider keys.
