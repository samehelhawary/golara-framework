package errors

import (
	"context"
	stderrors "errors"
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
)

// New returns an error that formats as the given text. See errors.New.
func New(text string) error { return stderrors.New(text) }

// Errorf formats an error and supports %w wrapping. See fmt.Errorf.
func Errorf(format string, args ...any) error { return fmt.Errorf(format, args...) }

// Is reports whether any error in err's tree matches target. See errors.Is.
func Is(err, target error) bool { return stderrors.Is(err, target) }

// As finds the first error in err's tree that matches target. See errors.As.
func As(err error, target any) bool { return stderrors.As(err, target) }

// Join returns an error that wraps the given errors. See errors.Join.
func Join(errs ...error) error { return stderrors.Join(errs...) }

// Unwrap returns the result of calling the Unwrap method on err. See errors.Unwrap.
func Unwrap(err error) error { return stderrors.Unwrap(err) }

// AsType finds the first error in err's tree that has type T and returns it.
// It is the generic form of As:
//
//	if httpErr, ok := errors.AsType[*errors.HTTPError](err); ok { ... }
func AsType[T error](err error) (T, bool) {
	var target T
	ok := stderrors.As(err, &target)
	return target, ok
}

// HTTPError is an error that carries an HTTP status. It is the equivalent of
// the source framework's abort() and HttpException.
type HTTPError struct {
	// Status is the HTTP status code, for example 404.
	Status int
	// Message is shown to the client. When empty, the standard status text is used.
	Message string
	// Headers are added to the error response.
	Headers http.Header
	// Err is the underlying cause, if any. It is reported but never shown to the client.
	Err error
}

// HTTP returns an *HTTPError with the given status and an optional message.
func HTTP(status int, message ...string) *HTTPError {
	e := &HTTPError{Status: status}
	if len(message) > 0 {
		e.Message = message[0]
	}
	return e
}

// Error returns the message, or the standard status text when no message was set.
func (e *HTTPError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	if text := http.StatusText(e.Status); text != "" {
		return text
	}
	return fmt.Sprintf("HTTP error %d", e.Status)
}

// Unwrap returns the underlying cause.
func (e *HTTPError) Unwrap() error { return e.Err }

// WithHeader returns e after adding a response header.
func (e *HTTPError) WithHeader(key, value string) *HTTPError {
	if e.Headers == nil {
		e.Headers = http.Header{}
	}
	e.Headers.Add(key, value)
	return e
}

// Wrap returns e after setting its underlying cause.
func (e *HTTPError) Wrap(cause error) *HTTPError {
	e.Err = cause
	return e
}

// Abort returns an *HTTPError, mirroring the source framework's abort():
//
//	return errors.Abort(403)
func Abort(status int, message ...string) error { return HTTP(status, message...) }

// AbortIf returns an *HTTPError when cond is true, and nil otherwise.
func AbortIf(cond bool, status int, message ...string) error {
	if cond {
		return HTTP(status, message...)
	}
	return nil
}

// AbortUnless returns an *HTTPError when cond is false, and nil otherwise.
func AbortUnless(cond bool, status int, message ...string) error {
	return AbortIf(!cond, status, message...)
}

// StatusOf returns the HTTP status for err: the status of the first
// *HTTPError (or StatusCoder) in its tree, or 500 when there is none.
func StatusOf(err error) int {
	if err == nil {
		return http.StatusOK
	}
	if sc, ok := AsType[StatusCoder](err); ok {
		return sc.StatusCode()
	}
	return http.StatusInternalServerError
}

// StatusCoder is implemented by errors that map to an HTTP status. Other
// packages' errors (validation, authorization, not-found) implement it, so
// StatusOf works without importing them.
type StatusCoder interface {
	error
	StatusCode() int
}

// StatusCode implements StatusCoder.
func (e *HTTPError) StatusCode() int { return e.Status }

// PanicError wraps a value recovered from a panic, with the stack trace at
// the point of recovery.
type PanicError struct {
	Value any
	Stack []byte
}

// Error describes the panic value.
func (e *PanicError) Error() string { return fmt.Sprintf("panic: %v", e.Value) }

// Unwrap returns the panic value when it is an error.
func (e *PanicError) Unwrap() error {
	if err, ok := e.Value.(error); ok {
		return err
	}
	return nil
}

// NewPanicError wraps a recovered panic value and captures the current stack.
func NewPanicError(value any) *PanicError {
	return &PanicError{Value: value, Stack: debug.Stack()}
}

// Recover turns a panic into a *PanicError stored in *errp. Use it directly
// with defer, in a function that has a named error result:
//
//	func run() (err error) {
//		defer errors.Recover(&err)
//		...
//	}
//
// When there is no panic, *errp is left unchanged.
func Recover(errp *error) {
	if v := recover(); v != nil {
		*errp = NewPanicError(v)
	}
}

// ShouldntReport is implemented by errors that must never be reported, the
// equivalent of the source framework's ShouldntReport marker interface.
type ShouldntReport interface {
	error
	ShouldntReport()
}

// SelfReporter is implemented by errors that report themselves, the
// equivalent of a report() method on an exception. Returning false lets the
// handler continue with its callbacks and default logging, as in the source.
type SelfReporter interface {
	error
	Report(ctx context.Context) bool
}

// ContextProvider is implemented by errors that add attributes to their log
// entry, the equivalent of a context() method on an exception.
type ContextProvider interface {
	error
	ReportContext() []slog.Attr
}
