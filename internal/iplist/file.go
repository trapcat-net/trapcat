package iplist

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"
)

// MaxDownload is the largest list trapcat accepts from one URL.
const MaxDownload = 64 << 20 // 64 MiB

// LoadFile parses the list stored at path.
func LoadFile(path string) (*Set, Stats, error) {
	f, err := os.Open(path) //nolint:gosec // G304: list paths come from the admin's config
	if err != nil {
		return nil, Stats{}, err
	}
	defer func() { _ = f.Close() }()
	s, st, err := Parse(f)
	if err != nil {
		return nil, st, fmt.Errorf("%s: %w", path, err)
	}
	return s, st, nil
}

// Fetch downloads every URL, checks that together they contain at least
// one valid entry, and then replaces the file at path in one step. If
// anything fails, the existing file is left untouched, so a broken
// download never removes a working list.
func Fetch(ctx context.Context, client *http.Client, userAgent string, urls []string, path string) (Stats, error) {
	if len(urls) == 0 {
		return Stats{}, errors.New("no URLs to download")
	}
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "# Downloaded by trapcat on %s\n", time.Now().UTC().Format(time.RFC3339))
	for _, u := range urls {
		body, err := download(ctx, client, userAgent, u)
		if err != nil {
			return Stats{}, err
		}
		fmt.Fprintf(&buf, "# source: %s\n", u)
		buf.Write(body)
		if len(body) > 0 && body[len(body)-1] != '\n' {
			buf.WriteByte('\n')
		}
	}

	_, st, err := Parse(bytes.NewReader(buf.Bytes()))
	if err != nil {
		return st, err
	}
	if st.Entries == 0 {
		return st, errors.New("downloaded lists contain no IP addresses; keeping the old file")
	}
	if err := writeAtomic(path, buf.Bytes()); err != nil {
		return st, err
	}
	return st, nil
}

func download(ctx context.Context, client *http.Client, userAgent, rawURL string) ([]byte, error) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return nil, fmt.Errorf("%s: only https:// URLs are allowed", rawURL)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	secure := *client
	secure.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" {
			return errors.New("it leads to an address without https")
		}
		if len(via) >= 5 {
			return errors.New("too many redirects")
		}
		return nil
	}
	resp, err := secure.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", rawURL, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download %s: %s", rawURL, resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxDownload+1))
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", rawURL, err)
	}
	if len(body) > MaxDownload {
		return nil, fmt.Errorf("download %s: larger than %d MiB", rawURL, MaxDownload>>20)
	}
	return body, nil
}

// writeAtomic writes data to a temporary file next to path and renames
// it into place, so readers never see a half-written list.
func writeAtomic(path string, data []byte) (err error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = os.Remove(tmp.Name())
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
