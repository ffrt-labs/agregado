package karakeep

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// Bodies follow Karakeep's OpenAPI spec (packages/open-api), trimmed to a few
// fields the client ignores.
const (
	firstPage = `{"bookmarks":[
		{"id":"bk_2","createdAt":"2026-12-28T19:30:00.000Z","modifiedAt":null,"title":null,"archived":false,"favourited":false,
		 "note":"todoist:123\nFor the garden","tags":[],"assets":[],
		 "content":{"type":"link","url":"https://example.com/two","title":"Crawled title","description":"About two","htmlContent":null}},
		{"id":"bk_1","createdAt":"2026-12-27T08:00:00.000Z","modifiedAt":null,"title":"My title","archived":false,"favourited":false,
		 "note":null,"tags":[],"assets":[],
		 "content":{"type":"text","text":"A thought","sourceUrl":"https://example.com/source"}}
	],"nextCursor":"cursor/2=="}`
	lastPage = `{"bookmarks":[],"nextCursor":null}`
)

// serve answers the way Karakeep does and fails the test on an unexpected
// request, so a changed path or parameter is not mistaken for an outage.
func serve(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return New(server.URL, "test-key", 0)
}

func TestUnarchivedListsThePilePageByPage(t *testing.T) {
	client := serve(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/bookmarks" ||
			q.Get("archived") != "false" || q.Get("sortOrder") != "desc" || q.Get("includeContent") != "false" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
		}
		switch q.Get("cursor") {
		case "":
			w.Write([]byte(firstPage))
		case "cursor/2==":
			w.Write([]byte(lastPage))
		default:
			t.Errorf("cursor = %q", q.Get("cursor"))
		}
	})

	page, err := client.Unarchived(context.Background(), "")
	if err != nil {
		t.Fatalf("Unarchived: %v", err)
	}
	want := []Bookmark{
		{ID: "bk_2", URL: "https://example.com/two", Title: "Crawled title", Description: "About two",
			Note: "todoist:123\nFor the garden", CreatedAt: time.Date(2026, 12, 28, 19, 30, 0, 0, time.UTC)},
		{ID: "bk_1", URL: "https://example.com/source", Title: "My title",
			CreatedAt: time.Date(2026, 12, 27, 8, 0, 0, 0, time.UTC)},
	}
	if len(page.Bookmarks) != len(want) {
		t.Fatalf("got %d Bookmarks, want %d", len(page.Bookmarks), len(want))
	}
	for i := range want {
		if page.Bookmarks[i] != want[i] {
			t.Errorf("Bookmark %d = %+v\nwant %+v", i, page.Bookmarks[i], want[i])
		}
	}

	last, err := client.Unarchived(context.Background(), page.NextCursor)
	if err != nil {
		t.Fatalf("Unarchived, second page: %v", err)
	}
	if len(last.Bookmarks) != 0 || last.NextCursor != "" {
		t.Errorf("last page = %+v, want it empty with no cursor", last)
	}
}

func TestBookmarkFetchesTheReadableCopy(t *testing.T) {
	client := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/bookmarks/bk_2" || r.URL.Query().Get("includeContent") != "true" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
		}
		w.Write([]byte(`{"id":"bk_2","createdAt":"2026-12-28T19:30:00.000Z","title":"Two","note":null,
			"content":{"type":"link","url":"https://example.com/two","htmlContent":"<p>Hello</p>"}}`))
	})

	got, err := client.Bookmark(context.Background(), "bk_2")
	if err != nil {
		t.Fatalf("Bookmark: %v", err)
	}
	if got.ID != "bk_2" || got.Title != "Two" || got.UntrustedHTML != "<p>Hello</p>" {
		t.Errorf("Bookmark = %+v", got)
	}
}

func TestArchiveSetsThatFlagOnly(t *testing.T) {
	var body string
	client := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPatch || r.URL.Path != "/api/v1/bookmarks/bk_2" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
		}
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
		w.Write([]byte(`{"id":"bk_2","archived":true}`))
	})

	if err := client.Archive(context.Background(), "bk_2"); err != nil {
		t.Fatalf("Archive: %v", err)
	}
	if body != `{"archived":true}` {
		t.Errorf("Karakeep received %s", body)
	}
}

// A redirect (http to https, say) turns the PATCH into a GET, which answers
// 200 and changes nothing.
func TestArchiveFailsWhenKarakeepDidNotArchive(t *testing.T) {
	client := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPatch {
			http.Redirect(w, r, r.URL.Path, http.StatusMovedPermanently)
			return
		}
		w.Write([]byte(`{"id":"bk_2","archived":false}`))
	})

	if err := client.Archive(context.Background(), "bk_2"); err == nil {
		t.Error("Archive reported success although nothing was archived")
	}
}

// everyCall is the reading calls, for what holds for all of them.
var everyCall = map[string]func(*Client) error{
	"Unarchived": func(c *Client) error { _, err := c.Unarchived(context.Background(), ""); return err },
	"Bookmark":   func(c *Client) error { _, err := c.Bookmark(context.Background(), "bk_1"); return err },
	"Archive":    func(c *Client) error { return c.Archive(context.Background(), "bk_1") },
}

func TestKarakeepBeingDownIsUnavailable(t *testing.T) {
	stopped := httptest.NewServer(http.NotFoundHandler())
	stopped.Close()
	release := make(chan struct{})
	hanging := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	defer hanging.Close()
	defer close(release)

	clients := map[string]*Client{
		"refuses the connection":  New(stopped.URL, "k", 0),
		"has a malformed address": New("http://kara keep:3000", "k", 0),
		"never answers":           New(hanging.URL, "k", 20*time.Millisecond),
		"is broken": serve(t, func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "bad gateway", http.StatusBadGateway)
		}),
		"rejects the key": serve(t, func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
		}),
		"answers with a web page": serve(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Write([]byte("<!doctype html><title>Sign in</title>"))
		}),
	}
	for state, client := range clients {
		for name, call := range everyCall {
			if err := call(client); !errors.Is(err, ErrUnavailable) {
				t.Errorf("Karakeep %s: %s = %v, want ErrUnavailable", state, name, err)
			}
		}
	}
}

func TestWithoutSettingsNothingIsConfigured(t *testing.T) {
	for _, client := range []*Client{New("", "", 0), New("", "k", 0), New("https://karakeep.example.com", "", 0)} {
		for name, call := range everyCall {
			err := call(client)
			if !errors.Is(err, ErrNotConfigured) || errors.Is(err, ErrUnavailable) {
				t.Errorf("%s = %v, want ErrNotConfigured alone", name, err)
			}
		}
	}
}

func TestADeletedBookmarkIsNotFoundRatherThanAnOutage(t *testing.T) {
	client := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		w.Write([]byte(`{"code":"NOT_FOUND","message":"Bookmark not found"}`))
	})

	for _, name := range []string{"Bookmark", "Archive"} {
		if err := everyCall[name](client); !errors.Is(err, ErrNotFound) || errors.Is(err, ErrUnavailable) {
			t.Errorf("%s = %v, want ErrNotFound alone", name, err)
		}
	}
	// A list cannot be missing: the address is wrong.
	if err := everyCall["Unarchived"](client); !errors.Is(err, ErrUnavailable) {
		t.Errorf("Unarchived = %v, want ErrUnavailable", err)
	}
}
