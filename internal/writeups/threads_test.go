package writeups

import (
	"context"
	"errors"
	"testing"
	"time"
)

// fakeThreads says s1 continues the Story "strike" of the day before.
type fakeThreads struct{ fail error }

func (f fakeThreads) Previous(_ context.Context, day time.Time, s Story) (*Previous, error) {
	if f.fail != nil {
		return nil, f.fail
	}
	if s.ID != "s1" {
		return nil, nil
	}
	return &Previous{StoryID: "strike", Date: day.AddDate(0, 0, -1),
		WriteUp: WriteUp{StoryID: "strike", Summary: [][]Claim{{{Text: "Rail workers walked out.", Cites: []string{"x"}}}}}}, nil
}

func TestAContinuationIsWrittenFromThePreviousWriteUpAndPointsBackToIt(t *testing.T) {
	store, model := newMemoryStore(), &citingModel{}
	got, err := NewBuilder(model, stubReader{}, store, Config{}, WithThreads(fakeThreads{})).
		Build(context.Background(), day, []Story{story("s1"), story("s2")})
	if err != nil {
		t.Fatal(err)
	}
	var withPrevious, without int
	for _, in := range model.inputs {
		switch {
		case in.Previous != nil && in.Articles[0].ArticleID == "s1-a" && in.Previous.WriteUp.Lede() == "Rail workers walked out.":
			withPrevious++
		case in.Previous == nil && in.Articles[0].ArticleID == "s2-a":
			without++
		}
	}
	if withPrevious != 1 || without != 1 {
		t.Fatalf("inputs = %+v, want s1 given the previous Write-up and s2 none", model.inputs)
	}
	link := got["s1"].UpdateTo
	if link == nil || link.StoryID != "strike" || link.Date != "2026-12-08" {
		t.Fatalf("s1 update_to = %+v, want the strike of 2026-12-08", link)
	}
	if got["s2"].UpdateTo != nil {
		t.Errorf("s2 update_to = %+v, want none", got["s2"].UpdateTo)
	}
}

func TestAFailedThreadLookupStillWritesTheWriteUp(t *testing.T) {
	model := &citingModel{}
	got, err := NewBuilder(model, stubReader{}, newMemoryStore(), Config{}, WithThreads(fakeThreads{fail: errors.New("429")})).
		Build(context.Background(), day, []Story{story("s1")})
	if err != nil {
		t.Fatal(err)
	}
	if got["s1"].Lede() == "" || got["s1"].UpdateTo != nil || model.inputs[0].Previous != nil {
		t.Fatalf("got = %+v, want a Write-up with no Thread", got["s1"])
	}
}

// A Story an earlier Digest showed is written from its own Write-up there,
// told which Articles joined since, and still points to the Story it continues.
func TestAStoryShownBeforeIsWrittenFromItsOwnWriteUp(t *testing.T) {
	store, model := newMemoryStore(), &citingModel{}
	yesterday := day.AddDate(0, 0, -1)
	if _, err := store.SaveWriteUp(context.Background(), yesterday, WriteUp{StoryID: "s1",
		Summary: [][]Claim{{{Text: "Told yesterday.", Cites: []string{"s1-a"}}}}, Sources: []Source{{ArticleID: "s1-a"}}}); err != nil {
		t.Fatal(err)
	}
	s := story("s1")
	s.SeenOn = yesterday
	got, err := NewBuilder(model, stubReader{}, store, Config{}, WithThreads(fakeThreads{})).Build(context.Background(), day, []Story{s})
	if err != nil {
		t.Fatal(err)
	}
	in := model.inputs[0]
	if in.Previous == nil || in.Previous.StoryID != "s1" || in.Previous.WriteUp.Lede() != "Told yesterday." {
		t.Fatalf("previous = %+v, want the Story's own Write-up", in.Previous)
	}
	if len(in.Joined) != 1 || in.Joined[0] != "A2" {
		t.Errorf("joined = %v, want A2", in.Joined)
	}
	if link := got["s1"].UpdateTo; link == nil || link.StoryID != "strike" {
		t.Errorf("update_to = %+v, want the Thread's earlier Story", link)
	}
}

func TestAStoryShownWithoutAWriteUpIsWrittenInFull(t *testing.T) {
	model := &citingModel{}
	s := story("s2")
	s.SeenOn = day.AddDate(0, 0, -1)
	got, err := NewBuilder(model, stubReader{}, newMemoryStore(), Config{}).Build(context.Background(), day, []Story{s})
	if err != nil || got["s2"].Lede() == "" {
		t.Fatalf("got = %+v, %v", got, err)
	}
	if in := model.inputs[0]; in.Previous != nil || in.Joined != nil {
		t.Errorf("input = %+v, want no previous Write-up", in)
	}
}
