// Package convert assists moving Blade templates (*.blade.php) to Katana
// (*.katana.html), the job of golara katana:convert. Katana keeps the
// source framework's directive syntax but its expressions are Go, so the
// converter rewrites the PHP expressions in echoes, directive arguments
// and bound component attributes:
//
//   - $user → user, $user->name → user.Name, $user->name() → user.Name()
//   - 'text' → "text", the . operator → +, === → ==, !== → !=, and/or → &&/||
//   - null → nil, count(x) → len(x), empty(x) → katana.Empty(x), isset(x) → katana.Isset(x)
//   - @php … @endphp → @go … @endgo, @props(['a' => 1, 'b']) → @props(a int = 1, b any)
//
// What it cannot translate (static calls, closures, PHP arrays outside
// the directives that accept them, string interpolation, helpers such as
// __() or route()) is reported as a Note at its line, for review; the
// result is a starting point to check with golara gen views and go build.
package convert

import (
	"fmt"
	"go/token"
	"strconv"
	"strings"
	"unicode"
)

// Note is a place in the converted template that needs review.
type Note struct {
	Line int
	Msg  string
}

func (n Note) String() string { return fmt.Sprintf("line %d: %s", n.Line, n.Msg) }

// arrayDirectives accept the source framework's array syntax in Katana.
var arrayDirectives = map[string]bool{
	"class": true, "style": true, "lang": true, "choice": true, "env": true, "can": true,
	"cannot": true, "canany": true, "elsecan": true, "elsecannot": true, "elsecanany": true,
	"auth": true, "guest": true, "vite": true, "fonts": true, "include": true, "includeIf": true,
	"includeWhen": true, "includeUnless": true, "includeFirst": true, "each": true, "extends": true,
	"component": true, "componentFirst": true, "aware": true,
}

// Convert converts a Blade template to Katana and returns the notes.
func Convert(src string) (string, []Note) {
	c := &converter{src: src}
	c.run()
	return c.out.String(), c.notes
}

type converter struct {
	src   string
	i     int
	out   strings.Builder
	notes []Note
}

func (c *converter) line(at int) int { return strings.Count(c.src[:at], "\n") + 1 }

func (c *converter) note(at int, format string, args ...any) {
	n := Note{Line: c.line(at), Msg: fmt.Sprintf(format, args...)}
	for _, x := range c.notes {
		if x == n {
			return
		}
	}
	c.notes = append(c.notes, n)
}

func (c *converter) run() {
	s := c.src
	for c.i < len(s) {
		rest := s[c.i:]
		switch {
		case strings.HasPrefix(rest, "{{--"):
			c.copyUntil("--}}")
		case strings.HasPrefix(rest, "@{{"), strings.HasPrefix(rest, "@@"):
			c.out.WriteString(rest[:3])
			c.i += 3
		case strings.HasPrefix(rest, "{!!"):
			if !c.rawLang() {
				c.region("{!!", "!!}", "")
			}
		case strings.HasPrefix(rest, "{{"):
			c.region("{{", "}}", "")
		case strings.HasPrefix(rest, "@verbatim"):
			c.copyUntil("@endverbatim")
		case strings.HasPrefix(rest, "<?php"), strings.HasPrefix(rest, "<?="):
			c.note(c.i, "raw PHP tag: rewrite it as @go … @endgo or an echo")
			c.out.WriteByte(s[c.i])
			c.i++
		case rest[0] == '@' && (c.i == 0 || !isWord(s[c.i-1])):
			c.directive()
		case rest[0] == '<' && strings.HasPrefix(rest, "<x-"):
			c.tag()
		default:
			c.out.WriteByte(s[c.i])
			c.i++
		}
	}
}

// rawLang turns {!! __('key') !!} into @lang('key'), which Katana
// echoes raw the same way.
func (c *converter) rawLang() bool {
	end := strings.Index(c.src[c.i:], "!!}")
	if end < 0 {
		return false
	}
	inner := strings.TrimSpace(c.src[c.i+3 : c.i+end])
	for _, fn := range []string{"__(", "trans(", "@lang("} {
		if strings.HasPrefix(inner, fn) && matchParen(inner, len(fn)-1) == len(inner)-1 {
			args := inner[len(fn) : len(inner)-1]
			at := c.i + 3 + strings.Index(c.src[c.i+3:], fn) + len(fn)
			c.out.WriteString("@lang(" + c.expr(args, at, "lang") + ")")
			c.i += end + 3
			return true
		}
	}
	return false
}

