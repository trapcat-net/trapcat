package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http/httptest"
	"net/netip"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	tk "modernc.org/tk9.0"

	"github.com/trapcat-net/trapcat/internal/api"
	"github.com/trapcat-net/trapcat/internal/client"
	"github.com/trapcat-net/trapcat/internal/identity"
	"github.com/trapcat-net/trapcat/internal/store"
	"github.com/trapcat-net/trapcat/internal/wire"
)

// The window test opens real windows, so it only runs when asked:
//
//	TRAPCAT_GUI_TEST=1 go test ./cmd/trapcat-gui
//
// Tk must run on the main thread, which only TestMain has.
var (
	windowTested bool
	errWindow    error
)

func TestMain(m *testing.M) {
	if os.Getenv("TRAPCAT_GUI_TEST") != "" {
		runtime.LockOSThread()
		windowTested, errWindow = true, windowTest()
	}
	os.Exit(m.Run())
}

func TestWindow(t *testing.T) {
	if !windowTested {
		t.Skip("set TRAPCAT_GUI_TEST=1 to open real windows")
	}
	if errWindow != nil {
		t.Fatal(errWindow)
	}
}

// evil is a name that would run code if it reached Tcl unescaped.
const evil = `[set ::hacked 1] $x {"} \ ; exit`

func demoStore() *store.Memory {
	m := store.NewMemory()
	ctx, now := context.Background(), time.Now()
	id, _ := identity.ParseClientID("a1b2c3")
	add := func(ip, name, action string, score, tries int, ago time.Duration, reasons ...string) {
		for range tries {
			_, _ = m.RecordAttempt(ctx, store.Attempt{
				IP: netip.MustParseAddr(ip), Service: "game-server", Name: name, ClientID: id,
				Action: action, Score: score, Reasons: reasons, Last: now.Add(-ago),
			})
		}
	}
	add("2001:db8::7", evil, "flag", 60, 1, 5*time.Hour, "IP 2001:db8::7 is on the ban list")
	add("198.51.100.23", "", "flag", 60, 2, 2*time.Hour, "IP 198.51.100.23 is on the ban list")
	add("203.0.113.90", "tom", "flag", 80, 1, 40*time.Minute, `name "tom" is the same as banned user "Tom"`, "IP 203.0.113.90 is on the vpn list", "IP 203.0.113.90 is on the datacenter list")
	add("203.0.113.44", "T0m_99", "block", 100, 17, 3*time.Minute, "client ID belongs to a banned user, ban on 192.0.2.7 (cheating)", `name "T0m_99" is similar to banned user "Tom", ban on 192.0.2.7 (cheating)`, "IP 203.0.113.44 is on the vpn list")
	_ = m.AddBan(ctx, store.Ban{IP: netip.MustParseAddr("192.0.2.7"), Reason: "cheating", Names: []string{"Tom"}, ClientIDs: []identity.ClientID{id}})
	_ = m.AddBan(ctx, store.Ban{IP: netip.MustParseAddr("192.0.2.80"), Reason: "spam", Expires: now.Add(7 * 24 * time.Hour)})
	return m
}

func windowTest() error {
	const token = "0123456789abcdef0123456789abcdef"
	m := demoStore()
	srv := httptest.NewServer((&api.Server{Store: m, Token: token, Log: slog.New(slog.DiscardHandler)}).Handler())
	defer srv.Close()
	c, err := client.New(srv.URL, token)
	if err != nil {
		return err
	}

	a := newApp()
	a.showStart()
	result := make(chan error, 1)
	go func() {
		result <- drive(a, c, m)
		tk.PostEvent(func() { tk.Destroy(tk.App) }, false)
	}()
	tk.App.Wait()
	return <-result
}

// onTk runs f on the Tk thread and waits for it.
func onTk(f func() error) error {
	done := make(chan error, 1)
	tk.PostEvent(func() { done <- f() }, false)
	select {
	case err := <-done:
		return err
	case <-time.After(10 * time.Second):
		return errors.New("the window hangs")
	}
}

