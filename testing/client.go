package testing

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	stdhttp "net/http"
	"net/http/httptest"
	"net/textproto"
	"net/url"
	"os"
	"slices"
	"sort"
	"strings"

	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/crypt"
	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/internal/httpkit"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

// httpKit is package http's request plumbing (internal/httpkit).
var httpKit = httpkit.Load[*http.Ctx, http.RouteInfo, http.Session]()

// clientState is what the source framework's MakesHttpRequests keeps
// between requests in one test.
type clientState struct {
	acting            []actingUser // ActingAs users; the last guard is the default
	actingInstalled   bool
	headers           map[string]string
	cookies           map[string]string // encrypted when sent
	plainCookies      map[string]string
	jar               map[string]*stdhttp.Cookie // cookies the app set
	followRedirects   bool
	encryptCookies    bool
	withCredentials   bool
	server            map[string]string
	ctxFns            []func(context.Context) context.Context
	beforeEachRequest []func(r *stdhttp.Request)
	sessionSeed       map[string]any // stored in the next session started
	sessionFlush      bool           // flush the next session started
	lastSession       map[string]any // the session after the last request
}

func (s *clientState) reset() {
	s.headers = map[string]string{}
	s.cookies = map[string]string{}
	s.plainCookies = map[string]string{}
	s.jar = map[string]*stdhttp.Cookie{}
	s.server = map[string]string{}
	s.encryptCookies = true
}

// WithHeaders adds headers sent with every later request.
func (a *App) WithHeaders(h map[string]string) *App {
	for k, v := range h {
		a.client.headers[k] = v
	}
	return a
}

// WithHeader adds one header sent with every later request.
func (a *App) WithHeader(name, value string) *App {
	a.client.headers[name] = value
	return a
}

// WithoutHeader stops sending a header set with WithHeader.
func (a *App) WithoutHeader(name string) *App {
	delete(a.client.headers, name)
	return a
}

// WithoutHeaders stops sending the named headers.
func (a *App) WithoutHeaders(names ...string) *App {
	for _, n := range names {
		delete(a.client.headers, n)
	}
	return a
}

// FlushHeaders forgets every header set with WithHeader(s).
func (a *App) FlushHeaders() *App {
	a.client.headers = map[string]string{}
	return a
}

// WithToken sends an Authorization header with the token; the type is
// "Bearer" unless given.
func (a *App) WithToken(token string, typ ...string) *App {
	t := "Bearer"
	if len(typ) > 0 {
		t = typ[0]
	}
	return a.WithHeader("Authorization", t+" "+token)
}

// WithBasicAuth sends HTTP basic credentials.
func (a *App) WithBasicAuth(user, password string) *App {
	return a.WithToken(base64.StdEncoding.EncodeToString([]byte(user+":"+password)), "Basic")
}

// WithoutToken stops sending the Authorization header.
func (a *App) WithoutToken() *App { return a.WithoutHeader("Authorization") }

// WithServerVariables sets request properties the source framework reads
// from $_SERVER: REMOTE_ADDR, HTTP_HOST (or SERVER_NAME), HTTPS, and
// HTTP_* headers.
func (a *App) WithServerVariables(vars map[string]string) *App {
	for k, v := range vars {
		a.client.server[k] = v
	}
	return a
}

// WithCookie sends a cookie with every later request. Like the source
// framework, it is encrypted for the EncryptCookies middleware when the
// app has a key, unless WithoutCookieEncryption is in effect.
func (a *App) WithCookie(name, value string) *App {
	a.client.cookies[name] = value
	return a
}

// WithCookies is WithCookie for several cookies.
func (a *App) WithCookies(cookies map[string]string) *App {
	for k, v := range cookies {
		a.client.cookies[k] = v
	}
	return a
}

// WithUnencryptedCookie sends a cookie as plain text.
func (a *App) WithUnencryptedCookie(name, value string) *App {
	a.client.plainCookies[name] = value
	return a
}

