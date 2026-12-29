package weberrors_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/felipeafreitas/agregado/internal/evidence/evidencetest"
	"github.com/felipeafreitas/agregado/internal/weberrors"
)

const shelfJS = `
// Sorts the shelf.
function sortBooks(books) { return books.sort(byTitle$); }
class Shelf { open() {} }
`

func newEndpoint() http.Handler {
	return weberrors.New("shelf", weberrors.Script{Path: "/static/shelf.js", File: "internal/shelf/static/shelf.js", Source: []byte(shelfJS)})
}

func report(body io.Reader, headers ...string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, weberrors.Path, body)
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	for i := 0; i < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	return r
}

func send(h http.Handler, r *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// The tables of evidence/v1/README.md, "Web pages".
func TestAReportIsARecordWithTheFormatsCodeAndPlace(t *testing.T) {
	const here = `,"file":"/static/shelf.js","func":"sortBooks"}`
	const file = "internal/shelf/static/shelf.js"
	for body, want := range map[string][4]string{
		`{"type":"Error"` + here:          {"web.error", "own", file, "sortBooks"},
		`{"type":"TypeError"` + here:      {"web.type_error", "own", file, "sortBooks"},
		`{"type":"RangeError"` + here:     {"web.range_error", "own", file, "sortBooks"},
		`{"type":"ReferenceError"` + here: {"web.reference_error", "own", file, "sortBooks"},
		`{"type":"SyntaxError"` + here:    {"web.syntax_error", "own", file, "sortBooks"},
		`{"type":"URIError"` + here:       {"web.uri_error", "own", file, "sortBooks"},
		`{"type":"DOMException"` + here:   {"web.dom_exception", "unknown", file, "sortBooks"},
		`{"type":"BookError"` + here:      {"web.other", "unknown", file, "sortBooks"},
		`{"type":""` + here:               {"web.other", "unknown", file, "sortBooks"},
		// The last part of the name, where the script has it as a whole word.
		`{"type":"Error","file":"/static/shelf.js","func":"Shelf.open"}`:   {"web.error", "own", file, "open"},
		`{"type":"Error","file":"/static/shelf.js","func":"byTitle$"}`:     {"web.error", "own", file, "byTitle$"},
		`{"type":"Error","file":"/static/shelf.js","func":"sort"}`:         {"web.error", "own", file, "sort"},
		`{"type":"Error","file":"/static/shelf.js","func":"sortBook"}`:     {"web.error", "own", file, ""},
		`{"type":"Error","file":"/static/shelf.js","func":"Ada Lovelace"}`: {"web.error", "own", file, ""},
		`{"type":"Error","file":"/static/shelf.js","func":"sortBooks."}`:   {"web.error", "own", file, ""},
		`{"type":"Error","file":"/static/shelf.js"}`:                       {"web.error", "own", file, ""},
		`{"type":"Error","file":"/static/other.js","func":"sortBooks"}`:    {"web.error", "unknown", "", ""},
		`{"type":"Error","file":"internal/shelf/static/shelf.js"}`:         {"web.error", "unknown", "", ""},
		`{"type":"Error","file":"/static/shelf.js?book=7"}`:                {"web.error", "unknown", "", ""},
		`{"type":"Error"}`: {"web.error", "unknown", "", ""},
		`{"type":"web.type_error","file":"/static/../static/shelf.js"}`: {"web.other", "unknown", "", ""},
	} {
		t.Run(body, func(t *testing.T) {
			log := evidencetest.Capture(t)
			if w := send(newEndpoint(), report(strings.NewReader(body))); w.Code != http.StatusNoContent || w.Body.Len() != 0 {
				t.Errorf("answer = %d %q", w.Code, w.Body)
			}
			r := log.OneError()
			if got := [4]string{r.Code, r.Cause, r.File, r.Func}; got != want || r.Surface != "web" {
				t.Errorf("record = %v on %q, want %v", got, r.Surface, want)
			}
		})
	}
}

func TestNothingElseTheBodySaysIsLogged(t *testing.T) {
	log := evidencetest.Capture(t)
	w := send(newEndpoint(), report(strings.NewReader(
		`{"type":"Hostile1","file":"/Hostile2","func":"Hostile3","message":"Hostile4","op":"hostile.op5","evidence":{"v":1},"install":"Hostile6"}`),
		"User-Agent", "Hostile7", "Referer", "https://shelf.example/Hostile8"))
	if w.Code != http.StatusNoContent {
		t.Errorf("status = %d; unknown fields are dropped", w.Code)
	}
	r := log.OneError()
	if r.Code != "web.other" || strings.Contains(strings.ToLower(log.String()), "hostile") {
		t.Errorf("log:\n%s", log)
	}
}

func TestARequestThatDoesNotFitWritesNoRecord(t *testing.T) {
	ok := `{"type":"Error"}`
	for name, c := range map[string]struct {
		request *http.Request
		status  int
	}{
		"another site":           {report(strings.NewReader(ok), "Sec-Fetch-Site", "cross-site"), 403},
		"another subdomain":      {report(strings.NewReader(ok), "Sec-Fetch-Site", "same-site"), 403},
		"no sign of its origin":  {report(strings.NewReader(ok), "Sec-Fetch-Site", ""), 403},
		"another Origin":         {report(strings.NewReader(ok), "Sec-Fetch-Site", "", "Origin", "https://evil.example"), 403},
		"too large":              {report(strings.NewReader(`{"type":"Error","x":"` + strings.Repeat("a", 2000) + `"}`)), 413},
		"too large after JSON":   {report(strings.NewReader(ok + strings.Repeat(" ", 2000))), 413},
		"not JSON":               {report(strings.NewReader("type=Error")), 400},
		"two values":             {report(strings.NewReader(ok + ok)), 400},
		"empty":                  {report(strings.NewReader("")), 400},
		"no type":                {report(strings.NewReader(`{"file":"/static/shelf.js"}`)), 400},
		"null":                   {report(strings.NewReader("null")), 400},
		"a list":                 {report(strings.NewReader("[" + ok + "]")), 400},
		"a type that is a group": {report(strings.NewReader(`{"type":{"a":1}}`)), 400},
	} {
		t.Run(name, func(t *testing.T) {
			log := evidencetest.Capture(t)
			if w := send(newEndpoint(), c.request); w.Code != c.status {
				t.Errorf("status = %d, want %d", w.Code, c.status)
			}
			if len(log.Records()) != 0 {
				t.Errorf("log:\n%s", log)
			}
		})
	}
}

func TestAnOriginWithoutFetchMetadataIsEnough(t *testing.T) {
	log := evidencetest.Capture(t)
	r := report(strings.NewReader(`{"type":"Error"}`), "Sec-Fetch-Site", "", "Origin", "http://example.com")
	if w := send(newEndpoint(), r); w.Code != http.StatusNoContent {
		t.Errorf("status = %d", w.Code)
	}
	log.OneError()
}

// Whatever a client says about itself, the limit is the endpoint's.
func TestALoopingPageIsCutOff(t *testing.T) {
	log := evidencetest.Capture(t)
	h := newEndpoint()
	var last int
	for i := range 200 {
		r := report(strings.NewReader(`{"type":"Error"}`), "X-Forwarded-For", "192.0.2."+string(rune('0'+i%10)))
		last = send(h, r).Code
	}
	if n := len(log.Errors()); n < 5 || n > 20 || last != http.StatusTooManyRequests {
		t.Errorf("%d records of 200 reports, the last answered %d", n, last)
	}
}

func TestReportsFromAnotherSiteDoNotUseUpTheLimit(t *testing.T) {
	log := evidencetest.Capture(t)
	h := newEndpoint()
	for range 200 {
		send(h, report(strings.NewReader(`{"type":"Error"}`), "Sec-Fetch-Site", "cross-site"))
	}
	send(h, report(strings.NewReader(`{"type":"Error"}`)))
	log.OneError()
}

// html/template writes the tag as it is, so the script must not end it early.
func TestTheTagHoldsTheWholeScript(t *testing.T) {
	inner, ok := strings.CutPrefix(string(weberrors.Tag()), "<script>")
	inner, ended := strings.CutSuffix(inner, "</script>")
	if !ok || !ended || strings.Contains(inner, "</script") || strings.Contains(inner, "<!--") || !strings.Contains(inner, weberrors.Path) {
		t.Errorf("tag = %.80q", weberrors.Tag())
	}
}
