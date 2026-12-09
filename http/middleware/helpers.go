package middleware

import (
	stdhttp "net/http"
	"strings"

	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/support/str"
)

// addVary adds value to the Vary header unless it is already listed.
func addVary(h stdhttp.Header, value string) {
	vals := h.Values("Vary")
	if len(vals) == 0 {
		h.Set("Vary", value)
		return
	}
	joined := strings.Join(vals, ", ")
	for part := range strings.SplitSeq(joined, ",") {
		if strings.EqualFold(strings.TrimSpace(part), value) {
			return
		}
	}
	h.Set("Vary", joined+", "+value)
}

// pathPattern is a compiled path pattern. Most patterns are exact paths or
// "prefix/*"; those are matched without globbing.
type pathPattern struct {
	raw    string
	kind   uint8  // patExact, patPrefix or patGlob
	prefix string // for patPrefix: raw without the trailing '*'
	full   bool   // also matched against the full URL
}

const (
	patExact uint8 = iota
	patPrefix
	patGlob
)

// normalizePaths prepares path patterns the way the source framework's
// path matching does (surrounding slashes trimmed, "/" kept) and compiles
// them.
func normalizePaths(paths []string) []pathPattern {
	out := make([]pathPattern, len(paths))
	for i, p := range paths {
		if p != "/" {
			p = strings.Trim(p, "/")
		}
		pp := pathPattern{raw: p, full: strings.Contains(p, "://") || strings.HasPrefix(p, "*")}
		switch star := strings.IndexByte(p, '*'); {
		case star < 0:
			pp.kind = patExact
		case star == len(p)-1:
			pp.kind, pp.prefix = patPrefix, p[:star]
		default:
			pp.kind = patGlob
		}
		out[i] = pp
	}
	return out
}

func (pp *pathPattern) match(v string) bool {
	switch pp.kind {
	case patExact:
		return v == pp.raw
	case patPrefix:
		return strings.HasPrefix(v, pp.prefix)
	}
	return str.Is(pp.raw, v)
}

// matchesPath reports whether the request path or its full URL matches
// one of the patterns.
func matchesPath(c *http.Ctx, patterns []pathPattern) bool {
	if len(patterns) == 0 {
		return false
	}
	path := c.Path()
	full := ""
	for i := range patterns {
		pp := &patterns[i]
		if pp.match(path) {
			return true
		}
		if pp.full {
			if full == "" {
				full = c.FullURL()
			}
			if pp.match(full) {
				return true
			}
		}
	}
	return false
}

// skip reports whether any of the callbacks asks to skip the middleware.
func skip(c *http.Ctx, fns []func(c *http.Ctx) bool) bool {
	for _, fn := range fns {
		if fn(c) {
			return true
		}
	}
	return false
}
