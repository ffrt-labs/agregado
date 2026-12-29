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
// A Bookmark's page is hostile input. Readable is the only way its HTML
// reaches a page, and Karakeep's errors never leave this package, as they can
// name the private host.
//
// # What is recorded
//
//   - evening_set_launch: the first try that reached Karakeep (Offer.Launch).
//   - evening_sets.opened_at: the first time the page showed the set. An
//     evening is opened or not; there is no count of visits.
//   - evening_set_items: what was offered, and when it was Skipped, Done,
//     archived in Karakeep, or had its original opened.
//
// Done is kept even with Karakeep down; ToArchive is what it has not heard yet.
//
// # Seams
//
// Which Bookmarks are eligible (#312): Config.Eligible. It gets the whole
// Pile, with each Bookmark's Goal, Skips and Karakeep data, the launch and the
// Goals (ActivatedAt included), and returns those that may be offered, in the
// order given. It must store nothing: the build can still fail after it. What
// was offered on which evening is in evening_set_items.
//
// A step after Done (#312): Item.Goal says whether to ask. In
// internal/pwa/static/app.js, finish(item) moves on to the next item; the step
// goes before it. outbox.add(url, {field: text}) sends a form's fields, so the
// text survives being offline. Without script, Done redirects to /evening.
//
// Is a set waiting tonight (#313): Service.Tonight, then Set.Waiting and
// Set.MinutesWaiting. It builds the set if it may be built, so do not call it
// before the notification is due, and it does not count as opening the set;
// only Shown does. Config.Opens moves the opening earlier when the
// notification is before 17:00.
//
// Discoveries (#315): Config.Discoveries. It is asked only when places are
// free, and told tonight's Bookmarks and every saved URL. An item is not
// always a Bookmark: check Item.Kind before using Ref. What was offered before
// is in evening_set_items, kind 'discovery', by Article ID. A Discovery has no
// copy, so the page links to its original.
//
// Store changes need both the SQL and eveningsettest.Memory;
// eveningsettest.StoreContract is where to say how they behave.
package eveningset
