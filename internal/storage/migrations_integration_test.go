//go:build integration

package storage

import (
	"context"
	"testing"
)

// Each migration's down undoes its up exactly: up, down and up again in a
// row succeeds for every step, on a database holding every earlier one.
func TestEveryMigrationGoesUpDownAndUpAgain(t *testing.T) {
	ctx := context.Background()
	conn, err := connect(ctx, emptyDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	for _, m := range migrations() {
		for _, direction := range []string{"up", "down", "up"} {
			if err := m.apply(ctx, conn, direction); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// Rolling every migration back leaves an empty schema, and the full chain
// then applies again from nothing.
func TestAllMigrationsRollBackToAnEmptySchemaAndReapply(t *testing.T) {
	ctx := context.Background()
	conn, err := connect(ctx, emptyDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	all := migrations()
	if len(all) == 0 {
		t.Fatal("no migrations found")
	}
	for _, m := range all {
		if err := m.apply(ctx, conn, "up"); err != nil {
			t.Fatal(err)
		}
	}
	for i := len(all) - 1; i >= 0; i-- {
		if err := all[i].apply(ctx, conn, "down"); err != nil {
			t.Fatal(err)
		}
	}
	var left []string
	rows, err := conn.Query(ctx, `
		SELECT c.relkind::text || ' ' || c.relname FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'public'
		UNION ALL
		SELECT 'function ' || p.proname FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
		WHERE n.nspname = 'public'
		UNION ALL
		SELECT 'extension ' || extname FROM pg_extension WHERE extname <> 'plpgsql'`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		left = append(left, s)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(left) > 0 {
		t.Errorf("after rolling everything back, the schema still has %v", left)
	}
	for _, m := range all {
		if err := m.apply(ctx, conn, "up"); err != nil {
			t.Fatal(err)
		}
	}
}
