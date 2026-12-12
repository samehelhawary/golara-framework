package http

import (
	stdhttp "net/http"
	"reflect"
	"strings"
	"testing"
)

type fakeRoute struct{ name, uri string }

func (r fakeRoute) Name() string      { return r.name }
func (r fakeRoute) URI() string       { return r.uri }
func (r fakeRoute) Methods() []string { return []string{"GET", "HEAD"} }

func TestPathAndURL(t *testing.T) {
	// Source: HttpRequestTest::testMethodMethod, testRootMethod, testPathMethod,
	// testDecodedPathMethod, testSegmentMethod, testSegmentsMethod, testUrlMethod,
	// testFullUrlMethod, testFullUrlWithoutQueryMethod
	tests := []struct {
		target, path, url, full string
	}{
		{"http://foo.com/", "/", "http://foo.com", "http://foo.com"},
		{"http://foo.com/foo/bar?name=taylor", "foo/bar", "http://foo.com/foo/bar", "http://foo.com/foo/bar?name=taylor"},
		{"https://foo.com?a=b", "/", "https://foo.com", "https://foo.com/?a=b"},
		{"http://foo.com/foo%20bar/", "foo bar", "http://foo.com/foo%20bar", "http://foo.com/foo%20bar"},
		{"http://foo.com:8080/x", "x", "http://foo.com:8080/x", "http://foo.com:8080/x"},
	}
	for _, tt := range tests {
		c, _ := newCtx(t, req("GET", tt.target, nil))
		if c.Path() != tt.path || c.URL() != tt.url || c.FullURL() != tt.full {
			t.Errorf("%s: path=%q url=%q full=%q", tt.target, c.Path(), c.URL(), c.FullURL())
		}
		if c.Method() != "GET" {
			t.Error("Method wrong")
		}
	}

	c, _ := newCtx(t, req("GET", "http://foo.com/foo/bar?name=taylor", nil))
	if got := c.FullURLWithQuery(map[string]string{"coupon": "foo"}); got != "http://foo.com/foo/bar?name=taylor&coupon=foo" {
		t.Errorf("FullURLWithQuery = %s", got)
	}
	if got := c.FullURLWithQuery(map[string]string{"name": "graham"}); got != "http://foo.com/foo/bar?name=graham" {
		t.Errorf("FullURLWithQuery replace = %s", got)
	}
	root, _ := newCtx(t, req("GET", "https://foo.com", nil))
	if got := root.FullURLWithQuery(map[string]string{"coupon": "foo"}); got != "https://foo.com/?coupon=foo" {
		t.Errorf("root FullURLWithQuery = %s", got)
	}
	if got := root.FullURLWithQuery(nil); got != "https://foo.com" {
		t.Errorf("empty FullURLWithQuery = %s", got)
	}

	seg, _ := newCtx(t, req("GET", "/foo/bar//baz", nil))
	if seg.Segment(1) != "foo" || seg.Segment(3) != "baz" || seg.Segment(4, "d") != "d" || seg.Segment(9) != "" {
		t.Error("Segment wrong")
	}
	if !reflect.DeepEqual(seg.Segments(), []string{"foo", "bar", "baz"}) {
		t.Errorf("Segments = %v", seg.Segments())
	}
}

func TestIsAndRouteIs(t *testing.T) {
	// Source: HttpRequestTest::testIsMethod, testRouteIsMethod
	c, _ := newCtx(t, req("GET", "/foo/bar", nil))
	if !c.Is("foo*") || c.Is("bar*") || !c.Is("bar*", "foo*") || !c.Is("*/bar") {
		t.Error("Is wrong")
	}
	if c.RouteIs("posts.*") {
		t.Error("RouteIs without a route must be false")
	}
	c.setRoute(fakeRoute{name: "posts.show"})
	if !c.RouteIs("posts.*") || c.RouteIs("users.*") || !c.RouteIs("users.*", "posts.show") {
		t.Error("RouteIs wrong")
	}
	if c.Route().Name() != "posts.show" {
		t.Error("Route not set")
	}
}

