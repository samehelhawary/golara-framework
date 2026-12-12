package middleware

import (
	"context"
	stderrors "errors"
	"fmt"
	stdhttp "net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/cache/ratelimit"
	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

func newThrottle(opts ...ThrottleOption) (*Throttle, *ratelimit.Limiter) {
	rl := ratelimit.New(ratelimit.NewMemoryStore())
	return NewThrottle(rl, opts...), rl
}

func TestThrottleLimitsAndHeaders(t *testing.T) {
	clock := chrono.NewFake(epoch)
	th, _ := newThrottle()
	m := th.Factory([]string{"2", "1"})
	call := func() *httptest.ResponseRecorder {
		r := withClock(req("GET", "/"), clock)
		r.RemoteAddr = "192.0.2.1:1000"
		return run(t, m, ok, r)
	}
	for i, rem := range []string{"1", "0"} {
		res := call()
		if res.Code != 200 || res.Header().Get("X-RateLimit-Limit") != "2" || res.Header().Get("X-RateLimit-Remaining") != rem {
			t.Fatalf("request %d: %d %v", i+1, res.Code, res.Header())
		}
	}
	clock.Travel(15 * time.Second)
	res := call()
	if res.Code != 429 || res.Body.String() != "Too Many Attempts." {
		t.Fatalf("third request: %d %s", res.Code, res.Body)
	}
	h := res.Header()
	reset := fmt.Sprint(epoch.Unix() + 60)
	if h.Get("Retry-After") != "45" || h.Get("X-RateLimit-Reset") != reset || h.Get("X-RateLimit-Remaining") != "0" || h.Get("X-RateLimit-Limit") != "2" {
		t.Errorf("429 headers: %v", h)
	}
	clock.Travel(45 * time.Second)
	if res := call(); res.Code != 200 || res.Header().Get("X-RateLimit-Remaining") != "1" {
		t.Errorf("after the window: %d %v", res.Code, res.Header())
	}
}

func TestThrottleKeys(t *testing.T) {
	th, rl := newThrottle(ThrottleHashKeys(false))
	m := th.With(5, time.Minute, "pre:")
	r := req("GET", "/")
	r.RemoteAddr = "192.0.2.1:1"
	run(t, m, ok, r, func(c *http.Ctx) { httpKit.SetRoute(c, route{domain: "{acct}.test"}) })
	if n, _ := rl.Attempts(r.Context(), "pre:{acct}.test|192.0.2.1"); n != 1 {
		t.Errorf("readable key not used, attempts = %d", n)
	}

	th, rl = newThrottle(ThrottleUser(func(c *http.Ctx) (string, bool) { return "42", true }))
	run(t, th.With(5, time.Minute, ""), ok, req("GET", "/"))
	if n, _ := rl.Attempts(r.Context(), sha1Hex([]byte("42"))); n != 1 {
		t.Errorf("hashed user key not used, attempts = %d", n)
	}

	// No user and no route: the request cannot be signed.
	th, _ = newThrottle()
	res := run(t, th.With(5, time.Minute, ""), ok, req("GET", "/"), func(c *http.Ctx) { httpKit.SetRoute(c, nil) })
	if res.Code != 500 {
		t.Errorf("unsigned request: %d", res.Code)
	}
	if !stderrors.Is(ErrNoRequestSignature, ErrNoRequestSignature) || ErrNoRequestSignature.Error() == "" {
		t.Error("sentinel")
	}
}

func TestThrottleGuestUserLimits(t *testing.T) {
	authed := false
	th, _ := newThrottle(ThrottleUser(func(*http.Ctx) (string, bool) { return "u", authed }))
	m := th.Factory([]string{"1|3"})
	codes := func() []int {
		var out []int
		for range 3 {
			out = append(out, run(t, m, ok, req("GET", "/")).Code)
		}
		return out
	}
	if got := codes(); fmt.Sprint(got) != "[200 429 429]" {
		t.Errorf("guest: %v", got)
	}
	authed = true
	if got := codes(); fmt.Sprint(got) != "[200 200 200]" {
		t.Errorf("user: %v", got)
	}

	for _, params := range [][]string{{"abc"}, {"10", "x"}, {"NaN"}} {
		res := run(t, th.Factory(params), ok, req("GET", "/"))
		if res.Code != 500 {
			t.Errorf("%v: %d", params, res.Code)
		}
	}
	err := error(&MissingRateLimiterError{Name: "abc"})
	if err.Error() != "middleware: rate limiter [abc] is not defined" {
		t.Error(err)
	}
	// Defaults: 60 per minute.
	res := run(t, th.Factory(nil), ok, req("GET", "/"))
	if res.Header().Get("X-RateLimit-Limit") != "60" {
		t.Errorf("defaults: %v", res.Header())
	}
}

func TestThrottleNamedLimiters(t *testing.T) {
	th, rl := newThrottle()
	rl.For("uploads", func(c *http.Ctx) []ratelimit.Limit {
		return []ratelimit.Limit{ratelimit.PerMinute(3).By(c.IP()), ratelimit.PerMinute(1).By("global")}
	})
	rl.For("free", func(*http.Ctx) []ratelimit.Limit { return []ratelimit.Limit{ratelimit.None()} })
	rl.For("custom", func(*http.Ctx) []ratelimit.Limit {
		return []ratelimit.Limit{ratelimit.PerMinute(0).Response(func(c *http.Ctx, h stdhttp.Header) error {
			for k := range h {
				c.SetHeader(k, h.Get(k))
			}
			return c.JSON(429, map[string]string{"error": "slow down"})
		})}
	})

	m := th.Factory([]string{"uploads"})
	res := run(t, m, ok, req("GET", "/"))
	// The stricter limit wins the headers.
	if res.Code != 200 || res.Header().Get("X-RateLimit-Limit") != "1" || res.Header().Get("X-RateLimit-Remaining") != "0" {
		t.Errorf("first: %d %v", res.Code, res.Header())
	}
	if res := run(t, m, ok, req("GET", "/")); res.Code != 429 {
		t.Errorf("second: %d", res.Code)
	}
	if n, _ := rl.Attempts(context.Background(), md5Hex("uploads", "global")); n != 1 {
		t.Errorf("hashed named key: %d", n)
	}

	for range 3 {
		if res := run(t, th.Using("free"), ok, req("GET", "/")); res.Code != 200 || res.Header().Get("X-RateLimit-Limit") != "" {
			t.Errorf("unlimited: %d %v", res.Code, res.Header())
		}
	}
	res = run(t, th.Using("custom"), ok, req("GET", "/"))
	if res.Code != 429 || res.Body.String() != "{\"error\":\"slow down\"}" || res.Header().Get("Retry-After") == "" {
		t.Errorf("custom response: %d %q %v", res.Code, res.Body, res.Header())
	}
	if res := run(t, th.Using("missing"), ok, req("GET", "/")); res.Code != 500 {
		t.Errorf("missing named limiter: %d", res.Code)
	}

	th2, rl2 := newThrottle(ThrottleHashKeys(false))
	rl2.For("api", func(*http.Ctx) []ratelimit.Limit { return []ratelimit.Limit{ratelimit.PerMinute(5).By("k")} })
	run(t, th2.Using("api"), ok, req("GET", "/"))
	if n, _ := rl2.Attempts(req("GET", "/").Context(), "api:k"); n != 1 {
		t.Errorf("readable named key: %d", n)
	}
}

func TestThrottleAfterCallback(t *testing.T) {
	th, rl := newThrottle(ThrottleHashKeys(false))
	failures := func(status int) bool { return status >= 400 }
	rl.For("login", func(*http.Ctx) []ratelimit.Limit {
		return []ratelimit.Limit{ratelimit.PerMinute(2).By("ip").After(failures)}
	})
	m := th.Using("login")
	ctx := req("GET", "/").Context()
	attempts := func() int { n, _ := rl.Attempts(ctx, "login:ip"); return n }

	run(t, m, ok, req("POST", "/"))
	if attempts() != 0 {
		t.Error("a successful response counted")
	}
	run(t, m, func(*http.Ctx) error { return errors.HTTP(422) }, req("POST", "/"))
	run(t, m, func(c *http.Ctx) error { return c.String(401, "no") }, req("POST", "/"))
	if attempts() != 2 {
		t.Errorf("failed responses counted %d", attempts())
	}
	if res := run(t, m, ok, req("POST", "/")); res.Code != 429 {
		t.Errorf("limited after failures: %d", res.Code)
	}
	if got := responseStatus(func() *http.Ctx {
		c := httpKit.Acquire(httptest.NewRecorder(), req("GET", "/"))
		return c
	}(), nil); got != 200 {
		t.Errorf("default status = %d", got)
	}
}

type brokenStore struct {
	*ratelimit.MemoryStore
	failGet, failInc bool
}

var errStore = stderrors.New("store down")

func (b *brokenStore) Get(ctx context.Context, key string) (int, time.Time, error) {
	if b.failGet {
		return 0, time.Time{}, errStore
	}
	return b.MemoryStore.Get(ctx, key)
}

func (b *brokenStore) Increment(ctx context.Context, key string, n int, d time.Duration) (int, time.Time, error) {
	if b.failInc {
		return 0, time.Time{}, errStore
	}
	return b.MemoryStore.Increment(ctx, key, n, d)
}

func TestThrottleStoreErrors(t *testing.T) {
	bs := &brokenStore{MemoryStore: ratelimit.NewMemoryStore()}
	rl := ratelimit.New(bs)
	th := NewThrottle(rl, ThrottleHashKeys(false))
	m := th.With(1, time.Minute, "")

	bs.failGet = true
	if res := run(t, m, ok, req("GET", "/")); res.Code != 500 {
		t.Errorf("get failure: %d", res.Code)
	}
	bs.failGet, bs.failInc = false, true
	if res := run(t, m, ok, req("GET", "/")); res.Code != 500 {
		t.Errorf("hit failure: %d", res.Code)
	}

	rl.For("after", func(*http.Ctx) []ratelimit.Limit {
		return []ratelimit.Limit{ratelimit.PerMinute(1).By("a").After(func(int) bool { return true })}
	})
	if res := run(t, th.Using("after"), ok, req("GET", "/")); res.Code != 200 {
		t.Errorf("after hit failure after the response: %d", res.Code)
	}
	// The response is already out; the error is still returned.
	h := th.Using("after")(func(c *http.Ctx) error { return nil })
	c := httpKit.Acquire(httptest.NewRecorder(), req("GET", "/"))
	if err := h(c); !stderrors.Is(err, errStore) {
		t.Errorf("after hit error = %v", err)
	}
	httpKit.Release(c)

	// Remaining cannot be read when headers go out: they are left off.
	bs.failInc, bs.failGet = false, false
	h = th.Using("after")(func(c *http.Ctx) error {
		bs.failGet = true
		return c.String(200, "x")
	})
	rec := httptest.NewRecorder()
	c = httpKit.Acquire(rec, req("GET", "/"))
	_ = h(c)
	httpKit.Release(c)
	if rec.Header().Get("X-RateLimit-Limit") != "" {
		t.Error("headers set without a remaining count")
	}

	// AvailableIn failing while building the 429.
	bs.failGet = false
	bs2 := &brokenStore{MemoryStore: ratelimit.NewMemoryStore()}
	rl2 := ratelimit.New(&getAfterN{brokenStore: bs2, n: 1})
	m2 := NewThrottle(rl2).With(0, time.Minute, "")
	if res := run(t, m2, ok, req("GET", "/")); res.Code != 500 {
		t.Errorf("availableIn failure: %d", res.Code)
	}
}

// getAfterN fails every Get after the first n.
type getAfterN struct {
	*brokenStore
	n int
}

func (g *getAfterN) Get(ctx context.Context, key string) (int, time.Time, error) {
	if g.n <= 0 {
		return 0, time.Time{}, errStore
	}
	g.n--
	return g.brokenStore.Get(ctx, key)
}

func TestSetLimitHeadersKeepsStricter(t *testing.T) {
	h := stdhttp.Header{}
	setLimitHeaders(h, 10, 5)
	setLimitHeaders(h, 100, 50)
	if h.Get("X-RateLimit-Limit") != "10" || h.Get("X-RateLimit-Remaining") != "5" {
		t.Errorf("looser limit replaced stricter: %v", h)
	}
	setLimitHeaders(h, 3, 1)
	if h.Get("X-RateLimit-Limit") != "3" {
		t.Errorf("stricter limit ignored: %v", h)
	}
	h.Set("X-RateLimit-Remaining", "junk")
	setLimitHeaders(h, 7, 7)
	if h.Get("X-RateLimit-Limit") != "7" {
		t.Errorf("unparsable header kept: %v", h)
	}
}

func BenchmarkThrottle(b *testing.B) {
	th, _ := newThrottle()
	h := th.With(1<<62, time.Hour, "")(func(c *http.Ctx) error { return c.NoContent(204) })
	r := req("GET", "/api/ping")
	w := &discard{h: stdhttp.Header{}}
	rt := route{uri: "api/ping"}
	b.ReportAllocs()
	for b.Loop() {
		clear(w.h)
		c := httpKit.Acquire(w, r)
		httpKit.SetRoute(c, rt)
		_ = h(c)
		httpKit.Release(c)
	}
}
