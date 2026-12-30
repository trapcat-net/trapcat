package java

import (
	"bufio"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/trapcat-net/trapcat/internal/agent"
	"github.com/trapcat-net/trapcat/internal/api"
	"github.com/trapcat-net/trapcat/internal/config"
)

const token = "0123456789abcdef&=%+0123456789abcdef"

// TestPlugin runs the plugin in the jar against a real agent, with a small
// stand-in for the game server.
func TestPlugin(t *testing.T) {
	if _, err := exec.LookPath("javac"); err != nil {
		if os.Getenv("TRAPCAT_JAVA_TEST") != "" {
			t.Fatal("a JDK is needed")
		}
		t.Skip("a JDK is needed")
	}
	classes := t.TempDir()
	jar := filepath.Join(classes, "trapcat.jar")
	if err := os.WriteFile(jar, Plugin, 0o600); err != nil {
		t.Fatal(err)
	}
	args := []string{"-nowarn", "-encoding", "UTF-8", "-cp", jar, "-d", classes}
	err := filepath.WalkDir("test", func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			args = append(args, path)
			_, err = os.Stat(path) // so that go test notices a change and runs this again
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if out, err := exec.CommandContext(t.Context(), "javac", args...).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}

	cfg := config.Default()
	cfg.Protect = []config.Service{{Name: "game-server", Port: 40000, Protocol: "tcp"}}
	cfg.Storage.Path = filepath.Join(t.TempDir(), "trapcat.db")
	cfg.Detection.VPNCheck, cfg.Detection.ProvidersURL = false, ""
	var a *agent.Agent
	var handler atomic.Pointer[http.Handler] // nil while Trapcat is down
	start := func() {
		if a, err = agent.New(t.Context(), cfg, slog.New(slog.DiscardHandler)); err != nil {
			t.Fatal(err)
		}
		h := (&api.Server{Judge: a, Store: a.Store, Services: a.Services, Token: token, Console: a.Console, Log: a.Log}).Handler()
		handler.Store(&h)
	}
	start()
	defer func() { a.Close() }()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h := handler.Load(); h != nil {
			(*h).ServeHTTP(w, r)
			return
		}
		panic(http.ErrAbortHandler) // no answer
	}))
	defer srv.Close()

	cmd := exec.CommandContext(t.Context(), "java", "-cp", classes+string(os.PathListSeparator)+jar, "PluginTest", strings.TrimPrefix(srv.URL, "http://"), token)
	in, err1 := cmd.StdinPipe()
	out, err2 := cmd.StdoutPipe()
	if err1 != nil || err2 != nil {
		t.Fatal(err1, err2)
	}
	errs := &strings.Builder{}
	cmd.Stderr = errs
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	works := false
	for lines := bufio.NewScanner(out); lines.Scan(); {
		switch line := lines.Text(); line {
		case "down", "up": // like a restart of Trapcat, which forgets who is online
			if handler.Store(nil); line == "up" {
				a.Close()
				start()
			}
			_, _ = io.WriteString(in, "\n")
		default:
			t.Log(line)
			works = works || line == "everything works"
		}
	}
	if err := cmd.Wait(); err != nil || !works {
		t.Fatalf("the plugin does not work: %v\n%s", err, errs)
	}
}
