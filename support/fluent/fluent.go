package fluent

import (
	"encoding/json"
	"iter"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/samehelhawary/golara-framework/support/arr"
	"github.com/samehelhawary/golara-framework/support/omap"
)

// Fluent holds a set of attributes. The zero value is empty and ready to
// use. A Fluent is not safe for concurrent writes.
type Fluent struct {
	attrs map[string]any
}

// New returns a Fluent holding a shallow copy of attrs.
func New(attrs map[string]any) *Fluent {
	return &Fluent{attrs: maps.Clone(attrs)}
}

func (f *Fluent) data() map[string]any {
	if f.attrs == nil {
		f.attrs = map[string]any{}
	}
	return f.attrs
}

// Get returns the attribute at the dotted key, or nil when it is missing.
func (f *Fluent) Get(key string) any {
	v, _ := arr.Get(f.attrs, key)
	return v
}

// GetOr returns the attribute at the dotted key, or def when it is
// missing. A present nil attribute is returned as nil.
func (f *Fluent) GetOr(key string, def any) any {
	return arr.GetOr(f.attrs, key, def)
}

// Lookup returns the attribute at the dotted key and whether it exists.
func (f *Fluent) Lookup(key string) (any, bool) {
	return arr.Get(f.attrs, key)
}

// Set stores value at the dotted key, creating nested maps as needed.
func (f *Fluent) Set(key string, value any) *Fluent {
	arr.Set(f.data(), key, value)
	return f
}

// Fill copies attrs into the top level, without interpreting dots.
func (f *Fluent) Fill(attrs map[string]any) *Fluent {
	maps.Copy(f.data(), attrs)
	return f
}

// Unset removes the top-level attribute key.
func (f *Fluent) Unset(key string) *Fluent {
	delete(f.attrs, key)
	return f
}

// Value returns the top-level attribute key (dots are not interpreted), or
// def when it is missing.
func (f *Fluent) Value(key string, def any) any {
	if v, ok := f.attrs[key]; ok {
		return v
	}
	return def
}

// Scope returns a new Fluent over the attribute at key (or def when it is
// missing). Maps are used as they are; a list becomes a map keyed by
// index; any other non-nil value is stored under "0".
func (f *Fluent) Scope(key string, def any) *Fluent {
	return &Fluent{attrs: toAttrs(f.GetOr(key, def))}
}

func toAttrs(v any) map[string]any {
	switch x := v.(type) {
	case nil:
		return map[string]any{}
	case map[string]any:
		return x
	case *omap.Map[string, any]:
		return x.ToMap()
	case []any:
		out := make(map[string]any, len(x))
		for i, e := range x {
			out[strconv.Itoa(i)] = e
		}
		return out
	}
	return map[string]any{"0": v}
}

// All returns every attribute, or, with keys, a nested map holding just the
// dotted keys given (missing keys are set to nil).
func (f *Fluent) All(keys ...string) map[string]any {
	if len(keys) == 0 {
		return maps.Clone(f.data())
	}
	out := make(map[string]any, len(keys))
	for _, k := range keys {
		arr.Set(out, k, f.Get(k))
	}
	return out
}

// Attributes returns the underlying attribute map, not a copy: writing
// to it changes the Fluent. All and ToArray return copies.
func (f *Fluent) Attributes() map[string]any { return f.data() }

// ToArray returns a copy of the attributes.
func (f *Fluent) ToArray() map[string]any { return maps.Clone(f.data()) }

// Len returns the number of top-level attributes.
func (f *Fluent) Len() int { return len(f.attrs) }

// IsEmpty reports whether there are no attributes.
func (f *Fluent) IsEmpty() bool { return len(f.attrs) == 0 }

// IsNotEmpty reports whether there is at least one attribute.
func (f *Fluent) IsNotEmpty() bool { return len(f.attrs) > 0 }

// Each iterates over the top-level attributes in sorted key order.
func (f *Fluent) Each() iter.Seq2[string, any] {
	return func(yield func(string, any) bool) {
		for _, k := range slices.Sorted(maps.Keys(f.attrs)) {
			if !yield(k, f.attrs[k]) {
				return
			}
		}
	}
}

// MarshalJSON encodes the attributes as a JSON object.
func (f *Fluent) MarshalJSON() ([]byte, error) {
	return json.Marshal(f.data())
}

