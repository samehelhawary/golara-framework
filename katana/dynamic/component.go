package dynamic

import (
	"context"
	"strconv"
	"strings"
)

// Component nodes, compiled from component tags, <x-slot> tags and the
// older @component/@slot blocks.
type (
	// compAttr is an attribute of a component or slot tag.
	compAttr struct {
		kind   attrKind
		name   string
		parts  []node // a static value: text and echoes
		echoes bool   // the static value has echoes
		text   string // a static value without echoes
		x      ref    // a bound value
		css    *cssNode
		off    int
	}
	componentNode struct {
		name    string // the tag's name (alert, forms.input, ns::name)
		nameX   *ref   // <x-dynamic-component :component="expr">
		dynamic bool   // found by name at run time: every attribute goes into the bag
		attrs   []compAttr
		forward *ref // {{ attributes }} or :attributes="…"
		body    []node
		hasBody bool
		where   int
	}
	slotNode struct {
		name    string
		nameX   *ref
		attrs   []compAttr
		forward *ref
		body    []node
		value   *ref // @slot(name, value)
		where   int
	}
	// legacyNode is @component(name, data) … @endcomponent, or
	// @componentFirst(names, data).
	legacyNode struct {
		first   bool
		name    ref
		data    *ref
		body    []node
		hasBody bool
		where   int
	}
)

// blankNodes reports whether ns is only white space.
func blankNodes(ns []node) bool {
	for _, n := range ns {
		t, ok := n.(*textNode)
		if !ok || strings.TrimSpace(t.s) != "" {
			return false
		}
	}
	return true
}

// tagBody compiles a component's content. @break and @continue cannot
// leave it.
func (c *compiler) tagBody(rs []rNode) ([]node, error) {
	loops := c.loops
	c.loops = nil
	c.comps++
	body, err := c.nodes(rs)
	c.comps--
	c.loops = loops
	return body, err
}

func (c *compiler) componentTag(d *rDir) (node, error) {
	t := d.tag
	n := &componentNode{name: t.name, where: d.off}
	attrs := t.attrs
	switch {
	case t.name == "dynamic-component":
		var name *tagAttr
		attrs = nil
		for i, a := range t.attrs {
			if a.name == "component" && (a.kind == attrStatic || a.kind == attrBound) && name == nil {
				name = &t.attrs[i]
				continue
			}
			attrs = append(attrs, a)
		}
		if name == nil {
			return nil, c.errorf(d.off, "<x-dynamic-component> needs the component's name: component=\"alert\" or :component=\"name\"")
		}
		if name.kind == attrStatic {
			if strings.Contains(name.value, "{{") || strings.Contains(name.value, "{!!") {
				return nil, c.errorf(name.valOff, "bind a component name that is not literal with :component=\"…\"")
			}
			n.name = name.value
			break
		}
		x, err := c.expr(strings.TrimSpace(name.value), name.valOff+len(name.value)-len(strings.TrimLeft(name.value, " \t\r\n")))
		if err != nil {
			return nil, err
		}
		if lit, ok := stringLit(x.x.String()); ok {
			n.name = lit
			break
		}
		n.nameX, n.dynamic = &x, true
	case strings.Contains(t.name, "::"):
		// Found at run time, as compiled views find namespaced
		// components.
		n.dynamic = true
	}
	var err error
	if n.attrs, n.forward, err = c.compAttrs(attrs); err != nil {
		return nil, err
	}
	if n.body, err = c.tagBody(d.body); err != nil {
		return nil, err
	}
	n.hasBody = !blankNodes(n.body)
	return n, nil
}

// stringLit returns the value of a double-quoted or raw string literal.
func stringLit(src string) (string, bool) {
	if src == "" || (src[0] != '"' && src[0] != '`') {
		return "", false
	}
	s, err := strconv.Unquote(src)
	return s, err == nil
}

func (c *compiler) slotTag(d *rDir) (node, error) {
	t := d.tag
	if c.comps == 0 {
		return nil, c.errorf(d.off, tagLabel(d)+" outside a component tag")
	}
	n := &slotNode{name: t.name, where: d.off}
	if t.nameExpr != "" {
		x, err := c.expr(strings.TrimSpace(t.nameExpr), t.nameExprOff+len(t.nameExpr)-len(strings.TrimLeft(t.nameExpr, " \t\r\n")))
		if err != nil {
			return nil, err
		}
		n.nameX = &x
	}
	var err error
	if n.attrs, n.forward, err = c.compAttrs(t.attrs); err != nil {
		return nil, err
	}
	n.body, err = c.tagBody(d.body)
	return n, err
}

