package evidence

// Code says what went wrong. Its field is private so that every code is one
// of the values below: a call site can't make one up or build it from an
// error's text. docs/evidence.json publishes them, and a test keeps the two
// in step. Renaming one makes an old problem look new; a code no longer
// written stays in the published list.
type Code struct{ name string }

func (c Code) String() string { return c.name }

// Op says what the app was doing. docs/evidence.json lists the ops as well,
// and evidence/heartbeats.json in homelab-observability says how often each
// is expected.
type Op struct{ name string }

func (o Op) String() string { return o.name }

// codes and ops hold what newCode and newOp made, for the test.
var (
	codes []Code
	ops   []Op
)

func newCode(name string) Code { codes = append(codes, Code{name}); return Code{name} }
func newOp(name string) Op     { ops = append(ops, Op{name}); return Op{name} }

var (
	// Panic is a crash. Only this package writes it.
	Panic = newCode("app.panic")
	// StartFailed ends the process: its settings, the database, a port.
	StartFailed = newCode("app.start_failed")

	// The failure's own code, which wins over the code of the place that
	// handles it.
	DatabaseUnavailable = newCode("database.unavailable")
	ModelRateLimited    = newCode("ai.rate_limited")
	ModelCallFailed     = newCode("ai.call_failed")
	ModelAnswerUnusable = newCode("ai.unusable_answer")
	ArticleFetchFailed  = newCode("article.fetch_failed")

	ArticleEnrichFailed = newCode("article.enrich_failed")
	ArticleOpenFailed   = newCode("article.open_failed")
	DigestBuildFailed   = newCode("digest.build_failed")
	// DigestExclusionsFailed: the Digest goes out, with no Article left out.
	DigestExclusionsFailed = newCode("digest.exclusions_failed")
	// DigestWeekendFailed: the Digest goes out, without its weekend block.
	DigestWeekendFailed         = newCode("digest.weekend_failed")
	EveningNotificationFailed   = newCode("evening.notification_failed")
	FeedbackVoteFailed          = newCode("feedback.vote_failed")
	FeedbackExportFailed        = newCode("feedback.export_failed")
	GoalsLoadFailed             = newCode("goals.load_failed")
	PreferencesLoadFailed       = newCode("preferences.load_failed")
	PreferencesSaveFailed       = newCode("preferences.save_failed")
	PreferencesRegenerateFailed = newCode("preferences.regenerate_failed")

	// The pages, of the PWA and of the Newsletters app.
	PageRenderFailed        = newCode("page.render_failed")
	PWALoadFailed           = newCode("pwa.load_failed")
	PWASaveFailed           = newCode("pwa.save_failed")
	NewslettersLoadFailed   = newCode("newsletters.load_failed")
	NewslettersChangeFailed = newCode("newsletters.change_failed")

	// Errors in a browser. The format fixes these; only Web writes them.
	WebError          = newCode("web.error")
	WebTypeError      = newCode("web.type_error")
	WebRangeError     = newCode("web.range_error")
	WebReferenceError = newCode("web.reference_error")
	WebSyntaxError    = newCode("web.syntax_error")
	WebURIError       = newCode("web.uri_error")
	WebDOMException   = newCode("web.dom_exception")
	WebOther          = newCode("web.other")
)

var (
	DigestBuild           = newOp("digest.build")
	PreferencesRegenerate = newOp("preferences.regenerate")
	ArticleEnrich         = newOp("article.enrich")
)
