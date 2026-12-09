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
}

func (w *ResponseWriter) reset(rw stdhttp.ResponseWriter) {
	w.w = rw
	w.status = 0
	w.size = 0
	w.written = false
}

// Unwrap returns the underlying writer, for http.ResponseController.
func (w *ResponseWriter) Unwrap() stdhttp.ResponseWriter { return w.w }

// Header returns the response headers.
func (w *ResponseWriter) Header() stdhttp.Header { return w.w.Header() }

// WriteHeader sends the status code. Only the first call has an effect.
func (w *ResponseWriter) WriteHeader(status int) {
	if w.written {
		return
	}
	w.status = status
	w.written = true
	w.w.WriteHeader(status)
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
