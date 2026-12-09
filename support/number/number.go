package number

import (
	"cmp"
	"errors"
	"math"
	"strconv"
	"strings"
	"sync/atomic"
)

// Real is the set of numeric types the formatters accept.
type Real interface {
	~int | ~int8 | ~int16 | ~int32 | ~int64 |
		~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64 | ~uintptr |
		~float32 | ~float64
}

type optKind uint8

const (
	optPrecision optKind = iota + 1
	optMaxPrecision
	optLocale
	optCurrency
	optAfter
	optUntil
)

// Option is an optional argument to a formatter. Build one with [Precision],
// [MaxPrecision], [Locale], [In], [After] or [Until].
type Option struct {
	kind optKind
	n    int
	f    float64
	s    string
}

// Precision sets the exact number of fraction digits.
func Precision(n int) Option { return Option{kind: optPrecision, n: max(n, 0)} }

// MaxPrecision sets the maximum number of fraction digits; trailing zeros are
// dropped. It takes priority over [Precision].
func MaxPrecision(n int) Option { return Option{kind: optMaxPrecision, n: max(n, 0)} }

// Locale formats with the given locale (for example "de" or "fr-CA") instead
// of the default one.
func Locale(tag string) Option { return Option{kind: optLocale, s: tag} }

// In selects the ISO 4217 currency for [Currency] instead of the default one.
func In(code string) Option { return Option{kind: optCurrency, s: code} }

// After makes [Spell] fall back to digits for numbers less than or equal to n.
func After(n float64) Option { return Option{kind: optAfter, f: n} }

// Until makes [Spell] fall back to digits for numbers greater than or equal to n.
func Until(n float64) Option { return Option{kind: optUntil, f: n} }

type settings struct {
	precision, maxPrecision int
	hasPrecision, hasMax    bool
	locale, currency        string
	after, until            float64
	hasAfter, hasUntil      bool
}

func collect(opts []Option) settings {
	var s settings
	for _, o := range opts {
		switch o.kind {
		case optPrecision:
			s.precision, s.hasPrecision = o.n, true
		case optMaxPrecision:
			s.maxPrecision, s.hasMax = o.n, true
		case optLocale:
			s.locale = o.s
		case optCurrency:
			s.currency = o.s
		case optAfter:
			s.after, s.hasAfter = o.f, true
		case optUntil:
			s.until, s.hasUntil = o.f, true
		}
	}
	return s
}

func (s *settings) localeData() *localeData {
	if s.locale != "" {
		return lookup(s.locale)
	}
	return lookup(DefaultLocale())
}

// fraction returns the minimum and maximum fraction digits, with def used
// when neither precision option is present.
func (s *settings) fraction(defMin, defMax int) (int, int) {
	switch {
	case s.hasMax:
		return 0, s.maxPrecision
	case s.hasPrecision:
		return s.precision, s.precision
	default:
		return defMin, defMax
	}
}

var (
	defaultLocale   atomic.Pointer[string]
	defaultCurrency atomic.Pointer[string]
)

func init() {
	l, c := "en", "USD"
	defaultLocale.Store(&l)
	defaultCurrency.Store(&c)
}

// DefaultLocale returns the process-wide default locale ("en" unless changed).
func DefaultLocale() string { return *defaultLocale.Load() }

// DefaultCurrency returns the process-wide default currency ("USD" unless changed).
func DefaultCurrency() string { return *defaultCurrency.Load() }

// UseLocale sets the process-wide default locale.
func UseLocale(locale string) { defaultLocale.Store(&locale) }

// UseCurrency sets the process-wide default currency.
func UseCurrency(code string) { defaultCurrency.Store(&code) }

// WithLocale runs fn with the default locale temporarily set to locale. It
// changes process-wide state, so it must not race with other formatting that
// relies on the default; prefer the [Locale] option in concurrent code.
func WithLocale(locale string, fn func()) {
	prev := defaultLocale.Swap(&locale)
	defer defaultLocale.Store(prev)
	fn()
}

// WithCurrency runs fn with the default currency temporarily set to code. The
// same caveat as [WithLocale] applies.
func WithCurrency(code string, fn func()) {
	prev := defaultCurrency.Swap(&code)
	defer defaultCurrency.Store(prev)
	fn()
}

// isInteger reports whether T is an integer type.
func isInteger[T Real]() bool {
	var one T = 1
	return one/2 == 0
}

// isUnsigned reports whether T is an unsigned integer type.
func isUnsigned[T Real]() bool {
	var zero T
	return zero-1 > 0
}

