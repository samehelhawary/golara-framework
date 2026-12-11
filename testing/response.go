package testing

import (
	"crypto/tls"
	"encoding/json"
	"fmt"
	"mime"
	stdhttp "net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/samehelhawary/golara-framework/katana"
	"github.com/samehelhawary/golara-framework/support/str"
)

// Response is the response to a test request, with assertions (the
// source framework's TestResponse). Assertions report failures through
// the test and return the response, so they chain.
type Response struct {
	t         TB
	app       *App
	request   *stdhttp.Request
	rec       *httptest.ResponseRecorder
	body      []byte
	views     []renderedView
	session   map[string]any // the session after the request; nil without one
	redirects []*Response
	err       error // the error the request ended with, if any
	json      *JSONString
}

type renderedView struct {
	name string
	data any
}

func httptestTLS() *tls.ConnectionState { return &tls.ConnectionState{HandshakeComplete: true} }

// Status returns the response status code.
func (r *Response) Status() int { return r.rec.Code }

// Header returns the response headers.
func (r *Response) Header() stdhttp.Header { return r.rec.Header() }

// Body returns the response body.
func (r *Response) Body() []byte { return r.body }

// Content returns the response body as a string.
func (r *Response) Content() string { return string(r.body) }

// Request returns the request the response answers.
func (r *Response) Request() *stdhttp.Request { return r.request }

// Redirects returns the responses that redirected to this one when the
// request followed redirects, oldest first.
func (r *Response) Redirects() []*Response { return r.redirects }

// Cookies returns the cookies the response set.
func (r *Response) Cookies() []*stdhttp.Cookie { return r.rec.Result().Cookies() }

// JSON decodes the body (a path into it when given) into a generic value:
// map[string]any, []any, json.Number, string, bool or nil.
func (r *Response) JSON(path ...string) any {
	r.t.Helper()
	j := r.jsonString()
	if len(path) > 0 {
		v, _ := j.Path(path[0])
		return v
	}
	v, err := j.Decoded()
	if err != nil {
		r.t.Errorf("Invalid JSON was returned from the route: %v", err)
	}
	return v
}

// DecodeJSON decodes the body into v.
func (r *Response) DecodeJSON(v any) *Response {
	r.t.Helper()
	if err := json.Unmarshal(r.body, v); err != nil {
		r.t.Errorf("Invalid JSON was returned from the route: %v", err)
	}
	return r
}

func (r *Response) jsonString() *JSONString {
	if r.json == nil {
		r.json = NewJSONString(r.body)
	}
	return r.json
}

// Dump logs the status, headers and body through the test log.
func (r *Response) Dump() *Response {
	if l, ok := r.t.(interface{ Logf(string, ...any) }); ok {
		l.Logf("%d %s\n%s\n%s", r.Status(), stdhttp.StatusText(r.Status()), r.headerDump(), r.body)
	}
	return r
}

// DumpHeaders logs the headers through the test log.
func (r *Response) DumpHeaders() *Response {
	if l, ok := r.t.(interface{ Logf(string, ...any) }); ok {
		l.Logf("%s", r.headerDump())
	}
	return r
}

func (r *Response) headerDump() string {
	var b strings.Builder
	keys := make([]string, 0, len(r.Header()))
	for k := range r.Header() {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		for _, v := range r.Header()[k] {
			fmt.Fprintf(&b, "%s: %s\n", k, v)
		}
	}
	return b.String()
}

// statusContext adds why the request failed to a status assertion
// failure, as the source framework appends the handled exception or the
// validation errors: the error the request ended with, the validation
// errors in the session, or else the start of an error response's body.
func (r *Response) statusContext() string {
	if r.err != nil {
		return "\n\nThe following error occurred during the last request:\n\n" + describeError(r.err)
	}
	if bags, ok := r.errorBags(); ok && len(bags["default"]) > 0 {
		return "\n\nThe following errors occurred during the last request:\n\n" + prettyErrors(bags["default"])
	}
	if r.Status() < 400 || len(r.body) == 0 {
		return ""
	}
	if errs, ok := r.validationErrors("errors"); ok && len(errs) > 0 {
		return "\n\nThe following errors occurred during the last request:\n\n" + prettyErrors(errs)
	}
	body := r.body
	if len(body) > 2000 {
		body = body[:2000]
	}
	return "\n\nResponse body:\n" + string(body)
}

// Err returns the error the request ended with (rendered as an error
// response), or nil.
func (r *Response) Err() error { return r.err }

// AssertStatus asserts the response has the given status code.
func (r *Response) AssertStatus(status int) *Response {
	r.t.Helper()
	if r.Status() != status {
		r.t.Errorf("Expected response status code [%d] but received %d.%s", status, r.Status(), r.statusContext())
	}
	return r
}