func (c *converter) copyUntil(end string) {
	j := strings.Index(c.src[c.i:], end)
	if j < 0 {
		c.out.WriteString(c.src[c.i:])
		c.i = len(c.src)
		return
	}
	j += c.i + len(end)
	c.out.WriteString(c.src[c.i:j])
	c.i = j
}

// region converts the expression between open and end.
func (c *converter) region(open, end, directive string) {
	start := c.i + len(open)
	j := strings.Index(c.src[start:], end)
	if j < 0 {
		c.out.WriteString(c.src[c.i:])
		c.i = len(c.src)
		return
	}
	c.out.WriteString(open)
	c.out.WriteString(c.expr(c.src[start:start+j], start, directive))
	c.out.WriteString(end)
	c.i = start + j + len(end)
}

func (c *converter) directive() {
	s := c.src
	j := c.i + 1
	for j < len(s) && isWord(s[j]) {
		j++
	}
	name := s[c.i+1 : j]
	if name == "" {
		c.out.WriteByte('@')
		c.i++
		return
	}
	switch name {
	case "php":
		k := j
		for k < len(s) && (s[k] == ' ' || s[k] == '\t') {
			k++
		}
		if k < len(s) && s[k] == '(' {
			end := matchParen(s, k)
			if end > 0 {
				c.out.WriteString("@go(" + c.expr(s[k+1:end], k+1, "go") + ")")
				c.note(c.i, "@php(…) became @go(…): check the statement is Go")
				c.i = end + 1
				return
			}
		}
		end := strings.Index(s[j:], "@endphp")
		if end < 0 {
			break
		}
		body := s[j : j+end]
		c.out.WriteString("@go" + c.expr(body, j, "go") + "@endgo")
		c.note(c.i, "@php block became @go: rewrite its PHP statements in Go")
		c.i = j + end + len("@endphp")
		return
	}
	c.out.WriteString(s[c.i:j])
	c.i = j
	k := j
	for k < len(s) && (s[k] == ' ' || s[k] == '\t') {
		k++
	}
	if k >= len(s) || s[k] != '(' {
		return
	}
	end := matchParen(s, k)
	if end < 0 {
		return
	}
	args := s[k+1 : end]
	var conv string
	switch name {
	case "props":
		conv = c.props(args, k+1)
	default:
		conv = c.expr(args, k+1, name)
	}
	c.out.WriteString(s[j:k] + "(" + conv + ")")
	c.i = end + 1
}

// tag converts the bound attributes (:name="…") of a component tag.
func (c *converter) tag() {
	s := c.src
	end := c.i
	quote := byte(0)
	for end < len(s) {
		ch := s[end]
		if quote != 0 {
			if ch == quote {
				quote = 0
			}
		} else if ch == '"' || ch == '\'' {
			quote = ch
		} else if ch == '>' {
			break
		}
		end++
	}
	t := s[c.i:end]
	var b strings.Builder
	for k := 0; k < len(t); {
		if t[k] == ':' && k > 0 && (t[k-1] == ' ' || t[k-1] == '\n' || t[k-1] == '\t') && k+1 < len(t) && t[k+1] != ':' {
			eq := strings.Index(t[k:], "=\"")
			sp := strings.IndexAny(t[k:], " \n\t/>")
			if eq > 0 && (sp < 0 || eq < sp) {
				vs := k + eq + 2
				ve := strings.IndexByte(t[vs:], '"')
				if ve >= 0 {
					b.WriteString(t[k:vs])
					b.WriteString(c.expr(t[vs:vs+ve], c.i+vs, "attribute"))
					b.WriteByte('"')
					k = vs + ve + 1
					continue
				}
			}
			if strings.HasPrefix(t[k:], ":$") {
				// :$title stays: Katana reads it as :title="title".
				b.WriteByte(':')
				k++
				continue
			}
		}
		if strings.HasPrefix(t[k:], "{{") {
			ce := strings.Index(t[k+2:], "}}")
			if ce >= 0 {
				b.WriteString("{{" + c.expr(t[k+2:k+2+ce], c.i+k+2, "") + "}}")
				k += ce + 4
				continue
			}
		}
		b.WriteByte(t[k])
		k++
	}
	c.out.WriteString(b.String())
	c.i = end
}