// appendReal formats n with the given fraction bounds.
func appendReal[T Real](dst []byte, n T, minF, maxF int, ld *localeData) []byte {
	if isInteger[T]() {
		if isUnsigned[T]() {
			return appendInteger(dst, uint64(n), false, minF, ld)
		}
		v := int64(n)
		if v < 0 {
			return appendInteger(dst, uint64(-(v+1))+1, true, minF, ld)
		}
		return appendInteger(dst, uint64(v), false, minF, ld)
	}
	return appendFloat(dst, float64(n), minF, maxF, ld)
}

func appendInteger(dst []byte, mag uint64, neg bool, minF int, ld *localeData) []byte {
	var tmp [24]byte
	digits := strconv.AppendUint(tmp[:0], mag, 10)
	if neg && mag != 0 {
		dst = append(dst, '-')
	}
	dst = appendGrouped(dst, digits, ld)
	if minF > 0 {
		dst = append(dst, ld.decimal...)
		for range minF {
			dst = append(dst, '0')
		}
	}
	return dst
}

func appendFloat(dst []byte, x float64, minF, maxF int, ld *localeData) []byte {
	return appendScaled(dst, x, 0, minF, maxF, ld)
}

// appendScaled formats x×10^shift using the shortest decimal digits of x, so
// percentages are scaled in decimal (as ICU does) rather than in binary.
func appendScaled(dst []byte, x float64, shift, minF, maxF int, ld *localeData) []byte {
	switch {
	case math.IsNaN(x):
		return append(dst, "NaN"...)
	case math.IsInf(x, 1):
		return append(dst, "∞"...)
	case math.IsInf(x, -1):
		return append(dst, "-∞"...)
	}
	var tmp [64]byte
	intPart, frac := roundHalfEven(appendShortest(tmp[:1], math.Abs(x), shift), minF, maxF)
	if x < 0 && (!allZero(intPart) || !allZero(frac)) {
		dst = append(dst, '-')
	}
	dst = appendGrouped(dst, intPart, ld)
	if len(frac) > 0 {
		dst = append(dst, ld.decimal...)
		dst = append(dst, frac...)
	}
	return dst
}

// appendShortest appends the shortest decimal digits of x (x >= 0) moved
// shift places to the left of the decimal point, in plain 'f' notation.
func appendShortest(dst []byte, x float64, shift int) []byte {
	if shift == 0 {
		return strconv.AppendFloat(dst, x, 'f', -1, 64)
	}
	var tmp [32]byte
	e := strconv.AppendFloat(tmp[:0], x, 'e', -1, 64)
	mark := indexByte(e, 'e')
	exp, _ := strconv.Atoi(string(e[mark+1:]))
	mant := e[:mark]
	var digits [24]byte
	d := append(digits[:0], mant[0])
	if len(mant) > 2 {
		d = append(d, mant[2:]...)
	}
	point := exp + shift + 1 // digits before the decimal point
	switch {
	case point <= 0:
		dst = append(dst, '0', '.')
		for range -point {
			dst = append(dst, '0')
		}
		dst = append(dst, d...)
	case point >= len(d):
		dst = append(dst, d...)
		for range point - len(d) {
			dst = append(dst, '0')
		}
	default:
		dst = append(dst, d[:point]...)
		dst = append(dst, '.')
		dst = append(dst, d[point:]...)
	}
	return dst
}

// roundHalfEven rounds the shortest decimal representation in digits to at
// most maxF fraction digits using banker's rounding, as ICU does, then trims
// trailing zeros down to minF digits (padding up to minF if needed). digits
// must start with one spare byte used for a carry.
func roundHalfEven(digits []byte, minF, maxF int) (intPart, frac []byte) {
	digits[0] = '0'
	dot := indexByte(digits, '.')
	if dot < 0 {
		dot = len(digits)
		digits = append(digits, '.')
	}
	if len(digits)-dot-1 > maxF {
		cut := dot + 1 + maxF
		first := digits[cut]
		up := first > '5'
		if first == '5' {
			up = !allZero(digits[cut+1:])
			if !up {
				prev := cut - 1
				if prev == dot {
					prev--
				}
				up = (digits[prev]-'0')%2 == 1
			}
		}
		digits = digits[:cut]
		if up {
			for i := cut - 1; i >= 0; i-- {
				if digits[i] == '.' {
					continue
				}
				if digits[i] == '9' {
					digits[i] = '0'
					continue
				}
				digits[i]++
				break
			}
		}
	}
	intPart, frac = digits[:dot], digits[dot+1:]
	for len(frac) > minF && frac[len(frac)-1] == '0' {
		frac = frac[:len(frac)-1]
	}
	for len(frac) < minF {
		frac = append(frac, '0')
	}
	if len(intPart) > 1 && intPart[0] == '0' {
		intPart = intPart[1:]
	}
	return intPart, frac
}