func TestHeadersAndTokens(t *testing.T) {
	// Source: HttpRequestTest::testHeaderMethod, testBearerTokenMethod, testUserAgentMethod,
	// testAjaxMethod, testPjaxMethod, testPrefetchMethod
	tests := []struct {
		auth, want string
	}{
		{"Bearer fooBearerbar", "fooBearerbar"},
		{"Basic foo, Bearer bar", "bar"},
		{"Bearer foo,bar", "foo"},
		{"Basic foo", ""},
		{"", ""},
	}
	for _, tt := range tests {
		c, _ := newCtx(t, req("GET", "/", nil, "Authorization", tt.auth))
		if got := c.BearerToken(); got != tt.want {
			t.Errorf("BearerToken(%q) = %q, want %q", tt.auth, got, tt.want)
		}
	}
	c, _ := newCtx(t, req("GET", "/", nil, "User-Agent", "Laravel", "X-Requested-With", "XMLHttpRequest", "X-PJAX", "true", "Sec-Purpose", "Prefetch", "Precognition", "true"))
	if c.UserAgent() != "Laravel" || c.Header("x-requested-with") != "XMLHttpRequest" {
		t.Error("headers wrong")
	}
	if !c.IsAjax() || !c.IsPjax() || !c.IsPrefetch() || !c.IsPrecognitive() {
		t.Error("ajax/pjax/prefetch/precognitive wrong")
	}
	plain, _ := newCtx(t, req("GET", "/", nil, "X-PJAX", "false"))
	if plain.IsAjax() || plain.IsPjax() || plain.IsPrefetch() || plain.IsPrecognitive() {
		t.Error("plain request flags wrong")
	}
}

func TestHostSchemeAndIP(t *testing.T) {
	// Source: HttpRequestTest::testSecureMethod, testHostMethod, testHttpHostMethod,
	// testSchemeAndHttpHostMethod; Symfony trusted-proxy semantics.
	c, _ := newCtx(t, req("GET", "http://Example.com:8000/", nil))
	c.R.RemoteAddr = "10.0.0.5:1234"
	if c.Host() != "example.com" || c.HTTPHost() != "example.com:8000" || c.Port() != 8000 || c.Scheme() != "http" || c.IsSecure() {
		t.Errorf("plain: host=%s httpHost=%s port=%d scheme=%s", c.Host(), c.HTTPHost(), c.Port(), c.Scheme())
	}
	if c.IP() != "10.0.0.5" {
		t.Errorf("IP = %s", c.IP())
	}

	s, _ := newCtx(t, req("GET", "https://foo.com/", nil))
	if !s.IsSecure() || s.Port() != 443 || s.HTTPHost() != "foo.com" {
		t.Error("https request wrong")
	}

	// Forwarded headers are ignored without a trusted proxy.
	p, _ := newCtx(t, req("GET", "http://internal/", nil,
		"X-Forwarded-For", "203.0.113.9, 198.51.100.2", "X-Forwarded-Proto", "https",
		"X-Forwarded-Host", "app.example.com", "X-Forwarded-Port", "8443"))
	p.R.RemoteAddr = "10.0.0.1:5000"
	if p.IP() != "10.0.0.1" || p.Scheme() != "http" || p.Host() != "internal" {
		t.Error("untrusted proxy headers were honoured")
	}

	trusted := func(ip string) bool { return strings.HasPrefix(ip, "10.") || ip == "198.51.100.2" }
	p.setTrustedProxy(trusted)
	if p.IP() != "203.0.113.9" || !reflect.DeepEqual(p.IPs(), []string{"203.0.113.9"}) {
		t.Errorf("IP behind proxies = %s, %v", p.IP(), p.IPs())
	}
	if p.Scheme() != "https" || p.Host() != "app.example.com" || p.Port() != 8443 || p.HTTPHost() != "app.example.com:8443" {
		t.Errorf("forwarded scheme/host/port wrong: %s %s %d", p.Scheme(), p.Host(), p.Port())
	}

	all, _ := newCtx(t, req("GET", "/", nil, "X-Forwarded-For", "10.0.0.9", "X-Forwarded-Host", "h.example:81", "X-Forwarded-Proto", "http"))
	all.R.RemoteAddr = "10.0.0.1:5000"
	all.setTrustedProxy(func(string) bool { return true })
	if all.IP() != "10.0.0.9" || all.Port() != 81 || all.Scheme() != "http" {
		t.Errorf("all-trusted chain: ip=%s port=%d", all.IP(), all.Port())
	}
	v6, _ := newCtx(t, req("GET", "/", nil, "X-Forwarded-Host", "h.example"))
	v6.R.RemoteAddr = "[::1]:80"
	v6.setTrustedProxy(func(string) bool { return true })
	if v6.IP() != "::1" || v6.Port() != 80 {
		t.Errorf("ipv6 remote: %s %d", v6.IP(), v6.Port())
	}
	bare, _ := newCtx(t, req("GET", "/", nil))
	bare.R.RemoteAddr = "pipe"
	bare.R.Host = "[::1]:9000"
	if bare.IP() != "pipe" || bare.Host() != "::1" || bare.HTTPHost() != "[::1]:9000" {
		t.Errorf("odd remote: %s %s %s", bare.IP(), bare.Host(), bare.HTTPHost())
	}
}

