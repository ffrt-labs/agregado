package evidence

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/felipeafreitas/agregado/internal/evidence/evidencetest"
)

// The format's own examples, so that a record passing in these tests means
// what the format means by it: the validator accepts and rejects the same.
func TestTheValidatorAgreesWithTheFormatsExamples(t *testing.T) {
	v1 := filepath.Join(evidencetest.Root(t), "evidence", "v1")
	for schema, dirs := range map[string]map[string]bool{
		"record.schema.json":     {"record/valid": true, "record/invalid": false},
		"app.schema.json":        {"app/valid": true, "app/invalid": false},
		"heartbeats.schema.json": {"heartbeats/invalid": false},
	} {
		compiled := evidencetest.Schema(t, schema)
		for dir, valid := range dirs {
			files, _ := filepath.Glob(filepath.Join(v1, "examples", dir, "*.json"))
			if len(files) == 0 {
				t.Errorf("no examples in %s", dir)
			}
			for _, file := range files {
				data, err := os.ReadFile(file)
				if err != nil {
					t.Fatal(err)
				}
				doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
				if err != nil {
					t.Fatal(err)
				}
				if err := compiled.Validate(doc); (err == nil) != valid {
					t.Errorf("%s/%s: valid = %v, want %v (%v)", dir, filepath.Base(file), err == nil, valid, err)
				}
			}
		}
	}
}

func TestThePublishedListFitsTheFormatAndNamesEveryCodeAndOp(t *testing.T) {
	var doc any
	if err := json.Unmarshal(evidencetest.ReadFile(t, "docs/evidence.json"), &doc); err != nil {
		t.Fatal(err)
	}
	if err := evidencetest.Schema(t, "app.schema.json").Validate(doc); err != nil {
		t.Errorf("docs/evidence.json breaks the format: %v", err)
	}
	list := evidencetest.Published(t)
	if list.App != app {
		t.Errorf("docs/evidence.json is for %q, the records for %q", list.App, app)
	}
	for _, c := range codes {
		if list.Codes[c.name] == "" {
			t.Errorf("docs/evidence.json lacks the code %q", c)
		}
	}
	for _, o := range ops {
		if list.Ops[o.name] == "" {
			t.Errorf("docs/evidence.json lacks the op %q", o)
		}
	}
}

// The format's table, plus what Go 1.25 also writes.
func TestFuncNames(t *testing.T) {
	const pkg = "example.com/bookshelf/internal/shelf."
	for name, want := range map[string]string{
		pkg + "sortBooks":                                 "sortBooks",
		pkg + "(*App).show":                               "App.show",
		pkg + "(*App).show.func1":                         "App.show",
		pkg + "(*App).show.(*App).show.func1.func3":       "App.show",
		pkg + "(*Cache[...]).Get":                         "Cache.Get",
		pkg + "Map[...]":                                  "Map",
		pkg + "init.0":                                    "init",
		pkg + "init.func2":                                "init",
		pkg + "Shelf.Len":                                 "Shelf.Len",
		pkg + "(*App).show-fm":                            "App.show",
		pkg + "(*App).show.gowrap1":                       "App.show",
		pkg + "(*App).show.deferwrap2":                    "App.show",
		pkg + "(*App).show.func1.2":                       "App.show",
		pkg + "glob..func1":                               "", // a closure in no function
		"main.main.func1":                                 "main",
		"example.com/a/b.Of[...].func1":                   "Of",
		"example.com/bookshelf/internal/shelf.func1.func": "",
	} {
		if got := funcName(name); got != want {
			t.Errorf("funcName(%q) = %q, want %q", name, got, want)
		}
	}
}
