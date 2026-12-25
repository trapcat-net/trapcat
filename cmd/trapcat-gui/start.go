package main

import (
	"errors"
	"fmt"
	"net/netip"
	"os"

	tk "modernc.org/tk9.0"

	"github.com/trapcat-net/trapcat/internal/client"
	"github.com/trapcat-net/trapcat/internal/config"
)

// showStart shows the first screen: the logo and what to connect to.
func (a *app) showStart() {
	p := a.newPage("Trapcat")
	tk.WmMinSize(tk.App, 1, 1)
	tk.WmGeometry(tk.App, "480x240")
	tk.App.SetResizable(false, false)

	menubar := tk.Menu()
	file := menubar.Menu(tk.Tearoff(false))
	file.AddCommand(tk.Lbl("Open Trapcat on This Computer"), tk.Command(a.openLocal))
	file.AddCommand(tk.Lbl("Connect to Another Server..."), tk.Command(a.showConnect))
	file.AddSeparator()
	file.AddCommand(tk.Lbl("Quit"), tk.ExitHandler())
	menubar.AddCascade(tk.Lbl("File"), tk.Mnu(file))
	a.addHelp(menubar)
	tk.App.Configure(tk.Mnu(menubar))

	picture := p.TLabel(tk.Image(a.logo), tk.Relief("sunken"))
	tk.Pack(picture, tk.Side("left"), tk.Padx(12), tk.Pady(12), tk.Anchor("n"))

	right := p.TFrame()
	tk.Pack(right, tk.Side("left"), tk.Fill("both"), tk.Expand(true), tk.Padx(8), tk.Pady(12))
	link(right, "Open Trapcat on This Computer", a.openLocal)
	link(right, "Connect to Another Server", a.showConnect)
	tk.Pack(right.TButton(tk.Txt("Quit"), tk.ExitHandler()), tk.Side("bottom"), tk.Anchor("e"))
}

func (a *app) addHelp(menubar *tk.MenuWidget) {
	help := menubar.Menu(tk.Tearoff(false))
	help.AddCommand(tk.Lbl("About Trapcat"), tk.Command(a.about))
	menubar.AddCascade(tk.Lbl("Help"), tk.Mnu(help))
}

// link adds a blue underlined label that works like a button.
func link(parent *tk.TFrameWidget, text string, do func()) {
	l := parent.Label(tk.Txt(text), tk.Foreground("#0000ee"), tk.Cursor("hand2"), tk.Takefocus(true),
		tk.Font(fontFamily(), 10, "underline"))
	tk.Pack(l, tk.Anchor("w"), tk.Pady(3))
	for _, ev := range []string{"<Button-1>", "<Return>", "<space>"} {
		tk.Bind(l, ev, tk.Command(do))
	}
}

// openLocal connects with the config file of this computer, or asks for
// the file if it is not in the usual place.
func (a *app) openLocal() {
	path := config.DefaultPath
	if _, err := os.Stat(path); err != nil {
		picked := tk.GetOpenFile(tk.Title("Open the Trapcat config file"),
			tk.Filetypes([]tk.FileType{
				{TypeName: "Trapcat config", Extensions: []string{".yaml", ".yml"}},
				{TypeName: "All files", Extensions: []string{"*"}},
			}))
		if len(picked) == 0 || picked[0] == "" {
			return
		}
		path = picked[0]
	}
	a.openConfig(path)
}

func (a *app) openConfig(path string) {
	c, err := clientFromConfig(path)
	if err != nil {
		showError("Cannot connect with this config file.", err)
		return
	}
	a.connect(c)
}

