package katana

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync/atomic"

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
	// LookupSession returns the session value for key (dot notation).
	LookupSession(key string) (any, bool)
	// LookupOld returns the input flashed by the previous request.
	LookupOld(key string) (any, bool)
	// ErrorBag returns the named validation error bag ("default" for
	// @error without a bag); nil when there is none.
	ErrorBag(name string) MessageBag
}

// MessageBag is a validation error bag as @error reads it.
type MessageBag interface {
	Has(key string) bool
	First(key string) string
}

type (
	requestKey struct{}
	authKey    struct{}
)

// WithRequest returns a copy of ctx carrying r for the views rendered
// with it.
func WithRequest(ctx context.Context, r Request) context.Context {
	return context.WithValue(ctx, requestKey{}, r)
}

// RequestOf returns the Request of the writer's context, or nil.
func RequestOf(w *Writer) Request {
	r, _ := w.Context().Value(requestKey{}).(Request)
	return r
}

// CSRFToken returns the request's CSRF token (the source framework's
// csrf_token()), "" without a request.
func CSRFToken(w *Writer) string {
	if r := RequestOf(w); r != nil {
		return r.CSRFToken()
	}
	return ""
}

// CSRFField writes the hidden _token input (@csrf, csrf_field()).
func CSRFField(w *Writer) {
	w.Raw(`<input type="hidden" name="_token" value="`)
	w.buf = AppendEscaped(w.buf, CSRFToken(w))
	w.Raw(`" autocomplete="off">`)
}

// MethodField writes the hidden _method input for method, upper-cased
// (@method, method_field()).
func MethodField(w *Writer, method string) {
	w.Raw(`<input type="hidden" name="_method" value="`)
	w.buf = AppendEscaped(w.buf, strings.ToUpper(method))
	w.Raw(`">`)
}

// ErrorMessage returns the first message for key in the named error bag
// ("default" when bag is omitted) and whether there is one (@error).
func ErrorMessage(w *Writer, key string, bag ...string) (string, bool) {
	r := RequestOf(w)
	if r == nil {
		return "", false
	}
	name := "default"
	if len(bag) > 0 && bag[0] != "" {
		name = bag[0]
	}
	b := r.ErrorBag(name)
	if b == nil || !b.Has(key) {
		return "", false
	}
	return b.First(key), true
}

// Session returns the session value for key (@session); false without a
// session or when the key is missing or nil.
func Session(w *Writer, key string) (any, bool) {
	r := RequestOf(w)
	if r == nil {
		return nil, false
	}
	v, ok := r.LookupSession(key)
	if !ok || v == nil {
		return nil, false
	}
	return v, true
}

// Old returns the input flashed by the previous request (old()), else
// def[0], else nil.
func Old(w *Writer, key string, def ...any) any {
	if r := RequestOf(w); r != nil {
		if v, ok := r.LookupOld(key); ok {
			return v
		}
	}
	if len(def) > 0 {
		return def[0]
	}
	return nil
}

// Auth answers @auth/@guest and @can/@cannot/@canany. The application
// installs one over its guards and gate when it boots; until then, or
// until [WithAuth] or [UseAuth] sets one, nobody is authenticated and
// nothing is allowed.
type Auth interface {
	// Check reports whether a user is authenticated with guard ("" is
	// the default guard).
	Check(ctx context.Context, guard string) bool
	// Allows reports whether the current user has ability for args.
	Allows(ctx context.Context, ability string, args ...any) bool
}

type authBox struct{ a Auth }

var defaultAuth atomic.Pointer[authBox]

// WithAuth returns a copy of ctx carrying a, which views rendered with it
// use instead of the default set by [UseAuth].
func WithAuth(ctx context.Context, a Auth) context.Context {
	return context.WithValue(ctx, authKey{}, a)
}

// UseAuth sets the Auth views use when their context carries none. Call
// it at boot; it is not for parallel tests.
func UseAuth(a Auth) { defaultAuth.Store(&authBox{a}) }

func authOf(w *Writer) Auth {
	if a, ok := w.Context().Value(authKey{}).(Auth); ok && a != nil {
		return a
	}
	if b := defaultAuth.Load(); b != nil {
		return b.a
	}
	return nil
}

// Authenticated reports whether a user is authenticated with any of
// guards, or with the default guard when none is given (@auth).
func Authenticated(w *Writer, guards ...string) bool {
	a := authOf(w)
	if a == nil {
		return false
	}
	if len(guards) == 0 {
		return a.Check(w.Context(), "")
	}
	for _, g := range guards {
		if a.Check(w.Context(), g) {
			return true
		}
	}
	return false
}

// Can reports whether the current user has ability (@can).
func Can(w *Writer, ability string, args ...any) bool {
	a := authOf(w)
	return a != nil && a.Allows(w.Context(), ability, args...)
}

// CanAny reports whether the current user has any of abilities (@canany).
func CanAny(w *Writer, abilities []string, args ...any) bool {
	a := authOf(w)
	if a == nil {
		return false
	}
	for _, ab := range abilities {
		if a.Allows(w.Context(), ab, args...) {
			return true
		}
	}
	return false
}

var (
	envFunc      atomic.Pointer[func(ctx context.Context) string]
	resolverFunc atomic.Pointer[func(ctx context.Context) container.Resolver]
)

// UseEnvironment sets how views learn the application environment
// (@env, @production). Without it the environment is $APP_ENV, else
// "production". Call it at boot; it is not for parallel tests. Nil
// restores the default.
func UseEnvironment(fn func(ctx context.Context) string) {
	if fn == nil {
		envFunc.Store(nil)
		return
	}
	envFunc.Store(&fn)
}

// Environment returns the application environment.
func Environment(w *Writer) string {
	if fn := envFunc.Load(); fn != nil {
		return (*fn)(w.Context())
	}
	if e := os.Getenv("APP_ENV"); e != "" {
		return e
	}
	return "production"
}

// Env reports whether the environment is one of envs (@env).
func Env(w *Writer, envs ...string) bool {
	env := Environment(w)
	for _, e := range envs {
		if e == env {
			return true
		}
	}
	return false
}

// UseResolver sets the container @inject resolves from. Call it at boot;
// it is not for parallel tests. Nil removes it.
func UseResolver(fn func(ctx context.Context) container.Resolver) {
	if fn == nil {
		resolverFunc.Store(nil)
		return
	}
	resolverFunc.Store(&fn)
}

// ErrNoResolver is the error of [Inject] when no container is set with
// [UseResolver].
var ErrNoResolver = errors.New("katana: @inject needs a container: none is set (katana.UseResolver)")

// Inject resolves T from the container (@inject); an error when no
// resolver is set or T is not bound.
func Inject[T any](w *Writer) (T, error) {
	var zero T
	fn := resolverFunc.Load()
	if fn == nil {
		return zero, ErrNoResolver
	}
	r := (*fn)(w.Context())
	if r == nil {
		return zero, ErrNoResolver
	}
	return container.Make[T](r)
}