// WithUnencryptedCookies is WithUnencryptedCookie for several cookies.
func (a *App) WithUnencryptedCookies(cookies map[string]string) *App {
	for k, v := range cookies {
		a.client.plainCookies[k] = v
	}
	return a
}

// WithoutCookieEncryption sends the cookies given to WithCookie as plain
// text (the source framework's disableCookieEncryption).
func (a *App) WithoutCookieEncryption() *App {
	a.client.encryptCookies = false
	return a
}

// WithCookieEncryption undoes WithoutCookieEncryption.
func (a *App) WithCookieEncryption() *App {
	a.client.encryptCookies = true
	return a
}

// WithCredentials makes JSON requests send cookies, as the source
// framework's withCredentials does. Other requests always send them.
func (a *App) WithCredentials() *App {
	a.client.withCredentials = true
	return a
}

// FollowingRedirects makes later requests follow redirects; the returned
// Response is the last one in the chain.
func (a *App) FollowingRedirects() *App {
	a.client.followRedirects = true
	return a
}

// From sets the Referer header and the session's previous URL, so
// redirect()->back() in the app returns to uri.
func (a *App) From(uri string) *App {
	u := a.absoluteURL(uri)
	a.client.headers["Referer"] = u
	return a
}

// WithContext adds fn to the functions that decorate each request's
// context, for request-scoped values the app reads from ctx.
func (a *App) WithContext(fn func(ctx context.Context) context.Context) *App {
	a.client.ctxFns = append(a.client.ctxFns, fn)
	return a
}

// BeforeEachRequest runs fn on every request before the app handles it.
func (a *App) BeforeEachRequest(fn func(r *stdhttp.Request)) *App {
	a.client.beforeEachRequest = append(a.client.beforeEachRequest, fn)
	return a
}

// Get sends a GET request.
func (a *App) Get(uri string, headers ...map[string]string) *Response {
	a.t.Helper()
	return a.Call(stdhttp.MethodGet, uri, nil, mergeHeaders(headers))
}

// GetJSON sends a GET request that accepts JSON.
func (a *App) GetJSON(uri string, headers ...map[string]string) *Response {
	a.t.Helper()
	return a.JSON(stdhttp.MethodGet, uri, nil, mergeHeaders(headers))
}

// Post sends a POST request. data is form data: url.Values, a
// map[string]any (nested maps and slices use bracket keys) or a map with
// *File values, which makes it a multipart upload.
func (a *App) Post(uri string, data any, headers ...map[string]string) *Response {
	a.t.Helper()
	return a.Call(stdhttp.MethodPost, uri, data, mergeHeaders(headers))
}

// PostJSON sends data as a JSON POST request.
func (a *App) PostJSON(uri string, data any, headers ...map[string]string) *Response {
	a.t.Helper()
	return a.JSON(stdhttp.MethodPost, uri, data, mergeHeaders(headers))
}

// Put sends a PUT request with form data.
func (a *App) Put(uri string, data any, headers ...map[string]string) *Response {
	a.t.Helper()
	return a.Call(stdhttp.MethodPut, uri, data, mergeHeaders(headers))
}

// PutJSON sends data as a JSON PUT request.
func (a *App) PutJSON(uri string, data any, headers ...map[string]string) *Response {
	a.t.Helper()
	return a.JSON(stdhttp.MethodPut, uri, data, mergeHeaders(headers))
}

// Patch sends a PATCH request with form data.
func (a *App) Patch(uri string, data any, headers ...map[string]string) *Response {
	a.t.Helper()
	return a.Call(stdhttp.MethodPatch, uri, data, mergeHeaders(headers))
}

// PatchJSON sends data as a JSON PATCH request.
func (a *App) PatchJSON(uri string, data any, headers ...map[string]string) *Response {
	a.t.Helper()
	return a.JSON(stdhttp.MethodPatch, uri, data, mergeHeaders(headers))
}

