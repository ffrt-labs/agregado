package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/felipeafreitas/agregado/internal/ai"
	"github.com/felipeafreitas/agregado/internal/api"
	"github.com/felipeafreitas/agregado/internal/articleindex"
	"github.com/felipeafreitas/agregado/internal/config"
	"github.com/felipeafreitas/agregado/internal/digestartifact"
	"github.com/felipeafreitas/agregado/internal/eveningset"
	"github.com/felipeafreitas/agregado/internal/evidence"
	"github.com/felipeafreitas/agregado/internal/goals"
	"github.com/felipeafreitas/agregado/internal/ingestion/fetch"
	"github.com/felipeafreitas/agregado/internal/karakeep"
	"github.com/felipeafreitas/agregado/internal/langfuse"
	"github.com/felipeafreitas/agregado/internal/logging"
	"github.com/felipeafreitas/agregado/internal/miniflux"
	"github.com/felipeafreitas/agregado/internal/preferenceexport"
	"github.com/felipeafreitas/agregado/internal/preferences"
	"github.com/felipeafreitas/agregado/internal/provenance"
	"github.com/felipeafreitas/agregado/internal/pwa"
	"github.com/felipeafreitas/agregado/internal/search"
	"github.com/felipeafreitas/agregado/internal/sources"
	"github.com/felipeafreitas/agregado/internal/storage"
	"github.com/felipeafreitas/agregado/internal/stories"
	"github.com/felipeafreitas/agregado/internal/threads"
	"github.com/felipeafreitas/agregado/internal/writeups"
	"github.com/joho/godotenv"
)

// fatal logs a startup failure at ERROR (structured, so it's visible in the
// same JSON stream as everything else) and exits non-zero, preserving the
// original log.Fatal fail-fast behavior. What stops a start is a setting or a
// service, so the cause is a dependency.
func fatal(msg string, err error) {
	evidence.Helper()
	evidence.Error(context.Background(), evidence.Failure{Code: evidence.StartFailed, Cause: evidence.Dependency, Msg: msg, Err: err}, "component", "main")
	os.Exit(1)
}

