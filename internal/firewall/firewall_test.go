package firewall

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/trapcat-net/trapcat/internal/store"
)

var ctx = context.Background()

func ip(s string) netip.Addr { return netip.MustParseAddr(s) }

func prefixes(b Blocks) string {
	var out []string
	for _, p := range b.sorted() {
		out = append(out, show(p))
	}
	return strings.Join(out, " ")
}

// fake is a firewall that remembers what it blocks.
type fake struct {
	mu      sync.Mutex
	blocks  Blocks
	applied int
	broken  error
	fails   error
}

// change lets a test change or read it while the follower runs.
func (f *fake) change(do func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	do()
}

func (f *fake) Apply(_ context.Context, b Blocks) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fails != nil {
		return f.fails
	}
	f.applied++
	f.blocks = b
	return nil
}

func (f *fake) Working(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.broken != nil {
		return f.broken
	}
	if f.blocks == nil {
		return errors.New("gone")
	}
	return nil
}

func (f *fake) Clear(context.Context) error {
	f.change(func() { f.blocks = nil })
	return nil
}

func (f *fake) blocked() (s string) {
	f.change(func() { s = prefixes(f.blocks) })
	return s
}

// logText is a log that a test can read while the follower writes.
type logText struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *logText) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *logText) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

func newFollower(t *testing.T) (*Follower, *store.Memory, *fake, *logText) {
	t.Helper()
	st, fw, log := store.NewMemory(), &fake{}, &logText{}
	return &Follower{
		Store: st, Backend: fw, StatePath: filepath.Join(t.TempDir(), "firewall.json"),
		Log:      slog.New(slog.NewTextHandler(log, nil)),
		loggedIn: func() []netip.Addr { return nil }, own: func() []netip.Addr { return nil },
	}, st, fw, log
}

func ban(t *testing.T, st store.Store, addr string, d time.Duration) {
	t.Helper()
	b := store.Ban{IP: ip(addr), Reason: "x"}
	if d > 0 {
		b.Expires = time.Now().Add(d)
	}
	if err := st.AddBan(ctx, b); err != nil {
		t.Fatal(err)
	}
}

