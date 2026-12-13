package expr

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/samehelhawary/golara-framework/katana"
)

// Errors wrapped by evaluation errors, for errors.Is.
var (
	// ErrUndefined is an undefined variable or a missing field.
	ErrUndefined = errors.New("expr: undefined")
	// ErrUnknownFunc is a call of a function the environment does not have.
	ErrUnknownFunc = errors.New("expr: unknown function")
	// ErrType is an operation on values of the wrong type.
	ErrType = errors.New("expr: type error")
	// ErrIndex is an index out of range.
	ErrIndex = errors.New("expr: index out of range")
)

// Truthy reports whether v counts as true in a condition: false, nil,
// zero numbers, "" and empty lists and maps are false, as are other
// values [katana.Empty] reports empty; everything else is true. The
// string "0" is true, unlike in the source framework.
func Truthy(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case nil:
		return false
	case string:
		return x != ""
	case int:
		return x != 0
	case float64:
		return x != 0
	case json.Number:
		f, err := x.Float64()
		return err != nil || f != 0
	case katana.Slot:
		return x.IsNotEmpty()
	}
	return !katana.Empty(v)
}

// ToString converts v to text as a template echo prints it (without
// escaping): strings as they are, numbers in decimal (floats without an
// exponent below 1e21), bools as "true"/"false", nil as "", times as
// 2006-01-02 15:04:05 and other values as katana's echo converts them.
func ToString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case katana.HTML:
		return string(x)
	case nil:
		return ""
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return formatFloat(x, 64)
	case bool:
		return strconv.FormatBool(x)
	case json.Number:
		return string(x)
	}
	w := katana.NewWriter(context.Background())
	katana.Unescaped(w, v)
	return w.String()
}

// formatFloat formats f as katana's echo does.
func formatFloat(f float64, bits int) string {
	if a := math.Abs(f); a != 0 && (a >= 1e21 || a < 1e-6) {
		return strconv.FormatFloat(f, 'g', -1, bits)
	}
	return strconv.FormatFloat(f, 'f', -1, bits)
}

// num is a number operand: an integer, or a float when isFloat.
type num struct {
	i       int64
	f       float64
	isFloat bool
}

func (n num) float() float64 {
	if n.isFloat {
		return n.f
	}
	return float64(n.i)
}

func (n num) value() any {
	if n.isFloat {
		return n.f
	}
	return int(n.i)
}

// toNum converts a Go number or a json.Number to a num.
func toNum(v any) (num, bool) {
	switch x := v.(type) {
	case int:
		return num{i: int64(x)}, true
	case int8:
		return num{i: int64(x)}, true
	case int16:
		return num{i: int64(x)}, true
	case int32:
		return num{i: int64(x)}, true
	case int64:
		return num{i: x}, true
	case uint:
		return unum(uint64(x)), true
	case uint8:
		return num{i: int64(x)}, true
	case uint16:
		return num{i: int64(x)}, true
	case uint32:
		return num{i: int64(x)}, true
	case uint64:
		return unum(x), true
	case float32:
		return num{f: float64(x), isFloat: true}, true
	case float64:
		return num{f: x, isFloat: true}, true
	case json.Number:
		if n, err := x.Int64(); err == nil {
			return num{i: n}, true
		}
		if f, err := x.Float64(); err == nil {
			return num{f: f, isFloat: true}, true
		}
	}
	return num{}, false
}

func unum(u uint64) num {
	if u > math.MaxInt64 {
		return num{f: float64(u), isFloat: true}
	}
	return num{i: int64(u)}
}

// ToInt converts a number, or a string holding one, to an int
// (truncating a fraction).
func ToInt(v any) (int, bool) {
	if n, ok := toNum(v); ok {
		if n.isFloat {
			if math.IsNaN(n.f) || math.IsInf(n.f, 0) {
				return 0, false
			}
			return int(n.f), true
		}
		return int(n.i), true
	}
	if s, ok := textOf(v); ok {
		s = strings.TrimSpace(s)
		if i, err := strconv.Atoi(s); err == nil {
			return i, true
		}
		if f, err := strconv.ParseFloat(s, 64); err == nil {
			return ToInt(f)
		}
	}
	return 0, false
}

// ToFloat converts a number, or a string holding one, to a float64.
func ToFloat(v any) (float64, bool) {
	if n, ok := toNum(v); ok {
		return n.float(), true
	}
	if s, ok := textOf(v); ok {
		if f, err := strconv.ParseFloat(strings.TrimSpace(s), 64); err == nil {
			return f, true
		}
	}
	return 0, false
}

// textOf returns the text of a string or katana.HTML.
func textOf(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	case katana.HTML:
		return string(x), true
	}
	return "", false
}

// kind classifies values for === and error messages.
func kind(v any) string {
	if v == nil {
		return "nil"
	}
	if _, ok := v.(bool); ok {
		return "bool"
	}
	if n, ok := toNum(v); ok {
		if n.isFloat {
			return "float"
		}
		return "int"
	}
	if _, ok := textOf(v); ok {
		return "string"
	}
	return fmt.Sprintf("%T", v)
}

