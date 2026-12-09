package threads

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/felipeafreitas/agregado/internal/stories"
	"github.com/felipeafreitas/agregado/internal/writeups"
)

var day = time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)

type memoryStore struct {
	state      map[string]State
	earlier    map[string]Earlier // by story id: its newest Write-up
	members    map[string][]stories.Vector
	embeddings map[string]stories.Vector
	nearest    []Earlier
	queries    []Query
	verdicts   map[[2]string]bool
	continues  map[string]string
}

func newStore() *memoryStore {
	return &memoryStore{state: map[string]State{}, earlier: map[string]Earlier{}, members: map[string][]stories.Vector{},
		embeddings: map[string]stories.Vector{}, verdicts: map[[2]string]bool{}, continues: map[string]string{}}
}

func (s *memoryStore) State(_ context.Context, id string, _ time.Time) (State, error) {
	st := s.state[id]
	if c, ok := s.continues[id]; ok {
		st.Continues = c
	}
	return st, nil
}

func (s *memoryStore) Earlier(_ context.Context, id string, before time.Time) (Earlier, bool, error) {
	e, ok := s.earlier[id]
	if ok && !e.Date.Before(before) {
		return Earlier{}, false, nil
	}
	return e, ok, nil
}

func (s *memoryStore) MemberEmbeddings(_ context.Context, id string) ([]stories.Vector, error) {
	return s.members[id], nil
}

func (s *memoryStore) SaveStoryEmbedding(_ context.Context, id string, v stories.Vector) error {
	s.embeddings[id] = v
	return nil
}

func (s *memoryStore) Nearest(_ context.Context, _ string, _ stories.Vector, q Query) ([]Earlier, error) {
	s.queries = append(s.queries, q)
	return s.nearest, nil
}

func (s *memoryStore) Verdict(_ context.Context, newer, earlier string) (bool, bool, error) {
	v, ok := s.verdicts[[2]string{newer, earlier}]
	return v, ok, nil
}

func (s *memoryStore) SaveVerdict(_ context.Context, newer, earlier string, continues bool) error {
	s.verdicts[[2]string{newer, earlier}] = continues
	return nil
}

func (s *memoryStore) Continue(_ context.Context, newer, earlier string) (string, error) {
	if c, ok := s.continues[newer]; ok {
		return c, nil
	}
	s.continues[newer] = earlier
	return earlier, nil
}

// judge says yes to the earlier Stories listed by title, and records what
// it read.
type judge struct {
	yes   map[string]bool
	calls []Report
	fail  error
}

func (j *judge) Continues(_ context.Context, earlier, _ Report) (bool, error) {
	j.calls = append(j.calls, earlier)
	if j.fail != nil {
		return false, j.fail
	}
	return j.yes[earlier.Title], nil
}

func writeUp(storyID, title, text string) writeups.WriteUp {
	return writeups.WriteUp{StoryID: storyID,
		Summary: [][]writeups.Claim{{{Text: text, Cites: []string{"a-" + storyID}}}},
		Sources: []writeups.Source{{ArticleID: "a-" + storyID, SourceTitle: "Reuters", Title: title}}}
}

func earlierStory(id, title string, daysAgo int) Earlier {
	return Earlier{StoryID: id, Date: day.AddDate(0, 0, -daysAgo), WriteUp: writeUp(id, title, title+" happened.")}
}

func newStory() writeups.Story {
	return writeups.Story{ID: "new", Members: []stories.Member{
		{ArticleID: "n-1", SourceID: "1", Title: "Strike enters its second day", Summary: `{"claims":["Workers stayed out."]}`, Score: 4},
		{ArticleID: "n-2", SourceID: "2", Title: "Second day of the strike", Score: 3},
	}}
}

func withEmbeddings(s *memoryStore) *memoryStore {
	s.members["new"] = []stories.Vector{{Model: "m", Values: []float32{1, 0}}, {Model: "m", Values: []float32{0, 1}}}
	return s
}

