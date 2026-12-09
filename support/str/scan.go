package str

import (
	"strings"
	"unicode/utf8"
)

// Scan parses s according to a sscanf-style format and returns one string
// per conversion. Supported conversions are %d, %i, %u, %x, %X, %o, %f, %e,
// %g, %s, %c and %[set] / %[^set], each with an optional width, plus %% and
// assignment suppression (%*d). Whitespace in format matches any run of
// whitespace. Conversions after the first mismatch are returned as "".
func Scan(s, format string) []string {
	var out []string

	in := 0
	failed := false

	for f := 0; f < len(format); f++ {
		c := format[f]

		if c != '%' {
			if failed {
				continue
			}

			if isSpace(rune(c)) {
				in = skipSpace(s, in)

				continue
			}

			if in >= len(s) || s[in] != c {
				failed = true

				continue
			}

			in++

			continue
		}

		f++
		if f >= len(format) {
			break
		}

		if format[f] == '%' {
			if !failed && in < len(s) && s[in] == '%' {
				in++
			} else {
				failed = true
			}

			continue
		}

		suppress := false
		if format[f] == '*' {
			suppress = true
			f++
		}

		width := 0
		for f < len(format) && format[f] >= '0' && format[f] <= '9' {
			width = width*10 + int(format[f]-'0')
			f++
		}

		if f >= len(format) {
			break
		}

		verb := format[f]

		var set string

		if verb == '[' {
			end := f + 1
			if end < len(format) && format[end] == '^' {
				end++
			}

			if end < len(format) && format[end] == ']' {
				end++
			}

			for end < len(format) && format[end] != ']' {
				end++
			}

			set = format[f+1 : min(end, len(format))]
			f = end
		}

		value := ""

		if !failed {
			var ok bool

			value, in, ok = scanOne(s, in, verb, width, set)
			failed = !ok
		}

		if !suppress {
			out = append(out, value)
		}
	}

	return out
}

func scanOne(s string, in int, verb byte, width int, set string) (string, int, bool) {
	if verb != 'c' && verb != '[' {
		in = skipSpace(s, in)
	}

	if in >= len(s) {
		return "", in, false
	}

	if width <= 0 {
		width = len(s)
	}

	start := in
	take := func(accept func(i int, b byte) bool) {
		for in < len(s) && in-start < width && accept(in-start, s[in]) {
			in++
		}
	}

	signed := func(digit func(byte) bool) func(int, byte) bool {
		return func(i int, b byte) bool {
			return (i == 0 && (b == '+' || b == '-')) || digit(b)
		}
	}

	switch verb {
	case 'd', 'i', 'u':
		take(signed(func(b byte) bool { return b >= '0' && b <= '9' }))
	case 'x', 'X':
		take(signed(isHex))
	case 'o':
		take(signed(func(b byte) bool { return b >= '0' && b <= '7' }))
	case 'f', 'e', 'E', 'g':
		n := floatPrefixLen(s[in:min(in+width, len(s))])
		in += n
	case 's':
		for in < len(s) && in-start < width {
			r, size := utf8.DecodeRuneInString(s[in:])
			if isSpace(r) {
				break
			}

			in += size
		}
	case 'c':
		if width == len(s) {
			width = 1
		}

		in = min(in+width, len(s))
	case '[':
		negate := strings.HasPrefix(set, "^")
		if negate {
			set = set[1:]
		}

		set = expandScanSet(set)
		take(func(_ int, b byte) bool { return strings.IndexByte(set, b) >= 0 != negate })
	default:
		return "", in, false
	}

	if in == start {
		return "", in, false
	}

	return s[start:in], in, true
}

// expandScanSet expands "a-z" ranges in a %[...] set.
func expandScanSet(set string) string {
	if !strings.Contains(set, "-") {
		return set
	}

	var b strings.Builder

	for i := 0; i < len(set); i++ {
		if i+2 < len(set) && set[i+1] == '-' && set[i+2] >= set[i] {
			for c := int(set[i]); c <= int(set[i+2]); c++ {
				b.WriteByte(byte(c))
			}

			i += 2

			continue
		}

		b.WriteByte(set[i])
	}

	return b.String()
}
