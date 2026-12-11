package http

import (
	"io"
	"mime"
	"mime/multipart"
	stdhttp "net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/samehelhawary/golara-framework/support/str"
)

// File is a file on the local filesystem to store on a disk: the source
// framework's Illuminate\Http\File. Like an UploadedFile it has a
// HashName and opens for reading, so filesystem's PutFile takes both.
type File struct {
	path string
	mime string
}

// NewFile returns the file at path. It is not opened until needed.
func NewFile(path string) *File { return &File{path: path} }

// Path returns the file's path.
func (f *File) Path() string { return f.path }

// Open opens the file.
func (f *File) Open() (multipart.File, error) { return os.Open(f.path) }

// Size returns the file size, or -1 when it cannot be read.
func (f *File) Size() int64 {
	fi, err := os.Stat(f.path)
	if err != nil {
		return -1
	}
	return fi.Size()
}

// MimeType returns the content type sniffed from the content.
func (f *File) MimeType() string {
	if f.mime != "" {
		return f.mime
	}
	f.mime = "application/octet-stream"
	r, err := os.Open(f.path)
	if err != nil {
		return f.mime
	}
	defer r.Close()
	buf := make([]byte, 512)
	n, _ := io.ReadFull(r, buf)
	if mt, _, err := mime.ParseMediaType(stdhttp.DetectContentType(buf[:n])); err == nil {
		f.mime = mt
	}
	return f.mime
}

// Extension guesses the extension from the content, falling back to the
// file name's.
func (f *File) Extension() string {
	return guessExtension(f.MimeType(), strings.TrimPrefix(filepath.Ext(f.path), "."))
}

// HashName returns a random 40-character name with the guessed
// extension, as the source framework's hashName() does.
func (f *File) HashName() string {
	name := str.Random(40)
	if ext := f.Extension(); ext != "" {
		name += "." + ext
	}
	return name
}

// guessExtension is the extension of a sniffed type, or the name's
// extension when the type says nothing.
func guessExtension(mt, nameExt string) string {
	if ext, ok := extensionsByMime[mt]; ok {
		if ext == "" {
			return strings.ToLower(nameExt)
		}
		return ext
	}
	if exts, err := mime.ExtensionsByType(mt); err == nil && len(exts) > 0 {
		return strings.TrimPrefix(exts[0], ".")
	}
	return strings.ToLower(nameExt)
}
