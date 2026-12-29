package evidence_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/felipeafreitas/agregado/internal/evidence"
	"github.com/felipeafreitas/agregado/internal/evidence/evidencetest"
	"github.com/felipeafreitas/agregado/internal/provenance"
)

const testFile = "internal/evidence/evidence_test.go"

type shelf struct{}

func (s *shelf) load(err error) {
	evidence.Error(context.Background(), evidence.Failure{Code: evidence.PWALoadFailed, Msg: "loading the shelf failed", Err: err}, "component", "shelf")
}

// show reports from a closure. Inlined into its caller, the compiler would
// name the closure after that one too; a handler is never inlined.
//
//go:noinline
func (s *shelf) show(err error) { func() { answer(err) }() }

func (s *shelf) browse(err error) { answer(err) }

// answer stands for a helper that calls another.
func answer(err error) { evidence.Helper(); logIt(err) }
func logIt(err error) {
	evidence.Helper()
	evidence.Error(context.Background(), evidence.Failure{Code: evidence.PWALoadFailed, Msg: "failed", Err: err})
}

func TestAnErrorSaysWhatFailedAndWhere(t *testing.T) {
	log := evidencetest.Capture(t)
	(&shelf{}).load(errors.New("no such shelf"))

	r := log.OneError()
	if r.App != "agregado" || r.Surface != "server" || r.Code != "pwa.load_failed" || r.Cause != "unknown" || r.Op != "" {
		t.Errorf("record = %+v", r)
	}
	if r.File != testFile || r.Func != "shelf.load" {
		t.Errorf("place = %s %s, want %s shelf.load", r.File, r.Func, testFile)
	}
	if r.Msg != "loading the shelf failed" || r.Err != "no such shelf" || r.Line["component"] != "shelf" {
		t.Errorf("beside the group: %+v", r.Line)
	}
}

func TestAHelperIsNotThePlace(t *testing.T) {
	log := evidencetest.Capture(t)
	(&shelf{}).show(errors.New("x"))
	(&shelf{}).browse(errors.New("x"))
	got := log.Errors()
	if len(got) != 2 || got[0].Func != "shelf.show" || got[1].Func != "shelf.browse" {
		t.Errorf("places: %+v", got)
	}
}

func TestEachRecordHasItsOwnID(t *testing.T) {
	log := evidencetest.Capture(t)
	(&shelf{}).load(nil)
	(&shelf{}).load(nil)
	if got := log.Errors(); len(got) != 2 || got[0].ID == got[1].ID {
		t.Errorf("records: %+v", got)
	}
}

func TestInstallIsUnsetUntilThereIsAUsableOne(t *testing.T) {
	log := evidencetest.Capture(t)
	defer provenance.SetInstallID("")
	(&shelf{}).load(nil)
	provenance.SetInstallID("home-server")
	(&shelf{}).load(nil)
	provenance.SetInstallID("a81f3c5e7d9042b6950e1d3c7a2b4f68")
	(&shelf{}).load(nil)
	got := log.Errors()
	if got[0].Install != "unset" || got[1].Install != "unset" || got[2].Install != "a81f3c5e7d9042b6950e1d3c7a2b4f68" {
		t.Errorf("installs: %q, %q, %q", got[0].Install, got[1].Install, got[2].Install)
	}
	if got[0].Version != "unset" {
		t.Errorf("version of a test build = %q, want unset", got[0].Version)
	}
}

// LOG_LEVEL=error would otherwise silence every heartbeat, and so alert.
func TestRecordsAreWrittenWhateverTheLogLevel(t *testing.T) {
	log := evidencetest.Capture(t, slog.LevelError+4)
	ctx := evidence.WithOp(context.Background(), evidence.DigestBuild)
	evidence.Heartbeat(ctx, evidence.DigestBuild, "digest built", "selected", 3)
	evidence.Error(ctx, evidence.Failure{Code: evidence.DigestBuildFailed, Msg: "failed"})
	beats := log.Heartbeats()
	if len(beats) != 1 || beats[0].Op != "digest.build" || beats[0].Line["selected"] != float64(3) {
		t.Errorf("heartbeats: %+v", beats)
	}
	if r := log.OneError(); r.Op != "digest.build" {
		t.Errorf("op = %q", r.Op)
	}
}

