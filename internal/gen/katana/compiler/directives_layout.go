package compiler

import (
	"fmt"
	"go/ast"
	"go/parser"
	"strconv"
	"strings"
)

// The directives of layouts (@extends, @section, @yield…), includes
// (@include…, @each), stacks (@push, @prepend, @stack…), @once and
// fragments: the source framework's CompilesLayouts, CompilesIncludes,
// CompilesStacks, CompilesFragments and the matching conditionals.

func init() {
	single := func(d *Directive) bool { return len(splitTop(d.Args)) < 2 }
	register(
		&Spec{Name: "extends", Kind: Inline, Args: RequiredArgs, TopLevel: true, Emit: emitExtends(false)},
		&Spec{Name: "extendsFirst", Kind: Inline, Args: RequiredArgs, TopLevel: true, Emit: emitExtends(true)},
		&Spec{Name: "section", Kind: Block, Args: RequiredArgs, End: "endsection", Ends: []string{"stop", "show", "append", "overwrite"},
			BlockIf: single, Emit: emitSection},
		&Spec{Name: "yield", Kind: Inline, Args: RequiredArgs, Emit: emitNamed("w.Yield", "@yield", 1)},
		&Spec{Name: "parent", Kind: Inline, Emit: func(e *emitter, d *Directive) error {
			e.at(d.Pos)
			e.printf("w.Parent()\n")
			return nil
		}},
		&Spec{Name: "hasSection", Kind: Block, Args: RequiredArgs, End: "endif", Branches: []string{"elseif", "else"},
			Emit: emitConditional(namedCond("w.SectionFilled", false))},
		&Spec{Name: "sectionMissing", Kind: Block, Args: RequiredArgs, End: "endif", Branches: []string{"elseif", "else"},
			Emit: emitConditional(namedCond("w.SectionFilled", true))},
		&Spec{Name: "hasStack", Kind: Block, Args: RequiredArgs, End: "endif", Branches: []string{"elseif", "else"},
			Emit: emitConditional(namedCond("w.HasStack", false))},

		&Spec{Name: "include", Kind: Inline, Args: RequiredArgs, Emit: emitInclude},
		&Spec{Name: "includeIsolated", Kind: Inline, Args: RequiredArgs, Emit: emitInclude},
		&Spec{Name: "includeIf", Kind: Inline, Args: RequiredArgs, Emit: emitInclude},
		&Spec{Name: "includeWhen", Kind: Inline, Args: RequiredArgs, Emit: emitIncludeWhen},
		&Spec{Name: "includeUnless", Kind: Inline, Args: RequiredArgs, Emit: emitIncludeWhen},
		&Spec{Name: "includeFirst", Kind: Inline, Args: RequiredArgs, Emit: emitIncludeFirst},
		&Spec{Name: "each", Kind: Inline, Args: RequiredArgs, Emit: emitEach},

		&Spec{Name: "push", Kind: Block, Args: RequiredArgs, End: "endpush", BlockIf: single, Emit: emitPush("Push")},
		&Spec{Name: "prepend", Kind: Block, Args: RequiredArgs, End: "endprepend", BlockIf: single, Emit: emitPush("Prepend")},
		&Spec{Name: "pushOnce", Kind: Block, Args: RequiredArgs, End: "endPushOnce", Emit: emitPushOnce("Push")},
		&Spec{Name: "prependOnce", Kind: Block, Args: RequiredArgs, End: "endPrependOnce", Emit: emitPushOnce("Prepend")},
		&Spec{Name: "pushIf", Kind: Block, Args: RequiredArgs, End: "endPushIf", Branches: []string{"elsePushIf", "elsePush"}, Emit: emitPushIf},
		&Spec{Name: "elsePushIf", Kind: Branch, Args: RequiredArgs},
		&Spec{Name: "elsePush", Kind: Branch, Args: RequiredArgs},
		&Spec{Name: "stack", Kind: Inline, Args: RequiredArgs, Emit: emitNamed("w.Stack", "@stack", 1)},
		&Spec{Name: "once", Kind: Block, Args: OptionalArgs, End: "endonce", Emit: emitOnce},
		&Spec{Name: "fragment", Kind: Block, Args: RequiredArgs, End: "endfragment", Emit: emitFragment},
	)
	ends("endsection", "stop", "show", "append", "overwrite", "endpush", "endprepend",
		"endPushOnce", "endPrependOnce", "endPushIf", "endonce", "endfragment")
}

