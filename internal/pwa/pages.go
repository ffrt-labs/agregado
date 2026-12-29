package pwa

import (
	"bytes"
	"context"
	"embed"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/go-chi/chi/v5"

	"github.com/felipeafreitas/agregado/internal/digestartifact"
	"github.com/felipeafreitas/agregado/internal/evidence"
	"github.com/felipeafreitas/agregado/internal/weberrors"
)

//go:embed templates/*.html
var templateFS embed.FS

// templateFuncs are the email's formatting helpers, so an item reads the same
// in the PWA as in the Digest it came from.
var templateFuncs = template.FuncMap{
	"reporter": weberrors.Tag,
	"dots":     digestartifact.ScoreDots,
	"pad2":     func(n int) string { return fmt.Sprintf("%02d", n) },
	// voteOn is the data of the "votes" template: where it posts, and the
	// current Vote.
	"voteOn": func(action, vote string) voteForm { return voteForm{Action: action, Vote: vote} },
}

type voteForm struct{ Action, Vote string }

var templates = template.Must(template.New("").Funcs(templateFuncs).ParseFS(templateFS, "templates/*.html"))

// itemView is an Edition item or an Article page's header.
type itemView struct {
	ID, Title, Host string
	// Position is the item's number in its Edition, as the email shows it;
	// 0 on an Article page.
	Position int
	// Kind is an Article's Summary kind, capitalised ("Analysis"); "" for a
	// Story or when absent.
	Kind        string
	Tags        []string
	Score       int
	Exploration bool
	Claims      []string
	// IsStory items link to their Story page and show their Coverage.
	IsStory  bool
	Coverage int
	// Href is a Story's page in this Edition, showing the Write-up the
	// email quoted (#256).
	Href string
	// MatchesInterests marks a Headline that also qualified for For you.
	MatchesInterests bool
	// UpdateHref is, for a continuation, the earlier Story's page (#257).
	UpdateHref string
	// SeenOn and SeenHref mark a Story an earlier Digest already showed: the
	// latest one's date and the Story's page in that Edition.
	SeenOn   *time.Time
	SeenHref string
	// Read marks an item opened on any Edition's page (#258).
	Read bool
	// Anchor is the item's element id in the All tab, where search links
	// to it (#258); "" in a tag tab, so each anchor is on the page once.
	Anchor string
}

type editionView struct {
	Found bool
	// Current is today's page, which links to Coming Up; a past Edition's
	// does not.
	Current                       bool
	Date                          time.Time
	SelectedCount, CandidateCount int
	// Headlines and ForYou are the Digest's sections (#255); an Edition
	// saved before Headlines has only For you.
	Headlines, ForYou []itemView
	// Tabs are the Edition's items by tag (#251), commonest tag first.
	Tabs []tagTab
}

// tagTab is one tag's tab: a section of the Edition page that its
// #tag-{Slug} fragment shows, so switching tabs needs no request and works
// offline from the cached page.
type tagTab struct {
	Name, Slug string
	Items      []itemView
}

// tagTabs groups items by tag, in Edition order within a tab, the tags
// carried by most items first (ties by name).
func tagTabs(items []itemView) []tagTab {
	index := map[string]int{}
	var tabs []tagTab
	for _, item := range items {
		seen := map[string]bool{}
		for _, tag := range item.Tags {
			slug := tagSlug(tag)
			if slug == "" || seen[slug] {
				continue
			}
			seen[slug] = true
			i, ok := index[slug]
			if !ok {
				i = len(tabs)
				index[slug] = i
				tabs = append(tabs, tagTab{Name: tag, Slug: slug})
			}
			inTab := item
			inTab.Anchor = ""
			tabs[i].Items = append(tabs[i].Items, inTab)
		}
	}
	sort.SliceStable(tabs, func(i, j int) bool {
		if len(tabs[i].Items) != len(tabs[j].Items) {
			return len(tabs[i].Items) > len(tabs[j].Items)
		}
		return tabs[i].Slug < tabs[j].Slug
	})
	return tabs
}

// tagSlug is a tag as a fragment: lower-case letters and digits, runs of
// anything else one hyphen.
func tagSlug(tag string) string {
	var b strings.Builder
	hyphen := false
	for _, r := range strings.ToLower(tag) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if hyphen && b.Len() > 0 {
				b.WriteByte('-')
			}
			hyphen = false
			b.WriteRune(r)
		} else {
			hyphen = true
		}
	}
	return b.String()
}

// edition shows the newest Digest as stored: no recompute, no model call.
// Viewing it records nothing; Opens are on Article pages.
func (a *App) edition(w http.ResponseWriter, r *http.Request) {
	artifact, found, err := a.Editions.Latest(r.Context())
	if err != nil {
		a.fail(w, r, evidence.PWALoadFailed, "load Edition", err)
		return
	}
	a.showEdition(w, r, artifact, found, true)
}