// Delete sends a DELETE request with form data.
func (a *App) Delete(uri string, data any, headers ...map[string]string) *Response {
	a.t.Helper()
	return a.Call(stdhttp.MethodDelete, uri, data, mergeHeaders(headers))
}

// DeleteJSON sends data as a JSON DELETE request.
func (a *App) DeleteJSON(uri string, data any, headers ...map[string]string) *Response {
	a.t.Helper()
	return a.JSON(stdhttp.MethodDelete, uri, data, mergeHeaders(headers))
}

// Options sends an OPTIONS request.
func (a *App) Options(uri string, data any, headers ...map[string]string) *Response {
	a.t.Helper()
	return a.Call(stdhttp.MethodOptions, uri, data, mergeHeaders(headers))
}

// OptionsJSON sends data as a JSON OPTIONS request.
func (a *App) OptionsJSON(uri string, data any, headers ...map[string]string) *Response {
	a.t.Helper()
	return a.JSON(stdhttp.MethodOptions, uri, data, mergeHeaders(headers))
}

// Head sends a HEAD request.
func (a *App) Head(uri string, headers ...map[string]string) *Response {
	a.t.Helper()
	return a.Call(stdhttp.MethodHead, uri, nil, mergeHeaders(headers))
}

// JSON sends data encoded as JSON with Accept and Content-Type set to
// application/json. A []byte or json.RawMessage is sent as it is.
func (a *App) JSON(method, uri string, data any, headers map[string]string) *Response {
	a.t.Helper()
	var body []byte
	switch d := data.(type) {
	case nil:
		body = nil
	case []byte:
		body = d
	case json.RawMessage:
		body = d
	default:
		var err error
		if body, err = json.Marshal(d); err != nil {
			a.t.Fatalf("testing: encode the JSON body: %v", err)
			return nil
		}
	}
	h := map[string]string{
		"Content-Type": "application/json",
		"Accept":       "application/json",
	}
	if body == nil {
		h["Content-Length"] = "0"
	}
	for k, v := range headers {
		h[k] = v
	}
	return a.send(method, uri, body, h, a.client.withCredentials)
}

// Call sends a request with form data (see Post) and extra headers.
func (a *App) Call(method, uri string, data any, headers map[string]string) *Response {
	a.t.Helper()
	h := map[string]string{}
	for k, v := range headers {
		h[k] = v
	}
	var body []byte
	if data != nil {
		if method == stdhttp.MethodGet || method == stdhttp.MethodHead {
			q, err := formValues(data)
			if err != nil {
				a.t.Fatalf("testing: encode the query: %v", err)
				return nil
			}
			if enc := q.Encode(); enc != "" {
				if strings.Contains(uri, "?") {
					uri += "&" + enc
				} else {
					uri += "?" + enc
				}
			}
		} else {
			b, ct, err := encodeForm(data)
			if err != nil {
				a.t.Fatalf("testing: encode the form: %v", err)
				return nil
			}
			body = b
			if _, ok := h["Content-Type"]; !ok {
				h["Content-Type"] = ct
			}
		}
	}
	return a.send(method, uri, body, h, true)
}

func mergeHeaders(hs []map[string]string) map[string]string {
	if len(hs) == 0 {
		return nil
	}
	out := map[string]string{}
	for _, h := range hs {
		for k, v := range h {
			out[k] = v
		}
	}
	return out
}

// appURL is the configured application URL, the base of relative URIs.
func (a *App) appURL() string {
	u := config.Get[string](a.Config(), "app.url")
	if u == "" {
		u = "http://localhost"
	}
	return strings.TrimRight(u, "/")
}

func (a *App) absoluteURL(uri string) string {
	if strings.HasPrefix(uri, "http://") || strings.HasPrefix(uri, "https://") {
		return uri
	}
	return a.appURL() + "/" + strings.TrimLeft(uri, "/")
}

