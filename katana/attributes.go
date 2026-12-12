package katana

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Attr is one attribute of an [Attributes] bag.
//
// Value decides how the attribute renders:
//   - nil and false leave the attribute out;
//   - true renders key="key" (key="" for x-data and wire:* attributes,
//     which Alpine and Livewire read as flags);
//   - HTML, Htmlable values and Slot are trusted markup, written as they
//     are (trimmed, with " written as &quot; so the attribute stays
//     closed);
//   - anything else is formatted as {{ }} formats it, trimmed and
//     escaped.
//
// A component tag's static attribute values (class="mt-4", title="Hi
// {{ name }}") are template text, so they arrive as HTML with their
// echoes escaped; bound values (:title="post.Title") keep their Go value
// and are escaped when rendered.
type Attr struct {
	Key   string
	Value any
}

// Attributes is a component's attribute bag (the source framework's
// ComponentAttributeBag): an ordered list of attributes, each key at
// most once. Attributes is a value: every method returns a new bag and
// leaves the receiver unchanged. The zero value is an empty bag.
//
// Echoing a bag ({{ attributes }}) writes key="value" pairs separated by
// spaces; see [Attr] for how values render.
type Attributes struct {
	list []Attr
}

// NewAttributes returns a bag holding attrs in order; a key given twice
// keeps its first position and its last value.
func NewAttributes(attrs ...Attr) Attributes {
	if len(attrs) == 0 {
		return Attributes{}
	}
	a := Attributes{list: make([]Attr, 0, len(attrs))}
	for _, at := range attrs {
		a.set(at.Key, at.Value)
	}
	return a
}

// set sets key in place (the bag owns its list).
func (a *Attributes) set(key string, value any) {
	if i := a.index(key); i >= 0 {
		a.list[i].Value = value
		return
	}
	a.list = append(a.list, Attr{Key: key, Value: value})
}

func (a Attributes) index(key string) int {
	for i := range a.list {
		if a.list[i].Key == key {
			return i
		}
	}
	return -1
}

// AttributesOf returns a bag from key/value pairs, as log/slog takes
// them: each Attr or Attributes argument is added as it is, otherwise a
// string key is followed by its value. A key without a value gets nil;
// a non-string key is formatted with fmt.Sprint.
func AttributesOf(args ...any) Attributes { return attributesOf(0, args) }

// attributesOf is AttributesOf with room for extra more attributes.
func attributesOf(extra int, args []any) Attributes {
	var a Attributes
	if n := len(args) + extra; n > 0 {
		a.list = make([]Attr, 0, n)
	}
	for i := 0; i < len(args); i++ {
		switch x := args[i].(type) {
		case Attr:
			a.set(x.Key, x.Value)
		case Attributes:
			for _, at := range x.list {
				a.set(at.Key, at.Value)
			}
		default:
			key, ok := x.(string)
			if !ok {
				key = fmt.Sprint(x)
			}
			var v any
			if i+1 < len(args) {
				i++
				v = args[i]
			}
			a.set(key, v)
		}
	}
	return a
}

// Len returns the number of attributes.
func (a Attributes) Len() int { return len(a.list) }

// All returns the attributes in order. The slice must not be modified.
func (a Attributes) All() []Attr { return a.list }

// Map returns the attributes as a map (the source framework's toArray).
func (a Attributes) Map() map[string]any {
	m := make(map[string]any, len(a.list))
	for _, at := range a.list {
		m[at.Key] = at.Value
	}
	return m
}

// Keys returns the keys in order.
func (a Attributes) Keys() []string {
	keys := make([]string, len(a.list))
	for i, at := range a.list {
		keys[i] = at.Key
	}
	return keys
}

// Get returns the value of key, or def (nil without one) when the bag
// does not have it.
func (a Attributes) Get(key string, def ...any) any {
	if v, ok := a.Lookup(key); ok {
		return v
	}
	if len(def) > 0 {
		return def[0]
	}
	return nil
}

// Lookup returns the value of key and whether the bag has it.
func (a Attributes) Lookup(key string) (any, bool) {
	if i := a.index(key); i >= 0 {
		return a.list[i].Value, true
	}
	return nil, false
}

// First returns the first attribute's value, or def (nil without one)
// for an empty bag.
func (a Attributes) First(def ...any) any {
	if len(a.list) > 0 {
		return a.list[0].Value
	}
	if len(def) > 0 {
		return def[0]
	}
	return nil
}

// Exists reports whether the bag has every key, nil values included.
func (a Attributes) Exists(keys ...string) bool {
	for _, k := range keys {
		if a.index(k) < 0 {
			return false
		}
	}
	return true
}

