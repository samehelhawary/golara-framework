package dynamic

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/samehelhawary/golara-framework/katana"
	"github.com/samehelhawary/golara-framework/katana/expr"
)

// scope is a level of variables: the render's data, a template's props,
// a loop's variables. It is the expr.Env of the expressions.
type scope struct {
	vars   map[string]any
	parent *scope
	funcs  map[string]expr.Func
}

// Var looks name up from the innermost level out.
func (s *scope) Var(name string) (any, bool) {
	for c := s; c != nil; c = c.parent {
		if v, ok := c.vars[name]; ok {
			return v, true
		}
	}
	return nil, false
}

// Func returns the application's function name.
func (s *scope) Func(name string) (expr.Func, bool) {
	f, ok := s.funcs[name]
	return f, ok
}

func (s *scope) child(vars map[string]any) *scope {
	return &scope{vars: vars, parent: s, funcs: s.funcs}
}

type renderer struct {
	ctx   context.Context
	w     *katana.Writer
	cfg   *config
	set   *templateSet
	start int
	iters int
	depth int
	comps []*compState // the component tags whose content is rendering
}

// jump is a pending @break or @continue leaving levels constructs.
type jump struct {
	brk, cont bool
	levels    int
}

// at returns the offset of the expression's start in the template.
func (x ref) at() int { return x.off + x.x.Offset() }

func (r *renderer) eval(t *Template, x ref, sc *scope) (any, error) {
	v, err := x.x.Eval(r.ctx, sc)
	if err != nil {
		return nil, t.li.exprError(x.off, err)
	}
	return v, nil
}

func (r *renderer) evalOrNil(t *Template, x ref, sc *scope) (any, error) {
	v, err := x.x.EvalOrNil(r.ctx, sc)
	if err != nil {
		return nil, t.li.exprError(x.off, err)
	}
	return v, nil
}

// name evaluates a template, section or stack name.
func (r *renderer) name(t *Template, x ref, sc *scope) (string, error) {
	v, err := r.eval(t, x, sc)
	if err != nil {
		return "", err
	}
	return expr.ToString(v), nil
}

func (r *renderer) checkOutput(t *Template, off int) error {
	if r.w.Len()-r.start > r.cfg.maxOutput {
		return t.li.errorAt(off, "the output exceeds "+strconv.Itoa(r.cfg.maxOutput)+" bytes", ErrOutputLimit)
	}
	return nil
}

func (r *renderer) iterate(t *Template, off int) error {
	r.iters++
	if r.iters > r.cfg.maxIterations {
		return t.li.errorAt(off, "the loops exceed "+strconv.Itoa(r.cfg.maxIterations)+" iterations", ErrIterationLimit)
	}
	if r.iters%256 == 0 {
		if err := r.ctx.Err(); err != nil {
			return t.li.errorAt(off, err.Error(), err)
		}
	}
	return nil
}

// run renders t in sc: its props, its body, then its layout.
func (r *renderer) run(t *Template, sc *scope) error { return r.runAs(t, sc, false) }

// runAs is run; a component's props without a value or default hold
// the zero value of their type.
func (r *renderer) runAs(t *Template, sc *scope, component bool) error {
	if len(t.props) > 0 || len(t.aware) > 0 {
		vars := make(map[string]any, len(t.props)+len(t.aware))
		for _, p := range t.props {
			if _, ok := sc.Var(p.name); ok {
				continue
			}
			var v any
			if p.def != nil {
				var err error
				if v, err = r.eval(t, *p.def, sc); err != nil {
					return err
				}
			} else if component {
				v = zeroOf(p.typ)
			}
			vars[p.name] = v
		}
		for _, p := range t.aware {
			v, ok := r.aware(p.name)
			if ok {
				v, ok = convert(p.typ, v)
			}
			if !ok {
				v = zeroOf(p.typ)
				if p.def != nil {
					var err error
					if v, err = r.eval(t, *p.def, sc); err != nil {
						return err
					}
				}
			}
			vars[p.name] = v
		}
		sc = sc.child(vars)
	}
	if _, err := r.nodes(t, t.nodes, sc); err != nil {
		return err
	}
	if t.extends != nil {
		return r.include(t, t.extends, sc)
	}
	return nil
}

