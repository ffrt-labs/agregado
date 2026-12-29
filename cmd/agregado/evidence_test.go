package main

import (
	"errors"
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
	database := []string{"DATABASE_USER=u", "DATABASE_PASSWORD=not-shown", "DATABASE_DB=d", "DATABASE_HOST=127.0.0.1", "DATABASE_PORT=1",
		"ENRICHMENT_SECRET=s", "INSTALL_ID=a81f3c5e7d9042b6950e1d3c7a2b4f68"}
	for name, c := range map[string]struct {
		env           []string
		code, install string
	}{
		"missing settings":    {nil, "app.start_failed", "unset"},
		"database is down":    {database, "database.unavailable", "a81f3c5e7d9042b6950e1d3c7a2b4f68"},
		"silent log level":    {append(database, "LOG_LEVEL=error"), "database.unavailable", "a81f3c5e7d9042b6950e1d3c7a2b4f68"},
		"install ID is no ID": {append(database, "INSTALL_ID=home"), "database.unavailable", "unset"},
	} {
		t.Run(name, func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run=^TestAFailedStartIsOneRecordAndExits$")
			cmd.Env = append([]string{"AGREGADO_TEST_BOOT=1"}, c.env...)
			out, err := cmd.Output()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 1 {
				t.Fatalf("err = %v, want status 1\n%s", err, out)
			}
			records := evidencetest.Parse(t, string(out))
			if len(records) != 1 {
				t.Fatalf("stdout:\n%s", out)
			}
			if r := records[0]; r.Code != c.code || r.Cause != "dependency" || r.Install != c.install || r.File != "cmd/agregado/main.go" || r.Func != "main" {
				t.Errorf("record = %+v", r)
			}
		})
	}
}
