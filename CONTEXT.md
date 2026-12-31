# Agregado

A single-user personal content pipeline: sources are ingested, enriched with AI,
filtered, and surfaced as a curated daily digest. Content that survives the filter
can be promoted into a durable personal archive. (Agregado's old web UI was removed in
#85; a tailnet-only PWA is now the reading surface, ADR-0013, #252.)

This glossary is the project's language. Use these terms exactly; prefer them
over the alternatives listed under _Avoid_.

## Language

### The stream

**Source**:
Something that emits content over time — a feed, or a newsletter arriving by email.
_Avoid_: Feed (ambiguous: a Source is one, but so is the browsable surface)

Every Source has a type, set by you, that decides what its issues become and how its Articles are judged. A
Source you have not typed yet is treated as a Voice:

**Outlet**:
A Source that reports events, as a newsroom does (Deutsche Welle, the New York
Times). Its Articles are grouped with other Outlets' Articles about the same event.
_Avoid_: News source, Publisher (too broad: a Voice publishes too)

**Voice**:
A Source whose value is one author's own take or expertise, such as a personal tech
blog. Its Articles are judged one by one, never grouped by event.
_Avoid_: Blog (a format, not a role: an Outlet can run a blog), Author

**Roundup**:
A Source whose issues gather short items linking to others' reporting (TLDR, Hacker
Newsletter). Each item in an issue becomes its own Article, the item's own blurb, which
**links to** the reporting it points at, and is grouped by event like an Outlet's. When
the linked reporting is also an Article from one of your Sources, both stay separate
Articles: the Story shows the reporting once and the Roundup as also covering it.
_Avoid_: Digest (that is the curated email you receive), Aggregator

