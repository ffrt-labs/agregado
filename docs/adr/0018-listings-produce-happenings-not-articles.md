# ADR 0018: Listings produce Happenings, not Articles

**Status:** Accepted (Coming Up grilling)

**Date:** 2026-12-23

## Context

Some newsletters only announce things to do in the city: visitBerlin's weekend
tips, Rausgegangen. The owner wants what they announce on one page, Coming Up,
ordered by when it happens.

The Bridge already delivers such newsletters. Typed as a Roundup, each entry
would become an Article: scored against a profile about reading, eligible for
the Digest and Stories, and with no date or place.

Their dates are rarely complete. One visitBerlin issue (18 to 20 December 2026)
had 11 entries and no full date: "So 16 Uhr", "Fr, Sa, So - bis 3.1.27". They
can only be read against the weekend the issue covers.

## Decision

**A fourth Source type, Listings, whose issues become Happenings and nothing
else.** Terms are in `CONTEXT.md`.

- **Extraction** is one model call per issue, with one general prompt for every
  Listings Source. It returns a short English title that keeps proper names, a
  one-line description, dates, time, venue, district and link, plus the
  original headline and the exact words the dates were read from.
- **Dates are checked in code**, never taken on trust: the quoted words must be
  in the issue, a named weekday must match its date, and nothing may be over
  before the issue's own period. An entry that fails is kept as "date unclear",
  shown in its own group until that period ends. Weekdays with no end date
  count only for the period the issue covers. A run whose issue gives no end is
  stored and shown as that, never with an end made up for it.
- **Matching:** Happenings with overlapping dates and the same venue are
  candidates, and a model call confirms each pair. A match becomes one
  Happening naming every Listings Source that announced it.
- **Coming Up is live**, not part of an Edition, which never changes once built
  (ADR-0013). The Edition page links to it.
- **The Digest carries a weekend block once a week**, Friday by default. Like
  the rest of the Digest it is frozen in the artifact. The Digest stays the
  only push (ADR-0013).
- **No taste filter.** The newsletters' editors have already chosen, and
  PREFERENCES.md describes reading, not going out.

## Considered Options

- **A "has events" switch on any Source.** Handles mixed newsletters, but costs
  a second call per issue and shows one item as both an Article and a
  Happening. A mixed newsletter therefore keeps its present type.
- **Dates mentioned in any Article**, as Kagi News does. The owner does not
  want these, and it costs a call per Article.
- **Coming Up as a frozen Edition section.** Would miss anything arriving after
  08:00 and go stale within the day.
- **The weekend block on Thursday.** More notice, but a newsletter sent on
  Thursday after 08:00 would miss its own weekend. The day is a setting, so
  this can change once real arrival times are known.
- **A parser per newsletter.** Breaks when a layout changes, and each new
  newsletter needs code.

## Consequences

- An issue typed Listings no longer appears anywhere as reading. Issues that
  arrived before the Source was typed stay Articles.
- Happenings are kept after they are over but not shown. ADR-0003's "nothing is
  ever deleted" and "no enrichment retry" both apply.
- Cancellations and changes are not tracked: the organiser's page, which each
  Happening links to, is the authority.
- Following an entry's link once, to store the organiser's address without the
  newsletter's tracking redirect, registers as a click with the newsletter.

## Amendment, 2026-12-23: how a match is made and what it changes

Built in #290. ADR-0014's pairwise "yes" chained different events together, so:

- The judge (`happening_match`) reads the whole stored Happening, with every
  headline it was announced under, names both before answering, and answers
  "no" when it cannot tell.
- An issue lists a thing once: its entries are never compared with each other,
  and a stored Happening is matched by at most one of them.
- An entry with no venue has no candidates, and a "date unclear" one neither.
- **A match widens the stored dates to those of both**, as far as they are
  stated. Taking the newest dates would cut a run short when the next issue
  gives no end; taking the first would miss an extension. A stated opening or
  end replaces what the other issue left unsaid. A run with no stated end is
  listed until its issue's period ends, and for six days after its opening at
  least; the next issue to announce it extends that. The cost is that a run that closes early stays until its first end, which the
  organiser's page has to say.
- A venue matches a longer name that it starts, by whole words ("Volksbühne",
  "Volksbühne am Rosa-Luxemburg-Platz"), but not on a generic word or a quarter
  alone. A venue's name in another language does not match: telling that two
  names translate each other would take a model call per pair of venues.
- The stored title, link and time stay; a match only fills in what is missing.
- Whatever fails keeps both, and nothing merges them later: a duplicate is
  better than a lost Happening.
