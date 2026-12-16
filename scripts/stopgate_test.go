// Package scripts_test drives scripts/stop-gate.sh, the Claude Code Stop
// hook (#268), with a stub PATH: each test lays out which tools exist and
// what a stub make answers, and checks what the gate does.
package scripts_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// realTools are what the gate needs besides the toolchain; each is linked
// from the host's PATH into the stub one.
var realTools = []string{"bash", "sh", "git", "cat", "xargs", "sha256sum", "cut", "mktemp", "tail", "rm", "printf", "dirname"}

type gate struct {
	t       *testing.T
	project string
	bin     string
	calls   string
}

// newGate is a project (a git repository) and a PATH holding realTools and
// the named stubs. make is a stub recording its arguments; `make -q tools`
// answers toolsExit and `make check` checkExit.
func newGate(t *testing.T, toolsExit, checkExit int, toolchain ...string) *gate {
	t.Helper()
	g := &gate{t: t, project: t.TempDir(), bin: t.TempDir()}
	g.calls = filepath.Join(t.TempDir(), "calls")
	for _, tool := range realTools {
		path, err := exec.LookPath(tool)
		if err != nil {
			t.Skipf("%s not on PATH", tool)
		}
		if err := os.Symlink(path, filepath.Join(g.bin, tool)); err != nil {
			t.Fatal(err)
		}
	}
	for _, tool := range toolchain {
		g.stub(tool, "exit 0")
	}
	g.stub("make", `echo "$*" >>"`+g.calls+`"
case "$*" in
"-q tools") exit `+strconv.Itoa(toolsExit)+` ;;
check) echo "check output"; exit `+strconv.Itoa(checkExit)+` ;;
esac
exit 0`)
	g.git("init", "-q")
	return g
}

func (g *gate) stub(name, body string) {
	g.t.Helper()
	if err := os.WriteFile(filepath.Join(g.bin, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		g.t.Fatal(err)
	}
}

func (g *gate) git(args ...string) {
	g.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = g.project
	if out, err := cmd.CombinedOutput(); err != nil {
		g.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// run runs the gate as the hook does and returns its exit code and stderr.
func (g *gate) run(projectDir string) (int, string) {
	g.t.Helper()
	script, err := filepath.Abs("stop-gate.sh")
	if err != nil {
		g.t.Fatal(err)
	}
	cmd := exec.Command(filepath.Join(g.bin, "bash"), script)
	cmd.Env = []string{"PATH=" + g.bin, "HOME=" + g.project, "TMPDIR=" + g.t.TempDir(), "CLAUDE_PROJECT_DIR=" + projectDir}
	cmd.Stdin = strings.NewReader(`{"hook_event_name":"Stop"}`)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err = cmd.Run()
	if exit, ok := err.(*exec.ExitError); ok {
		return exit.ExitCode(), stderr.String()
	}
	if err != nil {
		g.t.Fatal(err)
	}
	return 0, stderr.String()
}

func (g *gate) madeCalls() []string {
	b, err := os.ReadFile(g.calls)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		g.t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

var toolchain = []string{"go", "gofmt", "node", "npm"}

func TestTheGateSkipsWithAWarningWhenTheToolchainIsMissing(t *testing.T) {
	g := newGate(t, 0, 0, "go", "node")
	code, stderr := g.run(g.project)
	if code != 0 {
		t.Errorf("exit %d; want 0 so the turn is not blocked forever", code)
	}
	if !strings.Contains(stderr, "toolchain missing: gofmt npm") || !strings.Contains(stderr, "Stop gate skipped") {
		t.Errorf("stderr = %q; want the missing tools named and the skip said", stderr)
	}
	if calls := g.madeCalls(); calls != nil {
		t.Errorf("make ran %v; want nothing run", calls)
	}
}

func TestTheGateSkipsWithAWarningWhenTheProjectIsMissing(t *testing.T) {
	g := newGate(t, 0, 0, toolchain...)
	code, stderr := g.run(filepath.Join(g.project, "gone"))
	if code != 0 || !strings.Contains(stderr, "Stop gate skipped") {
		t.Errorf("exit %d, stderr %q; want 0 and a skip warning", code, stderr)
	}
	if calls := g.madeCalls(); calls != nil {
		t.Errorf("make ran %v", calls)
	}
}

// The first run's setup (golangci-lint built, npm ci) is `make tools`, so a
// cold worktree is told to run it instead of timing the hook out.
func TestTheGateAsksForMakeToolsBeforeTheFirstCheck(t *testing.T) {
	g := newGate(t, 1, 0, toolchain...)
	code, stderr := g.run(g.project)
	if code != 2 || !strings.Contains(stderr, "make tools") {
		t.Errorf("exit %d, stderr %q; want 2 and the ask to run make tools", code, stderr)
	}
	if calls := g.madeCalls(); len(calls) != 1 || calls[0] != "-q tools" {
		t.Errorf("make calls = %v; want only the tools question", calls)
	}
}

func TestTheGateBlocksARedCheckWithItsOutput(t *testing.T) {
	g := newGate(t, 0, 1, toolchain...)
	code, stderr := g.run(g.project)
	if code != 2 || !strings.Contains(stderr, "make check is red") || !strings.Contains(stderr, "check output") {
		t.Errorf("exit %d, stderr %q; want 2 with the check's output", code, stderr)
	}
}

// A green run is remembered for the same working tree, so the next stop
// runs nothing.
func TestAGreenCheckIsNotRepeatedForTheSameTree(t *testing.T) {
	g := newGate(t, 0, 0, toolchain...)
	if code, stderr := g.run(g.project); code != 0 {
		t.Fatalf("first run exit %d: %s", code, stderr)
	}
	if code, stderr := g.run(g.project); code != 0 {
		t.Fatalf("second run exit %d: %s", code, stderr)
	}
	if calls := g.madeCalls(); len(calls) != 2 || calls[0] != "-q tools" || calls[1] != "check" {
		t.Errorf("make calls = %v; want one tools question and one check", calls)
	}
}

// fmt-check fails, rather than passing on no output, when gofmt is missing.
func TestFmtCheckFailsWithoutGofmt(t *testing.T) {
	bin := t.TempDir()
	for _, tool := range []string{"make", "sh"} {
		path, err := exec.LookPath(tool)
		if err != nil {
			t.Skipf("%s not on PATH", tool)
		}
		if err := os.Symlink(path, filepath.Join(bin, tool)); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command(filepath.Join(bin, "make"), "-s", "fmt-check")
	cmd.Dir = ".."
	cmd.Env = []string{"PATH=" + bin}
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("make fmt-check passed without gofmt:\n%s", out)
	}
	if !strings.Contains(string(out), "gofmt") {
		t.Errorf("output %q; want it to name gofmt", out)
	}
}
