package validation

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// This file ports the parts of PHP's date handling the date rules use:
// DateTime::createFromFormat and DateTime::format (for date_format and
// comparisons under a date_format), and a strtotime subset (for date and
// the before/after rules).

var (
	monthNames = []string{"january", "february", "march", "april", "may", "june", "july", "august", "september", "october", "november", "december"}
	dayNames   = []string{"sunday", "monday", "tuesday", "wednesday", "thursday", "friday", "saturday"}
)

// parsePHPFormat is DateTime::createFromFormat("!"+format, value, loc):
// fields the format does not set take their Unix epoch values. Out-of-range
// days and times overflow as in PHP (2020-02-30 is 2020-03-01); callers that
// need an exact date compare the result formatted back with the value.
func parsePHPFormat(format, value string, loc *time.Location) (time.Time, bool) {
	year, month, day := 1970, 1, 1
	hour, minute, sec, nsec := 0, 0, 0, 0
	pm, has12h, hasAMPM := false, false, false
	dayOfYear := -1
	var unix *int64
	zone := loc

	i := 0 // position in value
	digits := func(minN, maxN int) (int, bool) {
		j := i
		for j < len(value) && j-i < maxN && value[j] >= '0' && value[j] <= '9' {
			j++
		}
		if j-i < minN {
			return 0, false
		}
		n, err := strconv.Atoi(value[i:j])
		if err != nil {
			return 0, false
		}
		i = j
		return n, true
	}
	word := func() string {
		j := i
		for j < len(value) && (value[j] >= 'a' && value[j] <= 'z' || value[j] >= 'A' && value[j] <= 'Z') {
			j++
		}
		w := value[i:j]
		i = j
		return w
	}

	for f := 0; f < len(format); f++ {
		c := format[f]
		var ok = true
		switch c {
		case 'd', 'j':
			day, ok = digits(1, 2)
		case 'D', 'l':
			w := strings.ToLower(word())
			ok = matchName(w, dayNames) >= 0
		case 'S':
			w := strings.ToLower(word())
			ok = w == "st" || w == "nd" || w == "rd" || w == "th"
		case 'z':
			dayOfYear, ok = digits(1, 3)
		case 'F', 'M':
			m := matchName(strings.ToLower(word()), monthNames)
			ok = m >= 0
			month = m + 1
		case 'm', 'n':
			month, ok = digits(1, 2)
		case 'Y':
			neg := i < len(value) && value[i] == '-'
			if neg {
				i++
			}
			year, ok = digits(1, 4)
			if neg {
				year = -year
			}
		case 'y':
			year, ok = digits(2, 2)
			if year < 70 {
				year += 2000
			} else {
				year += 1900
			}
		case 'a', 'A':
			w := strings.ToLower(word())
			ok = w == "am" || w == "pm"
			pm, hasAMPM = w == "pm", true
		case 'g', 'h':
			hour, ok = digits(1, 2)
			has12h = true
			ok = ok && hour >= 1 && hour <= 12
		case 'G', 'H':
			hour, ok = digits(1, 2)
		case 'i':
			minute, ok = digits(2, 2)
		case 's':
			sec, ok = digits(2, 2)
		case 'u', 'v':
			maxN := 6
			if c == 'v' {
				maxN = 3
			}
			start := i
			var frac int
			frac, ok = digits(1, maxN)
			if ok {
				nsec = frac * pow10(9-(i-start))
			}
		case 'U':
			neg := i < len(value) && value[i] == '-'
			if neg {
				i++
			}
			var n int
			n, ok = digits(1, 19)
			ts := int64(n)
			if neg {
				ts = -ts
			}
			unix = &ts
		case 'e', 'T', 'O', 'P', 'p':
			var z *time.Location
			z, ok = parseZone(value, &i)
			if ok {
				zone = z
			}
		case '#':
			ok = i < len(value) && strings.IndexByte(";:/.,-()", value[i]) >= 0
			i++
		case '?':
			ok = i < len(value)
			i++
		case '*':
			for i < len(value) && strings.IndexByte(" ,;:/.-()", value[i]) < 0 && (value[i] < '0' || value[i] > '9') {
				i++
			}
		case '!', '|':
			// '!' is implied; '|' resets unset fields, which are already at epoch.
		case '+':
			i = len(value)
		case '\\':
			f++
			if f < len(format) {
				ok = i < len(value) && value[i] == format[f]
				i++
			}
		default:
			ok = i < len(value) && value[i] == c
			i++
		}
		if !ok {
			return time.Time{}, false
		}
	}
	if i != len(value) {
		return time.Time{}, false // trailing data
	}
	if unix != nil {
		return time.Unix(*unix, 0).In(zone), true
	}
	if has12h || hasAMPM {
		switch {
		case pm && hour < 12:
			hour += 12
		case !pm && hour == 12 && hasAMPM:
			hour = 0
		}
	}
	if dayOfYear >= 0 {
		month, day = 1, dayOfYear+1
	}
	return time.Date(year, time.Month(month), day, hour, minute, sec, nsec, zone), true
}

