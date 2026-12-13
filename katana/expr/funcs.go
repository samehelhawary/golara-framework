package expr

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/samehelhawary/golara-framework/katana"
	"github.com/samehelhawary/golara-framework/support/chrono"
	"github.com/samehelhawary/golara-framework/support/str"
)

// ErrFuncShape is returned by [FuncOf] for a function of a shape it does
// not adapt.
var ErrFuncShape = errors.New("expr: unsupported function type")

// FuncOf adapts fn to a [Func]. fn must have one of these types (checked
// with a type switch, without reflection):
//
//	Func, func(context.Context, []any) (any, error)
//	func(context.Context, ...any) (any, error)
//	func(...any) any, func(...any) (any, error)
//	func() any, func() (any, error)
//	func(any) any, func(any) (any, error), func(any) string, func(any) bool
//	func(string) string, func(string) (string, error), func(string) bool
//
// Fixed-arity functions are called with exactly that many arguments; a
// string parameter receives the argument converted with [ToString].
func FuncOf(fn any) (Func, error) {
	switch f := fn.(type) {
	case Func:
		return f, nil
	case func(context.Context, []any) (any, error):
		return f, nil
	case func(context.Context, ...any) (any, error):
		return func(ctx context.Context, args []any) (any, error) { return f(ctx, args...) }, nil
	case func(...any) any:
		return func(_ context.Context, args []any) (any, error) { return f(args...), nil }, nil
	case func(...any) (any, error):
		return func(_ context.Context, args []any) (any, error) { return f(args...) }, nil
	case func() any:
		return func(_ context.Context, args []any) (any, error) {
			if err := arity(args, 0); err != nil {
				return nil, err
			}
			return f(), nil
		}, nil
	case func() (any, error):
		return func(_ context.Context, args []any) (any, error) {
			if err := arity(args, 0); err != nil {
				return nil, err
			}
			return f()
		}, nil
	case func(any) any:
		return one(func(a any) (any, error) { return f(a), nil }), nil
	case func(any) (any, error):
		return one(f), nil
	case func(any) string:
		return one(func(a any) (any, error) { return f(a), nil }), nil
	case func(any) bool:
		return one(func(a any) (any, error) { return f(a), nil }), nil
	case func(string) string:
		return one(func(a any) (any, error) { return f(ToString(a)), nil }), nil
	case func(string) (string, error):
		return one(func(a any) (any, error) { return f(ToString(a)) }), nil
	case func(string) bool:
		return one(func(a any) (any, error) { return f(ToString(a)), nil }), nil
	case nil:
		return nil, errorf(ErrFuncShape, "nil")
	}
	return nil, errorf(ErrFuncShape, "%T", fn)
}

// Funcs adapts every function of m with [FuncOf].
func Funcs(m map[string]any) (map[string]Func, error) {
	out := make(map[string]Func, len(m))
	for _, name := range slices.Sorted(maps.Keys(m)) {
		f, err := FuncOf(m[name])
		if err != nil {
			return nil, fmt.Errorf("function %s: %w", name, err)
		}
		out[name] = f
	}
	return out, nil
}

func one(f func(any) (any, error)) Func {
	return func(_ context.Context, args []any) (any, error) {
		if err := arity(args, 1); err != nil {
			return nil, err
		}
		return f(args[0])
	}
}

func arity(args []any, n int) error {
	if len(args) != n {
		return errorf(ErrType, "takes %d argument(s), got %d", n, len(args))
	}
	return nil
}

func arityRange(args []any, least, most int) error {
	if len(args) < least || len(args) > most {
		if least == most {
			return arity(args, least)
		}
		return errorf(ErrType, "takes %d to %d arguments, got %d", least, most, len(args))
	}
	return nil
}

// Builtins returns the names of the built-in functions. isset, empty and
// default are special forms: their first argument may be undefined, and
// an [Env] cannot replace them. An Env's function of another built-in
// name replaces the built-in.
func Builtins() []string {
	names := slices.Collect(maps.Keys(builtins))
	names = append(names, "isset", "empty", "default")
	slices.Sort(names)
	return names
}