// compAttrs compiles a tag's attributes; the forwarded bag is returned
// apart.
func (c *compiler) compAttrs(attrs []tagAttr) ([]compAttr, *ref, error) {
	var out []compAttr
	var forward *ref
	for _, a := range attrs {
		ca := compAttr{kind: a.kind, name: a.name, off: a.off}
		switch a.kind {
		case attrBag, attrBound:
			src := strings.TrimSpace(a.value)
			x, err := c.expr(src, a.valOff+len(a.value)-len(strings.TrimLeft(a.value, " \t\r\n")))
			if err != nil {
				return nil, nil, err
			}
			if a.kind == attrBag || a.name == "attributes" {
				forward = &x
				continue
			}
			ca.x = x
		case attrClass, attrStyle:
			n, err := c.cssOf(&rDir{off: a.off, name: a.name, args: a.value, argsOff: a.valOff}, a.kind == attrStyle)
			if err != nil {
				return nil, nil, err
			}
			ca.css = n
		case attrStatic:
			parts, err := c.attrParts(a)
			if err != nil {
				return nil, nil, err
			}
			ca.parts = parts
			var text strings.Builder
			for _, p := range parts {
				switch p := p.(type) {
				case *textNode:
					text.WriteString(p.s)
				default:
					ca.echoes = true
				}
			}
			ca.text = text.String()
		}
		out = append(out, ca)
	}
	return out, forward, nil
}

// attrParts splits a static attribute value into text and echoes.
func (c *compiler) attrParts(a tagAttr) ([]node, error) {
	src := a.value
	var out []node
	var text strings.Builder
	textAt := -1
	flush := func() {
		if textAt >= 0 {
			out = append(out, &textNode{s: text.String(), off: a.valOff + textAt})
			text.Reset()
			textAt = -1
		}
	}
	add := func(at int, s string) {
		if textAt < 0 {
			textAt = at
		}
		text.WriteString(s)
	}
	for i := 0; i < len(src); {
		if src[i] == '@' {
			if open, closing, _ := echoDelims(src[i+1:]); open != "" {
				if end := findClose(src, i+1+len(open), closing); end >= 0 {
					add(i, src[i+1:end+len(closing)])
					i = end + len(closing)
					continue
				}
			}
		}
		open, closing, raw := echoDelims(src[i:])
		if open == "" {
			add(i, src[i:i+1])
			i++
			continue
		}
		end := findClose(src, i+len(open), closing)
		if end < 0 {
			add(i, open)
			i += len(open)
			continue
		}
		x := src[i+len(open) : end]
		trimmed := strings.TrimSpace(x)
		if trimmed == "" {
			return nil, c.errorf(a.valOff+i, "empty echo "+open+" "+closing)
		}
		lead := len(x) - len(strings.TrimLeft(x, " \t\r\n"))
		flush()
		r, err := c.expr(trimmed, a.valOff+i+len(open)+lead)
		if err != nil {
			return nil, err
		}
		out = append(out, &echoNode{ref: r, raw: raw})
		i = end + len(closing)
	}
	flush()
	return out, nil
}

func (c *compiler) legacyComponent(d *rDir) (node, error) {
	xs, err := c.args(d, 1, 2, "a view name and optional data")
	if err != nil {
		return nil, err
	}
	n := &legacyNode{first: d.name == "componentFirst", name: xs[0], data: opt(xs, 1), where: d.off}
	if n.body, err = c.tagBody(d.body); err != nil {
		return nil, err
	}
	n.hasBody = !blankNodes(n.body)
	return n, nil
}

func (c *compiler) legacySlot(d *rDir) (node, error) {
	xs, err := c.args(d, 1, 2, "a slot name, and content when inline")
	if err != nil {
		return nil, err
	}
	if c.comps == 0 {
		return nil, c.errorf(d.off, "@slot outside a component")
	}
	n := &slotNode{where: d.off, value: opt(xs, 1)}
	if lit, ok := constString(xs[0]); ok {
		n.name = lit
	} else {
		n.nameX = &xs[0]
	}
	if n.value == nil {
		n.body, err = c.tagBody(d.body)
	}
	return n, err
}

