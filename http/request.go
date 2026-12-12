package http

import (
	"cmp"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/samehelhawary/golara-framework/support/str"
)

// Method returns the request method.
func (c *Ctx) Method() string { return c.R.Method }

// Path returns the request path without leading and trailing slashes, or
// "/" for the root, as the source framework's path() does.
func (c *Ctx) Path() string {
	p := strings.Trim(c.R.URL.Path, "/")
	if p == "" {
		return "/"
	}
	return p
}

// URL returns the request URL without the query string or a trailing slash.
func (c *Ctx) URL() string {
	return strings.TrimRight(c.Scheme()+"://"+c.HTTPHost()+c.R.URL.EscapedPath(), "/")
}

// FullURL returns the request URL with its query string.
func (c *Ctx) FullURL() string {
	q := c.R.URL.RawQuery
	if q == "" {
		return c.URL()
	}
	return c.URL() + c.questionMark() + q
}

func (c *Ctx) questionMark() string {
	if c.R.URL.Path == "/" || c.R.URL.Path == "" {
		return "/?"
	}
	return "?"
}

// FullURLWithQuery returns the full URL with the given query values added
// or replaced. Existing parameters keep their order; new ones are appended
// in sorted order.
func (c *Ctx) FullURLWithQuery(query map[string]string) string {
	pairs := strings.Split(c.R.URL.RawQuery, "&")
	seen := map[string]bool{}
	out := make([]string, 0, len(pairs)+len(query))
	for _, p := range pairs {
		if p == "" {
			continue
		}
		rawKey, _, _ := strings.Cut(p, "=")
		key, err := url.QueryUnescape(rawKey)
		if err != nil {
			key = rawKey
		}
		if v, ok := query[key]; ok {
			if !seen[key] {
				out = append(out, url.QueryEscape(key)+"="+url.QueryEscape(v))
			}
			seen[key] = true
			continue
		}
		out = append(out, p)
	}
	keys := make([]string, 0, len(query))
	for k := range query {
		if !seen[k] {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	for _, k := range keys {
		out = append(out, url.QueryEscape(k)+"="+url.QueryEscape(query[k]))
	}
	if len(out) == 0 {
		return c.URL()
	}
	return c.URL() + c.questionMark() + strings.Join(out, "&")
}

// Is reports whether the decoded path matches any pattern, where '*' is a
// wildcard: c.Is("admin/*").
func (c *Ctx) Is(patterns ...string) bool {
	return str.IsAny(c.Path(), patterns...)
}

// RouteIs reports whether the matched route's name matches any pattern.
func (c *Ctx) RouteIs(patterns ...string) bool {
	if c.route == nil || c.route.Name() == "" {
		return false
	}
	return str.IsAny(c.route.Name(), patterns...)
}

// Header returns the first value of the request header key.
func (c *Ctx) Header(key string) string { return c.R.Header.Get(key) }

// UserAgent returns the User-Agent header.
func (c *Ctx) UserAgent() string { return c.R.UserAgent() }

// BearerToken returns the token from an "Authorization: Bearer ..." header,
// or "".
func (c *Ctx) BearerToken() string {
	h := c.R.Header.Get("Authorization")
	i := strings.LastIndex(strings.ToLower(h), "bearer ")
	if i < 0 {
		return ""
	}
	h = h[i+7:]
	if before, _, ok := strings.Cut(h, ","); ok {
		return before
	}
	return h
}

// setTrustedProxy installs the function that decides whether an address
// is a trusted proxy. When the direct peer is trusted, the X-Forwarded-*
// headers are honoured by IP, IPs, Scheme, Host and Port. The TrustProxies
// middleware sets it.
func (c *Ctx) setTrustedProxy(trusted func(ip string) bool) { c.state.trusted = trusted }

func (c *Ctx) remoteIP() string {
	host, _, err := net.SplitHostPort(c.R.RemoteAddr)
	if err != nil {
		return c.R.RemoteAddr
	}
	return host
}

func (c *Ctx) fromTrustedProxy() bool {
	return c.state.trusted != nil && c.state.trusted(c.remoteIP())
}

// IP returns the client IP address. Behind trusted proxies it is the
// right-most untrusted address in X-Forwarded-For.
func (c *Ctx) IP() string {
	ips := c.IPs()
	if len(ips) == 0 {
		return ""
	}
	return ips[0]
}

// IPs returns the client IP addresses, nearest untrusted address first.
func (c *Ctx) IPs() []string {
	remote := c.remoteIP()
	if !c.fromTrustedProxy() {
		return []string{remote}
	}
	var chain []string
	for _, h := range c.R.Header.Values("X-Forwarded-For") {
		for _, part := range strings.Split(h, ",") {
			if ip := strings.TrimSpace(part); ip != "" {
				chain = append(chain, stripPort(ip))
			}
		}
	}
	chain = append(chain, remote)
	var out []string
	for i := len(chain) - 1; i >= 0; i-- {
		if !c.state.trusted(chain[i]) {
			out = append(out, chain[i])
		}
	}
	if len(out) == 0 {
		// Every hop is trusted: the left-most is the client.
		out = append(out, chain[0])
	}
	return out
}

func stripPort(ip string) string {
	if host, _, err := net.SplitHostPort(ip); err == nil {
		return host
	}
	return strings.Trim(ip, "[]")
}

func firstForwarded(v string) string {
	first, _, _ := strings.Cut(v, ",")
	return strings.TrimSpace(first)
}

// Scheme returns "https" or "http".
func (c *Ctx) Scheme() string {
	if c.fromTrustedProxy() {
		if p := firstForwarded(c.R.Header.Get("X-Forwarded-Proto")); p != "" {
			if strings.EqualFold(p, "https") || p == "on" || p == "1" || strings.EqualFold(p, "ssl") {
				return "https"
			}
			return "http"
		}
	}
	if c.R.TLS != nil {
		return "https"
	}
	return "http"
}

// IsSecure reports whether the request was made over HTTPS.
func (c *Ctx) IsSecure() bool { return c.Scheme() == "https" }

// Host returns the request host name in lower case, without the port.
func (c *Ctx) Host() string {
	h := c.R.Host
	if c.fromTrustedProxy() {
		if fh := firstForwarded(c.R.Header.Get("X-Forwarded-Host")); fh != "" {
			h = fh
		}
	}
	if host, _, err := net.SplitHostPort(h); err == nil {
		h = host
	}
	return strings.ToLower(strings.Trim(h, "[]"))
}

// Port returns the request port, from the Host header or the scheme's
// default.
func (c *Ctx) Port() int {
	if c.fromTrustedProxy() {
		if p := firstForwarded(c.R.Header.Get("X-Forwarded-Port")); p != "" {
			if n, err := strconv.Atoi(p); err == nil {
				return n
			}
		}
		if fh := firstForwarded(c.R.Header.Get("X-Forwarded-Host")); fh != "" {
			if _, port, err := net.SplitHostPort(fh); err == nil {
				if n, err := strconv.Atoi(port); err == nil {
					return n
				}
			}
			return c.defaultPort()
		}
	}
	if _, port, err := net.SplitHostPort(c.R.Host); err == nil {
		if n, err := strconv.Atoi(port); err == nil {
			return n
		}
	}
	return c.defaultPort()
}

func (c *Ctx) defaultPort() int {
	if c.IsSecure() {
		return 443
	}
	return 80
}

// HTTPHost returns the host with the port when it is not the scheme's
// default.
func (c *Ctx) HTTPHost() string {
	host := c.Host()
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if p := c.Port(); p != c.defaultPort() {
		return host + ":" + strconv.Itoa(p)
	}
	return host
}

// setCookieDecoder installs the function that turns a raw cookie value into
// its plain value, for example by decrypting it. The EncryptCookies
// middleware sets it. Returning false hides the cookie.
func (c *Ctx) setCookieDecoder(dec func(name, raw string) (string, bool)) {
	c.state.cookieDec = dec
}

// Cookie returns the value of the named request cookie, passed through the
// cookie decoder when one is installed.
func (c *Ctx) Cookie(name string) (string, bool) {
	ck, err := c.R.Cookie(name)
	if err != nil {
		return "", false
	}
	if c.state.cookieDec != nil {
		return c.state.cookieDec(name, ck.Value)
	}
	return ck.Value, true
}

// IsJSON reports whether the request body is JSON, judging by Content-Type.
func (c *Ctx) IsJSON() bool { return isJSONType(c.R.Header.Get("Content-Type")) }

// IsAjax reports whether the request was made with XMLHttpRequest.
func (c *Ctx) IsAjax() bool { return c.R.Header.Get("X-Requested-With") == "XMLHttpRequest" }

// IsPjax reports whether the request is a PJAX request.
func (c *Ctx) IsPjax() bool {
	v := c.R.Header.Get("X-PJAX")
	return v != "" && v != "0" && !strings.EqualFold(v, "false")
}

// IsPrefetch reports whether the request is a browser prefetch.
func (c *Ctx) IsPrefetch() bool {
	return strings.EqualFold(c.R.Header.Get("X-Moz"), "prefetch") ||
		strings.EqualFold(c.R.Header.Get("Purpose"), "prefetch") ||
		strings.EqualFold(c.R.Header.Get("Sec-Purpose"), "prefetch")
}

// IsPrecognitive reports whether the request asks for precognition, the
// source framework's live-validation protocol.
func (c *Ctx) IsPrecognitive() bool { return c.R.Header.Get("Precognition") == "true" }

// AcceptableContentTypes returns the Accept header's media types, ordered
// by quality (highest first, original order for ties). Types with q=0 are
// dropped.
func (c *Ctx) AcceptableContentTypes() []string {
	type entry struct {
		typ string
		q   float64
	}
	var entries []entry
	for _, h := range c.R.Header.Values("Accept") {
		for _, part := range strings.Split(h, ",") {
			fields := strings.Split(part, ";")
			typ := strings.ToLower(strings.TrimSpace(fields[0]))
			if typ == "" {
				continue
			}
			q := 1.0
			for _, f := range fields[1:] {
				k, v, ok := strings.Cut(strings.TrimSpace(f), "=")
				if ok && strings.TrimSpace(k) == "q" {
					if n, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
						q = n
					}
				}
			}
			if q > 0 {
				entries = append(entries, entry{typ, q})
			}
		}
	}
	slices.SortStableFunc(entries, func(a, b entry) int { return cmp.Compare(b.q, a.q) })
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.typ
	}
	return out
}

