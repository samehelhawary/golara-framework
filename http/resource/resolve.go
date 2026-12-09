package resource

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/samehelhawary/golara-framework/http"
)

// object is a resolved Map: its fields in order, without missing values
// and with merges applied. Keys are unique: the first occurrence wins, as
// the source framework's array union (+) used for merges keeps the left
// value.
type object []kv

type kv struct {
	k string
	v any
}

// index returns the position of key k, or -1.
func (o object) index(k string) int {
	for i := range o {
		if o[i].k == k {
			return i
		}
	}
	return -1
}

// list is a resolved list.
type list []any

// resolver is implemented by resource values nested in a Map (items and
// collections): they resolve with the enclosing request, unwrapped, as
// the source framework's nested resources serialize through resolve().
type resolver interface {
	resolveData(c *http.Ctx) (any, error)
}

// resolve turns a resource value into its output form; missing reports a
// value left out of the output.
func resolve(c *http.Ctx, v any) (out any, missing bool, err error) {
	switch x := v.(type) {
	case MissingValue:
		return nil, true, nil
	case errorValue:
		return nil, false, x.err
	case Map:
		o, err := resolveMap(c, x)
		return o, false, err
	case []Map:
		l := make(list, len(x))
		for i, m := range x {
			if l[i], err = resolveMap(c, m); err != nil {
				return nil, false, err
			}
		}
		return l, false, nil
	case []any:
		l, err := resolveList(c, x)
		return l, false, err
	case Field:
		if x.isMerge() {
			return nil, false, errors.New("resource: a merge outside a Map or list")
		}
		return nil, false, fmt.Errorf("resource: field %v outside a Map", x[0])
	case resolver:
		o, err := x.resolveData(c)
		return o, false, err
	}
	return v, false, nil
}

// resolveMap resolves the fields of m in order.
func resolveMap(c *http.Ctx, m Map) (object, error) {
	out := make(object, 0, len(m))
	for _, f := range m {
		if f.isMerge() {
			data, missing, err := resolve(c, f[1])
			if err != nil {
				return nil, err
			}
			if missing || data == nil {
				continue
			}
			switch d := data.(type) {
			case object:
				for _, e := range d {
					if out.index(e.k) < 0 {
						out = append(out, e)
					}
				}
			case list:
				if len(d) > 0 {
					return nil, errors.New("resource: cannot merge a list into a Map")
				}
			default:
				return nil, fmt.Errorf("resource: cannot merge %T into a Map", data)
			}
			continue
		}
		key, ok := f[0].(string)
		if !ok {
			return nil, fmt.Errorf("resource: Map key %v is not a string", f[0])
		}
		val, missing, err := resolve(c, f[1])
		if err != nil {
			return nil, err
		}
		if missing || out.index(key) >= 0 {
			continue
		}
		out = append(out, kv{key, val})
	}
	return out, nil
}

// resolveList resolves the items of l, leaving out missing ones and
// splicing merged lists in place.
func resolveList(c *http.Ctx, l []any) (list, error) {
	out := make(list, 0, len(l))
	for _, item := range l {
		if f, ok := item.(Field); ok && f.isMerge() {
			data, missing, err := resolve(c, f[1])
			if err != nil {
				return nil, err
			}
			if missing || data == nil {
				continue
			}
			switch d := data.(type) {
			case list:
				out = append(out, d...)
			case object:
				if len(d) > 0 {
					return nil, errors.New("resource: cannot merge a Map into a list")
				}
			default:
				out = append(out, d)
			}
			continue
		}
		v, missing, err := resolve(c, item)
		if err != nil {
			return nil, err
		}
		if !missing {
			out = append(out, v)
		}
	}
	return out, nil
}

// rawValue turns a JSON encoding into an output value: objects become an
// object of raw values (so wrapping and merging can see their keys),
// anything else stays raw.
func rawValue(b []byte) (any, error) {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || b[0] != '{' {
		return json.RawMessage(b), nil
	}
	return parseObject(b)
}

// parseObject splits a JSON object into its top-level fields, in order,
// with raw values.
func parseObject(b []byte) (object, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	var out object
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, err
		}
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return nil, err
		}
		key, _ := t.(string)
		if i := out.index(key); i >= 0 {
			out[i].v = raw
			continue
		}
		out = append(out, kv{key, raw})
	}
	return out, nil
}

// toMap converts a resolved object back to a Map, for the hooks that
// receive output (paginationInformation).
func (o object) toMap() Map {
	m := make(Map, len(o))
	for i, e := range o {
		m[i] = Field{e.k, e.v}
	}
	return m
}

// mergeRecursive merges b into a as PHP's array_merge_recursive does for
// string keys: two objects merge recursively, otherwise the values are
// collected into a list.
func mergeRecursive(a, b object) object {
	if len(b) == 0 {
		return a
	}
	out := make(object, len(a), len(a)+len(b))
	copy(out, a)
	for _, e := range b {
		i := out.index(e.k)
		if i < 0 {
			out = append(out, e)
			continue
		}
		switch x := out[i].v.(type) {
		case object:
			if y, ok := e.v.(object); ok {
				out[i].v = mergeRecursive(x, y)
				continue
			}
			out[i].v = list{x, e.v}
		case list:
			if y, ok := e.v.(list); ok {
				out[i].v = append(append(list{}, x...), y...)
			} else {
				out[i].v = append(append(list{}, x...), e.v)
			}
		default:
			if y, ok := e.v.(list); ok {
				out[i].v = append(list{x}, y...)
			} else {
				out[i].v = list{x, e.v}
			}
		}
	}
	return out
}
