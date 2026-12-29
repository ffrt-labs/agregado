package karakeepfake_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/felipeafreitas/agregado/internal/karakeep"
	"github.com/felipeafreitas/agregado/internal/karakeep/karakeepfake"
)

// The fake is only of use if the real client can't tell it from Karakeep.
func TestTheRealClientReadsAndArchives(t *testing.T) {
	ctx := context.Background()
	saved := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	fake := karakeepfake.New()
	for i := range 130 {
		fake.Add(karakeepfake.Bookmark{ID: fmt.Sprint("bk_", i), URL: "https://example.com/", Note: "why", HTML: "<p>copy</p>", CreatedAt: saved.Add(time.Duration(i) * time.Hour)})
	}
	server := httptest.NewServer(fake)
	defer server.Close()
	client := karakeep.New(server.URL, "any", 0)

	first, err := client.Unarchived(ctx, "")
	if err != nil || len(first.Bookmarks) != 100 || first.Bookmarks[0].ID != "bk_129" || first.Bookmarks[0].UntrustedHTML != "" || first.NextCursor == "" {
		t.Fatalf("first page = %d Bookmarks, %+v, %v", len(first.Bookmarks), first.Bookmarks[0], err)
	}
	second, err := client.Unarchived(ctx, first.NextCursor)
	if err != nil || len(second.Bookmarks) != 30 || second.NextCursor != "" {
		t.Fatalf("second page = %d Bookmarks, cursor %q, %v", len(second.Bookmarks), second.NextCursor, err)
	}

	if b, err := client.Bookmark(ctx, "bk_7"); err != nil || b.UntrustedHTML != "<p>copy</p>" || b.Note != "why" || !b.CreatedAt.Equal(saved.Add(7*time.Hour)) {
		t.Fatalf("Bookmark = %+v, %v", b, err)
	}
	if err := client.Archive(ctx, "bk_129"); err != nil || !fake.Archived("bk_129") || fake.Archived("bk_7") {
		t.Fatalf("Archive = %v", err)
	}
	if page, err := client.Unarchived(ctx, ""); err != nil || page.Bookmarks[0].ID != "bk_128" {
		t.Fatalf("after archiving, the first is %+v, %v", page.Bookmarks[0], err)
	}
	if _, err := client.Bookmark(ctx, "gone"); !errors.Is(err, karakeep.ErrNotFound) {
		t.Errorf("no such Bookmark = %v", err)
	}
	if err := karakeep.New(server.URL, "", 0).Ping(ctx); !errors.Is(err, karakeep.ErrNotConfigured) {
		t.Errorf("without a key = %v", err)
	}
}

func TestItCanGoDownAndComeBack(t *testing.T) {
	server := httptest.NewServer(karakeepfake.New())
	defer server.Close()
	client := karakeep.New(server.URL, "any", 0)
	for _, c := range []struct {
		method string
		down   bool
	}{{http.MethodPut, true}, {http.MethodDelete, false}} {
		request, _ := http.NewRequest(c.method, server.URL+"/fake/down", nil)
		response, err := http.DefaultClient.Do(request)
		if err != nil || response.StatusCode != http.StatusNoContent {
			t.Fatalf("%s = %v, %v", c.method, response, err)
		}
		if _, err := client.Unarchived(context.Background(), ""); errors.Is(err, karakeep.ErrUnavailable) != c.down {
			t.Errorf("after %s, a call = %v", c.method, err)
		}
	}
}
