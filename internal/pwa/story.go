package pwa

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/felipeafreitas/agregado/internal/digestartifact"
	"github.com/felipeafreitas/agregado/internal/preferenceexport"
	"github.com/felipeafreitas/agregado/internal/stories"
	"github.com/felipeafreitas/agregado/internal/telemetry"
	"github.com/felipeafreitas/agregado/internal/writeups"
)

// Story is what a Story page shows: its member Articles, each with its
// Source, and the Story's current Vote. It holds no content (ADR-0006).
type Story struct {
	ID      string
	Members []stories.Member
	// Vote is the Story's current Vote, "up", "down" or "".
	Vote string
}

// Stories reads a Story and keeps its one Open and one current Vote, apart
// from its Articles' (CONTEXT.md: Open, Vote). Unknown ids are
// preferenceexport.ErrNotFound.
type Stories interface {
	Story(ctx context.Context, id string) (Story, error)
	OpenStory(ctx context.Context, id string) error
	// VoteStory returns when the Story was first voted on, so a changed
	// Vote replaces its Langfuse score.
	VoteStory(ctx context.Context, id string, vote Vote) (time.Time, error)
}

// StorySettings keeps the minimum Coverage for a Story, the rules that pick
// Headlines (#255) and the day whose Digest has the weekend block (#291).
type StorySettings interface {
	MinCoverage(ctx context.Context) (int, error)
	SetMinCoverage(ctx context.Context, n int) error
	HeadlineRules(ctx context.Context) (digestartifact.HeadlineRules, error)
	SetHeadlineRules(ctx context.Context, rules digestartifact.HeadlineRules) error
	WeekendDay(ctx context.Context) (time.Weekday, error)
	SetWeekendDay(ctx context.Context, day time.Weekday) error
}

// Bounds of the Headlines settings.
const (
	MaxHeadlinesSize   = 10
	MaxHeadlinesPerTag = 10
)

// MaxMinCoverage bounds the setting: above it hardly anything is a Story.
const MaxMinCoverage = 20

type storyArticle struct {
	ID, Title, Host string
}

type storyGroup struct {
	Title    string
	Articles []storyArticle
}

type storyView struct {
	ID, Title, Tag string
	Coverage       int
	Score          int
	Claims         []string
	Groups         []storyGroup
	// AlsoCovered are the Roundups whose items only link to a report the
	// page already shows.
	AlsoCovered []string
	Vote        string
	// Page is the page's own path, where its vote form posts.
	Page string
	// Sections are the Write-up's filled sections in the chosen order; none
	// when the Story has no Write-up, and the page shows its Articles.
	Sections []sectionView
	// Thread are the earlier Stories this one continues, newest first: the
	// first is the one it is an Update to (#257).
	Thread []threadView
}

// story shows a Story: headline, Coverage, its Articles grouped by Source
// and vote buttons. Viewing it is the Story's Open, unless it is a prefetch
// or the landing after an email vote. Each Article links to its own page,
// so opening one records an Open on that Article and shows which Sources
// the reader chooses.
func (a *App) story(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if !uuidPattern.MatchString(id) {
		a.notFound(w)
		return
	}
	writeUp, day := a.latestWriteUp(r.Context(), id)
	a.showStory(w, r, id, writeUp, "/stories/"+id, day)
}

// showStory renders the Story's page at path page: its Write-up when it has
// one, its Articles otherwise. With a Write-up the Story is shown as the
// Write-up froze it: an Article that joined later is not on the page. The
// Thread is shown as of the Edition of day (every Edition when zero).
func (a *App) showStory(w http.ResponseWriter, r *http.Request, id string, writeUp *writeups.WriteUp, page string, day time.Time) {
	story, err := a.Stories.Story(r.Context(), id)
	if errors.Is(err, preferenceexport.ErrNotFound) {
		a.notFound(w)
		return
	}
	if err != nil {
		a.fail(w, "load the Story", err)
		return
	}
	if !prefetch(r) && r.URL.Query().Get("voted") == "" {
		if err := a.Stories.OpenStory(r.Context(), id); err != nil {
			logWarn("record Story Open", id, err)
		}
	}
	members := story.Members
	if writeUp != nil {
		members = frozenMembers(members, *writeUp)
	}
	reporting, echoes := stories.Echoes(members)
	headline := stories.Headline(reporting)
	view := storyView{
		ID: id, Title: headline.Title, Tag: stories.Tag(members),
		Coverage: stories.Coverage(members), Score: stories.Score(members),
		Claims: digestartifact.Claims(headline.Summary), Vote: story.Vote, Page: page,
		Thread: a.thread(r.Context(), id, day),
	}
	if writeUp != nil {
		view.Sections = writeUpSections(*writeUp, a.sections(r.Context()))
	}
	shown := map[string]bool{}
	for _, g := range stories.BySource(reporting) {
		group := storyGroup{Title: g.Title}
		if group.Title == "" {
			group.Title = "Source " + g.SourceID
		}
		shown[group.Title] = true
		for _, m := range g.Articles {
			group.Articles = append(group.Articles, storyArticle{ID: m.ArticleID, Title: m.Title, Host: digestartifact.Host(m.CanonicalURL, m.Author)})
		}
		view.Groups = append(view.Groups, group)
	}
	for _, title := range stories.SourceTitles(echoes) {
		if !shown[title] {
			shown[title] = true
			view.AlsoCovered = append(view.AlsoCovered, title)
		}
	}
	a.render(w, http.StatusOK, "story.html", view)
}

