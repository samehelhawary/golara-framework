// Package genapi holds the helpers that code written by "golara gen
// models" calls. Applications do not call them; they are exported only so
// generated files in other packages can reach them, and may change with
// the generator.
package genapi

import (
	"time"

	"github.com/samehelhawary/golara-framework/database/strata"
)

// AppendJSONString appends s as a JSON string.
func AppendJSONString(b []byte, s string) []byte {
	return strata.AppendJSONString(b, s) //nolint:staticcheck // the implementation lives in strata
}

// AppendJSONTime appends t as a JSON string in layout ("" for the source
// framework's default, ISO-8601 in UTC with microseconds), or null for the
// zero time.
func AppendJSONTime(b []byte, t time.Time, layout string) []byte {
	return strata.AppendJSONTime(b, t, layout) //nolint:staticcheck // the implementation lives in strata
}

// AppendJSONBytes appends v as the source framework serializes a binary
// string: a JSON string when it is valid UTF-8, else base64.
func AppendJSONBytes(b, v []byte) []byte {
	return strata.AppendJSONBytes(b, v) //nolint:staticcheck // the implementation lives in strata
}

// AppendJSONFloat appends f as encoding/json writes it; NaN and the
// infinities are a strata.ErrUnsupportedValue. bits is 32 or 64.
func AppendJSONFloat(b []byte, f float64, bits int) ([]byte, error) {
	return strata.AppendJSONFloat(b, f, bits) //nolint:staticcheck // the implementation lives in strata
}

// AppendJSONValue appends v as strata.MarshalJSON writes a column value:
// times and strata.Date in layout, json.Marshaler values through their
// method, the rest through encoding/json.
func AppendJSONValue(b []byte, v any, layout string) ([]byte, error) {
	return strata.AppendJSONValue(b, v, layout) //nolint:staticcheck // the implementation lives in strata
}
