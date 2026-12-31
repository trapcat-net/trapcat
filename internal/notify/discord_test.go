package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/trapcat-net/trapcat/internal/back"
	"github.com/trapcat-net/trapcat/internal/event"
	"github.com/trapcat-net/trapcat/internal/score"
	"github.com/trapcat-net/trapcat/internal/signals"
)

// hook is a fake Discord webhook.
type hook struct {
	mu     sync.Mutex
	bodies []discordPayload
	status []int // answers to give, in order; then 204
}

func (h *hook) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	data, _ := io.ReadAll(r.Body)
	h.mu.Lock()
	defer h.mu.Unlock()
	var p discordPayload
	_ = json.Unmarshal(data, &p)
	if len(h.status) > 0 {
		code := h.status[0]
		h.status = h.status[1:]
		w.WriteHeader(code)
		if code == http.StatusTooManyRequests {
			_, _ = w.Write([]byte(`{"retry_after": 0.01}`))
		}
		return
	}
	h.bodies = append(h.bodies, p)
	w.WriteHeader(http.StatusNoContent)
}

func (h *hook) got() []discordPayload {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]discordPayload{}, h.bodies...)
}

func start(t *testing.T, h *hook, log *slog.Logger) *Discord {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	d := NewDiscord(srv.URL+"/api/webhooks/1/topsecret", log)
	d.gap = 0
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { d.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	return d
}

func blocked(ip, name string) (event.Event, score.Decision) {
	ev := event.Event{
		Time: time.Now(), IP: netip.MustParseAddr(ip), Port: 40000, Protocol: event.UDP, Service: "game-server",
		Identifiers: map[string]string{event.IDName: name, event.IDClientID: "raw-client-id"},
	}
	return ev, score.Decision{Score: 90, Action: score.Block, Signals: []signals.Signal{
		{Name: "banned_client_id", Weight: 90, Reason: "client ID belongs to a banned user, ban on 192.0.2.7 (cheating)"},
	}}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met in time")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestDiscordMessage(t *testing.T) {
	h := &hook{}
	d := start(t, h, slog.New(slog.DiscardHandler))
	ev, dec := blocked("203.0.113.44", "@everyone **boss** [click](http://x)")
	dec.Code = "K7M-4QX"
	if err := d.Notify(context.Background(), ev, dec); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return len(h.got()) == 1 })
	p := h.got()[0]
	if p.AllowedMentions == nil || len(p.AllowedMentions["parse"]) != 0 {
		t.Fatalf("mentions must be off: %+v", p.AllowedMentions)
	}
	e := p.Embeds[0]
	if e.Color != colorBlock || !strings.HasPrefix(e.Title, "Blocked: ") || !strings.Contains(e.Description, "Score 90") {
		t.Fatalf("embed: %+v", e)
	}
	if strings.Contains(e.Title, "**boss**") || strings.Contains(e.Title, "[click]") || !strings.Contains(e.Title, `\@everyone`) {
		t.Fatalf("name not escaped: %q", e.Title)
	}
	all, _ := json.Marshal(p)
	if bytes.Contains(all, []byte("raw-client-id")) {
		t.Fatal("the client ID must never be sent")
	}
	if len(e.Fields) != 4 || e.Fields[3].Value != "K7M-4QX" || e.Fields[0].Value != "203.0.113.44" || !strings.Contains(e.Fields[2].Value, "+90") {
		t.Fatalf("fields: %+v", e.Fields)
	}
}

func TestDiscordCooldown(t *testing.T) {
	h := &hook{}
	d := start(t, h, slog.New(slog.DiscardHandler))
	for _, ip := range []string{"203.0.113.1", "203.0.113.1", "203.0.113.1", "203.0.113.2"} {
		ev, dec := blocked(ip, "x")
		_ = d.Notify(context.Background(), ev, dec)
	}
	waitFor(t, func() bool { return len(h.got()) == 2 })
	time.Sleep(50 * time.Millisecond)
	if n := len(h.got()); n != 2 {
		t.Fatalf("same IP within the cooldown should send once: got %d messages", n)
	}
}

