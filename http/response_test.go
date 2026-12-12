package http

import (
	"context"
	stderrors "errors"
	"io"
	stdhttp "net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/errors"
)

func TestTextResponses(t *testing.T) {
	// Source: HttpResponseTest::testHeader, testWithHeaders, testSetAndRetrieveStatusCode
	tests := []struct {
		name   string
		run    func(c *Ctx) error
		status int
		ctype  string
		body   string
	}{
		{"string", func(c *Ctx) error { return c.String(0, "hi") }, 200, "text/plain; charset=utf-8", "hi"},
		{"html", func(c *Ctx) error { return c.HTML(201, "<b>x</b>") }, 201, "text/html; charset=utf-8", "<b>x</b>"},
		{"blob", func(c *Ctx) error { return c.Blob(200, "image/png", []byte{1, 2}) }, 200, "image/png", "\x01\x02"},
		{"pending status", func(c *Ctx) error { return c.Status(418).String(0, "tea") }, 418, "text/plain; charset=utf-8", "tea"},
		{"explicit content type kept", func(c *Ctx) error { return c.SetHeader("Content-Type", "text/csv").String(0, "a,b") }, 200, "text/csv", "a,b"},
		{"no content", func(c *Ctx) error { return c.NoContent(0) }, 204, "", ""},
		{"redirect", func(c *Ctx) error { return c.Redirect(0, "/login") }, 302, "", ""},
		{"redirect 301", func(c *Ctx) error { return c.Redirect(301, "https://x.test") }, 301, "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, rec := newCtx(t, req("GET", "/", nil))
			if err := tt.run(c); err != nil {
				t.Fatal(err)
			}
			if rec.Code != tt.status || rec.Header().Get("Content-Type") != tt.ctype || rec.Body.String() != tt.body {
				t.Errorf("status=%d ctype=%q body=%q", rec.Code, rec.Header().Get("Content-Type"), rec.Body.String())
			}
			if c.W.Status() != tt.status || c.W.Size() != int64(len(tt.body)) || !c.W.Written() {
				t.Errorf("writer tracking: status=%d size=%d", c.W.Status(), c.W.Size())
			}
		})
	}
	c, rec := newCtx(t, req("GET", "/", nil))
	c.AddHeader("X-A", "1").AddHeader("X-A", "2").SetHeader("X-B", "b")
	_ = c.Redirect(0, "/next")
	if rec.Header().Get("Location") != "/next" || len(rec.Header().Values("X-A")) != 2 || rec.Header().Get("X-B") != "b" {
		t.Errorf("headers = %v", rec.Header())
	}
}

func TestJSONResponses(t *testing.T) {
	// Source: HttpJsonResponseTest::testSetAndRetrieveData, testSetAndRetrieveStatusCode,
	// testInvalidArgumentExceptionOnJsonError; HttpResponseTest::testJsonResponsesAreConvertedAndHeadersAreSet
	c, rec := newCtx(t, req("GET", "/", nil))
	if err := c.JSON(201, map[string]any{"foo": "bar", "html": "<a>&", "path": "a/b"}); err != nil {
		t.Fatal(err)
	}
	if rec.Code != 201 || rec.Header().Get("Content-Type") != "application/json" || rec.Body.String() != `{"foo":"bar","html":"<a>&","path":"a/b"}` {
		t.Errorf("json: %d %q %s", rec.Code, rec.Header().Get("Content-Type"), rec.Body.String())
	}

	bad, badRec := newCtx(t, req("GET", "/", nil))
	if err := bad.JSON(200, map[string]any{"f": func() {}}); err == nil || badRec.Code != 200 || badRec.Body.Len() != 0 || bad.W.Written() {
		t.Errorf("unencodable JSON must fail before writing: %v", err)
	}

	p, pRec := newCtx(t, req("GET", "/", nil))
	if err := p.JSONP(0, "app.cb", []int{1}); err != nil {
		t.Fatal(err)
	}
	if pRec.Body.String() != "/**/app.cb([1]);" || pRec.Header().Get("Content-Type") != "text/javascript" {
		t.Errorf("jsonp: %s", pRec.Body.String())
	}
	if err := p.JSONP(0, "alert(1)", 1); errors.StatusOf(err) != 400 {
		t.Errorf("bad callback = %v", err)
	}
	if err := p.JSONP(0, "ok", func() {}); err == nil {
		t.Error("unencodable JSONP must fail")
	}
}

