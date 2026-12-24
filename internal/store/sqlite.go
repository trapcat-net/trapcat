package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"time"

	"github.com/trapcat-net/trapcat/internal/identity"
	_ "modernc.org/sqlite" // pure-Go SQLite driver, no CGO needed
)

// SQLite is a Store backed by a local SQLite database file. Several
// trapcat processes (the agent and CLI commands) can use the same file.
type SQLite struct {
	db  *sql.DB
	now func() time.Time
}

// OpenSQLite opens or creates the database at path and brings its
// schema up to date. The parent directory is created if needed.
func OpenSQLite(ctx context.Context, path string) (*SQLite, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, fmt.Errorf("create storage directory: %w", err)
	}
	dsn := path + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	// SQLite allows one writer at a time; a single connection avoids
	// "database is locked" errors inside this process.
	db.SetMaxOpenConns(1)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	if err := migrate(ctx, db, migrations); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	return &SQLite{db: db, now: time.Now}, nil
}

func toUnix(t time.Time) sql.NullInt64 {
	if t.IsZero() {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: t.UnixNano(), Valid: true}
}

func fromUnix(n sql.NullInt64) time.Time {
	if !n.Valid {
		return time.Time{}
	}
	return time.Unix(0, n.Int64).UTC()
}

func (s *SQLite) AddBan(ctx context.Context, b Ban) error {
	if !b.IP.IsValid() {
		return errors.New("store: ban needs a valid IP")
	}
	if b.Created.IsZero() {
		b.Created = s.now()
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, bumpRevision); err != nil {
		return err
	}
	// Drop expired bans first, so an expired ban for this IP does not
	// pass its names and client IDs on to the new one.
	if _, err := tx.ExecContext(ctx, `DELETE FROM bans WHERE expires <= ?`, s.now().UnixNano()); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM ban_identities WHERE ip NOT IN (SELECT ip FROM bans)`); err != nil {
		return err
	}

	ip := key(b.IP).String()
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO bans (ip, reason, created, expires) VALUES (?, ?, ?, ?)
		 ON CONFLICT (ip) DO UPDATE SET reason = excluded.reason, created = excluded.created, expires = excluded.expires`,
		ip, b.Reason, b.Created.UnixNano(), toUnix(b.Expires)); err != nil {
		return err
	}
	for _, n := range b.Names {
		if err := addIdentity(ctx, tx, ip, kindName, n); err != nil {
			return err
		}
	}
	for _, id := range b.ClientIDs {
		if err := addIdentity(ctx, tx, ip, kindClientID, string(id)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

const bumpRevision = `UPDATE revision SET n = n + 1`

func (s *SQLite) Revision(ctx context.Context) (int64, error) {
	var n int64
	err := s.db.QueryRowContext(ctx, `SELECT n FROM revision`).Scan(&n)
	return n, err
}

// Kinds of rows in ban_identities.
const (
	kindName     = "name"
	kindClientID = "client_id"
)

func addIdentity(ctx context.Context, tx *sql.Tx, ip, kind, value string) error {
	_, err := tx.ExecContext(ctx,
		`INSERT INTO ban_identities (ip, kind, value) VALUES (?, ?, ?) ON CONFLICT DO NOTHING`, ip, kind, value)
	return err
}

func (s *SQLite) RemoveBan(ctx context.Context, ip netip.Addr) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `DELETE FROM bans WHERE ip = ?`, key(ip).String())
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, bumpRevision); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM ban_identities WHERE ip = ?`, key(ip).String()); err != nil {
		return err
	}
	return tx.Commit()
}

// banQuery selects active bans. Its first argument is the current time.
const banQuery = `SELECT ip, reason, created, expires FROM bans WHERE (expires IS NULL OR expires > ?)`

func (s *SQLite) Ban(ctx context.Context, ip netip.Addr) (Ban, error) {
	return s.oneBan(ctx, banQuery+` AND ip = ?`, s.now().UnixNano(), key(ip).String())
}

func (s *SQLite) BanByClientID(ctx context.Context, id identity.ClientID) (Ban, error) {
	return s.oneBan(ctx, banQuery+` AND ip IN (SELECT ip FROM ban_identities WHERE kind = ? AND value = ?)
		ORDER BY created DESC LIMIT 1`, s.now().UnixNano(), kindClientID, string(id))
}

// oneBan returns the first ban the query finds, or ErrNotFound.
func (s *SQLite) oneBan(ctx context.Context, query string, args ...any) (Ban, error) {
	bans, err := s.queryBans(ctx, query, args...)
	if err != nil {
		return Ban{}, err
	}
	if len(bans) == 0 {
		return Ban{}, ErrNotFound
	}
	ids, err := s.identities(ctx, `SELECT ip, kind, value FROM ban_identities WHERE ip = ? ORDER BY kind, value`, bans[0].IP.String())
	if err != nil {
		return Ban{}, err
	}
	ids.fill(&bans[0])
	return bans[0], nil
}

func (s *SQLite) Bans(ctx context.Context) ([]Ban, error) {
	bans, err := s.queryBans(ctx, banQuery+` ORDER BY ip`, s.now().UnixNano())
	if err != nil {
		return nil, err
	}
	ids, err := s.identities(ctx, `SELECT ip, kind, value FROM ban_identities ORDER BY ip, kind, value`)
	if err != nil {
		return nil, err
	}
	for i := range bans {
		ids.fill(&bans[i])
	}
	return bans, nil
}

func (s *SQLite) queryBans(ctx context.Context, query string, args ...any) ([]Ban, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := []Ban{}
	for rows.Next() {
		var (
			b       Ban
			ip      string
			created int64
			expires sql.NullInt64
		)
		if err := rows.Scan(&ip, &b.Reason, &created, &expires); err != nil {
			return nil, err
		}
		if b.IP, err = parseStoredIP(ip); err != nil {
			return nil, err
		}
		b.Created = time.Unix(0, created).UTC()
		b.Expires = fromUnix(expires)
		out = append(out, b)
	}
	return out, rows.Err()
}

func parseStoredIP(s string) (netip.Addr, error) {
	ip, err := netip.ParseAddr(s)
	if err != nil {
		return ip, fmt.Errorf("store: bad IP %q in database: %w", s, err)
	}
	return ip, nil
}

// identitySet holds the names and client IDs of bans, by IP.
type identitySet struct {
	names map[string][]string
	ids   map[string][]identity.ClientID
}

func (set identitySet) fill(b *Ban) {
	b.Names = set.names[b.IP.String()]
	b.ClientIDs = set.ids[b.IP.String()]
}

func (s *SQLite) identities(ctx context.Context, query string, args ...any) (identitySet, error) {
	set := identitySet{names: map[string][]string{}, ids: map[string][]identity.ClientID{}}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return set, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var ip, kind, value string
		if err := rows.Scan(&ip, &kind, &value); err != nil {
			return set, err
		}
		switch kind {
		case kindName:
			set.names[ip] = append(set.names[ip], value)
		case kindClientID:
			set.ids[ip] = append(set.ids[ip], identity.ClientID(value))
		}
	}
	return set, rows.Err()
}

func (s *SQLite) BannedNames(ctx context.Context) ([]BannedName, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT i.value, b.ip, b.reason, b.expires FROM ban_identities i JOIN bans b ON b.ip = i.ip
		 WHERE i.kind = ? AND (b.expires IS NULL OR b.expires > ?) ORDER BY b.ip, i.value`,
		kindName, s.now().UnixNano())
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []BannedName{}
	for rows.Next() {
		var (
			n       BannedName
			ip      string
			expires sql.NullInt64
		)
		if err := rows.Scan(&n.Name, &ip, &n.Reason, &expires); err != nil {
			return nil, err
		}
		if n.IP, err = parseStoredIP(ip); err != nil {
			return nil, err
		}
		n.Expires = fromUnix(expires)
		out = append(out, n)
	}
	return out, rows.Err()
}

func (s *SQLite) Close() error { return s.db.Close() }

var _ Store = (*SQLite)(nil)
