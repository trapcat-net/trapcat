package serverbans

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"
)

// settle is how long a file must be unchanged before it is read, because
// servers empty the file and then write it again.
const settle = time.Second

// file is the ban list that servers scripted in Pawn write themselves.
type file struct {
	path string
	mod  time.Time
	size int64
	read bool
}

func (f *file) String() string { return f.path }

func (f *file) Close() error { return nil }

func (f *file) Read(ctx context.Context) (Result, bool, error) {
	info, err := os.Stat(f.path)
	if err != nil {
		return Result{}, false, err
	}
	if f.read && info.ModTime().Equal(f.mod) && info.Size() == f.size {
		return Result{}, false, nil
	}
	if age := time.Since(info.ModTime()); age >= 0 && age < settle {
		select {
		case <-ctx.Done():
			return Result{}, false, ctx.Err()
		case <-time.After(settle - age):
		}
		if info, err = os.Stat(f.path); err != nil {
			return Result{}, false, err
		}
	}
	data, err := os.ReadFile(f.path)
	if err != nil {
		return Result{}, false, err
	}
	r, err := parseFile(data)
	if err != nil {
		return Result{}, false, fmt.Errorf("%s: %w", f.path, err)
	}
	// If it changes from here on, the next call sees another time or size.
	f.mod, f.size, f.read = info.ModTime(), info.Size(), true
	return r, true, nil
}

// parseFile reads either format: newer servers write JSON, older ones lines.
func parseFile(data []byte) (Result, error) {
	if trimmed := bytes.TrimSpace(data); len(trimmed) > 0 && trimmed[0] == '[' {
		return parseJSON(trimmed)
	}
	return parseLines(data)
}

func parseJSON(data []byte) (Result, error) {
	var list []struct{ Address, Player, Reason, Time string }
	if err := json.Unmarshal(data, &list); err != nil {
		return Result{}, err
	}
	var r Result
	for _, item := range list {
		e, ok := parseTail(item.Reason) // copied from an older server's file
		if !ok {
			e = entry{name: item.Player, reason: item.Reason}
			e.created, _ = time.Parse("2006-01-02T15:04:05-0700", item.Time)
		}
		e.ip = item.Address
		if err := r.add(e.finish()); err != nil {
			return Result{}, err
		}
	}
	return r, nil
}

// parseLines reads lines like
//
//	203.0.113.7 [27/12/26 | 17:54:41] Tom - cheating
func parseLines(data []byte) (Result, error) {
	var r Result
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		ip, rest, _ := strings.Cut(strings.TrimSpace(sc.Text()), " ")
		if ip == "" {
			continue
		}
		e, _ := parseTail(rest)
		e.ip = ip
		if err := r.add(e.finish()); err != nil {
			return Result{}, err
		}
	}
	return r, sc.Err()
}

var tail = regexp.MustCompile(`^\[(\d\d/\d\d/\d\d \| \d\d:\d\d:\d\d)\] (\S+) - (.*)$`)

func parseTail(s string) (entry, bool) {
	m := tail.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return entry{}, false
	}
	e := entry{name: m[2], reason: m[3]}
	e.created, _ = time.ParseInLocation("02/01/06 | 15:04:05", m[1], time.Local)
	return e, true
}

// finish leaves out what servers write when they know nothing.
func (e entry) finish() entry {
	if e.name == "NONE" {
		e.name = ""
	}
	if e.reason == "BANNED" || e.reason == "IP BAN" {
		e.reason = ""
	}
	return e
}
