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
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO bans (ip, reason, created, expires) VALUES (?, ?, ?, ?)
		 ON CONFLICT (ip) DO UPDATE SET reason = excluded.reason, created = excluded.created, expires = excluded.expires`,
		key(b.IP).String(), b.Reason, b.Created.UnixNano(), toUnix(b.Expires))
	return err
}

func (s *SQLite) RemoveBan(ctx context.Context, ip netip.Addr) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM bans WHERE ip = ?`, key(ip).String())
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
	return nil
}

func (s *SQLite) Ban(ctx context.Context, ip netip.Addr) (Ban, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT reason, created, expires FROM bans
		 WHERE ip = ? AND (expires IS NULL OR expires > ?)`,
		key(ip).String(), s.now().UnixNano())
	var (
		b       = Ban{IP: key(ip)}
		created int64
		expires sql.NullInt64
	)
	if err := row.Scan(&b.Reason, &created, &expires); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Ban{}, ErrNotFound
		}
		return Ban{}, err
	}
	b.Created = time.Unix(0, created).UTC()
	b.Expires = fromUnix(expires)
	return b, nil
}

func (s *SQLite) Bans(ctx context.Context) ([]Ban, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT ip, reason, created, expires FROM bans
		 WHERE expires IS NULL OR expires > ? ORDER BY ip`,
		s.now().UnixNano())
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
		if b.IP, err = netip.ParseAddr(ip); err != nil {
			return nil, fmt.Errorf("store: bad IP %q in database: %w", ip, err)
		}
		b.Created = time.Unix(0, created).UTC()
		b.Expires = fromUnix(expires)
		out = append(out, b)
	}
	return out, rows.Err()
}

func (s *SQLite) Close() error { return s.db.Close() }

var _ Store = (*SQLite)(nil)
