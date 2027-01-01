package console

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/trapcat-net/trapcat/internal/back"
	"github.com/trapcat-net/trapcat/internal/identity"
	"github.com/trapcat-net/trapcat/internal/store"
)

// maxReason is short enough for one line of chat.
const maxReason = 100 // bytes

type command struct {
	name     string
	args     string
	help     string
	terminal bool // not in the game
	do       func(ctx context.Context, c *Console, from caller, args string) (string, error)
}

// commands is filled by init, because tchelp lists the commands.
var commands []command

func init() {
	commands = []command{
		{"tcban", "PLAYER [REASON]", "ban forever", false, cmdBan},
		{"tctban", "PLAYER TIME [REASON]", "ban for some time: 30m, 12h, 7d; only a number is days", false, cmdTempBan},
		{"tckick", "PLAYER [REASON]", "kick", false, cmdKick},
		{"tccd", "PLAYER [TIME] [REASON]", "cooldown: kick, and keep out for 5 minutes or TIME; only a number is minutes", false, cmdCooldown},
		{"tcunban", "NAME or IP", "lift a ban or a cooldown", false, cmdUnban},
		{"tcinfo", "PLAYER", "IP, provider, country and VPN", false, cmdInfo},
		{"tcplayers", "[NAME]", "who is on the server", true, cmdPlayers},
		{"tchelp", "", "show this list", false, cmdHelp},
	}
}

func cmdHelp(_ context.Context, _ *Console, from caller, _ string) (string, error) {
	lines := []string{"PLAYER is a name, a part of it, or the player's number."}
	if from.player != nil {
		lines = append(lines, "/tc: open the panel, to do all this without typing names")
	}
	for _, cmd := range commands {
		if cmd.terminal && from.player != nil {
			continue
		}
		slash := ""
		if from.player != nil {
			slash = "/"
		}
		lines = append(lines, strings.TrimSpace(slash+cmd.name+" "+cmd.args)+": "+cmd.help)
	}
	return strings.Join(lines, "\n"), nil
}

// cut returns the first word and the rest. A word in quotes may hold spaces.
func cut(s string) (word, rest string) {
	s = strings.TrimSpace(s)
	if quoted, ok := strings.CutPrefix(s, `"`); ok {
		if word, rest, ok = strings.Cut(quoted, `"`); ok {
			return word, strings.TrimSpace(rest)
		}
	}
	word, rest, _ = strings.Cut(s, " ")
	return word, strings.TrimSpace(rest)
}

func usage(name string) error {
	i := slices.IndexFunc(commands, func(cmd command) bool { return cmd.name == name })
	return refusal("Usage: " + name + " " + commands[i].args)
}

func checkReason(s string) error {
	if len(s) > maxReason {
		return refusal(fmt.Sprintf("The reason is too long; at most %d characters.", maxReason))
	}
	return nil
}

// isTime reports whether a word is meant as a time, right or wrong.
func isTime(word string) bool { return word != "" && word[0] >= '0' && word[0] <= '9' }

// parseTime reads "30m", "12h" or "7d". A number alone counts units.
func parseTime(word string, unit, longest time.Duration) (time.Duration, error) {
	d, err := ParseDuration(word)
	if n, numErr := strconv.Atoi(word); numErr == nil && n > 0 {
		if d, err = time.Duration(n)*unit, nil; n > int(longest/unit) {
			err = ErrTooLong
		}
	}
	switch {
	case errors.Is(err, ErrTooLong) || (err == nil && d > longest):
		return 0, refusal("The time is too long; at most " + span(longest) + ".")
	case err != nil:
		return 0, refusal(fmt.Sprintf("%q is not a time. Use for example 30m, 12h or 7d.", word))
	}
	return d, nil
}

