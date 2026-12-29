package store

import (
	"database/sql"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
	steps := []step{
		stmt("CREATE TABLE a (x INTEGER)"),
		stmt("CREATE TABLE b (y INTEGER)"),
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
	err := migrate(ctx, db, []step{stmt("CREATE TABLE a (x INTEGER)"), stmt("NOT VALID SQL")})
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

func TestMigrateMergesIPv6Bans(t *testing.T) {
	db := openRaw(t)
	if err := migrate(ctx, db, migrations[:3]); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Hour).UnixNano()
	if _, err := db.Exec(`
		INSERT INTO bans (ip, reason, created, expires) VALUES
			('203.0.113.7', 'v4', 1, NULL),
			('2001:db8:1:2::a', 'old, forever', 1, NULL),
			('2001:db8:1:2::b', 'new, for an hour', 2, ?),
			('2001:db8:1:2::c', 'expired', 3, 4),
			('2001:db8:1:3::a', 'neighbor', 1, ?);
		INSERT INTO ban_identities (ip, kind, value) VALUES
			('2001:db8:1:2::a', 'name', 'Tom'), ('2001:db8:1:2::b', 'name', 'Tom'),
			('2001:db8:1:2::b', 'client_id', 'hash'), ('2001:db8:1:2::c', 'name', 'Gone')`, later, later); err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, db, migrations); err != nil {
		t.Fatal(err)
	}
	s := &SQLite{db: db, reads: db, now: time.Now}
	if bans, err := s.Bans(ctx); err != nil || len(bans) != 3 {
		t.Fatalf("got %+v %v, want 3 bans", bans, err)
	}
	b, err := s.Ban(ctx, netip.MustParseAddr("2001:db8:1:2:ffff::1"))
	if err != nil {
		t.Fatal(err)
	}
	if b.Range() != "2001:db8:1:2::/64" || b.Reason != "new, for an hour" || !b.Expires.IsZero() ||
		len(b.Names) != 1 || b.Names[0] != "Tom" || len(b.ClientIDs) != 1 {
		t.Fatalf("merged ban: %+v", b)
	}
	if b, err := s.Ban(ctx, netip.MustParseAddr("2001:db8:1:3::b")); err != nil || b.Expires.UnixNano() != later {
		t.Fatalf("neighbor: %+v %v", b, err)
	}
}

// The agent and the firewall are two programs that start together. Two
// connections stand in for them here.
func TestOpenTogether(t *testing.T) {
	for range 10 {
		path := filepath.Join(t.TempDir(), "trapcat.db")
		errs := make(chan error)
		for range 4 {
			go func() {
				s, err := OpenSQLite(ctx, path)
				if err == nil {
					err = s.Close()
				}
				errs <- err
			}()
		}
		for range 4 {
			if err := <-errs; err != nil {
				t.Error(err)
			}
		}
	}
}
