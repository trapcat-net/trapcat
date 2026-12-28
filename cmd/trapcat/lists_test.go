package main

import (
	"compress/gzip"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/trapcat-net/trapcat/internal/iplist"
)

func init() { listRetries = []time.Duration{0, 0} } // no waiting in tests

// listsConfig serves a small VPN list over TLS and returns a config using it.
func listsConfig(t *testing.T) string {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/vpn.txt" {
			_, _ = w.Write([]byte("203.0.113.0/24\n198.51.100.7\n"))
			return
		}
		if r.URL.Path == "/providers.gz" {
			z := gzip.NewWriter(w)
			_, _ = z.Write([]byte("203.0.113.0\t203.0.113.255\t64500\tAL\tHome Net\n"))
			_ = z.Close()
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	old := httpClient
	httpClient = srv.Client
	t.Cleanup(func() { httpClient = old })

	return testConfig(t, "  providers_url: "+srv.URL+"/providers.gz\n", "  lists:\n",
		"    - {name: vpn, weight: 25, urls: ["+srv.URL+"/vpn.txt]}\n",
		"    - {name: broken, weight: 20, urls: ["+srv.URL+"/missing.txt]}\n")
}

func TestListsUpdateAndStatus(t *testing.T) {
	cfg := listsConfig(t)

	code, out, _ := trapcat("lists", "--config", cfg)
	if code != 0 || !strings.Contains(out, "not downloaded") || !strings.Contains(out, "trapcat lists update") {
		t.Fatalf("before update: %d %q", code, out)
	}

	code, out, errOut := trapcat("lists", "update", "--config", cfg)
	if code != 1 {
		t.Fatalf("one list fails, so exit should be 1, got %d", code)
	}
	if !strings.Contains(out, "vpn: 2 ranges") || !strings.Contains(out, "providers: ") || !strings.Contains(errOut, "broken:") || !strings.Contains(errOut, "previous versions are kept") {
		t.Fatalf("update output: %q %q", out, errOut)
	}

	code, out, _ = trapcat("lists", "--config", cfg)
	if code != 0 || !strings.Contains(out, "vpn") || !strings.Contains(out, "+25") {
		t.Fatalf("after update: %d %q", code, out)
	}
}

func TestBannedIPOnVPNIsBlockedInExplain(t *testing.T) {
	cfg := listsConfig(t)
	trapcat("lists", "update", "--config", cfg)
	trapcat("ban", "203.0.113.7", "--reason", "cheating", "--config", cfg)

	code, out, errOut := trapcat("explain", "203.0.113.7", "--config", cfg)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	for _, want := range []string{"85 / 100", "BLOCK", "+60", "banned_ip", "+25", "vpn list"} {
		if !strings.Contains(out, want) {
			t.Fatalf("explain output missing %q:\n%s", want, out)
		}
	}
}

func TestListsWhenVPNCheckOff(t *testing.T) {
	cfg := testConfig(t, "  vpn_check: false\n")
	if code, out, _ := trapcat("lists", "--config", cfg); code != 0 || !strings.Contains(out, "vpn_check is off") {
		t.Fatalf("got %d %q", code, out)
	}
}

func TestListsUpdateTriesAgain(t *testing.T) {
	for fails, want := range map[int]error{0: nil, 2: nil, 3: errors.New("busy")} {
		tries := 0
		_, err := fetchList(context.Background(), listFile{fetch: func(context.Context, *http.Client, string) (iplist.Stats, error) {
			if tries++; tries <= fails {
				return iplist.Stats{}, errors.New("busy")
			}
			return iplist.Stats{}, nil
		}}, nil, "")
		if (err == nil) != (want == nil) || tries != min(fails+1, 3) {
			t.Errorf("%d failures: %v after %d tries", fails, err, tries)
		}
	}
}
