package reflectx

import "reflect"

// Converters turn a database or input value into a basic Go value. Strata
// passes its own, so a named type converts exactly as its underlying type.
type Converters struct {
	String func(any) (string, error)
	Int    func(any) (int64, error)
	Float  func(any) (float64, error)
	Bool   func(any) (bool, error)
}

// Underlying returns the value of a named type over a basic kind as a
// value of that basic type: a Stage("new") of "type Stage string" is the
// string "new". It reports false for nil, for values that already have a
// basic type, and for any other value.
func Underlying(v any) (any, bool) {
	if v == nil {
		return nil, false
	}
	rv := reflect.ValueOf(v)
	t, ok := basicTypes[rv.Kind()]
	if !ok || rv.Type() == t {
		return nil, false
	}
	return rv.Convert(t).Interface(), true
}

// SetBasic assigns v to *dest when dest points to a named type over a
// string, integer, float or bool kind, or to a pointer to one (a nullable
// column: nil sets the pointer to nil). It converts v with c and reports
// false, doing nothing, for any other destination. This is the rare-type
// fallback of strata's assignment, for enum types declared in another
// package than the model, which the model generator cannot see into.
func SetBasic(dest, v any, c Converters) (bool, error) {
	d := reflect.ValueOf(dest)
	if d.Kind() != reflect.Pointer || d.IsNil() {
		return false, nil
	}
	field := d.Elem()
	if field.Kind() != reflect.Pointer {
		if _, ok := basicTypes[field.Kind()]; !ok {
			return false, nil
		}
		return true, setBasic(field, v, c)
	}
	if _, ok := basicTypes[field.Type().Elem().Kind()]; !ok {
		return false, nil
	}
	if v == nil {
		field.SetZero()
		return true, nil
	}
	p := reflect.New(field.Type().Elem())
	if err := setBasic(p.Elem(), v, c); err != nil {
		return true, err
	}
	field.Set(p)
	return true, nil
}

func setBasic(f reflect.Value, v any, c Converters) error {
	if u, ok := Underlying(v); ok {
		v = u
	}
	switch k := f.Kind(); {
	case k == reflect.String:
		s, err := c.String(v)
		f.SetString(s)
		return err
	case k == reflect.Bool:
		b, err := c.Bool(v)
		f.SetBool(b)
		return err
	case k >= reflect.Int && k <= reflect.Int64:
		n, err := c.Int(v)
		f.SetInt(n)
		return err
	case k >= reflect.Uint && k <= reflect.Uint64:
		n, err := c.Int(v)
		f.SetUint(uint64(n)) //nolint:gosec // non-negative database values
		return err
	default:
		x, err := c.Float(v)
		f.SetFloat(x)
		return err
	}
}

var basicTypes = map[reflect.Kind]reflect.Type{
	reflect.String: reflect.TypeFor[string](), reflect.Bool: reflect.TypeFor[bool](),
	reflect.Int: reflect.TypeFor[int](), reflect.Int8: reflect.TypeFor[int8](), reflect.Int16: reflect.TypeFor[int16](),
	reflect.Int32: reflect.TypeFor[int32](), reflect.Int64: reflect.TypeFor[int64](),
	reflect.Uint: reflect.TypeFor[uint](), reflect.Uint8: reflect.TypeFor[uint8](), reflect.Uint16: reflect.TypeFor[uint16](),
	reflect.Uint32: reflect.TypeFor[uint32](), reflect.Uint64: reflect.TypeFor[uint64](),
	reflect.Float32: reflect.TypeFor[float32](), reflect.Float64: reflect.TypeFor[float64](),
}

// TypeKey returns a comparable key for the dynamic type of v, such as the
// type of an observer, for registries built at boot.
func TypeKey(v any) any { return reflect.TypeOf(v) }

// Deref returns the value a pointer points to, or nil for a nil pointer,
// and reports whether v is a pointer. It backs the display of pointer
// bindings in query messages.
func Deref(v any) (any, bool) {
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Pointer {
		return nil, false
	}
	if rv.IsNil() {
		return nil, true
	}
	return rv.Elem().Interface(), true
}
