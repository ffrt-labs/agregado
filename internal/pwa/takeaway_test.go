package pwa

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/felipeafreitas/agregado/internal/eveningset"
	"github.com/felipeafreitas/agregado/internal/evidence/evidencetest"
)

const question = "What will you use from this?"

func TestFinishingABookmarkThatMatchesAGoalAsksWhatYouWillUse(t *testing.T) {
	f, _, store := eveningFixture(t)
	page := f.serve(get("/evening")).Body.String()
	// On the page for app.js, once: the second item matches no Goal.
	if strings.Count(page, question) != 1 {
		t.Errorf("the question is on the page %d times", strings.Count(page, question))
	}
	inSource(t, page, `data-takeaway="1" hidden`, question, `action="/evening/2026-12-29/1/takeaway"`)

	// Without script, Done leads to it.
	w := f.serve(post("/evening/2026-12-29/1/done", nil))
	if to := w.Header().Get("Location"); w.Code != http.StatusSeeOther || to != "/evening/2026-12-29/1/takeaway" {
		t.Fatalf("done = %d to %q", w.Code, to)
	}
	w = f.serve(get("/evening/2026-12-29/1/takeaway"))
	inSource(t, w.Body.String(), "Tomatoes &amp; &lt;peat&gt;", question, "Plant a &lt;garden&gt;", `action="/evening/2026-12-29/1/takeaway"`, `name="text"`, `href="/evening"`)
	if strings.Contains(w.Body.String(), "data-takeaway=\"1\" hidden") {
		t.Error("the question is hidden on its own page")
	}
	for range 2 {
		w = f.serve(post("/evening/2026-12-29/1/takeaway", url.Values{"text": {"Sow <early>\r\nin trays"}}))
		if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/evening" {
			t.Fatalf("takeaway = %d to %q", w.Code, w.Header().Get("Location"))
		}
	}
	set, _, _ := store.Set(t.Context(), time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC))
	if set.Items[0].Takeaway != "Sow <early> in trays" {
		t.Errorf("takeaway = %q", set.Items[0].Takeaway)
	}
	// Answered: Done again does not ask again.
	if to := f.serve(post("/evening/2026-12-29/1/done", nil)).Header().Get("Location"); to != "/evening" {
		t.Errorf("done again leads to %q", to)
	}
	// One that matches no Goal asks nothing.
	if to := f.serve(post("/evening/2026-12-29/2/done", nil)).Header().Get("Location"); to != "/evening" {
		t.Errorf("done leads to %q", to)
	}
	if w := f.serve(get("/evening/2026-12-29/2/takeaway")); w.Code != http.StatusNotFound {
		t.Errorf("its question = %d", w.Code)
	}
}

func TestSkippingABookmarkAsksNothing(t *testing.T) {
	f, _, _ := eveningFixture(t)
	f.serve(get("/evening"))
	if to := f.serve(post("/evening/2026-12-29/1/skip", nil)).Header().Get("Location"); to != "/evening" {
		t.Errorf("skip leads to %q", to)
	}
}

// The outbox drops what is refused and keeps what failed, so only text that
// can never be stored is refused.
func TestATakeawayIsRefusedOnlyWhenItCanNeverBeKept(t *testing.T) {
	f, _, _ := eveningFixture(t)
	f.serve(get("/evening"))
	send := func(path, text string) *http.Request {
		r := post(path, url.Values{"text": {text}})
		r.Header.Set(ActionHeader, "1")
		return r
	}
	f.now = f.now.Add(40 * time.Hour) // written offline, sent two evenings later
	if w := f.serve(send("/evening/2026-12-29/1/takeaway", "Sow early")); w.Code != http.StatusNoContent {
		t.Errorf("sent later, before its Done = %d", w.Code)
	}
	for _, c := range []struct {
		path, text string
		want       int
	}{
		{"/evening/2026-12-29/1/takeaway", " ", http.StatusBadRequest},
		{"/evening/2026-12-29/1/takeaway", strings.Repeat("a", 501), http.StatusBadRequest},
		{"/evening/2026-12-29/2/takeaway", "x", http.StatusNotFound},
		{"/evening/2026-12-29/9/takeaway", "x", http.StatusNotFound},
		{"/evening/then/1/takeaway", "x", http.StatusNotFound},
	} {
		if w := f.serve(send(c.path, c.text)); w.Code != c.want {
			t.Errorf("%s %.5q = %d, want %d", c.path, c.text, w.Code, c.want)
		}
	}
	log := evidencetest.Capture(t)
	f.evening = brokenEvening{}
	if w := f.serve(send("/evening/2026-12-29/1/takeaway", "my words")); w.Code != http.StatusInternalServerError {
		t.Errorf("our own failure = %d", w.Code)
	}
	if r := log.OneError(); r.Code != "pwa.save_failed" || strings.Contains(log.String(), "my words") {
		t.Errorf("record = %s", log)
	}
}

