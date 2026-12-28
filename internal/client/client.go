// Package client talks to the API of a running trapcat agent.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/trapcat-net/trapcat/internal/wire"
)

const (
	timeout     = 10 * time.Second
	maxResponse = 16 << 20
)

// Client is a connection to one agent.
type Client struct {
	base  *url.URL
	token string
	http  *http.Client
}

// New returns a client for the agent at addr, which is IP:port,
// host:port or an http(s) URL.
func New(addr, token string) (*Client, error) {
	addr = strings.TrimSpace(addr)
	if !strings.Contains(addr, "://") {
		addr = "http://" + addr
	}
	u, err := url.Parse(addr)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, errors.New("the address must look like 127.0.0.1:8787 or https://trapcat.example.com")
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, errors.New("the token is empty")
	}
	return &Client{
		base:  &url.URL{Scheme: u.Scheme, Host: u.Host},
		token: token,
		http: &http.Client{
			Timeout: timeout,
			// The API never redirects, so do not carry the token elsewhere.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

// Host returns the agent's address.
func (c *Client) Host() string { return c.base.Host }

// Exposed reports whether the token would travel unencrypted to another
// machine.
func (c *Client) Exposed() bool {
	if c.base.Scheme == "https" || c.base.Hostname() == "localhost" {
		return false
	}
	ip, err := netip.ParseAddr(c.base.Hostname())
	return err != nil || !ip.IsLoopback()
}

// Health returns an error unless the agent is up and working.
func (c *Client) Health(ctx context.Context) error {
	return c.do(ctx, http.MethodGet, "/v1/health", nil, nil)
}

// Attempts returns up to limit flagged or blocked users, newest first.
func (c *Client) Attempts(ctx context.Context, limit int) ([]wire.Attempt, error) {
	var out wire.Attempts
	err := c.do(ctx, http.MethodGet, fmt.Sprintf("/v1/attempts?limit=%d", limit), nil, &out)
	return out.Attempts, err
}

// AttemptByCode returns the attempt with an appeal code.
func (c *Client) AttemptByCode(ctx context.Context, code string) (wire.Attempt, error) {
	var out wire.Attempts
	if err := c.do(ctx, http.MethodGet, "/v1/attempts?code="+url.QueryEscape(code), nil, &out); err != nil {
		return wire.Attempt{}, err
	}
	// Agents before Build 13 ignore the code and answer with all attempts.
	if len(out.Attempts) != 1 || out.Attempts[0].Code == "" {
		return wire.Attempt{}, errors.New("this trapcat has no appeal codes; update it to Build 13 or newer")
	}
	return out.Attempts[0], nil
}

// Trusted returns the users whom an admin vouches for.
func (c *Client) Trusted(ctx context.Context) ([]wire.Trusted, error) {
	var out wire.TrustedUsers
	err := c.do(ctx, http.MethodGet, "/v1/trusted", nil, &out)
	var status *statusError
	if errors.As(err, &status) && status.code == http.StatusNotFound {
		return nil, nil // an agent before Build 13
	}
	return out.Trusted, err
}

// Trust vouches for a user.
func (c *Client) Trust(ctx context.Context, req wire.TrustRequest) error {
	return c.do(ctx, http.MethodPost, "/v1/trusted", req, nil)
}

// Untrust stops vouching for a user.
func (c *Client) Untrust(ctx context.Context, id int64) error {
	return c.do(ctx, http.MethodDelete, fmt.Sprintf("/v1/trusted/%d", id), nil, nil)
}

// Bans returns the active bans, and whether trapcat is in trial mode.
func (c *Client) Bans(ctx context.Context) (wire.Bans, error) {
	var out wire.Bans
	err := c.do(ctx, http.MethodGet, "/v1/bans", nil, &out)
	return out, err
}

// Ban bans a user.
func (c *Client) Ban(ctx context.Context, req wire.BanRequest) (wire.BanResult, error) {
	var out wire.BanResult
	err := c.do(ctx, http.MethodPost, "/v1/bans", req, &out)
	return out, err
}

// Unban lifts the ban on ip.
func (c *Client) Unban(ctx context.Context, ip string) error {
	return c.do(ctx, http.MethodDelete, "/v1/bans/"+url.PathEscape(ip), nil, nil)
}

// Players returns who is on the game servers.
func (c *Client) Players(ctx context.Context) (wire.Players, error) {
	var out wire.Players
	err := c.do(ctx, http.MethodGet, "/v1/players", nil, &out)
	var status *statusError
	if errors.As(err, &status) && status.code == http.StatusNotFound {
		return out, nil // an agent before Build 16
	}
	return out, err
}

// Command carries out a command such as "tcban Tom cheating".
func (c *Client) Command(ctx context.Context, line string) (wire.CommandResult, error) {
	var out wire.CommandResult
	err := c.do(ctx, http.MethodPost, "/v1/commands", wire.CommandRequest{Command: line}, &out)
	var status *statusError
	if errors.As(err, &status) && status.code == http.StatusNotFound {
		return out, errors.New("this trapcat has no commands; update it to Build 15 or newer")
	}
	return out, err
}

// statusError is an answer that is not a success.
type statusError struct {
	code int
	text string
}

func (e *statusError) Error() string { return e.text }

func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		data, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base.String()+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	resp, err := c.http.Do(req)
	if err != nil {
		return c.explain(err)
	}
	defer func() { _ = resp.Body.Close() }()
	data := io.LimitReader(resp.Body, maxResponse)

	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return errors.New("trapcat refused the token; check api.token in its config")
	case resp.StatusCode < 200 || resp.StatusCode > 299:
		var e wire.Error
		if json.NewDecoder(data).Decode(&e) == nil && e.Error != "" {
			return &statusError{resp.StatusCode, e.Error}
		}
		return &statusError{resp.StatusCode, fmt.Sprintf("unexpected answer from %s: %s", c.Host(), resp.Status)}
	case out == nil:
		return nil
	}
	if err := json.NewDecoder(data).Decode(out); err != nil {
		return fmt.Errorf("%s does not answer like trapcat: %w", c.Host(), err)
	}
	return nil
}

// explain turns network errors into something an admin can act on.
func (c *Client) explain(err error) error {
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return fmt.Errorf("%s does not answer", c.Host())
	}
	var op *net.OpError
	if errors.As(err, &op) && op.Op == "dial" {
		return fmt.Errorf("cannot reach trapcat at %s; is it running with the API turned on?", c.Host())
	}
	return err
}
