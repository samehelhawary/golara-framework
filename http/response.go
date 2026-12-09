package http

import (
	"bytes"
	"encoding/json"
	stderrors "errors"
	"fmt"
	"io"
	"io/fs"
	"iter"
	stdhttp "net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/internal/bufpool"
)

// Status sets the status code used by the next response helper that is
// given a zero status.
func (c *Ctx) Status(code int) *Ctx {
	c.state.status = code
	return c
}

// SetHeader sets a response header, replacing existing values.
func (c *Ctx) SetHeader(key, value string) *Ctx {
	c.W.Header().Set(key, value)
	return c
}

// AddHeader adds a response header value.
func (c *Ctx) AddHeader(key, value string) *Ctx {
	c.W.Header().Add(key, value)
	return c
}

func (c *Ctx) status(code, def int) int {
	if code != 0 {
		return code
	}
	if c.state.status != 0 {
		return c.state.status
	}
	return def
}

func (c *Ctx) setContentType(ct string) {
	h := c.W.Header()
	if h.Get("Content-Type") == "" {
		h.Set("Content-Type", ct)
	}
}

// String writes s as text/plain. A zero status means 200, or the status set
// with Status.
func (c *Ctx) String(status int, s string) error {
	c.setContentType("text/plain; charset=utf-8")
	c.W.WriteHeader(c.status(status, stdhttp.StatusOK))
	_, err := c.W.WriteString(s)
	return err
}

// HTML writes s as text/html.
func (c *Ctx) HTML(status int, s string) error {
	c.setContentType("text/html; charset=utf-8")
	c.W.WriteHeader(c.status(status, stdhttp.StatusOK))
	_, err := c.W.WriteString(s)
	return err
}

// Blob writes b with the given content type.
func (c *Ctx) Blob(status int, contentType string, b []byte) error {
	c.setContentType(contentType)
	c.W.WriteHeader(c.status(status, stdhttp.StatusOK))
	_, err := c.W.Write(b)
	return err
}

// NoContent sends a status with an empty body. A zero status means 204.
func (c *Ctx) NoContent(status int) error {
	c.W.WriteHeader(c.status(status, stdhttp.StatusNoContent))
	return nil
}

func encodeJSON(buf *bytes.Buffer, v any) error {
	enc := json.NewEncoder(buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return err
	}
	buf.Truncate(buf.Len() - 1) // drop the encoder's trailing newline
	return nil
}

// JSON writes v encoded as JSON. HTML characters are not escaped, matching
// the source framework's default encoding options closely enough for
// clients; slashes and non-ASCII characters are also left unescaped.
func (c *Ctx) JSON(status int, v any) error {
	buf := bufpool.Get()
	defer bufpool.Put(buf)
	if err := encodeJSON(buf, v); err != nil {
		return fmt.Errorf("http: encode JSON response: %w", err)
	}
	c.setContentType("application/json")
	c.W.WriteHeader(c.status(status, stdhttp.StatusOK))
	_, err := c.W.Write(buf.Bytes())
	return err
}

var jsonpCallback = regexp.MustCompile(`^[\p{L}\p{Nl}$_][\p{L}\p{Nl}\p{Mn}\p{Mc}\p{Nd}\p{Pc}\x{200C}\x{200D}$_]*(\.[\p{L}\p{Nl}$_][\p{L}\p{Nl}\p{Mn}\p{Mc}\p{Nd}\p{Pc}\x{200C}\x{200D}$_]*)*$`)

// JSONP writes v as a JSONP response calling callback. An invalid callback
// name is a 400 error.
func (c *Ctx) JSONP(status int, callback string, v any) error {
	if !jsonpCallback.MatchString(callback) {
		return errors.HTTP(stdhttp.StatusBadRequest, "The callback name is not valid.")
	}
	buf := bufpool.Get()
	defer bufpool.Put(buf)
	buf.WriteString("/**/")
	buf.WriteString(callback)
	buf.WriteByte('(')
	if err := encodeJSON(buf, v); err != nil {
		return fmt.Errorf("http: encode JSONP response: %w", err)
	}
	buf.WriteString(");")
	c.W.Header().Set("Content-Type", "text/javascript")
	c.W.WriteHeader(c.status(status, stdhttp.StatusOK))
	_, err := c.W.Write(buf.Bytes())
	return err
}

// Redirect sends a redirect to target. A zero status means 302.
func (c *Ctx) Redirect(status int, target string) error {
	c.W.Header().Set("Location", target)
	c.W.WriteHeader(c.status(status, stdhttp.StatusFound))
	return nil
}

// Stream sends the headers, then calls fn to write the body. The response
// is flushed when fn returns.
func (c *Ctx) Stream(status int, contentType string, fn func(w io.Writer) error) error {
	if contentType != "" {
		c.setContentType(contentType)
	}
	c.W.WriteHeader(c.status(status, stdhttp.StatusOK))
	err := fn(c.W)
	c.W.Flush()
	return err
}

