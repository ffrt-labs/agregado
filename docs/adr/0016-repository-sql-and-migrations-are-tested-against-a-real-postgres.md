# ADR 0016: Repository SQL and migrations are tested against a real Postgres

**Status:** Accepted (verify-harness onboarding, #262)

**Date:** 2026-12-15

**Supersedes:** ADR-0002. Its fakes-first practice for logic, handlers and
ingestion stands. What changes is that persistence is no longer proven only
by hand.

## Context

ADR-0002 kept the database out of the tests and verified persistence by
watching the live stack. It named its own revisit triggers: CI-gated merges,
or a schema too complex to verify by hand. Both have happened. CI (#269) now
gates merges and the deploy. The schema has 34 migrations, and pgvector
neighbour queries (ADR-0014), Roundup items, Threads and full-text search
all live in SQL that no fake can check. An agent also works in this repo
now (#262), and it has no way to look at a database by hand.

## Decision

The `integration` build tag holds a second test tier. It starts one
throwaway `pgvector/pgvector:pg16` container per run through
testcontainers-go. That is the image compose runs. The container gets a
random host port, so it never collides with a dev stack. Every migration is
applied to a template database, and each test gets its own copy of it, so
tests share no rows. The tier covers:

- every migration going up, down and up again, each step on its own, and
  the whole chain rolling back to an empty schema;
- the repository SQL in `internal/storage`: the Article Index and the
  legacy articles, Article and Story Votes, Stories (the pgvector neighbour
  search, Join, Roundup links), Editions and their Write-ups, PREFERENCES.md
  versions, Settings and Source types.

`make test-integration` runs it, and CI runs it as its own job. Plain
`go test ./...` and `make check` never build these files, so they need no
Docker and stay fast.

Logic, handlers and ingestion are still tested at their seams with fakes,
as ADR-0002 set out. The live check of the whole pipeline is still worth
doing, but it is no longer the only proof that a query works.

## Consequences

- A broken query or a down migration that does not undo its up now fails a
  PR instead of waiting for a human to notice. The first run found a bug of
  this kind: `DigestArtifactRepo.Save` reported a lost insert race as a new
  Edition, which the in-memory fake in `digestartifact` did not do.
- The tier needs Docker. It costs about fifteen seconds locally and a
  container pull in CI.
- `go.mod` gains testcontainers-go and its Docker client dependencies. Only
  the tagged test files import them; the binary does not.
- Config and wiring, where ADR-0002 found most of this project's bugs, are
  still not covered by this tier. The env-drift test (#269) and the planned
  offline pipeline e2e cover them.

## Alternatives considered

- **A `services: postgres` container in CI and a local compose database.**
  Rejected: the tests would depend on a database someone else set up and
  could share rows with the dev stack. testcontainers gives the same setup
  in CI and locally.
- **Running each migration through golang-migrate.** The tier runs each file
  as one multi-statement query, which is how golang-migrate's postgres
  driver runs it. That avoids a second dependency for the same behaviour.
