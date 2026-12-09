package str

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/cases"
)

// CaseMode selects the conversion done by ConvertCase.
type CaseMode int

// Case modes, mirroring the MB_CASE_* constants of the PHP source.
const (
	CaseUpper CaseMode = iota
	CaseLower
	CaseTitle
	CaseFold
	CaseUpperSimple
	CaseLowerSimple
	CaseTitleSimple
	CaseFoldSimple
)

// ConvertCase converts s according to mode. The full modes apply one-to-many
// mappings (ß → SS when upper-casing, ß → ss when folding); the simple modes
// map one character to one character. It panics on an unknown mode.
func ConvertCase(s string, mode CaseMode) string {
	switch mode {
	case CaseUpper:
		return Upper(s)
	case CaseUpperSimple:
		return strings.ToUpper(s)
	case CaseLower, CaseLowerSimple:
		return strings.ToLower(s)
	case CaseTitle, CaseTitleSimple:
		return Title(s)
	case CaseFold:
		return cases.Fold().String(s)
	case CaseFoldSimple:
		return strings.Map(simpleFold, s)
	default:
		panic("str: unknown case mode")
	}
}

// simpleFold maps r to its simple case-folded form, which for nearly every
// character is the lower-case form.
func simpleFold(r rune) rune {
	if l := unicode.ToLower(r); l != r {
		return l
	}

	return r
}

// Title converts s to title case: the first cased letter of each word is
// title-cased and the rest lower-cased. Apostrophes, periods, colons and
// combining marks do not end a word.
func Title(s string) string {
	var b strings.Builder
	b.Grow(len(s))

	inWord := false

	for _, r := range s {
		if inWord {
			r = unicode.ToLower(r)
		} else {
			r = unicode.ToTitle(r)
		}

		b.WriteRune(r)

		if !caseIgnorable(r) {
			inWord = cased(r)
		}
	}

	return b.String()
}

func cased(r rune) bool {
	return unicode.IsUpper(r) || unicode.IsLower(r) || unicode.IsTitle(r) ||
		unicode.Is(unicode.Other_Lowercase, r) || unicode.Is(unicode.Other_Uppercase, r)
}

// caseIgnorable follows the Unicode Case_Ignorable property: marks, format
// characters, modifier letters and symbols, and the word-break MidLetter,
// MidNumLet and Single_Quote characters.
func caseIgnorable(r rune) bool {
	switch r {
	case '\'', '.', ':', 0x00B7, 0x0387, 0x05F4, 0x2018, 0x2019, 0x2024,
		0x2027, 0xFE13, 0xFE52, 0xFE55, 0xFF07, 0xFF0E, 0xFF1A:
		return true
	}

	if r < 0x80 {
		return r == '^' || r == '`'
	}

	return unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf, unicode.Lm, unicode.Sk)
}

// Headline converts a delimited or cased string into space-separated words
// with each word capitalised.
func Headline(value string) string {
	parts := splitSpace(value)

	if len(parts) > 1 {
		for i, p := range parts {
			parts[i] = Title(p)
		}
	} else {
		parts = Ucsplit(strings.Join(parts, "_"))
		for i, p := range parts {
			parts[i] = Title(p)
		}
	}

	joined := strings.Join(parts, "_")

	words := strings.FieldsFunc(joined, func(r rune) bool {
		return r == '-' || r == '_' || r == ' '
	})

	return strings.Join(words, " ")
}

// Initials returns the first character of each word of value, upper-cased
// when capitalize is true.
func Initials(value string, capitalize bool) string {
	var b strings.Builder

	for _, w := range splitSpace(value) {
		r, _ := utf8.DecodeRuneInString(w)
		b.WriteRune(r)
	}

	if capitalize {
		return Upper(b.String())
	}

	return b.String()
}

var apaMinorWords = map[string]struct{}{
	"and": {}, "as": {}, "but": {}, "for": {}, "if": {}, "nor": {}, "or": {},
	"so": {}, "yet": {}, "a": {}, "an": {}, "the": {}, "at": {}, "by": {},
	"in": {}, "of": {}, "off": {}, "on": {}, "per": {}, "to": {}, "up": {},
	"via": {}, "et": {}, "ou": {}, "un": {}, "une": {}, "la": {}, "le": {},
	"les": {}, "de": {}, "du": {}, "des": {}, "par": {}, "à": {},
}

func isAPAMinor(word string) bool {
	_, ok := apaMinorWords[word]

	return ok && runeCount(word) <= 3
}

func upperFirstRune(s string) string {
	r, size := utf8.DecodeRuneInString(s)
	if size == 0 {
		return s
	}

	return Upper(string(r)) + s[size:]
}

// Apa converts value to APA-style title case: minor words of three letters
// or fewer stay lower case unless they start the title or follow
// end punctuation; hyphenated parts are capitalised separately.
func Apa(value string) string {
	if strings.Trim(value, phpWhitespace) == "" {
		return value
	}

	words := splitSpace(value)

	for i, w := range words {
		lower := strings.ToLower(w)

		if strings.Contains(lower, "-") {
			parts := strings.Split(lower, "-")
			for j, p := range parts {
				if !isAPAMinor(p) {
					parts[j] = upperFirstRune(p)
				}
			}

			words[i] = strings.Join(parts, "-")

			continue
		}

		if isAPAMinor(lower) && i > 0 && !endsWithAPAPunctuation(words[i-1]) {
			words[i] = lower
		} else {
			words[i] = upperFirstRune(lower)
		}
	}

	return strings.Join(words, " ")
}