func (r *Response) assertRange(lo, hi int, what string) *Response {
	r.t.Helper()
	if r.Status() < lo || r.Status() > hi {
		r.t.Errorf("Expected response status code [%d, %d) but received %d (%s).%s", lo, hi+1, r.Status(), what, r.statusContext())
	}
	return r
}

// AssertSuccessful asserts a 2xx status.
func (r *Response) AssertSuccessful() *Response {
	r.t.Helper()
	return r.assertRange(200, 299, "successful")
}

// AssertRedirection asserts a 3xx status.
func (r *Response) AssertRedirection() *Response {
	r.t.Helper()
	return r.assertRange(300, 399, "redirection")
}

// AssertClientError asserts a 4xx status.
func (r *Response) AssertClientError() *Response {
	r.t.Helper()
	return r.assertRange(400, 499, "client error")
}

// AssertServerError asserts a 5xx status.
func (r *Response) AssertServerError() *Response {
	r.t.Helper()
	return r.assertRange(500, 599, "server error")
}

// AssertOk asserts status 200.
func (r *Response) AssertOk() *Response { r.t.Helper(); return r.AssertStatus(stdhttp.StatusOK) }

// AssertCreated asserts status 201.
func (r *Response) AssertCreated() *Response {
	r.t.Helper()
	return r.AssertStatus(stdhttp.StatusCreated)
}

// AssertAccepted asserts status 202.
func (r *Response) AssertAccepted() *Response {
	r.t.Helper()
	return r.AssertStatus(stdhttp.StatusAccepted)
}

// AssertNoContent asserts status 204 (or the given status) and an empty
// body.
func (r *Response) AssertNoContent(status ...int) *Response {
	r.t.Helper()
	s := stdhttp.StatusNoContent
	if len(status) > 0 {
		s = status[0]
	}
	r.AssertStatus(s)
	if len(r.body) != 0 {
		r.t.Errorf("Response content is not empty.")
	}
	return r
}

// AssertMovedPermanently asserts status 301.
func (r *Response) AssertMovedPermanently() *Response {
	r.t.Helper()
	return r.AssertStatus(stdhttp.StatusMovedPermanently)
}

// AssertFound asserts status 302.
func (r *Response) AssertFound() *Response { r.t.Helper(); return r.AssertStatus(stdhttp.StatusFound) }

// AssertNotModified asserts status 304.
func (r *Response) AssertNotModified() *Response {
	r.t.Helper()
	return r.AssertStatus(stdhttp.StatusNotModified)
}

// AssertTemporaryRedirect asserts status 307.
func (r *Response) AssertTemporaryRedirect() *Response {
	r.t.Helper()
	return r.AssertStatus(stdhttp.StatusTemporaryRedirect)
}

// AssertPermanentRedirect asserts status 308.
func (r *Response) AssertPermanentRedirect() *Response {
	r.t.Helper()
	return r.AssertStatus(stdhttp.StatusPermanentRedirect)
}

// AssertBadRequest asserts status 400.
func (r *Response) AssertBadRequest() *Response {
	r.t.Helper()
	return r.AssertStatus(stdhttp.StatusBadRequest)
}

// AssertUnauthorized asserts status 401.
func (r *Response) AssertUnauthorized() *Response {
	r.t.Helper()
	return r.AssertStatus(stdhttp.StatusUnauthorized)
}

// AssertPaymentRequired asserts status 402.
func (r *Response) AssertPaymentRequired() *Response {
	r.t.Helper()
	return r.AssertStatus(stdhttp.StatusPaymentRequired)
}

// AssertForbidden asserts status 403.
func (r *Response) AssertForbidden() *Response {
	r.t.Helper()
	return r.AssertStatus(stdhttp.StatusForbidden)
}

// AssertNotFound asserts status 404.
func (r *Response) AssertNotFound() *Response {
	r.t.Helper()
	return r.AssertStatus(stdhttp.StatusNotFound)
}

// AssertMethodNotAllowed asserts status 405.
func (r *Response) AssertMethodNotAllowed() *Response {
	r.t.Helper()
	return r.AssertStatus(stdhttp.StatusMethodNotAllowed)
}

// AssertNotAcceptable asserts status 406.
func (r *Response) AssertNotAcceptable() *Response {
	r.t.Helper()
	return r.AssertStatus(stdhttp.StatusNotAcceptable)
}

// AssertRequestTimeout asserts status 408.
func (r *Response) AssertRequestTimeout() *Response {
	r.t.Helper()
	return r.AssertStatus(stdhttp.StatusRequestTimeout)
}

// AssertConflict asserts status 409.
func (r *Response) AssertConflict() *Response {
	r.t.Helper()
	return r.AssertStatus(stdhttp.StatusConflict)
}

// AssertGone asserts status 410.
func (r *Response) AssertGone() *Response { r.t.Helper(); return r.AssertStatus(stdhttp.StatusGone) }