// Equal reports whether a and b are equal, as == compares them: numbers
// by value (1 == 1.0), strings and katana.HTML by their text, times by
// instant; values of different kinds are not equal. Lists and maps are
// equal when their elements are.
func Equal(a, b any) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	if x, ok := toNum(a); ok {
		y, ok := toNum(b)
		if !ok {
			return false
		}
		if !x.isFloat && !y.isFloat {
			return x.i == y.i
		}
		return x.float() == y.float()
	}
	if x, ok := textOf(a); ok {
		y, ok := textOf(b)
		return ok && x == y
	}
	switch x := a.(type) {
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	case time.Time:
		y, ok := b.(time.Time)
		return ok && x.Equal(y)
	case []any:
		y, ok := b.([]any)
		return ok && slices.EqualFunc(x, y, Equal)
	case map[string]any:
		y, ok := b.(map[string]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for k, v := range x {
			w, ok := y[k]
			if !ok || !Equal(v, w) {
				return false
			}
		}
		return true
	}
	return sameValue(a, b)
}

// sameValue compares with Go's ==, false for values Go cannot compare.
func sameValue(a, b any) (eq bool) {
	defer func() {
		if recover() != nil {
			eq = false
		}
	}()
	return a == b
}

// Identical reports whether a and b are of the same kind (nil, bool,
// int, float, string, or the same Go type) and Equal: the === operator.
func Identical(a, b any) bool {
	return kind(a) == kind(b) && Equal(a, b)
}

// Compare orders a and b: numbers by value, strings (and katana.HTML)
// byte-wise, times chronologically. It returns -1, 0 or +1, or an error
// wrapping [ErrType] for values that have no order.
func Compare(a, b any) (int, error) {
	if x, ok := toNum(a); ok {
		if y, ok := toNum(b); ok {
			if !x.isFloat && !y.isFloat {
				return cmpInt(x.i, y.i), nil
			}
			fx, fy := x.float(), y.float()
			switch {
			case fx < fy:
				return -1, nil
			case fx > fy:
				return 1, nil
			case fx == fy:
				return 0, nil
			}
			return 0, errorf(ErrType, "cannot order NaN")
		}
	}
	if x, ok := textOf(a); ok {
		if y, ok := textOf(b); ok {
			return strings.Compare(x, y), nil
		}
	}
	if x, ok := a.(time.Time); ok {
		if y, ok := b.(time.Time); ok {
			return x.Compare(y), nil
		}
	}
	return 0, errorf(ErrType, "cannot compare %s and %s", kind(a), kind(b))
}

