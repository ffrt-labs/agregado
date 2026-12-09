package sources

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/felipeafreitas/agregado/internal/miniflux"
)

// A Source's id is its Miniflux feed id as a string, as n8n sends source_id.
func TestMinifluxFeedsAreSourcesKeyedByFeedID(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/feeds" || r.Header.Get("X-Auth-Token") != "key" {
			http.Error(w, `{"error_message":"no"}`, http.StatusUnauthorized)
			return
		}
		w.Write([]byte(`[{"id":42,"title":"Deutsche Welle","feed_url":"https://dw.example/rss"}]`))
	}))
	defer srv.Close()

	got, err := MinifluxFeeds{Client: miniflux.New(srv.URL, "key", 0)}.Feeds(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []Feed{{ID: "42", Title: "Deutsche Welle", FeedURL: "https://dw.example/rss"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Feeds = %+v", got)
	}
}
