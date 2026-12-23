# moorCtlr

**A lightweight, open-source control plane for AI agents.**

moorCtlr gives you one place to define AI agents, skills, AI teams and workflow sequences, grant least-privilege AI permissions, simulate and enforce authorization, connect any model provider, run agents through a compact runtime, and watch durable traces, jobs, events, memory and an audit trail from one operational console.

**Docs:** [Architecture](docs/architecture.md) · [API reference](docs/api.md) · [Security model](docs/security-model.md) · [Contributing](CONTRIBUTING.md) · [Security policy](SECURITY.md) · [MIT License](LICENSE)

It is a single Go binary (with an embedded background worker), a PostgreSQL database and a Next.js console. No message broker, no vector database, no proprietary services, no gRPC surface and no credentials in the box.

![moorCtlr Command Centre](docs/screenshots/overview.png)

## Why moorCtlr

- **A control plane, not another chatbot wrapper.** Agents, skills, teams, workflows, versions, permissions, guardrails and operator access live in one consistent model with an explainable decision engine.
- **Fail-closed security by construction.** New agents and teams start as drafts with no permissions. Two independent layers — human console tabs and AI capability grants — bound each other so a delegated operator can never grant more than they control.
- **A real, small runtime included.** Run active agents with any OpenAI-compatible provider. The runtime re-authorizes every run, hands the model only tools its effective permissions allow, keeps conversation turns and durable facts, and records traces, spans and model calls.
- **Lightweight operations.** One Go binary with embedded migrations, one PostgreSQL database, one static/standalone Next.js app. Docker Compose brings the whole stack up in one command.

## Features

