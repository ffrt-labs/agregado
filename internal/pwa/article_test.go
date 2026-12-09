package pwa

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/felipeafreitas/agregado/internal/preferenceexport"
	"github.com/felipeafreitas/agregado/internal/telemetry"
)

func TestTheArticlePageShowsTheArticleAndLinksOutToItsCanonicalURL(t *testing.T) {
	w := newFixture().serve(get("/articles/" + articleID))
	body := w.Body.String()
	if w.Code != http.StatusOK {
		t.Fatalf("status %d", w.Code)
	}
	for _, want := range []string{
		"<h1>Alpha &lt;rises&gt;</h1>",
		`href="https://www.alpha.example/story"`,
		"Alpha claim one.", "Alpha claim two.",
		"economy", "4/5",
		`action="/articles/` + articleID + `/vote"`,
		`name="vote" value="up"`, `name="vote" value="down"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("Article page misses %q:\n%s", want, body)
		}
	}
}

func TestOpeningTheArticlePageRecordsTheOpenAsTheRLinkDid(t *testing.T) {
	f := newFixture()
	f.serve(get("/articles/" + articleID))
	f.serve(get("/articles/" + articleID))
	if _, ok := f.opens.opened[articleID]; !ok {
		t.Fatal("no Open recorded")
	}
	if len(f.scores.events) != 2 {
		t.Fatalf("events = %+v", f.scores.events)
	}
	first, second := f.scores.events[0], f.scores.events[1]
	if first.Name != preferenceexport.OpenedScore || first.TraceKey != telemetry.ArticleIndexKey(articleID) || first.Value != 1 {
		t.Fatalf("score = %+v", first)
	}
	// The first Open's time keeps a repeated Open from adding a score.
	if !first.Timestamp.Equal(second.Timestamp) {
		t.Fatalf("a repeated Open changed the score's time: %v then %v", first.Timestamp, second.Timestamp)
	}
}

func TestThePrecachedArticlePageIsNotAnOpen(t *testing.T) {
	for _, header := range [][2]string{{PrefetchHeader, "1"}, {"Sec-Purpose", "prefetch"}} {
		f := newFixture()
		r := get("/articles/" + articleID)
		r.Header.Set(header[0], header[1])
		w := f.serve(r)
		if w.Code != http.StatusOK || len(f.opens.opened) != 0 || len(f.scores.events) != 0 {
			t.Fatalf("%s: status %d, opens %v, scores %v", header[0], w.Code, f.opens.opened, f.scores.events)
		}
	}
}

func TestAnUnknownArticleIsNotFound(t *testing.T) {
	for _, id := range []string{"7d1f0000-0000-4000-8000-000000000000", "not-a-uuid"} {
		f := newFixture()
		if w := f.serve(get("/articles/" + id)); w.Code != http.StatusNotFound {
			t.Fatalf("%s: status %d", id, w.Code)
		}
		if len(f.opens.opened) != 0 {
			t.Fatalf("%s: an Open was recorded", id)
		}
	}
}

func TestAVoteOnTheArticlePageIsRecordedAsTheFLinkDid(t *testing.T) {
	f := newFixture()
	w := f.serve(post("/articles/"+articleID+"/vote", url.Values{"vote": {"down"}}))
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/articles/"+articleID {
		t.Fatalf("status %d, Location %q", w.Code, w.Header().Get("Location"))
	}
	if f.votes[articleID] != "down" {
		t.Fatalf("votes = %v", f.votes)
	}
	if len(f.scores.events) != 1 || f.scores.events[0].Name != "user_vote" || f.scores.events[0].StringValue != "down" ||
		f.scores.events[0].TraceKey != telemetry.ArticleIndexKey(articleID) {
		t.Fatalf("scores = %+v", f.scores.events)
	}
}

func TestTheArticlePageShowsTheCurrentVote(t *testing.T) {
	f := newFixture()
	a := f.articles[articleID]
	a.Vote = "up"
	f.articles[articleID] = a
	body := f.serve(get("/articles/" + articleID)).Body.String()
	if !strings.Contains(body, `class="chosen" name="vote" value="up"`) {
		t.Fatalf("current Vote not shown:\n%s", body)
	}
}

func TestAVoteMustBeUpOrDown(t *testing.T) {
	f := newFixture()
	if w := f.serve(post("/articles/"+articleID+"/vote", url.Values{"vote": {"sideways"}})); w.Code != http.StatusBadRequest {
		t.Fatalf("status %d", w.Code)
	}
	if len(f.votes) != 0 {
		t.Fatal("a bad vote was stored")
	}
}

// The PWA has no accounts (ADR-0008); a form posted from another site must
// not change anything.
func TestACrossSitePostIsRefused(t *testing.T) {
	f := newFixture()
	r := post("/articles/"+articleID+"/vote", url.Values{"vote": {"up"}})
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	if w := f.serve(r); w.Code != http.StatusForbidden {
		t.Fatalf("status %d", w.Code)
	}
	r = post("/articles/"+articleID+"/vote", url.Values{"vote": {"up"}})
	r.Header.Del("Sec-Fetch-Site")
	r.Header.Set("Origin", "https://evil.example")
	if w := f.serve(r); w.Code != http.StatusForbidden {
		t.Fatalf("status %d for a foreign Origin", w.Code)
	}
	// "none" is a navigation the user started (address bar, bookmark), never
	// a form of this PWA: ADR-0008 accepts only same-origin.
	r = post("/articles/"+articleID+"/vote", url.Values{"vote": {"up"}})
	r.Header.Set("Sec-Fetch-Site", "none")
	if w := f.serve(r); w.Code != http.StatusForbidden {
		t.Fatalf("status %d for Sec-Fetch-Site none", w.Code)
	}
	if len(f.votes) != 0 {
		t.Fatal("a cross-site vote was stored")
	}
}
