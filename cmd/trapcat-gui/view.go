package main

import (
	"context"
	"slices"
	"strconv"
	"time"

	tk "modernc.org/tk9.0"

	"github.com/trapcat-net/trapcat/internal/client"
	"github.com/trapcat-net/trapcat/internal/wire"
)

const (
	refreshInterval = 10 * time.Second
	attemptLimit    = 1000
)

type column struct {
	title string
	width int
}

// view is the main screen: a toolbar, the two lists and a status bar.
type view struct {
	app      *app
	c        *client.Client
	ctx      context.Context
	cancel   context.CancelFunc
	updating bool

	attempts []wire.Attempt
	bans     []wire.Ban
	trusted  []wire.Trusted
	noted    bool // whether the tab was chosen for the admin

	tabs         *tk.TNotebookWidget
	backPage     *tk.TFrameWidget
	attemptPage  *tk.TFrameWidget
	banPage      *tk.TFrameWidget
	trustedPage  *tk.TFrameWidget
	terminalPage *tk.TFrameWidget
	terminal     *terminal
	backTable    *table
	attemptTable *table
	banTable     *table
	trustedTable *table
	details      *tk.TextWidget
	status       *tk.TLabelWidget
	unban        *tk.TButtonWidget
	trust        *tk.TButtonWidget
	untrust      *tk.TButtonWidget
}

func (a *app) showView(c *client.Client) {
	p := a.newPage("Trapcat - " + c.Host())
	v := &view{app: a, c: c}
	v.ctx, v.cancel = context.WithCancel(context.Background())
	a.view = v

	tk.App.SetResizable(true, true)
	tk.WmMinSize(tk.App, 560, 320)
	tk.WmGeometry(tk.App, "900x540")
	v.menu()

	toolbar := p.TFrame(tk.Padding("4 4 4 4"))
	tk.Pack(toolbar, tk.Fill("x"))
	button := func(text string, do func()) *tk.TButtonWidget {
		b := toolbar.TButton(tk.Txt(text), tk.Command(do))
		tk.Pack(b, tk.Side("left"), tk.Padx(2))
		return b
	}
	button("Refresh", v.refresh)
	button("Ban...", v.showBan)
	v.unban = button("Unban", v.doUnban)
	v.trust = button("Trust...", v.showTrust)
	v.untrust = button("Untrust", v.doUntrust)
	button("Appeal Code...", v.showAppeal)

	v.status = p.TLabel(tk.Txt("Connecting..."), tk.Relief("sunken"), tk.Padding("4 2 4 2"))
	tk.Pack(v.status, tk.Side("bottom"), tk.Fill("x"))
	v.details = p.Text(tk.Height(7), tk.Wrap("word"), tk.State("disabled"), tk.Font("TkDefaultFont"), tk.Padx(6), tk.Pady(4))
	tk.Pack(v.details, tk.Side("bottom"), tk.Fill("x"), tk.Padx(4), tk.Pady(4))

	v.tabs = p.TNotebook()
	tk.Pack(v.tabs, tk.Fill("both"), tk.Expand(true), tk.Padx(4))
	v.backPage = v.tabs.TFrame()
	v.attemptPage = v.tabs.TFrame()
	v.banPage = v.tabs.TFrame()
	v.trustedPage = v.tabs.TFrame()
	v.terminalPage = v.tabs.TFrame()
	v.backTable = newTable(v.backPage, backColumns, v.selected)
	v.attemptTable = newTable(v.attemptPage, attemptColumns, v.selected)
	v.banTable = newTable(v.banPage, banColumns, v.selected)
	v.trustedTable = newTable(v.trustedPage, trustedColumns, v.selected)
	v.terminal = newTerminal(v)
	v.tabs.Add(v.backPage.Window, tk.Txt("Came Back"))
	v.tabs.Add(v.attemptPage.Window, tk.Txt("Tried to Get In"))
	v.tabs.Add(v.banPage.Window, tk.Txt("Bans"))
	v.tabs.Add(v.trustedPage.Window, tk.Txt("Trusted"))
	v.tabs.Add(v.terminalPage.Window, tk.Txt("Terminal"))
	tk.Bind(v.tabs, "<<NotebookTabChanged>>", tk.Command(v.selected))
	tk.Bind(tk.App, "<F5>", tk.Command(v.refresh))

	v.selected()
	v.refresh()
	go v.keepFresh()
}

