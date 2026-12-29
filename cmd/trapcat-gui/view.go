package main

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	tk "modernc.org/tk9.0"

	"github.com/trapcat-net/trapcat/internal/client"
	"github.com/trapcat-net/trapcat/internal/config"
	"github.com/trapcat-net/trapcat/internal/version"
	"github.com/trapcat-net/trapcat/internal/wire"
)

const (
	refreshInterval = 5 * time.Second
	attemptLimit    = 1000
)

type column struct {
	title string
	width int
}

// view is the main screen: a toolbar, tabs with lists, details on the right
// and a status bar.
type view struct {
	app      *app
	c        *client.Client
	path     string // the config file, if it is on this computer
	use      string // what trapcat is used for; empty until the server says it
	ctx      context.Context
	cancel   context.CancelFunc
	updating bool

	attempts []wire.Attempt
	bans     []wire.Ban
	trusted  []wire.Trusted
	players  wire.Players
	noted    bool // whether the tab was chosen for the admin

	tabs         *tk.TNotebookWidget
	backPage     *tk.TFrameWidget
	attemptPage  *tk.TFrameWidget
	onlinePage   *tk.TFrameWidget
	banPage      *tk.TFrameWidget
	trustedPage  *tk.TFrameWidget
	terminalPage *tk.TFrameWidget
	terminal     *terminal
	backTable    *table
	attemptTable *table
	onlineTable  *table
	banTable     *table
	trustedTable *table
	details      *tk.TextWidget
	shown        string           // the text in details, so that it does not flicker
	status       *tk.TLabelWidget // the other cells are to the right
	newCell      func(side string, grow bool) *tk.TLabelWidget
	firewall     *tk.TLabelWidget // nil until the server says that it uses one
	server       *tk.TLabelWidget
	back         *tk.TLabelWidget
	active       *tk.TLabelWidget
	updated      *tk.TLabelWidget
	statusText   string
	message      string // what a button did, shown in status for a while
	messageUntil time.Time
	unban        *tool
	kick         *tool
	cooldown     *tool
	trust        *tool
	untrust      *tool
	credits      *credits // nil unless open
}

