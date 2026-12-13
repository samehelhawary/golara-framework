package dynamic

import (
	"errors"
	"strings"

	"github.com/samehelhawary/golara-framework/katana"
	"github.com/samehelhawary/golara-framework/katana/expr"
)

// compState is a component tag (or @component block) being rendered:
// the slots its content fills.
type compState struct {
	view       string
	props      []prop // the props slots may fill (static tags)
	given      map[string]any
	slot       katana.Slot
	defaultSet bool // an <x-slot> without a name set slot
	slots      map[string]katana.Slot
}

// resolved is what a component tag names: a template or a Go component.
type resolved struct {
	t    *Template
	goc  Component
	view string
}

// resolveComponent finds the component name (a tag's name): a
// registered Go component, else the template components.name, then
// components.name.index, then components.name.<last segment>; a
// namespaced name ns::name tries ns::components.name (and its forms),
// then ns::name.
func (r *renderer) resolveComponent(t *Template, off int, name string) (resolved, error) {
	key := componentKey(name)
	if c, ok := r.cfg.components[key]; ok {
		return resolved{goc: c, view: key}, nil
	}
	r.set.mu.Lock()
	ct, ok := r.set.comps[key]
	r.set.mu.Unlock()
	if ok {
		return resolved{t: ct, view: ct.name}, nil
	}
	var bases []string
	if ns, rest, namespaced := strings.Cut(key, "::"); namespaced {
		bases = []string{ns + "::components." + rest, ns + "::" + rest}
	} else {
		bases = []string{"components." + key}
	}
	var tried []string
	for _, base := range bases {
		last := base[strings.LastIndexAny(base, ".:")+1:]
		for _, v := range []string{base, base + ".index", base + "." + last} {
			tried = append(tried, v)
			ct, err := r.load(v)
			if err == nil {
				r.set.mu.Lock()
				if r.set.comps == nil {
					r.set.comps = map[string]*Template{}
				}
				r.set.comps[key] = ct
				r.set.mu.Unlock()
				return resolved{t: ct, view: ct.name}, nil
			}
			if !errors.Is(err, ErrNotFound) {
				var te *Error
				if errors.As(err, &te) {
					return resolved{}, err
				}
				return resolved{}, t.li.errorAt(off, err.Error(), err)
			}
		}
	}
	msg := "unknown component <x-" + name + "> (no template " + strings.Join(tried, ", ") + ")"
	if r.cfg.loader == nil {
		msg += ": pass dynamic.WithTemplates, dynamic.WithLoader or dynamic.WithComponents"
	}
	return resolved{}, t.li.errorAt(off, msg, ErrNotFound)
}

// propIndex returns the index of the prop an attribute name sets: the
// prop named like the attribute in camel-case (user-id and userId set
// userId), else the one named so ignoring case; -1 when none.
func propIndex(props []prop, attr string) int {
	name := camel(attr)
	for i := range props {
		if props[i].name == name {
			return i
		}
	}
	for i := range props {
		if strings.EqualFold(props[i].name, name) {
			return i
		}
	}
	return -1
}

// convert converts a value a component receives to the type its @props
// declares, as compiled components do (katana.As); values of types it
// does not know, and untyped props, are kept as they are.
func convert(typ string, v any) (any, bool) {
	switch typ {
	case "", "any", "interface{}":
		return v, true
	case "string":
		return as[string](v)
	case "katana.HTML":
		return as[katana.HTML](v)
	case "katana.Slot":
		return as[katana.Slot](v)
	case "katana.Attributes":
		a, ok := v.(katana.Attributes)
		return a, ok
	case "bool":
		return as[bool](v)
	case "int":
		return as[int](v)
	case "int8":
		return as[int8](v)
	case "int16":
		return as[int16](v)
	case "int32", "rune":
		return as[int32](v)
	case "int64":
		return as[int64](v)
	case "uint":
		return as[uint](v)
	case "uint8", "byte":
		return as[uint8](v)
	case "uint16":
		return as[uint16](v)
	case "uint32":
		return as[uint32](v)
	case "uint64":
		return as[uint64](v)
	case "float32":
		return as[float32](v)
	case "float64":
		return as[float64](v)
	}
	return v, true
}

func as[T any](v any) (any, bool) {
	x, ok := katana.As[T](v)
	return x, ok
}

