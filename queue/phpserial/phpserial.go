// Package phpserial reads the output of PHP's serialize(), the format the
// source framework uses for the command of a queued job. It is small and
// read-only: it decodes null, booleans, integers, floats, strings, arrays
// and objects (including the __serialize form "O:" and property names
// mangled for protected and private visibility), which covers queued jobs
// and the model identifiers in them. Custom serialization ("C:"), object
// references ("r:", "R:") and enums ("E:") are reported as errors.
package phpserial

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// ErrSyntax is wrapped by every decoding error.
var ErrSyntax = errors.New("phpserial: invalid serialized value")

// Array is a PHP array: its keys (int64 or string) in order, with values.
type Array struct {
	Keys   []any
	Values []any
}

// Len returns the number of elements.
func (a *Array) Len() int { return len(a.Keys) }

// Get returns the value for key, compared as PHP would: an int64 key and
// its decimal string are the same key.
func (a *Array) Get(key any) (any, bool) {
	want := keyString(key)
	for i, k := range a.Keys {
		if keyString(k) == want {
			return a.Values[i], true
		}
	}
	return nil, false
}

// IsList reports whether the keys are 0, 1, 2… in order.
func (a *Array) IsList() bool {
	for i, k := range a.Keys {
		if n, ok := k.(int64); !ok || n != int64(i) {
			return false
		}
	}
	return true
}

// Native converts the array to Go: a []any for a list, otherwise a
// map[string]any; nested arrays and objects are converted too.
func (a *Array) Native() any {
	if a.IsList() {
		out := make([]any, len(a.Values))
		for i, v := range a.Values {
			out[i] = Native(v)
		}
		return out
	}
	out := make(map[string]any, len(a.Keys))
	for i, k := range a.Keys {
		out[keyString(k)] = Native(a.Values[i])
	}
	return out
}

func keyString(k any) string {
	switch k := k.(type) {
	case int64:
		return strconv.FormatInt(k, 10)
	case string:
		return k
	}
	return fmt.Sprint(k)
}

// Object is a PHP object: its class and its properties by name. A
// protected or private property is stored under its plain name, with its
// visibility in Visibility.
type Object struct {
	Class      string
	Props      map[string]any
	Order      []string
	Visibility map[string]string // "public", "protected" or the declaring class for private
}

// Get returns the property name.
func (o *Object) Get(name string) (any, bool) {
	v, ok := o.Props[name]
	return v, ok
}

// Native converts the object's properties to a map[string]any, with
// nested arrays and objects converted too.
func (o *Object) Native() map[string]any {
	out := make(map[string]any, len(o.Props))
	for k, v := range o.Props {
		out[k] = Native(v)
	}
	return out
}

// Native converts a decoded value to plain Go values: nil, bool, int64,
// float64, string, []any and map[string]any. Objects become maps.
func Native(v any) any {
	switch v := v.(type) {
	case *Array:
		return v.Native()
	case *Object:
		return v.Native()
	}
	return v
}

// Unmarshal decodes a serialized value: nil, bool, int64, float64,
// string, *Array or *Object.
func Unmarshal(s string) (any, error) {
	d := decoder{s: s}
	v, err := d.value(0)
	if err != nil {
		return nil, err
	}
	if d.i != len(s) {
		return nil, d.errorf("trailing data")
	}
	return v, nil
}

const maxDepth = 512

type decoder struct {
	s string
	i int
}

func (d *decoder) errorf(format string, args ...any) error {
	return fmt.Errorf("%w at offset %d: %s", ErrSyntax, d.i, fmt.Sprintf(format, args...))
}

func (d *decoder) expect(c byte) error {
	if d.i >= len(d.s) || d.s[d.i] != c {
		return d.errorf("expected %q", c)
	}
	d.i++
	return nil
}

// until reads up to (not including) c and consumes c.
func (d *decoder) until(c byte) (string, error) {
	j := strings.IndexByte(d.s[d.i:], c)
	if j < 0 {
		return "", d.errorf("expected %q", c)
	}
	v := d.s[d.i : d.i+j]
	d.i += j + 1
	return v, nil
}

func (d *decoder) int(end byte) (int64, error) {
	v, err := d.until(end)
	if err != nil {
		return 0, err
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return 0, d.errorf("bad integer %q", v)
	}
	return n, nil
}

