package api

import (
	"context"
	"github.com/go-chi/chi/v5"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/felipeafreitas/agregado/internal/eveningset"
	"github.com/felipeafreitas/agregado/internal/goals"
)

// The browser UI that POSTed votes to /api/articles/{id}/feedback is gone
// (#238), and the topic_weights table that endpoint nudged is dropped (#241).
// Explicit feedback lives at /f/{id}/{vote} on the Article Index instead.
func TestServerNoLongerRoutesLegacyArticleFeedback(t *testing.T) {
	s := NewServer(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)

	req := httptest.NewRequest(http.MethodPost, "/api/articles/abc/feedback", strings.NewReader(`{"vote":"up"}`))
	rec := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("POST /api/articles/{id}/feedback = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

// The PWA's routes (#252) are registered beside the API's; the API keeps its
// own routes, including the /r and /f links old Digests carry.
func TestServerRegistersTheWebRoutes(t *testing.T) {
	web := func(r chi.Router) {
		r.Get("/", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("edition")) })
	}
	s := NewServer(nil, nil, nil, nil, nil, nil, nil, nil, nil, web)
	rec := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "edition" {
		t.Fatalf("GET / = %d %q", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /health = %d", rec.Code)
	}
}

// /health names a dev-safe server, and only one (#262): the seed posts only
// where it reads "dev_safe": true, so production's /health must not carry it.
func TestHealthSaysDevSafeOnlyWhenTheServerIs(t *testing.T) {
	for _, devSafe := range []bool{false, true} {
		s := NewServer(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
		s.SetDevSafe(devSafe)
		rec := httptest.NewRecorder()
		s.httpServer.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
		want := `{"status":"ok"}`
		if devSafe {
			want = `{"dev_safe":true,"status":"ok"}`
		}
		if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != want {
			t.Errorf("dev-safe %v: GET /health = %d %s; want %s", devSafe, rec.Code, rec.Body.String(), want)
		}
	}
}

type noGoals struct{}

func (noGoals) Goals(context.Context) (goals.List, error) { return nil, nil }

func TestServerRoutesTheEveningNotification(t *testing.T) {
	s := NewServer(nil, nil, nil, nil, nil, nil, nil, eveningset.NewHandler("secret", nil, nil), nil, nil)
	for _, path := range []string{"/api/private/evening/notification", "/api/private/evening/notification/2026-12-29/sent"} {
		rec := httptest.NewRecorder()
		s.httpServer.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, nil))
		if rec.Code != http.StatusUnauthorized { // no secret sent, but routed
			t.Errorf("POST %s = %d", path, rec.Code)
		}
	}
}

func TestServerRoutesTheGoals(t *testing.T) {
	s := NewServer(nil, nil, nil, nil, nil, nil, goals.NewHandler("secret", noGoals{}), nil, nil, nil)
	req := httptest.NewRequest(http.MethodGet, "/api/private/goals", nil)
	req.Header.Set("X-Enrichment-Secret", "secret")
	rec := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/private/goals = %d %s", rec.Code, rec.Body.String())
	}
}
