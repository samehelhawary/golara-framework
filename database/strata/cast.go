package strata

import (
	"bytes"
	"encoding/json"
	"errors"
	"sync/atomic"

	"github.com/samehelhawary/golara-framework/crypt"
)

// Casts are field types. Where the source framework declares
// $casts = ['options' => 'array'], a Strata model declares the field with
// a cast type:
//
//	Options  strata.JSON[map[string]any]   `db:"options"`
//	Secret   strata.Encrypted[string]      `db:"secret"`
//	Price    strata.Decimal[strata.Scale2] `db:"price"`
//	Birthday strata.Date                   `db:"birthday"`
//
// Every cast implements sql.Scanner, driver.Valuer and JSON marshalling, so
// the generated scan and insert code uses it like any other field, and
// Fill and the attribute-map helpers assign to it through Scan. Any type of
// your own that implements sql.Scanner and driver.Valuer is a custom cast.
//
// Each cast documents how it represents NULL.

// CastComparer is implemented by casts whose database value is not enough
// to tell whether they changed: encrypted values (every encryption differs)
// and JSON (key order and whitespace do not count). Dirty tracking calls
// StrataEquivalent on the current value with the original one, the source
// framework's originalIsEquivalent.
//
// The method names of CastComparer and CastSnapshotter carry the Strata
// prefix so that implementing them is always deliberate: a type's own
// Equivalent or Snapshot method, with another meaning, cannot change dirty
// tracking by accident.
type CastComparer interface {
	StrataEquivalent(original any) bool
}

// CastSnapshotter is implemented by casts that hold references (maps,
// slices). When a model's values are recorded as its original ones,
// StrataSnapshot is called on the original copy so that later in-place
// changes to the model's value are still seen as changes.
type CastSnapshotter interface {
	StrataSnapshot()
}

// ErrNoEncrypter is returned by encrypted casts when no encrypter is set:
// the application has no APP_KEY, or SetEncrypter was not called.
var ErrNoEncrypter = errors.New("strata: no encrypter for encrypted casts; set APP_KEY or call strata.SetEncrypter")

var encrypter atomic.Pointer[crypt.Encrypter]

// SetEncrypter sets the encrypter used by Encrypted casts (the source
// framework's Model::encryptUsing). The foundation sets the application
// encrypter at boot when APP_KEY is set; nil removes it.
func SetEncrypter(e *crypt.Encrypter) { encrypter.Store(e) }

// CurrentEncrypter returns the encrypter used by Encrypted casts, or nil.
func CurrentEncrypter() *crypt.Encrypter { return encrypter.Load() }

// marshalJSON encodes v as the json casts store it: without HTML escaping
// and without a trailing newline.
func marshalJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// jsonEquivalent reports whether two JSON documents hold the same value,
// the source framework's fromJson($a) === fromJson($b): object key order
// and whitespace do not matter, number spelling does ("1" is not "1.0").
func jsonEquivalent(a, b []byte) bool {
	if bytes.Equal(a, b) {
		return true
	}
	x, err := decodeJSON(a)
	if err != nil {
		return false
	}
	y, err := decodeJSON(b)
	if err != nil {
		return false
	}
	return jsonValueEqual(x, y)
}

func decodeJSON(b []byte) (any, error) {
	if len(b) == 0 {
		return nil, nil
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var v any
	err := dec.Decode(&v)
	return v, err
}

func jsonValueEqual(a, b any) bool {
	switch x := a.(type) {
	case map[string]any:
		y, ok := b.(map[string]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for k, xv := range x {
			yv, ok := y[k]
			if !ok || !jsonValueEqual(xv, yv) {
				return false
			}
		}
		return true
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !jsonValueEqual(x[i], y[i]) {
				return false
			}
		}
		return true
	case nil:
		return b == nil
	case json.Number, string, bool:
		return a == b
	}
	return false
}

// textOf returns the text of a database value that holds text.
func textOf(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	case []byte:
		return string(x), true
	}
	return "", false
}
