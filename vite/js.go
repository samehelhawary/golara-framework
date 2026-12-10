package vite

import (
	"strconv"
	"unicode/utf8"
)

// jsFrom returns the prefetch asset list as the source framework's
// Js::from writes it, byte for byte: the JSON (PHP json_encode with the
// JSON_HEX_TAG, HEX_APOS, HEX_AMP, HEX_QUOT and UNESCAPED_UNICODE flags,
// slashes escaped) encoded again as a string inside JSON.parse('…'); an
// empty list is [].
func jsFrom(assets []Attrs) string {
	if len(assets) == 0 {
		return "[]"
	}
	var b []byte
	b = append(b, '[')
	for i, a := range assets {
		if i > 0 {
			b = append(b, ',')
		}
		b = append(b, '{')
		for j, at := range a {
			if j > 0 {
				b = append(b, ',')
			}
			b = phpString(b, at.Key)
			b = append(b, ':')
			b = phpValue(b, at.Value)
		}
		b = append(b, '}')
	}
	b = append(b, ']')
	outer := phpString(nil, string(b))
	return "JSON.parse('" + string(outer[1:len(outer)-1]) + "')"
}

func phpValue(b []byte, v any) []byte {
	switch x := v.(type) {
	case nil:
		return append(b, "null"...)
	case bool:
		return strconv.AppendBool(b, x)
	case int:
		return strconv.AppendInt(b, int64(x), 10)
	case int64:
		return strconv.AppendInt(b, x, 10)
	case float64:
		return strconv.AppendFloat(b, x, 'f', -1, 64)
	case string:
		return phpString(b, x)
	default:
		text, kind := attrText(x)
		if kind != attrValued {
			return append(b, "null"...)
		}
		return phpString(b, text)
	}
}

// phpString appends s as a PHP json_encode string with the Js flags.
func phpString(b []byte, s string) []byte {
	const hex = "0123456789abcdef"
	b = append(b, '"')
	for i := 0; i < len(s); {
		c := s[i]
		if c < utf8.RuneSelf {
			switch c {
			case '"':
				b = append(b, `"`...)
			case '\\':
				b = append(b, `\\`...)
			case '/':
				b = append(b, `\/`...)
			case '<':
				b = append(b, `<`...)
			case '>':
				b = append(b, `>`...)
			case '&':
				b = append(b, `&`...)
			case '\'':
				b = append(b, `'`...)
			case '\b':
				b = append(b, `\b`...)
			case '\f':
				b = append(b, `\f`...)
			case '\n':
				b = append(b, `\n`...)
			case '\r':
				b = append(b, `\r`...)
			case '\t':
				b = append(b, `\t`...)
			default:
				if c < 0x20 {
					b = append(b, '\\', 'u', '0', '0', hex[c>>4], hex[c&0xF])
				} else {
					b = append(b, c)
				}
			}
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && size == 1:
			b = append(b, `�`...) // JSON_INVALID_UTF8_SUBSTITUTE
		case r == ' ':
			b = append(b, ` `...)
		case r == ' ':
			b = append(b, ` `...)
		default:
			b = append(b, s[i:i+size]...)
		}
		i += size
	}
	return append(b, '"')
}