// arg is one top-level argument of a directive and where it starts.
type arg struct {
	src string
	pos Pos
}

// args splits a directive's arguments at top-level commas.
func (e *emitter) args(d *Directive) []arg {
	parts := splitTop(d.Args)
	out := make([]arg, len(parts))
	off := 0
	for i, p := range parts {
		lead := len(p) - len(strings.TrimLeft(p, " \t\r\n"))
		out[i] = arg{src: strings.TrimSpace(p), pos: e.t.posAt(d.ArgsPos, off+lead)}
		off += len(p) + 1
	}
	return out
}

// argCount checks the number of arguments of d.
func (e *emitter) argCount(d *Directive, least, most int, usage string) ([]arg, error) {
	a := e.args(d)
	if len(a) < least || len(a) > most || a[0].src == "" {
		return nil, &Error{Pos: d.Pos, Msg: "@" + d.Name + " takes " + usage}
	}
	for _, x := range a {
		if x.src == "" {
			return nil, &Error{Pos: d.Pos, Msg: "@" + d.Name + " takes " + usage}
		}
	}
	return a, nil
}

// stringLit returns the value of s when it is one string literal: "…",
// `…`, or '…' (the source framework's quotes, accepted for names).
func stringLit(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if len(s) < 2 || (s[0] != '"' && s[0] != '\'' && s[0] != '`') || skipLiteral(s, 0) != len(s) {
		return "", false
	}
	return unquote(s), true
}

// nameArg returns a Go string expression for a name argument: a quoted
// name ('…' accepted) or any Go expression.
func (e *emitter) nameArg(a arg, what string) (string, error) {
	if v, ok := stringLit(a.src); ok {
		return strconv.Quote(v), nil
	}
	return e.expr(a.src, a.pos, what)
}

// valueArg returns a Go expression for a value argument: a '…' string
// (the source framework's quotes) becomes a Go string, anything else must
// be Go.
func (e *emitter) valueArg(a arg, what string) (string, error) {
	if strings.HasPrefix(a.src, "'") {
		if v, ok := stringLit(a.src); ok {
			return strconv.Quote(v), nil
		}
	}
	return e.expr(a.src, a.pos, what)
}

// emitNamed emits call(name[, extra…]) for @yield and @stack: a name and
// at most extras more Go expressions.
func emitNamed(call, what string, extras int) func(e *emitter, d *Directive) error {
	return func(e *emitter, d *Directive) error {
		a, err := e.argCount(d, 1, 1+extras, "a name and an optional default")
		if err != nil {
			return err
		}
		xs := make([]string, len(a))
		if xs[0], err = e.nameArg(a[0], what+" name"); err != nil {
			return err
		}
		for i := 1; i < len(a); i++ {
			if xs[i], err = e.valueArg(a[i], what+" default"); err != nil {
				return err
			}
		}
		e.at(d.Pos)
		e.printf("%s(%s)\n", call, strings.Join(xs, ", "))
		return nil
	}
}

// namedCond returns the condition of @hasSection, @sectionMissing and
// @hasstack.
func namedCond(call string, negate bool) func(e *emitter, d *Directive) (string, error) {
	return func(e *emitter, d *Directive) (string, error) {
		a, err := e.argCount(d, 1, 1, "a name")
		if err != nil {
			return "", err
		}
		n, err := e.nameArg(a[0], "@"+d.Name+" name")
		if err != nil {
			return "", err
		}
		c := call + "(" + n + ")"
		if negate {
			c = "!" + c
		}
		return c, nil
	}
}

