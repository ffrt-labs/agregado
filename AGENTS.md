# Agent Instructions

## Project Overview

Agregado is a single-user Go service that enriches and scores Articles, groups them into Stories, builds the daily Digest and its Edition, and serves a tailnet-only reading PWA; Miniflux, n8n and the Bridge do the rest.

## How work happens

The agent writes, tests and commits all code; the owner decides what gets built and reviews the result. GitHub Issues is the live roadmap. `docs/ROADMAP-ARCHIVE.md` is frozen history (Phases 1–18): read it for why something was built, never for what to do next.

---

## Agent skills

### Issue tracker

Issues live in GitHub Issues (`ffrt-labs/agregado`). See `docs/agents/issue-tracker.md`.

### Triage labels

Default label vocabulary (needs-triage, needs-info, ready-for-agent, ready-for-human, wontfix). See `docs/agents/triage-labels.md`.

### Domain docs

Single-context: one `CONTEXT.md` + `docs/adr/` at the repo root. See `docs/agents/domain.md`.
