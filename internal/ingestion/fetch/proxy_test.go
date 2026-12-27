package fetch

import (
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// devSafeProxy is the proxy scripts/dev-safe.sh gives the app: a closed
// local port, with loopback exempt.
var devSafeProxy = []string{
	"HTTP_PROXY=http://127.0.0.1:9", "HTTPS_PROXY=http://127.0.0.1:9",
	"http_proxy=", "https_proxy=", "NO_PROXY=localhost,127.0.0.1,::1", "no_proxy=",
}

// The seed keeps its fixtures' real URLs (#262), so dev-safe's "no call
// leaves the machine" rests on its proxy: a fetch of a real URL (a
// Write-up's read of a seeded Article) fails at once on the closed port,
// with no DNS lookup of the Article's host. Go reads the proxy variables
// once per process, so the fetch runs in a child test process.
func TestAFetchBehindDevSafesProxyFailsOnTheMachine(t *testing.T) {
	if os.Getenv("AGREGADO_FETCH_PROXY_CHILD") == "1" {
		fetchBehindProxy(t)
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestAFetchBehindDevSafesProxyFailsOnTheMachine$", "-test.v")
	cmd.Env = append(os.Environ(), devSafeProxy...)
	cmd.Env = append(cmd.Env, "AGREGADO_FETCH_PROXY_CHILD=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("child: %v\n%s", err, out)
	}
}

func fetchBehindProxy(t *testing.T) {
	var lookups atomic.Int64
	saved := net.DefaultResolver
	net.DefaultResolver = &net.Resolver{PreferGo: true, Dial: func(context.Context, string, string) (net.Conn, error) {
		lookups.Add(1)
		return nil, errors.New("no DNS in this test")
	}}
	t.Cleanup(func() { net.DefaultResolver = saved })

	f := New(0, 0, 0, "") // as in production, checking addresses
	f.hostDelay = 0
	for _, raw := range []string{
		"https://www.dw.com/en/bundestag-passes-heating-law/a-1001",
		"http://dispatch.example.com/p/weekly-dispatch-42",
	} {
		start := time.Now()
		_, err := f.Fetch(context.Background(), raw)
		if err == nil {
			t.Fatalf("fetch %s succeeded; want it refused by the closed proxy port", raw)
		}
		if !strings.Contains(err.Error(), "127.0.0.1:9") {
			t.Errorf("fetch %s: %v; want a refusal by the proxy on 127.0.0.1:9", raw, err)
		}
		if took := time.Since(start); took > 5*time.Second {
			t.Errorf("fetch %s took %s; want an immediate refusal", raw, took)
		}
	}
	if n := lookups.Load(); n != 0 {
		t.Errorf("%d DNS lookups; want none behind the proxy", n)
	}
}
