package http

import (
	stdhttp "net/http"
	"testing"
)

// discardWriter is a reusable ResponseWriter, so benchmarks measure the
// framework rather than a recorder.
type discardWriter struct{ h stdhttp.Header }

func (d *discardWriter) Header() stdhttp.Header            { return d.h }
func (d *discardWriter) Write(b []byte) (int, error)       { return len(b), nil }
func (d *discardWriter) WriteString(s string) (int, error) { return len(s), nil }
func (d *discardWriter) WriteHeader(int)                   {}

func BenchmarkCtxAcquireRelease(b *testing.B) {
	b.ReportAllocs()
	w := &discardWriter{h: stdhttp.Header{}}
	r := req("GET", "/posts/1", nil)
	for b.Loop() {
		c := AcquireCtx(w, r)
		c.AddParam("post", "1")
		ReleaseCtx(c)
	}
}

func BenchmarkInputQuery(b *testing.B) {
	b.ReportAllocs()
	w := &discardWriter{h: stdhttp.Header{}}
	r := req("GET", "/search?q=golara&page=2&filter[status]=open", nil)
	for b.Loop() {
		c := AcquireCtx(w, r)
		_ = c.Query("q")
		_ = c.Integer("page")
		_ = c.Input("filter.status")
		ReleaseCtx(c)
	}
}

func BenchmarkJSONResponse(b *testing.B) {
	b.ReportAllocs()
	type post struct {
		ID    int    `json:"id"`
		Title string `json:"title"`
	}
	w := &discardWriter{h: stdhttp.Header{}}
	r := req("GET", "/", nil)
	p := post{ID: 1, Title: "Hello"}
	for b.Loop() {
		clear(w.h)
		c := AcquireCtx(w, r)
		_ = c.JSON(200, p)
		ReleaseCtx(c)
	}
}

func BenchmarkStringResponse(b *testing.B) {
	b.ReportAllocs()
	w := &discardWriter{h: stdhttp.Header{}}
	r := req("GET", "/", nil)
	for b.Loop() {
		clear(w.h)
		c := AcquireCtx(w, r)
		_ = c.String(200, "Hello, World!")
		ReleaseCtx(c)
	}
}
