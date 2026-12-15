package dynamic

import (
	"strings"
)

// The first pass reads a template into text, echoes and directives with
// their bodies, as the compiled Katana parser does; compile.go then
// turns that tree into executable nodes.

type kind uint8

const (
	inline kind = iota
	block
	branch
	end
)

type argMode uint8

const (
	noArgs argMode = iota
	optionalArgs
	requiredArgs
)

type spec struct {
	name        string
	kind        kind
	args        argMode
	end         string
	ends        []string
	branches    []string
	rawBody     bool
	keepNewline bool
	topLevel    bool
	breakable   bool
	loop        bool
	blockIf     func(d *rDir) bool // nil: always a block
}

func (s *spec) closes(name string) bool {
	if s.end == name {
		return true
	}
	for _, e := range s.ends {
		if e == name {
			return true
		}
	}
	return false
}

func (s *spec) acceptsBranch(name string) bool {
	for _, b := range s.branches {
		if b == name {
			return true
		}
	}
	return false
}

// specs holds the supported directives by lower-cased name.
var specs = map[string]*spec{}

// unsupported holds the other directives of compiled Katana, by
// lower-cased name: they are errors rather than text.
var unsupported = map[string]string{}

func init() {
	single := func(d *rDir) bool { return len(splitTop(d.args, ',')) < 2 }
	ifBranches := []string{"elseif", "else"}
	add := func(ss ...*spec) {
		for _, s := range ss {
			specs[strings.ToLower(s.name)] = s
		}
	}
	add(
		&spec{name: "if", kind: block, args: requiredArgs, end: "endif", branches: ifBranches},
		&spec{name: "unless", kind: block, args: requiredArgs, end: "endunless", branches: ifBranches},
		&spec{name: "isset", kind: block, args: requiredArgs, end: "endisset", branches: ifBranches},
		&spec{name: "empty", kind: block, args: optionalArgs, end: "endempty", branches: ifBranches},
		&spec{name: "hasSection", kind: block, args: requiredArgs, end: "endif", branches: ifBranches},
		&spec{name: "sectionMissing", kind: block, args: requiredArgs, end: "endif", branches: ifBranches},
		&spec{name: "hasStack", kind: block, args: requiredArgs, end: "endif", branches: ifBranches},
		&spec{name: "elseif", kind: branch, args: requiredArgs},
		&spec{name: "else", kind: branch},
		&spec{name: "switch", kind: block, args: requiredArgs, end: "endswitch", branches: []string{"case", "default"}, breakable: true},
		&spec{name: "case", kind: branch, args: requiredArgs},
		&spec{name: "default", kind: branch},
		&spec{name: "foreach", kind: block, args: requiredArgs, end: "endforeach", breakable: true, loop: true},
		&spec{name: "forelse", kind: block, args: requiredArgs, end: "endforelse", branches: []string{"empty"}, breakable: true, loop: true},
		&spec{name: "for", kind: block, args: requiredArgs, end: "endfor", breakable: true, loop: true},
		&spec{name: "break", kind: inline, args: optionalArgs},
		&spec{name: "continue", kind: inline, args: optionalArgs},
		&spec{name: "verbatim", kind: block, end: "endverbatim", rawBody: true, keepNewline: true},
		&spec{name: "json", kind: inline, args: requiredArgs},
		&spec{name: "js", kind: inline, args: requiredArgs},
		&spec{name: "bool", kind: inline, args: requiredArgs},
		&spec{name: "class", kind: inline, args: requiredArgs, keepNewline: true},
		&spec{name: "style", kind: inline, args: requiredArgs, keepNewline: true},
		&spec{name: "checked", kind: inline, args: requiredArgs},
		&spec{name: "selected", kind: inline, args: requiredArgs},
		&spec{name: "disabled", kind: inline, args: requiredArgs},
		&spec{name: "readonly", kind: inline, args: requiredArgs},
		&spec{name: "required", kind: inline, args: requiredArgs},
		&spec{name: "props", kind: inline, args: requiredArgs, topLevel: true},
		&spec{name: "include", kind: inline, args: requiredArgs},
		&spec{name: "includeIf", kind: inline, args: requiredArgs},
		&spec{name: "includeWhen", kind: inline, args: requiredArgs},
		&spec{name: "includeUnless", kind: inline, args: requiredArgs},
		&spec{name: "includeFirst", kind: inline, args: requiredArgs},
		&spec{name: "includeIsolated", kind: inline, args: requiredArgs},
		&spec{name: "each", kind: inline, args: requiredArgs},
		&spec{name: "extends", kind: inline, args: requiredArgs, topLevel: true},
		&spec{name: "section", kind: block, args: requiredArgs, end: "endsection", ends: []string{"stop", "show", "append", "overwrite"}, blockIf: single},
		&spec{name: "yield", kind: inline, args: requiredArgs},
		&spec{name: "parent", kind: inline},
		&spec{name: "push", kind: block, args: requiredArgs, end: "endpush", blockIf: single},
		&spec{name: "prepend", kind: block, args: requiredArgs, end: "endprepend", blockIf: single},
		&spec{name: "stack", kind: inline, args: requiredArgs},
		&spec{name: "once", kind: block, args: optionalArgs, end: "endonce"},
		&spec{name: "pushOnce", kind: block, args: requiredArgs, end: "endPushOnce"},
		&spec{name: "prependOnce", kind: block, args: requiredArgs, end: "endPrependOnce"},
		&spec{name: "pushIf", kind: block, args: requiredArgs, end: "endPushIf", branches: []string{"elsePushIf", "elsePush"}},
		&spec{name: "elsePushIf", kind: branch, args: requiredArgs},
		&spec{name: "elsePush", kind: branch, args: requiredArgs},
		&spec{name: "fragment", kind: block, args: requiredArgs, end: "endfragment"},
		&spec{name: "while", kind: block, args: requiredArgs, end: "endwhile", breakable: true, loop: true},
		&spec{name: "component", kind: block, args: requiredArgs, end: "endcomponent"},
		&spec{name: "componentFirst", kind: block, args: requiredArgs, end: "endComponentFirst"},
		&spec{name: "slot", kind: block, args: requiredArgs, end: "endslot", blockIf: single},
		&spec{name: "aware", kind: inline, args: requiredArgs, topLevel: true},
	)
	for _, n := range []string{"endif", "endunless", "endisset", "endempty", "endswitch", "endforeach", "endforelse",
		"endfor", "endverbatim", "endsection", "stop", "show", "append", "overwrite", "endpush", "endprepend", "endonce",
		"endPushOnce", "endPrependOnce", "endPushIf", "endfragment", "endwhile", "endcomponent", "endComponentFirst", "endslot"} {
		add(&spec{name: n, kind: end})
	}
	// The rest of compiled Katana's directives.
	for _, n := range strings.Fields(`auth can canany cannot choice context csrf data dd
		dump elseauth elsecan elsecanany elsecannot elseguest endauth endcan endcanany endcannot endcontext endenv
		endfeature endfeatureany feature featureany enderror endgo endguest endlang endproduction endsession env error extendsFirst fonts
		go guest inject lang method php production session unset use vite viteReactRefresh`) {
		unsupported[strings.ToLower(n)] = n
	}
}

