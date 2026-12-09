package client

import (
	"bytes"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	stdhttp "net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/samehelhawary/golara-framework/support/arr"
)

// Request is a sent request as fakes, assertions, BeforeSending callbacks
// and events see it.
type Request struct {
	raw   *stdhttp.Request
	body  []byte
	data  map[string]any
	parts []Part
}

func newRequest(r *stdhttp.Request) *Request {
	req := &Request{raw: r}
	switch {
	case r.GetBody != nil:
		if rc, err := r.GetBody(); err == nil {
			req.body, _ = io.ReadAll(rc)
			_ = rc.Close()
		}
	case r.Body != nil && r.Body != stdhttp.NoBody:
		b, _ := io.ReadAll(r.Body)
		_ = r.Body.Close()
		req.body = b
		r.Body = io.NopCloser(bytes.NewReader(b))
		r.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(b)), nil }
	}
	return req
}

// Raw returns the underlying net/http request. BeforeSending callbacks may
// change its headers.
func (r *Request) Raw() *stdhttp.Request { return r.raw }

// URL returns the full request URL.
func (r *Request) URL() string { return r.raw.URL.String() }

// Method returns the request method.
func (r *Request) Method() string { return r.raw.Method }

// Header returns the values of a request header.
func (r *Request) Header(name string) []string { return r.raw.Header.Values(name) }

// Headers returns the request headers.
func (r *Request) Headers() stdhttp.Header { return r.raw.Header }

// HasHeader reports whether the header is present and, when values are
// given, whether each of them is among its values.
func (r *Request) HasHeader(name string, values ...string) bool {
	got := r.raw.Header.Values(name)
	if len(got) == 0 {
		return false
	}
	for _, v := range values {
		if !slices.Contains(got, v) {
			return false
		}
	}
	return true
}

// HasHeaders reports whether every header has the given values.
func (r *Request) HasHeaders(headers map[string][]string) bool {
	for k, vs := range headers {
		if !r.HasHeader(k, vs...) {
			return false
		}
	}
	return true
}

// Body returns the request body.
func (r *Request) Body() string { return string(r.body) }

// IsJSON reports a JSON content type.
func (r *Request) IsJSON() bool { return strings.Contains(r.raw.Header.Get("Content-Type"), "json") }

// IsForm reports a URL-encoded form body.
func (r *Request) IsForm() bool {
	return strings.Contains(r.raw.Header.Get("Content-Type"), "application/x-www-form-urlencoded")
}

// IsMultipart reports a multipart body.
func (r *Request) IsMultipart() bool {
	return strings.Contains(r.raw.Header.Get("Content-Type"), "multipart")
}

// Data returns the request data: the query parameters of a request without
// a body, the decoded form or JSON body, or the multipart fields (name to
// contents). Form and query keys in bracket notation become nested maps.
func (r *Request) Data() map[string]any {
	if r.data != nil {
		return r.data
	}
	switch {
	case len(r.body) == 0:
		r.data = parseQuery(r.raw.URL.RawQuery)
	case r.IsMultipart():
		r.data = map[string]any{}
		for _, p := range r.multipartParts() {
			if p.Filename == "" {
				r.data[p.Name] = partString(p.Contents)
			}
		}
	case r.IsForm():
		r.data = parseQuery(string(r.body))
	case r.IsJSON():
		var v any
		_ = json.Unmarshal(r.body, &v)
		r.data = toMap(v)
	default:
		r.data = map[string]any{}
	}
	return r.data
}

// Get returns the request data at a dot path, the equivalent of reading
// $request['key'] in the source framework.
func (r *Request) Get(key string) any {
	v, _ := arr.Get(r.Data(), key)
	return v
}

