package console

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// MaxBan is the longest ban with an end, 100 years. The API has the same limit.
const MaxBan = 100 * 365 * 24 * time.Hour

// ErrTooLong is returned for more than MaxBan: such an end cannot be stored.
var ErrTooLong = errors.New("duration is too long")

// ParseDuration is time.ParseDuration plus a "d" suffix for days, so "7d"
// and "36h" both work.
func ParseDuration(s string) (time.Duration, error) {
	invalid := fmt.Errorf("invalid duration %q (use e.g. 30m, 12h or 7d)", s)
	if days, ok := strings.CutSuffix(s, "d"); ok {
		n, err := strconv.Atoi(days)
		if err != nil || n <= 0 {
			return 0, invalid
		}
		if n > int(MaxBan/(24*time.Hour)) {
			return 0, ErrTooLong
		}
		return time.Duration(n) * 24 * time.Hour, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		return 0, invalid
	}
	if d > MaxBan {
		return 0, ErrTooLong
	}
	return d, nil
}

// span writes a duration for people: "7 days", "1 hour 30 minutes". Less
// than a minute counts as one.
func span(d time.Duration) string {
	minutes := int64((d + time.Minute - 1) / time.Minute)
	parts := []string{}
	for _, u := range []struct {
		n    int64
		name string
	}{{minutes / (24 * 60), "day"}, {minutes / 60 % 24, "hour"}, {minutes % 60, "minute"}} {
		switch {
		case u.n == 1:
			parts = append(parts, "1 "+u.name)
		case u.n > 1:
			parts = append(parts, fmt.Sprintf("%d %ss", u.n, u.name))
		}
	}
	return strings.Join(parts, " ")
}
