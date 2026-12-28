package main

import (
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/trapcat-net/trapcat/internal/config"
	"github.com/trapcat-net/trapcat/internal/setup"
)

// defaultDecoyPort is used for a server, where the decoy port is all there is.
const defaultDecoyPort = 2222

// cmdSetup writes a config for what trapcat is used for, or changes that in
// a config that exists.
func cmdSetup(e env, args []string) error {
	fs, path := flags(e, "setup")
	var o setup.Options
	fs.StringVar(&o.Use, "use", "", "what you protect: game, app (website or app with accounts) or server")
	fs.IntVar(&o.Port, "port", 0, "its port (default 40000 for game, 443 for app, 22 for server)")
	fs.StringVar(&o.Protocol, "protocol", "", "tcp or udp (default udp for game, otherwise tcp)")
	fs.IntVar(&o.DecoyPort, "decoy-port", -1, "record who connects to this unused port; 0 is off (default 2222 for server, otherwise off)")
	noLists := fs.Bool("no-lists", false, "do not check VPN, datacenter and Tor lists")
	fs.BoolVar(&o.Trial, "trial", false, "only report whom trapcat would block")
	fs.StringVar(&o.DataDir, "data", config.DataDir, "folder for the database and the lists")
	fs.Usage = usageOf(e, fs, "Usage: trapcat setup --use game|app|server [--port PORT] [--config FILE]",
		"Writes a config file. If there is one already, only what it is used for changes.")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) > 0 || o.Use == "" {
		fs.Usage()
		return errUsage
	}
	o.Lists = !*noLists
	if o.DecoyPort < 0 {
		o.DecoyPort = 0
		if o.Use == config.UseServer {
			o.DecoyPort = defaultDecoyPort
		}
	}

	err = setup.Create(*path, o)
	if errors.Is(err, os.ErrExist) {
		if err := setup.SetUse(*path, o.Use); err != nil {
			return err
		}
		fmt.Fprintf(e.stdout, "%s is now used for: %s. Your other settings in it were kept.\n", *path, o.Use)
		fs.Visit(func(f *flag.Flag) {
			if f.Name != "use" && f.Name != "config" {
				fmt.Fprintf(e.stdout, "--%s had no effect: change it in the file.\n", f.Name)
			}
		})
		return nil
	}
	if err != nil {
		return err
	}
	fmt.Fprintln(e.stdout, "written:", *path, "(it holds the API token, so do not share it)")
	switch o.Use {
	case config.UseGame:
		fmt.Fprintln(e.stdout, "Next, for a game server scripted in Pawn: trapcat install-script DIR")
	case config.UseApp:
		fmt.Fprintln(e.stdout, "Next, let your website or app ask Trapcat about each user: docs/api.md")
	case config.UseServer:
		fmt.Fprintln(e.stdout, "Trapcat records who scans the decoy port. It does not block anybody on its own yet.")
	}
	return nil
}
