package store

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/trapcat-net/trapcat/internal/identity"
)

// Memory is a Store that keeps everything in memory. Data is lost when
// trapcat stops, so it is meant for tests and for running without a database.
type Memory struct {
	mu   sync.RWMutex
	bans map[netip.Addr]Ban
	rev  int64
	now  func() time.Time

	attempts []Attempt // oldest first
	lastID   int64
}

// NewMemory returns an empty in-memory store.
func NewMemory() *Memory {
	return &Memory{bans: map[netip.Addr]Ban{}, now: time.Now}
}

// key normalizes addresses so an IPv4 address and its IPv4-mapped IPv6
// form count as the same user.
func key(ip netip.Addr) netip.Addr { return ip.Unmap() }

func (m *Memory) AddBan(_ context.Context, b Ban) error {
	if !b.IP.IsValid() {
		return errors.New("store: ban needs a valid IP")
	}
	b.IP = key(b.IP)
	if b.Created.IsZero() {
		b.Created = m.now()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	maps.DeleteFunc(m.bans, func(_ netip.Addr, old Ban) bool { return !old.Active(now) })
	old := m.bans[b.IP]
	b.Names = union(old.Names, b.Names)
	b.ClientIDs = union(old.ClientIDs, b.ClientIDs)
	m.bans[b.IP] = b
	m.rev++
	return nil
}

// union returns the distinct values of a and b, sorted, in a new slice.
func union[T cmp.Ordered](a, b []T) []T {
	out := slices.Concat(a, b)
	slices.Sort(out)
	return slices.Compact(out)
}

func (m *Memory) BanByClientID(ctx context.Context, id identity.ClientID) (Ban, error) {
	bans, err := m.Bans(ctx)
	if err != nil {
		return Ban{}, err
	}
	found, ok := Ban{}, false
	for _, b := range bans {
		if slices.Contains(b.ClientIDs, id) && (!ok || b.Created.After(found.Created)) {
			found, ok = b, true
		}
	}
	if !ok {
		return Ban{}, ErrNotFound
	}
	return found, nil
}

func (m *Memory) BannedNames(ctx context.Context) ([]BannedName, error) {
	bans, err := m.Bans(ctx)
	if err != nil {
		return nil, err
	}
	out := []BannedName{}
	for _, b := range bans {
		for _, n := range b.Names {
			out = append(out, BannedName{Name: n, IP: b.IP, Reason: b.Reason, Expires: b.Expires})
		}
	}
	return out, nil
}

func (m *Memory) RemoveBan(_ context.Context, ip netip.Addr) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.bans[key(ip)]; !ok {
		return ErrNotFound
	}
	delete(m.bans, key(ip))
	m.rev++
	return nil
}

func (m *Memory) Ban(_ context.Context, ip netip.Addr) (Ban, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	b, ok := m.bans[key(ip)]
	if !ok || !b.Active(m.now()) {
		return Ban{}, ErrNotFound
	}
	return b, nil
}

func (m *Memory) Bans(_ context.Context) ([]Ban, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	now := m.now()
	out := make([]Ban, 0, len(m.bans))
	for _, b := range m.bans {
		if b.Active(now) {
			out = append(out, b)
		}
	}
	slices.SortFunc(out, func(a, b Ban) int { return cmp.Compare(a.IP.String(), b.IP.String()) })
	return out, nil
}

func (m *Memory) Revision(context.Context) (int64, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.rev, nil
}

func (m *Memory) Close() error { return nil }

var _ Store = (*Memory)(nil)
