package katana

import (
	"database/sql/driver"
	"fmt"
	"math"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/samehelhawary/golara-framework/internal/reflectx"
)

// HTML is trusted markup, written without escaping (the source
// framework's HtmlString).
type HTML string

// String returns h as a string.
func (h HTML) String() string { return string(h) }

// ToHTML returns h; it makes HTML an [Htmlable].
func (h HTML) ToHTML() HTML { return h }

// Htmlable is a value that renders itself as trusted HTML (the source
// framework's Htmlable contract). Echoing one does not escape it.
type Htmlable interface {
	ToHTML() HTML
}

// Renderer is a value that writes itself to the template's output, such
// as a component or a slot. Echoing one does not escape it.
type Renderer interface {
	RenderKatana(w *Writer) error
}

// RendererFunc adapts a function to [Renderer].
type RendererFunc func(w *Writer) error

// RenderKatana calls f.
func (f RendererFunc) RenderKatana(w *Writer) error { return f(w) }

// Escape writes v HTML-escaped (the template's {{ v }}). See the package
// documentation for how values are converted. Strings, HTML and the
// integer types are written without allocating.
func Escape[T any](w *Writer, v T) {
	if s, ok := any(v).(string); ok {
		w.buf = AppendEscaped(w.buf, s)
		return
	}
	if w.fast(any(v)) {
		return
	}
	w.value(any(v), true)
}

// Unescaped writes v without escaping (the template's {!! v !!}).
func Unescaped[T any](w *Writer, v T) {
	if s, ok := any(v).(string); ok {
		w.buf = append(w.buf, s...)
		return
	}
	if w.fast(any(v)) {
		return
	}
	w.value(any(v), false)
}

// fast writes the values whose output never needs escaping; v does not
// escape, so the conversion to any costs nothing.
func (w *Writer) fast(v any) bool {
	switch x := v.(type) {
	case HTML:
		w.buf = append(w.buf, x...)
	case Slot:
		w.buf = append(w.buf, x.html...)
	case Attributes:
		w.buf = x.AppendTo(w.buf)
	case int:
		w.buf = strconv.AppendInt(w.buf, int64(x), 10)
	case int64:
		w.buf = strconv.AppendInt(w.buf, x, 10)
	case int32:
		w.buf = strconv.AppendInt(w.buf, int64(x), 10)
	case uint:
		w.buf = strconv.AppendUint(w.buf, uint64(x), 10)
	case uint64:
		w.buf = strconv.AppendUint(w.buf, x, 10)
	case float64:
		w.buf = appendFloat(w.buf, x, 64)
	case bool:
		w.buf = strconv.AppendBool(w.buf, x)
	default:
		return false
	}
	return true
}

// EscapeAttr writes v escaped for a quoted HTML attribute value. The
// escaping is the same as Escape's (quotes included); the separate name
// keeps generated code explicit about its context.
func EscapeAttr[T any](w *Writer, v T) { Escape(w, v) }

// DateTimeLayout is how echoed time.Time values are formatted, as the
// source framework prints dates. Use t.Format in the template for others.
const DateTimeLayout = "2006-01-02 15:04:05"