// StreamJSON writes the items of seq as a JSON array, flushing after each
// item, so large results never sit in memory.
func StreamJSON[T any](c *Ctx, status int, seq iter.Seq[T]) error {
	c.setContentType("application/json")
	c.W.WriteHeader(c.status(status, stdhttp.StatusOK))
	buf := bufpool.Get()
	defer bufpool.Put(buf)
	if _, err := c.W.WriteString("["); err != nil {
		return err
	}
	first := true
	for v := range seq {
		if err := c.Err(); err != nil {
			return err
		}
		buf.Reset()
		if !first {
			buf.WriteByte(',')
		}
		first = false
		if err := encodeJSON(buf, v); err != nil {
			return fmt.Errorf("http: encode streamed JSON: %w", err)
		}
		if _, err := c.W.Write(buf.Bytes()); err != nil {
			return err
		}
		c.W.Flush()
	}
	_, err := c.W.WriteString("]")
	c.W.Flush()
	return err
}

// Event is one server-sent event.
type Event struct {
	// ID sets the event id, which the browser sends back as Last-Event-ID.
	ID string
	// Event is the event name; empty means "message".
	Event string
	// Data is the payload. Strings and byte slices are sent as is (one data
	// line per line); other values are encoded as JSON.
	Data any
	// Retry tells the browser how long to wait before reconnecting.
	Retry time.Duration
}

// EventStream sends a text/event-stream response. fn calls send for each
// event; send flushes immediately and returns the request context's error
// once the client has gone.
func (c *Ctx) EventStream(fn func(send func(Event) error) error) error {
	h := c.W.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	c.W.WriteHeader(stdhttp.StatusOK)
	c.W.Flush()

	buf := bufpool.Get()
	defer bufpool.Put(buf)
	send := func(e Event) error {
		if err := c.Err(); err != nil {
			return err
		}
		buf.Reset()
		if e.ID != "" {
			buf.WriteString("id: ")
			buf.WriteString(e.ID)
			buf.WriteByte('\n')
		}
		if e.Event != "" {
			buf.WriteString("event: ")
			buf.WriteString(e.Event)
			buf.WriteByte('\n')
		}
		if e.Retry > 0 {
			buf.WriteString("retry: ")
			buf.WriteString(strconv.FormatInt(e.Retry.Milliseconds(), 10))
			buf.WriteByte('\n')
		}
		var data string
		switch d := e.Data.(type) {
		case nil:
		case string:
			data = d
		case []byte:
			data = string(d)
		default:
			b, err := json.Marshal(d)
			if err != nil {
				return fmt.Errorf("http: encode event data: %w", err)
			}
			data = string(b)
		}
		for line := range strings.SplitSeq(data, "\n") {
			buf.WriteString("data: ")
			buf.WriteString(strings.TrimSuffix(line, "\r"))
			buf.WriteByte('\n')
		}
		buf.WriteByte('\n')
		if _, err := c.W.Write(buf.Bytes()); err != nil {
			return err
		}
		c.W.Flush()
		return nil
	}
	return fn(send)
}

// File serves the file at path, with Content-Type from the extension,
// Last-Modified, and range and conditional request support. A missing file
// or a directory is a 404 error.
func (c *Ctx) File(path string) error {
	return c.serveFile(path)
}

func (c *Ctx) serveFile(path string) error {
	f, err := os.Open(path)
	if err != nil {
		if stderrors.Is(err, fs.ErrNotExist) {
			return errors.HTTP(stdhttp.StatusNotFound).Wrap(err)
		}
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if info.IsDir() {
		return errors.HTTP(stdhttp.StatusNotFound)
	}
	if c.state.status != 0 {
		c.W.WriteHeader(c.state.status)
	}
	stdhttp.ServeContent(c.W, c.R, info.Name(), info.ModTime(), f)
	return nil
}

// Download serves the file at path as an attachment named name (the file's
// base name when empty).
func (c *Ctx) Download(path, name string) error {
	if name == "" {
		name = filepath.Base(path)
	}
	c.W.Header().Set("Content-Disposition", ContentDisposition("attachment", name))
	return c.serveFile(path)
}

// ContentDisposition builds a Content-Disposition header value. Non-ASCII
// names get an ASCII fallback plus an RFC 6266 filename* parameter.
func ContentDisposition(disposition, name string) string {
	if isTokenName(name) {
		return disposition + "; filename=" + name
	}
	var fallback strings.Builder
	ascii := true
	for _, r := range name {
		switch {
		case r == '"' || r == '\\':
			fallback.WriteByte('\\')
			fallback.WriteRune(r)
		case r < 0x20 || r == 0x7f:
			fallback.WriteByte('_')
		case r >= utf8.RuneSelf:
			ascii = false
			fallback.WriteByte('_')
		default:
			fallback.WriteRune(r)
		}
	}
	v := disposition + `; filename="` + fallback.String() + `"`
	if !ascii {
		v += "; filename*=utf-8''" + strings.ReplaceAll(url.PathEscape(name), "+", "%2B")
	}
	return v
}

func isTokenName(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		b := name[i]
		if b <= ' ' || b >= 0x7f || strings.IndexByte(`()<>@,;:\"/[]?={}`, b) >= 0 {
			return false
		}
	}
	return true
}
