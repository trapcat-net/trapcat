package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	tk "modernc.org/tk9.0"

	"github.com/trapcat-net/trapcat/internal/api"
	"github.com/trapcat-net/trapcat/internal/back"
	"github.com/trapcat-net/trapcat/internal/client"
	"github.com/trapcat-net/trapcat/internal/config"
	"github.com/trapcat-net/trapcat/internal/console"
	"github.com/trapcat-net/trapcat/internal/identity"
	"github.com/trapcat-net/trapcat/internal/setup"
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
	came, _ := m.Attempts(ctx, 1)
	came[0].Back = &back.Report{
		Name: "T0m_99", Banned: []string{"Tom"},
		Old: back.Network{IP: "192.0.2.7", Provider: "Home Net", Country: "Kosovo"},
		New: back.Network{IP: "203.0.113.44", Provider: "VPN Company", Country: "Netherlands", Kind: "VPN"}, BannedAt: now.Add(-24 * time.Hour),
		BannedBy: "Admin1", Reason: "cheating", Evidence: []string{"same account", "similar name", "uses a VPN"},
	}
	_, _ = m.RecordAttempt(ctx, came[0])
	_ = m.SetServerBans(ctx, []store.Ban{{IP: netip.MustParseAddr("192.0.2.7"), Names: []string{"Tom"}, Reason: "cheating", By: "Admin1", Created: now.Add(-24 * time.Hour)}})
	_ = m.AddBan(ctx, store.Ban{IP: netip.MustParseAddr("192.0.2.7"), Reason: "cheating", Names: []string{"Tom"}, ClientIDs: []identity.ClientID{id}})
	_ = m.AddBan(ctx, store.Ban{IP: netip.MustParseAddr("192.0.2.80"), Reason: "spam", Expires: now.Add(7 * 24 * time.Hour)})
	return m
}

// demoConsole has two players online.
func demoConsole(m *store.Memory) *console.Console {
	c := console.New(m, slog.New(slog.DiscardHandler), console.Options{Describe: func(netip.Addr) back.Network {
		return back.Network{Provider: "VPN Company", Country: "Netherlands", Kind: "VPN"}
	}})
	id, _ := c.Sync("game-server", "", nil, nil)
	account, _ := identity.ParseClientID("78")
	c.Sync("game-server", id, []console.Player{
		{ID: 0, Serial: 1, Name: "Admin1", IP: netip.MustParseAddr("192.0.2.30"), ClientID: account},
		{ID: 4, Serial: 1, Name: "Spammer", IP: netip.MustParseAddr("198.51.100.20"), ClientID: account},
	}, nil)
	return c
}

