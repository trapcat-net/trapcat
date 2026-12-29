package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"github.com/trapcat-net/trapcat/internal/config"
	"github.com/trapcat-net/trapcat/internal/firewall"
)

const (
	serviceWait = 20 * time.Second
	maxLogSize  = 5 << 20
)

// A background is a service of trapcat.
type background struct {
	name, about string
	user        string // empty is Windows itself
	command     string
	log         string
}

var (
	// agentService talks to the network, so it may do very little on the computer.
	agentService = background{
		name: "Trapcat", about: "Stops banned users from coming back.",
		user: `NT AUTHORITY\LocalService`, command: "run", log: agentLog,
	}
	// firewallService only reads the ban list. Changing the firewall needs the rights of Windows.
	firewallService = background{
		name: "Trapcat Firewall", about: "Blocks IPs that are banned in Trapcat on the whole computer.",
		command: "firewall", log: firewallLog,
	}
)

// asService reports whether Windows started this program as a service.
func asService() bool {
	ok, err := svc.IsWindowsService()
	return ok && err == nil
}

// runService runs the agent until Windows stops the service. A service has
// no window, so the log goes to a file.
func runService(e env, logName string, run func(context.Context, env) error) error {
	log := &logFile{path: filepath.Join(config.DataDir, logName)}
	defer log.Close()
	e.stdout, e.stderr, e.log = log, log, slog.New(slog.NewTextHandler(log, nil))
	h := &service{e: e, run: run}
	if err := svc.Run(agentService.name, h); err != nil {
		return err
	}
	return h.err
}

type service struct {
	e   env
	run func(context.Context, env) error
	err error
}

func (s *service) Execute(_ []string, requests <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	status <- svc.Status{State: svc.StartPending}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- s.run(ctx, s.e) }()
	const accepts = svc.AcceptStop | svc.AcceptShutdown
	status <- svc.Status{State: svc.Running, Accepts: accepts}
	for {
		select {
		case s.err = <-done:
			if s.err != nil && ctx.Err() == nil {
				s.e.log.Error("trapcat failed", "err", s.err)
				return true, 1 // Windows starts it again
			}
			return false, 0
		case r := <-requests:
			switch r.Cmd {
			case svc.Interrogate:
				status <- r.CurrentStatus
			case svc.Stop, svc.Shutdown:
				status <- svc.Status{State: svc.StopPending}
				cancel()
			}
		}
	}
}

// logFile is a log that starts again when it is big, and keeps the one before.
type logFile struct {
	path string
	f    *os.File
	size int64
}

// Write is only called by the logger, one line at a time.
func (l *logFile) Write(p []byte) (int, error) {
	if l.f != nil && l.size > maxLogSize {
		_ = l.f.Close()
		l.f = nil
		_ = os.Rename(l.path, l.path+".old")
	}
	if l.f == nil {
		f, err := os.OpenFile(l.path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
		if err != nil {
			return 0, err
		}
		l.f, l.size = f, 0
		if info, err := f.Stat(); err == nil {
			l.size = info.Size()
		}
	}
	n, err := l.f.Write(p)
	l.size += int64(n)
	return n, err
}

func (l *logFile) Close() error {
	if l.f == nil {
		return nil
	}
	return l.f.Close()
}

var _ io.WriteCloser = (*logFile)(nil)

// cmdService lets Windows run the agent in the background, also when nobody
// is logged in.
func cmdService(e env, args []string) error {
	fs, path := flags(e, "service")
	fs.Usage = usageOf(e, fs, "Usage: trapcat service install|stop|remove [--config FILE]",
		"Runs Trapcat in the background, also after a restart. Needs an administrator.")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		fs.Usage()
		return errUsage
	}
	m, err := mgr.Connect()
	if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		return errors.New("only an administrator can do this: open the terminal with \"Run as administrator\"")
	} else if err != nil {
		return err
	}
	defer m.Disconnect() //nolint:errcheck // nothing to do about it
	switch pos[0] {
	case "install":
		cfg, err := config.Load(*path)
		if err != nil {
			return err
		}
		all := []background{agentService}
		if kind := cfg.Actions.Firewall; kind != config.FirewallNone {
			if _, err := firewall.New(kind); err != nil {
				return err
			}
			all = append(all, firewallService)
		} else if err := removeFirewall(m); err != nil {
			return err
		}
		for _, b := range all {
			if err := installService(m, b, *path); err != nil {
				return err
			}
		}
		time.Sleep(3 * time.Second) // a wrong setting ends it at once
		for _, b := range all {
			if err := withService(m, b, running); err != nil {
				return fmt.Errorf("%s stopped again; the reason is in %s: %w", b.name, filepath.Join(config.DataDir, b.log), err)
			}
		}
		fmt.Fprintln(e.stdout, "Trapcat runs in the background now. Its log is", filepath.Join(config.DataDir, agentLog))
		if len(all) > 1 {
			fmt.Fprintln(e.stdout, "Banned IPs are blocked in the Windows firewall. To see them: trapcat firewall --show")
		}
	case "stop":
		return errors.Join(withService(m, firewallService, stopService), withService(m, agentService, stopService))
	case "remove":
		return errors.Join(removeFirewall(m), withService(m, agentService, removeService))
	default:
		fs.Usage()
		return errUsage
	}
	return nil
}

