// Package pwa is Agregado's reading surface (ADR-0013): a server-rendered,
// installable web app with the current Edition, each Article's page,
// Coming Up, the Evening Set, and Settings for Source types and PREFERENCES.md (ADR-0015). Like
// the /r and /f links it is tailnet-only and has no accounts (ADR-0008).
package pwa

import (
	"context"
	"embed"
	"io/fs"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/felipeafreitas/agregado/internal/digestartifact"
	"github.com/felipeafreitas/agregado/internal/preferenceexport"
	"github.com/felipeafreitas/agregado/internal/preferences"
	"github.com/felipeafreitas/agregado/internal/sources"
	"github.com/felipeafreitas/agregado/internal/telemetry"
	"github.com/felipeafreitas/agregado/internal/weberrors"
)

// PrefetchHeader marks the service worker's pre-cache requests. An Article
// page fetched with it does not record an Open: the reader never opened it.
const PrefetchHeader = "X-Agregado-Prefetch"

//go:embed static
var staticFS embed.FS

// Editions reads persisted Digest artifacts, which never change once saved
// (#256): the newest (today's once n8n has built it, else the latest before
// it), one by date, and every date (#258).
type Editions interface {
	Latest(ctx context.Context) (digestartifact.Artifact, bool, error)
	Find(ctx context.Context, day time.Time) (digestartifact.Artifact, bool, error)
	List(ctx context.Context) ([]EditionEntry, error)
}

// EditionEntry is one past Edition in the list, newest first.
type EditionEntry struct {
	Date          time.Time
	Subject       string
	SelectedCount int
}

// Article is what an Article page shows. It holds no content (ADR-0006).
type Article struct {
	ID, Title, CanonicalURL, Author, SourceID string
	// Summary is the stored Summary; up to two of its claims are shown.
	Summary string
	Tags    []string
	Score   int
	// Vote is the current Vote, "up", "down" or "".
	Vote string
}

// Articles reads one Article Index record, or preferenceexport.ErrNotFound.
type Articles interface {
	Article(ctx context.Context, id string) (Article, error)
}

// Vote is a thumbs up or down on a Story or an Article (CONTEXT.md: Vote).
type Vote string

const (
	VoteUp   Vote = "up"
	VoteDown Vote = "down"
)

// parseVote reads a Vote from a form or a link: "up" or "down" only.
func parseVote(s string) (Vote, bool) {
	v := Vote(s)
	return v, v == VoteUp || v == VoteDown
}

// Votes keeps an Article's one current Vote and returns the first Vote's
// time, as the /f links do.
type Votes interface {
	SetCurrent(ctx context.Context, articleID, vote string) (time.Time, error)
}

// Feeds lists the Reader's feeds, every Source.
type Feeds interface {
	Feeds(ctx context.Context) ([]sources.Feed, error)
}

// Deps are the App's collaborators. Feeds may be nil when Miniflux is not
// configured: Settings then lists only Sources already typed. Scores may be
// nil.
type Deps struct {
	Editions    Editions
	Articles    Articles
	Opens       preferenceexport.OpenStore
	Votes       Votes
	Sources     sources.Store
	Feeds       Feeds
	Preferences *preferences.Service
	Scores      telemetry.ScoreSink

	Stories       Stories
	StorySettings StorySettings
	// WriteUps and Sections may be nil: Story pages then show their
	// Articles, with every section's default.
	WriteUps WriteUps
	Sections WriteUpSections
	// Threads may be nil: Story pages then show no Thread.
	Threads Threads
	// ReadState may be nil: no item then shows as read.
	ReadState ReadState
	// Search may be nil: the search page then says search is off.
	Search Searcher
	// Happenings are what Coming Up lists.
	Happenings Happenings
	// Goals are what the Goals tab in Settings edits.
	Goals Goals
	// Evening is the Evening Set; nil says it is not set up.
	Evening Evening
	// Notification is the Evening Set's, which Settings edits.
	Notification EveningNotification
	// Now is the clock; nil is time.Now.
	Now func() time.Time
}

// ReadState says which of ids, Article or Story ids, have been opened, on
// any Edition's page (#258): an Open belongs to the item, so read state
// carries across Editions.
type ReadState interface {
	Read(ctx context.Context, ids []string) (map[string]bool, error)
}

type App struct{ Deps }

func New(d Deps) *App {
	if d.Now == nil {
		d.Now = time.Now
	}
	return &App{Deps: d}
}