// props converts @props(['a' => default, 'b']) to typed parameters.
func (c *converter) props(args string, at int) string {
	a := strings.TrimSpace(args)
	if !strings.HasPrefix(a, "[") || !strings.HasSuffix(a, "]") {
		return c.expr(args, at, "props")
	}
	var params []string
	for _, item := range splitTop(a[1 : len(a)-1]) {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		key, def, hasDef := cutArrow(item)
		name := propName(unquote(strings.TrimSpace(key)))
		if token.IsKeyword(name) {
			c.note(at, "prop %s is a Go keyword: rename it", name)
		}
		if !hasDef {
			params = append(params, name+" any")
			c.note(at, "prop %s has no default: give it a Go type", name)
			continue
		}
		def = strings.TrimSpace(def)
		typ := literalType(def)
		if typ == "any" {
			c.note(at, "prop %s: give it a Go type", name)
		}
		params = append(params, name+" "+typ+" = "+c.expr(def, at, "props"))
	}
	return strings.Join(params, ", ")
}

func literalType(v string) string {
	switch {
	case strings.HasPrefix(v, "'") || strings.HasPrefix(v, `"`):
		return "string"
	case v == "true" || v == "false":
		return "bool"
	case v == "null":
		return "any"
	}
	if _, err := strconv.Atoi(v); err == nil {
		return "int"
	}
	if _, err := strconv.ParseFloat(v, 64); err == nil {
		return "float64"
	}
	return "any"
}

// expr converts a PHP expression to Go; directive names the directive it
// belongs to ("" in an echo, "attribute" for a bound attribute).
func (c *converter) expr(src string, at int, directive string) string {
	var b strings.Builder
	n := len(src)
	for k := 0; k < n; {
		ch := src[k]
		switch {
		case ch == '\'':
			end := k + 1
			var lit strings.Builder
			for end < n && src[end] != '\'' {
				if src[end] == '\\' && end+1 < n && (src[end+1] == '\'' || src[end+1] == '\\') {
					end++
				}
				lit.WriteByte(src[end])
				end++
			}
			b.WriteString(strconv.Quote(lit.String()))
			k = end + 1
		case ch == '"':
			end := k + 1
			for end < n && src[end] != '"' {
				if src[end] == '\\' {
					end++
				}
				end++
			}
			lit := src[k:min(end+1, n)]
			if strings.ContainsAny(lit, "$") {
				c.note(at+k, "string interpolation: build the string with + or fmt.Sprintf")
			}
			b.WriteString(lit)
			k = end + 1
		case ch == '$' && k+1 < n && isWordStart(src[k+1]):
			k++
		case strings.HasPrefix(src[k:], "?->"):
			c.note(at+k, "nullsafe ?-> became .: check for nil")
			k += 3
			k = c.member(&b, src, k)
		case strings.HasPrefix(src[k:], "->"):
			k += 2
			k = c.member(&b, src, k)
		case strings.HasPrefix(src[k:], "??"):
			c.note(at+k, "?? (null coalescing): test the value in Go (an if, or a helper)")
			b.WriteString("??")
			k += 2
		case strings.HasPrefix(src[k:], "::"):
			c.note(at+k, "static access :: has no Go equivalent: call a Go function")
			b.WriteString("::")
			k += 2
		case strings.HasPrefix(src[k:], "==="), strings.HasPrefix(src[k:], "!=="):
			b.WriteString(src[k : k+2])
			k += 3
		case strings.HasPrefix(src[k:], "..."):
			b.WriteString("...")
			k += 3
		case ch == '.' && !inNumber(src, k):
			b.WriteString("+")
			k++
		case ch == '[' && !arrayDirectives[directive] && directive != "props" && (k == 0 || !isWord(src[k-1]) && src[k-1] != ']' && src[k-1] != ')'):
			c.note(at+k, "PHP array literal: use a Go slice or map")
			b.WriteByte(ch)
			k++
		case isWordStart(ch) && (k == 0 || !isWord(src[k-1]) && src[k-1] != '$'):
			end := k
			for end < n && isWord(src[end]) {
				end++
			}
			word := src[k:end]
			next := strings.TrimLeft(src[end:], " ")
			call := strings.HasPrefix(next, "(")
			switch {
			case word == "null" || word == "NULL":
				word = "nil"
			case word == "and":
				word = "&&"
			case word == "or":
				word = "||"
			case word == "count" && call:
				word = "len"
			case word == "empty" && call:
				word = "katana.Empty"
			case word == "isset" && call:
				word = "katana.Isset"
			case (word == "fn" || word == "function") && call:
				c.note(at+k, "closure: write a Go func literal")
			case word == "match" && call:
				c.note(at+k, "match expression: use a switch in @go or a helper")
			case word == "new":
				c.note(at+k, "new: construct the value in Go")
			case call && (word == "__" || word == "trans" || word == "route" || word == "url" || word == "asset" ||
				word == "config" || word == "old" || word == "csrf_token" || word == "session" || word == "auth" || word == "request"):
				c.note(at+k, "%s() helper: use the Go API (translation.T, a route URL, katana.Old…)", word)
			}
			b.WriteString(word)
			k = end
		default:
			b.WriteByte(ch)
			k++
		}
	}
	return b.String()
}

