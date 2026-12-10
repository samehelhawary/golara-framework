package katana

import (
	"bytes"
	"html"
	"strings"
)

// Slot is content a component tag passes to its component: the tag's
// body (the default slot) or an <x-slot> (a named slot), captured as
// HTML when the tag renders, trimmed, with the slot tag's attributes
// (the source framework's ComponentSlot). Echoing a slot writes its
// content unescaped. The zero value is an empty slot.
type Slot struct {
	html HTML
	// Attributes are the <x-slot> tag's attributes.
	Attributes Attributes
}

// NewSlot returns a slot holding html, trimmed of surrounding white
// space, with attrs.
func NewSlot(html HTML, attrs Attributes) Slot {
	return Slot{html: HTML(strings.TrimSpace(string(html))), Attributes: attrs}
}

// TextSlot returns a slot holding s escaped.
func TextSlot(s string) Slot { return Slot{html: HTML(EscapeString(s))} }

// ToHTML returns the slot's content; it makes Slot an [Htmlable].
func (s Slot) ToHTML() HTML { return s.html }

// String returns the slot's content.
func (s Slot) String() string { return string(s.html) }

// IsEmpty reports whether the slot has no content at all.
func (s Slot) IsEmpty() bool { return s.html == "" }

// IsNotEmpty reports whether the slot has content.
func (s Slot) IsNotEmpty() bool { return s.html != "" }

// HasActualContent reports whether the slot has content other than
// HTML comments and white space. With a filter, it reports whether
// filter(content) is not empty instead.
func (s Slot) HasActualContent(filter ...func(string) string) bool {
	if len(filter) > 0 && filter[0] != nil {
		return filter[0](string(s.html)) != ""
	}
	return strings.TrimSpace(stripComments(string(s.html))) != ""
}

// stripComments removes <!-- … --> comments (an unclosed one runs to
// the end).
func stripComments(s string) string {
	if !strings.Contains(s, "<!--") {
		return s
	}
	var b strings.Builder
	for {
		i := strings.Index(s, "<!--")
		if i < 0 {
			b.WriteString(s)
			return b.String()
		}
		b.WriteString(s[:i])
		j := strings.Index(s[i+4:], "-->")
		if j < 0 {
			return b.String()
		}
		s = s[i+4+j+3:]
	}
}

// Component holds what every component receives besides its props: the
// attributes not taken as props, the default slot and the named slots no
// prop declares. Generated component data embeds it; so do hand-written
// data types of class-based components (@data).
type Component struct {
	// Attributes are the tag's attributes that are not props.
	Attributes Attributes
	// Slot is the tag's body.
	Slot Slot
	// Slots are the named slots no prop of type Slot takes, by name.
	Slots map[string]Slot
}

// Mark returns the current length of the output, for [Writer.TakeHTML]
// and [Writer.TakeSlot].
func (w *Writer) Mark() int { return len(w.buf) }

// TakeHTML removes what was written since mark and returns it (the
// value of a component tag's attribute with echoes).
func (w *Writer) TakeHTML(mark int) HTML {
	mark = max(mark, 0)
	if mark >= len(w.buf) {
		return ""
	}
	out := HTML(w.buf[mark:])
	w.buf = w.buf[:mark]
	return out
}

// TakeSlot removes what was written since mark and returns it as a slot
// with attrs.
func (w *Writer) TakeSlot(mark int, attrs Attributes) Slot {
	mark = max(mark, 0)
	if mark >= len(w.buf) {
		return Slot{Attributes: attrs}
	}
	out := HTML(bytes.TrimSpace(w.buf[mark:]))
	w.buf = w.buf[:mark]
	return Slot{html: out, Attributes: attrs}
}

// PushComponent records the data a component tag passes (the props it
// sets and its attribute bag, named as the tag names them) before the
// tag's slots and the component render; @aware reads it. The props are
// copied into a buffer the writer reuses, so recording does not
// allocate. Generated code calls it only when a view of the package uses
// @aware.
func (w *Writer) PushComponent(attrs Attributes, props ...Attr) {
	from := len(w.compProps)
	w.compProps = append(w.compProps, props...)
	w.comps = append(w.comps, compFrame{attrs: attrs, from: from, to: len(w.compProps)})
}

