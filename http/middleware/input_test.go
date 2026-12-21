package middleware

import (
	"fmt"
	"io"
	stdhttp "net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/http"
)

func formPost(body string) *stdhttp.Request {
	r := httptest.NewRequest("POST", "/", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return r
}

func dump(keys ...string) http.Handler {
	return func(c *http.Ctx) error {
		var b strings.Builder
		for _, k := range keys {
			fmt.Fprintf(&b, "%s=%#v;", k, c.Input(k))
		}
		return c.String(200, b.String())
	}
}

func TestTrimStrings(t *testing.T) {
	body := "name=+ abc +&password=+secret+&current_password=+x+&keep=+k+&blank=+++"
	m := TrimStrings(TrimOptions{Except: []string{"keep"}})
	got := run(t, m, dump("name", "password", "current_password", "keep", "blank"), formPost(body)).Body.String()
	want := `name="abc";password=" secret ";current_password=" x ";keep=" k ";blank="";`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}

	skipAll := TrimStrings(TrimOptions{Skip: []func(*http.Ctx) bool{func(*http.Ctx) bool { return true }}})
	if got := run(t, skipAll, dump("name"), formPost(body)).Body.String(); got != `name="  abc  ";` {
		t.Errorf("skip: %s", got)
	}

	// Stacked with an earlier except list, both lists apply.
	pre := func(next http.Handler) http.Handler {
		return func(c *http.Ctx) error {
			o := c.InputOptions()
			o.TrimExcept = []string{"name"}
			c.SetInputOptions(o)
			return next(c)
		}
	}
	both := func(next http.Handler) http.Handler { return pre(m(next)) }
	if got := run(t, both, dump("name", "keep"), formPost(body)).Body.String(); got != `name="  abc  ";keep=" k ";` {
		t.Errorf("stacked: %s", got)
	}
}

func TestConvertEmptyStringsToNull(t *testing.T) {
	body := "a=&b=x&c=+"
	m := func(next http.Handler) http.Handler {
		return TrimStrings(TrimOptions{})(ConvertEmptyStringsToNull()(next))
	}
	if got := run(t, m, dump("a", "b", "c"), formPost(body)).Body.String(); got != `a=<nil>;b="x";c=<nil>;` {
		t.Errorf("got %s", got)
	}
	skipped := ConvertEmptyStringsToNull(func(*http.Ctx) bool { return true })
	if got := run(t, skipped, dump("a"), formPost(body)).Body.String(); got != `a="";` {
		t.Errorf("skip: %s", got)
	}
}

func TestValidatePostSize(t *testing.T) {
	m := ValidatePostSize(10)
	if got := run(t, m, ok, formPost("a=0123456789")).Code; got != 413 {
		t.Errorf("declared length over limit: %d", got)
	}
	if got := run(t, m, ok, formPost("a=1")).Code; got != 200 {
		t.Errorf("small body: %d", got)
	}
	// An undeclared length is capped while reading.
	r := formPost("a=0123456789abcdef")
	r.ContentLength = -1
	res := run(t, m, func(c *http.Ctx) error {
		if err := c.ParseInput(); err != nil {
			return err
		}
		return c.String(200, "read")
	}, r)
	if res.Code != 413 {
		t.Errorf("chunked body over limit: %d %s", res.Code, res.Body)
	}
	if got := run(t, ValidatePostSize(0), ok, formPost("a=0123456789")).Code; got != 200 {
		t.Errorf("disabled: %d", got)
	}
}

// countingBody is a request body that counts the bytes read from it.
type countingBody struct {
	r    io.Reader
	read int64
}

func (b *countingBody) Read(p []byte) (int, error) {
	n, err := b.r.Read(p)
	b.read += int64(n)
	return n, err
}

func (*countingBody) Close() error { return nil }

// A body over the limit is read before the 413, so a browser still sending
// it gets the page instead of a closed connection; one far over is not.
func TestValidatePostSizeReadsTheBodyFirst(t *testing.T) {
	for _, c := range []struct {
		size     int64
		wantRead bool
	}{{100, true}, {10 + PostSizeDrain + 1, false}} {
		body := &countingBody{r: io.LimitReader(zeros{}, c.size)}
		r := formPost("")
		r.Body, r.ContentLength = body, c.size
		if got := run(t, ValidatePostSize(10), ok, r).Code; got != 413 {
			t.Errorf("%d bytes: %d", c.size, got)
		}
		if read := body.read == c.size; read != c.wantRead {
			t.Errorf("%d bytes: read %d", c.size, body.read)
		}
	}
}

// zeros is an endless reader of zero bytes.
type zeros struct{}

func (zeros) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

func TestParseSize(t *testing.T) {
	cases := map[string]int64{"8M": 8 << 20, "512k": 512 << 10, "2G": 2 << 30, "100": 100, " 1 m ": 1 << 20}
	for in, want := range cases {
		if got, err := parseSize(in); err != nil || got != want {
			t.Errorf("%q = %d, %v", in, got, err)
		}
	}
	for _, bad := range []string{"", "M", "x1K"} {
		if _, err := parseSize(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestPrecognition(t *testing.T) {
	m := HandlePrecognitiveRequests()
	h := func(c *http.Ctx) error { return c.String(200, fmt.Sprint(Precognitive(c))) }
	res := run(t, m, h, req("POST", "/", "Precognition", "true")).Result()
	if res.Header.Get("Precognition") != "true" || res.Header.Get("Vary") != "Precognition" {
		t.Errorf("precognitive headers: %v", res.Header)
	}
	rec := run(t, m, func(c *http.Ctx) error {
		c.SetHeader("Vary", "Accept")
		return h(c)
	}, req("POST", "/"))
	if rec.Header().Get("Precognition") != "" || rec.Header().Get("Vary") != "Accept, Precognition" {
		t.Errorf("plain request headers: %v", rec.Header())
	}
	if rec.Body.String() != "false" {
		t.Errorf("Precognitive = %s", rec.Body)
	}
	// An empty response still gets the headers.
	res = run(t, m, func(*http.Ctx) error { return nil }, req("POST", "/", "Precognition", "true")).Result()
	if res.Header.Get("Precognition") != "true" {
		t.Error("empty response lost the Precognition header")
	}
}

func BenchmarkTrimStrings(b *testing.B) {
	m := TrimStrings(TrimOptions{})
	h := m(func(c *http.Ctx) error {
		_ = c.Input("name")
		return nil
	})
	w := &discard{h: stdhttp.Header{}}
	r := httptest.NewRequest("GET", "/?name=+abc+&email=+a@b.c+&password=+x+", nil)
	b.ReportAllocs()
	for b.Loop() {
		c := httpKit.Acquire(w, r)
		_ = h(c)
		httpKit.Release(c)
	}
}