func (a *App) send(method, uri string, body []byte, headers map[string]string, withCookies bool) *Response {
	a.t.Helper()
	resp := a.do(method, a.absoluteURL(uri), body, headers, withCookies)
	if resp == nil {
		return nil
	}
	for hops := 0; a.client.followRedirects && resp.isRedirect(); hops++ {
		if hops >= 10 {
			a.t.Fatalf("testing: more than 10 redirects starting at %s", uri)
			return resp
		}
		loc := resp.Header().Get("Location")
		next, err := url.Parse(resp.request.URL.String())
		if err == nil {
			var ref *url.URL
			if ref, err = url.Parse(loc); err == nil {
				loc = next.ResolveReference(ref).String()
			}
		}
		m := stdhttp.MethodGet
		var b []byte
		h := map[string]string{}
		if resp.Status() == stdhttp.StatusTemporaryRedirect || resp.Status() == stdhttp.StatusPermanentRedirect {
			m, b, h = method, body, headers
		}
		prev := resp
		resp = a.do(m, loc, b, h, withCookies)
		if resp == nil {
			return prev
		}
		resp.redirects = append(append(resp.redirects, prev.redirects...), prev)
		prev.redirects = nil
	}
	return resp
}

func (a *App) do(method, target string, body []byte, headers map[string]string, withCookies bool) *Response {
	a.t.Helper()
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req := httptest.NewRequestWithContext(a.requestContext(), method, target, rd)
	for k, v := range a.client.headers {
		req.Header.Set(k, v)
	}
	for k, v := range headers {
		if strings.EqualFold(k, "Content-Length") {
			continue
		}
		req.Header.Set(k, v)
	}
	a.applyServerVariables(req)
	if withCookies {
		a.addCookies(req)
	}

	rec := &Response{t: a.t, app: a, request: req}
	ctx := http.WithViewObserver(req.Context(), func(name string, data any) {
		rec.views = append(rec.views, renderedView{name: name, data: data})
	})
	ctx = errors.WithRenderHook(ctx, func(err error) { rec.err = err })
	ctx = a.sessionHooks(ctx, rec)
	req = req.WithContext(ctx)
	rec.request = req
	for _, fn := range a.client.beforeEachRequest {
		fn(req)
	}

	w := httptest.NewRecorder()
	a.Handler().ServeHTTP(w, req)
	rec.rec = w
	rec.body = w.Body.Bytes()
	if method == stdhttp.MethodHead {
		rec.body = nil // a server sends no body for HEAD
	}
	a.storeCookies(w.Result().Cookies())
	a.afterSession(ctx, rec)
	return rec
}

func (a *App) requestContext() context.Context {
	// The application clock reads the fake clock in config app.timezone.
	ctx := chrono.WithClock(context.Background(), a.App.Clock())
	for _, fn := range a.client.ctxFns {
		ctx = fn(ctx)
	}
	return ctx
}

func (a *App) applyServerVariables(req *stdhttp.Request) {
	for k, v := range a.client.server {
		switch {
		case k == "REMOTE_ADDR":
			req.RemoteAddr = v
		case k == "HTTP_HOST" || k == "SERVER_NAME":
			req.Host = v
			req.URL.Host = v
		case k == "HTTPS":
			if v == "on" || v == "1" {
				req.URL.Scheme = "https"
				req.TLS = httptestTLS()
			}
		case strings.HasPrefix(k, "HTTP_"):
			name := textproto.CanonicalMIMEHeaderKey(strings.ReplaceAll(strings.TrimPrefix(k, "HTTP_"), "_", "-"))
			req.Header.Set(name, v)
		}
	}
}

// encrypter returns the app's cookie encrypter, or nil when the app has
// no key.
func (a *App) encrypter() *crypt.Encrypter {
	enc, err := a.Encrypter()
	if err != nil {
		return nil
	}
	return enc
}

