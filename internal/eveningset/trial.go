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
	Opened []time.Time
	// Takeaways has the evening of each Takeaway, so one can repeat.
	Takeaways []time.Time
}

// Week is seven evenings of the trial.
type Week struct {
	From, To time.Time
	// Opened is on how many of them the set was opened.
	Opened    int
	Takeaways int
}

// Trial is each week since the launch, the first one first. The weeks count
// from the evening of the launch, so all but the last are whole.
type Trial struct {
	Weeks []Week
	// Discoveries is how the two kinds of them did.
	Discoveries DiscoveryTrial
}

// Takeaways is how many were written in all.
func (t Trial) Takeaways() int {
	n := 0
	for _, w := range t.Weeks {
		n += w.Takeaways
	}
	return n
}

// Trial counts the evenings opened and the Takeaways up to now. What was done
// offline counts for the evening it was done, whenever it was sent.
func (s *Service) Trial(ctx context.Context, now time.Time) (Trial, error) {
	record, err := s.Store.Record(ctx)
	if err != nil || record.Launch.IsZero() {
		return Trial{}, err
	}
	first := Evening(record.Launch)
	var trial Trial
	if trial.Discoveries, err = s.Store.DiscoveryTrial(ctx); err != nil {
		return Trial{}, err
	}
	for from := first; !from.After(Evening(now)); from = from.AddDate(0, 0, 7) {
		trial.Weeks = append(trial.Weeks, Week{From: from, To: from.AddDate(0, 0, 6)})
	}
	count := func(evenings []time.Time, add func(*Week)) {
		for _, evening := range evenings {
			// Evenings are midnights UTC, so every day has 24 hours.
			if i := int(evening.Sub(first).Hours()) / (7 * 24); !evening.Before(first) && i < len(trial.Weeks) {
				add(&trial.Weeks[i])
			}
		}
	}
	count(record.Opened, func(w *Week) { w.Opened++ })
	count(record.Takeaways, func(w *Week) { w.Takeaways++ })
	return trial, nil
}