// zeroOf returns the zero value of a prop's type, which a component
// prop without a value or default holds (nil for other types).
func zeroOf(typ string) any {
	switch typ {
	case "string":
		return ""
	case "bool":
		return false
	case "int", "int8", "int16", "int32", "int64", "uint", "uint8", "uint16", "uint32", "uint64", "rune", "byte":
		return 0
	case "float32", "float64":
		return 0.0
	case "katana.HTML":
		return katana.HTML("")
	case "katana.Slot":
		return katana.Slot{}
	case "katana.Attributes":
		return katana.Attributes{}
	}
	return nil
}

// fillsWithSlot reports whether a slot fills a prop of type typ.
func fillsWithSlot(typ string) bool {
	switch typ {
	case "", "katana.Slot", "any", "interface{}", "katana.HTML":
		return true
	}
	return false
}

// staticValue renders a static attribute value: HTML with its echoes
// escaped, or with asString the text with echoes unescaped.
func (r *renderer) staticValue(t *Template, a *compAttr, sc *scope, asString bool) (any, error) {
	if !a.echoes {
		if asString {
			return a.text, nil
		}
		return katana.HTML(a.text), nil
	}
	m := r.w.Mark()
	for _, p := range a.parts {
		switch p := p.(type) {
		case *textNode:
			r.w.Raw(p.s)
		case *echoNode:
			v, err := r.eval(t, p.ref, sc)
			if err != nil {
				r.w.TakeHTML(m)
				return nil, err
			}
			if p.raw || asString {
				katana.Unescaped(r.w, v)
			} else {
				katana.Escape(r.w, v)
			}
		}
	}
	h := r.w.TakeHTML(m)
	if asString {
		return string(h), nil
	}
	return h, nil
}

// attrValue returns the value an attribute adds to the attribute bag.
func (r *renderer) attrValue(t *Template, a *compAttr, sc *scope) (any, error) {
	switch a.kind {
	case attrBound:
		return r.eval(t, a.x, sc)
	case attrFlag:
		return true, nil
	case attrClass, attrStyle:
		return r.cssList(t, a.css, sc)
	}
	return r.staticValue(t, a, sc, false)
}

// propValue returns the value an attribute gives a prop of the
// component; set is false for a nil value, which leaves the default.
func (r *renderer) propValue(t *Template, a *compAttr, p prop, view string, sc *scope) (v any, set bool, err error) {
	fail := func(msg string) error {
		return t.li.errorAt(a.off, "prop "+p.name+" of component "+view+" is "+p.typ+": "+msg, expr.ErrType)
	}
	switch a.kind {
	case attrStatic:
		switch p.typ {
		case "string":
			v, err = r.staticValue(t, a, sc, true)
			return v, err == nil, err
		case "katana.HTML", "any", "interface{}", "":
			v, err = r.staticValue(t, a, sc, false)
			return v, err == nil, err
		case "katana.Slot":
			h, err := r.staticValue(t, a, sc, false)
			if err != nil {
				return nil, false, err
			}
			return katana.NewSlot(h.(katana.HTML), katana.Attributes{}), true, nil
		}
		h, err := r.staticValue(t, a, sc, false)
		if err != nil {
			return nil, false, err
		}
		cv, ok := convert(p.typ, h)
		if !ok {
			return nil, false, fail("bind a value with :" + a.name + "=\"…\"")
		}
		return cv, true, nil
	case attrFlag:
		switch p.typ {
		case "bool", "any", "interface{}", "":
			return true, true, nil
		}
		return nil, false, fail("give it a value")
	}
	v, err = r.attrValue(t, a, sc)
	if err != nil || v == nil {
		return nil, false, err
	}
	cv, ok := convert(p.typ, v)
	if !ok {
		return nil, false, fail("the value is " + kindOf(v))
	}
	return cv, true, nil
}

// kindOf names the type of a value in messages.
func kindOf(v any) string {
	switch v.(type) {
	case nil:
		return "nil"
	case string:
		return "a string"
	case katana.HTML:
		return "HTML"
	case bool:
		return "a bool"
	case int, int64, float64:
		return "a number"
	case []any:
		return "a list"
	case map[string]any:
		return "a map"
	case katana.Slot:
		return "a slot"
	case katana.Attributes:
		return "an attribute bag"
	}
	return "a value of another type"
}