// WantsJSON reports whether the most acceptable response type is JSON.
func (c *Ctx) WantsJSON() bool {
	types := c.AcceptableContentTypes()
	return len(types) > 0 && (strings.Contains(types[0], "/json") || strings.Contains(types[0], "+json"))
}

// ExpectsJSON reports whether a JSON response is expected: an AJAX
// (non-PJAX) request that accepts any type, or one that wants JSON.
func (c *Ctx) ExpectsJSON() bool {
	return (c.IsAjax() && !c.IsPjax() && c.AcceptsAnyContentType()) || c.WantsJSON()
}

// AcceptsAnyContentType reports whether the request accepts any response
// type: no Accept header, or */* first.
func (c *Ctx) AcceptsAnyContentType() bool {
	types := c.AcceptableContentTypes()
	return len(types) == 0 || types[0] == "*/*" || types[0] == "*"
}

// AcceptsJSON reports whether the request accepts application/json.
func (c *Ctx) AcceptsJSON() bool { return c.Accepts("application/json") }

// AcceptsHTML reports whether the request accepts text/html.
func (c *Ctx) AcceptsHTML() bool { return c.Accepts("text/html") }

// Accepts reports whether any of the given content types is acceptable.
// Types may be shorthand: "json", "html", "xml", "txt".
func (c *Ctx) Accepts(types ...string) bool {
	accepts := c.AcceptableContentTypes()
	if len(accepts) == 0 {
		return true
	}
	for _, a := range accepts {
		if a == "*/*" || a == "*" {
			return true
		}
		for _, t := range types {
			if matchesType(expandType(t), a) {
				return true
			}
		}
	}
	return false
}

