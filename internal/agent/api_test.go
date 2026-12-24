package agent

import (
	"context"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/trapcat-net/trapcat/internal/config"
)

const apiToken = "0123456789abcdef0123456789abcdef"

// freeAddr returns a loopback address that nothing listens on.
func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	return ln.Addr().String()
}

func TestRunServesAPI(t *testing.T) {
	a, r := newTestAgent(t)
	a.API = config.API{Listen: freeAddr(t), Token: apiToken}
	c, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- a.Run(c) }()

	base := "http://" + a.API.Listen
	deadline := time.Now().Add(5 * time.Second)
	for {
		resp, err := http.Get(base + "/v1/health")
		if err == nil {
			_ = resp.Body.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("API did not come up: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}

	req, err := http.NewRequest(http.MethodPost, base+"/v1/connections", strings.NewReader(`{"ip":"`+banned.String()+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+apiToken)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"action":"flag","score":60`) {
		t.Fatalf("got %d %s", resp.StatusCode, body)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not stop")
	}
	if r.notes != 1 {
		t.Fatalf("a flagged connection should notify once, got %d", r.notes)
	}
}

func TestRunFailsWhenAPIAddressIsTaken(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	a, _ := newTestAgent(t)
	a.API = config.API{Listen: ln.Addr().String(), Token: apiToken}
	if err := a.Run(ctx); err == nil || !strings.Contains(err.Error(), "api:") {
		t.Fatalf("want an API error, got %v", err)
	}
}