// bagOf builds a tag's attribute bag: its attributes merged into the
// forwarded bag, when there is one.
func (r *renderer) bagOf(t *Template, forward *ref, attrs []katana.Attr, sc *scope) (katana.Attributes, error) {
	if forward == nil {
		if len(attrs) == 0 {
			return katana.Attributes{}, nil
		}
		return katana.NewAttributes(attrs...), nil
	}
	v, err := r.eval(t, *forward, sc)
	if err != nil {
		return katana.Attributes{}, err
	}
	var bag katana.Attributes
	switch x := v.(type) {
	case katana.Attributes:
		bag = x
	case nil:
	case map[string]any:
		bag = katana.AttributesOf(sortedPairs(x)...)
	default:
		return katana.Attributes{}, t.li.errorAt(forward.at(), "the forwarded attributes must be an attribute bag or a map, not "+kindOf(v), expr.ErrType)
	}
	defs := make([]any, len(attrs))
	for i, a := range attrs {
		defs[i] = a
	}
	return bag.Merge(defs...), nil
}

// sortedPairs returns a map's entries as katana.Attr values by key.
func sortedPairs(m map[string]any) []any {
	out := make([]any, 0, len(m))
	_ = expr.Iterate(m, func(k, v any) error {
		out = append(out, katana.Attr{Key: k.(string), Value: v})
		return nil
	})
	return out
}

// takeProps moves the props found in bag (by name or in kebab-case)
// into given, except those already given, as generated components do;
// with slots, a named slot fills a slot prop not given before.
func takeProps(t *Template, off int, view string, bag katana.Attributes, props []prop, given map[string]any, slots map[string]katana.Slot) (katana.Attributes, error) {
	before := make(map[string]bool, len(given))
	for k := range given {
		before[k] = true
	}
	for _, p := range props {
		names := []string{p.name}
		if k := kebab(p.name); k != p.name {
			names = append(names, k)
		}
		var found any
		ok := false
		for _, n := range names {
			if v, has := bag.Lookup(n); has {
				found, ok = v, true
				break
			}
		}
		if ok {
			bag = bag.Without(names...)
			if !before[p.name] && found != nil {
				v, conv := convert(p.typ, found)
				if !conv {
					return bag, t.li.errorAt(off, "attribute "+p.name+" of component "+view+" is "+kindOf(found)+", want "+p.typ, expr.ErrType)
				}
				given[p.name] = v
			}
		}
		if slots != nil && !before[p.name] && fillsWithSlot(p.typ) {
			if s, has := slots[p.name]; has {
				if p.typ == "katana.HTML" {
					given[p.name] = s.ToHTML()
				} else {
					given[p.name] = s
				}
			}
		}
	}
	return bag, nil
}

func (r *renderer) component(t *Template, n *componentNode, sc *scope) error {
	name := n.name
	if n.nameX != nil {
		var err error
		if name, err = r.name(t, *n.nameX, sc); err != nil {
			return err
		}
	}
	res, err := r.resolveComponent(t, n.where, name)
	if err != nil {
		return err
	}
	static := !n.dynamic && res.t != nil
	st := &compState{view: res.view, given: map[string]any{}}
	if static {
		st.props = res.t.props
	}
	var bag, pushed []katana.Attr
	var seen []bool
	if static {
		seen = make([]bool, len(st.props))
	}
	for i := range n.attrs {
		a := &n.attrs[i]
		k := -1
		if static && a.kind != attrClass && a.kind != attrStyle {
			k = propIndex(st.props, a.name)
		}
		if k < 0 {
			v, err := r.attrValue(t, a, sc)
			if err != nil {
				return err
			}
			bag = append(bag, katana.Attr{Key: a.name, Value: v})
			continue
		}
		p := st.props[k]
		if seen[k] {
			return t.li.errorAt(a.off, "component "+res.view+": prop "+p.name+" is set twice", ErrSyntax)
		}
		seen[k] = true
		v, set, err := r.propValue(t, a, p, res.view, sc)
		if err != nil {
			return err
		}
		if set {
			st.given[p.name] = v
			pushed = append(pushed, katana.Attr{Key: a.name, Value: v})
		}
	}
	attrs, err := r.bagOf(t, n.forward, bag, sc)
	if err != nil {
		return err
	}
	if static && n.forward != nil && len(st.props) > 0 {
		if attrs, err = takeProps(t, n.where, res.view, attrs, st.props, st.given, nil); err != nil {
			return err
		}
	}
	r.w.PushComponent(attrs, pushed...)
	defer r.w.PopComponent()
	if err := r.tagBody(t, n.body, n.hasBody, st, sc); err != nil {
		return err
	}
	if res.goc != nil {
		return r.enter(t, n.where, func() error {
			err := res.goc.RenderComponent(r.w, katana.Component{Attributes: attrs, Slot: st.slot, Slots: st.slots})
			if err == nil {
				err = r.w.Err()
			}
			if err != nil {
				var te *Error
				if errors.As(err, &te) {
					return err
				}
				return t.li.errorAt(n.where, "component "+res.view+": "+err.Error(), err)
			}
			return r.checkOutput(t, n.where)
		})
	}
	if !static {
		if attrs, err = takeProps(t, n.where, res.view, attrs, res.t.props, st.given, st.slots); err != nil {
			return err
		}
	}
	return r.renderComponent(t, n.where, res.t, attrs, st)
}

