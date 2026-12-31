package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf16"

	"github.com/trapcat-net/trapcat/internal/event"
	"github.com/trapcat-net/trapcat/internal/identity"
	"github.com/trapcat-net/trapcat/internal/score"
)

// Limits that keep Trapcat a polite webhook user. Discord allows about
// 30 messages a minute per webhook, and an attack can produce far more
// flags than that.
const (
	discordCooldown = 10 * time.Minute // one message per IP and service in this time, unless it gets worse
	discordGap      = 2 * time.Second  // at least this long between messages
	discordQueue    = 100              // messages waiting; more are dropped
	discordTimeout  = 10 * time.Second
	maxRetryAfter   = 30 * time.Second
	maxCooldownKeys = 10_000
)

// Discord posts flags and blocks to a Discord channel through a webhook.
// Notify never waits for Discord: messages are queued and sent by Run,
// so a slow or unreachable Discord never slows down a decision.
type Discord struct {
	url    string // secret: never log it
	client *http.Client
	log    *slog.Logger

	cooldown time.Duration
	gap      time.Duration
	now      func() time.Time

	queue   chan []byte
	dropped atomic.Int64

	mu   sync.Mutex
	last map[string]lastMessage // per IP and service
}

type lastMessage struct {
	at    time.Time
	level int
}

// urgency returns how much admins want to know about the decision.
func urgency(dec score.Decision) int {
	level := int(dec.Action)
	if dec.Trial {
		level = int(score.Block)
	}
	if dec.Back != nil {
		level++
	}
	return level
}

// NewDiscord returns a notifier for the webhook at url. Call Run to send.
func NewDiscord(url string, log *slog.Logger) *Discord {
	return &Discord{
		url:      url,
		client:   &http.Client{Timeout: discordTimeout},
		log:      log,
		cooldown: discordCooldown,
		gap:      discordGap,
		now:      time.Now,
		queue:    make(chan []byte, discordQueue),
		last:     map[string]lastMessage{},
	}
}

// Notify queues a message about the decision. It returns at once.
func (d *Discord) Notify(_ context.Context, ev event.Event, dec score.Decision) error {
	body, err := json.Marshal(discordMessage(ev, dec))
	if err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	key := identity.NetworkString(ev.IP) + "|" + ev.Service
	if !d.due(key, urgency(dec)) {
		return nil
	}
	select {
	case d.queue <- body:
	default:
		d.dropped.Add(1)
		return nil // not remembered, so the next try gets a message
	}
	if len(d.last) >= maxCooldownKeys {
		d.last = map[string]lastMessage{} // a flood of new IPs: start over rather than grow
	}
	d.last[key] = lastMessage{at: d.now(), level: urgency(dec)}
	return nil
}

// due reports whether this IP (or IPv6 network) and service may get a
// message now. A block after a flag always does: many services ask when a
// user joins and again after the login, and admins must not be left
// thinking that a user got in. The caller holds d.mu.
func (d *Discord) due(key string, level int) bool {
	last, ok := d.last[key]
	return !ok || level > last.level || d.now().Sub(last.at) >= d.cooldown
}

// Run sends queued messages until ctx is done.
func (d *Discord) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case body := <-d.queue:
			if err := d.send(ctx, body); err != nil && ctx.Err() == nil {
				d.log.Warn("notify: Discord message not sent", "err", err)
			}
			if n := d.dropped.Swap(0); n > 0 {
				d.log.Warn("notify: Discord messages dropped because too many arrived at once", "dropped", n)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(d.gap):
			}
		}
	}
}

// send posts one message, waiting and retrying once if Discord asks us
// to slow down.
func (d *Discord) send(ctx context.Context, body []byte) error {
	for attempt := 0; ; attempt++ {
		wait, err := d.post(ctx, body)
		if err == nil || wait <= 0 || attempt == 1 {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
	}
}

// post sends the message. On a rate limit it returns how long to wait.
func (d *Discord) post(ctx context.Context, body []byte) (time.Duration, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.url, bytes.NewReader(body))
	if err != nil {
		return 0, errors.New("bad webhook URL") // the URL holds the secret token: do not repeat it
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := d.client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("cannot reach Discord: %w", stripURL(err))
	}
	defer func() { _ = resp.Body.Close() }()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))

	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		return 0, nil
	case resp.StatusCode == http.StatusTooManyRequests:
		var limit struct {
			RetryAfter float64 `json:"retry_after"` // seconds
		}
		_ = json.Unmarshal(data, &limit)
		wait := min(max(time.Duration(limit.RetryAfter*float64(time.Second)), time.Second), maxRetryAfter)
		return wait, errors.New("rate limited by Discord")
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusUnauthorized:
		return 0, fmt.Errorf("webhook refused by Discord (%s); it may have been deleted", resp.Status)
	default:
		return 0, fmt.Errorf("unexpected answer from Discord: %s", resp.Status)
	}
}

// stripURL removes the request URL from an HTTP client error, because
// a webhook URL contains its secret token.
func stripURL(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		if ue.Timeout() {
			return errors.New("timed out")
		}
		return ue.Err
	}
	return err
}

// Discord message colors.
const (
	colorBlock = 0xB00000
	colorFlag  = 0xD4A017
	colorUp    = 0x2F6B45
)

type discordPayload struct {
	Username        string           `json:"username"`
	AllowedMentions map[string][]any `json:"allowed_mentions"`
	Embeds          []discordEmbed   `json:"embeds"`
}

