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
