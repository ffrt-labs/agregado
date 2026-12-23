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

## Amendment, 2026-12-23: an Article is judged against the whole Story

The confirming call no longer compares two Articles. A pair's "yes" put an
Article in its neighbour's whole Story, even when the judge had just said
"no" to another member, so look-alikes chained different events together. On
2026-12-21 a model launch joined the debate over its restrictions that way,
and live blogs and briefings covering several events tied unrelated ones.

`story_match` replaces `same_event`. It reads the new Article and the Story's
first six Articles, and answers whether the Article is mainly about the event
they share. It names both events before answering. A neighbour
in no Story yet is judged as a Story of one, and then the other way round
too: the model keeps a live blog or briefing out of a Story but accepts an
Article that shares one of its events, so a Story starts only when each
belongs with the other. Each candidate Story is judged once per Article.

An Article that is truly about both events can still join either: the launch
report headlined on the restrictions joins the debate, but the rest of the
launch coverage no longer follows it in.

Rejected alternatives:

- **Any cached "no" to a member blocks the join.** Free, and it splits the
  Story above, but the pairwise judge is inconsistent: replayed over
  production's verdicts it also dropped valid Articles from good Stories.
- **A smaller maximum distance.** The wrong joins were nearer (0.23 to 0.29)
  than some right ones (0.31 to 0.41).

`same_event_verdicts` keeps its name and shape: a row now records whether the
later Article belonged to the Story found through the earlier one. Existing
Stories are not regrouped.
