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
| AI Inference | Workers AI by default; OpenRouter, Anthropic or any OpenAI-compatible endpoint per operation, by config |
| Stories | pgvector embeddings plus a same-event model call (ADR-0014) |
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
| `GET /stories/{id}`, `POST /stories/{id}/vote` | Digest link, PWA | Story page: records the Story's first Open; its one Vote |
| `GET /stories/{id}/vote/{up\|down}` | Digest link | records or replaces the Story's Vote, then shows the page |
| `GET /settings`, `POST /settings/...` | PWA | Source types, minimum Coverage for a Story, PREFERENCES.md editor, versions and restore |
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

### Model providers (#253)

Every model call is routed by operation. A route is `provider:model`,
optionally `|provider:model` for a fallback that is used only when the primary
answers with a rate limit or a used-up quota (HTTP 429, Anthropic's 529,
Workers AI error 4006). A bare model id is Workers AI's, so an existing
`AI_MODEL` keeps working.

| Variable | Use |
|---|---|
| `AI_MODEL` | default route of every chat operation |
| `AI_EMBEDDING_MODEL` | embedding route for Stories, default `@cf/baai/bge-m3` (multilingual) |
| `AI_OPERATION_MODELS` | per-operation overrides, `op=route;op=route`; operations: `article_summary`, `categorize`, `preference_score`, `digest_select`, `preference_regenerate`, `same_event`, `roundup_split`, `embedding` |
| `OPENROUTER_API_KEY` | enables `openrouter:` |
| `ANTHROPIC_API_KEY` | enables `anthropic:` (chat only, no embeddings) |
| `OPENAI_BASE_URL`, `OPENAI_API_KEY` | enables `openai:` for any OpenAI-compatible endpoint |

Boot fails if a route names a provider whose key is blank. Example, keeping
Workers AI's free tier and spilling to OpenRouter when it runs out:

```env
AI_MODEL=@cf/google/gemma-4-26b-a4b-it|openrouter:google/gemma-3-27b-it
AI_OPERATION_MODELS=same_event=@cf/google/gemma-4-26b-a4b-it|openrouter:google/gemma-3-27b-it
OPENROUTER_API_KEY=sk-or-...
```

Calls stay frugal where the provider allows it: answer-sized `max_tokens`,
and reasoning off (Workers AI's chat template, OpenRouter's `reasoning`).
The `ai: usage` log names the provider and model that served; neurons are
estimated for Workers AI only. In production the keys are repository
secrets and the routes repository variables (`deploy.yml`).

**Embeddings and switching models.** Vectors from different models are not
comparable, so each Article's embedding is stored with the model that made it
(`article_embeddings.model`, e.g. `cloudflare:@cf/baai/bge-m3`), and matching
compares only vectors of the current model. Changing `AI_EMBEDDING_MODEL`
therefore starts a fresh space: Articles embedded before the change are no
longer anyone's neighbours, so Stories form only among newer Articles until
the old ones age out of the 72h window (or are re-embedded; there is no
re-embed command yet). An embedding fallback has the same effect for the
Articles it serves, so prefer the same model at another provider (e.g.
`openrouter:baai/bge-m3`) or none.

### Operator steps for Stories and pgvector (#253)

These need a person, and the image swap must be supervised.

1. **Back up before the deploy that carries this change.** Merging it makes
   the deploy recreate the `db` container from `pgvector/pgvector:pg16`
   (Debian, glibc) on the volume `postgres:16-alpine` (musl) initialised.
   The data directory is compatible (same major), but text collation differs,
   so text indexes (`article_index.canonical_url`, `digest_artifacts`, ...) may
   be mis-ordered until rebuilt:

   ```bash
   docker exec agregado-db pg_dump -U "$DATABASE_USER" -Fc "$DATABASE_DB" > agregado-$(date +%F).dump
   ```

