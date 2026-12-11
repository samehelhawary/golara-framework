package filesystem

import (
	"errors"
	"io"
	"io/fs"
	stdhttp "net/http"
	"path"
	"strconv"
	"strings"
	"unicode/utf8"

	golaraerrors "github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/support/str"
)

// ServeFunc responds with a file: the callback of the source framework's
// serveUsing.
type ServeFunc func(c *http.Ctx, path string, headers map[string]string) error

// Response streams a file: Content-Type and Content-Length from the
// disk, and a Content-Disposition with the given disposition ("inline"
// when empty) and name (the file's base name when empty), unless headers
// set them. Files that can seek (local and memory disks) are served with
// http.ServeContent, so ranges and conditional requests work.
func (a *Adapter) Response(c *http.Ctx, p, name string, headers map[string]string, disposition string) error {
	fi, err := a.fileInfo(c, p)
	if err != nil {
		return notFoundAs404(err)
	}
	h := c.W.Header()
	for k, v := range headers {
		h.Set(k, v)
	}
	if h.Get("Content-Type") == "" {
		mt, err := a.MimeType(c, p)
		if err != nil {
			return err
		}
		h.Set("Content-Type", mt)
	}
	if _, ok := headers["Content-Disposition"]; !ok {
		if name == "" {
			name = path.Base(p)
		}
		if disposition == "" {
			disposition = "inline"
		}
		h.Set("Content-Disposition", ContentDisposition(disposition, name))
	}
	rc, err := a.ReadStream(c, p)
	if err != nil {
		return notFoundAs404(err)
	}
	defer rc.Close()
	if rs, ok := rc.(io.ReadSeeker); ok {
		stdhttp.ServeContent(c.W, c.R, "", fi.LastModified, rs)
		return nil
	}
	if h.Get("Content-Length") == "" {
		h.Set("Content-Length", strconv.FormatInt(fi.Size, 10))
	}
	c.W.WriteHeader(stdhttp.StatusOK)
	if c.R.Method == stdhttp.MethodHead {
		return nil
	}
	_, err = io.Copy(c.W, rc)
	return err
}

// Download responds with a file as an attachment.
func (a *Adapter) Download(c *http.Ctx, p, name string, headers map[string]string) error {
	return a.Response(c, p, name, headers, "attachment")
}

// Serve responds with a file inline, or through the ServeUsing callback.
func (a *Adapter) Serve(c *http.Ctx, p, name string, headers map[string]string) error {
	if a.serveFn != nil {
		return a.serveFn(c, p, headers)
	}
	return a.Response(c, p, name, headers, "inline")
}

func notFoundAs404(err error) error {
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, ErrIsDirectory) {
		return golaraerrors.HTTP(stdhttp.StatusNotFound).Wrap(err)
	}
	return err
}

// ServedDisk is a local disk with "serve" on: the routes the application
// registers for it.
type ServedDisk struct {
	// Name is the disk name; the routes are "storage.<name>" and
	// "storage.<name>.upload".
	Name string
	// URI is the path prefix of the routes: the path of the "url" key, or
	// "/storage".
	URI string
	// Config is the disk configuration.
	Config map[string]any
}

// ServeFileHandler is the handler of a served disk's GET route: the
// source framework's ServeFile. The signature must be valid (relative)
// unless the disk is public, and the request must not be an upload URL;
// otherwise the response is 404 in production and 403 elsewhere.
func ServeFileHandler(m *Manager, sd ServedDisk, production bool, validSignature func(c *http.Ctx) bool) http.Handler {
	return func(c *http.Ctx) error {
		upload, _ := strconv.ParseBool(c.Query("upload"))
		public := strOf(sd.Config["visibility"]) == string(Public)
		if upload || !public && !validSignature(c) {
			return golaraerrors.HTTP(deniedStatus(production))
		}
		d, err := m.Disk(sd.Name)
		if err != nil {
			return err
		}
		p := c.Param("path")
		ok, err := d.Exists(c, p)
		if errors.Is(err, ErrPathTraversal) || err == nil && !ok {
			return golaraerrors.HTTP(stdhttp.StatusNotFound)
		}
		if err != nil {
			return err
		}
		headers := map[string]string{
			"Cache-Control":           "no-store, no-cache, must-revalidate, max-age=0",
			"Content-Security-Policy": "default-src 'none'; style-src 'unsafe-inline'; sandbox",
		}
		err = d.Serve(c, p, "", headers)
		if errors.Is(err, ErrPathTraversal) {
			return golaraerrors.HTTP(stdhttp.StatusNotFound)
		}
		return err
	}
}

// ReceiveFileHandler is the handler of a served disk's PUT route: the
// source framework's ReceiveFile. It stores the body under the path when
// the URL is a valid signed upload URL and answers 204.
func ReceiveFileHandler(m *Manager, sd ServedDisk, production bool, validSignature func(c *http.Ctx) bool) http.Handler {
	return func(c *http.Ctx) error {
		upload, _ := strconv.ParseBool(c.Query("upload"))
		if !upload || !validSignature(c) {
			return golaraerrors.HTTP(deniedStatus(production))
		}
		d, err := m.Disk(sd.Name)
		if err != nil {
			return err
		}
		if err := d.Put(c, c.Param("path"), c.R.Body); err != nil {
			if errors.Is(err, ErrPathTraversal) {
				return golaraerrors.HTTP(stdhttp.StatusNotFound)
			}
			return err
		}
		return c.NoContent(stdhttp.StatusNoContent)
	}
}

func deniedStatus(production bool) int {
	if production {
		return stdhttp.StatusNotFound
	}
	return stdhttp.StatusForbidden
}

// ContentDisposition builds the Content-Disposition of a file response
// as the source framework does: the ASCII fallback is the name
// transliterated (str.Ascii) without "%", or underscores when nothing is
// left, and a non-ASCII name adds an RFC 6266 filename* parameter
// (Symfony's HeaderUtils::makeDisposition).
func ContentDisposition(disposition, name string) string {
	fallback := strings.ReplaceAll(str.Ascii(name), "%", "")
	if fallback == "" {
		fallback = strings.Repeat("_", utf8.RuneCountInString(name))
	}
	v := disposition + "; filename=" + quoteHeader(fallback)
	if name != fallback {
		v += "; filename*=utf-8''" + rawURLEncode(name)
	}
	return v
}

// quoteHeader is Symfony's HeaderUtils::quote: a token as is, anything
// else quoted with backslash escapes.
func quoteHeader(s string) string {
	token := s != ""
	for i := 0; i < len(s) && token; i++ {
		c := s[i]
		token = c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("!#$%&'*.^_`|~-", c) >= 0
	}
	if token {
		return s
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

// rawURLEncode is PHP's rawurlencode: everything but A-Z a-z 0-9 - _ . ~
// is percent-encoded.
func rawURLEncode(s string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.' || c == '~' {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hex[c>>4])
		b.WriteByte(hex[c&15])
	}
	return b.String()
}
