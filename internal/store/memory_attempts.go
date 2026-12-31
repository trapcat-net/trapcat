package store

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"time"
)

func (m *Memory) RecordAttempt(_ context.Context, a Attempt) (string, error) {
	if !a.IP.IsValid() {
		return "", errors.New("store: attempt needs a valid IP")
	}
	a.IP = a.IP.Unmap()
	a.Reasons = slices.Clone(a.Reasons)
	m.mu.Lock()
	defer m.mu.Unlock()
	if a.ClientID != "" {
		m.takeOverBlank(a)
	}
	same := func(o Attempt) bool {
		return o.IP == a.IP && o.Service == a.Service && o.Name == a.Name && o.ClientID == a.ClientID
	}
	if i := slices.IndexFunc(m.attempts, same); i >= 0 {
		old := m.attempts[i]
		a.ID, a.First, a.Tries, a.Code = old.ID, old.First, old.Tries+1, old.Code
		m.attempts = slices.Delete(m.attempts, i, i+1)
	} else {
		m.lastID++
		a.ID, a.First, a.Tries, a.Code = m.lastID, a.Last, 1, newCode()
	}
	m.attempts = append(m.attempts, a)
	if len(m.attempts) > MaxAttempts {
		ips := make([]netip.Addr, len(m.attempts))
		for i, o := range m.attempts {
			ips[i] = o.IP
		}
		drop, kept := crowded(ips, dropAtOnce), []Attempt{}
		for i, o := range m.attempts {
			if !drop[i] {
				kept = append(kept, o)
			}
		}
		m.attempts = kept
	}
	return a.Code, nil
}

// takeOverBlank gives the entry of the same visit before the login, which
// has no client ID yet, to a, or drops it if a has an entry already.
func (m *Memory) takeOverBlank(a Attempt) {
	blank := func(o Attempt) bool {
		return o.IP == a.IP && o.Service == a.Service && o.Name == a.Name && o.ClientID == "" && !o.Last.Before(a.Last.Add(-sameVisit))
	}
	i := slices.IndexFunc(m.attempts, blank)
	if i < 0 {
		return
	}
	known := slices.ContainsFunc(m.attempts, func(o Attempt) bool {
		return o.IP == a.IP && o.Service == a.Service && o.Name == a.Name && o.ClientID == a.ClientID
	})
	if known {
		if m.attempts[i].Action != actionBlock {
			m.attempts = slices.Delete(m.attempts, i, i+1)
		}
		return
	}
	m.attempts[i].ClientID = a.ClientID
	m.attempts[i].Tries--
}

func (m *Memory) Attempts(_ context.Context, limit int) ([]Attempt, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := slices.Clone(m.attempts[max(0, len(m.attempts)-limit):])
	slices.Reverse(out)
	return append([]Attempt{}, out...), nil
}

func (m *Memory) Attempt(_ context.Context, id int64) (Attempt, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, a := range m.attempts {
		if a.ID == id {
			return a, nil
		}
	}
	return Attempt{}, ErrNotFound
}

func (m *Memory) AttemptByCode(_ context.Context, code string) (Attempt, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if code = cleanCode(code); code == "" {
		return Attempt{}, ErrNotFound
	}
	for _, a := range slices.Backward(m.attempts) {
		if a.Code == code {
			return a, nil
		}
	}
	return Attempt{}, ErrNotFound
}

func (m *Memory) DeleteAttempts(_ context.Context, before time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.attempts = slices.DeleteFunc(m.attempts, func(a Attempt) bool { return a.Last.Before(before) })
	return nil
}
