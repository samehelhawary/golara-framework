package http

import (
	"encoding/json"
	stderrors "errors"
	"io"
	"mime"
	"mime/multipart"
	stdhttp "net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/support/str"
)

// DefaultMaxBodyBytes is the largest request body the input parser reads,
// unless SetDefaultMaxBodyBytes changes it or a Ctx overrides it with
// SetMaxBodyBytes. A larger body produces a 413 error. It mirrors the
// post_max_size limit that the source framework's ValidatePostSize
// middleware enforces.
const DefaultMaxBodyBytes int64 = 8 << 20

// DefaultMaxMemory is how much of a multipart body is kept in memory,
// unless SetDefaultMaxMemory changes it. File parts beyond it spill to
// temporary files, which are removed when the Ctx is released.
const DefaultMaxMemory int64 = 32 << 20

var maxBodyBytes, maxMemory atomic.Int64

func init() {
	maxBodyBytes.Store(DefaultMaxBodyBytes)
	maxMemory.Store(DefaultMaxMemory)
}

// SetDefaultMaxBodyBytes sets the body limit of requests that do not set
// their own and returns the previous one. It is safe to call while
// requests are served; n <= 0 restores DefaultMaxBodyBytes.
func SetDefaultMaxBodyBytes(n int64) int64 {
	if n <= 0 {
		n = DefaultMaxBodyBytes
	}
	return maxBodyBytes.Swap(n)
}

// SetDefaultMaxMemory sets how much of a multipart body is kept in memory
// and returns the previous value. It is safe to call while requests are
// served; n <= 0 restores DefaultMaxMemory.
func SetDefaultMaxMemory(n int64) int64 {
	if n <= 0 {
		n = DefaultMaxMemory
	}
	return maxMemory.Swap(n)
}

// InputOptions controls how request input is normalized when it is parsed.
// They are the Golara form of the source framework's TrimStrings and
// ConvertEmptyStringsToNull middleware: instead of rewriting the input after
// parsing, the parser applies them while it builds the input.
type InputOptions struct {
	// Trim removes leading and trailing whitespace from every string value.
	Trim bool
	// TrimExcept lists dotted keys whose values are never trimmed, for
	// example "password".
	TrimExcept []string
	// EmptyToNil turns empty strings into nil.
	EmptyToNil bool
}

// ctxState holds lazily computed per-request state: parsed input, uploads,
// pending response settings and the hooks that middleware installs.
type ctxState struct {
	opts    InputOptions
	maxBody int64

	queryParsed bool
	query       map[string]any

	bodyParsed bool
	body       map[string]any
	raw        []byte
	jsonBody   bool
	jsonValue  any
	parseErr   error
	form       *multipart.Form

	status    int
	trusted   func(ip string) bool
	cookieDec func(name, raw string) (string, bool)
}

func (s *ctxState) reset() {
	if s.form != nil {
		_ = s.form.RemoveAll()
	}
	*s = ctxState{}
}

// SetInputOptions sets how input is normalized. Input that was already
// parsed is parsed again with the new options on next access.
func (c *Ctx) SetInputOptions(o InputOptions) {
	c.state.opts = o
	if c.state.queryParsed {
		c.state.queryParsed = false
		c.state.query = nil
	}
	if c.state.bodyParsed && c.state.parseErr == nil {
		// Re-apply the options to the already-read body without reading it again.
		c.reparseBody()
	}
}

// InputOptions returns the active input options.
func (c *Ctx) InputOptions() InputOptions { return c.state.opts }

// SetMaxBodyBytes overrides the default body limit for this request. It must
// be called before the input is first read.
func (c *Ctx) SetMaxBodyBytes(n int64) { c.state.maxBody = n }

func (c *Ctx) maxBody() int64 {
	if c.state.maxBody > 0 {
		return c.state.maxBody
	}
	return maxBodyBytes.Load()
}

// ParseInput reads and parses the request body now and returns any error:
// a 413 for an oversized body or a 400 for malformed JSON or form data.
// Input getters call it lazily and treat a failed parse as empty input, as
// the source framework does; call ParseInput when the error matters.
func (c *Ctx) ParseInput() error {
	c.ensureBody()
	return c.state.parseErr
}

func (c *Ctx) queryData() map[string]any {
	if !c.state.queryParsed {
		c.state.queryParsed = true
		c.state.query = nil
		if c.R.URL.RawQuery != "" {
			vals, err := url.ParseQuery(c.R.URL.RawQuery)
			if err == nil || len(vals) > 0 {
				c.state.query = c.normalize(decodeForm(vals))
			}
		}
	}
	return c.state.query
}