func pow10(n int) int {
	p := 1
	for range n {
		p *= 10
	}
	return p
}

// matchName finds a full or three-letter name.
func matchName(w string, names []string) int {
	for i, n := range names {
		if w == n || (len(w) == 3 && strings.HasPrefix(n, w)) || (n == "september" && w == "sept") {
			return i
		}
	}
	return -1
}

var offsetRe = regexp.MustCompile(`^([+-])(\d{2}):?(\d{2})`)

// parseZone reads a timezone: Z, an offset (+02:00, +0200), an
// abbreviation (UTC, GMT) or an identifier (Europe/Paris).
func parseZone(s string, i *int) (*time.Location, bool) {
	rest := s[*i:]
	if strings.HasPrefix(rest, "Z") {
		*i++
		return time.UTC, true
	}
	if m := offsetRe.FindStringSubmatch(rest); m != nil {
		h, _ := strconv.Atoi(m[2])
		mi, _ := strconv.Atoi(m[3])
		off := h*3600 + mi*60
		if m[1] == "-" {
			off = -off
		}
		*i += len(m[0])
		return time.FixedZone(m[0], off), true
	}
	j := 0
	for j < len(rest) && (rest[j] == '/' || rest[j] == '_' || rest[j] >= 'A' && rest[j] <= 'Z' || rest[j] >= 'a' && rest[j] <= 'z') {
		j++
	}
	name := rest[:j]
	switch strings.ToUpper(name) {
	case "UTC", "GMT", "Z":
		*i += j
		return time.UTC, true
	}
	if name == "" {
		return nil, false
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, false
	}
	*i += j
	return loc, true
}

