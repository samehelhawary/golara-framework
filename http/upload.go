package http

import (
	"archive/zip"
	stderrors "errors"
	"io"
	"mime"
	"mime/multipart"
	stdhttp "net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/samehelhawary/golara-framework/support/str"
)

// ErrNoFile is returned by FormFile when the request has no upload under the
// given key.
var ErrNoFile = stderrors.New("http: no uploaded file")

// UploadedFile is a file uploaded with a multipart request.
type UploadedFile struct {
	header *multipart.FileHeader
	mime   string
}

// NewUploadedFile wraps a multipart file header. It is mainly useful in
// tests and custom parsers.
func NewUploadedFile(h *multipart.FileHeader) *UploadedFile {
	return &UploadedFile{header: h}
}

// Header returns the underlying multipart header.
func (f *UploadedFile) Header() *multipart.FileHeader { return f.header }

// ClientName returns the file name sent by the client. Never trust it as a
// path; Store and HashName do not use it.
func (f *UploadedFile) ClientName() string { return f.header.Filename }

// ClientExtension returns the extension of the client file name, without
// the dot.
func (f *UploadedFile) ClientExtension() string {
	return strings.TrimPrefix(filepath.Ext(f.header.Filename), ".")
}

// ClientMimeType returns the Content-Type the client sent for the part.
func (f *UploadedFile) ClientMimeType() string { return f.header.Header.Get("Content-Type") }

// Size returns the file size in bytes.
func (f *UploadedFile) Size() int64 { return f.header.Size }

// Open opens the uploaded content for reading.
func (f *UploadedFile) Open() (multipart.File, error) { return f.header.Open() }

// MimeType returns the content type sniffed from the file content, not the
// one the client claimed.
func (f *UploadedFile) MimeType() string {
	if f.mime != "" {
		return f.mime
	}
	f.mime = "application/octet-stream"
	r, err := f.header.Open()
	if err != nil {
		return f.mime
	}
	defer r.Close()
	buf := make([]byte, 512)
	n, _ := io.ReadFull(r, buf)
	mt, _, err := mime.ParseMediaType(stdhttp.DetectContentType(buf[:n]))
	if err == nil {
		f.mime = mt
	}
	if f.mime == "application/zip" {
		if ra, ok := r.(io.ReaderAt); ok {
			if office := zipDocumentType(ra, f.header.Size); office != "" {
				f.mime = office
			}
		}
	}
	return f.mime
}

// zipDocumentType names the document format a zip archive holds: the
// Office Open XML formats (docx, xlsx, pptx) and the OpenDocument and
// EPUB formats, which are all zip files. It returns "" for any other
// archive, or one that cannot be read.
func zipDocumentType(r io.ReaderAt, size int64) string {
	zr, err := zip.NewReader(r, size)
	if err != nil {
		return ""
	}
	contentTypes := false
	for _, e := range zr.File {
		switch e.Name {
		case "mimetype":
			// OpenDocument and EPUB store their type, uncompressed, in
			// the first entry.
			if e.UncompressedSize64 > 0 && e.UncompressedSize64 < 128 {
				rc, err := e.Open()
				if err != nil {
					return ""
				}
				b, _ := io.ReadAll(io.LimitReader(rc, 128))
				rc.Close()
				if t := strings.TrimSpace(string(b)); strings.HasPrefix(t, "application/vnd.oasis.opendocument.") || t == "application/epub+zip" {
					return t
				}
			}
		case "[Content_Types].xml":
			contentTypes = true
		}
	}
	if !contentTypes {
		return ""
	}
	for _, e := range zr.File {
		switch {
		case strings.HasPrefix(e.Name, "word/"):
			return "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
		case strings.HasPrefix(e.Name, "xl/"):
			return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
		case strings.HasPrefix(e.Name, "ppt/"):
			return "application/vnd.openxmlformats-officedocument.presentationml.presentation"
		}
	}
	return ""
}

var extensionsByMime = map[string]string{
	"image/jpeg":      "jpg",
	"image/png":       "png",
	"image/gif":       "gif",
	"image/webp":      "webp",
	"image/bmp":       "bmp",
	"image/x-icon":    "ico",
	"image/svg+xml":   "svg",
	"application/pdf": "pdf",
	"application/zip": "zip",
	"application/vnd.openxmlformats-officedocument.wordprocessingml.document":   "docx",
	"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet":         "xlsx",
	"application/vnd.openxmlformats-officedocument.presentationml.presentation": "pptx",
	"application/vnd.oasis.opendocument.text":                                   "odt",
	"application/vnd.oasis.opendocument.spreadsheet":                            "ods",
	"application/vnd.oasis.opendocument.presentation":                           "odp",
	"application/epub+zip":     "epub",
	"application/x-gzip":       "gz",
	"application/json":         "json",
	"application/xml":          "xml",
	"text/xml":                 "xml",
	"text/plain":               "txt",
	"text/html":                "html",
	"text/css":                 "css",
	"text/csv":                 "csv",
	"text/javascript":          "js",
	"audio/mpeg":               "mp3",
	"audio/wave":               "wav",
	"audio/ogg":                "ogg",
	"video/mp4":                "mp4",
	"video/webm":               "webm",
	"video/avi":                "avi",
	"font/woff":                "woff",
	"font/woff2":               "woff2",
	"application/octet-stream": "",
}