func (c *Ctx) ensureBody() {
	if c.state.bodyParsed {
		return
	}
	c.state.bodyParsed = true
	c.state.body = nil
	if c.R.Body == nil || c.R.Body == stdhttp.NoBody {
		return
	}

	ct := c.R.Header.Get("Content-Type")
	mediaType, _, _ := mime.ParseMediaType(ct)
	switch {
	case isJSONType(ct):
		c.readJSONBody()
	case mediaType == "multipart/form-data":
		c.R.Body = stdhttp.MaxBytesReader(c.W, c.R.Body, c.maxBody())
		if err := c.R.ParseMultipartForm(maxMemory.Load()); err != nil {
			c.state.parseErr = bodyError(err, "Malformed multipart form data.")
			return
		}
		c.state.form = c.R.MultipartForm
		if c.R.MultipartForm != nil {
			c.state.body = c.normalize(decodeForm(c.R.MultipartForm.Value))
		}
	case mediaType == "application/x-www-form-urlencoded":
		c.R.Body = stdhttp.MaxBytesReader(c.W, c.R.Body, c.maxBody())
		if err := c.parseFormBody(); err != nil {
			c.state.parseErr = bodyError(err, "Malformed form data.")
			return
		}
		c.state.body = c.normalize(decodeForm(c.R.PostForm))
	}
}

// parseFormBody parses a URL-encoded body into R.PostForm. net/http reads
// the body only for POST, PUT and PATCH; the source framework reads it for
// every method (a DELETE with form data, for one), so other methods are
// parsed here.
func (c *Ctx) parseFormBody() error {
	switch c.R.Method {
	case stdhttp.MethodPost, stdhttp.MethodPut, stdhttp.MethodPatch:
		return c.R.ParseForm()
	}
	raw, err := io.ReadAll(c.R.Body)
	if err != nil {
		return err
	}
	form, err := url.ParseQuery(string(raw))
	if err != nil {
		return err
	}
	c.R.PostForm = form
	return c.R.ParseForm() // R.Form: the body, then the query string
}

func (c *Ctx) readJSONBody() {
	raw, err := io.ReadAll(stdhttp.MaxBytesReader(c.W, c.R.Body, c.maxBody()))
	if err != nil {
		c.state.parseErr = bodyError(err, "Unable to read the request body.")
		return
	}
	c.state.raw = raw
	c.state.jsonBody = true
	if len(strings.TrimSpace(string(raw))) == 0 {
		return
	}
	if err := json.Unmarshal(raw, &c.state.jsonValue); err != nil {
		c.state.parseErr = errors.HTTP(stdhttp.StatusBadRequest, "Malformed JSON.").Wrap(err)
		c.state.jsonValue = nil
		return
	}
	c.reparseBody()
}

// reparseBody rebuilds the body map from the decoded JSON value, applying
// the current input options. Form bodies are rebuilt from the parsed form.
func (c *Ctx) reparseBody() {
	switch {
	case c.state.jsonBody:
		switch v := c.state.jsonValue.(type) {
		case map[string]any:
			c.state.body = c.normalize(cloneJSON(v).(map[string]any))
		case []any:
			m := make(map[string]any, len(v))
			for i, e := range v {
				m[strconv.Itoa(i)] = cloneJSON(e)
			}
			c.state.body = c.normalize(m)
		default:
			c.state.body = nil
		}
	case c.state.form != nil:
		c.state.body = c.normalize(decodeForm(c.state.form.Value))
	case c.R.PostForm != nil:
		c.state.body = c.normalize(decodeForm(c.R.PostForm))
	}
}

func bodyError(err error, msg string) error {
	var tooLarge *stdhttp.MaxBytesError
	if stderrors.As(err, &tooLarge) {
		return errors.HTTP(stdhttp.StatusRequestEntityTooLarge).Wrap(err)
	}
	return errors.HTTP(stdhttp.StatusBadRequest, msg).Wrap(err)
}

func isJSONType(contentType string) bool {
	contentType = strings.ToLower(contentType)
	return strings.Contains(contentType, "/json") || strings.Contains(contentType, "+json")
}

// decodeForm decodes form or query values. Names without brackets take a
// fast path that skips the generic bracket decoder.
func decodeForm(vals map[string][]string) map[string]any {
	for k := range vals {
		if strings.IndexByte(k, '[') >= 0 {
			return decodeBrackets(stringValues(vals))
		}
	}
	out := make(map[string]any, len(vals))
	for k, vs := range vals {
		if len(vs) > 0 {
			out[k] = vs[len(vs)-1]
		}
	}
	return out
}

func stringValues(vals map[string][]string) map[string][]any {
	out := make(map[string][]any, len(vals))
	for k, vs := range vals {
		anys := make([]any, len(vs))
		for i, v := range vs {
			anys[i] = v
		}
		out[k] = anys
	}
	return out
}

