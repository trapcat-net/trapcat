package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// keepBackups is how long a backup is kept. It holds data about users, so
// it must not stay forever.
const keepBackups = 30 * 24 * time.Hour

// backupPath is where the database is copied before it is changed from
// this schema version. Older builds can open that copy.
func backupPath(path string, version int) string {
	return fmt.Sprintf("%s.schema-%d.bak", path, version)
}

// backup copies the open database at path to its backup file.
func backup(ctx context.Context, db *sql.DB, path string, version int) error {
	target := backupPath(path, version)
	// CreateTemp makes a file that only this user can read.
	f, err := os.CreateTemp(filepath.Dir(target), filepath.Base(target)+".*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer func() { _ = os.Remove(tmp) }() // does nothing once it is renamed
	if err := f.Close(); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, `VACUUM INTO ?`, tmp); err != nil {
		return err
	}
	// Another trapcat process may have updated the database since its
	// version was read. That process made the backup, so keep it.
	if copied, err := fileVersion(ctx, tmp); err != nil || copied != version {
		return err
	}
	if err := os.Rename(tmp, target); err != nil {
		// Windows refuses this while another trapcat process makes or reads
		// the same backup. That one is as good.
		if copied, readErr := fileVersion(ctx, target); readErr != nil || copied != version {
			return err
		}
	}
	return nil
}

// BackupTo copies the database to a new file, also while others use it.
func (s *SQLite) BackupTo(ctx context.Context, target string) error {
	// Made here, so that only this user can read it and nothing is replaced.
	f, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) //nolint:gosec // G304: the admin names the file
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("%s already exists; choose another name", target)
	}
	if err != nil {
		return err
	}
	err = f.Close()
	if err == nil {
		_, err = s.db.ExecContext(ctx, `VACUUM INTO ?`, target)
	}
	if err != nil {
		_ = os.Remove(target) // half a copy is worse than none
		return fmt.Errorf("copy the database: %w", err)
	}
	return nil
}

// fileVersion returns the schema version of the database at path.
func fileVersion(ctx context.Context, path string) (version int, err error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return 0, err
	}
	defer func() { _ = db.Close() }()
	err = db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version)
	return version, err
}

// DeleteOldBackups deletes backups that were kept long enough.
func (s *SQLite) DeleteOldBackups() { deleteOldBackups(s.path, s.now().Add(-keepBackups)) }

// deleteOldBackups deletes backups of the database at path made before.
func deleteOldBackups(path string, before time.Time) {
	names, _ := filepath.Glob(path + ".schema-*.bak*")
	for _, name := range names {
		if info, err := os.Stat(name); err == nil && info.ModTime().Before(before) {
			_ = os.Remove(name)
		}
	}
}