- **Multi-tenant organizations** — one deployment can host many organizations. Anyone can self-serve at **Create an organization** (email, password, org name) and immediately gets an isolated workspace seeded with the built-in skills and canonical workflow. Members can belong to several organizations and switch from the sidebar; each organization keeps its own agents, skills, teams, workflows, providers, traces, memory, jobs, events, audit log and members. Existing single-tenant installs upgrade into a `Default` organization automatically.
- **Operational console** — a persistent, permission-aware sidebar grouping **Command** (Command Centre, Agent Operations, Execution Traces, Jobs & Events), **Intelligence** (Memory Explorer, Tool Registry), **Orchestration** (AI Agents, Skills Registry, AI Teams, Workflows & Sequences), **Execution** (Run Console, Model Providers), **Governance & Insights** (Policies & Permissions, Analytics & Outcomes, Audit & Debug, Configuration) and **Guides** (Get started, Framework Guide, How to Use). New organizations sign up and land directly on the **Get started** wizard (install starter templates → connect a model → connect SMS / iMessage → add contacts → run a playbook and approve the reply) with live status checks.
- **Model providers** — connect any OpenAI-compatible endpoint (OpenAI, OpenRouter, Groq, Together, Mistral, DeepSeek, xAI, Google Gemini, vLLM, Ollama, LM Studio, …) or native Anthropic right from the Command Centre. One-click **Sign in with OpenRouter** (OAuth PKCE), automatic detection of local servers (Ollama, LM Studio, vLLM, llama.cpp) with one-click connect, presets, write-only API keys encrypted at rest, automatic model discovery on save, default models, and per-run provider + model selection. Background health probes record `healthy` / `unhealthy` per connection. Environment variables remain as a fallback.
- **SMS / iMessage channels (Photon)** — right next to **Connect a model** on the Command Centre, connect a [Photon](https://photon.codes) project for iMessage, SMS/RCS, WhatsApp, Telegram and email. Project ID, write-only project API key and optional Standard Webhooks signing secret are encrypted at rest; a per-channel webhook URL is generated automatically (copy it into Photon), inbound events are signature-verified and recorded as `channel.message.received` events in the organization, and channels can be made default, disabled or removed from the dialog.
- **Contacts, conversations inbox, approvals & real message sending** — a **Messaging** group in the sidebar: **Contacts** (E.164 normalization, consent status, tags, opt-outs; STOP/START keywords update consent automatically), **Conversations** (shared inbox per contact with inbound replies, agent messages and manual replies, pause/resume automation, close/reopen threads) and **Approvals** (human approval queue for agent-drafted messages with edit, approve & send or reject with reason). Agents send through the built-in `send_message` tool (requires `ai:message.send`); every send enforces consent, the agent's allowed channels (`sms` covers SMS + iMessage), the daily action cap and the approval gate. Approved and manual replies are delivered by the `message.send` worker job through Photon (`MOORCTL_PHOTON_API_BASE_URL`, default `https://api.photon.codes`).
- **Playbooks & starter templates** — executable messaging sequences on **Orchestration → Playbooks**. Triggers are `inbound_message` (with optional keyword / channel filters), `contact_added` or `manual`; steps run in order and can ask an agent to draft a reply (`agent`), send a templated message (`send_message`, approval-gated by default) or wait (`wait`, seconds). Runs are durable (`queued → running / waiting → succeeded / failed`), snapshot their steps, render `{{contact.name}}`, `{{trigger.text}}` and friends, and wait for approvals/delays before continuing. Three one-click starter templates install a playbook and its active agent: **Hotel guest concierge** (inbound message → Hotel Concierge drafts a reply), **Airbnb stay assistant** (inbound message → Stay Assistant drafts a reply) and **Shopify fulfilment updates** (manual → shipped update → 3-day wait → delivery follow-up). Every send still goes through consent, channel allowlist, daily cap and approval guardrails.
- **Connected tools (custom HTTP & MCP)** — the **Tool Registry** tab adds your own **HTTP tools** (name, description, GET/POST, URL, encrypted headers, JSON Schema parameters, timeout, required AI permissions) and connects remote **MCP servers** over Streamable HTTP (tools discovered via `initialize` + `tools/list` and named `mcp_<slug>_<tool>`, per-tool enable/disable and Refresh). Every connected tool declares at least one AI permission (the new **Call connected tools** capability `ai:tool.invoke` is the default) and is only sent to agents whose effective permissions include all of them; calls are recorded as `execution` spans in traces. Header values (bearer tokens, API keys) are sealed with AES-256-GCM, write-only and never returned.
- **Durable jobs, events & embedded worker** — control-plane, messaging and runtime actions emit domain events (`provider.created/updated/deleted`, `agent.run.completed/failed`, `channel.message.received`). An in-process worker turns them into durable jobs — such as `provider.probe` health checks and `message.send` deliveries — with bounded retries, retry/replay controls, and dead-letter visibility. No broker or cron required.
- **AI agents** — key, role, instructions, optional model override, autonomy level, explicit AI permissions, attached skills, guardrails (human approval, outbound channel allowlist, daily action cap) and a status lifecycle (`draft → active ⇄ paused → archived`).
- **Skills registry** — 16 built-in, stage-scoped skills plus custom skills that reference registered runtime tools.
- **AI teams** — ordered members with roles, stages and handoff rules; orchestration modes (sequential, parallel, router, review); a permission ceiling that can only restrict members; shared guardrails combined by taking the stricter bound.
- **Workflows & visual sequences** — a campaign-style workflow composer with a workflow selector and **Overview / Signals / Sequence / AI & Team** tabs. **Overview** shows workflow details, Drafting/Execution/Review assignment cards, a Signals & sequence summary, publish checks and version history. **Signals** configures which inbound events the workflow listens for: a daily signal quota (slider + number), a grouped signal catalog (inbound SMS/iMessage, new contacts, playbook runs, manual starts, agent runs, connected tool calls, web research, plus planned not-instrumented signals), per-signal enable toggles, tracked keywords/tags/sources and live 7-day recorded checks with “Not instrumented” warnings where telemetry does not exist. **Sequence** is a visual dot-grid canvas with draggable nodes, curved arrows, a block library (Stage, AI agent, AI team, Approval gate plus planned previews), sequence templates (canonical pipeline, inbound concierge, order updates, research brief, approval-gated outreach), a **Require review on every Execute block** toggle, and an **Inspect** panel for label, stage, owner, human-approval setting, on-failure mode, note, next-block ordering and delete; block positions persist as optional `x`/`y` coordinates. **AI & Team** shows stage ownership and available agents/teams. Every save creates an immutable version; publishing is blocked until every block resolves to active, satisfied agents or teams; saving signals is audited separately and does not bump the version.
- **Permission simulator** — ask whether an agent or team may use a permission, run a skill or cover a stage, with every check explained. Pure and side-effect free.
- **Operator access** — super admins and delegated operators with four console tabs (`Agent Operations`, `Policies & Permissions`, `Runs & Telemetry`, `Audit Log`), anti-escalation rules and super-admin-only controls.
- **Built-in runtime** — OpenAI-compatible tool calling, permission-filtered tools (`current_time`, `calculator`, `recall_memory`, `search_memory`, `store_memory`, `search_web`, `fetch_url`, `send_message`), SSRF-safe web access, conversation memory, durable facts, estimated cost and token usage — plus organization-connected HTTP and MCP tools with their own permission gate.
- **Telemetry & traces** — Command Centre, a trace archive with filters and deep links, an 11-stage workflow path for any trace with span-level input/output, stage topology, model usage, tool reliability, sessions and turns, and a memory explorer.
- **Audit trail** — before/after snapshots for every control-plane and operator mutation, with secret-key redaction.

## Architecture

```
┌──────────────────────────┐        JSON over HTTP        ┌──────────────────────────────────────────────┐
│  admin/ (Next.js 15)     │ ───────────────────────────▶ │  server/ (Go)                                │
│  Command Centre · Traces │ ◀─────────────────────────── │  api/          auth, routing, handlers       │
│  Jobs & Events           │                              │  access/       console tabs, anti-escalation │
│  Model providers · Run   │                              │  controlplane/ catalog + decision engine     │
│  Orchestration editors   │                              │  agent/        runtime, provider transports  │
│  Governance · Guides     │                              │  worker/       embedded events + jobs queue  │
└──────────────────────────┘                              │  secret/       AES-256-GCM key encryption    │
                                                          │  store/        migrations, traces, memory    │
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

From a clone of this repository:

```bash
cp .env.example .env
# Edit .env:
#   - change MOORCTL_ADMIN_PASSWORD and MOORCTL_ADMIN_EMAIL
#   - set MOORCTL_JWT_SECRET and MOORCTL_SECRET_KEY (each: openssl rand -hex 32)
#   - set MOORCTL_SEED_DEMO=true if you want the starter demo workspace
#   - optionally change MOORCTL_DB_PASSWORD for the internal PostgreSQL service
#   - optionally set MOORCTL_LLM_API_KEY / MOORCTL_LLM_MODEL as an environment fallback;
#     you can also add any provider in the console under "Model providers"
docker compose up --build
```

Open **http://localhost:3000** and sign in with the admin credentials from `.env`. The example `.env.example` defaults are `admin@moorctl.local` / `moorctl-dev-password` — local-development credentials only; change both before sharing a deployment. The console opens on the **Command Centre**. With `MOORCTL_SEED_DEMO=true` the first boot seeds a starter workspace: **Analyst**, **Writer**, the **Research pod** team and the published **Research brief** workflow (Docker Compose also defaults `MOORCTL_SEED_DEMO` to `true` when the variable is unset).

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
# edit server/.env: set MOORCTL_SEED_DEMO=true for demo data and MOORCTL_SECRET_KEY (optional in dev)
cd server && go run .            # http://localhost:8080

# 3. In a second terminal, run the console
cd admin && npm install && npm run dev   # http://localhost:3000
```

Models are configured in the console under **Model providers** — pick a preset (OpenAI, Anthropic, Gemini, OpenRouter, Ollama, vLLM, …), add the base URL and API key (optional for keyless local servers), fetch models and save. You can also use the `MOORCTL_LLM_*` environment variables as a fallback when no connection exists. Sign in with the credentials from `server/.env` (defaults: `admin@moorctl.local` / `moorctl-dev-password`, local development only).

## A 60-second tour

1. **Sign in.** The console opens on the **Command Centre** — runtime identity, model-provider health, agents/teams/workflows, today's runs and tokens, queue depth, recent traces/jobs/events and an operational/degraded badge.
2. **Connect a model provider.** Click the leading **Connect a model** card on the Command Centre. Fastest paths: **Sign in with OpenRouter** (OAuth PKCE in your browser — no key to paste), or one-click **Connect** on a detected local server (Ollama, LM Studio, vLLM, llama.cpp). For any other provider pick a preset (OpenAI, Anthropic, Gemini, OpenRouter, Groq, Together, Mistral, DeepSeek, xAI, Ollama, vLLM, LM Studio or custom), enter the base URL and API key, and click **Connect model** — the model list is fetched automatically if you leave it empty (or use **Fetch models** to pick a specific default). The first connection becomes the default; API keys are encrypted at rest and never shown again. The embedded worker queues a `provider.probe` job and records `healthy` (or `unhealthy` with the error) on the connection.
3. **Connect SMS / iMessage.** Click **Connect SMS / iMessage** (next to the model card) and paste your Photon project ID and project API key (plus the webhook signing secret if you have one), choose the capabilities (iMessage + SMS by default) and connect. Copy the generated **webhook URL** into your Photon project's webhook destination — inbound events appear under **Jobs & Events** as `channel.message.received` and the channel card shows the last webhook time. The first channel becomes the default; you can add more, make another default, disable or delete channels from the same dialog.
4. **Install a playbook.** Open **Get started** (or **Orchestration → Playbooks**) and install one or more starter templates — **Hotel guest concierge**, **Airbnb stay assistant** and **Shopify fulfilment updates**. Each template creates its playbook and active agents with human-approval guardrails. Inbound playbooks start automatically when a subscribed contact sends an SMS / iMessage; manual playbooks (Shopify fulfilment) run from **Playbooks** by picking a subscribed contact and clicking **Run now**. Drafts from agents and approval-gated steps appear in **Approvals**; approve (optionally edited) to send, or reject to stop the step.
5. **Add your own tools.** Open **Intelligence → Tool Registry**. Click **Add custom tool** to call one of your endpoints (POST sends arguments as a JSON body, GET appends query parameters), or **Connect MCP server** to connect a remote MCP server over Streamable HTTP — tools are discovered immediately. Stored headers are write-only and encrypted, and every tool declares the AI permissions it needs (default **Call connected tools** · `ai:tool.invoke`). Test a custom tool from its card, toggle individual MCP tools, or Refresh discovery. Grant `ai:tool.invoke` (or your chosen permissions) to an agent under **AI Agents** and it can call the connected tools from the Run Console and Playbooks.
6. **Run an agent.** Open **Run Console**, pick an agent (for example **Analyst**), a provider connection and a model (choose a saved model or type any model id), then try:
   - `Remember that my preferred currency is EUR.` — the model calls `store_memory`, a trace is recorded and the fact appears in **Memory Explorer**.
   - `What is my preferred currency?` in the same session — the model calls `recall_memory` and answers `EUR`.
   Each run emits an `agent.run.completed` event, updates **Analytics & Outcomes** and appears under **Execution Traces** with its 11-stage workflow path.
7. **Watch the queues.** **Jobs & Events** lists durable jobs and events with attempts, errors, payload/result detail, **Retry** for failed/dead jobs, **Replay** for events and a **Probe providers** action.
8. **Add contacts and approve messages.** Open **Contacts** to add recipients (only `subscribed` contacts can be messaged). Give an agent the **Approved message send** skill (`ai:message.send`) and add `sms` to its allowed channels. When the agent calls `send_message` from the Run Console, the draft lands in **Approvals** — edit it if needed and **Approve & send** (the worker delivers it through Photon) or **Reject** with a reason. Inbound replies and manual replies live in **Conversations**; STOP/START keywords update consent automatically.
9. **Create an agent.** Open **AI Agents** (sidebar: *Orchestration*) → **New agent**, attach a skill (required permissions are added for you), optionally add it to a workflow as a new block, and create it as a draft. Activate it to run it.
10. **Compose a team.** Open **AI Teams**, pick a permission ceiling and members. Only members with a satisfied skill inside the ceiling can be activated.
11. **Compose a visual workflow sequence.** Open **Workflows & Sequences** and pick a workflow. Use **Overview**, **Signals**, **Sequence** and **AI & Team** to inspect and edit it. On **Signals**, choose which inbound events the workflow listens for, how many signal checks per day it gets, and tracked keywords/tags; **Save signals** persists the configuration and shows 7-day recorded telemetry where available. On **Sequence**, apply a template or drag blocks from the library onto the dot grid, drag nodes to reposition them (positions save with the next version), and click a node to edit its label, stage, owner, approval gate, note and next block in the **Inspect** panel. **Save new version**, then **Publish** — blocking issues are listed on **Overview** with exactly what prevents publishing.
12. **Simulate a decision.** Open **Policies & Permissions**, pick an agent or team plus a skill/permission/stage/channel, and evaluate. Every check is listed.
13. **Delegate safely.** As a super admin, create an operator under **Policies & Permissions → Operators** with only the tabs they need, then sign in as them to see read-only behavior and bounded AI permission grants.
14. **Review the trail and configuration.** Every mutation — including provider connection changes, without keys — shows up under **Audit & Debug** with before/after snapshots. **Configuration** shows the non-secret runtime settings, key-encryption source, limits and worker intervals. **Framework Guide** and **How to Use** explain the model and walk through common tasks.

![moorCtlr Workflow overview](docs/screenshots/workflow-overview.png)

![moorCtlr Visual workflow sequence](docs/screenshots/workflows.png)

![moorCtlr Workflow Signals](docs/screenshots/workflow-signals.png)

![moorCtlr Tool Registry](docs/screenshots/tools.png)

![moorCtlr Playbooks](docs/screenshots/playbooks.png)

![moorCtlr Get started](docs/screenshots/onboarding.png)

![moorCtlr Connect SMS / iMessage](docs/screenshots/channels.png)

![moorCtlr Model Providers](docs/screenshots/providers.png)

![moorCtlr Jobs & Events](docs/screenshots/jobs-events.png)

![moorCtlr Policies & Permissions](docs/screenshots/security.png)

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
- **One-click / automatic connect.** The Command Centre's connect dialog offers **Sign in with OpenRouter** (OAuth PKCE — the browser generates a verifier/challenge, OpenRouter redirects back to `/oauth/openrouter`, and the server exchanges the code for a user-controlled key, stores it encrypted and fetches models), **local detection** (fixed loopback probes for Ollama `:11434`, LM Studio `:1234`, vLLM `:8000`, llama.cpp `:8081` with one-click connect, or prefill when no models are loaded) and **auto-discovery on save** (leave models empty and the provider's list plus its first model are fetched on create). OpenAI, Anthropic, Gemini and most other providers use static API keys rather than OAuth for API inference.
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
| `send_message` | `ai:message.send` | Send an SMS / iMessage to a subscribed contact through the default or most recent channel conversation. Enforces the agent's allowed channels (`sms` for SMS/iMessage), daily action cap, contact consent/opt-out and the human approval gate. Returns whether the message was queued or is `awaiting_approval`. |

