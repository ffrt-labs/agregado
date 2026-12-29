package pwa

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/felipeafreitas/agregado/internal/digestartifact"
	"github.com/felipeafreitas/agregado/internal/evidence/evidencetest"
	"github.com/felipeafreitas/agregado/internal/preferenceexport"
	"github.com/felipeafreitas/agregado/internal/weberrors"
)

// broken fails every read and write it is asked for.
type broken struct{ err error }

func (b broken) Latest(context.Context) (digestartifact.Artifact, bool, error) {
	return digestartifact.Artifact{}, false, b.err
}
func (b broken) Find(context.Context, time.Time) (digestartifact.Artifact, bool, error) {
	return digestartifact.Artifact{}, false, b.err
}
func (b broken) List(context.Context) ([]EditionEntry, error) { return nil, b.err }
func (b broken) SetCurrent(context.Context, string, string) (time.Time, error) {
	return time.Time{}, b.err
}

func serveBroken(err error, r *http.Request) *httptest.ResponseRecorder {
	router := chi.NewRouter()
	New(Deps{Editions: broken{err}, Votes: broken{err}}).Register(router)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, r)
	return w
}

// fail and render answer for every handler; the record names the handler.
func TestAPageThatFailsIsARecordOfItsHandler(t *testing.T) {
	vote := post("/articles/"+articleID+"/vote", url.Values{"vote": {"up"}})
	for _, c := range []struct {
		request              *http.Request
		code, file, function string
	}{
		{get("/"), "pwa.load_failed", "internal/pwa/pages.go", "App.edition"},
		{get("/editions"), "pwa.load_failed", "internal/pwa/pages.go", "App.editions"},
		{get("/e/2026-12-09"), "pwa.load_failed", "internal/pwa/pages.go", "App.pastEdition"},
		{vote, "pwa.save_failed", "internal/pwa/article.go", "App.vote"},
	} {
		t.Run(c.function, func(t *testing.T) {
			log := evidencetest.Capture(t)
			w := serveBroken(&pgconn.PgError{Code: "42P01", Message: "relation is gone"}, c.request)
			if w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "relation") {
				t.Errorf("answer = %d %q", w.Code, w.Body)
			}
			if r := log.OneError(); r.Code != c.code || r.Cause != "own" || r.File != c.file || r.Func != c.function {
				t.Errorf("record = %+v", r)
			}
		})
	}
}

func TestAReaderWhoLeavesIsNoError(t *testing.T) {
	log := evidencetest.Capture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	serveBroken(context.Canceled, get("/").WithContext(ctx))
	if len(log.Records()) != 0 {
		t.Errorf("log:\n%s", log)
	}
}

func TestAVoteOnAnArticleThatIsGoneIsNotFound(t *testing.T) {
	log := evidencetest.Capture(t)
	w := serveBroken(preferenceexport.ErrNotFound, post("/articles/"+articleID+"/vote", url.Values{"vote": {"up"}}))
	if w.Code != http.StatusNotFound || len(log.Records()) != 0 {
		t.Errorf("answer = %d, log:\n%s", w.Code, log)
	}
}

func TestATemplateThatFailsIsOurFaultAtItsHandler(t *testing.T) {
	log := evidencetest.Capture(t)
	w := httptest.NewRecorder()
	showBrokenTemplate(New(Deps{}), w)
	if w.Code != http.StatusInternalServerError {
		t.Errorf("answer = %d", w.Code)
	}
	if r := log.OneError(); r.Code != "page.render_failed" || r.Cause != "own" || r.Func != "showBrokenTemplate" {
		t.Errorf("record = %+v", r)
	}
}

func showBrokenTemplate(a *App, w http.ResponseWriter) {
	a.render(w, http.StatusOK, "no-such.html", nil)
}

func TestAScriptsErrorIsARecordOfItsSourceFile(t *testing.T) {
	for _, c := range []struct{ path, function, file string }{
		{"/static/app.js", "mark", "internal/pwa/static/app.js"},
		{"/static/outbox.js", "flush", "internal/pwa/static/outbox.js"},
		{"/sw.js", "cacheable", "internal/pwa/static/sw.js"},
	} {
		log := evidencetest.Capture(t)
		r := httptest.NewRequest(http.MethodPost, "/evidence", strings.NewReader(`{"type":"TypeError","file":"`+c.path+`","func":"`+c.function+`"}`))
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		if w := newFixture().serve(r); w.Code != http.StatusNoContent {
			t.Errorf("status = %d", w.Code)
		}
		if got := log.OneError(); got.Code != "web.type_error" || got.File != c.file || got.Func != c.function {
			t.Errorf("record = %+v", got)
		}
		evidencetest.ReadFile(t, c.file) // it exists
	}
}

// Before anything that can fail or that the page waits for.
func TestEveryPageReportsBeforeItsOwnScriptRuns(t *testing.T) {
	body := newFixture().serve(get("/editions")).Body.String()
	before, _, found := strings.Cut(body, string(weberrors.Tag()))
	if !found || strings.Contains(before, "<script") || strings.Contains(before, "stylesheet") {
		t.Errorf("page:\n%s", body)
	}
	if worker := newFixture().serve(get("/sw.js")).Body.String(); !strings.HasPrefix(worker, string(weberrors.Worker(nil))) {
		t.Error("the worker does not start with the reporter")
	}
}
