package articleindex

import (
	"context"
	"errors"
	"testing"
)

type recordingAfter struct {
	records []Record
	err     error
}

func (r *recordingAfter) Completed(_ context.Context, record Record) error {
	r.records = append(r.records, record)
	return r.err
}

func newCompletedService(after *recordingAfter) *Service {
	return NewService(&fakeStore{records: map[string]Record{}}, &fakeFetcher{text: "fetched"},
		&fakeModel{summary: `{"kind":"news","claims":["c"],"entities":[]}`, tag: "world", score: 4},
		fakePreferences{"prefs"}, WithCompleted(after))
}

func TestACompletedArticleIsHandedOnForStories(t *testing.T) {
	after := &recordingAfter{}
	svc := newCompletedService(after)
	request := Request{MinifluxEntryID: 1, SourceID: "12", CanonicalURL: "https://dw.com/a", Title: "Heizungsgesetz"}
	if _, _, err := svc.Process(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	if len(after.records) != 1 {
		t.Fatalf("handed on %d records, want 1", len(after.records))
	}
	got := after.records[0]
	if got.ID == "" || got.SourceID != "12" || got.Status != Complete || got.Summary == "" {
		t.Errorf("handed on %+v", got)
	}
	// A duplicate makes no model call and is not handed on again.
	if _, _, err := svc.Process(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	if len(after.records) != 1 {
		t.Errorf("duplicate handed on: %d records", len(after.records))
	}
}

func TestAStoriesFailureDoesNotFailTheArticle(t *testing.T) {
	svc := newCompletedService(&recordingAfter{err: errors.New("embedding quota")})
	record, created, err := svc.Process(context.Background(), Request{MinifluxEntryID: 1, CanonicalURL: "https://dw.com/a", Title: "t"})
	if err != nil || !created || record.Status != Complete {
		t.Errorf("got %+v, %v, %v; want the Article complete", record, created, err)
	}
}
