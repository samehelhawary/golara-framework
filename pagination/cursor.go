package pagination

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Cursor is a position in a cursor-paginated result: the values of the
// order columns of an item, and whether it points to the items after it
// (next) or before it (previous).
type Cursor struct {
	params []Param
	next   bool
}

// NewCursor returns a cursor with the parameters in order.
func NewCursor(params []Param, pointsToNextItems bool) *Cursor {
	return &Cursor{params: slices.Clone(params), next: pointsToNextItems}
}

// CursorFromMap returns a cursor with the parameters of m, sorted by name.
func CursorFromMap(m map[string]any, pointsToNextItems bool) *Cursor {
	params := make([]Param, 0, len(m))
	for _, k := range slices.Sorted(maps.Keys(m)) {
		params = append(params, Param{Key: k, Value: m[k]})
	}
	return &Cursor{params: params, next: pointsToNextItems}
}

// ParameterError reports a cursor without a parameter the query needs.
type ParameterError struct{ Name string }

func (e *ParameterError) Error() string {
	return fmt.Sprintf("pagination: unable to find parameter [%s] in pagination item", e.Name)
}

// Parameter returns the value of the named parameter.
func (c *Cursor) Parameter(name string) (any, error) {
	for _, p := range c.params {
		if p.Key == name {
			return p.Value, nil
		}
	}
	return nil, &ParameterError{Name: name}
}

// Parameters returns the values of the named parameters, in order.
func (c *Cursor) Parameters(names []string) ([]any, error) {
	out := make([]any, len(names))
	for i, n := range names {
		v, err := c.Parameter(n)
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}

// Params returns the parameters, in order.
func (c *Cursor) Params() []Param { return slices.Clone(c.params) }

// PointsToNextItems reports whether the cursor points to the items after
// its position.
func (c *Cursor) PointsToNextItems() bool { return c.next }

// PointsToPreviousItems reports whether the cursor points to the items
// before its position.
func (c *Cursor) PointsToPreviousItems() bool { return !c.next }

// Encode returns the cursor as the source framework encodes it: the
// URL-safe, unpadded base64 of its JSON parameters plus
// "_pointsToNextItems". The JSON is written like PHP's json_encode, so the
// strings are byte-for-byte the source's.
func (c *Cursor) Encode() string {
	var b bytes.Buffer
	b.WriteByte('{')
	for _, p := range c.params {
		phpJSON(&b, p.Key)
		b.WriteByte(':')
		phpJSON(&b, p.Value)
		b.WriteByte(',')
	}
	b.WriteString(`"_pointsToNextItems":`)
	if c.next {
		b.WriteString("true}")
	} else {
		b.WriteString("false}")
	}
	s := base64.StdEncoding.EncodeToString(b.Bytes())
	return strings.NewReplacer("+", "-", "/", "_", "=", "").Replace(s)
}

// String returns the encoded cursor.
func (c *Cursor) String() string { return c.Encode() }

// DecodeCursor decodes an encoded cursor, the source framework's
// Cursor::fromEncoded. It returns nil for anything that is not a valid
// cursor.
func DecodeCursor(encoded string) *Cursor {
	if encoded == "" {
		return nil
	}
	s := strings.NewReplacer("-", "+", "_", "/").Replace(encoded)
	var clean strings.Builder
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if 'A' <= ch && ch <= 'Z' || 'a' <= ch && ch <= 'z' || '0' <= ch && ch <= '9' || ch == '+' || ch == '/' {
			clean.WriteByte(ch)
		}
	}
	raw, err := base64.RawStdEncoding.DecodeString(clean.String())
	if err != nil {
		return nil
	}
	params, err := decodeOrderedObject(raw)
	if err != nil {
		return nil
	}
	c := &Cursor{}
	found := false
	for _, p := range params {
		if p.Key == "_pointsToNextItems" {
			found = true
			c.next = truthy(p.Value)
			continue
		}
		c.params = append(c.params, p)
	}
	if !found {
		return nil
	}
	return c
}

