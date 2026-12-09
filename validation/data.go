package validation

import (
	"strconv"

	"github.com/samehelhawary/golara-framework/http"
)

// FromRequest returns the request's input and uploaded files as validation
// data. Files are *http.UploadedFile values at their dotted positions.
func FromRequest(c *http.Ctx) map[string]any {
	return FromMap(c.All())
}

// FromMap returns m as validation data, with Go-native values normalized to
// the JSON-like shapes the rules expect (see Normalize). m is not modified.
func FromMap(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	if !needsNormalizing(m) {
		return m
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = Normalize(v)
	}
	return out
}

// Normalize converts Go-native containers to the JSON-like shapes used in
// validation data: []string, []int, []float64, []map[string]any and []any
// to []any; map[string]string and map[string]any to map[string]any, and ints
// stay ints. Other values are returned as they are.
func Normalize(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, e := range t {
			out[k] = Normalize(e)
		}
		return out
	case map[string]string:
		out := make(map[string]any, len(t))
		for k, e := range t {
			out[k] = e
		}
		return out
	case map[int]any:
		out := make(map[string]any, len(t))
		for k, e := range t {
			out[strconv.Itoa(k)] = Normalize(e)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = Normalize(e)
		}
		return out
	case []string:
		return toAnySlice(t)
	case []int:
		return toAnySlice(t)
	case []int64:
		return toAnySlice(t)
	case []float64:
		return toAnySlice(t)
	case []bool:
		return toAnySlice(t)
	case []map[string]any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = Normalize(e)
		}
		return out
	case []*http.UploadedFile:
		return toAnySlice(t)
	}
	return v
}

func toAnySlice[T any](s []T) []any {
	out := make([]any, len(s))
	for i, e := range s {
		out[i] = e
	}
	return out
}

// needsNormalizing reports whether m holds any value Normalize would change.
func needsNormalizing(v any) bool {
	switch t := v.(type) {
	case map[string]any:
		for _, e := range t {
			if needsNormalizing(e) {
				return true
			}
		}
		return false
	case []any:
		for _, e := range t {
			if needsNormalizing(e) {
				return true
			}
		}
		return false
	case map[string]string, map[int]any, []string, []int, []int64, []float64, []bool, []map[string]any, []*http.UploadedFile:
		return true
	}
	return false
}
