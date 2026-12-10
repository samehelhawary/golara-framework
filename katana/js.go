package katana

// JSONFlag changes how [JSON] and [Js] encode, as the PHP json_encode
// flags the source framework's @json and Js::from accept.
type JSONFlag uint8

const (
	// JSONPretty indents the output (JSON_PRETTY_PRINT).
	JSONPretty JSONFlag = 1 << iota
	// JSONUnescapedSlashes leaves "/" unescaped (JSON_UNESCAPED_SLASHES;
	// slashes are escaped by default, as in PHP).
	JSONUnescapedSlashes
	// JSONUnescapedUnicode leaves non-ASCII characters unescaped
	// (JSON_UNESCAPED_UNICODE).
	JSONUnescapedUnicode
	// JSONForceObject encodes empty and list slices as objects
	// (JSON_FORCE_OBJECT).
	JSONForceObject
)

// JSON writes v as JSON for an HTML page (@json): <, >, &, ' and " are
// \u-escaped (JSON_HEX_TAG|HEX_APOS|HEX_AMP|HEX_QUOT), unless flags are
// given, which then replace those defaults (as in the source framework,
// where passing flags replaces the default 15). An encoding error fails
// the render.
func JSON(w *Writer, v any, flags ...JSONFlag) { panic("todo") }

// Js returns v as a JavaScript expression safe in an HTML page
// (Js::from): strings, numbers, bools and nil as literals, other values
// as JSON.parse('…') of their JSON, HTML-escaped; values with a ToJs()
// HTML method convert themselves.
func Js(v any, flags ...JSONFlag) (HTML, error) { panic("todo") }

// JS writes Js(v, flags...) (@js); an encoding error fails the render.
func JS(w *Writer, v any, flags ...JSONFlag) { panic("todo") }

// Stringable registers how {{ }} and {!! !!} print values of type T (the
// source framework's Blade::stringable): fn's result is then escaped (or
// not) as a string. Handlers are tried after the built-in kinds (strings,
// numbers, HTML, Htmlable, Renderer) and before error, fmt.Stringer and
// the fmt fallback. Register at boot; it is not for parallel tests.
func Stringable[T any](fn func(T) string) { panic("todo") }

// Dump writes v for debugging (@dump): its Go syntax representation,
// escaped, in a <pre> element.
func Dump(w *Writer, vs ...any) { panic("todo") }

// ErrDumped is the error @dd fails the render with after dumping, to
// stop it (the source framework's dd() ends the request).
var ErrDumped = errorString("katana: @dd stopped the render")

type errorString string

func (e errorString) Error() string { return string(e) }
