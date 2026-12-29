package digestartifact

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/felipeafreitas/agregado/internal/evidence"
	"github.com/felipeafreitas/agregado/internal/happenings"
)

// Happenings reads every stored Happening; which of them the weekend block
// names is happenings.WeekendAfter's to say.
type Happenings interface {
	Stored(ctx context.Context) ([]happenings.Listed, error)
}

// WeekendSettings keeps the day whose Digest carries the weekend block.
type WeekendSettings interface {
	WeekendDay(ctx context.Context) (time.Weekday, error)
}

// DefaultWeekendDay applies until Settings say otherwise.
const DefaultWeekendDay = time.Friday

// WithWeekend adds the weekend block (CONTEXT.md: Digest, #291) to the Digest
// of one day a week. Without it no Digest has one.
func WithWeekend(h Happenings, s WeekendSettings) Option {
	return func(svc *Service) { svc.happenings, svc.weekendSettings = h, s }
}

// WeekendBlock is the Happenings of one weekend and Coming Up's address.
type WeekendBlock struct {
	happenings.Weekend
	ComingUpURL string
}

// weekend is the block for the Digest of day, nil when that day has none or
// nothing is on. day is the date key, read as the civil day it names. The
// Digest goes out without the block when it cannot be worked out.
func (s *Service) weekend(ctx context.Context, day time.Time) *WeekendBlock {
	if s.happenings == nil {
		return nil
	}
	failed := func(what string, err error) *WeekendBlock {
		evidence.Error(ctx, evidence.Failure{Code: evidence.DigestWeekendFailed, Msg: "digest: built without the weekend block", Err: err},
			"component", "digestartifact", "date", day.Format(time.DateOnly), "failed", what)
		return nil
	}
	set, err := s.weekendSettings.WeekendDay(ctx)
	if err != nil {
		return failed("read the weekend day", err)
	}
	if day.Weekday() != set {
		return nil
	}
	stored, err := s.happenings.Stored(ctx)
	if err != nil {
		return failed("read the Happenings", err)
	}
	w := happenings.WeekendAfter(stored, day)
	slog.Info("digest: weekend block", "component", "digestartifact", "date", day.Format(time.DateOnly),
		"friday", w.Friday.Format(time.DateOnly), "happenings", len(w.Happenings), "more", w.More)
	if len(w.Happenings) == 0 {
		return nil
	}
	return &WeekendBlock{Weekend: w, ComingUpURL: s.baseURL + "/coming-up"}
}

// weekendView is the weekend block as the templates show it.
type weekendView struct {
	Friday, Sunday time.Time
	Lines          []weekendLine
	More           int
	ComingUpURL    string
}

type weekendLine struct {
	Title, When, Venue string
	URL                string // the Happening's own page, "" when it has none
}

func newWeekendView(b *WeekendBlock) *weekendView {
	if b == nil {
		return nil
	}
	view := &weekendView{Friday: b.Friday, Sunday: b.Sunday, More: b.More, ComingUpURL: b.ComingUpURL}
	for _, h := range b.Happenings {
		view.Lines = append(view.Lines, weekendLine{Title: h.Title, When: weekendWhen(h.Happening, b.Weekend), Venue: h.Venue, URL: h.URL})
	}
	return view
}

// weekendWhen is when a Happening is on that weekend: "Sat, 20:00", "Fri to
// Sun", "Opens Sat" or, for a run already open, "Until Sun, Dec 20". That one
// leaves the time out, which would read as when it closes.
func weekendWhen(h happenings.Happening, w happenings.Weekend) string {
	var days []string
	for _, d := range w.On(h.When) {
		days = append(days, d.Format("Mon"))
	}
	if h.When.Run() && len(days) == 0 {
		return "Until " + h.When.End.Format("Mon, Jan 2")
	}
	when := strings.Join(days, " and ")
	if h.When.Run() {
		when = "Opens " + when
	} else if len(days) == 3 {
		when = fmt.Sprintf("%s to %s", days[0], days[2])
	}
	if h.Time != "" {
		when += ", " + h.Time
	}
	return when
}