type discordEmbed struct {
	Title       string         `json:"title"`
	Description string         `json:"description"`
	Color       int            `json:"color"`
	Fields      []discordField `json:"fields,omitempty"`
	Timestamp   string         `json:"timestamp"`
}

type discordField struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Inline bool   `json:"inline"`
}

// AgentStatus tells admins that the agent stopped answering, or answers
// again, and waits until the message is sent. d is how long it was down.
func (d *Discord) AgentStatus(ctx context.Context, up bool, down time.Duration) error {
	embed := discordEmbed{
		Title:       "Trapcat is not answering",
		Description: "Your services may be letting banned users in. Check the server that runs Trapcat.",
		Color:       colorBlock,
	}
	if up {
		embed.Title = "Trapcat is back"
		embed.Description = fmt.Sprintf("It did not answer for %s. Users who joined in that time were not checked.", down.Round(time.Second))
		embed.Color = colorUp
	}
	embed.Timestamp = d.now().UTC().Format(time.RFC3339)
	body, err := json.Marshal(discordPayload{
		Username: "Trapcat", AllowedMentions: map[string][]any{"parse": {}}, Embeds: []discordEmbed{embed},
	})
	if err != nil {
		return err
	}
	return d.send(ctx, body)
}

// discordMessage builds the message. Names and reasons can come from
// users, so they are escaped, and mentions are switched off entirely: a
// user named "@everyone" must not ping the whole server. Client IDs are
// never sent.
func discordMessage(ev event.Event, dec score.Decision) discordPayload {
	title, color := "Flagged", colorFlag
	if dec.Action == score.Block {
		title, color = "Blocked", colorBlock
	} else if dec.Trial {
		title, color = "Would be blocked (trial mode)", colorBlock
	}
	name, err := identity.ParseName(ev.Identifier(event.IDName))
	if err != nil {
		name = "unknown"
	}
	reasons := make([]string, 0, len(dec.Signals))
	for _, s := range dec.Signals {
		reasons = append(reasons, fmt.Sprintf("%+d %s", s.Weight, escape(truncate(s.Reason, 200))))
	}
	why := "• " + strings.Join(reasons, "\n• ")
	if len(reasons) == 0 {
		why = "no signals"
	}
	if dec.Back != nil {
		return backMessage(ev, dec)
	}
	fields := []discordField{
		{Name: "IP address", Value: ev.IP.String(), Inline: true},
		{Name: "Service", Value: escape(truncate(ev.Service, 100)), Inline: true},
		{Name: "Why", Value: truncate(why, 1024)},
	}
	if dec.Code != "" {
		fields = append(fields, discordField{Name: "Appeal code", Value: dec.Code, Inline: true})
	}
	return discordPayload{
		Username:        "Trapcat",
		AllowedMentions: map[string][]any{"parse": {}},
		Embeds: []discordEmbed{{
			Title:       truncate(title+": "+escape(truncate(name, 100)), 256),
			Description: fmt.Sprintf("Score %d of 100 on %s", dec.Score, escape(truncate(ev.Service, 100))),
			Color:       color,
			Fields:      fields,
			Timestamp:   ev.Time.UTC().Format(time.RFC3339),
		}},
	}
}

// backMessage is about a banned player who came back.
func backMessage(ev event.Event, dec score.Decision) discordPayload {
	r := dec.Back
	result := "Blocked"
	switch {
	case dec.Trial:
		result = "Let in, because Trapcat is in trial mode"
	case dec.Action != score.Block:
		result = "Let in"
	}
	lines := make([]string, 0, 5)
	for _, l := range r.Lines(ev.Time) {
		what, text, _ := strings.Cut(l, ": ")
		lines = append(lines, "**"+what+":** "+escape(truncate(text, 400)))
	}
	fields := []discordField{
		{Name: "Result", Value: fmt.Sprintf("%s, %d of 100 points", result, dec.Score), Inline: true},
		{Name: "Service", Value: escape(truncate(ev.Service, 100)), Inline: true},
	}
	if dec.Code != "" {
		fields = append(fields, discordField{Name: "Appeal code", Value: dec.Code, Inline: true})
	}
	return discordPayload{
		Username:        "Trapcat",
		AllowedMentions: map[string][]any{"parse": {}},
		Embeds: []discordEmbed{{
			Title:       truncate(escape(r.Title()), 256),
			Description: truncate(strings.Join(lines, "\n"), 4096),
			Color:       colorBlock,
			Fields:      fields,
			Timestamp:   ev.Time.UTC().Format(time.RFC3339),
		}},
	}
}

// escape stops Discord from reading user text as formatting, links or
// mentions, and removes characters that would break the layout.
func escape(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case unicode.IsControl(r):
			b.WriteRune(' ')
		case unicode.Is(unicode.Cf, r) && r != '\u200d': // invisible, or turns the text around
		case strings.ContainsRune("\\*_~`|>#[]()<@:-", r):
			b.WriteRune('\\')
			b.WriteRune(r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// truncate shortens s to at most n characters as Discord counts them: an
// emoji is two (UTF-16). Discord refuses a message that is too long.
func truncate(s string, n int) string {
	size, cut := 0, 0 // cut is where s ends if it is too long
	for i, r := range s {
		if size <= n-1 {
			cut = i
		}
		if size += max(utf16.RuneLen(r), 1); size > n {
			return s[:cut] + "…"
		}
	}
	return s
}
