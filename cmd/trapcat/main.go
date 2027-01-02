// Command trapcat is the Trapcat agent: it protects your services from
// banned users who come back with a new IP or VPN.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/trapcat-net/trapcat/internal/agent"
	"github.com/trapcat-net/trapcat/internal/config"
	"github.com/trapcat-net/trapcat/internal/version"
)

var usage = `Trapcat: stops banned users from coming back.

Usage:
  trapcat setup --use game|app|server    write a first config for what you protect, or change
                                         what an existing one is used for
  trapcat run          [--config FILE]   start the agent
  trapcat service install|stop|remove    on Windows: run the agent in the background
  trapcat firewall     [--config FILE]   block banned IPs on the whole computer
  trapcat firewall --show                list what the firewall blocks, and until when
  trapcat check-config [--config FILE]   validate a config file and exit
  trapcat back                           list banned players who came back
  trapcat ban IP [--name NAME] [--client-id ID] [--reason TEXT] [--by ADMIN] [--for DURATION]
                                         ban a user (forever unless --for)
  trapcat unban IP                       lift a ban
  trapcat bans                           list active bans
  trapcat backup FILE                    copy the bans and all other data to a new file
  trapcat appeal CODE                    show why the user with this appeal code was blocked
  trapcat trust CODE [--note TEXT]       let this user in from now on
  trapcat trust --client-id ID [--name NAME] [--note TEXT]
                                         the same for a user who was not blocked
  trapcat trusted                        list trusted users
  trapcat untrust ID                     stop trusting a user
  trapcat explain IP [--service NAME] [--name NAME] [--client-id ID]
                                         show the score and reasons for a user
  trapcat server-bans                    test reading the bans of your game server
  trapcat install-script DIR             put the ready-made script into a game server's folder
  trapcat tchelp                         list the commands for players on the server, such as
                                         tcban, tckick and tcinfo; the agent must be running
  trapcat lists                          show the VPN, datacenter and Tor lists
  trapcat lists update                   download the latest lists
  trapcat watch        [--config FILE]   alert on Discord when the agent stops answering
  trapcat version                        print the version

Default config: ` + config.DefaultPath + "\n"

// The logs of trapcat as a Windows service.
const (
	agentLog    = "trapcat.log"
	firewallLog = "firewall.log"
)

// errUsage means the command line was wrong; the usage has been printed.
var errUsage = errors.New("usage error")

// env is what every command gets: where to write, and a logger.
type env struct {
	stdout, stderr io.Writer
	log            *slog.Logger
}

func main() {
	os.Exit(cli(context.Background(), os.Args[1:], os.Stdout, os.Stderr))
}

// cli runs one trapcat command and returns the process exit code:
// 0 on success, 1 on failure, 2 on a usage error.
func cli(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	e := env{stdout: stdout, stderr: stderr, log: slog.New(slog.NewTextHandler(stderr, nil))}

	var err error
	switch args[0] {
	case "version", "--version", "-v":
		fmt.Fprintln(stdout, version.String())
	case "check-config":
		err = cmdCheckConfig(e, args[1:])
	case "setup":
		err = cmdSetup(e, args[1:])
	case "service":
		err = cmdService(e, args[1:])
	case "run":
		err = cmdRun(ctx, e, args[1:])
	case "firewall":
		err = cmdFirewall(ctx, e, args[1:])
	case "back":
		err = cmdBack(ctx, e, args[1:])
	case "server-bans":
		err = cmdServerBans(ctx, e, args[1:])
	case "install-script":
		err = cmdInstallScript(e, args[1:])
	case "ban":
		err = cmdBan(ctx, e, args[1:])
	case "unban":
		err = cmdUnban(ctx, e, args[1:])
	case "bans":
		err = cmdBans(ctx, e, args[1:])
	case "backup":
		err = cmdBackup(ctx, e, args[1:])
	case "appeal":
		err = cmdAppeal(ctx, e, args[1:])
	case "trust":
		err = cmdTrust(ctx, e, args[1:])
	case "trusted":
		err = cmdTrusted(ctx, e, args[1:])
	case "untrust":
		err = cmdUntrust(ctx, e, args[1:])
	case "explain":
		err = cmdExplain(ctx, e, args[1:])
	case "lists":
		err = cmdLists(ctx, e, args[1:])
	case "watch":
		err = cmdWatch(ctx, e, args[1:])
	case "help", "--help", "-h":
		fmt.Fprint(stdout, usage)
	default:
		if strings.HasPrefix(args[0], "tc") || strings.HasPrefix(args[0], "/tc") {
			err = cmdConsole(ctx, e, args)
			break
		}
		fmt.Fprintf(stderr, "unknown command %q\n\n%s", args[0], usage)
		return 2
	}

	switch {
	case err == nil, errors.Is(err, flag.ErrHelp):
		return 0
	case errors.Is(err, errUsage):
		return 2
	default:
		fmt.Fprintln(stderr, "trapcat:", err)
		return 1
	}
}

