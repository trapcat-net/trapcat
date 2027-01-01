package api

import (
	"net/http"
	"sync"
	"time"

	"github.com/trapcat-net/trapcat/internal/score"
)

// The gate is for a web server such as nginx, which asks about every request
// before it passes it on. It knows only the IP of the visitor.

const (
	// gateTime is how long an answer counts. A page is many requests, and
	// they are one visit.
	gateTime = 10 * time.Second
	maxGate  = 10_000
)

// gateCache remembers the latest answers. A ban or unban empties it.
type gateCache struct {
	mu       sync.Mutex
	revision int64
	answers  map[string]gateAnswer
}

type gateAnswer struct {
	d     score.Decision
	until time.Time
}

func (c *gateCache) get(key string, revision int64, now time.Time) (score.Decision, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.revision != revision || len(c.answers) >= maxGate {
		c.revision, c.answers = revision, nil
	}
	a, ok := c.answers[key]
	return a.d, ok && now.Before(a.until)
}

func (c *gateCache) put(key string, revision int64, a gateAnswer) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.revision != revision {
		return
	}
	if c.answers == nil {
		c.answers = map[string]gateAnswer{}
	}
	c.answers[key] = a
}

// gate answers 204 if the visitor may go on and 403 if not, with the appeal
// code in a header.
func (s *Server) gate(w http.ResponseWriter, r *http.Request) {
	ip, err := parseIP(r.Header.Get("X-Real-IP"))
	if err != nil {
		s.writeError(w, http.StatusBadRequest, "the header X-Real-IP must be the IP of the visitor")
		return
	}
	revision, err := s.Store.Revision(r.Context())
	if err != nil {
		s.Log.ErrorContext(r.Context(), "api: could not read the bans", "err", err)
		s.writeError(w, http.StatusInternalServerError, "could not judge the connection")
		return
	}
	service := r.URL.Query().Get("service")
	key, now := ip.String()+" "+service, time.Now()
	d, known := s.gates.get(key, revision, now)
	if !known {
		var status int
		if d, status, err = s.judge(r.Context(), connectionRequest{IP: ip.String(), Service: service}); err != nil {
			s.writeError(w, status, err.Error())
			return
		}
		s.gates.put(key, revision, gateAnswer{d, now.Add(gateTime)})
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Trapcat-Action", d.Action.String())
	if d.Action != score.Block {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if d.Code != "" {
		w.Header().Set("X-Trapcat-Code", d.Code)
	}
	w.WriteHeader(http.StatusForbidden)
}
