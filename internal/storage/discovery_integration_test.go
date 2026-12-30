//go:build integration

package storage

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/felipeafreitas/agregado/internal/articleindex"
	"github.com/felipeafreitas/agregado/internal/digestartifact"
	"github.com/felipeafreitas/agregado/internal/eveningset"
	"github.com/felipeafreitas/agregado/internal/preferenceexport"
	"github.com/felipeafreitas/agregado/internal/sources"
	"github.com/felipeafreitas/agregado/internal/stories"
)

var goalVector = eveningset.Vector{Model: model, Values: []float32{1, 0, 0}}

// index is an Article Index whose latest Digest took what was enriched until
// two days ago. "tech" is the one usual topic.
type index struct {
	t     *testing.T
	db    *DB
	repo  *DiscoveryRepo
	issue articleindex.Record
}

func newIndex(t *testing.T) *index {
	t.Helper()
	db := migratedDB(t)
	typed(t, db, map[string]sources.Type{"o": sources.Outlet, "r": sources.Roundup})
	x := &index{t: t, db: db, repo: NewDiscoveryRepo(db)}
	x.digest(14, 48*time.Hour, "nothing")
	x.issue = x.add(articleindex.Record{CanonicalURL: "https://brief.example/1", Kind: articleindex.KindRoundupIssue})
	read := x.add(articleindex.Record{CanonicalURL: "https://read.example/", Score: 5, Tags: []string{"tech"}})
	exec(t, db, `UPDATE article_index SET opened_at = LOCALTIMESTAMP - INTERVAL '20 days' WHERE id = $1`, read.ID)
	return x
}

// digest saves the Digest of December d, whose window ended ago.
func (x *index) digest(d int, ago time.Duration, ids ...string) {
	x.t.Helper()
	a := edition(d, "digest", ids...)
	a.WindowStart, a.WindowEnd = dbNow(x.t, x.db).Add(-ago-24*time.Hour), dbNow(x.t, x.db).Add(-ago)
	if _, _, err := NewDigestArtifactRepo(x.db).Save(context.Background(), a); err != nil {
		x.t.Fatal(err)
	}
}

// add enriches an Article three days ago, near goalVector.
func (x *index) add(r articleindex.Record) articleindex.Record {
	x.t.Helper()
	r.MinifluxEntryID = 1
	if r.Title == "" {
		r.Title = r.CanonicalURL
	}
	a := enriched(x.t, x.db, r)
	x.aged(a, 72*time.Hour)
	x.embed(a, goalVector.Model, 1, 0.1, 0)
	return a
}

func (x *index) aged(a articleindex.Record, ago time.Duration) {
	x.t.Helper()
	exec(x.t, x.db, `UPDATE article_index SET enriched_at = LOCALTIMESTAMP - make_interval(secs => $2) WHERE id = $1`, a.ID, ago.Seconds())
}

func (x *index) embed(a articleindex.Record, model string, v ...float32) {
	x.t.Helper()
	if err := NewStoryRepo(x.db).SaveEmbedding(context.Background(), a.ID, stories.Vector{Model: model, Values: v}); err != nil {
		x.t.Fatal(err)
	}
}

// good is a Roundup's item that can be either kind.
func (x *index) good(change ...func(*articleindex.Record)) articleindex.Record {
	r := articleindex.Record{SourceID: "r", CanonicalURL: "https://brief.example/1#1", Title: "Winter birds", Kind: articleindex.KindRoundupItem,
		ParentID: x.issue.ID, Position: 1, LinksTo: "https://birds.example/winter", Score: 4, Tags: []string{"science"}}
	for _, c := range change {
		c(&r)
	}
	return x.add(r)
}

// check says whether a is found as each kind.
func (x *index) check(name string, fits, surprises bool, exclude ...string) {
	x.t.Helper()
	ctx := context.Background()
	if a, found, err := x.repo.Fitting(ctx, goalVector, exclude); err != nil || found != fits {
		x.t.Errorf("%s: fits a Goal = %v (%+v), %v; want %v", name, found, a, err, fits)
	}
	if a, found, err := x.repo.Surprise(ctx, exclude); err != nil || found != surprises {
		x.t.Errorf("%s: surprise = %v (%+v), %v; want %v", name, found, a, err, surprises)
	}
}

func (x *index) offered(evening int, item eveningset.Item) {
	x.t.Helper()
	item.Position = 1
	if err := NewEveningSetRepo(x.db).Save(context.Background(), eveningset.Set{Evening: day(evening), BuiltAt: day(evening), Items: []eveningset.Item{item}}); err != nil {
		x.t.Fatal(err)
	}
}