// tagBody renders a component's content: the named slots it holds, and
// the rest captured as the default slot.
func (r *renderer) tagBody(t *Template, body []node, hasBody bool, st *compState, sc *scope) error {
	if !hasBody {
		return nil
	}
	m := r.w.Mark()
	r.comps = append(r.comps, st)
	_, err := r.nodes(t, body, sc)
	r.comps = r.comps[:len(r.comps)-1]
	if err != nil {
		return err
	}
	s := r.w.TakeSlot(m, katana.Attributes{})
	if !st.defaultSet {
		st.slot = s
	}
	return nil
}

// renderComponent renders the component template ct with its props,
// attributes and slots, in a scope of its own.
func (r *renderer) renderComponent(t *Template, off int, ct *Template, attrs katana.Attributes, st *compState) error {
	vars := make(map[string]any, len(st.given)+len(st.slots)+3)
	slots := make(map[string]any, len(st.slots))
	for k, s := range st.slots {
		slots[k] = s
		vars[k] = s
	}
	vars["attributes"], vars["slot"], vars["slots"] = attrs, st.slot, slots
	for k, v := range st.given {
		vars[k] = v
	}
	sc := (&scope{funcs: r.cfg.funcs}).child(vars)
	return r.enter(t, off, func() error {
		if err := r.runAs(ct, sc, true); err != nil {
			return err
		}
		return r.checkOutput(t, off)
	})
}

func (r *renderer) slot(t *Template, n *slotNode, sc *scope) error {
	st := r.comps[len(r.comps)-1]
	name := n.name
	if n.nameX != nil {
		var err error
		if name, err = r.name(t, *n.nameX, sc); err != nil {
			return err
		}
	}
	var value katana.Slot
	if n.value != nil {
		v, err := r.eval(t, *n.value, sc)
		if err != nil {
			return err
		}
		value = katana.SlotOf(v)
	} else {
		var bag []katana.Attr
		for i := range n.attrs {
			v, err := r.attrValue(t, &n.attrs[i], sc)
			if err != nil {
				return err
			}
			bag = append(bag, katana.Attr{Key: n.attrs[i].name, Value: v})
		}
		attrs, err := r.bagOf(t, n.forward, bag, sc)
		if err != nil {
			return err
		}
		m := r.w.Mark()
		if _, err := r.nodes(t, n.body, sc); err != nil {
			return err
		}
		value = r.w.TakeSlot(m, attrs)
	}
	if n.nameX == nil && name == "slot" {
		st.slot, st.defaultSet = value, true
		return nil
	}
	if n.nameX == nil && st.props != nil {
		if k := propIndex(st.props, name); k >= 0 {
			p := st.props[k]
			switch p.typ {
			case "katana.Slot", "any", "interface{}", "":
				st.given[p.name] = value
			case "katana.HTML":
				st.given[p.name] = value.ToHTML()
			default:
				return t.li.errorAt(n.where, "slot "+name+": prop "+p.name+" of "+st.view+" is "+p.typ+"; a slot fills a katana.Slot or katana.HTML prop", expr.ErrType)
			}
			return nil
		}
	}
	if st.slots == nil {
		st.slots = map[string]katana.Slot{}
	}
	st.slots[name] = value
	return nil
}