// find returns the online player that who means: a number, a name, or a part
// of a name that fits only one player.
func (c *Console) find(from caller, who string) (target, error) {
	players := c.online(from)
	match := func(ok func(target) bool) []target {
		return slices.DeleteFunc(slices.Clone(players), func(t target) bool { return !ok(t) })
	}
	if isRef.MatchString(who) {
		if found := match(func(t target) bool { return t.ref() == who }); len(found) == 1 {
			return found[0], nil
		}
		return target{}, refusal("This player left the server.")
	}
	id, err := strconv.Atoi(who)
	found := match(func(t target) bool { return err == nil && t.ID == id })
	named := match(func(t target) bool { return strings.EqualFold(t.Name, who) })
	switch {
	case len(found) == 0:
		found = named
	case slices.ContainsFunc(named, func(t target) bool { return t.ref() != found[0].ref() }):
		// A player who is called "5" must not get player 5 banned.
		return target{}, refusal(fmt.Sprintf("%s has a number as their name. Use a part of the other name, or the window.", named[0]))
	}
	if len(found) == 0 {
		found = match(func(t target) bool { return strings.Contains(strings.ToLower(t.Name), strings.ToLower(who)) })
	}
	switch {
	case len(found) == 1:
		return found[0], nil
	case len(found) > 1:
		names := []string{}
		for _, t := range found[:min(len(found), 8)] {
			names = append(names, t.String())
		}
		if len(found) > len(names) {
			names = append(names, "...")
		}
		return target{}, refusal("Several players fit: " + strings.Join(names, ", "))
	case !c.connected():
		return target{}, refusal("No game server is connected. It needs the Trapcat script of Build 15 or newer.")
	default:
		return target{}, refusal(fmt.Sprintf("%q is not on the server.", who))
	}
}

// findToPunish also protects the caller and the other admins from typing
// mistakes and from an admin who turned bad.
func (c *Console) findToPunish(from caller, who string) (target, error) {
	t, err := c.find(from, who)
	if err != nil || from.player == nil {
		return t, err
	}
	if t.ID == from.player.ID {
		return t, refusal("That is you.")
	}
	if c.isAdmin(t.ClientID) {
		return t, refusal(t.String() + " is an admin too. Do this in the terminal.")
	}
	return t, nil
}

func because(reason string) string {
	if reason == "" {
		return ""
	}
	return " Reason: " + reason
}

func cmdBan(ctx context.Context, c *Console, from caller, args string) (string, error) {
	who, reason := cut(args)
	if who == "" {
		return "", usage("tcban")
	}
	if word, _ := cut(reason); isTime(word) {
		if _, err := ParseDuration(word); err == nil {
			return "", refusal("tcban is forever. For some time, use: tctban " + who + " " + reason)
		}
	}
	return c.ban(ctx, from, who, 0, reason)
}

func cmdTempBan(ctx context.Context, c *Console, from caller, args string) (string, error) {
	who, rest := cut(args)
	word, reason := cut(rest)
	if who == "" || word == "" {
		return "", usage("tctban")
	}
	d, err := parseTime(word, 24*time.Hour, MaxBan)
	if err != nil {
		return "", err
	}
	return c.ban(ctx, from, who, d, reason)
}

// ban bans a player, or an IP address. A duration of 0 is forever.
func (c *Console) ban(ctx context.Context, from caller, who string, d time.Duration, reason string) (string, error) {
	if err := checkReason(reason); err != nil {
		return "", err
	}
	b := store.Ban{Reason: reason, By: from.by, Created: c.now()}
	howLong := "forever"
	if d > 0 {
		b.Expires, howLong = b.Created.Add(d), "for "+span(d)
	}
	ip, err := netip.ParseAddr(who)
	onlyIP := err == nil
	var t target
	if onlyIP {
		// Somebody who takes the IP of another user as their name must not
		// get that user banned.
		if i := slices.IndexFunc(c.online(from), func(t target) bool { return strings.EqualFold(t.Name, who) }); i >= 0 {
			t = c.online(from)[i]
			return "", refusal(fmt.Sprintf("%s has an IP as their name. To ban the player, use their number: %d", t, t.ID))
		}
		b.IP = ip.WithZone("").Unmap()
	} else {
		if t, err = c.findToPunish(from, who); err != nil {
			return "", err
		}
		b.IP = t.IP
		if t.Name != "" {
			b.Names = []string{t.Name}
		}
		if t.ClientID != "" {
			b.ClientIDs = []identity.ClientID{t.ClientID}
		}
	}
	if err := c.store.AddBan(ctx, b); err != nil {
		return "", err
	}
	saved, err := c.store.Ban(ctx, b.IP)
	if err != nil {
		return "", err
	}

	lines := []string{}
	if onlyIP {
		lines = append(lines, "Banned "+b.Range()+" "+howLong+"."+because(reason),
			"Nobody was kicked, and a player with a new IP is not recognized. If they are on the server, ban them by name.")
	} else {
		c.kick(t, "You are banned "+howLong+"."+because(reason))
		lines = append(lines, "Banned "+t.String()+" "+howLong+"."+because(reason))
		if t.ClientID == "" {
			lines = append(lines, "Their account is not known, so with a new IP and name they are not recognized.")
		}
	}
	if saved.Outlasts(b) {
		lines = append(lines, "This IP was already banned for longer, and that stays.")
	}
	return strings.Join(append(lines, c.trialNote()...), "\n"), nil
}