func (a *app) showView(c *client.Client, path, use string) {
	size := "1060x600"
	if a.view != nil { // again, with other settings: keep the size the admin chose
		size, _, _ = strings.Cut(tk.WmGeometry(tk.App), "+")
		tk.App.Configure(tk.Mnu("")) // a second menu would make the window too tall
		tk.Update()                  // lets other events run, so the old view must still be whole
	}
	p := a.newPage("Trapcat")
	v := &view{app: a, c: c, path: path, use: use}
	v.ctx, v.cancel = context.WithCancel(context.Background())
	a.view = v

	tk.App.SetResizable(true, true)
	tk.WmMinSize(tk.App, 780, 380)
	v.menu()
	tk.WmGeometry(tk.App, size) // after the menu, which takes some of the height

	toolbar := p.Frame(tk.Relief("raised"), tk.Borderwidth(1))
	tk.Pack(toolbar, tk.Fill("x"))
	a.newTool(toolbar, "refresh", "Refresh", v.refresh)
	separator(toolbar)
	a.newTool(toolbar, "ban", "Ban", v.showBan)
	v.unban = a.newSwitchedTool(toolbar, "unban", "Unban", v.doUnban)
	if v.game() {
		v.kick = a.newSwitchedTool(toolbar, "kick", "Kick", v.showKick)
		v.cooldown = a.newSwitchedTool(toolbar, "cool", "Cooldown", v.showCooldown)
	}
	separator(toolbar)
	a.newTool(toolbar, "info", "Info", v.showInfo)
	v.trust = a.newSwitchedTool(toolbar, "trust", "Trust", v.showTrust)
	v.untrust = a.newSwitchedTool(toolbar, "untrust", "Untrust", v.doUntrust)
	a.newTool(toolbar, "code", "Appeal", v.showAppeal)
	badge := toolbar.Label(tk.Image(a.icons.get("badge")), tk.Cursor("hand2"), tk.Borderwidth(0))
	tk.Pack(badge, tk.Side("right"), tk.Anchor("n"))
	tk.Bind(badge, "<Button-1>", tk.Command(v.toggleCredits))

	bottom := p.TFrame()
	tk.Pack(bottom, tk.Side("bottom"), tk.Fill("x"))
	tk.Pack(p.TSeparator(tk.Orient("horizontal")), tk.Side("bottom"), tk.Fill("x"), tk.Pady("4 0"))
	// Plain text with a thin line between the parts.
	cell := func(side string, grow bool) *tk.TLabelWidget {
		l := bottom.TLabel(tk.Padding("8 3 8 3"))
		tk.Pack(l, tk.Side(side), tk.Fill("x"), tk.Expand(grow))
		if side == "right" {
			tk.Pack(bottom.TSeparator(tk.Orient("vertical")), tk.Side(side), tk.Fill("y"), tk.Pady(3))
		}
		return l
	}
	v.newCell = cell
	cell("right", false).Configure(tk.Txt("Trapcat Build "+version.Build), tk.Image(a.icons.get("cat-16")), tk.Compound("left"))
	v.updated = cell("right", false)
	v.active = cell("right", false)
	v.back = cell("right", false)
	if v.game() {
		v.server = cell("right", false)
	}
	v.status = cell("left", true)
	v.setStatus("Connecting...")
	// The address is only shown on request: admins share pictures of the window.
	tk.Bind(v.status, "<Enter>", tk.Command(func() { v.status.Configure(tk.Txt("Connected to " + c.Host())) }))
	tk.Bind(v.status, "<Leave>", tk.Command(func() { v.status.Configure(tk.Txt(v.statusText)) }))

	v.details = newDetailsPanel(p)
	tk.Pack(v.details, tk.Side("right"), tk.Fill("y"), tk.Padx("0 4"), tk.Pady("6 0"))

	v.tabs = p.TNotebook()
	tk.Pack(v.tabs, tk.Fill("both"), tk.Expand(true), tk.Padx(4), tk.Pady("6 0"))
	v.backPage = v.tabs.TFrame()
	v.attemptPage = v.tabs.TFrame()
	v.onlinePage = v.tabs.TFrame()
	v.banPage = v.tabs.TFrame()
	v.trustedPage = v.tabs.TFrame()
	v.terminalPage = v.tabs.TFrame()
	v.backTable = v.newTable("back", v.backPage, backColumns)
	v.attemptTable = v.newTable("attempt", v.attemptPage, attemptColumns)
	v.onlineTable = v.newTable("online", v.onlinePage, onlineColumns)
	v.banTable = v.newTable("ban", v.banPage, banColumns)
	v.trustedTable = v.newTable("trusted", v.trustedPage, trustedColumns)
	v.terminal = newTerminal(v)
	v.nameTabs()
	tk.Bind(v.tabs, "<<NotebookTabChanged>>", tk.Command(v.selected))
	tk.Bind(tk.App, "<F5>", tk.Command(v.refresh))

	v.selected()
	v.refresh()
	go v.keepFresh()
}

// game reports whether to show what only game servers have.
func (v *view) game() bool { return v.use == "" || v.use == config.UseGame }

func separator(toolbar *tk.FrameWidget) {
	tk.Pack(toolbar.Frame(tk.Width(2), tk.Relief("sunken"), tk.Borderwidth(1)), tk.Side("left"), tk.Fill("y"), tk.Padx(5), tk.Pady(6))
}

// nameTabs shows how many rows each tab has. Adding a tab again only
// changes its name.
func (v *view) nameTabs() {
	back := 0
	for _, a := range v.attempts {
		if a.Back != nil {
			back++
		}
	}
	for _, t := range []struct {
		page       *tk.TFrameWidget
		icon, text string
		rows       int
	}{
		{v.backPage, "back-16", "Came Back", back},
		{v.attemptPage, "door-16", "Tried to Get In", len(v.attempts)},
		{v.onlinePage, "online-16", "Online", len(v.players.Players)},
		{v.banPage, "ban-16", "Bans", len(v.bans)},
		{v.trustedPage, "trust-16", "Trusted", len(v.trusted)},
		{v.terminalPage, "term-16", "Terminal", 0},
	} {
		if t.page == v.onlinePage && !v.game() {
			continue
		}
		if t.rows > 0 {
			t.text += " (" + strconv.Itoa(t.rows) + ")"
		}
		v.tabs.Add(t.page.Window, tk.Txt(t.text), tk.Image(v.app.icons.get(t.icon)), tk.Compound("left"))
	}
}

