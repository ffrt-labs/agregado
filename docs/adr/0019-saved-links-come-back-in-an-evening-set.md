# ADR 0019: Saved links come back in an Evening Set, with Karakeep as hidden storage

**Status:** Accepted (Evening Set grilling); first part built in #311; amended 2026-12-31, see the end

**Date:** 2026-12-29

**Amends:** [ADR-0013](0013-a-tailnet-only-pwa-is-the-reading-surface-the-digest-stays-the-only-push.md)
(the Digest is no longer the only push)

## Context

`CONTEXT.md` defines the Pile as Bookmarks that nothing counts, nudges about or
resurfaces, and `docs/architecture/ecosystem.md` deliberately has no edge
between Agregado and Karakeep. In practice the owner never opens Karakeep, so
saved links are not read. Saving from the phone to Karakeep is unreliable, and
the owner went back to saving links in Todoist.

Agregado is the tool that is opened every day.

The rules and the research are in the methodology in `felipeafreitas/backlog`
([backlog#20](https://github.com/felipeafreitas/backlog/pull/20)). In short:
bookmarks don't remind, an intention works better when tied to a cue, and
optional things nobody waits for are the first to be dropped.

## Decision

**The PWA gets a section, the Evening Set: up to five things to read, one at a
time, and then an end.** Bookmarks come first, those matching a Goal ahead of the
rest. Terms are in `CONTEXT.md`.

- **Karakeep is storage only**, as Miniflux is (ADR-0006). It fetches and keeps
  the readable copy, and is never opened. Agregado reads it through its API.
- **Agregado owns the reading state:** Goals, skips, expiry and Takeaways, keyed
  by the Bookmark. It never changes or deletes the copy in Karakeep.
  *Clarified 2026-12-29 (#311):* Done sets Karakeep's archived flag, which is the
  Bookmark's own read state. The saved copy, its note and its tags are never
  changed.
- **Goals are edited in Settings.** Three are active at most. Others can be parked
  and swapped in at any time, without a deploy.
- **Up to two Discoveries fill the set**, from Articles Agregado already has and no
  Digest showed. The owner saves fewer than 10 links a week (#307), too few to
  fill a set alone.
  *Clarified 2026-12-29 (#315):* an Article offered as a Discovery is left out of
  later Digests too. The exception is a Story: it keeps every Article and its
  Coverage, so an offered Article can still appear inside a later Story.
- **Todoist is the only way in.** n8n moves links from the Todoist Inbox into
  Karakeep. This replaces the Telegram route planned in #87.
- **One evening notification** opens the set. It is silent when nothing is
  waiting and turns itself off after a week of being ignored.
- **Bookmarks are matched to Goals, never given a Score.** A Goal is what the
  owner is working on; PREFERENCES.md is taste. Saves, skips and Takeaways do
  not teach the profile.
  *Clarified 2026-12-29 (review of #317):* links saved before the Evening Set
  began start Expired, and the Goals active at that moment can bring them back as
  a later Goal can: once each, one a set. There are hundreds, so matching goes on
  all day, a few calls with each of n8n's polls and 120 a day at most; old links
  get 115 of those, so all of them take about a week. Bookmarks that can be
  offered anyway are matched first.
- **The code stays apart from the Digest's**, so the section can move to another
  app later.
  *Clarified 2026-12-30 (#317, #319):* the core does not know the Evening Set. The
  Digest asks an interface of its own which Articles to leave out, and the Evening
  Set answers; without an answer the Digest is built with all of them. A Go test
  fails when core code names the Evening Set.

It ships as a three-week trial. It succeeds if the owner opens the set on at
least 4 evenings a week and writes at least 3 Takeaways in total.

## Considered Options

- **A separate app.** Free design, but another place to remember, with offline
  reading and hosting to build again. Tools that needed their own visit are the
  ones that went unused.
- **Karakeep's own interface.** The least work. The owner finds it bloated and
  doesn't open it.
- **Replacing Karakeep.** It means rebuilding fetching, archiving and backup
  before knowing whether the habit sticks. Still possible later.
- **Saved links as a block in the Digest.** Reaches the owner daily, but in the
  morning and beside the news, not when there is time to read.
- **Matching Bookmarks to the day's Articles.** In the closest study, 6% of such
  suggestions were opened. Too weak to be the main way back.

## Consequences

- Agregado now depends on Karakeep at reading time. If Karakeep is down, there is
  no Evening Set; the Digest and Editions are unaffected.
- Phones reach the PWA only over the tailnet, so a set must be cached before it
  can be read offline.
- Goal matching uses the same free Workers AI allowance as the Digest, which must
  come first.
- If the trial fails, the section is removed. The Bookmarks are untouched.

## Amendment, 2026-12-31: made in the morning, there all day

After the first day of use the owner asked why the set is not simply there in the
morning, with the Digest. Two things had gone wrong as well: the page said only
"opens at 17:00" for most of the day, and a set nobody opened in its evening was
gone at 04:00.

**The set is made at 08:15 Berlin, just after the Digest of 08:00, and stays until
the next one takes its place.** It is read whenever there is time.

- The evening had two reasons. One was time to read, for which the only data was
  an old article about iPads. The other was that links saved the same day could
  still get in; with about seven saves a week, waiting for the next morning costs
  little. What has evidence is a fixed daily cue, and a morning can be one.
- **One message in the morning, and one reminder at 18:00 if the set was not used
  by then.** The morning message comes with the news and is easily swiped away.
  Both are off together after seven days of being ignored.
- **They go to Telegram**, to a group of their own. Until now they were posted to
  `BRIDGE_ALERT_URL`, which is the ping address of a Healthchecks.io check and no
  messaging channel, so none could arrive as a message.
- **The trial starts with the first message that is sent**, and counts days: the
  set opened on at least 4 a week, and at least 3 Takeaways in total.
- The PWA calls it "To Read". The code, the addresses and `CONTEXT.md` keep the
  name Evening Set: whether it becomes an app of its own is open (#319), and a
  rename would come then.
