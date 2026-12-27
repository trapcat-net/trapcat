// Package honeypot runs a decoy port. Anyone who connects to it is, by
// definition, poking at something they should not: no real user ever
// talks to it. Trapcat records the connection, bans the address, and
// then holds the connection open and idle (a "tarpit") so that scanning
// Trapcat costs the attacker time.
//
// The honeypot never sends malware and never touches the caller's
// machine. It only watches, bans, and wastes the attacker's time.
package honeypot

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"sync"
	"time"

	"github.com/trapcat-net/trapcat/internal/store"
)

// Service is the service name recorded for honeypot hits.
const Service = "honeypot"

const (
	// maxOpen caps how many tarpit connections are held at once, so a
	// flood cannot exhaust memory or file descriptors. Extra connections
	// are still recorded and banned, then closed at once.
	maxOpen = 256
	// maxPending is how many connections are handled at once, held or
	// waiting to be recorded. Beyond it they are closed unseen, because
	// protecting the real services matters more.
	maxPending = 512
	// maxBackoff is the longest wait after a connection could not be accepted.
	maxBackoff = time.Second
	// holdTime is how long a trapped connection is kept open and idle.
	holdTime = 30 * time.Second
)

// Store is what the honeypot needs to remember and ban attackers.
type Store interface {
	RecordAttempt(ctx context.Context, a store.Attempt) error
	AddBan(ctx context.Context, b store.Ban) error
	Ban(ctx context.Context, ip netip.Addr) (store.Ban, error)
}

// Server is the decoy listener.
type Server struct {
	Store  Store
	Ban    bool          // ban addresses that connect
	BanFor time.Duration // 0 means forever
	Banner string        // optional text sent to make the port look real
	Log    *slog.Logger

	port    int           // the port being protected, for the ban reason
	sem     chan struct{} // limits held connections
	pending chan struct{} // limits connections altogether
	saving  sync.Mutex    // one hit is saved at a time, so a flood cannot crowd out real users
}

// Serve accepts decoy connections on ln until ctx is done, then stops.
// It closes ln. When a connection cannot be accepted, for example because
// there are too many open files, it waits and goes on: a flooded honeypot
// must not take the protection of the real services down.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	s.sem = make(chan struct{}, maxOpen)
	s.pending = make(chan struct{}, maxPending)
	if ap, err := netip.ParseAddrPort(ln.Addr().String()); err == nil {
		s.port = int(ap.Port())
	}
	stop := context.AfterFunc(ctx, func() { _ = ln.Close() })
	defer stop()
	defer func() { _ = ln.Close() }()

	var wg sync.WaitGroup
	defer wg.Wait()
	backoff := time.Duration(0)
	for {
		conn, err := ln.Accept()
		if ctx.Err() != nil {
			if err == nil {
				_ = conn.Close()
			}
			return nil
		}
		if errors.Is(err, net.ErrClosed) {
			return fmt.Errorf("honeypot accept: %w", err)
		}
		if err != nil {
			backoff = min(max(2*backoff, 5*time.Millisecond), maxBackoff)
			s.Log.WarnContext(ctx, "honeypot: could not accept a connection, trying again", "err", err)
			select {
			case <-ctx.Done():
			case <-time.After(backoff):
			}
			continue
		}
		backoff = 0
		select {
		case s.pending <- struct{}{}:
			wg.Go(func() {
				defer func() { <-s.pending }()
				s.handle(ctx, conn)
			})
		default:
			_ = conn.Close()
		}
	}
}

// handle traps one connection: it records and bans the address, then
// holds the connection open and idle until holdTime or shutdown.
func (s *Server) handle(ctx context.Context, conn net.Conn) {
	defer func() { _ = conn.Close() }()

	ip, ok := remoteIP(conn)
	if !ok {
		return
	}
	s.trap(ctx, ip)

	select {
	case s.sem <- struct{}{}:
		defer func() { <-s.sem }()
	default:
		return // too many held already; drop this one at once
	}
	s.tarpit(ctx, conn)
}

// trap records the hit and bans the address.
func (s *Server) trap(ctx context.Context, ip netip.Addr) {
	s.saving.Lock()
	defer s.saving.Unlock()
	if ctx.Err() != nil {
		return
	}
	now := time.Now()
	reason := fmt.Sprintf("connected to the honeypot on port %d", s.port)
	if err := s.Store.RecordAttempt(ctx, store.Attempt{
		IP: ip, Service: Service, Action: "block", Score: 100, Reasons: []string{reason}, Last: now,
	}); err != nil && ctx.Err() == nil {
		s.Log.WarnContext(ctx, "honeypot: could not record the hit", "ip", ip, "err", err)
	}
	s.Log.InfoContext(ctx, "honeypot hit", "ip", ip, "port", s.port)

	// Do not ban loopback: that is the admin testing from the same
	// machine, and banning it would be a surprise.
	if !s.Ban || ip.IsLoopback() {
		return
	}
	ban := store.Ban{IP: ip, Reason: reason, Created: now}
	if s.BanFor > 0 {
		ban.Expires = now.Add(s.BanFor)
	}
	// Leave a longer ban alone, so that it keeps its reason.
	if old, err := s.Store.Ban(ctx, ip); err == nil && !ban.Outlasts(old) {
		return
	}
	if err := s.Store.AddBan(ctx, ban); err != nil && ctx.Err() == nil {
		s.Log.WarnContext(ctx, "honeypot: could not ban", "ip", ip, "err", err)
	}
}

// tarpit keeps the connection open and idle, so the attacker waits.
func (s *Server) tarpit(ctx context.Context, conn net.Conn) {
	_ = conn.SetDeadline(time.Now().Add(holdTime))
	if s.Banner != "" {
		_, _ = conn.Write([]byte(s.Banner))
	}
	// Block on a read we never expect to satisfy. It returns when the
	// attacker gives up, holdTime passes, or we shut down. Their
	// scanner's connection is tied up the whole time.
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = conn.Read(make([]byte, 256))
	}()
	select {
	case <-ctx.Done():
	case <-done:
	}
}

// remoteIP returns the connecting address, without the port.
func remoteIP(conn net.Conn) (netip.Addr, bool) {
	ap, err := netip.ParseAddrPort(conn.RemoteAddr().String())
	if err != nil {
		return netip.Addr{}, false
	}
	return ap.Addr().Unmap(), true
}
