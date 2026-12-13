package dynamic

import (
	"context"
	"strconv"
	"strings"

	"github.com/samehelhawary/golara-framework/katana/expr"
)

// ref is a parsed expression and the offset of its source in the
// template, for errors.
type ref struct {
	x   *expr.Expr
	off int
}

// Executable nodes.
type (
	node     interface{}
	textNode struct {
		s   string
		off int
	}
	echoNode struct {
		ref
		raw bool
	}
	condKind uint8
	cond     struct {
		kind  condKind
		refs  []ref
		where int
	}
	condBranch struct {
		cond cond
		body []node
	}
	ifNode struct {
		branches []condBranch
		els      []node
		hasElse  bool
	}
	foreachNode struct {
		iter     ref
		key, val string
		body     []node
		empty    []node
		forelse  bool
		noLoop   bool // @for(i := range n): no loop variable
		where    int
	}
	forNode struct {
		v          string
		init, test ref
		step       *ref // nil: ++ / --
		op         string
		body       []node
		where      int
	}
	caseNode struct {
		vals []ref
		body []node
	}
	switchNode struct {
		x      ref
		cases  []caseNode
		def    []node
		hasDef bool
	}
	jumpNode struct {
		brk    bool
		levels int
		cond   *ref
	}
	encodeNode struct {
		x     ref
		flags *ref
		js    bool
		where int
	}
	boolNode struct{ x ref }
	flagNode struct {
		name string
		x    ref
	}
	cssItem struct {
		val  ref
		cond *ref
	}
	cssNode struct {
		style bool
		items []cssItem
		list  []ref // when not a [ … ] list
	}
	prop struct {
		name string
		typ  string // the Go type written in @props, "" without one
		def  *ref
	}
	includeKind uint8
	includeNode struct {
		kind     includeKind
		name     ref  // the view name, or the list for @includeFirst
		data     *ref // nil: none
		cond     *ref // @includeWhen / @includeUnless
		negate   bool
		isolated bool
		where    int
	}
	eachNode struct {
		view, items ref
		item        string
		empty       *ref
		emptyRaw    string
		hasEmptyRaw bool
		where       int
	}
	sectionNode struct {
		name   ref
		body   []node
		end    string
		inline *ref
	}
	yieldNode struct {
		name ref
		def  *ref
	}
	parentNode struct{}
	pushNode   struct {
		prepend bool
		name    ref
		body    []node
		inline  *ref
	}
	stackNode struct {
		name ref
		def  *ref
	}
	onceNode struct {
		id     *ref
		autoID string
		body   []node
	}
)

const (
	condTrue condKind = iota
	condFalse
	condIsset
	condEmpty
	condHasSection
	condSectionMissing
	condHasStack
)

const (
	incInclude includeKind = iota
	incIf
	incWhen
	incFirst
)

type compiler struct {
	t     *Template
	cfg   *config
	loops []*spec // enclosing breakable constructs, innermost last
	comps int     // enclosing component tags and @component blocks
}

func (c *compiler) errorf(off int, msg string) error {
	return c.t.li.errorAt(off, msg, ErrSyntax)
}

// expr parses one expression at off.
func (c *compiler) expr(src string, off int) (ref, error) {
	x, err := expr.Parse(src)
	if err != nil {
		return ref{}, c.t.li.exprError(off, err)
	}
	if err := c.checkCalls(x, off); err != nil {
		return ref{}, err
	}
	return ref{x: x, off: off}, nil
}

// list parses the comma-separated expressions of a directive.
func (c *compiler) list(d *rDir) ([]ref, error) {
	xs, err := expr.ParseList(d.args)
	if err != nil {
		return nil, c.t.li.exprError(d.argsOff, err)
	}
	out := make([]ref, len(xs))
	for i, x := range xs {
		if err := c.checkCalls(x, d.argsOff); err != nil {
			return nil, err
		}
		out[i] = ref{x: x, off: d.argsOff}
	}
	return out, nil
}

