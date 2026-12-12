package katana

import (
	"bytes"
	"encoding"
	"encoding/json"
	"fmt"
	"strconv"
	"sync/atomic"
	"unicode/utf8"
)

// JSONFlag changes how [JSON] and [JSFrom] encode, as the PHP json_encode
// flags the source framework's @json and Js::from accept.
type JSONFlag uint16

const (
	// JSONPretty indents the output with four spaces (JSON_PRETTY_PRINT).
	JSONPretty JSONFlag = 1 << iota
	// JSONUnescapedSlashes leaves "/" unescaped (JSON_UNESCAPED_SLASHES;
	// slashes are escaped by default, as in PHP).
	JSONUnescapedSlashes
	// JSONUnescapedUnicode leaves non-ASCII characters unescaped
	// (JSON_UNESCAPED_UNICODE).
	JSONUnescapedUnicode
	// JSONForceObject encodes slices and arrays as objects keyed by
	// index (JSON_FORCE_OBJECT).
	JSONForceObject
	// JSONHexTag writes < and > in strings as < and >
	// (JSON_HEX_TAG).
	JSONHexTag
	// JSONHexApos writes ' in strings as ' (JSON_HEX_APOS).
	JSONHexApos
	// JSONHexQuot writes " in strings as " (JSON_HEX_QUOT).
	JSONHexQuot
	// JSONHexAmp writes & in strings as & (JSON_HEX_AMP).
	JSONHexAmp

	// JSONHex is the four hex flags: @json's default (PHP's 15).
	JSONHex = JSONHexTag | JSONHexApos | JSONHexQuot | JSONHexAmp
)

// jsRequired are the flags JSFrom always adds (Js::REQUIRED_FLAGS).
const jsRequired = JSONHex | JSONUnescapedUnicode

// JSON writes v as JSON for an HTML page (@json): <, >, &, ' and " in
// strings are \u-escaped ([JSONHex]), unless flags are given, which then
// replace that default (as in the source framework, where passing flags
// replaces the default 15). The output is not escaped further. An
// encoding error fails the render.
func JSON(w *Writer, v any, flags ...JSONFlag) {
	f := JSONHex
	if len(flags) > 0 {
		f = 0
		for _, x := range flags {
			f |= x
		}
	}
	b, err := encodeJSON(v, f)
	if err != nil {
		w.Fail(err)
		return
	}
	w.buf = append(w.buf, b...)
}

// JSer is implemented by values that convert themselves to a JavaScript
// expression for [JSFrom] (the source framework's Js instances passed to
// Js::from).
type JSer interface {
	ToJS() HTML
}

// JSFrom returns v as a JavaScript expression safe in an HTML page
// (Js::from): strings, numbers, bools and nil as literals, other values
// as JSON.parse('…') of their JSON, HTML-escaped; values with a ToJS()
// HTML method convert themselves. Htmlable values that do not marshal
// themselves to JSON are their HTML, as a string. flags are added to the
// hex flags and [JSONUnescapedUnicode], which JSFrom always uses.
func JSFrom(v any, flags ...JSONFlag) (HTML, error) {
	f := jsRequired
	for _, x := range flags {
		f |= x
	}
	if j, ok := v.(JSer); ok {
		return j.ToJS(), nil
	}
	marshals := false
	switch x := v.(type) {
	case json.Marshaler, encoding.TextMarshaler:
		marshals = true
	case Htmlable:
		v = string(x.ToHTML())
	}
	b, err := encodeJSON(v, f)
	if err != nil {
		return "", err
	}
	// A string (also of a named string type: an enum's value) is a
	// quoted literal; a value marshaling itself to a string is parsed.
	if !marshals && b[0] == '"' {
		return HTML("'" + string(b[1:len(b)-1]) + "'"), nil
	}
	s := string(b)
	if s == "[]" || s == "{}" || len(s) == 0 || (s[0] != '"' && s[0] != '{' && s[0] != '[') {
		return HTML(s), nil
	}
	quoted, _ := encodeJSON(s, f&^JSONPretty) // a string always encodes
	return HTML("JSON.parse('" + string(quoted[1:len(quoted)-1]) + "')"), nil
}

// JS writes JSFrom(v, flags...) (@js); an encoding error fails the render.
func JS(w *Writer, v any, flags ...JSONFlag) {
	h, err := JSFrom(v, flags...)
	if err != nil {
		w.Fail(err)
		return
	}
	w.buf = append(w.buf, h...)
}

// encodeJSON encodes v as PHP's json_encode does with flags.
func encodeJSON(v any, f JSONFlag) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, fmt.Errorf("katana: encoding JSON: %w", err)
	}
	out := phpJSON(bytes.TrimSuffix(buf.Bytes(), []byte{'\n'}), f)
	if f&JSONPretty != 0 {
		var ind bytes.Buffer
		_ = json.Indent(&ind, out, "", "    ") // valid: produced by encoding/json
		out = ind.Bytes()
	}
	return out, nil
}