func TestAContinuationConfirmedByTheJudgeJoinsTheThread(t *testing.T) {
	store := withEmbeddings(newStore())
	strike := earlierStory("strike", "Rail workers walk out", 1)
	store.nearest = []Earlier{strike}
	j := &judge{yes: map[string]bool{"Rail workers walk out": true}}

	prev, err := NewService(store, j, Config{}).Previous(context.Background(), day, newStory())
	if err != nil {
		t.Fatal(err)
	}
	if prev == nil || prev.StoryID != "strike" || !prev.Date.Equal(strike.Date) || prev.WriteUp.StoryID != "strike" {
		t.Fatalf("previous = %+v, want the strike's Write-up of the day before", prev)
	}
	if store.continues["new"] != "strike" {
		t.Errorf("continues = %q, want the newer Story pointing at the earlier one", store.continues["new"])
	}
	if _, touched := store.continues["strike"]; touched {
		t.Error("the earlier Story was modified")
	}
}

func TestTheSameTopicButAnotherEventDoesNotJoinAndIsNotAskedTwice(t *testing.T) {
	store := withEmbeddings(newStore())
	store.nearest = []Earlier{earlierStory("other", "Airline pilots strike over pay", 2)}
	j := &judge{}
	service := NewService(store, j, Config{})

	for range 2 {
		prev, err := service.Previous(context.Background(), day, newStory())
		if err != nil {
			t.Fatal(err)
		}
		if prev != nil {
			t.Fatalf("previous = %+v, want none", prev)
		}
	}
	if len(j.calls) != 1 {
		t.Errorf("judge calls = %d, want the cached verdict reused", len(j.calls))
	}
	if _, linked := store.continues["new"]; linked {
		t.Error("an unrelated Story joined the Thread")
	}
}

func TestAStoryContinuesAtMostOneEarlierStory(t *testing.T) {
	store := withEmbeddings(newStore())
	store.nearest = []Earlier{earlierStory("day-2", "Strike day two", 1), earlierStory("day-1", "Strike day one", 2)}
	j := &judge{yes: map[string]bool{"Strike day two": true, "Strike day one": true}}

	prev, err := NewService(store, j, Config{}).Previous(context.Background(), day, newStory())
	if err != nil {
		t.Fatal(err)
	}
	if prev == nil || prev.StoryID != "day-2" {
		t.Fatalf("previous = %+v, want the nearest confirmed Story only", prev)
	}
	if len(j.calls) != 1 {
		t.Errorf("judge calls = %d, want none after the first yes", len(j.calls))
	}
}

func TestAConcurrentLinkWins(t *testing.T) {
	store := withEmbeddings(newStore())
	store.nearest = []Earlier{earlierStory("strike", "Rail workers walk out", 1)}
	store.earlier["first"] = earlierStory("first", "Linked first", 2)
	j := judgeFunc(func(Report, Report) bool {
		store.continues["new"] = "first" // another build linked it meanwhile
		return true
	})
	prev, err := NewService(store, j, Config{}).Previous(context.Background(), day, newStory())
	if err != nil {
		t.Fatal(err)
	}
	if prev == nil || prev.StoryID != "first" {
		t.Fatalf("previous = %+v, want the link already set", prev)
	}
}

func TestAStoryAlreadyInAThreadKeepsItsPreviousWithoutAModelCall(t *testing.T) {
	store := newStore()
	store.continues["new"] = "strike"
	store.earlier["strike"] = earlierStory("strike", "Rail workers walk out", 1)
	j := &judge{}

	prev, err := NewService(store, j, Config{}).Previous(context.Background(), day, newStory())
	if err != nil {
		t.Fatal(err)
	}
	if prev == nil || prev.StoryID != "strike" {
		t.Fatalf("previous = %+v, want the Story it already continues", prev)
	}
	if len(j.calls) != 0 || len(store.queries) != 0 {
		t.Error("a Story already in a Thread was matched again")
	}
}