func TestStreams(t *testing.T) {
	c, rec := newCtx(t, req("GET", "/", nil))
	err := c.Stream(0, "text/plain", func(w io.Writer) error {
		_, err := io.WriteString(w, "chunk")
		return err
	})
	if err != nil || rec.Body.String() != "chunk" || !rec.Flushed {
		t.Errorf("Stream: %v %q flushed=%v", err, rec.Body.String(), rec.Flushed)
	}

	j, jRec := newCtx(t, req("GET", "/", nil))
	if err := StreamJSON(j, 0, slices.Values([]map[string]int{{"a": 1}, {"a": 2}})); err != nil {
		t.Fatal(err)
	}
	if jRec.Body.String() != `[{"a":1},{"a":2}]` {
		t.Errorf("StreamJSON = %s", jRec.Body.String())
	}
	e, eRec := newCtx(t, req("GET", "/", nil))
	if err := StreamJSON(e, 0, slices.Values([]int{})); err != nil || eRec.Body.String() != "[]" {
		t.Errorf("empty StreamJSON = %s", eRec.Body.String())
	}
	bad, _ := newCtx(t, req("GET", "/", nil))
	if err := StreamJSON(bad, 0, slices.Values([]any{func() {}})); err == nil {
		t.Error("unencodable item must fail")
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	gone, _ := newCtx(t, req("GET", "/", nil).WithContext(ctx))
	if err := StreamJSON(gone, 0, slices.Values([]int{1})); !stderrors.Is(err, context.Canceled) {
		t.Errorf("cancelled StreamJSON = %v", err)
	}
}

func TestEventStream(t *testing.T) {
	c, rec := newCtx(t, req("GET", "/", nil))
	err := c.EventStream(func(send func(Event) error) error {
		if err := send(Event{ID: "1", Event: "update", Data: map[string]int{"n": 1}, Retry: 2 * time.Second}); err != nil {
			return err
		}
		if err := send(Event{Data: "line1\nline2"}); err != nil {
			return err
		}
		if err := send(Event{Data: []byte("raw")}); err != nil {
			return err
		}
		return send(Event{Event: "ping"})
	})
	if err != nil {
		t.Fatal(err)
	}
	want := "id: 1\nevent: update\nretry: 2000\ndata: {\"n\":1}\n\n" +
		"data: line1\ndata: line2\n\n" +
		"data: raw\n\n" +
		"event: ping\ndata: \n\n"
	if rec.Body.String() != want {
		t.Errorf("SSE body:\n%q\nwant\n%q", rec.Body.String(), want)
	}
	if rec.Header().Get("Content-Type") != "text/event-stream" || rec.Header().Get("Cache-Control") != "no-cache" {
		t.Errorf("SSE headers = %v", rec.Header())
	}

	bad, _ := newCtx(t, req("GET", "/", nil))
	if err := bad.EventStream(func(send func(Event) error) error { return send(Event{Data: func() {}}) }); err == nil {
		t.Error("unencodable event data must fail")
	}

	ctx, cancel := context.WithCancel(context.Background())
	gone, _ := newCtx(t, req("GET", "/", nil).WithContext(ctx))
	sent := 0
	err = gone.EventStream(func(send func(Event) error) error {
		for i := 0; ; i++ {
			if i == 2 {
				cancel()
			}
			if err := send(Event{Data: "x"}); err != nil {
				return err
			}
			sent++
		}
	})
	if !stderrors.Is(err, context.Canceled) || sent != 2 {
		t.Errorf("stream after disconnect: err=%v sent=%d", err, sent)
	}
}

func TestFileAndDownload(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "report.txt")
	if err := os.WriteFile(path, []byte("0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}

	c, rec := newCtx(t, req("GET", "/", nil))
	if err := c.File(path); err != nil {
		t.Fatal(err)
	}
	if rec.Code != 200 || rec.Body.String() != "0123456789" || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/plain") || rec.Header().Get("Last-Modified") == "" {
		t.Errorf("File: %d %q %v", rec.Code, rec.Body.String(), rec.Header())
	}

	rg, rgRec := newCtx(t, req("GET", "/", nil, "Range", "bytes=2-4"))
	if err := rg.File(path); err != nil || rgRec.Code != 206 || rgRec.Body.String() != "234" {
		t.Errorf("range: %d %q", rgRec.Code, rgRec.Body.String())
	}

	d, dRec := newCtx(t, req("GET", "/", nil))
	if err := d.Download(path, ""); err != nil || dRec.Header().Get("Content-Disposition") != "attachment; filename=report.txt" {
		t.Errorf("Download: %v %q", err, dRec.Header().Get("Content-Disposition"))
	}

	missing, _ := newCtx(t, req("GET", "/", nil))
	if err := missing.File(filepath.Join(dir, "nope")); errors.StatusOf(err) != 404 {
		t.Errorf("missing file = %v", err)
	}
	isDir, _ := newCtx(t, req("GET", "/", nil))
	if err := isDir.File(dir); errors.StatusOf(err) != 404 {
		t.Errorf("directory = %v", err)
	}

	st, stRec := newCtx(t, req("GET", "/", nil))
	if err := st.Status(203).File(path); err != nil || stRec.Code != 203 {
		t.Errorf("pending status with File = %d", stRec.Code)
	}
}

func TestContentDisposition(t *testing.T) {
	tests := map[string]string{
		"report.pdf":     "attachment; filename=report.pdf",
		"my report.pdf":  `attachment; filename="my report.pdf"`,
		`a"b\c.txt`:      `attachment; filename="a\"b\\c.txt"`,
		"تقرير.pdf":      `attachment; filename="_____.pdf"; filename*=utf-8''%D8%AA%D9%82%D8%B1%D9%8A%D8%B1.pdf`,
		"tab\tname":      `attachment; filename="tab_name"`,
		"":               `attachment; filename=""`,
		"résumé + 1.pdf": `attachment; filename="r_sum_ + 1.pdf"; filename*=utf-8''r%C3%A9sum%C3%A9%20%2B%201.pdf`,
	}
	for name, want := range tests {
		if got := ContentDisposition("attachment", name); got != want {
			t.Errorf("ContentDisposition(%q) = %s, want %s", name, got, want)
		}
	}
}

func TestStdHandlerAndWriteError(t *testing.T) {
	tests := []struct {
		name    string
		h       Handler
		headers []string
		status  int
		body    string
	}{
		{"ok", func(c *Ctx) error { return c.String(0, "fine") }, nil, 200, "fine"},
		{"http error", func(*Ctx) error { return errors.HTTP(404, "No post.").WithHeader("X-Why", "gone") }, nil, 404, "No post."},
		{"internal error hides details", func(*Ctx) error { return stderrors.New("db password is hunter2") }, nil, 500, "Internal Server Error"},
		{"json error", func(*Ctx) error { return errors.HTTP(403) }, []string{"Accept", "application/json"}, 403, `{"message":"Forbidden"}`},
		{"error after write is ignored", func(c *Ctx) error { _ = c.String(200, "partial"); return stderrors.New("late") }, nil, 200, "partial"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := newRecorder()
			StdHandler(tt.h, nil).ServeHTTP(rec, req("GET", "/", nil, tt.headers...))
			if rec.Code != tt.status || rec.Body.String() != tt.body {
				t.Errorf("got %d %q", rec.Code, rec.Body.String())
			}
		})
	}
	rec := newRecorder()
	StdHandler(func(*Ctx) error { return errors.HTTP(429).WithHeader("Retry-After", "60") }, nil).ServeHTTP(rec, req("GET", "/", nil))
	if rec.Header().Get("Retry-After") != "60" {
		t.Error("HTTPError headers not copied")
	}
	custom := newRecorder()
	StdHandler(func(*Ctx) error { return stderrors.New("x") }, func(c *Ctx, err error) { _ = c.String(599, "custom: "+err.Error()) }).ServeHTTP(custom, req("GET", "/", nil))
	if custom.Code != 599 || custom.Body.String() != "custom: x" {
		t.Errorf("custom error writer: %d %q", custom.Code, custom.Body.String())
	}
}

