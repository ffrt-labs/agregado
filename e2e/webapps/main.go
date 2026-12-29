// Command webapps serves the PWA and the Newsletters app, each on a free port
// and without a database or any other system behind it, for
// e2e/tests/web-errors.spec.ts: that test needs their pages and scripts and
// what they log. The first line on stdout says where they are.
package main

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/felipeafreitas/agregado/internal/bridgeadmin"
	"github.com/felipeafreitas/agregado/internal/digestartifact"
	"github.com/felipeafreitas/agregado/internal/logging"
	"github.com/felipeafreitas/agregado/internal/miniflux"
	"github.com/felipeafreitas/agregado/internal/pwa"
)

// Each stub answers what the pages under test ask; anything else is a nil
// interface and panics.
type editions struct{ pwa.Editions }

func (editions) Latest(context.Context) (digestartifact.Artifact, bool, error) {
	return digestartifact.Artifact{}, false, nil
}
func (editions) List(context.Context) ([]pwa.EditionEntry, error) { return nil, nil }

type store struct{ bridgeadmin.SourceStore }

func (store) Sources(context.Context) ([]bridgeadmin.Source, error) {
	return []bridgeadmin.Source{{Alias: "shelf-weekly", DisplayName: "Shelf Weekly", Status: bridgeadmin.StatusActive}}, nil
}
func (store) IssueStats(context.Context, time.Time) (map[string]bridgeadmin.IssueStats, error) {
	return nil, nil
}

type reader struct{ bridgeadmin.Miniflux }

func (reader) Feeds(context.Context) ([]miniflux.Feed, error)          { return nil, nil }
func (reader) Categories(context.Context) ([]miniflux.Category, error) { return nil, nil }

func main() {
	logging.Setup("info", "json")
	router := chi.NewRouter()
	pwa.New(pwa.Deps{Editions: editions{}}).Register(router)
	newsletters := bridgeadmin.New(store{}, reader{}, nil, nil, bridgeadmin.Config{
		ReceivingDomain: "news.example.com", BridgeOrigin: "https://bridge.example.com",
	}).Routes()

	pwaURL, newslettersURL := serve(router), serve(newsletters)
	slog.Info("serving", "component", "webapps", "pwa", pwaURL, "newsletters", newslettersURL)
	select {}
}

func serve(h http.Handler) string {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		panic(err)
	}
	go func() { panic((&http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second}).Serve(listener)) }()
	return "http://" + listener.Addr().String()
}