// formatPHP is DateTime::format.
func formatPHP(t time.Time, format string) string {
	var b strings.Builder
	for f := 0; f < len(format); f++ {
		switch c := format[f]; c {
		case 'd':
			fmt.Fprintf(&b, "%02d", t.Day())
		case 'j':
			b.WriteString(strconv.Itoa(t.Day()))
		case 'D':
			b.WriteString(t.Weekday().String()[:3])
		case 'l':
			b.WriteString(t.Weekday().String())
		case 'N':
			wd := int(t.Weekday())
			if wd == 0 {
				wd = 7
			}
			b.WriteString(strconv.Itoa(wd))
		case 'w':
			b.WriteString(strconv.Itoa(int(t.Weekday())))
		case 'z':
			b.WriteString(strconv.Itoa(t.YearDay() - 1))
		case 'S':
			b.WriteString(ordinalSuffix(t.Day()))
		case 'W':
			_, w := t.ISOWeek()
			fmt.Fprintf(&b, "%02d", w)
		case 'F':
			b.WriteString(t.Month().String())
		case 'M':
			b.WriteString(t.Month().String()[:3])
		case 'm':
			fmt.Fprintf(&b, "%02d", int(t.Month()))
		case 'n':
			b.WriteString(strconv.Itoa(int(t.Month())))
		case 't':
			b.WriteString(strconv.Itoa(time.Date(t.Year(), t.Month()+1, 0, 0, 0, 0, 0, t.Location()).Day()))
		case 'L':
			y := t.Year()
			if y%4 == 0 && (y%100 != 0 || y%400 == 0) {
				b.WriteByte('1')
			} else {
				b.WriteByte('0')
			}
		case 'o':
			y, _ := t.ISOWeek()
			b.WriteString(strconv.Itoa(y))
		case 'Y':
			y := t.Year()
			if y < 0 {
				fmt.Fprintf(&b, "-%04d", -y)
			} else {
				fmt.Fprintf(&b, "%04d", y)
			}
		case 'y':
			fmt.Fprintf(&b, "%02d", t.Year()%100)
		case 'a':
			b.WriteString(map[bool]string{true: "pm", false: "am"}[t.Hour() >= 12])
		case 'A':
			b.WriteString(map[bool]string{true: "PM", false: "AM"}[t.Hour() >= 12])
		case 'g':
			b.WriteString(strconv.Itoa(hour12(t)))
		case 'h':
			fmt.Fprintf(&b, "%02d", hour12(t))
		case 'G':
			b.WriteString(strconv.Itoa(t.Hour()))
		case 'H':
			fmt.Fprintf(&b, "%02d", t.Hour())
		case 'i':
			fmt.Fprintf(&b, "%02d", t.Minute())
		case 's':
			fmt.Fprintf(&b, "%02d", t.Second())
		case 'u':
			fmt.Fprintf(&b, "%06d", t.Nanosecond()/1000)
		case 'v':
			fmt.Fprintf(&b, "%03d", t.Nanosecond()/1e6)
		case 'e':
			b.WriteString(zoneName(t))
		case 'T':
			name, _ := t.Zone()
			b.WriteString(name)
		case 'P':
			b.WriteString(t.Format("-07:00"))
		case 'p':
			if _, off := t.Zone(); off == 0 {
				b.WriteByte('Z')
			} else {
				b.WriteString(t.Format("-07:00"))
			}
		case 'O':
			b.WriteString(t.Format("-0700"))
		case 'Z':
			_, off := t.Zone()
			b.WriteString(strconv.Itoa(off))
		case 'U':
			b.WriteString(strconv.FormatInt(t.Unix(), 10))
		case 'c':
			b.WriteString(t.Format("2006-01-02T15:04:05-07:00"))
		case 'r':
			b.WriteString(t.Format("Mon, 02 Jan 2006 15:04:05 -0700"))
		case '\\':
			f++
			if f < len(format) {
				b.WriteByte(format[f])
			}
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

func hour12(t time.Time) int {
	h := t.Hour() % 12
	if h == 0 {
		return 12
	}
	return h
}

func zoneName(t time.Time) string {
	if n := t.Location().String(); n != "Local" && n != "" {
		if _, off := t.Zone(); n == "UTC" || off != 0 || strings.Contains(n, "/") {
			return n
		}
	}
	return t.Format("-07:00")
}

func ordinalSuffix(d int) string {
	if d%100 >= 11 && d%100 <= 13 {
		return "th"
	}
	switch d % 10 {
	case 1:
		return "st"
	case 2:
		return "nd"
	case 3:
		return "rd"
	}
	return "th"
}

// --- strtotime subset ---------------------------------------------------------

// parsedDate is the result of parseDateString.
type parsedDate struct {
	t time.Time
	// hasDate is true when the string named a calendar date, and y/m/d
	// are the components as written (before overflow), for the date rule's
	// checkdate.
	hasDate bool
	y, m, d int
}

var (
	reISO       = regexp.MustCompile(`^(\d{4})-(\d{1,2})-(\d{1,2})`)
	reISOShort  = regexp.MustCompile(`^(\d{2})-(\d{2})-(\d{2})(?:[^\d]|$)`)
	reSlashYMD  = regexp.MustCompile(`^(\d{4})/(\d{1,2})/(\d{1,2})`)
	reUS        = regexp.MustCompile(`^(\d{1,2})/(\d{1,2})/(\d{4}|\d{2})`)
	reDMY       = regexp.MustCompile(`^(\d{1,2})[-.](\d{1,2})[-.](\d{4})`)
	reCompact   = regexp.MustCompile(`^(\d{4})(\d{2})(\d{2})(?:[^\d]|$)`)
	reDayMonth  = regexp.MustCompile(`(?i)^(\d{1,2})(?:st|nd|rd|th)?[ -]([a-z]{3,9})\.?[ -,]*(\d{4})`)
	reMonthDay  = regexp.MustCompile(`(?i)^([a-z]{3,9})\.? (\d{1,2})(?:st|nd|rd|th)?,? (\d{4})`)
	reWeekday   = regexp.MustCompile(`(?i)^(?:mon|tue|wed|thu|fri|sat|sun)[a-z]*,?\s+`)
	reTime      = regexp.MustCompile(`(?i)^[T ]?\s*(\d{1,2}):(\d{2})(?::(\d{2})(?:[.,](\d+))?)?\s*(am|pm)?`)
	reRelative  = regexp.MustCompile(`(?i)^([+-]?\d+)\s*(sec|secs|second|seconds|min|mins|minute|minutes|hour|hours|day|days|week|weeks|fortnight|fortnights|month|months|year|years)\b(\s+ago\b)?`)
	reNextLast  = regexp.MustCompile(`(?i)^(next|last|this)\s+([a-z]+)`)
	reTimestamp = regexp.MustCompile(`^@(-?\d+)`)
)

// parseDateString parses the date strings strtotime and Carbon::parse
// accept for validation: absolute dates (2000-01-31, 01/31/2000,
// 31-01-2000, 20000131, "1 January 2000", "Jan 1, 2000", RFC 2822) with an
// optional time and zone, and relative expressions (now, today, tomorrow,
// yesterday, midnight, noon, "+1 day", "2 weeks ago", "next monday",
// "@1700000000"), combined left to right as strtotime does.
func parseDateString(s string, now time.Time) (parsedDate, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return parsedDate{}, false
	}
	var res parsedDate
	t := now
	timeSet := false
	rest := s
	consumedAny := false
	for {
		rest = strings.TrimLeft(rest, " \t,")
		if rest == "" {
			break
		}
		lower := strings.ToLower(rest)
		matched := true
		switch {
		case reTimestamp.MatchString(rest):
			m := reTimestamp.FindStringSubmatch(rest)
			n, err := strconv.ParseInt(m[1], 10, 64)
			if err != nil {
				return res, false
			}
			t = time.Unix(n, 0).In(now.Location())
			rest = rest[len(m[0]):]
		case reWeekday.MatchString(rest) && !reNextLast.MatchString(rest):
			rest = rest[len(reWeekday.FindString(rest)):]
		case hasWord(lower, "now"):
			rest = rest[3:]
		case hasWord(lower, "today"), hasWord(lower, "midnight"):
			n := len("today")
			if strings.HasPrefix(lower, "midnight") {
				n = len("midnight")
			}
			t = time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
			timeSet = true
			rest = rest[n:]
		case hasWord(lower, "noon"):
			t = time.Date(t.Year(), t.Month(), t.Day(), 12, 0, 0, 0, t.Location())
			timeSet = true
			rest = rest[4:]
		case hasWord(lower, "tomorrow"):
			t = time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, t.Location())
			timeSet = true
			rest = rest[8:]
		case hasWord(lower, "yesterday"):
			t = time.Date(t.Year(), t.Month(), t.Day()-1, 0, 0, 0, 0, t.Location())
			timeSet = true
			rest = rest[9:]
		default:
			matched = false
		}
		if matched {
			consumedAny = true
			continue
		}

		if y, m, d, n, ok := matchAbsoluteDate(rest); ok && !res.hasDate {
			res.hasDate, res.y, res.m, res.d = true, y, m, d
			if m < 1 || m > 12 || d < 1 || d > 31 {
				return res, false
			}
			t = time.Date(y, time.Month(m), d, 0, 0, 0, 0, t.Location())
			if !timeSet {
				timeSet = true
			}
			rest = rest[n:]
			consumedAny = true
			continue
		}
		if m := reTime.FindStringSubmatch(rest); m != nil && (len(m[0]) > 0) {
			h, _ := strconv.Atoi(m[1])
			mi, _ := strconv.Atoi(m[2])
			sec := 0
			if m[3] != "" {
				sec, _ = strconv.Atoi(m[3])
			}
			nsec := 0
			if m[4] != "" {
				frac := m[4]
				if len(frac) > 9 {
					frac = frac[:9]
				}
				f, _ := strconv.Atoi(frac)
				nsec = f * pow10(9-len(frac))
			}
			if ap := strings.ToLower(m[5]); ap != "" {
				if h < 1 || h > 12 {
					return res, false
				}
				if ap == "pm" && h < 12 {
					h += 12
				} else if ap == "am" && h == 12 {
					h = 0
				}
			}
			if h > 24 || mi > 59 || sec > 60 {
				return res, false
			}
			t = time.Date(t.Year(), t.Month(), t.Day(), h, mi, sec, nsec, t.Location())
			timeSet = true
			rest = rest[len(m[0]):]
			if z, n, ok := matchZone(rest); ok {
				t = time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), z)
				rest = rest[n:]
			}
			consumedAny = true
			continue
		}
		if z, n, ok := matchZone(rest); ok && consumedAny {
			t = time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), z)
			rest = rest[n:]
			continue
		}
		if m := reRelative.FindStringSubmatch(rest); m != nil {
			n, _ := strconv.Atoi(m[1])
			if m[3] != "" {
				n = -n
			}
			t = addUnit(t, strings.ToLower(m[2]), n)
			rest = rest[len(m[0]):]
			consumedAny = true
			continue
		}
		if m := reNextLast.FindStringSubmatch(rest); m != nil {
			dir := map[string]int{"next": 1, "last": -1, "this": 0}[strings.ToLower(m[1])]
			unit := strings.ToLower(m[2])
			if wd := matchName(unit, dayNames); wd >= 0 {
				t = time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
				diff := (wd - int(t.Weekday()) + 7) % 7
				switch {
				case dir > 0 && diff == 0:
					diff = 7
				case dir < 0:
					diff = -((int(t.Weekday()) - wd + 7) % 7)
					if diff == 0 {
						diff = -7
					}
				}
				t = t.AddDate(0, 0, diff)
			} else if isUnit(unit) {
				t = addUnit(t, unit, dir)
			} else {
				return res, false
			}
			rest = rest[len(m[0]):]
			consumedAny = true
			continue
		}
		return res, false
	}
	res.t = t
	return res, consumedAny
}