// Builtin returns the built-in function name (not the special forms).
func Builtin(name string) (Func, bool) {
	f, ok := builtins[name]
	return f, ok
}

// IsSpecialForm reports whether name is isset, empty or default.
func IsSpecialForm(name string) bool {
	return name == "isset" || name == "empty" || name == "default"
}

var builtins map[string]Func

func init() {
	builtins = map[string]Func{
		"len":           fnLen,
		"count":         fnLen,
		"upper":         strFunc(strings.ToUpper),
		"lower":         strFunc(strings.ToLower),
		"ucfirst":       strFunc(str.Ucfirst),
		"lcfirst":       strFunc(str.Lcfirst),
		"trim":          fnTrim,
		"e":             fnEscape,
		"json":          fnJSON,
		"date":          fnDate,
		"now":           fnNow,
		"number_format": fnNumberFormat,
		"str_limit":     fnLimit,
		"replace":       fnReplace,
		"contains":      strPred(strings.Contains),
		"starts_with":   strPred(strings.HasPrefix),
		"ends_with":     strPred(strings.HasSuffix),
		"implode":       fnJoin,
		"join":          fnJoin,
		"in_array":      fnInArray,
		"round":         fnRound,
		"abs":           fnAbs,
		"min":           fnMinMax(-1),
		"max":           fnMinMax(1),
		"int":           fnInt,
		"float":         fnFloat,
		"str":           fnStr,
	}
}

func strFunc(f func(string) string) Func {
	return func(_ context.Context, args []any) (any, error) {
		if err := arity(args, 1); err != nil {
			return nil, err
		}
		return f(ToString(args[0])), nil
	}
}

func strPred(f func(s, sub string) bool) Func {
	return func(_ context.Context, args []any) (any, error) {
		if err := arity(args, 2); err != nil {
			return nil, err
		}
		return f(ToString(args[0]), ToString(args[1])), nil
	}
}

func fnLen(_ context.Context, args []any) (any, error) {
	if err := arity(args, 1); err != nil {
		return nil, err
	}
	n, ok := Len(args[0])
	if !ok {
		return nil, errorf(ErrType, "%s has no length", kind(args[0]))
	}
	return n, nil
}

func fnTrim(_ context.Context, args []any) (any, error) {
	if err := arityRange(args, 1, 2); err != nil {
		return nil, err
	}
	if len(args) == 2 {
		return strings.Trim(ToString(args[0]), ToString(args[1])), nil
	}
	return strings.TrimSpace(ToString(args[0])), nil
}

// fnEscape is e(): the text escaped as an echo escapes it, as trusted
// HTML (so it is not escaped twice). HTML values are kept.
func fnEscape(_ context.Context, args []any) (any, error) {
	if err := arity(args, 1); err != nil {
		return nil, err
	}
	switch x := args[0].(type) {
	case katana.HTML:
		return x, nil
	case katana.Htmlable:
		return x.ToHTML(), nil
	}
	return katana.HTML(katana.EscapeString(ToString(args[0]))), nil
}

// fnJSON is json(v): v encoded as the source framework's json_encode
// does by default (slashes escaped, no HTML escaping), as a string.
func fnJSON(ctx context.Context, args []any) (any, error) {
	if err := arity(args, 1); err != nil {
		return nil, err
	}
	w := katana.NewWriter(ctx)
	katana.JSON(w, args[0], katana.JSONFlag(0))
	if err := w.Err(); err != nil {
		return nil, err
	}
	return w.String(), nil
}

func fnNow(ctx context.Context, args []any) (any, error) {
	if err := arity(args, 0); err != nil {
		return nil, err
	}
	return chrono.Now(ctx), nil
}

