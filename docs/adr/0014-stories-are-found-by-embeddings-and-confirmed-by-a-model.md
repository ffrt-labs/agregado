# ADR 0014: Stories are found by embeddings and confirmed by a model

**Status:** Accepted (Kite-inspired roadmap grilling)

**Date:** 2026-12-08

Deciding that two Articles report the same event (a Story, see `CONTEXT.md`)
uses two steps. Each Outlet's and Roundup's Article is embedded with a
multilingual model, and its nearest recent neighbours become candidates. A cheap
model call then confirms or rejects each candidate pair as the same event. The
embeddings live in Postgres through pgvector, so the database image moves from
`postgres:16-alpine` to a pgvector build.

## Considered Options

- **Entity and title-token overlap only.** No new infrastructure, but it fails
  across languages (a DW German report against an NYT English one) and matches
  topics rather than events: half of all tech Articles mention OpenAI.
- **One long-context model call per day returning the groups.** Simple to
  build and good at "same event", but its cost grows with the pool (hundreds of
  Articles once Roundups are split into items), and its groupings are hard to
  keep consistent from day to day.

Embeddings alone would group "same topic, different event". That is the
mistake Kagi News users report in kagisearch/kite-public#113, and the
confirming call is there to catch it. The stored embeddings also serve
finding earlier coverage of the same event later.
