package client

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	stdhttp "net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func newServer(t testing.TB) *httptest.Server {
	t.Helper()
	mux := stdhttp.NewServeMux()
	mux.HandleFunc("/hello", func(w stdhttp.ResponseWriter, _ *stdhttp.Request) { _, _ = io.WriteString(w, "hello") })
	mux.HandleFunc("/redirect/{n}", func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		var n int
		_, _ = fmt.Sscan(r.PathValue("n"), &n)
		if n <= 0 {
			_, _ = io.WriteString(w, "landed")
			return
		}
		stdhttp.Redirect(w, r, fmt.Sprintf("/redirect/%d", n-1), stdhttp.StatusFound)
	})
	mux.HandleFunc("/slow", func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		select {
		case <-time.After(2 * time.Second):
		case <-r.Context().Done():
		}
		_, _ = io.WriteString(w, "late")
	})
	mux.HandleFunc("/cookies", func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		stdhttp.SetCookie(w, &stdhttp.Cookie{Name: "set", Value: "by-server"})
		c, err := r.Cookie("foo")
		if err != nil {
			_, _ = io.WriteString(w, "none")
			return
		}
		_, _ = io.WriteString(w, c.Value)
	})
	mux.HandleFunc("/upload", func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			stdhttp.Error(w, err.Error(), 400)
			return
		}
		f, h, err := r.FormFile("doc")
		if err != nil {
			stdhttp.Error(w, err.Error(), 400)
			return
		}
		b, _ := io.ReadAll(f)
		_, _ = fmt.Fprintf(w, "%s|%s|%s", r.FormValue("title"), h.Filename, b)
	})
	mux.HandleFunc("/echo", func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		b, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", r.Header.Get("Content-Type"))
		_, _ = w.Write(b)
	})
	mux.HandleFunc("/digest", digestHandler("user", "secret"))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// digestHandler checks RFC 2617 MD5 digest credentials.
