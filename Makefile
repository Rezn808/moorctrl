.PHONY: help dev-server dev-admin build server-build admin-build test test-integration up down logs clean

## help: list available targets
help:
	@grep -E '^## ' $(MAKEFILE_LIST) | sed 's/^## //'

## dev-server: run the Go API server locally (reads server/.env if present)
dev-server:
	cd server && go run .

## dev-admin: run the admin console in development mode on :3000
dev-admin:
	cd admin && npm run dev

## build: build the server binary and the admin production bundle
build: server-build admin-build

## server-build: compile the Go server to server/bin/moorctl
server-build:
	cd server && go build -o bin/moorctl .

## admin-build: build the Next.js admin console
admin-build:
	cd admin && npm run build

## test: run Go unit tests (database integration tests are skipped)
test:
	cd server && go test ./...

## test-integration: run all Go tests, including database integration tests
test-integration:
	cd server && MOORCTL_TEST_DATABASE_URL="$${MOORCTL_TEST_DATABASE_URL:-postgres://moorctl:moorctl@localhost:5432/moorctl_test?sslmode=disable}" go test ./... -count=1

## up: start the full stack with Docker Compose
up:
	docker compose up --build

## down: stop the Docker Compose stack
down:
	docker compose down

## logs: follow Docker Compose logs
logs:
	docker compose logs -f

## clean: remove build artifacts
clean:
	rm -rf server/bin admin/.next