func indexByte(b []byte, c byte) int {
	for i, x := range b {
		if x == c {
			return i
		}
	}
	return -1
}

func allZero(b []byte) bool {
	for _, c := range b {
		if c != '0' {
			return false
		}
	}
	return true
}

// appendGrouped appends integer digits with the locale's group separators.
func appendGrouped(dst, digits []byte, ld *localeData) []byte {
	n := len(digits)
	if ld.group == "" || n <= 3 {
		return append(dst, digits...)
	}
	if !ld.indian {
		head := n % 3
		if head == 0 {
			head = 3
		}
		dst = append(dst, digits[:head]...)
		for i := head; i < n; i += 3 {
			dst = append(dst, ld.group...)
			dst = append(dst, digits[i:i+3]...)
		}
		return dst
	}
	// Indian style: last group of three, the rest in pairs.
	lead := n - 3
	head := lead % 2
	if head == 0 {
		head = 2
	}
	dst = append(dst, digits[:head]...)
	for i := head; i < lead; i += 2 {
		dst = append(dst, ld.group...)
		dst = append(dst, digits[i:i+2]...)
	}
	dst = append(dst, ld.group...)
	return append(dst, digits[lead:]...)
}

// Format formats n as a grouped decimal in the default (or given) locale.
// Without precision options it shows up to three fraction digits.
func Format[T Real](n T, opts ...Option) string {
	s := collect(opts)
	minF, maxF := s.fraction(0, 3)
	var buf [64]byte
	return string(appendReal(buf[:0], n, minF, maxF, s.localeData()))
}

// Percentage formats n (already a percentage, so 10 means 10%) with a
// percent sign. The default precision is zero.
func Percentage[T Real](n T, opts ...Option) string {
	s := collect(opts)
	minF, maxF := s.fraction(0, 0)
	ld := s.localeData()
	var buf [64]byte
	var b []byte
	if isInteger[T]() {
		b = appendReal(buf[:0], n, minF, maxF, ld)
	} else {
		b = appendScaled(buf[:0], float64(n)/100, 2, minF, maxF, ld)
	}
	b = append(b, ld.percent...)
	b = append(b, '%')
	return string(b)
}

// Currency formats n as an amount of money. The currency defaults to
// [DefaultCurrency]; [In] chooses another. The currency's own number of
// fraction digits is used unless [Precision] is given.
func Currency[T Real](n T, opts ...Option) string {
	s := collect(opts)
	ld := s.localeData()
	code := s.currency
	if code == "" {
		code = DefaultCurrency()
	}
	cd := ld.currency(code)
	frac := cd.scale
	if s.hasPrecision {
		frac = s.precision
	}
	var num [64]byte
	digits := appendReal(num[:0], n, frac, frac, ld)
	neg := len(digits) > 0 && digits[0] == '-'
	if neg {
		digits = digits[1:]
	}
	var buf [80]byte
	b := buf[:0]
	if neg {
		b = append(b, '-')
	}
	if ld.curAfter {
		b = append(b, digits...)
		b = append(b, nbsp...)
		b = append(b, cd.symbol...)
	} else {
		b = append(b, cd.symbol...)
		b = append(b, ld.curSpace...)
		b = append(b, digits...)
	}
	return string(b)
}

var sizeUnits = [...]string{"B", "KB", "MB", "GB", "TB", "PB", "EB", "ZB", "YB"}

// FileSize formats a byte count with a binary (1024) unit, for example
// "1.23 KB". The default precision is zero.
func FileSize[T Real](bytes T, opts ...Option) string {
	s := collect(opts)
	minF, maxF := s.fraction(0, 0)
	ld := s.localeData()
	x := float64(bytes)
	i := 0
	if !math.IsInf(x, 0) && !math.IsNaN(x) {
		for ; math.Abs(x)/1024 > 0.9 && i < len(sizeUnits)-1; i++ {
			x /= 1024
		}
	}
	var buf [64]byte
	b := appendFloat(buf[:0], x, minF, maxF, ld)
	b = append(b, ' ')
	b = append(b, sizeUnits[i]...)
	return string(b)
}

var (
	humanUnits  = [...]string{"", " thousand", " million", " billion", " trillion", " quadrillion"}
	abbrevUnits = [...]string{"", "K", "M", "B", "T", "Q"}
)

// ForHumans formats n with a word for its magnitude, for example
// "1.2 million". The default precision is zero.
func ForHumans[T Real](n T, opts ...Option) string {
	s := collect(opts)
	return summarize(float64(n), &s, humanUnits[:])
}

// Abbreviate formats n with a one-letter magnitude suffix, for example "1.2M".
// The default precision is zero.
func Abbreviate[T Real](n T, opts ...Option) string {
	s := collect(opts)
	return summarize(float64(n), &s, abbrevUnits[:])
}

