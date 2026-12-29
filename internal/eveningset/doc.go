// Package eveningset is the Evening Set (CONTEXT.md, ADR-0019): up to five
// things to read tonight, one at a time, and then an end. Service builds each
// evening's set and records what is done with it; internal/pwa shows it at
// /evening. It imports nothing of the Digest's, so the section can move out.
//
// # An evening
//
// An evening is Berlin's date until 04:00 the next morning (Evening). Its set
// is built the first time someone asks from 17:00 on (OpensAt), is stored, and
// never changes: only what was done with its items does. When Karakeep is
// down, or there is nothing to offer, nothing is stored and the next one to
// ask tries again. An item's identity is its evening and position, so an
// action made offline and sent the next day still counts for its own evening.
//
// Bookmarks that match an active Goal come first, then the others, each newest
// first, then Discoveries. The Goal comes from one cheap model call per
// Bookmark and version of the Goals, stored (match.go), with a daily cap that
// leaves Workers AI's free allowance to the Digest.
//
// # What is offered
//
// A Bookmark Expires after ExpireDays without matching a Goal, or once Skipped
// on ExpireSkips evenings (rules.go). Expired is recorded and lasts: a Goal that
// is made active later and matches it offers it once more, one such Bookmark a
// set, and it counts only when that set is opened. What was saved before the
// launch starts Expired, except what n8n saved in the ExpireDays before it, which
// starts as new at the launch. Karakeep is told none of this.
//
// Saving a link again starts all of it over. Karakeep keeps no date for that, so
// it is when a build first sees a new todoist:<id> marker in the note; n8n
// un-archives the Bookmark when it adds one.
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
// to its original, and it is not always there: check Item.Kind before using Ref.
//
// Once offered, an Article stays out of later Digests, on its own and as part
// of a Story (storage.DigestArtifactRepo.Candidates).
//
// # What is recorded
//
//   - evening_set_launch: the first try that reached Karakeep.
//   - evening_sets.opened_at: the first time the page showed the set. An
//     evening is opened or not; there is no count of visits.
//   - evening_sets.notification_claimed_at, notified_at: when n8n was told to
//     send the evening's notification, and when it said it had.
//   - evening_set_items: what was offered, and when it was Skipped, Done,
//     archived in Karakeep, or had its original opened; whether a Goal brought it
//     back, and the reader's Takeaway.
//   - bookmark_sightings, bookmark_expiries: what the rules need of a Bookmark
//     over the evenings (Past).
//
// Finishing a Bookmark that matched a Goal asks for a Takeaway
// (Item.AsksTakeaway). It can arrive days later, and before its Done, when both
// were made offline; it counts for its own evening. Trial counts the evenings
// opened and the Takeaways by week, and the Discoveries shown and opened of each
// kind, for the Trial tab in Settings.
//
// Done is kept even with Karakeep down; ToArchive is what it has not heard yet.
//
// # The notification
//
// n8n asks every five minutes (Handler, n8n/README.md) and sends when told to
// (Notifier). The answer is yes once an evening, within an hour of the time in
// Settings, and only when something waits. The yes is stored before it is given,
// so a send that fails is a missed evening, never a second message. n8n then
// confirms the send. MaxIgnored confirmed evenings in a row on which the set was
// not used turn the notification off, which is worked out when asked
// (Notifier.Status), not stored.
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
