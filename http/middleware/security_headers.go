package middleware

import (
	stdhttp "net/http"

	"github.com/samehelhawary/golara-framework/http"
)

// SecurityHeadersOptions are the response headers SecurityHeaders sends.
// An empty value leaves that header out.
type SecurityHeadersOptions struct {
	// ContentTypeOptions is X-Content-Type-Options: "nosniff" stops
	// browsers from guessing a response's type, for example running an
	// uploaded text file as a script.
	ContentTypeOptions string
	// FrameOptions is X-Frame-Options: "SAMEORIGIN" lets only the
	// application's own pages show it in a frame (clickjacking).
	FrameOptions string
	// ReferrerPolicy is Referrer-Policy: how much of the page's URL a
	// browser sends to the sites it links to.
	ReferrerPolicy string
	// CrossOriginOpenerPolicy is Cross-Origin-Opener-Policy.
	CrossOriginOpenerPolicy string
	// ContentSecurityPolicy is Content-Security-Policy. It depends on the
	// scripts, styles and hosts each application uses, so it has no
	// default.
	ContentSecurityPolicy string
	// PermissionsPolicy is Permissions-Policy, for example
	// "camera=(), microphone=(), geolocation=()".
	PermissionsPolicy string
	// StrictTransportSecurity is Strict-Transport-Security, for example
	// "max-age=31536000; includeSubDomains". It is sent on HTTPS requests
	// only. A browser that sees it refuses plain HTTP for the whole
	// max-age, so it has no default: turn it on once the site, and its
	// sub-domains with includeSubDomains, are served over HTTPS only.
	StrictTransportSecurity string
}

// DefaultSecurityHeaders returns headers that suit most applications:
// nosniff, same-origin framing, strict-origin-when-cross-origin referrers
// and a same-origin opener policy. It sets no Content-Security-Policy,
// Permissions-Policy or Strict-Transport-Security.
func DefaultSecurityHeaders() SecurityHeadersOptions {
	return SecurityHeadersOptions{
		ContentTypeOptions:      "nosniff",
		FrameOptions:            "SAMEORIGIN",
		ReferrerPolicy:          "strict-origin-when-cross-origin",
		CrossOriginOpenerPolicy: "same-origin",
	}
}

type headerValue struct {
	name  string
	value []string
}

// SecurityHeaders sets the headers of o on every response. They are set
// before the handler runs, so a handler or a later middleware can change
// or remove one for its own responses:
//
//	c.W.Header().Del("X-Frame-Options") // this page may be framed anywhere
func SecurityHeaders(o SecurityHeadersOptions) http.Middleware {
	var always []headerValue
	add := func(name, value string) {
		if value != "" {
			// A full slice: a handler's Header().Add copies it instead of
			// writing into the shared array.
			always = append(always, headerValue{stdhttp.CanonicalHeaderKey(name), []string{value}[:1:1]})
		}
	}
	add("X-Content-Type-Options", o.ContentTypeOptions)
	add("X-Frame-Options", o.FrameOptions)
	add("Referrer-Policy", o.ReferrerPolicy)
	add("Cross-Origin-Opener-Policy", o.CrossOriginOpenerPolicy)
	add("Content-Security-Policy", o.ContentSecurityPolicy)
	add("Permissions-Policy", o.PermissionsPolicy)
	var hsts []string
	if o.StrictTransportSecurity != "" {
		hsts = []string{o.StrictTransportSecurity}[:1:1]
	}
	return func(next http.Handler) http.Handler {
		return func(c *http.Ctx) error {
			h := c.W.Header()
			for _, hv := range always {
				h[hv.name] = hv.value
			}
			if hsts != nil && c.IsSecure() {
				h["Strict-Transport-Security"] = hsts
			}
			return next(c)
		}
	}
}
