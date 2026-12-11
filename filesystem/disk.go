package filesystem

import (
	"context"
	"errors"
	"io"
	"iter"
	"maps"
	"strings"
	"time"
	"unicode"
)

// Visibility is a file's visibility: the source framework's public and
// private, which drivers map to permissions or ACLs.
type Visibility string

// The visibilities.
const (
	Public  Visibility = "public"
	Private Visibility = "private"
)

// ParseVisibility checks a configured visibility ("public" or "private").
func ParseVisibility(s string) (Visibility, error) {
	switch Visibility(s) {
	case Public, Private:
		return Visibility(s), nil
	}
	return "", errors.New("filesystem: unknown visibility: " + s + ".")
}

var (
	// ErrReadOnly is returned by the writes of a read-only disk.
	ErrReadOnly = errors.New("filesystem: this is a read-only disk")
	// ErrPathTraversal is returned for a path that leaves the disk root
	// ("../x"): Flysystem's PathTraversalDetected.
	ErrPathTraversal = errors.New("filesystem: path traversal detected")
	// ErrCorruptedPath is returned for a path with control characters:
	// Flysystem's CorruptedPathDetected.
	ErrCorruptedPath = errors.New("filesystem: corrupted path detected")
	// ErrIsDirectory is returned when a file operation meets a directory.
	ErrIsDirectory = errors.New("filesystem: path is a directory")
	// ErrSymbolicLink is returned when a listing meets a symbolic link on
	// a local disk that disallows them (the default, as in Flysystem).
	ErrSymbolicLink = errors.New("filesystem: symbolic link encountered")
)

// FileInfo describes a file or directory of a disk.
type FileInfo struct {
	// Path is the path on the disk, without a leading slash.
	Path string
	// IsDir is true for a directory.
	IsDir bool
	// Size is the file size in bytes.
	Size int64
	// LastModified is the modification time; zero when unknown.
	LastModified time.Time
	// MimeType is the content type when the driver knows it cheaply (an
	// object store's metadata); empty otherwise. Adapter.MimeType detects
	// it when empty.
	MimeType string
	// Visibility is the file's visibility; empty when unknown.
	Visibility Visibility
}

// PutOptions are the options of a write: the source framework's
// $options array.
type PutOptions struct {
	// Visibility sets the file's visibility; the disk's configured
	// visibility when empty.
	Visibility Visibility
	// MimeType is the content type to store, for drivers that keep one.
	MimeType string
	// Metadata is user metadata, for drivers that keep it.
	Metadata map[string]string
	// Extra holds driver-specific options (for example S3's
	// "CacheControl"), passed through as the source does.
	Extra map[string]any
}

// PutOption sets a write option.
type PutOption func(*PutOptions)

// WithVisibility sets the visibility of a write.
func WithVisibility(v Visibility) PutOption { return func(o *PutOptions) { o.Visibility = v } }

// WithMimeType sets the content type of a write.
func WithMimeType(m string) PutOption { return func(o *PutOptions) { o.MimeType = m } }

// WithMetadata adds user metadata to a write.
func WithMetadata(md map[string]string) PutOption {
	return func(o *PutOptions) {
		if o.Metadata == nil {
			o.Metadata = map[string]string{}
		}
		maps.Copy(o.Metadata, md)
	}
}

// WithOption sets a driver-specific write option.
func WithOption(key string, v any) PutOption {
	return func(o *PutOptions) {
		if o.Extra == nil {
			o.Extra = map[string]any{}
		}
		o.Extra[key] = v
	}
}

// ApplyPutOptions collects write options; drivers call it in Put.
func ApplyPutOptions(opts []PutOption) PutOptions {
	var o PutOptions
	for _, f := range opts {
		if f != nil {
			f(&o)
		}
	}
	return o
}

// Disk is a storage backend: the small contract a driver implements. The
// convenience API of the source framework's FilesystemAdapter (json,
// append, files, url, response...) lives on Adapter, over any Disk.
//
// Paths are relative to the disk root and use forward slashes; drivers
// normalize them with NormalizePath. A missing file is an error that
// wraps fs.ErrNotExist.
type Disk interface {
	// Get returns a file's content.
	Get(ctx context.Context, path string) ([]byte, error)
	// ReadStream opens a file for reading; the caller closes it.
	ReadStream(ctx context.Context, path string) (io.ReadCloser, error)
	// Put writes r to path, creating parent directories and replacing an
	// existing file.
	Put(ctx context.Context, path string, r io.Reader, opts ...PutOption) error
	// Exists reports whether a file or a directory exists at path.
	Exists(ctx context.Context, path string) (bool, error)
	// Delete removes files; a missing file is not an error.
	Delete(ctx context.Context, paths ...string) error
	// Copy copies a file.
	Copy(ctx context.Context, from, to string) error
	// Move moves a file.
	Move(ctx context.Context, from, to string) error
	// Stat describes a file or directory.
	Stat(ctx context.Context, path string) (FileInfo, error)
	// List yields the files and directories in dir ("" for the root),
	// with every level below when recursive. A missing dir yields
	// nothing.
	List(ctx context.Context, dir string, recursive bool) iter.Seq2[FileInfo, error]
	// MakeDirectory creates a directory and its parents.
	MakeDirectory(ctx context.Context, path string) error
	// DeleteDirectory removes a directory and its content; a missing
	// directory is not an error.
	DeleteDirectory(ctx context.Context, path string) error
	// SetVisibility changes a file's visibility.
	SetVisibility(ctx context.Context, path string, v Visibility) error
}