// args parses d's arguments, checking their number.
func (c *compiler) args(d *rDir, least, most int, usage string) ([]ref, error) {
	xs, err := c.list(d)
	if err != nil {
		return nil, err
	}
	if len(xs) < least || len(xs) > most {
		return nil, c.errorf(d.off, "@"+d.name+" takes "+usage)
	}
	return xs, nil
}

func (c *compiler) checkCalls(x *expr.Expr, off int) error {
	for _, call := range x.Calls() {
		if expr.IsSpecialForm(call.Name) {
			continue
		}
		if _, ok := c.cfg.funcs[call.Name]; ok {
			continue
		}
		if _, ok := expr.Builtin(call.Name); ok {
			continue
		}
		return c.t.li.errorAt(off+call.Offset, "unknown function "+call.Name+" (register it with dynamic.WithFuncs)", expr.ErrUnknownFunc)
	}
	return nil
}

func opt(xs []ref, i int) *ref {
	if i < len(xs) {
		return &xs[i]
	}
	return nil
}

func (c *compiler) nodes(rs []rNode) ([]node, error) {
	out := make([]node, 0, len(rs))
	for _, r := range rs {
		n, err := c.node(r)
		if err != nil {
			return nil, err
		}
		if n != nil {
			out = append(out, n)
		}
	}
	return out, nil
}

func (c *compiler) node(r rNode) (node, error) {
	switch r := r.(type) {
	case *rText:
		return &textNode{s: r.s, off: r.off}, nil
	case *rEcho:
		x, err := c.expr(r.expr, r.exprOff)
		if err != nil {
			return nil, err
		}
		return &echoNode{ref: x, raw: r.raw}, nil
	}
	return c.directive(r.(*rDir))
}

func (c *compiler) directive(d *rDir) (node, error) {
	switch d.spec {
	case componentSpec:
		return c.componentTag(d)
	case slotSpec:
		return c.slotTag(d)
	}
	switch d.name {
	case "if", "unless", "isset", "empty", "hasSection", "sectionMissing", "hasStack":
		return c.conditional(d)
	case "switch":
		return c.switchNode(d)
	case "foreach", "forelse":
		return c.foreach(d)
	case "for":
		return c.forNode(d)
	case "break", "continue":
		return c.jump(d)
	case "verbatim":
		return &textNode{s: d.raw, off: d.off}, nil
	case "json", "js":
		xs, err := c.args(d, 1, 2, "a value and optional flags")
		if err != nil {
			return nil, err
		}
		return &encodeNode{x: xs[0], flags: opt(xs, 1), js: d.name == "js", where: d.off}, nil
	case "bool":
		xs, err := c.args(d, 1, 1, "one value")
		if err != nil {
			return nil, err
		}
		return &boolNode{x: xs[0]}, nil
	case "checked", "selected", "disabled", "readonly", "required":
		xs, err := c.args(d, 1, 1, "a condition")
		if err != nil {
			return nil, err
		}
		return &flagNode{name: d.name, x: xs[0]}, nil
	case "class", "style":
		return c.css(d)
	case "props":
		return c.props(d)
	case "include", "includeIf", "includeIsolated", "includeWhen", "includeUnless", "includeFirst":
		return c.include(d)
	case "each":
		return c.each(d)
	case "extends":
		if c.t.extends != nil {
			return nil, c.errorf(d.off, "a template extends one layout")
		}
		xs, err := c.args(d, 1, 2, "a template name and optional data")
		if err != nil {
			return nil, err
		}
		c.t.extends = &includeNode{name: xs[0], data: opt(xs, 1), where: d.off}
		return nil, nil
	case "section":
		return c.section(d)
	case "yield":
		xs, err := c.args(d, 1, 2, "a name and an optional default")
		if err != nil {
			return nil, err
		}
		return &yieldNode{name: xs[0], def: opt(xs, 1)}, nil
	case "parent":
		return &parentNode{}, nil
	case "push", "prepend":
		return c.push(d)
	case "stack":
		xs, err := c.args(d, 1, 2, "a name and an optional default")
		if err != nil {
			return nil, err
		}
		return &stackNode{name: xs[0], def: opt(xs, 1)}, nil
	case "once":
		return c.once(d)
	case "pushOnce", "prependOnce":
		return c.pushOnce(d)
	case "pushIf":
		return c.pushIf(d)
	case "fragment":
		return c.fragment(d)
	case "while":
		return c.while(d)
	case "component", "componentFirst":
		return c.legacyComponent(d)
	case "slot":
		return c.legacySlot(d)
	case "aware":
		ps, err := c.params(d)
		if err != nil {
			return nil, err
		}
		c.t.aware = append(c.t.aware, ps...)
		return nil, nil
	}
	return nil, c.t.li.errorAt(d.off, "@"+d.name+" is not supported in runtime templates", ErrUnsupported)
}

