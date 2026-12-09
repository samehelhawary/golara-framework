package log

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/samehelhawary/golara-framework/support/chrono"
)

// ErrClosed is returned by writes to a closed writer.
var ErrClosed = errors.New("log: writer closed")

// lockedWriter serializes writes and makes Close a no-op for writers it does
// not own, such as stderr.
type lockedWriter struct {
	mu  sync.Mutex
	w   io.Writer
	own bool
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

func (l *lockedWriter) Close() error {
	if !l.own {
		return nil
	}
	if c, ok := l.w.(io.Closer); ok {
		return c.Close()
	}
	return nil
}

func openFile(path string, perm os.FileMode) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("log: %w", err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, perm)
	if err != nil {
		return nil, fmt.Errorf("log: %w", err)
	}
	return f, nil
}

// rotatingWriter writes to a file whose name includes the current date, such
// as app-2026-12-09.log. It switches files when the date changes and deletes
// the oldest files beyond maxFiles.
type rotatingWriter struct {
	mu       sync.Mutex
	base     string // path without the extension
	ext      string
	layout   string // time layout of the date part
	maxFiles int    // 0 keeps every file
	perm     os.FileMode
	clock    chrono.Clock

	current string
	file    *os.File
	closed  bool
}

func newRotatingWriter(path, layout string, maxFiles int, perm os.FileMode, clock chrono.Clock) *rotatingWriter {
	ext := filepath.Ext(path)
	return &rotatingWriter{
		base:     strings.TrimSuffix(path, ext),
		ext:      ext,
		layout:   layout,
		maxFiles: maxFiles,
		perm:     perm,
		clock:    clock,
	}
}

func (w *rotatingWriter) filename(t time.Time) string {
	return w.base + "-" + t.Format(w.layout) + w.ext
}

func (w *rotatingWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return 0, ErrClosed
	}
	name := w.filename(w.clock.Now())
	if name != w.current || w.file == nil {
		if w.file != nil {
			_ = w.file.Close()
			w.file = nil
		}
		f, err := openFile(name, w.perm)
		if err != nil {
			return 0, err
		}
		w.file, w.current = f, name
		w.prune()
	}
	return w.file.Write(p)
}

// prune deletes the oldest rotated files beyond maxFiles. The date layouts
// sort chronologically as strings.
func (w *rotatingWriter) prune() {
	if w.maxFiles <= 0 {
		return
	}
	matches, err := filepath.Glob(globEscape(w.base) + "-*" + globEscape(w.ext))
	if err != nil {
		return
	}
	prefix, n := w.base+"-", len(w.layout)
	var dated []string
	for _, m := range matches {
		date := strings.TrimSuffix(strings.TrimPrefix(m, prefix), w.ext)
		if len(date) == n {
			if _, err := time.Parse(w.layout, date); err == nil {
				dated = append(dated, m)
			}
		}
	}
	if len(dated) <= w.maxFiles {
		return
	}
	sort.Sort(sort.Reverse(sort.StringSlice(dated)))
	for _, old := range dated[w.maxFiles:] {
		if old != w.current {
			_ = os.Remove(old)
		}
	}
}

func globEscape(s string) string {
	r := strings.NewReplacer("*", `\*`, "?", `\?`, "[", `\[`)
	if filepath.Separator == '\\' {
		// Backslash is the path separator on Windows, not an escape.
		r = strings.NewReplacer("*", "[*]", "?", "[?]", "[", "[[]")
	}
	return r.Replace(s)
}

func (w *rotatingWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.closed = true
	if w.file == nil {
		return nil
	}
	err := w.file.Close()
	w.file = nil
	return err
}

// asyncWriter hands writes to a background goroutine through a buffered
// channel.
type asyncWriter struct {
	out   io.Writer
	ch    chan []byte
	drop  bool
	done  chan struct{}
	mu    sync.RWMutex
	stop  bool
	drops atomic.Int64
	errs  atomic.Int64
}

func newAsyncWriter(out io.Writer, size int, drop bool) *asyncWriter {
	if size <= 0 {
		size = 1024
	}
	a := &asyncWriter{out: out, ch: make(chan []byte, size), drop: drop, done: make(chan struct{})}
	go a.run()
	return a
}

func (a *asyncWriter) run() {
	defer close(a.done)
	for p := range a.ch {
		if _, err := a.out.Write(p); err != nil {
			a.errs.Add(1)
		}
	}
}

// Write copies p and queues it. With the drop policy, a full buffer drops the
// record and counts it.
func (a *asyncWriter) Write(p []byte) (int, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.stop {
		return 0, ErrClosed
	}
	buf := make([]byte, len(p))
	copy(buf, p)
	if a.drop {
		select {
		case a.ch <- buf:
		default:
			a.drops.Add(1)
		}
		return len(p), nil
	}
	a.ch <- buf
	return len(p), nil
}

// Close writes every queued record, stops the goroutine and closes the
// underlying writer.
func (a *asyncWriter) Close() error {
	a.mu.Lock()
	if a.stop {
		a.mu.Unlock()
		return nil
	}
	a.stop = true
	close(a.ch)
	a.mu.Unlock()
	<-a.done
	if c, ok := a.out.(io.Closer); ok {
		return c.Close()
	}
	return nil
}