func windowTest() error {
	const token = "0123456789abcdef0123456789abcdef"
	m := demoStore()
	srv := httptest.NewServer((&api.Server{Store: m, Token: token, Log: slog.New(slog.DiscardHandler), Console: demoConsole(m)}).Handler())
	defer srv.Close()
	c, err := client.New(srv.URL, token)
	if err != nil {
		return err
	}

	a := newApp()
	dir, err := os.MkdirTemp("", "trapcat")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	a.kept, a.path = widths{}, filepath.Join(dir, "columns.json") // not those of whoever runs the test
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
	if err := onTk(func() error { a.showStart(); a.connect(c, "", ""); return nil }); err != nil {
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
		if n := len(v.backTable.rows); n != 1 || !v.on(v.backPage) {
			return fmt.Errorf("got %d players who came back, and that tab is open: %v", n, v.on(v.backPage))
		}
		v.backTable.tree.Selection("set", v.backTable.rows[0].id)
		v.selected()
		if a, ok := v.selectedAttempt(); !ok || a.Name != "T0m_99" {
			return fmt.Errorf("selected %+v", a)
		}
		return nil
	}); err != nil {
		return err
	}
	snap("back")
	if err := onTk(func() error {
		v := a.view
		v.tabs.Select(v.attemptPage.Window)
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
		if text := strings.Join(v.details.Get("1.0", "end"), ""); !strings.HasPrefix(text, "BANNED PLAYER IS BACK\nT0m_99 is Tom\nOld IP\t192.0.2.7\n\tHome Net, Kosovo") || !strings.Contains(text, "yesterday by  Admin1 ") {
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
	if err := onTk(func() error { a.view.tabs.Select(a.view.tabs.Tabs()[3]); a.view.refresh(); return nil }); err != nil {
		return err
	}
	if err := eventually(func() error {
		if n := len(a.view.bans); n != 2 {
			return fmt.Errorf("want 2 bans after the refresh, got %d", n)
		}
		for _, id := range []string{"Server 192.0.2.7", "Trapcat 192.0.2.7"} {
			a.view.banTable.tree.Selection("set", id)
			a.view.selected()
			if b, ok := a.view.selectedBan(); !ok || banID(b) != id {
				return errors.New("the ban is not selected: " + id)
			}
			if on := a.view.unban.enabled; (id[0] == 'S') == on {
				return fmt.Errorf("%s: the unban button is usable: %v", id, on)
			}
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
	if err := onTk(func() error { a.view.askTrust(found, attemptDetails(found).String()); return nil }); err != nil {
		return err
	}
	snap("trust")
	if err := c.Trust(context.Background(), wire.TrustRequest{AttemptID: found.ID, Note: "Tom's brother"}); err != nil {
		return err
	}
	if err := onTk(func() error { a.view.tabs.Select(a.view.tabs.Tabs()[4]); a.view.refresh(); return nil }); err != nil {
		return err
	}
	if err := eventually(func() error {
		v := a.view
		if n := len(v.trustedTable.rows); n != 1 {
			return fmt.Errorf("want 1 trusted user, got %d", n)
		}
		v.trustedTable.tree.Selection("set", v.trustedTable.rows[0].id)
		v.selected()
		if text := strings.Join(v.details.Get("1.0", "end"), ""); !strings.Contains(text, "Brother\nTrusted\tsince") {
			return fmt.Errorf("details show %q", text)
		}
		return nil
	}); err != nil {
		return err
	}
	snap("trusted")

	// Somebody who is online: select, then kick with a command by reference.
	if err := onTk(func() error {
		v := a.view
		v.tabs.Select(v.onlinePage.Window)
		if n := len(v.onlineTable.rows); n != 2 || v.kick.enabled {
			return fmt.Errorf("%d players, kick usable without a selection: %v", n, v.kick.enabled)
		}
		v.onlineTable.tree.Selection("set", v.onlineTable.rows[1].id)
		v.selected()
		if p, ok := v.selectedPlayer(); !ok || p.Name != "Spammer" || !v.kick.enabled || !v.cooldown.enabled {
			return fmt.Errorf("selected %+v, kick usable: %v", p, v.kick.enabled)
		}
		return nil
	}); err != nil {
		return err
	}
	snap("online")
	if err := driveMouse(a); err != nil {
		return err
	}
	if err := onTk(func() error { a.view.showCooldown(); return nil }); err != nil {
		return err
	}
	snap("cooldown")
	if err := onTk(func() error {
		p, _ := a.view.selectedPlayer()
		a.view.command("tckick "+p.Ref+" spam", "failed", a.view.acted)
		return nil
	}); err != nil {
		return err
	}
	if err := eventually(func() error {
		if text := strings.Join(a.view.terminal.output.Get("1.0", "end"), ""); !strings.Contains(text, "Kicked Spammer (player 4). Reason: spam") {
			return fmt.Errorf("the terminal shows %q", text)
		}
		return nil
	}); err != nil {
		return err
	}
	if err := onTk(func() error { a.view.toggleCredits(); return nil }); err != nil {
		return err
	}
	if err := eventually(func() error {
		if c := a.view.credits; c == nil || c.at > -10 {
			return errors.New("the credits do not move")
		}
		return nil
	}); err != nil {
		return err
	}
	snap("credits")
	if err := onTk(func() error {
		for range creditsHeight + coverHeight + (len(creditLines())+2)*creditsLine {
			a.view.credits.step()
		}
		a.view.toggleCredits()
		if a.view.credits != nil {
			return errors.New("the credits stay open")
		}
		return nil
	}); err != nil {
		return err
	}

	// Commands in the terminal, also one that would be code for Tcl.
	if err := onTk(func() error { a.view.tabs.Select(a.view.tabs.Tabs()[5]); return nil }); err != nil {
		return err
	}
	for _, step := range []struct{ line, want string }{
		{"tcplayers", "2 players"},
		{"tcinfo Spam", "Country: Netherlands"},
		{"tccd Spammer 10 spam", "They can join again in 10 minutes. Reason: spam"},
		{evil, "Unknown command"},
	} {
		if err := onTk(func() error {
			t := a.view.terminal
			t.input.Configure(tk.Textvariable(step.line))
			t.enter()
			return nil
		}); err != nil {
			return err
		}
		if err := eventually(func() error {
			if text := strings.Join(a.view.terminal.output.Get("1.0", "end"), ""); !strings.Contains(text, step.want) || !strings.Contains(text, "> "+step.line) {
				return fmt.Errorf("the terminal shows %q after %q", text, step.line)
			}
			return nil
		}); err != nil {
			return err
		}
		if step.line != evil {
			snap("terminal")
		}
	}
	if err := onTk(func() error {
		t := a.view.terminal
		t.recall(-1)
		t.recall(-1)
		if got := t.input.Textvariable(); got != "tccd Spammer 10 spam" {
			return fmt.Errorf("the Up key shows %q", got)
		}
		return nil
	}); err != nil {
		return err
	}
	return driveSettings(a, c)
}

// driveMouse right-clicks a player and drags a column. Player 1 is selected.
func driveMouse(a *app) error {
	return onTk(func() error {
		v := a.view
		t := v.onlineTable
		y := 0
		for ; y < 200 && t.tree.IdentifyItem(50, y) != t.rows[0].id; y += 2 {
		}
		if m := v.menuAt("online", t, 50, y); m == nil {
			return errors.New("no menu on a row")
		}
		if p, ok := v.selectedPlayer(); !ok || p.Name != "Admin1" {
			return fmt.Errorf("a right click selected %+v", p)
		}
		names := []string{}
		for _, i := range v.rowMenu() {
			names = append(names, i.text)
		}
		if got := strings.Join(names, ","); got != "Info,Kick...,Cooldown...,Ban...,,Copy IP Address" {
			return fmt.Errorf("the menu has %q", got)
		}
		if m := v.menuAt("online", t, 50, 5000); m != nil {
			return errors.New("a menu below the rows")
		}
		if m := v.menuAt("online", t, 60, 6); m == nil {
			return errors.New("no menu on the titles")
		}
		t.tree.Selection("set", t.rows[1].id)
		v.selected()

		usual := t.widths()
		v.app.kept["online"] = []int{40, 200, 110, 100, 75, 70, 70}
		v.app.kept.save(v.app.path)
		v.app.kept = loadWidths(v.app.path)
		t.setWidths(v.app.kept.fit("online", t.standard()))
		if got := t.widths(); got[1] != 200 {
			return fmt.Errorf("the kept widths are not used: %v", got)
		}
		v.resetColumns("online", t)
		if got := t.widths(); got[1] == 200 || len(loadWidths(v.app.path)) != 0 {
			return fmt.Errorf("not reset: %v, before %v", got, usual)
		}
		return nil
	})
}

// driveSettings changes what Trapcat is used for, and connects to a server
// that is not for a game.
func driveSettings(a *app, c *client.Client) error {
	dir, err := os.MkdirTemp("", "trapcat")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "config.yaml")
	if err := setup.Create(path, setup.Options{Use: config.UseGame, DataDir: dir}); err != nil {
		return err
	}
	if err := onTk(func() error {
		a.showStart()
		a.connect(c, path, config.UseGame)
		a.view.showSettings()
		return nil
	}); err != nil {
		return err
	}
	snap("settings")
	if err := setup.SetUse(path, config.UseApp); err != nil {
		return err
	}
	if err := onTk(func() error {
		_, use, err := clientFromConfig(path)
		if err != nil || use != config.UseApp {
			return fmt.Errorf("the config is for %q, %w", use, err)
		}
		a.connect(c, path, use)
		return nil
	}); err != nil {
		return err
	}
	if err := eventually(func() error {
		v := a.view
		if n := len(v.tabs.Tabs()); n != 5 || v.kick != nil || len(v.attempts) == 0 {
			return fmt.Errorf("%d tabs without a game, %d attempts", n, len(v.attempts))
		}
		return nil
	}); err != nil {
		return err
	}
	snap("app")

	const token = "0123456789abcdef0123456789abcdef"
	srv := httptest.NewServer((&api.Server{Store: store.NewMemory(), Token: token, Use: config.UseServer, Log: slog.New(slog.DiscardHandler)}).Handler())
	defer srv.Close()
	remote, err := client.New(srv.URL, token)
	if err != nil {
		return err
	}
	if err := onTk(func() error { a.showStart(); a.connect(remote, "", ""); return nil }); err != nil {
		return err
	}
	if err := eventually(func() error {
		if v := a.view; v.use != config.UseServer || len(v.tabs.Tabs()) != 5 || !v.noted {
			return fmt.Errorf("connected to a server for %q with %d tabs", v.use, len(v.tabs.Tabs()))
		}
		return nil
	}); err != nil {
		return err
	}
	return onTk(func() error { a.showStart(); return nil })
}
