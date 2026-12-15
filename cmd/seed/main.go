// Command seed fills the local database with realistic data through the
// running local Agregado, on the fake model provider (#271). See README
// "Seed data". It refuses to run unless the database, Agregado and every
// model route are local (seed.CheckLocal).
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/caarlos0/env/v10"
	"github.com/joho/godotenv"

	"github.com/felipeafreitas/agregado/internal/config"
	"github.com/felipeafreitas/agregado/internal/seed"
	"github.com/felipeafreitas/agregado/internal/storage"
)

func main() {
	newsletters := flag.String("newsletters", "internal/ingestion/email/testdata/newsletters", "directory of newsletter fixtures")
	date := flag.String("date", "", "the Edition's date, YYYY-MM-DD (default today, UTC)")
	flag.Parse()
	if err := run(*newsletters, *date); err != nil {
		slog.Error("seed: refused or failed", "component", "seed", "err", err)
		os.Exit(1)
	}
}

func run(newsletters, date string) error {
	godotenv.Load()
	if err := seed.CheckLocal(os.Getenv); err != nil {
		return err
	}
	secret := os.Getenv("ENRICHMENT_SECRET")
	if secret == "" {
		return fmt.Errorf("ENRICHMENT_SECRET is blank; set it in .env (the local Agregado must have the same one)")
	}
	today := time.Now().UTC()
	if date != "" {
		parsed, err := time.Parse("2006-01-02", date)
		if err != nil {
			return fmt.Errorf("-date: %w", err)
		}
		today = parsed
	}
	set, err := seed.Load(newsletters)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	var dbConfig config.Database
	if err := env.Parse(&dbConfig); err != nil {
		return err
	}
	db, err := storage.NewDB(ctx, dbConfig)
	if err != nil {
		return fmt.Errorf("connect to the local database: %w", err)
	}
	defer db.Close()

	base := seed.BaseURL(os.Getenv)
	client := &http.Client{Timeout: 5 * time.Minute}
	if resp, err := client.Get(base + "/health"); err != nil {
		return fmt.Errorf("no Agregado at %s (start it with `make dev` on AI_MODEL=fake:chat, AI_EMBEDDING_MODEL=fake:embed): %w", base, err)
	} else {
		resp.Body.Close()
	}

	report, err := seed.Seeder{BaseURL: base, Secret: secret, HTTP: client,
		Sources: storage.NewSourceTypeRepo(db), Today: today}.Run(ctx, set)
	if err != nil {
		return err
	}
	slog.Info("seed: done", "component", "seed", "sources", report.Sources, "articles_created", report.Created, "articles_existing", report.Existing,
		"votes", report.Votes, "profile_stored", report.ProfileStored, "edition", report.Edition,
		"edition_created", report.EditionCreated, "selected", report.Selected)
	return nil
}
