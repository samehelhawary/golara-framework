package katana

import (
	"context"
	"io"
	"sync"
)

// maxRetained is the largest buffer a released Writer keeps for reuse.
const maxRetained = 64 << 10

// Writer is the output of a render: generated template code appends to
// its buffer, and the caller writes the result out (WriteTo, Bytes) once
// the render succeeded, so a failed render never sends half a page.
//
// A Writer is not safe for concurrent use. It carries the render's
// context (for request data such as the CSRF token or the auth user) and
// the first error a write or a nested render reported ([Writer.Fail]):
// generated code keeps writing and returns [Writer.Err] at the end.
type Writer struct {
	buf       []byte
	ctx       context.Context
	err       error
	loops     loopStack
	state     *renderState // sections, stacks, once ids and fragments; allocated on first use
	comps     []compFrame  // the data of the enclosing component tags, for @aware
	compProps []Attr       // their props
}

var pool = sync.Pool{New: func() any { return &Writer{buf: make([]byte, 0, 4096)} }}

// NewWriter returns a Writer for ctx (context.Background when nil).
func NewWriter(ctx context.Context) *Writer {
	w := &Writer{}
	w.Reset(ctx)
	return w
}

// Acquire returns a pooled Writer for ctx; give it back with [Release]
// once its bytes are no longer needed.
func Acquire(ctx context.Context) *Writer {
	w := pool.Get().(*Writer)
	w.Reset(ctx)
	return w
}

// Release returns w to the pool. Writers that grew past 64 KiB are
// dropped. w must not be used afterwards.
func Release(w *Writer) {
	if w == nil || cap(w.buf) > maxRetained {
		return
	}
	w.Reset(context.Background())
	pool.Put(w)
}

// Reset empties w and points it at ctx (context.Background when nil).
func (w *Writer) Reset(ctx context.Context) {
	if ctx == nil {
		ctx = context.Background()
	}
	w.buf = w.buf[:0]
	w.ctx = ctx
	w.err = nil
	w.loops.reset()
	w.state = nil
	clear(w.comps)
	w.comps = w.comps[:0]
	clear(w.compProps)
	w.compProps = w.compProps[:0]
}

// Context returns the render's context.
func (w *Writer) Context() context.Context { return w.ctx }

// Raw appends s unescaped (the template's static text).
func (w *Writer) Raw(s string) { w.buf = append(w.buf, s...) }

// RawBytes appends b unescaped.
func (w *Writer) RawBytes(b []byte) { w.buf = append(w.buf, b...) }

// Write appends p unescaped; it makes Writer an io.Writer. It never fails.
func (w *Writer) Write(p []byte) (int, error) {
	w.buf = append(w.buf, p...)
	return len(p), nil
}

// WriteString appends s unescaped. It never fails.
func (w *Writer) WriteString(s string) (int, error) {
	w.buf = append(w.buf, s...)
	return len(s), nil
}

// Fail records err as the render's error unless one is already recorded.
// A nil err is ignored.
func (w *Writer) Fail(err error) {
	if w.err == nil && err != nil {
		w.err = err
	}
}

// Err returns the first error recorded with Fail.
func (w *Writer) Err() error { return w.err }

// Len returns the number of bytes written.
func (w *Writer) Len() int { return len(w.buf) }

// Bytes returns the bytes written; they are valid until the next write,
// Reset or Release.
func (w *Writer) Bytes() []byte { return w.buf }

// String returns a copy of the bytes written.
func (w *Writer) String() string { return string(w.buf) }

// Truncate discards everything written after the first n bytes (n is
// clamped to [0, Len()]).
func (w *Writer) Truncate(n int) {
	if n < 0 {
		n = 0
	}
	if n < len(w.buf) {
		w.buf = w.buf[:n]
	}
}

// WriteTo writes the bytes written to dst; it makes Writer an io.WriterTo.
func (w *Writer) WriteTo(dst io.Writer) (int64, error) {
	n, err := dst.Write(w.buf)
	return int64(n), err
}

// Capture runs fn against w and returns what it wrote as HTML, removing
// it from w's output (sections, slots and stacks render this way). An
// error from fn is returned and also recorded with Fail.
func (w *Writer) Capture(fn func(*Writer) error) (HTML, error) {
	start := len(w.buf)
	err := fn(w)
	out := HTML(w.buf[start:])
	w.buf = w.buf[:start]
	w.Fail(err)
	return out, err
}
