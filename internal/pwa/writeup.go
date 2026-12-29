package pwa

import (
	"context"
	"log/slog"
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/felipeafreitas/agregado/internal/digestartifact"
	"github.com/felipeafreitas/agregado/internal/evidence"
	"github.com/felipeafreitas/agregado/internal/stories"
	"github.com/felipeafreitas/agregado/internal/writeups"
)

// WriteUps reads the Write-ups saved with each Edition (#256). They are
// never changed once saved, so an Edition's Story page always shows what
// that day's email quoted.
type WriteUps interface {
	WriteUp(ctx context.Context, day time.Time, storyID string) (writeups.WriteUp, bool, error)
	LatestWriteUp(ctx context.Context, storyID string) (writeups.WriteUp, time.Time, bool, error)
}

// WriteUpSections keeps which Story page sections are shown, in order.
type WriteUpSections interface {
	WriteUpSections(ctx context.Context) ([]string, error)
	SetWriteUpSections(ctx context.Context, sections []string) error
}

type citeView struct {
	N         int
	ArticleID string
	// Label names the Article on hover: "Source: title".
	Label string
}

type claimView struct {
	Text  string
	Cites []citeView
}

type highlightView struct {
	Title string
	claimView
}

type eventView struct {
	Date string
	claimView
}

type perspectiveView struct {
	Source string
	claimView
}

type quoteView struct {
	Text, Speaker, Source string
	Cites                 []citeView
}

type sourceView struct {
	N                             int
	ArticleID, SourceTitle, Title string
}

// sectionView is one filled section of a Write-up; Name says which field
// holds it.
type sectionView struct {
	Name, Title  string
	Paragraphs   [][]claimView
	Highlights   []highlightView
	Quote        *quoteView
	Perspectives []perspectiveView
	Timeline     []eventView
	Images       []writeups.Image
	Sources      []sourceView
}

// editionStory is a Story's page in one Edition: the Write-up saved with
// that Edition, else the Story's Articles.
func (a *App) editionStory(w http.ResponseWriter, r *http.Request) {
	day, id, ok := editionStoryParams(r)
	if !ok {
		a.notFound(w)
		return
	}
	var writeUp *writeups.WriteUp
	if a.WriteUps != nil {
		saved, found, err := a.WriteUps.WriteUp(r.Context(), day, id)
		if err != nil {
			a.fail(w, r, evidence.PWALoadFailed, "load the Write-up", err)
			return
		}
		if found {
			writeUp = &saved
		}
	}
	a.showStory(w, r, id, writeUp, digestartifact.EditionStoryPath(day, id), day)
}

func editionStoryParams(r *http.Request) (time.Time, string, bool) {
	day, err := time.Parse("2006-01-02", chi.URLParam(r, "date"))
	id := chi.URLParam(r, "id")
	return day, id, err == nil && uuidPattern.MatchString(id)
}

func (a *App) voteEditionStory(w http.ResponseWriter, r *http.Request) {
	day, id, ok := editionStoryParams(r)
	if !ok {
		a.notFound(w)
		return
	}
	a.recordStoryVote(w, r, r.PostFormValue("vote"), digestartifact.EditionStoryPath(day, id))
}

func (a *App) voteEditionStoryLink(w http.ResponseWriter, r *http.Request) {
	day, id, ok := editionStoryParams(r)
	if !ok {
		a.notFound(w)
		return
	}
	vote := chi.URLParam(r, "vote")
	a.recordStoryVote(w, r, vote, digestartifact.EditionStoryPath(day, id)+"?voted="+vote)
}

// latestWriteUp is the Story's newest Write-up and its Edition's date, for
// its undated page; nil and the zero date for none.
func (a *App) latestWriteUp(ctx context.Context, id string) (*writeups.WriteUp, time.Time) {
	if a.WriteUps == nil {
		return nil, time.Time{}
	}
	w, day, found, err := a.WriteUps.LatestWriteUp(ctx, id)
	if err != nil {
		slog.Warn("pwa: load the latest Write-up failed", "component", "pwa", "story_id", id, "err", err)
	}
	if err != nil || !found {
		return nil, time.Time{}
	}
	return &w, day
}

// sections are the reader's chosen sections, every one when unset.
func (a *App) sections(ctx context.Context) []string {
	if a.Sections != nil {
		if s, err := a.Sections.WriteUpSections(ctx); err == nil && len(s) > 0 {
			return s
		}
	}
	return writeups.DefaultSections
}

// frozenMembers are the live members the Write-up was written from. An
// Article that joined the Story later is left out; one since deleted is
// rebuilt from the snapshot.
func frozenMembers(live []stories.Member, w writeups.WriteUp) []stories.Member {
	byID := map[string]stories.Member{}
	for _, m := range live {
		byID[m.ArticleID] = m
	}
	out := make([]stories.Member, 0, len(w.Sources))
	for _, s := range w.Sources {
		m, ok := byID[s.ArticleID]
		if !ok {
			m = stories.Member{ArticleID: s.ArticleID, SourceTitle: s.SourceTitle, Title: s.Title, CanonicalURL: s.CanonicalURL}
		}
		out = append(out, m)
	}
	return out
}

