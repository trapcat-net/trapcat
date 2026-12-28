package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/trapcat-net/trapcat/internal/client"
)

// cmdConsole sends a command such as "tcban Tom cheating" to the running
// agent, because only that one knows who is on the server.
func cmdConsole(ctx context.Context, e env, args []string) error {
	fs, path := flags(e, args[0])
	fs.Usage = usageOf(e, fs, "Usage: trapcat "+args[0]+" [--config FILE] ...", "See trapcat tchelp. The agent must be running.")
	words, err := parse(fs, args[1:])
	if err != nil {
		return err
	}
	cfg, _, err := loadConfig(fs, path, nil, 0)
	if err != nil {
		return err
	}
	if !cfg.API.Enabled() {
		return errors.New("the API is off; set api.listen and api.token in the config and restart trapcat")
	}
	addr, err := cfg.API.LocalAddr()
	if err != nil {
		return err
	}
	c, err := client.New(addr, cfg.API.Token)
	if err != nil {
		return err
	}
	line := args[0]
	for i, w := range words {
		if i == 0 && strings.Contains(w, " ") {
			w = `"` + w + `"` // a name with spaces
		}
		line += " " + w
	}
	res, err := c.Command(ctx, line)
	if err != nil {
		return err
	}
	if !res.OK {
		return errors.New(res.Text)
	}
	for l := range strings.Lines(res.Text) {
		fmt.Fprintln(e.stdout, safe(strings.TrimRight(l, "\n")))
	}
	return nil
}