func TestAStoryAlreadyInAnEarlierEditionIsNeverLinkedAfterwards(t *testing.T) {
	store := withEmbeddings(newStore())
	store.state["new"] = State{WrittenBefore: true}
	store.nearest = []Earlier{earlierStory("strike", "Rail workers walk out", 1)}
	j := &judge{yes: map[string]bool{"Rail workers walk out": true}}

	prev, err := NewService(store, j, Config{}).Previous(context.Background(), day, newStory())
	if err != nil || prev != nil {
		t.Fatalf("previous = %+v, %v; want none: a published Story is never modified", prev, err)
	}
	if len(j.calls) != 0 {
		t.Error("judged a Story already published")
	}
}

func TestCandidatesComeFromTheLast14DaysOfEditionsNearTheStorysMeanEmbedding(t *testing.T) {
	store := withEmbeddings(newStore())
	store.members["new"] = append(store.members["new"], stories.Vector{Model: "old", Values: []float32{9, 9, 9}})

	if _, err := NewService(store, &judge{}, Config{}).Previous(context.Background(), day, newStory()); err != nil {
		t.Fatal(err)
	}
	want := stories.Vector{Model: "m", Values: []float32{0.5, 0.5}}
	if got := store.embeddings["new"]; !reflect.DeepEqual(got, want) {
		t.Errorf("Story embedding = %+v, want the mean of the most used model's vectors %+v", got, want)
	}
	if len(store.queries) != 1 {
		t.Fatalf("queries = %d", len(store.queries))
	}
	q := store.queries[0]
	if !q.Since.Equal(day.AddDate(0, 0, -14)) || !q.Before.Equal(day) || q.MaxDistance != DefaultMaxDistance || q.Limit != DefaultCandidates {
		t.Errorf("query = %+v", q)
	}
}

func TestAStoryWithNoEmbeddingsStartsNoThread(t *testing.T) {
	store := newStore()
	store.nearest = []Earlier{earlierStory("strike", "Rail workers walk out", 1)}
	j := &judge{yes: map[string]bool{"Rail workers walk out": true}}
	prev, err := NewService(store, j, Config{}).Previous(context.Background(), day, newStory())
	if err != nil || prev != nil || len(j.calls) != 0 {
		t.Fatalf("previous = %+v, %v, judge calls %d; want none", prev, err, len(j.calls))
	}
}

func TestAFailedJudgeCallIsAnErrorAndNotCached(t *testing.T) {
	store := withEmbeddings(newStore())
	store.nearest = []Earlier{earlierStory("strike", "Rail workers walk out", 1)}
	_, err := NewService(store, &judge{fail: errors.New("429")}, Config{}).Previous(context.Background(), day, newStory())
	if err == nil {
		t.Fatal("want the judge's error")
	}
	if len(store.verdicts) != 0 {
		t.Error("a failed call was cached")
	}
}

func TestTheJudgeReadsTheNewStorysHeadline(t *testing.T) {
	store := withEmbeddings(newStore())
	store.nearest = []Earlier{earlierStory("strike", "Rail workers walk out", 1)}
	var newer Report
	j := judgeFunc(func(_, n Report) bool { newer = n; return false })
	if _, err := NewService(store, j, Config{}).Previous(context.Background(), day, newStory()); err != nil {
		t.Fatal(err)
	}
	want := Report{Title: "Strike enters its second day", Summary: `{"claims":["Workers stayed out."]}`, Date: "2026-12-09"}
	if newer != want {
		t.Errorf("newer report = %+v, want %+v", newer, want)
	}
}

type judgeFunc func(earlier, newer Report) bool

func (f judgeFunc) Continues(_ context.Context, earlier, newer Report) (bool, error) {
	return f(earlier, newer), nil
}

func TestTheJudgeReadsTheEarlierWriteUpsSummary(t *testing.T) {
	e := earlierStory("strike", "Rail workers walk out", 1)
	e.WriteUp.Summary = [][]writeups.Claim{{{Text: "Rail workers walked out."}, {Text: "Trains stopped."}}, {{Text: "Talks failed."}}}
	got := EarlierReport(e)
	want := Report{Title: "Rail workers walk out", Summary: "Rail workers walked out. Trains stopped.\nTalks failed.", Date: "2026-12-08"}
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}