// AssertUnsupportedMediaType asserts status 415.
func (r *Response) AssertUnsupportedMediaType() *Response {
	r.t.Helper()
	return r.AssertStatus(stdhttp.StatusUnsupportedMediaType)
}

// AssertUnprocessable asserts status 422.
func (r *Response) AssertUnprocessable() *Response {
	r.t.Helper()
	return r.AssertStatus(stdhttp.StatusUnprocessableEntity)
}

// AssertFailedDependency asserts status 424.
func (r *Response) AssertFailedDependency() *Response {
	r.t.Helper()
	return r.AssertStatus(stdhttp.StatusFailedDependency)
}

// AssertTooManyRequests asserts status 429.
func (r *Response) AssertTooManyRequests() *Response {
	r.t.Helper()
	return r.AssertStatus(stdhttp.StatusTooManyRequests)
}

// AssertInternalServerError asserts status 500.
func (r *Response) AssertInternalServerError() *Response {
	r.t.Helper()
	return r.AssertStatus(stdhttp.StatusInternalServerError)
}

// AssertServiceUnavailable asserts status 503.
func (r *Response) AssertServiceUnavailable() *Response {
	r.t.Helper()
	return r.AssertStatus(stdhttp.StatusServiceUnavailable)
}

// AssertSuccessfulPrecognition asserts a successful precognitive
// response: 204 with the Precognition-Success header.
func (r *Response) AssertSuccessfulPrecognition() *Response {
	r.t.Helper()
	r.AssertNoContent()
	if r.Header().Get("Precognition-Success") != "true" {
		r.t.Errorf("Header [Precognition-Success] not present or not true on response.")
	}
	return r
}

func (r *Response) isRedirect() bool {
	switch r.Status() {
	case 201, 301, 302, 303, 307, 308:
		return r.Header().Get("Location") != ""
	}
	return false
}

// normalizeURL makes a URL or path absolute against the app URL, as the
// source framework compares redirect targets.
func (r *Response) normalizeURL(u string) string {
	if u == "" {
		return u
	}
	// The URL generator writes the root without a trailing slash.
	return strings.TrimSuffix(r.app.absoluteURL(u), "/")
}

// AssertRedirect asserts a redirect, to uri when given.
func (r *Response) AssertRedirect(uri ...string) *Response {
	r.t.Helper()
	if !r.isRedirect() {
		r.t.Errorf("Expected response status code [201, 301, 302, 303, 307, 308] but received %d.%s", r.Status(), r.statusContext())
		return r
	}
	if len(uri) > 0 {
		r.AssertLocation(uri[0])
	}
	return r
}

// AssertRedirectContains asserts a redirect whose location contains s.
func (r *Response) AssertRedirectContains(s string) *Response {
	r.t.Helper()
	if !r.isRedirect() {
		r.t.Errorf("Expected response status code [201, 301, 302, 303, 307, 308] but received %d.", r.Status())
		return r
	}
	if loc := r.Header().Get("Location"); !strings.Contains(loc, s) {
		r.t.Errorf("Redirect location [%s] does not contain [%s].", loc, s)
	}
	return r
}

// AssertRedirectBack asserts a redirect to the previous URL (the Referer
// sent with From).
func (r *Response) AssertRedirectBack() *Response {
	r.t.Helper()
	prev := r.request.Header.Get("Referer")
	if prev == "" {
		prev = "/"
	}
	return r.AssertRedirect(prev)
}

// AssertRedirectToRoute asserts a redirect to the named route.
func (r *Response) AssertRedirectToRoute(name string, params ...any) *Response {
	r.t.Helper()
	u, err := r.app.Router().URL().For(nil).Route(name, params...)
	if err != nil {
		r.t.Errorf("Route [%s] cannot be generated: %v", name, err)
		return r
	}
	return r.AssertRedirect(u)
}

// AssertRedirectToSignedRoute asserts a redirect to a valid signed URL of
// the named route, or to any valid signed URL when name is empty.
func (r *Response) AssertRedirectToSignedRoute(name string, params ...any) *Response {
	r.t.Helper()
	r.AssertRedirect()
	loc := r.Header().Get("Location")
	if name != "" {
		u, err := r.app.Router().URL().For(nil).Route(name, params...)
		if err != nil {
			r.t.Errorf("Route [%s] cannot be generated: %v", name, err)
			return r
		}
		base, _, _ := strings.Cut(loc, "?")
		want, _, _ := strings.Cut(u, "?")
		if r.normalizeURL(base) != r.normalizeURL(want) {
			r.t.Errorf("Failed asserting that [%s] matches the route [%s] (%s).", loc, name, want)
			return r
		}
	}
	req := httptest.NewRequest(stdhttp.MethodGet, r.normalizeURL(loc), nil)
	if !r.app.signatureValid(req) {
		r.t.Errorf("The response is not a redirect to a signed route.")
	}
	return r
}