func (v *view) menu() {
	menubar := tk.Menu()
	file := menubar.Menu(tk.Tearoff(false))
	file.AddCommand(tk.Lbl("Refresh"), tk.Accelerator("F5"), tk.Command(v.refresh))
	file.AddCommand(tk.Lbl("Settings..."), tk.Command(v.showSettings))
	file.AddCommand(tk.Lbl("Disconnect"), tk.Command(v.app.showStart))
	file.AddSeparator()
	file.AddCommand(tk.Lbl("Quit"), tk.ExitHandler())
	menubar.AddCascade(tk.Lbl("File"), tk.Mnu(file))
	user := menubar.Menu(tk.Tearoff(false))
	user.AddCommand(tk.Lbl("Ban..."), tk.Command(v.showBan))
	user.AddCommand(tk.Lbl("Unban"), tk.Command(v.doUnban))
	if v.game() {
		user.AddCommand(tk.Lbl("Kick..."), tk.Command(v.showKick))
		user.AddCommand(tk.Lbl("Cooldown..."), tk.Command(v.showCooldown))
	}
	user.AddCommand(tk.Lbl("Info"), tk.Command(v.showInfo))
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
	if v.credits != nil {
		v.toggleCredits()
	}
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

func (v *view) setStatus(text string) {
	if text != v.statusText {
		v.statusText = text
		v.status.Configure(tk.Txt(text))
	}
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
		players  wire.Players
	)
	v.background(func() (err error) {
		if attempts, err = v.c.Attempts(v.ctx, attemptLimit); err != nil {
			return err
		}
		if bans, err = v.c.Bans(v.ctx); err != nil {
			return err
		}
		if trusted, err = v.c.Trusted(v.ctx); err != nil {
			return err
		}
		players, err = v.c.Players(v.ctx)
		return err
	}, func(err error) {
		v.updating = false
		if err != nil {
			v.setStatus("Not updated: " + err.Error())
			return
		}
		if v.path == "" && v.use == "" && bans.Use != "" {
			if v.use = bans.Use; !v.game() {
				v.app.showView(v.c, "", v.use) // again, without what is only for games
				return
			}
		}
		v.show(attempts, bans, trusted, players)
	})
}

func (v *view) show(attempts []wire.Attempt, list wire.Bans, trusted []wire.Trusted, players wire.Players) {
	bans := list.Bans
	v.attempts, v.bans, v.trusted, v.players = attempts, bans, trusted, players
	rows, back := make([]row, 0, len(attempts)), []row{}
	for _, a := range attempts {
		id := strconv.FormatInt(a.ID, 10)
		rows = append(rows, row{id: id, cells: attemptRow(a), tag: a.Action, icon: v.app.icons.get(attemptIcon(a))})
		if a.Back != nil {
			back = append(back, row{id: id, cells: backRow(a), tag: a.Action, icon: v.app.icons.get("back-16")})
		}
	}
	v.attemptTable.fill(rows)
	v.backTable.fill(back)
	if !v.noted && len(back) == 0 { // nobody came back: start with the list that has something
		v.tabs.Select(v.attemptPage.Window)
	}
	v.noted = true
	rows = make([]row, 0, len(players.Players))
	for _, p := range players.Players {
		tag := ""
		if p.Kind != "" {
			tag = "vpn"
		}
		rows = append(rows, row{id: p.Ref, cells: onlineRow(p), tag: tag, icon: v.app.icons.get("online-16")})
	}
	v.onlineTable.fill(rows)
	rows = make([]row, 0, len(bans))
	for _, b := range bans {
		rows = append(rows, row{id: banID(b), cells: banRow(b), icon: v.app.icons.get("ban-16")})
	}
	v.banTable.fill(rows)
	rows = make([]row, 0, len(trusted))
	for _, t := range trusted {
		rows = append(rows, row{id: strconv.FormatInt(t.ID, 10), cells: trustedRow(t), icon: v.app.icons.get("trust-16")})
	}
	v.trustedTable.fill(rows)
	v.selected()
	v.nameTabs()
	status := statusText(list.Trial, v.path, v.c.Host())
	if time.Now().Before(v.messageUntil) {
		status = v.message
	}
	v.setStatus(status)
	if list.Firewall != nil {
		if v.firewall == nil {
			v.firewall = v.newCell("right", false)
		}
		v.firewall.Configure(tk.Txt(firewallText(*list.Firewall, list.Trial)))
	}
	if v.game() {
		v.server.Configure(tk.Txt(serverText(players)))
	}
	v.back.Configure(tk.Txt(strconv.Itoa(len(back)) + " came back"))
	v.active.Configure(tk.Txt(count(len(bans), "active ban")))
	v.updated.Configure(tk.Txt("Updated " + time.Now().Format("15:04:05")))
}