func (r *renderer) nodes(t *Template, ns []node, sc *scope) (jump, error) {
	for _, n := range ns {
		j, err := r.node(t, n, sc)
		if err != nil || j.levels > 0 {
			return j, err
		}
	}
	return jump{}, nil
}

func (r *renderer) node(t *Template, n node, sc *scope) (jump, error) {
	w := r.w
	switch n := n.(type) {
	case *textNode:
		w.Raw(n.s)
		return jump{}, r.checkOutput(t, n.off)
	case *echoNode:
		v, err := r.eval(t, n.ref, sc)
		if err != nil {
			return jump{}, err
		}
		if n.raw {
			katana.Unescaped(w, v)
		} else {
			katana.Escape(w, v)
		}
		if err := w.Err(); err != nil {
			return jump{}, t.li.errorAt(n.off, err.Error(), err)
		}
		return jump{}, r.checkOutput(t, n.off)
	case *ifNode:
		for _, br := range n.branches {
			ok, err := r.test(t, br.cond, sc)
			if err != nil {
				return jump{}, err
			}
			if ok {
				return r.nodes(t, br.body, sc)
			}
		}
		if n.hasElse {
			return r.nodes(t, n.els, sc)
		}
		return jump{}, nil
	case *foreachNode:
		return r.foreach(t, n, sc)
	case *forNode:
		return r.forLoop(t, n, sc)
	case *switchNode:
		return r.switchNode(t, n, sc)
	case *jumpNode:
		if n.cond != nil {
			v, err := r.eval(t, *n.cond, sc)
			if err != nil || !expr.Truthy(v) {
				return jump{}, err
			}
		}
		return jump{brk: n.brk, cont: !n.brk, levels: n.levels}, nil
	case *encodeNode:
		v, err := r.eval(t, n.x, sc)
		if err != nil {
			return jump{}, err
		}
		var flags []katana.JSONFlag
		if n.flags != nil {
			fv, err := r.eval(t, *n.flags, sc)
			if err != nil {
				return jump{}, err
			}
			f, ok := expr.ToInt(fv)
			if !ok {
				return jump{}, t.li.errorAt(n.flags.at(), "JSON flags must be an integer", expr.ErrType)
			}
			flags = append(flags, katana.JSONFlag(f))
		}
		if n.js {
			katana.JS(w, v, flags...)
		} else {
			katana.JSON(w, v, flags...)
		}
		if err := w.Err(); err != nil {
			return jump{}, t.li.errorAt(n.where, err.Error(), err)
		}
		return jump{}, r.checkOutput(t, n.where)
	case *boolNode:
		v, err := r.eval(t, n.x, sc)
		if err != nil {
			return jump{}, err
		}
		if expr.Truthy(v) {
			w.Raw("true")
		} else {
			w.Raw("false")
		}
		return jump{}, nil
	case *flagNode:
		v, err := r.eval(t, n.x, sc)
		if err != nil {
			return jump{}, err
		}
		if expr.Truthy(v) {
			w.Raw(n.name)
		}
		return jump{}, nil
	case *cssNode:
		return jump{}, r.css(t, n, sc)
	case *includeNode:
		return jump{}, r.include(t, n, sc)
	case *eachNode:
		return jump{}, r.each(t, n, sc)
	case *sectionNode:
		return r.section(t, n, sc)
	case *yieldNode:
		name, err := r.name(t, n.name, sc)
		if err != nil {
			return jump{}, err
		}
		if n.def != nil {
			def, err := r.eval(t, *n.def, sc)
			if err != nil {
				return jump{}, err
			}
			w.Yield(name, def)
		} else {
			w.Yield(name)
		}
		return jump{}, r.checkOutput(t, n.name.at())
	case *parentNode:
		w.Parent()
		return jump{}, nil
	case *pushNode:
		return r.push(t, n, sc)
	case *stackNode:
		name, err := r.name(t, n.name, sc)
		if err != nil {
			return jump{}, err
		}
		if n.def != nil {
			def, err := r.eval(t, *n.def, sc)
			if err != nil {
				return jump{}, err
			}
			w.Stack(name, def)
		} else {
			w.Stack(name)
		}
		return jump{}, r.checkOutput(t, n.name.at())
	case *componentNode:
		return jump{}, r.component(t, n, sc)
	case *slotNode:
		return jump{}, r.slot(t, n, sc)
	case *legacyNode:
		return jump{}, r.legacy(t, n, sc)
	case *pushOnceNode:
		return r.pushOnce(t, n, sc)
	case *pushIfNode:
		return r.pushIf(t, n, sc)
	case *fragmentNode:
		return r.fragment(t, n, sc)
	case *whileNode:
		return r.while(t, n, sc)
	case *onceNode:
		id := n.autoID
		if n.id != nil {
			var err error
			if id, err = r.name(t, *n.id, sc); err != nil {
				return jump{}, err
			}
		}
		if w.Once(id) {
			return r.nodes(t, n.body, sc)
		}
		return jump{}, nil
	}
	panic("katana/dynamic: unknown node")
}

