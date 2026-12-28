package main

import (
	"runtime"
	"slices"

	tk "modernc.org/tk9.0"
)

// bindMouse opens a menu on a right click, and keeps the widths of the
// columns when the admin drags them.
func (v *view) bindMouse(name string, t *table) {
	before := []int{}
	tk.Bind(t.tree, "<ButtonPress-1>", tk.Command(func() { before = t.widths() }))
	tk.Bind(t.tree, "<ButtonRelease-1>", tk.Command(func() {
		// Making the window larger also changes widths, but only a drag counts.
		if now := t.widths(); len(before) > 0 && !slices.Equal(before, now) {
			v.app.kept[name] = now
			v.app.kept.save(v.app.path)
		}
		before = nil
	}))
	button := "<Button-3>"
	if runtime.GOOS == "darwin" {
		button = "<Button-2>"
	}
	var menu *tk.MenuWidget
	tk.Bind(t.tree, button, tk.Command(func(e *tk.Event) {
		if menu != nil {
			tk.Destroy(menu)
		}
		if menu = v.menuAt(name, t, e.X, e.Y); menu != nil {
			tk.Popup(menu.Window, e.XRoot, e.YRoot, nil)
		}
	}))
}

// menuAt returns the menu for a right click, or nil if there is nothing to
// do. A click on a row selects it first, so that the menu, the details and
// the buttons are all about the same user.
func (v *view) menuAt(name string, t *table, x, y int) *tk.MenuWidget {
	if region := t.tree.IdentifyRegion(x, y); region == "heading" || region == "separator" {
		m := v.app.page.Menu(tk.Tearoff(false))
		m.AddCommand(tk.Lbl("Reset Columns"), tk.Command(func() { v.resetColumns(name, t) }))
		return m
	}
	id := t.tree.IdentifyItem(x, y)
	if id == "" {
		return nil
	}
	t.tree.Selection("set", id)
	v.selected()
	m := v.app.page.Menu(tk.Tearoff(false))
	for _, i := range v.rowMenu() {
		if i.do == nil {
			m.AddSeparator()
			continue
		}
		m.AddCommand(tk.Lbl(i.text), tk.Command(i.do))
	}
	return m
}

func (v *view) resetColumns(name string, t *table) {
	delete(v.app.kept, name)
	v.app.kept.save(v.app.path)
	t.setWidths(t.standard())
}

// menuItem is a line of a menu. Without do it is a separator.
type menuItem struct {
	text string
	do   func()
}

// rowMenu is what an admin can do with the selected row.
func (v *view) rowMenu() []menuItem {
	items := []menuItem{{"Info", v.showInfo}}
	add := func(text string, do func()) { items = append(items, menuItem{text, do}) }
	if _, ok := v.selectedAttempt(); ok {
		add("Ban...", v.showBan)
		add("Trust...", v.showTrust)
	} else if b, ok := v.selectedBan(); ok {
		if !b.Server { // others are lifted on the server
			add("Unban", v.doUnban)
		}
	} else if _, ok := v.selectedPlayer(); ok {
		add("Kick...", v.showKick)
		add("Cooldown...", v.showCooldown)
		add("Ban...", v.showBan)
	} else if _, ok := v.selectedTrusted(); ok {
		add("Untrust", v.doUntrust)
	}
	if v.selectedIP() != "" {
		add("", nil)
		add("Copy IP Address", v.copyIP)
	}
	return items
}