2. **After the deploy, rebuild indexes and check the extension:**

   ```bash
   docker exec -it agregado-db psql -U "$DATABASE_USER" "$DATABASE_DB"
   SELECT datcollate, datctype FROM pg_database WHERE datname = current_database();
   REINDEX DATABASE agregado;   -- your DATABASE_DB
   SELECT extversion FROM pg_extension WHERE extname = 'vector';
   ```

   Migration `000029_stories` runs `CREATE EXTENSION IF NOT EXISTS vector`,
   which needs a superuser or the database owner. `POSTGRES_USER` of the
   official image is a superuser. If the deploy's migrate step fails on it,
   run `CREATE EXTENSION vector;` as a superuser and re-run the deploy. If
   anything is wrong, stop the stack, put `postgres:16-alpine` back and
   restore the dump (`pg_restore --clean -d "$DATABASE_DB"`); `migrate down 1`
   drops the Story tables and the extension.
   Locally: `make dev-deps-down && make dev-deps` gives a fresh pgvector volume.
3. **Seed the new prompt:** `make seed-langfuse-prompts` creates
   `agregado/same_event` v1 in Langfuse (it only creates absent prompts).
4. **Type Sources** as Outlets or Roundups in Settings. Every Article is
   embedded, but only Outlets' and Roundups' Articles are matched; untyped
   Sources are Voices, so nothing forms a Story until Sources are typed.
5. **Check matching live:** `make story-check` embeds and judges the
   acceptance pairs (a German and an English report of one event; two
   announcements by one company) with the configured routes. To check real
   Articles, subscribe a German Outlet and look for a Story with it in the
   PWA after the next Digest.
6. **Budget.** Each new Article costs one embedding (bge-m3: about 1,075
   neurons per million tokens, so a few neurons) and up to `STORY_NEIGHBOURS`
   (5) same-event calls against recent Outlet/Roundup neighbours within
   `STORY_MAX_DISTANCE` (0.45). Watch `ai: usage` with `operation=same_event`;
   if Workers AI's free tier runs out, route `same_event` (or everything) to a
   fallback as above.

Live checks that tests can't cover (ADR-0002): `migrate up`/`migrate down 1`
for 000029; an enriched Article gets an `article_embeddings` row with its
model; two Outlets' reports of one event share a `story_articles` story; a
Digest shows a Story item with "Covered by N Sources"; its page records
`stories.opened_at` once and a Vote writes `story_feedback`; Settings' minimum
Coverage writes `settings`; `GET /api/private/preferences/signals` lists the
Story once.

### Operator steps for Roundups (#254)

An issue from a Source typed **Roundup** is split during Enrichment into its
items, one Article each: one `roundup_split` call reads the issue (Bridge
content converted to Markdown so links survive, up to 60,000 characters) and
returns each item's title, blurb and link. Each item is keyed
`<issue URL>#<n>`, enriched from its blurb like any Article (summary,
categorize, preference score, embedding, Stories), and records the URL it
links to, without `utm_*` and similar tracking parameters. A link the issue
does not contain is dropped. An item whose link is an Outlet's or Roundup's
Article already in the Index joins that Article's Story with no same-event
call. The issue row (`kind = 'roundup_issue'`) is only the split's claim: it
has no Score and never reaches a Digest, a Story or preference evidence.

These need a person:

1. **Seed the new prompt:** `make seed-langfuse-prompts` creates
   `agregado/roundup_split` v1 in Langfuse (it only creates absent prompts).
2. **Type Roundup Sources** (TLDR, Hacker Newsletter, ...) as Roundup in the
   PWA's Settings. Issues that arrived before stay single Articles; only
   issues enriched after the type is set are split. A newsletter that is one
   author's essay stays a Voice and is still one Article per issue.
3. **Budget.** A split issue costs one `roundup_split` call (the whole issue
   in, up to 8,192 tokens out) plus, per item, the calls of one Article:
   `article_summary`, `categorize`, `preference_score`, one embedding and the
   same-event calls (none for an item whose link matched). A 20-item TLDR
   issue is about 60 chat calls. Watch `ai: usage` with
   `operation=roundup_split`; route it, or the per-item operations, to a
   fallback with `AI_OPERATION_MODELS` if Workers AI's free tier runs out.
   An item whose calls fail stays `failed` and is not retried: the issue is
   already claimed, so a re-delivery never splits it again.
4. **Click-tracking links.** Links behind a newsletter's redirect wrapper
   (e.g. `tracking.tldrnewsletter.com/CL0/...`) are stored as they are and
   are not followed, so such an item never matches an Outlet's Article by its
   link; it can still join the Story through the embedding and same-event
   path.

