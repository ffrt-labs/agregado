package bridgeadmin

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/felipeafreitas/agregado/internal/evidence"
	"github.com/felipeafreitas/agregado/internal/evidence/evidencetest"
	"github.com/felipeafreitas/agregado/internal/miniflux"
	"github.com/felipeafreitas/agregado/internal/weberrors"
)

// refused stands for a service's answer to a bad key, text and all.
var refused = evidence.FromStatus(errors.New("SQLITE_AUTH <private>"), http.StatusUnauthorized)

func TestAFailedActionIsOneRecordAndShowsNoErrorText(t *testing.T) {
	name := url.Values{"display_name": {"New"}, "alias": {"new"}, "category_id": {"7"}}
	for step, c := range map[string]struct {
		breakIt                    func(*fakeStore, *fakeMiniflux)
		path                       string
		form                       url.Values
		code, cause, file, handler string
	}{
		"add": {func(_ *fakeStore, mf *fakeMiniflux) { mf.createErr = refused }, "/sources", name,
			"newsletters.change_failed", "dependency", "app.go", "App.addSource"},
		"delete": {func(_ *fakeStore, mf *fakeMiniflux) { mf.feedsErr = refused }, "/sources/syntax/delete", nil,
			"newsletters.change_failed", "dependency", "delete.go", "App.deleteSource"},
		"rename": {func(_ *fakeStore, mf *fakeMiniflux) { mf.feedsErr = errors.New("<private>") }, "/sources/syntax/rename", name,
			"newsletters.change_failed", "unknown", "rename_reconnect.go", "App.renameSource"},
		"reconnect": {func(_ *fakeStore, mf *fakeMiniflux) { mf.feedsErr = refused }, "/sources/syntax/reconnect", nil,
			"newsletters.change_failed", "dependency", "rename_reconnect.go", "App.reconnectSource"},
		"pause": {func(s *fakeStore, _ *fakeMiniflux) { s.issues.failing["pause"] = refused }, "/sources/syntax/pause", nil,
			"newsletters.change_failed", "dependency", "delete.go", "App.setStatus"},
	} {
		t.Run(step, func(t *testing.T) {
			log := evidencetest.Capture(t)
			store, mf, objects := deleteFixture()
			c.breakIt(store, mf)
			rec := post(t, newDeleteApp(store, mf, objects), c.path, c.form)
			if rec.Code != http.StatusBadGateway {
				t.Fatalf("status = %d", rec.Code)
			}
			mustContain(t, rec.Body.String(), seeLog)
			if strings.Contains(rec.Body.String(), "private") {
				t.Errorf("the page shows the raw error\n%s", rec.Body)
			}
			r := log.OneError()
			if r.Code != c.code || r.Cause != c.cause || r.File != "internal/bridgeadmin/"+c.file || r.Func != c.handler {
				t.Errorf("record = %+v", r)
			}
			if !strings.Contains(r.Err, "<private>") {
				t.Errorf("err = %q, want the service's own words", r.Err)
			}
		})
	}
}

func TestAMissingR2IsASettingAndSaysSo(t *testing.T) {
	log := evidencetest.Capture(t)
	store, mf, _ := deleteFixture()
	rec := post(t, New(store, mf, nil, nil, Config{}).Routes(), "/sources/syntax/delete", nil)
	mustContain(t, rec.Body.String(), "could not remove the stored issues: R2 is not configured")
	if r := log.OneError(); r.Cause != "dependency" {
		t.Errorf("record = %+v", r)
	}
}

func TestATypingMistakeIsNoError(t *testing.T) {
	log := evidencetest.Capture(t)
	rec := post(t, newTestApp(&fakeStore{}, &fakeMiniflux{}), "/sources", url.Values{"display_name": {""}})
	if rec.Code != http.StatusUnprocessableEntity || len(log.Records()) != 0 {
		t.Errorf("status = %d, log:\n%s", rec.Code, log)
	}
}

type crashingMiniflux struct{ *fakeMiniflux }

func (crashingMiniflux) Feeds(context.Context) ([]miniflux.Feed, error) { panic("broken") }

func TestAPanicIsOneRecordAndA500(t *testing.T) {
	log := evidencetest.Capture(t)
	rec := httptest.NewRecorder()
	New(&fakeStore{}, crashingMiniflux{&fakeMiniflux{}}, nil, nil, Config{}).Routes().
		ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d", rec.Code)
	}
	if r := log.OneError(); r.Code != "app.panic" || r.App != "agregado" {
		t.Errorf("record = %+v", r)
	}
}

func TestAScriptsErrorIsARecordOfItsSourceFile(t *testing.T) {
	log := evidencetest.Capture(t)
	app := newTestApp(&fakeStore{}, &fakeMiniflux{})
	r := httptest.NewRequest(http.MethodPost, "/evidence", strings.NewReader(`{"type":"TypeError","file":"/static/add.js","func":"suggest"}`))
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, r)
	if rec.Code != http.StatusNoContent {
		t.Errorf("status = %d", rec.Code)
	}
	if got := log.OneError(); got.Code != "web.type_error" || got.File != "internal/bridgeadmin/static/add.js" || got.Func != "suggest" {
		t.Errorf("record = %+v", got)
	}
}

func TestPagesLoadTheReporterAndTheirScripts(t *testing.T) {
	app := newTestApp(&fakeStore{}, &fakeMiniflux{})
	for page, script := range map[string]string{"/": "/static/list.js", "/sources/new": "/static/add.js"} {
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, page, nil))
		mustContain(t, rec.Body.String(), string(weberrors.Tag()), `<script src="`+script+`"></script>`)
		rec = httptest.NewRecorder()
		app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, script, nil))
		if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/javascript") {
			t.Errorf("%s = %d %q", script, rec.Code, rec.Header().Get("Content-Type"))
		}
	}
}
