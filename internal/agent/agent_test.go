package agent

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/trapcat-net/trapcat/internal/config"
	"github.com/trapcat-net/trapcat/internal/event"
	"github.com/trapcat-net/trapcat/internal/firewall"
	"github.com/trapcat-net/trapcat/internal/score"
	"github.com/trapcat-net/trapcat/internal/signals"
	"github.com/trapcat-net/trapcat/internal/store"
)

var (
	ctx    = context.Background()
	banned = netip.MustParseAddr("203.0.113.7")
	clean  = netip.MustParseAddr("198.51.100.1")
)

type fixed struct {
	sigs []signals.Signal
	err  error
}

func (fixed) Name() string { return "fixed" }
func (f fixed) Collect(context.Context, event.Event) ([]signals.Signal, error) {
	return f.sigs, f.err
}

type recorder struct{ blocks, notes int }

func (r *recorder) Notify(_ context.Context, _ event.Event, d score.Decision) error {
	r.notes++
	if d.Action == score.Block {
		r.blocks++
	}
	return nil
}

func testConfig(t *testing.T) config.Config {
	t.Helper()
	cfg := config.Default()
	cfg.Protect = []config.Service{{Name: "game-server", Port: 40000, Protocol: "udp"}}
	cfg.Storage.Path = filepath.Join(t.TempDir(), "trapcat.db")
	cfg.Detection.ListsDir = t.TempDir() // empty: no lists downloaded
	cfg.Detection.ProvidersURL = ""
	return cfg
}

func newTestAgent(t *testing.T, extra ...signals.Collector) (*Agent, *recorder) {
	t.Helper()
	a, err := New(ctx, testConfig(t), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	r := &recorder{}
	a.Notifier = r
	a.Collectors = append(a.Collectors, extra...)
	if err := a.Store.AddBan(ctx, store.Ban{IP: banned, Reason: "test"}); err != nil {
		t.Fatal(err)
	}
	return a, r
}

func ev(ip netip.Addr) event.Event {
	return event.Event{Time: time.Now(), IP: ip, Port: 40000, Protocol: event.UDP, Service: "game-server"}
}

func TestCleanIPIsAllowed(t *testing.T) {
	a, r := newTestAgent(t)
	d, err := a.Handle(ctx, ev(clean))
	if err != nil || d.Action != score.Allow {
		t.Fatalf("got %v %v, want allow", d.Action, err)
	}
	if r.blocks+r.notes != 0 {
		t.Fatal("allowed connection should not block or notify")
	}
}

func TestBannedIPAloneIsOnlyFlagged(t *testing.T) {
	a, r := newTestAgent(t)
	d, err := a.Handle(ctx, ev(banned))
	if err != nil || d.Action != score.Flag {
		t.Fatalf("got %v %v, want flag", d.Action, err)
	}
	if r.blocks != 0 || r.notes != 1 {
		t.Fatalf("flag should notify without blocking: %+v", r)
	}
}

func TestBannedIPPlusAnotherSignalIsBlocked(t *testing.T) {
	a, r := newTestAgent(t, fixed{sigs: []signals.Signal{{Name: "vpn", Weight: 30, Reason: "VPN"}}})
	d, err := a.Handle(ctx, ev(banned))
	if err != nil || d.Action != score.Block {
		t.Fatalf("got %v %v, want block", d.Action, err)
	}
	if r.blocks != 1 || r.notes != 1 {
		t.Fatalf("block should enforce and notify: %+v", r)
	}
}

func TestFailingCollectorDoesNotStopPipeline(t *testing.T) {
	a, _ := newTestAgent(t, fixed{err: errors.New("source down")})
	d, err := a.Handle(ctx, ev(banned))
	if err != nil || d.Action != score.Flag {
		t.Fatalf("got %v %v, want flag from the working collector", d.Action, err)
	}
}

func TestEvaluateDoesNotAct(t *testing.T) {
	a, r := newTestAgent(t, fixed{sigs: []signals.Signal{{Name: "vpn", Weight: 30, Reason: "VPN"}}})
	d, err := a.Evaluate(ctx, ev(banned))
	if err != nil || d.Action != score.Block {
		t.Fatalf("got %v %v, want block", d.Action, err)
	}
	if r.blocks+r.notes != 0 {
		t.Fatalf("Evaluate must not block or notify: %+v", r)
	}
}

func TestBansSurviveRestart(t *testing.T) {
	cfg := testConfig(t)
	log := slog.New(slog.DiscardHandler)
	a, err := New(ctx, cfg, log)
	if err != nil {
		t.Fatal(err)
	}
	_ = a.Store.AddBan(ctx, store.Ban{IP: banned})
	_ = a.Close()

	a, err = New(ctx, cfg, log)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close() }()
	if d, _ := a.Evaluate(ctx, ev(banned)); d.Action != score.Flag {
		t.Fatalf("ban should still be there after restart, got %v", d.Action)
	}
}

