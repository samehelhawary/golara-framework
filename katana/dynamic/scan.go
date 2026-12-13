package dynamic

import "strings"

// The scanning helpers below follow the compiled Katana parser, so a
// template splits into text, echoes and directives the same way.

// skipLiteral returns the offset after the literal starting at src[i]
// (", ' or `), or -1 when it is not closed on its line (` may span
// lines).
func skipLiteral(src string, i int) int {
	q := src[i]
	for j := i + 1; j < len(src); j++ {
		switch src[j] {
		case '\\':
			if q != '`' {
				j++
			}
		case '\n':
			if q != '`' {
				return -1
			}
		case q:
			return j + 1
		}
	}
	return -1
}

// findClose returns the offset of closing in src at or after from,
// outside string literals and balanced braces; -1 when there is none.
func findClose(src string, from int, closing string) int {
	depth := 0
	for j := from; j < len(src); {
		c := src[j]
		switch {
		case c == '"' || c == '\'' || c == '`':
			end := skipLiteral(src, j)
			if end < 0 {
				return -1
			}
			j = end
			continue
		case depth == 0 && strings.HasPrefix(src[j:], closing):
			return j
		case c == '{':
			depth++
		case c == '}' && depth > 0:
			depth--
		}
		j++
	}
	return -1
}

// matchParen returns the offset of the ) closing the ( at src[i], or -1.
func matchParen(src string, i int) int {
	depth := 0
	for j := i; j < len(src); {
		switch c := src[j]; c {
		case '"', '\'', '`':
			end := skipLiteral(src, j)
			if end < 0 {
				return -1
			}
			j = end
			continue
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return j
			}
		}
		j++
	}
	return -1
}

func isWord(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func isSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' }

func wordAt(src string, i int) string {
	j := i
	for j < len(src) && isWord(src[j]) {
		j++
	}
	return src[i:j]
}

// directiveName reads name or name::name at i.
func directiveName(src string, i int) string {
	name := wordAt(src, i)
	if name != "" && strings.HasPrefix(src[i+len(name):], "::") {
		if more := wordAt(src, i+len(name)+2); more != "" {
			return name + "::" + more
		}
	}
	return name
}

// findDirective returns the offset of the @ of @name at or after from,
// standing alone (no word character before or after), or -1.
func findDirective(src string, from int, name string) int {
	for j := from; j < len(src); {
		k := strings.Index(src[j:], "@"+name)
		if k < 0 {
			return -1
		}
		at := j + k
		after := at + 1 + len(name)
		if (at == 0 || !isWord(src[at-1])) && (after >= len(src) || !isWord(src[after])) {
			return at
		}
		j = at + 1
	}
	return -1
}

// part is a piece of a directive's arguments and its offset in them.
type part struct {
	src string // trimmed
	off int    // offset of src in the whole
}

// splitTop splits s at the top-level occurrences of sep (outside
// literals and brackets) and trims the parts.
func splitTop(s string, sep byte) []part {
	var out []part
	depth, start := 0, 0
	add := func(end int) {
		raw := s[start:end]
		lead := len(raw) - len(strings.TrimLeft(raw, " \t\r\n"))
		out = append(out, part{src: strings.TrimSpace(raw), off: start + lead})
	}
	for j := 0; j < len(s); {
		switch c := s[j]; c {
		case '"', '\'', '`':
			if end := skipLiteral(s, j); end > 0 {
				j = end
				continue
			}
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
		case sep:
			if depth == 0 {
				add(j)
				start = j + 1
			}
		}
		j++
	}
	add(len(s))
	return out
}

// topIndex returns the offset of the first top-level tok in s, or -1.
// When notFollowed is set, an occurrence followed by that byte does not
// count (so "=" skips "==").
func topIndex(s, tok string, notFollowed byte) int {
	depth := 0
	for j := 0; j < len(s); {
		switch c := s[j]; c {
		case '"', '\'', '`':
			if end := skipLiteral(s, j); end > 0 {
				j = end
				continue
			}
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
		}
		if depth == 0 && strings.HasPrefix(s[j:], tok) {
			next := j + len(tok)
			prevOK := tok != "=" || j == 0 || !strings.ContainsRune("=!<>:+-*/%", rune(s[j-1]))
			if prevOK && (notFollowed == 0 || next >= len(s) || s[next] != notFollowed) {
				return j
			}
			j = next
			continue
		}
		j++
	}
	return -1
}

// lastTopAs finds the last top-level " as " (any case, surrounded by
// whitespace) in s; it returns the offsets of the separator, or -1.
func lastTopAs(s string) (int, int) {
	from, to := -1, -1
	depth := 0
	for j := 0; j < len(s); {
		c := s[j]
		switch c {
		case '"', '\'', '`':
			if end := skipLiteral(s, j); end > 0 {
				j = end
				continue
			}
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
		}
		if depth == 0 && isSpace(c) && j+3 < len(s) && strings.EqualFold(s[j+1:j+3], "as") && isSpace(s[j+3]) {
			start, end := j, j+3
			for start > 0 && isSpace(s[start-1]) {
				start--
			}
			for end < len(s) && isSpace(s[end]) {
				end++
			}
			from, to = start, end
		}
		j++
	}
	return from, to
}

// varName returns the variable name of s ($ allowed) when it is one.
func varName(s string) (string, bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "$")
	if s == "" || s[0] != '_' && (s[0] < 'a' || s[0] > 'z') && (s[0] < 'A' || s[0] > 'Z') {
		return "", false
	}
	for i := 0; i < len(s); i++ {
		if !isWord(s[i]) {
			return "", false
		}
	}
	return s, true
}