// AssertLocation asserts the Location header matches uri.
func (r *Response) AssertLocation(uri string) *Response {
	r.t.Helper()
	got := r.normalizeURL(r.Header().Get("Location"))
	if want := r.normalizeURL(uri); got != want {
		r.t.Errorf("Failed asserting that two strings are equal.\n-%s\n+%s", want, got)
	}
	return r
}

// AssertHeader asserts the header is present, with value when given.
func (r *Response) AssertHeader(name string, value ...string) *Response {
	r.t.Helper()
	vs, ok := r.Header()[stdhttp.CanonicalHeaderKey(name)]
	if !ok {
		r.t.Errorf("Header [%s] not present on response.", name)
		return r
	}
	if len(value) > 0 && (len(vs) == 0 || vs[0] != value[0]) {
		got := ""
		if len(vs) > 0 {
			got = vs[0]
		}
		r.t.Errorf("Header [%s] was found, but value [%s] does not match [%s].", name, got, value[0])
	}
	return r
}

// AssertHeaderContains asserts the header contains s.
func (r *Response) AssertHeaderContains(name, s string) *Response {
	r.t.Helper()
	vs, ok := r.Header()[stdhttp.CanonicalHeaderKey(name)]
	if !ok {
		r.t.Errorf("Header [%s] not present on response.", name)
		return r
	}
	if !strings.Contains(strings.Join(vs, ", "), s) {
		r.t.Errorf("Header [%s] was found, but [%s] does not contain [%s].", name, strings.Join(vs, ", "), s)
	}
	return r
}

// AssertHeaderMissing asserts the header is absent.
func (r *Response) AssertHeaderMissing(name string) *Response {
	r.t.Helper()
	if _, ok := r.Header()[stdhttp.CanonicalHeaderKey(name)]; ok {
		r.t.Errorf("Unexpected header [%s] is present on response.", name)
	}
	return r
}

// AssertDownload asserts the response is a download (an attachment
// Content-Disposition), named filename when given.
func (r *Response) AssertDownload(filename ...string) *Response {
	r.t.Helper()
	cd := r.Header().Get("Content-Disposition")
	disp, params, err := mime.ParseMediaType(cd)
	if cd == "" || err != nil || disp != "attachment" {
		r.t.Errorf("Response does not offer a file download.")
		return r
	}
	if len(filename) > 0 {
		name := params["filename"]
		if name != filename[0] {
			r.t.Errorf("Expected file [%s] is not present in Content-Disposition header (got [%s]).", filename[0], name)
		}
	}
	return r
}

func (r *Response) cookie(name string) *stdhttp.Cookie {
	var found *stdhttp.Cookie
	for _, c := range r.Cookies() {
		if c.Name == name {
			found = c
		}
	}
	return found
}

// CookieValue returns the value of a cookie the response set, decrypted
// when decrypt is true and the app encrypts cookies.
func (r *Response) CookieValue(name string, decrypt bool) (string, bool) {
	c := r.cookie(name)
	if c == nil {
		return "", false
	}
	if decrypt {
		if v, ok := decryptCookie(r.app.encrypter(), name, c.Value); ok {
			return v, true
		}
	}
	return c.Value, true
}

// AssertPlainCookie asserts the response set an unencrypted cookie, with
// value when given.
func (r *Response) AssertPlainCookie(name string, value ...string) *Response {
	r.t.Helper()
	return r.assertCookie(name, value, false)
}

// AssertCookie asserts the response set the cookie, with value (after
// decryption) when given.
func (r *Response) AssertCookie(name string, value ...string) *Response {
	r.t.Helper()
	return r.assertCookie(name, value, true)
}

func (r *Response) assertCookie(name string, value []string, decrypt bool) *Response {
	r.t.Helper()
	v, ok := r.CookieValue(name, decrypt)
	if !ok {
		r.t.Errorf("Cookie [%s] not present on response.", name)
		return r
	}
	if len(value) > 0 && v != value[0] {
		r.t.Errorf("Cookie [%s] was found, but value [%s] does not match [%s].", name, v, value[0])
	}
	return r
}

func (r *Response) cookieExpired(c *stdhttp.Cookie) bool {
	if c.MaxAge < 0 {
		return true
	}
	return !c.Expires.IsZero() && c.Expires.Before(r.app.Clock().Now())
}

// AssertCookieExpired asserts the response set the cookie as expired.
func (r *Response) AssertCookieExpired(name string) *Response {
	r.t.Helper()
	c := r.cookie(name)
	if c == nil {
		r.t.Errorf("Cookie [%s] not present on response.", name)
		return r
	}
	if !r.cookieExpired(c) {
		r.t.Errorf("Cookie [%s] is not expired, it expires at [%s].", name, c.Expires.Format(time.RFC1123))
	}
	return r
}

