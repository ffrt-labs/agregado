package preferenceexport

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/felipeafreitas/agregado/internal/evidence/evidencetest"
)

type brokenSignals struct{}

func (brokenSignals) Signals(context.Context) ([]Signal, error) { return nil, errors.New("x") }

func TestAFailedExportAndAFailedOpenAreRecords(t *testing.T) {
	log := evidencetest.Capture(t)
	r := httptest.NewRequest(http.MethodGet, "/api/private/preferences/signals", nil)
	r.Header.Set("X-Enrichment-Secret", "secret")
	w := httptest.NewRecorder()
	NewHandler("secret", brokenSignals{}).Handle(w, r)
	opened := openThrough(NewOpenHandler(&fakeOpenStore{err: errors.New("x")}, nil).Handle, "/r/article-1")
	if w.Code != http.StatusInternalServerError || opened.Code != http.StatusInternalServerError {
		t.Errorf("answers = %d, %d", w.Code, opened.Code)
	}
	got := log.Errors()
	if len(got) != 2 || got[0].Code != "feedback.export_failed" || got[1].Code != "article.open_failed" || got[1].Func != "OpenHandler.open" {
		t.Errorf("records = %+v", got)
	}
}
