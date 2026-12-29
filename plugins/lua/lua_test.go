package lua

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

// TestScript runs the script against a real agent, with stand-ins for the
// functions of the game server.
func TestScript(t *testing.T) {
	lua := ""
	for _, name := range []string{"lua5.4", "lua"} {
		if path, err := exec.LookPath(name); err == nil {
			lua = path
			break
		}
	}
	if _, err := exec.LookPath("curl"); lua == "" || err != nil {
		if os.Getenv("TRAPCAT_LUA_TEST") != "" {
			t.Fatal("lua and curl are needed")
		}
		t.Skip("lua and curl are needed")
	}
	cfg := config.Default()
	cfg.Protect = []config.Service{{Name: "game-server", Port: 40000, Protocol: "udp"}}
	cfg.Storage.Path = filepath.Join(t.TempDir(), "trapcat.db")
	cfg.Detection.VPNCheck, cfg.Detection.ProvidersURL = false, ""
	a, err := agent.New(t.Context(), cfg, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	const token = "0123456789abcdef&=%+0123456789abcdef"
	srv := httptest.NewServer((&api.Server{
		Judge: a, Store: a.Store, Services: a.Services, Token: token, Console: a.Console, Log: a.Log,
	}).Handler())
	defer srv.Close()
	out, err := exec.CommandContext(t.Context(), lua, "test.lua", strings.TrimPrefix(srv.URL, "http://"), token,
		filepath.Join(t.TempDir(), "body")).CombinedOutput()
	t.Logf("%s", out)
	if err != nil || !strings.Contains(string(out), "everything works") {
		t.Fatal("the script does not work: ", err)
	}
}
