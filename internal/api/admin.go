package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/trapcat-net/trapcat/internal/store"
	"github.com/trapcat-net/trapcat/internal/wire"
)

// How many attempts one request returns.
const (
	defaultAttempts = 200
	maxAttempts     = 1000
)

// attempts lists the users who were flagged or blocked, newest first, or
// only the one with an appeal code.
func (s *Server) attempts(w http.ResponseWriter, r *http.Request) {
	limit := defaultAttempts
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > maxAttempts {
			s.writeError(w, http.StatusBadRequest, "limit: must be between 1 and "+strconv.Itoa(maxAttempts))
			return
		}
		limit = n
	}
	var (
		found []store.Attempt
		err   error
	)
	if code := r.URL.Query().Get("code"); code != "" {
		var one store.Attempt
		one, err = s.Store.AttemptByCode(r.Context(), code)
		if errors.Is(err, store.ErrNotFound) {
			s.writeError(w, http.StatusNotFound, "there is no attempt with this code; it may be too old")
			return
		}
		found = []store.Attempt{one}
	} else {
		found, err = s.Store.Attempts(r.Context(), limit)
	}
	if err != nil {
		s.storeError(w, r, err)
		return
	}
	resp := wire.Attempts{Attempts: make([]wire.Attempt, 0, len(found))}
	for _, a := range found {
		resp.Attempts = append(resp.Attempts, wire.Attempt{
			ID: a.ID, IP: a.IP.String(), Service: a.Service, Name: a.Name, Action: a.Action, Score: a.Score,
			Reasons: append([]string{}, a.Reasons...), First: a.First, Last: a.Last, Tries: a.Tries, Code: a.Code, Back: a.Back,
		})
	}
	s.writeJSON(w, http.StatusOK, resp)
}

// bans lists the active bans. Services keep a copy for when the agent is
// down, so a caller that has the current list only gets a 304.
func (s *Server) bans(w http.ResponseWriter, r *http.Request) {
	found, err := s.Store.Bans(r.Context())
	if err != nil {
		s.storeError(w, r, err)
		return
	}
	resp := wire.Bans{Trial: s.Trial, Use: s.Use, Bans: make([]wire.Ban, 0, len(found))}
	if s.Firewall != nil {
		resp.Firewall = s.Firewall()
	}
	same := store.SameUser(found)
	for _, b := range found {
		ban := wire.Ban{
			IP: b.IP.String(), Range: b.Range(), Reason: b.Reason, Names: append([]string{}, b.Names...),
			ClientIDs: len(b.ClientIDs), SameUser: append([]string{}, same[b.Range()]...), Created: b.Created,
			BannedBy: b.By, Server: b.Server,
		}
		if !b.Expires.IsZero() {
			ban.Expires = &b.Expires
		}
		resp.Bans = append(resp.Bans, ban)
	}
	body, err := json.Marshal(resp)
	if err != nil {
		s.storeError(w, r, err)
		return
	}
	sum := sha256.Sum256(body)
	etag := `"` + hex.EncodeToString(sum[:16]) + `"`
	w.Header().Set("ETag", etag)
	if strings.Contains(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	s.writeJSON(w, http.StatusOK, json.RawMessage(body))
}

// unban lifts the ban on an IP.
func (s *Server) unban(w http.ResponseWriter, r *http.Request) {
	ip, err := parseIP(r.PathValue("ip"))
	if err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.Store.RemoveBan(r.Context(), ip); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.writeError(w, http.StatusNotFound, ip.String()+" is not banned")
			return
		}
		if errors.Is(err, store.ErrServerBan) {
			s.writeError(w, http.StatusConflict, err.Error())
			return
		}
		s.storeError(w, r, err)
		return
	}
	s.Log.InfoContext(r.Context(), "unbanned through the API", "ip", ip)
	w.WriteHeader(http.StatusNoContent)
}

var errDatabase = errors.New("database error, see the trapcat log")

func (s *Server) storeError(w http.ResponseWriter, r *http.Request, err error) {
	s.Log.ErrorContext(r.Context(), "api: database error", "path", r.URL.Path, "err", err)
	s.writeError(w, http.StatusInternalServerError, errDatabase.Error())
}
