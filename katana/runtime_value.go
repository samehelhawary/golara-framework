package katana

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strings"
)

// RuntimeValue is a value that exposes fields to templates rendered from
// a string at run time (package katana/dynamic) and to the Katana
// expression language (package katana/expr), which do not use
// reflection and so cannot read the fields of an arbitrary Go struct.
// KatanaField returns the field name and true, or false when there is
// no such field. Compiled views do not need it: they read fields
// directly.
//
// Data for those templates is otherwise a tree of maps
// (map[string]any), slices ([]any and slices of basic types), strings,
// numbers, bools, nil, [HTML], time.Time and json.Number. Convert a
// struct with [ToData], or implement RuntimeValue on it.
type RuntimeValue interface {
	KatanaField(name string) (any, bool)
}

// ToData converts v to template data for a runtime template by a JSON
// round trip: structs become map[string]any keyed by their JSON field
// names, slices become []any, and numbers become int (or float64 when
// they have a fraction or do not fit in an int). It uses the JSON
// encoding of v, so json tags and MarshalJSON methods apply. A nil v
// gives nil.
func ToData(v any) (any, error) {
	if v == nil {
		return nil, nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("katana: converting %T to template data: %w", v, err)
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var out any
	if err := dec.Decode(&out); err != nil {
		return nil, fmt.Errorf("katana: converting %T to template data: %w", v, err)
	}
	return numbers(out), nil
}

// numbers replaces the json.Number values of a decoded JSON tree by int
// or float64.
func numbers(v any) any {
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			x[k] = numbers(e)
		}
	case []any:
		for i, e := range x {
			x[i] = numbers(e)
		}
	case json.Number:
		s := string(x)
		if !strings.ContainsAny(s, ".eE") {
			if n, err := x.Int64(); err == nil && n >= math.MinInt && n <= math.MaxInt {
				return int(n)
			}
		}
		if f, err := x.Float64(); err == nil {
			return f
		}
		return s
	}
	return v
}

// KatanaField returns the loop's fields to runtime templates
// ([RuntimeValue]): index, iteration, remaining, count, first, last,
// even, odd, depth and parent, by those names or by the Go field names
// (Index, Iteration…). A missing parent is nil.
func (l *Loop) KatanaField(name string) (any, bool) {
	switch name {
	case "index", "Index":
		return l.Index, true
	case "iteration", "Iteration":
		return l.Iteration, true
	case "remaining", "Remaining":
		return l.Remaining, true
	case "count", "Count":
		return l.Count, true
	case "first", "First":
		return l.First, true
	case "last", "Last":
		return l.Last, true
	case "even", "Even":
		return l.Even, true
	case "odd", "Odd":
		return l.Odd, true
	case "depth", "Depth":
		return l.Depth, true
	case "parent", "Parent":
		if l.Parent == nil {
			return nil, true
		}
		return l.Parent, true
	}
	return nil, false
}
