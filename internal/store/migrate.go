package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// step is one schema migration. It runs in its own transaction.
type step func(ctx context.Context, tx *sql.Tx) error

// stmt is a step that runs SQL.
func stmt(query string) step {
	return func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, query)
		return err
	}
}

// migrations are applied in order, each exactly once. Never edit or
// reorder an existing entry: add a new one at the end instead.
var migrations = []step{
	// 1: bans
	stmt(`CREATE TABLE bans (
		ip      TEXT PRIMARY KEY,
		reason  TEXT NOT NULL DEFAULT '',
		created INTEGER NOT NULL,
		expires INTEGER
	)`),
	// 2: names and hashed client IDs of banned users, and a counter that
	// goes up with every change to the bans
	stmt(`CREATE TABLE ban_identities (
		ip    TEXT NOT NULL,
		kind  TEXT NOT NULL,
		value TEXT NOT NULL,
		PRIMARY KEY (ip, kind, value)
	) WITHOUT ROWID;
	CREATE INDEX ban_identities_value ON ban_identities (kind, value);
	CREATE TABLE revision (n INTEGER NOT NULL);
	INSERT INTO revision (n) VALUES (0)`),
	// 3: users who were flagged or blocked
	stmt(`CREATE TABLE attempts (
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
	CREATE INDEX attempts_last ON attempts (last)`),
	// 4: a ban on an IPv6 address covers its whole network
	mergeIPv6Bans,
	// 5: hashed client IDs that were seen, to recognize new users
	stmt(`CREATE TABLE seen (
		client_id TEXT PRIMARY KEY,
		first     INTEGER NOT NULL,
		last      INTEGER NOT NULL
	) WITHOUT ROWID;
	CREATE INDEX seen_first ON seen (first);
	CREATE INDEX seen_last ON seen (last)`),
	// 6: a name or client ID can be banned for less time than the IP,
	// because people who share an IP can be banned for different times
	stmt(`ALTER TABLE ban_identities ADD COLUMN expires INTEGER;
	UPDATE ban_identities SET expires = (SELECT expires FROM bans WHERE bans.ip = ban_identities.ip);
	CREATE INDEX bans_expires ON bans (expires) WHERE expires IS NOT NULL;
	CREATE INDEX ban_identities_expires ON ban_identities (expires) WHERE expires IS NOT NULL`),
	// 7: addresses that connected to the honeypot are no longer bans
	stmt(`CREATE TABLE trapped (
		ip      TEXT PRIMARY KEY,
		last    INTEGER NOT NULL,
		expires INTEGER
	) WITHOUT ROWID;
	CREATE INDEX trapped_last ON trapped (last);
	INSERT INTO trapped (ip, last, expires) SELECT ip, created, expires FROM bans
		WHERE reason LIKE 'connected to the honeypot on port %' AND ip NOT IN (SELECT ip FROM ban_identities);
	DELETE FROM bans WHERE ip IN (SELECT ip FROM trapped);
	` + bumpRevision),
	// 8: users whom an admin vouches for, and codes for appeals
	stmt(`CREATE TABLE trusted (
		id        INTEGER PRIMARY KEY AUTOINCREMENT,
		client_id TEXT NOT NULL,
		ip        TEXT NOT NULL,
		name      TEXT NOT NULL,
		note      TEXT NOT NULL,
		created   INTEGER NOT NULL
	);
	CREATE INDEX trusted_client_id ON trusted (client_id);
	CREATE INDEX trusted_name ON trusted (name, ip);
	ALTER TABLE attempts ADD COLUMN code TEXT NOT NULL DEFAULT '';
	CREATE INDEX attempts_code ON attempts (code)`),
	// 9: who banned, bans that come from the game server itself (server = 1),
	// and which attempts were a banned player coming back
	stmt(`CREATE TABLE new_bans (
		ip        TEXT NOT NULL,
		server    INTEGER NOT NULL DEFAULT 0,
		reason    TEXT NOT NULL DEFAULT '',
		banned_by TEXT NOT NULL DEFAULT '',
		created   INTEGER NOT NULL,
		expires   INTEGER,
		PRIMARY KEY (ip, server)
	);
	INSERT INTO new_bans (ip, reason, created, expires) SELECT ip, reason, created, expires FROM bans;
	DROP TABLE bans;
	ALTER TABLE new_bans RENAME TO bans;
	CREATE INDEX bans_expires ON bans (expires) WHERE expires IS NOT NULL;
	CREATE TABLE new_identities (
		ip      TEXT NOT NULL,
		server  INTEGER NOT NULL DEFAULT 0,
		kind    TEXT NOT NULL,
		value   TEXT NOT NULL,
		expires INTEGER,
		PRIMARY KEY (ip, server, kind, value)
	) WITHOUT ROWID;
	INSERT INTO new_identities (ip, kind, value, expires) SELECT ip, kind, value, expires FROM ban_identities;
	DROP TABLE ban_identities;
	ALTER TABLE new_identities RENAME TO ban_identities;
	CREATE INDEX ban_identities_value ON ban_identities (kind, value);
	CREATE INDEX ban_identities_expires ON ban_identities (expires) WHERE expires IS NOT NULL;
	ALTER TABLE attempts ADD COLUMN back TEXT NOT NULL DEFAULT ''`),
}

