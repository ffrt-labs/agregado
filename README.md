# Agregado

**Rise above the noise.**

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
  current Edition and past ones with search, each Article's page (which records the Open and takes
  Votes), Coming Up, and Settings for Source types and the PREFERENCES.md editor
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
| Stories | pgvector embeddings plus a story-match model call (ADR-0014) |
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
| `GET /api/private/goals` | none yet | `X-Enrichment-Secret` |
| `POST /api/private/evening/notification`, `POST /api/private/evening/notification/{evening}/sent` | n8n, every 5 minutes | `X-Enrichment-Secret`; the first says yes once a day at most to the morning message and once to its reminder, and each time has up to three Bookmarks matched to the Goals in the background; the second records that it went out |
| `GET /` | PWA | the current Edition (the newest Digest) |
| `GET /editions`, `GET /e/{date}` | PWA | past Editions by date, each rendered from its stored selection like today's |
| `GET /search?q=` | PWA | search past Editions' Stories and Articles (never Bookmarks); records no Open |
| `GET /coming-up` | PWA | the Happenings still ahead, live: by day, then runs still going, then date unclear; each links to its own page and records no Open |
| `GET /evening` | PWA | the day's Evening Set ("To Read"), one item at a time (ADR-0019), Bookmarks first and then at most two Discoveries: built when first asked for from 08:15 Berlin, just after the Digest, then frozen until 08:15 the next day; reads offline after one visit; records no Open |
| `POST /evening/{date}/{position}/{done\|skip\|open}` | PWA | what was done with an item of that evening's set; safe to repeat, and kept in the browser to send later when offline. Done archives the Bookmark in Karakeep |
| `GET`/`POST /evening/{date}/{position}/takeaway` | PWA | the Takeaway of a finished Bookmark that matched a Goal: the question on its own page, for a reader without script, and the answer; safe to repeat and kept offline like the actions |
| `GET /articles/{id}`, `POST /articles/{id}/vote` | Digest link, PWA | Article page: records the first Open (not on a service-worker pre-cache); the Vote |
| `GET /e/{date}/s/{id}`, `POST /e/{date}/s/{id}/vote` | Digest link, PWA | a Story's page in one Edition: the Write-up that Edition's email quoted and its Thread up to then; records the Story's first Open; its one Vote |
| `GET /e/{date}/s/{id}/vote/{up\|down}` | older Digests' links | records or replaces the Story's Vote, then shows the Edition's page |
| `GET /stories/{id}`, `POST /stories/{id}/vote` | older Digests' links, PWA | Story page with its newest Write-up: records the Story's first Open; its one Vote |
| `GET /stories/{id}/vote/{up\|down}` | older Digests' links | records or replaces the Story's Vote, then shows the page |
| `GET /settings`, `POST /settings/...` | PWA | Source types, minimum Coverage for a Story, Headlines, the weekend block's day, Story page sections, Goals, the evening notification, the Evening Set trial's numbers, PREFERENCES.md editor, versions and restore |
| `GET /manifest.webmanifest`, `GET /sw.js`, `GET /static/*` | PWA | none |
| `GET /r/{id}` | older Digests' links | records the first Open, then redirects |
| `GET /f/{id}/{up\|down}` | older Digests' links | records or replaces the explicit vote |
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