func (c *compiler) conditional(d *rDir) (node, error) {
	first, err := c.cond(d)
	if err != nil {
		return nil, err
	}
	body, err := c.nodes(d.body)
	if err != nil {
		return nil, err
	}
	n := &ifNode{branches: []condBranch{{cond: first, body: body}}}
	for _, br := range d.branches {
		if n.hasElse {
			return nil, c.errorf(br.off, "@"+br.name+" after @else")
		}
		body, err := c.nodes(br.body)
		if err != nil {
			return nil, err
		}
		if br.name == "else" {
			n.hasElse, n.els = true, body
			continue
		}
		x, err := c.expr(br.args, br.argsOff)
		if err != nil {
			return nil, err
		}
		n.branches = append(n.branches, condBranch{cond: cond{kind: condTrue, refs: []ref{x}}, body: body})
	}
	return n, nil
}

func (c *compiler) cond(d *rDir) (cond, error) {
	switch d.name {
	case "if", "unless":
		x, err := c.expr(d.args, d.argsOff)
		k := condTrue
		if d.name == "unless" {
			k = condFalse
		}
		return cond{kind: k, refs: []ref{x}}, err
	}
	xs, err := c.list(d)
	if err != nil {
		return cond{}, err
	}
	if len(xs) == 0 {
		return cond{}, c.errorf(d.off, "@"+d.name+" needs a value")
	}
	k := map[string]condKind{"isset": condIsset, "empty": condEmpty, "hasSection": condHasSection,
		"sectionMissing": condSectionMissing, "hasStack": condHasStack}[d.name]
	if k >= condHasSection && len(xs) != 1 {
		return cond{}, c.errorf(d.off, "@"+d.name+" takes a name")
	}
	return cond{kind: k, refs: xs, where: d.off}, nil
}

func (c *compiler) switchNode(d *rDir) (node, error) {
	xs, err := c.args(d, 1, 1, "one value")
	if err != nil {
		return nil, err
	}
	for _, b := range d.body {
		if t, ok := b.(*rText); !ok || strings.TrimSpace(t.s) != "" {
			return nil, c.errorf(b.offset(), "only @case and @default may follow @switch")
		}
	}
	n := &switchNode{x: xs[0]}
	c.loops = append(c.loops, d.spec)
	defer func() { c.loops = c.loops[:len(c.loops)-1] }()
	for _, br := range d.branches {
		body, err := c.nodes(caseBody(br.body))
		if err != nil {
			return nil, err
		}
		if br.name == "default" {
			if n.hasDef {
				return nil, c.errorf(br.off, "a second @default in @switch")
			}
			n.hasDef, n.def = true, body
			continue
		}
		vals, err := c.args(br, 1, 1<<16, "one or more values")
		if err != nil {
			return nil, err
		}
		n.cases = append(n.cases, caseNode{vals: vals, body: body})
	}
	return n, nil
}

