package sqlserver

import (
	"strconv"
	"strings"
)

// Placeholders converts the "?" placeholders the grammars emit to SQL
// Server's numbered "@p1", "@p2"... parameters. Placeholders inside string
// literals (a doubled quote escapes a quote), bracketed or double-quoted identifiers
// and comments are left alone, and "??" becomes a literal "?".
func Placeholders(query string) string {
	if strings.IndexByte(query, '?') < 0 {
		return query
	}
	var b strings.Builder
	b.Grow(len(query) + 16)
	n := 0
	for i := 0; i < len(query); i++ {
		c := query[i]
		switch c {
		case '?':
			if i+1 < len(query) && query[i+1] == '?' {
				b.WriteByte('?')
				i++
				continue
			}
			n++
			b.WriteString("@p")
			b.WriteString(strconv.Itoa(n))
			continue
		case '\'':
			end := skipDelimited(query, i, '\'')
			b.WriteString(query[i:end])
			i = end - 1
			continue
		case '"':
			end := skipDelimited(query, i, '"')
			b.WriteString(query[i:end])
			i = end - 1
			continue
		case '[':
			end := skipDelimited(query, i, ']')
			b.WriteString(query[i:end])
			i = end - 1
			continue
		case '-':
			if i+1 < len(query) && query[i+1] == '-' {
				end := strings.IndexByte(query[i:], '\n')
				if end < 0 {
					end = len(query) - i
				}
				b.WriteString(query[i : i+end])
				i += end - 1
				continue
			}
		case '/':
			if i+1 < len(query) && query[i+1] == '*' {
				end := strings.Index(query[i+2:], "*/")
				stop := len(query)
				if end >= 0 {
					stop = i + 2 + end + 2
				}
				b.WriteString(query[i:stop])
				i = stop - 1
				continue
			}
		}
		b.WriteByte(c)
	}
	return b.String()
}

// skipDelimited returns the index just past the delimited token opening at
// start and closed by closing; a doubled closing character is an escape.
// An unterminated token runs to the end of the query.
func skipDelimited(query string, start int, closing byte) int {
	for i := start + 1; i < len(query); i++ {
		if query[i] != closing {
			continue
		}
		if i+1 < len(query) && query[i+1] == closing {
			i++
			continue
		}
		return i + 1
	}
	return len(query)
}