// fnDate is date(format[, t]): t (a time, Unix seconds, or text in
// RFC 3339, "2006-01-02 15:04:05" or "2006-01-02" form; now when
// omitted) formatted with the source framework's date format letters.
func fnDate(ctx context.Context, args []any) (any, error) {
	if err := arityRange(args, 1, 2); err != nil {
		return nil, err
	}
	t := chrono.Now(ctx)
	if len(args) == 2 {
		var err error
		if t, err = toTime(args[1]); err != nil {
			return nil, err
		}
	}
	return FormatDate(t, ToString(args[0])), nil
}

func toTime(v any) (time.Time, error) {
	switch x := v.(type) {
	case time.Time:
		return x, nil
	case *time.Time:
		if x != nil {
			return *x, nil
		}
	}
	if n, ok := toNum(v); ok {
		if n.isFloat {
			sec, frac := math.Modf(n.f)
			return time.Unix(int64(sec), int64(frac*1e9)), nil
		}
		return time.Unix(n.i, 0), nil
	}
	if s, ok := textOf(v); ok {
		for _, layout := range []string{time.RFC3339Nano, katana.DateTimeLayout, time.DateOnly} {
			if t, err := time.Parse(layout, strings.TrimSpace(s)); err == nil {
				return t, nil
			}
		}
		return time.Time{}, errorf(ErrType, "cannot read %q as a time", s)
	}
	return time.Time{}, errorf(ErrType, "%s is not a time", kind(v))
}

// fnNumberFormat is number_format(n[, decimals[, point[, thousands]]]),
// rounding half away from zero as the source framework does.
func fnNumberFormat(_ context.Context, args []any) (any, error) {
	if err := arityRange(args, 1, 4); err != nil {
		return nil, err
	}
	f, ok := ToFloat(args[0])
	if !ok {
		return nil, errorf(ErrType, "%s is not a number", kind(args[0]))
	}
	decimals := 0
	if len(args) > 1 {
		if decimals, ok = ToInt(args[1]); !ok || decimals < 0 {
			return nil, errorf(ErrType, "decimals must be a non-negative integer")
		}
	}
	point, sep := ".", ","
	if len(args) > 2 {
		point = ToString(args[2])
	}
	if len(args) > 3 {
		sep = ToString(args[3])
	}
	return NumberFormat(f, decimals, point, sep), nil
}

// NumberFormat formats f with decimals digits after point and groups of
// three digits separated by sep, rounding half away from zero (the
// source framework's number_format).
func NumberFormat(f float64, decimals int, point, sep string) string {
	decimals = min(decimals, 15)
	p := math.Pow(10, float64(decimals))
	f = math.Round(f*p) / p
	s := strconv.FormatFloat(math.Abs(f), 'f', decimals, 64)
	intPart, frac, _ := strings.Cut(s, ".")
	var b strings.Builder
	if f < 0 && strings.Trim(s, "0.") != "" {
		b.WriteByte('-')
	}
	for i, c := range intPart {
		if i > 0 && (len(intPart)-i)%3 == 0 {
			b.WriteString(sep)
		}
		b.WriteRune(c)
	}
	if decimals > 0 {
		b.WriteString(point)
		b.WriteString(frac)
	}
	return b.String()
}

func fnLimit(_ context.Context, args []any) (any, error) {
	if err := arityRange(args, 1, 3); err != nil {
		return nil, err
	}
	limit := 100
	if len(args) > 1 {
		var ok bool
		if limit, ok = ToInt(args[1]); !ok {
			return nil, errorf(ErrType, "the limit must be an integer")
		}
	}
	if len(args) > 2 {
		return str.Limit(ToString(args[0]), limit, ToString(args[2])), nil
	}
	return str.Limit(ToString(args[0]), limit), nil
}

func fnReplace(_ context.Context, args []any) (any, error) {
	if err := arity(args, 3); err != nil {
		return nil, err
	}
	return strings.ReplaceAll(ToString(args[0]), ToString(args[1]), ToString(args[2])), nil
}