func TestTheEveningEndsWithoutTheSearchBox(t *testing.T) {
	f, _, _ := eveningFixture(t)
	const box = `<form class="search"`
	if !strings.Contains(f.serve(get("/editions")).Body.String(), box) {
		t.Fatal("other pages lost the search box")
	}
	pages := map[string]string{"set": f.serve(get("/evening")).Body.String(), "takeaway": f.serve(get("/evening/2026-12-29/1/takeaway")).Body.String(),
		"not set up": newFixture().serve(get("/evening")).Body.String()}
	for name, body := range pages {
		if strings.Contains(body, box) || !strings.HasSuffix(strings.TrimSpace(body), "</html>") {
			t.Errorf("%s ends:\n%s", name, body[max(0, len(body)-400):])
		}
	}
}

func TestSettingsShowTheTrialsNumbers(t *testing.T) {
	f, _, store := eveningFixture(t)
	panel := func() string {
		_, after, _ := strings.Cut(f.serve(get("/settings?tab=trial")).Body.String(), `id="tab-trial" data-tab="trial">`)
		body, _, found := strings.Cut(after, "</section>")
		if !found {
			t.Fatal("no open Trial tab")
		}
		return body
	}
	f.serve(get("/evening"))
	f.serve(post("/evening/2026-12-29/1/takeaway", url.Values{"text": {"Sow early"}}))
	// Before its first message there are no weeks, but nothing written is hidden.
	inSource(t, panel(), "starts with the first message", "1 Takeaway in all", "Sow early")
	evening := time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)
	if _, err := store.ClaimNotification(context.Background(), evening, f.now); err != nil {
		t.Fatal(err)
	}
	if err := store.NotificationSent(context.Background(), evening, f.now); err != nil {
		t.Fatal(err)
	}
	f.now = f.now.Add(8 * 24 * time.Hour)
	inSource(t, panel(), "Dec 29 to Jan 4", "<td>1 ", `aria-label="Opened Tue 29"`, `<span class="on">T</span><span>W</span>`, "<td>1</td>",
		"Jan 5 to Jan 11", "so far", "<td>0 ", `aria-label="None opened"`, `<span>T</span><span>W</span><span class="ahead">T</span>`, "<td>0</td>", "1 Takeaway in all",
		"Sow early", "Dec 29", "Plant a &lt;garden&gt;", `<a href="https://www.garden.example/tomatoes?a=1&amp;b=2" target="_blank" rel="noopener noreferrer">Tomatoes &amp; &lt;peat&gt;</a>`)

	inSource(t, panel(), "Discoveries", "Fits a Goal", "<td>0</td>", "<td>0</td>", "A surprise", "<td>0</td>", "<td>0</td>")

	f, _, _ = eveningFixture(t)
	f.evening.(*eveningset.Service).Discoveries = foundDiscoveries{}
	f.serve(get("/evening"))
	f.serve(post("/evening/2026-12-29/4/open", nil))
	inSource(t, panel(), "Fits a Goal", "<td>1</td>", "<td>0</td>", "A surprise", "<td>1</td>", "<td>1</td>")

	f.evening = nil
	inSource(t, panel(), "starts with the first message")
}