func emitSection(e *emitter, d *Directive) error {
	a, err := e.argCount(d, 1, 2, "a name, and content for an inline section")
	if err != nil {
		return err
	}
	name, err := e.nameArg(a[0], "@section name")
	if err != nil {
		return err
	}
	e.at(d.Pos)
	if len(a) == 2 {
		v, err := e.valueArg(a[1], "@section content")
		if err != nil {
			return err
		}
		e.printf("w.SetSection(%s, %s)\n", name, v)
		return nil
	}
	e.printf("w.StartSection(%s)\n", name)
	if err := e.nodes(d.Body); err != nil {
		return err
	}
	e.at(d.EndPos)
	switch d.EndName {
	case "show":
		e.printf("w.YieldSection()\n")
	case "append":
		e.printf("w.AppendSection()\n")
	case "overwrite":
		e.printf("w.StopSection(true)\n")
	default: // endsection, stop
		e.printf("w.StopSection(false)\n")
	}
	return nil
}

// dataArg is the data argument of @include, @extends and the like: a Go
// expression of the view's data type, or {name: value, …} keyed by the
// view's prop names.
type dataArg struct {
	expr string
	keys []keyed
}

type keyed struct {
	name, expr string
	pos        Pos
}

func (e *emitter) dataArg(a arg) (*dataArg, error) {
	src := a.src
	if !strings.HasPrefix(src, "{") || !strings.HasSuffix(src, "}") {
		x, err := e.expr(src, a.pos, "data")
		if err != nil {
			return nil, err
		}
		return &dataArg{expr: x}, nil
	}
	const pre = "__T"
	x, err := parser.ParseExpr(pre + src)
	if err != nil {
		return nil, e.goError(err, a.pos, len(pre), len(src), "data")
	}
	bad := &Error{Pos: a.pos, Msg: "data in braces is a list of prop: value pairs, as in {title: post.Title}"}
	cl, ok := x.(*ast.CompositeLit)
	if !ok {
		return nil, bad
	}
	out := &dataArg{keys: []keyed{}}
	seen := map[string]bool{}
	for _, el := range cl.Elts {
		kv, ok := el.(*ast.KeyValueExpr)
		if !ok {
			return nil, bad
		}
		id, ok := kv.Key.(*ast.Ident)
		if !ok {
			return nil, bad
		}
		if seen[id.Name] {
			return nil, &Error{Pos: a.pos, Msg: "data sets " + id.Name + " twice"}
		}
		seen[id.Name] = true
		e.rewriteHelpers(kv.Value)
		out.keys = append(out.keys, keyed{name: id.Name, expr: printNode(kv.Value), pos: e.t.posAt(a.pos, int(id.Pos())-1-len(pre))})
	}
	return out, nil
}

// dataArgAt returns the data argument at index i of a, or nil.
func (e *emitter) dataArgAt(a []arg, i int) (*dataArg, error) {
	if i >= len(a) {
		return nil, nil
	}
	return e.dataArg(a[i])
}

// returnErr wraps a call returning an error so a failing view stops the
// render, as an exception did in the source framework.
func returnErr(call string) string {
	return "if err := " + call + "; err != nil {\nreturn err\n}\n"
}

// dynamicData returns the data passed to a view found by name at run
// time: the data's expression, a map for {…} data, or nil (the view's
// defaults).
func dynamicData(data *dataArg) string {
	switch {
	case data == nil:
		return "nil"
	case data.keys == nil:
		return data.expr
	}
	var b strings.Builder
	b.WriteString("map[string]any{")
	for i, k := range data.keys {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(strconv.Quote(k.name) + ": " + k.expr)
	}
	b.WriteString("}")
	return b.String()
}

// resolve finds the view a literal name designates. In a generated
// package an unknown name is an error, or (nil, nil) when optional; for
// a template compiled alone the function is assumed from the name.
func (e *emitter) resolve(name string, pos Pos, optional bool) (*viewInfo, error) {
	name = strings.ReplaceAll(name, "/", ".")
	if e.opts.views != nil {
		if v := e.opts.views[name]; v != nil {
			return v, nil
		}
		if optional {
			return nil, nil
		}
		return nil, &Error{Pos: pos, Msg: "unknown view " + strconv.Quote(name)}
	}
	if optional {
		return nil, nil
	}
	fn, err := FuncName(name)
	if err != nil {
		return nil, &Error{Pos: pos, Msg: err.Error()}
	}
	return &viewInfo{View: name, Func: fn}, nil
}