// AssertCookieNotExpired asserts the response set the cookie unexpired.
func (r *Response) AssertCookieNotExpired(name string) *Response {
	r.t.Helper()
	c := r.cookie(name)
	if c == nil {
		r.t.Errorf("Cookie [%s] not present on response.", name)
		return r
	}
	if r.cookieExpired(c) {
		r.t.Errorf("Cookie [%s] is expired, it expired at [%s].", name, c.Expires.Format(time.RFC1123))
	}
	return r
}

// AssertCookieMissing asserts the response did not set the cookie.
func (r *Response) AssertCookieMissing(name string) *Response {
	r.t.Helper()
	if r.cookie(name) != nil {
		r.t.Errorf("Cookie [%s] is present on response.", name)
	}
	return r
}

// AssertContent asserts the body equals s.
func (r *Response) AssertContent(s string) *Response {
	r.t.Helper()
	if string(r.body) != s {
		r.t.Errorf("Failed asserting that two strings are identical.\n-%s\n+%s", s, r.body)
	}
	return r
}

// streamed reports whether the handler flushed the response while
// writing it, as streamed responses do.
func (r *Response) streamed() bool { return r.rec.Flushed }

// AssertStreamed asserts the response was streamed.
func (r *Response) AssertStreamed() *Response {
	r.t.Helper()
	if !r.streamed() {
		r.t.Errorf("Expected the response to be streamed, but it wasn't.")
	}
	return r
}

// AssertNotStreamed asserts the response was not streamed.
func (r *Response) AssertNotStreamed() *Response {
	r.t.Helper()
	if r.streamed() {
		r.t.Errorf("Response was unexpectedly streamed.")
	}
	return r
}

// AssertStreamedContent asserts the streamed body equals s.
func (r *Response) AssertStreamedContent(s string) *Response {
	r.t.Helper()
	r.AssertStreamed()
	return r.AssertContent(s)
}

// AssertStreamedJSONContent asserts the streamed body is JSON equal to v.
func (r *Response) AssertStreamedJSONContent(v any) *Response {
	r.t.Helper()
	r.AssertStreamed()
	r.jsonString().AssertExact(r.t, v)
	return r
}

func escape(s string) string { return katana.EscapeString(s) }

func (r *Response) see(values []string, esc, text, want bool) *Response {
	r.t.Helper()
	content := string(r.body)
	if text {
		content = str.StripTags(content)
	}
	for _, v := range values {
		if esc {
			v = escape(v)
		}
		if strings.Contains(content, v) != want {
			if want {
				r.t.Errorf("Failed asserting that the response contains [%s].", v)
			} else {
				r.t.Errorf("Failed asserting that the response does not contain [%s].", v)
			}
		}
	}
	return r
}

func (r *Response) seeInOrder(values []string, esc, text bool) *Response {
	r.t.Helper()
	content := string(r.body)
	if text {
		content = str.StripTags(content)
	}
	pos := 0
	for _, v := range values {
		if esc {
			v = escape(v)
		}
		i := strings.Index(content[pos:], v)
		if i < 0 {
			r.t.Errorf("Failed asserting that the response contains %q in the given order.", values)
			return r
		}
		pos += i + len(v)
	}
	return r
}

// AssertSee asserts the body contains each value, HTML-escaped.
func (r *Response) AssertSee(values ...string) *Response {
	r.t.Helper()
	return r.see(values, true, false, true)
}

// AssertSeeHTML asserts the body contains each value as it is.
func (r *Response) AssertSeeHTML(values ...string) *Response {
	r.t.Helper()
	return r.see(values, false, false, true)
}

// AssertSeeInOrder asserts the body contains the values, escaped, in
// order.
func (r *Response) AssertSeeInOrder(values ...string) *Response {
	r.t.Helper()
	return r.seeInOrder(values, true, false)
}

// AssertSeeHTMLInOrder asserts the body contains the values in order.
func (r *Response) AssertSeeHTMLInOrder(values ...string) *Response {
	r.t.Helper()
	return r.seeInOrder(values, false, false)
}

// AssertSeeText asserts the body, with tags stripped, contains each value.
func (r *Response) AssertSeeText(values ...string) *Response {
	r.t.Helper()
	return r.see(values, true, true, true)
}

// AssertSeeTextInOrder is AssertSeeText for values in order.
func (r *Response) AssertSeeTextInOrder(values ...string) *Response {
	r.t.Helper()
	return r.seeInOrder(values, true, true)
}

// AssertDontSee asserts the body contains none of the values, escaped.
func (r *Response) AssertDontSee(values ...string) *Response {
	r.t.Helper()
	return r.see(values, true, false, false)
}

// AssertDontSeeHTML asserts the body contains none of the values.
func (r *Response) AssertDontSeeHTML(values ...string) *Response {
	r.t.Helper()
	return r.see(values, false, false, false)
}

// AssertDontSeeText asserts the stripped body contains none of the values.
func (r *Response) AssertDontSeeText(values ...string) *Response {
	r.t.Helper()
	return r.see(values, true, true, false)
}

