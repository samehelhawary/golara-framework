package mail

import (
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
)

// InlineCSS moves CSS into the style attributes of an HTML document, as
// the source framework's mail rendering does with
// tijsverkoyen/css-to-inline-styles: the rules of css and of the
// document's <style> elements (without @media and other at-rule blocks)
// are applied in specificity order; an element's own style declarations
// win over the rules, and !important rule declarations over later plain
// ones. The document is otherwise left as it is.
//
// Selectors support the type, universal, class, id and attribute
// selectors, the descendant, child, adjacent and sibling combinators,
// and the :not(), :first-child, :last-child, :first-of-type,
// :last-of-type and :only-child pseudo-classes; a selector using
// anything else is skipped.
func InlineCSS(html, css string) string {
	doc := parseHTML(html)
	sheet := css
	for _, s := range doc.styles {
		sheet = s + "\n" + sheet
	}
	rules := cachedCSS(sheet)
	if len(rules) == 0 {
		return html
	}
	computed := map[*element]*orderedDecls{}
	for _, r := range rules {
		for _, el := range doc.elements {
			if !r.sel.matches(el) {
				continue
			}
			d := computed[el]
			if d == nil {
				d = &orderedDecls{}
				computed[el] = d
			}
			for _, p := range r.decls {
				d.set(p.name, p.value, p.important)
			}
		}
	}
	var b strings.Builder
	last := 0
	for _, el := range doc.elements {
		d := computed[el]
		if d == nil {
			continue
		}
		inline := parseDecls(el.attr("style"))
		var parts []string
		for _, p := range d.list {
			if !slices.ContainsFunc(inline, func(x cssDecl) bool { return x.name == p.name }) {
				parts = append(parts, p.String())
			}
		}
		for _, p := range inline {
			parts = append(parts, p.String())
		}
		b.WriteString(html[last:el.start])
		b.WriteString(el.withStyle(html[el.start:el.end], strings.Join(parts, " ")))
		last = el.end
	}
	b.WriteString(html[last:])
	return b.String()
}

type cssDecl struct {
	name, value string
	important   bool
}

func (d cssDecl) String() string {
	if d.important {
		return d.name + ": " + d.value + " !important;"
	}
	return d.name + ": " + d.value + ";"
}

// orderedDecls keeps the computed declarations of an element in the
// order they were first set, as PHP arrays do.
type orderedDecls struct{ list []cssDecl }

func (o *orderedDecls) set(name, value string, important bool) {
	for i, d := range o.list {
		if d.name == name {
			if d.important && !important {
				return
			}
			o.list[i] = cssDecl{name, value, important}
			return
		}
	}
	o.list = append(o.list, cssDecl{name, value, important})
}

type cssRule struct {
	sel   *selector
	spec  [3]int
	order int
	decls []cssDecl
}

var (
	cssComment = regexp.MustCompile(`(?s)/\*.*?\*/`)
	cssSpaces  = regexp.MustCompile(`\s\s+`)
)

// cleanCSS normalizes css as CssToInlineStyles' processor does: no
// comments or line breaks, tabs as spaces, double quotes as single and
// runs of white space as one space.
func cleanCSS(css string) string {
	css = cssComment.ReplaceAllString(css, "")
	css = strings.NewReplacer("\r", "", "\n", "", "\t", " ", `"`, "'").Replace(css)
	return strings.TrimSpace(cssSpaces.ReplaceAllString(css, " "))
}

// cssCache keeps the parsed rules of recent style sheets: a theme is
// parsed once, not per message.
var cssCache = struct {
	sync.Mutex
	m map[string][]cssRule
}{m: map[string][]cssRule{}}

func cachedCSS(sheet string) []cssRule {
	cssCache.Lock()
	rules, ok := cssCache.m[sheet]
	cssCache.Unlock()
	if ok {
		return rules
	}
	rules = parseCSS(sheet)
	cssCache.Lock()
	if len(cssCache.m) >= 32 {
		clear(cssCache.m)
	}
	cssCache.m[sheet] = rules
	cssCache.Unlock()
	return rules
}

