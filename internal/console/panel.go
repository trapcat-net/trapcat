package console

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/trapcat-net/trapcat/internal/back"
	"github.com/trapcat-net/trapcat/internal/identity"
	"github.com/trapcat-net/trapcat/internal/store"
)

// Kinds of dialogs, with the numbers that game servers use.
const (
	dialogText  = 0
	dialogInput = 1
	dialogList  = 2
)

const (
	panelRows     = 12  // of a list, so that it fits on small screens
	panelRow      = 60  // characters
	panelAttempts = 200 // how many of the latest attempts are searched
)

// Dialog is a dialog that a game server shows to an admin.
type Dialog struct {
	Number      int    // to be sent back with the answer; 0 = show nothing
	Kind        int    // text, input or list
	Title, Text string // each line of a list is a row
	Left, Right string // the buttons
}

// PanelAnswer is what an admin did in a dialog.
type PanelAnswer struct {
	Number int  // of the dialog, or 0 to open the panel
	Left   bool // which button; a click on a row counts as the left one
	Row    int
	Input  string
}

// screen is a dialog together with what its buttons do. A nil function
// closes the panel.
type screen struct {
	Dialog
	left  func(ctx context.Context, a PanelAnswer) screen
	right func(ctx context.Context, a PanelAnswer) screen
}

// shown is the screen that an admin sees now. The functions of a screen hold
// what it is about, so a row always means the player it showed.
type shown struct {
	serial int
	screen screen
}

// Panel opens the panel of an admin in the game, or goes on after an answer.
// If there is nothing to show, the text says why, or is empty.
func (c *Console) Panel(ctx context.Context, sessionID string, id, serial int, vouched bool, a PanelAnswer) (Dialog, string) {
	from, refused := c.inGame(ctx, sessionID, id, serial, vouched, "/tc")
	if refused != "" {
		return Dialog{}, refused
	}
	p := panel{c, from}
	if a.Number == 0 {
		return c.show(from, p.main(ctx)), ""
	}
	now, ok := c.seen(from, a.Number)
	if !ok {
		return Dialog{}, "The panel is too old. Open it again."
	}
	next := now.right
	if a.Left {
		next = now.left
	}
	if next == nil {
		return Dialog{}, ""
	}
	if !identity.Printable(a.Input) {
		return c.show(from, now), "" // ask again
	}
	return c.show(from, next(ctx, a)), ""
}

// show remembers what an admin sees now.
func (c *Console) show(from caller, s screen) Dialog {
	c.mu.Lock()
	defer c.mu.Unlock()
	session := c.sessions[from.session]
	if session == nil || s.Title == "" {
		return Dialog{}
	}
	c.dialogs = c.dialogs%1_000_000 + 1
	s.Number = c.dialogs
	session.panels[from.player.ID] = shown{from.player.Serial, s}
	return s.Dialog
}

// seen returns the screen with this number and forgets it, so that an answer
// counts only once.
func (c *Console) seen(from caller, number int) (screen, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	session := c.sessions[from.session]
	if session == nil {
		return screen{}, false
	}
	now, ok := session.panels[from.player.ID]
	if !ok || now.serial != from.player.Serial || now.screen.Number != number {
		return screen{}, false
	}
	delete(session.panels, from.player.ID)
	return now.screen, true
}

// panel builds the screens for one admin.
type panel struct {
	c    *Console
	from caller
}

type panelItem struct {
	text string
	open func(ctx context.Context) screen
}

func (p panel) main(ctx context.Context) screen {
	came, err := p.cameBack(ctx)
	if err != nil {
		return p.failed(ctx, err)
	}
	bans, err := p.c.store.Bans(ctx)
	if err != nil {
		return p.failed(ctx, err)
	}
	return p.list("Trapcat", []panelItem{
		{fmt.Sprintf("Players online (%d)", len(p.c.online(p.from))), p.players},
		{fmt.Sprintf("Banned players who came back (%d)", len(came)), p.showCameBack},
		{fmt.Sprintf("Bans (%d)", len(bans)), p.bans},
	}, nil)
}

func (p panel) failed(ctx context.Context, err error) screen {
	p.c.log.ErrorContext(ctx, "panel failed", "by", p.from.by, "err", err)
	return screen{Dialog: Dialog{Title: "Trapcat", Text: "Database error, see the Trapcat log.", Left: "Close"}}
}