func (r *renderer) test(t *Template, c cond, sc *scope) (bool, error) {
	switch c.kind {
	case condTrue, condFalse:
		v, err := r.eval(t, c.refs[0], sc)
		if err != nil {
			return false, err
		}
		return expr.Truthy(v) == (c.kind == condTrue), nil
	case condIsset, condEmpty:
		for _, x := range c.refs {
			v, err := r.evalOrNil(t, x, sc)
			if err != nil {
				return false, err
			}
			var ok bool
			if c.kind == condIsset {
				ok = katana.Isset(v)
			} else {
				ok = !expr.Truthy(v)
			}
			if !ok {
				return false, nil
			}
		}
		return true, nil
	}
	name, err := r.name(t, c.refs[0], sc)
	if err != nil {
		return false, err
	}
	switch c.kind {
	case condHasSection:
		return r.w.SectionFilled(name), nil
	case condSectionMissing:
		return !r.w.SectionFilled(name), nil
	}
	return r.w.HasStack(name), nil
}

// loopBody runs one iteration's body and reports whether the loop goes
// on, and the jump that continues outward.
func (r *renderer) loopBody(t *Template, body []node, sc *scope) (bool, jump, error) {
	j, err := r.nodes(t, body, sc)
	if err != nil {
		return false, jump{}, err
	}
	if j.levels == 0 {
		return true, jump{}, nil
	}
	if j.levels == 1 {
		return j.cont, jump{}, nil
	}
	j.levels--
	return false, j, nil
}

var errStop = errors.New("stop")

func (r *renderer) foreach(t *Template, n *foreachNode, sc *scope) (jump, error) {
	items, err := r.eval(t, n.iter, sc)
	if err != nil {
		return jump{}, err
	}
	count := -1
	if c, ok := expr.Len(items); ok {
		count = c
	} else if c, ok := expr.ToInt(items); ok {
		if _, isText := items.(string); !isText {
			count = c
		}
	}
	vars := make(map[string]any, 3)
	inner := sc.child(vars)
	var loop *katana.Loop
	if !n.noLoop {
		loop = r.w.PushLoop(count)
		defer r.w.PopLoop()
		vars["loop"] = loop
	}
	empty := true
	var out jump
	err = expr.Iterate(items, func(k, v any) error {
		empty = false
		if err := r.iterate(t, n.where); err != nil {
			return err
		}
		if loop != nil {
			loop.Next()
		}
		if n.key != "" {
			vars[n.key] = k
		}
		vars[n.val] = v
		goOn, j, err := r.loopBody(t, n.body, inner)
		if err != nil {
			return err
		}
		if !goOn {
			out = j
			return errStop
		}
		return nil
	})
	if errors.Is(err, errStop) {
		err = nil
	}
	if err != nil {
		var te *Error
		if !errors.As(err, &te) {
			err = t.li.exprError(n.iter.off, err)
		}
		return jump{}, err
	}
	if n.forelse && empty {
		return r.nodes(t, n.empty, sc)
	}
	return out, nil
}