func (c *Console) trialNote() []string {
	if !c.trial {
		return nil
	}
	return []string{"Trial mode is on, so Trapcat lets them back in."}
}

func cmdKick(_ context.Context, c *Console, from caller, args string) (string, error) {
	who, reason := cut(args)
	if who == "" {
		return "", usage("tckick")
	}
	if err := checkReason(reason); err != nil {
		return "", err
	}
	t, err := c.findToPunish(from, who)
	if err != nil {
		return "", err
	}
	c.kick(t, "You were kicked."+because(reason))
	return "Kicked " + t.String() + "." + because(reason), nil
}

func cmdCooldown(_ context.Context, c *Console, from caller, args string) (string, error) {
	who, reason := cut(args)
	if who == "" {
		return "", usage("tccd")
	}
	d := defaultCooldown
	if word, rest := cut(reason); isTime(word) {
		var err error
		if d, err = parseTime(word, time.Minute, maxCooldown); err != nil {
			return "", err
		}
		reason = rest
	}
	if err := checkReason(reason); err != nil {
		return "", err
	}
	t, err := c.findToPunish(from, who)
	if err != nil {
		return "", err
	}
	c.cool(Cooldown{IP: t.IP, ClientID: t.ClientID, Name: t.Name, By: from.by, Reason: reason, Until: c.now().Add(d)})
	c.kick(t, "You were kicked and can join again in "+span(d)+"."+because(reason))
	lines := []string{"Kicked " + t.String() + ". They can join again in " + span(d) + "." + because(reason)}
	return strings.Join(append(lines, c.trialNote()...), "\n"), nil
}

func cmdUnban(ctx context.Context, c *Console, _ caller, args string) (string, error) {
	who, rest := cut(args)
	if who == "" || rest != "" {
		return "", usage("tcunban")
	}
	bans, err := c.store.Bans(ctx)
	if err != nil {
		return "", err
	}
	ip, notIP := netip.ParseAddr(strings.TrimSuffix(who, "/64"))
	named := func(name string) bool { return strings.EqualFold(name, who) }
	found := []store.Ban{}
	for _, b := range bans {
		if (notIP == nil && b.IP == networkAddr(ip)) || (notIP != nil && slices.ContainsFunc(b.Names, named)) {
			found = append(found, b)
		}
	}
	own := slices.DeleteFunc(slices.Clone(found), func(b store.Ban) bool { return b.Server })
	if len(own) > 1 { // possibly different people with the same name
		ranges := []string{}
		for _, b := range own[:min(len(own), 8)] {
			ranges = append(ranges, b.Range())
		}
		return "", refusal(who + " is banned on several IPs. Unban one of them: " + strings.Join(ranges, ", "))
	}

	lines := []string{}
	if len(own) == 1 {
		if err := c.store.RemoveBan(ctx, own[0].IP); err != nil && !errors.Is(err, store.ErrNotFound) {
			return "", err
		}
		line := "Unbanned " + own[0].Range()
		if len(own[0].Names) > 0 {
			line += " (" + strings.Join(own[0].Names, ", ") + ")"
		}
		lines = append(lines, line+".")
		if others := store.SameUser(bans)[own[0].Range()]; len(others) > 0 {
			lines = append(lines, "The same user is still banned on: "+strings.Join(others, ", "))
		}
	}
	if c.endCooldowns(func(cd Cooldown) bool {
		return (notIP == nil && cd.IP == networkAddr(ip)) || (notIP != nil && named(cd.Name))
	}) > 0 {
		lines = append(lines, "Ended the cooldown of "+who+".")
	}
	if len(found) > len(own) {
		lines = append(lines, "The ban made by your own server stays, so unban them there.")
	}
	if len(lines) == 0 {
		return "", refusal(who + " is not banned.")
	}
	return strings.Join(lines, "\n"), nil
}

