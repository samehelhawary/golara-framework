package gate

import (
	stdhttp "net/http"
)

// DefaultMessage is the message of an authorization error whose response
// has none.
const DefaultMessage = "This action is unauthorized."

// Response is the outcome of an authorization check, the source
// framework's Access\Response.
//
// The zero value is no decision (a callback returning null in the
// source): before and after hooks that abstain return it, and a check
// that ends undecided is denied.
type Response struct {
	decided bool
	allowed bool
	plain   bool // a bare true/false: the gate's default denial applies
	message string
	code    string
	status  int
}

func first(s []string) string {
	if len(s) > 0 {
		return s[0]
	}
	return ""
}

// Allow returns an allowing response with an optional message.
func Allow(message ...string) Response {
	return Response{decided: true, allowed: true, message: first(message)}
}

// Deny returns a denying response with an optional message.
func Deny(message ...string) Response {
	return Response{decided: true, message: first(message)}
}

// DenyWithStatus returns a denying response rendered with status instead
// of 403.
func DenyWithStatus(status int, message ...string) Response {
	return Deny(message...).WithStatus(status)
}

// DenyAsNotFound returns a denying response rendered as 404.
func DenyAsNotFound(message ...string) Response {
	return DenyWithStatus(stdhttp.StatusNotFound, message...)
}

// When turns a plain boolean result into a response, what a callback
// returning true or false gives in the source: a false result is replaced
// by the gate's default denial response.
func When(allowed bool) Response {
	return Response{decided: true, allowed: allowed, plain: true}
}

// Abstain returns no decision, the zero Response.
func Abstain() Response { return Response{} }

// Decided reports whether r is a decision; the zero Response is not.
func (r Response) Decided() bool { return r.decided }

// Allowed reports whether r allows the action.
func (r Response) Allowed() bool { return r.decided && r.allowed }

// Denied reports whether r does not allow the action.
func (r Response) Denied() bool { return !r.Allowed() }

// Message returns the response message, "" when there is none.
func (r Response) Message() string { return r.message }

// Code returns the response code, "" when there is none.
func (r Response) Code() string { return r.code }

// Status returns the HTTP status a denial renders with, 0 when unset
// (403).
func (r Response) Status() int { return r.status }

// WithMessage returns r with message.
func (r Response) WithMessage(message string) Response {
	r.message = message
	return r
}

// WithCode returns r with an application-specific code.
func (r Response) WithCode(code string) Response {
	r.code = code
	return r
}

// WithStatus returns r rendering with status when it denies.
func (r Response) WithStatus(status int) Response {
	r.status = status
	return r
}

// AsNotFound returns r rendering as 404 when it denies.
func (r Response) AsNotFound() Response { return r.WithStatus(stdhttp.StatusNotFound) }

// Authorize returns an *AuthorizationError when r denies, else nil.
func (r Response) Authorize() error {
	if r.Denied() {
		return &AuthorizationError{response: r}
	}
	return nil
}

// String returns the message.
func (r Response) String() string { return r.message }

// ToMap returns the response as the source framework's toArray.
func (r Response) ToMap() map[string]any {
	return map[string]any{"allowed": r.Allowed(), "message": r.message, "code": r.code}
}

// AuthorizationError is returned when an authorization check denies, the
// source framework's AuthorizationException. It renders as 403, or as
// the response's status.
type AuthorizationError struct {
	response Response
}

// NewAuthorizationError returns an error denying with message and code,
// for callbacks that fail the way the source's throw does.
func NewAuthorizationError(message, code string) *AuthorizationError {
	return &AuthorizationError{response: Deny(message).WithCode(code)}
}

// Response returns the denying response.
func (e *AuthorizationError) Response() Response { return e.response }

// Message returns the response message, else DefaultMessage.
func (e *AuthorizationError) Message() string {
	if e.response.message != "" {
		return e.response.message
	}
	return DefaultMessage
}

// Code returns the response code.
func (e *AuthorizationError) Code() string { return e.response.code }

// Status returns the status set on the response, 0 when none is.
func (e *AuthorizationError) Status() int { return e.response.status }

// HasStatus reports whether the response sets a status.
func (e *AuthorizationError) HasStatus() bool { return e.response.status != 0 }

// WithStatus returns a copy of e rendering with status.
func (e *AuthorizationError) WithStatus(status int) *AuthorizationError {
	return &AuthorizationError{response: e.response.WithStatus(status)}
}

// AsNotFound returns a copy of e rendering as 404.
func (e *AuthorizationError) AsNotFound() *AuthorizationError {
	return e.WithStatus(stdhttp.StatusNotFound)
}

// StatusCode implements errors.StatusCoder: the response status, else 403.
func (e *AuthorizationError) StatusCode() int {
	if e.response.status != 0 {
		return e.response.status
	}
	return stdhttp.StatusForbidden
}

// Error returns the message shown to the user. As in the source
// framework's exception handler, a denial with a status and no message
// shows the status text.
func (e *AuthorizationError) Error() string {
	if e.response.status != 0 && e.response.message == "" {
		if t := stdhttp.StatusText(e.response.status); t != "" {
			return t
		}
		return "Whoops, looks like something went wrong."
	}
	return e.Message()
}

// ShouldntReport keeps authorization failures out of the error log, as
// the source framework's internal dontReport list does.
func (e *AuthorizationError) ShouldntReport() {}

// toResponse is the source's AuthorizationException::toResponse: a
// denial carrying the error's message, code and status.
func (e *AuthorizationError) toResponse() Response {
	return Response{decided: true, message: e.response.message, code: e.response.code, status: e.response.status}
}
