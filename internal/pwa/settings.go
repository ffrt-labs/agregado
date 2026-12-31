package pwa

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/felipeafreitas/agregado/internal/digestartifact"
	"github.com/felipeafreitas/agregado/internal/eveningset"
	"github.com/felipeafreitas/agregado/internal/evidence"
	"github.com/felipeafreitas/agregado/internal/preferences"
	"github.com/felipeafreitas/agregado/internal/sources"
)

type sourceRow struct {
	sources.Source
	Types []sources.Type
}

type versionRow struct {
	ID        int64
	Source    string
	CreatedAt time.Time
	Content   string
	Current   bool
}

// settingsTabs are the Settings page's tabs, in order; the first is the
// default. Each names a panel and is reached as /settings?tab=<name>.
var settingsTabs = []struct{ Name, Title string }{
	{"sources", "Sources"},
	{"preferences", "Preferences"},
	{"goals", "Goals"},
	{"evening", "To Read"},
	{"stories", "Stories"},
	{"headlines", "Headlines"},
	{"weekend", "Weekend"},
	{"trial", "Trial"},
}

// settingsTab is the tab a request asks for, or the first.
func settingsTab(r *http.Request) string {
	want := r.URL.Query().Get("tab")
	for _, t := range settingsTabs {
		if t.Name == want {
			return want
		}
	}
	return settingsTabs[0].Name
}

type tabRow struct {
	Name, Title string
	Open        bool
}

type weekendDayRow struct {
	Day time.Weekday
	Set bool
}

type settingsView struct {
	// Tab is the open tab; Tabs are all of them, for the tab bar.
	Tab     string
	Tabs    []tabRow
	Types   []sources.Type
	Sources []sourceRow
	Counts  string
	// SourcesNote explains a partial list: Miniflux unconfigured or failing.
	SourcesNote string
	Notice      string
	// Profile is the editor's text: the current profile, or a rejected edit.
	Profile      string
	ProfileError string
	Versions     []versionRow
	// MinCoverage is how many distinct Outlets or Roundups a Story needs.
	MinCoverage int
	// Headlines are the rules that pick the Digest's Headlines.
	Headlines digestartifact.HeadlineRules
	// WeekendDays are the days the weekend block can go out on, Monday first.
	WeekendDays []weekendDayRow
	// WriteUpSections are the Story page sections, shown ones first in order.
	WriteUpSections []sectionRow
	Goals           goalsView
	// Evening is the Evening Set's notification.
	Evening eveningset.NotificationStatus
	Trial   trialView
}

// EveningOff is how many ignored evenings turn it off.
func (settingsView) EveningOff() int { return eveningset.MaxIgnored }

// RemindAt is when its reminder comes.
func (settingsView) RemindAt() string { return eveningset.RemindAt.String() }

var notices = map[string]string{
	"type":      "Source types saved.",
	"notype":    "No Source type changed.",
	"saved":     "PREFERENCES.md saved as a new version.",
	"unchanged": "PREFERENCES.md is unchanged; no version added.",
	"restored":  "Version restored; it is now current.",
	"stories":   "Story settings saved.",
	"headlines": "Headlines settings saved.",
	"weekend":   "Weekend block settings saved.",
	"evening":   "To Read messages saved.",
	"writeups":  "Story page settings saved.",

	"goal":         "Goals saved. They apply from the next set To Read.",
	"goal-parked":  "Goal Parked. It affects nothing from the next set To Read.",
	"goal-later":   "Goal kept Parked for later.",
	"goal-removed": "Goal removed.",
}

func (a *App) settings(w http.ResponseWriter, r *http.Request) {
	view, err := a.settingsView(r, "")
	if err != nil {
		a.fail(w, r, evidence.PWALoadFailed, "load Settings", err)
		return
	}
	view.Notice = notices[r.URL.Query().Get("done")]
	a.render(w, http.StatusOK, "settings.html", view)
}