// voteStory stores the Story's Vote from its page's buttons.
func (a *App) voteStory(w http.ResponseWriter, r *http.Request) {
	a.recordStoryVote(w, r, r.PostFormValue("vote"), "/stories/"+chi.URLParam(r, "id"))
}

// voteStoryLink is older emails' GET vote link for a Story item, as /f/{id}
// is an Article's. It lands on the Story page without counting an Open.
func (a *App) voteStoryLink(w http.ResponseWriter, r *http.Request) {
	vote := chi.URLParam(r, "vote")
	a.recordStoryVote(w, r, vote, "/stories/"+chi.URLParam(r, "id")+"?voted="+vote)
}

func (a *App) recordStoryVote(w http.ResponseWriter, r *http.Request, form, next string) {
	id := chi.URLParam(r, "id")
	if !uuidPattern.MatchString(id) {
		a.notFound(w)
		return
	}
	vote, ok := parseVote(form)
	if !ok {
		http.Error(w, "vote must be up or down", http.StatusBadRequest)
		return
	}
	firstVotedAt, err := a.Stories.VoteStory(r.Context(), id, vote)
	if errors.Is(err, preferenceexport.ErrNotFound) {
		a.notFound(w)
		return
	}
	if err != nil {
		a.fail(w, "record the Vote", err)
		return
	}
	telemetry.EmitScore(r.Context(), a.Scores, telemetry.CategoricalScore(telemetry.StoryKey(id), telemetry.UserVoteScore, string(vote), firstVotedAt))
	http.Redirect(w, r, next, http.StatusSeeOther)
}

// minCoverage is the stored setting, or the default when it cannot be read.
func (a *App) minCoverage(ctx context.Context) int {
	if a.StorySettings != nil {
		if n, err := a.StorySettings.MinCoverage(ctx); err == nil && n >= stories.DefaultMinCoverage {
			return n
		}
	}
	return stories.DefaultMinCoverage
}

func (a *App) saveStorySettings(w http.ResponseWriter, r *http.Request) {
	if a.StorySettings == nil {
		http.Error(w, "Story settings are not available", http.StatusServiceUnavailable)
		return
	}
	n, err := strconv.Atoi(r.PostFormValue("min_coverage"))
	if err != nil || n < stories.DefaultMinCoverage || n > MaxMinCoverage {
		http.Error(w, fmt.Sprintf("minimum Coverage must be a whole number from %d to %d", stories.DefaultMinCoverage, MaxMinCoverage), http.StatusBadRequest)
		return
	}
	if err := a.StorySettings.SetMinCoverage(r.Context(), n); err != nil {
		a.fail(w, "save the Story settings", err)
		return
	}
	http.Redirect(w, r, "/settings?tab=stories&done=stories", http.StatusSeeOther)
}

// headlineRules is the stored setting, or the defaults when it cannot be read.
func (a *App) headlineRules(ctx context.Context) digestartifact.HeadlineRules {
	if a.StorySettings != nil {
		if rules, err := a.StorySettings.HeadlineRules(ctx); err == nil {
			return rules.OrDefaults()
		}
	}
	return digestartifact.DefaultHeadlineRules
}

func (a *App) saveHeadlineSettings(w http.ResponseWriter, r *http.Request) {
	if a.StorySettings == nil {
		http.Error(w, "Headlines settings are not available", http.StatusServiceUnavailable)
		return
	}
	field := func(name string, min, max int) (int, bool) {
		n, err := strconv.Atoi(r.PostFormValue(name))
		return n, err == nil && n >= min && n <= max
	}
	minCoverage, ok1 := field("headlines_min_coverage", stories.DefaultMinCoverage, MaxMinCoverage)
	size, ok2 := field("headlines_size", 1, MaxHeadlinesSize)
	perTag, ok3 := field("headlines_per_tag", 1, MaxHeadlinesPerTag)
	if !ok1 || !ok2 || !ok3 {
		http.Error(w, fmt.Sprintf("Headlines need a minimum Coverage from %d to %d, a size from 1 to %d and a per-tag cap from 1 to %d",
			stories.DefaultMinCoverage, MaxMinCoverage, MaxHeadlinesSize, MaxHeadlinesPerTag), http.StatusBadRequest)
		return
	}
	rules := digestartifact.HeadlineRules{MinCoverage: minCoverage, Size: size, PerTag: perTag}
	if err := a.StorySettings.SetHeadlineRules(r.Context(), rules); err != nil {
		a.fail(w, "save the Headlines settings", err)
		return
	}
	http.Redirect(w, r, "/settings?tab=headlines&done=headlines", http.StatusSeeOther)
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
		a.fail(w, "save the weekend block settings", err)
		return
	}
	http.Redirect(w, r, "/settings?tab=weekend&done=weekend", http.StatusSeeOther)
}
