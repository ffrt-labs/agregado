package ai

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"
)

var listingsPublished = time.Date(2026, 12, 16, 23, 30, 0, 0, time.UTC) // already Thursday in Berlin

func TestExtractListingsReadsThePeriodAndEntriesTheModelFound(t *testing.T) {
	run := newRun(t, nil)
	run.stub.answer = "```json\n" + `{"period":{"start":"2026-12-18","end":"2026-12-20"},"entries":[
		{"title":"Organ concert at the Lindenkirche","description":"Baroque organ music by candlelight.","headline":"Orgelklänge in der Lindenkirche",
		 "date_text":"So 16 Uhr","dates":["2026-12-20"],"from":"","until":"","time":"16:00","venue":"Lindenkirche","district":"Friedenau","link":"https://lindenkirche.example/orgel"},
		{"title":"Lights","date_text":"bis 3.1.27","dates":null,"until":"2027-01-03"}
	]}` + "\n```"
	content := strings.Repeat("x", 20000) + "\n[Orgelklänge](https://lindenkirche.example/orgel) So 16 Uhr"

	got, err := run.provider.ExtractListings(context.Background(), "Unser Wochenende", content, listingsPublished)
	if err != nil {
		t.Fatal(err)
	}
	want := Listings{
		Period: ListingsPeriod{Start: "2026-12-18", End: "2026-12-20"},
		Entries: []ListingsEntry{
			{Title: "Organ concert at the Lindenkirche", Description: "Baroque organ music by candlelight.", Headline: "Orgelklänge in der Lindenkirche",
				DateText: "So 16 Uhr", Dates: []string{"2026-12-20"}, Time: "16:00", Venue: "Lindenkirche", District: "Friedenau", Link: "https://lindenkirche.example/orgel"},
			{Title: "Lights", DateText: "bis 3.1.27", Until: "2027-01-03"},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("listings = %+v, want %+v", got, want)
	}
	// The model reads the whole issue with its links, and the day it was
	// published in Berlin, against which its weekdays are read.
	if _, user := run.stub.messages(); !strings.Contains(user, "Thursday, 2026-12-17") || !strings.Contains(user, "(https://lindenkirche.example/orgel)") {
		t.Errorf("user message = %.200q", user)
	}
}

func TestExtractListingsRejectsAnAnswerThatIsNotEntries(t *testing.T) {
	run := newRun(t, nil)
	run.stub.answer = "There is an organ concert on Sunday."
	if _, err := run.provider.ExtractListings(context.Background(), "t", "c", listingsPublished); err == nil {
		t.Error("prose was accepted as entries")
	}
}

func TestListingsExtractIsRoutedAndSeededLikeTheOtherOperations(t *testing.T) {
	if _, ok := DefaultTemplate(OpListingsExtract); !ok {
		t.Fatal("listings_extract has no prompt template, so it cannot be seeded in Langfuse")
	}
	if _, err := ParseOperationRoutes("listings_extract=anthropic:claude-haiku"); err != nil {
		t.Fatal(err)
	}
}