// list shows a few rows. Without a way back, the right button closes.
func (p panel) list(title string, items []panelItem, goBack func(context.Context) screen) screen {
	rows := make([]string, len(items))
	for i, item := range items {
		rows[i] = shorten(item.text, panelRow)
	}
	s := screen{Dialog: Dialog{Kind: dialogList, Title: title, Text: strings.Join(rows, "\n"), Left: "Select", Right: "Close"}}
	s.left = func(ctx context.Context, a PanelAnswer) screen {
		if a.Row < 0 || a.Row >= len(items) {
			return s
		}
		return items[a.Row].open(ctx)
	}
	if goBack != nil {
		s.Right, s.right = "Back", func(ctx context.Context, _ PanelAnswer) screen { return goBack(ctx) }
	}
	return s
}

// browse shows many rows in pages, with a search.
func (p panel) browse(title, empty string, items []panelItem, start int, goBack func(context.Context) screen) screen {
	if len(items) == 0 {
		return p.text(title, empty, goBack)
	}
	heading := fmt.Sprintf("%s (%d)", title, len(items))
	if len(items) <= panelRows {
		return p.list(heading, items, goBack)
	}
	again := func(context.Context) screen { return p.browse(title, empty, items, start, goBack) }
	page := []panelItem{{"Find...", func(context.Context) screen {
		return p.input(title, "Name, or a part of it:", "Find", again, func(_ context.Context, part string) screen {
			found := slices.DeleteFunc(slices.Clone(items), func(i panelItem) bool {
				return !strings.Contains(strings.ToLower(i.text), strings.ToLower(part))
			})
			return p.browse(title, fmt.Sprintf("Nothing fits %q.", part), found, 0, again)
		})
	}}}
	end := min(start+panelRows, len(items))
	page = append(page, items[start:end]...)
	if end < len(items) {
		page = append(page, panelItem{"Next page", func(context.Context) screen { return p.browse(title, empty, items, end, again) }})
	}
	return p.list(heading, page, goBack)
}

// text shows something to read, and then goes back.
func (p panel) text(title, text string, goBack func(context.Context) screen) screen {
	return screen{
		Dialog: Dialog{Kind: dialogText, Title: title, Text: text, Left: "Back", Right: "Close"},
		left:   func(ctx context.Context, _ PanelAnswer) screen { return goBack(ctx) },
	}
}

func (p panel) input(title, text, button string, goBack func(context.Context) screen, do func(context.Context, string) screen) screen {
	return screen{
		Dialog: Dialog{Kind: dialogInput, Title: title, Text: text, Left: button, Right: "Back"},
		left:   func(ctx context.Context, a PanelAnswer) screen { return do(ctx, strings.TrimSpace(a.Input)) },
		right:  func(ctx context.Context, _ PanelAnswer) screen { return goBack(ctx) },
	}
}

func (p panel) players(context.Context) screen {
	items := []panelItem{}
	for _, t := range p.c.online(p.from) {
		text := t.String()
		if p.c.describe != nil {
			if kind := p.c.describe(t.IP).Kind; kind != "" {
				text += " - " + kind
			}
		}
		items = append(items, panelItem{text, func(context.Context) screen { return p.player(t) }})
	}
	return p.browse("Players online", "Nobody is online.", items, 0, p.main)
}

func (p panel) player(t target) screen {
	again := func(context.Context) screen { return p.player(t) }
	reason := func(question, button string, goBack func(context.Context) screen, line string, do func(ctx context.Context, reason string) (string, error)) screen {
		return p.input(t.String(), question+"\nReason, or leave it empty:", button, goBack, func(ctx context.Context, reason string) screen {
			answer, err := do(ctx, reason)
			answer, _ = p.c.finish(ctx, p.from, strings.TrimSpace(line+" "+t.String()+" "+reason), answer, err)
			return p.text(t.String(), answer, p.players)
		})
	}
	args := func(words ...string) string { return strings.Join(append([]string{t.ref()}, words...), " ") }
	ban := func(goBack func(context.Context) screen, time string) screen {
		line, question := "tcban", "Ban "+t.String()+" forever?"
		if time != "" {
			line, question = "tctban", "Ban "+t.String()+" for "+strings.TrimSuffix(time, "d")+" days?"
		}
		if time == "1d" {
			question = "Ban " + t.String() + " for 1 day?"
		}
		return reason(question, "Ban", goBack, line, func(ctx context.Context, why string) (string, error) {
			if time == "" {
				return p.c.ban(ctx, p.from, t.ref(), 0, why)
			}
			return cmdTempBan(ctx, p.c, p.from, args(time, why))
		})
	}
	return p.list(t.String(), []panelItem{
		{"Info", func(ctx context.Context) screen {
			answer, err := cmdInfo(ctx, p.c, p.from, t.ref())
			answer, _ = p.c.finish(ctx, p.from, "tcinfo "+t.String(), answer, err)
			return p.text(t.String(), answer, again)
		}},
		{"Kick", func(context.Context) screen {
			return reason("Kick "+t.String()+"? They can join again at once.", "Kick", again, "tckick", func(ctx context.Context, why string) (string, error) {
				return cmdKick(ctx, p.c, p.from, args(why))
			})
		}},
		{"Cooldown", func(context.Context) screen {
			return p.times(t.String(), []string{"5m", "10m", "30m", "1h", "24h"}, again, func(goBack func(context.Context) screen, time, name string) screen {
				return reason("Kick "+t.String()+" and keep them out for "+name+"?", "Cooldown", goBack, "tccd", func(ctx context.Context, why string) (string, error) {
					return cmdCooldown(ctx, p.c, p.from, args(time, why))
				})
			})
		}},
		{"Ban for some time", func(context.Context) screen {
			return p.times(t.String(), []string{"1d", "7d", "30d"}, again, func(goBack func(context.Context) screen, time, _ string) screen { return ban(goBack, time) })
		}},
		{"Ban forever", func(context.Context) screen { return ban(again, "") }},
	}, p.players)
}