// phpJSON rewrites the compact JSON encoding/json produced (HTML escaping
// off) to what PHP's json_encode writes with flags: slashes escaped,
// non-ASCII as \uXXXX, the hex flags, and arrays as objects with
// JSONForceObject.
func phpJSON(src []byte, f JSONFlag) []byte {
	out := make([]byte, 0, len(src)+len(src)/8)
	// stack of open containers: -1 for an object, else the next index
	// of an array rewritten as an object.
	var stack []int
	elem := func() {
		if n := len(stack); n > 0 && stack[n-1] >= 0 {
			out = append(out, '"')
			out = strconv.AppendInt(out, int64(stack[n-1]), 10)
			out = append(out, '"', ':')
			stack[n-1]++
		}
	}
	startValue := true // the next token starts a value (of an array)
	for i := 0; i < len(src); i++ {
		c := src[i]
		switch c {
		case '"':
			if startValue {
				elem()
			}
			startValue = false
			j := i + 1
			out = append(out, '"')
			for j < len(src) && src[j] != '"' {
				ch := src[j]
				switch {
				case ch == '\\':
					next := src[j+1]
					if next == '"' && f&JSONHexQuot != 0 {
						out = appendHex(out, "0022")
					} else {
						out = append(out, ch, next)
						if next == 'u' {
							out = append(out, src[j+2:j+6]...)
							j += 4
						}
					}
					j += 2
					continue
				case ch == '/' && f&JSONUnescapedSlashes == 0:
					out = append(out, '\\', '/')
				case (ch == '<' || ch == '>') && f&JSONHexTag != 0:
					if ch == '<' {
						out = appendHex(out, "003C")
					} else {
						out = appendHex(out, "003E")
					}
				case ch == '\'' && f&JSONHexApos != 0:
					out = appendHex(out, "0027")
				case ch == '&' && f&JSONHexAmp != 0:
					out = appendHex(out, "0026")
				case ch >= utf8.RuneSelf && f&JSONUnescapedUnicode == 0:
					r, size := utf8.DecodeRune(src[j:])
					if r >= 0x10000 {
						r -= 0x10000
						out = appendU(out, 0xD800+(r>>10))
						out = appendU(out, 0xDC00+(r&0x3FF))
					} else {
						out = appendU(out, r)
					}
					j += size
					continue
				default:
					out = append(out, ch)
				}
				j++
			}
			out = append(out, '"')
			i = j
		case '[':
			if startValue {
				elem()
			}
			if f&JSONForceObject != 0 {
				out = append(out, '{')
				stack = append(stack, 0)
			} else {
				out = append(out, '[')
				stack = append(stack, -2)
			}
			startValue = true
		case '{':
			if startValue {
				elem()
			}
			out = append(out, '{')
			stack = append(stack, -1)
			startValue = false
		case ']':
			if stack[len(stack)-1] >= 0 {
				out = append(out, '}')
			} else {
				out = append(out, ']')
			}
			stack = stack[:len(stack)-1]
			startValue = false
		case '}':
			out = append(out, '}')
			stack = stack[:len(stack)-1]
			startValue = false
		case ',':
			out = append(out, ',')
			startValue = len(stack) > 0 && stack[len(stack)-1] != -1
		case ':':
			out = append(out, ':')
			startValue = false
		default:
			// a number, true, false or null
			if startValue {
				elem()
				startValue = false
			}
			out = append(out, c)
		}
	}
	return out
}

func appendU(out []byte, r rune) []byte {
	const hex = "0123456789abcdef"
	return append(out, '\\', 'u', hex[r>>12&0xF], hex[r>>8&0xF], hex[r>>4&0xF], hex[r&0xF])
}

var echoHandlers atomic.Pointer[[]func(any) (string, bool)]

// Stringable registers how {{ }} and {!! !!} print values of type T (the
// source framework's Blade::stringable): fn's result is then escaped (or
// not) as a string. Handlers are tried after the built-in kinds (strings,
// numbers, HTML, Htmlable, Renderer) and before error, fmt.Stringer and
// the fmt fallback; the last registered for a type wins. Register at
// boot; it is not for parallel tests.
func Stringable[T any](fn func(T) string) {
	h := func(v any) (string, bool) {
		x, ok := v.(T)
		if !ok {
			return "", false
		}
		return fn(x), true
	}
	var list []func(any) (string, bool)
	if old := echoHandlers.Load(); old != nil {
		list = append(list, *old...)
	}
	list = append([]func(any) (string, bool){h}, list...)
	echoHandlers.Store(&list)
}

// resetStringables removes every handler; tests use it.
func resetStringables() { echoHandlers.Store(nil) }

// Dump writes vs for debugging (@dump): each value's Go syntax
// representation, escaped, in a <pre> element.
func Dump(w *Writer, vs ...any) {
	for _, v := range vs {
		w.Raw(`<pre class="katana-dump">`)
		w.buf = AppendEscaped(w.buf, fmt.Sprintf("%#v", v))
		w.Raw("</pre>")
	}
}

// ErrDumped is the error @dd fails the render with after dumping, to
// stop it (the source framework's dd() ends the request).
var ErrDumped = errorString("katana: @dd stopped the render")

type errorString string

func (e errorString) Error() string { return string(e) }

// appendHex appends the escape of a character in uppercase hex, as
// PHP's JSON_HEX_* flags write it.
func appendHex(out []byte, hex4 string) []byte {
	return append(append(out, '\\', 'u'), hex4...)
}