func (r *renderer) forLoop(t *Template, n *forNode, sc *scope) (jump, error) {
	v, err := r.eval(t, n.init, sc)
	if err != nil {
		return jump{}, err
	}
	vars := map[string]any{n.v: v}
	inner := sc.child(vars)
	for {
		ok, err := r.eval(t, n.test, inner)
		if err != nil {
			return jump{}, err
		}
		if !expr.Truthy(ok) {
			return jump{}, nil
		}
		if err := r.iterate(t, n.where); err != nil {
			return jump{}, err
		}
		goOn, j, err := r.loopBody(t, n.body, inner)
		if err != nil || !goOn {
			return j, err
		}
		var step any = 1
		if n.step != nil {
			if step, err = r.eval(t, *n.step, inner); err != nil {
				return jump{}, err
			}
		}
		op := "+"
		if n.op[0] == '-' {
			op = "-"
		}
		next, err := expr.Binary(op, vars[n.v], step)
		if err != nil {
			return jump{}, t.li.errorAt(n.where, "@for step: "+err.Error(), err)
		}
		vars[n.v] = next
	}
}

func (r *renderer) switchNode(t *Template, n *switchNode, sc *scope) (jump, error) {
	v, err := r.eval(t, n.x, sc)
	if err != nil {
		return jump{}, err
	}
	body, matched := n.def, n.hasDef
	for _, cs := range n.cases {
		hit := false
		for _, x := range cs.vals {
			cv, err := r.eval(t, x, sc)
			if err != nil {
				return jump{}, err
			}
			if expr.Equal(v, cv) {
				hit = true
				break
			}
		}
		if hit {
			body, matched = cs.body, true
			break
		}
	}
	if !matched {
		return jump{}, nil
	}
	j, err := r.nodes(t, body, sc)
	if err != nil {
		return jump{}, err
	}
	if j.brk {
		j.levels--
		if j.levels == 0 {
			return jump{}, nil
		}
	}
	return j, nil
}

func (r *renderer) css(t *Template, n *cssNode, sc *scope) error {
	list, err := r.cssList(t, n, sc)
	if err != nil {
		return err
	}
	attr := "class"
	if n.style {
		attr = "style"
	}
	r.w.Raw(attr + `="`)
	katana.EscapeAttr(r.w, list)
	r.w.Raw(`"`)
	return nil
}

// cssList evaluates a class or style list.
func (r *renderer) cssList(t *Template, n *cssNode, sc *scope) (string, error) {
	items := make([]any, 0, len(n.items)+len(n.list))
	for _, x := range n.list {
		v, err := r.eval(t, x, sc)
		if err != nil {
			return "", err
		}
		items = append(items, v)
	}
	for _, it := range n.items {
		v, err := r.eval(t, it.val, sc)
		if err != nil {
			return "", err
		}
		if it.cond != nil {
			c, err := r.eval(t, *it.cond, sc)
			if err != nil {
				return "", err
			}
			v = katana.When(expr.Truthy(c), expr.ToString(v))
		}
		items = append(items, v)
	}
	if n.style {
		return katana.Styles(items...), nil
	}
	return katana.Classes(items...), nil
}

// dataOf evaluates the data argument of an include: a map, or nil.
func (r *renderer) dataOf(t *Template, x *ref, sc *scope) (map[string]any, error) {
	if x == nil {
		return nil, nil
	}
	v, err := r.eval(t, *x, sc)
	if err != nil {
		return nil, err
	}
	switch m := v.(type) {
	case nil:
		return nil, nil
	case map[string]any:
		return m, nil
	}
	return nil, t.li.errorAt(x.at(), "the data of an include must be a map, as in {title: \"Hi\"}", expr.ErrType)
}

func (r *renderer) include(t *Template, n *includeNode, sc *scope) error {
	if n.cond != nil {
		c, err := r.eval(t, *n.cond, sc)
		if err != nil {
			return err
		}
		if expr.Truthy(c) == n.negate {
			return nil
		}
	}
	data, err := r.dataOf(t, n.data, sc)
	if err != nil {
		return err
	}
	var child *Template
	if n.kind == incFirst {
		v, verr := r.eval(t, n.name, sc)
		if verr != nil {
			return verr
		}
		var names []string
		if s, ok := v.(string); ok {
			names = []string{s}
		} else if _, isNum := expr.ToInt(v); isNum {
			return t.li.errorAt(n.name.at(), "@includeFirst takes a list of template names", expr.ErrType)
		} else if ierr := expr.Iterate(v, func(_, x any) error {
			names = append(names, expr.ToString(x))
			return nil
		}); ierr != nil {
			return t.li.exprError(n.name.at(), ierr)
		}
		for _, name := range names {
			if child, err = r.load(name); err == nil || !errors.Is(err, ErrNotFound) {
				break
			}
		}
		if child == nil && (err == nil || errors.Is(err, ErrNotFound)) {
			err = errors.Join(ErrNotFound, errors.New("none of "+strings.Join(names, ", ")))
		}
	} else {
		name, nerr := r.name(t, n.name, sc)
		if nerr != nil {
			return nerr
		}
		child, err = r.load(name)
	}
	if err != nil {
		if n.kind == incIf && errors.Is(err, ErrNotFound) {
			return nil
		}
		var te *Error
		if errors.As(err, &te) {
			return err
		}
		return t.li.errorAt(n.where, err.Error(), err)
	}
	parent := sc
	if n.isolated {
		parent = &scope{funcs: sc.funcs}
	}
	return r.enter(t, n.where, func() error { return r.run(child, parent.child(data)) })
}

