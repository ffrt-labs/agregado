package goals

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/felipeafreitas/agregado/internal/evidence/evidencetest"
)

type fakeReader struct {
	list List
	err  error
}

func (f fakeReader) Goals(context.Context) (List, error) { return f.list, f.err }

func ask(h *Handler, secret string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, "/api/private/goals", nil)
	r.Header.Set("X-Enrichment-Secret", secret)
	w := httptest.NewRecorder()
	h.Get(w, r)
	return w
}

func TestTheAPIListsGoalsAsPlainData(t *testing.T) {
	at := time.Date(2026, 5, 4, 18, 30, 0, 0, time.UTC)
	list := list()
	list[0].ActivatedAt = &at
	w := ask(NewHandler("secret", fakeReader{list: list}), "secret")
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("answer = %d, %q", w.Code, w.Header().Get("Content-Type"))
	}
	var got struct {
		Version string           `json:"version"`
		Goals   []map[string]any `json:"goals"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Version == "" || got.Version != list.Version() || len(got.Goals) != 3 {
		t.Fatalf("answer = %s", w.Body)
	}
	if g := got.Goals[0]; g["id"] != 1.0 || g["title"] != "Learn sailing" || g["why"] != "A trip in spring" ||
		g["active"] != true || g["activated_at"] != "2026-05-04T18:30:00Z" {
		t.Errorf("active Goal = %v", g)
	}
	if g := got.Goals[2]; g["active"] != false || g["activated_at"] != nil {
		t.Errorf("Parked Goal = %v", g)
	}
}

func TestWithoutGoalsTheAPIListsNone(t *testing.T) {
	if w := ask(NewHandler("secret", fakeReader{}), "secret"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"goals":[]`) {
		t.Errorf("answer = %d %s", w.Code, w.Body)
	}
}

func TestTheAPINeedsTheSecret(t *testing.T) {
	for _, c := range [][2]string{{"secret", ""}, {"secret", "wrong"}, {"", ""}} {
		if w := ask(NewHandler(c[0], fakeReader{list: list()}), c[1]); w.Code != http.StatusUnauthorized || strings.Contains(w.Body.String(), "sailing") {
			t.Errorf("secret %q, sent %q: %d %s", c[0], c[1], w.Code, w.Body)
		}
	}
}

func TestAFailedReadIsOneErrorRecord(t *testing.T) {
	log := evidencetest.Capture(t)
	w := ask(NewHandler("secret", fakeReader{err: &pgconn.PgError{Code: "42P01", Message: "relation missing"}}), "secret")
	if w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "relation") {
		t.Errorf("answer = %d %q", w.Code, w.Body)
	}
	if r := log.OneError(); r.Code != "goals.load_failed" || r.Func != "Handler.Get" {
		t.Errorf("record = %+v", r)
	}
}
