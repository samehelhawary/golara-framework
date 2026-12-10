package katana

import (
	"context"

	"github.com/samehelhawary/golara-framework/container"
)

// Request is the request state helper directives read: the CSRF token
// (@csrf), the session (@session), flashed input (old) and the error
// bags (@error). The http package implements it for its Ctx and attaches
// it to the context views render with ([WithRequest]); katana does not
// import http.
type Request interface {
	// CSRFToken returns the session's CSRF token, "" without a session.
	CSRFToken() string
	// SessionValue returns the session value for key (dot notation).
	SessionValue(key string) (any, bool)
	// OldInput returns the input flashed by the previous request.
	OldInput(key string) (any, bool)
	// ErrorBag returns the named validation error bag ("default" for
	// @error without a bag); nil when there is none.
	ErrorBag(name string) MessageBag
}

// MessageBag is a validation error bag as @error reads it.
type MessageBag interface {
	Has(key string) bool
	First(key string) string
}

// WithRequest returns a copy of ctx carrying r for the views rendered
// with it.
func WithRequest(ctx context.Context, r Request) context.Context { panic("todo") }

// RequestOf returns the Request of the writer's context, or nil.
func RequestOf(w *Writer) Request { panic("todo") }

// CSRFToken returns the request's CSRF token (the source framework's
// csrf_token()), "" without a request.
func CSRFToken(w *Writer) string { panic("todo") }

// CSRFField writes the hidden _token input (@csrf, csrf_field()).
func CSRFField(w *Writer) { panic("todo") }

// MethodField writes the hidden _method input for method, upper-cased
// (@method, method_field()).
func MethodField(w *Writer, method string) { panic("todo") }

// ErrorMessage returns the first message for key in the named error bag
// ("default" when bag is omitted) and whether there is one (@error).
func ErrorMessage(w *Writer, key string, bag ...string) (string, bool) { panic("todo") }

// Session returns the session value for key (@session); false without a
// session or when the key is missing or nil.
func Session(w *Writer, key string) (any, bool) { panic("todo") }

// Old returns the input flashed by the previous request (old()), else
// def[0], else nil.
func Old(w *Writer, key string, def ...any) any { panic("todo") }

// Auth answers @auth/@guest and @can/@cannot/@canany. The auth package
// implements it; until an application installs one ([WithAuth],
// [UseAuth]) nobody is authenticated and nothing is allowed.
type Auth interface {
	// Check reports whether a user is authenticated with guard ("" is
	// the default guard).
	Check(ctx context.Context, guard string) bool
	// Allows reports whether the current user has ability for args.
	Allows(ctx context.Context, ability string, args ...any) bool
}

// WithAuth returns a copy of ctx carrying a, which views rendered with it
// use instead of the default set by [UseAuth].
func WithAuth(ctx context.Context, a Auth) context.Context { panic("todo") }

// UseAuth sets the Auth views use when their context carries none. Call
// it at boot; it is not for parallel tests.
func UseAuth(a Auth) { panic("todo") }

// Authenticated reports whether a user is authenticated with any of
// guards, or with the default guard when none is given (@auth).
func Authenticated(w *Writer, guards ...string) bool { panic("todo") }

// Can reports whether the current user has ability (@can).
func Can(w *Writer, ability string, args ...any) bool { panic("todo") }

// CanAny reports whether the current user has any of abilities (@canany).
func CanAny(w *Writer, abilities []string, args ...any) bool { panic("todo") }

// UseEnvironment sets how views learn the application environment
// (@env, @production). Without it the environment is $APP_ENV, else
// "production". Call it at boot; it is not for parallel tests.
func UseEnvironment(fn func(ctx context.Context) string) { panic("todo") }

// Environment returns the application environment.
func Environment(w *Writer) string { panic("todo") }

// Env reports whether the environment is one of envs (@env).
func Env(w *Writer, envs ...string) bool { panic("todo") }

// UseResolver sets the container @inject resolves from. Call it at boot;
// it is not for parallel tests.
func UseResolver(fn func(ctx context.Context) container.Resolver) { panic("todo") }

// Inject resolves T from the container (@inject); an error when no
// resolver is set or T is not bound.
func Inject[T any](w *Writer) (T, error) { panic("todo") }