func TestResponseWriterPassthrough(t *testing.T) {
	c, rec := newCtx(t, req("GET", "/", nil))
	if c.W.Unwrap() != rec {
		t.Error("Unwrap wrong")
	}
	c.W.Flush()
	if !rec.Flushed || c.W.Status() != 200 {
		t.Error("Flush must send headers")
	}
	if _, _, err := c.W.Hijack(); err == nil {
		t.Error("recorder cannot hijack")
	}
	c.W.WriteHeader(500) // ignored: already written
	if c.W.Status() != 200 {
		t.Error("second WriteHeader must be ignored")
	}

	// WriteString falls back to Write when the writer lacks WriteString.
	plain := &plainWriter{h: stdhttp.Header{}}
	c2 := acquireCtx(plain, req("GET", "/", nil))
	defer releaseCtx(c2)
	if _, err := c2.W.WriteString("abc"); err != nil || plain.body.String() != "abc" || c2.W.Size() != 3 {
		t.Error("WriteString fallback failed")
	}
	c2.W.Flush() // no Flusher: must not panic
}

type plainWriter struct {
	h    stdhttp.Header
	body strings.Builder
}

func (p *plainWriter) Header() stdhttp.Header      { return p.h }
func (p *plainWriter) Write(b []byte) (int, error) { return p.body.Write(b) }
func (p *plainWriter) WriteHeader(int)             {}
