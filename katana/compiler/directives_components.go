package compiler

import (
	"fmt"
	"strconv"
	"strings"
)

// The directives of components: component and slot tags, the older
// @component/@slot blocks, @aware, @data (class-based components) and
// the @class/@style lists — the source framework's CompilesComponents,
// ComponentTagCompiler, CompilesClasses and CompilesStyles.

func init() {
	single := func(d *Directive) bool { return len(splitTop(d.Args)) < 2 }
	register(
		&Spec{Name: "aware", Kind: Inline, Args: RequiredArgs, TopLevel: true, Check: checkProps},
		&Spec{Name: "data", Kind: Inline, Args: RequiredArgs, TopLevel: true, Check: checkData},
		&Spec{Name: "class", Kind: Inline, Args: RequiredArgs, KeepNewline: true, Emit: emitCSSList("class", "Classes")},
		&Spec{Name: "style", Kind: Inline, Args: RequiredArgs, KeepNewline: true, Emit: emitCSSList("style", "Styles")},
		&Spec{Name: "component", Kind: Block, Args: RequiredArgs, End: "endcomponent", Emit: emitLegacyComponent},
		&Spec{Name: "componentFirst", Kind: Block, Args: RequiredArgs, End: "endComponentFirst", Emit: emitLegacyComponent},
		&Spec{Name: "slot", Kind: Block, Args: RequiredArgs, End: "endslot", BlockIf: single, Emit: emitLegacySlot},
	)
	ends("endcomponent", "endComponentFirst", "endslot")
}

// compCtx is a component tag (or @component block) being emitted: its
// slots assign into the variable holding its data.
type compCtx struct {
	v    *viewInfo // nil for a component found at run time
	data string
	// setDefault names the variable an <x-slot> without a name sets, so
	// the body does not replace the default slot it filled.
	setDefault string
}

func checkData(d *Directive) error {
	name := strings.TrimSpace(d.Args)
	if !isIdent(name) {
		return &Error{Pos: d.Pos, Msg: "@data takes the name of a struct type of the views package: @data(Alert)"}
	}
	d.data = name
	return nil
}

// addData makes the template's data the hand-written type @data names:
// its exported fields are the props.
func (e *emitter) addData(d *Directive) error {
	if e.props != nil {
		return &Error{Pos: d.Pos, Msg: "@data: the template already declares @props or @data"}
	}
	e.props = append([]prop{}, e.self.Props...)
	for _, p := range e.props {
		for name, path := range p.imports {
			alias := name
			if path[strings.LastIndex(path, "/")+1:] == name {
				alias = ""
			}
			if have, ok := e.imports[path]; ok && have != alias {
				return &Error{Pos: d.Pos, Msg: "@data: field " + p.Field + " needs " + strconv.Quote(path) + " imported as " + name}
			}
			e.imports[path] = alias
		}
	}
	return nil
}

func (e *emitter) addAware(d *Directive) error {
	for _, p := range d.data.([]prop) {
		if e.self.component && componentNames[p.Name] {
			return &Error{Pos: d.Pos, Msg: "@aware: " + strconv.Quote(p.Name) + " is reserved in components"}
		}
		for _, q := range append(append([]prop{}, e.props...), e.aware...) {
			if q.Name == p.Name {
				return &Error{Pos: d.Pos, Msg: "@aware: " + p.Name + " is declared twice"}
			}
		}
		e.aware = append(e.aware, p)
	}
	return nil
}

// resolveComponent finds the view of <x-name>: components.name, then
// components.name.index, then components.name.<last segment>. A
// template compiled alone assumes components.name.
func (e *emitter) resolveComponent(name string, pos Pos) (*viewInfo, error) {
	base := "components." + strings.NewReplacer(":", ".", "/", ".").Replace(name)
	if e.opts.views == nil {
		fn, err := FuncName(base)
		if err != nil {
			return nil, &Error{Pos: pos, Msg: err.Error()}
		}
		return &viewInfo{View: base, Func: fn, component: true}, nil
	}
	last := base[strings.LastIndex(base, ".")+1:]
	for _, view := range []string{base, base + ".index", base + "." + last} {
		if v := e.opts.views[view]; v != nil {
			return v, nil
		}
	}
	path := strings.ReplaceAll(strings.TrimPrefix(base, "components."), ".", "/")
	return nil, &Error{Pos: pos, Msg: "unknown component <x-" + name + "> (no components/" + path + Suffix + ")"}
}

