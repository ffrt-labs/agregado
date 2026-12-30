package digestartifact

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"testing"

	"github.com/felipeafreitas/agregado/internal/evidence/evidencetest"
)

type leaveOut struct {
	ids []string
	err error
}

func (l leaveOut) LeftOut(context.Context, []Article) ([]string, error) { return l.ids, l.err }

// chosen builds the Digest of December 18 and gives the IDs it shows.
func chosen(t *testing.T, store *memoryStore, max int, opts ...Option) []string {
	t.Helper()
	store.artifacts = map[string]Artifact{}
	a, _, err := NewService(store, &fakeFrontier{}, "", 3, max, opts...).ForDate(context.Background(), dec(18))
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, item := range a.Items {
		ids = append(ids, item.ID)
	}
	return ids
}

func TestALeftOutArticleGivesItsPlaceToTheNextOne(t *testing.T) {
	store := &memoryStore{}
	for i := range 6 {
		store.articles = append(store.articles, Article{ID: fmt.Sprint(i), CanonicalURL: fmt.Sprintf("https://a.example/%d", i), Score: 5, Source: fmt.Sprint(i)})
	}
	if got := chosen(t, store, 3); !reflect.DeepEqual(got, []string{"0", "1", "2"}) {
		t.Fatalf("with nothing left out: %v", got)
	}
	if got := chosen(t, store, 3, WithExclusions(leaveOut{ids: []string{"0", "2", "unknown"}})); !reflect.DeepEqual(got, []string{"1", "3", "4"}) {
		t.Errorf("items = %v, want three without 0 and 2", got)
	}
}

func TestAStoryKeepsALeftOutArticle(t *testing.T) {
	store := &memoryStore{articles: storyPool(), stories: []WindowStory{heatingLaw()}}
	out := WithExclusions(leaveOut{ids: []string{"dw-1", "blog-1"}})
	if got := chosen(t, store, 10, out); !reflect.DeepEqual(got, []string{"story-1"}) {
		t.Errorf("items = %v, want the Story alone", got)
	}
	if got := store.stories[0].Members; len(got) != 3 {
		t.Errorf("the Story has %d Articles, want its 3", len(got))
	}
}

func TestADigestIsBuiltInFullWhenTheExclusionsCannotBeRead(t *testing.T) {
	log := evidencetest.Capture(t)
	s := NewService(oneArticle(), &fakeFrontier{}, "", 3, 10, WithExclusions(leaveOut{ids: []string{"a"}, err: errors.New("relation is gone")}))
	if w := buildDigest(s); w.Code != http.StatusCreated {
		t.Fatalf("answer = %d", w.Code)
	}
	r := log.OneError()
	if r.Code != "digest.exclusions_failed" || r.Op != "digest.build" || r.Func != "Service.leaveOut" {
		t.Errorf("record = %+v", r)
	}
	if beats := log.Heartbeats(); len(beats) != 1 || beats[0].Line["selected"] != float64(1) {
		t.Errorf("heartbeats = %+v, want the Digest with its Article", beats)
	}
}
