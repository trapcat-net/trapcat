// Package api is the local HTTP API that services call when someone
// connects. It answers with trapcat's decision, so a service can refuse
// the connection itself.
package api

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/trapcat-net/trapcat/internal/config"
	"github.com/trapcat-net/trapcat/internal/console"
	"github.com/trapcat-net/trapcat/internal/event"
	"github.com/trapcat-net/trapcat/internal/score"
	"github.com/trapcat-net/trapcat/internal/wire"
)

// shutdownTimeout is how long running requests may take to finish when
// the agent stops.
const shutdownTimeout = 5 * time.Second

// Judge decides about a connection and acts on it. *agent.Agent is one.
type Judge interface {
	Handle(ctx context.Context, ev event.Event) (score.Decision, error)
}

// Server serves the API.
type Server struct {
	Judge    Judge
	Store    Store
	Services []config.Service      // the protected services callers may name
	Token    string                // bearer token every caller must send; empty refuses everyone
	Trial    bool                  // trapcat only reports, so no caller should refuse anybody
	Use      string                // what the admin window is for: game, app or server
	Firewall func() *wire.Firewall // how the firewall is going; nil if it is not used
	Console  *console.Console      // carries out commands; nil turns them off
	Log      *slog.Logger

	list  banList   // for the simple API
	gates gateCache // for web servers

	refusedMu   sync.Mutex
	refused     int       // wrong tokens since the last warning
	lastRefused time.Time // when that was
}

// Handler returns the API's routes.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/health", s.health)
	mux.HandleFunc("POST /v1/connections", s.auth(s.connection))
	mux.HandleFunc("GET /v1/gate", s.auth(s.gate))
	mux.HandleFunc("GET /v1/attempts", s.auth(s.attempts))
	mux.HandleFunc("GET /v1/trusted", s.auth(s.trusted))
	mux.HandleFunc("POST /v1/trusted", s.auth(s.trust))
	mux.HandleFunc("DELETE /v1/trusted/{id}", s.auth(s.untrust))
	mux.HandleFunc("GET /v1/bans", s.auth(s.bans))
	mux.HandleFunc("POST /v1/bans", s.auth(s.ban))
	mux.HandleFunc("DELETE /v1/bans/{ip}", s.auth(s.unban))
	mux.HandleFunc("POST /v1/simple/connection", s.simple(s.simpleConnection, "ip", "service", "name", "client_id"))
	mux.HandleFunc("POST /v1/simple/ban", s.simple(s.simpleBan, "ip", "reason", "duration_seconds", "name", "client_id", "banned_by"))
	mux.HandleFunc("POST /v1/simple/bans", s.simple(s.simpleBans, "version", "offset", "limit"))
	if s.Console != nil {
		mux.HandleFunc("GET /v1/players", s.auth(s.players))
		mux.HandleFunc("POST /v1/commands", s.auth(s.command))
		mux.HandleFunc("POST /v1/simple/command", s.simple(s.simpleCommand, "session", "player", "serial", "admin", "command", "utf8"))
		mux.HandleFunc("POST /v1/simple/panel", s.simple(s.simplePanel, "session", "player", "serial", "admin", "dialog", "button", "row", "input"))
		mux.HandleFunc("POST /v1/simple/sync", s.simple(s.simpleSync, "service", "session", "players", "utf8"))
	}
	return mux
}

// Serve answers requests on ln until ctx is done, then lets running
// requests finish. It closes ln.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	srv := &http.Server{
		Handler:           s.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    16 << 10,
		ErrorLog:          slog.NewLogLogger(s.Log.Handler(), slog.LevelWarn),
	}
	failed := make(chan error, 1)
	go func() { failed <- srv.Serve(ln) }()

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	// ctx is already done, so shutting down needs a context of its own.
	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(sctx); err != nil {
		_ = srv.Close()
		return err
	}
	if err := <-failed; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// health tells monitoring that the agent is up and can read its database.
// It needs no token and reveals nothing else.
func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	if _, err := s.Store.Revision(r.Context()); err != nil {
		s.Log.ErrorContext(r.Context(), "api: health check failed", "err", err)
		s.writeError(w, http.StatusServiceUnavailable, "database error, see the trapcat log")
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// auth lets a request through only with the right bearer token.
func (s *Server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
		if !strings.EqualFold(scheme, "Bearer") || !s.validToken(token) {
			s.warnToken(r)
			w.Header().Set("WWW-Authenticate", "Bearer")
			s.writeError(w, http.StatusUnauthorized, "missing or wrong API token")
			return
		}
		next(w, r)
	}
}

// warnToken logs a request without the right token: a wrong setting, or
// somebody who guesses. At most once a minute, so nobody can fill the log.
func (s *Server) warnToken(r *http.Request) {
	s.refusedMu.Lock()
	defer s.refusedMu.Unlock()
	s.refused++
	if !s.lastRefused.IsZero() && time.Since(s.lastRefused) < time.Minute {
		return
	}
	s.Log.WarnContext(r.Context(), "api: refused, the token is missing or wrong", "from", r.RemoteAddr, "times", s.refused)
	s.refused, s.lastRefused = 0, time.Now()
}

// validToken reports whether token is the right one. Comparing hashes
// takes the same time whatever the token's content or length.
func (s *Server) validToken(token string) bool {
	got, want := sha256.Sum256([]byte(token)), sha256.Sum256([]byte(s.Token))
	return s.Token != "" && subtle.ConstantTimeCompare(got[:], want[:]) == 1
}

func (s *Server) writeError(w http.ResponseWriter, status int, msg string) {
	s.writeJSON(w, status, wire.Error{Error: msg})
}

func (s *Server) writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		s.Log.Debug("api: could not send response", "err", err)
	}
}
