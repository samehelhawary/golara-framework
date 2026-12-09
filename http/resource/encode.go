package resource

import (
	"bytes"
	"encoding/json"
	"strconv"
	"unicode/utf8"
)

// encoder writes resolved output as JSON into a buffer: objects in field
// order, and every other value as encoding/json writes it without HTML
// escaping (the http package's JSON responses).
type encoder struct {
	b   *bytes.Buffer
	enc *json.Encoder
}

func newEncoder(b *bytes.Buffer) *encoder { return &encoder{b: b} }

func (e *encoder) write(v any) error {
	switch x := v.(type) {
	case nil:
		e.b.WriteString("null")
	case object:
		if len(x) == 0 {
			// An empty PHP array, as the source framework writes it.
			e.b.WriteString("[]")
			return nil
		}
		e.b.WriteByte('{')
		for i, f := range x {
			if i > 0 {
				e.b.WriteByte(',')
			}
			writeString(e.b, f.k)
			e.b.WriteByte(':')
			if err := e.write(f.v); err != nil {
				return err
			}
		}
		e.b.WriteByte('}')
	case list:
		e.b.WriteByte('[')
		for i, item := range x {
			if i > 0 {
				e.b.WriteByte(',')
			}
			if err := e.write(item); err != nil {
				return err
			}
		}
		e.b.WriteByte(']')
	case json.RawMessage:
		if len(x) == 0 {
			e.b.WriteString("null")
		} else {
			e.b.Write(x)
		}
	case string:
		writeString(e.b, x)
	case bool:
		e.b.WriteString(strconv.FormatBool(x))
	case int:
		e.b.WriteString(strconv.Itoa(x))
	case int64:
		e.b.WriteString(strconv.FormatInt(x, 10))
	case int32:
		e.b.WriteString(strconv.FormatInt(int64(x), 10))
	case uint:
		e.b.WriteString(strconv.FormatUint(uint64(x), 10))
	case uint64:
		e.b.WriteString(strconv.FormatUint(x, 10))
	default:
		if e.enc == nil {
			e.enc = json.NewEncoder(e.b)
			e.enc.SetEscapeHTML(false)
		}
		if err := e.enc.Encode(v); err != nil {
			return err
		}
		e.b.Truncate(e.b.Len() - 1) // the encoder's trailing newline
	}
	return nil
}

const hexDigits = "0123456789abcdef"

// writeString writes s as a JSON string exactly as encoding/json does
// without HTML escaping: control characters escaped, invalid UTF-8
// replaced by U+FFFD, U+2028 and U+2029 escaped.
func writeString(b *bytes.Buffer, s string) {
	b.WriteByte('"')
	start := 0
	for i := 0; i < len(s); {
		if c := s[i]; c < utf8.RuneSelf {
			if c >= 0x20 && c != '"' && c != '\\' {
				i++
				continue
			}
			b.WriteString(s[start:i])
			switch c {
			case '"', '\\':
				b.WriteByte('\\')
				b.WriteByte(c)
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
				b.WriteString(`\u00`)
				b.WriteByte(hexDigits[c>>4])
				b.WriteByte(hexDigits[c&0xF])
			}
			i++
			start = i
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			b.WriteString(s[start:i])
			b.WriteString(`�`)
			i += size
			start = i
			continue
		}
		if r == ' ' || r == ' ' {
			b.WriteString(s[start:i])
			b.WriteString(`\u202`)
			b.WriteByte(hexDigits[r&0xF])
			i += size
			start = i
			continue
		}
		i += size
	}
	b.WriteString(s[start:])
	b.WriteByte('"')
}