func emitComponentTag(e *emitter, d *Directive) error {
	t := d.data.(*tag)
	if t.name == "dynamic-component" {
		return e.dynamicComponent(d, t)
	}
	if strings.Contains(t.name, "::") {
		// <x-ns::name> is found at run time: the views of a namespace
		// come from another package (mail::button), and the source
		// framework's replaceNamespace can point it elsewhere per render.
		return e.runtimeComponent(d, strconv.Quote(t.name), t.attrs)
	}
	v, err := e.resolveComponent(t.name, d.Pos)
	if err != nil {
		return err
	}
	return e.componentCall(d, t.attrs, v)
}

// attrParts splits a static attribute value into text and echoes.
func (e *emitter) attrParts(a tagAttr) ([]Node, error) {
	src := a.value
	var out []Node
	var text strings.Builder
	textAt := -1
	flush := func() {
		if textAt >= 0 {
			out = append(out, &Text{Pos: e.t.posAt(a.valPos, textAt), Value: text.String()})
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
		expr := src[i+len(open) : end]
		trimmed := strings.TrimSpace(expr)
		if trimmed == "" {
			return nil, &Error{Pos: e.t.posAt(a.valPos, i), Msg: "empty echo " + open + " " + closing}
		}
		lead := len(expr) - len(strings.TrimLeft(expr, " \t\r\n"))
		flush()
		out = append(out, &Echo{Pos: e.t.posAt(a.valPos, i), Expr: trimmed, ExprPos: e.t.posAt(a.valPos, i+len(open)+lead), Raw: raw})
		i = end + len(closing)
	}
	flush()
	return out, nil
}

// staticValue returns a Go expression for a static attribute value: an
// HTML value (its echoes escaped), or with asString the text (echoes
// unescaped). A value with echoes is rendered into a variable first.
func (e *emitter) staticValue(a tagAttr, asString bool) (string, error) {
	parts, err := e.attrParts(a)
	if err != nil {
		return "", err
	}
	echoes := false
	var text strings.Builder
	for _, n := range parts {
		switch n := n.(type) {
		case *Text:
			text.WriteString(n.Value)
		case *Echo:
			echoes = true
		}
	}
	if !echoes {
		if asString {
			return strconv.Quote(text.String()), nil
		}
		return "katana.HTML(" + strconv.Quote(text.String()) + ")", nil
	}
	id := e.id()
	m, v := fmt.Sprintf("__m%d", id), fmt.Sprintf("__v%d", id)
	e.printf("%s := w.Mark()\n", m)
	for _, n := range parts {
		switch n := n.(type) {
		case *Text:
			e.raw(n.Pos, n.Value)
		case *Echo:
			x, err := e.expr(n.Expr, n.ExprPos, "expression")
			if err != nil {
				return "", err
			}
			fn := "Escape"
			if n.Raw || asString {
				fn = "Unescaped"
			}
			e.at(n.Pos)
			e.printf("katana.%s(w, %s)\n", fn, x)
		}
	}
	e.printf("%s := w.TakeHTML(%s)\n", v, m)
	if asString {
		return "string(" + v + ")", nil
	}
	return v, nil
}

// attrValue returns the value an attribute adds to the attribute bag.
func (e *emitter) attrValue(a tagAttr) (string, error) {
	switch a.kind {
	case attrBound:
		return e.valueArg(arg{src: strings.TrimSpace(a.value), pos: a.valPos}, "attribute :"+a.name)
	case attrFlag:
		return "true", nil
	case attrClass:
		return e.cssList(a.value, a.valPos, "Classes")
	case attrStyle:
		return e.cssList(a.value, a.valPos, "Styles")
	}
	return e.staticValue(a, false)
}

// propValue returns the value an attribute gives a prop of the
// component's data.
func (e *emitter) propValue(a tagAttr, p prop, v *viewInfo) (string, error) {
	hint := func(msg string) error {
		return &Error{Pos: a.pos, Msg: "prop " + p.Name + " of component " + v.View + " is " + p.Type + ": " + msg}
	}
	switch a.kind {
	case attrStatic:
		switch p.Type {
		case "string":
			return e.staticValue(a, true)
		case "katana.HTML", "any", "interface{}":
			return e.staticValue(a, false)
		case "katana.Slot":
			x, err := e.staticValue(a, false)
			if err != nil {
				return "", err
			}
			return "katana.NewSlot(" + x + ", katana.Attributes{})", nil
		}
		return "", hint("bind a Go value with :" + a.name + "=\"…\"")
	case attrFlag:
		switch p.Type {
		case "bool", "any", "interface{}":
			return "true", nil
		}
		return "", hint("give it a value")
	}
	return e.attrValue(a)
}

// bagExpr returns the attribute bag of attrs (katana.Attr literals),
// merged into a forwarded bag when there is one.
func bagExpr(attrs []string, forward string) string {
	if forward != "" {
		if !isIdent(forward) {
			forward = "(" + forward + ")"
		}
		return forward + ".Merge(" + strings.Join(attrs, ", ") + ")"
	}
	if len(attrs) == 0 {
		return "katana.Attributes{}"
	}
	return "katana.NewAttributes(" + strings.Join(attrs, ", ") + ")"
}

func attrLit(key, value string) string {
	return "katana.Attr{Key: " + strconv.Quote(key) + ", Value: " + value + "}"
}

// componentCall emits a static component call: the data with its props,
// the attribute bag, the slots and the call.
func (e *emitter) componentCall(d *Directive, attrs []tagAttr, v *viewInfo) error {
	c := fmt.Sprintf("__c%d", e.id())
	e.at(d.Pos)
	e.printf("{\n")
	type set struct{ field, expr, key string }
	var sets []set
	var bag []string
	forward := ""
	var given uint64
	seen := map[int]bool{}
	for _, a := range attrs {
		if a.kind == attrBag || (a.kind == attrBound && a.name == "attributes") {
			x, err := e.expr(a.value, a.valPos, "attribute bag")
			if err != nil {
				return err
			}
			forward = x
			continue
		}
		i := -1
		if v.known && a.kind != attrClass && a.kind != attrStyle {
			i = v.propIndex(a.name)
		}
		if i < 0 {
			x, err := e.attrValue(a)
			if err != nil {
				return err
			}
			bag = append(bag, attrLit(a.name, x))
			continue
		}
		if seen[i] {
			return &Error{Pos: a.pos, Msg: "component " + v.View + ": prop " + v.Props[i].Name + " is set twice"}
		}
		seen[i] = true
		x, err := e.propValue(a, v.Props[i], v)
		if err != nil {
			return err
		}
		sets = append(sets, set{v.Props[i].Field, x, a.name})
		if i < 64 {
			given |= 1 << i
		}
	}
	e.printf("%s := %s\n", c, v.newData())
	for _, s := range sets {
		e.printf("%s.%s = %s\n", c, s.field, s.expr)
	}
	if len(bag) > 0 || forward != "" {
		e.printf("%s.Attributes = %s\n", c, bagExpr(bag, forward))
		if forward != "" && v.known && len(v.Props) > 0 {
			e.printf("%s", returnErr(fmt.Sprintf("take%sProps(&%s, %d)", v.Func, c, given)))
		}
	}
	if e.opts.aware {
		args := []string{c + ".Attributes"}
		for _, s := range sets {
			args = append(args, attrLit(s.key, c+"."+s.field))
		}
		e.printf("w.PushComponent(%s)\n", strings.Join(args, ", "))
	}
	if err := e.tagBody(d, &compCtx{v: v, data: c}); err != nil {
		return err
	}
	e.at(d.Pos)
	e.printf("%s", returnErr(v.Func+"(w, "+c+")"))
	if e.opts.aware {
		e.printf("w.PopComponent()\n")
	}
	e.printf("}\n")
	return nil
}

// dynamicComponent emits <x-dynamic-component :component="name" …>: the
// component is found at run time and every attribute goes into its bag
// (view.Component takes its props out). A literal name is resolved like
// a static tag.
func (e *emitter) dynamicComponent(d *Directive, t *tag) error {
	var name *tagAttr
	var rest []tagAttr
	for i, a := range t.attrs {
		if a.name == "component" && (a.kind == attrStatic || a.kind == attrBound) && name == nil {
			name = &t.attrs[i]
			continue
		}
		rest = append(rest, a)
	}
	if name == nil {
		return &Error{Pos: d.Pos, Msg: "<x-dynamic-component> needs the component's name: component=\"alert\" or :component=\"name\""}
	}
	lit, isLit := name.value, name.kind == attrStatic && !strings.Contains(name.value, "{{") && !strings.Contains(name.value, "{!!")
	if name.kind == attrBound {
		lit, isLit = stringLit(name.value)
	}
	if isLit {
		v, err := e.resolveComponent(lit, name.valPos)
		if err != nil {
			return err
		}
		return e.componentCall(d, rest, v)
	}
	nameExpr, err := e.expr(name.value, name.valPos, "component name")
	if err != nil {
		return err
	}
	return e.runtimeComponent(d, nameExpr, rest)
}

// runtimeComponent emits a component found at run time by view.Component
// from the name nameExpr evaluates to: every attribute goes into its bag
// and view.Component takes the props out.
func (e *emitter) runtimeComponent(d *Directive, nameExpr string, rest []tagAttr) error {
	var err error
	c := fmt.Sprintf("__c%d", e.id())
	e.at(d.Pos)
	e.printf("{\nvar %s katana.Component\n", c)
	var bag []string
	forward := ""
	for _, a := range rest {
		if a.kind == attrBag || (a.kind == attrBound && a.name == "attributes") {
			if forward, err = e.expr(a.value, a.valPos, "attribute bag"); err != nil {
				return err
			}
			continue
		}
		x, err := e.attrValue(a)
		if err != nil {
			return err
		}
		bag = append(bag, attrLit(a.name, x))
	}
	if len(bag) > 0 || forward != "" {
		e.printf("%s.Attributes = %s\n", c, bagExpr(bag, forward))
	}
	if e.opts.aware {
		e.printf("w.PushComponent(%s.Attributes)\n", c)
	}
	if err := e.tagBody(d, &compCtx{data: c}); err != nil {
		return err
	}
	e.at(d.Pos)
	e.printf("%s", returnErr(fmt.Sprintf("view.Component(w, %s, %s.Attributes, %s.Slot, %s.Slots)", nameExpr, c, c, c)))
	if e.opts.aware {
		e.printf("w.PopComponent()\n")
	}
	e.printf("}\n")
	return nil
}

// tagBody emits a component's content: the named slots it holds, and
// the rest captured as the default slot.
func (e *emitter) tagBody(d *Directive, ctx *compCtx) error {
	if blank(d.Body) {
		return nil
	}
	id := e.id()
	m := fmt.Sprintf("__m%d", id)
	if setsDefaultSlot(d.Body) {
		ctx.setDefault = fmt.Sprintf("__set%d", id)
		e.printf("%s := false\n", ctx.setDefault)
	}
	e.printf("%s := w.Mark()\n", m)
	e.comps = append(e.comps, ctx)
	err := e.nodes(d.Body)
	e.comps = e.comps[:len(e.comps)-1]
	if err != nil {
		return err
	}
	e.at(d.EndPos)
	if ctx.setDefault != "" {
		e.printf("if s := w.TakeSlot(%s, katana.Attributes{}); !%s {\n%s.Slot = s\n}\n", m, ctx.setDefault, ctx.data)
	} else {
		e.printf("%s.Slot = w.TakeSlot(%s, katana.Attributes{})\n", ctx.data, m)
	}
	return nil
}

// blank reports whether ns is only white space.
func blank(ns []Node) bool {
	for _, n := range ns {
		t, ok := n.(*Text)
		if !ok || strings.TrimSpace(t.Value) != "" {
			return false
		}
	}
	return true
}

// setsDefaultSlot reports whether ns holds an <x-slot> without a name
// for the enclosing component (not inside a nested component).
func setsDefaultSlot(ns []Node) bool {
	for _, n := range ns {
		d, ok := n.(*Directive)
		if !ok || d.spec == componentSpec || d.Name == "component" || d.Name == "componentFirst" {
			continue
		}
		if t, ok := d.data.(*tag); ok && d.spec == slotSpec && t.nameExpr == "" && t.name == "slot" {
			return true
		}
		if setsDefaultSlot(d.Body) {
			return true
		}
		for _, b := range d.Branches {
			if setsDefaultSlot(b.Body) {
				return true
			}
		}
	}
	return false
}

func emitSlotTag(e *emitter, d *Directive) error {
	t := d.data.(*tag)
	if len(e.comps) == 0 {
		return &Error{Pos: d.Pos, Msg: tagLabel(d) + " outside a component tag"}
	}
	ctx := e.comps[len(e.comps)-1]
	e.at(d.Pos)
	e.printf("{\n")
	var bag []string
	forward := ""
	for _, a := range t.attrs {
		if a.kind == attrBag || (a.kind == attrBound && a.name == "attributes") {
			x, err := e.expr(a.value, a.valPos, "attribute bag")
			if err != nil {
				return err
			}
			forward = x
			continue
		}
		x, err := e.attrValue(a)
		if err != nil {
			return err
		}
		bag = append(bag, attrLit(a.name, x))
	}
	nameExpr := ""
	if t.nameExpr != "" {
		x, err := e.expr(t.nameExpr, t.nameExprPos, "slot name")
		if err != nil {
			return err
		}
		nameExpr = x
	}
	m := fmt.Sprintf("__m%d", e.id())
	e.printf("%s := w.Mark()\n", m)
	if err := e.nodes(d.Body); err != nil {
		return err
	}
	e.at(d.EndPos)
	value := "w.TakeSlot(" + m + ", " + bagExpr(bag, forward) + ")"
	if err := e.assignSlot(ctx, t.name, nameExpr, value, d.Pos); err != nil {
		return err
	}
	e.printf("}\n")
	return nil
}

// assignSlot stores a slot's value: into the prop of its name (a Slot,
// or HTML, prop), into the default slot for the name "slot", else into
// the component's Slots; nameExpr is a slot name known at run time.
func (e *emitter) assignSlot(ctx *compCtx, name, nameExpr, value string, pos Pos) error {
	if nameExpr == "" && name == "slot" {
		e.printf("%s.Slot = %s\n", ctx.data, value)
		if ctx.setDefault != "" {
			e.printf("%s = true\n", ctx.setDefault)
		}
		return nil
	}
	if nameExpr == "" && ctx.v != nil && ctx.v.known {
		if i := ctx.v.propIndex(name); i >= 0 {
			p := ctx.v.Props[i]
			switch p.Type {
			case "katana.Slot", "any", "interface{}":
				e.printf("%s.%s = %s\n", ctx.data, p.Field, value)
			case "katana.HTML":
				e.printf("%s.%s = %s.ToHTML()\n", ctx.data, p.Field, value)
			default:
				return &Error{Pos: pos, Msg: "slot " + name + ": prop " + p.Name + " of " + ctx.v.View + " is " + p.Type + "; a slot fills a katana.Slot or katana.HTML prop"}
			}
			return nil
		}
	}
	key := nameExpr
	if key == "" {
		key = strconv.Quote(name)
	}
	e.printf("if %s.Slots == nil {\n%s.Slots = map[string]katana.Slot{}\n}\n%s.Slots[%s] = %s\n", ctx.data, ctx.data, ctx.data, key, value)
	return nil
}

// emitLegacyComponent emits @component(name, data) … @endcomponent and
// @componentFirst(names, data) … @endComponentFirst: the view is named
// in full, its content and @slot blocks are its slots.
func emitLegacyComponent(e *emitter, d *Directive) error {
	a, err := e.argCount(d, 1, 2, "a view name and optional data")
	if err != nil {
		return err
	}
	data, err := e.dataArgAt(a, 1)
	if err != nil {
		return err
	}
	var v *viewInfo
	if d.Name == "componentFirst" {
		v, err = e.firstStatic(a[0])
	} else if name, ok := stringLit(a[0].src); ok {
		v, err = e.resolve(name, a[0].pos, false)
	}
	if err != nil {
		return err
	}
	if v == nil {
		return e.legacyDynamic(d, a[0], data)
	}
	if v.known && !v.component && !blank(d.Body) {
		return &Error{Pos: d.Pos, Msg: "@" + d.Name + ": view " + v.View + " is not a component (it takes no slots)"}
	}
	c := fmt.Sprintf("__c%d", e.id())
	e.at(d.Pos)
	e.printf("{\n")
	switch {
	case data != nil && data.keys == nil:
		e.printf("%s := %s\n", c, data.expr)
	default:
		e.printf("%s := %s\n", c, v.newData())
		if data != nil {
			for _, k := range data.keys {
				field := exported(k.name)
				if v.known {
					p := v.prop(k.name)
					if p == nil {
						return &Error{Pos: k.pos, Msg: "view " + v.View + " has no prop " + k.name}
					}
					field = p.Field
				}
				e.printf("%s.%s = %s\n", c, field, k.expr)
			}
		}
	}
	if err := e.tagBody(d, &compCtx{v: v, data: c}); err != nil {
		return err
	}
	e.printf("%s}\n", returnErr(v.Func+"(w, "+c+")"))
	return nil
}

// firstStatic returns the first view of a literal list of names that
// the package has, or nil when the list is not literal or none is
// known.
func (e *emitter) firstStatic(a arg) (*viewInfo, error) {
	names := a.src
	if !strings.HasPrefix(names, "[") || !strings.HasSuffix(names, "]") || e.opts.views == nil {
		return nil, nil
	}
	for _, p := range splitTop(names[1 : len(names)-1]) {
		n, ok := stringLit(p)
		if !ok {
			return nil, nil
		}
		if v, _ := e.resolve(n, a.pos, true); v != nil {
			return v, nil
		}
	}
	return nil, nil
}

// legacyDynamic emits a @component block whose view is found at run
// time: the data, the slot and the named slots go by name.
func (e *emitter) legacyDynamic(d *Directive, name arg, data *dataArg) error {
	typed := data != nil && data.keys == nil
	if typed && !blank(d.Body) {
		return &Error{Pos: d.Pos, Msg: "@" + d.Name + ": slots need data in braces ({prop: value}) when the view is found at run time"}
	}
	c := fmt.Sprintf("__c%d", e.id())
	e.at(d.Pos)
	e.printf("{\n")
	arg := dynamicData(data)
	if !typed {
		e.printf("var %s katana.Component\n", c)
		if err := e.tagBody(d, &compCtx{data: c}); err != nil {
			return err
		}
		keys := append(append([]keyed{}, dataKeys(data)...), keyed{name: "slot", expr: c + ".Slot"}, keyed{name: "slots", expr: c + ".Slots"})
		arg = dynamicData(&dataArg{keys: keys})
	}
	var call string
	if d.Name == "componentFirst" {
		code, err := e.firstCall(name, &dataArg{expr: arg})
		if err != nil {
			return err
		}
		e.printf("%s}\n", code)
		return nil
	}
	n, err := e.nameArg(name, "view name")
	if err != nil {
		return err
	}
	call = "view.Include(w, " + n + ", " + arg + ")"
	e.printf("%s}\n", returnErr(call))
	return nil
}

func dataKeys(d *dataArg) []keyed {
	if d == nil {
		return nil
	}
	return d.keys
}

// emitLegacySlot emits @slot(name) … @endslot and @slot(name, value)
// inside a component.
func emitLegacySlot(e *emitter, d *Directive) error {
	a, err := e.argCount(d, 1, 2, "a slot name, and content when inline")
	if err != nil {
		return err
	}
	if len(e.comps) == 0 {
		return &Error{Pos: d.Pos, Msg: "@slot outside a component"}
	}
	ctx := e.comps[len(e.comps)-1]
	name, nameExpr := "", ""
	if lit, ok := stringLit(a[0].src); ok {
		name = lit
	} else if nameExpr, err = e.expr(a[0].src, a[0].pos, "slot name"); err != nil {
		return err
	}
	e.at(d.Pos)
	e.printf("{\n")
	var value string
	if len(a) == 2 {
		x, err := e.valueArg(a[1], "@slot content")
		if err != nil {
			return err
		}
		value = "katana.SlotOf(" + x + ")"
	} else {
		m := fmt.Sprintf("__m%d", e.id())
		e.printf("%s := w.Mark()\n", m)
		if err := e.nodes(d.Body); err != nil {
			return err
		}
		e.at(d.EndPos)
		value = "w.TakeSlot(" + m + ", katana.Attributes{})"
	}
	if err := e.assignSlot(ctx, name, nameExpr, value, d.Pos); err != nil {
		return err
	}
	e.printf("}\n")
	return nil
}

// cssList returns the Go for a class or style list: a list in brackets
// as the source framework wrote it (['p-4', 'font-bold' => active]),
// each item a string or "item => condition", or Go arguments for
// katana.Classes / katana.Styles.
func (e *emitter) cssList(src string, pos Pos, fn string) (string, error) {
	s := strings.TrimSpace(src)
	lead := len(src) - len(strings.TrimLeft(src, " \t\r\n"))
	if s == "[]" {
		return "katana." + fn + "()", nil
	}
	if !strings.HasPrefix(s, "[") || !strings.HasSuffix(s, "]") || strings.HasPrefix(s, "[]") {
		xs, err := e.exprList(src, pos, fn+" list")
		if err != nil {
			return "", err
		}
		return "katana." + fn + "(" + strings.Join(xs, ", ") + ")", nil
	}
	var items []string
	off := lead + 1
	for _, part := range splitTop(s[1 : len(s)-1]) {
		at := e.t.posAt(pos, off+len(part)-len(strings.TrimLeft(part, " \t\r\n")))
		off += len(part) + 1
		item := strings.TrimSpace(part)
		if item == "" {
			continue
		}
		if k := topArrow(item); k >= 0 {
			val, err := e.valueArg(arg{src: strings.TrimSpace(item[:k]), pos: at}, fn+" item")
			if err != nil {
				return "", err
			}
			condSrc := item[k+2:]
			cond, err := e.expr(condSrc, e.t.posAt(at, k+2), fn+" condition")
			if err != nil {
				return "", err
			}
			items = append(items, "katana.When("+cond+", "+val+")")
			continue
		}
		val, err := e.valueArg(arg{src: item, pos: at}, fn+" item")
		if err != nil {
			return "", err
		}
		items = append(items, val)
	}
	return "katana." + fn + "(" + strings.Join(items, ", ") + ")", nil
}

// topArrow returns the offset of the first top-level "=>" in s, or -1.
func topArrow(s string) int {
	depth := 0
	for j := 0; j+1 < len(s); {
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
		case '=':
			if depth == 0 && s[j+1] == '>' {
				return j
			}
		}
		j++
	}
	return -1
}

// emitCSSList emits @class(…) and @style(…): the attribute with its
// list.
func emitCSSList(attr, fn string) func(e *emitter, d *Directive) error {
	return func(e *emitter, d *Directive) error {
		x, err := e.cssList(d.Args, d.ArgsPos, fn)
		if err != nil {
			return err
		}
		e.raw(d.Pos, attr+`="`)
		e.at(d.Pos)
		e.printf("katana.EscapeAttr(w, %s)\n", x)
		e.raw(d.Pos, `"`)
		return nil
	}
}
