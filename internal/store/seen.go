package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"github.com/trapcat-net/trapcat/internal/identity"
)

// MaxSeen is how many client IDs are remembered as seen. Beyond it the
// newest are dropped, so a flood of made-up IDs cannot push out regulars.
const MaxSeen = 1_000_000

// seenRefresh is how old the last visit must be before it is saved
// again, so a regular user does not cause a write on every connection.
const seenRefresh = 24 * time.Hour

type seenTimes struct{ first, last time.Time }

func (m *Memory) FirstSeen(_ context.Context, id identity.ClientID) (time.Time, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s, ok := m.seen[id]
	if !ok {
		return time.Time{}, ErrNotFound
	}
	return s.first, nil
}

func (m *Memory) MarkSeen(_ context.Context, id identity.ClientID, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.seen[id]
	if !ok {
		s.first = at
	}
	s.last = at
	m.seen[id] = s
	return nil
}

func (m *Memory) SeenSince(context.Context) (time.Time, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var oldest time.Time
	for _, s := range m.seen {
		if oldest.IsZero() || s.first.Before(oldest) {
			oldest = s.first
		}
	}
	if oldest.IsZero() {
		return oldest, ErrNotFound
	}
	return oldest, nil
}

func (m *Memory) DeleteSeen(_ context.Context, before time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, s := range m.seen {
		if s.last.Before(before) {
			delete(m.seen, id)
		}
	}
	return nil
}

func (m *Memory) UserBansSince(ctx context.Context, since time.Time) ([]Ban, error) {
	bans, err := m.Bans(ctx)
	return slices.DeleteFunc(bans, func(b Ban) bool {
		return b.Created.Before(since) || len(b.Names)+len(b.ClientIDs) == 0
	}), err
}

func (s *SQLite) FirstSeen(ctx context.Context, id identity.ClientID) (time.Time, error) {
	return s.oneTime(ctx, `SELECT first FROM seen WHERE client_id = ?`, string(id))
}

func (s *SQLite) MarkSeen(ctx context.Context, id identity.ClientID, at time.Time) error {
	last, err := s.oneTime(ctx, `SELECT last FROM seen WHERE client_id = ?`, string(id))
	if err == nil && at.Sub(last) < seenRefresh {
		return nil
	}
	if err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO seen (client_id, first, last) VALUES (?, ?, ?) ON CONFLICT (client_id) DO UPDATE SET last = excluded.last`,
		string(id), at.UnixNano(), at.UnixNano())
	return err
}

func (s *SQLite) SeenSince(ctx context.Context) (time.Time, error) {
	return s.oneTime(ctx, `SELECT min(first) FROM seen`)
}

// oneTime returns the time that the query selects, or ErrNotFound.
func (s *SQLite) oneTime(ctx context.Context, query string, args ...any) (time.Time, error) {
	var n sql.NullInt64
	err := s.reads.QueryRowContext(ctx, query, args...).Scan(&n)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !n.Valid) {
		return time.Time{}, ErrNotFound
	}
	return fromUnix(n), err
}

func (s *SQLite) DeleteSeen(ctx context.Context, before time.Time) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM seen WHERE last < ?`, before.UnixNano()); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx,
		`DELETE FROM seen WHERE client_id IN (SELECT client_id FROM seen ORDER BY first LIMIT -1 OFFSET ?)`, MaxSeen)
	return err
}

func (s *SQLite) UserBansSince(ctx context.Context, since time.Time) ([]Ban, error) {
	return s.queryBans(ctx, banQuery+` AND created >= ? AND (ip, server) IN (SELECT ip, server FROM ban_identities WHERE `+unexpired+`)`,
		s.now().UnixNano(), since.UnixNano(), s.now().UnixNano())
}
