package fetch

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
)

// localResolver may reach the test's own loopback server.
func localResolver(timeout time.Duration) *Resolver {
	r := NewResolver(timeout, "")
	r.allowed = func(netip.Addr) bool { return true }
	return r
}

func TestResolveFollowsALinkToItsFinalAddress(t *testing.T) {
	mux := http.NewServeMux()
	mux.Handle("/click", http.RedirectHandler("/hop", http.StatusFound))
	mux.Handle("/hop", http.RedirectHandler("/show?utm_source=mail", http.StatusMovedPermanently))
	mux.HandleFunc("/show", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("<h1>Show</h1>")) })
	// An organiser that refuses robots still has the address right.
	mux.Handle("/click-guarded", http.RedirectHandler("/guarded", http.StatusFound))
	mux.HandleFunc("/guarded", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) })
	srv := httptest.NewServer(mux)
	defer srv.Close()

	for from, want := range map[string]string{"/click": "/show?utm_source=mail", "/show": "/show", "/click-guarded": "/guarded"} {
		got, err := localResolver(0).Resolve(context.Background(), srv.URL+from)
		if err != nil || got != srv.URL+want {
			t.Errorf("Resolve(%s) = %q, %v; want %s", from, got, err, want)
		}
	}
}

func TestResolveFailsRatherThanAnswerWithADeadOrEndlessLink(t *testing.T) {
	mux := http.NewServeMux()
	mux.Handle("/loop", http.RedirectHandler("/loop", http.StatusFound))
	mux.Handle("/click-gone", http.RedirectHandler("/gone", http.StatusFound))
	mux.HandleFunc("/broken", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) })
	mux.HandleFunc("/slow", func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	})
	mux.Handle("/scheme", http.RedirectHandler("ftp://example.com/x", http.StatusFound))
	srv := httptest.NewServer(mux)
	defer srv.Close()

	for _, link := range []string{srv.URL + "/loop", srv.URL + "/click-gone", srv.URL + "/broken", srv.URL + "/slow", srv.URL + "/scheme", "mailto:a@example.com", "/relative"} {
		start := time.Now()
		if got, err := localResolver(200*time.Millisecond).Resolve(context.Background(), link); err == nil {
			t.Errorf("Resolve(%s) = %q, want an error", link, got)
		}
		if took := time.Since(start); took > 3*time.Second {
			t.Errorf("Resolve(%s) took %s", link, took)
		}
	}
}

// The link comes from an email, and the service runs on a home network: it
// must not be made to call anything there, directly or by a redirect.
func TestResolveNeverConnectsToAPrivateAddress(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits++ }))
	defer srv.Close()
	for _, link := range []string{srv.URL, strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)} {
		if got, err := NewResolver(time.Second, "").Resolve(context.Background(), link); err == nil {
			t.Errorf("Resolve(%s) = %q, want it refused", link, got)
		}
	}
	if hits != 0 {
		t.Errorf("the private server was reached %d times", hits)
	}
}

func TestPublicAddress(t *testing.T) {
	for addr, want := range map[string]bool{
		"93.184.216.34": true, "2606:2800:220:1::1": true,
		"127.0.0.1": false, "::1": false, "0.0.0.0": false, "::": false,
		"10.0.0.5": false, "172.17.0.1": false, "192.168.1.1": false, "fd7a:115c:a1e0::1": false,
		"100.100.100.100": false, // Tailscale's range
		"169.254.169.254": false, "fe80::1": false, "224.0.0.1": false, "255.255.255.255": false,
		"::ffff:192.168.1.1": false, "64:ff9b::c0a8:101": false, "2002:c0a8:101::1": false,
	} {
		if got := publicAddress(netip.MustParseAddr(addr)); got != want {
			t.Errorf("publicAddress(%s) = %v, want %v", addr, got, want)
		}
	}
}
