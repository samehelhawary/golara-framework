package routebind

import (
	"fmt"

	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
)

// EnumNotFoundError is returned when a parameter matches none of an
// enum's cases: the source's BackedEnumCaseNotFoundException, which also
// answers 404.
type EnumNotFoundError struct {
	// Enum is the Go type name of the enum and Value the parameter text.
	Enum, Value string
}

func (e *EnumNotFoundError) Error() string {
	return fmt.Sprintf("Case [%s] not found on Backed Enum [%s].", e.Value, e.Enum)
}

// Is matches routing.ErrModelNotFound, so the router answers 404.
func (e *EnumNotFoundError) Is(target error) bool { return target == routing.ErrModelNotFound }

// StatusCode is 404.
func (e *EnumNotFoundError) StatusCode() int { return 404 }

// ShouldntReport keeps the error out of the logs (errors.ShouldntReport),
// as the source framework answers it with a 404 it never reports.
func (e *EnumNotFoundError) ShouldntReport() {}

// Enum binds param to the case of an enum type whose text is the
// parameter value (the source's backed enum route binding):
//
//	type Category string
//	const (Fruits Category = "fruits"; People Category = "people")
//	routebind.Enum(r, "category", Fruits, People)
//
// The handler reads it with routing.Model[Category](c, "category"); a
// value that is no case answers 404.
func Enum[E ~string | ~int | ~int64](r *routing.Router, param string, cases ...E) {
	byText := make(map[string]E, len(cases))
	for _, c := range cases {
		byText[fmt.Sprint(c)] = c
	}
	routing.RegisterBinding(r, param, func(_ *http.Ctx, b routing.Binding) (E, error) {
		if c, ok := byText[b.Value]; ok {
			return c, nil
		}
		var zero E
		return zero, &EnumNotFoundError{Enum: fmt.Sprintf("%T", zero), Value: b.Value}
	})
}
