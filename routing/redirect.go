package routing

import (
	stderrors "errors"
	"html"
	"maps"
	"mime/multipart"
	stdhttp "net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/samehelhawary/golara-framework/http"
)

// SessionErrorsKey is the session key under which WithErrors flashes
// validation errors, as map[bag]map[field][]messages. The ShareErrors
// middleware reads it.
const SessionErrorsKey = "errors"

// sessionIntendedKey is where Guest stores the URL to return to.
const sessionIntendedKey = "url.intended"

// ErrNoSession is returned by RedirectResponse.Send when a method that
// needs the session (With, WithInput, WithErrors, Intended) was used
// on a request without one.
var ErrNoSession = stderrors.New("routing: the redirect needs a session, but the request has none (is the start-session middleware on this route?)")

// RedirectResponse builds a redirect, the equivalent of the source
// framework's Redirector and RedirectResponse:
//
//	return routing.Redirect(c).Route("posts.show", post).With("status", "Saved!").Send()
//
// Errors from URL generation are kept and returned by Send.
type RedirectResponse struct {
	c       *http.Ctx
	u       URL
	target  string
	status  int
	err     error
	headers []KV
	cookies []*stdhttp.Cookie
	flash   []KV
}

// Redirect starts a redirect for the request. It uses the URL generator of
// the router that matched the request.
func Redirect(c *http.Ctx) *RedirectResponse {
	return &RedirectResponse{c: c, u: URLFor(c), status: stdhttp.StatusFound}
}

// Redirect starts a redirect that uses this generator.
func (g *URLGenerator) Redirect(c *http.Ctx) *RedirectResponse {
	return &RedirectResponse{c: c, u: g.For(c), status: stdhttp.StatusFound}
}

func (r *RedirectResponse) fail(err error) *RedirectResponse {
	if r.err == nil {
		r.err = err
	}
	return r
}

func (r *RedirectResponse) session() http.Session {
	s := r.c.Session()
	if s == nil {
		r.fail(ErrNoSession)
	}
	return s
}

// To redirects to a path in the application, or to a full URL.
func (r *RedirectResponse) To(path string) *RedirectResponse {
	r.target = r.u.To(path)
	return r
}

// Secure redirects to the HTTPS URL of a path.
func (r *RedirectResponse) Secure(path string) *RedirectResponse {
	r.target = r.u.Secure(path)
	return r
}

// Away redirects to a URL as given, without checking it, for external
// sites.
func (r *RedirectResponse) Away(target string) *RedirectResponse {
	r.target = target
	return r
}

// Route redirects to a named route.
func (r *RedirectResponse) Route(name string, params ...any) *RedirectResponse {
	s, err := r.u.Route(name, params...)
	if err != nil {
		return r.fail(err)
	}
	r.target = s
	return r
}

// SignedRoute redirects to a signed URL of a named route.
func (r *RedirectResponse) SignedRoute(name string, params ...any) *RedirectResponse {
	s, err := r.u.SignedRoute(name, params...)
	if err != nil {
		return r.fail(err)
	}
	r.target = s
	return r
}

// TemporarySignedRoute redirects to a signed URL that expires at the given
// time.
func (r *RedirectResponse) TemporarySignedRoute(name string, expires time.Time, params ...any) *RedirectResponse {
	s, err := r.u.TemporarySignedRoute(name, expires, params...)
	if err != nil {
		return r.fail(err)
	}
	r.target = s
	return r
}

// Back redirects to the previous URL, or to the fallback when there is
// none.
func (r *RedirectResponse) Back(fallback ...string) *RedirectResponse {
	r.target = r.u.Previous(fallback...)
	return r
}

// Refresh redirects to the current path.
func (r *RedirectResponse) Refresh() *RedirectResponse { return r.To(r.c.Path()) }

// Guest redirects to path, remembering the current URL (or, for requests
// that are not plain page visits, the previous URL) so Intended can return
// to it after login. A request without a session, such as one to a route
// of the stateless "api" group, is redirected without it: there is
// nowhere to remember the URL, as in the source framework.
func (r *RedirectResponse) Guest(path string) *RedirectResponse {
	if r.c.Session() == nil {
		return r.To(path)
	}
	var intended string
	if r.c.Method() == stdhttp.MethodGet && r.c.Route() != nil && !r.c.ExpectsJSON() {
		intended = r.u.Full()
	} else {
		intended = r.u.Previous()
	}
	if intended != "" {
		SetIntendedURL(r.c, intended)
	}
	return r.To(path)
}

// Intended redirects to the URL stored by Guest, or to def ("/" by
// default), and removes it from the session.
func (r *RedirectResponse) Intended(def ...string) *RedirectResponse {
	path := "/"
	if len(def) > 0 {
		path = def[0]
	}
	if s := r.session(); s != nil {
		if v, ok := s.Pull(sessionIntendedKey); ok {
			if str, ok := v.(string); ok && str != "" {
				path = str
			}
		}
	}
	return r.To(path)
}

// SetIntendedURL stores the URL that Intended redirects to.
func (r *RedirectResponse) SetIntendedURL(target string) *RedirectResponse {
	if s := r.session(); s != nil {
		s.Put(sessionIntendedKey, target)
	}
	return r
}

// SetIntendedURL stores the URL that a later redirect's Intended returns
// to. It does nothing without a session.
func SetIntendedURL(c *http.Ctx, target string) {
	if s := c.Session(); s != nil {
		s.Put(sessionIntendedKey, target)
	}
}

// IntendedURL returns the URL stored by SetIntendedURL or Guest, or "".
func IntendedURL(c *http.Ctx) string {
	if s := c.Session(); s != nil {
		if v, ok := s.Get(sessionIntendedKey); ok {
			str, _ := v.(string)
			return str
		}
	}
	return ""
}

