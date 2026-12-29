package logging

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// skipDirs are trees that aren't Go we own: the Cloudflare worker's npm tree,
// the build output, and fixture files that are never compiled into the module.
var skipDirs = map[string]bool{
	"node_modules": true,
	"bin":          true,
	".git":         true,
	"testdata":     true,
}

// operatorTools are the one-shot commands whose stdout is a report a human
// reads at a terminal, not a log stream a collector parses. The sweep's
// producer contract (ADR-0003: "structured JSON on stdout, nothing more")
// is about the long-running service; rendering a 20-line comparison table as
// slog records would make it unreadable and serve nobody.
//
// This list is deliberately explicit rather than a `cmd/` wildcard:
// cmd/agregado is the service, and it stays covered.
var operatorTools = map[string]bool{
	"cmd/migrate-ownership/main.go":     true,
	"cmd/seed-langfuse-prompts/main.go": true,
	"cmd/digest-preview/main.go":        true, // stdout is the rendered email
	"cmd/story-check/main.go":           true, // stdout is a PASS/FAIL report
}

// moduleRoot walks up from the working directory to the directory holding
// go.mod. Found rather than hardcoded as "../..": a relative depth encodes
// where this file happens to live, so moving the package would silently
// shrink what gets scanned instead of failing.
func moduleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("no go.mod found above the working directory")
		}
		dir = parent
	}
}

// TestNoUnstructuredLogging is Phase 22's "no remaining fmt.Print*/log.Print*
// calls, verified via grep" acceptance criterion turned into a test, so the
// sweep can't quietly rot back. It parses every non-test .go file in the module
// and fails on any call into the stdlib `log` package or `fmt.Print*`, plus the
// `print`/`println` builtins.
//
// Test files are exempt: a t.Log-adjacent fmt.Printf in a test never reaches the
// collector, and pinning test diagnostics is not what the criterion is about.
func TestNoUnstructuredLogging(t *testing.T) {
	fset := token.NewFileSet()
	root := moduleRoot(t)
	var violations []string

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if skipDirs[d.Name()] {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if operatorTools[filepath.ToSlash(relative)] {
			return nil
		}

		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			// Report and keep going: one unparseable file must not abort the
			// scan and disguise itself as a walk failure, which would leave
			// every other file silently unchecked.
			t.Errorf("parsing %s: %v", path, err)
			return nil
		}

		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			if name, bad := unstructuredCall(call); bad {
				violations = append(violations, fset.Position(call.Pos()).String()+": "+name)
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatalf("walking %s: %v", root, err)
	}

	for _, v := range violations {
		t.Errorf("unstructured logging call — use slog with a \"component\" field instead\n\t%s", v)
	}
}

// unstructuredCall reports whether a call is one of the unstructured logging
// forms the sweep removed, and what to name it in the failure. It matches on
// the source-level identifier (`log`, `fmt`) rather than resolved types, which
// is the same thing the grep in the acceptance criteria did — good enough, and
// it keeps the test free of go/types.
//
// Matching the whole `log` package rather than just `log.Print*` is what makes
// the source-level shortcut hold: the only ways to obtain a *log.Logger are
// log.New and log.Default, so a `l.Printf` this can't see by type is always
// downstream of a construction call it can see by name.
func unstructuredCall(call *ast.CallExpr) (string, bool) {
	switch fn := call.Fun.(type) {
	case *ast.Ident:
		// The print/println builtins: never shadowed in this module, and a
		// shadowed one is a call to something else that reads just as badly.
		if fn.Name == "print" || fn.Name == "println" {
			return fn.Name, true
		}
	case *ast.SelectorExpr:
		pkg, ok := fn.X.(*ast.Ident)
		if !ok {
			return "", false
		}
		switch pkg.Name {
		case "log":
			// The stdlib log package, whole. log/slog is imported as `slog`,
			// so this never catches the structured path.
			return "log." + fn.Sel.Name, true
		case "fmt":
			if strings.HasPrefix(fn.Sel.Name, "Print") {
				return "fmt." + fn.Sel.Name, true
			}
			// Fprint* is only a violation when it writes to the process
			// streams — the same unstructured output by a longer route.
			// Writing to a buffer, a response body, or a file is not logging.
			if strings.HasPrefix(fn.Sel.Name, "Fprint") && len(call.Args) > 0 && writesToProcessStream(call.Args[0]) {
				return "fmt." + fn.Sel.Name, true
			}
		}
	}
	return "", false
}

// writesToProcessStream reports whether an io.Writer argument is os.Stdout or
// os.Stderr — the two destinations that make an fmt.Fprint* call a log line
// rather than ordinary output.
func writesToProcessStream(arg ast.Expr) bool {
	sel, ok := arg.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	if !ok || pkg.Name != "os" {
		return false
	}
	return sel.Sel.Name == "Stdout" || sel.Sel.Name == "Stderr"
}

// TestOperatorToolExemptionStaysNarrow pins the exemption above to files that
// exist and are not the service. An exemption that silently outlives its file,
// or that grows to cover cmd/agregado, would reopen the whole sweep.
func TestOperatorToolExemptionStaysNarrow(t *testing.T) {
	root := moduleRoot(t)
	for path := range operatorTools {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(path))); err != nil {
			t.Errorf("exempted file no longer exists — drop it from operatorTools: %s", path)
		}
		if strings.HasPrefix(path, "cmd/agregado/") || !strings.HasPrefix(path, "cmd/") {
			t.Errorf("only one-shot commands may be exempt, not %s", path)
		}
	}
}

// errorsAllowed are the files that may log at ERROR without internal/evidence,
// or name the level.
var errorsAllowed = map[string]bool{
	"internal/evidence/evidence.go":                  true,
	"internal/evidence/panic.go":                     true,
	"internal/evidence/web.go":                       true,
	"internal/evidence/evidencetest/evidencetest.go": true,
	"internal/logging/logging.go":                    true, // reads LOG_LEVEL
	"cmd/seed/main.go":                               true, // run by hand; no collector reads it
}

// TestErrorsGoThroughEvidence: every ERROR line is a record a program can
// read (evidence/v1/README.md), and only evidence.Error writes those. chi's
// Logger and Recoverer would bring back lines that aren't JSON.
func TestErrorsGoThroughEvidence(t *testing.T) {
	banned := map[string]string{
		"slog.Error": "evidence.Error", "slog.ErrorContext": "evidence.Error", "slog.LevelError": "evidence.Error",
		"middleware.Logger": "logging.Access", "middleware.Recoverer": "evidence.Recover",
	}
	root, fset := moduleRoot(t), token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && skipDirs[d.Name()] {
			return fs.SkipDir
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") || errorsAllowed[filepath.ToSlash(relative)] {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok {
				if pkg, ok := sel.X.(*ast.Ident); ok {
					if instead := banned[pkg.Name+"."+sel.Sel.Name]; instead != "" {
						t.Errorf("%s: %s.%s; use %s", fset.Position(n.Pos()), pkg.Name, sel.Sel.Name, instead)
					}
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