// settingsView builds the page. A non-empty edit replaces the current profile
// in the editor, so a rejected edit is not lost.
func (a *App) settingsView(r *http.Request, edit string) (settingsView, error) {
	ctx := r.Context()
	var view settingsView
	view.Tab = settingsTab(r)
	for _, t := range settingsTabs {
		view.Tabs = append(view.Tabs, tabRow{Name: t.Name, Title: t.Title, Open: t.Name == view.Tab})
	}
	view.Types = sources.Types
	list, note, err := a.sourceList(r)
	if err != nil {
		return view, err
	}
	view.SourcesNote = note
	for _, s := range list {
		view.Sources = append(view.Sources, sourceRow{Source: s, Types: sources.Types})
	}
	view.Counts = countLine(sources.Count(list))
	view.MinCoverage = a.minCoverage(ctx)
	view.Headlines = a.headlineRules(ctx)
	weekend := a.weekendDay(ctx)
	for i := range 7 {
		day := (time.Monday + time.Weekday(i)) % 7
		view.WeekendDays = append(view.WeekendDays, weekendDayRow{Day: day, Set: day == weekend})
	}
	view.WriteUpSections = sectionRows(a.sections(ctx))

	if view.Goals, err = a.goalsView(r); err != nil {
		return view, err
	}
	if view.Trial, err = a.trialView(ctx); err != nil {
		return view, err
	}

	if view.Evening, err = a.Notification.Status(ctx, a.Now()); err != nil {
		return view, err
	}

	view.Profile = edit
	if edit == "" {
		current, err := a.Preferences.Current(ctx)
		if err != nil && !errors.Is(err, preferences.ErrNoProfile) {
			return view, err
		}
		view.Profile = current
	}
	versions, err := a.Preferences.Versions(ctx)
	if err != nil {
		return view, err
	}
	for i, v := range versions {
		view.Versions = append(view.Versions, versionRow{ID: v.ID, Source: v.Source, CreatedAt: v.CreatedAt, Content: v.Content, Current: i == 0})
	}
	return view, nil
}

// sourceList is every Source: Miniflux's feeds joined with the stored types.
// Without Miniflux it is the typed Sources only, with a note saying so.
func (a *App) sourceList(r *http.Request) ([]sources.Source, string, error) {
	typed, err := a.Sources.Types(r.Context())
	if err != nil {
		return nil, "", err
	}
	if a.Feeds == nil {
		return sources.List(nil, typed), "Miniflux is not configured, so only Sources already typed are listed.", nil
	}
	feeds, err := a.Feeds.Feeds(r.Context())
	if err != nil {
		slog.Warn("pwa: list Miniflux feeds failed", "component", "pwa", "err", err)
		return sources.List(nil, typed), "Miniflux could not be reached, so only Sources already typed are listed.", nil
	}
	return sources.List(feeds, typed), "", nil
}