func endsWithAPAPunctuation(w string) bool {
	r, _ := utf8.DecodeLastRuneInString(w)

	switch r {
	case '.', '!', '?', ':', '—', ',':
		return true
	default:
		return false
	}
}

// Snake converts value to snake case using delimiter (default "_"):
// whitespace is removed after capitalising words, and the delimiter is
// inserted before every ASCII upper-case letter.
func Snake(value string, delimiter ...string) string {
	d := "_"
	if len(delimiter) > 0 {
		d = delimiter[0]
	}

	if isLowerASCIIWord(value) {
		return value
	}

	var b strings.Builder
	b.Grow(len(value) + len(value)/4)

	ascii := isASCII(value)
	prevSep := true
	wrote := false

	for _, r := range value {
		up := prevSep && r >= 'a' && r <= 'z'
		prevSep = r == ' ' || r == '\t' || r == '\r' || r == '\n' || r == '\f' || r == '\v'

		if isSpace(r) {
			continue
		}

		if up {
			r -= 'a' - 'A'
		}

		if r >= 'A' && r <= 'Z' {
			if wrote {
				b.WriteString(d)
			}

			b.WriteByte(byte(r + 'a' - 'A'))
		} else if ascii {
			b.WriteByte(byte(r))
		} else {
			b.WriteRune(unicode.ToLower(r))
		}

		wrote = true
	}

	if ascii && strings.ToLower(d) == d {
		return b.String()
	}

	// Delimiters may contain upper-case runes; lower-casing the whole result
	// matches the source, which lower-cases after inserting them.
	return strings.ToLower(b.String())
}

func isLowerASCIIWord(s string) bool {
	if s == "" {
		return false
	}

	for i := 0; i < len(s); i++ {
		if s[i] < 'a' || s[i] > 'z' {
			return false
		}
	}

	return true
}

// Kebab converts value to kebab case.
func Kebab(value string) string {
	return Snake(value, "-")
}

// Studly converts value to studly caps: '-' and '_' become word breaks and
// each word gets an upper-case first letter.
func Studly(value string) string {
	var b strings.Builder
	b.Grow(len(value))

	atStart := true

	for _, r := range value {
		if r == '-' || r == '_' || isSpace(r) {
			atStart = true

			continue
		}

		if atStart {
			if r >= 'a' && r <= 'z' {
				r -= 'a' - 'A'
			} else if r >= utf8.RuneSelf {
				r = unicode.ToTitle(r)
			}

			atStart = false
		}

		b.WriteRune(r)
	}

	return b.String()
}

// StudlyNormalize is Studly after lower-casing words that are entirely
// upper case, so "CBOR" becomes "Cbor" instead of "CBOR".
func StudlyNormalize(value string) string {
	return Studly(normalizeAcronyms(value))
}

// normalizeAcronyms lower-cases every [A-Z]+ word bounded by the start or
// end of value or by '-', '_' or whitespace.
func normalizeAcronyms(value string) string {
	isDelim := func(r rune) bool { return r == '-' || r == '_' || isSpace(r) }

	b := []byte(value)
	start := 0

	for i := 0; i <= len(value); {
		var (
			r    rune
			size = 1
		)

		if i < len(value) {
			r, size = utf8.DecodeRuneInString(value[i:])
		}

		if i == len(value) || isDelim(r) {
			word := value[start:i]
			if word != "" && isUpperASCII(word) {
				for j := start; j < i; j++ {
					b[j] += 'a' - 'A'
				}
			}

			start = i + size
		}

		i += size
	}

	return string(b)
}

func isUpperASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 'A' || s[i] > 'Z' {
			return false
		}
	}

	return true
}

// Pascal is an alias of Studly.
func Pascal(value string) string {
	return Studly(value)
}

// Camel converts value to camel case.
func Camel(value string) string {
	return mbLcfirst(Studly(value))
}

// Trim removes whitespace, invisible characters and NUL from both ends of
// value. When chars is given, it removes those characters instead (PHP
// "a..z" ranges are expanded).
func Trim(value string, chars ...string) string {
	if len(chars) > 0 {
		return strings.Trim(value, expandCharlist(chars[0]))
	}

	return strings.TrimFunc(value, isTrimmable)
}

// Ltrim is Trim for the start of value only.
func Ltrim(value string, chars ...string) string {
	if len(chars) > 0 {
		return strings.TrimLeft(value, expandCharlist(chars[0]))
	}

	return strings.TrimLeftFunc(value, isTrimmable)
}

// Rtrim is Trim for the end of value only.
func Rtrim(value string, chars ...string) string {
	if len(chars) > 0 {
		return strings.TrimRight(value, expandCharlist(chars[0]))
	}

	return strings.TrimRightFunc(value, isTrimmable)
}

// Squish trims value and collapses every inner run of whitespace (including
// the Hangul fillers U+3164 and U+1160) into one space.
func Squish(value string) string {
	value = Trim(value)

	var b strings.Builder
	b.Grow(len(value))

	inSpace := false

	for _, r := range value {
		if isSpace(r) || r == 0x3164 || r == 0x1160 {
			if !inSpace {
				b.WriteByte(' ')
			}

			inSpace = true

			continue
		}

		inSpace = false

		b.WriteRune(r)
	}

	return b.String()
}