// Extension guesses the extension from the sniffed content type. When the
// type is unknown it falls back to the client extension.
func (f *UploadedFile) Extension() string {
	mt := f.MimeType()
	if ext, ok := extensionsByMime[mt]; ok {
		if ext == "" {
			return strings.ToLower(f.ClientExtension())
		}
		return ext
	}
	if exts, err := mime.ExtensionsByType(mt); err == nil && len(exts) > 0 {
		return strings.TrimPrefix(exts[0], ".")
	}
	return strings.ToLower(f.ClientExtension())
}

// HashName returns a random file name with the guessed extension, as the
// source framework's hashName() does.
func (f *UploadedFile) HashName() string {
	name := str.Random(40)
	if ext := f.Extension(); ext != "" {
		name += "." + ext
	}
	return name
}

// Store saves the file in dir under a HashName and returns its path.
func (f *UploadedFile) Store(dir string) (string, error) {
	return f.StoreAs(dir, f.HashName())
}

// StoreAs saves the file in dir under name and returns its path. name must
// be a plain file name.
func (f *UploadedFile) StoreAs(dir, name string) (string, error) {
	if name == "" || name != filepath.Base(name) || name == "." || name == ".." {
		return "", stderrors.New("http: invalid file name " + strconv.Quote(name))
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	src, err := f.header.Open()
	if err != nil {
		return "", err
	}
	defer src.Close()
	path := filepath.Join(dir, name)
	dst, err := os.Create(path)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(dst, src); err != nil {
		_ = dst.Close()
		_ = os.Remove(path)
		return "", err
	}
	return path, dst.Close()
}

// bracketName converts a dotted key to a form field name: a.b.c -> a[b][c].
func bracketName(key string) string {
	parts := strings.Split(key, ".")
	if len(parts) == 1 {
		return key
	}
	var b strings.Builder
	b.WriteString(parts[0])
	for _, p := range parts[1:] {
		b.WriteByte('[')
		b.WriteString(p)
		b.WriteByte(']')
	}
	return b.String()
}

// filesFor returns the uploads stored under key (dotted or bracket form):
// the exact field, key[] and key[N] fields in index order.
func (c *Ctx) filesFor(key string) []*multipart.FileHeader {
	c.ensureBody()
	if c.state.form == nil || len(c.state.form.File) == 0 {
		return nil
	}
	name := bracketName(key)
	files := c.state.form.File
	out := slices.Clone(files[name])
	out = append(out, files[name+"[]"]...)
	type indexed struct {
		i  int
		hs []*multipart.FileHeader
	}
	var numbered []indexed
	prefix := name + "["
	for field, hs := range files {
		if rest, ok := strings.CutPrefix(field, prefix); ok && strings.HasSuffix(rest, "]") {
			if n, err := strconv.Atoi(strings.TrimSuffix(rest, "]")); err == nil {
				numbered = append(numbered, indexed{n, hs})
			}
		}
	}
	slices.SortFunc(numbered, func(a, b indexed) int { return a.i - b.i })
	for _, n := range numbered {
		out = append(out, n.hs...)
	}
	return out
}

// FormFile returns the first upload under key ("avatar", "photos" for
// photos[], or "user.avatar" for user[avatar]). It returns ErrNoFile when
// there is none, or the body parse error.
func (c *Ctx) FormFile(key string) (*UploadedFile, error) {
	hs := c.filesFor(key)
	if len(hs) == 0 {
		if c.state.parseErr != nil {
			return nil, c.state.parseErr
		}
		return nil, ErrNoFile
	}
	return &UploadedFile{header: hs[0]}, nil
}

// FormFiles returns every upload under key.
func (c *Ctx) FormFiles(key string) []*UploadedFile {
	hs := c.filesFor(key)
	out := make([]*UploadedFile, len(hs))
	for i, h := range hs {
		out[i] = &UploadedFile{header: h}
	}
	return out
}

// HasFile reports whether the request has a non-empty upload under key.
func (c *Ctx) HasFile(key string) bool {
	for _, h := range c.filesFor(key) {
		if h.Size > 0 {
			return true
		}
	}
	return false
}

// fileTree returns the uploads nested by field name, with *UploadedFile
// values, for All.
func (c *Ctx) fileTree() map[string]any {
	c.ensureBody()
	if c.state.form == nil || len(c.state.form.File) == 0 {
		return nil
	}
	vals := make(map[string][]any, len(c.state.form.File))
	for field, hs := range c.state.form.File {
		files := make([]any, len(hs))
		for i, h := range hs {
			files[i] = &UploadedFile{header: h}
		}
		vals[field] = files
	}
	return decodeBrackets(vals)
}