// enter runs fn one include level deeper.
func (r *renderer) enter(t *Template, off int, fn func() error) error {
	r.depth++
	defer func() { r.depth-- }()
	if r.depth > r.cfg.maxDepth {
		return t.li.errorAt(off, "includes and layouts nest more than "+strconv.Itoa(r.cfg.maxDepth)+" levels", ErrIncludeDepth)
	}
	return fn()
}

func (r *renderer) each(t *Template, n *eachNode, sc *scope) error {
	name, err := r.name(t, n.view, sc)
	if err != nil {
		return err
	}
	items, err := r.eval(t, n.items, sc)
	if err != nil {
		return err
	}
	var child *Template
	empty := true
	err = expr.Iterate(items, func(k, v any) error {
		if err := r.iterate(t, n.where); err != nil {
			return err
		}
		if empty {
			empty = false
			if child, err = r.load(name); err != nil {
				return err
			}
		}
		vars := map[string]any{n.item: v, "key": k}
		return r.enter(t, n.where, func() error { return r.run(child, (&scope{funcs: sc.funcs}).child(vars)) })
	})
	if err != nil {
		var te *Error
		if errors.As(err, &te) {
			return err
		}
		return t.li.errorAt(n.where, err.Error(), err)
	}
	if !empty {
		return nil
	}
	if n.hasEmptyRaw {
		r.w.Raw(n.emptyRaw)
		return nil
	}
	if n.empty == nil {
		return nil
	}
	emptyName, err := r.name(t, *n.empty, sc)
	if err != nil {
		return err
	}
	if child, err = r.load(emptyName); err != nil {
		var te *Error
		if errors.As(err, &te) {
			return err
		}
		return t.li.errorAt(n.where, err.Error(), err)
	}
	return r.enter(t, n.where, func() error { return r.run(child, &scope{funcs: sc.funcs}) })
}

func (r *renderer) section(t *Template, n *sectionNode, sc *scope) (jump, error) {
	name, err := r.name(t, n.name, sc)
	if err != nil {
		return jump{}, err
	}
	w := r.w
	if n.inline != nil {
		v, err := r.eval(t, *n.inline, sc)
		if err != nil {
			return jump{}, err
		}
		w.SetSection(name, v)
		return jump{}, nil
	}
	w.StartSection(name)
	j, err := r.nodes(t, n.body, sc)
	if err != nil {
		return jump{}, err
	}
	switch n.end {
	case "show":
		w.YieldSection()
	case "append":
		w.AppendSection()
	case "overwrite":
		w.StopSection(true)
	default:
		w.StopSection(false)
	}
	return j, nil
}

func (r *renderer) push(t *Template, n *pushNode, sc *scope) (jump, error) {
	name, err := r.name(t, n.name, sc)
	if err != nil {
		return jump{}, err
	}
	w := r.w
	if n.inline != nil {
		v, err := r.eval(t, *n.inline, sc)
		if err != nil {
			return jump{}, err
		}
		if n.prepend {
			w.PrependValue(name, v)
		} else {
			w.PushValue(name, v)
		}
		return jump{}, nil
	}
	if n.prepend {
		w.StartPrepend(name)
	} else {
		w.StartPush(name)
	}
	j, err := r.nodes(t, n.body, sc)
	if err != nil {
		return jump{}, err
	}
	if n.prepend {
		w.StopPrepend()
	} else {
		w.StopPush()
	}
	return j, nil
}