**Listings**:
A Source whose issues announce things to go to, as a what's-on newsletter does
(visitBerlin's weekend tips). Its issues produce only Happenings: never an Article, a
Score, a Tag or a Story.
_Avoid_: Events (the word for what a Story reports), City guide

A Source's type is independent of how it arrives: a Newsletter Source can be a Voice
(one author's essay), a Roundup or Listings.

**Bridge**:
The system that turns one inbound newsletter email into a private Atom feed entry the
Reader can poll — one alias, one Source, one feed, per the newsletter's onboarding.
Spans three services (Resend receives, n8n extracts and writes, a Cloudflare Worker
serves); none of them is the Bridge alone. Sits upstream of the Reader, never inside
it: from Miniflux's perspective a Bridge-served feed is indistinguishable from any
other Source. For an email-only Article, Enrichment consumes the Bridge's own extracted
content — its stored readable extraction, handed over when the Reader's new-entry event fires — never the Reader's re-sanitized copy in the
feed's `<content>`, which serves browsing only and may not survive the Reader's own
sanitization intact.
_Avoid_: Worker (now just the Bridge's serving layer — two read paths, no domain
logic — not the whole system), n8n (the tool the Bridge's extraction/storage step
runs on, not the Bridge itself), Gateway (implies routing/proxying — the Bridge
transforms and stores, it doesn't just pass through), Ingestor (too generic — every
Source ingests; "Bridge" names specifically the email→feed conversion)

**Newsletter Source**:
A Source the Bridge serves: one newsletter, reached through one alias. It is
**Pending** from registration until its subscription is confirmed, then **Active**.
An Active one can be **Paused** and resumed later; a Pending one cannot, so it
becomes Active only through confirmation. Only an Active one turns mail into Articles.
Mail reaching a Pending or Paused one is ignored, not held for later.
_Avoid_: Bridge feed, alias (the alias is its address, not the Source)

**Delete** (a Newsletter Source):
Remove it for good: its address, its feed, and every issue the Bridge stored for it.
Articles it already produced elsewhere (the Article Index, Digests, Bookmarks) stay.
Unsubscribing at the publisher remains the owner's job. Distinct from Pause, which
keeps everything.

**Article**:
A single item that arrived through a Source. Lives in the stream and has a horizon:
the Reader prunes old ones.
_Avoid_: Entry, Item, Post

**Story**:
One event reported by Articles from at least two different Sources, each an Outlet
or a Roundup. A Story holds its Articles, never their content. An Outlet's or
Roundup's Article that no other Source covered is not a Story: it stays a plain
Article and is judged on its own, as a Voice's Article is.
A Story's tag is the tag most common among its Articles.
_Avoid_: Cluster (the mechanism, not the thing you read), Event (the real-world
happening a Story reports, not the Story), Topic

**Write-up**:
The Enrichment that tells a Story to you: what happened, drawn from all its Articles,
with each claim cited back to the Article it came from. Written once, for an Edition,
and never rewritten afterwards. Derived, so it may be kept, unlike the Articles'
content it was written from. Only Stories have one.
_Avoid_: Summary (that is the per-Article Enrichment the models judge from), Briefing

**Happening**:
Something you could go to, announced by one or more Listings: a title, dates, a place
and a link to its own page. The same Happening announced by several Listings, or again
the next week, is one Happening that names each of them. It is **dated** when it falls
on up to three specific days, and a **run** when it goes on longer or its issue gives no
end date. It is not judged against your taste: it has no Score or Vote, and opening it is not an Open.
_Avoid_: Event (the real-world happening a Story reports), Listing (the Source type is
Listings), Outing

**Coming Up**:
The PWA page of Happenings still ahead: dated ones by day, with a run not yet open under
its opening day; then runs still going, the one ending soonest first and those with no end
date given last; then those whose date is unclear. Always live, unlike an Edition,
and never part of one; the Edition page only links to it.
_Avoid_: Calendar, Agenda

**Edition**:
Everything one day's window produced: its Stories with their Write-ups, the Articles
judged alone, and the Digest picked from them. Immutable once built: the email and
what you browse later always agree.
_Avoid_: Batch, Issue (an Issue is one newsletter email)

**Thread**:
The chain of Stories, across Editions, that report one unfolding event. A Story can
continue one earlier Story; its Write-up then tells what is new since that one.
Earlier Stories in a Thread are never changed: only the newer one points back.
_Avoid_: Saga, Follow-up (a follow-up is one Story in a Thread, not the chain)

**Coverage**:
How many distinct Sources reported a Story. Two Articles from the same Source count
once. A Roundup that links to another Source's Article in the Story still counts:
choosing to mention the event is the evidence. Evidence that an event matters
widely, independent of your taste. Headlines takes only Stories with more Coverage
than a Story needs to exist.
_Avoid_: Popularity, Buzz, Signal (too vague)

**Enrichment**:
AI-derived data about content — summary, tags, and (for Articles only) a Score.
Distinct from the content itself, and always derived, never authoritative.
_Avoid_: Metadata, Analysis, Processing

**Summary**:
The Enrichment that stands in for an Article's content wherever a model judges it —
Digest selection and the PREFERENCES.md regeneration. Also the source of the text under
each Digest item: up to two of its claims are shown to you at render time, with
truncation claims ("truncated", "stub") filtered out; if none remain the item is title
and links only. There is no separate reader-facing summary and no "why it matters".
Judged mainly by whether the judgements made from it are good; the shown claims let you
check how it reads day to day.
Structured claims from the cheap model — JSON `{kind, claims, entities}` — falling back
to the lead extract (title + first 150 words) when the model fails or when content is
only Miniflux's feed content (marked `[content: partial]`). See ADR 0009.
_Avoid_: Blurb, Abstract, Excerpt (an Excerpt is raw content, not derived)

**Tag**:
The topic label Enrichment gives an Article, picked from a short list you maintain
(technology, economy, world, ...). It describes the item, never the Source: one
Outlet's Articles carry many different tags. Headlines is balanced across tags, so
no single tag fills it.
_Avoid_: Category (Kagi's word for a group of Sources), Section (that is part of a
Digest), Topic (used loosely in PREFERENCES.md prose)

**Score**:
An Article's relevance to you, judged against the preference profile, with the reason
behind the judgement. Only Articles have one: a Bookmark has already survived the
judgement a Score exists to make.
A Story's Score is the highest Score among its Articles.
_Avoid_: Rating, Rank, Priority

**Open**:
The first time you open a Digest item: a Story's page or an Article. Weak evidence
of interest; repeated Opens add nothing. Opening one Source's Article from a Story's
page is an Open on that Article, and tells which Sources you choose to read.
_Avoid_: Click, View, Read

**Vote**:
Your explicit thumbs up or down on a Story or an Article. Strong evidence; a new
Vote replaces the old. A Story's Vote is one piece of evidence, never one per Article.
_Avoid_: Rating, Like, Feedback (too broad: Opens are feedback too)

**Skipped**:
An Article that matches a topic you said you skip in the preference profile.
Distinct from a low Score: a low Score means "not for me", Skipped means "keep it
away from me". A Story is Skipped when most of its Articles are. Skipped Stories
never reach Headlines, which otherwise ignores your taste.
_Avoid_: Filtered, Hidden, Blocked

**Reader**:
The system that ingests and enriches Articles. Miniflux fetches, dedupes and stores
every Source (RSS and newsletter alike); Agregado enriches and scores. Miniflux's own
UI is never browsed day to day (ADR-0006); the PWA is where Editions are browsed
(ADR-0013).
_Avoid_: Aggregator, Feed reader (as a domain term), Miniflux (Miniflux is the Reader's
storage backend, not the whole Reader)

**Article Index**:
Agregado's own record of a processed Article: Score, tags, distilled summary, and
feedback/read events, keyed by the Article's canonical URL — or, for an email-only
Article with no canonical URL recovered, the Bridge's permalink UUID — with Miniflux's
entry id cached alongside for Decoration writeback. The digest links to whichever of
the two is the key. Holds no article content — Miniflux is the sole store of that
(ADR-0006). Exists because Miniflux prunes entries by default and has no field to
filter or sort by Score.
_Avoid_: Cache (it is the only durable record of Score and feedback, not a disposable
copy), Mirror

**Decorate**:
Writing Enrichment (Score, summary) back into Miniflux's own copy of an Article via its
API, so it is visible inside Miniflux even though Miniflux is otherwise never browsed.
_Avoid_: Sync, Update (too generic — Decorate is one-directional, Agregado to Miniflux)

**PREFERENCES.md**:
The preference profile a Score is judged against: structured prose (topics wanted,
topics skipped, sources trusted, kinds of articles skipped) describing your taste.
You edit it in the PWA, and Agregado keeps every accepted version in its own database,
the only copy (ADR-0010, ADR-0015). The Bookmarker never scores, so it has no reason to
read it (ADR-0005). It is personal, editable data, not deployment configuration. The
nightly regeneration replaces it from your Votes and Opens after validation; it writes
short, general bullets without example lists, and restoring an earlier version is the
rollback. Distinct from CONTEXT.md,
which is this project's glossary, not a taste profile.
_Avoid_: Preferences (too vague — always the file), Profile (ambiguous outside context), Weights (the old `topic_weights` shape this replaces)

**Digest**:
The curated daily email — AI-selected Articles, read every day. The only push surface
besides the Evening Set's message and its reminder (ADR-0019).
Agregado builds each Digest as an immutable artifact; n8n schedules it and sends it.
Agregado itself neither schedules nor sends email.
A Digest has two sections, and an item appears in only one of them:
**Headlines**, the Stories your Sources covered most widely, picked by Coverage, not
taste, except that topics you skip are still left out; and **For you**, Stories and
Articles picked by Score. A Story that qualifies for both appears in Headlines,
marked as matching your interests. A Story can return in a later Digest when new Articles
join it: it is then marked as seen before, and its text opens with what is new since.
Once a week, on Friday unless you set another day, it also carries the **weekend block**:
the Happenings of the coming Friday to Sunday, the runs opening on those days, and the runs
whose stated end is no later than that Sunday. The block is
not a section: its Happenings are neither ranked nor counted as Digest items.
_Avoid_: Newsletter (that is an inbound Source), Roundup (that is a Source type),
Feed (for a section)

### The archive

**Bookmark**:
Something you **found** and chose to keep: an archived, readable copy of the content
at a URL you encountered. Its identity is that URL. The copy is immutable — it records
what you saved, not what the page says now.
_Avoid_: Save (as a noun), Favourite, Star, Hoard

**Save**:
The act of promoting content into the Bookmarker. Always creates or updates exactly one
Bookmark, keyed by URL — saving the same URL twice is an update, never a duplicate.
_Avoid_: Bookmark (as a verb), Star, Clip

**Bookmarker**:
The tool that stores Bookmarks. An archive with no horizon — it never prunes.
_Avoid_: Library, Vault, Read-later app

**The Pile**:
The Bookmarks you have not yet Archived — what you see by default in the Bookmarker.
It drains as you read or as Bookmarks Expire. Nothing counts it. Agregado never shows it
whole: Bookmarks come back only through the Evening Set (ADR-0019).
_Avoid_: Queue, Inbox, Backlog, Unread

**Archive** (verb):
Marking a Bookmark as read, removing it from the Pile. Distinct from Expire, which removes
an unread one.
The Bookmark itself is retained forever; Archiving is not deletion.
_Avoid_: Done, Complete, Dismiss, Delete

**Goal**:
Something you are learning or building now, written by you with one line on why. There are
three active at most; the rest can be **Parked**, kept for later without affecting anything.
An active Goal says which Bookmarks come back first. Distinct from PREFERENCES.md, which
describes taste.
_Avoid_: Interest, Topic, Priority, Focus

**Evening Set**:
Up to five things to read offered for one day, one at a time: Bookmarks from the Pile,
those matching a Goal first, and at most two Discoveries. It is made in the morning after
the Digest, stays until the next one, ends, and is shorter when little is waiting. The PWA
calls it "To Read"; the name is from when it opened in the evening.
_Avoid_: Queue, Feed, Reading list, Session

**Discovery**:
An Article in the Evening Set that you did not save and no Digest showed. One fits an active
Goal; the other is a surprise, such as a Roundup's item outside your usual topics.
_Avoid_: Suggestion, Recommendation, Near miss

**Expire**:
A Bookmark leaving the Pile unread: undecided for 30 days without matching a Goal, or skipped
three times. It is kept and can still be found, and a new Goal that matches it can bring it
back once. Bookmarks from before the first Evening Set start Expired, and any active Goal can
bring those back once.
_Avoid_: Delete, Archive (that means read), Prune

**Takeaway**:
The one line you write after finishing a Bookmark that matches a Goal, saying what you will
use from it. Always your words, never Enrichment.
_Avoid_: Note, Summary, Highlight

**Save-signal**:
The event a Save produces for the Reader: that a URL was saved, and when. Carries no
Enrichment — never a summary, score, or tag — only the URL and a timestamp. The strongest
preference signal available, stronger than explicit feedback like a thumbs up/down.
_Avoid_: Webhook (a Save-signal's transport is an implementation detail; the event itself is the domain concept)

### Boundaries the language enforces

**Found, not made**:
A Bookmark has external provenance — you encountered it. Content you authored yourself
(notes, recordings, memos) is not a Bookmark and does not belong in the Bookmarker,
regardless of its file type.

**Enrichment belongs to the tool that owns the store**:
The Reader enriches Articles; the Bookmarker enriches Bookmarks, or does not. Enrichment
never crosses between them. A Save carries a URL and a title — never a summary, score, or tag.
What the two tools may share is *code*, never data: a library that summarizes and tags
(ADR-0005). Scoring is not in it — that is Agregado's alone.

**Retrieval is preserved, not built**:
Bookmarks are archived durably enough that an index could be built over them later. No
search over Bookmarks is built until finding them is a demonstrated pain. Past Editions
are the exception: you can search their Stories and Articles, because what reaches you
is already judged and finding "that story from last week" is part of reading them.
