//go:build integration

// The integration tier (ADR-0016): the repository SQL and the migrations
// against a real pgvector/Postgres 16 in a throwaway container. Run with
// `make test-integration`; needs Docker. Plain `go test ./...` never builds
// these files.
package storage

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/felipeafreitas/agregado/internal/config"
)

// The image docker-compose.yml runs, so the tier tests the Postgres and
// pgvector that production has.
const postgresImage = "pgvector/pgvector:pg16"

// template is a database with every migration applied. Each test gets a
// copy of it (CREATE DATABASE ... TEMPLATE), so tests share no rows.
const template = "agregado_template"

var server config.Database

func TestMain(m *testing.M) {
	os.Exit(run(m))
}

func run(m *testing.M) int {
	ctx := context.Background()
	container, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image:        postgresImage,
			ExposedPorts: []string{"5432/tcp"},
			Env: map[string]string{
				"POSTGRES_USER":     "agregado",
				"POSTGRES_PASSWORD": "agregado",
				"POSTGRES_DB":       "postgres",
			},
			// The entrypoint starts Postgres twice (init, then for real).
			WaitingFor: wait.ForAll(
				wait.ForLog("database system is ready to accept connections").WithOccurrence(2),
				wait.ForListeningPort("5432/tcp"),
			).WithDeadline(2 * time.Minute),
		},
		Started: true,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "start postgres container:", err)
		return 1
	}
	defer func() {
		if err := testcontainers.TerminateContainer(container); err != nil {
			fmt.Fprintln(os.Stderr, "terminate postgres container:", err)
		}
	}()
	host, err := container.Host(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	port, err := container.MappedPort(ctx, "5432/tcp")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	server = config.Database{Host: host, Port: port.Port(), User: "agregado", Password: "agregado", Name: "postgres"}

	if err := createTemplate(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "migrate template database:", err)
		return 1
	}
	return m.Run()
}

func createTemplate(ctx context.Context) error {
	if err := admin(ctx, `CREATE DATABASE `+template); err != nil {
		return err
	}
	conn, err := connect(ctx, template)
	if err != nil {
		return err
	}
	defer conn.Close(ctx)
	for _, m := range migrations() {
		if err := m.apply(ctx, conn, "up"); err != nil {
			return err
		}
	}
	return nil
}

func connect(ctx context.Context, name string) (*pgx.Conn, error) {
	return pgx.Connect(ctx, fmt.Sprintf("postgres://%s:%s@%s:%s/%s", server.User, server.Password, server.Host, server.Port, name))
}

// admin runs one statement on the server's maintenance database.
func admin(ctx context.Context, sql string) error {
	conn, err := connect(ctx, "postgres")
	if err != nil {
		return err
	}
	defer conn.Close(ctx)
	_, err = conn.Exec(ctx, sql)
	return err
}

var databases atomic.Int64

// emptyDatabase is a new database with no migration applied.
func emptyDatabase(t *testing.T) string {
	t.Helper()
	return newDatabase(t, "template0")
}

func newDatabase(t *testing.T, from string) string {
	t.Helper()
	name := fmt.Sprintf("test_%d", databases.Add(1))
	if err := admin(context.Background(), fmt.Sprintf(`CREATE DATABASE %s TEMPLATE %s`, name, from)); err != nil {
		t.Fatalf("create database: %v", err)
	}
	return name
}

// migratedDB is a *DB on a fresh database at the newest migration.
func migratedDB(t *testing.T) *DB {
	t.Helper()
	cfg := server
	cfg.Name = newDatabase(t, template)
	db, err := NewDB(context.Background(), cfg)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// exec runs fixture SQL on db, failing the test on error.
func exec(t *testing.T, db *DB, sql string, args ...any) {
	t.Helper()
	if _, err := db.pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("fixture %q: %v", sql, err)
	}
}

// migration is one numbered pair of files in migrations/, as golang-migrate
// (`make migrate-up`) reads them.
type migration struct {
	version string
	dir     string
}

func migrations() []migration {
	dir := filepath.Join("..", "..", "migrations")
	ups, _ := filepath.Glob(filepath.Join(dir, "*.up.sql"))
	sort.Strings(ups)
	out := make([]migration, 0, len(ups))
	for _, up := range ups {
		out = append(out, migration{version: strings.TrimSuffix(filepath.Base(up), ".up.sql"), dir: dir})
	}
	return out
}

// apply runs the migration's up or down file as one multi-statement simple
// query, which is how golang-migrate's postgres driver runs it: the
// statements share one implicit transaction.
func (m migration) apply(ctx context.Context, conn *pgx.Conn, direction string) error {
	sql, err := os.ReadFile(filepath.Join(m.dir, m.version+"."+direction+".sql"))
	if err != nil {
		return err
	}
	if _, err := conn.Exec(ctx, string(sql)); err != nil {
		return fmt.Errorf("%s %s: %w", m.version, direction, err)
	}
	return nil
}
