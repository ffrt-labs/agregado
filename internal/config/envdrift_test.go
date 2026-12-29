package config

// Env drift (#269): every variable Load and LoadBridgeAdmin read must reach
// the containers (compose), the deploy (deploy.yml) and the docs
// (.env.example), and none of those may pass a variable the config no
// longer reads. DB-free: it reads the struct tags and the three files.

import (
	"bufio"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

const repoRoot = "../.."

// notInContainer are variables Config reads that the agregado container
// deliberately does not get.
var notInContainer = map[string]string{
	"DATABASE_PORT":    "compose fixes it: the container reaches db:5432 on the compose network",
	"KARAKEEP_ADDRESS": "read only by cmd/migrate-ownership, run by hand outside compose",
	"KARAKEEP_API_KEY": "read only by cmd/migrate-ownership, run by hand outside compose",
	"KARAKEEP_TIMEOUT": "read only by cmd/migrate-ownership, run by hand outside compose",
	"DEV_SAFE":         "marks a throwaway dev instance the seed may post to; production must never pass it",
}

// envVars lists the env tag names of a config struct, embedded and nested
// structs included.
func envVars(t reflect.Type) []string {
	var names []string
	for i := range t.NumField() {
		f := t.Field(i)
		if tag, ok := f.Tag.Lookup("env"); ok {
			names = append(names, strings.Split(tag, ",")[0])
			continue
		}
		if f.Type.Kind() == reflect.Struct {
			names = append(names, envVars(f.Type)...)
		}
	}
	sort.Strings(names)
	return slices.Compact(names)
}

func without(names []string, skip map[string]string) []string {
	return slices.DeleteFunc(slices.Clone(names), func(n string) bool { _, ok := skip[n]; return ok })
}

func union(lists ...[]string) []string {
	var all []string
	for _, l := range lists {
		all = append(all, l...)
	}
	sort.Strings(all)
	return slices.Compact(all)
}

func keys[V any](m map[string]V) []string {
	names := make([]string, 0, len(m))
	for k := range m {
		names = append(names, k)
	}
	sort.Strings(names)
	return names
}

// assertSameVars reports variables the config reads that a file misses, and
// variables the file passes that the config no longer reads.
func assertSameVars(t *testing.T, file string, want, got []string) {
	t.Helper()
	for _, n := range want {
		if !slices.Contains(got, n) {
			t.Errorf("%s: missing %s, which the config reads", file, n)
		}
	}
	for _, n := range got {
		if !slices.Contains(want, n) {
			t.Errorf("%s: passes %s, which the config does not read", file, n)
		}
	}
}

func readYAML(t *testing.T, path string, v any) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(repoRoot, path))
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(b, v); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}

func composeServiceEnv(t *testing.T, service string) []string {
	t.Helper()
	var compose struct {
		Services map[string]struct {
			Environment yaml.Node `yaml:"environment"`
		} `yaml:"services"`
	}
	readYAML(t, "docker-compose.yml", &compose)
	svc, ok := compose.Services[service]
	if !ok {
		t.Fatalf("docker-compose.yml: no %s service", service)
	}
	var env map[string]string
	if err := svc.Environment.Decode(&env); err != nil {
		t.Fatalf("docker-compose.yml %s: environment must be a map: %v", service, err)
	}
	return keys(env)
}

func TestEnvDrift_ComposeAgregadoPassesWhatConfigReads(t *testing.T) {
	want := without(envVars(reflect.TypeFor[Config]()), notInContainer)
	assertSameVars(t, "docker-compose.yml agregado", want, composeServiceEnv(t, "agregado"))
}

func TestEnvDrift_ComposeBridgeAdminPassesWhatItsConfigReads(t *testing.T) {
	want := envVars(reflect.TypeFor[BridgeAdmin]())
	assertSameVars(t, "docker-compose.yml bridge-admin", want, composeServiceEnv(t, "bridge-admin"))
}

// notDeployed are variables a config reads that deploy.yml does not supply.
var notDeployed = map[string]string{
	"KARAKEEP_ADDRESS": notInContainer["KARAKEEP_ADDRESS"],
	"KARAKEEP_API_KEY": notInContainer["KARAKEEP_API_KEY"],
	"KARAKEEP_TIMEOUT": notInContainer["KARAKEEP_TIMEOUT"],
	"DEV_SAFE":         notInContainer["DEV_SAFE"],
}