// caseBody drops a plain @break ending a case and what follows it.
func caseBody(ns []rNode) []rNode {
	for i, n := range ns {
		if d, ok := n.(*rDir); ok && d.name == "break" && !d.hasArgs {
			return ns[:i]
		}
	}
	return ns
}

func (c *compiler) foreach(d *rDir) (node, error) {
	malformed := c.errorf(d.off, "Malformed @"+d.name+" statement.")
	from, to := lastTopAs(d.args)
	if from < 0 {
		return nil, malformed
	}
	iterSrc := d.args[:from]
	target := strings.TrimSpace(d.args[to:])
	lead := len(iterSrc) - len(strings.TrimLeft(iterSrc, " \t\r\n"))
	if strings.TrimSpace(iterSrc) == "" || target == "" {
		return nil, malformed
	}
	iter, err := c.expr(strings.TrimSpace(iterSrc), d.argsOff+lead)
	if err != nil {
		return nil, err
	}
	n := &foreachNode{iter: iter, forelse: d.name == "forelse", where: d.off}
	key, val, pair := strings.Cut(target, "=>")
	if !pair {
		key, val, pair = strings.Cut(target, ",")
	}
	if !pair {
		val = target
	}
	var ok bool
	if n.val, ok = varName(val); !ok {
		return nil, c.errorf(d.off, "Malformed @"+d.name+" statement: "+strconv.Quote(strings.TrimSpace(val))+" is not a variable name.")
	}
	if pair {
		if n.key, ok = varName(key); !ok {
			return nil, c.errorf(d.off, "Malformed @"+d.name+" statement: "+strconv.Quote(strings.TrimSpace(key))+" is not a variable name.")
		}
	}
	if n.forelse && len(d.branches) > 1 {
		return nil, c.errorf(d.branches[1].off, "a second @empty in @forelse")
	}
	c.loops = append(c.loops, d.spec)
	n.body, err = c.nodes(d.body)
	c.loops = c.loops[:len(c.loops)-1]
	if err != nil {
		return nil, err
	}
	if n.forelse && len(d.branches) == 1 {
		if n.empty, err = c.nodes(d.branches[0].body); err != nil {
			return nil, err
		}
	}
	return n, nil
}

// forNode reads @for(i := 0; i < n; i++), with = for := and i += k,
// i -= k or i-- as the step, or @for(i := range n).
func (c *compiler) forNode(d *rDir) (node, error) {
	usage := "@for takes init; condition; step, as in @for(i := 0; i < 10; i++), or i := range n"
	parts := splitTop(d.args, ';')
	if len(parts) == 1 {
		p := parts[0]
		k := strings.Index(p.src, ":=")
		if k < 0 || !strings.HasPrefix(strings.TrimSpace(p.src[k+2:]), "range ") {
			return nil, c.errorf(d.off, usage)
		}
		v, ok := varName(p.src[:k])
		if !ok {
			return nil, c.errorf(d.off, usage)
		}
		rest := p.src[k+2:]
		rangeAt := strings.Index(rest, "range ") + len("range ")
		iter, err := c.expr(strings.TrimSpace(rest[rangeAt:]), d.argsOff+p.off+k+2+rangeAt+(len(rest[rangeAt:])-len(strings.TrimLeft(rest[rangeAt:], " "))))
		if err != nil {
			return nil, err
		}
		n := &foreachNode{iter: iter, val: v, noLoop: true, where: d.off}
		c.loops = append(c.loops, d.spec)
		n.body, err = c.nodes(d.body)
		c.loops = c.loops[:len(c.loops)-1]
		return n, err
	}
	if len(parts) != 3 {
		return nil, c.errorf(d.off, usage)
	}
	init, test, post := parts[0], parts[1], parts[2]
	n := &forNode{where: d.off}
	k, width := strings.Index(init.src, ":="), 2
	if k < 0 {
		k, width = strings.Index(init.src, "="), 1
	}
	var ok bool
	if k < 0 {
		return nil, c.errorf(d.off, usage)
	}
	if n.v, ok = varName(init.src[:k]); !ok {
		return nil, c.errorf(d.off, usage)
	}
	rhs := init.src[k+width:]
	var err error
	if n.init, err = c.expr(strings.TrimSpace(rhs), d.argsOff+init.off+k+width+len(rhs)-len(strings.TrimLeft(rhs, " \t"))); err != nil {
		return nil, err
	}
	if n.test, err = c.expr(test.src, d.argsOff+test.off); err != nil {
		return nil, err
	}
	ps := post.src
	switch {
	case strings.HasSuffix(ps, "++") || strings.HasSuffix(ps, "--"):
		n.op = ps[len(ps)-2:]
		if v, ok := varName(ps[:len(ps)-2]); !ok || v != n.v {
			return nil, c.errorf(d.off, usage)
		}
	case strings.Contains(ps, "+=") || strings.Contains(ps, "-="):
		i := strings.Index(ps, "=")
		n.op = ps[i-1 : i+1]
		if v, ok := varName(ps[:i-1]); !ok || v != n.v {
			return nil, c.errorf(d.off, usage)
		}
		rhs := ps[i+1:]
		step, err := c.expr(strings.TrimSpace(rhs), d.argsOff+post.off+i+1+len(rhs)-len(strings.TrimLeft(rhs, " \t")))
		if err != nil {
			return nil, err
		}
		n.step = &step
	default:
		return nil, c.errorf(d.off, usage)
	}
	c.loops = append(c.loops, d.spec)
	n.body, err = c.nodes(d.body)
	c.loops = c.loops[:len(c.loops)-1]
	return n, err
}