func removeService(s *mgr.Service) error { return errors.Join(stopService(s), s.Delete()) }

// removeFirewall removes the service and what it may have left in the firewall.
func removeFirewall(m *mgr.Mgr) error {
	return withService(m, firewallService, func(s *mgr.Service) error {
		err := removeService(s)
		if fw, fwErr := firewall.New(config.FirewallWindows); fwErr == nil {
			err = errors.Join(err, fw.Clear(context.Background()))
		}
		return err
	})
}

// running returns an error if the service does not run.
func running(s *mgr.Service) error {
	st, err := s.Query()
	if err == nil && st.State != svc.Running {
		err = errors.New("it does not run")
	}
	return err
}

// withService runs do, unless there is no service.
func withService(m *mgr.Mgr, b background, do func(*mgr.Service) error) error {
	s, err := m.OpenService(b.name)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return nil
	} else if err != nil {
		return err
	}
	defer s.Close()
	return do(s)
}

// installService creates or updates the service and starts it.
func installService(m *mgr.Mgr, b background, path string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if path, err = filepath.Abs(path); err != nil {
		return err
	}
	args := []string{b.command, "--config", path}
	s, err := m.OpenService(b.name)
	switch {
	case errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST):
		s, err = m.CreateService(b.name, exe, mgr.Config{
			StartType: mgr.StartAutomatic, ServiceStartName: b.user,
			DisplayName: b.name, Description: b.about,
		}, args...)
		if err != nil {
			return err
		}
	case err != nil:
		return err
	default: // from an earlier build
		if err := errors.Join(stopService(s), updateService(s, exe, args)); err != nil {
			_ = s.Close()
			return err
		}
	}
	defer s.Close()
	again := mgr.RecoveryAction{Type: mgr.ServiceRestart, Delay: 5 * time.Second}
	if err := s.SetRecoveryActions([]mgr.RecoveryAction{again, again, again}, 60); err != nil {
		return err
	}
	if err := s.SetRecoveryActionsOnNonCrashFailures(true); err != nil {
		return err
	}
	return s.Start()
}

func updateService(s *mgr.Service, exe string, args []string) error {
	c, err := s.Config()
	if err != nil {
		return err
	}
	c.BinaryPathName = syscall.EscapeArg(exe)
	for _, a := range args {
		c.BinaryPathName += " " + syscall.EscapeArg(a)
	}
	return s.UpdateConfig(c)
}

// stopService stops the service and waits until it is stopped.
func stopService(s *mgr.Service) error {
	if _, err := s.Control(svc.Stop); err != nil && !errors.Is(err, windows.ERROR_SERVICE_NOT_ACTIVE) {
		return err
	}
	for deadline := time.Now().Add(serviceWait); time.Now().Before(deadline); time.Sleep(200 * time.Millisecond) {
		if st, err := s.Query(); err != nil || st.State == svc.Stopped {
			return err
		}
	}
	return errors.New("trapcat does not stop")
}