// UnmarshalJSON decodes a JSON object into the attributes, replacing them.
func (f *Fluent) UnmarshalJSON(b []byte) error {
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	f.attrs = m
	return nil
}

// ToJSON returns the attributes encoded as JSON.
func (f *Fluent) ToJSON() (string, error) {
	b, err := json.Marshal(f.data())
	return string(b), err
}

// ToPrettyJSON returns the attributes encoded as JSON, indented with four
// spaces.
func (f *Fluent) ToPrettyJSON() (string, error) {
	b, err := json.MarshalIndent(f.data(), "", "    ")
	return string(b), err
}

// Exists is an alias of Has.
func (f *Fluent) Exists(keys ...string) bool { return f.Has(keys...) }

// Has reports whether every dotted key is present, nil values included.
func (f *Fluent) Has(keys ...string) bool {
	for _, k := range keys {
		if !arr.Has(f.attrs, k) {
			return false
		}
	}
	return len(keys) > 0
}

// HasAny reports whether at least one dotted key is present.
func (f *Fluent) HasAny(keys ...string) bool { return arr.HasAny(f.attrs, keys...) }

// Missing reports whether not every key is present.
func (f *Fluent) Missing(keys ...string) bool { return !f.Has(keys...) }

// Filled reports whether every key holds a non-blank value. Booleans and
// containers always count as filled; nil and whitespace-only strings never
// do.
func (f *Fluent) Filled(keys ...string) bool {
	for _, k := range keys {
		if f.isBlank(k) {
			return false
		}
	}
	return true
}

// Blank reports whether every key is blank or missing.
func (f *Fluent) Blank(keys ...string) bool {
	for _, k := range keys {
		if !f.isBlank(k) {
			return false
		}
	}
	return true
}

// FilledAny reports whether at least one key holds a non-blank value.
func (f *Fluent) FilledAny(keys ...string) bool {
	for _, k := range keys {
		if !f.isBlank(k) {
			return true
		}
	}
	return false
}

func (f *Fluent) isBlank(key string) bool {
	v := f.Get(key)
	switch v.(type) {
	case bool, map[string]any, []any, *omap.Map[string, any]:
		return false
	}
	s, _ := toString(v)
	return strings.TrimSpace(s) == ""
}

// WhenHas calls fn with the value when key is present, otherwise calls
// otherwise (which may be nil).
func (f *Fluent) WhenHas(key string, fn func(any), otherwise func()) *Fluent {
	if v, ok := f.Lookup(key); ok {
		fn(v)
	} else if otherwise != nil {
		otherwise()
	}
	return f
}

// WhenFilled calls fn with the value when key is filled, otherwise calls
// otherwise (which may be nil).
func (f *Fluent) WhenFilled(key string, fn func(any), otherwise func()) *Fluent {
	if f.Filled(key) {
		fn(f.Get(key))
	} else if otherwise != nil {
		otherwise()
	}
	return f
}

// WhenMissing calls fn when key is missing, otherwise calls otherwise
// (which may be nil).
func (f *Fluent) WhenMissing(key string, fn func(), otherwise func()) *Fluent {
	if f.Missing(key) {
		fn()
	} else if otherwise != nil {
		otherwise()
	}
	return f
}

// Only returns a nested map holding just the dotted keys that are present.
func (f *Fluent) Only(keys ...string) map[string]any {
	out := make(map[string]any, len(keys))
	for _, k := range keys {
		if v, ok := f.Lookup(k); ok {
			arr.Set(out, k, v)
		}
	}
	return out
}

// Except returns a deep copy of the attributes without the dotted keys.
func (f *Fluent) Except(keys ...string) map[string]any {
	return arr.Except(f.data(), keys...)
}

// Array returns the attribute at key as a container: maps and lists as
// they are, nil (or missing) as an empty list and anything else wrapped in
// a one-element list. With no key it returns all attributes; with several
// it returns Only(keys...).
func (f *Fluent) Array(keys ...string) any {
	switch len(keys) {
	case 0:
		return maps.Clone(f.data())
	case 1:
		v := f.Get(keys[0])
		if arr.Accessible(v) {
			return v
		}
		return arr.Wrap(v)
	}
	return f.Only(keys...)
}