func TestDiscordCooldownCoversIPv6Network(t *testing.T) {
	d := NewDiscord("http://127.0.0.1:1/x", slog.New(slog.DiscardHandler)) // Run never started
	for _, ip := range []string{"2001:db8:1:2::1", "2001:db8:1:2::2", "2001:db8:1:3::1"} {
		if err := d.Notify(context.Background(), first(blocked(ip, "Tom")), score.Decision{}); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(d.queue); n != 2 {
		t.Fatalf("got %d messages, want one per network", n)
	}
}

func first(ev event.Event, _ score.Decision) event.Event { return ev }

func TestDiscordAgentStatus(t *testing.T) {
	h := &hook{status: []int{http.StatusTooManyRequests}}
	d := start(t, h, slog.New(slog.DiscardHandler))
	ctx := context.Background()
	if err := errors.Join(d.AgentStatus(ctx, false, 0), d.AgentStatus(ctx, true, 90*time.Second)); err != nil {
		t.Fatal(err)
	}
	got := h.got()
	if len(got) != 2 || !strings.Contains(got[0].Embeds[0].Title, "not answering") || !strings.Contains(got[1].Embeds[0].Description, "1m30s") {
		t.Fatalf("got %+v", got)
	}
	d.url = "http://127.0.0.1:1/api/webhooks/1/topsecret"
	if err := d.AgentStatus(ctx, false, 0); err == nil || strings.Contains(err.Error(), "topsecret") {
		t.Fatalf("want an error without the token, got %v", err)
	}
}

func TestDiscordRetriesAfterRateLimit(t *testing.T) {
	h := &hook{status: []int{http.StatusTooManyRequests}}
	d := start(t, h, slog.New(slog.DiscardHandler))
	ev, dec := blocked("203.0.113.1", "x")
	_ = d.Notify(context.Background(), ev, dec)
	waitFor(t, func() bool { return len(h.got()) == 1 })
}

func TestDiscordErrorsDoNotLeakTheToken(t *testing.T) {
	var buf bytes.Buffer
	var mu sync.Mutex
	log := slog.New(slog.NewTextHandler(writerFunc(func(p []byte) (int, error) {
		mu.Lock()
		defer mu.Unlock()
		return buf.Write(p)
	}), nil))
	h := &hook{status: []int{http.StatusNotFound}}
	d := start(t, h, log)
	ev, dec := blocked("203.0.113.1", "x")
	_ = d.Notify(context.Background(), ev, dec)
	waitFor(t, func() bool { mu.Lock(); defer mu.Unlock(); return strings.Contains(buf.String(), "not sent") })

	// An unreachable host: the client error would normally carry the URL.
	d2 := NewDiscord("http://127.0.0.1:1/api/webhooks/1/topsecret", log)
	if err := d2.send(context.Background(), []byte("{}")); err == nil || strings.Contains(err.Error(), "topsecret") {
		t.Fatalf("want an error without the token, got %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if strings.Contains(buf.String(), "topsecret") {
		t.Fatalf("log leaks the webhook token:\n%s", buf.String())
	}
}

func TestDiscordNotifyNeverBlocks(t *testing.T) {
	d := NewDiscord("http://127.0.0.1:1/x", slog.New(slog.DiscardHandler)) // Run never started
	d.cooldown = 0
	start := time.Now()
	for i := range discordQueue * 3 {
		ev, dec := blocked("10.0.0."+string(rune('0'+i%10)), "x")
		_ = d.Notify(context.Background(), ev, dec)
	}
	if time.Since(start) > time.Second {
		t.Fatal("Notify must not wait when the queue is full")
	}
	if d.dropped.Load() == 0 {
		t.Fatal("extra messages should be counted as dropped")
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

func TestDiscordBlockAfterFlag(t *testing.T) {
	d := NewDiscord("http://127.0.0.1:1/x", slog.New(slog.DiscardHandler)) // Run never started
	ev, _ := blocked("203.0.113.1", "Tom")
	for _, action := range []score.Action{score.Flag, score.Flag, score.Block, score.Block, score.Flag} {
		if err := d.Notify(context.Background(), ev, score.Decision{Action: action}); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(d.queue); n != 2 {
		t.Fatalf("got %d messages, want the flag and the block", n)
	}
}

func TestDiscordDroppedMessageIsNotRemembered(t *testing.T) {
	d := NewDiscord("http://127.0.0.1:1/x", slog.New(slog.DiscardHandler))
	d.queue = make(chan []byte, 1)
	ev1, dec := blocked("203.0.113.1", "x")
	ev2, _ := blocked("203.0.113.2", "x")
	_ = d.Notify(context.Background(), ev1, dec)
	_ = d.Notify(context.Background(), ev2, dec) // no room
	<-d.queue
	_ = d.Notify(context.Background(), ev2, dec)
	if len(d.queue) != 1 {
		t.Fatal("a user whose message was dropped should get one on the next try")
	}
}

func TestDiscordBannedPlayerIsBack(t *testing.T) {
	ev, dec := blocked("198.51.100.20", "Tom_2")
	dec.Back = &back.Report{
		Name: "Tom_2", Banned: []string{"T*m"}, Old: back.Network{IP: "203.0.113.7", Provider: "Home Net", Country: "Kosovo"},
		New: back.Network{IP: "198.51.100.20", Kind: "VPN"}, BannedAt: ev.Time, Reason: "@everyone", Evidence: []string{"same account"},
	}
	got := discordMessage(ev, dec).Embeds[0]
	if got.Title != `BANNED PLAYER IS BACK\: Tom\_2 is T\*m` {
		t.Errorf("got title %q", got.Title)
	}
	for _, want := range []string{"**Old IP:** 203.0.113.7  Home Net, Kosovo\n", "**New IP:** 198.51.100.20  \\(VPN\\)\n", "reason\\: \\@everyone\n", "**Evidence:** same account"} {
		if !strings.Contains(got.Description, want) {
			t.Errorf("%q is not in %q", want, got.Description)
		}
	}
	dec.Trial = true
	if got := discordMessage(ev, dec).Embeds[0].Fields[0].Value; !strings.HasPrefix(got, "Let in") {
		t.Errorf("got %q", got)
	}
	dec.Back, dec.Action = nil, score.Flag
	if got := discordMessage(ev, dec); !strings.HasPrefix(got.Embeds[0].Title, "Would be blocked") {
		t.Errorf("got %q", got.Embeds[0].Title)
	}
}

// Discord refuses a message that is too long, so a name must not make it so.
func TestDiscordNameCannotStopTheMessage(t *testing.T) {
	for _, name := range []string{strings.Repeat("😀", 300), strings.Repeat("*", 300), "\u202egnp.exe", "\x01"} {
		ev, dec := blocked("203.0.113.44", name)
		dec.Signals[0].Reason = strings.Repeat("😀*", 300)
		e := discordMessage(ev, dec).Embeds[0]
		if n := len(utf16.Encode([]rune(e.Title))); n > 256 || strings.Contains(e.Title, "\u202e") {
			t.Errorf("title of %d: %q", n, e.Title)
		}
		for _, f := range e.Fields {
			if n := len(utf16.Encode([]rune(f.Value))); n > 1024 || n == 0 {
				t.Errorf("%s has %d", f.Name, n)
			}
		}
	}
	for in, want := range map[string]string{"abc": "abc", "abcd": "ab…", "a😀b": "a…", "😀a": "😀a"} {
		if got := truncate(in, 3); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}
