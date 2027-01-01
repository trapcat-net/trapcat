package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/trapcat-net/trapcat/internal/identity"
	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// SQLite is a Store backed by a local SQLite database file. Several
// trapcat processes (the agent and CLI commands) can use the same file.
type SQLite struct {
	path  string
	db    *sql.DB // for writing
	reads *sql.DB // never waits for db, so a flood of writes does not slow down decisions
	now   func() time.Time

	serverMu   sync.Mutex
	serverBans map[netip.Addr]string // what SetServerBans saved last, by IP; nil if unknown
}

// maxReaders is how many queries can read at the same time.
const maxReaders = 4

// OpenSQLite opens or creates the database at path and brings its
// schema up to date, after copying it to a backup file next to it. The
// parent directory is created if needed.
func OpenSQLite(ctx context.Context, path string) (*SQLite, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, fmt.Errorf("create storage directory: %w", err)
	}
	// A new database is only for this user, because it holds data about
	// people. SQLite gives its other files the same rights.
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600) //nolint:gosec // G304: the path comes from the admin's config
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	if err := f.Close(); err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	// Transactions take the lock at once, so that several trapcat programs
	// can open and update the database at the same time.
	dsn := path + "?_txlock=immediate&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	// SQLite allows one writer at a time; a single connection avoids
	// "database is locked" errors inside this process.
	db.SetMaxOpenConns(1)
	if err := firstUse(ctx, db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	var version int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	if version > 0 && version < len(migrations) {
		if err := backup(ctx, db, path, version); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("back up %s before updating it: %w", path, err)
		}
	}
	deleteOldBackups(path, time.Now().Add(-keepBackups))
	if err := migrate(ctx, db, migrations); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	reads, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=query_only(1)")
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	reads.SetMaxOpenConns(maxReaders)
	reads.SetMaxIdleConns(maxReaders)
	return &SQLite{path: path, db: db, reads: reads, now: time.Now}, nil
}