func TestAPassedOverArticleIsADiscoveryWithItsPageAndSource(t *testing.T) {
	ctx := context.Background()
	x := newIndex(t)
	x.check("an empty Index", false, false)
	a := x.good()
	want := eveningset.PassedOver{ID: a.ID, Title: "Winter birds", URL: "https://birds.example/winter", Source: "Source r"}
	if got, found, err := x.repo.Surprise(ctx, nil); err != nil || !found || got != want {
		t.Errorf("surprise = %+v, %v, %v; want %+v", got, found, err, want)
	}
	got, found, err := x.repo.Fitting(ctx, goalVector, nil)
	if got.Distance < 0.004 || got.Distance > 0.006 { // 1 - 1/sqrt(1.01)
		t.Errorf("distance = %v", got.Distance)
	}
	if got.Distance = 0; err != nil || !found || got != want {
		t.Errorf("fitting = %+v, %v, %v; want %+v", got, found, err, want)
	}
}

func TestWhatADiscoveryNeeds(t *testing.T) {
	record := func(change func(*articleindex.Record)) func(*index) {
		return func(x *index) { x.good(change) }
	}
	after := func(change func(*index, articleindex.Record)) func(*index) {
		return func(x *index) { change(x, x.good()) }
	}
	sql := func(stmt string) func(*index) {
		return after(func(x *index, a articleindex.Record) { exec(x.t, x.db, stmt, a.ID) })
	}
	for name, c := range map[string]struct {
		arrange         func(*index)
		fits, surprises bool
	}{
		"nothing more":               {record(func(*articleindex.Record) {}), true, true},
		"worth reading, not more":    {record(func(r *articleindex.Record) { r.Score = 3 }), false, true},
		"a low Score":                {record(func(r *articleindex.Record) { r.Score = 2 }), false, false},
		"a Skipped topic":            {record(func(r *articleindex.Record) { r.Skipped = true }), false, false},
		"a usual topic":              {record(func(r *articleindex.Record) { r.Tags = []string{"tech"} }), true, false},
		"no topic":                   {record(func(r *articleindex.Record) { r.Tags = []string{} }), true, false},
		"an item with nowhere to go": {record(func(r *articleindex.Record) { r.LinksTo = "" }), false, false},
		"an Article of its own": {record(func(r *articleindex.Record) {
			r.SourceID, r.Kind, r.ParentID, r.Position, r.LinksTo, r.CanonicalURL = "o", "", "", 0, "", "https://outlet.example/a"
		}), true, false},
		"no Source": {record(func(r *articleindex.Record) { r.SourceID = "" }), true, true},

		"far from the Goal":    {after(func(x *index, a articleindex.Record) { x.embed(a, model, 0, 1, 0) }), false, true},
		"another model's":      {after(func(x *index, a articleindex.Record) { x.embed(a, "other:embed", 1, 0) }), false, true},
		"no vector":            {sql(`DELETE FROM article_embeddings WHERE article_index_id = $1`), false, true},
		"the Digest still can": {after(func(x *index, a articleindex.Record) { x.aged(a, 47*time.Hour) }), false, false},
		"too old":              {after(func(x *index, a articleindex.Record) { x.aged(a, 15*24*time.Hour) }), false, false},
		"not enriched":         {sql(`UPDATE article_index SET processing_status = 'processing' WHERE id = $1`), false, false},
		"already opened":       {sql(`UPDATE article_index SET opened_at = LOCALTIMESTAMP WHERE id = $1`), false, false},
		"voted on":             {sql(`INSERT INTO article_index_feedback (article_index_id, vote) VALUES ($1, 'down')`), false, false},
		"in a Digest":          {after(func(x *index, a articleindex.Record) { x.digest(13, 72*time.Hour, a.ID) }), false, false},
		"its page in a Digest, from another Source": {after(func(x *index, _ articleindex.Record) {
			d := edition(13, "digest", "other")
			d.Items[0].CanonicalURL = "http://birds.example/winter/"
			if _, _, err := NewDigestArtifactRepo(x.db).Save(context.Background(), d); err != nil {
				x.t.Fatal(err)
			}
		}), false, false},
		"in a Story": {after(func(x *index, a articleindex.Record) {
			other := x.add(articleindex.Record{CanonicalURL: "https://outlet.example/b", Score: 1})
			if _, err := NewStoryRepo(x.db).Join(context.Background(), a.ID, other.ID); err != nil {
				x.t.Fatal(err)
			}
		}), false, false},
		"offered before": {after(func(x *index, a articleindex.Record) {
			x.offered(10, eveningset.Item{Kind: eveningset.Discovery, Ref: a.ID, Title: "x"})
		}), false, false},
		"its page offered before, from another Source": {after(func(x *index, _ articleindex.Record) {
			x.offered(10, eveningset.Item{Kind: eveningset.Discovery, Ref: "other", Title: "x", URL: "https://birds.example/winter/"})
		}), false, false},
		"a Bookmark offered before": {after(func(x *index, _ articleindex.Record) {
			x.offered(10, eveningset.Item{Kind: eveningset.Bookmark, Ref: "b", Title: "x", URL: "https://birds.example/winter?utm_source=x"})
		}), false, false},
	} {
		t.Run(name, func(t *testing.T) {
			x := newIndex(t)
			c.arrange(x)
			x.check(name, c.fits, c.surprises)
		})
	}

	x := newIndex(t)
	x.good()
	x.check("saved already", false, false, "https://elsewhere.example/", "http://birds.example/winter/?utm_medium=mail")
	x.check("something else saved", true, true, "https://birds.example/", "not a link", "")
}

