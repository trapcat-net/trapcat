package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/trapcat-net/trapcat/plugins/lua"
	"github.com/trapcat-net/trapcat/plugins/pawn"
)

func exists(path string) bool {
	_, err := os.Stat(path) //nolint:gosec // G703: the admin names the folder
	return err == nil
}

// cmdInstallScript copies the ready-made script into a game server's folder.
// It does not touch the server's own files.
func cmdInstallScript(e env, args []string) error {
	fs, path := flags(e, "install-script")
	service := fs.String("service", "", "service name from the config (default: the first one)")
	fs.Usage = usageOf(e, fs, "Usage: trapcat install-script [--service NAME] [--config FILE] DIR",
		"DIR is the folder of a game server scripted in Pawn or Lua, on this computer.",
		"For Lua it is the one with the folder resources in it.")
	cfg, pos, err := loadConfig(fs, path, args, 1)
	if err != nil {
		return err
	}
	if !cfg.API.Enabled() {
		return errors.New("the API is off, so the script could not reach Trapcat; set api.listen and api.token in the config first")
	}
	addr, err := cfg.API.LocalAddr()
	if err != nil {
		return err
	}
	svc, err := findService(cfg, *service)
	if err != nil {
		return err
	}

	dir := pos[0]
	if exists(filepath.Join(dir, "resources")) {
		return installLua(e, dir, addr, cfg.API.Token, svc.Name)
	}
	scripts, settings := filepath.Join(dir, "filterscripts"), filepath.Join(dir, "scriptfiles")
	if !exists(scripts) && !exists(settings) {
		return fmt.Errorf("%s is not the folder of a game server scripted in Pawn or Lua: it has no filterscripts and no resources folder", dir)
	}
	for _, d := range []string{scripts, settings} {
		if err := os.MkdirAll(d, 0o755); err != nil { //nolint:gosec // G301: the game server's user must be able to read it
			return err
		}
	}
	script := filepath.Join(scripts, "trapcat.amx")
	if err := os.WriteFile(script, pawn.Script, 0o644); err != nil { //nolint:gosec // G306: a public file that the game server reads
		return err
	}
	fmt.Fprintln(e.stdout, "written:", script)

	ini := filepath.Join(settings, "trapcat.ini")
	text := fmt.Sprintf("address = %s\ntoken = %s\nservice = %s\n", addr, cfg.API.Token, svc.Name)
	switch err := writeNew(ini, text); {
	case errors.Is(err, os.ErrExist):
		fmt.Fprintln(e.stdout, "kept:   ", ini, "(delete it first if the address or token changed)")
	case err != nil:
		return err
	default:
		fmt.Fprintln(e.stdout, "written:", ini, "(it holds the token, so do not share it)")
		if runtime.GOOS != "windows" {
			fmt.Fprintln(e.stdout, "If the game server runs as another user, let it read that file: chown USER", ini)
		}
	}

	fmt.Fprintln(e.stdout, "\nNow turn the script on and restart the game server:")
	old, modern := exists(filepath.Join(dir, "server.cfg")), exists(filepath.Join(dir, "config.json"))
	if old || !modern {
		fmt.Fprintln(e.stdout, "  in server.cfg, add trapcat to the line that starts with filterscripts:")
		fmt.Fprintln(e.stdout, "    filterscripts trapcat")
	}
	if modern || !old {
		fmt.Fprintln(e.stdout, "  in config.json, add this to side_scripts:")
		fmt.Fprintln(e.stdout, `    "filterscripts/trapcat"`)
	}
	return nil
}

// installLua copies the script for game servers scripted in Lua.
func installLua(e env, dir, addr, token, service string) error {
	for _, v := range []string{token, service} {
		if strings.ContainsAny(v, "\"\r\n") {
			return errors.New("the token and the service name must not have quotation marks in them for this script")
		}
	}
	to := filepath.Join(dir, "resources", "trapcat")
	if err := os.MkdirAll(to, 0o755); err != nil { //nolint:gosec // G301: the game server's user must be able to read it
		return err
	}
	for name, data := range map[string][]byte{"fxmanifest.lua": lua.Manifest, "server.lua": lua.Script} {
		if err := os.WriteFile(filepath.Join(to, name), data, 0o644); err != nil { //nolint:gosec // G306: a public file that the game server reads
			return err
		}
	}
	fmt.Fprintln(e.stdout, "written:", to)

	cfg := filepath.Join(dir, "trapcat.cfg")
	text := fmt.Sprintf(`# The settings of the Trapcat script. The token is a secret, so do not share this file.
set trapcat_address "%s"
set trapcat_token "%s"
set trapcat_service "%s"
ensure trapcat
`, addr, token, service)
	switch err := writeNew(cfg, text); {
	case errors.Is(err, os.ErrExist):
		fmt.Fprintln(e.stdout, "kept:   ", cfg, "(delete it first if the address or token changed)")
	case err != nil:
		return err
	default:
		fmt.Fprintln(e.stdout, "written:", cfg, "(it holds the token, so do not share it)")
		if runtime.GOOS != "windows" {
			fmt.Fprintln(e.stdout, "If the game server runs as another user, let it read that file: chown USER", cfg)
		}
	}
	fmt.Fprintln(e.stdout, "\nNow add this line to server.cfg and restart the game server:")
	fmt.Fprintln(e.stdout, "    exec trapcat.cfg")
	return nil
}

// writeNew writes a file that only this user can read, unless it exists.
func writeNew(path, text string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // G304: the admin names the folder
	if err != nil {
		return err
	}
	_, err = f.WriteString(text)
	return errors.Join(err, f.Close())
}
