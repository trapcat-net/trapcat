package api

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/trapcat-net/trapcat/internal/event"
	"github.com/trapcat-net/trapcat/internal/identity"
	"github.com/trapcat-net/trapcat/internal/store"
)

const (
	maxReason      = 512                      // bytes
	maxBanDuration = 100 * 365 * 24 * 60 * 60 // seconds, 100 years
)

// Banner is the part of store.Store that the API needs to add bans.
type Banner interface {
	AddBan(ctx context.Context, b store.Ban) error
}

type banRequest struct {
	IP              string            `json:"ip"`
	Reason          string            `json:"reason"`
	DurationSeconds int64             `json:"duration_seconds"` // 0 means forever
	Identifiers     map[string]string `json:"identifiers"`
}

type banResponse struct {
	IP      string     `json:"ip"`
	Expires *time.Time `json:"expires"` // null means never
	Ignored []string   `json:"ignored"` // identifiers that could not be used, and why
}

// ban bans a user by IP, name and client ID.
func (s *Server) ban(w http.ResponseWriter, r *http.Request) {
	var req banRequest
	if !s.read(w, r, &req) {
		return
	}
	b, ignored, err := newBan(req, time.Now())
	if err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.Bans.AddBan(r.Context(), b); err != nil {
		s.Log.ErrorContext(r.Context(), "api: could not save the ban", "ip", b.IP, "err", err)
		s.writeError(w, http.StatusInternalServerError, "could not save the ban")
		return
	}
	s.Log.InfoContext(r.Context(), "banned through the API", "ip", b.IP, "reason", b.Reason, "ignored", ignored)

	resp := banResponse{IP: b.IP.String(), Ignored: ignored}
	if !b.Expires.IsZero() {
		expires := b.Expires.UTC().Truncate(time.Second)
		resp.Expires = &expires
	}
	s.writeJSON(w, http.StatusCreated, resp)
}

// newBan checks the request. An identifier that cannot be used does not
// stop the ban: banning by IP alone is better than not banning at all.
func newBan(req banRequest, now time.Time) (store.Ban, []string, error) {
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