// The parts are cut so that the worst text, which JSON writes in six bytes a
// character, still makes one line Docker doesn't split. Capture checks it.
func TestALineStaysWithinTheLimitWhateverTheText(t *testing.T) {
	for name, char := range map[string]string{"plain": "a", "escaped": "\x01", "quotes": `"`, "wide": "\U0001F4DA", "separator": " ", "broken": "\xff"} {
		t.Run(name, func(t *testing.T) {
			log := evidencetest.Capture(t)
			long := strings.Repeat(char, 40000)
			evidence.Error(context.Background(), evidence.Failure{Code: evidence.PWALoadFailed, Msg: long, Err: errors.New(long)}, "a", long, "b", long, "c", long)
			r := log.OneError()
			if name == "plain" && (len(r.Msg) != 500 || len(r.Err) != 2000) {
				t.Errorf("msg %d and err %d characters, want 500 and 2000", len(r.Msg), len(r.Err))
			}
			if r.Msg == "" || r.Err == "" {
				t.Error("cut to nothing")
			}
		})
	}
}

func TestCausesComeFromTheErrorsType(t *testing.T) {
	refused := &net.OpError{Op: "dial", Err: errors.New("connection refused")}
	noHost := fmt.Sprint("http://", "[")
	_, badURL := url.Parse(noHost)
	place := evidence.Failure{Code: evidence.PWALoadFailed}
	for _, c := range []struct {
		name        string
		err         error
		code, cause string
	}{
		{"nothing known", errors.New("connection refused"), "pwa.load_failed", "unknown"},
		{"no error", nil, "pwa.load_failed", "unknown"},
		{"broken query", &pgconn.PgError{Code: "42601"}, "pwa.load_failed", "own"},
		{"missing table", fmt.Errorf("list: %w", &pgconn.PgError{Code: "42P01"}), "pwa.load_failed", "own"},
		{"database user lacks a right", &pgconn.PgError{Code: "42501"}, "pwa.load_failed", "dependency"},
		{"constraint", &pgconn.PgError{Code: "23505"}, "pwa.load_failed", "unknown"},
		{"statement cancelled", &pgconn.PgError{Code: "57014"}, "pwa.load_failed", "unknown"},
		{"database shutting down", &pgconn.PgError{Code: "57P01"}, "database.unavailable", "dependency"},
		{"database full", &pgconn.PgError{Code: "53100"}, "database.unavailable", "dependency"},
		{"wrong database password", &pgconn.PgError{Code: "28P01"}, "database.unavailable", "dependency"},
		{"network", fmt.Errorf("read: %w", refused), "pwa.load_failed", "dependency"},
		{"HTTP call", fmt.Errorf("get: %w", &url.Error{Op: "Get", Err: errors.New("EOF")}), "pwa.load_failed", "dependency"},
		{"address that doesn't parse", badURL, "pwa.load_failed", "unknown"},
		{"timeout, of whatever", context.DeadlineExceeded, "pwa.load_failed", "unknown"},
		{"own code", fmt.Errorf("select: %w", evidence.Mark(errors.New("x"), evidence.ModelRateLimited, evidence.Dependency)), "ai.rate_limited", "dependency"},
		{"own code, type's cause", evidence.Mark(refused, evidence.ArticleFetchFailed, ""), "article.fetch_failed", "dependency"},
		{"own code over a marked cause", evidence.Mark(evidence.FromStatus(errors.New("x"), 503), evidence.ModelCallFailed, ""), "ai.call_failed", "dependency"},
		{"service broken", evidence.FromStatus(errors.New("x"), 502), "pwa.load_failed", "dependency"},
		{"key expired", evidence.FromStatus(errors.New("x"), 401), "pwa.load_failed", "dependency"},
		{"request refused", evidence.FromStatus(errors.New("x"), 400), "pwa.load_failed", "unknown"},
		{"one of two", fmt.Errorf("%w, then %w", errors.New("x"), refused), "pwa.load_failed", "dependency"},
	} {
		t.Run(c.name, func(t *testing.T) {
			log := evidencetest.Capture(t)
			f := place
			f.Err = c.err
			evidence.Error(context.Background(), f)
			if r := log.OneError(); r.Code != c.code || r.Cause != c.cause {
				t.Errorf("%s, %s; want %s, %s", r.Code, r.Cause, c.code, c.cause)
			}
		})
	}
}

func TestAConnectionThatFailsIsTheDatabaseBeingUnavailable(t *testing.T) {
	// pgconn builds this error only for real; nothing listens on port 1.
	_, err := pgconn.Connect(context.Background(), "postgres://u:p@127.0.0.1:1/db")
	log := evidencetest.Capture(t)
	evidence.Error(context.Background(), evidence.Failure{Code: evidence.StartFailed, Cause: evidence.Unknown, Err: err})
	if r := log.OneError(); r.Code != "database.unavailable" || r.Cause != "dependency" {
		t.Errorf("%s, %s for %v", r.Code, r.Cause, err)
	}
}