// eventually waits until f succeeds on the Tk thread.
func eventually(f func() error) error {
	deadline := time.Now().Add(10 * time.Second)
	for {
		err := onTk(f)
		if err == nil || time.Now().After(deadline) {
			return err
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// snap is replaced to take screenshots.
var snap = func(string) {}

func drive(a *app, c *client.Client, m *store.Memory) error {
	snap("start")
	if err := onTk(func() error { a.showConnect(); return nil }); err != nil {
		return err
	}
	snap("connect")
	if err := onTk(func() error { a.showStart(); a.connect(c); return nil }); err != nil {
		return err
	}
	if err := eventually(func() error {
		if n := len(a.view.attemptTable.rows); n != 4 {
			return fmt.Errorf("want 4 attempts in the table, got %d", n)
		}
		return nil
	}); err != nil {
		return err
	}

	var blocked, evilID string
	if err := onTk(func() error {
		v := a.view
		blocked, evilID = v.attemptTable.rows[0].id, v.attemptTable.rows[3].id
		if got := v.attemptTable.tree.Item(evilID, tk.Values); !strings.Contains(got, "::hacked") {
			return fmt.Errorf("hostile name is shown as %q", got)
		}
		v.attemptTable.tree.Selection("set", evilID)
		v.selected()
		if a, ok := v.selectedAttempt(); !ok || a.Name != evil {
			return fmt.Errorf("selected %+v", a)
		}
		v.attemptTable.tree.Selection("set", blocked)
		v.selected()
		if text := strings.Join(v.details.Get("1.0", "end"), ""); !strings.Contains(text, "client ID belongs to a banned user") {
			return fmt.Errorf("details show %q", text)
		}
		return nil
	}); err != nil {
		return err
	}
	snap("attempts")
	if err := onTk(func() error { a.view.showBan(); return nil }); err != nil {
		return err
	}
	snap("ban")

	// Unbanning elsewhere shows up after a refresh.
	if err := m.RemoveBan(context.Background(), netip.MustParseAddr("192.0.2.80")); err != nil {
		return err
	}
	if err := onTk(func() error { a.view.tabs.Select(a.view.tabs.Tabs()[1]); a.view.refresh(); return nil }); err != nil {
		return err
	}
	if err := eventually(func() error {
		if n := len(a.view.bans); n != 1 {
			return fmt.Errorf("want 1 ban after the refresh, got %d", n)
		}
		a.view.banTable.tree.Selection("set", "192.0.2.7")
		a.view.selected()
		if _, ok := a.view.selectedBan(); !ok {
			return errors.New("the ban is not selected")
		}
		return nil
	}); err != nil {
		return err
	}
	snap("bans")

	// A blocked user appeals and is trusted.
	attempts, err := m.Attempts(context.Background(), 10)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(attempts, func(a store.Attempt) bool { return a.Name == "" })
	_, _ = m.RecordAttempt(context.Background(), store.Attempt{IP: attempts[i].IP, Name: "Brother", Action: "block", Score: 85, Last: time.Now()})
	attempts, _ = m.Attempts(context.Background(), 10)
	brother := attempts[0]
	if err := onTk(func() error { a.view.showAppeal(); return nil }); err != nil {
		return err
	}
	snap("appeal")
	found, err := c.AttemptByCode(context.Background(), brother.Code)
	if err != nil {
		return err
	}
	if err := onTk(func() error { a.view.askTrust(found, attemptDetails(found)); return nil }); err != nil {
		return err
	}
	snap("trust")
	if err := c.Trust(context.Background(), wire.TrustRequest{AttemptID: found.ID, Note: "Tom's brother"}); err != nil {
		return err
	}
	if err := onTk(func() error { a.view.tabs.Select(a.view.tabs.Tabs()[2]); a.view.refresh(); return nil }); err != nil {
		return err
	}
	if err := eventually(func() error {
		v := a.view
		if n := len(v.trustedTable.rows); n != 1 {
			return fmt.Errorf("want 1 trusted user, got %d", n)
		}
		v.trustedTable.tree.Selection("set", v.trustedTable.rows[0].id)
		v.selected()
		if text := strings.Join(v.details.Get("1.0", "end"), ""); !strings.Contains(text, "Brother has been trusted") {
			return fmt.Errorf("details show %q", text)
		}
		return nil
	}); err != nil {
		return err
	}
	snap("trusted")
	return onTk(func() error { a.showStart(); return nil })
}