// times lets the admin choose how long.
func (p panel) times(title string, times []string, goBack func(context.Context) screen, next func(goBack func(context.Context) screen, time, name string) screen) screen {
	again := func(context.Context) screen { return p.times(title, times, goBack, next) }
	items := []panelItem{}
	for _, t := range times {
		d, _ := ParseDuration(t)
		items = append(items, panelItem{span(d), func(context.Context) screen { return next(again, t, span(d)) }})
	}
	return p.list(title, items, goBack)
}

func (p panel) cameBack(ctx context.Context) ([]store.Attempt, error) {
	attempts, err := p.c.store.Attempts(ctx, panelAttempts)
	return slices.DeleteFunc(attempts, func(a store.Attempt) bool { return a.Back == nil }), err
}

func (p panel) showCameBack(ctx context.Context) screen {
	came, err := p.cameBack(ctx)
	if err != nil {
		return p.failed(ctx, err)
	}
	items := []panelItem{}
	for _, a := range came {
		_, who, _ := strings.Cut(a.Back.Title(), ": ")
		items = append(items, panelItem{who + " - " + back.Day(a.Last, p.c.now()), func(context.Context) screen {
			return p.text("BANNED PLAYER IS BACK", who+"\n\n"+p.report(a), p.showCameBack)
		}})
	}
	return p.browse("Came back", "Nobody who is banned came back.", items, 0, p.main)
}

// report is like back.Report.Lines, but without the addresses: admins often
// share what they see in the game.
func (p panel) report(a store.Attempt) string {
	lines := []string{}
	for _, n := range []struct {
		label string
		back.Network
	}{{"Before: ", a.Back.Old}, {"Now: ", a.Back.New}} {
		if owner := n.Owner(); owner != "" {
			lines = append(lines, n.label+owner)
		}
	}
	result := map[string]string{"block": "Blocked", "trial": "Let in (trial)"}[a.Action]
	if result == "" {
		result = "Let in"
	}
	return strings.Join(append(lines, "Banned: "+a.Back.Ban(p.c.now()), "Evidence: "+strings.Join(a.Back.Evidence, ", "), "Result: "+result), "\n")
}

func (p panel) bans(ctx context.Context) screen {
	bans, err := p.c.store.Bans(ctx)
	if err != nil {
		return p.failed(ctx, err)
	}
	items := []panelItem{}
	for _, b := range bans {
		who := strings.Join(b.Names, ", ")
		if who == "" {
			who = b.Range()
		}
		items = append(items, panelItem{who + " - " + about(b, p.c.now()), func(context.Context) screen { return p.showBan(b, who) }})
	}
	return p.browse("Bans", "Nobody is banned.", items, 0, p.main)
}

func (p panel) showBan(b store.Ban, who string) screen {
	until := "never"
	if !b.Expires.IsZero() {
		until = "in " + span(b.Expires.Sub(p.c.now()))
	}
	text := who + "\n\nBanned: " + about(b, p.c.now()) + "\nEnds: " + until
	if b.Server {
		return p.text("Ban", text+"\n\nYour own server made this ban, so unban them there.", p.bans)
	}
	return screen{
		Dialog: Dialog{Kind: dialogText, Title: "Ban", Text: text, Left: "Unban", Right: "Back"},
		left: func(ctx context.Context, _ PanelAnswer) screen {
			answer, err := cmdUnban(ctx, p.c, p.from, b.IP.String())
			answer, _ = p.c.finish(ctx, p.from, "tcunban "+b.IP.String(), answer, err)
			return p.text("Ban", answer, p.bans)
		},
		right: func(ctx context.Context, _ PanelAnswer) screen { return p.bans(ctx) },
	}
}

func shorten(s string, most int) string {
	if r := []rune(s); len(r) > most {
		return string(r[:most-3]) + "..."
	}
	return s
}