// str reads `len:"bytes"`, the length counted in bytes.
func (d *decoder) str() (string, error) {
	n, err := d.int(':')
	if err != nil {
		return "", err
	}
	if err := d.expect('"'); err != nil {
		return "", err
	}
	if n < 0 || d.i+int(n) > len(d.s) {
		return "", d.errorf("string length %d out of range", n)
	}
	v := d.s[d.i : d.i+int(n)]
	d.i += int(n)
	if err := d.expect('"'); err != nil {
		return "", err
	}
	return v, nil
}

func (d *decoder) value(depth int) (any, error) {
	if depth > maxDepth {
		return nil, d.errorf("nesting too deep")
	}
	if d.i+1 >= len(d.s) {
		return nil, d.errorf("unexpected end")
	}
	typ := d.s[d.i]
	if typ == 'N' {
		d.i++
		return nil, d.expect(';')
	}
	d.i++
	if err := d.expect(':'); err != nil {
		return nil, err
	}
	switch typ {
	case 'b':
		n, err := d.int(';')
		if err != nil {
			return nil, err
		}
		return n != 0, nil
	case 'i':
		return d.int(';')
	case 'd':
		v, err := d.until(';')
		if err != nil {
			return nil, err
		}
		switch v {
		case "INF":
			v = "+Inf"
		case "-INF":
			v = "-Inf"
		}
		f, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return nil, d.errorf("bad float %q", v)
		}
		return f, nil
	case 's':
		v, err := d.str()
		if err != nil {
			return nil, err
		}
		return v, d.expect(';')
	case 'a':
		return d.array(depth)
	case 'O':
		return d.object(depth)
	}
	d.i -= 2
	return nil, d.errorf("unsupported type %q", typ)
}

func (d *decoder) array(depth int) (*Array, error) {
	n, err := d.int(':')
	if err != nil {
		return nil, err
	}
	if n < 0 || n > int64(len(d.s)) {
		return nil, d.errorf("bad element count %d", n)
	}
	if err := d.expect('{'); err != nil {
		return nil, err
	}
	a := &Array{Keys: make([]any, 0, n), Values: make([]any, 0, n)}
	for range n {
		k, err := d.value(depth + 1)
		if err != nil {
			return nil, err
		}
		switch k.(type) {
		case int64, string:
		default:
			return nil, d.errorf("bad array key %T", k)
		}
		v, err := d.value(depth + 1)
		if err != nil {
			return nil, err
		}
		a.Keys = append(a.Keys, k)
		a.Values = append(a.Values, v)
	}
	return a, d.expect('}')
}

func (d *decoder) object(depth int) (*Object, error) {
	class, err := d.str()
	if err != nil {
		return nil, err
	}
	if err := d.expect(':'); err != nil {
		return nil, err
	}
	n, err := d.int(':')
	if err != nil {
		return nil, err
	}
	if n < 0 || n > int64(len(d.s)) {
		return nil, d.errorf("bad property count %d", n)
	}
	if err := d.expect('{'); err != nil {
		return nil, err
	}
	o := &Object{Class: class, Props: make(map[string]any, n), Visibility: make(map[string]string, n)}
	for range n {
		k, err := d.value(depth + 1)
		if err != nil {
			return nil, err
		}
		v, err := d.value(depth + 1)
		if err != nil {
			return nil, err
		}
		var name, vis string
		switch k := k.(type) {
		case string:
			name, vis = unmangle(k)
		case int64:
			name, vis = strconv.FormatInt(k, 10), "public"
		default:
			return nil, d.errorf("bad property name %T", k)
		}
		if _, dup := o.Props[name]; !dup {
			o.Order = append(o.Order, name)
		}
		o.Props[name] = v
		o.Visibility[name] = vis
	}
	return o, d.expect('}')
}

// unmangle splits a serialized property name: "\0*\0name" is protected,
// "\0Class\0name" private to Class.
func unmangle(k string) (name, visibility string) {
	if len(k) > 0 && k[0] == 0 {
		if j := strings.IndexByte(k[1:], 0); j >= 0 {
			owner := k[1 : j+1]
			if owner == "*" {
				return k[j+2:], "protected"
			}
			return k[j+2:], owner
		}
	}
	return k, "public"
}
