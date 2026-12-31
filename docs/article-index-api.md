# Article Index enrichment API

n8n calls `POST /api/private/articles/enrich` after it receives Miniflux's
`new_entries` webhook and has fetched the entry details. It sends the configured
`ENRICHMENT_SECRET` in `X-Enrichment-Secret`.

```json
{
  "entry_id": 42,
  "source_id": "7",
  "canonical_url": "https://example.com/articles/a-real-article",
  "title": "A real Article",
  "author": "Optional author",
  "published_at": "2026-09-14T12:00:00Z"
}
```

`source_id` (optional) is the Miniflux feed id the entry came from, as a string. Every
Source is a Miniflux feed, so it is the Article's Source; Source types are stored under it
(#252). n8n sends it from #252 on; older Articles have none.

For an Email-only Article, n8n uses its unguessable bridge permalink as
`canonical_url` and adds `bridge_content`. Agregado does not fetch that URL;
the bridge-provided content is used only while producing derived fields and is
never stored in the Article Index.

`feed_content` (optional) is Miniflux's own content for the entry. It is used only when
fetching the canonical URL fails or returns nothing; the Summary is then built from it and
marked `[content: partial]`. Without it, a failed fetch fails the Article.

`summary` is a JSON string (prefixed `[content: partial]` + newline when built from feed content) `{"kind","claims"(≤3),"entities"(≤6)}` (ADR 0009). If the model
errors or returns invalid JSON it is the lead extract instead (title, newline, first 150
words), so consumers must accept both. Each AI call logs `ai: usage` with token counts and an
estimated Neuron cost; the structured Summary was measured at ~520 Neurons/day for 10 candidates.

The canonical URL is the idempotency key. A first request returns `201`; any
repeat returns `200` with the existing processing status and makes no fetch or
model call. The Index stores its identifying fields, summary, tags, score, and status only.

Scoring receives the accepted PREFERENCES.md from Agregado's own database, with the
`(example:` placeholder bullets removed (ADR-0010). Until a profile has been stored,
Enrichment fails with "no preference profile has been stored yet".

An entry from a Source typed Listings becomes no Article (ADR-0018). The request and the
`201`/`200` answers are the same, but `id` names the issue's claim, which has no Summary, tags,
Score or page; its Happenings are listed at `/coming-up`.

## Preference profile

The profile is edited in the PWA (Settings > PREFERENCES.md): a save is a `manual`
version, and restoring an earlier version saves its content as a new `manual` version
(ADR-0015). The endpoints below are n8n's and scripts'; all three take the same
`X-Enrichment-Secret`.

- `PUT /api/private/preferences`: the body is the profile as Markdown (n8n no longer
  calls it; it stays for scripted imports).
  Agregado validates and stores it and answers `{"changed": bool}`. If the profile has the
  wrong shape, it answers `400` with the reason. The shape is an H1 `PREFERENCES`, an
  optional intro paragraph, and exactly the four bullet-only H2 sections *Topics I want*,
  *Topics I skip*, *Sources I trust* and *Kinds of articles I skip*, in at most 8 KiB.
- `GET /api/private/preferences`: returns the accepted profile as Markdown, or `404`.
- `POST /api/private/preferences/regenerate`: rewrites the profile from current votes
  (strong evidence) and first Opens (weak evidence) in one model call, or two when the
  first answer is rejected. It answers
  `{"profile", "previous", "changed", "signals"}`; `previous` is the profile it started
  from, which n8n diffs for its notification. With no evidence it changes nothing and makes no
  model call. If the model's output fails validation, Agregado asks once more, giving it the
  rejected answer and the reason; if that fails too, it answers `502` and keeps the accepted
  profile. A failed model call is not repeated. Before any profile is stored, it answers `409`.

## Goals

The reader's Goals (ADR-0019) are written in the PWA (Settings > Goals). `GET
/api/private/goals`, with the same `X-Enrichment-Secret`, returns them all, active and
Parked:

```json
{
  "version": "5f0c3a9be1d27c44",
  "goals": [
    {"id": 1, "title": "Learn sailing", "why": "A trip in spring", "active": true, "activated_at": "2026-05-04T18:30:00Z"}
  ]
}
```

At most three are active. `version` changes whenever an active Goal is added, reworded,
Parked or removed, so a match stored under another version is stale. `activated_at` is when
the Goal last became active, kept while it is Parked, or `null` if it never was.

## The evening notification

n8n asks every few minutes whether to send the Evening Set's message or its reminder
(ADR-0019, `n8n/README.md`), with the same `X-Enrichment-Secret`.

`POST /api/private/evening/notification` answers `{"due": false}`, or:

```json
{
  "due": true,
  "evening": "2026-12-29",
  "title": "To Read",
  "text": "3 things to read are waiting, about 14 minutes.\nhttps://agregado.example/evening",
  "link": "https://agregado.example/evening"
}
```

It says yes at the time in Settings, and at 18:00 Berlin once more when the set was not used
by then (`text` then starts with "Reminder: "). It is a `POST` because it says yes **once an evening at most to each**: whoever is told yes
must send it, and asking again answers no. `link`, and the line in `text`, are absent
when `PUBLIC_BASE_URL` is unset. When Karakeep does not answer it is
`{"due": false, "reason": "the saved links cannot be reached"}`, which uses nothing up.

Every call, whatever the answer, also has up to three Bookmarks matched to the active
Goals in the background, 120 a UTC day at most (`internal/eveningset`, `MatchMore`).

`POST /api/private/evening/notification/{evening}/sent` records that it went out
(`204`, safe to repeat; `404` when that evening was never due). Without it, the evening
does not count towards the 7 ignored in a row that turn the notification off.

## Preference-regeneration evidence

n8n retrieves `GET /api/private/preferences/signals` with the same
`X-Enrichment-Secret`. The response contains one object per Article with usable
Reader evidence, including its title, canonical URL, compact derived fields,
first Open (if any), and current explicit vote (if any):

```json
{
  "signals": [{
    "article_id": "d9b6cfce-661c-4c71-8ff1-55b387ca3e6a",
    "canonical_url": "https://example.com/articles/a-real-article",
    "title": "A real Article",
    "tags": ["technology"],
    "opened_at": "2026-09-15T07:30:00Z",
    "vote": "up"
  }]
}
```

An Open is one weak positive signal: repeated opens preserve the first timestamp
and do not create rows or weight. `up` and `down` are the one current, strong
explicit signal; a later opposite vote replaces it. Articles without either
signal are omitted. The endpoint reads only the Article Index, Stories and their
feedback tables, so silence, Bookmarks, and Karakeep data cannot influence a proposal.

A Story with an Open or a Vote (#253) is one more object, never one per member
Article: `{"kind": "story", "story_id", "title"` (its headline)`, "tags"` (its
tag)`, "sources", "coverage", "section", "opened_at", "vote"}`.

n8n asks Agregado to regenerate the whole profile nightly; Agregado stores the result as
a `regenerated` version only after validation (the same shape as above). A failed
generation or validation leaves the accepted profile unchanged. Restoring an earlier
version in the PWA is the rollback. A profile saved by hand is sufficient before evidence
exists.

## Live verification

After applying migrations `000017` and `000020`, send one real Miniflux Article through n8n
and verify a single `article_index` row has `processing_status = 'complete'`
with `summary`, `tags`, and `score` populated. Confirm no body/content column
exists in `article_index`, then replay the same request and confirm the row
count and AI request log are unchanged.

Open the resulting Digest's `GET /articles/{article-index-id}` link (the PWA Article
page; older Digests' `GET /r/{article-index-id}` behaves the same) twice. Confirm that
`article_index.opened_at` is set by the first request and unchanged by the
second, then retrieve `/api/private/preferences/signals` and confirm the
Article appears once with that timestamp and its current vote. Reverse
`000020`, confirm the column and index are removed, then reapply it and repeat
the check. This is intentionally a live check per ADR-0002; Docker is not
configured in this workspace.
