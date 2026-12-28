package main

import (
	"slices"

	tk "modernc.org/tk9.0"

	"github.com/trapcat-net/trapcat/internal/config"
	"github.com/trapcat-net/trapcat/internal/setup"
)

// What Trapcat can be used for, in the same order.
var (
	uses     = []string{config.UseGame, config.UseApp, config.UseServer}
	useNames = []string{"Game server", "Website or app with accounts", "Cloud server (IPs only)"}
)

// showSettings lets the admin choose what Trapcat is used for. Only a config
// file on this computer can be changed.
func (v *view) showSettings() {
	if v.path == "" {
		tk.MessageBox(tk.Title("Settings"), tk.Msg("This Trapcat runs on another server."),
			tk.Detail("Change its settings there, for example:\n\ntrapcat setup --use app"))
		return
	}
	d := newDialog("Settings")
	use := d.choice("Trapcat protects a:", useNames)
	use.Configure(tk.Textvariable(useNames[max(0, slices.Index(uses, v.use))]), tk.Width(32))
	d.note("Online, Kick and Cooldown are only for game servers. Who is flagged or blocked does not change.")
	d.note("All other settings are in\n" + v.path)
	d.buttons("Save", func() error {
		picked := uses[max(0, slices.Index(useNames, use.Textvariable()))]
		if err := setup.SetUse(v.path, picked); err != nil {
			return err
		}
		d.close()
		v.app.showView(v.c, v.path, picked)
		return nil
	})
}