func summarize(x float64, s *settings, units []string) string {
	ld := s.localeData()
	minF, maxF := s.fraction(0, 0)
	format := func(v float64) string {
		var buf [64]byte
		return string(appendFloat(buf[:0], v, minF, maxF, ld))
	}
	switch {
	case math.IsInf(x, 0) || math.IsNaN(x):
		return format(x)
	case x == 0:
		if s.precision > 0 {
			return format(0)
		}
		return "0"
	case x < 0:
		summary := summarize(-x, s, units)
		if summary == summarize(0, s, units) {
			return summary
		}
		return "-" + summary
	case x >= 1e15:
		return summarize(x/1e15, s, units) + units[len(units)-1]
	}
	exp := int(math.Floor(math.Log10(x)))
	disp := max(0, exp-exp%3)
	x /= math.Pow10(disp)
	formatted := format(x)
	if v, err := parseFloat(formatted, ld); err == nil && v >= 1000 && disp/3+1 < len(units) {
		x /= 1000
		disp += 3
		formatted = format(x)
	}
	unit := ""
	if disp/3 < len(units) {
		unit = units[disp/3]
	}
	return strings.TrimSpace(formatted + unit)
}

// Clamp returns n limited to the inclusive range [lo, hi].
func Clamp[T cmp.Ordered](n, lo, hi T) T { return min(max(n, lo), hi) }

// ErrZeroStep is returned by [Pairs] when the step is zero.
var ErrZeroStep = errors.New("number: the step must not be zero")

// Pairs splits the range from start up to to into consecutive [lower, upper]
// pairs of width by. Each upper bound is lower+by-offset, capped at to. A
// negative step behaves like a positive one.
func Pairs[T Real](to, by, start, offset T) ([][2]T, error) {
	if by == 0 {
		return nil, ErrZeroStep
	}
	if !isUnsigned[T]() && by < 0 {
		by = -by
	}
	var out [][2]T
	lower := start
	for ; lower < to; lower += by {
		upper := min(lower+by-offset, to)
		out = append(out, [2]T{lower, upper})
	}
	if len(out) > 0 && lower == to && out[len(out)-1][1] < to {
		out = append(out, [2]T{lower, to})
	}
	return out, nil
}

// ErrSyntax is returned when a string cannot be parsed as a number.
var ErrSyntax = errors.New("number: invalid number syntax")

// Parse parses a localized number such as "1,234.56" (or "1.234,56" with
// Locale("de")).
func Parse(s string, opts ...Option) (float64, error) {
	st := collect(opts)
	return parseFloat(s, st.localeData())
}

// ParseFloat is an alias of [Parse].
func ParseFloat(s string, opts ...Option) (float64, error) { return Parse(s, opts...) }

// ParseInt parses a localized number and truncates any fraction.
func ParseInt(s string, opts ...Option) (int64, error) {
	st := collect(opts)
	norm, ok := normalize(s, st.localeData())
	if !ok {
		return 0, ErrSyntax
	}
	if dot := strings.IndexByte(norm, '.'); dot >= 0 {
		norm = norm[:dot]
	}
	v, err := strconv.ParseInt(norm, 10, 64)
	if err != nil {
		return 0, ErrSyntax
	}
	return v, nil
}

func parseFloat(s string, ld *localeData) (float64, error) {
	norm, ok := normalize(s, ld)
	if !ok {
		return 0, ErrSyntax
	}
	v, err := strconv.ParseFloat(norm, 64)
	if err != nil {
		return 0, ErrSyntax
	}
	return v, nil
}

// normalize turns a localized number into Go syntax: group separators
// removed and the decimal separator replaced by '.'.
func normalize(s string, ld *localeData) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", false
	}
	var b strings.Builder
	b.Grow(len(s))
	spaceGroup := ld.group == nbsp || ld.group == nnbsp || ld.group == " "
	for i := 0; i < len(s); {
		switch {
		case ld.group != "" && strings.HasPrefix(s[i:], ld.group):
			i += len(ld.group)
		case spaceGroup && s[i] == ' ':
			i++
		case spaceGroup && strings.HasPrefix(s[i:], nbsp):
			i += len(nbsp)
		case spaceGroup && strings.HasPrefix(s[i:], nnbsp):
			i += len(nnbsp)
		case strings.HasPrefix(s[i:], ld.decimal):
			b.WriteByte('.')
			i += len(ld.decimal)
		default:
			c := s[i]
			if (c < '0' || c > '9') && c != '-' && c != '+' {
				return "", false
			}
			b.WriteByte(c)
			i++
		}
	}
	return b.String(), true
}
