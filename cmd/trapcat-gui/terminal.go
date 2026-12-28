package main

import (
	"strings"

	tk "modernc.org/tk9.0"

	"github.com/trapcat-net/trapcat/internal/wire"
)

// maxTerminal is how many lines the terminal keeps.
const maxTerminal = 2000

// terminal is the tab where admins type commands such as "tcban Tom".
type terminal struct {
	v       *view
	output  *tk.TextWidget
	input   *tk.TEntryWidget
	history history
	lines   []string
}

func newTerminal(v *view) *terminal {
	t := &terminal{v: v}
	row := v.terminalPage.TFrame(tk.Padding("0 4 0 0"))
	tk.Pack(row, tk.Side("bottom"), tk.Fill("x"))
	tk.Pack(row.TLabel(tk.Txt(">"), tk.Font("TkFixedFont")), tk.Side("left"), tk.Padx(4))
	t.input = row.TEntry(tk.Textvariable(""), tk.Font("TkFixedFont"))
	tk.Pack(t.input, tk.Side("left"), tk.Fill("x"), tk.Expand(true))
	bar := v.terminalPage.TScrollbar()
	tk.Pack(bar, tk.Side("right"), tk.Fill("y"))
	t.output = v.terminalPage.Text(tk.Height(4), tk.Wrap("word"), tk.State("disabled"), tk.Font("TkFixedFont"), tk.Padx(6), tk.Pady(4),
		tk.Yscrollcommand(func(e *tk.Event) { e.ScrollSet(bar) }))
	tk.Pack(t.output, tk.Fill("both"), tk.Expand(true))
	bar.Configure(tk.Command(func(e *tk.Event) { e.Yview(t.output) }))

	tk.Bind(t.input, "<Return>", tk.Command(t.enter))
	tk.Bind(t.input, "<Up>", tk.Command(func() { t.recall(-1) }))
	tk.Bind(t.input, "<Down>", tk.Command(func() { t.recall(1) }))
	t.print("Trapcat terminal. Type tchelp to see all commands.")
	return t
}

func (t *terminal) print(text string) {
	t.lines = append(t.lines, strings.Split(text, "\n")...)
	t.lines = t.lines[max(0, len(t.lines)-maxTerminal):]
	t.output.Configure(tk.State("normal"))
	t.output.Delete("1.0", tk.END)
	t.output.Insert("1.0", strings.Join(t.lines, "\n"))
	t.output.Configure(tk.State("disabled"))
	t.output.See(tk.END)
}

func (t *terminal) recall(step int) {
	t.input.Configure(tk.Textvariable(t.history.move(step)))
	t.input.Icursor(tk.END)
}

// enter sends the command that was typed.
func (t *terminal) enter() {
	line := strings.TrimSpace(t.input.Textvariable())
	if line == "" {
		return
	}
	t.input.Configure(tk.Textvariable(""))
	t.history.add(line)
	t.print("> " + line)
	var res wire.CommandResult
	t.v.background(func() (err error) {
		res, err = t.v.c.Command(t.v.ctx, line)
		return err
	}, func(err error) {
		if err != nil {
			t.print(err.Error())
			return
		}
		t.print(res.Text)
		t.v.refresh()
	})
}

// history is what was typed before, for the Up and Down keys.
type history struct {
	lines []string
	at    int // len(lines) means a new, empty line
}

func (h *history) add(line string) {
	if n := len(h.lines); n == 0 || h.lines[n-1] != line {
		h.lines = append(h.lines, line)
	}
	h.at = len(h.lines)
}

func (h *history) move(step int) string {
	h.at = max(0, min(h.at+step, len(h.lines)))
	if h.at == len(h.lines) {
		return ""
	}
	return h.lines[h.at]
}