// legacy renders @component(name, data) … @endcomponent and
// @componentFirst(names, data): the template is named in full, the
// data sets its props, its content and @slot blocks are its slots.
func (r *renderer) legacy(t *Template, n *legacyNode, sc *scope) error {
	data, err := r.dataOf(t, n.data, sc)
	if err != nil {
		return err
	}
	var ct *Template
	if n.first {
		v, verr := r.eval(t, n.name, sc)
		if verr != nil {
			return verr
		}
		var names []string
		if s, ok := v.(string); ok {
			names = []string{s}
		} else if _, isNum := expr.ToInt(v); isNum {
			return t.li.errorAt(n.name.at(), "@componentFirst takes a list of template names", expr.ErrType)
		} else if ierr := expr.Iterate(v, func(_, x any) error {
			names = append(names, expr.ToString(x))
			return nil
		}); ierr != nil {
			return t.li.exprError(n.name.at(), ierr)
		}
		for _, name := range names {
			if ct, err = r.load(name); err == nil || !errors.Is(err, ErrNotFound) {
				break
			}
		}
		if ct == nil && (err == nil || errors.Is(err, ErrNotFound)) {
			err = errors.Join(ErrNotFound, errors.New("none of "+strings.Join(names, ", ")))
		}
	} else {
		name, nerr := r.name(t, n.name, sc)
		if nerr != nil {
			return nerr
		}
		ct, err = r.load(name)
	}
	if err != nil {
		var te *Error
		if errors.As(err, &te) {
			return err
		}
		return t.li.errorAt(n.where, err.Error(), err)
	}
	st := &compState{view: ct.name, given: map[string]any{}, props: ct.props}
	for k, v := range data {
		if i := propIndex(ct.props, k); i >= 0 && ct.props[i].name == k {
			p := ct.props[i]
			if v == nil {
				continue
			}
			cv, ok := convert(p.typ, v)
			if !ok {
				return t.li.errorAt(n.where, "prop "+p.name+" of "+ct.name+" is "+p.typ+", not "+kindOf(v), expr.ErrType)
			}
			v = cv
		}
		st.given[k] = v
	}
	if err := r.tagBody(t, n.body, n.hasBody, st, sc); err != nil {
		return err
	}
	return r.renderComponent(t, n.where, ct, katana.Attributes{}, st)
}

// aware returns the value of key that an enclosing component tag passed
// (@aware), and whether one did.
func (r *renderer) aware(key string) (any, bool) {
	v := katana.Aware[any](r.w, key, notPassed{})
	if _, missing := v.(notPassed); missing {
		return nil, false
	}
	return v, true
}

type notPassed struct{}

// Execution of @pushOnce, @pushIf, @fragment and @while.

func (r *renderer) capturedPush(t *Template, prepend bool, name string, body []node, sc *scope) (jump, error) {
	if prepend {
		r.w.StartPrepend(name)
	} else {
		r.w.StartPush(name)
	}
	j, err := r.nodes(t, body, sc)
	if err != nil {
		return jump{}, err
	}
	if prepend {
		r.w.StopPrepend()
	} else {
		r.w.StopPush()
	}
	return j, nil
}

func (r *renderer) pushOnce(t *Template, n *pushOnceNode, sc *scope) (jump, error) {
	name, err := r.name(t, n.name, sc)
	if err != nil {
		return jump{}, err
	}
	id := n.autoID
	if n.id != nil {
		if id, err = r.name(t, *n.id, sc); err != nil {
			return jump{}, err
		}
	}
	if !r.w.Once(id) {
		return jump{}, nil
	}
	return r.capturedPush(t, n.prepend, name, n.body, sc)
}

func (r *renderer) pushIf(t *Template, n *pushIfNode, sc *scope) (jump, error) {
	for _, b := range n.branches {
		if b.cond != nil {
			v, err := r.eval(t, *b.cond, sc)
			if err != nil {
				return jump{}, err
			}
			if !expr.Truthy(v) {
				continue
			}
		}
		name, err := r.name(t, b.stack, sc)
		if err != nil {
			return jump{}, err
		}
		return r.capturedPush(t, false, name, b.body, sc)
	}
	return jump{}, nil
}

func (r *renderer) fragment(t *Template, n *fragmentNode, sc *scope) (jump, error) {
	name, err := r.name(t, n.name, sc)
	if err != nil {
		return jump{}, err
	}
	r.w.StartFragment(name)
	j, err := r.nodes(t, n.body, sc)
	if err != nil {
		return jump{}, err
	}
	r.w.StopFragment()
	return j, nil
}

func (r *renderer) while(t *Template, n *whileNode, sc *scope) (jump, error) {
	for {
		v, err := r.eval(t, n.cond, sc)
		if err != nil {
			return jump{}, err
		}
		if !expr.Truthy(v) {
			return jump{}, nil
		}
		if err := r.iterate(t, n.where); err != nil {
			return jump{}, err
		}
		goOn, j, err := r.loopBody(t, n.body, sc)
		if err != nil || !goOn {
			return j, err
		}
	}
}