// Has reports whether the bag has every key, nil values included (the
// source framework's has, which is exists for a bag).
func (a Attributes) Has(keys ...string) bool { return a.Exists(keys...) }

// HasAny reports whether the bag has at least one of keys.
func (a Attributes) HasAny(keys ...string) bool {
	for _, k := range keys {
		if a.index(k) >= 0 {
			return true
		}
	}
	return false
}

// Missing reports whether the bag has none of keys.
func (a Attributes) Missing(keys ...string) bool { return !a.HasAny(keys...) }

// blank reports whether v counts as not filled.
func blank(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(x) == ""
	case HTML:
		return strings.TrimSpace(string(x)) == ""
	case Slot:
		return strings.TrimSpace(string(x.html)) == ""
	case []any:
		return len(x) == 0
	case []string:
		return len(x) == 0
	case map[string]any:
		return len(x) == 0
	case hasLen:
		return x.Len() == 0
	}
	return false
}

// Filled reports whether every key has a non-blank value: not nil, not
// a string or HTML of only white space, not an empty slice or map.
// false and 0 are filled, as in the source framework.
func (a Attributes) Filled(keys ...string) bool {
	for _, k := range keys {
		if blank(a.Get(k)) {
			return false
		}
	}
	return true
}

// IsNotFilled reports whether every key is blank (or missing).
func (a Attributes) IsNotFilled(keys ...string) bool {
	for _, k := range keys {
		if !blank(a.Get(k)) {
			return false
		}
	}
	return true
}

// AnyFilled reports whether at least one key is filled.
func (a Attributes) AnyFilled(keys ...string) bool {
	for _, k := range keys {
		if !blank(a.Get(k)) {
			return true
		}
	}
	return false
}

// text formats v as {{ }} would, without escaping.
func text(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case HTML:
		return string(x)
	}
	var w Writer
	w.value(v, false)
	return string(w.buf)
}

// String returns the value of key as text: strings and HTML as they
// are, other values formatted as {{ }} formats them (unescaped), def
// (or "") when missing or nil.
func (a Attributes) String(key string, def ...string) string {
	if v := a.Get(key); v != nil {
		return text(v)
	}
	if len(def) > 0 {
		return def[0]
	}
	return ""
}

// Boolean returns the value of key as a bool: true, "1", "true", "on"
// and "yes" (any case) are true, as PHP's FILTER_VALIDATE_BOOLEAN reads
// them; def (or false) when missing or nil.
func (a Attributes) Boolean(key string, def ...bool) bool {
	v := a.Get(key)
	if v == nil {
		return len(def) > 0 && def[0]
	}
	if b, ok := v.(bool); ok {
		return b
	}
	switch strings.ToLower(strings.TrimSpace(text(v))) {
	case "1", "true", "on", "yes":
		return true
	}
	return false
}

// numberPrefix returns the leading decimal number of s (after white
// space), as PHP's intval and floatval read strings: "1ab" is 1, "nan"
// is 0. With integer set, it stops before a fraction or exponent.
func numberPrefix(s string, integer bool) string {
	s = strings.TrimLeft(s, " \t\n\r\v\f")
	i := 0
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		i++
	}
	digits := func() int {
		n := 0
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
			n++
		}
		return n
	}
	n := digits()
	if !integer {
		if i < len(s) && s[i] == '.' {
			save := i
			i++
			if m := digits(); m == 0 && n == 0 {
				i = save
			} else {
				n += m
			}
		}
		if n > 0 && i < len(s) && (s[i] == 'e' || s[i] == 'E') {
			save := i
			i++
			if i < len(s) && (s[i] == '+' || s[i] == '-') {
				i++
			}
			if digits() == 0 {
				i = save
			}
		}
	}
	if n == 0 {
		return ""
	}
	return s[:i]
}

// Integer returns the value of key as an int: numbers are converted
// (floats truncated) and text is read as PHP's intval reads it, its
// leading integer ("12ab" is 12, "1.5" is 1, "abc" is 0); def (or 0)
// when missing or nil.
func (a Attributes) Integer(key string, def ...int) int {
	v := a.Get(key)
	if v == nil {
		if len(def) > 0 {
			return def[0]
		}
		return 0
	}
	if f, ok := number(v); ok {
		return int(f)
	}
	if b, ok := v.(bool); ok {
		if b {
			return 1
		}
		return 0
	}
	n, _ := strconv.Atoi(numberPrefix(text(v), true))
	return n
}

