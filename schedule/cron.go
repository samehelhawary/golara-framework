package schedule

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Cron is a parsed five-field cron expression: minute, hour, day of month,
// month and day of week, with the syntax of the source framework's cron
// library (dragonmantank/cron-expression): lists, ranges, steps
// ("*/5", "1-23/2", "5/15"), month and weekday names, "?", 7 for Sunday,
// L (last day of month, or "5L" the last Friday), W ("15W", the weekday
// nearest the 15th; "LW", the last weekday), "#" ("1#2", the second
// Monday) and the @yearly, @annually, @monthly, @weekly, @daily,
// @midnight and @hourly aliases. When both the day of month and the day
// of week are restricted, a day matches either, as in cron.
type Cron struct {
	expr    string
	minutes [60]bool
	hours   [24]bool
	months  [13]bool
	dom     dayField
	dow     dayField
}

// dayField is a day-of-month or day-of-week field: plain values plus the
// special L, W and # forms.
type dayField struct {
	any     bool // "*" or "?"
	values  [32]bool
	last    bool  // L: last day of month (dom)
	lastW   bool  // LW (dom)
	nearW   []int // nW: weekday nearest day n (dom)
	lastDow []int // nL: last weekday n of the month (dow)
	nth     [][2]int
}

var aliases = map[string]string{
	"@yearly":   "0 0 1 1 *",
	"@annually": "0 0 1 1 *",
	"@monthly":  "0 0 1 * *",
	"@weekly":   "0 0 * * 0",
	"@daily":    "0 0 * * *",
	"@midnight": "0 0 * * *",
	"@hourly":   "0 * * * *",
}

var monthNames = map[string]int{
	"JAN": 1, "FEB": 2, "MAR": 3, "APR": 4, "MAY": 5, "JUN": 6,
	"JUL": 7, "AUG": 8, "SEP": 9, "OCT": 10, "NOV": 11, "DEC": 12,
}

var dayNames = map[string]int{"SUN": 0, "MON": 1, "TUE": 2, "WED": 3, "THU": 4, "FRI": 5, "SAT": 6}

var cronCache sync.Map // expression → *Cron

// ParseCron parses a cron expression. Parsed expressions are cached.
func ParseCron(expr string) (*Cron, error) {
	if c, ok := cronCache.Load(expr); ok {
		return c.(*Cron), nil
	}
	c, err := parseCron(expr)
	if err != nil {
		return nil, err
	}
	cronCache.Store(expr, c)
	return c, nil
}

func parseCron(expr string) (*Cron, error) {
	src := strings.TrimSpace(expr)
	if a, ok := aliases[strings.ToLower(src)]; ok {
		src = a
	}
	parts := strings.Fields(src)
	if len(parts) != 5 {
		return nil, fmt.Errorf("schedule: %q is not a valid CRON expression", expr)
	}
	c := &Cron{expr: expr}
	if err := parseSimple(parts[0], 0, 59, nil, c.minutes[:]); err != nil {
		return nil, invalid(expr, err)
	}
	if err := parseSimple(parts[1], 0, 23, nil, c.hours[:]); err != nil {
		return nil, invalid(expr, err)
	}
	if err := parseSimple(parts[3], 1, 12, monthNames, c.months[:]); err != nil {
		return nil, invalid(expr, err)
	}
	var err error
	if c.dom, err = parseDom(parts[2]); err != nil {
		return nil, invalid(expr, err)
	}
	if c.dow, err = parseDow(parts[4]); err != nil {
		return nil, invalid(expr, err)
	}
	return c, nil
}

func invalid(expr string, err error) error {
	return fmt.Errorf("schedule: %q is not a valid CRON expression: %w", expr, err)
}

// parseSimple fills set for a list of values, ranges and steps.
func parseSimple(field string, lo, hi int, names map[string]int, set []bool) error {
	for part := range strings.SplitSeq(field, ",") {
		if part == "" {
			return errors.New("empty list item")
		}
		start, end, step, err := parseRange(part, lo, hi, names)
		if err != nil {
			return err
		}
		for v := start; v <= end; v += step {
			set[v] = true
		}
	}
	return nil
}

// parseRange reads "*", "n", "a-b", with an optional "/step".
func parseRange(part string, lo, hi int, names map[string]int) (start, end, step int, err error) {
	step = 1
	rng := part
	if before, after, ok := strings.Cut(part, "/"); ok {
		rng = before
		if step, err = strconv.Atoi(after); err != nil || step < 1 {
			return 0, 0, 0, fmt.Errorf("invalid step %q", part)
		}
	}
	switch {
	case rng == "*" || rng == "?":
		return lo, hi, step, nil
	case strings.Contains(rng, "-"):
		a, b, _ := strings.Cut(rng, "-")
		if start, err = value(a, lo, hi, names); err != nil {
			return 0, 0, 0, err
		}
		if end, err = value(b, lo, hi, names); err != nil {
			return 0, 0, 0, err
		}
		if start > end {
			return 0, 0, 0, fmt.Errorf("invalid range %q", rng)
		}
		return start, end, step, nil
	default:
		if start, err = value(rng, lo, hi, names); err != nil {
			return 0, 0, 0, err
		}
		end = start
		if strings.Contains(part, "/") {
			end = hi // "5/15": from 5 to the end, every 15
		}
		return start, end, step, nil
	}
}

func value(s string, lo, hi int, names map[string]int) (int, error) {
	if v, ok := names[strings.ToUpper(s)]; ok {
		return v, nil
	}
	v, err := strconv.Atoi(s)
	if err != nil || v < lo || v > hi {
		return 0, fmt.Errorf("invalid value %q", s)
	}
	return v, nil
}

