package iplist

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func listServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v4.txt":
			_, _ = w.Write([]byte("10.0.0.0/24\n192.0.2.7")) // no trailing newline
		case "/v6.txt":
			_, _ = w.Write([]byte("2001:db8::/32\n"))
		case "/moved.txt":
			http.Redirect(w, r, "/v4.txt", http.StatusFound)
		case "/insecure.txt":
			http.Redirect(w, r, "http://"+r.Host+"/v4.txt", http.StatusFound)
		case "/empty.txt":
			_, _ = w.Write([]byte("# nothing\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestFetchAndLoad(t *testing.T) {
	srv := listServer(t)
	path := filepath.Join(t.TempDir(), "lists", "vpn.txt")
	st, err := Fetch(context.Background(), srv.Client(), "trapcat-test", []string{srv.URL + "/v4.txt", srv.URL + "/v6.txt"}, path)
	if err != nil {
		t.Fatal(err)
	}
	if st.Entries != 3 {
		t.Fatalf("entries = %d, want 3", st.Entries)
	}
	s, _, err := LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, ip := range []string{"10.0.0.9", "192.0.2.7", "2001:db8::5"} {
		if !s.Contains(netip.MustParseAddr(ip)) {
			t.Fatalf("loaded list should contain %s", ip)
		}
	}
	if _, err := Fetch(context.Background(), srv.Client(), "trapcat-test", []string{srv.URL + "/moved.txt"}, path+"2"); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "# source: "+srv.URL+"/v4.txt") {
		t.Fatal("file should record its sources")
	}
}

func TestFetchKeepsOldFileOnFailure(t *testing.T) {
	srv := listServer(t)
	path := filepath.Join(t.TempDir(), "vpn.txt")
	if err := os.WriteFile(path, []byte("10.0.0.0/8\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for name, urls := range map[string][]string{
		"404":                    {srv.URL + "/v4.txt", srv.URL + "/missing.txt"},
		"empty list":             {srv.URL + "/empty.txt"},
		"plain http":             {"http://example.com/list.txt"},
		"no urls":                nil,
		"redirect without https": {srv.URL + "/insecure.txt"},
	} {
		if _, err := Fetch(ctx, srv.Client(), "trapcat-test", urls, path); err == nil {
			t.Fatalf("%s: expected an error", name)
		}
	}
	data, _ := os.ReadFile(path)
	if string(data) != "10.0.0.0/8\n" {
		t.Fatalf("old file was changed: %q", data)
	}
	if matches, _ := filepath.Glob(filepath.Join(filepath.Dir(path), ".vpn.txt.*")); len(matches) != 0 {
		t.Fatalf("temporary files left behind: %v", matches)
	}
}

func TestFetchSendsUserAgent(t *testing.T) {
	var got string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.UserAgent()
		_, _ = w.Write([]byte("10.0.0.1\n"))
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "ua.txt")
	if _, err := Fetch(context.Background(), srv.Client(), "trapcat/build-3", []string{srv.URL}, path); err != nil {
		t.Fatal(err)
	}
	if got != "trapcat/build-3" {
		t.Fatalf("User-Agent = %q", got)
	}
}

func TestLoadMissingFile(t *testing.T) {
	if _, _, err := LoadFile(filepath.Join(t.TempDir(), "nope.txt")); !os.IsNotExist(err) {
		t.Fatalf("want a not-exist error, got %v", err)
	}
}