// AssertJSON asserts the JSON body contains expected (a subset match), or
// equals it exactly when strict is true.
func (r *Response) AssertJSON(expected any, strict ...bool) *Response {
	r.t.Helper()
	if fn, ok := expected.(func(j *JSON)); ok {
		AssertJSONFluent(r.t, r.body, fn)
		return r
	}
	r.jsonString().AssertSubset(r.t, expected, len(strict) > 0 && strict[0])
	return r
}

// AssertJSONPath asserts the value at path equals expected, or satisfies
// it when expected is a func(v any) bool.
func (r *Response) AssertJSONPath(path string, expected any) *Response {
	r.t.Helper()
	r.jsonString().AssertPath(r.t, path, expected)
	return r
}

// AssertJSONPaths is AssertJSONPath for several paths.
func (r *Response) AssertJSONPaths(expected map[string]any) *Response {
	r.t.Helper()
	for _, p := range sortedAnyKeys(expected) {
		r.jsonString().AssertPath(r.t, p, expected[p])
	}
	return r
}

// AssertJSONPathCanonicalizing asserts the array at path holds expected
// in any order.
func (r *Response) AssertJSONPathCanonicalizing(path string, expected []any) *Response {
	r.t.Helper()
	r.jsonString().AssertPathCanonicalizing(r.t, path, expected)
	return r
}

// AssertJSONPathsCanonicalizing is AssertJSONPathCanonicalizing for
// several paths.
func (r *Response) AssertJSONPathsCanonicalizing(expected map[string][]any) *Response {
	r.t.Helper()
	keys := make([]string, 0, len(expected))
	for k := range expected {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, p := range keys {
		r.jsonString().AssertPathCanonicalizing(r.t, p, expected[p])
	}
	return r
}

// AssertExactJSON asserts the JSON body equals expected.
func (r *Response) AssertExactJSON(expected any) *Response {
	r.t.Helper()
	r.jsonString().AssertExact(r.t, expected)
	return r
}

// AssertSimilarJSON asserts the JSON body equals expected, ignoring the
// order of list items.
func (r *Response) AssertSimilarJSON(expected any) *Response {
	r.t.Helper()
	r.jsonString().AssertSimilar(r.t, expected)
	return r
}

// AssertJSONFragment asserts the JSON body contains the fragment
// somewhere.
func (r *Response) AssertJSONFragment(fragment any) *Response {
	r.t.Helper()
	r.jsonString().AssertFragment(r.t, fragment)
	return r
}

// AssertJSONFragments is AssertJSONFragment for several fragments.
func (r *Response) AssertJSONFragments(fragments ...any) *Response {
	r.t.Helper()
	for _, f := range fragments {
		r.jsonString().AssertFragment(r.t, f)
	}
	return r
}

// AssertJSONMissing asserts the JSON body does not contain the fragment.
func (r *Response) AssertJSONMissing(fragment any) *Response {
	r.t.Helper()
	r.jsonString().AssertMissing(r.t, fragment, false)
	return r
}

// AssertJSONMissingExact asserts the body does not contain the exact
// fragment.
func (r *Response) AssertJSONMissingExact(fragment any) *Response {
	r.t.Helper()
	r.jsonString().AssertMissing(r.t, fragment, true)
	return r
}

// AssertJSONMissingPath asserts the JSON body has nothing at path.
func (r *Response) AssertJSONMissingPath(path string) *Response {
	r.t.Helper()
	r.jsonString().AssertMissingPath(r.t, path)
	return r
}

// AssertJSONMissingPaths is AssertJSONMissingPath for several paths.
func (r *Response) AssertJSONMissingPaths(paths ...string) *Response {
	r.t.Helper()
	for _, p := range paths {
		r.jsonString().AssertMissingPath(r.t, p)
	}
	return r
}

// AssertJSONStructure asserts the JSON body has the structure: a []any of
// keys, with map[string]any entries for nested structures and "*" for
// every item of a list. With no structure it only asserts valid JSON.
func (r *Response) AssertJSONStructure(structure ...any) *Response {
	r.t.Helper()
	var s any
	if len(structure) > 0 {
		s = structure[0]
	}
	r.jsonString().AssertStructure(r.t, s, false)
	return r
}

// AssertExactJSONStructure is AssertJSONStructure that also fails on
// keys the structure does not list.
func (r *Response) AssertExactJSONStructure(structure ...any) *Response {
	r.t.Helper()
	var s any
	if len(structure) > 0 {
		s = structure[0]
	}
	r.jsonString().AssertStructure(r.t, s, true)
	return r
}

// AssertJSONCount asserts the JSON body (or the value at key) has count
// items.
func (r *Response) AssertJSONCount(count int, key ...string) *Response {
	r.t.Helper()
	k := ""
	if len(key) > 0 {
		k = key[0]
	}
	r.jsonString().AssertCount(r.t, count, k)
	return r
}

// AssertJSONIsArray asserts the JSON body (or the value at key) is a list.
func (r *Response) AssertJSONIsArray(key ...string) *Response {
	r.t.Helper()
	k := ""
	if len(key) > 0 {
		k = key[0]
	}
	r.jsonString().AssertIsArray(r.t, k)
	return r
}

// AssertJSONIsObject asserts the JSON body (or the value at key) is an
// object.
func (r *Response) AssertJSONIsObject(key ...string) *Response {
	r.t.Helper()
	k := ""
	if len(key) > 0 {
		k = key[0]
	}
	r.jsonString().AssertIsObject(r.t, k)
	return r
}

// validationErrors reads the validation errors under responseKey
// ("errors" by default) of a JSON body.
func (r *Response) validationErrors(responseKey string) (map[string][]string, bool) {
	v, ok := r.jsonString().Path(responseKey)
	if !ok {
		return nil, false
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, false
	}
	out := make(map[string][]string, len(m))
	for k, x := range m {
		switch msgs := x.(type) {
		case []any:
			for _, s := range msgs {
				out[k] = append(out[k], fmt.Sprint(s))
			}
		default:
			out[k] = []string{fmt.Sprint(msgs)}
		}
	}
	return out, true
}

// errorExpectations turns the keys or key => message(s) the source
// framework's validation assertions accept into one map. A key with no
// messages only has to be present.
func errorExpectations(errs any) map[string][]string {
	out := map[string][]string{}
	switch e := errs.(type) {
	case string:
		out[e] = nil
	case []string:
		for _, k := range e {
			out[k] = nil
		}
	case map[string]string:
		for k, m := range e {
			out[k] = []string{m}
		}
	case map[string][]string:
		for k, ms := range e {
			out[k] = ms
		}
	case map[string]any:
		for k, m := range e {
			switch x := m.(type) {
			case string:
				out[k] = []string{x}
			case []string:
				out[k] = x
			default:
				out[k] = []string{fmt.Sprint(x)}
			}
		}
	}
	return out
}

func sortedErrKeys(m map[string][]string) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	slices.Sort(ks)
	return ks
}

