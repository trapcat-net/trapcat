package api

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/trapcat-net/trapcat/internal/identity"
	"github.com/trapcat-net/trapcat/internal/store"
	"github.com/trapcat-net/trapcat/internal/wire"
)

// trusted lists the users whom an admin vouches for.
func (s *Server) trusted(w http.ResponseWriter, r *http.Request) {
	found, err := s.Store.TrustedUsers(r.Context())
	if err != nil {
		s.storeError(w, r, err)
		return
	}
	resp := wire.TrustedUsers{Trusted: make([]wire.Trusted, 0, len(found))}
	for _, t := range found {
		out := wire.Trusted{ID: t.ID, Name: t.Name, ClientID: t.ClientID != "", Note: t.Note, Created: t.Created}
		if t.IP.IsValid() {
			out.IP = identity.NetworkString(t.IP)
		}
		resp.Trusted = append(resp.Trusted, out)
	}
	s.writeJSON(w, http.StatusOK, resp)
}

// trust vouches for a user.
func (s *Server) trust(w http.ResponseWriter, r *http.Request) {
	var req wire.TrustRequest
	if !s.read(w, r, &req) {
		return
	}
	t, status, err := s.newTrusted(r, req)
	if err != nil {
		s.writeError(w, status, err.Error())
		return
	}
	// Trust does not lift a ban, so saying "trusted" would mislead.
	if t.ClientID != "" {
		ban, err := s.Store.BanByClientID(r.Context(), t.ClientID)
		if err == nil {
			s.writeError(w, http.StatusConflict, "this user is banned themselves; lift the ban on "+ban.Range()+" instead")
			return
		}
		if !errors.Is(err, store.ErrNotFound) {
			s.storeError(w, r, err)
			return
		}
	}
	if err := s.Store.AddTrusted(r.Context(), t); err != nil {
		if errors.Is(err, store.ErrNotIdentified) {
			s.writeError(w, http.StatusBadRequest, "too little is known about this user: a client ID or a name is needed")
			return
		}
		s.storeError(w, r, err)
		return
	}
	s.Log.InfoContext(r.Context(), "trusted through the API", "name", t.Name, "note", t.Note)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) newTrusted(r *http.Request, req wire.TrustRequest) (store.Trusted, int, error) {
	if len(req.Note) > maxReason || !identity.Printable(req.Note) {
		return store.Trusted{}, http.StatusBadRequest, fmt.Errorf("note: must be plain text of at most %d bytes", maxReason)
	}
	t := store.Trusted{Note: req.Note, Created: time.Now()}
	if req.AttemptID == 0 {
		id, err := identity.ParseClientID(req.ClientID)
		if err != nil {
			return t, http.StatusBadRequest, err
		}
		if t.ClientID = id; req.Name != "" {
			if t.Name, err = identity.ParseName(req.Name); err != nil {
				return t, http.StatusBadRequest, err
			}
		}
		return t, 0, nil
	}
	if req.ClientID != "" || req.Name != "" {
		return t, http.StatusBadRequest, errors.New("attempt_id: cannot be combined with client_id or name")
	}
	a, err := s.Store.Attempt(r.Context(), req.AttemptID)
	if errors.Is(err, store.ErrNotFound) {
		return t, http.StatusNotFound, errors.New("attempt_id: this attempt is no longer known")
	}
	if err != nil {
		s.Log.ErrorContext(r.Context(), "api: could not read the attempt", "err", err)
		return t, http.StatusInternalServerError, errDatabase
	}
	t.ClientID, t.IP, t.Name = a.ClientID, a.IP, a.Name
	return t, 0, nil
}

// untrust stops vouching for a user.
func (s *Server) untrust(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		s.writeError(w, http.StatusBadRequest, "id: must be a number")
		return
	}
	if err := s.Store.RemoveTrusted(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.writeError(w, http.StatusNotFound, "this user is not trusted")
			return
		}
		s.storeError(w, r, err)
		return
	}
	s.Log.InfoContext(r.Context(), "no longer trusted, through the API", "id", id)
	w.WriteHeader(http.StatusNoContent)
}
