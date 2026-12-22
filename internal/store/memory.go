package store

import (
	"cmp"
	"context"
	"errors"
	"net/netip"
	"slices"
	"sync"
	"time"
)

// Memory is a Store that keeps everything in memory. Data is lost when
// trapcat stops, so it is meant for tests and for running without a database.
type Memory struct {
	mu   sync.RWMutex
	bans map[netip.Addr]Ban
	now  func() time.Time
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
	m.bans[b.IP] = b
	return nil
}

func (m *Memory) RemoveBan(_ context.Context, ip netip.Addr) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.bans[key(ip)]; !ok {
		return ErrNotFound
	}
	delete(m.bans, key(ip))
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

func (m *Memory) Close() error { return nil }

var _ Store = (*Memory)(nil)
