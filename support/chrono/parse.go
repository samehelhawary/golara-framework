package chrono

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"
)

// ErrUnparsable is returned by [Parse] for input in no supported format.
var ErrUnparsable = errors.New("chrono: unrecognized time format")

// layouts tried by Parse, most specific first.
var layouts = []string{
	time.RFC3339Nano,
	time.RFC3339,
	"2006-01-02T15:04:05.999999999",
	"2006-01-02 15:04:05.999999999Z07:00",
	"2006-01-02 15:04:05.999999999",
	"2006-01-02 15:04:05",
	"2006-01-02T15:04",
	"2006-01-02 15:04",
	"2006-01-02",
	time.RFC1123Z,
	time.RFC1123,
	time.RFC850,
	time.RFC822Z,
	time.RFC822,
	time.ANSIC,
	time.UnixDate,
	time.RubyDate,
	"15:04:05",
	"15:04",
}

// Parse reads a time in a common format. Besides RFC 3339 and the usual SQL
// layouts it accepts "now", "today", "tomorrow", "yesterday" (the last three
// at midnight) and "@<unix seconds>". Times without a zone are read in the
// location of the clock in ctx; a bare clock time ("15:04") is placed on
// the current day.
func Parse(ctx context.Context, s string) (time.Time, error) {
	now := Now(ctx)
	loc := now.Location()
	s = strings.TrimSpace(s)
	switch strings.ToLower(s) {
	case "now":
		return now, nil
	case "today":
		return StartOfDay(now), nil
	case "tomorrow":
		return StartOfDay(now.AddDate(0, 0, 1)), nil
	case "yesterday":
		return StartOfDay(now.AddDate(0, 0, -1)), nil
	}
	if rest, ok := strings.CutPrefix(s, "@"); ok {
		sec, err := strconv.ParseInt(rest, 10, 64)
		if err != nil {
			return time.Time{}, ErrUnparsable
		}
		return time.Unix(sec, 0).In(loc), nil
	}
	for _, layout := range layouts {
		t, err := time.ParseInLocation(layout, s, loc)
		if err != nil {
			continue
		}
		if layout == "15:04:05" || layout == "15:04" {
			t = time.Date(now.Year(), now.Month(), now.Day(), t.Hour(), t.Minute(), t.Second(), 0, loc)
		}
		return t, nil
	}
	return time.Time{}, ErrUnparsable
}
