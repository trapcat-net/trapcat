package store

import (
	"context"
	"database/sql"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// oldDatabase creates a database with an older schema and one ban.
func oldDatabase(t *testing.T, version int) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "trapcat.db")
	db, err := sql.Open("sqlite", path+"?_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1)
	if err := migrate(ctx, db, migrations[:version]); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO bans (ip, reason, created) VALUES ('203.0.113.7', 'x', 1)`); err != nil {
		t.Fatal(err)
	}
	return path
}

func open(t *testing.T, path string) *SQLite {
	t.Helper()
	s, err := OpenSQLite(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func files(t *testing.T, path string) []string {
	t.Helper()
	found, err := filepath.Glob(path + ".schema-*")
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestBackupBeforeUpdate(t *testing.T) {
	path := oldDatabase(t, 6)
	if s := open(t, path); s != nil {
		if _, err := s.Ban(ctx, ip1); err != nil {
			t.Fatal(err)
		}
	}
	want := backupPath(path, 6)
	if got := files(t, path); len(got) != 1 || got[0] != want {
		t.Fatalf("got %v, want only %s", got, want)
	}
	if v, err := fileVersion(ctx, want); err != nil || v != 6 {
		t.Fatalf("the backup has version %d, %v", v, err)
	}
	// It can be used instead of the database, and is a full copy.
	if _, err := open(t, want).Ban(ctx, ip1); err != nil {
		t.Fatal(err)
	}
}

func TestNoBackupWithoutUpdate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "trapcat.db")
	open(t, path) // new
	open(t, path) // up to date
	if got := files(t, path); len(got) != 0 {
		t.Fatalf("got %v", got)
	}
}

func TestNoUpdateWithoutBackup(t *testing.T) {
	path := oldDatabase(t, 6)
	// A folder in the way makes the backup fail.
	if err := os.MkdirAll(filepath.Join(backupPath(path, 6), "x"), 0o750); err != nil {
		t.Fatal(err)
	}
	if s, err := OpenSQLite(ctx, path); err == nil {
		_ = s.Close()
		t.Fatal("the database was changed without a backup")
	}
	if v, err := fileVersion(ctx, path); err != nil || v != 6 {
		t.Fatalf("version %d, %v", v, err)
	}
	if got := files(t, path); len(got) != 1 {
		t.Fatalf("left behind: %v", got)
	}
}

// Two processes can start at once. The slower one must not replace the
// backup with a copy of the updated database.
func TestBackupOfAnUpdatedDatabaseIsNotKept(t *testing.T) {
	path := oldDatabase(t, 6)
	s := open(t, path)
	if err := backup(context.Background(), s.db, path, 6); err != nil {
		t.Fatal(err)
	}
	if v, err := fileVersion(ctx, backupPath(path, 6)); err != nil || v != 6 {
		t.Fatalf("version %d, %v", v, err)
	}
	if got := files(t, path); len(got) != 1 {
		t.Fatalf("left behind: %v", got)
	}
}

func TestOldBackupsAreDeleted(t *testing.T) {
	path := oldDatabase(t, 6)
	s := open(t, path)
	s.DeleteOldBackups()
	if got := files(t, path); len(got) != 1 {
		t.Fatalf("a new backup must stay: %v", got)
	}
	s.now = func() time.Time { return time.Now().Add(keepBackups + time.Hour) }
	s.DeleteOldBackups()
	if got := files(t, path); len(got) != 0 {
		t.Fatalf("got %v", got)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}

// Another process writes while the database is copied.
func TestBackupToWhileInUse(t *testing.T) {
	dir := t.TempDir()
	busy, s := open(t, filepath.Join(dir, "trapcat.db")), open(t, filepath.Join(dir, "trapcat.db"))
	if err := busy.AddBan(ctx, Ban{IP: ip1, Names: []string{"Tom"}}); err != nil {
		t.Fatal(err)
	}
	done := make(chan error)
	go func() {
		var err error
		for i := 0; i < 200 && err == nil; i++ {
			err = busy.AddBan(ctx, Ban{IP: netip.AddrFrom4([4]byte{198, 51, 100, byte(i)})})
		}
		done <- err
	}()
	for i := range 5 {
		target := filepath.Join(dir, fmt.Sprintf("copy%d.db", i))
		if err := s.BackupTo(ctx, target); err != nil {
			t.Fatal(err)
		}
		if b, err := open(t, target).Ban(ctx, ip1); err != nil || len(b.Names) != 1 {
			t.Errorf("copy %d: %+v %v", i, b, err)
		}
	}
	if err := <-done; err != nil {
		t.Errorf("writing during the copy: %v", err)
	}
	if err := s.BackupTo(ctx, filepath.Join(dir, "copy0.db")); err == nil {
		t.Error("an existing file must not be replaced")
	}
	failed := filepath.Join(dir, "failed.db")
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	if err := s.BackupTo(stopped, failed); err == nil {
		t.Error("it should have failed")
	}
	if _, err := os.Stat(failed); err == nil {
		t.Error("half a copy is left")
	}
}
