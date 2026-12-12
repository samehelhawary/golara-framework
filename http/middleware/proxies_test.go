package middleware

import (
	"testing"

	"github.com/samehelhawary/golara-framework/http"
)

func echoIP(c *http.Ctx) error {
	return c.String(200, c.IP()+" "+c.Scheme()+" "+c.Host()+" "+c.R.Header.Get("X-Forwarded-Prefix"))
}

func TestTrustProxies(t *testing.T) {
	fwd := []string{"X-Forwarded-For", "203.0.113.9, 10.0.0.2", "X-Forwarded-Proto", "https", "X-Forwarded-Host", "app.test"}
	cases := []struct {
		name    string
		proxies []string
		remote  string
		want    string
	}{
		{"none", nil, "10.0.0.1:1234", "10.0.0.1 http example.com "},
		{"exact ip", []string{"10.0.0.1"}, "10.0.0.1:1234", "10.0.0.2 https app.test "},
		{"cidr", []string{"10.0.0.0/8"}, "10.0.0.1:1234", "203.0.113.9 https app.test "},
		{"comma list", []string{"192.168.1.1, 10.0.0.0/8"}, "10.0.0.1:1234", "203.0.113.9 https app.test "},
		{"untrusted peer", []string{"10.0.0.0/8"}, "198.51.100.1:1234", "198.51.100.1 http example.com "},
		{"star", []string{"*"}, "198.51.100.1:1234", "10.0.0.2 https app.test "},
		{"remote addr", []string{"REMOTE_ADDR"}, "198.51.100.1:1234", "10.0.0.2 https app.test "},
		{"ipv4 mapped", []string{"::ffff:10.0.0.1"}, "10.0.0.1:1234", "10.0.0.2 https app.test "},
		{"ipv6 peer", []string{"**"}, "[2001:db8::1]:443", "10.0.0.2 https app.test "},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := must(TrustProxies(tc.proxies...))
			r := req("GET", "http://example.com/", fwd...)
			r.RemoteAddr = tc.remote
			if got := run(t, m, echoIP, r).Body.String(); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
	for _, bad := range []string{"10.0.0.0/33", "not-an-ip"} {
		if _, err := TrustProxies(bad); err == nil {
			t.Errorf("%q: expected error", bad)
		}
	}
}

func TestRemoteAddrForms(t *testing.T) {
	for addr, want := range map[string]string{"10.0.0.1:80": "10.0.0.1", "10.0.0.1": "10.0.0.1", "pipe": "pipe"} {
		r := req("GET", "/")
		r.RemoteAddr = addr
		c := httpKit.Acquire(nil, r)
		if got := remoteAddr(c); got != want {
			t.Errorf("%q: %q", addr, got)
		}
		httpKit.Release(c)
	}
}

func TestForwardedPrefix(t *testing.T) {
	m := must(TrustProxies())
	cases := map[string]string{
		"api, /v1/": "/api, /v1/",
		"/ok":       "/ok",
		"/bad path": "",
		"/a,/b<c":   "",
		"":          "",
	}
	for in, want := range cases {
		r := req("GET", "/", "X-Forwarded-Prefix", in)
		r.RemoteAddr = "1.2.3.4:5"
		got := run(t, m, func(c *http.Ctx) error { return c.String(200, c.R.Header.Get("X-Forwarded-Prefix")) }, r).Body.String()
		if got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
}

func TestTrustHosts(t *testing.T) {
	pattern := HostPatternWithSubdomains("https://example.com:8443/path")
	if pattern != `^(.+\.)?example\.com$` {
		t.Fatalf("pattern = %q", pattern)
	}
	if p := HostPattern("https://example.com"); p != `^example\.com$` {
		t.Errorf("no subdomains = %q", p)
	}
	if HostPatternWithSubdomains("::bad") != "" || HostPatternWithSubdomains("/relative") != "" {
		t.Error("hostless URL should give no pattern")
	}
	m := must(TrustHosts(pattern, ""))
	for host, want := range map[string]int{"example.com": 200, "API.Example.com": 200, "evil.com": 404, "example.com.evil": 404} {
		r := req("GET", "http://"+host+"/")
		if got := run(t, m, ok, r).Code; got != want {
			t.Errorf("%s: %d", host, got)
		}
	}
	none := must(TrustHosts())
	if got := run(t, none, ok, req("GET", "http://any.thing/")).Code; got != 200 {
		t.Errorf("no patterns: %d", got)
	}
	if _, err := TrustHosts("("); err == nil {
		t.Error("bad pattern accepted")
	}
}
