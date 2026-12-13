package expr

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/samehelhawary/golara-framework/katana"
)

// Func is a function expressions can call. It receives the evaluation's
// context and the evaluated arguments. [FuncOf] adapts other shapes.
type Func func(ctx context.Context, args []any) (any, error)

// Env provides the variables and functions of an evaluation.
type Env interface {
	// Var returns the variable name, or false when it is undefined.
	Var(name string) (any, bool)
	// Func returns the function name, or false when the environment has
	// none; the evaluation then looks it up in [Builtins].
	Func(name string) (Func, bool)
}

// Map is an [Env] of fixed variables and functions.
type Map struct {
	Vars  map[string]any
	Funcs map[string]Func
}

// Var returns m.Vars[name].
func (m Map) Var(name string) (any, bool) {
	v, ok := m.Vars[name]
	return v, ok
}

// Func returns m.Funcs[name].
func (m Map) Func(name string) (Func, bool) {
	f, ok := m.Funcs[name]
	return f, ok
}

// Eval evaluates the expression in env. ctx is passed to the functions
// it calls. Errors are *[Error] values carrying the offset of the part
// that failed and wrapping the cause ([ErrUndefined], [ErrType],
// [ErrIndex], [ErrUnknownFunc] or a function's error).
func (e *Expr) Eval(ctx context.Context, env Env) (any, error) {
	ev := evaluator{ctx: ctx, env: env, src: e.src}
	return ev.eval(e.root, false)
}

// EvalOrNil is Eval where an undefined variable, a missing field or
// index, or a field of nil gives nil instead of an error, as inside
// isset() and on the left of ??.
func (e *Expr) EvalOrNil(ctx context.Context, env Env) (any, error) {
	ev := evaluator{ctx: ctx, env: env, src: e.src}
	return ev.eval(e.root, true)
}

type evaluator struct {
	ctx context.Context
	env Env
	src string
}

func (ev *evaluator) fail(n node, err error) error {
	var ee *Error
	if errors.As(err, &ee) {
		return err
	}
	return newError(ev.src, n.offset(), err.Error(), err)
}

// eval evaluates n; lenient makes missing values nil.
func (ev *evaluator) eval(n node, lenient bool) (any, error) {
	switch n := n.(type) {
	case *litNode:
		return n.v, nil
	case *identNode:
		if ev.env != nil {
			if v, ok := ev.env.Var(n.name); ok {
				return v, nil
			}
		}
		if lenient {
			return nil, nil
		}
		return nil, ev.fail(n, errorf(ErrUndefined, "undefined variable %s", n.name))
	case *fieldNode:
		x, err := ev.eval(n.x, lenient)
		if err != nil {
			return nil, err
		}
		if x == nil && lenient {
			return nil, nil
		}
		v, ok, err := Field(x, n.name)
		if err != nil {
			if lenient {
				return nil, nil
			}
			return nil, ev.fail(n, err)
		}
		if !ok {
			if _, isRV := x.(katana.RuntimeValue); isRV && !lenient {
				return nil, ev.fail(n, errorf(ErrUndefined, "undefined field %s of %s", n.name, kind(x)))
			}
		}
		return v, nil
	case *indexNode:
		x, err := ev.eval(n.x, lenient)
		if err != nil {
			return nil, err
		}
		i, err := ev.eval(n.i, false)
		if err != nil {
			return nil, err
		}
		if x == nil && lenient {
			return nil, nil
		}
		v, _, err := Index(x, i)
		if err != nil {
			if lenient {
				return nil, nil
			}
			return nil, ev.fail(n, err)
		}
		return v, nil
	case *callNode:
		return ev.call(n)
	case *methodNode:
		return ev.method(n)
	case *unaryNode:
		x, err := ev.eval(n.x, false)
		if err != nil {
			return nil, err
		}
		if n.op == '!' {
			return !Truthy(x), nil
		}
		v, ok := toNum(x)
		if !ok {
			return nil, ev.fail(n, errorf(ErrType, "%c needs a number, not %s", n.op, kind(x)))
		}
		if n.op == '-' {
			v.i, v.f = -v.i, -v.f
		}
		return v.value(), nil
	case *binaryNode:
		return ev.binary(n)
	case *condNode:
		c, err := ev.eval(n.c, false)
		if err != nil {
			return nil, err
		}
		if Truthy(c) {
			if n.a == nil {
				return c, nil
			}
			return ev.eval(n.a, false)
		}
		return ev.eval(n.b, false)
	case *coalesceNode:
		l, err := ev.eval(n.l, true)
		if err != nil {
			return nil, err
		}
		if katana.Isset(l) {
			return l, nil
		}
		return ev.eval(n.r, lenient)
	case *listNode:
		out := make([]any, len(n.elems))
		for i, x := range n.elems {
			v, err := ev.eval(x, false)
			if err != nil {
				return nil, err
			}
			out[i] = v
		}
		return out, nil
	case *mapNode:
		out := make(map[string]any, len(n.keys))
		for i, k := range n.keys {
			kv, err := ev.eval(k, false)
			if err != nil {
				return nil, err
			}
			ks, isText := textOf(kv)
			if !isText {
				if _, isNum := toNum(kv); !isNum {
					return nil, ev.fail(k, errorf(ErrType, "a map key must be a string or a number, not %s", kind(kv)))
				}
				ks = ToString(kv)
			}
			v, err := ev.eval(n.vals[i], false)
			if err != nil {
				return nil, err
			}
			out[ks] = v
		}
		return out, nil
	}
	panic(fmt.Sprintf("expr: unknown node %T", n))
}