func (v *view) menu() {
	menubar := tk.Menu()
	file := menubar.Menu(tk.Tearoff(false))
	file.AddCommand(tk.Lbl("Refresh"), tk.Accelerator("F5"), tk.Command(v.refresh))
	file.AddCommand(tk.Lbl("Disconnect"), tk.Command(v.app.showStart))
	file.AddSeparator()
	file.AddCommand(tk.Lbl("Quit"), tk.ExitHandler())
	menubar.AddCascade(tk.Lbl("File"), tk.Mnu(file))
	user := menubar.Menu(tk.Tearoff(false))
	user.AddCommand(tk.Lbl("Ban..."), tk.Command(v.showBan))
	user.AddCommand(tk.Lbl("Unban"), tk.Command(v.doUnban))
	user.AddCommand(tk.Lbl("Trust..."), tk.Command(v.showTrust))
	user.AddCommand(tk.Lbl("Untrust"), tk.Command(v.doUntrust))
	user.AddCommand(tk.Lbl("Appeal Code..."), tk.Command(v.showAppeal))
	user.AddSeparator()
	user.AddCommand(tk.Lbl("Copy IP Address"), tk.Command(v.copyIP))
	menubar.AddCascade(tk.Lbl("User"), tk.Mnu(user))
	v.app.addHelp(menubar)
	tk.App.Configure(tk.Mnu(menubar))
}

// close stops background work. Answers that still arrive are ignored.
func (v *view) close() {
	v.cancel()
	tk.Bind(tk.App, "<F5>", "")
}

// keepFresh refreshes the lists until the view is closed.
func (v *view) keepFresh() {
	t := time.NewTicker(refreshInterval)
	defer t.Stop()
	for {
		select {
		case <-v.ctx.Done():
			return
		case <-t.C:
			tk.PostEvent(v.refresh, true)
		}
	}
}

// background runs work away from the Tk thread, so a slow server never
// freezes the window, and then done on the Tk thread.
func (v *view) background(work func() error, done func(error)) {
	go func() {
		err := work()
		tk.PostEvent(func() {
			if v.ctx.Err() == nil {
				done(err)
			}
		}, false)
	}()
}

func (v *view) refresh() {
	if v.updating || v.ctx.Err() != nil {
		return
	}
	v.updating = true
	var (
		attempts []wire.Attempt
		bans     wire.Bans
		trusted  []wire.Trusted
	)
	v.background(func() (err error) {
		if attempts, err = v.c.Attempts(v.ctx, attemptLimit); err != nil {
			return err
		}
		if bans, err = v.c.Bans(v.ctx); err != nil {
			return err
		}
		trusted, err = v.c.Trusted(v.ctx)
		return err
	}, func(err error) {
		v.updating = false
		if err != nil {
			v.status.Configure(tk.Txt("Not updated: " + err.Error()))
			return
		}
		v.show(attempts, bans, trusted)
	})
}

func (v *view) show(attempts []wire.Attempt, list wire.Bans, trusted []wire.Trusted) {
	bans := list.Bans
	v.attempts, v.bans, v.trusted = attempts, bans, trusted
	rows, back := make([]row, 0, len(attempts)), []row{}
	for _, a := range attempts {
		id := strconv.FormatInt(a.ID, 10)
		rows = append(rows, row{id: id, cells: attemptRow(a), tag: a.Action})
		if a.Back != nil {
			back = append(back, row{id: id, cells: backRow(a), tag: a.Action})
		}
	}
	v.attemptTable.fill(rows)
	v.backTable.fill(back)
	if !v.noted && len(back) == 0 { // nobody came back: start with the list that has something
		v.tabs.Select(v.attemptPage.Window)
	}
	v.noted = true
	rows = make([]row, 0, len(bans))
	for _, b := range bans {
		rows = append(rows, row{id: banID(b), cells: banRow(b)})
	}
	v.banTable.fill(rows)
	rows = make([]row, 0, len(trusted))
	for _, t := range trusted {
		rows = append(rows, row{id: strconv.FormatInt(t.ID, 10), cells: trustedRow(t)})
	}
	v.trustedTable.fill(rows)
	v.selected()
	v.status.Configure(tk.Txt(statusText(len(back), len(attempts), list, time.Now())))
}

func (v *view) on(page *tk.TFrameWidget) bool { return v.tabs.Select("") == page.String() }

func (v *view) selectedAttempt() (wire.Attempt, bool) {
	var id string
	switch {
	case v.on(v.attemptPage):
		id = v.attemptTable.selected()
	case v.on(v.backPage):
		id = v.backTable.selected()
	}
	i := slices.IndexFunc(v.attempts, func(a wire.Attempt) bool { return strconv.FormatInt(a.ID, 10) == id })
	if i < 0 {
		return wire.Attempt{}, false
	}
	return v.attempts[i], true
}