// constString returns the value of an expression that is a string
// without reading any variable ("title", 'title').
func constString(x ref) (string, bool) {
	v, err := x.x.Eval(context.Background(), nil)
	s, ok := v.(string)
	return s, ok && err == nil
}

// Other directives of compiled Katana: @pushOnce, @prependOnce,
// @pushIf, @fragment and @while.
type (
	pushOnceNode struct {
		prepend bool
		name    ref
		id      *ref
		autoID  string
		body    []node
	}
	pushIfBranch struct {
		cond  *ref // nil for @elsePush
		stack ref
		body  []node
	}
	pushIfNode   struct{ branches []pushIfBranch }
	fragmentNode struct {
		name  ref
		body  []node
		where int
	}
	whileNode struct {
		cond  ref
		body  []node
		where int
	}
)

func (c *compiler) autoID(off int) string {
	e := c.t.li.errorAt(off, "", nil)
	return c.t.name + ":" + strconv.Itoa(e.Line) + ":" + strconv.Itoa(e.Col)
}

func (c *compiler) pushOnce(d *rDir) (node, error) {
	xs, err := c.args(d, 1, 2, "a stack name and an optional id")
	if err != nil {
		return nil, err
	}
	n := &pushOnceNode{prepend: d.name == "prependOnce", name: xs[0], id: opt(xs, 1)}
	if n.id == nil {
		n.autoID = c.autoID(d.off)
	}
	n.body, err = c.nodes(d.body)
	return n, err
}

// pushIfParts splits @pushIf(condition, stack): the last argument is the
// stack, the rest the condition.
func (c *compiler) pushIfParts(d *rDir) (*ref, ref, error) {
	parts := splitTop(d.args, ',')
	if len(parts) < 2 || parts[0].src == "" || parts[len(parts)-1].src == "" {
		return nil, ref{}, c.errorf(d.off, "@"+d.name+" takes a condition and a stack name")
	}
	last := parts[len(parts)-1]
	condSrc := strings.TrimRight(strings.TrimSpace(d.args[:last.off]), ",")
	cond, err := c.expr(strings.TrimSpace(condSrc), d.argsOff+parts[0].off)
	if err != nil {
		return nil, ref{}, err
	}
	stack, err := c.expr(last.src, d.argsOff+last.off)
	return &cond, stack, err
}

func (c *compiler) pushIf(d *rDir) (node, error) {
	cond, stack, err := c.pushIfParts(d)
	if err != nil {
		return nil, err
	}
	n := &pushIfNode{}
	body, err := c.nodes(d.body)
	if err != nil {
		return nil, err
	}
	n.branches = append(n.branches, pushIfBranch{cond: cond, stack: stack, body: body})
	seenElse := false
	for _, br := range d.branches {
		if seenElse {
			return nil, c.errorf(br.off, "@"+br.name+" after @elsePush")
		}
		b := pushIfBranch{}
		if br.name == "elsePushIf" {
			if b.cond, b.stack, err = c.pushIfParts(br); err != nil {
				return nil, err
			}
		} else {
			seenElse = true
			xs, err := c.args(br, 1, 1, "a stack name")
			if err != nil {
				return nil, err
			}
			b.stack = xs[0]
		}
		if b.body, err = c.nodes(br.body); err != nil {
			return nil, err
		}
		n.branches = append(n.branches, b)
	}
	return n, nil
}

func (c *compiler) fragment(d *rDir) (node, error) {
	xs, err := c.args(d, 1, 1, "a fragment name")
	if err != nil {
		return nil, err
	}
	n := &fragmentNode{name: xs[0], where: d.off}
	n.body, err = c.nodes(d.body)
	return n, err
}

func (c *compiler) while(d *rDir) (node, error) {
	x, err := c.expr(strings.TrimSpace(d.args), d.argsOff+len(d.args)-len(strings.TrimLeft(d.args, " \t\r\n")))
	if err != nil {
		return nil, err
	}
	n := &whileNode{cond: x, where: d.off}
	c.loops = append(c.loops, d.spec)
	n.body, err = c.nodes(d.body)
	c.loops = c.loops[:len(c.loops)-1]
	return n, err
}
