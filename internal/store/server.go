package store

import (
	"cmp"
	"context"
	"fmt"
	"net/netip"
	"slices"
	"time"
)

// byIP groups bans from the game server by the IP they are stored under,
// oldest first, so that the newest reason wins. Bans without an IP are
// left out.
func byIP(bans []Ban) map[netip.Addr][]Ban {
	out := map[netip.Addr][]Ban{}
	for _, b := range bans {
		if !b.IP.IsValid() {
			continue
		}
		b.IP, b.Server = key(b.IP), true
		if b.Created.IsZero() { // the server does not say
			b.Created = time.Unix(0, 0).UTC()
		}
		out[b.IP] = append(out[b.IP], b)
	}
	for _, same := range out {
		slices.SortStableFunc(same, func(a, b Ban) int {
			return cmp.Or(a.Created.Compare(b.Created), cmp.Compare(fmt.Sprint(a.Names), fmt.Sprint(b.Names)))
		})
	}
	return out
}

// SetServerBans writes only what changed since the last call, because a
// server can have many thousand bans and this runs after every new one.
func (s *SQLite) SetServerBans(ctx context.Context, bans []Ban) error {
	s.serverMu.Lock()
	defer s.serverMu.Unlock()
	grouped, saved := byIP(bans), map[netip.Addr]string{}
	for ip, same := range grouped {
		for _, b := range same {
			saved[ip] += fmt.Sprintf("%d %d %q %q %q %q\n", b.Created.UnixNano(), toUnix(b.Expires).Int64, b.Reason, b.By, b.Names, b.ClientIDs)
		}
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, bumpRevision); err != nil {
		return err
	}
	if s.serverBans == nil {
		for _, query := range []string{`DELETE FROM bans WHERE server = 1`, `DELETE FROM ban_identities WHERE server = 1`} {
			if _, err := tx.ExecContext(ctx, query); err != nil {
				return err
			}
		}
	}
	for ip, old := range s.serverBans {
		if saved[ip] == old {
			continue
		}
		for _, query := range []string{`DELETE FROM bans WHERE server = 1 AND ip = ?`, `DELETE FROM ban_identities WHERE server = 1 AND ip = ?`} {
			if _, err := tx.ExecContext(ctx, query, ip.String()); err != nil {
				return err
			}
		}
	}
	for ip, same := range grouped {
		if saved[ip] == s.serverBans[ip] {
			continue
		}
		for _, b := range same {
			if !b.Active(s.now()) {
				continue
			}
			if err := saveBan(ctx, tx, b); err != nil {
				return err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.serverBans = saved
	return nil
}