// fnJoin is implode(sep, list) and join(list, sep): the elements' text
// joined by sep (", " by default); the order of the two is free.
func fnJoin(_ context.Context, args []any) (any, error) {
	if err := arityRange(args, 1, 2); err != nil {
		return nil, err
	}
	list, sep := args[0], ", "
	if len(args) == 2 {
		if isList(args[0]) || isMapValue(args[0]) {
			sep = ToString(args[1])
		} else {
			list, sep = args[1], ToString(args[0])
		}
	}
	var parts []string
	if err := Iterate(list, func(_, v any) error {
		parts = append(parts, ToString(v))
		return nil
	}); err != nil {
		return nil, err
	}
	return strings.Join(parts, sep), nil
}

func isMapValue(v any) bool {
	switch v.(type) {
	case map[string]any, map[string]string, map[string]int, map[string]float64, map[string]bool:
		return true
	}
	return false
}

var errFound = errors.New("found")

func fnInArray(_ context.Context, args []any) (any, error) {
	if err := arity(args, 2); err != nil {
		return nil, err
	}
	err := Iterate(args[1], func(_, v any) error {
		if Equal(args[0], v) {
			return errFound
		}
		return nil
	})
	if errors.Is(err, errFound) {
		return true, nil
	}
	return false, err
}

// fnRound is round(x[, precision]): a float rounded half away from zero.
func fnRound(_ context.Context, args []any) (any, error) {
	if err := arityRange(args, 1, 2); err != nil {
		return nil, err
	}
	f, ok := ToFloat(args[0])
	if !ok {
		return nil, errorf(ErrType, "%s is not a number", kind(args[0]))
	}
	prec := 0
	if len(args) == 2 {
		if prec, ok = ToInt(args[1]); !ok {
			return nil, errorf(ErrType, "the precision must be an integer")
		}
	}
	p := math.Pow(10, float64(prec))
	return math.Round(f*p) / p, nil
}

func fnAbs(_ context.Context, args []any) (any, error) {
	if err := arity(args, 1); err != nil {
		return nil, err
	}
	n, ok := toNum(args[0])
	if !ok {
		return nil, errorf(ErrType, "%s is not a number", kind(args[0]))
	}
	if n.isFloat {
		return math.Abs(n.f), nil
	}
	if n.i < 0 {
		n.i = -n.i
	}
	return int(n.i), nil
}

// fnMinMax is min and max: of the arguments, or of the elements of a
// single list argument.
func fnMinMax(sign int) Func {
	return func(_ context.Context, args []any) (any, error) {
		items := args
		if len(args) == 1 && isList(args[0]) {
			items = nil
			_ = Iterate(args[0], func(_, v any) error {
				items = append(items, v)
				return nil
			})
		}
		if len(items) == 0 {
			return nil, errorf(ErrType, "needs at least one value")
		}
		best := items[0]
		for _, v := range items[1:] {
			c, err := Compare(v, best)
			if err != nil {
				return nil, err
			}
			if c*sign > 0 {
				best = v
			}
		}
		return best, nil
	}
}

func fnInt(_ context.Context, args []any) (any, error) {
	if err := arity(args, 1); err != nil {
		return nil, err
	}
	if b, ok := args[0].(bool); ok {
		if b {
			return 1, nil
		}
		return 0, nil
	}
	if args[0] == nil {
		return 0, nil
	}
	n, ok := ToInt(args[0])
	if !ok {
		return nil, errorf(ErrType, "cannot convert %s to an integer", kind(args[0]))
	}
	return n, nil
}

func fnFloat(_ context.Context, args []any) (any, error) {
	if err := arity(args, 1); err != nil {
		return nil, err
	}
	if args[0] == nil {
		return 0.0, nil
	}
	f, ok := ToFloat(args[0])
	if !ok {
		return nil, errorf(ErrType, "cannot convert %s to a number", kind(args[0]))
	}
	return f, nil
}

func fnStr(_ context.Context, args []any) (any, error) {
	if err := arity(args, 1); err != nil {
		return nil, err
	}
	return ToString(args[0]), nil
}