func (v *view) selectedBan() (wire.Ban, bool) {
	id := v.banTable.selected()
	i := slices.IndexFunc(v.bans, func(b wire.Ban) bool { return banID(b) == id })
	if i < 0 || !v.on(v.banPage) {
		return wire.Ban{}, false
	}
	return v.bans[i], true
}

func (v *view) selectedTrusted() (wire.Trusted, bool) {
	id := v.trustedTable.selected()
	i := slices.IndexFunc(v.trusted, func(t wire.Trusted) bool { return strconv.FormatInt(t.ID, 10) == id })
	if i < 0 || !v.on(v.trustedPage) {
		return wire.Trusted{}, false
	}
	return v.trusted[i], true
}

// selected updates the details and buttons for the selected row.
func (v *view) selected() {
	text := "Select a user to see why Trapcat noticed them."
	a, isAttempt := v.selectedAttempt()
	b, isBan := v.selectedBan()
	t, isTrusted := v.selectedTrusted()
	switch {
	case isAttempt:
		text = attemptDetails(a)
	case isBan:
		text = banDetails(b)
	case isTrusted:
		text = trustedDetails(t)
	case v.on(v.terminalPage):
		text = "Type a command and press Enter, for example: tckick Tom spam\nThe same commands work in the game, with a slash: /tckick Tom spam"
		tk.Focus(v.terminal.input)
	case v.on(v.backPage):
		text = "Banned players who came back and were recognized for sure. Select one to see details."
	case v.on(v.trustedPage):
		text = "Trusted users get in, unless they are banned themselves. Select one to see details."
	case v.on(v.banPage):
		text = "Select a ban to see its details."
	}
	v.details.Configure(tk.State("normal"))
	v.details.Delete("1.0", tk.END)
	v.details.Insert("1.0", text)
	v.details.Configure(tk.State("disabled"))
	v.unban.Configure(tk.State(enabled(isBan && !b.Server)))
	v.trust.Configure(tk.State(enabled(isAttempt)))
	v.untrust.Configure(tk.State(enabled(isTrusted)))
}

func enabled(on bool) string {
	if on {
		return "normal"
	}
	return "disabled"
}

func (v *view) copyIP() {
	ip := ""
	if a, ok := v.selectedAttempt(); ok {
		ip = a.IP
	} else if b, ok := v.selectedBan(); ok {
		ip = b.IP
	} else if t, ok := v.selectedTrusted(); ok {
		ip = t.IP
	}
	if ip != "" {
		tk.ClipboardClear()
		tk.ClipboardAppend(ip)
	}
}

// showBan bans the selected user, or asks for an IP if none is selected.
func (v *view) showBan() {
	d := newDialog("Ban User")
	var ip, name *tk.TEntryWidget
	a, ok := v.selectedAttempt()
	if ok {
		d.note("Ban " + orDash(a.Name) + " (" + a.IP + ")? Their name and client ID are banned too, if they are known.")
	} else {
		ip = d.entry("IP address:", "", "")
		name = d.entry("Name (optional):", "", "")
	}
	reason := d.entry("Reason:", "", "")
	tk.Focus(reason)
	if ip != nil {
		tk.Focus(ip)
	}
	duration := d.choice("Duration:", durationNames)
	d.buttons("Ban", func() error {
		req := wire.BanRequest{
			AttemptID: a.ID, Reason: reason.Textvariable(), DurationSeconds: durationSeconds(duration.Textvariable()),
		}
		if ip != nil {
			req.IP = ip.Textvariable()
			if n := name.Textvariable(); n != "" {
				req.Identifiers = map[string]string{"name": n}
			}
		}
		d.close()
		var res wire.BanResult
		v.background(func() (err error) {
			res, err = v.c.Ban(v.ctx, req)
			return err
		}, func(err error) {
			v.changed("The user was not banned.", err)
			if err != nil {
				return
			}
			if note := longerThanAsked(req, res, time.Now()); note != "" {
				tk.MessageBox(tk.Title("Trapcat"), tk.Msg("The user stays banned for longer."), tk.Detail(note))
			}
		})
		return nil
	})
}

func (v *view) doUnban() {
	b, ok := v.selectedBan()
	if !ok || b.Server || !ask("Unban "+banRange(b)+"?", unbanWarning(b)) {
		return
	}
	v.background(func() error { return v.c.Unban(v.ctx, b.IP) },
		func(err error) { v.changed("The user was not unbanned.", err) })
}

// showTrust asks whether to trust the selected user.
func (v *view) showTrust() {
	if a, ok := v.selectedAttempt(); ok {
		v.askTrust(a, "")
	}
}

