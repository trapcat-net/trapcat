package store

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

func openRaw(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func userVersion(t *testing.T, db *sql.DB) int {
	t.Helper()
	var v int
	if err := db.QueryRow("PRAGMA user_version").Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestMigrateAppliesEachStepOnce(t *testing.T) {
	db := openRaw(t)
	steps := []string{
		"CREATE TABLE a (x INTEGER)",
		"CREATE TABLE b (y INTEGER)",
	}
	if err := migrate(ctx, db, steps[:1]); err != nil {
		t.Fatal(err)
	}
	if v := userVersion(t, db); v != 1 {
		t.Fatalf("version = %d, want 1", v)
	}
	// Running again with a new step applies only the new step;
	// re-running step 1 would fail because table a exists.
	if err := migrate(ctx, db, steps); err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, db, steps); err != nil {
		t.Fatalf("migrate should be idempotent: %v", err)
	}
	if v := userVersion(t, db); v != 2 {
		t.Fatalf("version = %d, want 2", v)
	}
}

func TestMigrateRollsBackFailedStep(t *testing.T) {
	db := openRaw(t)
	err := migrate(ctx, db, []string{"CREATE TABLE a (x INTEGER)", "NOT VALID SQL"})
	if err == nil || !strings.Contains(err.Error(), "migration 2") {
		t.Fatalf("want an error for migration 2, got %v", err)
	}
	if v := userVersion(t, db); v != 1 {
		t.Fatalf("failed step must not bump the version, got %d", v)
	}
}

func TestMigrateRefusesNewerSchema(t *testing.T) {
	db := openRaw(t)
	if _, err := db.Exec("PRAGMA user_version = 99"); err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, db, migrations); err == nil || !strings.Contains(err.Error(), "newer") {
		t.Fatalf("want a 'newer schema' error, got %v", err)
	}
}