func attemptIcon(a wire.Attempt) string {
	if a.Action == "block" {
		return "ban-16"
	}
	return "door-16"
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
	hint := func(title, text string) details {
		return details{title: title, rows: []detail{{pieces: []piece{{text, "hint"}}}}}
	}
	d := hint("Nobody selected", "Select a user to see why Trapcat noticed them.")
	a, isAttempt := v.selectedAttempt()
	b, isBan := v.selectedBan()
	t, isTrusted := v.selectedTrusted()
	p, isOnline := v.selectedPlayer()
	switch {
	case isAttempt:
		d = attemptDetails(a)
	case isBan:
		d = banDetails(b)
	case isTrusted:
		d = trustedDetails(t)
	case isOnline:
		d = playerDetails(p)
	case v.on(v.terminalPage):
		d = hint("Terminal", "Type a command and press Enter, for example:\n\ntckick Tom spam\n\nThe same commands work in the game, with a slash:\n\n/tckick Tom spam")
		tk.Focus(v.terminal.input)
	case v.on(v.backPage):
		d = hint("Came Back", "Banned players who came back and were recognized for sure. Select one to see details.")
	case v.on(v.onlinePage) && !v.players.Connected:
		d = hint("No game server", "To see who is online, your game server needs the Trapcat script of Build 15 or newer, and Trapcat itself Build 16.")
	case v.on(v.onlinePage):
		d = hint("Online", "Who is on the server now. Select a player to kick or ban them.")
	case v.on(v.trustedPage):
		d = hint("Trusted", "Trusted users get in, unless they are banned themselves. Select one to see details.")
	case v.on(v.banPage):
		d = hint("Bans", "Select a ban to see its details.")
	}
	if text := d.String(); text != v.shown {
		v.shown = text
		showDetails(v.details, d)
	}
	v.unban.enable(isBan && !b.Server)
	if v.game() {
		v.kick.enable(isOnline)
		v.cooldown.enable(isOnline)
	}
	v.trust.enable(isAttempt)
	v.untrust.enable(isTrusted)
}

func enabled(on bool) string {
	if on {
		return "normal"
	}
	return "disabled"
}

// selectedIP returns the address in the selected row, or "".
func (v *view) selectedIP() string {
	if a, ok := v.selectedAttempt(); ok {
		return a.IP
	} else if b, ok := v.selectedBan(); ok {
		return b.IP
	} else if t, ok := v.selectedTrusted(); ok {
		return strings.TrimSuffix(t.IP, "/64")
	} else if p, ok := v.selectedPlayer(); ok {
		return p.IP
	}
	return ""
}

func (v *view) copyIP() {
	if ip := v.selectedIP(); ip != "" {
		tk.ClipboardClear()
		tk.ClipboardAppend(ip)
	}
}

// showBan bans the selected user, or asks for an IP if none is selected.
func (v *view) showBan() {
	if p, ok := v.selectedPlayer(); ok {
		v.showBanPlayer(p)
		return
	}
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
			v.askTrust(a, attemptDetails(a).String())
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
	tree    *tk.TTreeviewWidget
	columns []column
	rows    []row
}

type row struct {
	id    string
	cells []string
	tag   string // the ones in newTable have their own color
	icon  *tk.Img
}

func (v *view) newTable(name string, parent *tk.TFrameWidget, columns []column) *table {
	ids := make([]string, len(columns))
	for i := range columns {
		ids[i] = strconv.Itoa(i)
	}
	bar := parent.TScrollbar()
	tk.Pack(bar, tk.Side("right"), tk.Fill("y"))
	t := &table{columns: columns, tree: parent.TTreeview(tk.Columns(ids), tk.Show("tree headings"), tk.Selectmode("browse"),
		tk.Yscrollcommand(func(e *tk.Event) { e.ScrollSet(bar) }))}
	tk.Pack(t.tree, tk.Fill("both"), tk.Expand(true))
	bar.Configure(tk.Command(func(e *tk.Event) { e.Yview(t.tree) }))
	t.tree.Column("#0", tk.Width(40), tk.Stretch(false)) // the icon
	for i, c := range columns {
		t.tree.Column(i, tk.Anchor("w"))
		t.tree.Heading(i, tk.Txt(c.title), tk.Anchor("w"))
	}
	t.setWidths(v.app.kept.fit(name, t.standard()))
	t.tree.TagConfigure("block", tk.Foreground("#b00000"), tk.Background("#fdeaea"))
	t.tree.TagConfigure("trial", tk.Foreground("#805000"), tk.Background("#fff5df"))
	t.tree.TagConfigure("flag", tk.Foreground("#805000"), tk.Background("#fff5df"))
	t.tree.TagConfigure("vpn", tk.Foreground("#4a25b0"), tk.Background("#f0ebff"))
	tk.Bind(t.tree, "<<TreeviewSelect>>", tk.Command(v.selected))
	v.bindMouse(name, t)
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
		t.tree.Insert("", "end", tk.Id(r.id), tk.Values(r.cells), tk.Tags(r.tag), tk.Image(r.icon))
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