// Before the first Digest nothing was passed over.
func TestNothingIsPassedOverBeforeTheFirstDigest(t *testing.T) {
	x := newIndex(t)
	x.good()
	exec(t, x.db, `DELETE FROM digest_artifacts`)
	x.check("no Digest", false, false)
}

func TestTheUsualTopicsAreThoseMostOftenOpenedOrVotedUp(t *testing.T) {
	ctx := context.Background()
	x := newIndex(t) // "tech" opened once
	n := 0
	read := func(tag, set string, times int) {
		for range times {
			n++
			a := x.add(articleindex.Record{CanonicalURL: "https://read.example/" + tag + string(rune('a'+n)), Score: 5, Tags: []string{tag}})
			exec(t, x.db, set, a.ID)
		}
	}
	const opened = `UPDATE article_index SET opened_at = LOCALTIMESTAMP WHERE id = $1`
	read("politics", opened, 3)
	read("economy", `INSERT INTO article_index_feedback (article_index_id, vote) VALUES ($1, 'up')`, 2)
	read("science", `INSERT INTO article_index_feedback (article_index_id, vote) VALUES ($1, 'down')`, 9)
	read("health", `UPDATE article_index SET opened_at = LOCALTIMESTAMP - INTERVAL '100 days' WHERE id = $1`, 9)

	surprise := func(tag string) bool {
		a := x.good(func(r *articleindex.Record) {
			r.CanonicalURL, r.LinksTo, r.Tags = "https://brief.example/1#"+tag, "https://"+tag+".example/", []string{tag}
		})
		_, found, err := x.repo.Surprise(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		exec(t, x.db, `DELETE FROM article_index WHERE id = $1`, a.ID)
		return found
	}
	want := map[string]bool{"politics": false, "economy": false, "tech": false, "science": true, "health": true, "business": true}
	for tag, unusual := range want {
		if got := surprise(tag); got != unusual {
			t.Errorf("%s is a surprise = %v, want %v", tag, got, unusual)
		}
	}
	// A Story's Open counts once for its topic, and a tie for third is usual.
	a := x.add(articleindex.Record{CanonicalURL: "https://o.example/1", Score: 1, Tags: []string{"business"}})
	b := x.add(articleindex.Record{CanonicalURL: "https://o.example/2", Score: 1, Tags: []string{"business"}})
	story, err := NewStoryRepo(x.db).Join(ctx, a.ID, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := NewStoryRepo(x.db).OpenStory(ctx, story); err != nil {
		t.Fatal(err)
	}
	if surprise("business") || surprise("tech") {
		t.Error("a tie for third is not usual")
	}

	exec(t, x.db, `UPDATE article_index SET opened_at = NULL`)
	exec(t, x.db, `UPDATE stories SET opened_at = NULL`)
	exec(t, x.db, `DELETE FROM article_index_feedback`)
	if surprise("science") {
		t.Error("a surprise, with no topic known as usual")
	}
}

func TestTheBestAndNewestSurpriseAndTheNearestArticleComeFirst(t *testing.T) {
	ctx := context.Background()
	x := newIndex(t)
	add := func(title string, score int, ago time.Duration, v ...float32) {
		a := x.good(func(r *articleindex.Record) {
			r.Title, r.Score, r.CanonicalURL, r.LinksTo = title, score, "https://brief.example/1#"+title, "https://x.example/"+title
		})
		x.aged(a, ago)
		x.embed(a, model, v...)
	}
	add("three", 3, 50*time.Hour, 1, 0, 0)
	add("older five", 5, 90*time.Hour, 1, 0.3, 0)
	add("newer five", 5, 60*time.Hour, 1, 0.5, 0)
	add("near four", 4, 60*time.Hour, 1, 0.2, 0)
	if a, _, err := x.repo.Surprise(ctx, nil); err != nil || a.Title != "newer five" {
		t.Errorf("surprise = %+v, %v", a, err)
	}
	if a, _, err := x.repo.Fitting(ctx, goalVector, nil); err != nil || a.Title != "near four" {
		t.Errorf("fitting = %+v, %v", a, err)
	}
}

// What was offered in an Evening Set is in no later Digest on its own, nor as
// another Source's link to the same page. A Story keeps all its Articles, and so
// its Coverage.
func TestADiscoveryIsKeptOutOfLaterDigests(t *testing.T) {
	ctx := context.Background()
	x := newIndex(t)
	fresh := func(url, linksTo string) articleindex.Record {
		a := x.add(articleindex.Record{SourceID: "o", CanonicalURL: url, LinksTo: linksTo, Title: url, Score: 4, Tags: []string{"science"}})
		x.aged(a, time.Hour)
		return a
	}
	offered := x.good()
	alone := fresh("https://outlet.example/alone", "")
	fresh("https://other-brief.example/1", "https://birds.example/winter")
	one, two := fresh("https://outlet.example/one", ""), fresh("https://outlet.example/two", "")
	repo := NewStoryRepo(x.db)
	for _, a := range []articleindex.Record{two, offered} {
		if _, err := repo.Join(ctx, a.ID, one.ID); err != nil {
			t.Fatal(err)
		}
	}
	// pool is what the Digest picks from: digestartifact drops what is left out.
	pool := func() digestartifact.Pool {
		t.Helper()
		p, err := NewDigestArtifactRepo(x.db).Candidates(ctx, day(15), 72*time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		out, err := x.repo.LeftOut(ctx, p.Articles)
		if err != nil {
			t.Fatal(err)
		}
		p.Articles = slices.DeleteFunc(p.Articles, func(a digestartifact.Article) bool { return slices.Contains(out, a.ID) })
		return p
	}
	if p := pool(); len(p.Articles) != 4 || len(p.Stories) != 1 || len(p.Stories[0].Members) != 3 {
		t.Fatalf("before it is offered: %v, %+v", titles(p.Articles), p.Stories)
	}
	before := stories.Coverage(pool().Stories[0].Members)
	x.offered(14, eveningset.Item{Kind: eveningset.Discovery, Ref: offered.ID, Title: "x", URL: "https://birds.example/winter"})
	all, err := NewDigestArtifactRepo(x.db).Candidates(ctx, day(15), 72*time.Hour)
	if err != nil || len(all.Articles) != 4 {
		t.Errorf("candidates with nothing wired = %v, %v; want all four", titles(all.Articles), err)
	}
	if out, err := x.repo.LeftOut(ctx, []digestartifact.Article{{ID: offered.ID}, {ID: alone.ID}}); err != nil || !slices.Equal(out, []string{offered.ID}) {
		t.Errorf("left out by ID = %v, %v; want the offered Article", out, err)
	}
	p := pool()
	if got := titles(p.Articles); len(got) != 3 || contains(got, "https://other-brief.example/1") {
		t.Errorf("candidates = %v", got)
	}
	if len(p.Stories) != 1 || len(p.Stories[0].Members) != 3 || stories.Coverage(p.Stories[0].Members) != before {
		t.Errorf("Stories = %+v, want the one as it was", p.Stories)
	}

	// A Bookmark is the reader's own: the Digest is picked as if it were not.
	x.offered(13, eveningset.Item{Kind: eveningset.Bookmark, Ref: "b", Title: "x", URL: alone.CanonicalURL})
	if got := titles(pool().Articles); len(got) != 3 {
		t.Errorf("after a Bookmark: %v", got)
	}
}

// Opening a Discovery's original is no Open: it teaches the profile nothing.
func TestReadingADiscoveryIsNotAnOpen(t *testing.T) {
	ctx := context.Background()
	x := newIndex(t)
	a := x.good()
	x.offered(14, eveningset.Item{Kind: eveningset.Discovery, Ref: a.ID, Title: "x"})
	signals := func() []preferenceexport.Signal {
		s, err := NewArticleIndexRepo(x.db).Signals(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	before := len(signals())
	if err := NewEveningSetRepo(x.db).Act(ctx, eveningset.ItemID{Evening: day(14), Position: 1}, eveningset.OpenOriginal, day(14)); err != nil {
		t.Fatal(err)
	}
	if after := len(signals()); after != before {
		t.Errorf("%d signals, %d before", after, before)
	}
}

func contains(list []string, s string) bool {
	for _, l := range list {
		if l == s {
			return true
		}
	}
	return false
}

// The seed ages a Roundup's issue with the items split from it.
func TestBackdateAgesAnArticleAndItsItems(t *testing.T) {
	x := newIndex(t)
	a := x.good()
	x.aged(a, time.Hour)
	if err := NewArticleIndexRepo(x.db).Backdate(context.Background(), x.issue.ID, 72*time.Hour); err != nil {
		t.Fatal(err)
	}
	x.check("backdated with its issue", true, true)
}
