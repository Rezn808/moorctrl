# moorCtlr

**A lightweight, open-source control plane for AI agents.**

moorCtlr gives you one place to define AI agents, skills, AI teams and workflow blocks, grant least-privilege AI permissions, simulate and enforce authorization, run agents through a compact OpenAI-compatible runtime, and inspect traces, memory and an audit trail.

It is a single Go binary, a PostgreSQL database and a Next.js console. No message broker, no vector database, no proprietary services, no gRPC surface and no credentials in the box.

![moorCtlr runs & telemetry tab](docs/screenshots/overview.png)

## Why moorCtlr

- **A control plane, not another chatbot wrapper.** Agents, skills, teams, workflows, versions, permissions, guardrails and operator access live in one consistent model with an explainable decision engine.
- **Fail-closed security by construction.** New agents and teams start as drafts with no permissions. Two independent layers — human console tabs and AI capability grants — bound each other so a delegated operator can never grant more than they control.
- **A real, small runtime included.** Run active agents with any OpenAI-compatible provider. The runtime re-authorizes every run, hands the model only tools its effective permissions allow, keeps conversation turns and durable facts, and records traces, spans and model calls.
- **Lightweight operations.** One Go binary with embedded migrations, one PostgreSQL database, one static/standalone Next.js app. Docker Compose brings the whole stack up in one command.

## Features

- **Model providers** — connect any OpenAI-compatible endpoint (OpenAI, OpenRouter, Groq, Together, Mistral, DeepSeek, xAI, Google Gemini, vLLM, Ollama, LM Studio, …) or native Anthropic from the console. Presets, write-only API keys encrypted at rest, model discovery, default models, and per-run provider + model selection. Environment variables remain as a fallback.
- **AI agents** — key, role, instructions, optional model override, autonomy level, explicit AI permissions, attached skills, guardrails (human approval, outbound channel allowlist, daily action cap) and a status lifecycle (`draft → active ⇄ paused → archived`).
- **Skills registry** — 16 built-in, stage-scoped skills plus custom skills that reference registered runtime tools.
- **AI teams** — ordered members with roles, stages and handoff rules; orchestration modes (sequential, parallel, router, review); a permission ceiling that can only restrict members; shared guardrails combined by taking the stricter bound.
- **Workflows & blocks** — compose the canonical 11-stage pipeline with stage, agent, team and approval-gate blocks. Every save creates an immutable version; publishing is blocked until every block resolves to active, satisfied agents or teams.
- **Permission simulator** — ask whether an agent or team may use a permission, run a skill or cover a stage, with every check explained. Pure and side-effect free.
- **Operator access** — super admins and delegated operators with four console tabs (`Agent Operations`, `Policies & Permissions`, `Runs & Telemetry`, `Audit Log`), anti-escalation rules and super-admin-only controls.
- **Built-in runtime** — OpenAI-compatible tool calling, permission-filtered tools (`current_time`, `calculator`, `recall_memory`, `search_memory`, `store_memory`, `search_web`, `fetch_url`), SSRF-safe web access, conversation memory, durable facts, estimated cost and token usage.
- **Telemetry & traces** — trace health, 11-stage workflow view for any trace, stage topology, model usage, tool reliability, trace archive, sessions and turns, and a memory explorer.
- **Audit trail** — before/after snapshots for every control-plane and operator mutation, with secret-key redaction.

## Architecture

```
┌──────────────────────────┐        JSON over HTTP        ┌──────────────────────────────────────────────┐
│  admin/ (Next.js 15)     │ ───────────────────────────▶ │  server/ (Go)                                │
│  Runs & telemetry        │ ◀─────────────────────────── │  api/          auth, routing, handlers       │
│  Model providers         │                              │  access/       console tabs, anti-escalation │
│  AI agents · Skills      │                              │  controlplane/ catalog + decision engine     │
│  AI teams · Workflows    │                              │  agent/        runtime, provider transports  │
│  Security · Audit log    │                              │  secret/       AES-256-GCM key encryption    │
└──────────────────────────┘                              │  store/        migrations, traces, memory    │
                                                          └───────────┬───────────────────────┬──────────┘
                                                                      │                       │
                                                              ┌───────▼───────┐   ┌───────────▼────────────┐
                                                              │ PostgreSQL    │   │ Any model provider     │
                                                              │ (one database)│   │ OpenAI-compatible or   │
                                                              │               │   │ Anthropic (per run)    │
                                                              └───────────────┘   └────────────────────────┘
```

More detail: [docs/architecture.md](docs/architecture.md).

## Quick start (Docker Compose)

Requirements: Docker with Compose v2.