func TestCookies(t *testing.T) {
	// Source: HttpRequestTest::testCookieMethod, testHasCookieMethod
	r := req("GET", "/", nil)
	r.AddCookie(&stdhttp.Cookie{Name: "name", Value: "Taylor"})
	r.AddCookie(&stdhttp.Cookie{Name: "secret", Value: "enc"})
	c, _ := newCtx(t, r)
	if v, ok := c.Cookie("name"); !ok || v != "Taylor" {
		t.Errorf("Cookie = %q %v", v, ok)
	}
	if _, ok := c.Cookie("missing"); ok {
		t.Error("missing cookie found")
	}
	c.setCookieDecoder(func(name, raw string) (string, bool) {
		if name == "secret" {
			return "plain-" + raw, true
		}
		return "", false
	})
	if v, ok := c.Cookie("secret"); !ok || v != "plain-enc" {
		t.Errorf("decoded cookie = %q", v)
	}
	if _, ok := c.Cookie("name"); ok {
		t.Error("decoder should hide undecodable cookies")
	}
}

func TestContentNegotiation(t *testing.T) {
	// Source: HttpRequestTest::testExpectsJson, testPrefersMethod, testMatchesType,
	// testFormatReturnsAcceptsJson, testFormatReturnsAcceptsHtml, testFormatReturnsAcceptsAll,
	// testFormatReturnsAcceptsMultiple, testBadAcceptHeader, testCaseInsensitiveAcceptHeader,
	// testIsJsonIsCaseInsensitive
	tests := []struct {
		name                     string
		headers                  []string
		wantsJSON, expectsJSON   bool
		acceptsJSON, acceptsHTML bool
		anyType                  bool
	}{
		{"none", nil, false, false, true, true, true},
		{"json", []string{"Accept", "application/json"}, true, true, true, false, false},
		{"vendor json", []string{"Accept", "application/vnd.api+json"}, true, true, true, false, false},
		{"html", []string{"Accept", "text/html"}, false, false, false, true, false},
		{"all", []string{"Accept", "*/*"}, false, false, true, true, true},
		{"ajax any", []string{"X-Requested-With", "XMLHttpRequest"}, false, true, true, true, true},
		{"ajax html", []string{"X-Requested-With", "XMLHttpRequest", "Accept", "text/html"}, false, false, false, true, false},
		{"ajax pjax", []string{"X-Requested-With", "XMLHttpRequest", "X-PJAX", "true"}, false, false, true, true, true},
		{"q ordering", []string{"Accept", "text/html;q=0.5, application/json"}, true, true, true, true, false},
		{"case insensitive", []string{"Accept", "APPLICATION/JSON"}, true, true, true, false, false},
		{"bad header", []string{"Accept", ", ;q=x"}, false, false, true, true, true},
		{"q zero", []string{"Accept", "application/json;q=0"}, false, false, true, true, true},
		{"wildcard subtype", []string{"Accept", "text/*"}, false, false, false, true, false},
	}
	for _, tt := range tests {
		c, _ := newCtx(t, req("GET", "/", nil, tt.headers...))
		got := []bool{c.WantsJSON(), c.ExpectsJSON(), c.AcceptsJSON(), c.AcceptsHTML(), c.AcceptsAnyContentType()}
		want := []bool{tt.wantsJSON, tt.expectsJSON, tt.acceptsJSON, tt.acceptsHTML, tt.anyType}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: [wants expects acceptsJSON acceptsHTML any] = %v, want %v", tt.name, got, want)
		}
	}

	c, _ := newCtx(t, req("GET", "/", nil, "Accept", "application/json, text/html;q=0.9"))
	if c.PrefersType("html", "json") != "json" || c.PrefersType("text/html") != "text/html" || c.PrefersType("xml") != "" {
		t.Error("PrefersType wrong")
	}
	if !c.Accepts("xml", "json") || c.Accepts("txt") {
		t.Error("Accepts wrong")
	}
	noAccept, _ := newCtx(t, req("GET", "/", nil))
	if noAccept.PrefersType("json", "html") != "json" || noAccept.PrefersType() != "" {
		t.Error("PrefersType without Accept")
	}
	if !matchesType("application/json", "application/vnd.api+json") || matchesType("json", "application/json") {
		t.Error("matchesType wrong")
	}

	for ct, want := range map[string]bool{"application/json": true, "APPLICATION/JSON": true, "application/problem+json": true, "text/html": false} {
		j, _ := newCtx(t, req("POST", "/", nil, "Content-Type", ct))
		if j.IsJSON() != want {
			t.Errorf("IsJSON(%s) = %v", ct, j.IsJSON())
		}
	}
}
