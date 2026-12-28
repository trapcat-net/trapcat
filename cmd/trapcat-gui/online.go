package main

import (
	"slices"
	"strconv"
	"strings"
	"time"

	tk "modernc.org/tk9.0"

	"github.com/trapcat-net/trapcat/internal/wire"
)

var onlineColumns = []column{
	{"No.", 40}, {"Name", 130}, {"IP Address", 110}, {"Provider", 150}, {"Country", 95}, {"VPN", 70}, {"Logged In", 70},
}

func onlineRow(p wire.Player) []string {
	loggedIn := "Yes"
	if !p.LoggedIn {
		loggedIn = "No"
	}
	return []string{strconv.Itoa(p.ID), orDash(p.Name), p.IP, orDash(p.Provider), orDash(p.Country), orDash(p.Kind), loggedIn}
}

// cooldowns are the choices in the cooldown dialog.
var cooldowns = []struct{ name, time string }{
	{"5 minutes", "5m"}, {"10 minutes", "10m"}, {"30 minutes", "30m"}, {"1 hour", "1h"}, {"24 hours", "24h"},
}

// commandDuration turns a choice of the ban dialog into a time for tctban.
func commandDuration(name string) string { return strconv.FormatInt(durationDays[name], 10) + "d" }

func (v *view) selectedPlayer() (wire.Player, bool) {
	ref := v.onlineTable.selected()
	i := slices.IndexFunc(v.players.Players, func(p wire.Player) bool { return p.Ref == ref })
	if i < 0 || !v.on(v.onlinePage) {
		return wire.Player{}, false
	}
	return v.players.Players[i], true
}

// command carries out a command of a button. The answer also goes to the
// terminal, so that an admin can look it up.
func (v *view) command(line, failure string, done func(answer string)) {
	var res wire.CommandResult
	v.background(func() (err error) {
		res, err = v.c.Command(v.ctx, line)
		return err
	}, func(err error) {
		switch {
		case err != nil:
			showError(failure, err)
		case !res.OK:
			tk.MessageBox(tk.Icon("error"), tk.Title("Trapcat"), tk.Msg(failure), tk.Detail(res.Text))
		default:
			done(res.Text)
		}
		v.refresh()
		// The game server needs a moment to kick somebody.
		tk.TclAfter(2*time.Second, v.refresh)
	})
}

func (v *view) acted(answer string) {
	v.terminal.print(answer)
	v.message, _, _ = strings.Cut(answer, "\n")
	v.messageUntil = time.Now().Add(10 * time.Second)
}

func (v *view) showKick() {
	p, ok := v.selectedPlayer()
	if !ok {
		return
	}
	d := newDialog("Kick Player")
	reason := d.entry("Reason (optional):", "", "")
	d.note("Kick " + orDash(p.Name) + "? They can join again at once.")
	d.buttons("Kick", func() error {
		line := "tckick " + p.Ref + " " + reason.Textvariable()
		d.close()
		v.command(line, "The player was not kicked.", v.acted)
		return nil
	})
}

func (v *view) showCooldown() {
	p, ok := v.selectedPlayer()
	if !ok {
		return
	}
	names := []string{}
	for _, c := range cooldowns {
		names = append(names, c.name)
	}
	d := newDialog("Cooldown")
	reason := d.entry("Reason (optional):", "", "")
	long := d.choice("Keep out for:", names)
	d.note("Kick " + orDash(p.Name) + ", and keep them out for a while. This is not a ban.")
	d.buttons("Cooldown", func() error {
		i := max(0, slices.Index(names, long.Textvariable()))
		line := "tccd " + p.Ref + " " + cooldowns[i].time + " " + reason.Textvariable()
		d.close()
		v.command(line, "The player was not kicked.", v.acted)
		return nil
	})
}

// showBanPlayer bans somebody who is on the server, and kicks them.
func (v *view) showBanPlayer(p wire.Player) {
	d := newDialog("Ban Player")
	reason := d.entry("Reason:", "", "")
	duration := d.choice("Duration:", durationNames)
	d.note("Ban " + orDash(p.Name) + " (" + p.IP + ") and kick them? Their name and account are banned too, if they are known.")
	d.buttons("Ban", func() error {
		line := "tcban " + p.Ref
		if name := duration.Textvariable(); durationSeconds(name) > 0 {
			line = "tctban " + p.Ref + " " + commandDuration(name)
		}
		line += " " + reason.Textvariable()
		d.close()
		v.command(line, "The player was not banned.", v.acted)
		return nil
	})
}

// showInfo looks up the selected user, or asks for one.
func (v *view) showInfo() {
	show := func(who string) {
		v.command("tcinfo "+who, "Nobody was found.", func(answer string) {
			tk.MessageBox(tk.Icon("info"), tk.Title("Info"), tk.Msg(answer))
		})
	}
	if p, ok := v.selectedPlayer(); ok {
		show(p.Ref)
	} else if ip := v.selectedIP(); ip != "" {
		show(ip)
	} else {
		d := newDialog("Info")
		who := d.entry("Player or IP address:", "", "")
		d.buttons("Look Up", func() error {
			name := strings.TrimSpace(who.Textvariable())
			if name == "" {
				return nil
			}
			d.close()
			show(quoted(name))
			return nil
		})
	}
}

// quoted keeps a name with spaces together in a command.
func quoted(name string) string {
	if strings.Contains(name, " ") {
		return `"` + name + `"`
	}
	return name
}