// Float returns the value of key as a float64: numbers are converted
// and text is read as PHP's floatval reads it, its leading number
// ("1.5ab" is 1.5, "abc" is 0); def (or 0) when missing or nil.
func (a Attributes) Float(key string, def ...float64) float64 {
	v := a.Get(key)
	if v == nil {
		if len(def) > 0 {
			return def[0]
		}
		return 0
	}
	if f, ok := number(v); ok {
		return f
	}
	if b, ok := v.(bool); ok {
		if b {
			return 1
		}
		return 0
	}
	f, _ := strconv.ParseFloat(numberPrefix(text(v), false), 64)
	return f
}

// number returns a Go number as a float64.
func number(v any) (float64, bool) {
	switch x := v.(type) {
	case int:
		return float64(x), true
	case int8:
		return float64(x), true
	case int16:
		return float64(x), true
	case int32:
		return float64(x), true
	case int64:
		return float64(x), true
	case uint:
		return float64(x), true
	case uint8:
		return float64(x), true
	case uint16:
		return float64(x), true
	case uint32:
		return float64(x), true
	case uint64:
		return float64(x), true
	case float32:
		return float64(x), true
	case float64:
		return x, true
	}
	return 0, false
}

// Only returns the attributes whose key is one of keys, in the bag's
// order.
func (a Attributes) Only(keys ...string) Attributes {
	return a.Filter(func(k string, _ any) bool { return contains(keys, k) })
}