// AssertJSONValidationErrors asserts the JSON body has validation errors
// for the given keys: a string, []string, or a map of key to the message
// (or messages) each must contain. responseKey defaults to "errors".
func (r *Response) AssertJSONValidationErrors(errs any, responseKey ...string) *Response {
	r.t.Helper()
	key := "errors"
	if len(responseKey) > 0 {
		key = responseKey[0]
	}
	if len(r.body) == 0 {
		r.t.Errorf("Assertion of validation errors cannot be made on an empty response.")
		return r
	}
	got, ok := r.validationErrors(key)
	if !ok {
		r.t.Errorf("No validation errors were found in the response under [%s].", key)
		return r
	}
	want := errorExpectations(errs)
	for _, k := range sortedErrKeys(want) {
		msgs, present := got[k]
		if !present {
			r.t.Errorf("Failed to find a validation error in the response for key: '%s'\n\nResponse has the following JSON validation errors:\n%s", k, prettyErrors(got))
			continue
		}
		for _, m := range want[k] {
			if !slices.ContainsFunc(msgs, func(s string) bool { return strings.Contains(s, m) }) {
				r.t.Errorf("Failed to find a validation error for key and message: '%s' => '%s'\n\nResponse has the following JSON validation errors:\n%s", k, m, prettyErrors(got))
			}
		}
	}
	return r
}

// AssertOnlyJSONValidationErrors is AssertJSONValidationErrors that also
// fails on errors for other keys.
func (r *Response) AssertOnlyJSONValidationErrors(errs any, responseKey ...string) *Response {
	r.t.Helper()
	r.AssertJSONValidationErrors(errs, responseKey...)
	key := "errors"
	if len(responseKey) > 0 {
		key = responseKey[0]
	}
	got, _ := r.validationErrors(key)
	want := errorExpectations(errs)
	var unexpected []string
	for _, k := range sortedErrKeys(got) {
		if _, ok := want[k]; !ok {
			unexpected = append(unexpected, k)
		}
	}
	if len(unexpected) > 0 {
		r.t.Errorf("Response has unexpected validation errors: '%s'", strings.Join(unexpected, "', '"))
	}
	return r
}

// AssertJSONValidationErrorFor asserts a validation error for key.
func (r *Response) AssertJSONValidationErrorFor(key string, responseKey ...string) *Response {
	r.t.Helper()
	return r.AssertJSONValidationErrors(key, responseKey...)
}