func lookup(name string) *spec { return specs[strings.ToLower(name)] }

// Raw tree.
type (
	rNode interface{ offset() int }
	rText struct {
		off int
		s   string
	}
	rEcho struct {
		off     int
		expr    string
		exprOff int
		raw     bool
	}
	rDir struct {
		off      int
		name     string // as the spec names it
		spec     *spec
		args     string
		hasArgs  bool
		argsOff  int
		body     []rNode
		branches []*rDir
		raw      string
		endName  string
		endOff   int
		tag      *tagInfo // component and slot tags
	}
)

func (n *rText) offset() int { return n.off }
func (n *rEcho) offset() int { return n.off }
func (n *rDir) offset() int  { return n.off }

type frame struct {
	d    *rDir
	body *[]rNode
}

type tplParser struct {
	src       string
	li        *lineIndex
	i         int
	text      strings.Builder
	textStart int
	root      []rNode
	stack     []frame
}

func parseTree(src string, li *lineIndex) ([]rNode, error) {
	p := &tplParser{src: src, li: li, textStart: -1}
	if err := p.run(); err != nil {
		return nil, err
	}
	return p.root, nil
}

func (p *tplParser) errorf(off int, msg string) error {
	return p.li.errorAt(off, msg, ErrSyntax)
}

func (p *tplParser) addText(off int, s string) {
	if p.textStart < 0 {
		p.textStart = off
	}
	p.text.WriteString(s)
}

