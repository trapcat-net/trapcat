// Package web tests the ready-made files for websites.
package web

import (
	"log/slog"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trapcat-net/trapcat/internal/agent"
	"github.com/trapcat-net/trapcat/internal/api"
	"github.com/trapcat-net/trapcat/internal/config"
)

// TestFiles runs each file against a real agent.
func TestFiles(t *testing.T) {
	for program, script := range map[string]string{"php": "test.php", "node": "test.mjs", "python": "test.py"} {
		t.Run(program, func(t *testing.T) {
			path, err := exec.LookPath(program)
			if err != nil && program == "python" {
				path, err = exec.LookPath("python3")
			}
			if err != nil {
				if os.Getenv("TRAPCAT_WEB_TEST") != "" {
					t.Fatal(program, " is needed")
				}
				t.Skip(program, " is needed")
			}
			cfg := config.Default()
			cfg.Protect = []config.Service{{Name: "website", Port: 443, Protocol: "tcp"}}
			cfg.Storage.Path = filepath.Join(t.TempDir(), "trapcat.db")
			cfg.Detection.VPNCheck, cfg.Detection.ProvidersURL = false, ""
			a, err := agent.New(t.Context(), cfg, slog.New(slog.DiscardHandler))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = a.Close() }()
			const token = "0123456789abcdef&=%+0123456789abcdef"
			srv := httptest.NewServer((&api.Server{Judge: a, Store: a.Store, Services: a.Services, Token: token, Log: a.Log}).Handler())
			defer srv.Close()
			cmd := exec.CommandContext(t.Context(), path, script, strings.TrimPrefix(srv.URL, "http://"), token) //nolint:gosec // G204: one of the three above
			cmd.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
			out, err := cmd.CombinedOutput()
			t.Logf("%s", out)
			if err != nil || !strings.Contains(string(out), "everything works") {
				t.Fatal("it does not work: ", err)
			}
		})
	}
}