// HasFile reports whether the multipart body has a part with the name and,
// when given, the contents and filename.
func (r *Request) HasFile(name string, contentsAndFilename ...string) bool {
	if !r.IsMultipart() {
		return false
	}
	for _, p := range r.multipartParts() {
		if p.Name != name {
			continue
		}
		if len(contentsAndFilename) > 0 && contentsAndFilename[0] != "" && partString(p.Contents) != contentsAndFilename[0] {
			continue
		}
		if len(contentsAndFilename) > 1 && contentsAndFilename[1] != "" && p.Filename != contentsAndFilename[1] {
			continue
		}
		return true
	}
	return false
}

// Parts returns the parsed multipart parts.
func (r *Request) Parts() []Part { return slices.Clone(r.multipartParts()) }

func (r *Request) multipartParts() []Part {
	if r.parts != nil || !r.IsMultipart() {
		return r.parts
	}
	r.parts = []Part{}
	_, params, err := mime.ParseMediaType(r.raw.Header.Get("Content-Type"))
	if err != nil {
		return r.parts
	}
	mr := multipart.NewReader(bytes.NewReader(r.body), params["boundary"])
	for {
		p, err := mr.NextPart()
		if err != nil {
			break
		}
		b, _ := io.ReadAll(p)
		h := map[string]string{}
		for k := range p.Header {
			if k != "Content-Disposition" {
				h[k] = p.Header.Get(k)
			}
		}
		r.parts = append(r.parts, Part{Name: p.FormName(), Contents: b, Filename: p.FileName(), Headers: h})
	}
	return r.parts
}

func partString(v any) string {
	switch c := v.(type) {
	case []byte:
		return string(c)
	case string:
		return c
	}
	return ""
}

// parseQuery decodes a query string like PHP's parse_str: "a[b]=1&l[]=x"
// gives {"a": {"b": "1"}, "l": ["x"]}.
func parseQuery(q string) map[string]any {
	out := map[string]any{}
	if q == "" {
		return out
	}
	for pair := range strings.SplitSeq(q, "&") {
		if pair == "" {
			continue
		}
		k, v, _ := strings.Cut(pair, "=")
		key, err := url.QueryUnescape(k)
		if err != nil {
			key = k
		}
		val, err := url.QueryUnescape(v)
		if err != nil {
			val = v
		}
		setBracket(out, key, val)
	}
	listify(out)
	return out
}

func setBracket(m map[string]any, key, val string) {
	open := strings.IndexByte(key, '[')
	if open <= 0 || !strings.HasSuffix(key, "]") {
		m[key] = val
		return
	}
	segs := []string{key[:open]}
	for rest := key[open:]; strings.HasPrefix(rest, "["); {
		end := strings.IndexByte(rest, ']')
		if end < 0 {
			break
		}
		segs = append(segs, rest[1:end])
		rest = rest[end+1:]
	}
	cur := m
	for i, seg := range segs {
		last := i == len(segs)-1
		if seg == "" { // "l[]" appends
			seg = strconv.Itoa(len(cur))
		}
		if last {
			cur[seg] = val
			break
		}
		next, ok := cur[seg].(map[string]any)
		if !ok {
			next = map[string]any{}
			cur[seg] = next
		}
		cur = next
	}
}

// listify turns maps whose keys are 0..n-1 into lists, as PHP arrays read.
func listify(m map[string]any) {
	for k, v := range m {
		sub, ok := v.(map[string]any)
		if !ok {
			continue
		}
		listify(sub)
		if l, ok := asList(sub); ok {
			m[k] = l
		}
	}
}

func asList(m map[string]any) ([]any, bool) {
	l := make([]any, len(m))
	for k, v := range m {
		i, err := strconv.Atoi(k)
		if err != nil || i < 0 || i >= len(m) {
			return nil, false
		}
		l[i] = v
	}
	return l, true
}

func toMap(v any) map[string]any {
	switch t := v.(type) {
	case map[string]any:
		return t
	case []any:
		m := make(map[string]any, len(t))
		for i, e := range t {
			m[strconv.Itoa(i)] = e
		}
		return m
	}
	return map[string]any{}
}
