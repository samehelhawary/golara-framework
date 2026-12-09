package middleware

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	stdhttp "net/http"
	"strconv"
	"strings"
	"time"

	"github.com/samehelhawary/golara-framework/http"
)

// SetCacheHeaders ports the source framework's cache.headers middleware. The
// spec uses the source syntax, for example "public;max_age=2628000;etag" or
// "private;no_store". Supported directives: public, private, no_cache,
// no_store, no_transform, must_revalidate, proxy_revalidate, immutable,
// max_age=N, s_maxage=N, stale_while_revalidate=N, stale_if_error=N, etag
// (computed from the body), etag=value, last_modified=unix|date.
//
// It only applies to successful GET and HEAD responses. When the request's
// If-None-Match or If-Modified-Since shows the client copy is current, the
// response becomes 304 Not Modified without a body.
//
// The handler's output is buffered so the ETag can be computed, so do not
// use it on streaming routes (Stream, EventStream).
func SetCacheHeaders(spec string) http.Middleware {
	opts := parseCacheOptions(spec)
	return func(next http.Handler) http.Handler {
		return func(c *http.Ctx) error {
			if m := c.R.Method; m != stdhttp.MethodGet && m != stdhttp.MethodHead {
				return next(c)
			}
			buf := &bufferedWriter{header: c.W.Header()}
			prev := c.W.Swap(buf)
			err := next(c)
			c.W.Swap(prev)
			if err != nil && buf.status == 0 {
				return err // nothing was written; let the kernel render the error
			}
			status := buf.status
			if status == 0 {
				status = stdhttp.StatusOK
			}
			if status >= 200 && status < 300 && (buf.body.Len() > 0 || c.R.Method == stdhttp.MethodHead) {
				if applyCacheHeaders(c.R, buf.header, opts, buf.body.Bytes()) {
					status = stdhttp.StatusNotModified
				}
			}
			if status == stdhttp.StatusNotModified {
				for _, h := range []string{"Content-Type", "Content-Length", "Content-Encoding", "Content-Language", "Allow"} {
					buf.header.Del(h)
				}
				prev.WriteHeader(status)
				return err
			}
			prev.WriteHeader(status)
			if c.R.Method != stdhttp.MethodHead {
				_, _ = prev.Write(buf.body.Bytes())
			}
			return err
		}
	}
}

// CacheHeadersFactory returns a factory for the "cache.headers" alias; the
// alias parameters are the spec's directives, for example
// cache.headers:public;max_age=60;etag.
func CacheHeadersFactory() func(params []string) http.Middleware {
	return func(params []string) http.Middleware { return SetCacheHeaders(strings.Join(params, ",")) }
}

type cacheOptions struct {
	directives   []string // flag directives, already in header form
	values       map[string]string
	etag         bool
	etagValue    string
	lastModified time.Time
}

func parseCacheOptions(spec string) cacheOptions {
	o := cacheOptions{values: map[string]string{}}
	for part := range strings.SplitSeq(strings.TrimRight(spec, ";"), ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		key, val, hasVal := strings.Cut(part, "=")
		switch key {
		case "etag":
			if hasVal && val != "" {
				o.etagValue = val
			} else {
				o.etag = true
			}
		case "last_modified":
			if n, err := strconv.ParseInt(val, 10, 64); err == nil {
				o.lastModified = time.Unix(n, 0).UTC()
			} else if t, err := stdhttp.ParseTime(val); err == nil {
				o.lastModified = t
			} else if t, err := time.Parse(time.RFC3339, val); err == nil {
				o.lastModified = t
			}
		case "max_age", "s_maxage", "stale_while_revalidate", "stale_if_error":
			o.values[strings.ReplaceAll(key, "_", "-")] = val
		default:
			o.directives = append(o.directives, strings.ReplaceAll(key, "_", "-"))
		}
	}
	return o
}

// applyCacheHeaders sets Cache-Control, ETag and Last-Modified, and reports
// whether the client's copy is current (the response should be a 304).
func applyCacheHeaders(r *stdhttp.Request, h stdhttp.Header, o cacheOptions, body []byte) bool {
	var cc []string
	cc = append(cc, o.directives...)
	for _, k := range []string{"max-age", "s-maxage", "stale-while-revalidate", "stale-if-error"} {
		if v, ok := o.values[k]; ok {
			cc = append(cc, k+"="+v)
		}
	}
	if len(cc) > 0 {
		h.Set("Cache-Control", strings.Join(cc, ", "))
	}

	etag := h.Get("ETag")
	switch {
	case o.etagValue != "":
		etag = quoteETag(o.etagValue)
	case o.etag && etag == "" && len(body) > 0:
		sum := sha256.Sum256(body)
		etag = quoteETag(hex.EncodeToString(sum[:16]))
	}
	if etag != "" {
		h.Set("ETag", etag)
	}
	if !o.lastModified.IsZero() {
		h.Set("Last-Modified", o.lastModified.UTC().Format(stdhttp.TimeFormat))
	}
	return notModified(r, etag, o.lastModified)
}

func quoteETag(v string) string {
	if strings.HasPrefix(v, `"`) || strings.HasPrefix(v, `W/"`) {
		return v
	}
	return fmt.Sprintf("%q", v)
}

// notModified mirrors Symfony's Response::isNotModified: If-None-Match wins
// (weak comparison, "*" matches any), otherwise If-Modified-Since.
func notModified(r *stdhttp.Request, etag string, lastModified time.Time) bool {
	if inm := r.Header.Get("If-None-Match"); inm != "" {
		if etag == "" {
			return false
		}
		strip := func(s string) string { return strings.TrimPrefix(strings.TrimSpace(s), "W/") }
		for cand := range strings.SplitSeq(inm, ",") {
			if c := strings.TrimSpace(cand); c == "*" || strip(c) == strip(etag) {
				return true
			}
		}
		return false
	}
	if ims := r.Header.Get("If-Modified-Since"); ims != "" && !lastModified.IsZero() {
		if t, err := stdhttp.ParseTime(ims); err == nil {
			return !lastModified.Truncate(time.Second).After(t)
		}
	}
	return false
}

// bufferedWriter collects a response in memory.
type bufferedWriter struct {
	header stdhttp.Header
	status int
	body   bytes.Buffer
}

func (b *bufferedWriter) Header() stdhttp.Header { return b.header }

func (b *bufferedWriter) WriteHeader(status int) {
	if b.status == 0 {
		b.status = status
	}
}

func (b *bufferedWriter) Write(p []byte) (int, error) {
	if b.status == 0 {
		b.status = stdhttp.StatusOK
	}
	return b.body.Write(p)
}
