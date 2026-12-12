package validation

import (
	"context"
	"encoding/json"
	"fmt"
	stdhttp "net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/http/middleware"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

// Form requests
//
// A form request is a struct type whose pointer implements one of
// RulesProvider, RuleListProvider, RequestRulesProvider or
// RequestRuleListProvider. Assert it at compile time, since Validated can
// only report a missing Rules method when it runs:
//
//	var _ validation.RulesProvider = (*StorePostRequest)(nil)
//
// "golara gen rules" generates the RuleListProvider form, and a
// DecodeValidated method, from `validate:` struct tags. The optional
// interfaces below mirror the source framework's FormRequest; Validated
// checks for each with a type assertion.

// RulesProvider has static rules, compiled once per type.
type RulesProvider interface {
	Rules() Rules
}

// RuleListProvider has static rules in order, compiled once per type.
type RuleListProvider interface {
	Rules() RuleList
}

// RequestRulesProvider has rules that depend on the request (route
// parameters, the user), compiled per request.
type RequestRulesProvider interface {
	Rules(c *http.Ctx) Rules
}

// RequestRuleListProvider has rules in order that depend on the request,
// compiled per request.
type RequestRuleListProvider interface {
	Rules(c *http.Ctx) RuleList
}

// Authorizer authorizes the request before validation (the source
// framework's authorize()). A non-nil error is returned as is, so it can
// carry its own status and message; return ErrUnauthorized for the
// default 403 "This action is unauthorized.".
//
// Until 1.0, an Authorize method that returns bool still works, with
// false meaning ErrUnauthorized; it is deprecated.
type Authorizer interface {
	Authorize(c *http.Ctx) error
}

// AuthorizerErr is Authorizer.
//
// Deprecated: use Authorizer. AuthorizerErr will be removed in 1.0.
type AuthorizerErr = Authorizer

// boolAuthorizer is the deprecated form of Authorizer.
type boolAuthorizer interface {
	Authorize(c *http.Ctx) bool
}

// MessagesProvider supplies custom messages (messages()).
type MessagesProvider interface {
	Messages() map[string]string
}

// AttributesProvider supplies custom attribute names (attributes()).
type AttributesProvider interface {
	Attributes() map[string]string
}

// Preparer adjusts the data before authorization and validation
// (prepareForValidation() and validationData()); it returns the data to
// validate.
type Preparer interface {
	PrepareForValidation(c *http.Ctx, data map[string]any) map[string]any
}

// AfterValidator adds checks after the rules (after()); it may call
// r.AddFailure.
type AfterValidator interface {
	After(r *Result)
}

// OptionsProvider adds validation options for the request, the source
// framework's withValidator().
type OptionsProvider interface {
	ValidationOptions(c *http.Ctx) []Option
}

// PassedValidator runs after a successful validation
// (passedValidation()); an error it returns is returned by Validated.
type PassedValidator interface {
	PassedValidation(c *http.Ctx) error
}

// FailedValidator runs when validation fails (failedValidation()); it
// returns the error to return, normally err itself.
type FailedValidator interface {
	FailedValidation(c *http.Ctx, err *Error) error
}

// PassedValidationHook is PassedValidator.
//
// Deprecated: use PassedValidator. PassedValidationHook will be removed in
// 1.0.
type PassedValidationHook = PassedValidator

// FailedValidationHook is FailedValidator.
//
// Deprecated: use FailedValidator. FailedValidationHook will be removed in
// 1.0.
type FailedValidationHook = FailedValidator

// FirstFailureStopper stops at the first failing attribute when it returns
// true ($stopOnFirstFailure).
type FirstFailureStopper interface {
	StopOnFirstFailure() bool
}

// ErrorBagNamer names the session error bag ($errorBag).
type ErrorBagNamer interface {
	ErrorBag() string
}

// Redirector sets where a failed validation redirects ($redirect,
// $redirectRoute); the default is back to the previous URL.
type Redirector interface {
	RedirectTo(c *http.Ctx) string
}

// Decoder fills the request from the validated data; "golara gen rules"
// generates it with DecodeField calls. Without it, Validated decodes with
// encoding/json (validated data marshaled, then unmarshaled into the
// struct, so json tags name the fields and form strings need `,string`).
type Decoder interface {
	DecodeValidated(data map[string]any) error
}

// ErrUnauthorized is returned when an Authorizer returns false, the source
// framework's AuthorizationException.
var ErrUnauthorized = errors.HTTP(stdhttp.StatusForbidden, "This action is unauthorized.")

var formSets sync.Map // any((*T)(nil)) -> *Set

// Validated authorizes and validates the request against T's rules and
// returns a new T filled from the validated data, the equivalent of
// type-hinting a FormRequest in the source framework. On failure it returns
// a *Error (rendered as 422 JSON or a redirect back with the errors), or
// ErrUnauthorized.
//
// For precognitive requests (see middleware.HandlePrecognitiveRequests)
// only the attributes named in the Precognition-Validate-Only header are
// validated, and a successful validation returns an error that renders 204
// with "Precognition-Success: true", so the handler stops before any side
// effect.
//
//	req, err := validation.Validated[StorePostRequest](c)
//	if err != nil {
//		return err
//	}
func Validated[T any](c *http.Ctx, opts ...Option) (*T, error) {
	req := new(T)
	set, err := formSet(any(req), func() any { return any((*T)(nil)) }, c)
	if err != nil {
		return nil, err
	}
	data := FromRequest(c)
	if p, ok := any(req).(Preparer); ok {
		data = p.PrepareForValidation(c, data)
	}
	if err := authorize(c, any(req)); err != nil {
		return nil, err
	}

	all := make([]Option, 0, 8+len(opts))
	if m, ok := any(req).(MessagesProvider); ok {
		all = append(all, WithMessages(m.Messages()))
	}
	if a, ok := any(req).(AttributesProvider); ok {
		all = append(all, WithAttributes(a.Attributes()))
	}
	if s, ok := any(req).(FirstFailureStopper); ok && s.StopOnFirstFailure() {
		all = append(all, StopOnFirstFailure())
	}
	if b, ok := any(req).(ErrorBagNamer); ok {
		all = append(all, WithErrorBag(b.ErrorBag()))
	}
	if a, ok := any(req).(AfterValidator); ok {
		all = append(all, After(a.After))
	}
	if o, ok := any(req).(OptionsProvider); ok {
		all = append(all, o.ValidationOptions(c)...)
	}
	all = append(all, opts...)

	res := run(c, set, data, all)
	if verr := res.Err(); verr != nil {
		e, ok := verr.(*Error) //nolint:errorlint // Err returns *Error or a rule's error
		if !ok {
			return nil, verr
		}
		if r, ok := any(req).(Redirector); ok {
			e.RedirectTo = r.RedirectTo(c)
		}
		if h, ok := any(req).(FailedValidator); ok {
			return nil, h.FailedValidation(c, e)
		}
		return nil, e
	}
	if middleware.Precognitive(c) {
		return nil, precognitionSuccess()
	}
	if err := decode(any(req), res.Validated()); err != nil {
		return nil, err
	}
	if h, ok := any(req).(PassedValidator); ok {
		if err := h.PassedValidation(c); err != nil {
			return nil, err
		}
	}
	return req, nil
}

// ValidateRequest validates the request input against rules (Rules,
// RuleList or a compiled *Set) and returns the validated data, the source
// framework's $request->validate(). Precognitive requests behave as in
// Validated.
func ValidateRequest(c *http.Ctx, rules any, opts ...Option) (map[string]any, error) {
	var set *Set
	var err error
	switch r := rules.(type) {
	case *Set:
		set = r
	case Rules:
		set, err = r.Compile()
	case RuleList:
		set, err = r.Compile()
	default:
		return nil, fmt.Errorf("validation: ValidateRequest: unsupported rules %T", rules)
	}
	if err != nil {
		return nil, err
	}
	res := run(c, set, FromRequest(c), opts)
	if err := res.Err(); err != nil {
		return nil, err
	}
	if middleware.Precognitive(c) {
		return nil, precognitionSuccess()
	}
	return res.Validated(), nil
}

// run validates, narrowing precognitive requests to the attributes named
// in Precognition-Validate-Only.
func run(c *http.Ctx, set *Set, data map[string]any, opts []Option) *Result {
	if middleware.Precognitive(c) {
		if keep, ok := precognitiveFilter(c); ok {
			opts = append(opts, OnlyAttributes(keep))
		}
	}
	return set.Validate(c, data, opts...)
}

// precognitiveFilter returns the attribute filter for the
// Precognition-Validate-Only header, the source framework's
// filterPrecognitiveRules: each comma-separated entry matches attributes
// whole, with "*" standing for one segment.
func precognitiveFilter(c *http.Ctx) (func(string) bool, bool) {
	vals, ok := c.R.Header[stdhttp.CanonicalHeaderKey("Precognition-Validate-Only")]
	if !ok {
		return nil, false
	}
	header := strings.Join(vals, ",")
	var res []*regexp.Regexp
	for p := range strings.SplitSeq(header, ",") {
		expr := "^" + strings.ReplaceAll(regexp.QuoteMeta(p), `\*`, `[^.]+`) + "$"
		res = append(res, regexp.MustCompile(expr))
	}
	return func(attr string) bool {
		for _, re := range res {
			if re.MatchString(attr) {
				return true
			}
		}
		return false
	}, true
}

// precognitionSuccess answers a valid precognitive request with 204, as the
// source framework's precognition dispatchers do.
func precognitionSuccess() error {
	return http.AbortWith(func(c *http.Ctx) error {
		c.SetHeader("Precognition-Success", "true")
		return c.NoContent(stdhttp.StatusNoContent)
	})
}

func authorize(c *http.Ctx, req any) error {
	switch a := req.(type) {
	case Authorizer:
		return a.Authorize(c)
	case boolAuthorizer:
		if !a.Authorize(c) {
			return ErrUnauthorized
		}
	}
	return nil
}

// formSet returns the compiled rules of req: cached per type for static
// rules, compiled per request for rules that take the Ctx.
func formSet(req any, key func() any, c *http.Ctx) (*Set, error) {
	switch r := req.(type) {
	case RequestRulesProvider:
		return r.Rules(c).Compile()
	case RequestRuleListProvider:
		return r.Rules(c).Compile()
	}
	k := key()
	if s, ok := formSets.Load(k); ok {
		return s.(*Set), nil
	}
	var set *Set
	var err error
	switch r := req.(type) {
	case RulesProvider:
		set, err = r.Rules().Compile()
	case RuleListProvider:
		set, err = r.Rules().Compile()
	default:
		return nil, fmt.Errorf("validation: %T has no Rules method (see validation.RulesProvider)", req)
	}
	if err != nil {
		return nil, fmt.Errorf("validation: %T: %w", req, err)
	}
	actual, _ := formSets.LoadOrStore(k, set)
	return actual.(*Set), nil
}

func decode(req any, data map[string]any) error {
	if d, ok := req.(Decoder); ok {
		return d.DecodeValidated(data)
	}
	b, err := json.Marshal(withoutFiles(data))
	if err != nil {
		return fmt.Errorf("validation: decode %T: %w", req, err)
	}
	if err := json.Unmarshal(b, req); err != nil {
		return fmt.Errorf("validation: decode %T: %w", req, err)
	}
	return nil
}

// withoutFiles drops uploaded files, which have no JSON form.
func withoutFiles(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, e := range t {
			if _, ok := e.(*http.UploadedFile); ok {
				continue
			}
			out[k] = withoutFiles(e)
		}
		return out
	case []any:
		out := make([]any, 0, len(t))
		for _, e := range t {
			if _, ok := e.(*http.UploadedFile); ok {
				continue
			}
			out = append(out, withoutFiles(e))
		}
		return out
	}
	return v
}

