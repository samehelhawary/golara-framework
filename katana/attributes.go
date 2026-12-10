package katana

import "errors"

// errContract marks the slice 3 runtime stubs; it disappears once they
// are implemented.
var errContract = errors.New("katana: not implemented")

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
func NewAttributes(attrs ...Attr) Attributes { panic(errContract) }

// AttributesOf returns a bag from key/value pairs, as log/slog takes
// them: each Attr or Attributes argument is added as it is, otherwise a
// string key is followed by its value. A key without a value gets nil;
// a non-string key is formatted with fmt.Sprint.
func AttributesOf(args ...any) Attributes { panic(errContract) }

// Len returns the number of attributes.
func (a Attributes) Len() int { panic(errContract) }

// All returns the attributes in order. The slice must not be modified.
func (a Attributes) All() []Attr { panic(errContract) }

// Map returns the attributes as a map (the source framework's toArray).
func (a Attributes) Map() map[string]any { panic(errContract) }

// Keys returns the keys in order.
func (a Attributes) Keys() []string { panic(errContract) }

// Get returns the value of key, or def (nil without one) when the bag
// does not have it.
func (a Attributes) Get(key string, def ...any) any { panic(errContract) }

// Lookup returns the value of key and whether the bag has it.
func (a Attributes) Lookup(key string) (any, bool) { panic(errContract) }

// First returns the first attribute's value, or def (nil without one)
// for an empty bag.
func (a Attributes) First(def ...any) any { panic(errContract) }

// Exists reports whether the bag has every key, nil values included.
func (a Attributes) Exists(keys ...string) bool { panic(errContract) }

// Has reports whether the bag has every key, nil values included (the
// source framework's has, which is exists for a bag).
func (a Attributes) Has(keys ...string) bool { panic(errContract) }

// HasAny reports whether the bag has at least one of keys.
func (a Attributes) HasAny(keys ...string) bool { panic(errContract) }

// Missing reports whether the bag has none of keys.
func (a Attributes) Missing(keys ...string) bool { panic(errContract) }

// Filled reports whether every key has a non-blank value: not nil, not
// a string or HTML of only white space, not an empty slice or map.
// false and 0 are filled, as in the source framework.
func (a Attributes) Filled(keys ...string) bool { panic(errContract) }

// IsNotFilled reports whether every key is blank (or missing).
func (a Attributes) IsNotFilled(keys ...string) bool { panic(errContract) }

// AnyFilled reports whether at least one key is filled.
func (a Attributes) AnyFilled(keys ...string) bool { panic(errContract) }

// String returns the value of key as text: strings and HTML as they
// are, other values formatted as {{ }} formats them (unescaped), def
// (or "") when missing or nil.
func (a Attributes) String(key string, def ...string) string { panic(errContract) }

// Boolean returns the value of key as a bool: true, "1", "true", "on"
// and "yes" (any case) are true, as PHP's FILTER_VALIDATE_BOOLEAN reads
// them; def (or false) when missing or nil.
func (a Attributes) Boolean(key string, def ...bool) bool { panic(errContract) }

// Integer returns the value of key as an int (numbers converted,
// strings parsed after trimming, the integer part of a float string);
// def (or 0) when missing or not a number.
func (a Attributes) Integer(key string, def ...int) int { panic(errContract) }

// Float returns the value of key as a float64; def (or 0) when missing
// or not a number.
func (a Attributes) Float(key string, def ...float64) float64 { panic(errContract) }

// Only returns the attributes whose key is one of keys, in the bag's
// order.
func (a Attributes) Only(keys ...string) Attributes { panic(errContract) }

// Except returns the attributes whose key is none of keys.
func (a Attributes) Except(keys ...string) Attributes { panic(errContract) }

// Filter returns the attributes keep accepts.
func (a Attributes) Filter(keep func(key string, value any) bool) Attributes { panic(errContract) }

// WhereStartsWith returns the attributes whose key starts with one of
// prefixes.
func (a Attributes) WhereStartsWith(prefixes ...string) Attributes { panic(errContract) }

// WhereDoesntStartWith returns the attributes whose key starts with
// none of prefixes.
func (a Attributes) WhereDoesntStartWith(prefixes ...string) Attributes { panic(errContract) }

// ThatStartWith is WhereStartsWith.
func (a Attributes) ThatStartWith(prefixes ...string) Attributes { panic(errContract) }

// OnlyProps returns the attributes named like props: each name as it
// is and in kebab-case (userId and user-id).
func (a Attributes) OnlyProps(names ...string) Attributes { panic(errContract) }

// ExceptProps returns the attributes not named like props.
func (a Attributes) ExceptProps(names ...string) Attributes { panic(errContract) }

// With returns the bag with key set to value: replaced in place, or
// added at the end.
func (a Attributes) With(key string, value any) Attributes { panic(errContract) }

// Without returns the bag without keys.
func (a Attributes) Without(keys ...string) Attributes { panic(errContract) }

// Merge returns the bag merged into defaults, given as for
// [AttributesOf]: the result lists the defaults' keys first, in their
// order, then the bag's other keys. The bag's values win, except for
// class and style, and for keys whose default is [Prepends], whose
// values are joined: the default first, then the bag's value, separated
// by a space, blanks and duplicates dropped (style values end with ;).
// Default strings are escaped when rendered; HTML defaults are not.
func (a Attributes) Merge(defaults ...any) Attributes { panic(errContract) }

// Class merges a class attribute built from classes (see [Classes])
// before the bag's own class.
func (a Attributes) Class(classes ...any) Attributes { panic(errContract) }

// Style merges a style attribute built from styles (see [Styles])
// before the bag's own style.
func (a Attributes) Style(styles ...any) Attributes { panic(errContract) }

// Prepends marks value as a default that is joined before the bag's
// value instead of being replaced by it: attributes.Merge("data-action",
// attributes.Prepends("toggle")).
func (a Attributes) Prepends(value any) Appendable { return Prepends(value) }

// IsEmpty reports whether the bag renders nothing.
func (a Attributes) IsEmpty() bool { panic(errContract) }

// IsNotEmpty reports whether the bag renders something.
func (a Attributes) IsNotEmpty() bool { panic(errContract) }

// ToHTML returns the rendered attributes; it makes Attributes an
// [Htmlable].
func (a Attributes) ToHTML() HTML { panic(errContract) }

// AppendTo appends the rendered attributes to dst.
func (a Attributes) AppendTo(dst []byte) []byte { panic(errContract) }

// MarshalJSON encodes the bag as a JSON object in the bag's order.
func (a Attributes) MarshalJSON() ([]byte, error) { panic(errContract) }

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

// Classes builds a class list (the source framework's
// Arr::toCssClasses): strings and HTML are kept, a [Cond] when On, other
// values formatted as {{ }} formats them; blanks are dropped and the
// rest joined with spaces.
func Classes(items ...any) string { panic(errContract) }

// Styles builds a style list (Arr::toCssStyles) as [Classes] does, each
// item ending with a semicolon.
func Styles(items ...any) string { panic(errContract) }