func parseDom(field string) (dayField, error) {
	var f dayField
	if field == "*" || field == "?" {
		f.any = true
		return f, nil
	}
	for part := range strings.SplitSeq(field, ",") {
		switch {
		case part == "L":
			f.last = true
		case part == "LW":
			f.lastW = true
		case strings.HasSuffix(part, "W"):
			n, err := value(strings.TrimSuffix(part, "W"), 1, 31, nil)
			if err != nil {
				return f, err
			}
			f.nearW = append(f.nearW, n)
		default:
			if err := parseSimple(part, 1, 31, nil, f.values[:]); err != nil {
				return f, err
			}
		}
	}
	return f, nil
}

func parseDow(field string) (dayField, error) {
	var f dayField
	if field == "*" || field == "?" {
		f.any = true
		return f, nil
	}
	set := make([]bool, 8)
	for part := range strings.SplitSeq(field, ",") {
		switch {
		case strings.Contains(part, "#"):
			a, b, _ := strings.Cut(part, "#")
			d, err := value(a, 0, 7, dayNames)
			if err != nil {
				return f, err
			}
			n, err := strconv.Atoi(b)
			if err != nil || n < 1 || n > 5 {
				return f, fmt.Errorf("invalid nth weekday %q", part)
			}
			f.nth = append(f.nth, [2]int{d % 7, n})
		case strings.HasSuffix(part, "L") && len(part) > 1:
			d, err := value(strings.TrimSuffix(part, "L"), 0, 7, dayNames)
			if err != nil {
				return f, err
			}
			f.lastDow = append(f.lastDow, d%7)
		default:
			if err := parseSimple(part, 0, 7, dayNames, set); err != nil {
				return f, err
			}
		}
	}
	for d, ok := range set {
		if ok {
			f.values[d%7] = true
		}
	}
	return f, nil
}

// String returns the expression as given.
func (c *Cron) String() string { return c.expr }

// Matches reports whether t, read in its own location, is due to the
// minute.
func (c *Cron) Matches(t time.Time) bool {
	return c.minutes[t.Minute()] && c.hours[t.Hour()] && c.dayMatches(t)
}

func (c *Cron) dayMatches(t time.Time) bool {
	if !c.months[t.Month()] {
		return false
	}
	switch {
	case c.dom.any && c.dow.any:
		return true
	case c.dom.any:
		return c.dowMatches(t)
	case c.dow.any:
		return c.domMatches(t)
	default:
		return c.domMatches(t) || c.dowMatches(t)
	}
}

func lastDay(t time.Time) int {
	return time.Date(t.Year(), t.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

func (c *Cron) domMatches(t time.Time) bool {
	d := t.Day()
	f := &c.dom
	if f.values[d] || f.last && d == lastDay(t) {
		return true
	}
	if f.lastW && d == nearestWeekday(t, lastDay(t)) {
		return true
	}
	for _, n := range f.nearW {
		if n <= lastDay(t) && d == nearestWeekday(t, n) {
			return true
		}
	}
	return false
}

// nearestWeekday is the weekday nearest day n of t's month, staying in
// the month.
func nearestWeekday(t time.Time, n int) int {
	day := time.Date(t.Year(), t.Month(), n, 12, 0, 0, 0, time.UTC)
	switch day.Weekday() {
	case time.Saturday:
		if n == 1 {
			return 3
		}
		return n - 1
	case time.Sunday:
		if n == lastDay(t) {
			return n - 2
		}
		return n + 1
	}
	return n
}

func (c *Cron) dowMatches(t time.Time) bool {
	wd := int(t.Weekday())
	f := &c.dow
	if f.values[wd] {
		return true
	}
	for _, d := range f.lastDow {
		if wd == d && t.Day()+7 > lastDay(t) {
			return true
		}
	}
	for _, nth := range f.nth {
		if wd == nth[0] && (t.Day()-1)/7+1 == nth[1] {
			return true
		}
	}
	return false
}

// maxSearch bounds Next: an expression that never matches (the 30th of
// February) gives the zero time.
const maxSearch = 5 * 366 * 24 * 60

// Next returns the first time at or after t (after t's minute unless
// allowCurrent) that matches, in t's location, truncated to the minute.
// It returns the zero time when nothing matches within five years.
func (c *Cron) Next(t time.Time, allowCurrent bool) time.Time {
	loc := t.Location()
	cur := t.Truncate(time.Minute)
	if !allowCurrent {
		cur = cur.Add(time.Minute)
	}
	for range maxSearch {
		if !c.months[cur.Month()] {
			cur = advance(cur, time.Date(cur.Year(), cur.Month()+1, 1, 0, 0, 0, 0, loc))
			continue
		}
		if !c.dayMatches(cur) {
			cur = advance(cur, time.Date(cur.Year(), cur.Month(), cur.Day()+1, 0, 0, 0, 0, loc))
			continue
		}
		if !c.hours[cur.Hour()] {
			cur = advance(cur, time.Date(cur.Year(), cur.Month(), cur.Day(), cur.Hour()+1, 0, 0, 0, loc))
			continue
		}
		if !c.minutes[cur.Minute()] {
			cur = cur.Add(time.Minute)
			continue
		}
		return cur
	}
	return time.Time{}
}

// advance moves to next, or one minute on when a time-zone transition
// would not move forward.
func advance(cur, next time.Time) time.Time {
	if !next.After(cur) {
		return cur.Add(time.Minute)
	}
	return next
}
