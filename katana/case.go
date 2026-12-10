package katana

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// kebab converts a camel-case name to kebab-case as the source
// framework's Str::kebab does: userId → user-id, already-kebab names
// stay as they are.
func kebab(s string) string {
	if !strings.ContainsFunc(s, unicode.IsUpper) {
		return s
	}
	var b strings.Builder
	for i, r := range s {
		if unicode.IsUpper(r) {
			if i > 0 {
				b.WriteByte('-')
			}
			r = unicode.ToLower(r)
		}
		b.WriteRune(r)
	}
	return b.String()
}

// camel converts a name to camel-case as Str::camel does: words
// separated by -, _ or spaces are joined, each but the first starting
// with an upper-case letter (user-id → userId).
func camel(s string) string {
	if !strings.ContainsAny(s, "-_ ") {
		return lowerFirst(s)
	}
	var b strings.Builder
	for i, w := range strings.FieldsFunc(s, func(r rune) bool { return r == '-' || r == '_' || r == ' ' }) {
		if i == 0 {
			b.WriteString(lowerFirst(w))
			continue
		}
		r, size := utf8.DecodeRuneInString(w)
		b.WriteRune(unicode.ToUpper(r))
		b.WriteString(w[size:])
	}
	return b.String()
}

func lowerFirst(s string) string {
	r, size := utf8.DecodeRuneInString(s)
	if !unicode.IsUpper(r) {
		return s
	}
	return string(unicode.ToLower(r)) + s[size:]
}
