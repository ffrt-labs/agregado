# Bridge and Agregado n8n workflows

Six workflows live here, all in this repo per
`docs/architecture/ecosystem.md`'s "n8n workflow source model": the Bridge
(ADR-0007), which receives Resend's `email.received` webhook and writes the
Worker's D1/R2 stores; Article enrichment (#144), which reacts to Miniflux's
`new_entries` webhook and calls Agregado's enrichment API; and Daily digest
(#145), which on a schedule fetches Agregado's persisted Digest artifact and
sends it as email; and Preferences sync (#191, ADR-0015), which every night
has Agregado regenerate PREFERENCES.md from the reader's votes and Opens;
Saved links (#308, ADR-0019), which every hour saves the links in the Todoist
Inbox to Karakeep; and Evening notification (#313, ADR-0019), which asks
Agregado whether the Evening Set's notification is due and sends it. Bridge spec:
[`docs/newsletter-ingestion-resend-n8n-plan.md`](../docs/newsletter-ingestion-resend-n8n-plan.md).

- `src/` — all three workflows' logic as plain CommonJS modules (Svix/Miniflux
  signature checks, identity, ADR-0004 canonical-URL chain, the two sanitizer
  policies, asset inlining, SQL, the enrich request builder, the digest
  date/idempotency and request builder). Unit-tested; `npm test`.
- `scripts/build-workflow.js`, `scripts/build-article-enrichment.js`,
  `scripts/build-daily-digest.js` — bundle `src/` into each Code node and emit
  `workflows/newsletter-ingest.json`, `workflows/article-enrichment.json`, and
  `workflows/daily-digest.json` respectively (shared bundling logic in
  `scripts/lib/nodes.js`). **Edit `src/`, run `npm run build`, commit the
  JSON.** A test fails if any committed JSON drifts from its generator.
- `workflows/newsletter-ingest.json` — the committed export (#125). Sync to the
  live instance is manual: `n8n import:workflow --input=...`, or paste into the
  editor. (An API/CLI-driven sync is still unspecified — see the plan.)
- `workflows/article-enrichment.json` — the committed export (#144), same
  manual sync.
- `workflows/daily-digest.json` — the committed export (#145), same manual
  sync.
- `workflows/preferences-sync.json` — the committed export (#191), built by
  `scripts/build-preferences-sync.js` from `src/preferences.js`; same manual
  sync.

- `workflows/evening-notification.json` — the committed export (#313), built by
  `scripts/build-evening-notification.js` from `src/eveningnotification.js`;
  same manual sync. It is committed inactive: activate it after import, or no
  notification is sent.

## Newsletter ingest: flow

```
Webhook (raw body) → Verify Svix → [401 if bad]
  → Fetch email (Resend) → Alias query → Lookup source (D1)
  → Build entry → [200 no-op if unknown/pending]
  → Capture assets → Sign R2 request → Write R2 → Upsert D1 → 200
any node's error output → Claim alert (D1) → Notify (first time only) → Fail execution
```

Fail-loud: the last node returns non-2xx so Resend redelivers (~27h). Both
writes are keyed on `hash(Message-ID)` (the Message-ID as received from Resend,
rewritten on inbound), so a retry overwrites, never duplicates.

## Enrichment (deviation from plan step 9)

The plan had n8n call `POST /api/private/articles/enrich` inline at ingest. That
endpoint requires a Miniflux `entry_id` (`internal/articleindex/service.go`),
which does not exist until Miniflux polls the feed. So this workflow does **not**
enrich. Enrichment runs on the separate Miniflux `new_entries` workflow below:

1. Miniflux polls `/feed/{source}.atom`, creates the entry, fires `new_entries`.
2. `article-enrichment.json` sees an entry whose URL is `{BRIDGE_ORIGIN}/p/{uuid}`
   (an email-only Article; `canonical_url` for the request is that permalink).
3. It reads `readable_content` for that permalink from D1
   (`SELECT readable_content FROM entries WHERE permalink_uuid = ?`) and sends
   it as `bridge_content`. Agregado never fetches the permalink.

Entries with a recovered canonical URL are enriched by the normal path: the
Article Index is keyed on that URL and the Reader fetches it.

## Article enrichment: flow (#144)

```
Webhook (raw body) → Verify signature → [401 if bad]
  → Respond 200 (Miniflux gets no redelivery on failure, so ack immediately)
  → Parse entries (one item per Miniflux entry)
  → Determine bridge match
     bridge permalink → Lookup bridge content (D1) → Attach bridge content ┐
     ordinary Article  ───────────────────────────────────────────────────┤
                                                                            ↓
  → Build enrich request → Call POST /api/private/articles/enrich
any node's error output (post-Parse-entries) → Entry failed
  → Alert claim query (D1) → Notify (first time only) → Fail execution
Call enrich API's error output → Classify enrich failure
  → retryable & under 3 attempts → Wait (2s/4s/8s backoff) → Call enrich API again
  → terminal, or retries exhausted → Alert claim query (same as above)
```

Fire-and-forget, unlike Resend/Bridge: `docs/architecture/ecosystem.md`'s
reliability model notes Miniflux delivers `new_entries` with no redelivery on
failure, so this workflow acknowledges the webhook immediately and does its
own retrying, rather than relying on a non-2xx response. The enrich endpoint
is idempotent per `canonical_url` (#77's AC2), so a retried or duplicate
`new_entries` event for the same entry is a safe no-op on Agregado's side.

## Daily digest: flow (#145)

```
Schedule (0 8 * * * Europe/Berlin) → Build digest request
  → Get digest (POST /api/private/digests/{today}) → Send digest email
  → Check empty digest → [alert branch if the Digest selected nothing]
any node's error output → Digest fetch failed / Classify send failure
  → Alert claim query (D1) → Notify (first time only) → Fail execution
```

`internal/digestartifact`'s package comment says it directly: "n8n owns
delivery — it intentionally has no scheduler or delivery code." This workflow
is that delivery: no selection, ranking, or rendering logic here, only
fetching the already-built artifact and sending its `Subject`/`HTML`/`Text`
verbatim (all of that is #79's).

The endpoint is idempotent per date (#79's AC8) — calling it again for the
same date re-returns the already-persisted artifact rather than making
another model call. `Send digest email`'s failure branch exploits that
directly: `Classify send failure` counts the attempt and, under
`MAX_SEND_RETRIES` (3, with 2s/4s/8s backoff, the same shape as
`article-enrichment.json`'s retry loop), `Wait before retry` loops back to
**`Get digest`**, not to `Send digest email` — a retry re-fetches the
persisted artifact rather than resending whatever this execution happened to
be holding, satisfying the issue's "no duplicate model call, no regenerated
content" criterion as the literal control flow rather than as an incidental
property of idempotency. A `Get digest` failure (Agregado unreachable, bad
response) goes straight to the alert branch with no retry of its own, the
same precedent `article-enrichment.json`'s D1 lookups set: only the one step
whose failure the issue specifically calls out for backoff retries.

Exhausted retries and a `Get digest` failure both reach the same
D1-claim-then-notify alert branch as the other two workflows
(`BRIDGE_ALERT_URL`), satisfying docs/architecture/ecosystem.md's reliability
model (`SEND -->|failure| RETRY`, `ERROR --> ALERT`) and this ticket's reason
for existing: the digest-send path must never be as unobservable as #44
describes for the legacy scheduler.

An empty Digest is still sent (#79's AC12), then `Check empty digest` routes
it to the same alert branch with Agregado's `EmptyReason` (no Articles
finished Enrichment in the window, or the selection model chose none of
them). Agregado does not persist an empty artifact, so re-running the
workflow for that date after fixing the cause regenerates it instead of
re-sending the empty one. The alert claim is keyed on the date, so an empty
Digest and a send failure on the same day notify once between them.

## Preferences sync: flow (#191, reduced in #252)

```
Schedule (30 6 * * * Europe/Berlin) → Build requests
  → Regenerate (POST /api/private/preferences/regenerate)
  → Describe change → [ends here when nothing changed]
  → Notify change (BRIDGE_ALERT_URL: the bullets added and removed)
Regenerate's error output → Describe failure → Notify failure → Fail execution
```

PREFERENCES.md is edited in Agregado's PWA (Settings) and lives only in
Agregado's database (ADR-0015). This workflow is only the nightly schedule:
it neither reads nor writes Google, and Agregado still schedules nothing.

- `Regenerate` makes no model call when there is no evidence. Output that
  fails Agregado's validation is asked for once more; if that fails too, it is
  rejected (`502`), and the accepted profile stays in place. Two calls take at
  most two `AI_REQUEST_TIMEOUT`s (3 minutes at the default), inside the 5
  minutes n8n waits when a node sets no timeout.
- A changed profile becomes current with no review step. Agregado returns the
  profile it replaced (`previous`), so `Notify change` lists the bullets added
  and removed; restoring an earlier version in the PWA's Settings is the
  rollback.
- A hand edit in the PWA takes effect at once; it needs no run of this
  workflow.

## Saved links: flow (#308, ADR-0019)

```
Schedule (47 * * * *) → Save links → Anything to report? → [ends here when not]
  → Notify failure (BRIDGE_ALERT_URL) → Fail execution
```

`Save links` runs `src/savedlinks.js`: it reads the Inbox and, for each task
that is a link to read, saves a Bookmark, then comments on the task and
completes it. It calls neither Agregado nor a model.

- **What is saved:** a task with no label that is only a link, or any task with
  the `read` label and one link. The task's other words, description, subtasks
  and comments go into the Bookmark's note: they are why it was saved.
- **What is left alone:** a link with other words and no `read` label, a task
  with another label, maps, recurring tasks, several links, and anything that
  looks like it holds a password or code.
- **A task changes only after the save is confirmed.** The note ends with
  `todoist:<task id>`, so a run that stopped halfway is finished by the next one
  with no duplicate. A URL that is already bookmarked keeps its note and gets
  the new text added; if it was archived it is un-archived, so that it comes back
  in the Evening Set.
- **Failures** leave the task open for the next hour. Each is alerted once, then
  daily while it lasts, by task link and status only: never the task's text.

## Evening notification: flow (#313, ADR-0019)

```
Schedule (*/5 * * * *) → Ask and send → Anything to report? → [ends here when not]
  → Notify failure (BRIDGE_ALERT_URL) → Fail execution
```

`Ask and send` runs `src/eveningnotification.js`:

1. `POST /api/private/evening/notification`. Agregado answers `{"due":false}`,
   or yes with the evening, title, text and link. It decides everything: the
   time (Settings, 08:15 Europe/Berlin unless changed, following summer time),
   whether something is waiting, whether the set needs its reminder at 18:00, and
   whether the messages are on. Before one is due, asking builds no Evening Set. A
   no can have a `reason`, which this ignores.
2. On a yes, it sends the title and text to the Telegram group
   `TELEGRAM_READING_CHAT_ID`, through the bot of `TELEGRAM_BOT_TOKEN`. Failures
   do not go there but to `BRIDGE_ALERT_URL`, with the other workflows'.
3. `POST /api/private/evening/notification/{evening}/sent` tells Agregado that it
   went out.

- **Every poll also matches Bookmarks to the Goals.** Agregado makes up to three
  short model calls with each, in the background after its answer, and 120 a UTC day
  at most. That is most of what this workflow does all day, so leave it active with
  the notification off in Settings: without it, links from before the first Evening
  Set never come back.
- **At most one message and one reminder a day.** Agregado says yes once to each and stores it first.
  A send that fails is not repeated, because the channel may have taken the
  message and lost the answer: that one is left out, and the execution fails
  so that it shows in n8n. Do not turn on retries for the node, and do not re-run
  a failed execution to resend: Agregado says no.
- **Only confirmed sends count** towards turning itself off after 7 ignored
  evenings, so a broken channel does not turn the notification off. The
  confirmation is safe to repeat and is tried three times.
- **A failed poll** (Agregado or its database down) is alerted when it is the third
  in a row, then once a day while it lasts, by status only. Karakeep being down is
  no failure: Agregado answers no with a reason, nobody is alerted, and the Evening
  Set's page says it. Agregado still says yes up to an hour after the set time, so
  a short outage of either only delays the message.
- Successful executions are not saved (there are 288 a day); failed ones are.

## Configuration (n8n)

Environment on the n8n container, newsletter ingest:

| Variable | Purpose |
|---|---|
| `NODE_FUNCTION_ALLOW_EXTERNAL=cheerio` | Code nodes may `require('cheerio')` (#120) |
| `NODE_FUNCTION_ALLOW_BUILTIN=crypto` | Svix HMAC, hashing |
| `RESEND_WEBHOOK_SECRET` | `whsec_...` signing secret |
| `BRIDGE_PERMALINK_SECRET` | keys the permalink UUID (see below); generate once, never rotate |
| `CF_ACCOUNT_ID`, `BRIDGE_D1_DATABASE_ID`, `BRIDGE_R2_BUCKET` | D1 REST + R2 S3 endpoints |
| `BRIDGE_R2_ACCESS_KEY_ID`, `BRIDGE_R2_SECRET_ACCESS_KEY` | R2 SigV4, hand-signed in `Sign R2 request` (see below) |
| `BRIDGE_ALERT_URL` | plain-text POST endpoint for failures. On the homelab it is a Healthchecks.io check's `/fail` address: it alerts only when that check goes from up to down, and is no channel for messages |

Credentials to select after import: HTTP Header Auth `Resend API`,
HTTP Header Auth `Cloudflare API` (D1 edit). `Write R2` needs no credential —
it sends a request pre-signed by `Sign R2 request` (see below).

Env access in Code nodes must not be blocked (`N8N_BLOCK_ENV_ACCESS_IN_NODE=false`).
Also set the webhook path suffix (`resend-REPLACE_WITH_RANDOM_SUFFIX`) to match the
tunnel rule (Cloudflare dashboard; the tunnel connector runs outside this repo, see
ADR-0007's 2026-11-16 amendment), and apply `email-worker/migrations/0002_ingest_alerts.sql` to D1.

Environment on the n8n container, article enrichment (#144) — shares
`NODE_FUNCTION_ALLOW_BUILTIN`, `CF_ACCOUNT_ID`/`BRIDGE_D1_DATABASE_ID`, and
`BRIDGE_ALERT_URL` with newsletter ingest above:

| Variable | Purpose |
|---|---|
| `MINIFLUX_WEBHOOK_SECRET` | verifies `X-Miniflux-Signature` on the `new_entries` webhook |
| `BRIDGE_ORIGIN` | the Bridge's origin, with scheme: `https://email-worker.f11s.workers.dev` (see below); matches an entry's URL against `{BRIDGE_ORIGIN}/p/{uuid}` to recognise a Bridge permalink |
| `AGREGADO_BASE_URL` | Agregado's tailnet base URL (ADR-0008); `/api/private/articles/enrich` is appended |
| `ENRICHMENT_SECRET` | shared secret sent as `X-Enrichment-Secret` (`docs/article-index-api.md`) |

**The Bridge's host.** Feeds and permalinks are served from
`email-worker.f11s.workers.dev`. The intended hostname is
`bridge.felipefreitas.dev`, but its DNS record doesn't exist yet (ADR-0008,
2026-09-30 and 2026-11-14 amendments). `BRIDGE_ORIGIN` must be the origin
Miniflux subscribes to, or no permalink matches. `scripts/verify-ingest.sh`
takes the same host as `BRIDGE_HOST`, which is the hostname only, without a
scheme: `email-worker.f11s.workers.dev`, not `https://email-worker.f11s.workers.dev`.
Moving to the custom domain means changing both values and every Miniflux feed
URL.

Credentials to select after import: none beyond `Cloudflare API` (D1 edit,
shared with newsletter ingest) — the enrich and Miniflux-facing calls use
plain header parameters, not an n8n credential.

Set the webhook path suffix (`miniflux-new-entries-REPLACE_WITH_RANDOM_SUFFIX`)
to match the tunnel rule and Miniflux's configured webhook URL, and set
Miniflux's webhook secret to the same value as `MINIFLUX_WEBHOOK_SECRET`.

Environment on the n8n container, daily digest (#145) — shares
`CF_ACCOUNT_ID`/`BRIDGE_D1_DATABASE_ID`, `BRIDGE_ALERT_URL`, `AGREGADO_BASE_URL`,
and `ENRICHMENT_SECRET` with article enrichment above (the digest artifact
endpoint checks the same `X-Enrichment-Secret` as the enrich endpoint —
`cmd/agregado/main.go` wires both handlers from the same `cfg.Enrichment.Secret`):

| Variable | Purpose |
|---|---|
| `DIGEST_RECIPIENT_EMAIL` | the digest's recipient address — never committed |
| `DIGEST_FROM_EMAIL` | the digest's from address |

Credentials to select after import: an SMTP credential (e.g. `Digest SMTP`) on
`Send digest email`, plus `Cloudflare API` (D1 edit, shared with the other two
workflows) on the alert branch. The exact SMTP/email provider is an explicitly
deferred decision (`docs/architecture/ecosystem.md`, "Explicitly deferred
decisions") — this workflow uses n8n's generic `emailSend` node rather than a
provider-specific one so that choice stays open.

n8n owns the digest's schedule: the schedule node's cron expression
(`0 8 * * *`, Europe/Berlin) is the only place it is set. Agregado no longer
schedules or sends a digest (#85); change the cron in
`scripts/build-daily-digest.js` and run `npm run build`.

Environment on the n8n container, preferences sync (#191): it uses only
`AGREGADO_BASE_URL`, `ENRICHMENT_SECRET` and `BRIDGE_ALERT_URL`, shared with
the workflows above. Since #252 it has no Google credential and no
`PREFERENCES_DOC_ID`.
No Cloudflare credential: this workflow does not use the D1 alert claim, because
it runs once a day.

Environment on the n8n container, saved links (#308) — shares
`BRIDGE_ALERT_URL` with the workflows above and needs no credential:

| Variable | Purpose |
|---|---|
| `TODOIST_API_TOKEN` | reads the Inbox, comments and completes |
| `TODOIST_INBOX_PROJECT_ID` | the Inbox's project ID, the only project it reads |
| `KARAKEEP_ADDRESS` | Karakeep's origin, e.g. `http://karakeep:3000` |
| `KARAKEEP_API_KEY` | Karakeep API key |

Environment on the n8n container, evening notification (#313) — shares
`AGREGADO_BASE_URL`, `ENRICHMENT_SECRET` and `BRIDGE_ALERT_URL` with the workflows
above and needs no credential:

| Variable | Purpose |
|---|---|
| `TELEGRAM_BOT_TOKEN` | the bot that sends it; the deploy alerts use the same one |
| `TELEGRAM_READING_CHAT_ID` | the group for reading, apart from the one for errors; the bot must be a member |
The link in the message is Agregado's
own `PUBLIC_BASE_URL`; when that is unset the message has no link. The phone
opens it only while it is on the tailnet.

The Daily digest sets its own timezone, `Europe/Berlin`, in its settings, so the
cron fires at 08:00 the reader's time. Without it, n8n reads the cron in
`GENERIC_TIMEZONE` (`America/Chicago` on the homelab), which sent the Digest
at 15:00 Berlin time. The Digest's date key stays the UTC day; 08:00 Berlin is
always the same UTC date.

## Deliberate deviations from the plan

- **Permalink UUID is an HMAC of `hash(Message-ID)`**, not the bare hash. The
  Message-ID is the one Resend delivers (rewritten on inbound, so the publisher
  does not choose it), and the bare hash is also the public Atom `<id>`. The
  HMAC keeps the "unguessable" permalink from being derivable from it. Still
  deterministic, so retries agree.
- **Alerts are keyed on the webhook's `svix-id`** (stable across Resend
  redeliveries), not `hash(Message-ID)`, because a failure in content fetch
  happens before the Message-ID is known.
- **`Write R2` is hand-signed (AWS SigV4) in a Code node (`src/sigv4.js`)**,
  not authenticated via n8n's predefined AWS credential type. That built-in
  signer doesn't reliably add the `x-amz-content-sha256` header for
  S3-compatible hosts outside `*.amazonaws.com`, and R2 rejects requests
  missing it; n8n's own dedicated AWS S3 node also doesn't honor a custom S3
  endpoint at all, so it always targets real AWS. Hand-signing, the same
  approach this workflow already uses for the Svix signature, sidesteps both.
- **Article enrichment acknowledges the Miniflux webhook before enrichment
  completes**, and retries/backoff happen inside the workflow (a `Wait` node
  loop) rather than via webhook redelivery — Miniflux, unlike Resend/Svix,
  does not redeliver a failed `new_entries` webhook
  (`docs/architecture/ecosystem.md`'s reliability model, ADR-0006's rejected
  "trusting Miniflux's delivery pattern" alternative).
- **Only the `Call enrich API` step retries with backoff.** D1 lookup
  failures (`Lookup bridge content`) go straight to the alert branch, same as
  newsletter-ingest's D1/R2 calls — this workflow doesn't introduce a second,
  differently-shaped retry mechanism for those.
- **No separate "fetch entry details from Miniflux" call.** #144's step 2
  reads that way, but Miniflux's `new_entries` webhook payload already embeds
  each entry's `id`, `url`, `title`, `author`, and `published_at` in full —
  everything `Build enrich request` needs — so `Parse entries` reads them
  straight off the webhook body instead of making a redundant `GET` back to
  Miniflux for the same data.
- **Miniflux's own entry content is sent as `feed_content`** (#184).
  `new_entries` already embeds each entry's `content`, so `Parse entries`
  passes it through and `Build enrich request` includes it (trimmed, capped at
  200,000 characters to stay under the endpoint's 1 MiB body limit; omitted
  when empty). Agregado uses it only when fetching the canonical URL fails or
  returns nothing, producing a `[content: partial]` Summary instead of a failed
  Article (`docs/article-index-api.md`). It is sent for every entry, bridge
  permalinks included; when the fetch succeeds it is ignored.
- **`source_id` is the Miniflux feed id** (#252). Every Source, RSS or
  Newsletter, is a Miniflux feed (ADR-0006), so Agregado uses the feed id as
  its Source id: the PWA's Settings list Miniflux's feeds and store each one's
  type (Outlet, Voice, Roundup, Listings) under that id. `Parse entries` keeps each
  entry's `feed_id` (falling back to the payload's `feed.id`) and `Build
  enrich request` sends it as a string. Until #252 it was never sent, so
  Articles enriched before then have no Source.
- **A send-failure retry loops back to `Get digest`, not `Send digest
  email`.** The issue's acceptance criteria call for a retry to "re-fetch,
  not regenerate"; since the GET-digest-equivalent call is idempotent per
  date, re-fetching and resending identical in-memory data are
  behaviorally the same, but looping through the fetch node makes that the
  literal control flow the criteria describe rather than an incidental
  property of idempotency someone could break by refactoring the retry loop
  later.
- **`Classify send failure` counts attempts via self-reference
  (`$('Classify send failure')`), not via the error item.** Because the
  retry loops back through `Get digest`, a successful re-fetch replaces
  `$json` with the artifact response (`Subject`/`HTML`/`Text`/`ID`), which
  carries no `attempt` field — unlike `article-enrichment.json`'s retry loop,
  which loops back directly to the failing call and so can keep `attempt` on
  the error item itself. This node's own last output in the execution is the
  only value that survives a successful fetch sandwiched between failures,
  so it is the counter of record; self-reference throws on the first failure
  (the node has not run yet), which doubles as the "start at 0" case.
- **No separate terminal-vs-retryable classification for send failures**,
  unlike `article-enrichment.json`'s 4xx check in `classifyEnrichFailure`.
  The issue groups "SMTP auth, network, transient provider error" together
  under the same retry/backoff rule rather than carving out a terminal
  class, so `Classify send failure` only counts attempts.

## Verification status

**`saved-links.json`** has run in a real n8n 2.39.6 on its schedule against fake
Todoist and Karakeep servers: saving, completing, leaving tasks alone, and one
alert for a failure that lasted three runs. It has not yet run against the real
services.

**`evening-notification.json`** has only its unit tests, which run the bundled
Code node with a fake HTTP helper. It has not run in a real n8n, and neither the
message nor the tap on it has been tried on the phone.

Unit tests cover everything with logic, including `src/sigv4.js` against an
independently-computed (via `openssl`, not this module) signature,
`src/miniflux.js`/`src/enrich.js`'s Miniflux parsing, bridge-permalink
matching, and enrich-request building, and `src/digest.js`'s UTC date key and
persisted-artifact URL building.

**`daily-digest.json`'s happy path has been verified against the live
stack** (n8n, Agregado, and Resend's SMTP relay) — manually triggering the
workflow against real enriched content confirmed:

- `Get digest` reaching the real `POST /api/private/digests/{date}` endpoint
  with the correct `X-Enrichment-Secret` and idempotently returning the same
  persisted artifact across repeated calls for the same date.
- `Send digest email` delivering the fetched `Subject`/`HTML`/`Text`
  unmodified via a real SMTP credential (Resend's `smtp.resend.com` relay) —
  the email actually arrived.

This same live exercise found and fixed three real bugs along the way (all
on the Agregado side, not this workflow): `digestartifact`'s handler logged
nothing on failure (#152), `AI_REQUEST_TIMEOUT`'s 30s default was too tight
for the configured reasoning model (#153), and that model wraps its JSON
answer in a ` ```json ` code fence that the decoder choked on (#156) — plus
`DIGEST_RECIPIENT_EMAIL`/`DIGEST_FROM_EMAIL` were missing from n8n's own
deploy entirely (`ffrt-labs/homelab-apps#21`), easily confused with the
same-named, unrelated env var on Agregado's own (now-removed) legacy mailer.

**Still unverified**: the Schedule Trigger actually firing on its own cron
(every test so far has been a manual execution, not a real 8am trigger), and
the retry-with-backoff / alert branches (`Classify send failure` → `Wait
before retry` → re-fetch, and the D1-claim/Notify path) — no genuine SMTP or
fetch failure occurred during live testing to exercise them end to end.
Node parameters for the Schedule Trigger and the generic `emailSend` node
were otherwise written from n8n's documented shapes, now confirmed correct
for the paths actually exercised.

**`article-enrichment.json` has been verified against the live stack**
(n8n 2.39.6, Agregado, and the Bridge's D1) — a correctly HMAC-signed
synthetic `new_entries` webhook was fired at the deployed workflow and all of
the following were confirmed live, not just in unit tests:

- The happy path: fetch → preferences read → summarize → categorize → score
  → `article_index` row with `status: complete` and a populated
  `score`/`tags`/`summary`.
- Idempotency: resending the same `entry_id`/`canonical_url` returns
  `created: false` against the existing row rather than erroring or
  duplicating (the `canonical_url UNIQUE` constraint plus `Process()`'s
  early return in `internal/articleindex/service.go`).
- The terminal path: a bad `X-Miniflux-Signature` gets a `401` from
  `Verify signature` and never reaches `Call enrich API` or the alert branch.
- The retryable path: with Agregado briefly unreachable, `Call enrich API`
  retries 3 times (2s/4s/8s backoff) with `classification: "retryable"`, then
  `Classify enrich failure`/`Entry failed`'s approach of recovering
  `entry`/`body`/`attempt` from `$('Build enrich request')`/
  `$('Determine bridge match')` instead of trusting the error item works as
  designed, `Claim alert` and `Notify` both fire, and the execution ends
  failed for visibility. `n8n-nodes-base.if`'s `combineOperation` on
  `Retry enrich?` does AND its `boolean` and `number` conditions as intended.
- The bridge-permalink branch: resolving a real `permalink_uuid` from the
  Bridge's D1, attaching its `readable_content` as `bridge_content`, and
  completing enrichment without a live fetch. This live run caught a real
  bug — `Attach bridge content` read `entry` off `Lookup bridge content`'s
  HTTP response, which doesn't carry it (an HTTP node's output replaces
  `$json` rather than merging with it); fixed to recover `entry`/
  `permalinkUuid` from `$('Determine bridge match')` instead, the same
  pattern `Entry failed` already used correctly.

Two infra gaps surfaced during this same live exercise, both now fixed: the
`agregado` service's own compose/deploy never actually passed it
`ENRICHMENT_SECRET`/`PREFERENCES_PATH` (only n8n's side had been wired), and
nothing bind-mounted `PREFERENCES_PATH`'s directory into the container.

**`newsletter-ingest.json` remains unverified against a live n8n, Resend, D1
or R2** — node parameters (raw-body binary property, `$env` access,
error-output wiring, retry-loop item shape across `Wait`) were written from
each system's documented shapes and still need exercising live, per
#126/#138's precedent. The hand-signing approach in `Sign R2 request`
specifically replaced an earlier predefined-AWS-credential approach that
*was* exercised live and failed against a real R2 bucket (missing/wrong
`x-amz-content-sha256`); the replacement itself is still pending that same
live exercise.

## Known gaps (from review)

- The permalink CSP is a `<meta>` tag; a response header from the Worker would be stronger.
  CSS `url()` and non-beacon tracking images can still leak viewer IPs.
- `aliasFromRecipients` uses the first recipient only and keeps `+tag`.
- If `Verify Svix` (or article enrichment's `Verify signature`) itself
  throws, the alert branch cannot read its context; the execution still
  fails loudly, but no alert fires for that specific failure.
- Article enrichment's retry loop caps at 3 attempts (2s/4s/8s backoff) and
  then alerts; there is no separate reconciliation pass — deliberately out of
  scope per #144 (a follow-up ticket once this fast path is live and proven).
- Daily digest's schedule (`0 8 * * *`) is hard-coded in the workflow; n8n's
  Schedule Trigger node has no `$env` access. There is no reconciliation pass
  (N/A per the issue — the daily schedule is the only trigger).
