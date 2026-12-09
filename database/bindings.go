package database

import (
	"strconv"
	"strings"
	"sync"
)

// Expression is a raw SQL fragment that query builders insert as is,
// without quoting or binding.
type Expression struct {
	SQL string
}

// Raw returns an Expression holding sql.
func Raw(sql string) Expression { return Expression{SQL: sql} }

// String returns the SQL of the expression.
func (e Expression) String() string { return e.SQL }

var (
	rewritersMu sync.RWMutex
	rewriters   = map[string]func(string) string{"pgsql": Placeholders}
)

// RegisterPlaceholders sets how a driver's connections rewrite the "?"
// placeholders the grammars emit before a query runs (Postgres uses
// Placeholders; a nil fn sends queries unchanged). Connections read it when
// they are created, so register before opening them.
func RegisterPlaceholders(driver string, fn func(query string) string) {
	rewritersMu.Lock()
	defer rewritersMu.Unlock()
	if fn == nil {
		delete(rewriters, driver)
		return
	}
	rewriters[driver] = fn
}

func placeholderRewriter(driver string) func(string) string {
	rewritersMu.RLock()
	defer rewritersMu.RUnlock()
	return rewriters[driver]
}

// Placeholders converts the "?" placeholders of query to the numbered
// "$1", "$2"... style used by Postgres. Placeholders inside string
// literals, quoted identifiers, dollar-quoted strings and comments are left
// alone, and "??" becomes a literal "?" (for the jsonb "?" operators).
func Placeholders(query string) string {
	if strings.IndexByte(query, '?') < 0 {
		return query
	}
	var b strings.Builder
	b.Grow(len(query) + 8)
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
			b.WriteByte('$')
			b.WriteString(strconv.Itoa(n))
			continue
		case '\'', '"':
			end := skipQuoted(query, i, c, c == '\'' && i > 0 && (query[i-1] == 'E' || query[i-1] == 'e'))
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
		case '$':
			if tag, ok := dollarTag(query, i); ok {
				end := strings.Index(query[i+len(tag):], tag)
				stop := len(query)
				if end >= 0 {
					stop = i + len(tag) + end + len(tag)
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

// skipQuoted returns the index just past the quoted section starting at i.
func skipQuoted(s string, i int, q byte, backslash bool) int {
	for j := i + 1; j < len(s); j++ {
		switch s[j] {
		case '\\':
			if backslash {
				j++
			}
		case q:
			if j+1 < len(s) && s[j+1] == q {
				j++
				continue
			}
			return j + 1
		}
	}
	return len(s)
}

// dollarTag returns the "$tag$" opening a dollar-quoted string at i.
func dollarTag(s string, i int) (string, bool) {
	if i > 0 {
		p := s[i-1]
		if p == '_' || p >= 'a' && p <= 'z' || p >= 'A' && p <= 'Z' || p >= '0' && p <= '9' {
			return "", false
		}
	}
	for j := i + 1; j < len(s); j++ {
		c := s[j]
		if c == '$' {
			return s[i : j+1], true
		}
		if c != '_' && (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (j == i+1 || c < '0' || c > '9') {
			return "", false
		}
	}
	return "", false
}
