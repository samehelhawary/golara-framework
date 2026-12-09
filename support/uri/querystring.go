package uri

import (
	"strconv"
	"strings"
)

// QueryString reads the query of a [URI]. Keys are dot paths.
type QueryString struct {
	raw string
}

// String returns the raw (encoded) query string without the "?".
func (qs QueryString) String() string { return qs.raw }

// Value is an alias of [QueryString.String].
func (qs QueryString) Value() string { return qs.raw }

// Decode returns the query string percent-decoded, for display.
func (qs QueryString) Decode() string { return rawURLDecode(qs.raw) }

// All parses the query into a nested [Query].
func (qs QueryString) All() Query { return parseQuery(qs.raw) }

// IsEmpty reports whether the query has no entries.
func (qs QueryString) IsEmpty() bool { return qs.All().Len() == 0 }

// Get returns the value at a dot path: a string, a nested [Query], or false
// when absent.
func (qs QueryString) Get(key string) (any, bool) { return qs.All().Get(key) }

// Has reports whether every key is present.
func (qs QueryString) Has(keys ...string) bool {
	q := qs.All()
	for _, k := range keys {
		if _, ok := q.Get(k); !ok {
			return false
		}
	}
	return true
}

// HasAny reports whether at least one key is present.
func (qs QueryString) HasAny(keys ...string) bool {
	q := qs.All()
	for _, k := range keys {
		if _, ok := q.Get(k); ok {
			return true
		}
	}
	return false
}

// Missing reports whether any of the keys is absent; it is the inverse of
// [QueryString.Has].
func (qs QueryString) Missing(keys ...string) bool { return !qs.Has(keys...) }

// Filled reports whether every key holds a non-blank value.
func (qs QueryString) Filled(keys ...string) bool {
	q := qs.All()
	for _, k := range keys {
		v, _ := q.Get(k)
		switch x := v.(type) {
		case string:
			if strings.TrimSpace(x) == "" {
				return false
			}
		case Query:
			if x.Len() == 0 {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// GetString returns the string at key, or def (or "") when absent or nested.
func (qs QueryString) GetString(key string, def ...string) string {
	if v, ok := qs.Get(key); ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	if len(def) > 0 {
		return def[0]
	}
	return ""
}

// GetInt returns the value at key parsed as an integer, or def (or 0) when
// absent or not a number.
func (qs QueryString) GetInt(key string, def ...int) int {
	if n, err := strconv.Atoi(strings.TrimSpace(qs.GetString(key))); err == nil {
		return n
	}
	if len(def) > 0 {
		return def[0]
	}
	return 0
}

// GetFloat returns the value at key parsed as a float, or def (or 0).
func (qs QueryString) GetFloat(key string, def ...float64) float64 {
	if f, err := strconv.ParseFloat(strings.TrimSpace(qs.GetString(key)), 64); err == nil {
		return f
	}
	if len(def) > 0 {
		return def[0]
	}
	return 0
}

// GetBool reports whether the value at key is "1", "true", "on" or "yes"
// (case-insensitive).
func (qs QueryString) GetBool(key string) bool {
	switch strings.ToLower(strings.TrimSpace(qs.GetString(key))) {
	case "1", "true", "on", "yes":
		return true
	}
	return false
}

// Only returns a query with just the given dot paths.
func (qs QueryString) Only(keys ...string) Query {
	all := qs.All()
	var out Query
	for _, k := range keys {
		if v, ok := all.Get(k); ok {
			out.setPath(strings.Split(k, "."), v)
		}
	}
	return out
}

// Except returns the query without the given dot paths.
func (qs QueryString) Except(keys ...string) Query {
	q := qs.All()
	for _, k := range keys {
		q.Delete(k)
	}
	return q
}
