package http

import (
	"bufio"
	"errors"
	"net"
	stdhttp "net/http"
)

// ResponseWriter wraps a net/http ResponseWriter and records the status code
// and the number of body bytes written.
type ResponseWriter struct {
	w       stdhttp.ResponseWriter
	status  int
	size    int64
	written bool
	before  []func() // BeforeWriteHeader hooks
	hooking bool     // the BeforeWriteHeader hooks are running
}

func (w *ResponseWriter) reset(rw stdhttp.ResponseWriter) {
	w.w = rw
	w.status = 0
	w.size = 0
	w.written = false
	w.hooking = false
	clear(w.before)
	w.before = w.before[:0]
}

// BeforeWriteHeader registers fn to run once, just before the status line
// and headers are sent. Middleware uses it for headers that must reflect
// the final state of the request, such as the session cookie. Hooks run in
// registration order; a hook registered after the headers were sent never
// runs.
func (w *ResponseWriter) BeforeWriteHeader(fn func()) { w.before = append(w.before, fn) }

// Unwrap returns the underlying writer, for http.ResponseController.
func (w *ResponseWriter) Unwrap() stdhttp.ResponseWriter { return w.w }

// Header returns the response headers.
func (w *ResponseWriter) Header() stdhttp.Header { return w.w.Header() }

// WriteHeader sends the status code. Only the first call has an effect.
func (w *ResponseWriter) WriteHeader(status int) {
	if w.written {
		return
	}
	// Mark as written first, so a hook that writes cannot recurse, and set
	// the status first, so hooks can read it.
	w.written = true
	w.status = status
	w.hooking = true
	for i := 0; i < len(w.before); i++ {
		w.before[i]()
	}
	w.hooking = false
	w.w.WriteHeader(w.status)
}

// SetStatus replaces, from a BeforeWriteHeader hook, the status about to
// be sent, such as a 302 that should be a 303. Outside a hook it does
// nothing.
func (w *ResponseWriter) SetStatus(status int) {
	if w.hooking {
		w.status = status
	}
}

// Write writes body bytes, sending a 200 status first if none was sent.
func (w *ResponseWriter) Write(b []byte) (int, error) {
	if !w.written {
		w.WriteHeader(stdhttp.StatusOK)
	}
	n, err := w.w.Write(b)
	w.size += int64(n)
	return n, err
}

// WriteString writes s without converting it to a byte slice when the
// underlying writer supports io.StringWriter.
func (w *ResponseWriter) WriteString(s string) (int, error) {
	if !w.written {
		w.WriteHeader(stdhttp.StatusOK)
	}
	var n int
	var err error
	if sw, ok := w.w.(interface{ WriteString(string) (int, error) }); ok {
		n, err = sw.WriteString(s)
	} else {
		n, err = w.w.Write([]byte(s))
	}
	w.size += int64(n)
	return n, err
}

// Status returns the status code sent, or 0 when nothing was sent yet.
func (w *ResponseWriter) Status() int { return w.status }

// Size returns the number of body bytes written.
func (w *ResponseWriter) Size() int64 { return w.size }

// Written reports whether the status line has been sent.
func (w *ResponseWriter) Written() bool { return w.written }

// Flush sends buffered data to the client, when the underlying writer
// supports it.
func (w *ResponseWriter) Flush() {
	if !w.written {
		w.WriteHeader(stdhttp.StatusOK)
	}
	if f, ok := w.w.(stdhttp.Flusher); ok {
		f.Flush()
	}
}

// Hijack lets the caller take over the connection, when supported.
func (w *ResponseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if h, ok := w.w.(stdhttp.Hijacker); ok {
		return h.Hijack()
	}
	return nil, nil, errors.New("http: response writer does not support hijacking")
}

// Swap replaces the underlying writer and returns the previous one.
// Middleware that must see the whole response before it is sent (ETag
// computation, compression) swaps in a buffering writer, runs the handler,
// swaps the original back and writes the transformed response to it.
func (w *ResponseWriter) Swap(inner stdhttp.ResponseWriter) stdhttp.ResponseWriter {
	prev := w.w
	w.w = inner
	return prev
}
