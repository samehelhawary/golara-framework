package katana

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
func NewSlot(html HTML, attrs Attributes) Slot { panic(errContract) }

// TextSlot returns a slot holding s escaped.
func TextSlot(s string) Slot { panic(errContract) }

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
func (s Slot) HasActualContent(filter ...func(string) string) bool { panic(errContract) }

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
func (w *Writer) TakeHTML(mark int) HTML { panic(errContract) }

// TakeSlot removes what was written since mark and returns it as a slot
// with attrs.
func (w *Writer) TakeSlot(mark int, attrs Attributes) Slot { panic(errContract) }

// PushComponent records the data a component tag passes (its props and
// attributes, named as the tag names them) before the tag's slots and
// the component render; @aware reads it. Generated code calls it only
// when a view of the package uses @aware.
func (w *Writer) PushComponent(data Attributes) { panic(errContract) }

// PopComponent drops the data the last PushComponent recorded.
func (w *Writer) PopComponent() { panic(errContract) }

// Aware returns the value of key that the innermost enclosing component
// tag passed (the source framework's @aware): the component being
// rendered first, then its parents. A key matches an attribute of the
// same name or whose camel-case is the key (user-id matches userId). The
// value is converted with [As];
// def is returned when no tag passed key or the value does not convert.
func Aware[T any](w *Writer, key string, def T) T { panic(errContract) }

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
func As[T any](v any) (T, bool) { panic(errContract) }
