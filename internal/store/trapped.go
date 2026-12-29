package store

import (
	"context"
	"database/sql"
	"errors"
	"net/netip"
	"slices"
	"time"
)

// Trapped is an address that connected to the honeypot. It is kept apart
// from the bans, because it says less about a person: somebody can trick
// others into connecting, for example with a link on a web page.
type Trapped struct {
	IP      netip.Addr // for IPv6 the first address of the network, as in Ban
	Last    time.Time  // last time it connected
	Expires time.Time  // zero means it is never forgotten
}

// MaxTrapped is how many trapped addresses are kept. Beyond it the oldest
// are dropped, so a flood cannot fill the disk.
const MaxTrapped = 100_000

func (m *Memory) AddTrapped(_ context.Context, t Trapped) error {
	if !t.IP.IsValid() {
		return errors.New("store: trapped address needs a valid IP")
	}
	t.IP = key(t.IP)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.trapped[t.IP] = t
	return nil
}

func (m *Memory) Trapped(_ context.Context, ip netip.Addr) (Trapped, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	t, ok := m.trapped[key(ip)]
	if !ok || (!t.Expires.IsZero() && !m.now().Before(t.Expires)) {
		return Trapped{}, ErrNotFound
	}
	return t, nil
}

func (m *Memory) DeleteTrapped(context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	for ip, t := range m.trapped {
		if !t.Expires.IsZero() && !now.Before(t.Expires) {
			delete(m.trapped, ip)
		}
	}
	return nil
}

func (s *SQLite) AddTrapped(ctx context.Context, t Trapped) error {
	if !t.IP.IsValid() {
		return errors.New("store: trapped address needs a valid IP")
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO trapped (ip, last, expires) VALUES (?, ?, ?)
		 ON CONFLICT (ip) DO UPDATE SET last = excluded.last, expires = excluded.expires`,
		key(t.IP).String(), t.Last.UnixNano(), toUnix(t.Expires))
	return err
}

func (s *SQLite) Trapped(ctx context.Context, ip netip.Addr) (Trapped, error) {
	t := Trapped{IP: key(ip)}
	var (
		last    int64
		expires sql.NullInt64
	)
	err := s.reads.QueryRowContext(ctx, `SELECT last, expires FROM trapped WHERE ip = ? AND `+unexpired,
		t.IP.String(), s.now().UnixNano()).Scan(&last, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return Trapped{}, ErrNotFound
	}
	if err != nil {
		return Trapped{}, err
	}
	t.Last, t.Expires = time.Unix(0, last).UTC(), fromUnix(expires)
	return t, nil
}

func (s *SQLite) DeleteTrapped(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM trapped WHERE expires <= ?`, s.now().UnixNano()); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx,
		`DELETE FROM trapped WHERE ip IN (SELECT ip FROM trapped ORDER BY last DESC LIMIT -1 OFFSET ?)`, MaxTrapped)
	return err
}

// maxTrappedSince keeps a flood from filling the firewall.
const maxTrappedSince = 20_000

func (m *Memory) TrappedSince(_ context.Context, since time.Time) ([]Trapped, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []Trapped
	for _, t := range m.trapped {
		if !t.Last.Before(since) && (t.Expires.IsZero() || m.now().Before(t.Expires)) {
			out = append(out, t)
		}
	}
	slices.SortFunc(out, func(a, b Trapped) int { return b.Last.Compare(a.Last) })
	return out[:min(len(out), maxTrappedSince)], nil
}

func (s *SQLite) TrappedSince(ctx context.Context, since time.Time) ([]Trapped, error) {
	rows, err := s.reads.QueryContext(ctx,
		`SELECT ip, last, expires FROM trapped WHERE last >= ? AND `+unexpired+` ORDER BY last DESC LIMIT ?`,
		since.UnixNano(), s.now().UnixNano(), maxTrappedSince)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Trapped
	for rows.Next() {
		var (
			ip      string
			last    int64
			expires sql.NullInt64
		)
		if err := rows.Scan(&ip, &last, &expires); err != nil {
			return nil, err
		}
		addr, err := netip.ParseAddr(ip)
		if err != nil {
			return nil, err
		}
		out = append(out, Trapped{IP: addr, Last: time.Unix(0, last).UTC(), Expires: fromUnix(expires)})
	}
	return out, rows.Err()
}