**Offline, no `.env` (#272).** `make dev-safe` boots a seeded Agregado at
http://localhost:8080 from a fresh worktree; it needs Go and Docker only.

```bash
make dev-safe        # Ctrl-C stops the app
make dev-safe-down   # removes its database
```

It starts the throwaway pgvector Postgres of `docker-compose.dev.yml`
(compose project `agregado-dev-safe`, host port 5432), applies `migrations/`
with the `migrate/migrate` image, runs the app on the settings of the
committed `dev-safe.env`, then `make seed` (below). `dev-safe.env` sets every
variable Agregado reads, so a real `.env` does not leak in: models on the
fake provider, and Cloudflare, OpenRouter, Anthropic, Langfuse, Miniflux and
Karakeep blank. The script then points Karakeep at a fake one
(`cmd/fake-karakeep`, loopback port `DEV_SAFE_KARAKEEP_PORT`, default 18092), so
`/evening` has a set. Agregado itself sends no mail (n8n does), so there is no
SMTP or Resend to stub. The app also gets `HTTP(S)_PROXY` on a closed local
port, so a stray non-loopback HTTP request fails instead of leaving the
machine. `DEV_SAFE_HTTP_PORT` and `DEV_SAFE_DB_PORT` pick other ports when
8080 or 5432 is taken (on the home server the production containers hold
both); it refuses to start when the app's port or the database port is
already in use (unless by its own database from an earlier run), rather
than seed or migrate whatever listens there. `.claude/launch.json` starts it
on 18081 and 15433, clear of production and of `make e2e`. Settings lists only the seeded Sources,
since Miniflux is not configured.

**Against your own `.env`.** `make dev-deps` starts only the database
(`docker-compose.yml`'s `db`, pgvector, container `agregado-db`; the
`agregado` and `bridge-admin` services are in the `prod` profile and stay
down). Do not run it on the home server, where `agregado-db` is
production's.

```bash
# Start PostgreSQL (Adminer: docker compose --profile dev up adminer)
make dev-deps

# Run database migrations: needs the migrate CLI and POSTGRESQL_URL
make migrate-up

# Start the application
make dev
```

### Seed data (#271)

`make seed` fills the local database with realistic data through the running
local Agregado, the way n8n does: the newsletter fixtures
(`internal/ingestion/email/testdata/newsletters`) and the feed-style ones
(`internal/seed/fixtures/feeds.json`) are posted to
`/api/private/articles/enrich`, feedback votes go to `/f/{id}/{vote}`, and
today's Edition is built by `POST /api/private/digests/{date}`. The Edition,
Story, Search, past Editions and Coming Up pages then have content. Source types are
written straight to `source_types`, since Settings can only type a Source
Miniflux lists. A preference profile and one active Goal are stored only if
there is none. The entries with `age_days` are backdated in `article_index`, so
that the Edition passes them over: with the fake Karakeep's three Bookmarks they
give `/evening` one Discovery of each kind.

Run it on the fake provider, with the server started from the same `.env`:

```env
DATABASE_HOST=localhost
ENRICHMENT_SECRET=any-local-secret
AI_MODEL=fake:chat
AI_EMBEDDING_MODEL=fake:embed
DEV_SAFE=true
```

```bash
make dev-deps && make migrate-up
make dev    # in another shell
make seed   # DATE=2026-12-14 builds that day's Edition instead
```

The seeded Listings issue counts its days from the day it is first seeded
(`{+3}` in `feeds.json`), so every group of Coming Up is filled then and
empties as those days pass; `make dev-safe-down` starts over.

Running it again duplicates nothing: Articles are claimed by canonical URL
and an Edition is built once per date. It refuses to start unless the
database host is loopback, `SEED_BASE_URL` (default
`http://localhost:$HTTP_PORT`) is loopback, every model route is `fake:`, and
Langfuse and Miniflux, when Agregado would use them, are local. Those checks
read only the seed's own env, so it also asks the server: it posts only when
the Agregado's `/health` carries `"dev_safe": true`, which a server sends
only when started with `DEV_SAFE=true` and every one of its own model routes
on `fake:`. A production Agregado on the same port never does. Seeded
Articles keep the fixtures' real URLs, so the PWA names each by its Outlet
(`dw.com`), as it would a live one. Each carries its content as
`bridge_content`, so Enrichment never fetches. A Write-up does fetch a
Story's Article, which is why the seed should run against `make dev-safe`:
its app has `HTTP(S)_PROXY` on a closed local port, so that fetch fails at
once, with no DNS lookup, and the Write-up falls back to the Summary.

### Browser smoke tests (#274)

`make e2e` boots the dev-safe stack on its own compose project and ports,
runs the Playwright suite in `e2e/` against the seeded PWA, then removes the
stack and its database. It needs Go, Docker and Node; no `.env` or
credentials. The first run installs `@playwright/test` into
`e2e/node_modules` and, only if it is missing, Playwright's headless
Chromium.

```bash
make e2e                              # traces off
make e2e ARGS=--update-snapshots      # rewrite the digest-preview snapshot
```

It covers the Edition (`/`), Past Editions (`/editions`, `/e/{date}`),
Search, Coming Up (its three groups, its tab, and reading it offline), an
Article page, a Story page, Settings, the `/r/{id}` redirect and a
vote that survives a reload, plus an aria snapshot of `make digest-preview`'s
email (`e2e/tests/__snapshots__/digest-preview.aria.yml`). After those, the
offline pipeline test (#275, `e2e/tests/pipeline.spec.ts`) plays n8n: it
posts a new Article to `/api/private/articles/enrich` with the shared secret,
checks it is stored, enriched by the fake provider (Summary, category, score)
and in a Story, builds the next day's Digest through
`/api/private/digests/{date}`, and finds the Story in that Edition in the PWA
and in the Digest HTML. `e2e/tests/web-errors.spec.ts` doesn't use the stack:
it serves the PWA and the Newsletters app itself (`e2e/webapps`) and follows
errors from the browser to their Evidence records. The pipeline test is the
default pipeline check;
`n8n/scripts/verify-ingest.sh` is the live one against production. Every
test fails on any browser request whose host is not the app's (`e2e/fixtures.ts`), so
the PWA keeps no CDN or third-party dependency; the service worker is
blocked so its cache cannot hide one, except in the offline test. Defaults stay clear of a production
Agregado and of `make dev-safe` on the same host: `E2E_HTTP_PORT` 18080,
`E2E_DB_PORT` 15432, `E2E_KARAKEEP_PORT` 18090, `E2E_PROJECT` `agregado-e2e`. It refuses 8080, 5432, a
port already in use and the `agregado` / `agregado-dev-safe` projects. It is
not part of `make check`; CI runs it as the **E2E (Playwright)** job.

### Production

`docker compose --profile prod up -d agregado` builds and starts the app. The
deploy workflow (`.github/workflows/deploy.yml`) does this on the home server,
for a commit on main, once CI (`make check`, the integration tier and
`make e2e`) has passed for that commit.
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

`make test-integration` (ADR-0016) covers 000028 up and down, a first Open
setting `opened_at` once, a Vote updating `article_index_feedback`, a Source
type surviving a rewrite, and the newest `preference_profiles` row being in
force. Still live-only: a Digest link opens the Article page; a nightly
regenerate run notifies with the change.

### Karakeep for the Evening Set (#309)

Optional. Agregado reads saved links from Karakeep (ADR-0019). Without these
settings, or with Karakeep down, only the Evening Set is missing; the Digest
and Editions do not use it.

1. Create an API key in Karakeep (Settings > API Keys) for Agregado, apart
   from n8n's, so either can be revoked alone. Save it as the
   `KARAKEEP_API_KEY` repository secret.
2. Save Karakeep's origin as the `KARAKEEP_ADDRESS` repository secret, without
   `/api/v1`. The `agregado` container must reach it, so for a container name
   such as `http://karakeep:3000` both must share a Docker network (`edge`).
   Use an address that does not redirect: a redirected archive request
   changes nothing.
3. `KARAKEEP_TIMEOUT` (repository variable, default `10s`) bounds one call.
4. With Langfuse, run `make seed-langfuse-prompts` once for
   `agregado/goal_match`; until then the in-code prompt is used.

A Bookmark is matched to the active Goals with one short `goal_match` call,
stored until the Goals change, at most 120 a UTC day (`MaxMatchCallsPerDay` in
`internal/eveningset`): some 4% of Workers AI's free allowance. The calls are made
with n8n's polls for the evening notification, three at most each, whether or not
the notification is on. Without that workflow only the few links that a set
could offer are matched, when it is built, and links from before the first set do
not come back. Those are matched last, 115 a day, so 700 take about a week. The
usage is in the `ai: usage` log lines with `operation=goal_match`. Discoveries (#315) add no
call per Article: building a set embeds each active Goal, a few hundredths of a
neuron.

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
| `AI_OPERATION_MODELS` | per-operation overrides, `op=route;op=route`; operations: `article_summary`, `categorize`, `preference_score`, `digest_select`, `preference_regenerate`, `story_match`, `roundup_split`, `listings_extract`, `happening_match`, `goal_match`, `write_up`, `continuation`, `embedding` |
| `OPENROUTER_API_KEY` | enables `openrouter:` |
| `ANTHROPIC_API_KEY` | enables `anthropic:` (chat only, no embeddings) |
| `OPENAI_BASE_URL`, `OPENAI_API_KEY` | enables `openai:` for any OpenAI-compatible endpoint |

`fake:` (any model name) needs no key. It answers offline and
deterministically from the call's input, for dev and tests that must stay off
Workers AI's free tier: a structured Summary from the title and lead, a
category and Score picked by hashing the title, the supplied Digest candidates
by Score, same-event, same-Happening and continuation "yes" when the two share most of
their words, one Roundup item or Listings entry per Markdown link, the first Goal that shares a
long word with a Bookmark, a cited Write-up, and
word-hashed embeddings that put near-identical texts close together. For the
template operations (`article_summary`, `categorize`, `preference_score`,
`digest_select`, `story_match`, `continuation`, `roundup_split`,
`listings_extract`, `happening_match`, `goal_match`, `write_up`)
it reads the variables the prompt was compiled from, not the prompt text, so
a Langfuse-managed prompt changes nothing. The operations built in Go
(`score`, `summarize`, `digest`, `reason`, `preference_regenerate`) have no
variables, so it reads their user message: the `Title:` line, its first 200
characters, or the current profile. Route everything to it, or only some operations:

```env
AI_MODEL=fake:chat
AI_EMBEDDING_MODEL=fake:embed
# or: AI_OPERATION_MODELS=write_up=fake:x;digest_select=fake:x
```

Boot fails if a route names a provider whose key is blank. Example, keeping
Workers AI's free tier and spilling to OpenRouter when it runs out:

```env
AI_MODEL=@cf/google/gemma-4-26b-a4b-it|openrouter:google/gemma-3-27b-it
AI_OPERATION_MODELS=story_match=@cf/google/gemma-4-26b-a4b-it|openrouter:google/gemma-3-27b-it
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
   `agregado/story_match` v1 in Langfuse (it only creates absent prompts).
4. **Type Sources** as Outlets or Roundups in Settings. Every Article is
   embedded, but only Outlets' and Roundups' Articles are matched; untyped
   Sources are Voices, so nothing forms a Story until Sources are typed.
   Voices are embedded anyway, for two reasons: a Source typed later is
   found by newer Articles without a re-embed, and search over past Editions
   matches Articles by their vectors.
5. **Check matching live:** `make story-check` embeds and judges the
   acceptance pairs (a German and an English report of one event; two
   announcements by one company) with the configured routes, then judges real
   Articles against the Stories they once wrongly joined or must join
   (`cmd/story-check/testdata/cases.json`). Run it before promoting a changed
   `story_match` prompt or model. To check real
   Articles, subscribe a German Outlet and look for a Story with it in the
   PWA after the next Digest.
6. **Budget.** Each new Article costs one embedding (bge-m3: about 1,075
   neurons per million tokens, so a few neurons) and up to `STORY_NEIGHBOURS`
   (5) story-match calls, plus one when two Articles start a Story, against recent Outlet/Roundup neighbours within
   `STORY_MAX_DISTANCE` (0.45). Watch `ai: usage` with `operation=story_match`;
   if Workers AI's free tier runs out, route `story_match` (or everything) to a
   fallback as above.

`make test-integration` covers 000029 up and down, an `article_embeddings`
row per Article with its model, the neighbour search and `story_articles`
joins, `stories.opened_at` kept once and one current `story_votes` row, the
`settings` defaults, and a Story's signal. Still live-only: two Outlets'
real reports of one event end up in one Story, and a Digest shows it with
"Covered by N Sources".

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
call; when the Article arrives after the item, indexing it brings in the
items already linking to it (those in no Story yet), the same way. The
issue row (`kind = 'roundup_issue'`) is only the split's claim: it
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
   story-match calls (none for an item whose link matched). A 20-item TLDR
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

`make test-integration` covers 000030 up and down, an Article claimed once
per `canonical_url` (a re-delivered entry answers `created: false`), a
Roundup item leading to the URL it links to, and an item finding the
Article it links to and back. Still live-only: type a TLDR or Hacker
Newsletter Source as Roundup and let the Bridge deliver an issue: `SELECT
kind, position, links_to, score FROM article_index WHERE parent_id = '<issue
id>' ORDER BY position` lists one row per item and the issue row is
`complete` with no score; an item linking to an Outlet's Article in a Story
raises that Story's "Covered by N Sources" by one, and the Story page lists
the Roundup under "Also covered by".

### Operator steps for Listings (#288)

An issue from a Source typed **Listings** becomes Happenings and nothing else
(ADR-0018). One `listings_extract` call reads the issue (as for a Roundup: Markdown
with its links, up to 60,000 characters) and returns the period it covers and
its entries, each with the exact words its dates were read from. Code then
checks every date (`internal/happenings`), in Berlin's calendar and against the
issue's published date:

- the quoted words must be in the issue;
- a named weekday must match its date, and a date the words spell out must be
  the date claimed;
- the Happening must not be over before the issue's period;
- weekdays with no date beside them count only within that period. An issue
  that states no usable period covers the week from its publication.

An entry that fails is kept as "date unclear" with its words, and logged
(`Happening is date unclear`, with the reason). Up to three specific days make
it **dated**, also when they are weekdays up to an end date ("So bis 27.12.");
anything longer is a **run**. So is one whose issue gives an opening and no end
("ab 27.12.", "seit 5. November, täglich"): it is stored as having no stated end
(`end_stated`) and stays listed until its issue's period ends, and for six days
after its opening at least.

An entry's link must be in the issue. It is followed once, to store the final
address without its known tracking parameters (`happenings.CleanLink`, which
leaves the rest as it is): 5 seconds and 5 redirects per link, 30
seconds per issue, and only to public addresses, never the home network or the
tailnet. If that fails the issue's own link is stored.

**The same Happening announced again** (#290), by the next issue or by another
newsletter, is one Happening. An entry is compared with the stored Happenings
on overlapping dates at the same venue, at most 5, those with its link or
headline first, and one `happening_match` call confirms each. The rules are in
`internal/happenings/match.go`:

- a venue is compared without case, accents, spaces, "Berlin", its quarter, and
  any street address after its name; "Großer Saal, Philharmonie" is the
  Philharmonie, but "Rathaus Schöneberg" is not "Rathaus Neukölln";
- a name that starts the other is a candidate ("Volksbühne", "Volksbühne am
  Rosa-Luxemburg-Platz"), unless it is only generic words or a quarter
  ("Theater", "Mitte"). A venue under its translated name ("Botanical Garden",
  "Botanischer Garten") is not matched, so such a Happening is listed twice;
- an entry that is date unclear or names no venue is never compared, and neither
  are two entries of one issue;
- a match adds the issue's announcement (headline, date words, link) and keeps
  the stored title, link and time, filling in what was missing;
- its dates become those of both: a later end extends a run, an earlier or
  missing one never shortens it. A stated opening or end replaces one that the
  other issue leaves out, and an entry with no opening never moves a stated one.

A failed call keeps both and logs `keeping both`, as does running out of the
minute an issue has for matching. Nothing merges the two later.

**Coming Up** (`/coming-up`, #289) is worked out at each visit from the stored
Happenings and Berlin's day (`happenings.ComingUp`), so one that is over goes
with no job, and stays stored. In order:

- dated Happenings by day. One on several days is under its next one, with all
  its dates. A run not open yet is under its opening day;
- **Still running**: open runs, the one ending soonest first, then those with
  "No end date given";
- **Date unclear**: the newsletter's own words, until its issue's period ends.

Happenings have no end time, so each lasts to the end of its last day. Each
names every Listings Source that announced it, once. The second tab on
today's Edition, after All, links to the page; it is not part of the stored
Edition, so past Editions have none. The service worker keeps the page as of
its last visit, whose day it states.

**The weekend block** (#291) is in the Digest of one day a week, Friday unless
Settings' Weekend tab says otherwise; a change applies from the next Digest
built. It names the Happenings on from the coming Friday to Sunday, by day, then
the open runs whose stated end is by that Sunday (`happenings.WeekendAfter`): ten lines at
most, then "and N more", linking to `/coming-up`. On a Saturday or Sunday the
coming Friday is next week's. A run opening on one of the three days is on its
opening day, if its issue states it;
one whose date is unclear is never named.

- The day is the Digest's own date, the UTC key n8n asks for. At 08:00 in Berlin
  that is Berlin's day too.
- It is frozen in the artifact's HTML and text, so Digests saved earlier have
  none and need no migration. Its Happenings are no Digest items: they are in no
  count and not on the Edition page.
- An empty Digest has no block, and the block alone does not make one.
- If the Happenings or the setting cannot be read, the Digest goes out without
  the block and logs `digest: built without the weekend block`.

The issue row (`kind = 'listings_issue'`) is only the claim that makes a
re-delivery a no-op; it reaches no Digest, Story, search, page or preference
evidence. As for a Roundup, a failed issue is not retried.

These need a person:

1. **Seed the new prompts:** `make seed-langfuse-prompts` creates
   `agregado/listings_extract` and `agregado/happening_match` v1 in Langfuse (it
   only creates absent prompts).
2. **Type the Sources** as Listings in the PWA's Settings, before their next
   issue: issues that arrived earlier stay Articles.
3. **Budget.** An issue costs one `listings_extract` call (the whole issue in,
   up to 12,288 tokens out), and a short `happening_match` call for each stored
   Happening an entry could be. Watch `ai: usage` with
   `operation=listings_extract` and `operation=happening_match`.

`make test-integration` covers 000035 up and down, Happenings saved once and
together with their issue, one announced again joined to the stored one and listed
with every Source, their order, the issue row staying out of Digest
candidates, Stories, search, pages, Opens and signals, and the weekend block's
day. `make digest-preview` shows the block. Still live-only:
a real issue's dates at `/coming-up` against the newsletter,
`happening_match`'s answers on real pairs, and the block in Friday's email.

### Operator steps for Headlines and Skipped (#255)

The Digest now has two sections. **Headlines** are the Stories with Coverage
of at least 3 that are not Skipped, highest Coverage first, at most 2 per tag
and 5 in all, with no padding on quiet days. **For you** is picked as before,
from everything else. A Headline whose Score meets `DIGEST_MIN_SCORE` is
marked "matches your interests" (it would have qualified for For you; the
`digest_select` call never sees Headlines). That mark is an approximation:
it reads the Score floor alone, while For you is also picked for diversity
and capped, so a Headline `digest_select` might have passed over can still
be marked. Asking `digest_select` about Headlines too would cost a bigger
call for a hint. The `preference_score` call also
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

`make test-integration` covers 000031 up and down and a Headline Story's
signal with `"section": "Headlines"`.
Still live-only: after the prompt is promoted, an Article on a skipped topic
gets `skipped = true` and a `preference_score` generation answers JSON; a
Digest with a Coverage-3 Story shows it under Headlines in the email and the
PWA's Edition, and not again under For you; Settings' Headlines values
change the next Digest; `make outlet-stats` prints one row per Digest.

### Operator steps for Write-ups (#256)

Building the Digest now writes a **Write-up** for every Story in the window
(the Digest's Stories first, then the rest by Score) with one `write_up`
call each: a cited summary of 2–3 paragraphs, 3–5 titled highlights and the
Sources, plus a quote, perspectives, a timeline and images only when the
Articles support them. Every citation is checked against the Story's
Articles and a claim citing none is dropped; a quote must appear word for
word in its Article; images come only from the Articles' own pages. A
Write-up is saved in `edition_writeups` (migration `000032`) as soon as it
is written, with the Story's Articles frozen for that Edition, and never
changed. The email's line for a Story is the first sentence of its
Write-up, and its link opens `/e/{date}/s/{id}`, the page with that same
Write-up. A failed `write_up` call, or a draft that fails the checks (no
cited summary, fewer than 3 cited highlights), is tried once more. A Story
whose Write-up still failed, or was not started within the budget, keeps
its headline Article's claims in the email and its Articles on the page.

**A Story that returns.** An Article joining a Story puts it in the window
again, so a later Digest can show it again. It is then marked **Seen before**,
linking to its page in the latest Digest that showed it, and its new Write-up is
written from that Edition's one and told which Articles joined since, so its
first sentence, the email's line, says what is new. A Story that was only
written for an Edition, never shown in its Digest, is not marked.

**Known trade-off: a Story can miss its Write-up for good.** The email
always goes out: the Digest is saved with whatever Write-ups exist when the
build ends, and a rebuild of the same date returns that saved Digest. So a
Story whose Write-up failed twice, or was not started within the budget,
has none in that Edition. The alternative, holding the email until every
Story is written, would let one slow or rate-limited provider stop the
day's Digest. The `writeups: Edition written` log line counts the
`missing` ones.

**Where the content comes from** (ADR-0006, amended): it is read during the
build and dropped. An ordinary Article is fetched from its canonical URL as
Enrichment does, then read from its Miniflux entry if the fetch fails; an
email-only Article (a `{BRIDGE_ORIGIN}/p/…` permalink) is read from its
Miniflux entry only, never fetched; a Roundup item, or an Article neither
can read (Miniflux pruned it), is written from its stored Summary claims.

**Timing.** Write-ups run `WRITEUP_CONCURRENCY` at a time (default 3), and
the build stops starting new ones after `WRITEUP_BUDGET` (default 8m). The
budget only stops new Write-ups from starting: one already started finishes,
retry included, so a build can run up to the budget plus two
`AI_REQUEST_TIMEOUT`s (11 minutes at the defaults). The caps exist because
the Digest is a synchronous request from n8n: they keep a day with many
Stories, or a slow provider, inside n8n's timeout.
n8n's "Get digest" now waits 15 minutes and retries once; a retry, or any
rebuild of the same date, reuses the Write-ups already saved, so the
Edition stays idempotent per date. Each call also has `AI_REQUEST_TIMEOUT`
(default 90s).

These need a person:

1. **Seed the prompt.** `make seed-langfuse-prompts` creates
   `agregado/write_up` v1 at the `production` label (it only creates absent
   prompts). Until then the in-code default serves.
2. **Pick the model.** A Write-up is the longest call Agregado makes (up to
   4096 tokens out, up to ~48k characters of content in), once per Story per
   day: the largest new cost. On the Workers AI free tier (10k neurons/day)
   count on routing it elsewhere, e.g.
   `AI_OPERATION_MODELS=write_up=openrouter:<model>|cloudflare:@cf/google/gemma-4-26b-a4b-it`
   (see "Model providers"). Watch the `ai: usage` log lines for
   `operation=write_up` after the first build.
3. **Set `BRIDGE_ORIGIN` and the Miniflux key for Agregado.** Agregado reads
   the Bridge's origin (already a deploy variable for the Newsletters app) to
   recognise email-only Articles, and needs `AGREGADO_MINIFLUX_API_KEY` to
   read their content. Without the key, email-only Articles fall back to
   their Summary claims. The boot log's `write-ups` line shows both.
4. **Re-import `n8n/workflows/daily-digest.json`** for the longer timeout and
   the retry on "Get digest". Check that nothing between n8n and Agregado
   (`AGREGADO_BASE_URL`, through the homelab-edge Caddy) cuts a request
   short of 15 minutes; Caddy's `reverse_proxy` has no response timeout
   unless one is set.
5. **Read a week of Write-ups** and tune the prompt in Langfuse: wrong or
   missing citations, invented quotes (they are dropped, check how often),
   summaries that are not in English.

`make test-integration` covers 000032 up and down, one `edition_writeups`
row per Story and Edition (a second save returns the first), and the
Stories active in the window; `make e2e` builds an Edition with Write-ups on
the fake provider and opens a Story page. Still live-only: the trace shows
`writeup_stories` and `writeup_missing`, and a rebuild makes no `write_up`
generation; the email's Story line matches the first sentence on
`/e/{date}/s/{id}`; Settings' Story page sections change the page; a Story
page is readable offline after opening the Edition.

### Operator steps for Threads (#257)

A **Thread** is the chain of Stories, across Editions, that report one
unfolding event (CONTEXT.md). When the Digest build first writes a Story's
Write-up, Agregado looks for the earlier Story it continues:

1. The Story's embedding is the mean of its Articles' embeddings of one
   model, saved in `story_embeddings` (migration `000033`) with that model.
   As with Articles, only vectors of the same model are compared: after
   switching `AI_EMBEDDING_MODEL`, Stories embedded by the old model are not
   found until their Articles are re-embedded.
2. Stories with a Write-up in a sent Edition of the last 14 days, created
   before it and nearer than `THREAD_MAX_DISTANCE` (cosine, default 0.45),
   are candidates, nearest first, at most `THREAD_CANDIDATES` (default 3).
   A Story already continued by another one is skipped: a Thread is
   continued from its newest Story.
3. One `continuation` call per candidate (32 tokens, no reasoning) asks
   whether the new Story is a new development of that event; the same topic
   with another event is "no". Each answer is cached in
   `continuation_verdicts`, so a pair is asked once.
4. The first "yes" sets `stories.continues_story_id` on the new Story only.
   A Story continues at most one earlier Story, and a Story already sent in
   an Edition without a Thread is never linked afterwards, so earlier
   Stories and their Write-ups never change.

The continuation's `write_up` call is given the previous Story's Write-up
and opens with what is new since then. Its Write-up saves the link
(`update_to`) with the Edition it was written from. The email shows
**Update to:** with a link to the earlier Story's page in its Edition
(`/e/{date}/s/{id}`); the Story's page shows **Update to:** and **The story
so far**, the Thread newest first, each linking to its own Edition's page.
A failed Thread lookup (for example the judge's provider out of quota) is
logged and the Write-up is written without one. Continuations go into
Headlines by Coverage like any Story.

The migration fills `story_embeddings` for the Stories already in an
Edition, so the first build after deploying can find Threads among them.

These need a person:

1. **Seed the new prompt and update `write_up`.** `make
   seed-langfuse-prompts` creates `agregado/continuation` v1. It does not
   touch `agregado/write_up`, which already exists: in Langfuse, create a
   new `write_up` version from the in-code default (system prompt: the
   paragraph on a previous Write-up; user prompt: the new `Previous
   Write-up:\n{{previous}}` block) and promote it to `production`. Until
   then the seeded v1 fails to compile with the new `previous` variable and
   every Write-up uses the in-code default, with an `ai: managed prompt is
   invalid` warning in the logs.
2. **Budget.** At most `THREAD_CANDIDATES` short calls per new Story, once
   per pair. Route them with `AI_OPERATION_MODELS=continuation=...` if
   needed (see "Model providers").
3. **Tune `THREAD_MAX_DISTANCE`** after a week: if the logs show no
   `threads: Story continues an earlier Story` line for an event you know
   ran several days, raise it; if `continuation_verdicts` fills with "no",
   lower it.

`make test-integration` covers 000033 up and down (on an empty database), a
Story continuing an earlier published one once with the link on the newer
Story only, the Thread newest first and without Write-ups after a page's
Edition, Nearest comparing only one model's Story embeddings, and a
continuation verdict kept once. Still live-only: follow a multi-day event:
its Write-up opens with the new development rather than the background, the
email shows "Update to:" and both links resolve to the earlier Edition's
page; an unrelated Story on the same topic gets no link; rebuilding the same
date makes no new `continuation` generation.

### Operator steps for Search and past Editions (#258)

**Past Editions.** `/editions` lists every persisted Digest, newest first;
`/e/{date}` renders one from its stored `selection`, exactly like today's
Edition (no recompute, no model call). Editions saved before Stories show
only their Articles. Every page's header links to them and has a search box.

**Search** (`/search?q=`) covers only what reached you: the Stories and
Articles of persisted Editions' `selection`, and every Story with a
Write-up in a persisted Edition, selected or not (its page is part of the
Edition), each once, at its newest Edition. Bookmarks are never searched (CONTEXT.md: "Retrieval is preserved,
not built"): nothing reads the Bookmarker. A query is matched two ways and
the two rankings are fused (reciprocal rank fusion, 20 results):

1. **Semantic.** The query is embedded once, on the same embedding route as
   Articles (`AI_EMBEDDING_MODEL`, with its fallback), and compared only with
   `article_embeddings`/`story_embeddings` of the model that served the
   query. A Story is as near as its own embedding or its nearest member
   Article's, so Stories from before `story_embeddings` are found too. One
   embedding call per search: a few neurons on Workers AI. If the route
   served the query from its fallback model, only vectors of that model are
   compared, which are usually none: the page then relies on keywords.
2. **Keyword.** Postgres full text: Article titles and claims, and the
   Edition's own headlines and ledes, with the `simple` configuration
   (content is multilingual); Write-ups with `english`. Migration `000034`
   adds the GIN indexes and the two immutable functions they use.

Without an embedding route, or when the query cannot be embedded (quota
spent), search is keyword only and the page says so. Results link to their
Edition pages: a Story to its page in its newest Edition
(`/e/{date}/s/{id}`), an Article to its item on the Edition page
(`/e/{date}#item-{id}`). Only an Article in no Edition links to
`/articles/{id}`.

**Read state** carries across Editions: an item opened from any Edition's
page (`article_index.opened_at`, `stories.opened_at`) is shown dimmed on
every Edition page and in search results.

**Tag tabs.** Each Edition page has a tab per tag (#251), the commonest
first, next to All (Headlines, then For you). The tabs are sections of the
same server-rendered page, switched by their `#tag-…` fragment in CSS, so
they need no request and work offline wherever the Edition does.

**Offline.** The service worker (cache `agregado-v3`, bumped for the tag
tabs) keeps `/editions` and each visited `/e/{date}` page,
and a visited past Edition pre-caches its own Story and Article pages, so it
reads offline once visited. Search always needs the server.

Nothing to configure. After deploying, reload the PWA once so the new
worker takes over.

`make test-integration` covers 000034 up and down, keyword search finding
an Article by its title and a Story by a word only in its Write-up (each at
its newest Edition), semantic search comparing only the query's model, and
read state; `make e2e` searches the seeded PWA. Still live-only: `EXPLAIN` a
keyword search and see `article_index_search_idx` used once `article_index`
is large enough to prefer it; search a paraphrase of a week-old Story (e.g.
"the port workers' walkout" for "Dockers strike in Rotterdam") and find it
in the top results with a real embedding model; open a past Edition, go
offline (airplane mode), reload it and open one of its Stories; an Article
opened from today's Edition shows dimmed on the past Edition that also had
it.

Pull requests and pushes are checked by `.github/workflows/ci.yml` on
GitHub-hosted runners, in three jobs: **Go build, vet and test** (`go build`
and `make -k check`), **Go integration (Postgres)** (`make test-integration`)
and **E2E (Playwright)** (`make e2e`; on failure its HTML report and
screenshots are the `playwright-report` artifact). `evals/` is not covered.
These three job names are the status checks to require in branch protection;
the deploy runs only when all of them passed on main.

When a deploy fails, `.github/workflows/deploy-alert.yml` sends the owner one
Telegram message with a link to the run. It needs the repository secrets
`TELEGRAM_BOT_TOKEN` and `TELEGRAM_CHAT_ID`, the same two values as in
`homelab-observability`, whose README says how to get them. It runs on GitHub's
side, so it also works when the home server is down. An offline
runner leaves the deploy waiting, which is no failure and sends nothing.

---

## Observability

Agregado is a telemetry **producer**: every diagnostic is a structured record
emitted as **JSON on stdout**. Where those logs end up is a collector's problem —
the app ships no agent and stores no logs itself.

| Variable | Default | Values |
|----------|---------|--------|
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` — anything unrecognized falls back to `info` |
| `LOG_FORMAT` | `json` | `json` for the deploy, `text` for readable local development |
| `INSTALL_ID` | blank | 32 random lower-case hex digits naming this installation, the same for both apps: `openssl rand -hex 16` |

```bash
# readable lines while developing
LOG_FORMAT=text LOG_LEVEL=debug make dev

# what the deploy emits
{"time":"...","level":"INFO","msg":"agregado starting","component":"main","version":"<commit>","install_id":"<INSTALL_ID>","http_port":"8080"}
```

`version` is the commit the image was built from, which the deploy passes as the
`COMMIT` build argument. Without one (`make dev`, `make build`) it is blank, as
`install_id` is when `INSTALL_ID` is unset. Evidence records (below) say `unset`
for either.

Every record carries a `component` field (for example `main`, `api`,
`articleindex`, `digestartifact`, `preferences`, `ai`, `langfuse`) —
deliberately low-cardinality, so it can become a log-store label.
High-cardinality identifiers like `article_id` and `url` are line fields,
never labels.

Every `ERROR` line is an **Evidence** record: beside the text for the owner it
carries an `evidence` group with an ID, the app's version and install, an error
code, a cause (`own`, `dependency` or `unknown`) and the file and function, so a
program can read it. Three jobs also write a heartbeat at `INFO` once they are
done: the Digest (`digest.build`), the preference profile's nightly rewrite
(`preferences.regenerate`) and each enriched Article (`article.enrich`). The
format is [`evidence/v1`](evidence/v1/README.md), and
[`docs/evidence.json`](docs/evidence.json) lists the codes and operations. Both
kinds are written whatever `LOG_LEVEL` says. Only the group's fields may ever be
published; `msg`, `err` and the rest of the line are private.

To log an error, call `evidence.Error` once, where the failure is handled:

```go
evidence.Error(ctx, evidence.Failure{Code: evidence.DigestBuildFailed, Msg: "digest failed", Err: err}, "component", "digestartifact")
```

Its cause comes from the error's type. Where only the place knows, set `Cause`,
or use `evidence.Mark` where the error starts. A function that only logs or
answers for others calls `evidence.Helper()` first, so the record names its
caller. A failure that may still recover is a `slog.Warn`.

Errors nobody caught in the PWA, its service worker and the Newsletters app are
records too. `internal/weberrors` puts a small script in front of the app's own,
which posts the error's type, the script and the function to the app's
`/evidence`; never the message or the page's address. To get a place in a
record, a script must be a file, not inline, and be listed in the app's call to
`weberrors.New`. Page code catches its own failed requests, since a browser
reports a lost connection as a `TypeError`.

Each request to Agregado is one `INFO` line (`component` `http`) with its method,
path, status and duration, without the query string.

Startup logs a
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
│   ├── threads/           # Threads: the earlier Story a new Story continues
│   ├── writeups/          # Write-ups: each Story's cited summary per Edition
│   ├── search/            # Search over past Editions: semantic + keyword, fused
│   ├── preferences/       # Stored PREFERENCES.md versions and regeneration
│   ├── preferenceexport/  # Preference signal export and Open recording
│   ├── evidence/          # Error records and heartbeats, the Evidence format
│   ├── weberrors/         # Errors in the browser: the page's script and its endpoint
│   ├── ingestion/fetch/   # Article fetcher + readable-text extraction
│   ├── logging/           # slog setup — the single logging seam
│   ├── provenance/        # The commit and install ID of this process
│   ├── langfuse/, telemetry/ # Prompt serving, tracing and scores
│   └── storage/           # PostgreSQL repositories
├── email-worker/          # The Bridge's Cloudflare Worker (feeds, permalinks)
├── e2e/                   # Playwright smoke tests of the PWA (make e2e)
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

## License

MIT
