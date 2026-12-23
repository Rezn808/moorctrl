# Security Policy

moorCtlr is a control plane for AI agents, so its security model is part of the product. We welcome reports of vulnerabilities and design weaknesses.

## Reporting a vulnerability

Please **do not** open a public issue for security problems. Use GitHub's private vulnerability reporting ("Report a vulnerability" in the Security tab of the repository) and include:

- a description of the issue and its impact,
- steps to reproduce or a proof of concept,
- affected version / commit,
- any suggested fix or mitigation.

You can expect an acknowledgement within a few days. Please give us a reasonable window to ship a fix before public disclosure.

## Supported versions

| Version | Supported |
| ------- | --------- |
| 0.1.x   | Yes       |

## Security model in brief

- **Human access and tenancy**: operator accounts sign in with email + password (bcrypt) and receive short-lived HS256 JWTs. Authorization is re-resolved from the database on every request. Console tabs (`agent:/operations`, `agent:/policies`, `agent:/runs`, `agent:/audit`) gate every API route. Organizations are isolated by `org_id`; store access is fail-closed without an organization context, and cross-organization IDs behave as not found.
- **Anti-escalation**: a delegated operator cannot grant AI permissions that require console tabs they do not hold. `execute_auto` autonomy, waiving `require_human_approval`, and operator management are super-admin only.
- **AI permissions**: agents only get tools and skills backed by explicit, catalog-validated grants. Team ceilings only intersect member permissions. Draft, paused and archived agents/teams fail closed.
- **Runtime**: runs are re-authorized on every execution; the model is only offered tool definitions permitted by the agent's effective permissions, and refused calls are recorded as failed spans. `fetch_url` blocks local/private network destinations, re-validates redirects, ignores proxies and limits time and response size.
- **Model provider connections**: operators with the Agent Operations tab can add any OpenAI-compatible or Anthropic provider connection from the console (base URL, optional API key, model list, default model). API keys are encrypted at rest with AES-256-GCM using `MOORCTL_SECRET_KEY` (with a documented fallback when unset), are write-only — responses only expose a masked suffix — and are never written to audit snapshots, traces or logs. Credentials in `MOORCTL_LLM_*` environment variables remain as a fallback when no connection exists.
- **Messaging channels and guardrails**: Photon project credentials and webhook signing secrets are encrypted at rest; each channel has an unguessable webhook URL token, and inbound webhooks are signature-verified when a signing secret is saved. Outbound SMS/iMessage is limited to subscribed, active contacts through allowed channels, subject to the agent's daily action cap and human approval by default; STOP/START keywords update consent. Human approval decisions are audited.
- **Playbooks and connected tools**: playbook sends still pass through the same consent, channel, cap and approval checks. Custom HTTP tools and remote MCP servers require Agent Operations to configure, keep outbound headers encrypted and write-only, enforce a per-call permission gate (`ai:tool.invoke`, or other catalog permissions), use bounded timeouts and output sizes, and never follow redirects. Connected tools may intentionally target loopback or private network services; treat Agent Operations as privileged configuration access.
- **Input handling**: strict JSON decoding with size limits, bounded string lengths, parameterized SQL, CORS allowlist, login rate limiting, and uniform login error responses.

## Known limitations

- **Execution scope.** moorCtlr sends SMS/iMessage through Photon channels and calls operator-connected HTTP/MCP tools with the guardrails above. It does not publish content or run arbitrary external workflows — `content.publish` and `workflow.execute` remain governance definitions for your own executor and approval gate. Delivery receipts from Photon, quiet hours and SMS compliance rules beyond STOP/START keywords are not implemented; operators are responsible for consent records and applicable messaging regulations.
- **Connected tools.** Custom HTTP and MCP tools have no per-call human approval queue; they rely on AI permission grants, agent autonomy and team guardrails. Only remote MCP servers over Streamable HTTP with static header authentication are supported (stdio servers are not launched and MCP OAuth is not implemented).
- **Process isolation.** The built-in runtime executes model-requested tools in-process with the server's network identity. Tenant isolation is enforced in the store, API and worker contexts, not by sandboxing each agent or organization. Run it in an isolated network if you need stronger isolation.
- **Browser sessions.** Sessions are stored in `localStorage` and sent as `Authorization: Bearer` headers. Serve the console and API over HTTPS in production.
- **Login rate limiting.** The limiter is in-memory and per-process. Use a shared rate limiter at your reverse proxy if you run multiple replicas.
- **Provider and tool URLs.** Provider base URLs and connected-tool endpoints are configured by operators with Agent Operations and are called server-side. Only grant that tab to trusted operators, and treat `MOORCTL_SECRET_KEY` as a production secret: if it changes, previously saved API keys and tool headers can no longer be decrypted and must be re-entered.
- **Secret key fallback.** When `MOORCTL_SECRET_KEY` is not set, the key-encryption fallback may live in the database (`agent_meta`) or be derived from the JWT secret. Set a dedicated `MOORCTL_SECRET_KEY` in production.
- **Session revocation.** Changing a user's console tabs or deactivating them takes effect on their next request; already-issued tokens remain valid until they expire or the account is deactivated.

See [docs/security-model.md](docs/security-model.md) for the full model, route matrix, audit actions and deployment checklist.
