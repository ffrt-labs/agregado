# Agregado

A single-user service that enriches and scores Articles, builds the daily
Digest, and serves the PWA where each day's Edition is read, for a personal
reading workflow.

## Overview

Agregado started as a newsletter/RSS aggregator built to learn pub/sub
patterns. After the pivot ([#48](https://github.com/ffrt-labs/agregado/issues/48))
and the removal of the superseded system ([#85](https://github.com/ffrt-labs/agregado/issues/85)),
it is one component of a larger Reader workflow:

- **Miniflux** fetches, dedupes and stores every Source (ADR-0006).
- **The Bridge** (Resend, n8n and a Cloudflare Worker in `email-worker/`) turns
  newsletters into private Atom feeds that Miniflux polls (ADR-0007).
- **n8n** orchestrates: it calls Agregado's private API for each new entry,
  asks it for the daily Digest, and sends that Digest by email (`n8n/`).
- **Agregado** fetches and extracts readable text, summarizes, tags and scores
  each Article against `PREFERENCES.md`, and keeps a content-free Article
  Index. It builds immutable Digest artifacts and records Opens and explicit
  votes.
- **The PWA** (`internal/pwa`, ADR-0013) is Agregado's reading surface: the
  current Edition, each Article's page (which records the Open and takes
  Votes), and Settings for Source types and the PREFERENCES.md editor
  (ADR-0015). It is server-rendered Go with a web app manifest and a service
  worker, so it installs on a phone and the current Edition reads offline.

Agregado has no message broker, no RSS poller, no mail sending, no scheduler
and no accounts. The Digest email stays the only push. Agregado, PWA
included, is reachable only inside the tailnet (ADR-0008).

## Tech Stack

| Component | Technology |
|-----------|------------|
| Backend | Go (chi router) |
| Database | PostgreSQL (golang-migrate migrations) |
| AI Inference | Cloudflare Workers AI |
| Prompt management and tracing | Langfuse (optional) |
| Orchestration | n8n (separate deployment; workflows in `n8n/`) |
| Deployment | Docker Compose behind the homelab-edge Caddy proxy |

---

## HTTP surface

| Route | Caller | Protection |
|-------|--------|------------|
| `POST /api/private/articles/enrich` | n8n | `X-Enrichment-Secret` |
| `POST /api/private/digests`, `POST /api/private/digests/{date}` | n8n | `X-Enrichment-Secret` |
| `GET /api/private/preferences/signals` | n8n | `X-Enrichment-Secret` |
| `GET`/`PUT /api/private/preferences`, `POST /api/private/preferences/regenerate` | n8n | `X-Enrichment-Secret` |
| `GET /` | PWA | the current Edition (the newest Digest) |
| `GET /articles/{id}`, `POST /articles/{id}/vote` | Digest link, PWA | Article page: records the first Open (not on a service-worker pre-cache); the Vote |
| `GET /settings`, `POST /settings/...` | PWA | Source types, PREFERENCES.md editor, versions and restore |
| `GET /manifest.webmanifest`, `GET /sw.js`, `GET /static/*` | PWA | none |
| `GET /r/{id}` | older Digests' links | records the first Open, then redirects |
| `GET /f/{id}/{up\|down}` | Digest link | records or replaces the explicit vote |
| `GET /health`, `GET /health/db` | operator | none |

All of it sits behind the tailnet. The PWA has no accounts; its POSTs are
refused unless they come from its own origin. See [the Article Index API](docs/article-index-api.md)
and [the architecture overview](docs/architecture/agregado.md).

---

## Getting Started

### Prerequisites

- Go 1.25+
- Docker & Docker Compose
- Make (optional)

### Development Setup

```bash
# Start PostgreSQL (Adminer: docker compose --profile dev up adminer)
make dev-deps

# Run database migrations
make migrate-up

# Start the application
make dev
```

### Production

`docker compose --profile prod up -d agregado` builds and starts the app. The
deploy workflow (`.github/workflows/deploy.yml`) does this on the home server.
The external `edge` and `langfuse-ingest` Docker networks must already exist.

### Operator steps for the PWA (#252)

These need a person; nothing in the deploy does them.

1. **Deploy Agregado before re-importing the n8n workflows.** Migration
   `000028_source_types` runs with the deploy. n8n then starts sending
   `source_id`, which Agregado already accepts.
2. **Miniflux key.** Create an API key in Miniflux (Settings > API Keys) for
   Agregado and save it as the `AGREGADO_MINIFLUX_API_KEY` repository secret.
   `MINIFLUX_URL` is the variable the Newsletters app already uses. Without
   the key, Settings lists only Sources already typed.
3. **n8n.** Re-import `n8n/workflows/article-enrichment.json` (sends
   `source_id`) and `n8n/workflows/preferences-sync.json` (now only
   regenerates). Delete the Google Drive OAuth2 credential and the
   `PREFERENCES_DOC_ID` variable.
4. **Import the Google Doc once.** Open the Doc, copy its Markdown, paste it
   into Settings > PREFERENCES.md and save. (If the last nightly run before
   step 3 already stored it, Settings shows it and there is nothing to do.)
   After that, nothing reads or writes the Doc.
5. **Type the Sources** in Settings. Untyped Sources are judged as Voices.
6. **Install on the phone.** Open `https://agregado.felipefreitas.dev` on a
   tailnet device, use "Add to Home Screen", open the Edition once online,
   then check it opens in airplane mode.

Live checks that tests can't cover (ADR-0002): `migrate up` and `migrate
down 1` for 000028; a Digest link opens the Article page and sets
`opened_at` once; a Vote on the page updates `article_index_feedback`; a
Source type survives a reload; saving and restoring a profile adds
`preference_profiles` rows; a nightly regenerate run notifies with the
change.

The Go code in pull requests is checked by `.github/workflows/ci.yml` (`go build`,
`go vet`, `go test` on a GitHub-hosted runner; `evals/` and `email-worker/` are
not covered); its job, **Go build, vet and test**, is
the status check to require in branch protection.

---

## Observability

Agregado is a telemetry **producer**: every diagnostic is a structured record
emitted as **JSON on stdout**. Where those logs end up is a collector's problem —
the app ships no agent and stores no logs itself.

| Variable | Default | Values |
|----------|---------|--------|
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` — anything unrecognized falls back to `info` |
| `LOG_FORMAT` | `json` | `json` for the deploy, `text` for readable local development |

```bash
# readable lines while developing
LOG_FORMAT=text LOG_LEVEL=debug make dev

# what the deploy emits
{"time":"...","level":"INFO","msg":"agregado starting","component":"main","http_port":"8080"}
```

Every record carries a `component` field (for example `main`, `api`,
`articleindex`, `digestartifact`, `preferences`, `ai`, `langfuse`) —
deliberately low-cardinality, so it can become a log-store label.
High-cardinality identifiers like `article_id` and `url` are line fields,
never labels.

Failures surface at `ERROR` or `WARN` the moment they happen. Startup logs a
short list of non-sensitive fields; the `Config` struct is never serialized, so
the database password and Cloudflare API token stay out of the log stream.

See [F17 in the PRD](docs/PRD.md) for the design decisions behind this.

---

## Project Structure

```
agregado/
├── cmd/
│   ├── agregado/              # The HTTP service
│   ├── digest-preview/        # Render the Digest email from fixture data
│   ├── migrate-ownership/     # One-shot legacy-to-Article-Index migration (#83)
│   └── seed-langfuse-prompts/ # Seed the managed prompts into Langfuse
├── internal/
│   ├── ai/                # AI provider interface + Cloudflare implementation
│   ├── api/               # Router, Open redirect, explicit votes
│   ├── articleindex/      # Enrichment pipeline and Article Index API
│   ├── digestartifact/    # Digest selection, rendering and storage API
│   ├── preferences/       # Stored PREFERENCES.md versions and regeneration
│   ├── preferenceexport/  # Preference signal export and Open recording
│   ├── ingestion/fetch/   # Article fetcher + readable-text extraction
│   ├── logging/           # slog setup — the single logging seam
│   ├── langfuse/, telemetry/ # Prompt serving, tracing and scores
│   └── storage/           # PostgreSQL repositories
├── email-worker/          # The Bridge's Cloudflare Worker (feeds, permalinks)
├── n8n/                   # n8n workflows, their sources and tests
├── evals/                 # Python Langfuse experiment harness (see evals/README.md)
├── migrations/            # Database migrations (golang-migrate)
└── docs/                  # PRD, ADRs, architecture, runbooks, study log
```

Some legacy code is still in the tree with no production caller, such as
`internal/ingestion/email` (the old newsletter parser) and `internal/digest`
(the old Digest generator).

---

## Documentation

- [Product Requirements (PRD)](docs/PRD.md) — Original feature specifications; many describe removed parts (see its current-state note)
- [Issues](https://github.com/ffrt-labs/agregado/issues) — Live roadmap; what's actually being worked on
- [ADRs](docs/adr/) — Architectural decisions, including deliberate non-goals
- [Roadmap Archive](docs/ROADMAP-ARCHIVE.md) — Frozen history of Phases 1–18
- [Prompt experiments](evals/README.md) — `make experiment`: run a Langfuse prompt label against a dataset before promoting it

## Learning Goals

1. **Pub/Sub patterns** — Message queues, exchanges, consumers, dead-letter
   queues (the RabbitMQ layer that taught these was removed in #85)
2. **Go concurrency** — Goroutines, channels, graceful shutdown
3. **Database design** — Migrations, indexes, full-text search, upsert patterns
4. **API design** — RESTful patterns, shared-secret private APIs
5. **AI integration** — Provider interfaces, prompt engineering, feedback loops
6. **DevOps basics** — Docker, health checks, Cloudflare Workers

## License

MIT
