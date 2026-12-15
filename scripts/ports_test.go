package scripts_test

import (
	"net"
	"os/exec"
	"strconv"
	"strings"
	"testing"
)

// listen holds a loopback port for the test and returns it.
func listen(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return strconv.Itoa(l.Addr().(*net.TCPAddr).Port)
}

// freePort is a loopback port nothing listens on.
func freePort(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := strconv.Itoa(l.Addr().(*net.TCPAddr).Port)
	l.Close()
	return port
}

// ports runs a snippet with scripts/lib/ports.sh sourced and returns its exit
// code and stderr.
func ports(t *testing.T, snippet string) (int, string) {
	t.Helper()
	cmd := exec.Command("bash", "-c", `. lib/ports.sh; `+snippet)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	err := cmd.Run()
	if exit, ok := err.(*exec.ExitError); ok {
		return exit.ExitCode(), stderr.String()
	}
	if err != nil {
		t.Fatal(err)
	}
	return 0, stderr.String()
}

func TestATakenPortIsRefusedAndAFreeOneIsNot(t *testing.T) {
	taken, free := listen(t), freePort(t)
	if code, stderr := ports(t, `refuse_taken_ports e2e "E2E_HTTP_PORT / E2E_DB_PORT" `+free+` `+taken); code != 1 ||
		!strings.Contains(stderr, "e2e: port "+taken+" is taken; set E2E_HTTP_PORT / E2E_DB_PORT") {
		t.Errorf("taken: exit %d, stderr %q", code, stderr)
	}
	if code, stderr := ports(t, `refuse_taken_ports e2e "E2E_HTTP_PORT" `+free); code != 0 {
		t.Errorf("free: exit %d, stderr %q", code, stderr)
	}
	if code, _ := ports(t, `port_in_use `+taken); code != 0 {
		t.Errorf("port_in_use %s = %d; want true", taken, code)
	}
	if code, _ := ports(t, `port_in_use `+free); code == 0 {
		t.Errorf("port_in_use %s is true; want false", free)
	}
}

func TestTheProductionPortsAreRefused(t *testing.T) {
	for _, p := range []string{"8080", "5432"} {
		if code, stderr := ports(t, `refuse_production_ports e2e "E2E_HTTP_PORT / E2E_DB_PORT" 18080 `+p); code != 1 ||
			!strings.Contains(stderr, "e2e: refusing port "+p+", the production Agregado's") {
			t.Errorf("%s: exit %d, stderr %q", p, code, stderr)
		}
	}
	if code, stderr := ports(t, `refuse_production_ports e2e "E2E_HTTP_PORT" 18080 15432`); code != 0 {
		t.Errorf("non-production ports: exit %d, stderr %q", code, stderr)
	}
}
