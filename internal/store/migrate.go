package store

import (
	"context"
	"database/sql"
	"fmt"
)

// migrations are applied in order, each exactly once. Never edit or
// reorder an existing entry: add a new one at the end instead.
var migrations = []string{
	// 1: bans
	`CREATE TABLE bans (
		ip      TEXT PRIMARY KEY,
		reason  TEXT NOT NULL DEFAULT '',
		created INTEGER NOT NULL,
		expires INTEGER
	)`,
	// 2: names and hashed client IDs of banned users, and a counter that
	// goes up with every change to the bans
	`CREATE TABLE ban_identities (
		ip    TEXT NOT NULL,
		kind  TEXT NOT NULL,
		value TEXT NOT NULL,
		PRIMARY KEY (ip, kind, value)
	) WITHOUT ROWID;
	CREATE INDEX ban_identities_value ON ban_identities (kind, value);
	CREATE TABLE revision (n INTEGER NOT NULL);
	INSERT INTO revision (n) VALUES (0)`,
	// 3: users who were flagged or blocked
	`CREATE TABLE attempts (
		id        INTEGER PRIMARY KEY AUTOINCREMENT,
		ip        TEXT NOT NULL,
		service   TEXT NOT NULL,
		name      TEXT NOT NULL,
		client_id TEXT NOT NULL,
		action    TEXT NOT NULL,
		score     INTEGER NOT NULL,
		reasons   TEXT NOT NULL,
		first     INTEGER NOT NULL,
		last      INTEGER NOT NULL,
		tries     INTEGER NOT NULL,
		UNIQUE (ip, service, name, client_id)
	);
	CREATE INDEX attempts_last ON attempts (last)`,
}

// migrate brings the database schema up to date. It records the
// current schema version in SQLite's user_version pragma.
func migrate(ctx context.Context, db *sql.DB, steps []string) error {
	var current int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&current); err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}
	if current > len(steps) {
		return fmt.Errorf("database schema version %d is newer than this build supports (%d); upgrade trapcat", current, len(steps))
	}
	for i := current; i < len(steps); i++ {
		if err := applyStep(ctx, db, i+1, steps[i]); err != nil {
			return err
		}
	}
	return nil
}

func applyStep(ctx context.Context, db *sql.DB, version int, stmt string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, stmt); err != nil {
		return fmt.Errorf("schema migration %d: %w", version, err)
	}
	// PRAGMA does not accept placeholders; version is an int we control.
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", version)); err != nil {
		return fmt.Errorf("schema migration %d: %w", version, err)
	}
	return tx.Commit()
}