func digestHandler(user, pass string) stdhttp.HandlerFunc {
	const realm, nonce, opaque = "golara", "abc123", "xyz"
	md := func(s string) string { h := md5.Sum([]byte(s)); return hex.EncodeToString(h[:]) }
	return func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		auth := r.Header.Get("Authorization")
		if !strings.HasPrefix(auth, "Digest ") {
			w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Digest realm="%s", qop="auth,auth-int", nonce="%s", opaque="%s"`, realm, nonce, opaque))
			w.WriteHeader(401)
			return
		}
		p := parseChallenge(auth[len("Digest "):])
		ha1 := md(user + ":" + realm + ":" + pass)
		ha2 := md(r.Method + ":" + p["uri"])
		want := md(ha1 + ":" + nonce + ":" + p["nc"] + ":" + p["cnonce"] + ":" + p["qop"] + ":" + ha2)
		if p["response"] != want || p["opaque"] != opaque || p["username"] != user {
			w.WriteHeader(403)
			return
		}
		b, _ := io.ReadAll(r.Body)
		_, _ = fmt.Fprintf(w, "welcome %s", b)
	}
}

func TestAgainstRealServer(t *testing.T) {
	ctx := t.Context()
	srv := newServer(t)
	f := NewFactory()

	t.Run("redirects", func(t *testing.T) {
		// Source: HttpClientTest::testTooManyRedirectsExceptionConvertedToConnectionException
		r := mustOK(t)(f.New().Get(ctx, srv.URL+"/redirect/3"))
		if r.Body() != "landed" || r.EffectiveURI().Path != "/redirect/0" {
			t.Errorf("followed = %q %v", r.Body(), r.EffectiveURI())
		}
		r = mustOK(t)(f.New().WithoutRedirecting().Get(ctx, srv.URL+"/redirect/3"))
		if !r.Found() || r.Header("Location") != "/redirect/2" {
			t.Errorf("not followed = %d", r.Status())
		}
		var cerr *ConnectionError
		if _, err := f.New().MaxRedirects(2).Get(ctx, srv.URL+"/redirect/5"); !errors.As(err, &cerr) || !errors.Is(err, errTooManyRedirects) {
			t.Errorf("too many redirects: %v", err)
		}
	})

	t.Run("timeout", func(t *testing.T) {
		start := time.Now()
		_, err := f.New().Timeout(50*time.Millisecond).Get(ctx, srv.URL+"/slow")
		var cerr *ConnectionError
		if !errors.As(err, &cerr) || !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > time.Second {
			t.Errorf("timeout: %v", err)
		}
	})

	t.Run("connection refused", func(t *testing.T) {
		dead := httptest.NewServer(stdhttp.NotFoundHandler())
		url := dead.URL
		dead.Close()
		var cerr *ConnectionError
		if _, err := f.New().ConnectTimeout(time.Second).Get(ctx, url); !errors.As(err, &cerr) {
			t.Errorf("refused: %v", err)
		}
		if _, err := f.New().Get(ctx, "http://[::1"); err == nil {
			t.Error("invalid URL should fail")
		}
	})

	t.Run("cookies", func(t *testing.T) {
		// Source: HttpClientTest::testWithCookies
		r := mustOK(t)(f.New().WithCookies(map[string]string{"foo": "bar"}, srv.URL).Get(ctx, srv.URL+"/cookies"))
		if r.Body() != "bar" {
			t.Errorf("cookie sent = %q", r.Body())
		}
		cs := r.Cookies()
		if len(cs) != 2 || cs[0].Name != "foo" || cs[0].Domain != srv.URL || cs[1].Name != "set" {
			t.Errorf("cookies = %v", cs)
		}
		r = mustOK(t)(f.New().WithCookies(map[string]string{"foo": "bar"}, "other.test").Get(ctx, srv.URL+"/cookies"))
		if r.Body() != "none" {
			t.Errorf("cookie for another domain was sent: %q", r.Body())
		}
		r = mustOK(t)(f.New().WithCookies(map[string]string{"foo": "all"}, "").Get(ctx, srv.URL+"/cookies"))
		if r.Body() != "all" {
			t.Errorf("cookie for every domain = %q", r.Body())
		}
	})

	t.Run("multipart", func(t *testing.T) {
		r := mustOK(t)(f.New().Attach("doc", []byte("contents"), "doc.txt").Post(ctx, srv.URL+"/upload", map[string]any{"title": "Doc"}))
		if r.Body() != "Doc|doc.txt|contents" {
			t.Errorf("upload = %q", r.Body())
		}
	})

	t.Run("digest", func(t *testing.T) {
		r := mustOK(t)(f.New().WithDigestAuth("user", "secret").Post(ctx, srv.URL+"/digest", "body"))
		if r.Body() != `welcome "body"` {
			t.Errorf("digest = %d %q", r.Status(), r.Body())
		}
		r = mustOK(t)(f.New().WithDigestAuth("user", "wrong").Get(ctx, srv.URL+"/digest"))
		if r.Status() != 403 {
			t.Errorf("wrong digest = %d", r.Status())
		}
		r = mustOK(t)(f.New().WithDigestAuth("user", "secret").Get(ctx, srv.URL+"/hello"))
		if r.Body() != "hello" {
			t.Error("digest without challenge")
		}
	})

	t.Run("stream and sink", func(t *testing.T) {
		r := mustOK(t)(f.New().Stream().Post(ctx, srv.URL+"/echo", "streamed"))
		b, err := io.ReadAll(r.Reader())
		if err != nil || string(b) != `"streamed"` || r.Close() != nil {
			t.Errorf("stream = %q %v", b, err)
		}
		r = mustOK(t)(f.New().Stream().Post(ctx, srv.URL+"/echo", "lazy"))
		first := r.Body()
		if first != `"lazy"` || r.Body() != first {
			t.Error("Body on a stream reads it once and keeps it")
		}
		r = mustOK(t)(f.New().Stream().DontTruncateExceptions().Get(ctx, srv.URL+"/nope"))
		if msg := r.ToError().Error(); msg != "HTTP request returned status code 404" {
			t.Errorf("streamed error message = %q", msg)
		}
		_ = r.Close()
		var buf bytes.Buffer
		r = mustOK(t)(f.New().Sink(&buf).Get(ctx, srv.URL+"/hello"))
		if buf.String() != "hello" || r.Body() != "" {
			t.Errorf("sink = %q, body %q", buf.String(), r.Body())
		}
	})

	t.Run("tls", func(t *testing.T) {
		tlsSrv := httptest.NewUnstartedServer(stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, _ *stdhttp.Request) {
			_, _ = io.WriteString(w, "secure")
		}))
		tlsSrv.Config.ErrorLog = log.New(io.Discard, "", 0) // the rejected handshake is expected
		tlsSrv.StartTLS()
		defer tlsSrv.Close()
		var cerr *ConnectionError
		if _, err := f.New().Get(ctx, tlsSrv.URL); !errors.As(err, &cerr) {
			t.Errorf("unverified certificate should fail: %v", err)
		}
		r := mustOK(t)(f.New().WithoutVerifying().Get(ctx, tlsSrv.URL))
		if r.Body() != "secure" {
			t.Errorf("insecure = %q", r.Body())
		}
		// The same settings reuse one transport.
		if f.transport(true, DefaultConnectTimeout) != f.transport(true, DefaultConnectTimeout) {
			t.Error("transports should be cached")
		}
	})

	t.Run("custom transports", func(t *testing.T) {
		var calls atomic.Int32
		rt := RoundTripperFunc(func(r *stdhttp.Request) (*stdhttp.Response, error) {
			calls.Add(1)
			return stdhttp.DefaultTransport.RoundTrip(r)
		})
		mustOK(t)(NewFactory(WithBaseTransport(rt)).New().Get(ctx, srv.URL+"/hello"))
		mustOK(t)(f.New().WithTransport(rt).Timeout(0).Get(ctx, srv.URL+"/hello"))
		if calls.Load() != 2 {
			t.Errorf("custom transport calls = %d", calls.Load())
		}
	})
}

func TestDigestDetails(t *testing.T) {
	req := httptest.NewRequest("GET", "http://x/p?q=1", nil)
	for _, algo := range []string{"MD5", "SHA-256", "MD5-sess"} {
		auth, ok := digestAuthorization(req, "u", "p", map[string]string{"realm": "r", "nonce": "n", "algorithm": algo})
		if !ok || !strings.Contains(auth, "algorithm="+algo) || strings.Contains(auth, "qop=") {
			t.Errorf("%s: %q", algo, auth)
		}
	}
	if _, ok := digestAuthorization(req, "u", "p", map[string]string{"algorithm": "SHA-512"}); ok {
		t.Error("unsupported algorithm")
	}
	p := parseChallenge(`realm="a b", nonce=plain, qop="auth", stale=false, broken="unterminated`)
	if p["realm"] != "a b" || p["nonce"] != "plain" || p["stale"] != "false" || p["broken"] != "unterminated" {
		t.Errorf("challenge = %v", p)
	}
	if len(parseChallenge("garbage")) != 0 {
		t.Error("garbage challenge")
	}
	// A challenge that is not Digest, or with an unsupported algorithm, keeps the 401.
	for _, header := range []string{`Basic realm="x"`, `Digest realm="x", algorithm=SHA-512`} {
		d := &digestTransport{user: "u", pass: "p", next: RoundTripperFunc(func(r *stdhttp.Request) (*stdhttp.Response, error) {
			return &stdhttp.Response{StatusCode: 401, Header: stdhttp.Header{"Www-Authenticate": {header}}, Body: stdhttp.NoBody, Request: r}, nil
		})}
		resp, err := d.RoundTrip(httptest.NewRequest("GET", "http://x/", nil))
		if err != nil || resp.StatusCode != 401 {
			t.Errorf("%s: %v", header, err)
		}
	}
}

func TestPool(t *testing.T) {
	// Source: HttpClientTest::testMultipleRequestsAreSentInThePool,
	// testMultipleRequestsAreSentInThePoolWithKeys, testMiddlewareRunsInPool,
	// testPoolConcurrency, testRequestExceptionReturnedWhenRetriesExhaustedInPool
	ctx := t.Context()
	f := NewFactory().Fake(FakeMap{
		"200.com/*":  200,
		"400.com/*":  400,
		"500.com/*":  500,
		"down.com/*": FailedConnection(),
	})
	var running, peak atomic.Int32
	f.GlobalMiddleware(func(next stdhttp.RoundTripper) stdhttp.RoundTripper {
		return RoundTripperFunc(func(r *stdhttp.Request) (*stdhttp.Response, error) {
			n := running.Add(1)
			for {
				p := peak.Load()
				if n <= p || peak.CompareAndSwap(p, n) {
					break
				}
			}
			time.Sleep(5 * time.Millisecond)
			defer running.Add(-1)
			return next.RoundTrip(r)
		})
	})
	res := f.Pool(ctx, func(p *Pool) {
		_, _ = p.As("ok").Get(ctx, "https://200.com/")
		_, _ = p.Request().Get(ctx, "https://400.com/")
		_, _ = p.As("server").Retry(2, 0).Get(ctx, "https://500.com/")
		_, _ = p.As("down").Get(ctx, "https://down.com/")
	}, Concurrency(2))
	if strings.Join(res.Keys(), ",") != "ok,1,server,down" || res.Len() != 4 || len(res.All()) != 4 {
		t.Errorf("keys = %v", res.Keys())
	}
	if res.Response("ok").Status() != 200 || res.Response("1").Status() != 400 {
		t.Error("pool statuses")
	}
	var rerr *RequestError
	if !errors.As(res.Err("server"), &rerr) {
		t.Errorf("retries exhausted in pool: %v", res.Err("server"))
	}
	var cerr *ConnectionError
	if !errors.As(res.Err("down"), &cerr) {
		t.Errorf("connection error in pool: %v", res.Err("down"))
	}
	if r, err := res.Get("missing"); r != nil || err != nil {
		t.Error("missing key")
	}
	if peak.Load() > 2 {
		t.Errorf("concurrency peak = %d", peak.Load())
	}
	f.AssertSentCount(t, 4)

	cctx, cancel := context.WithCancel(ctx)
	cancel()
	res = f.Pool(cctx, func(p *Pool) {
		for range 3 {
			_, _ = p.Request().Get(cctx, "https://200.com/")
		}
	}, Concurrency(1))
	for _, r := range res.All() {
		if r.Err == nil {
			t.Error("canceled pool requests should fail")
		}
	}
}

func TestBatch(t *testing.T) {
	ctx := t.Context()
	f := NewFactory().Fake(FakeMap{"ok.com/*": 200, "bad.com/*": 500})
	var events []string
	b := f.Batch(func(p *Pool) {
		_, _ = p.As("a").Get(ctx, "https://ok.com/")
		_, _ = p.As("b").Get(ctx, "https://bad.com/")
	}).Concurrency(1).
		Before(func(b *Batch) { events = append(events, fmt.Sprintf("before:%d", b.TotalRequests())) }).
		Progress(func(_ *Batch, key string, _ *Response) { events = append(events, "progress:"+key) }).
		Catch(func(_ *Batch, key string, r *Response, _ error) {
			events = append(events, fmt.Sprintf("catch:%s:%d", key, r.Status()))
		}).
		Then(func(*Batch, *PoolResults) { events = append(events, "then") }).
		Finally(func(b *Batch, _ *PoolResults) {
			events = append(events, fmt.Sprintf("finally:%d:%d", b.ProcessedRequests(), b.FailedRequests()))
		})
	res := b.Send(ctx)
	if res.Len() != 2 || !b.HasFailures() {
		t.Error("batch results")
	}
	got := strings.Join(events, ",")
	if got != "before:2,progress:a,catch:b:500,finally:2:1" {
		t.Errorf("events = %s", got)
	}
	events = nil
	f.Batch(func(p *Pool) { _, _ = p.Request().Get(ctx, "https://ok.com/") }).
		Then(func(*Batch, *PoolResults) { events = append(events, "then") }).Send(ctx)
	if strings.Join(events, ",") != "then" {
		t.Errorf("then events = %v", events)
	}
}

func BenchmarkFakeGet(b *testing.B) {
	f := NewFactory().Fake(FakeMap{"*": "ok"})
	ctx := context.Background()
	b.ReportAllocs()
	for b.Loop() {
		if _, err := f.New().Get(ctx, "https://example.com/users"); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkGetLocalServer(b *testing.B) {
	srv := newServer(b)
	f := NewFactory()
	ctx := context.Background()
	b.ReportAllocs()
	for b.Loop() {
		if _, err := f.New().Get(ctx, srv.URL+"/hello"); err != nil {
			b.Fatal(err)
		}
	}
}
