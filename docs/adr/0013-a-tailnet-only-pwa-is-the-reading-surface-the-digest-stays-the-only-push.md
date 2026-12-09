# ADR 0013: A tailnet-only PWA is the reading surface; the Digest stays the only push

**Status:** Accepted (details still being settled in the Kite-inspired roadmap grilling)

**Date:** 2026-12-08

**Supersedes:** the resolution of [#63](https://github.com/ffrt-labs/agregado/issues/63)
("ranked browsing lives nowhere; the Digest is the Reader's only reading surface").

## Context

#63 concluded that Agregado is headless and the Digest email is the only place
content is read, partly because a sophisticated UI had been built and then not
used. #85 removed that UI.

Features modeled on Kagi News (kagisearch/kite-public) need more room than an
email has: one item per event gathered from several Articles, a cited summary,
highlights, perspectives, a timeline, images, and links to earlier coverage of
the same event.

## Decision

The Digest email stays the only push surface and keeps its daily, finite
shape. A tailnet-only PWA served by Agregado becomes the reading surface. Each
Digest item links to its full page in the PWA, and the PWA can also browse the
day's items.

The PWA is server-rendered Go (`html/template`) in Agregado itself, with a web
app manifest and a service worker so it installs on a phone and the current
Edition reads offline. A separate SvelteKit app and a fork of Kagi's frontend
were rejected: a second stack for one reader, or roughly 250 files tied to
Kagi's data model and features.

Rejected: squeezing a cut-down story into the email and keeping #63 (B), and
replacing the email with the PWA plus a notification (C). B can't hold the
story view, and C gives up the daily habit #63 showed is the one that sticks.

## Consequences

- Agregado is no longer headless. The README, `docs/architecture/agregado.md`
  and CONTEXT.md's note on #63 need amending when the PWA ships.
- The PWA must earn the click from a Digest item. If it goes unopened, #63's
  warning applies again.
- ADR-0008 (tailnet-only) carries over to the PWA unchanged.
