package eveningset

import (
	"context"
	"time"
)

// Record is what the trial is judged by. Its dates are evenings, the oldest
// first.
type Record struct {
	// Launch is zero before the first set.
	Launch time.Time
	// Start is the first evening a message about the set went out, zero before
	// that: without its cue nobody knows of it.
	Start  time.Time
	Opened []time.Time
	// Takeaways are all of them, those of the newest evening first.
	Takeaways []Written
}

// Written is a Takeaway and what it is about, as its set had it.
type Written struct {
	Evening time.Time
	Goal    string
	Title   string
	// URL is the original, "" when there is none.
	URL  string
	Text string
}

// Week is seven evenings of the trial.
type Week struct {
	From, To time.Time
	// Evenings says on which of them the set was opened, From's first.
	Evenings  [7]bool
	Takeaways int
}

// Opened is on how many evenings the set was opened.
func (w Week) Opened() int {
	n := 0
	for _, opened := range w.Evenings {
		if opened {
			n++
		}
	}
	return n
}

// Trial is each week since Record.Start, the first one first. The weeks count
// from that evening, so all but the last are whole; before it there are none.
type Trial struct {
	Weeks []Week
	// Takeaways are all of them, the newest first.
	Takeaways []Written
	// Discoveries is how the two kinds of them did.
	Discoveries DiscoveryTrial
}

// Trial counts the evenings opened and the Takeaways up to now. What was done
// offline counts for the evening it was done, whenever it was sent.
func (s *Service) Trial(ctx context.Context, now time.Time) (Trial, error) {
	record, err := s.Store.Record(ctx)
	if err != nil {
		return Trial{}, err
	}
	first := record.Start
	trial := Trial{Takeaways: record.Takeaways}
	if trial.Discoveries, err = s.Store.DiscoveryTrial(ctx); err != nil {
		return Trial{}, err
	}
	if first.IsZero() {
		return trial, nil
	}
	for from := first; !from.After(Evening(now)); from = from.AddDate(0, 0, 7) {
		trial.Weeks = append(trial.Weeks, Week{From: from, To: from.AddDate(0, 0, 6)})
	}
	// week is the week an evening is in, nil for none, and its place there.
	week := func(evening time.Time) (*Week, int) {
		days := int(evening.Sub(first).Hours()) / 24 // midnights UTC, so whole days
		if evening.Before(first) || days/7 >= len(trial.Weeks) {
			return nil, 0
		}
		return &trial.Weeks[days/7], days % 7
	}
	for _, evening := range record.Opened {
		if w, day := week(evening); w != nil {
			w.Evenings[day] = true
		}
	}
	for _, t := range record.Takeaways {
		if w, _ := week(t.Evening); w != nil {
			w.Takeaways++
		}
	}
	return trial, nil
}
