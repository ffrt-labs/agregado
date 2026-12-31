// Package eveningset is the Evening Set (CONTEXT.md, ADR-0019): up to five
// things to read today, one at a time, and then an end. Service builds each
// evening's set and records what is done with it; internal/pwa shows it at
// /evening. It imports nothing of the Digest's, and the core knows nothing of it
// (boundary_test.go), so the section can move out.
//
// # An evening
//
// The set was first made for the evening, and the code keeps the word. An evening
// is now a day: Berlin's date from 08:15, just after the Digest, until 08:15 the
// next morning (Evening, Rollover). The reader sees "To Read". Its set is built
// the first time someone asks, is stored, and never changes: only what was done
// with its items does. It can be read until the next evening's takes its place. When Karakeep is
// down, or there is nothing to offer, nothing is stored and the next one to
// ask tries again. One Bookmark that can't be read is left out, and the next
// takes its place; only several, or an address nobody answers at, are Karakeep
// being down. An item's identity is its evening and position (ItemID), so an
// action made offline and sent the next day still counts for its own evening.
//
// Bookmarks that match an active Goal come first, then the others, each newest
// first, then Discoveries.
//
// # Matching
//
// Which Goal a Bookmark matches comes from one cheap model call per Bookmark
// and version of the Goals, stored (match.go), with a daily cap that leaves
// Workers AI's free allowance to the Digest. There can be hundreds of old
// Bookmarks, so it is not done when the set is built: every poll of n8n's makes
// a few calls, all day and in the background (MatchMore). Those that can be
// offered anyway come first, then the Expired ones, which can't have the last few
// calls of a day, each newest first. A build asks only about the few it could
// offer that nobody asked about yet, and waits seconds.
//
// A call that was made is never cancelled, and its answer is kept however late.
// The store hands out each question once (ClaimMatch), so polls, builds and two
// processes can overlap. A Bookmark the model fails on waits longer each time; an
// outage, which looks like several of those in a row, is held against none of
// them and makes matching rest for an hour.
//
// # What is offered
//
// A Bookmark Expires after ExpireDays without matching a Goal, or once Skipped
// on ExpireSkips evenings (rules.go). Expired is recorded and lasts: a Goal that
// is made active later and matches it offers it once more, one such Bookmark a
// set, and it counts only when that set is opened. What was saved before the
// launch starts Expired, and any active Goal can bring it back in the same way,
// those active at the launch included. What n8n saved in the ExpireDays before the
// launch starts as new instead. Karakeep is told none of this.
//
// Saving a link again starts all of it over. Karakeep keeps no date for that, so
// it is when a build first sees a new todoist:<id> marker in the note; n8n
// un-archives the Bookmark when it adds one. A Done made offline for an earlier
// set and sent after that finishes that set's item and not the new save.
//
// A Bookmark's page is hostile input. Readable is the only way its HTML
// reaches a page, and Karakeep's errors never leave this package, as they can
// name the private host.
//
// # Discoveries
//
// Finder fills the free places from the Articles the Digests passed over: at
// most one that fits an active Goal (its GoalID says so) and one surprise, a
// Roundup's item outside the usual topics. The rules are the constants in
// discovery.go; what "passed over" is, is PassedOverArticles. No model judges an
// Article here: its Score, tag, Skipped and vector are those of its Enrichment,
// and only the Goals are embedded. A Discovery has no copy, so the page links
// to its original and shows what the Article's stored Summary says (internal/pwa
// reads it by Ref). It is not always there: check Item.Kind before using Ref.
//
// Once offered, an Article on its own stays out of later Digests, and so does
// its page from another Source; a Story it is in keeps it. The Digest asks what
// to leave out in its own words (digestartifact.Exclusions), storage.DiscoveryRepo
// answers and cmd/agregado wires the two. Without an answer the Digest is built
// with every Article.
//
// # What is recorded
//
//   - evening_set_launch: the first try that reached Karakeep.
//   - evening_sets.opened_at: the first time the page showed the set. An
//     evening is opened or not; there is no count of visits.
//   - evening_sets.notification_claimed_at, reminder_claimed_at, notified_at: when
//     n8n was told to send the evening's notification and its reminder, and when
//     it first said one had gone out. The trial starts with the first evening
//     that has the last.
//   - evening_set_items: what was offered, and when it was Skipped, Done,
//     archived in Karakeep, or had its original opened; whether a Goal brought it
//     back, and the reader's Takeaway.
//   - bookmark_sightings, bookmark_expiries: what the rules need of a Bookmark
//     over the evenings (Past).
//   - bookmark_goal_matches, goal_match_calls: the answers, what waits to be asked
//     again, and each day's calls.
//
// Finishing a Bookmark that matched a Goal asks for a Takeaway
// (Item.AsksTakeaway). It can arrive days later, and before its Done, when both
// were made offline; it counts for its own evening. Trial has the evenings opened
// and the Takeaways by week, the Takeaways themselves, and the Discoveries shown
// and opened of each kind, for the Trial tab in Settings.
//
// Done is kept even with Karakeep down; ToArchive is what it has not heard yet.
//
// # The notification
//
// n8n asks every five minutes (Handler, n8n/README.md) and sends when told to
// (Notifier). The answer is yes once an evening, within an hour of the time in
// Settings, and only when something waits; and once more within an hour of
// RemindAt, as a reminder, when the set was not used by then. The yes is stored
// before it is given, so a send that fails is a missed message, never a second
// one. Karakeep being down is a no with a reason, so that nobody is alerted, and a
// later poll within the hour can still get the yes. n8n then confirms the send.
// MaxIgnored confirmed evenings in a row on which the set was not used turn both
// off, which is worked out when asked (Notifier.Status), not stored.
//
// # Seams
//
// Is a set waiting tonight: Service.Tonight, then Set.Waiting and
// Set.MinutesWaiting. It builds the set if it may be built, and does not count
// as opening it; only Shown does.
//
// Store and NotificationStore changes need both the SQL and
// eveningsettest.Memory; eveningsettest.StoreContract is where to say how they
// behave.
package eveningset
