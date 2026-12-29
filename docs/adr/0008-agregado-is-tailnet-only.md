# ADR 0008: Agregado is tailnet-only after the Reader cutover

**Status:** Accepted

**Date:** 2026-09-24

**Effective:** With the production cutover in issue #84

**Amended:** 2026-11-16 — Agregado moves to `agregado.felipefreitas.dev`; `agregado-app.*` becomes a permanent redirect (#235). 2026-12-29 — pages report their errors to `POST /evidence`.

**Changes:** The Agregado and read-path portions of ADR-0001 after cutover

**Unaffected:** ADR-0001's Resend-to-n8n Bridge ingress and ADR-0007

## Context

ADR-0001 made Cloudflare Tunnel path allowlists the authentication boundary for
the legacy Agregado process. The public tunnel originally served two kinds of
traffic:

1. newsletter ingestion into Agregado; and
2. Digest Open, Article-reading, and feedback links.

ADR-0007 has since replaced the original newsletter route. Resend now calls an
n8n webhook through the ingest hostname. n8n parses the message, writes the
Bridge's D1 and R2 records, and calls Agregado's private Enrichment endpoint.
The slimmed Cloudflare Worker only serves Atom feeds and permalinks. The Bridge
still needs public Cloudflare ingress, but that ingress now terminates at n8n,
not Agregado.

The post-#48 target also deletes Agregado's Article-reading UI. The owner
accepts that the remaining Open and explicit-vote links work only from personal
devices connected to the tailnet.

The homelab already uses Tailscale for personal access. Agregado no longer
needs a public route once the legacy newsletter webhook and reading UI are
gone.

## Decision

After the production cutover in #84:

1. **Agregado is reachable only inside the Tailscale tailnet.** Tailscale Serve
   exposes the HTTP service to permitted tailnet devices. Tailscale Funnel is
   not used.
2. **Cloudflare Tunnel stops routing traffic to Agregado.** Remove the public
   read hostname and the old Agregado newsletter route. Keep the ingest
   hostname and its Resend webhook path because they route to n8n for the
   Bridge described by ADR-0007.
3. **Digest Open and explicit-vote links are tailnet-only.** They work only on
   a device connected to the tailnet. Forwarded Digest links and non-tailnet
   devices are unsupported.
4. **Private n8n calls keep a rotatable shared secret.** Tailscale decides which
   devices can reach Agregado. The secret authorizes the n8n workload to invoke
   private mutations.
5. **Agregado gets no user-account system.** It remains a single-user headless
   service.
6. **Cutover must fail closed.** Keep the current public routes until #84 proves
   the replacement path. Remove them only after rollback has been exercised.

## Target exposure

| Responsibility | Network boundary | Additional authorization |
|---|---|---|
| Enrich or retry Article | Tailnet | Shared secret |
| Create or retrieve Digest | Tailnet | Shared secret |
| Export preference signals | Tailnet | Shared secret |
| First-Open redirect | Tailnet | Unguessable Article Index ID |
| Explicit vote | Tailnet | Unguessable Article Index ID |
| Health and readiness | Tailnet | Tailnet ACL |

Tailscale ACLs should permit only the required users and workloads. Agregado
should bind so an unintended LAN or host-public interface cannot bypass the
proxy boundary.

## Consequences

### Positive

- Agregado has no public route after cutover.
- Personal access uses the same private network as the rest of the homelab.
- Adding an Agregado route cannot accidentally publish it through the old edge
  allowlist.
- n8n authorization remains explicit through the shared secret.
- Agregado needs no accounts, sessions, or passwords.

### Negative and accepted

- Open and vote links fail when Tailscale is disconnected or unavailable.
- Forwarded Digest emails have no working feedback links outside the tailnet.
- Tailscale availability and ACL correctness become runtime dependencies.
- n8n still needs a provisioned and rotated shared secret.
- Cloudflare Tunnel remains part of the wider system because the Resend Bridge
  webhook is public, even though it no longer routes to Agregado.

### Follow-up

- Set `PUBLIC_BASE_URL` to the Tailscale Serve hostname during #84.
- Verify Open, vote, health, and private n8n calls from allowed tailnet devices.
- Verify the same Agregado routes are unreachable outside the tailnet.
- Remove the public read hostname and every tunnel route whose origin is
  Agregado after rollback has been exercised.
- Preserve `/webhook/resend-<random-suffix>` to n8n and its scoped Cloudflare
  rate limit.
- Decide whether the shared `cloudflared` container remains in this repository
  or moves to the infrastructure repository. Its Bridge responsibility survives
  either way.
- Record Tailscale Serve and ACL configuration in the infrastructure repository.

## Alternatives considered

### Keep Cloudflare Tunnel for Open and vote routes

Rejected for the target. It preserves off-tailnet clicks but keeps a public
Agregado route for behavior used by one person whose reading devices are on
the tailnet.

### Use Tailscale Funnel

Rejected. Funnel restores public internet access and recreates the path
publication and abuse-control work that this decision removes from Agregado.

### Remove the shared secret because Tailscale is private

Rejected. Tailnet membership identifies devices that may connect. It does not
identify n8n as the workload allowed to run orchestration mutations.

### Add application-wide authentication

Rejected. There is no multi-user product after #85. Accounts would add state
and failure modes without meeting a current requirement.

## Related material

- [ADR-0001: Cloudflare Tunnel ingress ACL](0001-tunnel-ingress-is-the-auth-boundary.md)
- [ADR-0006: Miniflux is the Reader backend](0006-miniflux-is-the-reader-backend-not-a-service.md)
- [ADR-0007: Resend, n8n, and Worker Bridge split](0007-resend-n8n-cloudflare-split-for-newsletter-ingestion.md)
- [Agregado architecture](../architecture/agregado.md)
- [Reader ecosystem architecture](../architecture/ecosystem.md)
- [#84: Production cutover](https://github.com/ffrt-labs/agregado/issues/84)
- [#85: Remove the superseded system](https://github.com/ffrt-labs/agregado/issues/85)

## Amendment, 2026-09-30: the Bridge Worker's public hostname

This amendment changes nothing about the tailnet-only boundary above — it only
names the hostname for the one piece this ADR already carved out as public:
"the slimmed Cloudflare Worker only serves Atom feeds and permalinks." That
sentence didn't say which hostname, or why it needs none of Agregado's
tailnet/Access machinery. This records both, settled while charting
[#134](https://github.com/ffrt-labs/agregado/issues/134).

**Hostname:** `bridge.felipefreitas.dev`, reusing "Bridge" — the domain's own
name for this system (`CONTEXT.md`).

**A dedicated subdomain, not a path on an existing tunnel hostname.**
`agregado.felipefreitas.dev` and `read.felipefreitas.dev` are Cloudflare
Tunnel hostnames: `cloudflared` dials out to homelab origins. The Bridge
Worker is a separate Cloudflare Worker addressed via a Workers Custom Domain —
a different mechanism entirely, running at Cloudflare's edge with no tunnel
and no homelab origin involved. Layering a Worker onto a tunnel hostname's
path would mix the two mechanisms on one hostname — exactly the "two
hostnames now have to stay conceptually straight" trap [ADR-0001](0001-tunnel-ingress-is-the-auth-boundary.md)
already calls out for the read/ingest split. It also matches this repo's
existing per-concern-hostname pattern (ingest, `read.<domain>`, and the
planned `triage.<domain>` from [#34](https://github.com/ffrt-labs/agregado/issues/34)).
`bridge.<domain>` is distinct from both: no collision with `triage.<domain>`
(unrelated subdomain) or with n8n's `/webhook/resend-<random-suffix>` path on
the ingest hostname (different hostname entirely).

**No Cloudflare Access in front of either route.** Already settled, not
re-decided here: the feed route requires per-Source Basic auth
([#98](https://github.com/ffrt-labs/agregado/issues/98)), and the permalink
route relies on an unguessable UUID ([#100](https://github.com/ffrt-labs/agregado/issues/100),
[#101](https://github.com/ffrt-labs/agregado/issues/101)). Each route already
carries its own credential; Access would add a second gate in front of
traffic that already authenticates itself, for no additional guarantee.

**This is the ADR that governs this Worker, not ADR-0001.** ADR-0001's
ingress allowlist covers Cloudflare Tunnel traffic into homelab origins; this
Worker never sat behind the tunnel and isn't a tunnel route. This ADR is the
right place because it already states the public/private split this Worker
lives inside of — the tailnet boundary covers Agregado's app surface, and
this Worker is the named exception to it.

## Amendment, 2026-11-14: Caddy, not Tailscale Serve

Recorded during the production cutover
([#84](https://github.com/ffrt-labs/agregado/issues/84)).

**Agregado is served by the homelab-edge Caddy, not Tailscale Serve.** By the
time the cutover ran, Agregado was already behind the shared Caddy proxy
(`ffrt-labs/homelab-edge`, `Caddyfile`) at `agregado-app.felipefreitas.dev`.
That name's public DNS record points at the server's tailnet IP, so it only
resolves to something reachable from tailnet devices. Caddy terminates TLS with
the domain's wildcard certificate and proxies to `agregado:8080` over the
`edge` Docker network. The container publishes 8080 only on `127.0.0.1`.
`PUBLIC_BASE_URL` is that hostname. Decision 1's "Tailscale Serve" and the
first follow-up are superseded. The other apps on the server use the same
entry point, so Agregado needs no separate mechanism.

**What it changes about the boundary.** Caddy listens on every interface, and
the Agregado route has no client-address restriction. A device on the home LAN
that sends the right hostname reaches Agregado as well. That is accepted, as
it is for the other homelab apps. If it ever needs closing, restrict the
`@agregado` matcher to `remote_ip 100.64.0.0/10` in homelab-edge. The shared
secret on private calls (decision 4) is unaffected.

**The Cloudflare tunnel no longer routes to Agregado.** On 2026-11-14, every
Agregado path on `agregado.felipefreitas.dev` returned 404. The ingest route
to n8n stays, as decision 2 requires.

**The Bridge's public hostname is not yet `bridge.felipefreitas.dev`.** The
2026-09-30 amendment names it, but that record doesn't exist. Feeds are
served from `email-worker.f11s.workers.dev`, and Miniflux subscribes there.
Moving them to the custom domain later means updating every Miniflux feed URL.

## Amendment, 2026-11-16: the connector left this repository

Recorded while removing the superseded system
([#85](https://github.com/ffrt-labs/agregado/issues/85)).

**The `cloudflared` follow-up is settled.** The shared `cloudflared` container
no longer lives here: the Compose service, `CLOUDFLARE_TUNNEL_TOKEN` and the
deploy's tunnel health wait were removed
([#240](https://github.com/ffrt-labs/agregado/issues/240)). The connector that
serves the Bridge's ingest route runs outside this repository. Its Bridge
responsibility is unchanged, as this ADR expected.

**The legacy surface this ADR planned to remove is deleted, not just
unrouted.** The reading UI, admin pages, Source and bookmark pages, internal
mail and the Digest scheduler are gone
([#238](https://github.com/ffrt-labs/agregado/issues/238),
[#239](https://github.com/ffrt-labs/agregado/issues/239)). The routes left
match the Target exposure table above: the private `/api/private/*` routes
behind the shared secret, `GET /r/{id}`, `GET /f/{id}/{vote}` and the health
checks (`internal/api/server.go`). Adminer remains only as a dev-profile
Compose service and is not part of the production stack.

## Amendment, 2026-11-16: `agregado.felipefreitas.dev`

Recorded with the hostname rename
([#235](https://github.com/ffrt-labs/agregado/issues/235), part of
[#85](https://github.com/ffrt-labs/agregado/issues/85)).

**Agregado's hostname is `agregado.felipefreitas.dev`.** The ingest tunnel
gave up that name (it now uses `ingest.felipefreitas.dev`; see ADR-0001's
amendment of the same date), and its DNS record was deleted. The name now
resolves through the tailnet wildcard to the homelab-edge Caddy, like every
other app on the server. `PUBLIC_BASE_URL` is `https://agregado.felipefreitas.dev`,
so new Digests link there.

**`agregado-app.felipefreitas.dev` stays, permanently, as a 308 redirect**
with the path and query kept (`ffrt-labs/homelab-edge`, `Caddyfile`). Digests
already sent carry `agregado-app` links for `/r/{id}` and `/f/{id}/{vote}`, and
those still record Opens and votes. Don't remove the redirect: an old Digest
has no expiry date.

**The connector runs in `ffrt-labs/homelab-apps`**, as the `cloudflared`
service next to n8n, its only origin. That settles where "outside this
repository" is.

## Amendment, 2026-12-09: the PWA is tailnet-only too

Recorded with the PWA shell
([#252](https://github.com/ffrt-labs/agregado/issues/252), ADR-0013).

**Agregado is no longer headless.** Decision 5's "single-user headless
service" is superseded: Agregado serves a PWA (`internal/pwa`) with the
current Edition, each Article's page and Settings. "No user-account system"
stands.

**The PWA sits inside the same boundary as `/r` and `/f`.** It is served on
`agregado.felipefreitas.dev` by the same process, through the same
homelab-edge Caddy, and is reachable only from the tailnet (and the home LAN,
as the 2026-11-14 amendment accepts). There is no new hostname and no public
route. The service worker needs HTTPS, which the Caddy wildcard certificate
already gives.

**Its routes, added to the Target exposure table:**

| Responsibility | Network boundary | Additional authorization |
|---|---|---|
| Edition, past Editions, search, Coming Up (`/coming-up`) | Tailnet | None |
| Evening Set (`/evening`; the first visit in an evening builds and records it, added 2026-12-29) | Tailnet | None |
| What was done with an item (`POST /evening/{date}/{position}/{action}`, its Takeaway included) | Tailnet | Same-origin check |
| Article page, Story page (`/stories/{id}`, `/e/{date}/s/{id}`; each records the first Open) | Tailnet | Unguessable Article Index or Story ID |
| Vote from an Article or Story page (`POST .../vote`) | Tailnet | Same-origin check |
| Vote link from the Digest email (`GET /stories/{id}/vote/{vote}`, `GET /e/{date}/s/{id}/vote/{vote}`) | Tailnet | Unguessable Story ID, as the `/f` link |
| Settings: Source types, PREFERENCES.md edit and restore, Stories, Headlines, weekend block, evening notification, Write-ups (`POST`) | Tailnet | Same-origin check |
| Goals: add, edit, Park, make active, remove (`POST /settings/goals...`, added 2026-12-29) | Tailnet | Same-origin check |
| Read the Goals (`GET /api/private/goals`, added 2026-12-29) | Tailnet | Shared secret |
| Ask for and confirm the evening notification (`POST /api/private/evening/notification...`, added 2026-12-29) | Tailnet | Shared secret |
| Manifest, service worker, static files | Tailnet | None |
| Errors in the browser (`POST /evidence`, added 2026-12-29) | Tailnet | Same-origin check, 1 KiB body, one rate limit for the whole app |

**The email's Story vote links are `GET`s that change state**, exactly as
an Article's `/f/{id}` link is: a mail client can only follow a link, so they
cannot carry the same-origin check. They change only the one Story's Vote,
which a later Vote replaces, and need its unguessable ID.

**Amended 2026-12-23: the Digest email no longer carries vote links.** Votes
are cast on the Article and Story pages. The `GET` vote routes stay only so
that Digests already sent keep working.

**No accounts, but a same-origin check on every PWA `POST`.** Settings
change what every Article is scored against, so a form on another site must
not be able to submit to them from a tailnet browser. The PWA refuses a
`POST` whose `Sec-Fetch-Site` is not `same-origin` (`none`, a navigation the
user typed, included), or, without that header, whose `Origin` is not
Agregado's own host. The private `/api/private/*`
routes keep the shared secret (decision 4); the Digest's `/r` and `/f` links
keep working for every Digest already sent.

## Amendment, 2026-12-29: pages report their errors

**Agregado takes reports of errors nobody caught in its pages and service
worker at `POST /evidence`** and writes each as an Evidence record on stdout
([`evidence/v1`](../../evidence/v1/README.md), "Web pages"). Nothing leaves the
install, so it needs no opt-in. The Newsletters app has the same endpoint
behind its own, tighter route (ADR-0012).

**A device on the home LAN can send anything to it**, as it can to every route
here, and a client that isn't a browser can claim any origin. So the body is
hostile text that only selects from what the app knows: a code from the
format's table, one of its own scripts, a word in that script. Nothing it says
is written to the log. Its worst use is false records, and the rate limit keeps
those to ten at once and then two a minute. The limit is shared, not per
client, so a flood also hides real browser errors while it lasts. That is
accepted.