func (p *tplParser) body() *[]rNode {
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
	*b = append(*b, &rText{off: p.textStart, s: p.text.String()})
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
				break
			}
			p.addText(p.i, "<")
			p.i++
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
		return p.errorf(d.off, label(d)+" is not closed (missing "+closer(d)+")")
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
	x := src[i+len(open) : end]
	trimmed := strings.TrimSpace(x)
	if trimmed == "" {
		return p.errorf(i, "empty echo "+open+" "+closing)
	}
	lead := len(x) - len(strings.TrimLeft(x, " \t\r\n"))
	p.flush()
	b := p.body()
	*b = append(*b, &rEcho{off: i, expr: trimmed, exprOff: i + len(open) + lead, raw: raw})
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
	sp := lookup(name)
	if sp == nil {
		if orig, ok := unsupported[strings.ToLower(name)]; ok {
			msg := "@" + orig + " is not supported in runtime templates"
			if orig == "php" || orig == "go" {
				msg += ": templates cannot run code"
			}
			return p.li.errorAt(i, msg, ErrUnsupported)
		}
		p.addText(i, "@"+name)
		p.i = i + 1 + len(name)
		return nil
	}
	d := &rDir{off: i, name: sp.name, spec: sp}
	j := i + 1 + len(name)
	if sp.args != noArgs {
		k := j
		for k < len(src) && (src[k] == ' ' || src[k] == '\t') {
			k++
		}
		if k < len(src) && src[k] == '(' {
			e := matchParen(src, k)
			if e < 0 {
				return p.errorf(k, "the arguments of @"+name+" are not closed (missing ))")
			}
			d.args, d.hasArgs, d.argsOff = src[k+1:e], true, k+1
			j = e + 1
		}
	}
	isBlock := sp.kind == block && (sp.blockIf == nil || !d.hasArgs || sp.blockIf(d))
	if isBlock && sp.rawBody {
		e := findDirective(src, j, sp.end)
		if e < 0 {
			return p.errorf(d.off, "@"+name+" is not closed (missing @"+sp.end+")")
		}
		d.raw, d.endOff, d.endName = src[j:e], e, sp.end
		j = e + 1 + len(sp.end)
	}
	if !sp.keepNewline {
		if strings.HasPrefix(src[j:], "\n") {
			j++
		} else if strings.HasPrefix(src[j:], "\r\n") {
			j += 2
		}
	}
	p.i = j
	p.flush()
	return p.place(d, isBlock && !sp.rawBody)
}

// glued reports an @ that follows a word character (and is therefore
// text) when it names a branch or the closer of the open block.
func (p *tplParser) glued(i int) error {
	n := len(p.stack)
	if n == 0 {
		return nil
	}
	name := directiveName(p.src, i+1)
	sp := lookup(name)
	if sp == nil {
		return nil
	}
	if top := p.stack[n-1].d.spec; !top.closes(sp.name) && !top.acceptsBranch(sp.name) {
		return nil
	}
	if rest := p.src[i+1+len(name):]; len(rest) > 1 && (rest[0] == '.' || rest[0] == '-') && isWord(rest[1]) {
		return nil
	}
	return p.errorf(i, "@"+sp.name+" follows a word character, so it is text, not a directive: put a space or a line break before it, or write {{ \"@"+sp.name+"\" }} to print it")
}

// place puts a parsed directive into the tree.
func (p *tplParser) place(d *rDir, opens bool) error {
	sp := d.spec
	var top *frame
	if n := len(p.stack); n > 0 {
		top = &p.stack[n-1]
	}
	if sp.kind == end {
		if top == nil || !top.d.spec.closes(d.name) {
			msg := "unexpected @" + d.name
			if top != nil {
				msg += " (" + label(top.d) + " is closed by " + closer(top.d) + ")"
			}
			return p.errorf(d.off, msg)
		}
		top.d.endOff = d.off
		top.d.endName = d.name
		p.stack = p.stack[:len(p.stack)-1]
		return nil
	}
	if top != nil && top.d.spec.acceptsBranch(d.name) && (sp.kind == branch || !d.hasArgs) {
		if sp.kind == branch && sp.args == requiredArgs && !d.hasArgs {
			return p.errorf(d.off, "@"+d.name+" needs arguments: @"+d.name+"(…)")
		}
		top.d.branches = append(top.d.branches, d)
		top.body = &d.body
		return nil
	}
	if sp.kind == branch {
		return p.errorf(d.off, "unexpected @"+d.name+" outside its block")
	}
	if sp.topLevel && top != nil {
		return p.errorf(d.off, "@"+d.name+" must not be inside "+label(top.d))
	}
	if sp.args == requiredArgs && !d.hasArgs {
		return p.errorf(d.off, "@"+d.name+" needs arguments: @"+d.name+"(…)")
	}
	if d.name == "empty" && !d.hasArgs {
		return p.errorf(d.off, "@empty needs a value: @empty(x), or is used inside @forelse")
	}
	b := p.body()
	*b = append(*b, d)
	if opens {
		p.stack = append(p.stack, frame{d: d, body: &d.body})
	}
	return nil
}
