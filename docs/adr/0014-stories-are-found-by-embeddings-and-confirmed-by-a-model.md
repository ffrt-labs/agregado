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

## Amendment, 2026-12-09: models are chosen by configuration

Built in #253. The embedding and the confirming call go through a
provider-agnostic model layer: each operation (`embedding`, `same_event`, and
the existing chat operations) is routed to a provider and model by
configuration, with an optional fallback when the primary is rate-limited or
out of quota. Workers AI is the default; OpenRouter, Anthropic (chat only)
and any OpenAI-compatible endpoint are enabled by their keys.

Vectors from different models are not comparable, so each embedding is
stored with the model that made it and only vectors of one model are ever
compared; the column has no fixed dimension. Changing the embedding model
starts a fresh space rather than needing a migration. Every Article is
embedded, a Voice's too, but only Outlets' and Roundups' Articles are
matched, so typing a Source later makes its recent Articles findable.
