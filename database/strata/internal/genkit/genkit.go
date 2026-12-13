// Package genkit holds the JSON encoders of database/strata that
// generated code calls through database/strata/genapi, so strata does not
// export them.
package genkit

import (
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"math"
	"strconv"
	"time"
	"unicode/utf8"
)

// ErrUnsupportedValue is strata.ErrUnsupportedValue.
var ErrUnsupportedValue = errors.New("strata: unsupported JSON value")

// TimeLayout is the source framework's default JSON time format,
// ISO-8601 in UTC with microseconds.
const TimeLayout = "2006-01-02T15:04:05.000000Z07:00"

var appendValue func(b []byte, v any, layout string) ([]byte, error)

// InstallValue sets the encoder AppendValue calls; strata installs it at
// init.
func InstallValue(fn func(b []byte, v any, layout string) ([]byte, error)) { appendValue = fn }

// AppendValue appends v as strata.MarshalJSON writes a column value.
func AppendValue(b []byte, v any, layout string) ([]byte, error) { return appendValue(b, v, layout) }

// AppendTime appends t as a JSON string in layout ("" for the
// source's default, ISO-8601 in UTC with microseconds), or null for the
// zero time. A set layout formats t in its own location, as the source's
// date format casts do.
func AppendTime(b []byte, t time.Time, layout string) []byte {
	if t.IsZero() {
		return append(b, "null"...)
	}
	b = append(b, '"')
	if layout == "" {
		b = t.UTC().AppendFormat(b, TimeLayout)
	} else {
		b = t.AppendFormat(b, layout)
	}
	return append(b, '"')
}

// AppendBytes appends bytes as the source framework serializes a
// binary string: a JSON string when it is valid UTF-8, else base64 (the
// source would fail to encode it).
func AppendBytes(b, v []byte) []byte {
	if v == nil {
		return append(b, "null"...)
	}
	if utf8.Valid(v) {
		return AppendString(b, string(v))
	}
	b = append(b, '"')
	b = base64.StdEncoding.AppendEncode(b, v)
	return append(b, '"')
}

// AppendFloat is encoding/json's float encoder.
func AppendFloat(b []byte, f float64, bits int) ([]byte, error) {
	if math.IsInf(f, 0) || math.IsNaN(f) {
		return b, fmt.Errorf("%w: %v", ErrUnsupportedValue, f)
	}
	abs := math.Abs(f)
	format := byte('f')
	if abs != 0 {
		if bits == 64 && (abs < 1e-6 || abs >= 1e21) || bits == 32 && (float32(abs) < 1e-6 || float32(abs) >= 1e21) {
			format = 'e'
		}
	}
	b = strconv.AppendFloat(b, f, format, -1, bits)
	if format == 'e' {
		// clean up e-09 to e-9
		n := len(b)
		if n >= 4 && b[n-4] == 'e' && b[n-3] == '-' && b[n-2] == '0' {
			b[n-2] = b[n-1]
			b = b[:n-1]
		}
	}
	return b, nil
}

const hexDigits = "0123456789abcdef"

// AppendString appends s as a JSON string, escaping as encoding/json
// does without HTML escaping (json.Marshal applies its own when it embeds
// the output): quotes, backslashes, control characters, U+2028, U+2029,
// and invalid UTF-8 as U+FFFD.
func AppendString(b []byte, s string) []byte {
	b = append(b, '"')
	start := 0
	for i := 0; i < len(s); {
		if c := s[i]; c < utf8.RuneSelf {
			if c >= 0x20 && c != '"' && c != '\\' {
				i++
				continue
			}
			b = append(b, s[start:i]...)
			switch c {
			case '"', '\\':
				b = append(b, '\\', c)
			case '\n':
				b = append(b, '\\', 'n')
			case '\r':
				b = append(b, '\\', 'r')
			case '\t':
				b = append(b, '\\', 't')
			case '\b':
				b = append(b, '\\', 'b')
			case '\f':
				b = append(b, '\\', 'f')
			default:
				b = append(b, '\\', 'u', '0', '0', hexDigits[c>>4], hexDigits[c&0xF])
			}
			i++
			start = i
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			b = append(b, s[start:i]...)
			b = append(b, `�`...)
			i += size
			start = i
			continue
		}
		if r == ' ' || r == ' ' {
			b = append(b, s[start:i]...)
			b = append(b, '\\', 'u', '2', '0', '2', hexDigits[r&0xF])
			i += size
			start = i
			continue
		}
		i += size
	}
	b = append(b, s[start:]...)
	return append(b, '"')
}

// AssignPointer stores v in a pointer field (*T) whose type the generic
// code of strata cannot allocate, such as a nullable custom cast
// (Discount *Money): nil clears the field, a *T or a T is stored as is,
// and any other value is scanned into a new T when *T is an sql.Scanner.
// It reports false, with no change, for a value it cannot handle.
func AssignPointer[T any](d **T, v any) (bool, error) {
	switch x := v.(type) {
	case nil:
		*d = nil
		return true, nil
	case *T:
		*d = x
		return true, nil
	case T:
		*d = &x
		return true, nil
	}
	p := new(T)
	s, ok := any(p).(sql.Scanner)
	if !ok {
		return false, nil
	}
	if err := s.Scan(v); err != nil {
		return true, err
	}
	*d = p
	return true, nil
}
