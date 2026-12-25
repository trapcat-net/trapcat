package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"text/tabwriter"
	"time"

	"github.com/trapcat-net/trapcat/internal/iplist"
	"github.com/trapcat-net/trapcat/internal/version"
)

// httpClient is the client used to download lists; tests replace it.
var httpClient = func() *http.Client { return &http.Client{Timeout: 2 * time.Minute} }

func cmdLists(ctx context.Context, e env, args []string) error {
	if len(args) > 0 && args[0] == "update" {
		return cmdListsUpdate(ctx, e, args[1:])
	}
	return cmdListsStatus(e, args)
}

func listsUsage(e env, fsUsage func()) func() {
	return func() {
		fmt.Fprintln(e.stderr, "Usage: trapcat lists [--config FILE]          show the IP lists")
		fmt.Fprintln(e.stderr, "       trapcat lists update [--config FILE]   download the latest lists")
		fsUsage()
	}
}

func cmdListsStatus(e env, args []string) error {
	fs, path := flags(e, "lists")
	fs.Usage = listsUsage(e, fs.PrintDefaults)
	cfg, _, err := loadConfig(fs, path, args, 0)
	if err != nil {
		return err
	}
	d := cfg.Detection
	if !d.VPNCheck {
		fmt.Fprintln(e.stdout, "detection.vpn_check is off: IP lists are not used")
		return nil
	}
	if len(d.Lists) == 0 {
		fmt.Fprintln(e.stdout, "no IP lists configured")
		return nil
	}

	w := tabwriter.NewWriter(e.stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "LIST\tWEIGHT\tRANGES\tUPDATED")
	missing := 0
	for _, l := range d.Lists {
		info, err := os.Stat(l.Path(d.ListsDir))
		if errors.Is(err, os.ErrNotExist) {
			missing++
			fmt.Fprintf(w, "%s\t%+d\t-\tnot downloaded\n", l.Name, l.Weight)
			continue
		}
		if err != nil {
			return err
		}
		_, st, err := iplist.LoadFile(l.Path(d.ListsDir))
		if err != nil {
			return err
		}
		fmt.Fprintf(w, "%s\t%+d\t%d\t%s\n", l.Name, l.Weight, st.Ranges, info.ModTime().UTC().Format("2006-01-02 15:04 UTC"))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	if missing > 0 {
		fmt.Fprintln(e.stdout, "\nRun `trapcat lists update` to download missing lists.")
	}
	return nil
}

func cmdListsUpdate(ctx context.Context, e env, args []string) error {
	fs, path := flags(e, "lists update")
	fs.Usage = listsUsage(e, fs.PrintDefaults)
	cfg, _, err := loadConfig(fs, path, args, 0)
	if err != nil {
		return err
	}
	d := cfg.Detection
	if !d.VPNCheck || len(d.Lists) == 0 {
		fmt.Fprintln(e.stdout, "no IP lists to update (detection.vpn_check is off or no lists are configured)")
		return nil
	}

	client := httpClient()
	ua := "trapcat/build-" + version.Build
	failed := 0
	for _, l := range d.Lists {
		st, err := iplist.Fetch(ctx, client, ua, l.URLs, l.Path(d.ListsDir))
		if err != nil {
			failed++
			fmt.Fprintf(e.stderr, "%s: %v\n", l.Name, err)
			continue
		}
		fmt.Fprintf(e.stdout, "%s: %d ranges\n", l.Name, st.Ranges)
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d lists could not be updated; the previous versions are kept", failed, len(d.Lists))
	}
	fmt.Fprintln(e.stdout, "A running trapcat picks up the new lists within a minute.")
	return nil
}