// staticCall returns the code rendering the package view v with data.
// Without a data expression, the view's props named like props of this
// view (with the same type) are passed on, as the source framework
// passed every variable in scope; {…} data sets more and overrides them.
func (e *emitter) staticCall(v *viewInfo, data *dataArg) (string, error) {
	call := func(arg string) string { return returnErr(v.Func + "(w, " + arg + ")") }
	if data != nil && data.keys == nil {
		return call(data.expr), nil
	}
	type set struct{ field, expr string }
	var sets []set
	given := map[string]bool{}
	if data != nil {
		for _, k := range data.keys {
			field := exported(k.name)
			if v.known {
				p := v.prop(k.name)
				if p == nil {
					return "", &Error{Pos: k.pos, Msg: "view " + v.View + " has no prop " + k.name}
				}
				field = p.Field
			}
			given[k.name] = true
			sets = append(sets, set{field, k.expr})
		}
	}
	if v.known && !e.isolated {
		for _, p := range e.props {
			if tp := v.prop(p.Name); tp != nil && !given[p.Name] && tp.Type == p.Type {
				sets = append(sets, set{tp.Field, "d." + p.Field})
			}
		}
	}
	if len(sets) == 0 {
		return call(v.newData()), nil
	}
	if !v.Defaults {
		parts := make([]string, len(sets))
		for i, s := range sets {
			parts[i] = s.field + ": " + s.expr
		}
		return call(v.data() + "{" + strings.Join(parts, ", ") + "}"), nil
	}
	tmp := fmt.Sprintf("__d%d", e.id())
	var b strings.Builder
	b.WriteString("{\n" + tmp + " := " + v.newData() + "\n")
	for _, s := range sets {
		b.WriteString(tmp + "." + s.field + " = " + s.expr + "\n")
	}
	b.WriteString(call(tmp) + "}\n")
	return b.String(), nil
}

// viewCall returns the code rendering the view named by a with data. An
// optional view (@includeIf) that is not in the package renders nothing,
// or is looked up at run time when compiled alone.
func (e *emitter) viewCall(a arg, data *dataArg, optional bool) (string, error) {
	if name, ok := stringLit(a.src); ok {
		v, err := e.resolve(name, a.pos, optional)
		if err != nil {
			return "", err
		}
		if v != nil {
			return e.staticCall(v, data)
		}
		if e.opts.views != nil {
			return "", nil // @includeIf of a view the package does not have
		}
	}
	n, err := e.nameArg(a, "view name")
	if err != nil {
		return "", err
	}
	fn := "view.Include"
	if optional {
		fn = "view.IncludeIf"
	}
	return returnErr(fn + "(w, " + n + ", " + dynamicData(data) + ")"), nil
}

func emitInclude(e *emitter, d *Directive) error {
	a, err := e.argCount(d, 1, 2, "a view name and optional data")
	if err != nil {
		return err
	}
	data, err := e.dataArgAt(a, 1)
	if err != nil {
		return err
	}
	// @includeIsolated passes only the data given, not the props the
	// view shares with this one.
	e.isolated = d.Name == "includeIsolated"
	code, err := e.viewCall(a[0], data, d.Name == "includeIf")
	e.isolated = false
	if err != nil {
		return err
	}
	e.at(d.Pos)
	e.printf("%s", code)
	return nil
}

func emitIncludeWhen(e *emitter, d *Directive) error {
	a, err := e.argCount(d, 2, 3, "a condition, a view name and optional data")
	if err != nil {
		return err
	}
	cond, err := e.expr(a[0].src, a[0].pos, "@"+d.Name+" condition")
	if err != nil {
		return err
	}
	if d.Name == "includeUnless" {
		cond = "!(" + cond + ")"
	}
	if cond, err = header(cond, a[0].pos, "@"+d.Name+" condition"); err != nil {
		return err
	}
	data, err := e.dataArgAt(a, 2)
	if err != nil {
		return err
	}
	code, err := e.viewCall(a[1], data, false)
	if err != nil {
		return err
	}
	e.at(d.Pos)
	e.printf("if %s {\n%s}\n", cond, code)
	return nil
}