// FormatDate formats t with the source framework's date format letters
// (Y-m-d H:i:s and the rest of PHP's date()); a backslash makes the next
// character literal, and other characters are copied.
func FormatDate(t time.Time, format string) string {
	var b []byte
	for i := 0; i < len(format); i++ {
		c := format[i]
		switch c {
		case 'd':
			b = t.AppendFormat(b, "02")
		case 'D':
			b = t.AppendFormat(b, "Mon")
		case 'j':
			b = strconv.AppendInt(b, int64(t.Day()), 10)
		case 'l':
			b = t.AppendFormat(b, "Monday")
		case 'N':
			wd := int(t.Weekday())
			if wd == 0 {
				wd = 7
			}
			b = strconv.AppendInt(b, int64(wd), 10)
		case 'S':
			b = append(b, ordinalSuffix(t.Day())...)
		case 'w':
			b = strconv.AppendInt(b, int64(t.Weekday()), 10)
		case 'z':
			b = strconv.AppendInt(b, int64(t.YearDay()-1), 10)
		case 'W':
			_, wk := t.ISOWeek()
			b = appendPad2(b, wk)
		case 'F':
			b = t.AppendFormat(b, "January")
		case 'm':
			b = t.AppendFormat(b, "01")
		case 'M':
			b = t.AppendFormat(b, "Jan")
		case 'n':
			b = strconv.AppendInt(b, int64(t.Month()), 10)
		case 't':
			b = strconv.AppendInt(b, int64(chrono.DaysInMonth(t)), 10)
		case 'L':
			if chrono.IsLeapYear(t) {
				b = append(b, '1')
			} else {
				b = append(b, '0')
			}
		case 'o':
			y, _ := t.ISOWeek()
			b = strconv.AppendInt(b, int64(y), 10)
		case 'Y':
			b = strconv.AppendInt(b, int64(t.Year()), 10)
		case 'y':
			b = t.AppendFormat(b, "06")
		case 'a':
			b = t.AppendFormat(b, "pm")
		case 'A':
			b = t.AppendFormat(b, "PM")
		case 'g':
			b = t.AppendFormat(b, "3")
		case 'G':
			b = strconv.AppendInt(b, int64(t.Hour()), 10)
		case 'h':
			b = t.AppendFormat(b, "03")
		case 'H':
			b = t.AppendFormat(b, "15")
		case 'i':
			b = t.AppendFormat(b, "04")
		case 's':
			b = t.AppendFormat(b, "05")
		case 'u':
			b = append(b, fmt.Sprintf("%06d", t.Nanosecond()/1000)...)
		case 'v':
			b = append(b, fmt.Sprintf("%03d", t.Nanosecond()/1e6)...)
		case 'e':
			b = append(b, t.Location().String()...)
		case 'T':
			b = t.AppendFormat(b, "MST")
		case 'P':
			b = t.AppendFormat(b, "-07:00")
		case 'p':
			if _, off := t.Zone(); off == 0 {
				b = append(b, 'Z')
			} else {
				b = t.AppendFormat(b, "-07:00")
			}
		case 'O':
			b = t.AppendFormat(b, "-0700")
		case 'Z':
			_, off := t.Zone()
			b = strconv.AppendInt(b, int64(off), 10)
		case 'c':
			b = t.AppendFormat(b, "2006-01-02T15:04:05-07:00")
		case 'r':
			b = t.AppendFormat(b, "Mon, 02 Jan 2006 15:04:05 -0700")
		case 'U':
			b = strconv.AppendInt(b, t.Unix(), 10)
		case '\\':
			if i+1 < len(format) {
				_, size := utf8.DecodeRuneInString(format[i+1:])
				b = append(b, format[i+1:i+1+size]...)
				i += size
			}
		default:
			b = append(b, c)
		}
	}
	return string(b)
}

func appendPad2(b []byte, n int) []byte {
	if n < 10 {
		b = append(b, '0')
	}
	return strconv.AppendInt(b, int64(n), 10)
}

func ordinalSuffix(day int) string {
	if day >= 11 && day <= 13 {
		return "th"
	}
	switch day % 10 {
	case 1:
		return "st"
	case 2:
		return "nd"
	case 3:
		return "rd"
	}
	return "th"
}