// The optional interfaces below are what the source framework detects
// with method_exists on its adapters. Adapter checks the driver a factory
// returned (before the read-only and prefix decorators) for them.

// URLProvider is a driver that builds public URLs (S3's getUrl).
type URLProvider interface {
	URL(path string) (string, error)
}

// TemporaryURLProvider is a driver that builds expiring URLs (S3's
// presigned GET URLs).
type TemporaryURLProvider interface {
	TemporaryURL(ctx context.Context, path string, expires time.Time, opts ...URLOption) (string, error)
}

// TemporaryUploadURLProvider is a driver that builds expiring upload URLs
// (S3's presigned PUT URLs).
type TemporaryUploadURLProvider interface {
	TemporaryUploadURL(ctx context.Context, path string, expires time.Time, opts ...URLOption) (UploadURL, error)
}

// Checksummer is a driver that computes checksums itself (an object
// store's ETag, for example). Other drivers are hashed by streaming.
type Checksummer interface {
	Checksum(ctx context.Context, path, algo string) (string, error)
}

// VisibilityProvider is a driver that reads a file's visibility with a
// call of its own (S3's GetObjectAcl) instead of in Stat, as Flysystem's
// visibility() does. Adapter.Visibility prefers it.
type VisibilityProvider interface {
	Visibility(ctx context.Context, path string) (Visibility, error)
}

// UploadURL is a temporary upload URL and the headers the upload must
// send.
type UploadURL struct {
	URL     string
	Headers map[string]string
}

// URLOptions are the options of a temporary URL: the source framework's
// $options array (for S3, GetObject parameters such as
// ResponseContentType).
type URLOptions struct {
	Params map[string]any
}

// URLOption sets a temporary URL option.
type URLOption func(*URLOptions)

// WithURLParam sets a driver-specific temporary URL parameter.
func WithURLParam(key string, v any) URLOption {
	return func(o *URLOptions) {
		if o.Params == nil {
			o.Params = map[string]any{}
		}
		o.Params[key] = v
	}
}

// ApplyURLOptions collects temporary URL options.
func ApplyURLOptions(opts []URLOption) URLOptions {
	var o URLOptions
	for _, f := range opts {
		if f != nil {
			f(&o)
		}
	}
	return o
}

// NormalizePath is Flysystem's WhitespacePathNormalizer: backslashes
// become slashes, "." and empty segments go away, ".." removes the
// previous segment, and a ".." above the root is ErrPathTraversal.
// Control and other invisible characters are ErrCorruptedPath. The
// result has no leading or trailing slash; the root is "".
func NormalizePath(path string) (string, error) {
	path = strings.ReplaceAll(path, `\`, "/")
	for _, r := range path {
		// Flysystem rejects \p{C} except the usual whitespace characters.
		if unicode.Is(unicode.C, r) && r != ' ' {
			return "", ErrCorruptedPath
		}
	}
	if !strings.Contains(path, "/.") && !strings.Contains(path, "//") && !strings.HasPrefix(path, ".") {
		return strings.Trim(path, "/"), nil
	}
	parts := make([]string, 0, strings.Count(path, "/")+1)
	for seg := range strings.SplitSeq(path, "/") {
		switch seg {
		case "", ".":
		case "..":
			if len(parts) == 0 {
				return "", ErrPathTraversal
			}
			parts = parts[:len(parts)-1]
		default:
			parts = append(parts, seg)
		}
	}
	return strings.Join(parts, "/"), nil
}

// JoinPath joins disk path segments with "/", ignoring empty ones and
// trimming the slashes between them.
func JoinPath(parts ...string) string {
	var b strings.Builder
	for _, p := range parts {
		p = strings.Trim(p, "/")
		if p == "" {
			continue
		}
		if b.Len() > 0 {
			b.WriteByte('/')
		}
		b.WriteString(p)
	}
	return b.String()
}
