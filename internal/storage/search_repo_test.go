package storage

import (
	"testing"

	"github.com/felipeafreitas/agregado/internal/search"
	"github.com/felipeafreitas/agregado/internal/stories"
)

// #258: a Story with a Write-up in an Edition is found even when the Digest
// did not select it. It then has no line saved in the Edition, so the hit
// shows what its page does: the headline of the Articles the Write-up froze,
// and the Write-up's lede.
func TestAStoryFoundByItsWriteUpShowsItsHeadlineAndLede(t *testing.T) {
	writeUp := []byte(`{"story_id":"s1","summary":[[{"text":"Dockers ended the strike. Ships moved again.","cites":["a1"]}]],
		"sources":[{"article_id":"a1","title":"Strike ends"},{"article_id":"a2","title":"Port reopens"}]}`)
	members := []stories.Member{
		{ArticleID: "a1", SourceID: "1", Title: "Strike ends", Score: 2},
		{ArticleID: "a2", SourceID: "2", Title: "Port reopens", Score: 4},
		// Joined after the Edition: not on the Write-up's page.
		{ArticleID: "a3", SourceID: "3", Title: "Later report", Score: 5},
	}
	h := search.Hit{Kind: search.KindStory, ID: "s1"}
	fromWriteUp(&h, writeUp, members)
	if h.Title != "Port reopens" || h.Lede != "Dockers ended the strike." {
		t.Fatalf("hit = %+v, want the frozen headline and the lede", h)
	}
}

func TestAStoryHitFromItsEditionKeepsItsSavedLine(t *testing.T) {
	h := search.Hit{Kind: search.KindStory, ID: "s1", Title: "As the Edition showed it", Lede: "Its line."}
	fromWriteUp(&h, nil, []stories.Member{{ArticleID: "a1", Title: "Other", Score: 5}})
	if h.Title != "As the Edition showed it" || h.Lede != "Its line." {
		t.Fatalf("hit = %+v", h)
	}
}