// firstCall returns the code rendering the first existing view of the
// names argument: a list in brackets, as in the source framework
// (["a", "b"], resolved here when every name is quoted and one is in the
// package), or a Go expression of type []string.
func (e *emitter) firstCall(a arg, data *dataArg) (string, error) {
	names := a.src
	if !strings.HasPrefix(names, "[") || !strings.HasSuffix(names, "]") || strings.HasPrefix(names, "[]") {
		x, err := e.expr(names, a.pos, "list of view names")
		if err != nil {
			return "", err
		}
		return returnErr("view.IncludeFirst(w, " + x + ", " + dynamicData(data) + ")"), nil
	}
	inner := arg{src: names[1 : len(names)-1], pos: e.t.posAt(a.pos, 1)}
	var elems []string
	var lits []string
	off := 0
	for _, p := range splitTop(inner.src) {
		lead := len(p) - len(strings.TrimLeft(p, " \t\r\n"))
		el := arg{src: strings.TrimSpace(p), pos: e.t.posAt(inner.pos, off+lead)}
		off += len(p) + 1
		if el.src == "" {
			continue
		}
		if v, ok := stringLit(el.src); ok {
			lits = append(lits, v)
		}
		x, err := e.nameArg(el, "view name")
		if err != nil {
			return "", err
		}
		elems = append(elems, x)
	}
	if len(elems) == 0 {
		return "", &Error{Pos: a.pos, Msg: "an empty list of view names"}
	}
	if len(lits) == len(elems) && e.opts.views != nil {
		for _, n := range lits {
			if v, _ := e.resolve(n, a.pos, true); v != nil {
				return e.staticCall(v, data)
			}
		}
	}
	return returnErr("view.IncludeFirst(w, []string{" + strings.Join(elems, ", ") + "}, " + dynamicData(data) + ")"), nil
}

func emitIncludeFirst(e *emitter, d *Directive) error {
	a, err := e.argCount(d, 1, 2, "a list of view names and optional data")
	if err != nil {
		return err
	}
	data, err := e.dataArgAt(a, 1)
	if err != nil {
		return err
	}
	code, err := e.firstCall(a[0], data)
	if err != nil {
		return err
	}
	e.at(d.Pos)
	e.printf("%s", code)
	return nil
}

// emitExtends renders the layout after the template's body, as the
// source framework appended the layout's render to the compiled file.
func emitExtends(first bool) func(e *emitter, d *Directive) error {
	return func(e *emitter, d *Directive) error {
		a, err := e.argCount(d, 1, 2, "a view name and optional data")
		if err != nil {
			return err
		}
		if e.footer.Len() > 0 {
			return &Error{Pos: d.Pos, Msg: "a template extends one layout"}
		}
		data, err := e.dataArgAt(a, 1)
		if err != nil {
			return err
		}
		var code string
		if first {
			code, err = e.firstCall(a[0], data)
		} else {
			code, err = e.viewCall(a[0], data, false)
		}
		if err != nil {
			return err
		}
		e.footer.WriteString(e.lineComment(d.Pos) + code)
		return nil
	}
}

// lineComment returns the line directive for pos, when enabled.
func (e *emitter) lineComment(pos Pos) string {
	if !e.opts.LineDirectives || pos.Line == 0 {
		return ""
	}
	return fmt.Sprintf("/*line %s:%d:%d*/", pos.File, pos.Line, pos.Col)
}

