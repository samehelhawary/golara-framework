package jsonschema

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"unicode/utf8"
)

// Schema is a JSON object that keeps its key order: a serialized schema
// (ToSchema), or a decoded one (DecodeSchema). Values are nil, bool, string,
// int64, float64, json.Number, []any, map[string]any or *Schema.
type Schema struct {
	keys []string
	vals map[string]any
}

// NewSchema returns an empty Schema.
func NewSchema() *Schema { return &Schema{vals: map[string]any{}} }

// Set sets key, keeping its position when it exists.
func (s *Schema) Set(key string, v any) *Schema {
	if s.vals == nil {
		s.vals = map[string]any{}
	}
	if _, ok := s.vals[key]; !ok {
		s.keys = append(s.keys, key)
	}
	s.vals[key] = v
	return s
}

// Get returns the value at key.
func (s *Schema) Get(key string) (any, bool) {
	if s == nil {
		return nil, false
	}
	v, ok := s.vals[key]
	return v, ok
}

// Has reports whether key is set.
func (s *Schema) Has(key string) bool { _, ok := s.Get(key); return ok }

// Delete removes key.
func (s *Schema) Delete(key string) {
	if _, ok := s.vals[key]; !ok {
		return
	}
	delete(s.vals, key)
	s.keys = slices.DeleteFunc(s.keys, func(k string) bool { return k == key })
}

// Keys returns the keys in order.
func (s *Schema) Keys() []string {
	if s == nil {
		return nil
	}
	return slices.Clone(s.keys)
}

// Len returns the number of keys.
func (s *Schema) Len() int {
	if s == nil {
		return 0
	}
	return len(s.keys)
}

// Clone returns a shallow copy.
func (s *Schema) Clone() *Schema {
	c := &Schema{keys: slices.Clone(s.keys), vals: maps.Clone(s.vals)}
	if c.vals == nil {
		c.vals = map[string]any{}
	}
	return c
}

// ToMap returns the schema as plain maps and slices (key order is lost).
func (s *Schema) ToMap() map[string]any {
	out := make(map[string]any, len(s.keys))
	for _, k := range s.keys {
		out[k] = plain(s.vals[k])
	}
	return out
}

func plain(v any) any {
	switch t := v.(type) {
	case *Schema:
		return t.ToMap()
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = plain(e)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, e := range t {
			out[k] = plain(e)
		}
		return out
	}
	return v
}

// MarshalJSON encodes the schema as compact JSON, keys in order.
func (s *Schema) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	if err := encode(&b, s, "", ""); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// String returns the schema as JSON pretty-printed the way PHP's
// json_encode(JSON_PRETTY_PRINT) writes it: four-space indents, escaped
// slashes and non-ASCII characters as \u escapes.
func (s *Schema) String() string {
	var b bytes.Buffer
	if err := encode(&b, s, "\n", "    "); err != nil {
		return ""
	}
	return b.String()
}

// encode writes v as JSON. nl and indent are empty for compact output.
func encode(b *bytes.Buffer, v any, nl, indent string) error {
	return encodeAt(b, v, nl, indent, 0)
}