// Status sets the redirect status, 302 by default.
func (r *RedirectResponse) Status(code int) *RedirectResponse {
	r.status = code
	return r
}

// With flashes a value to the session for the next request.
func (r *RedirectResponse) With(key string, value any) *RedirectResponse {
	if r.session() != nil {
		r.flash = append(r.flash, KV{key, value})
	}
	return r
}

// WithMany flashes several values, in sorted key order.
func (r *RedirectResponse) WithMany(values map[string]any) *RedirectResponse {
	for _, k := range sortedKeys(values) {
		r.With(k, values[k])
	}
	return r
}

// WithInput flashes input for old(): the given input, or the request's
// input when none is given. Uploaded files are left out.
func (r *RedirectResponse) WithInput(input ...map[string]any) *RedirectResponse {
	s := r.session()
	if s == nil {
		return r
	}
	var in map[string]any
	if len(input) > 0 {
		in = input[0]
	} else {
		in = r.c.All()
	}
	s.FlashInput(removeFiles(in))
	return r
}

// WithErrors flashes validation errors (field to messages) into the named
// error bag, "default" when none is given.
func (r *RedirectResponse) WithErrors(errs map[string][]string, bag ...string) *RedirectResponse {
	s := r.session()
	if s == nil {
		return r
	}
	name := "default"
	if len(bag) > 0 && bag[0] != "" {
		name = bag[0]
	}
	bags := map[string]map[string][]string{}
	if v, ok := s.Get(SessionErrorsKey); ok {
		mergeErrorBags(bags, v)
	}
	bags[name] = errs
	s.Flash(SessionErrorsKey, bags)
	return r
}

// WithCookie sends a cookie with the redirect.
func (r *RedirectResponse) WithCookie(ck *stdhttp.Cookie) *RedirectResponse {
	r.cookies = append(r.cookies, ck)
	return r
}

// WithHeader sets a response header.
func (r *RedirectResponse) WithHeader(key, value string) *RedirectResponse {
	r.headers = append(r.headers, KV{key, value})
	return r
}

// WithHeaders sets several response headers.
func (r *RedirectResponse) WithHeaders(headers map[string]string) *RedirectResponse {
	for _, k := range sortedKeys(headers) {
		r.WithHeader(k, headers[k])
	}
	return r
}

// WithFragment replaces the target's fragment ("#section").
func (r *RedirectResponse) WithFragment(fragment string) *RedirectResponse {
	r.WithoutFragment()
	if i := strings.IndexByte(fragment, '#'); i >= 0 {
		fragment = fragment[i+1:]
	}
	r.target += "#" + fragment
	return r
}

// WithoutFragment removes the target's fragment.
func (r *RedirectResponse) WithoutFragment() *RedirectResponse {
	if i := strings.IndexByte(r.target, '#'); i >= 0 {
		r.target = r.target[:i]
	}
	return r
}

// TargetURL returns the URL the redirect points to.
func (r *RedirectResponse) TargetURL() string { return r.target }

// StatusCode returns the redirect status.
func (r *RedirectResponse) StatusCode() int { return r.status }

// Err returns the first error recorded while building the redirect.
func (r *RedirectResponse) Err() error { return r.err }

// Send writes the redirect. It returns the first error recorded while
// building it, or an error for an empty target or a status that is not a
// redirect.
func (r *RedirectResponse) Send() error {
	if r.err != nil {
		return r.err
	}
	if r.target == "" {
		return stderrors.New("routing: cannot redirect to an empty URL")
	}
	if r.status < 300 || r.status > 399 {
		return stderrors.New("routing: the HTTP status code is not a redirect (\"" + strconv.Itoa(r.status) + "\" given)")
	}
	if s := r.c.Session(); s != nil {
		for _, f := range r.flash {
			s.Flash(f.Key, f.Value)
		}
	}
	for _, ck := range r.cookies {
		r.c.SetCookie(ck)
	}
	h := r.c.W.Header()
	for _, kv := range r.headers {
		h.Set(kv.Key, kv.Value.(string))
	}
	h.Set("Location", r.target)
	h.Set("Content-Type", "text/html; charset=utf-8")
	r.c.W.WriteHeader(r.status)
	if r.c.Method() == stdhttp.MethodHead {
		return nil
	}
	esc := html.EscapeString(r.target)
	_, err := r.c.W.WriteString(`<!DOCTYPE html>
<html>
    <head>
        <meta charset="UTF-8" />
        <meta http-equiv="refresh" content="0;url='` + esc + `'" />

        <title>Redirecting to ` + esc + `</title>
    </head>
    <body>
        Redirecting to <a href="` + esc + `">` + esc + `</a>.
    </body>
</html>`)
	return err
}

func removeFiles(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		switch x := v.(type) {
		case *http.UploadedFile, []*http.UploadedFile, *multipart.FileHeader:
			continue
		case map[string]any:
			out[k] = removeFiles(x)
		default:
			out[k] = v
		}
	}
	return out
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// mergeErrorBags copies stored error bags into dst. Bags flashed during this
// request keep their Go type; bags read back from a stored session arrive as
// the JSON-decoded generic shape (map[string]any of []any).
func mergeErrorBags(dst map[string]map[string][]string, v any) {
	switch old := v.(type) {
	case map[string]map[string][]string:
		maps.Copy(dst, old)
	case map[string]any:
		for name, raw := range old {
			fields, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			bag := make(map[string][]string, len(fields))
			for field, msgs := range fields {
				switch m := msgs.(type) {
				case []string:
					bag[field] = m
				case []any:
					for _, x := range m {
						if s, ok := x.(string); ok {
							bag[field] = append(bag[field], s)
						}
					}
				}
			}
			dst[name] = bag
		}
	}
}
