# gorage — run `make help` for the list of targets.

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)
GO      := CGO_ENABLED=0 go
BIN     := bin/gorage

# Local database (deploy/compose). Override PG_PORT if 5432 is taken.
PG_PORT     ?= 5432
PG_PASSWORD ?= gorage-dev
DB_DSN      ?= postgres://gorage:$(PG_PASSWORD)@127.0.0.1:$(PG_PORT)/gorage?sslmode=disable
COMPOSE     := PG_PORT=$(PG_PORT) PG_PASSWORD=$(PG_PASSWORD) docker compose -f deploy/compose/compose.yaml

.DEFAULT_GOAL := help
.PHONY: help build web run dev db db-down migrate dev-seed check fmt-check vet test test-race test-int web-test lint vuln docker docker-smoke compose-smoke

help: ## Show this help
	@awk 'BEGIN {FS = ":.*?## "} /^[a-zA-Z0-9_-]+:.*?## / {printf "  \033[36m%-12s\033[0m %s\n", $$1, $$2}' $(MAKEFILE_LIST)

## --- Build and run

build: ## Build the server binary into bin/
	$(GO) build -trimpath -ldflags '$(LDFLAGS)' -o $(BIN) ./cmd/gorage

# Reinstall node modules only when the lockfile changes.
web/node_modules/.package-lock.json: web/package.json web/package-lock.json
	cd web && npm ci --no-audit --no-fund
	@touch $@

web: web/node_modules/.package-lock.json ## Build the SPA into internal/webui/dist (embedded by the next Go build)
	cd web && npm run build

DEV_FLAGS := --config deploy/dev/gorage.yaml

run: web build ## Build the SPA and the binary, run with --dev on :8080 (needs `make db`)
	@# @-prefixed so that make does not echo the DSN.
	@GORAGE_DB_DSN='$(DB_DSN)' ./$(BIN) $(DEV_FLAGS) serve

dev: build web/node_modules/.package-lock.json ## Go server with --dev + Vite with hot reload; open http://localhost:5173 (needs `make db`)
	@GORAGE_DB_DSN='$(DB_DSN)' ./$(BIN) $(DEV_FLAGS) serve & pid=$$!; \
	trap 'kill $$pid 2>/dev/null; wait $$pid' EXIT INT TERM; \
	cd web && npm run dev

## --- Local database

db: ## Start local Postgres 17 in docker compose and wait until it is healthy
	$(COMPOSE) up -d --wait

db-down: ## Stop local Postgres (data is kept in the named volume)
	$(COMPOSE) down

migrate: build ## Apply migrations to the local database
	@GORAGE_DB_DSN='$(DB_DSN)' ./$(BIN) migrate up

dev-seed: build ## Apply migrations and load deploy/dev seed data (idempotent; needs `make db`)
	@GORAGE_DB_DSN='$(DB_DSN)' ./$(BIN) $(DEV_FLAGS) dev seed

## --- Quality

check: fmt-check vet test ## gofmt + go vet + unit tests

fmt-check:
	@out=$$(gofmt -l $$(git ls-files --cached --others --exclude-standard '*.go')); \
	if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi

vet:
	go vet ./...
	go vet -tags integration ./...

test: ## Unit tests
	go test ./...

test-race: ## Unit tests with the race detector
	CGO_ENABLED=1 go test -race ./...

test-int: ## Integration tests (needs Docker for testcontainers)
	go test -tags integration -count=1 ./...

web-test: web/node_modules/.package-lock.json ## SPA type check and unit tests (vitest)
	cd web && npm run typecheck && npm test

lint: ## golangci-lint (unit and integration build tags)
	go tool golangci-lint run ./...
	go tool golangci-lint run --build-tags integration ./...

vuln: ## govulncheck
	go tool govulncheck ./...

## --- Packaging

IMAGE    ?= gorage:$(VERSION)
# Empty = the platform of the local Docker; e.g. PLATFORM=linux/amd64 for a cluster.
PLATFORM ?=

docker: ## Build the container image (IMAGE=..., PLATFORM=linux/amd64)
	docker build $(if $(PLATFORM),--platform $(PLATFORM)) --build-arg VERSION='$(VERSION)' -t '$(IMAGE)' .

docker-smoke: ## Check that IMAGE starts hardened, serves the SPA and stops cleanly (needs Docker)
	./scripts/docker-smoke.sh '$(IMAGE)'

compose-smoke: ## Check examples/compose with IMAGE: HTTPS, backup, restore (needs Docker)
	./scripts/compose-smoke.sh '$(IMAGE)'