// member writes .Name for ->name (exported Go field or method).
func (c *converter) member(b *strings.Builder, src string, k int) int {
	end := k
	for end < len(src) && isWord(src[end]) {
		end++
	}
	name := src[k:end]
	b.WriteByte('.')
	b.WriteString(goName(name))
	return end
}

// goName exports a PHP property or method name with Go initialisms:
// first_name → FirstName, id → ID, previousPageUrl → PreviousPageURL.
func goName(name string) string {
	var words []string
	for _, part := range strings.Split(name, "_") {
		start := 0
		for i := 1; i < len(part); i++ {
			if unicode.IsUpper(rune(part[i])) && !unicode.IsUpper(rune(part[i-1])) {
				words = append(words, part[start:i])
				start = i
			}
		}
		if part != "" {
			words = append(words, part[start:])
		}
	}
	for i, w := range words {
		switch strings.ToLower(w) {
		case "id", "url", "uri", "html", "json", "api", "uuid", "ip", "http", "sql":
			words[i] = strings.ToUpper(w)
		default:
			r := []rune(w)
			r[0] = unicode.ToUpper(r[0])
			words[i] = string(r)
		}
	}
	return strings.Join(words, "")
}

func propName(name string) string {
	parts := strings.FieldsFunc(name, func(r rune) bool { return r == '_' || r == '-' })
	for i := 1; i < len(parts); i++ {
		r := []rune(parts[i])
		r[0] = unicode.ToUpper(r[0])
		parts[i] = string(r)
	}
	return strings.Join(parts, "")
}

func cutArrow(item string) (key, value string, ok bool) {
	depth := 0
	for j := 0; j+1 < len(item); j++ {
		switch item[j] {
		case '\'', '"':
			q := item[j]
			for j++; j < len(item) && item[j] != q; j++ {
				if item[j] == '\\' {
					j++
				}
			}
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
		case '=':
			if depth == 0 && item[j+1] == '>' {
				return item[:j], item[j+2:], true
			}
		}
	}
	return item, "", false
}

func splitTop(s string) []string {
	var parts []string
	depth, start := 0, 0
	for j := 0; j < len(s); j++ {
		switch s[j] {
		case '\'', '"':
			q := s[j]
			for j++; j < len(s) && s[j] != q; j++ {
				if s[j] == '\\' {
					j++
				}
			}
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
		case ',':
			if depth == 0 {
				parts = append(parts, s[start:j])
				start = j + 1
			}
		}
	}
	return append(parts, s[start:])
}

func matchParen(s string, open int) int {
	depth := 0
	for j := open; j < len(s); j++ {
		switch s[j] {
		case '\'', '"':
			q := s[j]
			for j++; j < len(s) && s[j] != q; j++ {
				if s[j] == '\\' {
					j++
				}
			}
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return j
			}
		}
	}
	return -1
}

func unquote(s string) string {
	if len(s) >= 2 && (s[0] == '\'' || s[0] == '"') && s[len(s)-1] == s[0] {
		return s[1 : len(s)-1]
	}
	return s
}

func isWord(b byte) bool {
	return b == '_' || isDigit(b) || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}
func isWordStart(b byte) bool { return b == '_' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' }
func isDigit(b byte) bool     { return b >= '0' && b <= '9' }

// inNumber reports whether the dot at k is a decimal point.
func inNumber(src string, k int) bool {
	return k > 0 && isDigit(src[k-1]) && k+1 < len(src) && isDigit(src[k+1])
}
