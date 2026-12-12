package validation

import (
	"time"

	"github.com/samehelhawary/golara-framework/support/chrono"
)

func init() {
	registerRule(ruleDef{Name: "date", Fn: ruleDate})
	registerRule(ruleDef{Name: "date_format", Fn: ruleDateFormat, MinArgs: 1, MaxArgs: -1})
	registerRule(ruleDef{Name: "date_equals", Fn: dateRule("="), MinArgs: 1, MaxArgs: 1})
	registerRule(ruleDef{Name: "after", Fn: dateRule(">"), Dependent: true, MinArgs: 1, MaxArgs: 1})
	registerRule(ruleDef{Name: "after_or_equal", Fn: dateRule(">="), Dependent: true, MinArgs: 1, MaxArgs: 1})
	registerRule(ruleDef{Name: "before", Fn: dateRule("<"), Dependent: true, MinArgs: 1, MaxArgs: 1})
	registerRule(ruleDef{Name: "before_or_equal", Fn: dateRule("<="), Dependent: true, MinArgs: 1, MaxArgs: 1})
}

// Source: ValidatesAttributes::validateDate (strtotime + checkdate)
func ruleDate(v *Value, _ *Params) bool {
	if _, ok := v.Value.(time.Time); ok {
		return true
	}
	s, ok := stringOrNumber(v.Value)
	if !ok {
		return false
	}
	pd, ok := parseDateString(s, chrono.Now(v.Context()))
	return ok && pd.hasDate && checkDate(pd.y, pd.m, pd.d)
}

// Source: ValidatesAttributes::validateDateFormat
func ruleDateFormat(v *Value, p *Params) bool {
	s, ok := stringOrNumber(v.Value)
	if !ok {
		return false
	}
	for _, format := range p.Args {
		t, ok := parsePHPFormat(format, s, time.UTC)
		if ok && formatPHP(t, format) == s {
			return true
		}
	}
	return false
}

// dateRule builds the date comparison rules. Source: ValidatesAttributes::compareDates
func dateRule(op string) StringRuleFunc {
	return func(v *Value, p *Params) bool {
		switch v.Value.(type) {
		case time.Time, string:
		default:
			if !isNumeric(v.Value) {
				return false
			}
		}
		now := chrono.Now(v.Context())
		if args, ok := ruleArgsOf(v, v.Attribute, "date_format"); ok && len(args) > 0 {
			return checkDateTimeOrder(v, args[0], v.Value, p.Args[0], op, now)
		}
		date := dateTimestamp(p.Args[0], now)
		if date == nil {
			other, _ := v.Lookup(p.Args[0])
			date = dateTimestamp(other, now)
		}
		return compareTimestamps(dateTimestamp(v.Value, now), date, op)
	}
}

// dateTime is the source's getDateTime (Carbon::parse) for a value.
func dateTime(value any, now time.Time) (time.Time, bool) {
	switch t := value.(type) {
	case time.Time:
		return t, true
	case nil:
		return time.Time{}, false
	}
	s, ok := stringOrNumber(value)
	if !ok {
		return time.Time{}, false
	}
	pd, ok := parseDateString(s, now)
	return pd.t, ok
}

func dateTimestamp(value any, now time.Time) *int64 {
	t, ok := dateTime(value, now)
	if !ok {
		return nil
	}
	ts := t.Unix()
	return &ts
}

// compareTimestamps is the source's compare() on timestamps, including
// PHP's comparison of a number with null (as booleans).
func compareTimestamps(a, b *int64, op string) bool {
	if a == nil || b == nil {
		if op == "=" {
			return a == nil && b == nil // null === null
		}
		av, bv := a != nil && *a != 0, b != nil && *b != 0
		return compareBools(av, bv, op)
	}
	switch op {
	case "<":
		return *a < *b
	case ">":
		return *a > *b
	case "<=":
		return *a <= *b
	case ">=":
		return *a >= *b
	}
	return *a == *b
}

func compareBools(a, b bool, op string) bool {
	ai, bi := 0, 0
	if a {
		ai = 1
	}
	if b {
		bi = 1
	}
	switch op {
	case "<":
		return ai < bi
	case ">":
		return ai > bi
	case "<=":
		return ai <= bi
	case ">=":
		return ai >= bi
	}
	return ai == bi
}

// Source: ValidatesAttributes::checkDateTimeOrder
func checkDateTimeOrder(v *Value, format string, first any, second, op string, now time.Time) bool {
	firstDate, ok1 := dateWithOptionalFormat(format, first, now)
	format2 := format
	if args, ok := ruleArgsOf(v, second, "date_format"); ok && len(args) > 0 {
		format2 = args[0]
	}
	secondDate, ok2 := dateWithOptionalFormat(format2, second, now)
	if !ok2 {
		other, _ := v.Lookup(second)
		if other == nil {
			return true
		}
		secondDate, ok2 = dateWithOptionalFormat(format2, other, now)
	}
	if !ok1 || !ok2 {
		return false
	}
	switch op {
	case "<":
		return firstDate.Before(secondDate)
	case ">":
		return firstDate.After(secondDate)
	case "<=":
		return !firstDate.After(secondDate)
	case ">=":
		return !firstDate.Before(secondDate)
	}
	return firstDate.Equal(secondDate)
}

// Source: ValidatesAttributes::getDateTimeWithOptionalFormat
func dateWithOptionalFormat(format string, value any, now time.Time) (time.Time, bool) {
	if s, ok := stringOrNumber(value); ok {
		if t, ok := parsePHPFormat(format, s, now.Location()); ok {
			return t, true
		}
	}
	return dateTime(value, now)
}
