package expr

import (
	"slices"
	"strings"

	"github.com/samehelhawary/golara-framework/katana"
)

// The methods expressions can call: those of a component's attribute
// bag (katana.Attributes) and of its slots (katana.Slot), so component
// templates written for compiled views ({{ attributes.Merge("class",
// "btn") }}, @if(slot.IsNotEmpty())) or in the source framework's style
// ({{ attributes.merge({'class': 'btn'}) }}, slot.isEmpty()) run as
// they are. Method names match in any case. No other method can be
// called: the evaluator never calls methods of arbitrary Go values.

var attrMethods = names("Merge", "Class", "Style", "Only", "Except", "OnlyProps", "ExceptProps",
	"WhereStartsWith", "WhereDoesntStartWith", "ThatStartWith", "With", "Without", "Prepends", "Get", "First",
	"Has", "HasAny", "Exists", "Missing", "Filled", "Blank", "FilledAny", "String", "Boolean", "Integer",
	"Float", "Keys", "Len", "Map", "IsEmpty", "IsNotEmpty", "ToHTML")

var slotMethods = names("IsEmpty", "IsNotEmpty", "HasActualContent", "ToHTML", "String")

// names maps the lower-cased names to the names.
func names(list ...string) map[string]string {
	m := make(map[string]string, len(list))
	for _, n := range list {
		m[strings.ToLower(n)] = n
	}
	return m
}

// IsMethod reports whether name (in any case) is a method expressions
// can call: one of [Methods].
func IsMethod(name string) bool {
	lower := strings.ToLower(name)
	_, a := attrMethods[lower]
	_, s := slotMethods[lower]
	return a || s
}

// Methods returns the names of the methods expressions can call on a
// component's attribute bag (katana.Attributes) and on a slot
// (katana.Slot), sorted. Each matches in any case (merge, Merge).
func Methods() (attributes, slot []string) {
	for _, n := range attrMethods {
		attributes = append(attributes, n)
	}
	for _, n := range slotMethods {
		slot = append(slot, n)
	}
	slices.Sort(attributes)
	slices.Sort(slot)
	return attributes, slot
}

// pairs is a map literal's entries in source order: a method argument
// written as {k: v} or ['k' => v] keeps its order, which attribute
// order depends on.
type pairs []katana.Attr

func (ev *evaluator) method(n *methodNode) (any, error) {
	x, err := ev.eval(n.x, false)
	if err != nil {
		return nil, err
	}
	args := make([]any, len(n.args))
	for i, a := range n.args {
		if m, ok := a.(*mapNode); ok {
			ps := make(pairs, len(m.keys))
			for j, k := range m.keys {
				kv, err := ev.eval(k, false)
				if err != nil {
					return nil, err
				}
				v, err := ev.eval(m.vals[j], false)
				if err != nil {
					return nil, err
				}
				ps[j] = katana.Attr{Key: ToString(kv), Value: v}
			}
			args[i] = ps
			continue
		}
		v, err := ev.eval(a, false)
		if err != nil {
			return nil, err
		}
		args[i] = v
	}
	var v any
	switch r := x.(type) {
	case katana.Attributes:
		name, ok := attrMethods[strings.ToLower(n.name)]
		if !ok {
			return nil, ev.fail(n, errorf(ErrType, "an attribute bag has no method %s", n.name))
		}
		v, err = attrMethod(r, name, args)
	case katana.Slot:
		name, ok := slotMethods[strings.ToLower(n.name)]
		if !ok {
			return nil, ev.fail(n, errorf(ErrType, "a slot has no method %s", n.name))
		}
		v, err = slotMethod(r, name, args)
	case nil:
		return nil, ev.fail(n, errorf(ErrType, "cannot call %s on nil", n.name))
	default:
		return nil, ev.fail(n, errorf(ErrType, "cannot call %s on %s: only a component's attributes and slots have methods", n.name, kind(x)))
	}
	if err != nil {
		return nil, ev.fail(n, err)
	}
	return v, nil
}

func argCount(name string, args []any, least, most int) error {
	if len(args) < least || len(args) > most {
		switch {
		case least == most && least == 0:
			return errorf(ErrType, "%s takes no arguments", name)
		case least == most:
			return errorf(ErrType, "%s takes %d argument(s), not %d", name, least, len(args))
		}
		return errorf(ErrType, "%s takes %d to %d arguments, not %d", name, least, most, len(args))
	}
	return nil
}

// strs flattens the arguments of a method taking names: strings, and
// lists of them.
func strs(args []any) []string {
	var out []string
	for _, a := range args {
		switch x := a.(type) {
		case pairs:
			for _, p := range x {
				out = append(out, p.Key)
			}
		default:
			if isList(x) {
				n, _ := Len(x)
				for i := range n {
					out = append(out, ToString(elem(x, i)))
				}
				continue
			}
			out = append(out, ToString(x))
		}
	}
	return out
}