func TestPlan(t *testing.T) {
	f, st, _, _ := newFollower(t)
	f.Never = []netip.Prefix{netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("2001:db8:9::1/128")}
	admins := []netip.Addr{ip("203.0.113.50")}
	f.loggedIn = func() []netip.Addr { return admins }
	f.own = func() []netip.Addr { return []netip.Addr{ip("203.0.113.60")} }
	for _, a := range []string{
		"203.0.113.7", "2001:db8:1:2::5", // blocked
		"198.51.100.4", "2001:db8:9::77", "203.0.113.50", "203.0.113.60", "203.0.113.70", // somebody needs them
		"127.0.0.1", "10.0.0.5", "192.168.1.9", "172.17.0.2", "100.64.1.1", "169.254.169.254", "::1", "fe80::1", "fd00::1",
	} {
		ban(t, st, a, 0)
	}
	if err := st.AddTrusted(ctx, store.Trusted{IP: ip("203.0.113.70"), Name: "Brother"}); err != nil {
		t.Fatal(err)
	}
	blocks, refused, err := f.Plan(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := prefixes(blocks); got != "203.0.113.7 2001:db8:1:2::/64" {
		t.Errorf("blocked %s", got)
	}
	if len(refused) != 14 {
		t.Errorf("%d are open, want 14: %v", len(refused), refused)
	}

	admins = nil // logged out
	if blocks, _, _ = f.Plan(ctx); len(blocks) != 2 {
		t.Errorf("an admin who logged out is blocked: %s", prefixes(blocks))
	}
}

func TestPlanDecoy(t *testing.T) {
	f, st, _, _ := newFollower(t)
	now := time.Now()
	for _, tr := range []store.Trapped{
		{IP: ip("203.0.113.1"), Last: now.Add(-time.Hour)},
		{IP: ip("203.0.113.2"), Last: now.Add(-25 * time.Hour)},
		{IP: ip("203.0.113.3"), Last: now.Add(-time.Hour), Expires: now.Add(time.Hour)},
	} {
		if err := st.AddTrapped(ctx, tr); err != nil {
			t.Fatal(err)
		}
	}
	ban(t, st, "203.0.113.1", time.Hour)
	if blocks, _, err := f.Plan(ctx); err != nil || prefixes(blocks) != "203.0.113.1" {
		t.Fatalf("off: blocked %s, %v", prefixes(blocks), err)
	}
	f.DecoyFor = 24 * time.Hour
	blocks, _, err := f.Plan(ctx)
	if err != nil || prefixes(blocks) != "203.0.113.1 203.0.113.3" {
		t.Fatalf("blocked %s, %v", prefixes(blocks), err)
	}
	if left := blocks[netip.MustParsePrefix("203.0.113.1/32")].Sub(now).Round(time.Hour); left != 23*time.Hour {
		t.Errorf("the longer block should count, got %v", left)
	}
	if left := blocks[netip.MustParsePrefix("203.0.113.3/32")].Sub(now).Round(time.Hour); left != time.Hour {
		t.Errorf("forgotten in an hour, but blocked for %v", left)
	}
	ban(t, st, "203.0.113.3", 0)
	if blocks, _, _ = f.Plan(ctx); !blocks[netip.MustParsePrefix("203.0.113.3/32")].IsZero() {
		t.Error("a ban forever ends with the decoy block")
	}
}

func TestRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, st, fw, log := newFollower(t)
		ban(t, st, "203.0.113.7", 0)
		c, cancel := context.WithCancel(ctx)
		done := make(chan error, 1)
		go func() { done <- f.Run(c) }()
		step := func(d time.Duration, want string) {
			t.Helper()
			time.Sleep(d)
			synctest.Wait()
			if got := fw.blocked(); got != want {
				t.Fatalf("blocked %q, want %q\n%s", got, want, log)
			}
		}
		state := func(want string) {
			t.Helper()
			if s := ReadState(f.StatePath); s.Problem != want {
				t.Fatalf("the problem is %q, want %q\n%s", s.Problem, want, log)
			}
		}
		step(0, "203.0.113.7")
		ban(t, st, "203.0.113.8", time.Minute)
		step(2*time.Second, "203.0.113.7 203.0.113.8")
		if err := st.RemoveBan(ctx, ip("203.0.113.7")); err != nil {
			t.Fatal(err)
		}
		step(2*time.Second, "203.0.113.8")
		var before, after int
		fw.change(func() { before = fw.applied })
		step(30*time.Second, "203.0.113.8")
		fw.change(func() { after = fw.applied })
		if after != before {
			t.Errorf("changed the firewall %d times without a reason", after-before)
		}
		step(time.Minute, "")

		ban(t, st, "203.0.113.9", 0)
		step(2*time.Second, "203.0.113.9")
		fw.change(func() { fw.blocks = nil }) // another program emptied the firewall
		step(12*time.Second, "203.0.113.9")
		if !strings.Contains(log.String(), "they are back") {
			t.Error("the log says nothing about it")
		}
		state("")

		fw.change(func() { fw.broken = errors.New("turned off") })
		step(12*time.Second, "203.0.113.9")
		state("turned off")
		step(35*time.Second, "203.0.113.9")
		state("turned off")
		if n := strings.Count(log.String(), "does not work"); n != 1 {
			t.Errorf("logged %d times, want once\n%s", n, log)
		}
		fw.change(func() { fw.broken = nil })
		step(12*time.Second, "203.0.113.9")
		state("")

		fw.change(func() { fw.fails = errors.New("no rights") })
		ban(t, st, "203.0.113.10", 0)
		step(2*time.Second, "203.0.113.9")
		state("no rights")
		fw.change(func() { fw.fails = nil })
		step(2*time.Second, "203.0.113.9 203.0.113.10")
		state("")

		cancel()
		if err := <-done; err != nil || fw.blocked() != "" {
			t.Fatalf("still blocked after the end: %s, %v", fw.blocked(), err)
		}
		state("it is stopped")
		time.Sleep(2 * time.Minute)
		state("trapcat firewall is not running: it is stopped")
	})
}

