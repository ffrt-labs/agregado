# Agregado architecture

**Status:** Target architecture, with current and transitional states recorded

**Last reviewed:** 2026-09-24

**Roadmap anchor:** [#48: Pivot, adopt the reader, build the enrichment layer and the bookmarker](https://github.com/ffrt-labs/agregado/issues/48)

## Purpose

Agregado is a single-user service that enriches and scores Articles, keeps a
content-free Article Index, records limited preference evidence, builds
immutable daily Digest artifacts, and serves the tailnet-only PWA where each
Edition is read and Settings are kept (ADR-0013, #252). It is no longer
headless; the Digest email stays the only push. It is one component in a larger
Reader workflow; it is not the Source manager, Article content store,
orchestrator, email sender, or Bookmarker.

This document distinguishes three states:

- **Current:** code that starts today, including the legacy monolith.
- **Transition:** the post-pivot path already implemented while migration and
  cutover remain incomplete.
- **Target:** the surviving system after issues #84 and #85.

When sources disagree, the order of authority is confirmed product intent,
issues #48 onward, then current implementation. A difference is recorded as a
gap rather than silently resolved.

## Architecture at a glance

```mermaid
flowchart LR
    N8N[n8n orchestration] -->|private API| API[Agregado HTTP API]
    API --> ENRICH[Enrichment pipeline]
    ENRICH --> FETCH[Fetch and extract]
    FETCH --> SUM[Summarize and tag]
    SUM --> SCORE[Score against PREFERENCES.md]
    SCORE --> INDEX[(Article Index)]
    INDEX --> DIGEST[Digest artifact builder]
    DIGEST --> ARTIFACT[(Digest artifacts)]
    OPEN[Open redirect] --> INDEX
    VOTE[Explicit vote] --> INDEX
    PREF[(Accepted preference profile)] --> SCORE

    classDef external fill:#f5f5f5,stroke:#666,color:#111;
    class N8N external;
```

The central constraint is content ownership: ordinary Article bodies remain in
Miniflux. Agregado temporarily handles fetched or Bridge-supplied content while
computing Enrichment but never persists that content in the target design.

## Current and transitional architecture

**Current state, 2026-11-16:** the legacy path below was removed in
[#85](https://github.com/ffrt-labs/agregado/issues/85) (#236–#241). The RSS
poller, RabbitMQ and its consumers and DLQ, the store worker, the legacy email
webhook, the Reader, Source, Bookmark and admin UI, and the in-process Digest
scheduler and SMTP delivery no longer exist. Agregado now runs only the
post-#48 path. The diagram is kept as a record of the state before #85.

Before #85, Agregado contained two architectures in one process.

```mermaid
flowchart TB
    subgraph Legacy[Legacy path: removed in #85]
        POLLER[Internal RSS poller] --> MQ[(RabbitMQ)]
        EMAIL[Legacy email webhook] --> MQ
        MQ --> STORE[Store worker]
        STORE --> OLDDB[(Legacy Article store with bodies)]
        STORE --> OLDENRICH[Legacy enrichment worker]
        OLDENRICH --> OLDDB
        OLDDB --> UI[Reader, Source, Bookmark and admin UI]
        OLDDB --> CRON[In-process Digest scheduler]
        CRON --> SMTP[SMTP delivery]
    end

    subgraph Pivot[Post-#48 transition path: partially implemented]
        MINIFLUX[Miniflux] --> N8N[n8n]
        N8N --> NEWAPI[Private Enrichment API]
        NEWAPI --> PIPE[Fetch, extract, summarize, tag, score]
        PIPE --> NEWDB[(Content-free Article Index)]
        NEWDB --> DART[Digest artifact builder]
        DART --> DDB[(Immutable Digest artifacts)]
        OPN[Open redirect] --> NEWDB
        VOT[Explicit vote] --> NEWDB
    end

    PREF[(Stored PREFERENCES.md)] --> PIPE
```

The transition path already includes the private Enrichment endpoint, Article
Index, Digest artifact generation, Open and explicit-vote capture, preference
signal export, and the ownership-migration command. The Bridge's Cloudflare
Worker now serves its D1/R2-backed feeds and permalinks. The Resend-to-n8n
ingestion workflow, Miniflux reconciliation, production cutover, and removal of
the legacy system are not complete.

## Target component architecture

```mermaid
flowchart TB
    subgraph API[HTTP boundary]
        HEALTH[Health]
        ENRICHAPI[Enrich or retry Article]
        DIGESTAPI[Create or retrieve Digest]
        SIGNALAPI[Export preference signals]
        OPENAPI[Record first Open and redirect]
        VOTEAPI[Record or replace explicit vote]
    end

    subgraph APP[Application services]
        CLAIM[Canonical URL claim and idempotency]
        RESOLVE[Resolve transient content]
        EXTRACT[Fetch and readable-text extraction]
        SUMMARIZE[Summarize]
        TAG[Categorize and tag]
        SCORE[Score against preference profile]
        RETRY[Failure classification and retry transition]
        SELECT[Digest candidate and frontier selection]
        RENDER[HTML and plain-text rendering]
        EXPORT[Bounded signal export]
    end

    subgraph DATA[Agregado-owned durable data]
        INDEX[(Article Index)]
        DIGESTS[(Digest artifacts)]
        PREFCACHE[(Accepted PREFERENCES.md versions)]
    end

    ENRICHAPI --> CLAIM --> RESOLVE --> EXTRACT --> SUMMARIZE --> TAG --> SCORE --> INDEX
    ENRICHAPI --> RETRY --> CLAIM
    PREFCACHE --> SCORE
    DIGESTAPI --> SELECT --> RENDER --> DIGESTS
    INDEX --> SELECT
    SIGNALAPI --> EXPORT --> INDEX
    OPENAPI --> INDEX
    VOTEAPI --> INDEX
```

### Responsibilities

| Component | Owns | Must not own |
|---|---|---|
| HTTP boundary | Small private orchestration API and tailnet-only Digest actions | Source CRUD, public administration, accounts |
| PWA (`internal/pwa`) | Edition and Article pages over stored Digests, Coming Up, the Evening Set (ADR-0019), Opens and Votes from the page, Source types, Goals, the PREFERENCES.md editor with versions and restore, manifest and service worker (ADR-0013, ADR-0015) | Subscribing or removing Sources (Miniflux, the Newsletters app), any model call at page view. The exceptions: Search embeds its query, and the visit that builds an evening's set embeds the active Goals and matches up to five Bookmarks to them, waiting ten seconds at most for each |
| Evening Set (`internal/eveningset`) | Each evening's set and what was done with it, Takeaways, Expiry, which Goal each Bookmark matches (a few model calls with each of n8n's polls, 120 a day at most), whether the evening's notification is due (ADR-0019) | The Bookmarks and their copies, which Karakeep owns; scheduling or sending the notification |
| Source types (`internal/sources`) | Each Source's type (Outlet, Voice, Roundup, Listings) keyed by Miniflux feed id; untyped is a Voice | The Source list itself, which Miniflux owns |
| Enrichment pipeline | Fetching, readable extraction, summary, tags, Score, failure classification | Persistent Article bodies, Source subscriptions |
| Article Index | Canonical identity, optional Miniflux provenance, Enrichment, status, first Open, current vote | Article content, duplicate preference events |
| Happenings (`internal/happenings`) | What Listings issues announce, with dates checked in code against the issue's words; one Happening however many issues announce it; which are still ahead and how Coming Up groups them, worked out at each visit to `/coming-up`; which of them the weekend block names (ADR-0018) | Articles, Scores, Votes, Opens; tracking cancellations |
| Digest builder | Candidate selection, diversity, exploration picks, ordering, the weekly weekend block, rendering, immutable artifact | Scheduling or email delivery |
| Preference profile | Every accepted `PREFERENCES.md` version, the only copy; validation, PWA edits and restore, nightly regeneration from evidence (ADR-0010, ADR-0015) | The schedule, which n8n owns; any Google Doc |
| PostgreSQL | Article Index, Digest artifacts, compact behavioral history | n8n execution state, Miniflux content, Bookmarks |

## Core workflows

### Article Enrichment and recovery

```mermaid
sequenceDiagram
    participant N as n8n
    participant A as Agregado API
    participant I as Article Index
    participant W as Web
    participant M as AI models
    participant P as PREFERENCES.md

    N->>A: Enrich Article metadata
    A->>I: Claim canonical URL
    alt already complete
        I-->>A: Existing result
        A-->>N: Idempotent success
    else new or explicitly retryable failure
        A->>W: Fetch canonical page or use inline Bridge content
        W-->>A: Readable content
        A->>M: Summarize and tag using cheap-capable route
        A->>P: Read validated preference profile
        A->>M: Score against profile
        A->>I: Persist derived data; never persist body
        A-->>N: Complete Article Index record
    else processing fails
        A->>I: Persist retryable or terminal failure and attempt metadata
        A-->>N: Structured failure
        Note over N,A: n8n schedules bounded retries
    end
```

Canonical URL is the identity and idempotency key for ordinary Articles. An
email-only Article uses the Bridge permalink UUID when no canonical URL can be
recovered. `miniflux_entry_id` is optional provenance for troubleshooting, not
an identity and not a Decoration writeback contract in the confirmed target.

### Daily Digest artifact

```mermaid
sequenceDiagram
    participant N as n8n
    participant A as Agregado
    participant I as Article Index
    participant M as Frontier model
    participant D as Digest store

    N->>A: Get or create Digest since previous successful Digest
    A->>D: Look up immutable artifact
    alt artifact exists
        D-->>A: Existing artifact
    else artifact absent
        A->>I: Load newly enriched candidates
        A->>A: Deduplicate; quality floor; soft diversity; exploration top-up
        A->>M: One batched selection call returning ordered article IDs
        A->>D: Persist subject, HTML, text, selection and counts
    end
    A-->>N: Complete artifact
```

The candidate window is based on successful Enrichment since the previous
successful Digest, with a bounded fallback lookback. It is not a UTC
`published_at` calendar day.

### Preference evidence

```mermaid
flowchart LR
    CLICK[Article page opened from a Digest or the Edition] --> OPEN[Record first Open]
    FEEDBACK[Vote on the Article or Story page] --> VOTE[Store one current vote]
    OPEN --> INDEX[(Article Index)]
    VOTE --> INDEX
    INDEX --> REGEN[Nightly regeneration in Agregado, n8n schedules]
    EDIT[PWA editor: manual version or restore] --> PROFILE[(preference_profiles)]
    REGEN --> PROFILE
    PROFILE --> REGEN

    SILENCE[Silence] -. excluded .-> REGEN
    REPEAT[Repeated Opens] -. excluded .-> REGEN
    SAVE[Karakeep Save] -. excluded in v1 .-> REGEN
```

An Open is weak evidence; an explicit vote is strong evidence. The service
worker's pre-cache of an Edition's Article pages is not an Open: those
requests carry `X-Agregado-Prefetch`, which the Article page ignores. Silence,
repeated Opens, Bookmarks, and Karakeep data do not teach the profile in v1.

## Target API surface

| Exposure | Endpoint responsibility |
|---|---|
| Tailnet private + shared secret | Enrich or retry an Article |
| Tailnet private + shared secret | Create or retrieve a Digest artifact |
| Tailnet private + shared secret | Export bounded preference signals |
| Tailnet only | Record first Open and redirect to canonical URL (older Digests' `/r/{id}`) |
| Tailnet only | Record or replace an explicit vote (older Digests' `/f/{id}/{vote}`) |
| Tailnet only | PWA: Edition, Article page (records the first Open, takes Votes), Coming Up, Settings, manifest and service worker; POSTs only from its own origin |
| Tailnet only | Health and readiness |

The precise route names may evolve. The responsibility set is the architectural
contract. No user accounts or general application authentication are planned.
Tailscale controls network reachability; the shared secret authorizes n8n-facing
mutations.

## Data lifecycle

Article Index records, Digest artifacts, first Opens, and current explicit votes
are retained indefinitely at single-user scale. Operational logs and detailed
attempt history should be bounded separately, initially to 30 to 90 days.

Digest artifacts are immutable per logical Digest window. Preference learning
uses current compact evidence, not an unbounded raw click log.

## Removal and gap map

| Area | Current state | Target state | Gate |
|---|---|---|---|
| RSS intake | Miniflux (internal poller removed, #237) | Miniflux | Done |
| Queueing | n8n orchestration (RabbitMQ, consumers and DLQ removed, #236) | n8n orchestration and reconciliation | Reconciliation pass not built |
| Article content | Legacy PostgreSQL body mirror | Miniflux only | Migrated ownership verified in #83 |
| Newsletter intake | The Bridge: Resend receives, n8n parses and writes, Worker serves (legacy direct webhook removed, #236) | Resend receives, n8n parses and writes, Worker serves private Atom and permalinks | Done |
| Enrichment | Article Index pipeline only (legacy topic weights removed, #241) | One content-free Article Index pipeline | Done |
| Failure recovery | Failed canonical URL cannot be retried | Explicit retry transition; n8n owns schedule | New implementation slice |
| Digest | Artifact builder; n8n schedules and sends (internal cron and SMTP removed, #239) | Artifact builder only | Done |
| Candidate window | Since previous persisted Digest, by `enriched_at`, 72h fallback lookback, less the Articles an Evening Set offered as a Discovery, which stay in their Stories (#315) | Since previous successful Digest | Done |
| Preference profile | Stored in Postgres, edited in the PWA, nightly regeneration scheduled by n8n (ADR-0015, #252) | Same | One-time Doc import and n8n re-import are operator steps |
| Reader/admin UI | Legacy UI removed (#238); PWA reading surface added (#252) | Tailnet-only PWA (ADR-0013) | Live install and offline check |
| Source identity | `article_index.source_id` = Miniflux feed id, sent by n8n from #252; earlier rows have none | Same | No backfill of older rows |
| Bookmarks | Bookmark UI removed (#238); Agregado reads them from Karakeep for the Evening Set and archives those read (#309, #311) | Same (ADR-0019) | A three-week trial |
| Ingress | Agregado is tailnet-only behind the homelab-edge Caddy; the tunnel carries only the Resend webhook to n8n, from a connector outside this repo | Agregado tailnet-only; Cloudflare keeps only the Bridge route to n8n | Done (ADR-0008 amendments) |
| Model selection | One configured model | Task-tiered routing; stronger daily frontier call | Deferred bake-off #86 |

## Known decision and documentation drift

- `CONTEXT.md` and ADR-0006 still describe retaining a Miniflux entry ID for
  Decoration writeback. The confirmed target has no Decoration edge; the ID is
  optional provenance only. Those older descriptions require a focused
  amendment rather than being treated as target behavior.
- `CONTEXT.md` still calls a Save-signal the strongest preference evidence.
  The confirmed v1 target excludes Karakeep and Bookmarks from preference
  regeneration. Reintroducing that edge requires a later decision.
- ADR-0001 and ADR-0007 remain the correct description of the Bridge's public
  Resend-to-n8n ingress. ADR-0008 removes only Cloudflare routes whose origin is
  Agregado after #84 moves the app to tailnet-only access.
- ~~The running Compose configuration still reflects RabbitMQ and internal SMTP
  delivery.~~ Resolved in #85: Compose runs only `db`, `agregado` (prod
  profile) and a dev-only `adminer`. The bundled `cloudflared` service was
  removed (#240); the tunnel connector that routes the Bridge's Resend webhook
  to n8n runs outside this repository.
- The implemented Digest uses a UTC `published_at` day. The target's
  since-previous-success window is a confirmed follow-up change, not a claim
  about current behavior.

## Refactoring gates

Deep restructuring follows the ownership migration rather than preceding it:

1. Finish the Bridge's Resend-to-n8n ingestion workflow and the other target workflows.
2. Produce a final restorable legacy PostgreSQL backup.
3. Dry-run and reconcile the ownership-based migration.
4. Complete human-supervised production cutover in #84.
5. Exercise rollback while the old system remains intact.
6. Delete superseded responsibilities in #85.
7. Refactor the smaller surviving system around the target components above.

## Evidence and related decisions

- [Domain language](../../CONTEXT.md)
- [ADR-0005: Enrichment is a library; scoring is not](../adr/0005-enrichment-is-a-library-scoring-is-not-in-it.md)
- [ADR-0006: Miniflux is the Reader backend](../adr/0006-miniflux-is-the-reader-backend-not-a-service.md)
- [ADR-0007: Resend, n8n, and Worker Bridge split](../adr/0007-resend-n8n-cloudflare-split-for-newsletter-ingestion.md)
- [ADR-0008: Agregado is tailnet-only](../adr/0008-agregado-is-tailnet-only.md)
- [Article Index orchestration contract](../article-index-api.md)
- [#77: Enrich one Miniflux Article](https://github.com/ffrt-labs/agregado/issues/77)
- [#79: Generate a complete ranked daily Digest artifact](https://github.com/ffrt-labs/agregado/issues/79)
- [#80: Capture explicit feedback](https://github.com/ffrt-labs/agregado/issues/80)
- [#81: Regenerate PREFERENCES.md](https://github.com/ffrt-labs/agregado/issues/81)
- [#83: Ownership-based migration](https://github.com/ffrt-labs/agregado/issues/83)
- [#84: Production cutover](https://github.com/ffrt-labs/agregado/issues/84)
- [#85: Remove the superseded system](https://github.com/ffrt-labs/agregado/issues/85)

## Excalidraw v2

The Mermaid views intentionally separate context, components, sequences, and
migration state. An Excalidraw version should preserve those as separate frames
rather than compressing them into one canvas. Use stable colors for ownership:
Agregado, orchestrator, external authorities, and legacy-to-delete. Do not add
new edges in Excalidraw that are absent from the version-controlled model.
