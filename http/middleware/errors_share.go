package middleware

import (
	"sort"
	"strings"

	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/internal/httpkit"
	"github.com/samehelhawary/golara-framework/katana"
	"github.com/samehelhawary/golara-framework/routing"
	"github.com/samehelhawary/golara-framework/support/str"
)

// ErrorBag holds one bag of validation messages, by field.
type ErrorBag map[string][]string

// Has reports whether field has a message. A field with "*" wildcards,
// such as "files.*", matches every field it fits ("files.0", "files.1"),
// as in the source framework.
func (b ErrorBag) Has(field string) bool { return len(b.Get(field)) > 0 }

// Get returns field's messages; with "*" wildcards, those of every field
// it fits, ordered by field name.
func (b ErrorBag) Get(field string) []string {
	if !strings.Contains(field, "*") {
		return b[field]
	}
	fields := make([]string, 0, len(b))
	for f := range b {
		if str.Is(field, f) {
			fields = append(fields, f)
		}
	}
	sort.Strings(fields)
	var out []string
	for _, f := range fields {
		out = append(out, b[f]...)
	}
	return out
}

// First returns field's first message, or "". A field with "*" wildcards
// returns the first message of the fields it fits.
func (b ErrorBag) First(field string) string {
	if m := b.Get(field); len(m) > 0 {
		return m[0]
	}
	return ""
}

// Any reports whether the bag has any message.
func (b ErrorBag) Any() bool {
	for _, m := range b {
		if len(m) > 0 {
			return true
		}
	}
	return false
}

// Count returns the number of messages.
func (b ErrorBag) Count() int {
	n := 0
	for _, m := range b {
		n += len(m)
	}
	return n
}

// All returns every message, ordered by field name.
func (b ErrorBag) All() []string {
	fields := make([]string, 0, len(b))
	for f := range b {
		fields = append(fields, f)
	}
	sort.Strings(fields)
	var out []string
	for _, f := range fields {
		out = append(out, b[f]...)
	}
	return out
}

// ErrorBags holds the named error bags flashed by
// routing.RedirectResponse.WithErrors: the source framework's
// ViewErrorBag. Methods other than Bag and HasBag read the "default" bag.
type ErrorBags map[string]ErrorBag

// Bag returns the named bag; it is empty when the bag does not exist.
func (e ErrorBags) Bag(name string) ErrorBag { return e[name] }

// MessageBag returns the named bag for views (@error), nil when it does
// not exist; Ctx.ErrorBag reads it for @error.
func (e ErrorBags) MessageBag(name string) katana.MessageBag {
	if b, ok := e[name]; ok {
		return b
	}
	return nil
}

// HasBag reports whether the named bag exists.
func (e ErrorBags) HasBag(name string) bool {
	_, ok := e[name]
	return ok
}

// Has reports whether field has a message in the default bag.
func (e ErrorBags) Has(field string) bool { return e["default"].Has(field) }

// First returns field's first message in the default bag.
func (e ErrorBags) First(field string) string { return e["default"].First(field) }

// Get returns field's messages in the default bag.
func (e ErrorBags) Get(field string) []string { return e["default"].Get(field) }

// Any reports whether the default bag has any message.
func (e ErrorBags) Any() bool { return e["default"].Any() }

// Count returns the number of messages in the default bag.
func (e ErrorBags) Count() int { return e["default"].Count() }

// ShareErrorsFromSession makes the error bags flashed to the session (under
// routing.SessionErrorsKey) available to the request through Errors. It is
// the source framework's ShareErrorsFromSession middleware. Views read
// the same bags with @error. Without a session
// the bags are empty.
func ShareErrorsFromSession() http.Middleware {
	return func(next http.Handler) http.Handler {
		return func(c *http.Ctx) error {
			var bags ErrorBags
			if s := c.Session(); s != nil {
				if v, ok := s.Get(routing.SessionErrorsKey); ok {
					bags = parseErrorBags(v)
				}
			}
			if bags == nil {
				bags = ErrorBags{}
			}
			c.Set(httpkit.ViewErrorsKey{}, bags)
			return next(c)
		}
	}
}

// Errors returns the request's shared error bags. It is never nil.
func Errors(c *http.Ctx) ErrorBags {
	if v, ok := c.Get(httpkit.ViewErrorsKey{}); ok {
		if b, ok := v.(ErrorBags); ok {
			return b
		}
	}
	return ErrorBags{}
}

// parseErrorBags converts a session value to ErrorBags. It accepts the
// shape routing's WithErrors stores within a request
// (map[string]map[string][]string) and the generic shape a JSON session
// payload decodes to on the next request (map[string]any). Anything else
// gives nil.
func parseErrorBags(v any) ErrorBags {
	switch t := v.(type) {
	case ErrorBags:
		return t
	case map[string]map[string][]string:
		out := make(ErrorBags, len(t))
		for name, bag := range t {
			out[name] = ErrorBag(bag)
		}
		return out
	case map[string]any:
		out := make(ErrorBags, len(t))
		for name, bag := range t {
			out[name] = parseBag(bag)
		}
		return out
	}
	return nil
}

func parseBag(v any) ErrorBag {
	switch t := v.(type) {
	case ErrorBag:
		return t
	case map[string][]string:
		return ErrorBag(t)
	case map[string]any:
		out := make(ErrorBag, len(t))
		for field, msgs := range t {
			out[field] = parseMessages(msgs)
		}
		return out
	}
	return ErrorBag{}
}

func parseMessages(v any) []string {
	switch t := v.(type) {
	case []string:
		return t
	case string:
		return []string{t}
	case []any:
		out := make([]string, 0, len(t))
		for _, m := range t {
			if s, ok := m.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}
