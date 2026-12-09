# ADR 0015: The PWA is where PREFERENCES.md is edited; the Google Doc is dropped

**Status:** Accepted (Kite-inspired roadmap grilling)

**Date:** 2026-12-09

**Supersedes:** ADR-0010's "the Google Doc `PREFERENCES` remains the
authoritative copy" and its nightly Doc export and write-back. The rest of
ADR-0010 stands: the profile lives in Postgres, every accepted version is kept,
the shape and validation are unchanged, and regeneration replaces the profile
without review.

## Context

ADR-0010 kept the Google Doc authoritative because it was the comfortable editor,
usable from the phone, and its version history was the rollback. With a PWA
(ADR-0013) there is now an editor of Agregado's own on the phone. Two writers,
the Doc and the PWA, would lose each other's changes.

## Decision

The PWA edits PREFERENCES.md directly, and `preference_profiles` is the only
copy. A save from the PWA is a `manual` version. Regeneration still writes a
`regenerated` version nightly. Rollback means restoring an earlier version from
the PWA's version list, which works because `preference_profiles` already
keeps them all. n8n no longer reads or writes Google: its nightly job only
calls `regenerate`. Agregado still schedules nothing.

## Consequences

- The Doc's role in #191's workflow goes away. That workflow shrinks to a
  nightly `POST /api/private/preferences/regenerate`.
- A one-time import of the Doc's current content seeds the PWA-edited profile.
- A save in the PWA and a regeneration can race. The newest version wins, and
  the older one stays restorable from the version list.