// The deploy's env block feeds compose, so it carries what both services
// read (and the db service's DATABASE_* credentials, which Config reads too).
func TestEnvDrift_DeployPassesWhatTheConfigsRead(t *testing.T) {
	want := without(union(envVars(reflect.TypeFor[Config]()), envVars(reflect.TypeFor[BridgeAdmin]())), notDeployed)
	var deploy struct {
		Env map[string]string `yaml:"env"`
	}
	readYAML(t, ".github/workflows/deploy.yml", &deploy)
	assertSameVars(t, "deploy.yml env", want, keys(deploy.Env))
}

// COMMIT is a build argument, not config, so the tests above miss it. A break
// anywhere on its way in is silent (the linker ignores an unknown -X symbol),
// so follow it: deploy.yml's checkout ref, both compose builds, the Dockerfile.
func TestDeployBuildsBothAppsWithTheCommitItChecksOut(t *testing.T) {
	var deploy struct {
		Jobs map[string]struct {
			Steps []struct {
				Name string            `yaml:"name"`
				With map[string]string `yaml:"with"`
				Env  map[string]string `yaml:"env"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	readYAML(t, ".github/workflows/deploy.yml", &deploy)
	var ref, commit string
	for _, s := range deploy.Jobs["deploy"].Steps {
		switch s.Name {
		case "Checkout":
			ref = s.With["ref"]
		case "Build images":
			commit = s.Env["COMMIT"]
		}
	}
	if ref == "" || commit != ref {
		t.Errorf("deploy.yml: builds with COMMIT %q but checks out %q", commit, ref)
	}

	var compose struct {
		Services map[string]struct {
			Build struct {
				Args map[string]string `yaml:"args"`
			} `yaml:"build"`
		} `yaml:"services"`
	}
	readYAML(t, "docker-compose.yml", &compose)
	for _, service := range []string{"agregado", "bridge-admin"} {
		if got := compose.Services[service].Build.Args["COMMIT"]; got != "${COMMIT:-}" {
			t.Errorf("docker-compose.yml %s: build arg COMMIT = %q", service, got)
		}
	}

	dockerfile, err := os.ReadFile(filepath.Join(repoRoot, "Dockerfile"))
	if err != nil {
		t.Fatal(err)
	}
	const flag = "-X github.com/felipeafreitas/agregado/internal/provenance.commit=${COMMIT}"
	if !strings.Contains(string(dockerfile), flag) {
		t.Errorf("Dockerfile: go build lacks %q", flag)
	}
}

// notConfig are variables .env.example documents for a reader other than
// internal/config.
var notConfig = []string{
	"SEED_BASE_URL",  // cmd/seed (internal/seed)
	"POSTGRESQL_URL", // the Makefile's migrate-up / migrate-down
}

func TestEnvDrift_EnvExampleListsWhatTheConfigsRead(t *testing.T) {
	want := union(envVars(reflect.TypeFor[Config]()), envVars(reflect.TypeFor[BridgeAdmin]()), notConfig)
	assertSameVars(t, ".env.example", want, readEnvFile(t, ".env.example"))
}

// dev-safe.env (#272) is sourced over an exported .env, so it must set every
// variable Agregado and the seed read, blanks included: one it missed would
// be filled from a real .env (a key, a prod database, Langfuse).
func TestEnvDrift_DevSafeEnvSetsEveryVariableAgregadoReads(t *testing.T) {
	want := union(envVars(reflect.TypeFor[Config]()), []string{"SEED_BASE_URL"})
	assertSameVars(t, "dev-safe.env", want, readEnvFile(t, "dev-safe.env"))
}

// readEnvFile lists the variable names of a NAME=value file, comments and
// blank lines skipped.
func readEnvFile(t *testing.T, path string) []string {
	t.Helper()
	f, err := os.Open(filepath.Join(repoRoot, path))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	var got []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, _, ok := strings.Cut(line, "=")
		if !ok {
			t.Fatalf("%s: not NAME=value: %q", path, line)
		}
		got = append(got, name)
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return got
}
