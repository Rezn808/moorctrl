# Contributing to moorCtlr

Thanks for your interest in improving moorCtlr. This guide covers local setup, tests and the conventions we expect in pull requests.

## Development setup

Prerequisites: Go 1.24+, Node.js 20+, PostgreSQL 13+ (17 recommended), Docker (optional).

```bash
# 1. Database
psql postgres -c "CREATE ROLE moorctl LOGIN PASSWORD 'moorctl';"
psql postgres -c "CREATE DATABASE moorctl OWNER moorctl;"
psql postgres -c "CREATE DATABASE moorctl_test OWNER moorctl;"   # for integration tests

# 2. Server
cp .env.example server/.env          # set MOORCTL_SEED_DEMO=true and optionally MOORCTL_LLM_API_KEY
cd server && go run .                # applies migrations and listens on :8080

# 3. Admin console (second terminal)
cd admin && npm install && npm run dev   # http://localhost:3000
```

## Tests and checks

```bash
# Go unit tests (no database required)
make test

# Go unit + database integration tests (resets the tables in MOORCTL_TEST_DATABASE_URL;
# the database name must contain "test")
make test-integration

# Admin type-check and production build
cd admin && npm run typecheck && npm run build
```

CI runs all of the above with a disposable PostgreSQL service.

## Guidelines

- **Never commit secrets or credentials.** Keep `.env` files untracked; only `.env.example` templates belong in the repository. This includes API keys, tokens, private keys and real user data.
- **Keep the security invariants intact.** If you change authorization, validation, tool permissions or the runtime loop, add or update tests in `server/internal/controlplane`, `server/internal/access`, `server/internal/agent` or the integration test.
- **Schema changes** go in a new numbered file under `server/internal/store/migrations/` (for example `0003_my_change.sql`). Never edit a migration that has already shipped; databases track applied versions in `schema_migrations`.
- **Catalog consistency**: built-in skills and the canonical workflow live in both `internal/controlplane/catalog.go` and `migrations/0002_seed.sql`. Update both and run `go test ./internal/store`.
- **Strict JSON payloads**: API request structs use `DisallowUnknownFields`; add new fields to the payload structs rather than accepting arbitrary maps.
- **Frontend**: the admin console uses inline styles with the CSS variables defined in `app/globals.css`. Keep API types in `admin/lib/api.ts` in sync with the Go JSON shapes.
- Keep pull requests focused. Describe the motivation, the behavior change and how you tested it.

## Reporting security issues

Do not open a public issue for vulnerabilities. Follow [SECURITY.md](SECURITY.md).

## License

By contributing, you agree that your contributions are licensed under the MIT License (see [LICENSE](LICENSE)).
