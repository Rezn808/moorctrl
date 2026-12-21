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

- **Human access**: operator accounts sign in with email + password (bcrypt) and receive short-lived HS256 JWTs. Authorization is re-resolved from the database on every request. Console tabs (`agent:/operations`, `agent:/policies`, `agent:/runs`, `agent:/audit`) gate every API route.
- **Anti-escalation**: a delegated operator cannot grant AI permissions that require console tabs they do not hold. `execute_auto` autonomy, waiving `require_human_approval`, and operator management are super-admin only.
- **AI permissions**: agents only get tools and skills backed by explicit, catalog-validated grants. Team ceilings only intersect member permissions. Draft, paused and archived agents/teams fail closed.
- **Runtime**: runs are authorized again on every execution; the model is only offered tool definitions permitted by the agent's effective permissions, and refused calls are recorded as failed spans. `fetch_url` blocks local/private network destinations, re-validates redirects, ignores proxies and limits time and response size.
- **No stored secrets**: provider credentials live only in environment configuration. The database never stores API keys, OAuth tokens or model provider credentials. Trace and audit payloads are truncated and sensitive keys are redacted.
- **Input handling**: strict JSON decoding with size limits, bounded string lengths, parameterized SQL, CORS allowlist, login rate limiting, and uniform login error responses.

## Known limitations

- moorCtlr does **not** execute outbound actions (sending messages, publishing content). External capabilities are representational; connect your own executor and approval gate. The control plane is necessary but not sufficient.
- The built-in runtime executes model-requested tools in-process with the server's network identity. Run it in an isolated network if you need stronger tenant isolation.
- Browser sessions are stored in `localStorage` and sent as `Authorization: Bearer` headers. Serve the console and API over HTTPS in production.
- The login rate limiter is in-memory and per-process. Use a shared rate limiter at your reverse proxy if you run multiple replicas.
- Changing a user's console tabs or deactivating them takes effect on their next request; already-issued tokens remain valid until they expire or the account is deactivated.

See [docs/security-model.md](docs/security-model.md) for the full model and invariants.