// defaults turns Merge's arguments into those katana.Attributes.Merge
// takes: key/value pairs as they are, map entries in their order
// (sorted by key for a map that is not a literal).
func defaults(args []any) []any {
	var out []any
	for _, a := range args {
		switch x := a.(type) {
		case pairs:
			for _, p := range x {
				out = append(out, p)
			}
		case map[string]any:
			keys := make([]string, 0, len(x))
			for k := range x {
				keys = append(keys, k)
			}
			slices.Sort(keys)
			for _, k := range keys {
				out = append(out, katana.Attr{Key: k, Value: x[k]})
			}
		default:
			out = append(out, x)
		}
	}
	return out
}

// cssItems turns Class's and Style's arguments into katana.Classes
// items: values, lists flattened, and map entries kept when their value
// is true ({'font-bold': active}).
func cssItems(args []any) []any {
	var out []any
	for _, a := range args {
		switch x := a.(type) {
		case pairs:
			for _, p := range x {
				out = append(out, katana.When(Truthy(p.Value), p.Key))
			}
		case map[string]any:
			for _, at := range defaults([]any{x}) {
				p := at.(katana.Attr)
				out = append(out, katana.When(Truthy(p.Value), p.Key))
			}
		default:
			if isList(x) {
				n, _ := Len(x)
				for i := range n {
					out = append(out, elem(x, i))
				}
				continue
			}
			out = append(out, x)
		}
	}
	return out
}

func attrMethod(a katana.Attributes, name string, args []any) (any, error) {
	switch name {
	case "Merge":
		return a.Merge(defaults(args)...), nil
	case "Class":
		return a.Class(cssItems(args)...), nil
	case "Style":
		return a.Style(cssItems(args)...), nil
	case "Only":
		return a.Only(strs(args)...), nil
	case "Except", "Without":
		return a.Except(strs(args)...), nil
	case "OnlyProps":
		return a.OnlyProps(strs(args)...), nil
	case "ExceptProps":
		return a.ExceptProps(strs(args)...), nil
	case "WhereStartsWith", "ThatStartWith":
		return a.WhereStartsWith(strs(args)...), nil
	case "WhereDoesntStartWith":
		return a.WhereDoesntStartWith(strs(args)...), nil
	case "Has", "Exists":
		return a.Has(strs(args)...), nil
	case "HasAny":
		return a.HasAny(strs(args)...), nil
	case "Missing":
		return a.Missing(strs(args)...), nil
	case "Filled":
		return a.Filled(strs(args)...), nil
	case "Blank":
		return a.Blank(strs(args)...), nil
	case "FilledAny":
		return a.FilledAny(strs(args)...), nil
	case "With":
		if err := argCount(name, args, 2, 2); err != nil {
			return nil, err
		}
		return a.With(ToString(args[0]), args[1]), nil
	case "Prepends":
		if err := argCount(name, args, 1, 1); err != nil {
			return nil, err
		}
		return katana.Prepends(args[0]), nil
	case "Get":
		if err := argCount(name, args, 1, 2); err != nil {
			return nil, err
		}
		return a.Get(ToString(args[0]), args[1:]...), nil
	case "First":
		if err := argCount(name, args, 0, 1); err != nil {
			return nil, err
		}
		return a.First(args...), nil
	case "String", "Boolean", "Integer", "Float":
		return typedGet(a, name, args)
	}
	if err := argCount(name, args, 0, 0); err != nil {
		return nil, err
	}
	switch name {
	case "Keys":
		return a.Keys(), nil
	case "Len":
		return a.Len(), nil
	case "Map":
		return a.Map(), nil
	case "IsEmpty":
		return a.IsEmpty(), nil
	case "IsNotEmpty":
		return a.IsNotEmpty(), nil
	}
	return a.ToHTML(), nil
}

// typedGet is Attributes.String, Boolean, Integer and Float.
func typedGet(a katana.Attributes, name string, args []any) (any, error) {
	if err := argCount(name, args, 1, 2); err != nil {
		return nil, err
	}
	key, hasDef := ToString(args[0]), len(args) == 2
	switch name {
	case "String":
		if hasDef {
			return a.String(key, ToString(args[1])), nil
		}
		return a.String(key), nil
	case "Boolean":
		if hasDef {
			return a.Boolean(key, Truthy(args[1])), nil
		}
		return a.Boolean(key), nil
	case "Integer":
		if hasDef {
			d, ok := ToInt(args[1])
			if !ok {
				return nil, errorf(ErrType, "the default of Integer must be an integer, not %s", kind(args[1]))
			}
			return a.Integer(key, d), nil
		}
		return a.Integer(key), nil
	}
	if hasDef {
		d, ok := ToFloat(args[1])
		if !ok {
			return nil, errorf(ErrType, "the default of Float must be a number, not %s", kind(args[1]))
		}
		return a.Float(key, d), nil
	}
	return a.Float(key), nil
}

func slotMethod(s katana.Slot, name string, args []any) (any, error) {
	if err := argCount(name, args, 0, 0); err != nil {
		return nil, err
	}
	switch name {
	case "IsEmpty":
		return s.IsEmpty(), nil
	case "IsNotEmpty":
		return s.IsNotEmpty(), nil
	case "HasActualContent":
		return s.HasActualContent(), nil
	case "String":
		return s.String(), nil
	}
	return s.ToHTML(), nil
}