Agents can also call **connected tools** from the **Tool Registry**: custom HTTP tools and tools imported from remote MCP servers. Each declares the AI permissions it requires — for example the built-in **Call connected tools** capability `ai:tool.invoke` — and is only offered to an agent when its effective permissions include every one of them. Custom HTTP calls send the model's arguments as a JSON POST body (or query string for GET) with the tool's encrypted headers and never follow redirects; MCP calls use the Streamable HTTP transport (`initialize` → `notifications/initialized` → `tools/call`, JSON or SSE responses). Outputs are size-capped and recorded as `execution` spans. See [docs/api.md → Connected runtime tools](docs/api.md#connected-runtime-tools-custom-http--mcp).

`content.publish` and `workflow.execute` remain **governance definitions**: moorCtlr stores, evaluates and simulates them, but it does not publish content or run arbitrary external workflows itself. Connect your own executor and approval gate; emit spans with the reserved stage names (`ingest`, `identity`, `classification`, `matching`, `policy`, `decision`, `draft`, `review`, `execution`, `action`, …) to surface those steps in the 11-stage workflow view.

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
| `MOORCTL_OPENROUTER_AUTH_URL` | `https://openrouter.ai/api/v1/auth/keys` | OpenRouter OAuth token-exchange endpoint (override for tests or a compatible gateway). |
| `MOORCTL_OPENROUTER_API_BASE_URL` | `https://openrouter.ai/api/v1` | Base URL saved on connections created through OpenRouter sign-in. |
| `MOORCTL_PUBLIC_API_URL` | derived from request host | Externally reachable API base (for example `https://api.example.com/api`) used to build channel webhook URLs behind a proxy or in Docker. |
| `MOORCTL_PHOTON_API_BASE_URL` | `https://api.photon.codes` | Photon outbound messaging API base used by `message.send` jobs (override for tests or a compatible gateway). |
| `MOORCTL_WORKER_ENABLED` | `true` | Run the embedded background worker (events → jobs, provider health probes) inside the API process. |
| `MOORCTL_WORKER_INTERVAL_SECONDS` | `5` | How often the worker claims due events and jobs. |
| `MOORCTL_PROVIDER_PROBE_INTERVAL_SECONDS` | `900` | How often provider connections are re-probed for health (on start, on change, on failed runs and on this sweep). |
| `MOORCTL_DB_PASSWORD` | `moorctl` | Docker Compose only: password for the internal PostgreSQL service. |

Admin console build setting (inlined at build time):

| Variable | Default | Description |
| --- | --- | --- |
| `NEXT_PUBLIC_API_URL` | `http://localhost:8080/api` | Base URL of the moorCtlr API as seen from the browser. |

## API

The console is a pure client of the JSON API under `/api`. Highlights:

- `POST /api/auth/signup` (create an account + organization), `POST /api/auth/login`, `GET /api/auth/me`, `POST /api/auth/switch-org`
- `GET|POST /api/orgs`, `PATCH /api/orgs/{id}` — organizations the signed-in account belongs to
- `GET /api/admin/agent/control-plane` — full read model (catalog, agents, skills, teams, workflows, operator authority, security totals)
- `POST|PATCH /api/admin/agent/control-plane/agents…`, `…/skills…`, `…/teams…`, `…/workflows…`
- `POST /api/admin/agent/control-plane/authorize` — permission simulator
- `GET|POST /api/admin/agent/providers`, `PATCH|DELETE …/providers/{id}`, `POST …/providers/discover`, `POST …/providers/{id}/probe` — model provider connections (API keys are write-only) and health probes
- `GET /api/admin/agent/providers/local` — detect local Ollama / LM Studio / vLLM / llama.cpp servers; `POST /api/admin/agent/providers/oauth/openrouter` — OAuth PKCE code exchange that stores an OpenRouter key
- `GET /api/admin/agent/jobs`, `POST …/jobs/{id}/retry`, `GET /api/admin/agent/events`, `POST …/events/{id}/replay` — durable jobs and events
- `GET /api/admin/agent/config` — non-secret runtime configuration
- `GET|POST /api/admin/agent/channels`, `PATCH|DELETE /api/admin/agent/channels/{id}` — SMS / iMessage channel connections (Photon project credentials are write-only, webhook URL included)
- `POST /api/webhooks/photon/{token}` — public Photon webhook receiver (Standard Webhooks signature verified when a signing secret is saved; inbound `message.received` creates contacts/conversations/messages)
- `GET|POST /api/admin/agent/contacts`, `PATCH|DELETE /api/admin/agent/contacts/{id}` — contacts and consent
- `GET /api/admin/agent/conversations`, `GET|PATCH /api/admin/agent/conversations/{id}`, `POST …/conversations/{id}/messages` — shared inbox and manual replies
- `GET /api/admin/agent/approvals`, `POST …/approvals/{id}/approve`, `POST …/approvals/{id}/reject` — human approval queue for agent-drafted messages
- `GET /api/admin/agent/playbook-templates`, `POST …/playbook-templates/install` — starter playbook templates (Hotel, Airbnb, Shopify), setup status for the onboarding wizard, and idempotent install
- `GET|POST /api/admin/agent/playbooks`, `PATCH|DELETE …/playbooks/{id}`, `POST …/playbooks/{id}/run` (manual run for a contact), `GET …/playbooks/runs` — executable messaging playbooks and durable run history
- `POST /api/admin/agent/tools`, `PATCH|DELETE /api/admin/agent/tools/{id}`, `POST …/tools/{id}/test` — custom HTTP tools (headers are write-only and encrypted); read model in `GET /api/admin/agent/control-plane` (`connected_tools`, `runtime.tools`)
- `POST /api/admin/agent/tools/mcp`, `PATCH|DELETE /api/admin/agent/tools/mcp/{id}`, `POST …/tools/mcp/{id}/refresh` — remote MCP servers over Streamable HTTP (tool discovery, per-tool enablement, refresh, error status)
- `POST /api/admin/agent/run` — execute an agent through the runtime with a selected provider connection and model
- `GET /api/admin/agent/operations`, `/traces`, `/traces/{id}`, `/memories`, `/turns`, `/audit`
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
│   │   ├── messaging/          consent-enforced messaging service + Photon delivery
│   │   ├── playbook/           playbook templates, triggers, durable step engine
│   │   ├── secret/             AES-256-GCM encryption for provider API keys
│   │   ├── store/              PostgreSQL persistence, embedded migrations, jobs/events queues
│   │   ├── toolconn/           connected tools: custom HTTP tools + remote MCP (Streamable HTTP) client
│   │   └── worker/             embedded worker: events → jobs, provider health probes
│   ├── Dockerfile
│   └── go.mod
├── admin/                      Next.js 15 console (App Router, React 19, TS)
│   ├── app/                    App Router pages (/, /operations, /traces, /jobs, /memory, /tools,
│   │                           /contacts, /inbox, /approvals, /playbooks, /run, /providers, /policies, /analytics,
│   │                           /audit, /config, /onboarding, /guide, /how-to-use)
│   ├── components/             AppFrame + Sidebar shell, page components (pages/), RunConsole, trace-view,
│   │                           AuditPanel, control-plane panels (incl. ProvidersPanel)
│   ├── contexts/               AuthContext, ConsoleContext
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

The integration tests under `server/internal/api/` (for example `integration_test.go`, `jobs_integration_test.go`, `messaging_integration_test.go`, `playbooks_integration_test.go`, `tools_integration_test.go`, `workflows_integration_test.go`) reset the tables in `MOORCTL_TEST_DATABASE_URL` (the database name must contain `test`), run migrations, seed the demo workspace, boot the API with scripted fakes, and exercise agents, skills, teams, workflows, publish checks, runtime runs, team-scoped tool filtering, delegated operators, super-admin rails, telemetry, traces, memory, audit, provider health probes, the embedded worker, jobs retry, event replay, the configuration endpoint, organizations and tenant isolation, model-provider OAuth/local detection, SMS / iMessage channels and the Photon webhook, messaging contacts/conversations/approvals with real Photon delivery, playbooks (template install, triggers, approval-gated sends, delays, agent steps and cross-org isolation), connected tools (custom HTTP tools, MCP discovery over JSON and SSE, encrypted headers, per-tool toggles, refresh and permission-gated runtime calls) and workflow signals. Unit tests cover the runtime, tool registry, control-plane evaluation, tenancy, encryption and MCP/HTTP client packages. No test uses real credentials or real customer data.

See [CONTRIBUTING.md](CONTRIBUTING.md) for conventions and the migration/catalog rules.

## Contributing

Contributions are welcome — open an issue for bugs or ideas, or a pull request. See [CONTRIBUTING.md](CONTRIBUTING.md) for local setup, tests and conventions. Please keep credentials, personal data and third-party/internal names out of code, docs, fixtures and screenshots; use synthetic data only.

## Security

- Report vulnerabilities privately — see [SECURITY.md](SECURITY.md).
- Read the full threat model, invariants, route matrix and deployment checklist in [docs/security-model.md](docs/security-model.md).

## License

[MIT](LICENSE) © moorCtlr contributors
