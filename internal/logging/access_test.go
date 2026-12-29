package logging_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/felipeafreitas/agregado/internal/evidence"
	"github.com/felipeafreitas/agregado/internal/evidence/evidencetest"
	"github.com/felipeafreitas/agregado/internal/logging"
)

func TestAccessLinesAreJSONWithoutTheQueryString(t *testing.T) {
	log := evidencetest.Capture(t)
	h := logging.Access(evidence.Recover(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/crash" {
			panic("x")
		}
		w.Write([]byte("found"))
	})))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/search?q=heating+law", nil))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/crash", nil))

	if strings.Contains(log.String(), "heating") || strings.Contains(log.String(), "?") {
		t.Errorf("the query string was logged:\n%s", log)
	}
	lines := strings.Split(strings.TrimSpace(log.String()), "\n")
	var got []map[string]any
	for _, line := range lines {
		var l map[string]any
		if err := json.Unmarshal([]byte(line), &l); err != nil {
			t.Fatal(err)
		}
		if l["component"] == "http" {
			got = append(got, l)
		}
	}
	if len(lines) != 3 || len(got) != 2 { // two requests and the panic
		t.Fatalf("log:\n%s", log)
	}
	if got[0]["method"] != "GET" || got[0]["path"] != "/search" || got[0]["status"] != float64(200) || got[0]["bytes"] != float64(5) {
		t.Errorf("access line = %v", got[0])
	}
	if got[1]["status"] != float64(500) || got[1]["level"] != "INFO" {
		t.Errorf("the crash's access line = %v", got[1])
	}
}