// writeUpSections lays out the filled sections in the chosen order and
// numbers citations per Story, in the order a reader meets them. The
// Sources section lists every Article, cited first.
func writeUpSections(w writeups.WriteUp, order []string) []sectionView {
	sources := map[string]writeups.Source{}
	for _, s := range w.Sources {
		sources[s.ArticleID] = s
	}
	numbers := map[string]int{}
	cite := func(id string) citeView {
		if numbers[id] == 0 {
			numbers[id] = len(numbers) + 1
		}
		s := sources[id]
		return citeView{N: numbers[id], ArticleID: id, Label: s.SourceTitle + ": " + s.Title}
	}
	claim := func(text string, ids []string) claimView {
		c := claimView{Text: text}
		for _, id := range ids {
			c.Cites = append(c.Cites, cite(id))
		}
		return c
	}
	var out []sectionView
	sourcesAt := -1
	for _, name := range order {
		s := sectionView{Name: name, Title: writeups.SectionTitles[name]}
		filled := false
		switch name {
		case writeups.SectionSummary:
			for _, p := range w.Summary {
				var paragraph []claimView
				for _, c := range p {
					paragraph = append(paragraph, claim(c.Text, c.Cites))
				}
				s.Paragraphs = append(s.Paragraphs, paragraph)
			}
			filled = len(s.Paragraphs) > 0
		case writeups.SectionHighlights:
			for _, h := range w.Highlights {
				s.Highlights = append(s.Highlights, highlightView{Title: h.Title, claimView: claim(h.Text, h.Cites)})
			}
			filled = len(s.Highlights) > 0
		case writeups.SectionQuote:
			if q := w.Quote; q != nil {
				s.Quote = &quoteView{Text: q.Text, Speaker: q.Speaker, Source: q.Source, Cites: []citeView{cite(q.ArticleID)}}
				filled = true
			}
		case writeups.SectionPerspectives:
			for _, p := range w.Perspectives {
				view := perspectiveView{claimView: claim(p.Text, p.Cites)}
				if len(p.Cites) > 0 {
					view.Source = sources[p.Cites[0]].SourceTitle
				}
				s.Perspectives = append(s.Perspectives, view)
			}
			filled = len(s.Perspectives) > 0
		case writeups.SectionTimeline:
			for _, e := range w.Timeline {
				s.Timeline = append(s.Timeline, eventView{Date: e.Date, claimView: claim(e.Text, e.Cites)})
			}
			filled = len(s.Timeline) > 0
		case writeups.SectionImages:
			s.Images = w.Images
			for _, i := range w.Images {
				cite(i.ArticleID)
			}
			filled = len(s.Images) > 0
		case writeups.SectionSources:
			sourcesAt, filled = len(out), len(w.Sources) > 0
		}
		if filled {
			out = append(out, s)
		}
	}
	if sourcesAt >= 0 {
		for _, s := range w.Sources {
			n := cite(s.ArticleID).N
			out[sourcesAt].Sources = append(out[sourcesAt].Sources, sourceView{N: n, ArticleID: s.ArticleID, SourceTitle: s.SourceTitle, Title: s.Title})
		}
		sort.SliceStable(out[sourcesAt].Sources, func(i, j int) bool { return out[sourcesAt].Sources[i].N < out[sourcesAt].Sources[j].N })
	}
	return out
}

// sectionRow is one section in Settings.
type sectionRow struct {
	Name, Title string
	Shown       bool
	Order       int
}

func sectionRows(shown []string) []sectionRow {
	var rows []sectionRow
	visible := map[string]bool{}
	for i, name := range shown {
		visible[name] = true
		rows = append(rows, sectionRow{Name: name, Title: writeups.SectionTitles[name], Shown: true, Order: i + 1})
	}
	for _, name := range writeups.DefaultSections {
		if !visible[name] {
			rows = append(rows, sectionRow{Name: name, Title: writeups.SectionTitles[name], Order: len(rows) + 1})
		}
	}
	return rows
}

// saveWriteUpSettings keeps the ticked sections, ordered by their numbers
// (ties keep the default order).
func (a *App) saveWriteUpSettings(w http.ResponseWriter, r *http.Request) {
	type ranked struct {
		name  string
		order int
	}
	var chosen []ranked
	for i, name := range writeups.DefaultSections {
		if r.PostFormValue("show_"+name) == "" {
			continue
		}
		order, err := strconv.Atoi(r.PostFormValue("order_" + name))
		if err != nil {
			order = i + 1
		}
		chosen = append(chosen, ranked{name, order})
	}
	sort.SliceStable(chosen, func(i, j int) bool { return chosen[i].order < chosen[j].order })
	names := make([]string, len(chosen))
	for i, c := range chosen {
		names[i] = c.name
	}
	sections, err := writeups.ParseSections(names)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if a.Sections == nil {
		http.Error(w, "Write-up settings are not available", http.StatusServiceUnavailable)
		return
	}
	if err := a.Sections.SetWriteUpSections(r.Context(), sections); err != nil {
		a.fail(w, r, evidence.PWASaveFailed, "save the Write-up settings", err)
		return
	}
	http.Redirect(w, r, "/settings?tab=stories&done=writeups", http.StatusSeeOther)
}
