package config

import (
	"time"

	"github.com/caarlos0/env/v10"
)

type Database struct {
	Host     string `env:"DATABASE_HOST" envDefault:"localhost"`
	Port     string `env:"DATABASE_PORT" envDefault:"5432"`
	User     string `env:"DATABASE_USER,required"`
	Password string `env:"DATABASE_PASSWORD,required"`
	Name     string `env:"DATABASE_DB,required"`
}

type Http struct {
	Port string `env:"HTTP_PORT" envDefault:"8080"`
}

// Logging configures the process-wide structured logger. Level is one of the
// canonical slog level strings (debug/info/warn/error); Format is "json" for
// the real deploy (what the future collector parses) or "text" for readable
// local development.
type Logging struct {
	Level  string `env:"LOG_LEVEL" envDefault:"info"`
	Format string `env:"LOG_FORMAT" envDefault:"json"`
}

// Enrichment protects the n8n-to-Agregado ingress. It is intentionally
// distinct from the email bridge secret: the two callers have different trust
// boundaries and must be independently revocable.
type Enrichment struct {
	Secret string `env:"ENRICHMENT_SECRET,required"`
}

type Digest struct {
	MinRelevanceScore int `env:"DIGEST_MIN_SCORE" envDefault:"3"`
	// BaseURL is the origin used to build the Digest artifact's absolute
	// links ({base}/articles/{article-id}, the PWA Article page, and the
	// /f/{article-id}/up|down vote links).
	BaseURL string `env:"PUBLIC_BASE_URL" envDefault:"http://localhost:8080"`
}

// Karakeep is the Bookmarker's REST API, used only by the ownership migration
// (cmd/migrate-ownership). Deliberately not required: the long-running server
// never talks to Karakeep — a Save reaches it through the capture endpoint,
// not through Agregado — so a missing key must not stop the app from booting.
// The migration binary validates these itself.
type Karakeep struct {
	Address string        `env:"KARAKEEP_ADDRESS" envDefault:""`
	APIKey  string        `env:"KARAKEEP_API_KEY" envDefault:""`
	Timeout time.Duration `env:"KARAKEEP_TIMEOUT" envDefault:"30s"`
}

type AI struct {
	Provider            string `env:"AI_PROVIDER" envDefault:"cloudflare"`
	CloudflareAccountID string `env:"CLOUDFLARE_ACCOUNT_ID"`
	CloudflareAPIToken  string `env:"CLOUDFLARE_API_TOKEN"`
	Model               string `env:"AI_MODEL" envDefault:"@cf/google/gemma-4-26b-a4b-it"`
	// RequestTimeout bounds a single AI call. Digest compute makes several
	// calls back to back under one overall budget, so this caps how much of
	// that budget one slow call can consume. 90s, not 30s: agregado#145's
	// live verification found the frontier-select call alone (a single
	// request scoring/explaining up to 10 candidates) take several seconds
	// even for a trivial one-word prompt against the configured reasoning
	// model (@cf/google/gemma-4-26b-a4b-it default), which emits a verbose
	// reasoning trace before its actual answer; a real selection prompt
	// comfortably exceeded the old 30s default under normal Workers AI
	// latency, not because of a network or credentials problem.
	RequestTimeout time.Duration `env:"AI_REQUEST_TIMEOUT" envDefault:"90s"`
	// MaxContentChars caps how much article body Score/Categorize/Reason feed
	// the model. 8000 is a rough per-call budget, not a model-specific window.
	MaxContentChars int `env:"AI_MAX_CONTENT_CHARS" envDefault:"8000"`
}

type Fetch struct {
	// Timeout bounds a single article-page fetch.
	Timeout time.Duration `env:"FETCH_TIMEOUT" envDefault:"15s"`
	// MaxBytes caps how much of a response body is read, regardless of
	// Content-Length — a defensive limit against oversized/misbehaving pages.
	MaxBytes int64 `env:"FETCH_MAX_BYTES" envDefault:"5242880"`
	// MinContentChars is the quality-gate floor: extracted plain text shorter
	// than this is treated as a failed fetch (consent wall, SPA shell,
	// paywall) and the article falls back to feed content.
	MinContentChars int    `env:"FETCH_MIN_CONTENT_CHARS" envDefault:"500"`
	UserAgent       string `env:"FETCH_USER_AGENT" envDefault:"Agregado/1.0 (+https://github.com/felipeafreitas/agregado)"`
	// DistillMaxChars caps the algorithmic extractive pass (internal/textutil.Distill)
	// that produces articles.distilled_content.
	DistillMaxChars int `env:"DISTILL_MAX_CHARS" envDefault:"2000"`
}

// Langfuse is optional: tracing to Langfuse is on only when all three are
// set. Use cfg.Langfuse.BaseURL, not cfg.BaseURL (Digest has one too).
type Langfuse struct {
	BaseURL   string `env:"LANGFUSE_BASE_URL"`
	PublicKey string `env:"LANGFUSE_PUBLIC_KEY"`
	SecretKey string `env:"LANGFUSE_SECRET_KEY"`
	// PromptCacheTTL is how long a Langfuse prompt is served from memory
	// before a background refresh; promoting a version takes effect within it.
	PromptCacheTTL time.Duration `env:"LANGFUSE_PROMPT_CACHE_TTL" envDefault:"60s"`
}

// Miniflux lets the PWA's Settings list every Source, including feeds that
// have produced no Article yet (#252). Optional: unset, Settings lists only
// Sources already typed. The key is Agregado's own (Miniflux Settings > API
// Keys), apart from the Newsletters app's, so either can be revoked alone.
type Miniflux struct {
	URL    string `env:"MINIFLUX_URL"`
	APIKey string `env:"AGREGADO_MINIFLUX_API_KEY"`
}

type Config struct {
	Langfuse
	Database
	Http
	Logging
	Enrichment
	Digest
	AI
	Fetch
	Karakeep
	Miniflux Miniflux
}

func Load() (*Config, error) {
	cfg := &Config{}
	if err := env.Parse(cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}
