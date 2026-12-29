# Agent Instructions

## Project Overview

Agregado is a single-user Go service that enriches and scores Articles, groups them into Stories, builds the daily Digest and its Edition, and serves a tailnet-only reading PWA; Miniflux, n8n and the Bridge do the rest.

## How work happens

The agent writes, tests and commits all code; the owner decides what gets built and reviews the result. GitHub Issues is the live roadmap. `docs/ROADMAP-ARCHIVE.md` is frozen history (Phases 1–18): read it for why something was built, never for what to do next.

## Commands

- `make check`: the repo's green/red verdict. Runs `gofmt -l`, `go vet`, golangci-lint (`.golangci.yml`), `go test ./...`, the n8n `node --test` suite and the email-worker vitest suite. A Stop hook (`.claude/settings.json` → `scripts/stop-gate.sh`) runs it, so a turn cannot end while it is red; it asks for `make tools` (the one-off golangci-lint build and `npm ci`) in a cold worktree, and skips with a warning when go, gofmt, node, npm or make is missing. `make -k check` runs every step instead of stopping at the first failure. CI (`.github/workflows/ci.yml`) runs `make -k check` on every PR and push, and the deploy runs only after it passes on main.
- Single steps: `make fmt-check`, `make vet`, `make lint`, `make test`, `make test-n8n`, `make test-worker`.
- `make dev-safe`: boot a seeded Agregado offline at http://localhost:8080, no `.env` or credentials needed (fake models, own throwaway database; README "Development Setup"). `DEV_SAFE_HTTP_PORT` / `DEV_SAFE_DB_PORT` / `DEV_SAFE_KARAKEEP_PORT` when 8080 / 5432 / 18092 are taken, as on the home server. `make dev-safe-down` removes its database. `.claude/launch.json` starts it on 18081 / 15433, clear of production and of `make e2e`.
- `make e2e`: Playwright smoke tests of the seeded PWA, then the offline pipeline test (an Article posted as n8n does, through enrichment and a Story to the Edition and the Digest HTML; README "Browser smoke tests"). It is the default pipeline check; `n8n/scripts/verify-ingest.sh` hits production, so run it only to verify a deploy. Boots dev-safe on its own project and ports (18080 / 15432, `agregado-e2e`), runs `e2e/` with traces off, fails on any off-host request, then tears the stack down. Needs Docker and Node, so it is not in `make check`; CI runs it as its own job, **E2E (Playwright)**, and uploads the HTML report and failure screenshots as the `playwright-report` artifact when it fails. Run it after touching `internal/pwa`, its templates or static files. `make e2e ARGS=--update-snapshots` rewrites the digest-preview aria snapshot.
- `make test-integration`: the integration tier (ADR-0016), the `integration`-tagged tests of the migrations and the repository SQL against a throwaway pgvector/Postgres 16 container. Needs Docker, so it is not in `make check`; CI runs it as its own job. Run it after touching `migrations/` or `internal/storage`.
- `make dev`: run the service (`make dev-deps` starts its compose dependencies).
- `make build`: build `bin/agregado`.
- `make digest-preview`: render the Digest email from fixtures into `preview.html`.
- `make migrate-up` / `make migrate-down`: apply or roll back `migrations/` against `POSTGRESQL_URL`.
- `make experiment-test`: the evals harness's unit tests (not part of `make check`).

---

## Agent skills

### Issue tracker

Issues live in GitHub Issues (`ffrt-labs/agregado`). See `docs/agents/issue-tracker.md`.

### Triage labels

Default label vocabulary (needs-triage, needs-info, ready-for-agent, ready-for-human, wontfix). See `docs/agents/triage-labels.md`.

### Domain docs

Single-context: one `CONTEXT.md` + `docs/adr/` at the repo root. See `docs/agents/domain.md`.