// PrefersType returns the most preferred of the given content types, or ""
// when none is acceptable.
func (c *Ctx) PrefersType(types ...string) string {
	accepts := c.AcceptableContentTypes()
	if len(accepts) == 0 {
		accepts = []string{"*/*"}
	}
	for _, a := range accepts {
		if a == "*/*" || a == "*" {
			if len(types) > 0 {
				return types[0]
			}
			return ""
		}
		for _, t := range types {
			if matchesType(expandType(t), a) {
				return t
			}
		}
	}
	return ""
}

var shorthandTypes = map[string]string{
	"json": "application/json",
	"html": "text/html",
	"xml":  "application/xml",
	"txt":  "text/plain",
	"text": "text/plain",
	"js":   "application/javascript",
	"css":  "text/css",
}

func expandType(t string) string {
	if !strings.Contains(t, "/") {
		if full, ok := shorthandTypes[strings.ToLower(t)]; ok {
			return full
		}
	}
	return strings.ToLower(t)
}

// matchesType reports whether actual matches the accepted type, with
// wildcards on either side and +suffix matching (application/json matches
// application/vnd.api+json).
func matchesType(actual, accept string) bool {
	if actual == accept {
		return true
	}
	at, as, ok1 := strings.Cut(actual, "/")
	ct, cs, ok2 := strings.Cut(accept, "/")
	if !ok1 || !ok2 {
		return false
	}
	if (at == ct || at == "*" || ct == "*") && (as == cs || as == "*" || cs == "*") {
		return true
	}
	return at == ct && strings.HasSuffix(cs, "+"+as)
}

// Segments returns the non-empty path segments.
func (c *Ctx) Segments() []string {
	var out []string
	for seg := range strings.SplitSeq(c.R.URL.Path, "/") {
		if seg != "" {
			out = append(out, seg)
		}
	}
	return out
}

// Segment returns the 1-based path segment i, or def when it is missing.
func (c *Ctx) Segment(i int, def ...string) string {
	segs := c.Segments()
	if i >= 1 && i <= len(segs) {
		return segs[i-1]
	}
	if len(def) > 0 {
		return def[0]
	}
	return ""
}
