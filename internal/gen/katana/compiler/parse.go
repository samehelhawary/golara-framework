package compiler

import (
	"errors"
	"strings"
)

// Parse reads a template; file is used in positions and errors.
func Parse(file string, src []byte) (*Template, error) { return parse(file, src, nil) }

// parse is Parse with the custom directives of the views package, which
// replace built-in ones of the same name.
func parse(file string, src []byte, custom map[string]*Spec) (*Template, error) {
	s := strings.TrimPrefix(string(src), "\uFEFF")
	p := &tplParser{src: s, li: newLineIndex(file, s), textStart: -1, custom: custom}
	if err := p.run(); err != nil {
		return nil, err
	}
	return &Template{File: file, Nodes: p.root, li: p.li}, nil
}

type frame struct {
	d    *Directive
	body *[]Node
}

type tplParser struct {
	src       string
	li        *lineIndex
	i         int
	text      strings.Builder
	textStart int
	root      []Node
	stack     []frame
	custom    map[string]*Spec
}

func (p *tplParser) lookup(name string) *Spec {
	if s := p.custom[strings.ToLower(name)]; s != nil {
		return s
	}
	return lookup(name)
}

func (p *tplParser) errorf(off int, msg string) error {
	return &Error{Pos: p.li.pos(off), Msg: msg}
}

func (p *tplParser) addText(off int, s string) {
	if p.textStart < 0 {
		p.textStart = off
	}
	p.text.WriteString(s)
}

func (p *tplParser) body() *[]Node {
	if n := len(p.stack); n > 0 {
		return p.stack[n-1].body
	}
	return &p.root
}

func (p *tplParser) flush() {
	if p.textStart < 0 {
		return
	}
	b := p.body()
	*b = append(*b, &Text{Pos: p.li.pos(p.textStart), Value: p.text.String()})
	p.text.Reset()
	p.textStart = -1
}

func (p *tplParser) run() error {
	src := p.src
	for p.i < len(src) {
		k := strings.IndexAny(src[p.i:], "{@<")
		if k < 0 {
			p.addText(p.i, src[p.i:])
			break
		}
		if k > 0 {
			p.addText(p.i, src[p.i:p.i+k])
			p.i += k
		}
		var err error
		switch src[p.i] {
		case '@':
			err = p.at()
		case '<':
			if nameAt, closing, ok := tagStart(src, p.i); ok {
				err = p.tagDirective(nameAt, closing)
			} else {
				p.addText(p.i, "<")
				p.i++
			}
		default:
			err = p.brace()
		}
		if err != nil {
			return err
		}
	}
	p.flush()
	if n := len(p.stack); n > 0 {
		d := p.stack[n-1].d
		if isTag(d) {
			return &Error{Pos: d.Pos, Msg: tagLabel(d) + " is not closed (missing " + tagCloser(d) + ")"}
		}
		return &Error{Pos: d.Pos, Msg: "@" + d.Name + " is not closed (missing @" + d.spec.End + ")"}
	}
	return nil
}

// brace handles {{-- --}}, {!! !!}, {{{ }}} and {{ }} at p.i.
func (p *tplParser) brace() error {
	src, i := p.src, p.i
	if strings.HasPrefix(src[i:], "{{--") {
		end := strings.Index(src[i+4:], "--}}")
		if end < 0 {
			return p.errorf(i, "comment is not closed (missing --}})")
		}
		p.i = i + 4 + end + 4
		return nil
	}
	open, closing, raw := echoDelims(src[i:])
	if open == "" {
		p.addText(i, "{")
		p.i++
		return nil
	}
	end := findClose(src, i+len(open), closing)
	if end < 0 {
		// Not an echo: the braces are text, as in the source framework.
		p.addText(i, open)
		p.i += len(open)
		return nil
	}
	expr := src[i+len(open) : end]
	trimmed := strings.TrimSpace(expr)
	if trimmed == "" {
		return p.errorf(i, "empty echo "+open+" "+closing)
	}
	lead := len(expr) - len(strings.TrimLeft(expr, " \t\r\n"))
	p.flush()
	b := p.body()
	*b = append(*b, &Echo{Pos: p.li.pos(i), Expr: trimmed, ExprPos: p.li.pos(i + len(open) + lead), Raw: raw})
	p.i = end + len(closing)
	return nil
}

func echoDelims(s string) (open, closing string, raw bool) {
	switch {
	case strings.HasPrefix(s, "{!!"):
		return "{!!", "!!}", true
	case strings.HasPrefix(s, "{{{"):
		return "{{{", "}}}", false
	case strings.HasPrefix(s, "{{"):
		return "{{", "}}", false
	}
	return "", "", false
}

// findClose returns the offset of closing in src at or after from, outside
// Go string, rune and raw-string literals and balanced braces; -1 when
// there is none.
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

// skipLiteral returns the offset after the literal starting at src[i]
// (", ' or `), or -1 when it is not closed. ' literals end at the next
// unescaped ', so multi-character ones are tolerated.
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

