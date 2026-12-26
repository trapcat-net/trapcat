package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"time"

	"github.com/trapcat-net/trapcat/internal/event"
	"github.com/trapcat-net/trapcat/internal/identity"
	"github.com/trapcat-net/trapcat/internal/store"
	"github.com/trapcat-net/trapcat/internal/wire"
)

const (
	maxReason      = 512                      // bytes
	maxBanDuration = 100 * 365 * 24 * 60 * 60 // seconds, 100 years
)

// Store is the part of store.Store that the API needs.
type Store interface {
	AddBan(ctx context.Context, b store.Ban) error
	RemoveBan(ctx context.Context, ip netip.Addr) error
	Bans(ctx context.Context) ([]store.Ban, error)
	Revision(ctx context.Context) (int64, error)
	Attempt(ctx context.Context, id int64) (store.Attempt, error)
	Attempts(ctx context.Context, limit int) ([]store.Attempt, error)
}

// ban bans a user by IP, name and client ID.
func (s *Server) ban(w http.ResponseWriter, r *http.Request) {
	var req wire.BanRequest
	if !s.read(w, r, &req) {
		return
	}
	attempt := store.Attempt{}
	if req.AttemptID != 0 {
		if req.IP != "" || len(req.Identifiers) != 0 {
			s.writeError(w, http.StatusBadRequest, "attempt_id: cannot be combined with ip or identifiers")
			return
		}
		var err error
		attempt, err = s.Store.Attempt(r.Context(), req.AttemptID)
		if errors.Is(err, store.ErrNotFound) {
			s.writeError(w, http.StatusNotFound, "attempt_id: this attempt is no longer known")
			return
		}
		if err != nil {
			s.storeError(w, r, err)
			return
		}
		req.IP = attempt.IP.String()
	}
	b, ignored, err := newBan(req, time.Now())
	if err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if attempt.Name != "" {
		b.Names = append(b.Names, attempt.Name)
	}
	if attempt.ClientID != "" {
		b.ClientIDs = append(b.ClientIDs, attempt.ClientID)
	}
	if err := s.Store.AddBan(r.Context(), b); err != nil {
		s.Log.ErrorContext(r.Context(), "api: could not save the ban", "ip", b.IP, "err", err)
		s.writeError(w, http.StatusInternalServerError, "could not save the ban")
		return
	}
	s.Log.InfoContext(r.Context(), "banned through the API", "ip", b.IP, "reason", b.Reason, "ignored", ignored)

	resp := wire.BanResult{IP: b.IP.String(), Range: b.Range(), Ignored: ignored}
	if !b.Expires.IsZero() {
		expires := b.Expires.UTC().Truncate(time.Second)
		resp.Expires = &expires
	}
	s.writeJSON(w, http.StatusCreated, resp)
}

// newBan checks the request. An identifier that cannot be used does not
// stop the ban: banning by IP alone is better than not banning at all.
func newBan(req wire.BanRequest, now time.Time) (store.Ban, []string, error) {
	ip, err := parseIP(req.IP)
	if err != nil {
		return store.Ban{}, nil, err
	}
	if len(req.Reason) > maxReason || !identity.Printable(req.Reason) {
		return store.Ban{}, nil, fmt.Errorf("reason: must be plain text of at most %d bytes", maxReason)
	}
	if req.DurationSeconds < 0 || req.DurationSeconds > maxBanDuration {
		return store.Ban{}, nil, fmt.Errorf("duration_seconds: must be between 0 (forever) and %d", maxBanDuration)
	}
	if err := checkIdentifiers(req.Identifiers); err != nil {
		return store.Ban{}, nil, err
	}

	b := store.Ban{IP: ip, Reason: req.Reason, Created: now}
	if req.DurationSeconds > 0 {
		b.Expires = now.Add(time.Duration(req.DurationSeconds) * time.Second)
	}
	ignored := []string{}
	if raw := req.Identifiers[event.IDName]; raw != "" {
		if name, err := identity.ParseName(raw); err != nil {
			ignored = append(ignored, err.Error())
		} else {
			b.Names = append(b.Names, name)
		}
	}
	if raw := req.Identifiers[event.IDClientID]; raw != "" {
		if id, err := identity.ParseClientID(raw); err != nil {
			ignored = append(ignored, err.Error())
		} else {
			b.ClientIDs = append(b.ClientIDs, id)
		}
	}
	return b, ignored, nil
}