// normalize applies the trim and empty-to-nil options to m in place.
func (c *Ctx) normalize(m map[string]any) map[string]any {
	o := c.state.opts
	if !o.Trim && !o.EmptyToNil {
		return m
	}
	for k, v := range m {
		m[k] = normalizeValue(v, k, o)
	}
	return m
}

func normalizeValue(v any, path string, o InputOptions) any {
	switch t := v.(type) {
	case string:
		if o.Trim && !trimExcepted(o.TrimExcept, path) {
			// str.Trim also strips the invisible characters the source
			// framework's Str::trim removes (zero-width space, BOM, ...).
			t = str.Trim(t)
		}
		if o.EmptyToNil && t == "" {
			return nil
		}
		return t
	case map[string]any:
		for k, e := range t {
			t[k] = normalizeValue(e, path+"."+k, o)
		}
		return t
	case []any:
		for i, e := range t {
			t[i] = normalizeValue(e, path+"."+strconv.Itoa(i), o)
		}
		return t
	}
	return v
}

// cloneJSON copies the maps and slices of a decoded JSON value, so the
// normalized body never aliases the raw decoded value.
func cloneJSON(v any) any {
	switch t := v.(type) {
	case map[string]any:
		m := make(map[string]any, len(t))
		for k, e := range t {
			m[k] = cloneJSON(e)
		}
		return m
	case []any:
		s := make([]any, len(t))
		for i, e := range t {
			s[i] = cloneJSON(e)
		}
		return s
	}
	return v
}

// decodeBrackets turns bracket-style form names into nested data, the way
// PHP builds $_GET and $_POST:
//
//	a=1          -> {"a": "1"}
//	a[]=1&a[]=2  -> {"a": ["1", "2"]}
//	u[name]=x    -> {"u": {"name": "x"}}
//
// Maps whose keys are exactly 0..n-1 become lists. Without brackets, the
// last value of a repeated name wins, as in PHP.
func decodeBrackets(vals map[string][]any) map[string]any {
	root := make(map[string]any, len(vals))
	// Sort the names so the result does not depend on map order, for
	// example when a[0] and a[1] arrive as separate names.
	names := make([]string, 0, len(vals))
	for k := range vals {
		names = append(names, k)
	}
	slices.Sort(names)
	for _, name := range names {
		segs := splitBracketName(name)
		vs := vals[name]
		if len(vs) == 0 {
			continue
		}
		if segs[len(segs)-1] == "" {
			for _, v := range vs {
				insertPath(root, segs, v)
			}
			continue
		}
		insertPath(root, segs, vs[len(vs)-1])
	}
	for k, e := range root {
		root[k] = finalizeLists(e)
	}
	return root
}

// splitBracketName splits "a[b][]" into ["a", "b", ""]. A malformed name is
// returned whole.
func splitBracketName(name string) []string {
	i := strings.IndexByte(name, '[')
	if i <= 0 || !strings.HasSuffix(name, "]") {
		return []string{name}
	}
	segs := []string{name[:i]}
	rest := name[i:]
	for rest != "" {
		if rest[0] != '[' {
			return []string{name}
		}
		end := strings.IndexByte(rest, ']')
		if end < 0 {
			return []string{name}
		}
		segs = append(segs, rest[1:end])
		rest = rest[end+1:]
	}
	return segs
}

func insertPath(root map[string]any, segs []string, val any) {
	cur := root
	for i, s := range segs {
		if s == "" {
			s = nextIndex(cur)
		}
		if i == len(segs)-1 {
			cur[s] = val
			return
		}
		child, ok := cur[s].(map[string]any)
		if !ok {
			child = map[string]any{}
			cur[s] = child
		}
		cur = child
	}
}

// nextIndex returns the next integer key of m, as PHP's $a[] = x does.
func nextIndex(m map[string]any) string {
	next := 0
	for k := range m {
		if n, err := strconv.Atoi(k); err == nil && n >= next {
			next = n + 1
		}
	}
	return strconv.Itoa(next)
}

func finalizeLists(v any) any {
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	for k, e := range m {
		m[k] = finalizeLists(e)
	}
	if len(m) == 0 {
		return m
	}
	list := make([]any, len(m))
	for k, e := range m {
		n, err := strconv.Atoi(k)
		if err != nil || n < 0 || n >= len(m) || strconv.Itoa(n) != k {
			return m
		}
		list[n] = e
	}
	return list
}

// trimExcepted reports whether path matches one of the except patterns. As
// in the source framework, patterns use Str::is globs, so "items.*.name"
// matches every item's name.
func trimExcepted(except []string, path string) bool {
	for _, p := range except {
		if p == path || (strings.IndexByte(p, '*') >= 0 && str.Is(p, path)) {
			return true
		}
	}
	return false
}
