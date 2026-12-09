package middleware

import (
	"fmt"
	stdhttp "net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/samehelhawary/golara-framework/http"
)

// CORSOptions configures HandleCORS. The fields mirror the source
// framework's cors config file.
type CORSOptions struct {
	// Paths lists the path patterns CORS applies to, with '*' wildcards.
	Paths []string
	// PathsByHost overrides Paths for requests to a given host.
	PathsByHost map[string][]string
	// AllowedMethods lists the allowed methods; "*" allows any.
	AllowedMethods []string
	// AllowedOrigins lists the allowed origins; "*" allows any, and an
	// entry with '*' is a wildcard such as "*.example.com".
	AllowedOrigins []string
	// AllowedOriginsPatterns lists Go regular expressions matched against
	// the whole Origin header.
	AllowedOriginsPatterns []string
	// AllowedHeaders lists the allowed request headers; "*" allows any.
	AllowedHeaders []string
	// ExposedHeaders lists the response headers exposed to the browser.
	ExposedHeaders []string
	// MaxAge is the preflight cache lifetime in seconds.
	MaxAge int
	// SupportsCredentials sends Access-Control-Allow-Credentials.
	SupportsCredentials bool
	// Skip lists callbacks that bypass the middleware when one returns true.
	Skip []func(c *http.Ctx) bool
}

// DefaultCORSOptions returns the defaults of the source framework's cors
// config file.
func DefaultCORSOptions() CORSOptions {
	return CORSOptions{
		Paths:          []string{"api/*", "sanctum/csrf-cookie"},
		AllowedMethods: []string{"*"},
		AllowedOrigins: []string{"*"},
		AllowedHeaders: []string{"*"},
	}
}

type cors struct {
	paths       []pathPattern
	pathsByHost map[string][]pathPattern
	skip        []func(c *http.Ctx) bool

	allOrigins, allHeaders, allMethods bool
	origins                            []string
	patterns                           []*regexp.Regexp
	methods, headers, exposed          string
	maxAge                             string
	credentials                        bool
	singleOrigin                       string
}

// HandleCORS returns the CORS middleware. Preflight requests to matching
// paths are answered with 204; other requests get the CORS headers added
// to their response.
func HandleCORS(o CORSOptions) (http.Middleware, error) {
	cr := &cors{
		paths:       normalizePaths(o.Paths),
		pathsByHost: map[string][]pathPattern{},
		skip:        slices.Clone(o.Skip),
		origins:     slices.Clone(o.AllowedOrigins),
		maxAge:      strconv.Itoa(o.MaxAge),
		credentials: o.SupportsCredentials,
		exposed:     strings.Join(o.ExposedHeaders, ", "),
	}
	for host, paths := range o.PathsByHost {
		cr.pathsByHost[strings.ToLower(host)] = normalizePaths(paths)
	}
	headers := make([]string, len(o.AllowedHeaders))
	for i, h := range o.AllowedHeaders {
		headers[i] = strings.ToLower(h)
	}
	methods := make([]string, len(o.AllowedMethods))
	for i, m := range o.AllowedMethods {
		methods[i] = strings.ToUpper(m)
	}
	cr.allOrigins = slices.Contains(cr.origins, "*")
	cr.allHeaders = slices.Contains(headers, "*")
	cr.allMethods = slices.Contains(methods, "*")
	cr.headers = strings.Join(headers, ", ")
	cr.methods = strings.Join(methods, ", ")

	pats := slices.Clone(o.AllowedOriginsPatterns)
	if !cr.allOrigins {
		for _, origin := range cr.origins {
			if strings.Contains(origin, "*") {
				pats = append(pats, "^"+strings.ReplaceAll(regexp.QuoteMeta(origin), `\*`, ".*")+"$")
			}
		}
	}
	for _, p := range pats {
		re, err := regexp.Compile(p)
		if err != nil {
			return nil, fmt.Errorf("middleware: invalid CORS origin pattern %q: %w", p, err)
		}
		cr.patterns = append(cr.patterns, re)
	}
	if !cr.allOrigins && len(cr.patterns) == 0 && len(cr.origins) == 1 {
		cr.singleOrigin = cr.origins[0]
	}
	return cr.middleware, nil
}

func (cr *cors) middleware(next http.Handler) http.Handler {
	return func(c *http.Ctx) error {
		if skip(c, cr.skip) || !cr.matches(c) {
			return next(c)
		}
		r := c.R
		if r.Method == stdhttp.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
			h := c.W.Header()
			cr.preflightHeaders(c, h)
			addVary(h, "Access-Control-Request-Method")
			return c.NoContent(stdhttp.StatusNoContent)
		}
		c.W.BeforeWriteHeader(func() {
			h := c.W.Header()
			if c.R.Method == stdhttp.MethodOptions {
				addVary(h, "Access-Control-Request-Method")
			}
			cr.actualHeaders(c, h)
		})
		return next(c)
	}
}

func (cr *cors) matches(c *http.Ctx) bool {
	paths := cr.paths
	if len(cr.pathsByHost) > 0 {
		if p, ok := cr.pathsByHost[c.Host()]; ok {
			paths = p
		}
	}
	return matchesPath(c, paths)
}

func (cr *cors) originAllowed(origin string) bool {
	if cr.allOrigins {
		return true
	}
	if slices.Contains(cr.origins, origin) {
		return true
	}
	for _, re := range cr.patterns {
		if re.MatchString(origin) {
			return true
		}
	}
	return false
}

func (cr *cors) allowOrigin(c *http.Ctx, h stdhttp.Header) bool {
	switch {
	case cr.allOrigins && !cr.credentials:
		h.Set("Access-Control-Allow-Origin", "*")
	case cr.singleOrigin != "":
		h.Set("Access-Control-Allow-Origin", cr.singleOrigin)
	default:
		if origin := c.R.Header.Get("Origin"); origin != "" && cr.originAllowed(origin) {
			h.Set("Access-Control-Allow-Origin", origin)
		}
		addVary(h, "Origin")
	}
	return h.Get("Access-Control-Allow-Origin") != ""
}

func (cr *cors) preflightHeaders(c *http.Ctx, h stdhttp.Header) {
	if !cr.allowOrigin(c, h) {
		return
	}
	if cr.credentials {
		h.Set("Access-Control-Allow-Credentials", "true")
	}
	if cr.allMethods {
		h.Set("Access-Control-Allow-Methods", strings.ToUpper(c.R.Header.Get("Access-Control-Request-Method")))
		addVary(h, "Access-Control-Request-Method")
	} else {
		h.Set("Access-Control-Allow-Methods", cr.methods)
	}
	if cr.allHeaders {
		if req := c.R.Header.Get("Access-Control-Request-Headers"); req != "" {
			h.Set("Access-Control-Allow-Headers", req)
		}
		addVary(h, "Access-Control-Request-Headers")
	} else {
		h.Set("Access-Control-Allow-Headers", cr.headers)
	}
	h.Set("Access-Control-Max-Age", cr.maxAge)
}

func (cr *cors) actualHeaders(c *http.Ctx, h stdhttp.Header) {
	if !cr.allowOrigin(c, h) {
		return
	}
	if cr.credentials {
		h.Set("Access-Control-Allow-Credentials", "true")
	}
	if cr.exposed != "" {
		h.Set("Access-Control-Expose-Headers", cr.exposed)
	}
}