// jump reads @break and @continue: a number is a level (at least 1),
// anything else a condition.
func (c *compiler) jump(d *rDir) (node, error) {
	n := &jumpNode{brk: d.name == "break", levels: 1}
	if d.hasArgs {
		if lvl, err := strconv.Atoi(strings.TrimSpace(d.args)); err == nil {
			n.levels = max(1, lvl)
		} else {
			x, err := c.expr(strings.TrimSpace(d.args), d.argsOff+len(d.args)-len(strings.TrimLeft(d.args, " \t\r\n")))
			if err != nil {
				return nil, err
			}
			n.cond = &x
		}
	}
	count := 0
	for i := len(c.loops) - 1; i >= 0; i-- {
		if n.brk || c.loops[i].loop {
			count++
		}
	}
	if count < n.levels {
		where := "a loop"
		if n.brk {
			where = "a loop or @switch"
		}
		if n.levels == 1 {
			return nil, c.errorf(d.off, "@"+d.name+" outside "+where)
		}
		return nil, c.errorf(d.off, "@"+d.name+"("+strconv.Itoa(n.levels)+") needs "+strconv.Itoa(n.levels)+" enclosing constructs, found "+strconv.Itoa(count))
	}
	return n, nil
}

func (c *compiler) css(d *rDir) (node, error) {
	return c.cssOf(d, d.name == "style")
}

// cssOf reads the class or style list of d's arguments.
func (c *compiler) cssOf(d *rDir, style bool) (*cssNode, error) {
	n := &cssNode{style: style}
	s := strings.TrimSpace(d.args)
	lead := len(d.args) - len(strings.TrimLeft(d.args, " \t\r\n"))
	if s == "[]" {
		return n, nil
	}
	if !strings.HasPrefix(s, "[") || !strings.HasSuffix(s, "]") {
		xs, err := c.list(d)
		if err != nil {
			return nil, err
		}
		n.list = xs
		return n, nil
	}
	base := d.argsOff + lead + 1
	for _, p := range splitTop(s[1:len(s)-1], ',') {
		if p.src == "" {
			continue
		}
		if k := topIndex(p.src, "=>", 0); k >= 0 {
			val, err := c.expr(strings.TrimSpace(p.src[:k]), base+p.off)
			if err != nil {
				return nil, err
			}
			condSrc := p.src[k+2:]
			cnd, err := c.expr(strings.TrimSpace(condSrc), base+p.off+k+2+len(condSrc)-len(strings.TrimLeft(condSrc, " \t\r\n")))
			if err != nil {
				return nil, err
			}
			n.items = append(n.items, cssItem{val: val, cond: &cnd})
			continue
		}
		val, err := c.expr(p.src, base+p.off)
		if err != nil {
			return nil, err
		}
		n.items = append(n.items, cssItem{val: val})
	}
	return n, nil
}