func TestInvalidEventIsRejected(t *testing.T) {
	a, _ := newTestAgent(t)
	if _, err := a.Handle(ctx, event.Event{}); err == nil {
		t.Fatal("invalid event should be rejected")
	}
}

func TestFirewallThatDoesNotRun(t *testing.T) {
	cfg := testConfig(t)
	cfg.Actions.Firewall = config.FirewallNFTables
	var log bytes.Buffer
	a, err := New(ctx, cfg, slog.New(slog.NewTextHandler(&log, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if f := a.firewall(); f.Problem != "trapcat firewall is not running" {
		t.Fatalf("got %+v", f)
	}
	c, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	a.watchFirewall(c, 10*time.Millisecond)
	if n := strings.Count(log.String(), "banned IPs are not blocked on the firewall"); n != 1 {
		t.Fatalf("logged %d times, want once:\n%s", n, log.String())
	}
	if err := firewall.WriteState(a.FirewallState, firewall.State{At: time.Now(), Blocked: 3}); err != nil {
		t.Fatal(err)
	}
	if f := a.firewall(); f.Problem != "" || f.Blocked != 3 {
		t.Fatalf("got %+v", f)
	}
}

func TestRunStopsOnCancel(t *testing.T) {
	a, _ := newTestAgent(t)
	c, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- a.Run(c) }()
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not stop after cancel")
	}
}

// runningNotifier records whether the agent started it.
type runningNotifier struct{ started chan struct{} }

func (runningNotifier) Notify(context.Context, event.Event, score.Decision) error { return nil }
func (n runningNotifier) Run(ctx context.Context) {
	close(n.started)
	<-ctx.Done()
}

func TestRunStartsBackgroundNotifier(t *testing.T) {
	a, _ := newTestAgent(t)
	n := runningNotifier{started: make(chan struct{})}
	a.Notifier = n
	c, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- a.Run(c) }()
	select {
	case <-n.started:
	case <-time.After(5 * time.Second):
		t.Fatal("the notifier was not started")
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// Without the bans, "allow" would tell the service to let banned users in
// instead of using its own copy of the ban list.
func TestNoAnswerWithoutTheBans(t *testing.T) {
	a, r := newTestAgent(t)
	_ = a.Store.Close()
	if d, err := a.Handle(ctx, ev(banned)); !errors.Is(err, signals.ErrBans) {
		t.Fatalf("got %v %v, want ErrBans", d.Action, err)
	}
	a.Collectors = append(a.Collectors, fixed{sigs: []signals.Signal{{Name: "x", Weight: 100}}})
	if d, err := a.Handle(ctx, ev(banned)); err != nil || d.Action != score.Block || r.blocks != 1 {
		t.Fatalf("got %v %v, want a block, because the other signal is enough", d.Action, err)
	}
}

// Anybody can be tricked into connecting to the honeypot, so it must not
// keep a user out, not even with banned_ip_blocks on.
func TestHoneypotAloneNeverKeepsAnyoneOut(t *testing.T) {
	cfg := testConfig(t)
	cfg.Detection.BannedIPBlocks = true
	a, err := New(ctx, cfg, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close() }()
	if err := a.Store.AddTrapped(ctx, store.Trapped{IP: clean, Last: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if d, err := a.Handle(ctx, ev(clean)); err != nil || d.Action != score.Allow || len(d.Signals) != 1 {
		t.Fatalf("got %+v %v, want allow with one signal", d, err)
	}
}