// PopComponent drops the data the last PushComponent recorded.
func (w *Writer) PopComponent() {
	n := len(w.comps)
	if n == 0 {
		return
	}
	f := w.comps[n-1]
	clear(w.compProps[f.from:])
	w.compProps = w.compProps[:f.from]
	w.comps[n-1] = compFrame{}
	w.comps = w.comps[:n-1]
}

// compFrame is the data of an enclosing component tag: its bag and its
// props, in Writer.compProps[from:to].
type compFrame struct {
	attrs    Attributes
	from, to int
}

// Aware returns the value of key that the innermost enclosing component
// tag passed (the source framework's @aware): the component being
// rendered first, then its parents. A key matches an attribute of the
// same name or whose camel-case is the key (user-id matches userId). The
// value is converted with [As]; def is returned when no tag passed key
// or the value does not convert.
func Aware[T any](w *Writer, key string, def T) T {
	match := func(list []Attr) (T, bool, bool) {
		for _, at := range list {
			if at.Key == key || camel(at.Key) == key {
				v, ok := As[T](at.Value)
				if !ok {
					v = def
				}
				return v, true, ok
			}
		}
		return def, false, false
	}
	for i := len(w.comps) - 1; i >= 0; i-- {
		f := w.comps[i]
		if v, found, _ := match(w.compProps[f.from:f.to]); found {
			return v
		}
		if v, found, _ := match(f.attrs.list); found {
			return v
		}
	}
	return def
}

// As converts a value passed to a component (a prop given by name, an
// @aware value, an attribute taken as a prop) to T:
//   - a value of type T is returned as it is;
//   - HTML and Slot convert to string as text (entities decoded, since
//     a tag's static attribute values arrive escaped);
//   - string converts to HTML escaped, and to Slot as [TextSlot];
//   - HTML converts to Slot, and Slot to HTML;
//   - for bool, an attribute without a value (true) and the strings
//     "true", "1" are true; "false", "0" and "" are false;
//   - for the integer and float types, numbers convert when the value is
//     exact and strings (also HTML) parse.
//
// It reports false when v does not convert.
func As[T any](v any) (T, bool) {
	if x, ok := v.(T); ok {
		return x, true
	}
	var t T
	ok := false
	switch p := any(&t).(type) {
	case *string:
		switch x := v.(type) {
		case HTML:
			*p, ok = html.UnescapeString(string(x)), true
		case Slot:
			*p, ok = html.UnescapeString(string(x.html)), true
		}
	case *HTML:
		switch x := v.(type) {
		case string:
			*p, ok = HTML(EscapeString(x)), true
		case Slot:
			*p, ok = x.html, true
		}
	case *Slot:
		switch x := v.(type) {
		case string:
			*p, ok = TextSlot(x), true
		case HTML:
			*p, ok = NewSlot(x, Attributes{}), true
		}
	case *bool:
		switch x := v.(type) {
		case string, HTML:
			switch strings.TrimSpace(text(x)) {
			case "true", "1":
				*p, ok = true, true
			case "false", "0", "":
				ok = true
			}
		}
	case *int:
		*p, ok = asInt[int](v, 64)
	case *int8:
		*p, ok = asInt[int8](v, 8)
	case *int16:
		*p, ok = asInt[int16](v, 16)
	case *int32:
		*p, ok = asInt[int32](v, 32)
	case *int64:
		*p, ok = asInt[int64](v, 64)
	case *uint:
		*p, ok = asUint[uint](v, 64)
	case *uint8:
		*p, ok = asUint[uint8](v, 8)
	case *uint16:
		*p, ok = asUint[uint16](v, 16)
	case *uint32:
		*p, ok = asUint[uint32](v, 32)
	case *uint64:
		*p, ok = asUint[uint64](v, 64)
	case *float32:
		var f float64
		f, ok = toFloat64(v)
		*p = float32(f)
	case *float64:
		*p, ok = toFloat64(v)
	}
	return t, ok
}

func asInt[N int | int8 | int16 | int32 | int64](v any, bits int) (N, bool) {
	n, ok := toInt64(v)
	if !ok || !intFits(n, bits) {
		return 0, false
	}
	return N(n), true
}

func asUint[N uint | uint8 | uint16 | uint32 | uint64](v any, bits int) (N, bool) {
	n, ok := toUint64(v)
	if !ok || !uintFits(n, bits) {
		return 0, false
	}
	return N(n), true
}