// props reads @props(title string = "Blog", posts []Post) (Go types are
// ignored) or the source framework's @props(['title' => 'Blog', 'posts']).
func (c *compiler) props(d *rDir) (node, error) {
	var out []prop
	s := strings.TrimSpace(d.args)
	if strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]") {
		lead := len(d.args) - len(strings.TrimLeft(d.args, " \t\r\n"))
		base := d.argsOff + lead + 1
		for _, p := range splitTop(s[1:len(s)-1], ',') {
			if p.src == "" {
				continue
			}
			nameSrc, def := p.src, ""
			defOff, hasDef := 0, false
			if k := topIndex(p.src, "=>", 0); k >= 0 {
				nameSrc, def, hasDef = strings.TrimSpace(p.src[:k]), p.src[k+2:], true
				defOff = k + 2 + len(def) - len(strings.TrimLeft(def, " \t\r\n"))
				def = strings.TrimSpace(def)
			}
			name, err := c.literalName(nameSrc, base+p.off)
			if err != nil {
				return nil, err
			}
			pr := prop{name: name}
			if hasDef {
				x, err := c.expr(def, base+p.off+defOff)
				if err != nil {
					return nil, err
				}
				pr.def = &x
			}
			out = append(out, pr)
		}
		c.t.props = append(c.t.props, out...)
		return nil, nil
	}
	ps, err := c.params(d)
	if err != nil {
		return nil, err
	}
	c.t.props = append(c.t.props, ps...)
	return nil, nil
}

// params reads the parameters of @props and @aware: name Type, other
// Type = default, a, b Type (a takes the type of b). The type is kept
// to convert the values a component receives; it may be left out.
func (c *compiler) params(d *rDir) ([]prop, error) {
	var out []prop
	pending := 0
	noun := "parameter"
	if d.name == "props" {
		noun = "prop"
	}
	for _, p := range splitTop(d.args, ',') {
		if p.src == "" {
			return nil, c.errorf(d.argsOff+p.off, "@"+d.name+": an empty "+noun)
		}
		decl, def := p.src, ""
		defOff, hasDef := 0, false
		if k := topIndex(p.src, "=", '='); k >= 0 {
			hasDef = true
			decl, def = strings.TrimSpace(p.src[:k]), p.src[k+1:]
			defOff = k + 1 + len(def) - len(strings.TrimLeft(def, " \t\r\n"))
			def = strings.TrimSpace(def)
		}
		fields := strings.Fields(decl)
		if len(fields) == 0 {
			return nil, c.errorf(d.argsOff+p.off, "@"+d.name+": a "+noun+" needs a name")
		}
		name, ok := varName(fields[0])
		if !ok {
			return nil, c.errorf(d.argsOff+p.off, "@"+d.name+": "+strconv.Quote(fields[0])+" is not a name")
		}
		pr := prop{name: name, typ: strings.TrimSpace(strings.TrimPrefix(decl, fields[0]))}
		switch {
		case pr.typ == "" && hasDef:
			pending = 0
		case pr.typ == "":
			pending++
		default:
			for i := len(out) - pending; i < len(out); i++ {
				out[i].typ = pr.typ
			}
			pending = 0
		}
		if hasDef {
			x, err := c.expr(def, d.argsOff+p.off+defOff)
			if err != nil {
				return nil, err
			}
			pr.def = &x
		}
		out = append(out, pr)
	}
	return out, nil
}

