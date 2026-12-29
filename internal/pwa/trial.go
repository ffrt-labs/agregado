package pwa

import (
	"context"

	"github.com/felipeafreitas/agregado/internal/eveningset"
)

// trialView is the Trial tab: how the Evening Set is used, by week since its
// launch. It is only to be read; nothing here is a nudge (ADR-0019).
type trialView struct {
	Weeks []trialWeek
	// Total is "3 Takeaways".
	Total       string
	Discoveries eveningset.DiscoveryTrial
}

type trialWeek struct {
	eveningset.Week
	// Current is the week that has not ended.
	Current bool
}

func (a *App) trialView(ctx context.Context) (trialView, error) {
	if a.Evening == nil {
		return trialView{}, nil
	}
	now := a.Now()
	trial, err := a.Evening.Trial(ctx, now)
	view := trialView{Total: plural(trial.Takeaways(), "Takeaway", "Takeaways"), Discoveries: trial.Discoveries}
	for _, week := range trial.Weeks {
		view.Weeks = append(view.Weeks, trialWeek{Week: week, Current: !week.To.Before(eveningset.Evening(now))})
	}
	return view, err
}
