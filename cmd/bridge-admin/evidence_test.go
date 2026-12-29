package main

import (
	"errors"
	"net"
	"os"
	"os/exec"
	"testing"

	"github.com/felipeafreitas/agregado/internal/evidence/evidencetest"
)

// The boot is run for real, as this test's binary started again.
func TestAFailedStartIsOneRecordAndExits(t *testing.T) {
	if os.Getenv("AGREGADO_TEST_BOOT") != "" {
		main()
		return
	}
	taken, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	_, port, _ := net.SplitHostPort(taken.Addr().String())
	settings := []string{"HTTP_PORT=" + port}
	for _, name := range []string{"BRIDGE_R2_BUCKET", "BRIDGE_ADMIN_R2_ACCESS_KEY_ID", "BRIDGE_ADMIN_R2_SECRET_ACCESS_KEY", "BRIDGE_ADMIN_RESEND_API_KEY",
		"CLOUDFLARE_ACCOUNT_ID", "BRIDGE_ADMIN_CF_API_TOKEN", "BRIDGE_D1_DATABASE_ID", "BRIDGE_ORIGIN", "BRIDGE_RECEIVING_DOMAIN",
		"MINIFLUX_URL", "BRIDGE_ADMIN_MINIFLUX_API_KEY"} {
		settings = append(settings, name+"=x")
	}
	for name, env := range map[string][]string{"missing settings": nil, "port is taken": settings} {
		t.Run(name, func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run=^TestAFailedStartIsOneRecordAndExits$")
			cmd.Env = append([]string{"AGREGADO_TEST_BOOT=1"}, env...)
			out, err := cmd.Output()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 1 {
				t.Fatalf("err = %v, want status 1\n%s", err, out)
			}
			records := evidencetest.Parse(t, string(out))
			if len(records) != 1 {
				t.Fatalf("stdout:\n%s", out)
			}
			if r := records[0]; r.Code != "app.start_failed" || r.Cause != "dependency" || r.File != "cmd/bridge-admin/main.go" || r.Func != "main" {
				t.Errorf("record = %+v", r)
			}
		})
	}
}