func encodeAt(b *bytes.Buffer, v any, nl, indent string, depth int) error {
	sep := ":"
	if nl != "" {
		sep = ": "
	}
	pad := func(d int) {
		if nl == "" {
			return
		}
		b.WriteString(nl)
		for range d {
			b.WriteString(indent)
		}
	}
	switch t := v.(type) {
	case nil:
		b.WriteString("null")
	case bool:
		b.WriteString(strconv.FormatBool(t))
	case string:
		writeString(b, t)
	case int:
		b.WriteString(strconv.Itoa(t))
	case int64:
		b.WriteString(strconv.FormatInt(t, 10))
	case int32:
		b.WriteString(strconv.FormatInt(int64(t), 10))
	case uint:
		b.WriteString(strconv.FormatUint(uint64(t), 10))
	case uint64:
		b.WriteString(strconv.FormatUint(t, 10))
	case float32:
		return writeFloat(b, float64(t))
	case float64:
		return writeFloat(b, t)
	case json.Number:
		b.WriteString(t.String())
	case wholeFloat:
		return writeWhole(b, float64(t))
	case *Schema:
		if t.Len() == 0 {
			b.WriteString("{}")
			return nil
		}
		b.WriteByte('{')
		for i, k := range t.keys {
			if i > 0 {
				b.WriteByte(',')
			}
			pad(depth + 1)
			writeString(b, k)
			b.WriteString(sep)
			if err := encodeAt(b, t.vals[k], nl, indent, depth+1); err != nil {
				return err
			}
		}
		pad(depth)
		b.WriteByte('}')
	case map[string]any:
		s := NewSchema()
		for _, k := range slices.Sorted(maps.Keys(t)) {
			s.Set(k, t[k])
		}
		return encodeAt(b, s, nl, indent, depth)
	case []any:
		if len(t) == 0 {
			b.WriteString("[]")
			return nil
		}
		b.WriteByte('[')
		for i, e := range t {
			if i > 0 {
				b.WriteByte(',')
			}
			pad(depth + 1)
			if err := encodeAt(b, e, nl, indent, depth+1); err != nil {
				return err
			}
		}
		pad(depth)
		b.WriteByte(']')
	case []string:
		items := make([]any, len(t))
		for i, e := range t {
			items[i] = e
		}
		return encodeAt(b, items, nl, indent, depth)
	default:
		// Other values (structs, typed slices) go through encoding/json.
		raw, err := json.Marshal(t)
		if err != nil {
			return err
		}
		var dec any
		d := json.NewDecoder(bytes.NewReader(raw))
		d.UseNumber()
		if err := d.Decode(&dec); err != nil {
			return err
		}
		return encodeAt(b, dec, nl, indent, depth)
	}
	return nil
}

// wholeFloat is a number bound written without a fraction when whole.
type wholeFloat float64

func writeWhole(b *bytes.Buffer, f float64) error {
	if f == math.Trunc(f) && math.Abs(f) < 1e15 {
		b.WriteString(strconv.FormatInt(int64(f), 10))
		return nil
	}
	return writeFloat(b, f)
}

// writeFloat writes f as PHP does with serialize_precision -1: the
// shortest round-tripping form, with ".0" on whole values.
func writeFloat(b *bytes.Buffer, f float64) error {
	if math.IsInf(f, 0) || math.IsNaN(f) {
		return fmt.Errorf("%w: %v is not a JSON number", ErrInvalid, f)
	}
	s := strconv.FormatFloat(f, 'g', -1, 64)
	if e := bytes.IndexByte([]byte(s), 'e'); e >= 0 {
		mant, exp := s[:e], s[e+1:]
		if !bytes.ContainsRune([]byte(mant), '.') {
			mant += ".0"
		}
		if exp[0] == '+' {
			exp = exp[1:]
			s = mant + "e+" + trimZeros(exp)
		} else {
			s = mant + "e-" + trimZeros(exp[1:])
		}
	} else if !bytes.ContainsRune([]byte(s), '.') {
		s += ".0"
	}
	b.WriteString(s)
	return nil
}

func trimZeros(s string) string {
	for len(s) > 1 && s[0] == '0' {
		s = s[1:]
	}
	return s
}

// writeString writes s as PHP's json_encode does by default: "/" as "\/",
// non-ASCII as \u escapes (surrogate pairs above the BMP).
func writeString(b *bytes.Buffer, s string) {
	const hex = "0123456789abcdef"
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '/':
			b.WriteString(`\/`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			switch {
			case r < 0x20 || r == utf8.RuneError:
				fmt.Fprintf(b, `\u%04x`, r)
			case r < 0x80:
				b.WriteRune(r)
			case r <= 0xFFFF:
				b.WriteString(`\u`)
				for i := 12; i >= 0; i -= 4 {
					b.WriteByte(hex[(r>>uint(i))&0xF])
				}
			default:
				r -= 0x10000
				fmt.Fprintf(b, `\u%04x\u%04x`, 0xD800+(r>>10), 0xDC00+(r&0x3FF))
			}
		}
	}
	b.WriteByte('"')
}
