package feature

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/samehelhawary/golara-framework/internal/reflectx"
)

// NullScope is the stored scope of a feature checked without one: for a
// guest, or with For(nil).
const NullScope = "__null"

// ErrScope is returned for a scope the store cannot identify.
var ErrScope = errors.New("feature: cannot identify the scope")

// Scoper is a scope that names itself in the store. Implement it on a
// type that is neither a user nor a string or integer, such as a team:
//
//	func (t *Team) FeatureScope() string { return "team|" + strconv.FormatInt(t.ID, 10) }
type Scoper interface {
	FeatureScope() string
}

// ScopeKey returns how scope is stored:
//
//   - nil, or a nil pointer: NullScope;
//   - a Scoper: its FeatureScope;
//   - a string or an integer: itself;
//   - a user (anything with AuthIdentifier, such as the starter kits'
//     models.User): its type and identifier, "models.User|42".
func ScopeKey(scope any) (string, error) {
	if isNil(scope) {
		return NullScope, nil
	}
	if w, ok := scope.(interface{ AuthModel() any }); ok {
		if _, self := scope.(Scoper); !self {
			scope = w.AuthModel()
		}
	}
	switch s := scope.(type) {
	case Scoper:
		return s.FeatureScope(), nil
	case string:
		return s, nil
	case interface{ AuthIdentifier() any }:
		return typeName(scope) + "|" + fmt.Sprint(s.AuthIdentifier()), nil
	}
	switch n := scope.(type) {
	case int:
		return strconv.Itoa(n), nil
	case int8:
		return strconv.FormatInt(int64(n), 10), nil
	case int16:
		return strconv.FormatInt(int64(n), 10), nil
	case int32:
		return strconv.FormatInt(int64(n), 10), nil
	case int64:
		return strconv.FormatInt(n, 10), nil
	case uint:
		return strconv.FormatUint(uint64(n), 10), nil
	case uint8:
		return strconv.FormatUint(uint64(n), 10), nil
	case uint16:
		return strconv.FormatUint(uint64(n), 10), nil
	case uint32:
		return strconv.FormatUint(uint64(n), 10), nil
	case uint64:
		return strconv.FormatUint(n, 10), nil
	}
	return "", fmt.Errorf("%w of type %T: implement feature.Scoper", ErrScope, scope)
}

// typeName names v's type without its pointer: "models.User".
func typeName(v any) string { return strings.TrimLeft(fmt.Sprintf("%T", v), "*") }

// isNil reports whether v is nil or a nil pointer, map, slice or func in
// an interface: a guest user from a typed lookup.
func isNil(v any) bool { return reflectx.IsNil(v) }