func TestRunTrial(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, st, fw, _ := newFollower(t)
		f.Trial = true
		ban(t, st, "203.0.113.7", 0)
		c, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		go func() {
			time.Sleep(3 * time.Second)
			synctest.Wait()
			if got := fw.blocked(); got != "" {
				t.Errorf("trial mode blocks %s", got)
			}
		}()
		if err := f.Run(c); err != nil {
			t.Fatal(err)
		}
	})
}

func TestNFTScript(t *testing.T) {
	now := time.Now()
	got := nftScript(Blocks{
		netip.MustParsePrefix("203.0.113.7/32"):    {},
		netip.MustParsePrefix("203.0.113.8/32"):    now.Add(90*time.Second + 1),
		netip.MustParsePrefix("203.0.113.9/32"):    now.Add(-time.Second),
		netip.MustParsePrefix("2001:db8:1:2::/64"): {},
	}, now)
	for _, want := range []string{
		"add table inet trapcat\ndelete table inet trapcat\ntable inet trapcat {",
		"elements = { 203.0.113.7, 203.0.113.8 timeout 91s }",
		"elements = { 2001:db8:1:2::/64 }",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("%q is missing in\n%s", want, got)
		}
	}
	if strings.Contains(nftScript(nil, now), "elements") {
		t.Error("an empty set must have no elements")
	}
}

// rules is a Windows firewall for tests.
type rules map[string]string

func (r rules) run(_ context.Context, args ...string) error {
	name := args[2]
	_, ok := r[name]
	switch args[0] {
	case "add":
		if ok {
			return errors.New("there are two rules with this name now")
		}
		r[name] = args[5]
	case "set":
		r[name] = args[4]
	case "delete":
		delete(r, name)
	}
	if !ok && args[0] != "add" {
		return errors.New("no rules match")
	}
	return nil
}

func TestNetsh(t *testing.T) {
	r := rules{ruleName(0): "remoteip=192.0.2.1", ruleName(2): "remoteip=192.0.2.2"} // left over
	n := &netsh{run: r.run, state: func() error { return nil }}
	b := Blocks{}
	for i := range 2*perRule + 5 {
		b[netip.PrefixFrom(netip.AddrFrom4([4]byte{203, 0, byte(i / 256), byte(i)}), 32)] = time.Time{}
	}
	check := func(want int) {
		t.Helper()
		var got []string
		for _, v := range r {
			got = append(got, strings.Split(strings.TrimPrefix(v, "remoteip="), ",")...)
		}
		slices.Sort(got)
		if len(slices.Compact(got)) != len(b) || len(r) != want {
			t.Fatalf("%d addresses in %d rules, want %d in %d", len(got), len(r), len(b), want)
		}
		if err := n.Working(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if err := n.Apply(ctx, b); err != nil {
		t.Fatal(err)
	}
	check(3)
	for i, p := range b.sorted() {
		if i%2 == 0 {
			delete(b, p)
		}
	}
	if err := n.Apply(ctx, b); err != nil {
		t.Fatal(err)
	}
	check(2)
	clear(r)
	if n.Working(ctx) == nil {
		t.Fatal("the rules are gone and nobody notices")
	}
	if err := n.Apply(ctx, b); err != nil {
		t.Fatal(err)
	}
	check(2)
	if err := n.Clear(ctx); err != nil || len(r) != 0 {
		t.Fatalf("%d rules are left, %v", len(r), err)
	}
	off := fmt.Errorf("off")
	n.state = func() error { return off }
	if !errors.Is(n.Working(ctx), off) {
		t.Error("a firewall that is off counts as working")
	}
}