func main() {
	defer evidence.ExitOnPanic(context.Background())
	godotenv.Load()
	cfg, err := config.Load()
	if err != nil {
		// The default logger isn't configured from cfg yet (cfg is what
		// failed), so install a sane default first, then report structured.
		logging.Setup("info", "json")
		fatal("failed to load config", err)
	}

	installOK := provenance.SetInstallID(cfg.Install.ID)
	logging.Setup(cfg.Level, cfg.Format)
	if !installOK {
		slog.Warn("INSTALL_ID is not 32 lower-case hex digits; Evidence will say unset", "component", "main")
	}
	// Non-sensitive fields only — see startupFields.
	slog.Info("agregado starting", startupFields(cfg)...)

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	db, err := storage.NewDB(ctx, cfg.Database)

	if err != nil {
		fatal("failed to load database", err)
	}
	slog.Info("database connected", databaseFields(cfg)...)

	articleIndexRepo := storage.NewArticleIndexRepo(db)
	tagRepo := storage.NewTagRepo(db)

	// Langfuse tracing is optional: unconfigured, the tracer provider is a
	// no-op and nothing is exported (spec #198).
	langfuseCfg := langfuse.ConfigFrom(cfg.Langfuse)
	tracing, err := langfuse.NewTracing(ctx, langfuseCfg)
	if err != nil {
		fatal("failed to set up Langfuse tracing", err)
	}
	slog.Info("langfuse tracing", "component", "main", "enabled", tracing.Enabled())
	tracerProvider := tracing.TracerProvider()
	// Langfuse scores (user_vote, code checks, ...) go through a bounded async
	// queue; a no-op when Langfuse is unconfigured.
	scores := langfuse.NewScores(langfuseCfg)

	// Langfuse-managed prompts (#201). Unconfigured, every template call uses
	// its in-code default. The cache fills in the background, so the defaults
	// serve only the first calls.
	langfusePrompts := langfuse.NewPrompts(langfuseCfg, cfg.Langfuse.PromptCacheTTL)
	for _, op := range ai.TemplateOperations() {
		langfusePrompts.Warm(ai.PromptName(op))
	}

	// The provider-agnostic model layer (#253): each operation's provider,
	// model and quota fallback come from config. A route naming a provider
	// without credentials stops the boot here.
	router, err := ai.NewRouter(ai.RouterConfig{
		Chat: cfg.AI.Model, Embedding: cfg.AI.EmbeddingModel, Operations: cfg.AI.OperationModels,
		CloudflareAccountID: cfg.CloudflareAccountID, CloudflareAPIToken: cfg.CloudflareAPIToken,
		OpenRouterAPIKey: cfg.AI.OpenRouterAPIKey, AnthropicAPIKey: cfg.AI.AnthropicAPIKey,
		OpenAIBaseURL: cfg.AI.OpenAIBaseURL, OpenAIAPIKey: cfg.AI.OpenAIAPIKey,
		Timeout: cfg.AI.RequestTimeout,
	})
	if err != nil {
		fatal("invalid AI model routes", err)
	}
	provider := ai.NewCloudflareProvider(cfg.CloudflareAccountID, cfg.CloudflareAPIToken, cfg.Model, cfg.AI.RequestTimeout, cfg.AI.MaxContentChars, tagRepo,
		ai.WithTracerProvider(tracerProvider), ai.WithTemplates(langfusePrompts), ai.WithRouter(router))

	// Stories (#253, ADR-0014): each completed Article is embedded and, for
	// an Outlet or Roundup, matched to a Story.
	storyRepo := storage.NewStoryRepo(db)
	storyService := stories.NewService(storyRepo, storyModel{provider}, storyModel{provider},
		stories.Config{MaxDistance: cfg.Stories.MaxDistance, Neighbours: cfg.Stories.Neighbours})
	signals := preferenceexport.Merge(articleIndexRepo, storyRepo)
	preferenceService := preferences.NewService(storage.NewPreferenceProfileRepo(db), signals, provider)
	preferencesHandler := preferences.NewHandler(cfg.Enrichment.Secret, preferenceService)
	happeningRepo := storage.NewHappeningRepo(db)
	goalRepo := storage.NewGoalRepo(db)
	articleModel := articleindex.NewCloudflareModel(provider)
	articleIndexHandler := articleindex.NewHandler(cfg.Enrichment.Secret, articleindex.NewService(
		articleIndexRepo,
		fetch.New(cfg.Fetch.Timeout, cfg.Fetch.MaxBytes, cfg.Fetch.MinContentChars, cfg.Fetch.UserAgent),
		articleModel,
		preferenceService,
		articleindex.WithTracerProvider(tracerProvider),
		articleindex.WithScoreSink(scores),
		articleindex.WithCompleted(storyMatcher{storyService}),
		// Roundups (#254): an issue of a Source typed Roundup is split into
		// item Articles with one roundup_split call.
		articleindex.WithRoundups(storyRepo, articleModel),
		// Listings (#288): an issue of a Source typed Listings becomes
		// Happenings with one listings_extract call, never an Article. One
		// already announced is joined, on a happening_match call (#290).
		articleindex.WithListings(storyRepo, articleModel, happeningRepo, articleModel, fetch.NewResolver(0, cfg.Fetch.UserAgent)),
	))
	// Write-ups (#256): building the Digest writes every Story's Write-up from
	// its Articles' content, read now and never stored (ADR-0006): fetched
	// like Enrichment does, or from Miniflux for an email-only Article.
	var minifluxClient *miniflux.Client
	if cfg.Miniflux.URL != "" && cfg.Miniflux.APIKey != "" {
		minifluxClient = miniflux.New(cfg.Miniflux.URL, cfg.Miniflux.APIKey, 10*time.Second)
	}
	reader := writeups.Reader{
		Fetcher:      fetch.New(cfg.Fetch.Timeout, cfg.Fetch.MaxBytes, cfg.Fetch.MinContentChars, cfg.Fetch.UserAgent),
		BridgeOrigin: cfg.WriteUps.BridgeOrigin,
	}
	if minifluxClient != nil {
		reader.Entries = minifluxClient
	}
	writeUpRepo := storage.NewWriteUpRepo(db)
	// Threads (#257): a Story first written for an Edition is matched to the
	// Stories of the last 14 days of Editions, and a continuation is written
	// from the previous Write-up.
	threadRepo := storage.NewThreadRepo(db)
	threadService := threads.NewService(threadRepo, threadJudge{provider},
		threads.Config{MaxDistance: cfg.Threads.MaxDistance, Candidates: cfg.Threads.Candidates})
	writeUpBuilder := writeups.NewBuilder(provider, reader, writeUpRepo,
		writeups.Config{Concurrency: cfg.WriteUps.Concurrency, Budget: cfg.WriteUps.Budget},
		writeups.WithThreads(threadService))
	discoveryRepo := storage.NewDiscoveryRepo(db)
	digestArtifactHandler := digestartifact.NewHandler(cfg.Enrichment.Secret, digestartifact.NewService(
		storage.NewDigestArtifactRepo(db), provider, cfg.Digest.BaseURL, cfg.Digest.MinRelevanceScore, 10,
		digestartifact.WithTracerProvider(tracerProvider),
		digestartifact.WithScoreSink(scores),
		digestartifact.WithWriter(editionWriter{writeUpBuilder}),
		// The weekend block (#291): once a week, what Coming Up has on.
		digestartifact.WithWeekend(happeningRepo, storage.NewSettingsRepo(db)),
		// What the Evening Set offered is not news again (#315).
		digestartifact.WithExclusions(discoveryRepo),
	))
	slog.Info("write-ups", "component", "main", "miniflux_content", minifluxClient != nil, "bridge_origin_set", cfg.WriteUps.BridgeOrigin != "",
		"concurrency", cfg.WriteUps.Concurrency, "budget", cfg.WriteUps.Budget.String())
	preferenceExportHandler := preferenceexport.NewHandler(cfg.Enrichment.Secret, signals)
	articleIndexOpenHandler := preferenceexport.NewOpenHandler(articleIndexRepo, scores)

	// The PWA (#252, ADR-0013). Without Miniflux, Settings lists only the
	// Sources already typed.
	var feeds pwa.Feeds
	if minifluxClient != nil {
		feeds = sources.MinifluxFeeds{Client: minifluxClient}
	}
	explicitFeedbackRepo := storage.NewExplicitFeedbackRepo(db)
	// Search over past Editions (#258): the query is embedded on the same
	// embedding route as Articles, and compared only with vectors of the
	// model that served it. Without an embedding route it is keyword only.
	searchRepo := storage.NewSearchRepo(db)
	var queryEmbedder search.Embedder
	if router.Embeds() {
		queryEmbedder = storyModel{provider}
	}
	searchService := search.NewService(searchRepo, queryEmbedder, search.Config{})
	// The Evening Set (#311, ADR-0019). Without Karakeep the page says it is
	// not set up.
	eveningRepo, settingsRepo := storage.NewEveningSetRepo(db), storage.NewSettingsRepo(db)
	evening := eveningset.Config{Store: eveningRepo, Goals: goalRepo, Matcher: provider, Opens: eveningset.OpensWith(settingsRepo, eveningRepo)}
	if cfg.Karakeep.Address != "" && cfg.Karakeep.APIKey != "" {
		evening.Bookmarks = karakeep.New(cfg.Karakeep.Address, cfg.Karakeep.APIKey, cfg.Karakeep.Timeout)
	}
	// Its Discoveries (#315) come from what the Digests passed over. A Goal is
	// embedded on the Articles' route; without one, none fits a Goal.
	discoveries := eveningset.Finder{Articles: discoveryRepo}
	if router.Embeds() {
		discoveries.Embedder = goalEmbedder{provider}
	}
	evening.Discoveries = discoveries
	devSafe := cfg.DevSafe && router.Offline()
	if devSafe {
		// The offline stack is looked at and tested at any hour.
		evening.Opens = func(context.Context, time.Time) (eveningset.TimeOfDay, error) { return eveningset.Rollover, nil }
	}
	eveningService := eveningset.New(evening)
	// Its one notification (#313), which n8n asks about and sends.
	eveningNotifier := eveningset.NewNotifier(eveningService, eveningRepo, settingsRepo, cfg.Digest.BaseURL)
	web := pwa.New(pwa.Deps{
		Editions:    storage.NewDigestArtifactRepo(db),
		Articles:    articleIndexRepo,
		Opens:       articleIndexRepo,
		Votes:       explicitFeedbackRepo,
		Sources:     storage.NewSourceTypeRepo(db),
		Feeds:       feeds,
		Preferences: preferenceService,
		Scores:      scores,

		Stories:       storyRepo,
		StorySettings: storage.NewSettingsRepo(db),
		WriteUps:      writeUpRepo,
		Sections:      storage.NewSettingsRepo(db),
		Threads:       threadRepo,
		ReadState:     searchRepo,
		Search:        searchService,
		Happenings:    happeningRepo,
		Goals:         goalRepo,
		Evening:       eveningService,
		Notification:  eveningNotifier,
	})
	slog.Info("pwa", "component", "main", "miniflux_sources", feeds != nil, "semantic_search", queryEmbedder != nil, "evening_set", evening.Bookmarks != nil)

	server := api.NewServer(db, api.Handlers{
		ArticleIndex:     articleIndexHandler,
		DigestArtifact:   digestArtifactHandler,
		PreferenceExport: preferenceExportHandler,
		Opens:            articleIndexOpenHandler,
		Preferences:      preferencesHandler,
		Goals:            goals.NewHandler(cfg.Enrichment.Secret, goalRepo),
		Evening:          eveningset.NewHandler(cfg.Enrichment.Secret, eveningNotifier, nil),
		Scores:           scores,
		Web:              web.Register,
	})
	// The seed posts only to a server whose /health says dev_safe (#262).
	if cfg.DevSafe && !devSafe {
		slog.Warn("DEV_SAFE is set but a model route is not fake:; /health will not report dev_safe", "component", "main")
	}
	server.SetDevSafe(devSafe)

	if err := server.Start(ctx, cfg.Http.Port); errors.Is(err, api.ErrNotServing) {
		fatal("http server failed", err)
	} else if err != nil {
		slog.Warn("http server shutdown failed", "component", "main", "err", err)
	}

	// Shutdown
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutdownCancel()

	// Matching calls that were made are paid for: their answers are kept.
	matchingCtx, matchingCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer matchingCancel()
	eveningService.Wait(matchingCtx)

	// After the server, so spans of requests that just finished are flushed too.
	if err := tracing.Shutdown(shutdownCtx); err != nil {
		slog.Warn("langfuse: flushing spans at shutdown failed", "component", "langfuse", "err", err)
	}
	// After the spans, so a score never arrives for a trace not yet sent.
	if err := scores.Shutdown(shutdownCtx); err != nil {
		slog.Warn("langfuse: sending queued scores at shutdown failed", "component", "langfuse", "err", err)
	}
	db.Close()
}
