// Command fake-karakeep serves internal/karakeep/karakeepfake on loopback with
// a few saved links, so `make dev-safe` and `make e2e` have an Evening Set
// without a Karakeep. It keeps nothing: a restart unarchives them all.
package main

import (
	"context"
	_ "embed"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/felipeafreitas/agregado/internal/evidence"
	"github.com/felipeafreitas/agregado/internal/karakeep/karakeepfake"
)

//go:embed sourdough.html
var sourdough string

//go:embed hostile.html
var hostile string

// saved are the links, newest first. The dates count from now, so that they
// stay recent, and each has n8n's marker: without one, a link saved before the
// first Evening Set starts Expired.
func saved(now time.Time) []karakeepfake.Bookmark {
	ago := func(days int) time.Time { return now.AddDate(0, 0, -days) }
	return []karakeepfake.Bookmark{
		{ID: "bk_film", URL: "https://www.films.example/archive/lighthouse", Title: "The lighthouse keepers, a film in four parts",
			Description: "A documentary on the last staffed lighthouses.", Note: "todoist:1005", CreatedAt: ago(1)},
		{ID: "bk_hostile", URL: "https://forum.example/thread/42", Title: `Why <b>every</b> page is "somebody's" page`,
			Description: "On trusting other people's HTML.", Note: "Read before touching the sanitiser\n\ntodoist:1006", HTML: hostile, CreatedAt: ago(2)},
		{ID: "bk_sourdough", URL: "https://bread.example/2026/sourdough-at-home", Title: "Sourdough at home, without the mystique",
			Description: "A starter, three ingredients and a schedule that fits a working week.",
			Note:        "The schedule in the middle is the part to try.\n\nFrom: Kitchen\n\ntodoist:1001\ntodoist-subtasks:1002,1003", HTML: sourdough, CreatedAt: ago(9)},
		{ID: "bk_index", URL: "https://db.example/partial-indexes", Title: "Partial indexes, and when they pay", Note: "todoist:1008",
			HTML: "<p>An index over the rows you ask for is smaller than one over all of them.</p>", CreatedAt: ago(12)},
		{ID: "bk_walk", URL: "https://walks.example/lakes", Title: "Seven lakes in a day", Note: "todoist:1009",
			HTML: "<p>Start at the station and keep the water on your left.</p>", CreatedAt: ago(20)},
	}
}

func main() {
	address := flag.String("listen", "127.0.0.1:18090", "loopback address to serve on")
	flag.Parse()
	host, _, err := net.SplitHostPort(*address)
	if err != nil || !net.ParseIP(host).IsLoopback() {
		fatal(fmt.Errorf("-listen %q is not a loopback address", *address))
	}
	server := &http.Server{Addr: *address, Handler: karakeepfake.New(saved(time.Now())...), ReadHeaderTimeout: 10 * time.Second}
	slog.Info("fake-karakeep: serving", "component", "fake-karakeep", "listen", *address)
	fatal(server.ListenAndServe())
}

func fatal(err error) {
	evidence.Helper()
	evidence.Error(context.Background(), evidence.Failure{Code: evidence.StartFailed, Cause: evidence.Dependency, Msg: "fake-karakeep: not serving", Err: err}, "component", "fake-karakeep")
	os.Exit(1)
}
