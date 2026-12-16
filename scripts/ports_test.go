package scripts_test

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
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

// dev-safe refuses a taken database port before it starts anything, unless
// the port is its own database's from an earlier run (the database stays up
// between runs). docker is a stub: it records its calls and publishes the
// dev-safe database on ownPort.
func TestDevSafeRefusesATakenDatabasePort(t *testing.T) {
	taken := listen(t)
	for name, tc := range map[string]struct {
		ownPort  string
		wantExit bool
	}{
		"taken by something else": {ownPort: "", wantExit: true},
		"its own database":        {ownPort: taken, wantExit: false},
	} {
		t.Run(name, func(t *testing.T) {
			bin := t.TempDir()
			calls := filepath.Join(t.TempDir(), "calls")
			published := ""
			if tc.ownPort != "" {
				published = "0.0.0.0:" + tc.ownPort
			}
			// The stub answers `compose ... port db 5432` and fails anything
			// else, so the script stops right after its port checks.
			stub := `#!/bin/sh
echo "$*" >>"` + calls + `"
case "$*" in
*" port db 5432") [ -n "` + published + `" ] && echo "` + published + `"; exit 0 ;;
esac
exit 3
`
			if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(stub), 0o755); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("bash", "dev-safe.sh")
			cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"),
				"DEV_SAFE_HTTP_PORT="+freePort(t), "DEV_SAFE_DB_PORT="+taken, "DEV_SAFE_PROJECT=agregado-test")
			out, err := cmd.CombinedOutput()
			refused := strings.Contains(string(out), "dev-safe: port "+taken+" is taken")
			if tc.wantExit && (err == nil || !refused) {
				t.Errorf("err %v, output %q; want the taken database port refused", err, out)
			}
			if !tc.wantExit && refused {
				t.Errorf("its own database's port was refused: %q", out)
			}
			b, _ := os.ReadFile(calls)
			if tc.wantExit && strings.Contains(string(b), " up ") {
				t.Errorf("docker calls %q; want no database started before the port checks", b)
			}
		})
	}
}
