package pagination

import (
	"context"
	"maps"
	stdhttp "net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
)

// Resolvers read the current page, cursor, path and query string. The
// defaults read the request carried by ctx; the Set*Resolver functions
// replace them, like the source framework's currentPageResolver and
// friends. Set them at boot: they are process-wide.
var (
	pathResolver   atomic.Pointer[func(ctx context.Context) string]
	pageResolver   atomic.Pointer[func(ctx context.Context, pageName string) int]
	queryResolver  atomic.Pointer[func(ctx context.Context) []Param]
	cursorResolver atomic.Pointer[func(ctx context.Context, cursorName string) *Cursor]
)

// SetCurrentPathResolver replaces how the current path is resolved; nil
// restores the default.
func SetCurrentPathResolver(fn func(ctx context.Context) string) { storeFn(&pathResolver, fn) }

// SetCurrentPageResolver replaces how the current page is resolved; nil
// restores the default.
func SetCurrentPageResolver(fn func(ctx context.Context, pageName string) int) {
	storeFn(&pageResolver, fn)
}

// SetQueryStringResolver replaces how the query string used by
// WithQueryString is resolved; nil restores the default.
func SetQueryStringResolver(fn func(ctx context.Context) []Param) { storeFn(&queryResolver, fn) }

// SetCurrentCursorResolver replaces how the current cursor is resolved;
// nil restores the default.
func SetCurrentCursorResolver(fn func(ctx context.Context, cursorName string) *Cursor) {
	storeFn(&cursorResolver, fn)
}

// storeFn stores fn; a nil fn is stored too, and loaders treat it as unset.
func storeFn[F any](p *atomic.Pointer[F], fn F) { p.Store(&fn) }

// ResolveCurrentPath returns the current path: the request URL without
// its query string, or "/" without a request.
func ResolveCurrentPath(ctx context.Context) string {
	if fn := pathResolver.Load(); fn != nil && *fn != nil {
		return (*fn)(ctx)
	}
	if ctx == nil {
		return "/"
	}
	if u, ok := ctx.(interface{ URL() string }); ok {
		return u.URL()
	}
	if r := requestFrom(ctx); r != nil {
		return requestURL(r)
	}
	return "/"
}

// ResolveCurrentPage returns the current page: the pageName input of the
// request when it is an integer of at least 1, otherwise 1.
func ResolveCurrentPage(ctx context.Context, pageName string) int {
	if fn := pageResolver.Load(); fn != nil && *fn != nil {
		return (*fn)(ctx, pageName)
	}
	if n, ok := validInt(input(ctx, pageName)); ok && n >= 1 {
		return n
	}
	return 1
}

// ResolveQueryString returns the current request's query parameters, in
// request order, or nil without a request.
func ResolveQueryString(ctx context.Context) []Param {
	if fn := queryResolver.Load(); fn != nil && *fn != nil {
		return (*fn)(ctx)
	}
	if ctx == nil {
		return nil
	}
	if r := requestFrom(ctx); r != nil {
		return parseQuery(r.URL.RawQuery)
	}
	if q, ok := ctx.(interface{ QueryAll() map[string]any }); ok {
		all := q.QueryAll()
		out := make([]Param, 0, len(all))
		for _, k := range slices.Sorted(maps.Keys(all)) {
			out = append(out, Param{Key: k, Value: all[k]})
		}
		return out
	}
	return nil
}

// ResolveCurrentCursor returns the cursor in the cursorName input of the
// request, or nil.
func ResolveCurrentCursor(ctx context.Context, cursorName string) *Cursor {
	if fn := cursorResolver.Load(); fn != nil && *fn != nil {
		return (*fn)(ctx, cursorName)
	}
	return DecodeCursor(input(ctx, cursorName))
}

type requestKey struct{}

// WithRequest returns a context carrying r, for the default resolvers.
// The framework's *http.Ctx needs no wrapping.
func WithRequest(ctx context.Context, r *stdhttp.Request) context.Context {
	return context.WithValue(ctx, requestKey{}, r)
}

func requestFrom(ctx context.Context) *stdhttp.Request {
	r, _ := ctx.Value(requestKey{}).(*stdhttp.Request)
	return r
}

// input reads a request input (query string first, then a parsed form).
func input(ctx context.Context, key string) string {
	if ctx == nil {
		return ""
	}
	if r := requestFrom(ctx); r != nil {
		if v := r.URL.Query().Get(key); v != "" {
			return v
		}
		if r.PostForm != nil {
			return r.PostForm.Get(key)
		}
		return ""
	}
	if in, ok := ctx.(interface {
		InputString(key string, def ...string) string
	}); ok {
		return in.InputString(key)
	}
	return ""
}

// requestURL is the request URL without the query string or a trailing
// slash, like the source framework's Request::url.
func requestURL(r *stdhttp.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return strings.TrimRight(scheme+"://"+r.Host+r.URL.EscapedPath(), "/")
}

// parseQuery splits a raw query string into ordered parameters. Repeated
// keys and "key[]" names keep their raw names.
func parseQuery(raw string) []Param {
	var out []Param
	for part := range strings.SplitSeq(raw, "&") {
		if part == "" {
			continue
		}
		k, v, _ := strings.Cut(part, "=")
		key, err := url.QueryUnescape(k)
		if err != nil {
			key = k
		}
		val, err := url.QueryUnescape(v)
		if err != nil {
			val = v
		}
		out = append(out, Param{Key: key, Value: val})
	}
	return out
}

// validInt reports whether s is an integer the way PHP's
// FILTER_VALIDATE_INT accepts it: optional surrounding whitespace, an
// optional sign and no leading zeros.
func validInt(s string) (int, bool) {
	s = strings.TrimSpace(s)
	digits := strings.TrimLeft(s, "+-")
	if digits == "" || len(s)-len(digits) > 1 {
		return 0, false
	}
	if len(digits) > 1 && digits[0] == '0' {
		return 0, false
	}
	n, err := strconv.Atoi(s)
	return n, err == nil
}
