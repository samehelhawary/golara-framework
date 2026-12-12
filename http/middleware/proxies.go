package middleware

import (
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"strings"

	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/http"
)

// TrustProxies returns middleware that trusts the X-Forwarded-* headers
// sent by the given proxies. Entries are IP addresses or CIDR ranges;
// "*" (or "**") trusts whichever peer connects, and "REMOTE_ADDR" adds
// the connecting peer to the list. With no entries nothing is trusted.
//
// The middleware also normalizes X-Forwarded-Prefix, removing it when any
// prefix is not a valid path.
func TrustProxies(proxies ...string) (http.Middleware, error) {
	var (
		all, remote bool
		prefixes    []netip.Prefix
	)
	for _, raw := range proxies {
		for p := range strings.SplitSeq(raw, ",") {
			p = strings.TrimSpace(p)
			switch {
			case p == "":
			case p == "*" || p == "**":
				all = true
			case p == "REMOTE_ADDR":
				remote = true
			case strings.Contains(p, "/"):
				pfx, err := netip.ParsePrefix(p)
				if err != nil {
					return nil, fmt.Errorf("middleware: invalid trusted proxy %q: %w", p, err)
				}
				prefixes = append(prefixes, pfx.Masked())
			default:
				addr, err := netip.ParseAddr(p)
				if err != nil {
					return nil, fmt.Errorf("middleware: invalid trusted proxy %q: %w", p, err)
				}
				addr = addr.Unmap()
				prefixes = append(prefixes, netip.PrefixFrom(addr, addr.BitLen()))
			}
		}
	}
	inList := func(ip string) bool {
		addr, err := netip.ParseAddr(ip)
		if err != nil {
			return false
		}
		addr = addr.Unmap()
		for _, p := range prefixes {
			if p.Contains(addr) {
				return true
			}
		}
		return false
	}
	return func(next http.Handler) http.Handler {
		return func(c *http.Ctx) error {
			normalizeForwardedPrefix(c)
			switch {
			case all || remote:
				peer := remoteAddr(c)
				httpKit.SetTrustedProxy(c, func(ip string) bool { return ip == peer || inList(ip) })
			case len(prefixes) > 0:
				httpKit.SetTrustedProxy(c, inList)
			}
			return next(c)
		}
	}, nil
}

func remoteAddr(c *http.Ctx) string {
	addr := c.R.RemoteAddr
	if ap, err := netip.ParseAddrPort(addr); err == nil {
		return ap.Addr().Unmap().String()
	}
	if a, err := netip.ParseAddr(addr); err == nil {
		return a.Unmap().String()
	}
	return addr
}

var forwardedPrefix = regexp.MustCompile(`^(/[A-Za-z0-9\-._~%!$&*+;=:@]+)*/?$`)

func normalizeForwardedPrefix(c *http.Ctx) {
	h := c.R.Header
	raw, ok := h["X-Forwarded-Prefix"]
	if !ok {
		return
	}
	var out []string
	for part := range strings.SplitSeq(strings.Join(raw, ","), ",") {
		p := strings.TrimSpace(part)
		if p != "" && !strings.HasPrefix(p, "/") {
			p = "/" + p
		}
		if !forwardedPrefix.MatchString(p) {
			h.Del("X-Forwarded-Prefix")
			return
		}
		out = append(out, p)
	}
	h.Set("X-Forwarded-Prefix", strings.Join(out, ", "))
}

// TrustHosts returns middleware that rejects requests whose host matches
// none of the patterns. Patterns are regular expressions matched without
// regard to case; HostPattern builds one from the application URL. A
// rejected request gets a 404, as in the source framework.
//
// The source framework skips the check in the local environment and in
// tests; the caller decides whether to install it.
func TrustHosts(patterns ...string) (http.Middleware, error) {
	var res []*regexp.Regexp
	for _, p := range patterns {
		if p == "" {
			continue
		}
		re, err := regexp.Compile("(?i)" + p)
		if err != nil {
			return nil, fmt.Errorf("middleware: invalid trusted host pattern %q: %w", p, err)
		}
		res = append(res, re)
	}
	return func(next http.Handler) http.Handler {
		if len(res) == 0 {
			return next
		}
		return func(c *http.Ctx) error {
			host := c.Host()
			for _, re := range res {
				if re.MatchString(host) {
					return next(c)
				}
			}
			return errors.HTTP(404, "Bad hostname provided.")
		}
	}, nil
}

// HostPattern returns the trusted host pattern for the host of appURL.
// It returns "" when appURL has no host.
func HostPattern(appURL string) string { return hostPattern(appURL, false) }

// HostPatternWithSubdomains is HostPattern matching every subdomain of
// the host too.
func HostPatternWithSubdomains(appURL string) string { return hostPattern(appURL, true) }

func hostPattern(appURL string, subdomains bool) string {
	u, err := url.Parse(appURL)
	if err != nil || u.Hostname() == "" {
		return ""
	}
	q := regexp.QuoteMeta(u.Hostname())
	if subdomains {
		return `^(.+\.)?` + q + `$`
	}
	return `^` + q + `$`
}