// firstUse connects. Turning the WAL on does not wait for another program
// that does the same with a new database, so it tries again.
func firstUse(ctx context.Context, db *sql.DB) error {
	for deadline := time.Now().Add(5 * time.Second); ; {
		err := db.PingContext(ctx)
		var busy *sqlite.Error
		if !errors.As(err, &busy) || busy.Code()&0xff != sqlite3.SQLITE_BUSY || time.Now().After(deadline) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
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
	// A name or client ID never outlasts its ban, so this leaves no orphans.
	for _, query := range []string{`DELETE FROM bans WHERE expires <= ?`, `DELETE FROM ban_identities WHERE expires <= ?`} {
		if _, err := tx.ExecContext(ctx, query, s.now().UnixNano()); err != nil {
			return err
		}
	}

	b.Server = false
	if err := saveBan(ctx, tx, b); err != nil {
		return err
	}
	ip := key(b.IP).String()
	for _, n := range b.Names {
		if _, err := tx.ExecContext(ctx, `DELETE FROM trusted WHERE name = ? AND ip = ?`, n, ip); err != nil {
			return err
		}
	}
	for _, id := range b.ClientIDs {
		if _, err := tx.ExecContext(ctx, `DELETE FROM trusted WHERE client_id = ?`, string(id)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// saveBan adds b to the ban on the same IP, or makes a new one.
func saveBan(ctx context.Context, tx *sql.Tx, b Ban) error {
	ip := key(b.IP).String()
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO bans (ip, server, reason, banned_by, created, expires) VALUES (?, ?, ?, ?, ?, ?)
		 ON CONFLICT (ip, server) DO UPDATE SET reason = excluded.reason, banned_by = excluded.banned_by, created = excluded.created, `+laterEnd,
		ip, b.Server, b.Reason, b.By, b.Created.UnixNano(), toUnix(b.Expires)); err != nil {
		return err
	}
	add := func(kind, value string) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO ban_identities (ip, server, kind, value, expires) VALUES (?, ?, ?, ?, ?)
			 ON CONFLICT (ip, server, kind, value) DO UPDATE SET `+laterEnd,
			ip, b.Server, kind, value, toUnix(b.Expires))
		return err
	}
	for _, n := range b.Names {
		if err := add(kindName, n); err != nil {
			return err
		}
	}
	for _, id := range b.ClientIDs {
		if err := add(kindClientID, string(id)); err != nil {
			return err
		}
	}
	return nil
}

// laterEnd keeps the later end in an upsert. In SQLite, max() of a NULL is
// NULL, which means forever.
const laterEnd = `expires = max(expires, excluded.expires)`

const bumpRevision = `UPDATE revision SET n = n + 1`

func (s *SQLite) Revision(ctx context.Context) (int64, error) {
	var n int64
	err := s.reads.QueryRowContext(ctx, `SELECT n FROM revision`).Scan(&n)
	return n, err
}

// Kinds of rows in ban_identities.
const (
	kindName     = "name"
	kindClientID = "client_id"
)

func (s *SQLite) RemoveBan(ctx context.Context, ip netip.Addr) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `DELETE FROM bans WHERE ip = ? AND server = 0`, key(ip).String())
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	res, err = tx.ExecContext(ctx, `DELETE FROM trapped WHERE ip = ?`, key(ip).String())
	if err != nil {
		return err
	}
	trapped, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n+trapped == 0 {
		// Reading here and not from s.reads sees what this transaction sees.
		var server int
		err := tx.QueryRowContext(ctx, `SELECT count(*) FROM bans WHERE ip = ? AND `+unexpired, key(ip).String(), s.now().UnixNano()).Scan(&server)
		if err == nil && server > 0 {
			return ErrServerBan
		}
		if err != nil {
			return err
		}
		return ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, bumpRevision); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM ban_identities WHERE ip = ? AND server = 0`, key(ip).String()); err != nil {
		return err
	}
	return tx.Commit()
}

// unexpired is a condition with the current time as its argument.
const unexpired = `(expires IS NULL OR expires > ?)`

// banQuery selects active bans. Its first argument is the current time.
const banQuery = `SELECT ip, server, reason, banned_by, created, expires FROM bans WHERE ` + unexpired

// identityQuery selects names and client IDs that are still banned. Its
// first argument is the current time.
const identityQuery = `SELECT ip, server, kind, value FROM ban_identities WHERE ` + unexpired

func (s *SQLite) Ban(ctx context.Context, ip netip.Addr) (Ban, error) {
	return s.oneBan(ctx, banQuery+` AND ip = ? ORDER BY server`, s.now().UnixNano(), key(ip).String())
}

// BanNear implements Store.
func (s *SQLite) BanNear(ctx context.Context, ip netip.Addr) (Ban, error) {
	near := identity.Neighbors(ip)
	if len(near) == 0 {
		return Ban{}, ErrNotFound
	}
	args := make([]any, 0, len(near)+1)
	args = append(args, s.now().UnixNano())
	for _, n := range near {
		args = append(args, n.Addr().String())
	}
	in := strings.Repeat(", ?", len(near))[2:]
	return s.oneBan(ctx, banQuery+` AND ip IN (`+in+`) ORDER BY created DESC, server LIMIT 1`, args...)
}

func (s *SQLite) BanByClientID(ctx context.Context, id identity.ClientID) (Ban, error) {
	return s.oneBan(ctx, banQuery+` AND (ip, server) IN (SELECT ip, server FROM ban_identities WHERE kind = ? AND value = ? AND `+unexpired+`)
		ORDER BY created DESC LIMIT 1`, s.now().UnixNano(), kindClientID, string(id), s.now().UnixNano())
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
	ids, err := s.identities(ctx, identityQuery+` AND ip = ? ORDER BY kind, value`, s.now().UnixNano(), bans[0].IP.String())
	if err != nil {
		return Ban{}, err
	}
	ids.fill(&bans[0])
	return bans[0], nil
}

func (s *SQLite) Bans(ctx context.Context) ([]Ban, error) {
	bans, err := s.queryBans(ctx, banQuery+` ORDER BY ip, server`, s.now().UnixNano())
	if err != nil {
		return nil, err
	}
	ids, err := s.identities(ctx, identityQuery+` ORDER BY ip, kind, value`, s.now().UnixNano())
	if err != nil {
		return nil, err
	}
	for i := range bans {
		ids.fill(&bans[i])
	}
	return bans, nil
}

func (s *SQLite) queryBans(ctx context.Context, query string, args ...any) ([]Ban, error) {
	rows, err := s.reads.QueryContext(ctx, query, args...)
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
		if err := rows.Scan(&ip, &b.Server, &b.Reason, &b.By, &created, &expires); err != nil {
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

// banKey is what identifies a ban in the database.
type banKey struct {
	ip     string
	server bool
}

// identitySet holds the names and client IDs of bans.
type identitySet struct {
	names map[banKey][]string
	ids   map[banKey][]identity.ClientID
}

func (set identitySet) fill(b *Ban) {
	k := banKey{b.IP.String(), b.Server}
	b.Names, b.ClientIDs = set.names[k], set.ids[k]
}

func (s *SQLite) identities(ctx context.Context, query string, args ...any) (identitySet, error) {
	set := identitySet{names: map[banKey][]string{}, ids: map[banKey][]identity.ClientID{}}
	rows, err := s.reads.QueryContext(ctx, query, args...)
	if err != nil {
		return set, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var (
			k           banKey
			kind, value string
		)
		if err := rows.Scan(&k.ip, &k.server, &kind, &value); err != nil {
			return set, err
		}
		switch kind {
		case kindName:
			set.names[k] = append(set.names[k], value)
		case kindClientID:
			set.ids[k] = append(set.ids[k], identity.ClientID(value))
		}
	}
	return set, rows.Err()
}

func (s *SQLite) BannedNames(ctx context.Context) ([]BannedName, error) {
	rows, err := s.reads.QueryContext(ctx,
		`SELECT i.value, b.ip, b.reason, b.banned_by, b.created, i.expires FROM ban_identities i JOIN bans b ON b.ip = i.ip AND b.server = i.server
		 WHERE i.kind = ? AND (i.expires IS NULL OR i.expires > ?) ORDER BY b.ip, i.value`,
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
			created int64
			expires sql.NullInt64
		)
		if err := rows.Scan(&n.Name, &ip, &n.Reason, &n.By, &created, &expires); err != nil {
			return nil, err
		}
		if n.IP, err = parseStoredIP(ip); err != nil {
			return nil, err
		}
		n.Created, n.Expires = time.Unix(0, created).UTC(), fromUnix(expires)
		out = append(out, n)
	}
	return out, rows.Err()
}

func (s *SQLite) Close() error { return errors.Join(s.reads.Close(), s.db.Close()) }

var _ Store = (*SQLite)(nil)