// decodeOrderedObject decodes a JSON object keeping its key order.
// Integers decode as int64 and other numbers as float64, like PHP.
func decodeOrderedObject(data []byte) ([]Param, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return nil, fmt.Errorf("pagination: cursor is not an object")
	}
	var out []Param
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, _ := kt.(string)
		var v any
		if err := dec.Decode(&v); err != nil {
			return nil, err
		}
		out = setParam(out, key, normalizeNumbers(v))
	}
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, fmt.Errorf("pagination: trailing data in cursor")
	}
	return out, nil
}

func normalizeNumbers(v any) any {
	switch x := v.(type) {
	case json.Number:
		if n, err := strconv.ParseInt(string(x), 10, 64); err == nil {
			return n
		}
		f, _ := x.Float64()
		return f
	case []any:
		for i := range x {
			x[i] = normalizeNumbers(x[i])
		}
	case map[string]any:
		for k := range x {
			x[k] = normalizeNumbers(x[k])
		}
	}
	return v
}

func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case int:
		return x != 0
	case int64:
		return x != 0
	case float64:
		return x != 0
	case string:
		return x != "" && x != "0"
	}
	return true
}

// phpJSON writes v like PHP's json_encode with default flags: "/" is
// escaped, non-ASCII characters are \u escapes, and integral floats keep a
// ".0".
func phpJSON(b *bytes.Buffer, v any) {
	switch x := v.(type) {
	case nil:
		b.WriteString("null")
	case string:
		phpJSONString(b, x)
	case []byte:
		phpJSONString(b, string(x))
	case bool:
		b.WriteString(strconv.FormatBool(x))
	case int:
		b.WriteString(strconv.Itoa(x))
	case int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		fmt.Fprint(b, x)
	case float32:
		phpJSONFloat(b, float64(x))
	case float64:
		phpJSONFloat(b, x)
	case time.Time:
		phpJSONString(b, x.Format(time.DateTime))
	case []any:
		b.WriteByte('[')
		for i, e := range x {
			if i > 0 {
				b.WriteByte(',')
			}
			phpJSON(b, e)
		}
		b.WriteByte(']')
	case []Param:
		b.WriteByte('{')
		for i, p := range x {
			if i > 0 {
				b.WriteByte(',')
			}
			phpJSONString(b, p.Key)
			b.WriteByte(':')
			phpJSON(b, p.Value)
		}
		b.WriteByte('}')
	case map[string]any:
		b.WriteByte('{')
		for i, k := range slices.Sorted(maps.Keys(x)) {
			if i > 0 {
				b.WriteByte(',')
			}
			phpJSONString(b, k)
			b.WriteByte(':')
			phpJSON(b, x[k])
		}
		b.WriteByte('}')
	case fmt.Stringer:
		phpJSONString(b, x.String())
	default:
		phpJSONString(b, fmt.Sprint(x))
	}
}

func phpJSONFloat(b *bytes.Buffer, f float64) {
	if math.IsInf(f, 0) || math.IsNaN(f) {
		b.WriteString("0")
		return
	}
	s := strconv.FormatFloat(f, 'g', -1, 64)
	if f == math.Trunc(f) && !strings.ContainsAny(s, "e.") {
		s += ".0"
	}
	if i := strings.IndexByte(s, 'e'); i >= 0 {
		// PHP writes 1.0e+25.
		mant, exp := s[:i], s[i+1:]
		if !strings.Contains(mant, ".") {
			mant += ".0"
		}
		s = mant + "e" + exp
	}
	b.WriteString(s)
}

func phpJSONString(b *bytes.Buffer, s string) {
	const hex = "0123456789abcdef"
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"':
			b.WriteString(`\"`)
		case r == '\\':
			b.WriteString(`\\`)
		case r == '/':
			b.WriteString(`\/`)
		case r == '\b':
			b.WriteString(`\b`)
		case r == '\f':
			b.WriteString(`\f`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r < 0x20 || r >= 0x80:
			if r == utf8.RuneError {
				r = 0xfffd
			}
			write := func(u rune) {
				b.WriteString(`\u`)
				b.WriteByte(hex[u>>12&15])
				b.WriteByte(hex[u>>8&15])
				b.WriteByte(hex[u>>4&15])
				b.WriteByte(hex[u&15])
			}
			if r > 0xffff {
				r -= 0x10000
				write(0xd800 + (r >> 10))
				write(0xdc00 + (r & 0x3ff))
			} else {
				write(r)
			}
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
}