func clientFromConfig(path string) (*client.Client, error) {
	cfg, err := config.Load(path)
	if err != nil {
		return nil, err
	}
	if !cfg.API.Enabled() {
		return nil, errors.New("the API is turned off. Set api.listen and api.token in the config and restart trapcat")
	}
	addr, err := netip.ParseAddrPort(cfg.API.Listen)
	if err != nil {
		return nil, err
	}
	// 0.0.0.0 means every address of this computer; use the local one.
	if addr.Addr().IsUnspecified() {
		local := netip.AddrFrom4([4]byte{127, 0, 0, 1})
		if addr.Addr().Is6() {
			local = netip.IPv6Loopback()
		}
		addr = netip.AddrPortFrom(local, addr.Port())
	}
	return client.New(addr.String(), cfg.API.Token)
}

// showConnect asks for the address and token of another server.
func (a *app) showConnect() {
	d := newDialog("Connect to Another Server")
	addr := d.entry("Address:", "127.0.0.1:8787", "")
	token := d.entry("Token:", "", "•")
	d.note("The token is api.token in the server's config. It is not saved here.")
	d.buttons("Connect", func() error {
		c, err := client.New(addr.Textvariable(), token.Textvariable())
		if err != nil {
			return err
		}
		d.close()
		a.connect(c)
		return nil
	})
}

// dialog is a small window with labeled fields and two buttons.
type dialog struct {
	top  *tk.ToplevelWidget
	body *tk.TFrameWidget
	row  int
	ok   func()
}

func newDialog(title string) *dialog {
	d := &dialog{top: tk.App.Toplevel()}
	d.top.WmTitle(title)
	d.top.SetResizable(false, false)
	tk.WmTransient(d.top, tk.App)
	d.body = d.top.TFrame(tk.Padding("12 12 12 12"))
	tk.Pack(d.body, tk.Fill("both"), tk.Expand(true))
	tk.Bind(d.top, "<Escape>", tk.Command(d.close))
	tk.Bind(d.top, "<Return>", tk.Command(func() { d.ok() }))
	return d
}

func (d *dialog) close() { tk.Destroy(d.top) }

func (d *dialog) label(text string) {
	tk.Grid(d.body.TLabel(tk.Txt(text)), tk.Row(d.row), tk.Column(0), tk.Sticky("w"), tk.Pady(3), tk.Padx(4))
}

func (d *dialog) entry(label, value, hide string) *tk.TEntryWidget {
	d.label(label)
	opts := []tk.Opt{tk.Textvariable(value), tk.Width(40)}
	if hide != "" {
		opts = append(opts, tk.Show(hide))
	}
	e := d.body.TEntry(opts...)
	tk.Grid(e, tk.Row(d.row), tk.Column(1), tk.Sticky("we"), tk.Pady(3))
	if d.row == 0 {
		tk.Focus(e)
	}
	d.row++
	return e
}

func (d *dialog) choice(label string, values []string) *tk.TComboboxWidget {
	d.label(label)
	c := d.body.TCombobox(tk.Values(values), tk.Textvariable(values[0]), tk.State("readonly"))
	tk.Grid(c, tk.Row(d.row), tk.Column(1), tk.Sticky("w"), tk.Pady(3))
	d.row++
	return c
}

func (d *dialog) note(text string) {
	tk.Grid(d.body.TLabel(tk.Txt(text), tk.Wraplength(340)), tk.Row(d.row), tk.Column(0), tk.Columnspan(2), tk.Sticky("w"), tk.Pady(6), tk.Padx(4))
	d.row++
}

// buttons adds Cancel and a button that runs do. An error from do is
// shown and leaves the dialog open.
func (d *dialog) buttons(ok string, do func() error) {
	d.ok = func() {
		if err := do(); err != nil {
			showError(fmt.Sprintf("%s failed.", ok), err)
		}
	}
	row := d.body.TFrame()
	tk.Grid(row, tk.Row(d.row), tk.Column(0), tk.Columnspan(2), tk.Sticky("e"), tk.Pady(6))
	tk.Pack(row.TButton(tk.Txt(ok), tk.Command(func() { d.ok() })), tk.Side("left"), tk.Padx(6))
	tk.Pack(row.TButton(tk.Txt("Cancel"), tk.Command(d.close)), tk.Side("left"))
	d.top.Center()
	tk.GrabSet(d.top)
}