func (a *App) addCookies(req *stdhttp.Request) {
	names := make([]string, 0, len(a.client.jar))
	for n := range a.client.jar {
		names = append(names, n)
	}
	sort.Strings(names)
	sent := map[string]bool{}
	for _, n := range names {
		if _, ok := a.client.cookies[n]; ok {
			continue
		}
		if _, ok := a.client.plainCookies[n]; ok {
			continue
		}
		req.AddCookie(&stdhttp.Cookie{Name: n, Value: a.client.jar[n].Value})
		sent[n] = true
	}
	enc := a.encrypter()
	for _, n := range sortedKeys(a.client.cookies) {
		v := a.client.cookies[n]
		if a.client.encryptCookies && enc != nil {
			v = encryptCookie(enc, n, v)
		}
		req.AddCookie(&stdhttp.Cookie{Name: n, Value: v})
	}
	for _, n := range sortedKeys(a.client.plainCookies) {
		req.AddCookie(&stdhttp.Cookie{Name: n, Value: a.client.plainCookies[n]})
	}
}

func sortedKeys(m map[string]string) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	slices.Sort(ks)
	return ks
}

// encryptCookie encrypts a cookie value as the EncryptCookies middleware
// expects it.
func encryptCookie(enc *crypt.Encrypter, name, value string) string {
	v, err := enc.EncryptString(crypt.CookiePrefix(name, enc.Key()) + value)
	if err != nil {
		return value
	}
	return url.QueryEscape(v)
}

// decryptCookie reverses encryptCookie, reporting false when raw is not
// an encrypted cookie value for name.
func decryptCookie(enc *crypt.Encrypter, name, raw string) (string, bool) {
	if enc == nil {
		return "", false
	}
	if u, err := url.QueryUnescape(raw); err == nil {
		raw = u
	}
	plain, err := enc.DecryptString(raw)
	if err != nil {
		return "", false
	}
	return crypt.ValidateCookiePrefix(name, plain, enc.AllKeys())
}

func (a *App) storeCookies(cookies []*stdhttp.Cookie) {
	for _, c := range cookies {
		if c.MaxAge < 0 || (!c.Expires.IsZero() && !c.Expires.After(a.clock.Now())) {
			delete(a.client.jar, c.Name)
			continue
		}
		a.client.jar[c.Name] = c
	}
}

// Cookie returns the value of a cookie the app set during this test, as
// the client would send it back (encrypted when the app encrypts it).
func (a *App) Cookie(name string) (string, bool) {
	c, ok := a.client.jar[name]
	if !ok {
		return "", false
	}
	return c.Value, true
}

// FlushCookies forgets the cookies the app set and those given to
// WithCookie, as a new browser would.
func (a *App) FlushCookies() *App {
	a.client.jar = map[string]*stdhttp.Cookie{}
	a.client.cookies = map[string]string{}
	a.client.plainCookies = map[string]string{}
	return a
}

// File is a fake uploaded file for multipart requests (the source
// framework's UploadedFile::fake()).
type File struct {
	Name        string
	ContentType string
	Content     []byte
}

// FakeFile returns an uploaded file with the given content; the content
// type is guessed from the content when contentType is empty.
func FakeFile(name string, content []byte, contentType ...string) *File {
	f := &File{Name: name, Content: content}
	if len(contentType) > 0 {
		f.ContentType = contentType[0]
	}
	if f.ContentType == "" {
		f.ContentType = stdhttp.DetectContentType(content)
	}
	return f
}

// FakeFileSized returns an uploaded file of size kilobytes of zero bytes.
func FakeFileSized(name string, kilobytes int, contentType ...string) *File {
	return FakeFile(name, make([]byte, kilobytes*1024), contentType...)
}

