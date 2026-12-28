package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"text/tabwriter"
	"time"

	"github.com/trapcat-net/trapcat/internal/config"
	"github.com/trapcat-net/trapcat/internal/iplist"
	"github.com/trapcat-net/trapcat/internal/version"
)

// httpClient is the client used to download lists; tests replace it.
var httpClient = func() *http.Client { return &http.Client{Timeout: 2 * time.Minute} }

// listRetries are the waits before a failed download is tried again. A source
// may refuse for a moment, and the next update is a day away.
var listRetries = []time.Duration{5 * time.Second, 30 * time.Second}

// fetchList downloads a list, if needed more than once.
func fetchList(ctx context.Context, l listFile, client *http.Client, ua string) (iplist.Stats, error) {
	st, err := l.fetch(ctx, client, ua)
	for _, wait := range listRetries {
		if err == nil {
			break
		}
		select {
		case <-ctx.Done():
			return st, ctx.Err()
		case <-time.After(wait):
		}
		st, err = l.fetch(ctx, client, ua)
	}
	return st, err
}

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
	files := listFiles(cfg)
	if !cfg.Detection.VPNCheck {
		fmt.Fprintln(e.stdout, "detection.vpn_check is off: VPN, datacenter and Tor lists are not used")
	}
	if len(files) == 0 {
		fmt.Fprintln(e.stdout, "no lists are used")
		return nil
	}

	w := tabwriter.NewWriter(e.stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "LIST\tWEIGHT\tRANGES\tUPDATED")
	missing := 0
	for _, l := range files {
		info, err := os.Stat(l.path)
		if errors.Is(err, os.ErrNotExist) {
			missing++
			fmt.Fprintf(w, "%s\t%s\t-\tnot downloaded\n", l.name, l.weight)
			continue
		}
		if err != nil {
			return err
		}
		st, err := l.load()
		if err != nil {
			return err
		}
		fmt.Fprintf(w, "%s\t%s\t%d\t%s\n", l.name, l.weight, st.Ranges, info.ModTime().UTC().Format("2006-01-02 15:04 UTC"))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	if missing > 0 {
		fmt.Fprintln(e.stdout, "\nRun `trapcat lists update` to download missing lists.")
	}
	return nil
}

// listFile is one downloadable file that the config uses.
type listFile struct {
	name, weight, path string
	load               func() (iplist.Stats, error)
	fetch              func(ctx context.Context, client *http.Client, userAgent string) (iplist.Stats, error)
}

func listFiles(cfg config.Config) []listFile {
	var out []listFile
	d := cfg.Detection
	if d.VPNCheck {
		for _, l := range d.Lists {
			path := l.Path(d.ListsDir)
			out = append(out, listFile{
				name: l.Name, weight: fmt.Sprintf("%+d", l.Weight), path: path,
				load: func() (iplist.Stats, error) {
					_, st, err := iplist.LoadFile(path)
					return st, err
				},
				fetch: func(ctx context.Context, client *http.Client, userAgent string) (iplist.Stats, error) {
					return iplist.Fetch(ctx, client, userAgent, l.URLs, path)
				},
			})
		}
	}
	if cfg.UseProviders() {
		path := d.ProvidersPath()
		out = append(out, listFile{
			name: "providers", weight: "-", path: path,
			load: func() (iplist.Stats, error) {
				_, st, err := iplist.LoadProviders(path)
				return st, err
			},
			fetch: func(ctx context.Context, client *http.Client, userAgent string) (iplist.Stats, error) {
				return iplist.FetchProviders(ctx, client, userAgent, d.ProvidersURL, path)
			},
		})
	}
	return out
}

func cmdListsUpdate(ctx context.Context, e env, args []string) error {
	fs, path := flags(e, "lists update")
	fs.Usage = listsUsage(e, fs.PrintDefaults)
	cfg, _, err := loadConfig(fs, path, args, 0)
	if err != nil {
		return err
	}
	files := listFiles(cfg)
	if len(files) == 0 {
		fmt.Fprintln(e.stdout, "no lists to update: the config does not use any")
		return nil
	}

	client := httpClient()
	ua := "trapcat/build-" + version.Build
	failed := 0
	for _, l := range files {
		st, err := fetchList(ctx, l, client, ua)
		if err != nil {
			failed++
			fmt.Fprintf(e.stderr, "%s: %v\n", l.name, err)
			continue
		}
		fmt.Fprintf(e.stdout, "%s: %d ranges\n", l.name, st.Ranges)
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d lists could not be updated; the previous versions are kept", failed, len(files))
	}
	fmt.Fprintln(e.stdout, "A running trapcat picks up the new lists within a minute.")
	return nil
}
