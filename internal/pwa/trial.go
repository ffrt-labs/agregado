package pwa

import (
	"context"
	"strings"
	"time"

	"github.com/felipeafreitas/agregado/internal/eveningset"
)

// trialView is the Trial tab: how the Evening Set is used, by week since its
// first message, and what came of it. It is only to be read; nothing here is a nudge
// (ADR-0019).
type trialView struct {
	Weeks []trialWeek
	// Total is "3 Takeaways".
	Total string
	// Takeaways are all of them, the newest first.
	Takeaways   []eveningset.Written
	Discoveries eveningset.DiscoveryTrial
}

type trialWeek struct {
	eveningset.Week
	// Current is the week that has not ended.
	Current bool
	// Days are its seven evenings; Names says in words which were opened.
	Days  []trialDay
	Names string
}

type trialDay struct {
	// Letter is the weekday's first.
	Letter string
	// Opened, or Ahead: the evening has not come yet.
	Opened, Ahead bool
}

func newTrialWeek(week eveningset.Week, tonight time.Time) trialWeek {
	view := trialWeek{Week: week, Current: !week.To.Before(tonight), Names: "None opened"}
	var names []string
	for i, opened := range week.Evenings {
		day := week.From.AddDate(0, 0, i)
		view.Days = append(view.Days, trialDay{Letter: day.Format("Mon")[:1], Opened: opened, Ahead: day.After(tonight)})
		if opened {
			names = append(names, day.Format("Mon 2"))
		}
	}
	if len(names) > 0 {
		view.Names = "Opened " + strings.Join(names, ", ")
	}
	return view
}

func (a *App) trialView(ctx context.Context) (trialView, error) {
	if a.Evening == nil {
		return trialView{}, nil
	}
	now := a.Now()
	trial, err := a.Evening.Trial(ctx, now)
	view := trialView{Total: plural(len(trial.Takeaways), "Takeaway", "Takeaways"), Takeaways: trial.Takeaways, Discoveries: trial.Discoveries}
	for _, week := range trial.Weeks {
		view.Weeks = append(view.Weeks, newTrialWeek(week, eveningset.Evening(now)))
	}
	return view, err
}