// at handles an @ at p.i.
func (p *tplParser) at() error {
	src, i := p.src, p.i
	if i > 0 && isWord(src[i-1]) {
		if err := p.glued(i); err != nil {
			return err
		}
		p.addText(i, "@")
		p.i++
		return nil
	}
	rest := src[i+1:]
	// @{{ … }} and @{!! … !!} stay literal, without the @.
	if open, closing, _ := echoDelims(rest); open != "" {
		if end := findClose(src, i+1+len(open), closing); end >= 0 {
			p.addText(i, src[i+1:end+len(closing)])
			p.i = end + len(closing)
			return nil
		}
	}
	// @@name stays literal as @name.
	if strings.HasPrefix(rest, "@") {
		if name := directiveName(src, i+2); name != "" {
			p.addText(i, "@"+name)
			p.i = i + 2 + len(name)
			return nil
		}
	}
	name := directiveName(src, i+1)
	spec := p.lookup(name)
	if spec == nil {
		p.addText(i, "@"+name)
		p.i = i + 1 + len(name)
		return nil
	}
	d := &Directive{Pos: p.li.pos(i), Name: spec.Name, spec: spec}
	j := i + 1 + len(name)
	if spec.Args != NoArgs {
		k := j
		for k < len(src) && (src[k] == ' ' || src[k] == '\t') {
			k++
		}
		if k < len(src) && src[k] == '(' {
			end := matchParen(src, k)
			if end < 0 {
				return p.errorf(k, "the arguments of @"+name+" are not closed (missing ))")
			}
			d.Args, d.HasArgs, d.ArgsPos = src[k+1:end], true, p.li.pos(k+1)
			j = end + 1
		}
	}
	block := spec.Kind == Block && (!spec.BlockWithoutArgs || !d.HasArgs) && (spec.BlockIf == nil || spec.BlockIf(d))
	if block && spec.RawBody {
		end := findDirective(src, j, spec.End)
		if end < 0 {
			return &Error{Pos: d.Pos, Msg: "@" + name + " is not closed (missing @" + spec.End + ")"}
		}
		d.Raw, d.RawPos, d.EndPos, d.EndName = src[j:end], p.li.pos(j), p.li.pos(end), spec.End
		j = end + 1 + len(spec.End)
	}
	if !spec.KeepNewline {
		if strings.HasPrefix(src[j:], "\n") {
			j++
		} else if strings.HasPrefix(src[j:], "\r\n") {
			j += 2
		}
	}
	p.i = j
	p.flush()
	return p.place(d, block && !spec.RawBody)
}

// glued reports the @ at i, which follows a word character and is
// therefore text (as in the source framework, so that e-mail addresses
// pass through), when it names a branch or the closer of the open block:
// "yes@else no" would print "@else" and lose the branch without a word.
// What reads as an e-mail address (joe@else.com, joe@else-where.org) is
// left alone.
func (p *tplParser) glued(i int) error {
	n := len(p.stack)
	if n == 0 {
		return nil
	}
	name := directiveName(p.src, i+1)
	spec := p.lookup(name)
	if spec == nil {
		return nil
	}
	if top := p.stack[n-1].d.spec; !top.closes(spec.Name) && !top.acceptsBranch(spec.Name) {
		return nil
	}
	if rest := p.src[i+1+len(name):]; len(rest) > 1 && (rest[0] == '.' || rest[0] == '-') && isWord(rest[1]) {
		return nil
	}
	return p.errorf(i, "@"+spec.Name+" follows a word character, so it is text, not a directive: put a space or a line break before it, or write {{ \"@"+spec.Name+"\" }} to print it")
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

// place puts a parsed directive into the tree.
func (p *tplParser) place(d *Directive, opens bool) error {
	spec := d.spec
	var top *frame
	if n := len(p.stack); n > 0 {
		top = &p.stack[n-1]
	}
	if spec.Kind == End {
		if top == nil || !top.d.spec.closes(d.Name) {
			msg := "unexpected @" + d.Name
			if top != nil {
				if isTag(top.d) {
					msg += " (" + tagLabel(top.d) + " is closed by " + tagCloser(top.d) + ")"
				} else {
					msg += " (@" + top.d.Name + " is closed by @" + top.d.spec.End + ")"
				}
			}
			return &Error{Pos: d.Pos, Msg: msg}
		}
		top.d.EndPos = d.Pos
		top.d.EndName = d.Name
		p.stack = p.stack[:len(p.stack)-1]
		return nil
	}
	if top != nil && top.d.spec.acceptsBranch(d.Name) && (spec.Kind == Branch || !d.HasArgs) {
		if spec.Kind == Branch {
			if err := p.check(d); err != nil {
				return err
			}
		}
		top.d.Branches = append(top.d.Branches, d)
		top.body = &d.Body
		return nil
	}
	if spec.Kind == Branch {
		return &Error{Pos: d.Pos, Msg: "unexpected @" + d.Name + " outside " + branchParents(d.Name)}
	}
	if spec.TopLevel && top != nil {
		inside := "@" + top.d.Name
		if isTag(top.d) {
			inside = tagLabel(top.d)
		}
		return &Error{Pos: d.Pos, Msg: "@" + d.Name + " must not be inside " + inside}
	}
	if err := p.check(d); err != nil {
		return err
	}
	b := p.body()
	*b = append(*b, d)
	if opens {
		p.stack = append(p.stack, frame{d: d, body: &d.Body})
	}
	return nil
}

func (p *tplParser) check(d *Directive) error {
	if d.spec.Args == RequiredArgs && !d.HasArgs && d.spec.Check == nil {
		return &Error{Pos: d.Pos, Msg: "@" + d.Name + " needs arguments: @" + d.Name + "(…)"}
	}
	if d.spec.Check == nil {
		return nil
	}
	if err := d.spec.Check(d); err != nil {
		var te *Error
		if errors.As(err, &te) {
			return te
		}
		return &Error{Pos: d.Pos, Msg: err.Error()}
	}
	return nil
}

// branchParents names the blocks accepting a branch, for errors.
func branchParents(name string) string {
	var names []string
	for _, s := range sortedSpecs() {
		if s.acceptsBranch(name) {
			names = append(names, "@"+s.Name)
		}
	}
	if len(names) == 0 {
		return "its block"
	}
	return strings.Join(names, ", ")
}