// parseCSS returns the style rules of css sorted by specificity, then
// source order; at-rules are skipped.
func parseCSS(css string) []cssRule {
	css = cleanCSS(css)
	var rules []cssRule
	order := 0
	for i := 0; i < len(css); {
		open := strings.IndexByte(css[i:], '{')
		if open < 0 {
			break
		}
		head := strings.TrimSpace(css[i : i+open])
		end := matchBrace(css, i+open)
		body := css[i+open+1 : end]
		i = end + 1
		if strings.HasPrefix(head, "@") {
			continue
		}
		decls := parseDecls(body)
		if len(decls) == 0 {
			continue
		}
		for _, s := range splitTop(head, ',') {
			sel, ok := parseSelector(strings.TrimSpace(s))
			if !ok {
				continue
			}
			rules = append(rules, cssRule{sel: sel, spec: sel.specificity(), order: order, decls: decls})
			order++
		}
	}
	sort.SliceStable(rules, func(a, b int) bool {
		x, y := rules[a].spec, rules[b].spec
		if x != y {
			return x[0] < y[0] || (x[0] == y[0] && (x[1] < y[1] || (x[1] == y[1] && x[2] < y[2])))
		}
		return rules[a].order < rules[b].order
	})
	return rules
}

// matchBrace returns the index of the } closing the { at open, or
// len(s) when it is not closed.
func matchBrace(s string, open int) int {
	depth := 0
	for i := open; i < len(s); i++ {
		switch s[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return len(s)
}

// parseDecls parses "a: b; c: d !important".
func parseDecls(s string) []cssDecl {
	var out []cssDecl
	for _, part := range splitTop(s, ';') {
		name, value, ok := strings.Cut(part, ":")
		if !ok {
			continue
		}
		name = strings.ToLower(strings.TrimSpace(name))
		value = strings.TrimSpace(value)
		important := false
		if i := strings.LastIndex(strings.ToLower(value), "!important"); i >= 0 {
			important = true
			value = strings.TrimSpace(value[:i])
		}
		if name == "" || value == "" {
			continue
		}
		out = append(out, cssDecl{name, value, important})
	}
	return out
}

// splitTop splits s at sep outside parentheses and quotes.
func splitTop(s string, sep byte) []string {
	var out []string
	depth, start := 0, 0
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '(' || c == '[':
			depth++
		case c == ')' || c == ']':
			depth--
		case c == sep && depth == 0:
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	return append(out, s[start:])
}

// selector is a complex selector: compounds joined by combinators,
// stored right to left.
type selector struct {
	parts []compound
	// combs[i] joins parts[i] to parts[i+1] (to its left): ' ', '>',
	// '+', '~'.
	combs []byte
}

type compound struct {
	tag     string // "" or "*" for any
	ids     []string
	classes []string
	attrs   []attrSel
	pseudos []pseudo
}

type attrSel struct{ name, op, value string }

type pseudo struct {
	name string
	not  *compound
}

func (s *selector) specificity() [3]int {
	var sp [3]int
	for _, c := range s.parts {
		c.addSpecificity(&sp)
	}
	return sp
}

func (c compound) addSpecificity(sp *[3]int) {
	sp[0] += len(c.ids)
	sp[1] += len(c.classes) + len(c.attrs)
	for _, p := range c.pseudos {
		if p.not != nil {
			p.not.addSpecificity(sp)
		} else {
			sp[1]++
		}
	}
	if c.tag != "" && c.tag != "*" {
		sp[2]++
	}
}

// parseSelector parses a complex selector; ok is false for unsupported
// syntax.
func parseSelector(s string) (*selector, bool) {
	if s == "" {
		return nil, false
	}
	var parts []compound
	var combs []byte
	i := 0
	for i < len(s) {
		c, n, ok := parseCompound(s[i:])
		if !ok {
			return nil, false
		}
		parts = append(parts, c)
		i += n
		comb := byte(0)
		for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == '>' || s[i] == '+' || s[i] == '~') {
			if s[i] != ' ' && s[i] != '\t' && s[i] != '\n' {
				comb = s[i]
			} else if comb == 0 {
				comb = ' '
			}
			i++
		}
		if i < len(s) {
			if comb == 0 {
				return nil, false
			}
			combs = append(combs, comb)
		}
	}
	slices.Reverse(parts)
	slices.Reverse(combs)
	return &selector{parts: parts, combs: combs}, true
}

func isIdentByte(c byte) bool {
	return c == '-' || c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c >= 0x80
}

func ident(s string, i int) (string, int) {
	j := i
	for j < len(s) && isIdentByte(s[j]) {
		j++
	}
	return s[i:j], j
}

// parseCompound parses one compound selector at the start of s.
func parseCompound(s string) (compound, int, bool) {
	var c compound
	i := 0
	if i < len(s) && s[i] == '*' {
		c.tag = "*"
		i++
	} else if i < len(s) && isIdentByte(s[i]) {
		var t string
		t, i = ident(s, i)
		c.tag = strings.ToLower(t)
	}
	for i < len(s) {
		switch s[i] {
		case '.', '#':
			kind := s[i]
			name, j := ident(s, i+1)
			if name == "" {
				return c, 0, false
			}
			if kind == '.' {
				c.classes = append(c.classes, name)
			} else {
				c.ids = append(c.ids, name)
			}
			i = j
		case '[':
			end := strings.IndexByte(s[i:], ']')
			if end < 0 {
				return c, 0, false
			}
			a, ok := parseAttrSel(s[i+1 : i+end])
			if !ok {
				return c, 0, false
			}
			c.attrs = append(c.attrs, a)
			i += end + 1
		case ':':
			name, j := ident(s, i+1)
			name = strings.ToLower(name)
			switch name {
			case "not":
				if j >= len(s) || s[j] != '(' {
					return c, 0, false
				}
				end := strings.IndexByte(s[j:], ')')
				if end < 0 {
					return c, 0, false
				}
				inner, n, ok := parseCompound(strings.TrimSpace(s[j+1 : j+end]))
				if !ok || n != len(strings.TrimSpace(s[j+1:j+end])) {
					return c, 0, false
				}
				c.pseudos = append(c.pseudos, pseudo{name: "not", not: &inner})
				i = j + end + 1
			case "first-child", "last-child", "first-of-type", "last-of-type", "only-child":
				c.pseudos = append(c.pseudos, pseudo{name: name})
				i = j
			default:
				return c, 0, false
			}
		default:
			if i == 0 {
				return c, 0, false
			}
			return c, i, true
		}
	}
	if i == 0 {
		return c, 0, false
	}
	return c, i, true
}

func parseAttrSel(s string) (attrSel, bool) {
	s = strings.TrimSpace(s)
	for _, op := range []string{"~=", "|=", "^=", "$=", "*=", "="} {
		if name, value, ok := strings.Cut(s, op); ok {
			value = strings.Trim(strings.TrimSpace(value), `"'`)
			return attrSel{name: strings.ToLower(strings.TrimSpace(name)), op: op, value: value}, true
		}
	}
	if s == "" {
		return attrSel{}, false
	}
	return attrSel{name: strings.ToLower(s)}, true
}

func (s *selector) matches(el *element) bool { return s.matchFrom(0, el) }

func (s *selector) matchFrom(i int, el *element) bool {
	if !s.parts[i].matches(el) {
		return false
	}
	if i == len(s.parts)-1 {
		return true
	}
	switch s.combs[i] {
	case '>':
		return el.parent != nil && s.matchFrom(i+1, el.parent)
	case '+':
		p := el.prevSibling()
		return p != nil && s.matchFrom(i+1, p)
	case '~':
		for p := el.prevSibling(); p != nil; p = p.prevSibling() {
			if s.matchFrom(i+1, p) {
				return true
			}
		}
		return false
	default:
		for p := el.parent; p != nil; p = p.parent {
			if s.matchFrom(i+1, p) {
				return true
			}
		}
		return false
	}
}

func (c compound) matches(el *element) bool {
	if c.tag != "" && c.tag != "*" && c.tag != el.name {
		return false
	}
	for _, id := range c.ids {
		if el.attr("id") != id {
			return false
		}
	}
	for _, cl := range c.classes {
		if !slices.Contains(el.classes, cl) {
			return false
		}
	}
	for _, a := range c.attrs {
		v, ok := el.attrOK(a.name)
		if !ok || !a.matches(v) {
			return false
		}
	}
	for _, p := range c.pseudos {
		if !p.matches(el) {
			return false
		}
	}
	return true
}

func (a attrSel) matches(v string) bool {
	switch a.op {
	case "":
		return true
	case "=":
		return v == a.value
	case "~=":
		return slices.Contains(strings.Fields(v), a.value)
	case "|=":
		return v == a.value || strings.HasPrefix(v, a.value+"-")
	case "^=":
		return a.value != "" && strings.HasPrefix(v, a.value)
	case "$=":
		return a.value != "" && strings.HasSuffix(v, a.value)
	default: // *=
		return a.value != "" && strings.Contains(v, a.value)
	}
}

func (p pseudo) matches(el *element) bool {
	if p.not != nil {
		return !p.not.matches(el)
	}
	if el.parent == nil {
		return false
	}
	sibs := el.parent.children
	idx := el.index
	switch p.name {
	case "first-child":
		return idx == 0
	case "last-child":
		return idx == len(sibs)-1
	case "only-child":
		return len(sibs) == 1
	case "first-of-type":
		for _, s := range sibs[:idx] {
			if s.name == el.name {
				return false
			}
		}
		return true
	default: // last-of-type
		for _, s := range sibs[idx+1:] {
			if s.name == el.name {
				return false
			}
		}
		return true
	}
}