func hasWord(s, w string) bool {
	if !strings.HasPrefix(s, w) {
		return false
	}
	if len(s) == len(w) {
		return true
	}
	c := s[len(w)]
	return c < 'a' || c > 'z'
}

func isUnit(u string) bool {
	switch strings.TrimSuffix(u, "s") {
	case "sec", "second", "min", "minute", "hour", "day", "week", "fortnight", "month", "year":
		return true
	}
	return false
}

func addUnit(t time.Time, unit string, n int) time.Time {
	switch strings.TrimSuffix(unit, "s") {
	case "sec", "second":
		return t.Add(time.Duration(n) * time.Second)
	case "min", "minute":
		return t.Add(time.Duration(n) * time.Minute)
	case "hour":
		return t.Add(time.Duration(n) * time.Hour)
	case "day":
		return t.AddDate(0, 0, n)
	case "week":
		return t.AddDate(0, 0, 7*n)
	case "fortnight":
		return t.AddDate(0, 0, 14*n)
	case "month":
		return t.AddDate(0, n, 0)
	case "year":
		return t.AddDate(n, 0, 0)
	}
	return t
}

// matchAbsoluteDate matches a calendar date at the start of s and returns
// its year, month, day and length.
func matchAbsoluteDate(s string) (y, m, d, n int, ok bool) {
	atoi := func(x string) int { v, _ := strconv.Atoi(x); return v }
	year2 := func(v int) int {
		if v < 70 {
			return v + 2000
		}
		return v + 1900
	}
	switch {
	case reISO.MatchString(s):
		g := reISO.FindStringSubmatch(s)
		return atoi(g[1]), atoi(g[2]), atoi(g[3]), len(g[0]), true
	case reSlashYMD.MatchString(s):
		g := reSlashYMD.FindStringSubmatch(s)
		return atoi(g[1]), atoi(g[2]), atoi(g[3]), len(g[0]), true
	case reCompact.MatchString(s):
		g := reCompact.FindStringSubmatch(s)
		return atoi(g[1]), atoi(g[2]), atoi(g[3]), 8, true
	case reISOShort.MatchString(s):
		g := reISOShort.FindStringSubmatch(s)
		return year2(atoi(g[1])), atoi(g[2]), atoi(g[3]), 8, true
	case reUS.MatchString(s):
		g := reUS.FindStringSubmatch(s)
		yr := atoi(g[3])
		if len(g[3]) == 2 {
			yr = year2(yr)
		}
		return yr, atoi(g[1]), atoi(g[2]), len(g[0]), true
	case reDMY.MatchString(s):
		g := reDMY.FindStringSubmatch(s)
		return atoi(g[3]), atoi(g[2]), atoi(g[1]), len(g[0]), true
	case reDayMonth.MatchString(s):
		g := reDayMonth.FindStringSubmatch(s)
		mo := matchName(strings.ToLower(g[2]), monthNames)
		if mo < 0 {
			return 0, 0, 0, 0, false
		}
		return atoi(g[3]), mo + 1, atoi(g[1]), len(g[0]), true
	case reMonthDay.MatchString(s):
		g := reMonthDay.FindStringSubmatch(s)
		mo := matchName(strings.ToLower(g[1]), monthNames)
		if mo < 0 {
			return 0, 0, 0, 0, false
		}
		return atoi(g[3]), mo + 1, atoi(g[2]), len(g[0]), true
	}
	return 0, 0, 0, 0, false
}

// matchZone matches a zone suffix (Z, +02:00, UTC, GMT, an identifier).
func matchZone(s string) (*time.Location, int, bool) {
	t := strings.TrimLeft(s, " ")
	skipped := len(s) - len(t)
	if t == "" {
		return nil, 0, false
	}
	i := 0
	loc, ok := parseZone(t, &i)
	if !ok || i == 0 {
		return nil, 0, false
	}
	return loc, skipped + i, true
}

// checkDate is PHP's checkdate.
func checkDate(y, m, d int) bool {
	if m < 1 || m > 12 || d < 1 || y < 1 || y > 32767 {
		return false
	}
	return d <= time.Date(y, time.Month(m)+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

// FormatDate formats t with a PHP date format (DateTime::format), as the
// date rules read their arguments.
func FormatDate(t time.Time, format string) string { return formatPHP(t, format) }
