package chrono

import (
	"context"
	"strconv"
	"strings"
	"time"
)

// HumanOption changes how [DiffForHumans] and [Humanize] render.
type HumanOption func(*humanConfig)

type humanConfig struct {
	short    bool
	absolute bool
	parts    int
}

// Short uses abbreviated units: "3h" instead of "3 hours".
func Short() HumanOption { return func(c *humanConfig) { c.short = true } }

// Absolute drops the "ago"/"from now"/"before"/"after" suffix.
func Absolute() HumanOption { return func(c *humanConfig) { c.absolute = true } }

// Parts shows up to n units, largest first: "1 hour 5 minutes". The default
// is one.
func Parts(n int) HumanOption { return func(c *humanConfig) { c.parts = max(n, 1) } }

var (
	longUnits  = [...]string{"year", "month", "week", "day", "hour", "minute", "second"}
	shortUnits = [...]string{"yr", "mo", "w", "d", "h", "m", "s"}
)

// DiffForHumans describes t relative to other, for example "3 hours before"
// when t is three hours earlier than other.
func DiffForHumans(t, other time.Time, opts ...HumanOption) string {
	return humanize(t, other, "before", "after", opts)
}

// Humanize describes t relative to the current time of the clock in ctx, for
// example "3 hours ago" or "2 days from now".
func Humanize(ctx context.Context, t time.Time, opts ...HumanOption) string {
	return humanize(t, Now(ctx), "ago", "from now", opts)
}

func humanize(t, other time.Time, past, future string, opts []HumanOption) string {
	cfg := humanConfig{parts: 1}
	for _, o := range opts {
		o(&cfg)
	}
	earlier, later, suffix := t, other, past
	if t.After(other) {
		earlier, later, suffix = other, t, future
	}
	counts := breakdown(earlier, later)
	var b strings.Builder
	shown := 0
	for i, n := range counts {
		if n == 0 || shown == cfg.parts {
			continue
		}
		writeUnit(&b, n, i, cfg.short)
		shown++
	}
	if shown == 0 {
		writeUnit(&b, 0, len(counts)-1, cfg.short)
	}
	if !cfg.absolute {
		b.WriteByte(' ')
		b.WriteString(suffix)
	}
	return b.String()
}

func writeUnit(b *strings.Builder, n, unit int, short bool) {
	if b.Len() > 0 {
		b.WriteByte(' ')
	}
	b.WriteString(strconv.Itoa(n))
	if short {
		b.WriteString(shortUnits[unit])
		if n != 1 && (unit == 0 || unit == 1) {
			b.WriteByte('s')
		}
		return
	}
	b.WriteByte(' ')
	b.WriteString(longUnits[unit])
	if n != 1 {
		b.WriteByte('s')
	}
}

// breakdown splits the span from a to b (a <= b) into calendar years and
// months (clamping month ends, so January 31st to March 1st is one month and
// one day), then weeks, days, hours, minutes and seconds.
func breakdown(a, b time.Time) [7]int {
	b = b.In(a.Location())
	years := b.Year() - a.Year()
	for years > 0 && AddYearsNoOverflow(a, years).After(b) {
		years--
	}
	a = AddYearsNoOverflow(a, years)
	months := (b.Year()-a.Year())*12 + int(b.Month()-a.Month())
	for months > 0 && AddMonthsNoOverflow(a, months).After(b) {
		months--
	}
	a = AddMonthsNoOverflow(a, months)
	rem := b.Sub(a)
	days := int(rem / (24 * time.Hour))
	rem -= time.Duration(days) * 24 * time.Hour
	return [7]int{
		years, months, days / 7, days % 7,
		int(rem / time.Hour), int(rem % time.Hour / time.Minute), int(rem % time.Minute / time.Second),
	}
}

// RuntimeForHumans renders an elapsed duration the way console output does:
// "12.34ms" up to one second, otherwise short units such as "1m 5s".
func RuntimeForHumans(d time.Duration) string {
	ms := float64(d) / float64(time.Millisecond)
	if ms <= 1000 {
		return strconv.FormatFloat(ms, 'f', 2, 64) + "ms"
	}
	parts := [...]struct {
		unit time.Duration
		name string
	}{{24 * time.Hour, "d"}, {time.Hour, "h"}, {time.Minute, "m"}, {time.Second, "s"}}
	var b strings.Builder
	for _, p := range parts {
		n := d / p.unit
		if n == 0 {
			continue
		}
		d -= n * p.unit
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(strconv.FormatInt(int64(n), 10))
		b.WriteString(p.name)
	}
	return b.String()
}

// SecondsUntil returns the whole seconds from now until t, never negative.
func SecondsUntil(ctx context.Context, t time.Time) int {
	return max(0, int(t.Unix()-Now(ctx).Unix()))
}

// AvailableAt returns the current time plus delay.
func AvailableAt(ctx context.Context, delay time.Duration) time.Time {
	return Now(ctx).Add(delay)
}