func cmdInfo(ctx context.Context, c *Console, from caller, args string) (string, error) {
	who, _ := cut(args)
	if who == "" {
		return "", usage("tcinfo")
	}
	var t target
	lines := []string{}
	ip, err := netip.ParseAddr(who)
	if err == nil {
		t.IP = ip.WithZone("").Unmap()
	} else {
		if t, err = c.find(from, who); err != nil {
			return "", err
		}
		lines = append(lines, t.String())
	}
	net := back.Network{}
	if c.describe != nil {
		net = c.describe(t.IP)
	}
	vpn := map[string]string{"": "no", "VPN": "yes"}[net.Kind]
	if vpn == "" { // Tor or a datacenter
		vpn = "yes, " + net.Kind
	}
	lines = append(lines, "IP: "+t.IP.String(), "Provider: "+orNotKnown(net.Provider), "Country: "+orNotKnown(net.Country), "VPN: "+vpn)
	status, err := c.status(ctx, t)
	if err != nil {
		return "", err
	}
	return strings.Join(append(lines, status...), "\n"), nil
}

func orNotKnown(s string) string {
	if s == "" {
		return "not known"
	}
	return s
}

// status says what trapcat's own lists know about a player or an IP.
func (c *Console) status(ctx context.Context, t target) ([]string, error) {
	lines := []string{}
	if t.Serial != 0 && t.ClientID == "" {
		lines = append(lines, "Account: not known, they are not logged in")
	}
	if t.ClientID != "" {
		b, err := c.store.BanByClientID(ctx, t.ClientID)
		if err == nil {
			lines = append(lines, "This account is banned: "+about(b, c.now()))
		} else if !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
	}
	b, err := c.store.Ban(ctx, t.IP)
	if err == nil {
		who := ""
		if len(b.Names) > 0 {
			who = " (" + strings.Join(b.Names, ", ") + ")"
		}
		lines = append(lines, "This IP is banned"+who+": "+about(b, c.now()))
	} else if !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	if t.Serial == 0 {
		return lines, nil
	}
	if _, err := c.store.FindTrusted(ctx, t.ClientID, t.IP, t.Name); err == nil {
		lines = append(lines, "Trusted by an admin")
	} else if !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	return lines, nil
}

// about describes a ban: "yesterday by Admin1, reason: cheating".
func about(b store.Ban, now time.Time) string {
	return back.Report{BannedAt: b.Created, BannedBy: b.By, Reason: b.Reason}.Ban(now)
}

func cmdPlayers(_ context.Context, c *Console, from caller, args string) (string, error) {
	part, _ := cut(args)
	players := c.online(from)
	if len(players) == 0 && !c.connected() {
		return "", refusal("No game server is connected. It needs the Trapcat script of Build 15 or newer.")
	}
	lines, several := []string{}, slices.ContainsFunc(players, func(t target) bool { return t.service != players[0].service })
	for _, t := range players {
		if !strings.Contains(strings.ToLower(t.Name), strings.ToLower(part)) {
			continue
		}
		line := fmt.Sprintf("%4d  %-24s  %s", t.ID, orUnknown(t.Name), t.IP)
		if several {
			line += "  " + t.service
		}
		lines = append(lines, line)
	}
	n := "1 player"
	if len(lines) != 1 {
		n = fmt.Sprintf("%d players", len(lines))
	}
	return strings.Join(append(lines, n), "\n"), nil
}
