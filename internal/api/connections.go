package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/trapcat-net/trapcat/internal/back"
	"github.com/trapcat-net/trapcat/internal/config"
	"github.com/trapcat-net/trapcat/internal/event"
	"github.com/trapcat-net/trapcat/internal/score"
)

// Limits on what a caller may send. Names and IDs come from users, so
// they are untrusted even when the calling service is not.
const (
	maxBody            = 16 << 10
	maxIdentifiers     = 16
	maxIdentifierKey   = 32
	maxIdentifierValue = 256
)

type connectionRequest struct {
	IP          string            `json:"ip"`
	Service     string            `json:"service"` // may be empty if only one service is configured
	Identifiers map[string]string `json:"identifiers"`
}

type connectionResponse struct {
	Action  string           `json:"action"` // allow, flag or block
	Score   int              `json:"score"`
	Signals []signalResponse `json:"signals"`
	Code    string           `json:"code,omitempty"`         // only for block: lets the user appeal
	Trial   bool             `json:"trial,omitempty"`        // the action would be block without trial mode
	Back    *back.Report     `json:"back,omitempty"`         // set if this is a banned user coming back
	Wait    int              `json:"wait_seconds,omitempty"` // only for block: the user may come back after this
}

type signalResponse struct {
	Name   string `json:"name"`
	Weight int    `json:"weight"`
	Reason string `json:"reason"`
}

// connection judges one connection and answers with the decision.
func (s *Server) connection(w http.ResponseWriter, r *http.Request) {
	var req connectionRequest
	if !s.read(w, r, &req) {
		return
	}
	d, status, err := s.judge(r.Context(), req)
	if err != nil {
		s.writeError(w, status, err.Error())
		return
	}
	resp := connectionResponse{Action: d.Action.String(), Score: d.Score, Signals: []signalResponse{}, Code: d.Code, Trial: d.Trial, Back: d.Back, Wait: waitSeconds(d)}
	for _, sig := range d.Signals {
		resp.Signals = append(resp.Signals, signalResponse{Name: sig.Name, Weight: sig.Weight, Reason: sig.Reason})
	}
	s.writeJSON(w, http.StatusOK, resp)
}

func waitSeconds(d score.Decision) int { return int(math.Ceil(d.Wait.Seconds())) }

// judge checks the request and gets the decision. The error is safe to
// show to the caller, together with the HTTP status.
func (s *Server) judge(ctx context.Context, req connectionRequest) (score.Decision, int, error) {
	ev, err := s.event(req)
	if err != nil {
		return score.Decision{}, http.StatusBadRequest, err
	}
	d, err := s.Judge.Handle(ctx, ev)
	if err != nil {
		s.Log.ErrorContext(ctx, "api: connection not fully handled", "ip", ev.IP, "err", err)
		// If only the firewall failed, the decision still stands, and
		// the caller can refuse the connection itself.
		if d.Action != score.Block {
			return d, http.StatusInternalServerError, errors.New("could not judge the connection")
		}
	}
	return d, http.StatusOK, nil
}

// read decodes the request body into v. If that fails it answers with
// the error and returns false.
func (s *Server) read(w http.ResponseWriter, r *http.Request, v any) bool {
	err := decode(http.MaxBytesReader(w, r.Body, maxBody), v)
	if err == nil {
		return true
	}
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		s.writeError(w, http.StatusRequestEntityTooLarge, "request is too large")
	} else {
		s.writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
	}
	return false
}

// decode reads exactly one JSON value and refuses unknown fields, so a
// typo in an integration is noticed instead of ignored.
func decode(r io.Reader, v any) error {
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		if err != nil {
			return err
		}
		return errors.New("unexpected data after the JSON object")
	}
	return nil
}

// event checks the request and turns it into an event.
func (s *Server) event(req connectionRequest) (event.Event, error) {
	ip, err := parseIP(req.IP)
	if err != nil {
		return event.Event{}, err
	}
	svc, err := s.service(req.Service)
	if err != nil {
		return event.Event{}, err
	}
	if err := checkIdentifiers(req.Identifiers); err != nil {
		return event.Event{}, err
	}
	return event.Event{
		Time:        time.Now(),
		IP:          ip,
		Port:        svc.Port,
		Protocol:    event.Protocol(strings.ToLower(svc.Protocol)),
		Service:     svc.Name,
		Identifiers: req.Identifiers,
	}, nil
}

func parseIP(s string) (netip.Addr, error) {
	ip, err := netip.ParseAddr(s)
	if err != nil || ip.Zone() != "" {
		return netip.Addr{}, fmt.Errorf("ip: %q is not an IP address (send it without a port)", s)
	}
	return ip.Unmap(), nil
}

func checkIdentifiers(ids map[string]string) error {
	if len(ids) > maxIdentifiers {
		return fmt.Errorf("identifiers: at most %d are allowed", maxIdentifiers)
	}
	for k, v := range ids {
		if k == "" || len(k) > maxIdentifierKey {
			return fmt.Errorf("identifiers: names must be 1-%d bytes long", maxIdentifierKey)
		}
		if len(v) > maxIdentifierValue {
			return fmt.Errorf("identifiers: %q is longer than %d bytes", k, maxIdentifierValue)
		}
	}
	return nil
}

func (s *Server) service(name string) (config.Service, error) {
	if name == "" {
		if len(s.Services) == 1 {
			return s.Services[0], nil
		}
		return config.Service{}, errors.New("service: required when several services are configured")
	}
	for _, svc := range s.Services {
		if svc.Name == name {
			return svc, nil
		}
	}
	return config.Service{}, fmt.Errorf("service: no service named %q in the config", name)
}
