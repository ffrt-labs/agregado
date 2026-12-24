// Package happenings is what a Listings issue becomes (CONTEXT.md:
// Happening; ADR-0018): something to go to, with its dates checked in code
// against the words the issue gave them in.
package happenings

// Happening is one announced thing to go to. A When that is unclear keeps
// the issue's own words in Announced.
type Happening struct {
	// ID is the stored Happening's, "" for one not stored yet.
	ID string
	// Title is short and in English, proper names untouched; Description is
	// one line in English.
	Title, Description string
	Venue, District    string
	// URL is the Happening's own page, "" when the issue gave no link.
	URL  string
	When When
	// Time is when it starts, "15:04", "" when not given or date unclear.
	Time string

	Announced Announcement
}

// Announcement is how one issue announced a Happening: its original
// headline, the exact words its dates were read from, the link it gave, and
// the period that issue covers, which is as long as an unclear date is worth
// showing.
type Announcement struct {
	Headline, DateText string
	URL                string
	Period             Period
}