// countLine reports the number of Sources by type (#252); phase 4 reads it.
func countLine(c sources.Counts) string {
	return fmt.Sprintf("%s, %s, %s, %d Listings; %d untyped, judged as Voices.",
		plural(c.Outlet, "Outlet", "Outlets"), plural(c.Voice, "Voice", "Voices"), plural(c.Roundup, "Roundup", "Roundups"), c.Listings, c.Untyped)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

// setSourceTypes saves every Source type the form changed, in one go. Each
// row sends type_<id>; with the "apply" button, the checked Sources (pick)
// all take bulk_type instead. Rows left as they were are not written.
func (a *App) setSourceTypes(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	list, _, err := a.sourceList(r)
	if err != nil {
		a.fail(w, r, evidence.PWALoadFailed, "load the Sources", err)
		return
	}
	want := map[string]sources.Type{}
	if r.PostForm.Has("apply") {
		typ, err := sources.Parse(r.PostFormValue("bulk_type"))
		if err != nil {
			http.Error(w, "choose a type for the checked Sources", http.StatusBadRequest)
			return
		}
		for _, id := range r.PostForm["pick"] {
			want[id] = typ
		}
	} else {
		for key, values := range r.PostForm {
			id, ok := strings.CutPrefix(key, "type_")
			if !ok || len(values) == 0 || values[0] == "" {
				continue
			}
			typ, err := sources.Parse(values[0])
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			want[id] = typ
		}
	}
	// The title is kept with the type so the Source keeps a name when
	// Miniflux can't be asked.
	changed := 0
	for _, s := range list {
		typ, ok := want[s.ID]
		if !ok || typ == s.Type {
			continue
		}
		if err := a.Sources.SetType(r.Context(), sources.Typed{ID: s.ID, Type: typ, Title: s.Title}); err != nil {
			a.fail(w, r, evidence.PWASaveFailed, "save the Source type", err)
			return
		}
		s.Type = typ
		changed++
	}
	done := "notype"
	if changed > 0 {
		done = "type"
		if list, _, err := a.sourceList(r); err == nil {
			slog.Info("pwa: Sources typed", "component", "pwa", "changed", changed, "counts", countLine(sources.Count(list)))
		}
	}
	http.Redirect(w, r, "/settings?tab=sources&done="+done, http.StatusSeeOther)
}

func (a *App) saveProfile(w http.ResponseWriter, r *http.Request) {
	text := r.PostFormValue("profile")
	_, changed, err := a.Preferences.Replace(r.Context(), text)
	var invalid *preferences.InvalidError
	if errors.As(err, &invalid) {
		view, verr := a.settingsView(r, text)
		if verr != nil {
			a.fail(w, r, evidence.PWALoadFailed, "load Settings", verr)
			return
		}
		view.ProfileError = invalid.Error()
		view.Tab = "preferences"
		for i := range view.Tabs {
			view.Tabs[i].Open = view.Tabs[i].Name == view.Tab
		}
		a.render(w, http.StatusUnprocessableEntity, "settings.html", view)
		return
	}
	if err != nil {
		a.fail(w, r, evidence.PWASaveFailed, "save PREFERENCES.md", err)
		return
	}
	done := "unchanged"
	if changed {
		done = "saved"
	}
	http.Redirect(w, r, "/settings?tab=preferences&done="+done, http.StatusSeeOther)
}

func (a *App) restoreProfile(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		a.notFound(w)
		return
	}
	_, err = a.Preferences.Restore(r.Context(), id)
	if errors.Is(err, preferences.ErrNoVersion) {
		a.notFound(w)
		return
	}
	if err != nil {
		a.fail(w, r, evidence.PWASaveFailed, "restore the version", err)
		return
	}
	http.Redirect(w, r, "/settings?tab=preferences&done=restored", http.StatusSeeOther)
}

// EveningNotification is the Evening Set's notification and reminder
// (eveningset.Notifier).
type EveningNotification interface {
	Status(ctx context.Context, now time.Time) (eveningset.NotificationStatus, error)
	Save(ctx context.Context, at eveningset.TimeOfDay, on bool, now time.Time) error
}

func (a *App) saveEveningNotification(w http.ResponseWriter, r *http.Request) {
	at, err := eveningset.ParseNotifyAt(r.PostFormValue("at"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := a.Notification.Save(r.Context(), at, r.PostFormValue("on") == "1", a.Now()); err != nil {
		a.fail(w, r, evidence.PWASaveFailed, "save the evening notification", err)
		return
	}
	http.Redirect(w, r, "/settings?tab=evening&done=evening", http.StatusSeeOther)
}

// weekendDay is the stored setting, or the default when it cannot be read.
func (a *App) weekendDay(ctx context.Context) time.Weekday {
	if a.StorySettings != nil {
		if day, err := a.StorySettings.WeekendDay(ctx); err == nil {
			return day
		}
	}
	return digestartifact.DefaultWeekendDay
}

func (a *App) saveWeekendSettings(w http.ResponseWriter, r *http.Request) {
	if a.StorySettings == nil {
		http.Error(w, "Weekend block settings are not available", http.StatusServiceUnavailable)
		return
	}
	n, err := strconv.Atoi(r.PostFormValue("weekend_day"))
	if err != nil || n < int(time.Sunday) || n > int(time.Saturday) {
		http.Error(w, "choose a day of the week", http.StatusBadRequest)
		return
	}
	if err := a.StorySettings.SetWeekendDay(r.Context(), time.Weekday(n)); err != nil {
		a.fail(w, r, evidence.PWASaveFailed, "save the weekend block settings", err)
		return
	}
	http.Redirect(w, r, "/settings?tab=weekend&done=weekend", http.StatusSeeOther)
}