// emitEach renders a view for each item (@each(view, items, "item"[,
// empty])): the view gets the item in its prop named item, and the key
// in its prop key when it has one. With no items, empty is rendered: a
// view name, or text after "raw|".
func emitEach(e *emitter, d *Directive) error {
	a, err := e.argCount(d, 3, 4, "a view name, the items, the item's prop name and an optional empty view")
	if err != nil {
		return err
	}
	items, err := e.expr(a[1].src, a[1].pos, "@each items")
	if err != nil {
		return err
	}
	item, ok := stringLit(a[2].src)
	if !ok || !isIdent(item) {
		return &Error{Pos: a[2].pos, Msg: "@each: the item's name must be a quoted prop name, as in \"post\""}
	}
	id := e.id()
	list, k, v := fmt.Sprintf("__items%d", id), fmt.Sprintf("__k%d", id), fmt.Sprintf("__v%d", id)
	keys := []keyed{{name: item, expr: v, pos: a[2].pos}}
	key := "_"
	var call string
	if name, isLit := stringLit(a[0].src); isLit {
		view, err := e.resolve(name, a[0].pos, false)
		if err != nil {
			return err
		}
		if view.known && view.prop("key") != nil && item != "key" {
			keys = append(keys, keyed{name: "key", expr: k})
			key = k
		}
		saved := e.props
		e.props = nil // @each passes only the item and its key
		call, err = e.staticCall(view, &dataArg{keys: keys})
		e.props = saved
		if err != nil {
			return err
		}
	} else {
		n, err := e.nameArg(a[0], "view name")
		if err != nil {
			return err
		}
		if item != "key" {
			keys = append(keys, keyed{name: "key", expr: k})
			key = k
		}
		call = returnErr("view.Include(w, " + n + ", " + dynamicData(&dataArg{keys: keys}) + ")")
	}
	var empty string
	if len(a) == 4 {
		if text, isLit := stringLit(a[3].src); isLit && strings.HasPrefix(text, "raw|") {
			empty = "w.Raw(" + strconv.Quote(strings.TrimPrefix(text, "raw|")) + ")\n"
		} else {
			saved := e.props
			e.props = nil
			empty, err = e.viewCall(a[3], nil, false)
			e.props = saved
			if err != nil {
				return err
			}
		}
	}
	e.at(d.Pos)
	e.printf("{\n%s := %s\nif len(%s) > 0 {\nfor %s, %s := range %s {\n%s}\n}", list, items, list, key, v, list, call)
	if empty != "" {
		e.printf(" else {\n%s}", empty)
	}
	e.printf("\n}\n")
	return nil
}

// emitPush emits @push/@prepend: a block captured onto the stack, or
// inline content (@push('scripts', value)).
func emitPush(kind string) func(e *emitter, d *Directive) error {
	return func(e *emitter, d *Directive) error {
		a, err := e.argCount(d, 1, 2, "a stack name, and content when inline")
		if err != nil {
			return err
		}
		name, err := e.nameArg(a[0], "@"+d.Name+" stack name")
		if err != nil {
			return err
		}
		e.at(d.Pos)
		if len(a) == 2 {
			v, err := e.valueArg(a[1], "@"+d.Name+" content")
			if err != nil {
				return err
			}
			e.printf("w.%sValue(%s, %s)\n", kind, name, v)
			return nil
		}
		return e.capturedPush(kind, name, d.Body, d.EndPos)
	}
}

func (e *emitter) capturedPush(kind, name string, body []Node, end Pos) error {
	e.printf("w.Start%s(%s)\n", kind, name)
	if err := e.nodes(body); err != nil {
		return err
	}
	e.at(end)
	e.printf("w.Stop%s()\n", kind)
	return nil
}

// onceID returns the @once id: the given expression, or one made of the
// view and the directive's position (the source framework used a UUID
// generated at compile time).
func (e *emitter) onceID(d *Directive, a *arg) (string, error) {
	if a != nil {
		return e.nameArg(*a, "@"+d.Name+" id")
	}
	return strconv.Quote(fmt.Sprintf("%s:%d:%d", e.opts.View, d.Pos.Line, d.Pos.Col)), nil
}

