package store

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"time"

	"github.com/trapcat-net/trapcat/internal/identity"
)

// Trusted is a user whom an admin vouches for. Only a ban on their own
// client ID still counts against them.
//
// A service may ask before the user logs in, when no client ID is known.
// Then the name together with the network of IP stands in for it.
type Trusted struct {
	ID       int64
	ClientID identity.ClientID // empty until the user is seen with one
	IP       netip.Addr        // for IPv6 the first address of the network; may be invalid
	Name     string            // may be empty
	Note     string
	Created  time.Time
}

// ErrNotIdentified is returned for a user who cannot be told apart from others.
var ErrNotIdentified = errors.New("store: a trusted user needs a client ID, or a name and an IP")

func (t *Trusted) check() error {
	if t.IP.IsValid() {
		t.IP = key(t.IP)
	}
	if t.ClientID == "" && (t.Name == "" || !t.IP.IsValid()) {
		return ErrNotIdentified
	}
	return nil
}

// sameUser reports whether t is about the user with this ID, IP and name.
func (t Trusted) sameUser(id identity.ClientID, ip netip.Addr, name string) bool {
	if id != "" && t.ClientID != "" {
		return id == t.ClientID
	}
	return name != "" && t.Name == name && t.IP.IsValid() && t.IP == key(ip)
}

func (m *Memory) AddTrusted(_ context.Context, t Trusted) error {
	if err := t.check(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.trusted = slices.DeleteFunc(m.trusted, func(o Trusted) bool {
		return o.ClientID == t.ClientID && (t.ClientID != "" || o.sameUser("", t.IP, t.Name))
	})
	m.lastID++
	t.ID = m.lastID
	m.trusted = append(m.trusted, t)
	return nil
}

func (m *Memory) FindTrusted(_ context.Context, id identity.ClientID, ip netip.Addr, name string) (Trusted, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, t := range slices.Backward(m.trusted) {
		if t.sameUser(id, ip, name) {
			return t, nil
		}
	}
	return Trusted{}, ErrNotFound
}

func (m *Memory) TrustedUsers(context.Context) ([]Trusted, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := slices.Clone(m.trusted)
	slices.Reverse(out)
	return append([]Trusted{}, out...), nil
}

func (m *Memory) SetTrustedClientID(_ context.Context, id int64, client identity.ClientID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.trusted {
		if m.trusted[i].ID == id && m.trusted[i].ClientID == "" {
			m.trusted[i].ClientID = client
		}
	}
	return nil
}

func (m *Memory) RemoveTrusted(_ context.Context, id int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := len(m.trusted)
	m.trusted = slices.DeleteFunc(m.trusted, func(t Trusted) bool { return t.ID == id })
	if len(m.trusted) == n {
		return ErrNotFound
	}
	return nil
}

func (s *SQLite) AddTrusted(ctx context.Context, t Trusted) error {
	if err := t.check(); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	ip := storedIP(t.IP)
	if _, err := tx.ExecContext(ctx, `DELETE FROM trusted WHERE client_id = ? AND (client_id <> '' OR (ip = ? AND name = ?))`,
		string(t.ClientID), ip, t.Name); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO trusted (client_id, ip, name, note, created) VALUES (?, ?, ?, ?, ?)`,
		string(t.ClientID), ip, t.Name, t.Note, t.Created.UnixNano()); err != nil {
		return err
	}
	return tx.Commit()
}

func storedIP(ip netip.Addr) string {
	if !ip.IsValid() {
		return ""
	}
	return key(ip).String()
}

const trustedQuery = `SELECT id, client_id, ip, name, note, created FROM trusted`

func (s *SQLite) FindTrusted(ctx context.Context, id identity.ClientID, ip netip.Addr, name string) (Trusted, error) {
	// The same rule as sameUser: IDs decide if both sides have one.
	found, err := s.queryTrusted(ctx, trustedQuery+`
		WHERE (client_id <> '' AND client_id = ?1)
		   OR ((client_id = '' OR ?1 = '') AND name <> '' AND ip <> '' AND name = ?2 AND ip = ?3)
		ORDER BY id DESC LIMIT 1`, string(id), name, storedIP(ip))
	if err != nil {
		return Trusted{}, err
	}
	if len(found) == 0 {
		return Trusted{}, ErrNotFound
	}
	return found[0], nil
}

func (s *SQLite) TrustedUsers(ctx context.Context) ([]Trusted, error) {
	return s.queryTrusted(ctx, trustedQuery+` ORDER BY id DESC`)
}

func (s *SQLite) queryTrusted(ctx context.Context, query string, args ...any) ([]Trusted, error) {
	rows, err := s.reads.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Trusted{}
	for rows.Next() {
		var (
			t            Trusted
			ip, clientID string
			created      int64
		)
		if err := rows.Scan(&t.ID, &clientID, &ip, &t.Name, &t.Note, &created); err != nil {
			return nil, err
		}
		if ip != "" {
			if t.IP, err = parseStoredIP(ip); err != nil {
				return nil, err
			}
		}
		t.ClientID, t.Created = identity.ClientID(clientID), time.Unix(0, created).UTC()
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *SQLite) SetTrustedClientID(ctx context.Context, id int64, client identity.ClientID) error {
	_, err := s.db.ExecContext(ctx, `UPDATE trusted SET client_id = ? WHERE id = ? AND client_id = ''`, string(client), id)
	return err
}

func (s *SQLite) RemoveTrusted(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM trusted WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n > 0 {
		return err
	}
	return ErrNotFound
}
