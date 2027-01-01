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
	bans map[memoryKey]memoryBan
	rev  int64
	now  func() time.Time

	attempts []Attempt // oldest first
	seen     map[identity.ClientID]seenTimes
	trapped  map[netip.Addr]Trapped
	trusted  []Trusted
	lastID   int64
}

// memoryKey is what identifies a ban.
type memoryKey struct {
	ip     netip.Addr
	server bool
}

// memoryBan is a ban with the end of each name and client ID.
type memoryBan struct {
	Ban
	names map[string]time.Time
	ids   map[identity.ClientID]time.Time
}

// at returns the ban with the names and client IDs that are active at now.
func (b memoryBan) at(now time.Time) Ban {
	out := b.Ban
	out.Names, out.ClientIDs = activeAt(b.names, now), activeAt(b.ids, now)
	return out
}

// activeAt returns the keys whose end is after now, sorted.
func activeAt[T cmp.Ordered](ends map[T]time.Time, now time.Time) []T {
	var out []T
	for v, end := range ends {
		if end.IsZero() || now.Before(end) {
			out = append(out, v)
		}
	}
	slices.Sort(out)
	return out
}

// extend returns ends with the values added until end. A later end stays.
func extend[T comparable](ends map[T]time.Time, values []T, end time.Time) map[T]time.Time {
	out := maps.Clone(ends)
	if out == nil {
		out = map[T]time.Time{}
	}
	for _, v := range values {
		if old, ok := out[v]; ok {
			out[v] = laterOf(old, end)
		} else {
			out[v] = end
		}
	}
	return out
}

// laterOf returns the later of two ends, where zero means never.
func laterOf(a, b time.Time) time.Time {
	if a.IsZero() || b.IsZero() {
		return time.Time{}
	}
	if a.After(b) {
		return a
	}
	return b
}

// NewMemory returns an empty in-memory store.
func NewMemory() *Memory {
	return &Memory{bans: map[memoryKey]memoryBan{}, seen: map[identity.ClientID]seenTimes{}, trapped: map[netip.Addr]Trapped{}, now: time.Now}
}

func (m *Memory) AddBan(_ context.Context, b Ban) error {
	if !b.IP.IsValid() {
		return errors.New("store: ban needs a valid IP")
	}
	b.IP, b.Server = key(b.IP), false
	if b.Created.IsZero() {
		b.Created = m.now()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	maps.DeleteFunc(m.bans, func(_ memoryKey, old memoryBan) bool { return !old.Active(now) })
	m.save(b)
	m.trusted = slices.DeleteFunc(m.trusted, func(t Trusted) bool {
		return (t.ClientID != "" && slices.Contains(b.ClientIDs, t.ClientID)) || (t.IP == b.IP && t.Name != "" && slices.Contains(b.Names, t.Name))
	})
	m.rev++
	return nil
}

// save adds b to the ban on the same IP, or makes a new one.
func (m *Memory) save(b Ban) {
	k := memoryKey{b.IP, b.Server}
	old, banned := m.bans[k]
	added := memoryBan{Ban: b, names: extend(old.names, b.Names, b.Expires), ids: extend(old.ids, b.ClientIDs, b.Expires)}
	if banned {
		added.Expires = laterOf(old.Expires, b.Expires)
	}
	m.bans[k] = added
}

func (m *Memory) SetServerBans(_ context.Context, bans []Ban) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	maps.DeleteFunc(m.bans, func(k memoryKey, _ memoryBan) bool { return k.server })
	for _, sameIP := range byIP(bans) {
		for _, b := range sameIP {
			if b.Active(m.now()) {
				m.save(b)
			}
		}
	}
	m.rev++
	return nil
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

func (m *Memory) BannedNames(context.Context) ([]BannedName, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	now := m.now()
	out := []BannedName{}
	for _, b := range m.bans {
		for _, n := range activeAt(b.names, now) {
			out = append(out, BannedName{Name: n, IP: b.IP, Reason: b.Reason, By: b.By, Created: b.Created, Expires: b.names[n]})
		}
	}
	slices.SortFunc(out, func(a, b BannedName) int {
		return cmp.Or(cmp.Compare(a.IP.String(), b.IP.String()), cmp.Compare(a.Name, b.Name))
	})
	return out, nil
}

func (m *Memory) RemoveBan(_ context.Context, ip netip.Addr) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := memoryKey{ip: key(ip)}
	_, banned := m.bans[k]
	_, trapped := m.trapped[key(ip)]
	if !banned && !trapped {
		if b, ok := m.bans[memoryKey{key(ip), true}]; ok && b.Active(m.now()) {
			return ErrServerBan
		}
		return ErrNotFound
	}
	delete(m.bans, k)
	delete(m.trapped, key(ip))
	m.rev++
	return nil
}

func (m *Memory) Ban(_ context.Context, ip netip.Addr) (Ban, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, server := range []bool{false, true} {
		if b, ok := m.bans[memoryKey{key(ip), server}]; ok && b.Active(m.now()) {
			return b.at(m.now()), nil
		}
	}
	return Ban{}, ErrNotFound
}

// BanNear implements Store.
func (m *Memory) BanNear(_ context.Context, ip netip.Addr) (Ban, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var newest memoryBan
	found := false
	for _, n := range identity.Neighbors(ip) {
		for _, server := range []bool{false, true} {
			b, ok := m.bans[memoryKey{n.Addr(), server}]
			if ok && b.Active(m.now()) && (!found || b.Created.After(newest.Created)) {
				newest, found = b, true
			}
		}
	}
	if !found {
		return Ban{}, ErrNotFound
	}
	return newest.at(m.now()), nil
}

func (m *Memory) Bans(_ context.Context) ([]Ban, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	now := m.now()
	out := make([]Ban, 0, len(m.bans))
	for _, b := range m.bans {
		if b.Active(now) {
			out = append(out, b.at(now))
		}
	}
	slices.SortFunc(out, func(a, b Ban) int {
		if a.IP == b.IP && a.Server != b.Server && b.Server {
			return -1
		} else if a.IP == b.IP && a.Server != b.Server {
			return 1
		}
		return cmp.Compare(a.IP.String(), b.IP.String())
	})
	return out, nil
}

func (m *Memory) Revision(context.Context) (int64, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.rev, nil
}

func (m *Memory) Close() error { return nil }

var _ Store = (*Memory)(nil)
