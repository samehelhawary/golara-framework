// Package genapi holds the helpers that code written by "golara gen
// models" calls. Applications do not call them; they are exported only so
// generated files in other packages can reach them.
//
// The package is outside the compatibility promise of the 1.x API: a
// minor release may change it together with the generator. Run "golara
// gen models" again after upgrading the framework.
package genapi

import (
	"time"

	// strata installs genkit.AppendValue's encoder at init.
	_ "github.com/samehelhawary/golara-framework/database/strata"
	"github.com/samehelhawary/golara-framework/database/strata/internal/genkit"
)

// AppendJSONString appends s as a JSON string.
func AppendJSONString(b []byte, s string) []byte {
	return genkit.AppendString(b, s)
}

// AppendJSONTime appends t as a JSON string in layout ("" for the source
// framework's default, ISO-8601 in UTC with microseconds), or null for the
// zero time.
func AppendJSONTime(b []byte, t time.Time, layout string) []byte {
	return genkit.AppendTime(b, t, layout)
}

// AppendJSONBytes appends v as the source framework serializes a binary
// string: a JSON string when it is valid UTF-8, else base64.
func AppendJSONBytes(b, v []byte) []byte {
	return genkit.AppendBytes(b, v)
}

// AppendJSONFloat appends f as encoding/json writes it; NaN and the
// infinities are a strata.ErrUnsupportedValue. bits is 32 or 64.
func AppendJSONFloat(b []byte, f float64, bits int) ([]byte, error) {
	return genkit.AppendFloat(b, f, bits)
}

// AppendJSONValue appends v as strata.MarshalJSON writes a column value:
// times and strata.Date in layout, json.Marshaler values through their
// method, the rest through encoding/json.
func AppendJSONValue(b []byte, v any, layout string) ([]byte, error) {
	return genkit.AppendValue(b, v, layout)
}

// AssignPointer stores v in a pointer field whose element type strata
// cannot allocate without reflection (a nullable custom cast): nil clears
// it, a *T or T is stored, another value is scanned into a new T when *T
// is an sql.Scanner. It reports false for a value it cannot handle. The
// generated Meta.Assign calls it.
func AssignPointer[T any](d **T, v any) (bool, error) { return genkit.AssignPointer(d, v) }