func cmpInt(a, b int64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// Field returns the field name of v: a map key, a
// [katana.RuntimeValue] field, an attribute of a katana.Attributes bag,
// or the Attributes of a katana.Slot. A key written with a leading upper-case
// letter that a map lacks is also looked up with a lower-case first
// letter. ok is false when there is no such field; an error wrapping
// [ErrType] is returned when v has no fields at all.
func Field(v any, name string) (val any, ok bool, err error) {
	switch m := v.(type) {
	case map[string]any:
		val, ok = m[name]
		if !ok {
			if alt, changed := lowerFirst(name); changed {
				val, ok = m[alt]
			}
		}
		return val, ok, nil
	case map[string]string:
		return mapField(m, name)
	case map[string]int:
		return mapField(m, name)
	case map[string]float64:
		return mapField(m, name)
	case map[string]bool:
		return mapField(m, name)
	case map[string][]any:
		return mapField(m, name)
	case map[string]map[string]any:
		return mapField(m, name)
	case katana.RuntimeValue:
		val, ok = m.KatanaField(name)
		return val, ok, nil
	case katana.Attributes:
		val, ok = m.Lookup(name)
		return val, ok, nil
	case katana.Slot:
		if name == "Attributes" || name == "attributes" {
			return m.Attributes, true, nil
		}
		return nil, false, errorf(ErrType, "a slot has no field %s (it has Attributes)", name)
	case nil:
		return nil, false, errorf(ErrType, "cannot read %s of nil", name)
	}
	return nil, false, errorf(ErrType, "cannot read field %s of %s (convert structs with katana.ToData or implement katana.RuntimeValue)", name, kind(v))
}

func mapField[V any](m map[string]V, name string) (any, bool, error) {
	v, ok := m[name]
	if !ok {
		if alt, changed := lowerFirst(name); changed {
			v, ok = m[alt]
		}
	}
	if !ok {
		return nil, false, nil
	}
	return v, true, nil
}

func lowerFirst(s string) (string, bool) {
	r, size := utf8.DecodeRuneInString(s)
	if !unicode.IsUpper(r) {
		return s, false
	}
	return string(unicode.ToLower(r)) + s[size:], true
}

// Index returns v[key]: an element of a list by its integer index, or a
// map entry or RuntimeValue field by its key's text. A missing map key
// is nil with ok false; an index out of range is an error wrapping
// [ErrIndex].
func Index(v, key any) (val any, ok bool, err error) {
	switch v.(type) {
	case map[string]any, map[string]string, map[string]int, map[string]float64, map[string]bool,
		map[string][]any, map[string]map[string]any, katana.RuntimeValue, katana.Attributes:
		k, isText := textOf(key)
		if !isText {
			if _, isNum := toNum(key); !isNum {
				return nil, false, errorf(ErrType, "a map key must be a string or a number, not %s", kind(key))
			}
			k = ToString(key)
		}
		if m, isMap := v.(map[string]any); isMap {
			val, ok = m[k]
			return val, ok, nil
		}
		return Field(v, k)
	}
	if !isList(v) {
		return nil, false, errorf(ErrType, "cannot index %s", kind(v))
	}
	n, _ := Len(v)
	i, isInt := toNum(key)
	if !isInt || i.isFloat {
		return nil, false, errorf(ErrType, "a list index must be an integer, not %s", kind(key))
	}
	if i.i < 0 || i.i >= int64(n) {
		return nil, false, errorf(ErrIndex, "index %d with length %d", i.i, n)
	}
	return elem(v, int(i.i)), true, nil
}

// elem returns element i of a list Len accepts.
func elem(v any, i int) any {
	switch x := v.(type) {
	case []any:
		return x[i]
	case []string:
		return x[i]
	case []int:
		return x[i]
	case []int64:
		return x[i]
	case []float64:
		return x[i]
	case []bool:
		return x[i]
	case []map[string]any:
		return x[i]
	case []katana.HTML:
		return x[i]
	case []time.Time:
		return x[i]
	}
	return nil
}

// Len returns the length of a list, a map, a string (in bytes, as Go's
// len) or a value with a Len() int method.
func Len(v any) (int, bool) {
	switch x := v.(type) {
	case nil:
		return 0, true
	case string:
		return len(x), true
	case katana.HTML:
		return len(x), true
	case []any:
		return len(x), true
	case []string:
		return len(x), true
	case []int:
		return len(x), true
	case []int64:
		return len(x), true
	case []float64:
		return len(x), true
	case []bool:
		return len(x), true
	case []map[string]any:
		return len(x), true
	case []katana.HTML:
		return len(x), true
	case []time.Time:
		return len(x), true
	case map[string]any:
		return len(x), true
	case map[string]string:
		return len(x), true
	case map[string]int:
		return len(x), true
	case map[string]float64:
		return len(x), true
	case map[string]bool:
		return len(x), true
	case map[string][]any:
		return len(x), true
	case map[string]map[string]any:
		return len(x), true
	case interface{ Len() int }:
		return x.Len(), true
	}
	return 0, false
}

// Iterate calls fn with each key and value of v: the index and element
// of a list, the key and value of a map in sorted key order (of an
// attribute bag in its order), or 0…n-1
// for an integer n. nil has no elements. It stops at the first error fn
// returns. Other values are an error wrapping [ErrType].
func Iterate(v any, fn func(key, val any) error) error {
	switch x := v.(type) {
	case nil:
		return nil
	case map[string]any:
		return iterMap(x, fn)
	case map[string]string:
		return iterMap(x, fn)
	case map[string]int:
		return iterMap(x, fn)
	case map[string]float64:
		return iterMap(x, fn)
	case map[string]bool:
		return iterMap(x, fn)
	case map[string][]any:
		return iterMap(x, fn)
	case map[string]map[string]any:
		return iterMap(x, fn)
	case katana.Attributes:
		for _, at := range x.All() {
			if err := fn(at.Key, at.Value); err != nil {
				return err
			}
		}
		return nil
	}
	if n, ok := toNum(v); ok && !n.isFloat {
		for i := range int(n.i) {
			if err := fn(i, i); err != nil {
				return err
			}
		}
		return nil
	}
	if !isList(v) {
		return errorf(ErrType, "cannot range over %s", kind(v))
	}
	n, _ := Len(v)
	for i := range n {
		if err := fn(i, elem(v, i)); err != nil {
			return err
		}
	}
	return nil
}

func isList(v any) bool {
	switch v.(type) {
	case []any, []string, []int, []int64, []float64, []bool, []map[string]any, []katana.HTML, []time.Time:
		return true
	}
	return false
}

func iterMap[V any](m map[string]V, fn func(key, val any) error) error {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		if err := fn(k, m[k]); err != nil {
			return err
		}
	}
	return nil
}

// kindError is an error of one of the package's kinds (ErrType…) whose
// message does not repeat the kind's.
type kindError struct {
	kind error
	msg  string
}

func (e *kindError) Error() string { return e.msg }
func (e *kindError) Unwrap() error { return e.kind }

func errorf(kind error, format string, args ...any) error {
	return &kindError{kind: kind, msg: fmt.Sprintf(format, args...)}
}