func TestThePlaceCanSettleTheCause(t *testing.T) {
	log := evidencetest.Capture(t)
	evidence.Error(context.Background(), evidence.Failure{Code: evidence.PageRenderFailed, Cause: evidence.Own, Err: errors.New("x")})
	if r := log.OneError(); r.Cause != "own" {
		t.Errorf("cause = %s", r.Cause)
	}
}

func TestMarkingChangesNeitherTheTextNorTheChain(t *testing.T) {
	inner := errors.New("inner")
	err := evidence.Mark(fmt.Errorf("outer: %w", inner), evidence.ModelCallFailed, evidence.Unknown)
	if err.Error() != "outer: inner" || !errors.Is(err, inner) {
		t.Errorf("err = %v", err)
	}
	if evidence.Mark(nil, evidence.ModelCallFailed, evidence.Own) != nil || evidence.FromStatus(nil, 500) != nil {
		t.Error("marking nil made an error")
	}
}

func TestAnAbandonedRequestIsNoError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	failed := fmt.Errorf("query: %w", context.Canceled)

	log := evidencetest.Capture(t)
	evidence.Error(ctx, evidence.Failure{Code: evidence.PWALoadFailed, Msg: "cancelled by something else", Err: failed})
	log.OneError()

	cancel()
	evidence.Error(ctx, evidence.Failure{Code: evidence.PWALoadFailed, Msg: "load", Err: failed})
	log.OneError() // still the first
	if !strings.Contains(log.String(), "load: the request was abandoned") {
		t.Errorf("nothing says so:\n%s", log)
	}

	evidence.Error(ctx, evidence.Failure{Code: evidence.PWALoadFailed, Msg: "a real one", Err: &pgconn.PgError{Code: "42601"}})
	if n := len(log.Errors()); n != 2 {
		t.Errorf("%d error records, want the real failure too", n)
	}
}

type books struct{ list []string }

func (b *books) at(i int) string { return b.list[i] }

func TestAPanicInAHandlerIsOneRecordAndA500(t *testing.T) {
	log := evidencetest.Capture(t)
	h := evidence.Recover(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		evidence.WithOp(r.Context(), evidence.ArticleEnrich)
		(&books{}).at(3)
	}))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))

	if w.Code != http.StatusInternalServerError || w.Body.Len() != 0 {
		t.Errorf("answer = %d %q", w.Code, w.Body)
	}
	r := log.OneError()
	if r.Code != "app.panic" || r.Cause != "own" || r.Op != "article.enrich" || r.File != testFile || r.Func != "books.at" {
		t.Errorf("record = %+v", r)
	}
	if stack, _ := r.Line["stack"].(string); !strings.Contains(stack, "books).at "+testFile+":") {
		t.Errorf("stack = %q", stack)
	}
	if n := strings.Count(log.String(), "\n"); n != 1 {
		t.Errorf("%d lines, want 1", n)
	}
}

// A panic in a library is placed at the app's code that called it.
func TestAPanicOutsideTheAppIsPlacedAtItsCaller(t *testing.T) {
	log := evidencetest.Capture(t)
	evidence.Recover(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		_ = strings.Repeat("x", -1)
	})).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	if r := log.OneError(); r.File != testFile || r.Func != "TestAPanicOutsideTheAppIsPlacedAtItsCaller" {
		t.Errorf("place = %s %s", r.File, r.Func)
	}
}

func TestRecoverLeavesAnAbortedHandlerToTheServer(t *testing.T) {
	log := evidencetest.Capture(t)
	defer func() {
		if recover() != http.ErrAbortHandler || len(log.Records()) != 0 {
			t.Errorf("the abort was handled:\n%s", log)
		}
	}()
	evidence.Recover(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) })).
		ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
}

// A panic in a goroutine ends the process, so it happens in another one: this
// test's binary, run again with crashEnv set.
func TestAPanicInAGoroutineIsOneRecordBeforeTheProcessEnds(t *testing.T) {
	const crashEnv = "EVIDENCE_TEST_CRASH"
	if os.Getenv(crashEnv) != "" {
		slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
		go func() {
			defer evidence.ExitOnPanic(evidence.WithOp(context.Background(), evidence.DigestBuild))
			(&books{}).at(3)
		}()
		select {}
	}
	cmd := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$")
	cmd.Env = append(os.Environ(), crashEnv+"=1")
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 2 || stderr.String() != "" {
		t.Errorf("err = %v, stderr = %q; want status 2 and nothing on stderr", err, stderr.String())
	}
	records := evidencetest.Parse(t, string(out))
	if len(records) != 1 || records[0].Code != "app.panic" || records[0].Op != "digest.build" || records[0].Func != "books.at" {
		t.Errorf("stdout:\n%s", out)
	}
}