// DecodeField sets *dst from data[key], converting the input's string and
// number forms to the field's type. A missing key leaves *dst unchanged; a
// null value sets its zero value. Supported directly: string, bool, the int
// and uint kinds, float32/64, time.Time (via chrono.Parse), slices of those,
// *http.UploadedFile and []*http.UploadedFile, map[string]any and any;
// other types are decoded with encoding/json. Generated DecodeValidated
// methods call it for each field.
func DecodeField[T any](data map[string]any, key string, dst *T) error {
	v, ok := data[key]
	if !ok {
		return nil
	}
	if v == nil {
		var zero T
		*dst = zero
		return nil
	}
	if err := decodeInto(any(dst), v); err != nil {
		return fmt.Errorf("validation: field %q: %w", key, err)
	}
	return nil
}

func decodeInto(dst, v any) error {
	switch d := dst.(type) {
	case *string:
		switch v.(type) {
		case []any, map[string]any:
			return fmt.Errorf("want a scalar, got %T", v)
		}
		*d = scalarString(v)
	case *bool:
		b, err := toBool(v)
		*d = b
		return err
	case *int:
		n, err := toInt(v, strconv.IntSize)
		*d = int(n)
		return err
	case *int8:
		n, err := toInt(v, 8)
		*d = int8(n)
		return err
	case *int16:
		n, err := toInt(v, 16)
		*d = int16(n)
		return err
	case *int32:
		n, err := toInt(v, 32)
		*d = int32(n)
		return err
	case *int64:
		n, err := toInt(v, 64)
		*d = n
		return err
	case *uint:
		n, err := toUint(v, strconv.IntSize)
		*d = uint(n)
		return err
	case *uint8:
		n, err := toUint(v, 8)
		*d = uint8(n)
		return err
	case *uint16:
		n, err := toUint(v, 16)
		*d = uint16(n)
		return err
	case *uint32:
		n, err := toUint(v, 32)
		*d = uint32(n)
		return err
	case *uint64:
		n, err := toUint(v, 64)
		*d = n
		return err
	case *float64:
		f, err := toFloat(v, 64)
		*d = f
		return err
	case *float32:
		f, err := toFloat(v, 32)
		*d = float32(f)
		return err
	case *time.Time:
		if t, ok := v.(time.Time); ok {
			*d = t
			return nil
		}
		t, err := chrono.Parse(context.Background(), scalarString(v))
		*d = t
		return err
	case **http.UploadedFile:
		f, _ := v.(*http.UploadedFile)
		*d = f
	case *[]*http.UploadedFile:
		list, _ := v.([]any)
		out := make([]*http.UploadedFile, 0, len(list))
		for _, e := range list {
			if f, ok := e.(*http.UploadedFile); ok {
				out = append(out, f)
			}
		}
		*d = out
	case *map[string]any:
		m, ok := v.(map[string]any)
		if !ok {
			return fmt.Errorf("want an object, got %T", v)
		}
		*d = m
	case *any:
		*d = v
	case *[]string:
		return decodeSlice(d, v)
	case *[]int:
		return decodeSlice(d, v)
	case *[]int64:
		return decodeSlice(d, v)
	case *[]float64:
		return decodeSlice(d, v)
	case *[]bool:
		return decodeSlice(d, v)
	case *[]any:
		list, ok := v.([]any)
		if !ok {
			return fmt.Errorf("want a list, got %T", v)
		}
		*d = list
	default:
		b, err := json.Marshal(withoutFiles(v))
		if err != nil {
			return err
		}
		return json.Unmarshal(b, dst)
	}
	return nil
}