// mergeIPv6Bans stores every IPv6 ban under its network. Bans in the same
// network become one: it has the newest reason, all names and client IDs,
// and lasts as long as the longest of them.
func mergeIPv6Bans(ctx context.Context, tx *sql.Tx) error {
	// Expired bans must not pass their names on to an active one.
	if _, err := tx.ExecContext(ctx, `DELETE FROM bans WHERE expires <= ?`, time.Now().UnixNano()); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM ban_identities WHERE ip NOT IN (SELECT ip FROM bans)`); err != nil {
		return err
	}
	ips, err := ipv6Bans(ctx, tx)
	if err != nil {
		return err
	}
	for _, old := range ips {
		ip, err := parseStoredIP(old)
		if err != nil {
			return err
		}
		network := key(ip).String()
		if network == old {
			continue
		}
		// In an upsert, plain column names are the row already there.
		// max() of a NULL is NULL, which means forever.
		for _, query := range []string{
			`INSERT INTO bans (ip, reason, created, expires) SELECT ?, reason, created, expires FROM bans WHERE ip = ?
			 ON CONFLICT (ip) DO UPDATE SET
				reason = CASE WHEN excluded.created > created THEN excluded.reason ELSE reason END,
				created = max(created, excluded.created), expires = max(expires, excluded.expires)`,
			`INSERT OR IGNORE INTO ban_identities (ip, kind, value) SELECT ?, kind, value FROM ban_identities WHERE ip = ?`,
		} {
			if _, err := tx.ExecContext(ctx, query, network, old); err != nil {
				return err
			}
		}
		for _, query := range []string{`DELETE FROM bans WHERE ip = ?`, `DELETE FROM ban_identities WHERE ip = ?`} {
			if _, err := tx.ExecContext(ctx, query, old); err != nil {
				return err
			}
		}
	}
	_, err = tx.ExecContext(ctx, bumpRevision)
	return err
}

func ipv6Bans(ctx context.Context, tx *sql.Tx) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT ip FROM bans WHERE ip LIKE '%:%'`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var ip string
		if err := rows.Scan(&ip); err != nil {
			return nil, err
		}
		out = append(out, ip)
	}
	return out, rows.Err()
}

// migrate brings the database schema up to date. It records the
// current schema version in SQLite's user_version pragma.
func migrate(ctx context.Context, db *sql.DB, steps []step) error {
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

func applyStep(ctx context.Context, db *sql.DB, version int, run step) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	// Another trapcat program may have done this step meanwhile.
	var current int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&current); err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}
	if current >= version {
		return nil
	}
	if err := run(ctx, tx); err != nil {
		return fmt.Errorf("schema migration %d: %w", version, err)
	}
	// PRAGMA does not accept placeholders; version is an int we control.
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", version)); err != nil {
		return fmt.Errorf("schema migration %d: %w", version, err)
	}
	return tx.Commit()
}
