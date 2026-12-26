package main

import (
	"bytes"
	"context"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// testConfig writes a valid config whose database and lists live in a
// temp dir. extra is appended to the YAML.
func testConfig(t *testing.T, extra ...string) string {
	t.Helper()
	dir := t.TempDir()
	slash := filepath.ToSlash(dir)
	if !strings.Contains(strings.Join(extra, ""), "providers_url") {
		extra = append([]string{"  providers_url: ''\n"}, extra...) // tests must not download it
	}
	cfg := "protect:\n  - name: game-server\n    port: 40000\n    protocol: udp\n" +
		"storage:\n  path: " + slash + "/trapcat.db\n" +
		"detection:\n  lists_dir: " + slash + "/lists\n" + strings.Join(extra, "")
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// trapcat runs the CLI and returns exit code, stdout and stderr.
func trapcat(args ...string) (int, string, string) {
	var out, errOut bytes.Buffer
	code := cli(context.Background(), args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestVersion(t *testing.T) {
	code, out, _ := trapcat("version")
	if code != 0 || !strings.HasPrefix(out, "trapcat ") || !strings.Contains(out, "Build") {
		t.Fatalf("got %d %q", code, out)
	}
}

func TestNoArgsAndUnknownCommand(t *testing.T) {
	if code, _, _ := trapcat(); code != 2 {
		t.Fatalf("no args: exit %d, want 2", code)
	}
	if code, _, errOut := trapcat("pounce"); code != 2 || !strings.Contains(errOut, "unknown command") {
		t.Fatalf("unknown command: exit %d %q", code, errOut)
	}
}

func TestCheckConfig(t *testing.T) {
	code, out, errOut := trapcat("check-config", "--config", testConfig(t))
	if code != 0 || !strings.Contains(out, "config OK: 1 service") {
		t.Fatalf("got %d %q %q", code, out, errOut)
	}
	if code, _, _ := trapcat("check-config", "--config", filepath.Join(t.TempDir(), "missing.yaml")); code != 1 {
		t.Fatalf("missing config: exit %d, want 1", code)
	}
	if code, _, _ := trapcat("check-config", "--nope"); code != 2 {
		t.Fatalf("bad flag: exit %d, want 2", code)
	}
	if code, _, _ := trapcat("check-config", "--config", testConfig(t), "extra"); code != 2 {
		t.Fatalf("extra argument: exit %d, want 2", code)
	}
}

func TestParseInterspersedFlags(t *testing.T) {
	for _, args := range [][]string{
		{"1.2.3.4", "--reason", "x"},
		{"--reason", "x", "1.2.3.4"},
	} {
		fs := flag.NewFlagSet("t", flag.ContinueOnError)
		reason := fs.String("reason", "", "")
		pos, err := parse(fs, args)
		if err != nil || len(pos) != 1 || pos[0] != "1.2.3.4" || *reason != "x" {
			t.Fatalf("parse(%v) = %v %v, reason %q", args, pos, err, *reason)
		}
	}
}