func decodeSlice[E any](dst *[]E, v any) error {
	list, ok := v.([]any)
	if !ok {
		return fmt.Errorf("want a list, got %T", v)
	}
	out := make([]E, len(list))
	for i, e := range list {
		if e == nil {
			continue
		}
		if err := decodeInto(any(&out[i]), e); err != nil {
			return fmt.Errorf("item %d: %w", i, err)
		}
	}
	*dst = out
	return nil
}

func scalarString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case json.Number:
		return t.String()
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case bool:
		if t {
			return "1"
		}
		return ""
	}
	return fmt.Sprint(v)
}

func toBool(v any) (bool, error) {
	switch t := v.(type) {
	case bool:
		return t, nil
	case float64:
		return t != 0, nil
	case int:
		return t != 0, nil
	case int64:
		return t != 0, nil
	}
	switch strings.ToLower(strings.TrimSpace(scalarString(v))) {
	case "1", "true", "on", "yes":
		return true, nil
	case "0", "false", "off", "no", "":
		return false, nil
	}
	return false, fmt.Errorf("not a boolean: %v", v)
}

func toInt(v any, bits int) (int64, error) {
	switch t := v.(type) {
	case int:
		return int64(t), nil
	case int64:
		return t, nil
	case float64:
		if t != float64(int64(t)) {
			return 0, fmt.Errorf("not an integer: %v", t)
		}
		return int64(t), nil
	case bool:
		if t {
			return 1, nil
		}
		return 0, nil
	}
	return strconv.ParseInt(strings.TrimSpace(scalarString(v)), 10, bits)
}

func toUint(v any, bits int) (uint64, error) {
	switch t := v.(type) {
	case int:
		if t < 0 {
			return 0, fmt.Errorf("negative value: %d", t)
		}
		return uint64(t), nil
	case float64:
		if t < 0 || t != float64(uint64(t)) {
			return 0, fmt.Errorf("not an unsigned integer: %v", t)
		}
		return uint64(t), nil
	}
	return strconv.ParseUint(strings.TrimSpace(scalarString(v)), 10, bits)
}

func toFloat(v any, bits int) (float64, error) {
	switch t := v.(type) {
	case float64:
		return t, nil
	case int:
		return float64(t), nil
	case int64:
		return float64(t), nil
	}
	return strconv.ParseFloat(strings.TrimSpace(scalarString(v)), bits)
}