// Except returns the attributes whose key is none of keys.
func (a Attributes) Except(keys ...string) Attributes {
	return a.Filter(func(k string, _ any) bool { return !contains(keys, k) })
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// Filter returns the attributes keep accepts.
func (a Attributes) Filter(keep func(key string, value any) bool) Attributes {
	var out Attributes
	if len(a.list) > 0 {
		out.list = make([]Attr, 0, len(a.list))
	}
	for _, at := range a.list {
		if keep(at.Key, at.Value) {
			out.list = append(out.list, at)
		}
	}
	return out
}

func startsWithAny(s string, prefixes []string) bool {
	for _, p := range prefixes {
		if p != "" && strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// WhereStartsWith returns the attributes whose key starts with one of
// prefixes.
func (a Attributes) WhereStartsWith(prefixes ...string) Attributes {
	return a.Filter(func(k string, _ any) bool { return startsWithAny(k, prefixes) })
}

// WhereDoesntStartWith returns the attributes whose key starts with
// none of prefixes.
func (a Attributes) WhereDoesntStartWith(prefixes ...string) Attributes {
	return a.Filter(func(k string, _ any) bool { return !startsWithAny(k, prefixes) })
}

// ThatStartWith is WhereStartsWith.
func (a Attributes) ThatStartWith(prefixes ...string) Attributes {
	return a.WhereStartsWith(prefixes...)
}

func propNames(names []string) []string {
	out := make([]string, 0, 2*len(names))
	for _, n := range names {
		out = append(out, n, kebab(n))
	}
	return out
}

// OnlyProps returns the attributes named like props: each name as it
// is and in kebab-case (userId and user-id).
func (a Attributes) OnlyProps(names ...string) Attributes { return a.Only(propNames(names)...) }

// ExceptProps returns the attributes not named like props.
func (a Attributes) ExceptProps(names ...string) Attributes { return a.Except(propNames(names)...) }

// With returns the bag with key set to value: replaced in place, or
// added at the end.
func (a Attributes) With(key string, value any) Attributes {
	out := Attributes{list: make([]Attr, len(a.list), len(a.list)+1)}
	copy(out.list, a.list)
	out.set(key, value)
	return out
}

// Without returns the bag without keys.
func (a Attributes) Without(keys ...string) Attributes { return a.Except(keys...) }

// htmlPiece returns v as HTML: strings and formatted values escaped,
// HTML kept.
func htmlPiece(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case bool:
		if !x {
			return ""
		}
	case string:
		return EscapeString(x)
	case HTML:
		return string(x)
	case Slot:
		return string(x.html)
	case Htmlable:
		return string(x.ToHTML())
	}
	var w Writer
	w.value(v, true)
	return string(w.buf)
}

// Merge returns the bag merged into defaults, given as for
// [AttributesOf]: the result lists the defaults' keys first, in their
// order, then the bag's other keys. The bag's values win, except for
// class and style, and for keys whose default is [Prepends], whose
// values are joined: the default first, then the bag's value, separated
// by a space, blanks and duplicates dropped (style values end with ;).
// Default strings are escaped when rendered; HTML defaults are not.
func (a Attributes) Merge(defaults ...any) Attributes {
	out := attributesOf(len(a.list), defaults) // owned: updated in place
	defs := len(out.list)
	// Which defaults are appendable, before the joins replace them.
	var appendables []bool
	for i := range out.list {
		if _, ok := out.list[i].Value.(Appendable); ok {
			if appendables == nil {
				appendables = make([]bool, defs)
			}
			appendables[i] = true
		}
	}
	// The bag's class, style and appendable keys first, joined with
	// their defaults; then its other keys, replacing theirs.
	for pass := 0; pass < 2; pass++ {
		for _, at := range a.list {
			i := out.index(at.Key)
			appendable := i >= 0 && i < defs && appendables != nil && appendables[i]
			joins := at.Key == "class" || at.Key == "style" || appendable
			if joins != (pass == 0) {
				continue
			}
			if !joins {
				out.set(at.Key, at.Value)
				continue
			}
			var dv string
			if i >= 0 {
				def := out.list[i].Value
				if ap, ok := def.(Appendable); ok {
					def = ap.Value
				}
				dv = htmlPiece(def)
			}
			v := htmlPiece(at.Value)
			if at.Key == "style" {
				v = finish(v, ";")
				if dv != "" {
					dv = finish(dv, ";")
				}
			}
			joined := v
			switch {
			case dv == "" || dv == v:
			case v == "":
				joined = dv
			default:
				joined = dv + " " + v
			}
			out.set(at.Key, HTML(joined))
		}
	}
	for i := range out.list[:defs] {
		if ap, ok := out.list[i].Value.(Appendable); ok {
			out.list[i].Value = ap.Value
		}
	}
	return out
}

func finish(s, suffix string) string {
	if strings.HasSuffix(s, suffix) {
		return s
	}
	return s + suffix
}

// Class merges a class attribute built from classes (see [Classes])
// before the bag's own class.
func (a Attributes) Class(classes ...any) Attributes { return a.Merge("class", Classes(classes...)) }

// Style merges a style attribute built from styles (see [Styles])
// before the bag's own style.
func (a Attributes) Style(styles ...any) Attributes { return a.Merge("style", Styles(styles...)) }

// Prepends marks value as a default that is joined before the bag's
// value instead of being replaced by it: attributes.Merge("data-action",
// attributes.Prepends("toggle")).
func (a Attributes) Prepends(value any) Appendable { return Prepends(value) }

// IsEmpty reports whether the bag renders nothing.
func (a Attributes) IsEmpty() bool {
	return len(bytes.TrimSpace(a.AppendTo(nil))) == 0
}

// IsNotEmpty reports whether the bag renders something.
func (a Attributes) IsNotEmpty() bool { return !a.IsEmpty() }

// ToHTML returns the rendered attributes; it makes Attributes an
// [Htmlable].
func (a Attributes) ToHTML() HTML { return HTML(a.AppendTo(nil)) }

// AppendTo appends the rendered attributes to dst.
func (a Attributes) AppendTo(dst []byte) []byte {
	first := true
	for _, at := range a.list {
		var trusted string
		escape := ""
		switch x := at.Value.(type) {
		case nil:
			continue
		case bool:
			if !x {
				continue
			}
			if at.Key != "x-data" && !strings.HasPrefix(at.Key, "wire:") {
				escape = at.Key
			}
		case string:
			escape = x
		case HTML:
			trusted = string(x)
		case Slot:
			trusted = string(x.html)
		case Htmlable:
			trusted = string(x.ToHTML())
		case Renderer:
			var w Writer
			_ = x.RenderKatana(&w)
			trusted = string(w.buf)
		case int:
			var b [20]byte
			dst = appendNumber(dst, &first, at.Key, strconv.AppendInt(b[:0], int64(x), 10))
			continue
		case int64:
			var b [20]byte
			dst = appendNumber(dst, &first, at.Key, strconv.AppendInt(b[:0], x, 10))
			continue
		default:
			escape = text(x)
		}
		if !first {
			dst = append(dst, ' ')
		}
		first = false
		dst = append(dst, at.Key...)
		dst = append(dst, '=', '"')
		if trusted != "" {
			trusted = strings.TrimSpace(trusted)
			for {
				i := strings.IndexByte(trusted, '"')
				if i < 0 {
					break
				}
				dst = append(dst, trusted[:i]...)
				dst = append(dst, "&quot;"...)
				trusted = trusted[i+1:]
			}
			dst = append(dst, trusted...)
		} else {
			dst = AppendEscaped(dst, strings.TrimSpace(escape))
		}
		dst = append(dst, '"')
	}
	return dst
}

// MarshalJSON encodes the bag as a JSON object in the bag's order.
func (a Attributes) MarshalJSON() ([]byte, error) {
	buf := []byte{'{'}
	for i, at := range a.list {
		if i > 0 {
			buf = append(buf, ',')
		}
		k, _ := json.Marshal(at.Key) // a string always encodes
		v, err := json.Marshal(at.Value)
		if err != nil {
			return nil, err
		}
		buf = append(buf, k...)
		buf = append(buf, ':')
		buf = append(buf, v...)
	}
	return append(buf, '}'), nil
}

// Appendable is a [Attributes.Merge] default joined before the bag's
// value instead of being replaced (the source framework's
// AppendableAttributeValue).
type Appendable struct {
	Value any
}

// Prepends returns value as an [Appendable] default.
func Prepends(value any) Appendable { return Appendable{Value: value} }

// Cond is a conditional item of [Classes] and [Styles]: Value is kept
// when On is true.
type Cond struct {
	Value string
	On    bool
}

// When returns value as a [Cond] kept when on is true. The template
// list ['p-4', 'font-bold' => active] compiles to "p-4", katana.When(
// active, "font-bold").
func When(on bool, value string) Cond { return Cond{Value: value, On: on} }

func cssList(items []any, suffix string) string {
	var b strings.Builder
	for _, it := range items {
		var s string
		switch x := it.(type) {
		case Cond:
			if !x.On {
				continue
			}
			s = x.Value
		default:
			s = text(x)
		}
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(s)
		if suffix != "" && !strings.HasSuffix(s, suffix) {
			b.WriteString(suffix)
		}
	}
	return b.String()
}

// Classes builds a class list (the source framework's
// Arr::toCssClasses): strings and HTML are kept, a [Cond] when On, other
// values formatted as {{ }} formats them; blanks are dropped and the
// rest joined with spaces.
func Classes(items ...any) string { return cssList(items, "") }

// Styles builds a style list (Arr::toCssStyles) as [Classes] does, each
// item ending with a semicolon.
func Styles(items ...any) string { return cssList(items, ";") }

// intFits reports whether x fits in a signed integer of bits.
func intFits(x int64, bits int) bool {
	return bits == 64 || (x >= -1<<(bits-1) && x <= 1<<(bits-1)-1)
}

func uintFits(x uint64, bits int) bool {
	return bits == 64 || x <= 1<<bits-1
}

// toInt64 converts v exactly to an int64.
func toInt64(v any) (int64, bool) {
	switch x := v.(type) {
	case int:
		return int64(x), true
	case int8:
		return int64(x), true
	case int16:
		return int64(x), true
	case int32:
		return int64(x), true
	case int64:
		return x, true
	case uint, uint8, uint16, uint32, uint64:
		u, _ := toUint64(x)
		if u > math.MaxInt64 {
			return 0, false
		}
		return int64(u), true
	case float32:
		return floatToInt64(float64(x))
	case float64:
		return floatToInt64(x)
	case string, HTML:
		s := strings.TrimSpace(text(x))
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			return n, true
		}
		if f, err := strconv.ParseFloat(s, 64); err == nil {
			return floatToInt64(f)
		}
	}
	return 0, false
}

func floatToInt64(f float64) (int64, bool) {
	if f != math.Trunc(f) || f < math.MinInt64 || f >= math.MaxInt64 {
		return 0, false
	}
	return int64(f), true
}

// toUint64 converts v exactly to a uint64.
func toUint64(v any) (uint64, bool) {
	switch x := v.(type) {
	case uint:
		return uint64(x), true
	case uint8:
		return uint64(x), true
	case uint16:
		return uint64(x), true
	case uint32:
		return uint64(x), true
	case uint64:
		return x, true
	case string, HTML:
		s := strings.TrimSpace(text(x))
		if n, err := strconv.ParseUint(s, 10, 64); err == nil {
			return n, true
		}
	}
	n, ok := toInt64(v)
	if !ok || n < 0 {
		return 0, false
	}
	return uint64(n), true
}

// toFloat64 converts a number or numeric text to a float64.
func toFloat64(v any) (float64, bool) {
	if f, ok := number(v); ok {
		return f, true
	}
	switch x := v.(type) {
	case string, HTML:
		if f, err := strconv.ParseFloat(strings.TrimSpace(text(x)), 64); err == nil {
			return f, true
		}
	}
	return 0, false
}

// appendNumber appends key="digits" (digits need no escaping).
func appendNumber(dst []byte, first *bool, key string, digits []byte) []byte {
	if !*first {
		dst = append(dst, ' ')
	}
	*first = false
	dst = append(dst, key...)
	dst = append(dst, '=', '"')
	dst = append(dst, digits...)
	return append(dst, '"')
}
