package apitokens

import (
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/samehelhawary/golara-framework/database"
)

// tokenFromRecord reads a token from a table row. Drivers return
// different types for the same column (int64 or []byte, time.Time or
// text), so each value is converted.
func tokenFromRecord(rec database.Record) (*Token, error) {
	t := &Token{
		ID:            toInt64(rec.Value("id")),
		TokenableType: toString(rec.Value("tokenable_type")),
		TokenableID:   normalizeID(rec.Value("tokenable_id")),
		Name:          toString(rec.Value("name")),
		Hash:          toString(rec.Value("token")),
	}
	if raw := toString(rec.Value("abilities")); raw != "" {
		if err := json.Unmarshal([]byte(raw), &t.Abilities); err != nil {
			return nil, fmt.Errorf("apitokens: token %d: abilities: %w", t.ID, err)
		}
	}
	var err error
	if t.LastUsedAt, err = toTimePtr(rec.Value("last_used_at")); err != nil {
		return nil, err
	}
	if t.ExpiresAt, err = toTimePtr(rec.Value("expires_at")); err != nil {
		return nil, err
	}
	if p, err := toTimePtr(rec.Value("created_at")); err != nil {
		return nil, err
	} else if p != nil {
		t.CreatedAt = *p
	}
	if p, err := toTimePtr(rec.Value("updated_at")); err != nil {
		return nil, err
	} else if p != nil {
		t.UpdatedAt = *p
	}
	return t, nil
}

func toInt64(v any) int64 {
	switch v := v.(type) {
	case int64:
		return v
	case int:
		return int64(v)
	case int32:
		return int64(v)
	case uint64:
		return int64(v) //nolint:gosec // table ids fit in int64
	case float64:
		return int64(v)
	case []byte:
		n, _ := strconv.ParseInt(string(v), 10, 64)
		return n
	case string:
		n, _ := strconv.ParseInt(v, 10, 64)
		return n
	}
	return 0
}

func toString(v any) string {
	switch v := v.(type) {
	case nil:
		return ""
	case string:
		return v
	case []byte:
		return string(v)
	case int64:
		return strconv.FormatInt(v, 10)
	case int:
		return strconv.Itoa(v)
	}
	return fmt.Sprint(v)
}

// normalizeID turns a stored identifier into an int64 when it holds an
// integer, else a string.
func normalizeID(v any) any {
	switch v := v.(type) {
	case nil:
		return nil
	case int64, string:
		return v
	case int, int32, uint64, float64:
		return toInt64(v)
	case []byte:
		s := string(v)
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			return n
		}
		return s
	}
	return toString(v)
}

// sameID reports whether two identifiers are equal, comparing integers
// and their text forms as the same.
func sameID(a, b any) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return toString(normalizeID(a)) == toString(normalizeID(b))
}

var timeLayouts = []string{
	time.RFC3339Nano,
	"2006-01-02 15:04:05.999999999-07:00",
	"2006-01-02 15:04:05.999999999Z07:00",
	"2006-01-02 15:04:05.999999999",
	"2006-01-02T15:04:05.999999999",
	"2006-01-02 15:04:05",
}

func toTimePtr(v any) (*time.Time, error) {
	var s string
	switch v := v.(type) {
	case nil:
		return nil, nil
	case time.Time:
		t := v.UTC()
		return &t, nil
	case []byte:
		s = string(v)
	case string:
		s = v
	default:
		return nil, fmt.Errorf("apitokens: cannot read a %T as a time", v)
	}
	if s == "" {
		return nil, nil
	}
	for _, layout := range timeLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			t = t.UTC()
			return &t, nil
		}
	}
	return nil, fmt.Errorf("apitokens: cannot parse the time %q", s)
}
