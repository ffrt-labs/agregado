// Package karakeepfake answers the part of Karakeep's API that
// internal/karakeep calls, from memory, for tests and the offline stack
// (cmd/fake-karakeep, `make dev-safe`, `make e2e`). Bodies follow Karakeep's
// OpenAPI spec (packages/open-api). Never use it in production.
package karakeepfake

import (
	"cmp"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"
)

// Bookmark is one saved link. Blank Title, Note and HTML are null, as
// Karakeep has them before it has crawled the page.
type Bookmark struct {
	ID, URL, Title, Description, Note, HTML string
	CreatedAt                               time.Time
	Archived                                bool
}

// Server is an http.Handler. Besides the API it has PUT and DELETE
// /fake/down, which make every call fail and end that, for tests in another
// process.
type Server struct {
	mux *http.ServeMux

	mu        sync.Mutex
	bookmarks []Bookmark
	down      bool
	broken    []string
}

func New(bookmarks ...Bookmark) *Server {
	s := &Server{mux: http.NewServeMux(), bookmarks: bookmarks}
	s.mux.HandleFunc("GET /api/v1/users/me", s.api(func(w http.ResponseWriter, _ *http.Request) { answer(w, map[string]any{"id": "fake"}) }))
	s.mux.HandleFunc("GET /api/v1/bookmarks", s.api(s.list))
	s.mux.HandleFunc("GET /api/v1/bookmarks/{id}", s.api(s.one))
	s.mux.HandleFunc("PATCH /api/v1/bookmarks/{id}", s.api(s.patch))
	s.mux.HandleFunc("PUT /fake/down", func(w http.ResponseWriter, _ *http.Request) { s.SetDown(true); w.WriteHeader(http.StatusNoContent) })
	s.mux.HandleFunc("DELETE /fake/down", func(w http.ResponseWriter, _ *http.Request) { s.SetDown(false); w.WriteHeader(http.StatusNoContent) })
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.mux.ServeHTTP(w, r) }

// Add saves a Bookmark.
func (s *Server) Add(b Bookmark) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.bookmarks = append(s.bookmarks, b)
}

// Change edits one, as the owner or n8n can in Karakeep.
func (s *Server) Change(id string, change func(*Bookmark)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if b := s.find(id); b != nil {
		change(b)
	}
}

// Remove deletes one, as the owner can in Karakeep.
func (s *Server) Remove(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.bookmarks = slices.DeleteFunc(s.bookmarks, func(b Bookmark) bool { return b.ID == id })
}

// SetDown makes every API call fail until it is set back.
func (s *Server) SetDown(down bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.down = down
}

// SetBroken makes reading each of these Bookmarks fail, and no other.
func (s *Server) SetBroken(ids ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.broken = ids
}

// Archived says whether a Bookmark is archived.
func (s *Server) Archived(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := s.find(id)
	return b != nil && b.Archived
}

func (s *Server) find(id string) *Bookmark {
	for i := range s.bookmarks {
		if s.bookmarks[i].ID == id {
			return &s.bookmarks[i]
		}
	}
	return nil
}

func (s *Server) api(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		switch {
		case s.down:
			http.Error(w, "down", http.StatusServiceUnavailable)
		case r.Header.Get("Authorization") == "":
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
		default:
			next(w, r)
		}
	}
}

func (s *Server) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	matching := slices.DeleteFunc(slices.Clone(s.bookmarks), func(b Bookmark) bool {
		return q.Has("archived") && strconv.FormatBool(b.Archived) != q.Get("archived")
	})
	slices.SortStableFunc(matching, func(a, b Bookmark) int { return b.CreatedAt.Compare(a.CreatedAt) })
	limit, _ := strconv.Atoi(cmp.Or(q.Get("limit"), "20"))
	from, _ := strconv.Atoi(q.Get("cursor"))
	from = min(from, len(matching))
	to := min(from+limit, len(matching))
	var next any
	if to < len(matching) {
		next = strconv.Itoa(to)
	}
	page := []any{}
	for _, b := range matching[from:to] {
		page = append(page, b.json(q.Get("includeContent") == "true"))
	}
	answer(w, map[string]any{"bookmarks": page, "nextCursor": next})
}

func (s *Server) one(w http.ResponseWriter, r *http.Request) {
	b := s.find(r.PathValue("id"))
	if b == nil {
		notFound(w)
		return
	}
	if slices.Contains(s.broken, b.ID) {
		http.Error(w, "broken", http.StatusInternalServerError)
		return
	}
	answer(w, b.json(r.URL.Query().Get("includeContent") == "true"))
}

func (s *Server) patch(w http.ResponseWriter, r *http.Request) {
	b := s.find(r.PathValue("id"))
	if b == nil {
		notFound(w)
		return
	}
	var change struct{ Archived *bool }
	if err := json.NewDecoder(r.Body).Decode(&change); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if change.Archived != nil {
		b.Archived = *change.Archived
	}
	answer(w, b.json(false))
}

func (b Bookmark) json(content bool) map[string]any {
	null := func(s string) any {
		if s == "" {
			return nil
		}
		return s
	}
	html := any(nil)
	if content {
		html = null(b.HTML)
	}
	return map[string]any{
		"id": b.ID, "createdAt": b.CreatedAt.UTC().Format("2006-01-02T15:04:05.000Z"), "modifiedAt": nil,
		"title": null(b.Title), "note": null(b.Note), "archived": b.Archived, "favourited": false, "tags": []any{}, "assets": []any{},
		"content": map[string]any{"type": "link", "url": b.URL, "title": null(b.Title), "description": null(b.Description), "htmlContent": html},
	}
}

func notFound(w http.ResponseWriter) {
	w.WriteHeader(http.StatusNotFound)
	answer(w, map[string]any{"code": "NOT_FOUND", "message": "Bookmark not found"})
}

func answer(w http.ResponseWriter, body any) { _ = json.NewEncoder(w).Encode(body) }