// flags returns a flag set for a command with the common --config flag.
func flags(e env, name string) (*flag.FlagSet, *string) {
	fs := flag.NewFlagSet("trapcat "+name, flag.ContinueOnError)
	fs.SetOutput(e.stderr)
	usual := config.DefaultPath
	if env := os.Getenv("TRAPCAT_CONFIG"); env != "" {
		usual = env // for containers
	}
	path := fs.String("config", usual, "path to the config file")
	return fs, path
}

// parse parses flags that may appear before or after positional
// arguments, so both "ban 1.2.3.4 --reason x" and "ban --reason x 1.2.3.4"
// work. It returns the positional arguments.
func parse(fs *flag.FlagSet, args []string) ([]string, error) {
	var positional []string
	for {
		if err := fs.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil, err
			}
			return nil, errUsage
		}
		args = fs.Args()
		if len(args) == 0 {
			return positional, nil
		}
		positional = append(positional, args[0])
		args = args[1:]
	}
}

// loadConfig parses the command's flags, expects exactly want positional
// arguments, and loads the config.
func loadConfig(fs *flag.FlagSet, path *string, args []string, want int) (config.Config, []string, error) {
	pos, err := parse(fs, args)
	if err != nil {
		return config.Config{}, nil, err
	}
	if len(pos) != want {
		fs.Usage()
		return config.Config{}, nil, errUsage
	}
	cfg, err := config.Load(*path)
	for _, u := range cfg.Unknown {
		fmt.Fprintf(fs.Output(), "warning: %s, %s is not a setting and has no effect; is it a typo?\n", *path, safe(u))
	}
	return cfg, pos, err
}

func cmdCheckConfig(e env, args []string) error {
	fs, path := flags(e, "check-config")
	cfg, _, err := loadConfig(fs, path, args, 0)
	if err != nil {
		return err
	}
	fmt.Fprintf(e.stdout, "config OK: %d service(s) protected\n", len(cfg.Protect))
	if cfg.Actions.Trial {
		fmt.Fprintln(e.stdout, "trial mode is on: trapcat only reports and lets everybody in")
	}
	return nil
}

// cmdRun starts the agent and waits until it is told to stop.
func cmdRun(ctx context.Context, e env, args []string) error {
	if asService() {
		return runService(e, agentLog, func(ctx context.Context, e env) error { return runAgent(ctx, e, args) })
	}
	return runAgent(ctx, e, args)
}

func runAgent(ctx context.Context, e env, args []string) error {
	fs, path := flags(e, "run")
	cfg, _, err := loadConfig(fs, path, args, 0)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	e.log.Info("trapcat starting", "build", version.Build, "codename", version.Codename)
	a, err := agent.New(ctx, cfg, e.log)
	if err != nil {
		return err
	}
	err = a.Run(ctx)
	e.log.Info("trapcat stopped")
	return err
}