func (ev *evaluator) call(n *callNode) (any, error) {
	switch n.name {
	case "isset":
		if len(n.args) == 0 {
			return nil, ev.fail(n, errorf(ErrType, "isset needs at least one argument"))
		}
		for _, a := range n.args {
			v, err := ev.eval(a, true)
			if err != nil {
				return nil, err
			}
			if !katana.Isset(v) {
				return false, nil
			}
		}
		return true, nil
	case "empty":
		if len(n.args) != 1 {
			return nil, ev.fail(n, errorf(ErrType, "empty takes one argument"))
		}
		v, err := ev.eval(n.args[0], true)
		if err != nil {
			return nil, err
		}
		return !Truthy(v), nil
	case "default":
		if len(n.args) != 2 {
			return nil, ev.fail(n, errorf(ErrType, "default takes a value and a default"))
		}
		v, err := ev.eval(n.args[0], true)
		if err != nil {
			return nil, err
		}
		if Truthy(v) {
			return v, nil
		}
		return ev.eval(n.args[1], false)
	}
	var fn Func
	if ev.env != nil {
		fn, _ = ev.env.Func(n.name)
	}
	if fn == nil {
		fn = builtins[n.name]
	}
	if fn == nil {
		return nil, ev.fail(n, errorf(ErrUnknownFunc, "unknown function %s", n.name))
	}
	args := make([]any, len(n.args))
	for i, a := range n.args {
		v, err := ev.eval(a, false)
		if err != nil {
			return nil, err
		}
		args[i] = v
	}
	v, err := fn(ev.ctx, args)
	if err != nil {
		return nil, newError(ev.src, n.off, n.name+": "+err.Error(), err)
	}
	return v, nil
}

func (ev *evaluator) binary(n *binaryNode) (any, error) {
	l, err := ev.eval(n.l, false)
	if err != nil {
		return nil, err
	}
	switch n.op {
	case opAnd:
		if !Truthy(l) {
			return false, nil
		}
		r, err := ev.eval(n.r, false)
		return err == nil && Truthy(r), err
	case opOr:
		if Truthy(l) {
			return true, nil
		}
		r, err := ev.eval(n.r, false)
		return err == nil && Truthy(r), err
	}
	r, err := ev.eval(n.r, false)
	if err != nil {
		return nil, err
	}
	v, err := Binary(opNames[n.op], l, r)
	if err != nil {
		return nil, ev.fail(n, err)
	}
	return v, nil
}

// Binary applies the binary operator op ("==", "+", "<"…; not && and ||,
// which short-circuit) to l and r as expressions do.
func Binary(op string, l, r any) (any, error) {
	switch op {
	case "==":
		return Equal(l, r), nil
	case "!=":
		return !Equal(l, r), nil
	case "===":
		return Identical(l, r), nil
	case "!==":
		return !Identical(l, r), nil
	case "<", "<=", ">", ">=":
		c, err := Compare(l, r)
		if err != nil {
			return nil, err
		}
		switch op {
		case "<":
			return c < 0, nil
		case "<=":
			return c <= 0, nil
		case ">":
			return c > 0, nil
		}
		return c >= 0, nil
	case "+", "-", "*", "/", "%":
		return arith(op, l, r)
	}
	return nil, errorf(ErrType, "unknown operator %s", op)
}

func arith(op string, l, r any) (any, error) {
	x, okx := toNum(l)
	y, oky := toNum(r)
	if !okx || !oky {
		if op == "+" {
			_, ls := textOf(l)
			_, rs := textOf(r)
			if ls || rs {
				return ToString(l) + ToString(r), nil
			}
		}
		return nil, errorf(ErrType, "cannot apply %s to %s and %s", op, kind(l), kind(r))
	}
	if !x.isFloat && !y.isFloat {
		a, b := x.i, y.i
		switch op {
		case "+":
			return int(a + b), nil
		case "-":
			return int(a - b), nil
		case "*":
			return int(a * b), nil
		}
		if b == 0 {
			return nil, errorf(ErrType, "division by zero")
		}
		if op == "/" {
			return int(a / b), nil
		}
		return int(a % b), nil
	}
	a, b := x.float(), y.float()
	switch op {
	case "+":
		return a + b, nil
	case "-":
		return a - b, nil
	case "*":
		return a * b, nil
	}
	if b == 0 {
		return nil, errorf(ErrType, "division by zero")
	}
	if op == "/" {
		return a / b, nil
	}
	return math.Mod(a, b), nil
}