// askTrust asks whether to trust the user of an attempt.
func (v *view) askTrust(a wire.Attempt, details string) {
	d := newDialog("Trust User")
	if details != "" {
		d.note(details)
	}
	d.note("Trust " + orDash(a.Name) + " (" + a.IP + ")? Trapcat then always lets them in, unless they are banned themselves.")
	note := d.entry("Note (optional):", "", "")
	tk.Focus(note)
	d.buttons("Trust", func() error {
		req := wire.TrustRequest{AttemptID: a.ID, Note: note.Textvariable()}
		d.close()
		v.background(func() error { return v.c.Trust(v.ctx, req) },
			func(err error) { v.changed("The user is not trusted.", err) })
		return nil
	})
}

func (v *view) doUntrust() {
	t, ok := v.selectedTrusted()
	if !ok || !ask("Stop trusting "+trustedName(t)+"?", "Trapcat then judges them like everybody else.") {
		return
	}
	v.background(func() error { return v.c.Untrust(v.ctx, t.ID) },
		func(err error) { v.changed("The user is still trusted.", err) })
}

// showAppeal asks for the code a blocked user gave, and shows why they
// were blocked.
func (v *view) showAppeal() {
	d := newDialog("Appeal Code")
	code := d.entry("Code from the user:", "", "")
	d.buttons("Find", func() error {
		text := code.Textvariable()
		d.close()
		var a wire.Attempt
		v.background(func() (err error) {
			a, err = v.c.AttemptByCode(v.ctx, text)
			return err
		}, func(err error) {
			if err != nil {
				showError("Nobody was found.", err)
				return
			}
			v.askTrust(a, attemptDetails(a))
		})
		return nil
	})
}

func (v *view) changed(failure string, err error) {
	if err != nil {
		showError(failure, err)
	}
	v.refresh()
}

// table is a list with columns and a scrollbar.
type table struct {
	tree *tk.TTreeviewWidget
	rows []row
}

type row struct {
	id    string
	cells []string
	tag   string // "block" and "flag" have their own color
}

func newTable(parent *tk.TFrameWidget, columns []column, onSelect func()) *table {
	ids := make([]string, len(columns))
	for i := range columns {
		ids[i] = strconv.Itoa(i)
	}
	bar := parent.TScrollbar()
	tk.Pack(bar, tk.Side("right"), tk.Fill("y"))
	t := &table{tree: parent.TTreeview(tk.Columns(ids), tk.Show("headings"), tk.Selectmode("browse"),
		tk.Yscrollcommand(func(e *tk.Event) { e.ScrollSet(bar) }))}
	tk.Pack(t.tree, tk.Fill("both"), tk.Expand(true))
	bar.Configure(tk.Command(func(e *tk.Event) { e.Yview(t.tree) }))
	for i, c := range columns {
		t.tree.Column(i, tk.Anchor("w"), tk.Width(c.width))
		t.tree.Heading(i, tk.Txt(c.title), tk.Anchor("w"))
	}
	t.tree.TagConfigure("block", tk.Foreground("#b00000"))
	t.tree.TagConfigure("trial", tk.Foreground("#b00000"))
	t.tree.TagConfigure("flag", tk.Foreground("#806000"))
	tk.Bind(t.tree, "<<TreeviewSelect>>", tk.Command(onSelect))
	return t
}

// fill shows rows and keeps the selection and what the admin scrolled to. It does nothing if they are
// already shown, so the list does not jump while an admin reads it.
func (t *table) fill(rows []row) {
	if slices.EqualFunc(t.rows, rows, func(a, b row) bool {
		return a.id == b.id && a.tag == b.tag && slices.Equal(a.cells, b.cells)
	}) {
		return
	}
	keep, top := t.selected(), t.top()
	if len(t.rows) > 0 && top == t.rows[0].id {
		top = "" // not scrolled: show what is new
	}
	for _, r := range t.rows {
		t.tree.Delete(r.id)
	}
	for _, r := range rows {
		t.tree.Insert("", "end", tk.Id(r.id), tk.Values(r.cells), tk.Tags(r.tag))
	}
	t.rows = rows
	if slices.ContainsFunc(rows, func(r row) bool { return r.id == keep }) {
		t.tree.Selection("set", keep)
	}
	if slices.ContainsFunc(rows, func(r row) bool { return r.id == top }) {
		// Coming from below, Tk stops as soon as the row is at the top.
		t.tree.See(rows[len(rows)-1].id)
		t.tree.See(top)
	}
}

// top returns the first row that can be seen, or "" if there is none.
func (t *table) top() string {
	for y := 0; y < 60; y += 4 { // the heading is above the rows
		if id := t.tree.IdentifyItem(4, y); id != "" {
			return id
		}
	}
	return ""
}

func (t *table) selected() string {
	if s := t.tree.Selection(""); len(s) > 0 {
		return s[0]
	}
	return ""
}