// pastEdition is the Edition of one date, rendered from its stored
// selection like today's (#258). Editions saved before Stories have only
// Articles, and show them.
func (a *App) pastEdition(w http.ResponseWriter, r *http.Request) {
	day, err := time.Parse("2006-01-02", chi.URLParam(r, "date"))
	if err != nil {
		a.notFound(w)
		return
	}
	artifact, found, err := a.Editions.Find(r.Context(), day)
	if err != nil {
		a.fail(w, r, evidence.PWALoadFailed, "load the Edition", err)
		return
	}
	if !found {
		a.notFound(w)
		return
	}
	a.showEdition(w, r, artifact, true, false)
}

type editionsView struct {
	Months []editionMonth
}

// editionMonth is one month of past Editions, newest first.
type editionMonth struct {
	Label    string
	Editions []EditionEntry
}

// byMonth groups Editions, already newest first, by calendar month.
func byMonth(list []EditionEntry) []editionMonth {
	var months []editionMonth
	for _, e := range list {
		label := e.Date.Format("January 2006")
		if len(months) == 0 || months[len(months)-1].Label != label {
			months = append(months, editionMonth{Label: label})
		}
		months[len(months)-1].Editions = append(months[len(months)-1].Editions, e)
	}
	return months
}

func capitalise(s string) string {
	for i, r := range s {
		return string(unicode.ToUpper(r)) + s[i+len(string(r)):]
	}
	return s
}

// editions lists every persisted Edition, newest first.
func (a *App) editions(w http.ResponseWriter, r *http.Request) {
	list, err := a.Editions.List(r.Context())
	if err != nil {
		a.fail(w, r, evidence.PWALoadFailed, "list the Editions", err)
		return
	}
	a.render(w, http.StatusOK, "editions.html", editionsView{Months: byMonth(list)})
}

func (a *App) showEdition(w http.ResponseWriter, r *http.Request, artifact digestartifact.Artifact, found, current bool) {
	view := editionView{Found: found, Current: current}
	if found {
		view.Date, view.SelectedCount, view.CandidateCount = artifact.Date, artifact.SelectedCount, artifact.CandidateCount
		ids := make([]string, 0, len(artifact.Items))
		for _, item := range artifact.Items {
			ids = append(ids, item.ID)
		}
		read := a.read(r.Context(), ids)
		for index, item := range artifact.Items {
			v := itemView{
				Position: index + 1, Kind: capitalise(digestartifact.SummaryKind(item.Summary)),
				ID: item.ID, Title: item.Title, Host: digestartifact.Host(item.CanonicalURL, item.Author),
				Tags: item.Topics, Score: item.Score, Exploration: item.Exploration,
				Claims:  digestartifact.Claims(item.Summary),
				IsStory: item.IsStory(), Coverage: item.Coverage, MatchesInterests: item.MatchesInterests,
				Read: read[item.ID], Anchor: digestartifact.ItemAnchor(item.ID),
			}
			if item.IsStory() {
				v.Href = digestartifact.EditionStoryPath(artifact.Date, item.ID)
			}
			if item.UpdateURL != "" {
				v.UpdateHref = pagePath(item.UpdateURL)
			}
			if item.SeenOn != nil {
				v.SeenOn, v.SeenHref = item.SeenOn, pagePath(item.SeenURL)
			}
			if item.Lede != "" {
				// As in the email: a Story's line is its Write-up's lede.
				v.Claims = []string{item.Lede}
			}
			if item.InHeadlines() {
				view.Headlines = append(view.Headlines, v)
			} else {
				view.ForYou = append(view.ForYou, v)
			}
		}
		view.Tabs = tagTabs(append(append([]itemView(nil), view.Headlines...), view.ForYou...))
	}
	a.render(w, http.StatusOK, "edition.html", view)
}

// read is which of ids have been opened. Read state is a hint: when it
// cannot be read, every item shows unread.
func (a *App) read(ctx context.Context, ids []string) map[string]bool {
	if a.ReadState == nil || len(ids) == 0 {
		return nil
	}
	read, err := a.ReadState.Read(ctx, ids)
	if err != nil {
		slog.Warn("pwa: load read state failed", "component", "pwa", "err", err)
		return nil
	}
	return read
}

func (a *App) render(w http.ResponseWriter, status int, name string, data any) {
	evidence.Helper()
	var buf bytes.Buffer
	if err := templates.ExecuteTemplate(&buf, name, data); err != nil {
		evidence.Error(context.Background(), evidence.Failure{Code: evidence.PageRenderFailed, Cause: evidence.Own, Msg: "pwa: render failed", Err: err},
			"component", "pwa", "template", name)
		http.Error(w, "render failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	w.Write(buf.Bytes())
}

func logWarn(what, id string, err error) {
	slog.Warn("pwa: "+what+" failed", "component", "pwa", "article_id", id, "err", err)
}

// fail records that the calling handler could not do what and answers with
// the error page.
func (a *App) fail(w http.ResponseWriter, r *http.Request, code evidence.Code, what string, err error) {
	evidence.Helper()
	evidence.Error(r.Context(), evidence.Failure{Code: code, Msg: "pwa: " + what + " failed", Err: err}, "component", "pwa")
	a.render(w, http.StatusInternalServerError, "error.html", "Could not "+what+".")
}
