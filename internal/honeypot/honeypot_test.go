package honeypot

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/trapcat-net/trapcat/internal/store"
)

var attacker = netip.MustParseAddr("203.0.113.7")

// recorder is a Store that remembers what the honeypot did.
type recorder struct {
	mu       sync.Mutex
	attempts []store.Attempt
	trapped  []store.Trapped
}

func (r *recorder) RecordAttempt(_ context.Context, a store.Attempt) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.attempts = append(r.attempts, a)
	return "", nil
}

func (r *recorder) AddTrapped(_ context.Context, t store.Trapped) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.trapped = append(r.trapped, t)
	return nil
}

func (r *recorder) counts() (int, int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.attempts), len(r.trapped)
}

func newServer(st Store) *Server {
	return &Server{Store: st, Remember: true, Log: slog.New(slog.DiscardHandler)}
}

// --- What is remembered, tested directly so it needs no real attacker IP. ---

func TestTrapRecordsAndRemembers(t *testing.T) {
	r := &recorder{}
	s := newServer(r)
	s.port = 2222
	s.trap(context.Background(), attacker)

	if a, b := r.counts(); a != 1 || b != 1 {
		t.Fatalf("got %d attempts, %d trapped", a, b)
	}
	at := r.attempts[0]
	if at.Service != Service || at.Action != "block" || at.Score != 100 || at.IP != attacker || len(at.Reasons) != 1 {
		t.Fatalf("attempt: %+v", at)
	}
	if got := r.trapped[0]; got.IP != attacker || got.Last.IsZero() || !got.Expires.IsZero() || !strings.Contains(at.Reasons[0], "honeypot") {
		t.Fatalf("trapped: %+v", got)
	}
}

func TestRememberedForAWhile(t *testing.T) {
	r := &recorder{}
	s := newServer(r)
	s.RememberFor = time.Hour
	s.trap(context.Background(), attacker)
	if d := time.Until(r.trapped[0].Expires); d < 59*time.Minute || d > time.Hour+time.Minute {
		t.Fatalf("expires in %v", d)
	}
}

func TestRememberingCanBeOff(t *testing.T) {
	r := &recorder{}
	s := newServer(r)
	s.Remember = false
	s.trap(context.Background(), attacker)
	if a, b := r.counts(); a != 1 || b != 0 {
		t.Fatalf("it is off: got %d attempts, %d trapped", a, b)
	}
}

func TestLoopbackIsRecordedButNotRemembered(t *testing.T) {
	r := &recorder{}
	s := newServer(r)
	s.trap(context.Background(), netip.MustParseAddr("127.0.0.1"))
	if a, b := r.counts(); a != 1 || b != 0 {
		t.Fatalf("loopback should be recorded, not remembered: %d attempts, %d trapped", a, b)
	}
}

// --- The listener, over a real local connection. ---

func serve(t *testing.T, s *Server) (string, context.CancelFunc) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx, ln) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("Serve: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Error("Serve did not stop")
		}
	})
	return ln.Addr().String(), cancel
}

func TestConnectingTriggersTheTrap(t *testing.T) {
	r := &recorder{}
	s := newServer(r)
	s.Banner = "hello\r\n"
	addr, _ := serve(t, s)

	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 5)
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := conn.Read(buf); err != nil || string(buf) != "hello" {
		t.Fatalf("banner: %q %v", buf, err)
	}
	_ = conn.Close()
	waitFor(t, func() bool { a, _ := r.counts(); return a == 1 })
}

func TestShutdownReleasesHeldConnections(t *testing.T) {
	r := &recorder{}
	addr, cancel := serve(t, newServer(r))
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	waitFor(t, func() bool { a, _ := r.counts(); return a == 1 })

	cancel() // shutdown must release the held connection, not wait out holdTime
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := conn.Read(make([]byte, 1)); err == nil {
		t.Fatal("held connection should be closed on shutdown")
	}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met in time")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// flaky fails to accept a few times, like a server with too many open files.
type flaky struct {
	net.Listener
	mu    sync.Mutex
	fails int
}

func (f *flaky) Accept() (net.Conn, error) {
	f.mu.Lock()
	f.fails--
	left := f.fails
	f.mu.Unlock()
	if left >= 0 {
		return nil, errors.New("too many open files")
	}
	return f.Listener.Accept()
}

func TestGoesOnAfterAcceptErrors(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	r := &recorder{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- newServer(r).Serve(ctx, &flaky{Listener: ln, fails: 3}) }()
	conn, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	waitFor(t, func() bool { a, _ := r.counts(); return a == 1 })
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("an error here would stop the whole agent: %v", err)
	}
}