func (w *Writer) value(v any, escape bool) {
	text := func(s string) {
		if escape {
			w.buf = AppendEscaped(w.buf, s)
		} else {
			w.buf = append(w.buf, s...)
		}
	}
	switch x := v.(type) {
	case nil:
		return
	case string:
		text(x)
		return
	case []byte:
		if escape {
			w.buf = AppendEscaped(w.buf, string(x))
		} else {
			w.buf = append(w.buf, x...)
		}
		return
	case int8:
		w.buf = strconv.AppendInt(w.buf, int64(x), 10)
		return
	case int16:
		w.buf = strconv.AppendInt(w.buf, int64(x), 10)
		return
	case uint8:
		w.buf = strconv.AppendUint(w.buf, uint64(x), 10)
		return
	case uint16:
		w.buf = strconv.AppendUint(w.buf, uint64(x), 10)
		return
	case uint32:
		w.buf = strconv.AppendUint(w.buf, uint64(x), 10)
		return
	case float32:
		w.buf = appendFloat(w.buf, float64(x), 32)
		return
	case time.Time:
		w.buf = x.AppendFormat(w.buf, DateTimeLayout)
		return
	// Pointers to simple values (nullable columns) print their value,
	// or nothing when nil.
	case *string:
		if x != nil {
			text(*x)
		}
		return
	case *int:
		if x != nil {
			w.buf = strconv.AppendInt(w.buf, int64(*x), 10)
		}
		return
	case *int32:
		if x != nil {
			w.buf = strconv.AppendInt(w.buf, int64(*x), 10)
		}
		return
	case *int64:
		if x != nil {
			w.buf = strconv.AppendInt(w.buf, *x, 10)
		}
		return
	case *uint64:
		if x != nil {
			w.buf = strconv.AppendUint(w.buf, *x, 10)
		}
		return
	case *float64:
		if x != nil {
			w.buf = appendFloat(w.buf, *x, 64)
		}
		return
	case *bool:
		if x != nil {
			w.buf = strconv.AppendBool(w.buf, *x)
		}
		return
	case *time.Time:
		if x != nil {
			w.buf = x.AppendFormat(w.buf, DateTimeLayout)
		}
		return
	case *HTML:
		if x != nil {
			w.buf = append(w.buf, *x...)
		}
		return
	}
	// Any other nil pointer, map, slice or interface prints nothing (and
	// is never asked for its String or Error).
	if reflectx.IsNil(v) {
		return
	}
	switch x := v.(type) {
	case Renderer:
		w.Fail(x.RenderKatana(w))
		return
	case Htmlable:
		w.buf = append(w.buf, x.ToHTML()...)
		return
	}
	if hs := echoHandlers.Load(); hs != nil {
		for _, h := range *hs {
			if s, ok := h(v); ok {
				text(s)
				return
			}
		}
	}
	switch x := v.(type) {
	case error:
		text(x.Error())
	case fmt.Stringer:
		text(x.String())
	case driver.Valuer:
		// sql.Null[T], sql.NullString and similar: the value, or nothing
		// when null.
		dv, err := x.Value()
		if err != nil {
			w.Fail(err)
			return
		}
		if _, again := dv.(driver.Valuer); !again {
			w.value(dv, escape)
		}
	default:
		text(fmt.Sprint(x))
	}
}

// appendFloat formats f without an exponent unless it is very large or
// very small (|f| ≥ 1e21 or 0 < |f| < 1e-6), as JavaScript does.
func appendFloat(dst []byte, f float64, bits int) []byte {
	if a := math.Abs(f); a != 0 && (a >= 1e21 || a < 1e-6) {
		return strconv.AppendFloat(dst, f, 'g', -1, bits)
	}
	return strconv.AppendFloat(dst, f, 'f', -1, bits)
}

// needsEscape marks the ASCII bytes AppendEscaped replaces, and every
// byte ≥ 0x80 (checked for valid UTF-8).
var needsEscape = func() (t [256]bool) {
	for _, c := range "&<>\"'" {
		t[c] = true
	}
	for c := utf8.RuneSelf; c < 256; c++ {
		t[c] = true
	}
	return t
}()

// AppendEscaped appends s to dst with &, <, >, " and ' escaped and
// invalid UTF-8 replaced by U+FFFD (the source framework's e():
// htmlspecialchars with ENT_QUOTES | ENT_SUBSTITUTE, double encoding).
func AppendEscaped(dst []byte, s string) []byte {
	last := 0
	for i := 0; i < len(s); {
		c := s[i]
		if !needsEscape[c] {
			i++
			continue
		}
		var rep string
		switch c {
		case '&':
			rep = "&amp;"
		case '<':
			rep = "&lt;"
		case '>':
			rep = "&gt;"
		case '"':
			rep = "&quot;"
		case '\'':
			rep = "&#039;"
		default:
			r, size := utf8.DecodeRuneInString(s[i:])
			if r != utf8.RuneError || size != 1 {
				i += size
				continue
			}
			rep = "\uFFFD"
		}
		dst = append(dst, s[last:i]...)
		dst = append(dst, rep...)
		i++
		last = i
	}
	return append(dst, s[last:]...)
}

// EscapeString returns s escaped as AppendEscaped does (the source
// framework's e()).
func EscapeString(s string) string {
	for i := 0; i < len(s); i++ {
		if needsEscape[s[i]] {
			return string(AppendEscaped(make([]byte, 0, len(s)+16), s))
		}
	}
	return s
}
