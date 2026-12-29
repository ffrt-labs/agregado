package main

import (
	"github.com/felipeafreitas/agregado/internal/config"
	"github.com/felipeafreitas/agregado/internal/provenance"
)

// The functions below are the allowlist for everything boot puts on the wire:
// short sets of non-sensitive values, named one by one. They exist as their own
// functions so the choice of what reaches stdout is testable — dumping the whole
// Config (or db) would put the database password and the Cloudflare
// API token verbatim into every log store that tails stdout.
//
// Naming a field here is the only way a config value reaches the boot log, and
// startup_test.go fails on any field that isn't explicitly declared safe.

// startupFields is the "agregado starting" line: what this process was
// configured to be, before it touches anything external.
func startupFields(cfg *config.Config) []any {
	return []any{
		"component", "main",
		"version", provenance.Commit(),
		"install_id", cfg.Install.ID,
		"http_port", cfg.Http.Port,
		"ai_model", cfg.AI.Model,
		"ai_embedding_model", cfg.AI.EmbeddingModel,
		"ai_operation_models", cfg.AI.OperationModels,
		"log_level", cfg.Level,
		"log_format", cfg.Format,
	}
}

// databaseFields marks a successful database connection. Host and port only —
// the storage.DB itself holds the credentials it dialed with — but that's
// enough to tell "pointed at the wrong instance" from "never got there".
func databaseFields(cfg *config.Config) []any {
	return []any{
		"component", "main",
		"db_host", cfg.Database.Host,
		"db_port", cfg.Database.Port,
	}
}
