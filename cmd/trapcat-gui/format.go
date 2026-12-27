package main

import (
	"fmt"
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
	{"Last Try", 125}, {"Name", 150}, {"IP Address", 150}, {"Result", 80}, {"Score", 55}, {"Tries", 50}, {"Service", 110},
}

func attemptRow(a wire.Attempt) []string {
	return []string{
		a.Last.Local().Format(timeFormat), orDash(a.Name), a.IP, result(a.Action),
		strconv.Itoa(a.Score), strconv.Itoa(a.Tries), a.Service,
	}
}

var backColumns = []column{
	{"Last Try", 125}, {"Name", 120}, {"Banned Player", 120}, {"New IP", 120}, {"Provider", 160}, {"Country", 100}, {"Result", 90},
}

func backRow(a wire.Attempt) []string {
	return []string{
		a.Last.Local().Format(timeFormat), orDash(a.Name), orDash(a.Back.BannedName()), a.IP,
		orDash(a.Back.New.Provider), orDash(a.Back.New.Country), result(a.Action),
	}
}

func statusText(back, attempts int, bans wire.Bans, now time.Time) string {
	s := count(back, "banned player") + " came back, " + count(attempts, "user") + " tried to get in, " +
		count(len(bans.Bans), "active ban") + ".  Updated " + now.Format("15:04:05")
	if bans.Trial {
		s = "TRIAL MODE, nobody is blocked.  " + s
	}
	return s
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

func attemptDetails(a wire.Attempt) string {
	if a.Back != nil {
		return a.Back.Title() + "\n" + strings.Join(a.Back.Lines(time.Now()), "\n") + "\n" + summary(a)
	}
	return summary(a) + "\n• " + strings.Join(a.Reasons, "\n• ")
}

func summary(a wire.Attempt) string {
	first := fmt.Sprintf("%s: %d of 100 points. First seen %s.", result(a.Action), a.Score, a.First.Local().Format(timeFormat))
	if a.Code != "" {
		first += " Appeal code: " + a.Code + "."
	}
	return first
}

var banColumns = []column{
	{"IP Address", 140}, {"Names", 150}, {"Banned", 125}, {"Banned By", 100}, {"Expires", 125}, {"From", 70}, {"Reason", 150},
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

func banDetails(b wire.Ban) string {
	s := "Banned " + banned(b)
	if b.BannedBy != "" {
		s += " by " + b.BannedBy
	}
	s += ". Expires: " + expiry(b.Expires) + "."
	if b.Server {
		s += "\n• Made on your server, so unban it there."
	}
	if len(b.Names) > 0 {
		s += "\n• Names: " + strings.Join(b.Names, ", ")
	}
	if b.ClientIDs == 0 {
		s += "\n• No client ID is known, so on a new IP only the name can be recognized."
	}
	if len(b.SameUser) > 0 {
		s += "\n• The same user is also banned on: " + strings.Join(b.SameUser, ", ")
	}
	if b.Reason != "" {
		s += "\n• Reason: " + b.Reason
	}
	return s
}

var trustedColumns = []column{
	{"Name", 180}, {"IP Address", 180}, {"Recognized By", 150}, {"Trusted Since", 125}, {"Note", 170},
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

func trustedDetails(t wire.Trusted) string {
	s := trustedName(t) + " has been trusted since " + t.Created.Local().Format(timeFormat) + "."
	if t.ClientID {
		s += "\n• Recognized by their client ID, on any IP."
	} else {
		s += "\n• Recognized by name and IP until Trapcat sees their client ID."
	}
	if t.Note != "" {
		s += "\n• Note: " + t.Note
	}
	return s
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