Live checks that tests can't cover (ADR-0002): `migrate up`/`migrate down 1`
for 000030 (down deletes the issue rows and keeps the items as plain
Articles); type a TLDR or Hacker Newsletter Source as Roundup and let the
Bridge deliver an issue: `SELECT kind, position, links_to, score FROM
article_index WHERE parent_id = '<issue id>' ORDER BY position` lists one row
per item, the issue row is `complete` with no score, and a re-delivered entry
(`POST /api/private/articles/enrich` again with the same `canonical_url`)
answers `created: false` with no new rows; an item's Article page and `/r/{id}`
lead to its link; an item linking to an Outlet's Article in a Story raises
that Story's "Covered by N Sources" by one, and the Story page lists the
Roundup under "Also covered by".

### Operator steps for Headlines and Skipped (#255)

The Digest now has two sections. **Headlines** are the Stories with Coverage
of at least 3 that are not Skipped, highest Coverage first, at most 2 per tag
and 5 in all, with no padding on quiet days. **For you** is picked as before,
from everything else. A Headline whose Score meets `DIGEST_MIN_SCORE` is
marked "matches your interests" (it would have qualified for For you; the
`digest_select` call never sees Headlines). The `preference_score` call also
returns `skipped`, true when the Article is on a topic under "Topics I skip",
stored in `article_index.skipped` (migration `000031`; older rows read
false and are not rescored). A Story is Skipped when more than half its
Articles are.

These need a person:

1. **Promote the new `preference_score` prompt in Langfuse at the deploy.**
   The prompt lives in Langfuse (ADR-0011); `make seed-langfuse-prompts`
   only creates absent prompts, so it does not update this one. Create a new
   version of `agregado/preference_score` whose system prompt asks for
   `{"score":n,"skipped":true|false}` (the in-code default,
   `DefaultPrompts[OpPreferenceScore]` in `internal/ai/prompts.go`, is the
   wording to copy; keep the user template and its `{{preferences}}`,
   `{{title}}`, `{{content}}` variables) and give it the `production` label.
   The parser accepts both the old bare digit and the new JSON, so the order
   of deploy and promotion does not matter. Until the new version is live,
   every Article reads not Skipped, so a widely covered Story on a skipped
   topic can still be a Headline.
2. **Check it with the evals harness** before promoting, if you like:
   `make experiment` runs the dataset against a prompt version. Label some
   `score-golden` items `{"score": n, "skipped": true|false}` to get the
   `skipped_agrees` score; items labelled with a bare Score still get
   `score_agrees` (`evals/README.md`).
3. **Settings.** The PWA's Settings has a Headlines section: minimum
   Coverage (default 3), size (default 5) and the per-tag cap (default 2).
4. **Add Outlets** for the tags you want Headlines from, measuring before and
   after with `make outlet-stats`: see
   [`docs/runbooks/add-outlets.md`](docs/runbooks/add-outlets.md) (a reviewed
   list from Kite's feeds, and a Miniflux OPML). Post the numbers on #255.

Live checks that tests can't cover (ADR-0002): `migrate up`/`migrate down 1`
for 000031; after the prompt is promoted, an Article on a skipped topic gets
`skipped = true` and a `preference_score` generation answers JSON; a Digest
with a Coverage-3 Story shows it under Headlines in the email and the PWA's
Edition, and not again under For you; Settings' Headlines values write the
`headlines_*` keys of `settings` and change the next Digest;
`GET /api/private/preferences/signals` shows a Headline Story with
`"section": "Headlines"`; `make outlet-stats` prints one row per Digest.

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
│   ├── seed-langfuse-prompts/ # Seed the managed prompts into Langfuse
│   └── story-check/       # Live check of same-event matching (make story-check)
├── internal/
│   ├── ai/                # Model calls, routed per operation across providers
│   ├── api/               # Router, Open redirect, explicit votes
│   ├── articleindex/      # Enrichment pipeline and Article Index API
│   ├── digestartifact/    # Digest selection, rendering and storage API
│   ├── stories/           # Stories: embedding, same-event matching, Coverage rules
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
