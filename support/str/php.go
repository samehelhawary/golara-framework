package str

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// phpWhitespace is the default character list of the PHP trim family.
const phpWhitespace = " \t\n\r\x00\x0B"

// invisible lists the characters the source treats as "invisible" in strings.
var invisible = map[rune]struct{}{
	0x0009: {}, 0x0020: {}, 0x00A0: {}, 0x00AD: {}, 0x034F: {}, 0x061C: {},
	0x115F: {}, 0x1160: {}, 0x17B4: {}, 0x17B5: {}, 0x180E: {}, 0x2000: {},
	0x2001: {}, 0x2002: {}, 0x2003: {}, 0x2004: {}, 0x2005: {}, 0x2006: {},
	0x2007: {}, 0x2008: {}, 0x2009: {}, 0x200A: {}, 0x200B: {}, 0x200C: {},
	0x200D: {}, 0x200E: {}, 0x200F: {}, 0x202F: {}, 0x205F: {}, 0x2060: {},
	0x2061: {}, 0x2062: {}, 0x2063: {}, 0x2064: {}, 0x2065: {}, 0x206A: {},
	0x206B: {}, 0x206C: {}, 0x206D: {}, 0x206E: {}, 0x206F: {}, 0x3000: {},
	0x2800: {}, 0x3164: {}, 0xFEFF: {}, 0xFFA0: {}, 0x1D159: {}, 0x1D173: {},
	0x1D174: {}, 0x1D175: {}, 0x1D176: {}, 0x1D177: {}, 0x1D178: {}, 0x1D179: {},
	0x1D17A: {}, 0xE0020: {},
}

// isSpace reports whether r is whitespace in the sense of PCRE \s with UCP.
func isSpace(r rune) bool {
	if r < utf8.RuneSelf {
		return r == ' ' || (r >= '\t' && r <= '\r')
	}

	return unicode.IsSpace(r)
}

// isTrimmable is the set Trim, Ltrim and Rtrim remove by default: Unicode
// whitespace, the invisible characters and NUL.
func isTrimmable(r rune) bool {
	if r == 0 || isSpace(r) {
		return true
	}

	if r < 0x80 {
		return false
	}

	_, ok := invisible[r]

	return ok
}

// expandCharlist expands PHP "a..z" ranges in a trim character list.
func expandCharlist(chars string) string {
	if !strings.Contains(chars, "..") {
		return chars
	}

	var b strings.Builder

	for i := 0; i < len(chars); i++ {
		if i+3 < len(chars) && chars[i+1] == '.' && chars[i+2] == '.' && chars[i+3] >= chars[i] {
			for c := int(chars[i]); c <= int(chars[i+3]); c++ {
				b.WriteByte(byte(c))
			}

			i += 3

			continue
		}

		b.WriteByte(chars[i])
	}

	return b.String()
}

// runeCount is mb_strlen for UTF-8.
func runeCount(s string) int {
	return utf8.RuneCountInString(s)
}

// runeOffset returns the byte offset of rune index i (0 ≤ i ≤ rune count).
func runeOffset(s string, i int) int {
	if i <= 0 {
		return 0
	}

	n := 0
	for off := range s {
		if n == i {
			return off
		}

		n++
	}

	return len(s)
}

// mbSubstr is mb_substr: start and length count runes, negative values count
// from the end, and a nil length means "to the end".
func mbSubstr(s string, start int, length *int) string {
	// Fast path for ASCII strings: byte offsets are rune offsets.
	n := len(s)
	ascii := isASCII(s)

	if !ascii {
		n = runeCount(s)
	}

	if start < 0 {
		start = max(n+start, 0)
	}

	if start > n {
		return ""
	}

	end := n

	if length != nil {
		l := *length
		if l < 0 {
			end = n + l
		} else {
			end = min(start+l, n)
		}
	}

	if end <= start {
		return ""
	}

	if ascii {
		return s[start:end]
	}

	from := runeOffset(s, start)
	to := from + runeOffset(s[from:], end-start)

	return s[from:to]
}

func intPtr(i int) *int { return &i }

// isASCII reports whether s holds only 7-bit bytes.
func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}

	return true
}

// mbUcfirst title-cases the first rune of s (mb_ucfirst).
func mbUcfirst(s string) string {
	r, size := utf8.DecodeRuneInString(s)
	if size == 0 || r == utf8.RuneError {
		return s
	}

	t := unicode.ToTitle(r)
	if t == r {
		return s
	}

	return string(t) + s[size:]
}

// mbLcfirst lower-cases the first rune of s (mb_lcfirst).
func mbLcfirst(s string) string {
	r, size := utf8.DecodeRuneInString(s)
	if size == 0 || r == utf8.RuneError {
		return s
	}

	l := unicode.ToLower(r)
	if l == r {
		return s
	}

	return string(l) + s[size:]
}

// splitSpace splits s on runs of whitespace, dropping empty pieces
// (preg_split('/\s+/u', $s, -1, PREG_SPLIT_NO_EMPTY)).
func splitSpace(s string) []string {
	return strings.FieldsFunc(s, isSpace)
}
