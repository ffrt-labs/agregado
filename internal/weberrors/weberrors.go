// Package weberrors turns errors nobody caught in an app's pages and service
// worker into Evidence records ("Web pages" in evidence/v1/README.md). It is
// both halves: reporter.js, which a page (Tag) or a service worker (Worker)
// runs before its own scripts, and the endpoint it reports to (Reporter).
//
// Anyone who can reach the app can send a report, so its body is hostile. It
// only selects: a code from the format's table, a file from the app's own
// list, a function from the words of that file. None of its text is logged.
package weberrors

import (
	_ "embed"
	"encoding/json"
	"errors"
	"html/template"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/felipeafreitas/agregado/internal/evidence"
	"github.com/felipeafreitas/agregado/internal/sameorigin"
)

// Path is where the Reporter must be served; reporter.js posts to it.
const Path = "/evidence"

// maxBody is several times the longest report reporter.js sends.
const maxBody = 1 << 10

// The limit is one for the whole app, as nothing a client says about itself
// can be trusted: burst records at once, then one per interval.
const (
	burst    = 10
	interval = 30 * time.Second
)

//go:embed reporter.js
var reporterJS string

// Tag is the reporter as an inline script, for the head of a page. Inline, it
// needs no request that could fail or keep the page waiting, and no cache of
// its own. Put it before every other script and stylesheet.
func Tag() template.HTML { return template.HTML("<script>" + reporterJS + "</script>") }

// Worker puts the reporter in front of a service worker's script.
func Worker(script []byte) []byte { return append([]byte(reporterJS), script...) }

// Script is a script the app serves unbundled and unminified. reporter.js
// reports a path only if it is /<name>.js or /static/<name>.js.
type Script struct {
	// Path is the URL's; File is the repository's.
	Path, File string
	Source     []byte
}

type script struct {
	file string
	// words are the names a function in it can have.
	words map[string]bool
}

// Reporter answers POST Path.
type Reporter struct {
	component string
	scripts   map[string]script
	limit     limiter
}

// New is the endpoint of one app, which serves these scripts. component is
// its records' component.
func New(component string, scripts ...Script) *Reporter {
	r := &Reporter{component: component, scripts: map[string]script{}, limit: limiter{left: burst}}
	for _, s := range scripts {
		words := map[string]bool{}
		for _, word := range word.FindAllString(string(s.Source), -1) {
			words[word] = len(word) <= maxFunc
		}
		r.scripts[s.Path] = script{file: s.File, words: words}
	}
	return r
}

// maxFunc is the format's limit for func.
const maxFunc = 120

var word = regexp.MustCompile(`[A-Za-z_$][A-Za-z0-9_$]*`)

func (rep *Reporter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !sameorigin.Is(r) {
		http.Error(w, "cross-site request refused", http.StatusForbidden)
		return
	}
	if !rep.limit.allow(time.Now()) {
		http.Error(w, "too many reports", http.StatusTooManyRequests)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if tooLarge := (*http.MaxBytesError)(nil); errors.As(err, &tooLarge) {
		http.Error(w, "report too large", http.StatusRequestEntityTooLarge)
		return
	}
	// Fields the format doesn't know are dropped here.
	var report struct {
		Type       *string
		File, Func string
	}
	if err != nil || json.Unmarshal(body, &report) != nil || report.Type == nil {
		http.Error(w, "not a report", http.StatusBadRequest)
		return
	}
	file, function := rep.place(report.File, report.Func)
	evidence.Web(r.Context(), *report.Type, file, function, "component", rep.component)
	w.WriteHeader(http.StatusNoContent)
}

// place is the reported place in the app's own words, blank where the app
// doesn't know it.
func (rep *Reporter) place(path, name string) (file, function string) {
	s, ok := rep.scripts[path]
	if !ok {
		return "", ""
	}
	if name = name[strings.LastIndex(name, ".")+1:]; !s.words[name] {
		name = ""
	}
	return s.file, name
}

// limiter is a token bucket.
type limiter struct {
	mu   sync.Mutex
	left float64
	last time.Time
}

func (l *limiter) allow(now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.last.IsZero() {
		l.left = min(burst, l.left+now.Sub(l.last).Seconds()/interval.Seconds())
	}
	l.last = now
	if l.left < 1 {
		return false
	}
	l.left--
	return true
}