// Register adds the PWA's routes to r.
func (a *App) Register(r chi.Router) {
	static, _ := fs.Sub(staticFS, "static")
	r.Get("/manifest.webmanifest", serveFile(static, "manifest.webmanifest", "application/manifest+json", "public, max-age=3600"))
	// The worker's scope is its path's directory, so it must live at /.
	worker, page := readFile(static, "sw.js"), readFile(static, "app.js")
	outbox := readFile(static, "outbox.js")
	r.Get("/sw.js", serve(weberrors.Worker(worker), "text/javascript; charset=utf-8", "no-cache"))
	r.Get("/static/app.css", serveFile(static, "app.css", "text/css; charset=utf-8", "no-cache"))
	r.Get("/static/app.js", serve(page, "text/javascript; charset=utf-8", "no-cache"))
	r.Get("/static/outbox.js", serve(outbox, "text/javascript; charset=utf-8", "no-cache"))
	r.Get("/static/icon-192.png", serveFile(static, "icon-192.png", "image/png", "public, max-age=86400"))
	r.Get("/static/icon-512.png", serveFile(static, "icon-512.png", "image/png", "public, max-age=86400"))

	// What app.js and sw.js throw. It checks the origin itself.
	r.Method(http.MethodPost, weberrors.Path, weberrors.New("pwa",
		weberrors.Script{Path: "/static/app.js", File: "internal/pwa/static/app.js", Source: page},
		weberrors.Script{Path: "/static/outbox.js", File: "internal/pwa/static/outbox.js", Source: outbox},
		weberrors.Script{Path: "/sw.js", File: "internal/pwa/static/sw.js", Source: worker},
	))

	r.Group(func(r chi.Router) {
		r.Use(sameOrigin)
		r.Get("/", a.edition)
		// Past Editions (#258), as frozen as the day they were sent.
		r.Get("/editions", a.editions)
		r.Get("/e/{date}", a.pastEdition)
		r.Get("/search", a.search)
		r.Get("/coming-up", a.comingUp)
		r.Get("/evening", a.showEvening)
		r.Post("/evening/{date}/{position}/{action}", a.actOnEvening)
		// What the reader will use from a finished Bookmark (#312).
		r.Get("/evening/{date}/{position}/takeaway", a.askTakeaway)
		r.Post("/evening/{date}/{position}/takeaway", a.keepTakeaway)
		r.Get("/articles/{id}", a.article)
		r.Post("/articles/{id}/vote", a.vote)
		r.Get("/stories/{id}", a.story)
		r.Post("/stories/{id}/vote", a.voteStory)
		r.Get("/stories/{id}/vote/{vote}", a.voteStoryLink)
		// A Story's page in one Edition (#256): the Write-up that Edition's
		// email quoted.
		r.Get("/e/{date}/s/{id}", a.editionStory)
		r.Post("/e/{date}/s/{id}/vote", a.voteEditionStory)
		r.Get("/e/{date}/s/{id}/vote/{vote}", a.voteEditionStoryLink)
		r.Post("/settings/writeups", a.saveWriteUpSettings)
		r.Post("/settings/stories", a.saveStorySettings)
		r.Post("/settings/headlines", a.saveHeadlineSettings)
		r.Post("/settings/weekend", a.saveWeekendSettings)
		r.Get("/settings", a.settings)
		r.Post("/settings/sources", a.setSourceTypes)
		r.Post("/settings/goals", a.addGoal)
		r.Post("/settings/goals/{id}", a.rewordGoal)
		r.Post("/settings/goals/{id}/activate", a.activateGoal)
		r.Post("/settings/goals/{id}/park", a.parkGoal)
		r.Post("/settings/goals/{id}/remove", a.removeGoal)
		r.Post("/settings/evening", a.saveEveningNotification)
		r.Post("/settings/preferences", a.saveProfile)
		r.Post("/settings/preferences/versions/{id}/restore", a.restoreProfile)
	})
}

func readFile(fsys fs.FS, name string) []byte {
	body, err := fs.ReadFile(fsys, name)
	if err != nil {
		panic("pwa: missing embedded " + name)
	}
	return body
}

func serveFile(fsys fs.FS, name, contentType, cacheControl string) http.HandlerFunc {
	return serve(readFile(fsys, name), contentType, cacheControl)
}

func serve(body []byte, contentType, cacheControl string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Cache-Control", cacheControl)
		w.Write(body)
	}
}