// literalName reads a quoted name.
func (c *compiler) literalName(src string, off int) (string, error) {
	x, err := expr.Parse(src)
	if err == nil {
		if v, err := x.Eval(context.Background(), nil); err == nil {
			if s, ok := v.(string); ok {
				if name, ok := varName(s); ok {
					return name, nil
				}
			}
		}
	}
	return "", c.errorf(off, "@props: "+strconv.Quote(src)+" is not a quoted name")
}

func (c *compiler) include(d *rDir) (node, error) {
	n := &includeNode{where: d.off, isolated: d.name == "includeIsolated"}
	var xs []ref
	var err error
	switch d.name {
	case "includeWhen", "includeUnless":
		if xs, err = c.args(d, 2, 3, "a condition, a template name and optional data"); err != nil {
			return nil, err
		}
		n.kind, n.cond, n.negate = incWhen, &xs[0], d.name == "includeUnless"
		xs = xs[1:]
	case "includeFirst":
		if xs, err = c.args(d, 1, 2, "a list of template names and optional data"); err != nil {
			return nil, err
		}
		n.kind = incFirst
	default:
		if xs, err = c.args(d, 1, 2, "a template name and optional data"); err != nil {
			return nil, err
		}
		if d.name == "includeIf" {
			n.kind = incIf
		}
	}
	n.name, n.data = xs[0], opt(xs, 1)
	return n, nil
}

func (c *compiler) each(d *rDir) (node, error) {
	parts := splitTop(d.args, ',')
	if len(parts) < 3 || len(parts) > 4 {
		return nil, c.errorf(d.off, "@each takes a template name, the items, the item's variable name and an optional empty template")
	}
	xs, err := c.list(d)
	if err != nil {
		return nil, err
	}
	n := &eachNode{view: xs[0], items: xs[1], where: d.off}
	item, err := c.literalName(parts[2].src, d.argsOff+parts[2].off)
	if err != nil {
		return nil, c.errorf(d.argsOff+parts[2].off, "@each: the item's name must be a quoted variable name, as in \"post\"")
	}
	n.item = item
	if len(xs) == 4 {
		if v, err := xs[3].x.Eval(context.Background(), nil); err == nil {
			if s, ok := v.(string); ok && strings.HasPrefix(s, "raw|") {
				n.emptyRaw, n.hasEmptyRaw = s[4:], true
				return n, nil
			}
		}
		n.empty = &xs[3]
	}
	return n, nil
}

func (c *compiler) section(d *rDir) (node, error) {
	xs, err := c.args(d, 1, 2, "a name, and content for an inline section")
	if err != nil {
		return nil, err
	}
	n := &sectionNode{name: xs[0], inline: opt(xs, 1), end: d.endName}
	if n.inline == nil {
		if n.body, err = c.nodes(d.body); err != nil {
			return nil, err
		}
	}
	return n, nil
}

func (c *compiler) push(d *rDir) (node, error) {
	xs, err := c.args(d, 1, 2, "a stack name, and content when inline")
	if err != nil {
		return nil, err
	}
	n := &pushNode{prepend: d.name == "prepend", name: xs[0], inline: opt(xs, 1)}
	if n.inline == nil {
		if n.body, err = c.nodes(d.body); err != nil {
			return nil, err
		}
	}
	return n, nil
}

func (c *compiler) once(d *rDir) (node, error) {
	n := &onceNode{}
	if d.hasArgs {
		xs, err := c.args(d, 1, 1, "an optional id")
		if err != nil {
			return nil, err
		}
		n.id = &xs[0]
	} else {
		e := c.t.li.errorAt(d.off, "", nil)
		n.autoID = c.t.name + ":" + strconv.Itoa(e.Line) + ":" + strconv.Itoa(e.Col)
	}
	body, err := c.nodes(d.body)
	n.body = body
	return n, err
}
