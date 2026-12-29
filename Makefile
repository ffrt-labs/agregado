-include .env
export

.PHONY: check fmt-check vet lint test test-integration test-n8n test-worker dev-deps dev-deps-down dev bridge-admin build migrate-up migrate-down migrate-ownership migrate-ownership-apply legacy-dump seed-langfuse-prompts experiment experiment-test seed dev-safe dev-safe-down e2e digest-preview story-check outlet-stats

# The one green/red verdict for the repo (#268). The Claude Code Stop hook in
# .claude/settings.json runs it, so a turn cannot end while it is red. Stops at
# the first failing step; `make -k check` runs every step.
check: fmt-check vet lint test test-n8n test-worker

# gofmt's own failure (missing, or a file it cannot parse) fails the step.
fmt-check:
	@out="$$(gofmt -l .)" || { echo "fmt-check: gofmt failed (is it on PATH?)"; exit 1; }; if [ -n "$$out" ]; then echo "gofmt: these files need gofmt -w:"; echo "$$out"; exit 1; fi

vet:
	go vet ./...

# golangci-lint is pinned and built into bin/ by `make tools` (or on first
# use), so a fresh worktree needs only Go and later runs stay offline. v2.12 is the last line
# that builds with go 1.25; newer ones need a 1.26 toolchain.
GOLANGCI_LINT_VERSION := v2.12.2
GOLANGCI_LINT := bin/golangci-lint-$(GOLANGCI_LINT_VERSION)
$(GOLANGCI_LINT):
	GOBIN="$(CURDIR)/bin" go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)
	mv bin/golangci-lint $@

lint: $(GOLANGCI_LINT)
	$(GOLANGCI_LINT) run ./...

test:
	go test ./...

# The integration tier (ADR-0016): migrations up/down and the repository SQL
# against a throwaway pgvector/Postgres 16 container (testcontainers, random
# host port). Needs Docker, so it is not part of `make check`; CI runs it as
# its own job. The build tag keeps `go test ./...` Docker-free.
test-integration:
	go test -tags integration -count=1 ./...

test-n8n: n8n/node_modules
	cd n8n && npm test

test-worker: email-worker/node_modules
	cd email-worker && npm test

# A cold worktree's one-off setup for `make check`: the pinned golangci-lint
# and the n8n and email-worker dependencies. It needs the network and takes a
# few minutes, so the Stop hook (scripts/stop-gate.sh) asks for it rather than
# running it inside its timeout. `make -q tools` answers whether it is done.
tools: $(GOLANGCI_LINT) n8n/node_modules email-worker/node_modules

n8n/node_modules email-worker/node_modules:
	cd $(@D) && npm ci --no-audit --no-fund

dev-deps:
	docker-compose up -d

dev-deps-down:
	docker-compose down -v

dev:
	go run ./cmd/agregado

# The Newsletters app (cmd/bridge-admin). Needs the BRIDGE_* / MINIFLUX_* vars
# from .env.example; it does not use the database.
bridge-admin:
	go run ./cmd/bridge-admin

build:
	go build -o bin/agregado ./cmd/agregado

migrate-up:
	migrate -database ${POSTGRESQL_URL} -path migrations up

migrate-down:
	migrate -database ${POSTGRESQL_URL} -path migrations down

# Ownership-based migration (issue #83). Dry run by default; see
# docs/runbooks/legacy-postgres-cutover.md.
migrate-ownership:
	go run ./cmd/migrate-ownership

migrate-ownership-apply:
	go run ./cmd/migrate-ownership -apply

# Idempotent: creates each Langfuse-managed prompt's v1 only if absent (#201).
seed-langfuse-prompts:
	go run ./cmd/seed-langfuse-prompts

# Langfuse experiment (#206): run a prompt label against a dataset, e.g.
#   make experiment LABEL=staging ITEMS=5 [DATASET=score-golden] [OPERATION=preference_score]
# ITEMS is required: every item spends Workers AI neurons. Run after the
# 08:00 Digest. See evals/README.md. LANGFUSE_EVAL_BASE_URL overrides the
# docker-network LANGFUSE_BASE_URL for runs from outside that network.
experiment:
	cd evals && LANGFUSE_BASE_URL="$(or $(LANGFUSE_EVAL_BASE_URL),$(LANGFUSE_BASE_URL))" \
		uv run python -m agregado_evals \
		--operation "$(or $(OPERATION),preference_score)" \
		--dataset "$(or $(DATASET),score-golden)" \
		--label "$(LABEL)" --max-items="$(ITEMS)"

# The harness's evaluator unit tests; no network.
experiment-test:
	cd evals && uv run pytest -q

# Fills the local database through the running local Agregado on the fake
# provider (#271): Sources, Articles, Stories, feedback and today's Edition.
# Idempotent; refuses a non-local database or a real model route. See README
# "Seed data". DATE=YYYY-MM-DD builds that day's Edition instead.
seed:
	go run ./cmd/seed $(if $(DATE),-date $(DATE))

# Boots Agregado offline from a fresh worktree, no .env needed (#272):
# docker-compose.dev.yml's database, migrations, the app on the fake provider
# from dev-safe.env, then the seed; serves http://localhost:8080 until Ctrl-C.
# DEV_SAFE_HTTP_PORT / DEV_SAFE_DB_PORT pick other ports. See README
# "Development Setup".
dev-safe:
	scripts/dev-safe.sh

# Playwright smoke tests of the PWA (#274): boots dev-safe on its own compose
# project and ports (E2E_HTTP_PORT 18080, E2E_DB_PORT 15432,
# E2E_KARAKEEP_PORT 18090, E2E_PROJECT agregado-e2e; refuses taken ones), runs e2e/ with traces off, then removes
# the stack. Needs Docker and Node, so it is not part of `make check`.
# ARGS go to `playwright test`, e.g. ARGS=--update-snapshots.
e2e:
	scripts/e2e.sh $(ARGS)

# Removes dev-safe's database and its volume.
dev-safe-down:
	docker compose -f docker-compose.dev.yml -p $(or $(DEV_SAFE_PROJECT),agregado-dev-safe) down -v

# Renders the Digest email from fixture data (#212); open preview.html in a
# browser. EMPTY=1 renders the empty Digest.
digest-preview:
	go run ./cmd/digest-preview $(if $(EMPTY),-empty) > preview.html

# Live check of same-event matching (#253): embeds and judges the acceptance
# pairs (German/English one event; two announcements by one company) with the
# AI_* routes in .env. Spends a few neurons/tokens; no database.
story-check:
	go run ./cmd/story-check

# Stories and Headlines per Digest over the last DAYS days (#255), read-only,
# on the production database container. Run before and after adding Outlets.
DAYS ?= 14
outlet-stats:
	docker exec -i agregado-db sh -c 'psql -U "$$POSTGRES_USER" -v days=$(DAYS) "$$POSTGRES_DB"' < scripts/outlet-stats.sql

# Final cold dump of the old Postgres, with a restore check. Run last.
legacy-dump:
	scripts/legacy-postgres-dump.sh ./backups
