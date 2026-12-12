package validation

import (
	"context"
	"maps"
	stdhttp "net/http"
	"slices"

	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
	"github.com/samehelhawary/golara-framework/support/messagebag"
	"github.com/samehelhawary/golara-framework/translation"
)

// This file is the contract for slice 5: message options and the
// validation error. The message worker fills in the bodies marked TODO.

// WithMessages sets custom messages, keyed "attribute.rule", "rule", or a
// wildcard pattern such as "items.*.name.required", the source framework's
// $messages.
func WithMessages(m map[string]string) Option { return func(o *options) { o.messages = m } }

// WithAttributes sets custom attribute names used for :attribute, the
// source framework's $attributes.
func WithAttributes(m map[string]string) Option { return func(o *options) { o.attributes = m } }

// WithTranslator sets the translator for messages; the default is
// translation.Default().
func WithTranslator(t *translation.Translator) Option { return func(o *options) { o.translator = t } }

// WithErrorBag names the error bag the errors are flashed into when the
// error redirects back (the source framework's $errorBag), "default" when
// empty.
func WithErrorBag(name string) Option { return func(o *options) { o.errorBag = name } }

// Error is a failed validation, the source framework's ValidationException.
// It has status 422 and renders itself: JSON {"message", "errors"} when the
// request wants JSON, otherwise a redirect back with the errors and the old
// input flashed to the session.
type Error struct {
	// Result is the validation run.
	Result *Result
	// ErrorBag is the session error bag name ("default" when empty).
	ErrorBag string
	// RedirectTo overrides the redirect target (default: back).
	RedirectTo string
	// Status is the HTTP status, 422 by default.
	Status int
}

// ShouldntReport keeps validation failures out of the error log: they are
// the client's mistake, and the source framework's exception handler never
// reports a ValidationException.
func (*Error) ShouldntReport() {}

var _ errors.ShouldntReport = (*Error)(nil)

// Err returns nil when the validation passed, otherwise an *Error.
func (r *Result) Err() error {
	if r.ruleErr != nil {
		return r.ruleErr
	}
	if !r.Fails() {
		return nil
	}
	return &Error{Result: r, ErrorBag: r.opts.errorBag, Status: 422}
}

// StatusCode implements errors.StatusCoder.
func (e *Error) StatusCode() int {
	if e.Status == 0 {
		return 422
	}
	return e.Status
}

// Error returns the summary message: the first message followed by
// "(and N more errors)", the source framework's summarize.
func (e *Error) Error() string {
	if e.Result == nil {
		return "The given data was invalid."
	}
	r := e.Result
	tr := r.formatter().tr
	msgs := r.Bag().All()
	if len(msgs) == 0 {
		return tr.Get(r.context(), "The given data was invalid.", nil)
	}
	msg := msgs[0]
	if n := len(msgs) - 1; n > 0 {
		key := "(and :count more errors)"
		if n == 1 {
			key = "(and :count more error)"
		}
		msg += " " + tr.Choice(r.context(), key, n, translation.Args{"count": n})
	}
	return msg
}

// Messages returns attribute → messages, the source framework's errors().
func (e *Error) Messages() map[string][]string {
	if e.Result == nil {
		return map[string][]string{}
	}
	return e.Result.Messages()
}

// Errors is Messages.
//
// Deprecated: use Messages; Result.Errors returns a bag, which Bag gives
// on both types. Errors will be removed in 1.0.
func (e *Error) Errors() map[string][]string { return e.Messages() }

// Bag returns the messages as a bag, in failure order.
func (e *Error) Bag() *messagebag.Bag {
	if e.Result == nil {
		return messagebag.New()
	}
	return e.Result.Bag()
}

// WithMessagesError is NewError.
//
// Deprecated: use NewError. WithMessagesError will be removed in 1.0.
func WithMessagesError(messages map[string][]string) *Error { return NewError(messages) }

// NewError returns an error with the given messages, the source
// framework's ValidationException::withMessages. Attributes are added in
// sorted order.
func NewError(messages map[string][]string) *Error {
	r := &Result{ctx: context.Background()}
	keys := make([]string, 0, len(messages))
	for k := range messages {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		for _, m := range messages[k] {
			r.addFailure(k, Failure{Rule: "closure", Message: m})
		}
	}
	bag := messagebag.New()
	for _, k := range keys {
		for _, m := range messages[k] {
			bag.Add(k, m)
		}
	}
	r.formatter().bag = bag
	return &Error{Result: r, Status: stdhttp.StatusUnprocessableEntity}
}

// Render writes the response, the source framework's invalidJson and
// invalid: a JSON {"message", "errors"} with the status when the request
// wants JSON, otherwise a redirect back (or to RedirectTo) that flashes the
// input, without the handler's don't-flash keys, and the errors into the
// error bag (the request's "_error_bag" input wins).
func (e *Error) Render(c *http.Ctx) error {
	if http.ErrorWantsJSON(c, e) {
		return c.JSON(e.StatusCode(), struct {
			Message string          `json:"message"`
			Errors  *messagebag.Bag `json:"errors"`
		}{e.Error(), e.Bag()})
	}
	bag := e.ErrorBag
	if name, ok := c.Input("_error_bag").(string); ok {
		bag = name
	}
	dontFlash := errors.DefaultDontFlash
	if h := http.ErrorHandler(c); h != nil {
		dontFlash = h.DontFlashKeys()
	}
	input := maps.Clone(c.All())
	for _, k := range dontFlash {
		delete(input, k)
	}
	rd := routing.Redirect(c)
	if e.RedirectTo != "" {
		rd.To(e.RedirectTo)
	} else {
		rd.Back()
	}
	return rd.WithInput(input).WithErrors(e.Messages(), bag).Send()
}
