package preferences

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/felipeafreitas/agregado/internal/evidence/evidencetest"
)

// revision is what the model was given when asked again.
type revision struct{ current, evidence, rejected, reason string }

// secondThoughts answers first, then, asked to revise, second.
type secondThoughts struct {
	first, second string
	firstErr      error
	secondErr     error
	calls         int
	revisions     []revision
}

func (r *secondThoughts) RegeneratePreferences(context.Context, string, string) (string, error) {
	r.calls++
	return r.first, r.firstErr
}

func (r *secondThoughts) RevisePreferences(_ context.Context, current, evidence, rejected, reason string) (string, error) {
	r.revisions = append(r.revisions, revision{current, evidence, rejected, reason})
	return r.second, r.secondErr
}

// tooMany is seed with 13 invented bullets in a section that may hold 12.
var tooMany = strings.Replace(seed, "- (example: crypto price speculation)\n", strings.Repeat("- Celebrity gossip\n", 13), 1)

func regenerateWith(rewriter Rewriter) (*fakeStore, func() int) {
	store := &fakeStore{versions: []string{Normalize(seed)}, sources: []string{SourceManual}}
	h := NewHandler("secret", NewService(store, fakeSignals{{Title: "Tailscale ACLs", Vote: "up"}}, rewriter))
	return store, func() int { return call(h.Regenerate, "").Code }
}

func TestARejectedRewriteIsAskedForOnceMore(t *testing.T) {
	log := evidencetest.Capture(t)
	rewriter := &secondThoughts{first: tooMany, second: strings.Replace(seed, "- Go and Postgres internals", "- Homelab networking", 1)}
	store, run := regenerateWith(rewriter)
	if code := run(); code != http.StatusOK {
		t.Fatalf("answer = %d", code)
	}
	if len(store.versions) != 2 || !strings.Contains(store.versions[1], "- Homelab networking") || store.sources[1] != SourceRegenerated {
		t.Errorf("stored %q from %q, want the second answer", store.versions, store.sources)
	}
	if rewriter.calls != 1 || len(rewriter.revisions) != 1 {
		t.Fatalf("%d first calls and %d revisions, want one of each", rewriter.calls, len(rewriter.revisions))
	}
	got := rewriter.revisions[0]
	if got.current != Normalize(seed) || !strings.Contains(got.evidence, "Tailscale ACLs") || got.rejected != tooMany ||
		got.reason != `section "Topics I skip" has 13 bullets; the limit is 12` {
		t.Errorf("revision = %+v", got)
	}
	if len(log.Errors()) != 0 || len(log.Heartbeats()) != 1 || strings.Count(log.String(), `"level":"WARN"`) != 1 {
		t.Errorf("want one warning, one heartbeat and no error:\n%s", log)
	}
}

func TestARewriteRejectedTwiceSavesNothingAndIsOneErrorRecord(t *testing.T) {
	log := evidencetest.Capture(t)
	rewriter := &secondThoughts{first: tooMany, second: tooMany}
	store, run := regenerateWith(rewriter)
	if code := run(); code != http.StatusBadGateway {
		t.Errorf("answer = %d", code)
	}
	if len(store.versions) != 1 || rewriter.calls != 1 || len(rewriter.revisions) != 1 {
		t.Errorf("versions=%d calls=%d revisions=%d", len(store.versions), rewriter.calls, len(rewriter.revisions))
	}
	if r := log.OneError(); r.Code != "ai.unusable_answer" || r.Cause != "unknown" || len(log.Heartbeats()) != 0 {
		t.Errorf("record = %+v", r)
	}
}

func TestAnAcceptedRewriteOrAFailedCallIsNotAskedAgain(t *testing.T) {
	for name, rewriter := range map[string]*secondThoughts{
		"accepted":    {first: seed},
		"failed call": {firstErr: errors.New("rate limited")},
	} {
		_, run := regenerateWith(rewriter)
		run()
		if rewriter.calls != 1 || len(rewriter.revisions) != 0 {
			t.Errorf("%s: calls=%d revisions=%d, want one call", name, rewriter.calls, len(rewriter.revisions))
		}
	}
}

func TestAFailedSecondCallSavesNothingAndIsOneErrorRecord(t *testing.T) {
	log := evidencetest.Capture(t)
	store, run := regenerateWith(&secondThoughts{first: tooMany, secondErr: errors.New("connection reset")})
	if code := run(); code != http.StatusBadGateway || len(store.versions) != 1 {
		t.Errorf("answer = %d, versions = %d", code, len(store.versions))
	}
	if r := log.OneError(); !strings.Contains(r.Err, "connection reset") || len(log.Heartbeats()) != 0 {
		t.Errorf("record = %+v", r)
	}
}

// A rejection can quote the model's answer, which is about the reader. That
// stays out of the warning, whichever check rejected it.
func TestTheWarningDoesNotQuoteTheRejectedRewrite(t *testing.T) {
	for _, first := range []string{
		strings.Replace(seed, "- Go and Postgres internals", "- Zeppelins such as the Hindenburg", 1),
		strings.Replace(seed, "## Sources I trust", "## Zeppelins I love", 1),
	} {
		log := evidencetest.Capture(t)
		_, run := regenerateWith(&secondThoughts{first: first, second: seed})
		run()
		if out := log.String(); !strings.Contains(out, `"level":"WARN"`) || strings.Contains(out, "Zeppelins") {
			t.Errorf("log = %s", out)
		}
	}
}