// AssertJSONMissingValidationErrors asserts there are no validation
// errors for the keys, or none at all when no keys are given.
func (r *Response) AssertJSONMissingValidationErrors(keys any, responseKey ...string) *Response {
	r.t.Helper()
	if len(r.body) == 0 {
		return r
	}
	key := "errors"
	if len(responseKey) > 0 {
		key = responseKey[0]
	}
	if _, err := r.jsonString().Decoded(); err != nil {
		r.t.Errorf("Invalid JSON was returned from the route: %v", err)
		return r
	}
	got, ok := r.validationErrors(key)
	if !ok {
		return r
	}
	want := errorExpectations(keys)
	if keys == nil || len(want) == 0 {
		if len(got) > 0 {
			r.t.Errorf("Response has unexpected validation errors: '%s'", strings.Join(sortedErrKeys(got), "', '"))
		}
		return r
	}
	for _, k := range sortedErrKeys(want) {
		if _, present := got[k]; present {
			r.t.Errorf("Found unexpected validation error for key: '%s'", k)
		}
	}
	return r
}

func prettyErrors(m map[string][]string) string {
	b, _ := json.MarshalIndent(m, "", "    ")
	return string(b)
}

// lastView is the last view the request rendered.
func (r *Response) lastView() (renderedView, bool) {
	if len(r.views) == 0 {
		return renderedView{}, false
	}
	return r.views[len(r.views)-1], true
}

// Views returns the names of the views the request rendered, in order.
func (r *Response) Views() []string {
	out := make([]string, len(r.views))
	for i, v := range r.views {
		out[i] = v.name
	}
	return out
}

// ViewData returns the data passed to the rendered view, or the value
// under key when the data is a map.
func (r *Response) ViewData(key ...string) any {
	r.t.Helper()
	v, ok := r.lastView()
	if !ok {
		r.t.Errorf("The response is not a view.")
		return nil
	}
	if len(key) == 0 {
		return v.data
	}
	got, _ := viewValue(v.data, key[0])
	return got
}

// viewValue reads key (a dot path) from view data, through maps and,
// after a JSON round trip, structs.
func viewValue(data any, key string) (any, bool) {
	if m, ok := data.(map[string]any); ok {
		if v, ok := m[key]; ok {
			return v, true
		}
	}
	b, err := json.Marshal(data)
	if err != nil {
		return nil, false
	}
	return NewJSONString(b).Path(key)
}

// AssertViewIs asserts the request rendered the named view.
func (r *Response) AssertViewIs(name string) *Response {
	r.t.Helper()
	v, ok := r.lastView()
	if !ok {
		r.t.Errorf("The response is not a view.")
		return r
	}
	if v.name != name {
		r.t.Errorf("Failed asserting that the view is [%s] (it is [%s]).", name, v.name)
	}
	return r
}

// AssertViewHas asserts the view data has key, equal to value when given
// (or satisfying it when value is a func(v any) bool).
func (r *Response) AssertViewHas(key string, value ...any) *Response {
	r.t.Helper()
	v, ok := r.lastView()
	if !ok {
		r.t.Errorf("The response is not a view.")
		return r
	}
	got, present := viewValue(v.data, key)
	if !present {
		r.t.Errorf("Failed asserting that an array has the key '%s'.", key)
		return r
	}
	if len(value) == 0 {
		return r
	}
	if fn, ok := value[0].(func(v any) bool); ok {
		if !fn(got) {
			r.t.Errorf("Failed asserting that the view data [%s] passes the check.", key)
		}
		return r
	}
	if !sameValue(got, value[0]) {
		r.t.Errorf("Failed asserting that the view data [%s] %v equals %v.", key, got, value[0])
	}
	return r
}

// AssertViewHasAll is AssertViewHas for each key and value of expected.
func (r *Response) AssertViewHasAll(expected map[string]any) *Response {
	r.t.Helper()
	for _, k := range sortedAnyKeys(expected) {
		r.AssertViewHas(k, expected[k])
	}
	return r
}

// AssertViewMissing asserts the view data does not have key.
func (r *Response) AssertViewMissing(key string) *Response {
	r.t.Helper()
	v, ok := r.lastView()
	if !ok {
		r.t.Errorf("The response is not a view.")
		return r
	}
	if _, present := viewValue(v.data, key); present {
		r.t.Errorf("Failed asserting that an array does not have the key '%s'.", key)
	}
	return r
}

// sameValue compares values the way assertions compare JSON: through a
// JSON round trip, so an int matches a float64 of the same value.
func sameValue(a, b any) bool {
	ja, errA := json.Marshal(a)
	jb, errB := json.Marshal(b)
	if errA != nil || errB != nil {
		return false
	}
	var va, vb any
	if json.Unmarshal(ja, &va) != nil || json.Unmarshal(jb, &vb) != nil {
		return false
	}
	ca, _ := json.Marshal(va)
	cb, _ := json.Marshal(vb)
	return string(ca) == string(cb)
}

func tempDir(t TB) string {
	t.Helper()
	if td, ok := t.(interface{ TempDir() string }); ok {
		return td.TempDir()
	}
	dir, err := os.MkdirTemp("", "golara-test-*")
	if err != nil {
		t.Fatalf("testing: create a temporary directory: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}
