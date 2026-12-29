// Package evidencetest captures the log lines a test causes and holds them to
// the Evidence format (evidence/v1) and to docs/evidence.json.
package evidencetest

import (
	"bufio"
	"bytes"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// Record is one parsed Evidence line. Line is all of it, the fields beside
// the group included.
type Record struct {
	Kind, Surface, Code, Cause, Op, File, Func string
	ID, App, Version, Install                  string
	Msg, Err                                   string
	Line                                       map[string]any
}

// Log is what was logged since Capture.
type Log struct {
	t   testing.TB
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *Log) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

// String is everything logged, as written.
func (l *Log) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

// Capture sends the process's log to the returned Log until the test ends,
// at level INFO unless another is given, and then checks every line in it
// (Records). The default logger is global, so such a test is not parallel.
func Capture(t testing.TB, level ...slog.Level) *Log {
	t.Helper()
	l := &Log{t: t}
	options := &slog.HandlerOptions{Level: slog.LevelInfo}
	if len(level) > 0 {
		options.Level = level[0]
	}
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(l, options)))
	t.Cleanup(func() {
		slog.SetDefault(before)
		l.Records()
	})
	return l
}

// Records are the Evidence records so far. It fails the test for a line that
// breaks the format: one that isn't JSON, is too long or doesn't fit the
// schema, a code or op that isn't published, or an ERROR without a record.
func (l *Log) Records() []Record {
	l.t.Helper()
	return Parse(l.t, l.String())
}

// Errors are the error records so far.
func (l *Log) Errors() []Record { l.t.Helper(); return ofKind(l.Records(), "error") }

// Heartbeats are the heartbeats so far.
func (l *Log) Heartbeats() []Record { l.t.Helper(); return ofKind(l.Records(), "heartbeat") }

// OneError is the only error record so far. It fails the test when there is
// none or more than one: one failure is one record.
func (l *Log) OneError() Record {
	l.t.Helper()
	errors := l.Errors()
	if len(errors) != 1 {
		l.t.Fatalf("%d error records, want 1:\n%s", len(errors), l)
	}
	return errors[0]
}

func ofKind(all []Record, kind string) []Record {
	var out []Record
	for _, r := range all {
		if r.Kind == kind {
			out = append(out, r)
		}
	}
	return out
}

// maxLine is the format's limit; Docker splits a longer line.
const maxLine = 16 << 10

// Parse reads and checks lines of stdout (Records).
func Parse(t testing.TB, output string) []Record {
	t.Helper()
	published, schema := Published(t), Schema(t, "record.schema.json")
	var out []Record
	lines := bufio.NewScanner(strings.NewReader(output))
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		raw := lines.Text()
		if len(raw) > maxLine {
			t.Errorf("a line of %d bytes, over %d", len(raw), maxLine)
		}
		var line map[string]any
		if err := json.Unmarshal([]byte(raw), &line); err != nil {
			t.Errorf("not a JSON line: %v\n%s", err, raw)
			continue
		}
		group, ok := line["evidence"].(map[string]any)
		if !ok {
			if line["level"] == slog.LevelError.String() {
				t.Errorf("an ERROR line without a record:\n%s", raw)
			}
			continue
		}
		if err := schema.Validate(line); err != nil {
			t.Errorf("breaks the format: %v\n%s", err, raw)
		}
		text := func(from map[string]any, key string) string { s, _ := from[key].(string); return s }
		r := Record{
			Kind: text(group, "kind"), Surface: text(group, "surface"), Code: text(group, "code"), Cause: text(group, "cause"),
			Op: text(group, "op"), File: text(group, "file"), Func: text(group, "func"),
			ID: text(group, "id"), App: text(group, "app"), Version: text(group, "version"), Install: text(group, "install"),
			Msg: text(line, "msg"), Err: text(line, "err"), Line: line,
		}
		if _, ok := published.Codes[r.Code]; r.Code != "" && !ok {
			t.Errorf("docs/evidence.json does not list the code %q", r.Code)
		}
		if _, ok := published.Ops[r.Op]; r.Op != "" && !ok {
			t.Errorf("docs/evidence.json does not list the op %q", r.Op)
		}
		for field := range group {
			if !published.Has(field) {
				t.Errorf("docs/evidence.json does not list the field %q", field)
			}
		}
		out = append(out, r)
	}
	return out
}

// List is docs/evidence.json.
type List struct {
	App        string
	Codes, Ops map[string]string
	Fields     []string
}

// Has reports whether the app says it can write the group's field.
func (l List) Has(field string) bool {
	for _, f := range l.Fields {
		if f == field {
			return true
		}
	}
	return false
}

// Published reads docs/evidence.json.
func Published(t testing.TB) List {
	t.Helper()
	var list List
	if err := json.Unmarshal(ReadFile(t, "docs/evidence.json"), &list); err != nil {
		t.Fatal(err)
	}
	return list
}

// Schema compiles one of evidence/v1's schemas.
func Schema(t testing.TB, name string) *jsonschema.Schema {
	t.Helper()
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(ReadFile(t, "evidence/v1/"+name)))
	if err != nil {
		t.Fatal(err)
	}
	compiler := jsonschema.NewCompiler()
	if err := compiler.AddResource(name, doc); err != nil {
		t.Fatal(err)
	}
	schema, err := compiler.Compile(name)
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

// ReadFile reads a file by its path from the repository's root.
func ReadFile(t testing.TB, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(Root(t), filepath.FromSlash(path)))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// Root is the directory of go.mod, found upwards from the test's.
func Root(t testing.TB) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		if filepath.Dir(dir) == dir {
			t.Fatal("no go.mod above the working directory")
		}
		dir = filepath.Dir(dir)
	}
}