func emitOnce(e *emitter, d *Directive) error {
	var idArg *arg
	if d.HasArgs {
		a, err := e.argCount(d, 1, 1, "an optional id")
		if err != nil {
			return err
		}
		idArg = &a[0]
	}
	id, err := e.onceID(d, idArg)
	if err != nil {
		return err
	}
	e.at(d.Pos)
	e.printf("if w.Once(%s) {\n", id)
	if err := e.nodes(d.Body); err != nil {
		return err
	}
	e.printf("}\n")
	return nil
}

func emitPushOnce(kind string) func(e *emitter, d *Directive) error {
	return func(e *emitter, d *Directive) error {
		a, err := e.argCount(d, 1, 2, "a stack name and an optional id")
		if err != nil {
			return err
		}
		name, err := e.nameArg(a[0], "@"+d.Name+" stack name")
		if err != nil {
			return err
		}
		var idArg *arg
		if len(a) == 2 {
			idArg = &a[1]
		}
		id, err := e.onceID(d, idArg)
		if err != nil {
			return err
		}
		e.at(d.Pos)
		e.printf("if w.Once(%s) {\n", id)
		if err := e.capturedPush(kind, name, d.Body, d.EndPos); err != nil {
			return err
		}
		e.printf("}\n")
		return nil
	}
}

// pushIfParts splits @pushIf(condition, stack): the last argument is the
// stack, the rest the condition.
func (e *emitter) pushIfParts(d *Directive) (cond, stack string, err error) {
	a := e.args(d)
	if len(a) < 2 || a[0].src == "" || a[len(a)-1].src == "" {
		return "", "", &Error{Pos: d.Pos, Msg: "@" + d.Name + " takes a condition and a stack name"}
	}
	last := a[len(a)-1]
	condSrc := strings.TrimRight(strings.TrimSpace(d.Args[:last.pos.Offset-d.ArgsPos.Offset]), ",")
	if cond, err = e.expr(condSrc, d.ArgsPos, "@"+d.Name+" condition"); err != nil {
		return "", "", err
	}
	if cond, err = header(cond, d.ArgsPos, "@"+d.Name+" condition"); err != nil {
		return "", "", err
	}
	stack, err = e.nameArg(last, "@"+d.Name+" stack name")
	return cond, stack, err
}

func emitPushIf(e *emitter, d *Directive) error {
	cond, stack, err := e.pushIfParts(d)
	if err != nil {
		return err
	}
	e.at(d.Pos)
	e.printf("if %s {\n", cond)
	end := d.EndPos
	if len(d.Branches) > 0 {
		end = d.Branches[0].Pos
	}
	if err := e.capturedPush("Push", stack, d.Body, end); err != nil {
		return err
	}
	seenElse := false
	for i, br := range d.Branches {
		if seenElse {
			return &Error{Pos: br.Pos, Msg: "@" + br.Name + " after @elsePush"}
		}
		end := d.EndPos
		if i+1 < len(d.Branches) {
			end = d.Branches[i+1].Pos
		}
		e.at(br.Pos)
		if br.Name == "elsePushIf" {
			c, s, err := e.pushIfParts(br)
			if err != nil {
				return err
			}
			e.printf("} else if %s {\n", c)
			stack = s
		} else {
			seenElse = true
			a, err := e.argCount(br, 1, 1, "a stack name")
			if err != nil {
				return err
			}
			if stack, err = e.nameArg(a[0], "@elsePush stack name"); err != nil {
				return err
			}
			e.printf("} else {\n")
		}
		if err := e.capturedPush("Push", stack, br.Body, end); err != nil {
			return err
		}
	}
	e.printf("}\n")
	return nil
}

func emitFragment(e *emitter, d *Directive) error {
	a, err := e.argCount(d, 1, 1, "a fragment name")
	if err != nil {
		return err
	}
	name, err := e.nameArg(a[0], "@fragment name")
	if err != nil {
		return err
	}
	e.at(d.Pos)
	e.printf("w.StartFragment(%s)\n", name)
	if err := e.nodes(d.Body); err != nil {
		return err
	}
	e.at(d.EndPos)
	e.printf("w.StopFragment()\n")
	return nil
}
