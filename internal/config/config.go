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

// Install names this installation in its logs, so records from different
// installs can be told apart. Optional: 32 random lower-case hex digits
// (`openssl rand -hex 16`), the same for both apps, that say nothing about the
// owner or the host. Blank or malformed, Evidence records say "unset"
// (internal/provenance).
type Install struct {
	ID string `env:"INSTALL_ID"`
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
	// Edition's Story pages), and the evening notification's ({base}/evening),
	// which leaves out a link to this machine.
	BaseURL string `env:"PUBLIC_BASE_URL" envDefault:"http://localhost:8080"`
}

// Karakeep is the Bookmarker's REST API, which the Evening Set reads
// (ADR-0019, internal/karakeep). Optional: without an address or a key,
// Agregado boots and works as before and there is no Evening Set.
// cmd/migrate-ownership needs both and checks them itself.
type Karakeep struct {
	Address string `env:"KARAKEEP_ADDRESS" envDefault:""`
	APIKey  string `env:"KARAKEEP_API_KEY" envDefault:""`
	// Timeout bounds one call; an Evening Set page waits for it.
	Timeout time.Duration `env:"KARAKEEP_TIMEOUT" envDefault:"10s"`
}

// AI is the provider-agnostic model layer (#253, internal/ai.Router). Each
// route is "provider:model", optionally "|provider:model" for a fallback used
// when the primary is rate-limited or out of quota; a bare model id is
// Workers AI's. Providers: cloudflare, openrouter, anthropic (chat only), and
// openai (any OpenAI-compatible endpoint at OPENAI_BASE_URL), and fake
// (offline, deterministic answers for dev and test; no credentials). A
// provider is usable once its credentials are set; boot fails if a route
// names one that is not.
type AI struct {
	CloudflareAccountID string `env:"CLOUDFLARE_ACCOUNT_ID"`
	CloudflareAPIToken  string `env:"CLOUDFLARE_API_TOKEN"`
	// Model is the default route of every chat operation.
	Model string `env:"AI_MODEL" envDefault:"@cf/google/gemma-4-26b-a4b-it"`
	// EmbeddingModel is the embedding route for Stories. Vectors of
	// different models are never compared, so changing it starts a fresh
	// embedding space (README: "Stories and pgvector").
	EmbeddingModel string `env:"AI_EMBEDDING_MODEL" envDefault:"@cf/baai/bge-m3"`
	// OperationModels overrides the route per operation:
	// "story_match=openrouter:x|cloudflare:y;digest_select=anthropic:z".
	OperationModels  string `env:"AI_OPERATION_MODELS"`
	OpenRouterAPIKey string `env:"OPENROUTER_API_KEY"`
	AnthropicAPIKey  string `env:"ANTHROPIC_API_KEY"`
	OpenAIBaseURL    string `env:"OPENAI_BASE_URL"`
	OpenAIAPIKey     string `env:"OPENAI_API_KEY"`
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

// Stories tunes same-event matching (#253, internal/stories). The minimum
// Coverage for a Story is a reader setting in the PWA, not configuration.
type Stories struct {
	// MaxDistance is the cosine distance beyond which a neighbour is not
	// worth a story-match call.
	MaxDistance float64 `env:"STORY_MAX_DISTANCE" envDefault:"0.45"`
	// Neighbours caps the story-match calls per Article.
	Neighbours int `env:"STORY_NEIGHBOURS" envDefault:"5"`
}

// Threads tunes finding the earlier Story a new Story continues (#257,
// internal/threads). Each candidate costs one continuation call, once per
// pair.
type Threads struct {
	// MaxDistance is the cosine distance beyond which an earlier Story is
	// not worth a continuation call.
	MaxDistance float64 `env:"THREAD_MAX_DISTANCE" envDefault:"0.45"`
	// Candidates caps the continuation calls per new Story.
	Candidates int `env:"THREAD_CANDIDATES" envDefault:"3"`
}

// WriteUps bounds writing an Edition's Write-ups at Digest time (#256,
// internal/writeups). The Digest request waits for them, so Budget plus
// two AI_REQUEST_TIMEOUTs (a started Write-up finishes, retry included)
// and the select call must stay inside n8n's "Get digest" timeout.
type WriteUps struct {
	// Concurrency is how many Write-ups are written at once.
	Concurrency int `env:"WRITEUP_CONCURRENCY" envDefault:"3"`
	// Budget is how long a build keeps starting Write-ups; Stories not
	// started by then have none in that Edition.
	Budget time.Duration `env:"WRITEUP_BUDGET" envDefault:"8m"`
	// BridgeOrigin recognises an email-only Article's permalink
	// ({BRIDGE_ORIGIN}/p/...), whose content is read from Miniflux, never
	// fetched. Shared with the Newsletters app and n8n.
	BridgeOrigin string `env:"BRIDGE_ORIGIN"`
}

type Config struct {
	WriteUps WriteUps
	Stories  Stories
	Threads  Threads
	Langfuse
	Database
	Http
	Logging
	Install Install
	Enrichment
	Digest
	AI
	Fetch
	Karakeep
	Miniflux Miniflux
	// DevSafe marks a throwaway instance (dev-safe.env sets it). With every
	// model route on the fake provider, /health then says "dev_safe": true,
	// the only server `make seed` posts to (#262). Never set it in a real
	// .env.
	DevSafe bool `env:"DEV_SAFE"`
}

func Load() (*Config, error) {
	cfg := &Config{}
	if err := env.Parse(cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}
