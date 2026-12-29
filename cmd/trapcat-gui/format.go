package main

import (
	"net"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/trapcat-net/trapcat/internal/wire"
)

const timeFormat = "2006-01-02 15:04"

// durations are the choices in the ban dialog.
var (
	durationNames = []string{"Forever", "1 day", "7 days", "30 days"}
	durationDays  = map[string]int64{"Forever": 0, "1 day": 1, "7 days": 7, "30 days": 30}
)

func durationSeconds(name string) int64 { return durationDays[name] * 24 * 60 * 60 }

var attemptColumns = []column{
	{"Last Try", 115}, {"Name", 130}, {"IP Address", 130}, {"Result", 90}, {"Score", 50}, {"Tries", 45}, {"Service", 100},
}

func attemptRow(a wire.Attempt) []string {
	return []string{
		a.Last.Local().Format(timeFormat), orDash(a.Name), a.IP, result(a.Action),
		strconv.Itoa(a.Score), strconv.Itoa(a.Tries), a.Service,
	}
}

var backColumns = []column{
	{"Last Try", 110}, {"Name", 85}, {"Banned Player", 90}, {"New IP", 100}, {"Provider", 115}, {"Country", 80}, {"VPN", 45}, {"Result", 85},
}

func backRow(a wire.Attempt) []string {
	return []string{
		a.Last.Local().Format(timeFormat), orDash(a.Name), orDash(a.Back.BannedName()), a.IP,
		orDash(a.Back.New.Provider), orDash(a.Back.New.Country), orDash(a.Back.New.Kind), result(a.Action),
	}
}

// statusText is the first cell at the bottom of the window.
func statusText(trial bool, path, host string) string {
	switch {
	case trial:
		return "TRIAL MODE, nobody is blocked"
	case path != "":
		return "Connected to this computer"
	case isLoopback(host): // or, through a tunnel, another one
		return "Connected"
	default:
		return "Connected to another server"
	}
}

// isLoopback reports whether a host is an address such as "127.0.0.1:8787".
func isLoopback(host string) bool {
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	ip, err := netip.ParseAddr(strings.Trim(host, "[]"))
	return host == "localhost" || (err == nil && ip.IsLoopback())
}

func serverText(p wire.Players) string {
	if !p.Connected {
		return "No game server connected"
	}
	return count(len(p.Players), "player") + " online"
}

// firewallText tells whether a ban blocks the IP on the whole computer.
func firewallText(f wire.Firewall, trial bool) string {
	switch {
	case f.Problem != "":
		return "Firewall NOT WORKING"
	case trial:
		return "Firewall waits (trial)"
	default:
		return "Firewall blocks " + count(f.Blocked, "IP")
	}
}

func result(action string) string {
	switch action {
	case "trial":
		return "Let in (trial)"
	case "block":
		return "Blocked"
	case "flag":
		return "Let in"
	default:
		return action
	}
}

var banColumns = []column{
	{"IP Address", 115}, {"Names", 110}, {"Banned", 110}, {"Banned By", 85}, {"Expires", 110}, {"From", 60}, {"Reason", 115},
}

func banRow(b wire.Ban) []string {
	return []string{
		banRange(b), orDash(strings.Join(b.Names, ", ")), banned(b), orDash(b.BannedBy), expiry(b.Expires), from(b), b.Reason,
	}
}

// banID tells apart a ban by trapcat and one by the server on the same IP.
func banID(b wire.Ban) string { return from(b) + " " + b.IP }

// from is where the ban was made.
func from(b wire.Ban) string {
	if b.Server {
		return "Server"
	}
	return "Trapcat"
}

// banned is when the ban was made. Some servers do not say.
func banned(b wire.Ban) string {
	if b.Created.Unix() <= 0 {
		return "-"
	}
	return b.Created.Local().Format(timeFormat)
}

// banRange is what the ban covers. Agents before Build 9 do not say.
func banRange(b wire.Ban) string {
	if b.Range == "" {
		return b.IP
	}
	return b.Range
}

var trustedColumns = []column{
	{"Name", 150}, {"IP Address", 135}, {"Recognized By", 110}, {"Trusted Since", 115}, {"Note", 170},
}

func trustedRow(t wire.Trusted) []string {
	return []string{orDash(t.Name), orDash(t.IP), recognizedBy(t), t.Created.Local().Format(timeFormat), t.Note}
}

func recognizedBy(t wire.Trusted) string {
	if t.ClientID {
		return "Client ID"
	}
	return "Name and IP"
}

func trustedName(t wire.Trusted) string {
	switch {
	case t.Name != "":
		return t.Name
	case t.IP != "":
		return t.IP
	default:
		return "this user"
	}
}

// unbanWarning is what an admin should know before unbanning.
func unbanWarning(b wire.Ban) string {
	s := "Trapcat also forgets the names and client IDs of this ban."
	if len(b.SameUser) > 0 {
		s += "\n\nThe same user stays banned until you also unban: " + strings.Join(b.SameUser, ", ")
	}
	return s
}

// longerThanAsked tells an admin that a ban was not shortened, or
// returns "" if it lasts as long as asked.
func longerThanAsked(req wire.BanRequest, res wire.BanResult, now time.Time) string {
	if req.DurationSeconds == 0 {
		return ""
	}
	end := now.Add(time.Duration(req.DurationSeconds)*time.Second + time.Minute)
	if res.Expires != nil && !res.Expires.After(end) {
		return ""
	}
	return "This IP was already banned for longer. Expires: " + expiry(res.Expires) + ".\n\nTo shorten a ban, unban it first."
}

func expiry(t *time.Time) string {
	if t == nil {
		return "Never"
	}
	return t.Local().Format(timeFormat)
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func count(n int, one string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + one + "s"
}