// FileFromPath returns an uploaded file with the content of path.
func FileFromPath(t TB, path string, name ...string) *File {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("testing: read %s: %v", path, err)
		return nil
	}
	n := path[strings.LastIndexAny(path, `/\`)+1:]
	if len(name) > 0 {
		n = name[0]
	}
	return FakeFile(n, b)
}

// formValues flattens data into form values with the bracket keys PHP
// and the http package's input parser use (tags[]=a, user[name]=x).
func formValues(data any) (url.Values, error) {
	switch d := data.(type) {
	case url.Values:
		return d, nil
	case map[string]string:
		v := url.Values{}
		for k, s := range d {
			v.Set(k, s)
		}
		return v, nil
	case map[string]any:
		v := url.Values{}
		flatten(v, "", d)
		return v, nil
	default:
		// Structs and other values go through JSON to a map.
		b, err := json.Marshal(d)
		if err != nil {
			return nil, err
		}
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			return nil, fmt.Errorf("form data must encode to a JSON object: %w", err)
		}
		v := url.Values{}
		flatten(v, "", m)
		return v, nil
	}
}

func flatten(out url.Values, prefix string, v any) {
	key := func(k string) string {
		if prefix == "" {
			return k
		}
		return prefix + "[" + k + "]"
	}
	switch x := v.(type) {
	case map[string]any:
		for _, k := range sortedAnyKeys(x) {
			flatten(out, key(k), x[k])
		}
	case []any:
		for i, e := range x {
			flatten(out, prefix+"["+fmt.Sprint(i)+"]", e)
		}
	case []string:
		for _, e := range x {
			out.Add(prefix+"[]", e)
		}
	case nil:
		out.Add(prefix, "")
	case bool:
		if x {
			out.Add(prefix, "1")
		} else {
			out.Add(prefix, "0")
		}
	default:
		out.Add(prefix, fmt.Sprint(x))
	}
}

func sortedAnyKeys(m map[string]any) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	slices.Sort(ks)
	return ks
}

// encodeForm encodes data as application/x-www-form-urlencoded, or as
// multipart/form-data when it holds *File values.
func encodeForm(data any) ([]byte, string, error) {
	if m, ok := data.(map[string]any); ok && hasFiles(m) {
		return encodeMultipart(m)
	}
	v, err := formValues(data)
	if err != nil {
		return nil, "", err
	}
	return []byte(v.Encode()), "application/x-www-form-urlencoded", nil
}

func hasFiles(m map[string]any) bool {
	for _, v := range m {
		switch x := v.(type) {
		case *File, []*File:
			return true
		case map[string]any:
			if hasFiles(x) {
				return true
			}
		}
	}
	return false
}

func encodeMultipart(m map[string]any) ([]byte, string, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	var walk func(prefix string, v any) error
	walk = func(prefix string, v any) error {
		switch x := v.(type) {
		case *File:
			return writeFile(w, prefix, x)
		case []*File:
			for _, f := range x {
				if err := writeFile(w, prefix+"[]", f); err != nil {
					return err
				}
			}
			return nil
		case map[string]any:
			for _, k := range sortedAnyKeys(x) {
				name := k
				if prefix != "" {
					name = prefix + "[" + k + "]"
				}
				if err := walk(name, x[k]); err != nil {
					return err
				}
			}
			return nil
		default:
			vals := url.Values{}
			flatten(vals, prefix, x)
			for _, k := range sortedKeysValues(vals) {
				for _, s := range vals[k] {
					if err := w.WriteField(k, s); err != nil {
						return err
					}
				}
			}
			return nil
		}
	}
	if err := walk("", m); err != nil {
		return nil, "", err
	}
	if err := w.Close(); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), w.FormDataContentType(), nil
}

func sortedKeysValues(v url.Values) []string {
	ks := make([]string, 0, len(v))
	for k := range v {
		ks = append(ks, k)
	}
	slices.Sort(ks)
	return ks
}

func writeFile(w *multipart.Writer, field string, f *File) error {
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name=%q; filename=%q`, field, f.Name))
	h.Set("Content-Type", f.ContentType)
	part, err := w.CreatePart(h)
	if err != nil {
		return err
	}
	_, err = part.Write(f.Content)
	return err
}

// signatureValid reports whether req carries a valid URL signature.
func (a *App) signatureValid(req *stdhttp.Request) bool {
	c := httpKit.Acquire(httptest.NewRecorder(), req)
	defer httpKit.Release(c)
	return a.Router().URL().VerifySignature(c) == nil
}
