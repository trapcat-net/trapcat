package main

import (
	"strconv"
	"strings"
	"time"

	tk "modernc.org/tk9.0"

	"github.com/trapcat-net/trapcat/internal/back"
	"github.com/trapcat-net/trapcat/internal/wire"
)

// details is what the panel on the right shows about the selected row.
type details struct {
	alarm string // red line on top, or empty
	title string
	rows  []detail
}

// detail is one line. An empty one is a gap. Without a label it belongs to
// the line above.
type detail struct {
	label  string
	pieces []piece
}

// piece is text with a style: "" for normal text, or one of the styles in
// newDetailsPanel.
type piece struct{ text, style string }

func (d *details) add(label string, pieces ...piece) {
	d.rows = append(d.rows, detail{label, pieces})
}
func (d *details) text(label, value string) { d.add(label, piece{value, ""}) }
func (d *details) gap()                     { d.rows = append(d.rows, detail{}) }

// String returns the details as plain text, for dialogs.
func (d details) String() string {
	lines := []string{}
	for _, s := range []string{d.alarm, d.title} {
		if s != "" {
			lines = append(lines, s)
		}
	}
	for _, r := range d.rows {
		line := r.label
		if line != "" {
			line += ": "
		}
		for _, p := range r.pieces {
			line += p.text
		}
		if line != "" {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}

// bannedBy is "yesterday by Admin1", with the admin in a box.
func bannedBy(when, admin string) []piece {
	out := []piece{{when, ""}}
	if admin != "" {
		out = append(out, piece{" by ", ""}, piece{admin, "admin"})
	}
	return out
}

// network adds an address and who it belongs to.
func (d *details) network(label string, n back.Network) {
	d.text(label, n.IP)
	owner := n
	owner.Kind = ""
	if s := owner.Owner(); s != "" {
		d.text("", s)
	}
	if n.Kind != "" {
		d.add("", piece{n.Kind, "vpn"})
	}
}

func resultPiece(action string) piece {
	style := "warn"
	if action == "block" {
		style = "bad"
	}
	return piece{result(action), style}
}

func attemptDetails(a wire.Attempt) details {
	d := details{title: orDash(a.Name)}
	if r := a.Back; r != nil {
		d.alarm, d.title, _ = strings.Cut(r.Title(), ": ")
		d.network("Old IP", r.Old)
		d.network("New IP", r.New)
		d.gap()
		d.add("Banned", bannedBy(back.Day(r.BannedAt, time.Now()), r.BannedBy)...)
		if r.Reason != "" {
			d.add("Reason", piece{r.Reason, "reason"})
		}
		for i, e := range r.Evidence {
			d.text(first(i, "Evidence"), e)
		}
	} else {
		d.text("IP", a.IP)
		d.gap()
		for i, reason := range a.Reasons {
			d.text(first(i, "Why"), "• "+reason)
		}
	}
	d.gap()
	d.add("Result", resultPiece(a.Action), piece{", " + strconv.Itoa(a.Score) + " of 100", ""})
	d.text("First seen", a.First.Local().Format(timeFormat))
	if a.Code != "" {
		d.text("Appeal", a.Code)
	}
	return d
}

// first returns the label for the first of several lines.
func first(i int, label string) string {
	if i > 0 {
		return ""
	}
	return label
}

func banDetails(b wire.Ban) details {
	d := details{title: strings.Join(b.Names, ", ")}
	if d.title == "" {
		d.title = banRange(b)
	}
	d.text("IP", banRange(b))
	d.add("Banned", bannedBy(banned(b), b.BannedBy)...)
	if b.Reason != "" {
		d.add("Reason", piece{b.Reason, "reason"})
	}
	d.text("Expires", expiry(b.Expires))
	d.gap()
	if b.Server {
		d.text("From", "your server, so unban it there")
	} else {
		d.text("From", "Trapcat")
	}
	if b.ClientIDs == 0 {
		d.text("Account", "not known, so on a new IP only the name can be recognized")
	} else {
		d.text("Account", "known")
	}
	for i, ip := range b.SameUser {
		d.text(first(i, "Also on"), ip)
	}
	return d
}

func trustedDetails(t wire.Trusted) details {
	d := details{title: trustedName(t)}
	d.text("Trusted", "since "+t.Created.Local().Format(timeFormat))
	if t.ClientID {
		d.text("Known by", "their client ID, on any IP")
	} else {
		d.text("Known by", "name and IP, until Trapcat sees their client ID")
	}
	if t.Note != "" {
		d.add("Note", piece{t.Note, "reason"})
	}
	return d
}

func playerDetails(p wire.Player) details {
	d := details{title: orDash(p.Name)}
	d.text("Player", strconv.Itoa(p.ID)+" on "+p.Server)
	d.network("IP", back.Network{IP: p.IP, Provider: p.Provider, Country: p.Country, Kind: p.Kind})
	if p.LoggedIn {
		d.text("Account", "known")
	} else {
		d.text("Account", "not known, they are not logged in")
	}
	return d
}

func newDetailsPanel(parent *tk.TFrameWidget) *tk.TextWidget {
	t := parent.Text(tk.Width(38), tk.Wrap("word"), tk.State("disabled"), tk.Font(fontFamily(), 9), tk.Padx(10), tk.Pady(8),
		tk.Tabs("66"), tk.Background("#f4f2ec"), tk.Relief("sunken"), tk.Borderwidth(2), tk.Cursor("arrow"))
	t.TagConfigure("alarm", tk.Foreground("#b00c0c"), tk.Background("#fbdcd8"), tk.Lmargin1(6), tk.Lmargincolor("#fbdcd8"), tk.Spacing1(4), tk.Spacing3(4), tk.Font(fontFamily(), 9, "bold"))
	t.TagConfigure("title", tk.Spacing1(6), tk.Font(fontFamily(), 13, "bold"), tk.Spacing3(6))
	t.TagConfigure("row", tk.Lmargin2(66), tk.Spacing1(2), tk.Spacing3(2))
	t.TagConfigure("label", tk.Foreground("#666666"))
	box := func(style, background, color string) {
		t.TagConfigure(style, tk.Background(background), tk.Foreground(color), tk.Font(fontFamily(), 9, "bold"))
	}
	// Soft colors: the red line at the top must stay the loudest.
	box("admin", "#dbe7f5", "#2b4a78")
	box("reason", "#f7ebc3", "#5f4a14")
	box("vpn", "#e4dcf7", "#553a9c")
	t.TagConfigure("bad", tk.Foreground("#c01010"), tk.Font(fontFamily(), 9, "bold"))
	t.TagConfigure("warn", tk.Foreground("#805000"), tk.Font(fontFamily(), 9, "bold"))
	return t
}

func showDetails(t *tk.TextWidget, d details) {
	t.Configure(tk.State("normal"))
	t.Delete("1.0", tk.END)
	if d.alarm != "" {
		t.Insert("end", d.alarm+"\n", "alarm")
	}
	if d.title != "" {
		t.Insert("end", d.title+"\n", "title")
	}
	for _, r := range d.rows {
		start := t.Index("end - 1 chars")
		if len(r.pieces) > 0 && r.pieces[0].style != "hint" {
			t.Insert("end", r.label+"\t", "label")
		}
		for _, p := range r.pieces {
			switch p.style {
			case "admin", "reason", "vpn":
				t.Insert("end", " "+p.text+" ", p.style)
			case "hint", "":
				t.Insert("end", p.text)
			default:
				t.Insert("end", p.text, p.style)
			}
		}
		t.Insert("end", "\n")
		if len(r.pieces) == 0 || r.pieces[0].style != "hint" {
			t.TagAdd("row", start, "end")
		}
	}
	t.Configure(tk.State("disabled"))
}
