package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"

	"github.com/trapcat-net/trapcat/internal/event"
	"github.com/trapcat-net/trapcat/internal/store"
	"github.com/trapcat-net/trapcat/internal/wire"
)

// The simple API is for script languages that can send a form but neither
// headers nor JSON. The token is a form field, and answers are plain text.

// How many bans one page of the ban list holds.
const (
	defaultPage = 50
	maxPage     = 1000
)

// simple reads the form, checks the token and refuses unknown fields, so
// a typo in an integration is noticed instead of ignored.
func (s *Server) simple(next func(http.ResponseWriter, *http.Request, url.Values), fields ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		err := r.ParseForm()
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			s.writeText(w, http.StatusRequestEntityTooLarge, "error: request is too large")
			return
		}
		// Only the body counts: a token in the URL would end up in logs.
		form := r.PostForm
		if !s.validToken(form.Get("token")) {
			s.warnToken(r)
			s.writeText(w, http.StatusUnauthorized, "error: missing or wrong API token")
			return
		}
		if err != nil {
			s.writeText(w, http.StatusBadRequest, "error: invalid form")
			return
		}
		for name, values := range form {
			if name != "token" && !slices.Contains(fields, name) {
				s.writeText(w, http.StatusBadRequest, fmt.Sprintf("error: unknown field %q", name))
				return
			}
			form.Set(name, toUTF8(values[0]))
		}
		next(w, r, form)
	}
}

// toUTF8 converts text of older programs, which use the Windows code page.
func toUTF8(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	out, err := charmap.Windows1252.NewDecoder().String(s)
	if err != nil {
		return s
	}
	return out
}

// identifiers returns the name and client ID of a form.
func identifiers(form url.Values) map[string]string {
	ids := map[string]string{}
	for _, k := range []string{event.IDName, event.IDClientID} {
		if v := form.Get(k); v != "" {
			ids[k] = v
		}
	}
	return ids
}

// simpleConnection answers with the action and the score, and an appeal
// code if there is one, like "block 85 K7M-4QX". For a cooldown it is the
// time left in seconds, like "block 100 wait 240".
func (s *Server) simpleConnection(w http.ResponseWriter, r *http.Request, form url.Values) {
	d, status, err := s.judge(r.Context(), connectionRequest{
		IP: form.Get("ip"), Service: form.Get("service"), Identifiers: identifiers(form),
	})
	if err != nil {
		s.writeText(w, status, "error: "+err.Error())
		return
	}
	if wait := waitSeconds(d); wait > 0 {
		s.writeText(w, http.StatusOK, fmt.Sprintf("%s %d wait %d", d.Action, d.Score, wait))
		return
	}
	s.writeText(w, http.StatusOK, strings.TrimSpace(fmt.Sprintf("%s %d %s", d.Action, d.Score, d.Code)))
}

// simpleBan bans a user and answers "ok".
func (s *Server) simpleBan(w http.ResponseWriter, r *http.Request, form url.Values) {
	req := wire.BanRequest{IP: form.Get("ip"), Reason: form.Get("reason"), BannedBy: form.Get("banned_by"), Identifiers: identifiers(form)}
	if raw := form.Get("duration_seconds"); raw != "" {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			s.writeText(w, http.StatusBadRequest, "error: duration_seconds: must be a whole number")
			return
		}
		req.DurationSeconds = n
	}
	if _, status, err := s.addBan(r.Context(), req); err != nil {
		s.writeText(w, status, "error: "+err.Error())
		return
	}
	s.writeText(w, http.StatusCreated, "ok")
}

// banList is the ban list as text, kept until a ban changes.
type banList struct {
	mu      sync.Mutex
	version string // empty until the list is first asked for
	lines   []string
}

// get returns the current list and its version. The version includes when
// the list was made, so a replaced database never looks unchanged.
func (l *banList) get(ctx context.Context, st Store) (string, []string, error) {
	rev, err := st.Revision(ctx)
	if err != nil {
		return "", nil, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if made, ok := strings.CutPrefix(l.version, strconv.FormatInt(rev, 10)+"-"); ok && made != "" {
		return l.version, l.lines, nil
	}
	bans, err := st.Bans(ctx)
	if err != nil {
		return "", nil, err
	}
	// Newest first: a service that has no room for all keeps those.
	slices.SortStableFunc(bans, func(a, b store.Ban) int { return b.Created.Compare(a.Created) })
	lines := make([]string, 0, len(bans))
	for _, b := range bans {
		expires := int64(0)
		if !b.Expires.IsZero() {
			expires = b.Expires.Unix()
		}
		lines = append(lines, b.Range()+" "+strconv.FormatInt(expires, 10))
	}
	l.version, l.lines = fmt.Sprintf("%d-%d", rev, time.Now().UnixNano()), lines
	return l.version, l.lines, nil
}

// simpleBans sends the ban list in pages. The first line is the version
// and where the next page starts, 0 after the last page.
func (s *Server) simpleBans(w http.ResponseWriter, r *http.Request, form url.Values) {
	offset, limit := 0, defaultPage
	for name, v := range map[string]*int{"offset": &offset, "limit": &limit} {
		if raw := form.Get(name); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n < 0 {
				s.writeText(w, http.StatusBadRequest, "error: "+name+": must be a whole number from 0")
				return
			}
			*v = n
		}
	}
	if limit < 1 || limit > maxPage {
		s.writeText(w, http.StatusBadRequest, fmt.Sprintf("error: limit: must be between 1 and %d", maxPage))
		return
	}
	version, lines, err := s.list.get(r.Context(), s.Store)
	if err != nil {
		s.Log.ErrorContext(r.Context(), "api: database error", "path", r.URL.Path, "err", err)
		s.writeText(w, http.StatusInternalServerError, "error: "+errDatabase.Error())
		return
	}
	if s.Trial { // the copy is only there to refuse users
		version, lines = "trial", nil
	}
	same := form.Get("version") == version
	if offset == 0 && same {
		s.writeText(w, http.StatusOK, "same")
		return
	}
	if offset > 0 && !same {
		s.writeText(w, http.StatusConflict, "error: the list changed, start again")
		return
	}
	page := lines[min(offset, len(lines)):]
	next := 0
	if len(page) > limit {
		page, next = page[:limit], offset+limit
	}
	s.writeText(w, http.StatusOK, strings.Join(append([]string{version + " " + strconv.Itoa(next)}, page...), "\n"))
}

func (s *Server) writeText(w http.ResponseWriter, status int, text string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	if _, err := io.WriteString(w, text+"\n"); err != nil { //nolint:gosec // G705: plain text, which no browser runs
		s.Log.Debug("api: could not send response", "err", err)
	}
}
