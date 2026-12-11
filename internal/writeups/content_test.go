package writeups

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/felipeafreitas/agregado/internal/ingestion/fetch"
	"github.com/felipeafreitas/agregado/internal/sources"
	"github.com/felipeafreitas/agregado/internal/stories"
)

type fakeFetcher map[string]string

func (f fakeFetcher) Fetch(_ context.Context, url string) (fetch.Result, error) {
	if md, ok := f[url]; ok {
		return fetch.Result{Markdown: md}, nil
	}
	return fetch.Result{}, fetch.ErrBlocked
}

type fakeEntries map[int64]string

func (f fakeEntries) EntryContent(_ context.Context, id int64) (string, error) {
	if html, ok := f[id]; ok {
		return html, nil
	}
	return "", errors.New("entry not found")
}

const summary = `{"kind":"news","claims":["The Bundestag passed the law.","The vote was close."],"entities":[]}`

func TestReaderFetchesAnOrdinaryArticleAndKeepsItsImages(t *testing.T) {
	r := Reader{Fetcher: fakeFetcher{"https://dw.com/1": "The law passed.\n\n![The Bundestag](https://dw.com/img.jpg)\n\n![](data:image/png;base64,xx)"}}
	got := r.Read(context.Background(), stories.Member{CanonicalURL: "https://dw.com/1", EntryID: 7, Summary: summary})
	if got.From != FromFetch || got.Text == "" {
		t.Fatalf("content = %+v, want the fetched page", got)
	}
	want := []Picture{{URL: "https://dw.com/img.jpg", Alt: "The Bundestag"}}
	if !reflect.DeepEqual(got.Images, want) {
		t.Fatalf("images = %+v, want %+v", got.Images, want)
	}
}

func TestReaderFallsBackToMinifluxThenToTheSummary(t *testing.T) {
	r := Reader{Fetcher: fakeFetcher{}, Entries: fakeEntries{7: `<p>From the feed.</p><img src="https://x/y.png" alt="Y">`}}
	got := r.Read(context.Background(), stories.Member{CanonicalURL: "https://paywall/1", EntryID: 7, Summary: summary})
	if got.From != FromMiniflux || got.Text == "" || len(got.Images) != 1 {
		t.Fatalf("content = %+v, want Miniflux's entry with its image", got)
	}
	got = r.Read(context.Background(), stories.Member{CanonicalURL: "https://paywall/1", EntryID: 8, Summary: summary})
	if got.From != FromSummary || got.Text != "The Bundestag passed the law.\nThe vote was close." {
		t.Fatalf("content = %+v, want the Summary's claims", got)
	}
}

func TestReaderNeverFetchesABridgePermalink(t *testing.T) {
	permalink := "https://bridge.example/p/abc"
	r := Reader{BridgeOrigin: "https://bridge.example/", Fetcher: fakeFetcher{permalink: "fetched"}, Entries: fakeEntries{9: "<p>The newsletter.</p>"}}
	got := r.Read(context.Background(), stories.Member{CanonicalURL: permalink, EntryID: 9})
	if got.From != FromMiniflux {
		t.Fatalf("from = %q, want Miniflux: Agregado never fetches the permalink", got.From)
	}
}

func TestReaderUsesARoundupItemsSummary(t *testing.T) {
	r := Reader{Fetcher: fakeFetcher{"https://tldr/issue#2": "the whole issue"}}
	got := r.Read(context.Background(), stories.Member{SourceType: sources.Roundup, CanonicalURL: "https://tldr/issue#2", Summary: summary})
	if got.From != FromSummary {
		t.Fatalf("from = %q, want the item's Summary, not its whole issue", got.From)
	}
}