```bash
git clone <your-fork-url> moorCtlr && cd moorCtlr
cp .env.example .env
# Edit .env:
#   - change MOORCTL_ADMIN_PASSWORD and MOORCTL_ADMIN_EMAIL
#   - set MOORCTL_JWT_SECRET and MOORCTL_SECRET_KEY (each: openssl rand -hex 32)
#   - optionally set MOORCTL_LLM_API_KEY / MOORCTL_LLM_MODEL as an environment fallback;
#     you can also add any provider in the console under "Model providers"
docker compose up --build
```

Open **http://localhost:3000** and sign in with the admin credentials from `.env`. The Compose setup sets `MOORCTL_SEED_DEMO=true`, so on first boot you get a starter workspace: **Analyst**, **Writer**, the **Research pod** team and the published **Research brief** workflow.

- API: http://localhost:8080/api/health
- Console: http://localhost:3000
- Database: internal `postgres:17` service with a persistent volume (not published to the host)

> **Before exposing a deployment:** change the bootstrap password, set `MOORCTL_APP_ENV=production` and a strong `MOORCTL_JWT_SECRET`, and restrict `MOORCTL_ALLOWED_ORIGINS`. See the [deployment checklist](docs/security-model.md#10-deployment-checklist).

## Quick start (local development)

Requirements: Go 1.24+, Node.js 20+, PostgreSQL 13+ (17 recommended).

```bash
# 1. Create the database role and database (and a disposable test database)
psql postgres -c "CREATE ROLE moorctl LOGIN PASSWORD 'moorctl';"
psql postgres -c "CREATE DATABASE moorctl OWNER moorctl;"
psql postgres -c "CREATE DATABASE moorctl_test OWNER moorctl;"   # optional: integration tests

# 2. Run the API server (applies migrations automatically)
cp .env.example server/.env
# edit server/.env: set MOORCTL_SEED_DEMO=true and MOORCTL_SECRET_KEY (optional in dev)
cd server && go run .            # http://localhost:8080

# 3. In a second terminal, run the console
cd admin && npm install && npm run dev   # http://localhost:3000
```

Models are configured in the console under **Model providers** — pick a preset (OpenAI, Anthropic, Gemini, OpenRouter, Ollama, vLLM, …), add the base URL and API key (optional for keyless local servers), fetch models and save. You can also use the `MOORCTL_LLM_*` environment variables as a fallback when no connection exists.

## A 60-second tour

1. **Sign in.** The console opens on **Runs & telemetry**.
2. **Connect a model provider.** Open **Model providers → New connection**, choose a preset (for example vLLM, Ollama, OpenAI, Anthropic or OpenRouter), adjust the base URL, enter an API key (not needed for keyless local servers), click **Fetch models** or add model ids manually, pick a default model and save. The first connection becomes the default; API keys are encrypted at rest and never shown again.
3. **Run an agent.** Back on **Runs & telemetry**, pick an agent (for example **Analyst**), a provider connection and a model (choose a saved model or type any model id), then try:
   - `Remember that my preferred currency is EUR.` — the model calls `store_memory`, a trace is recorded and the fact appears under **Memory facts**.
   - `What is my preferred currency?` in the same session — the model calls `recall_memory` and answers `EUR`.
   The trace health, 11-stage workflow view, topology, model usage, tool reliability and recent turns all update from recorded telemetry.
4. **Create an agent.** Open **AI agents → New agent**, attach a skill (required permissions are added for you), optionally add it to a workflow as a new block, and create it as a draft. Activate it to run it.
5. **Compose a team.** Open **AI teams**, pick a permission ceiling and members. Only members with a satisfied skill inside the ceiling can be activated.
6. **Edit a workflow.** Open **Workflows & blocks**, reorder or add blocks, save a new version, and publish. Blocking issues explain exactly what prevents publishing.
7. **Simulate a decision.** Open **Security & AI permissions**, pick an agent or team plus a skill/permission/stage/channel, and evaluate. Every check is listed.
8. **Delegate safely.** As a super admin, create an operator under **Operators** with only the tabs they need, then sign in as them to see read-only behavior and bounded AI permission grants.
9. **Review the trail.** Every mutation — including provider connection changes, without keys — shows up under **Audit log** with before/after snapshots.

![moorCtlr model providers tab](docs/screenshots/providers.png)

![moorCtlr security & AI permissions tab](docs/screenshots/security.png)

![moorCtlr workflows composer](docs/screenshots/workflows.png)

## How authorization works

moorCtlr separates **who a person is** from **what an agent may do**:

| Layer | Unit | Example | Enforced by |
| --- | --- | --- | --- |
| Human access | Console tab | `agent:/operations`, `agent:/policies`, `agent:/runs`, `agent:/audit` | Route gates + fresh DB lookup on every request |
| Agent capability | AI permission | `ai:memory.read`, `ai:research.web`, `ai:message.send` | Catalog validation, decision engine, tool filtering |

Core rules (full list in [docs/security-model.md](docs/security-model.md)):

- **Explicit grants only.** An agent's effective permissions are exactly the catalog-valid permissions stored on it. A skill is satisfied only when it is attached, active and every required permission is granted.
- **Ceilings only restrict.** Team effective permissions are `union(member permissions) ∩ ceiling`; member skills are re-evaluated under the ceiling. Guardrails combine by taking the stricter bound (approval required if either requires it, channels intersected, lower cap).
- **Fail closed.** Draft, paused and archived agents or teams never pass authorization, and runtime runs require an active agent with at least one effective skill.
- **Anti-escalation.** A delegated operator cannot grant an AI permission that requires console tabs they do not hold. `execute_auto`, waiving `require_human_approval` and operator management are super-admin only. `content.publish` always requires human approval.
- **Runtime is re-authorized.** Every run reloads the control plane and re-evaluates authorization. The model only receives tool definitions the agent's effective permissions allow; refused tool calls are recorded as failed spans.
- **Provider credentials are write-only and encrypted.** API keys added in Model providers are sealed with AES-256-GCM (keyed by `MOORCTL_SECRET_KEY`), never returned by the API, and never written to audit entries or traces. Only a masked suffix such as `…9876` is shown. Trace and audit payloads also redact sensitive key names.

### Model providers

moorCtlr can run agents against **any OpenAI-compatible endpoint** (OpenAI, OpenRouter, Groq, Together, Mistral, DeepSeek, xAI, Google Gemini's OpenAI-compatible API, vLLM, Ollama, LM Studio, llama.cpp, LiteLLM, …) or a **native Anthropic** endpoint.

- Configure connections in **Model providers**: pick a preset, adjust the base URL, add an API key (optional for keyless local servers), click **Fetch models** or add model ids manually, choose a default model and optionally mark the connection as default.
- **Choose per run.** The run console has a provider selector and a model input — pick a saved model from the connection or type any model id the provider supports. Resolution order: run request override → agent model override → connection default model → environment default model.
- **Environment fallback.** `MOORCTL_LLM_BASE_URL`, `MOORCTL_LLM_API_KEY` and `MOORCTL_LLM_MODEL` still work and are used only when no connection is stored. Keyless local servers work out of the box.
- **Discover models.** Fetching models calls the provider's models endpoint with the form values or the saved key; gateways without a model list endpoint can still be used by typing model ids manually.
- **Secrets stay server-side.** See [SECURITY.md](SECURITY.md) and [docs/security-model.md](docs/security-model.md) for encryption, validation and permissions.

### Built-in runtime tools

| Tool | Required AI permission | Notes |
| --- | --- | --- |
| `current_time` | none | Current date/time, optional IANA timezone. |
| `calculator` | none | Bounded arithmetic parser (no `eval`). |
| `recall_memory` | `ai:memory.read` | List the agent's durable facts. |
| `search_memory` | `ai:memory.read` | Keyword search over durable facts. |
| `store_memory` | `ai:memory.write` | Upsert a durable fact (normalized key). |
| `search_web` | `ai:research.web` | Read-only instant-answer web search. |
| `fetch_url` | `ai:research.web` | Fetch a public page as text; blocks local/private addresses, re-validates redirects, ignores proxies, caps time and size. |

External capabilities (`message.send`, `content.publish`, `workflow.execute`) are **governance definitions**: moorCtlr stores, evaluates and simulates them, but it does not send messages or publish content itself. Connect your own executor and approval gate; emit spans with the reserved stage names (`ingest`, `identity`, `classification`, `matching`, `policy`, `decision`, `draft`, `review`, `execution`, `action`, …) to surface those steps in the 11-stage workflow view.

## Configuration

All server settings use the `MOORCTL_` prefix. See [.env.example](.env.example) for a copy-paste template.

| Variable | Default | Description |
| --- | --- | --- |
| `MOORCTL_ADDR` | `:8080` | Listen address for the API server. |
| `MOORCTL_APP_ENV` | `development` | Set to `production` to require a stable `MOORCTL_JWT_SECRET`. |
| `MOORCTL_DATABASE_URL` | local `moorctl` database | PostgreSQL connection string. |
| `MOORCTL_JWT_SECRET` | ephemeral in development | HS256 signing secret (≥ 16 chars). Required in production. |
| `MOORCTL_SECRET_KEY` | fallback to JWT secret / generated key | Encrypts provider API keys saved from the console (AES-256-GCM, ≥ 16 chars). Set a dedicated value in production. |
| `MOORCTL_TOKEN_TTL_HOURS` | `12` | Access token lifetime. |
| `MOORCTL_ADMIN_EMAIL` / `MOORCTL_ADMIN_PASSWORD` | — | First-boot super admin, used only when no operators exist. Password minimum 8 characters. |
| `MOORCTL_ALLOWED_ORIGINS` | `http://localhost:3000` | Comma-separated CORS allowlist (or `*`). |
| `MOORCTL_SEED_DEMO` | `false` | Seed the starter workspace once if no agents exist. |
| `MOORCTL_LLM_BASE_URL` | `https://api.openai.com/v1` | Environment fallback provider base URL (used only when no provider connection exists). |
| `MOORCTL_LLM_API_KEY` | empty | Environment fallback API key. Required for `api.openai.com`; optional for keyless local servers. |
| `MOORCTL_LLM_MODEL` | `gpt-4o-mini` | Environment fallback default model. |
| `MOORCTL_LLM_TIMEOUT_SECONDS` | `60` | Provider request timeout. |
| `MOORCTL_MAX_AGENT_ITERATIONS` | `6` | Reasoning/tool-call loop bound (1–20). |

Admin console build setting (inlined at build time):

| Variable | Default | Description |
| --- | --- | --- |
| `NEXT_PUBLIC_API_URL` | `http://localhost:8080/api` | Base URL of the moorCtlr API as seen from the browser. |

## API

The console is a pure client of the JSON API under `/api`. Highlights:

- `POST /api/auth/login`, `GET /api/auth/me`
- `GET /api/admin/agent/control-plane` — full read model (catalog, agents, skills, teams, workflows, operator authority, security totals)
- `POST|PATCH /api/admin/agent/control-plane/agents…`, `…/skills…`, `…/teams…`, `…/workflows…`
- `POST /api/admin/agent/control-plane/authorize` — permission simulator
- `GET|POST /api/admin/agent/providers`, `PATCH|DELETE …/providers/{id}`, `POST …/providers/discover` — model provider connections (API keys are write-only)
- `POST /api/admin/agent/run` — execute an agent through the runtime with a selected provider connection and model
- `GET /api/admin/agent/operations`, `/traces`, `/traces/{id}`, `/memories`, `/audit`
- `GET|POST|PATCH|DELETE /api/admin/operators…` — super-admin operator management

Full reference with request/response shapes and error codes: [docs/api.md](docs/api.md).

## Repository layout

```
moorCtlr/
├── server/                     Go module (github.com/moorctl/moorctl)
│   ├── main.go                 bootstrap, migrations, HTTP server
│   ├── internal/
│   │   ├── access/             console tabs + effective operator access
│   │   ├── agent/              OpenAI-compatible runtime, prompt, cost, loop
│   │   │   └── tools/          permissioned tool registry + built-in tools
│   │   ├── api/                HTTP handlers, middleware, integration tests
│   │   ├── auth/               bcrypt + JWT
│   │   ├── config/             environment configuration
│   │   ├── controlplane/       pure catalog + evaluation engine
│   │   ├── secret/             AES-256-GCM encryption for provider API keys
│   │   └── store/              PostgreSQL persistence + embedded migrations
│   ├── Dockerfile
│   └── go.mod
├── admin/                      Next.js 15 console (App Router, React 19, TS)
│   ├── app/                    layout, page, theme, icon
│   ├── components/             Console, TelemetryPanel, AuditPanel, control-plane panels (incl. ProvidersPanel)
│   ├── contexts/AuthContext.tsx
│   ├── lib/api.ts              typed API client
│   └── Dockerfile
├── docs/                       architecture, security model, API reference, screenshots
├── docker-compose.yml
├── .env.example
├── Makefile
└── .github/workflows/ci.yml
```

## Development

```bash
make help                 # list targets
make test                 # Go unit tests (integration tests skip without a test DB)
make test-integration     # all Go tests, including the PostgreSQL end-to-end scenario
make admin-build          # type-check + production build of the console
make build                # server binary + admin bundle
make up                   # docker compose up --build
```

The integration test (`server/internal/api/integration_test.go`) resets the tables in `MOORCTL_TEST_DATABASE_URL` (the database name must contain `test`), runs migrations, seeds the demo workspace, boots the API with a scripted fake OpenAI-compatible provider, and exercises agents, skills, teams, workflows, publish checks, runtime runs, team-scoped tool filtering, delegated operators, super-admin rails, telemetry, traces, memory and audit.

See [CONTRIBUTING.md](CONTRIBUTING.md) for conventions and the migration/catalog rules.

## Security

- Report vulnerabilities privately — see [SECURITY.md](SECURITY.md).
- Read the full threat model, invariants, route matrix and deployment checklist in [docs/security-model.md](docs/security-model.md).

## License

[MIT](LICENSE) © moorCtlr contributors
