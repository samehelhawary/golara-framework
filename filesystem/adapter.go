package filesystem

import (
	"bytes"
	"context"
	"crypto/md5"  //nolint:gosec // md5 is Flysystem's default checksum, not a security measure
	"crypto/sha1" //nolint:gosec // a checksum algorithm the source accepts
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"hash/crc32"
	"io"
	"io/fs"
	"maps"
	"os"
	"slices"
	"strings"
	"time"
)

// SignedURLs builds the signed URLs of a served local disk: the subset
// of routing.URL that the source framework's LocalFilesystemAdapter uses.
// routing.URL implements it.
type SignedURLs interface {
	TemporarySignedRoutePath(name string, expires time.Time, params ...any) (string, error)
	To(path string, extra ...string) string
}

// TemporaryURLFunc builds a temporary URL: the callback of the source
// framework's buildTemporaryUrlsUsing.
type TemporaryURLFunc func(ctx context.Context, path string, expires time.Time, opts URLOptions) (string, error)

// TemporaryUploadURLFunc builds a temporary upload URL: the callback of
// buildTemporaryUploadUrlsUsing.
type TemporaryUploadURLFunc func(ctx context.Context, path string, expires time.Time, opts URLOptions) (UploadURL, error)

// Adapter is a configured disk with the source framework's
// FilesystemAdapter API: the type Manager.Disk returns. It embeds the
// disk (after the read-only and prefix decorators), so it is a Disk
// itself, and adds the convenience methods over it.
//
// Unlike the source, errors are always returned (the "throw" key has no
// effect): a missing file is an error wrapping fs.ErrNotExist rather than
// null or false.
type Adapter struct {
	Disk
	name   string
	driver Disk
	cfg    map[string]any
	prefix string
	root   string
	sep    string

	serveSigned bool
	urls        func(ctx context.Context) SignedURLs

	serveFn         ServeFunc
	tempURLFn       TemporaryURLFunc
	tempUploadURLFn TemporaryUploadURLFunc
}

// NewAdapter wraps the disk a driver built. driver is the undecorated
// disk (checked for URLProvider and the other optional interfaces);
// cfg is the disk configuration ("prefix", "read-only", "url", "root",
// "directory_separator" are read). The read-only and prefix decorators
// are applied here, as the source's createFlysystem does.
func NewAdapter(name string, driver Disk, cfg map[string]any) (*Adapter, error) {
	if cfg == nil {
		cfg = map[string]any{}
	}
	d := driver
	if boolOf(cfg["read-only"]) {
		d = NewReadOnly(d)
	}
	prefix := strOf(cfg["prefix"])
	if prefix != "" {
		p, err := NewPrefixed(d, prefix)
		if err != nil {
			return nil, err
		}
		d = p
	}
	sep := strOf(cfg["directory_separator"])
	if sep == "" {
		sep = string(os.PathSeparator)
	}
	return &Adapter{Disk: d, name: name, driver: driver, cfg: cfg, prefix: prefix, root: strOf(cfg["root"]), sep: sep}, nil
}

// Name returns the disk name ("ondemand" for a built disk).
func (a *Adapter) Name() string { return a.name }

// Driver returns the disk the driver built, before the decorators.
func (a *Adapter) Driver() Disk { return a.driver }

// Config returns a copy of the disk configuration.
func (a *Adapter) Config() map[string]any { return maps.Clone(a.cfg) }

// ServeSignedURLs makes TemporaryURL and TemporaryUploadURL of a local
// disk build signed URLs to the "storage.<disk>" routes: the source's
// shouldServeSignedUrls.
func (a *Adapter) ServeSignedURLs(serve bool, urls func(ctx context.Context) SignedURLs) *Adapter {
	a.serveSigned, a.urls = serve, urls
	return a
}

// ServeUsing replaces how Serve responds. Set it at boot.
func (a *Adapter) ServeUsing(fn ServeFunc) { a.serveFn = fn }

// BuildTemporaryURLsUsing sets how TemporaryURL builds URLs. Set it at
// boot.
func (a *Adapter) BuildTemporaryURLsUsing(fn TemporaryURLFunc) { a.tempURLFn = fn }

// BuildTemporaryUploadURLsUsing sets how TemporaryUploadURL builds URLs.
// Set it at boot.
func (a *Adapter) BuildTemporaryUploadURLsUsing(fn TemporaryUploadURLFunc) {
	a.tempUploadURLFn = fn
}

// ----- existence -----

// Missing reports whether nothing exists at path.
func (a *Adapter) Missing(ctx context.Context, path string) (bool, error) {
	ok, err := a.Exists(ctx, path)
	return !ok, err
}

// FileExists reports whether a file exists at path.
func (a *Adapter) FileExists(ctx context.Context, path string) (bool, error) {
	fi, err := a.Stat(ctx, path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil && !fi.IsDir, err
}

// FileMissing reports whether no file exists at path.
func (a *Adapter) FileMissing(ctx context.Context, path string) (bool, error) {
	ok, err := a.FileExists(ctx, path)
	return !ok, err
}

// DirectoryExists reports whether a directory exists at path.
func (a *Adapter) DirectoryExists(ctx context.Context, path string) (bool, error) {
	fi, err := a.Stat(ctx, path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil && fi.IsDir, err
}

// DirectoryMissing reports whether no directory exists at path.
func (a *Adapter) DirectoryMissing(ctx context.Context, path string) (bool, error) {
	ok, err := a.DirectoryExists(ctx, path)
	return !ok, err
}

// Path returns the full path of a file: the configured root and prefix
// joined to the normalized path, as the source's path() does. A path
// above the root is ErrPathTraversal.
func (a *Adapter) Path(path string) (string, error) {
	np, err := NormalizePath(path)
	if err != nil {
		return "", err
	}
	root := a.root
	if a.prefix != "" {
		root = prefixPath(root, a.sep, a.prefix)
	}
	return prefixPath(root, a.sep, np), nil
}

// prefixPath is Flysystem's PathPrefixer::prefixPath.
func prefixPath(prefix, sep, path string) string {
	prefix = strings.TrimRight(prefix, `\/`)
	if prefix != "" {
		prefix += sep
	}
	return prefix + strings.TrimLeft(path, `\/`)
}

// ----- reading -----

// JSON decodes a JSON file into v.
func (a *Adapter) JSON(ctx context.Context, path string, v any) error {
	b, err := a.Get(ctx, path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// GetString returns a file's content as a string.
func (a *Adapter) GetString(ctx context.Context, path string) (string, error) {
	b, err := a.Get(ctx, path)
	return string(b), err
}

// ----- writing -----

// PutBytes writes b to path.
func (a *Adapter) PutBytes(ctx context.Context, path string, b []byte, opts ...PutOption) error {
	return a.Put(ctx, path, bytes.NewReader(b), opts...)
}

// PutString writes s to path.
func (a *Adapter) PutString(ctx context.Context, path, s string, opts ...PutOption) error {
	return a.Put(ctx, path, strings.NewReader(s), opts...)
}

// Prepend writes data before a file's content, with a separator ("\n"
// when none is given); a missing file gets data alone.
func (a *Adapter) Prepend(ctx context.Context, path, data string, separator ...string) error {
	sep := sepOf(separator)
	cur, err := a.existingContent(ctx, path)
	if err != nil {
		return err
	}
	if cur == nil {
		return a.PutString(ctx, path, data)
	}
	return a.PutString(ctx, path, data+sep+string(cur))
}

// Append writes data after a file's content, with a separator ("\n" when
// none is given); a missing file gets data alone.
func (a *Adapter) Append(ctx context.Context, path, data string, separator ...string) error {
	sep := sepOf(separator)
	cur, err := a.existingContent(ctx, path)
	if err != nil {
		return err
	}
	if cur == nil {
		return a.PutString(ctx, path, data)
	}
	return a.PutString(ctx, path, string(cur)+sep+data)
}

func sepOf(s []string) string {
	if len(s) > 0 {
		return s[0]
	}
	return "\n"
}

// existingContent returns the file's content, or nil when there is no
// file.
func (a *Adapter) existingContent(ctx context.Context, path string) ([]byte, error) {
	ok, err := a.FileExists(ctx, path)
	if err != nil || !ok {
		return nil, err
	}
	b, err := a.Get(ctx, path)
	if b == nil && err == nil {
		b = []byte{}
	}
	return b, err
}

// CopyToDisk copies a file to another disk, under to (from when empty).
// Copying a file onto itself is an error.
func (a *Adapter) CopyToDisk(ctx context.Context, dest Disk, from, to string, opts ...PutOption) error {
	if to == "" {
		to = from
	}
	if dest == Disk(a) && to == from {
		return errors.New("filesystem: cannot copy a file to the same disk and path")
	}
	src, err := a.ReadStream(ctx, from)
	if err != nil {
		return err
	}
	defer src.Close()
	return dest.Put(ctx, to, src, opts...)
}

// MoveToDisk copies a file to another disk and deletes it here.
func (a *Adapter) MoveToDisk(ctx context.Context, dest Disk, from, to string, opts ...PutOption) error {
	if err := a.CopyToDisk(ctx, dest, from, to, opts...); err != nil {
		return err
	}
	return a.Delete(ctx, from)
}

// ----- metadata -----

// Visibility returns a file's visibility (the source's getVisibility).
func (a *Adapter) Visibility(ctx context.Context, path string) (Visibility, error) {
	if p, ok := a.driver.(VisibilityProvider); ok {
		np, err := NormalizePath(path)
		if err != nil {
			return "", err
		}
		return p.Visibility(ctx, a.prefixed(np))
	}
	fi, err := a.Stat(ctx, path)
	if err != nil {
		return "", err
	}
	if fi.Visibility == Public {
		return Public, nil
	}
	return Private, nil
}

// Size returns a file's size.
func (a *Adapter) Size(ctx context.Context, path string) (int64, error) {
	fi, err := a.fileInfo(ctx, path)
	return fi.Size, err
}

// LastModified returns a file's modification time.
func (a *Adapter) LastModified(ctx context.Context, path string) (time.Time, error) {
	fi, err := a.fileInfo(ctx, path)
	return fi.LastModified, err
}

func (a *Adapter) fileInfo(ctx context.Context, path string) (FileInfo, error) {
	fi, err := a.Stat(ctx, path)
	if err == nil && fi.IsDir {
		return FileInfo{}, fmt.Errorf("filesystem: unable to retrieve the metadata of %s: %w", path, ErrIsDirectory)
	}
	return fi, err
}

// MimeType returns a file's content type: the driver's when it keeps
// one, else detected from the content, falling back to the extension for
// inconclusive results (Flysystem's FinfoMimeTypeDetector).
func (a *Adapter) MimeType(ctx context.Context, path string) (string, error) {
	fi, err := a.fileInfo(ctx, path)
	if err != nil {
		return "", err
	}
	if fi.MimeType != "" {
		return fi.MimeType, nil
	}
	rc, err := a.ReadStream(ctx, path)
	if err != nil {
		return "", err
	}
	defer rc.Close()
	return DetectMimeType(path, readAllSmall(rc, 512)), nil
}

// Checksum returns a file's checksum, hex encoded: md5 by default, or
// one of "sha1", "sha256", "sha512", "crc32b" (the source's
// checksum_algo option).
func (a *Adapter) Checksum(ctx context.Context, path string, algo ...string) (string, error) {
	al := "md5"
	if len(algo) > 0 && algo[0] != "" {
		al = algo[0]
	}
	if c, ok := a.driver.(Checksummer); ok && a.prefix == "" {
		return c.Checksum(ctx, path, al)
	}
	rc, err := a.ReadStream(ctx, path)
	if err != nil {
		return "", err
	}
	defer rc.Close()
	return hashReader(rc, al)
}

// HashReader hashes a stream with one of the Checksum algorithms ("md5",
// "sha1", "sha256", "sha512", "crc32b"), hex encoded; drivers with a
// Checksummer use it for the algorithms they cannot answer themselves.
func HashReader(r io.Reader, algo string) (string, error) { return hashReader(r, algo) }

func hashReader(r io.Reader, algo string) (string, error) {
	var h hash.Hash
	switch algo {
	case "md5":
		h = md5.New() //nolint:gosec // see the import
	case "sha1":
		h = sha1.New() //nolint:gosec // see the import
	case "sha256":
		h = sha256.New()
	case "sha512":
		h = sha512.New()
	case "crc32b":
		h = crc32.NewIEEE()
	default:
		return "", fmt.Errorf("filesystem: unsupported checksum algorithm %q", algo)
	}
	if _, err := io.Copy(h, r); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// ----- listing -----

// Files returns the file paths in dir ("" for the root), sorted, with
// those below when recursive.
func (a *Adapter) Files(ctx context.Context, dir string, recursive ...bool) ([]string, error) {
	out, err := a.collect(ctx, dir, len(recursive) > 0 && recursive[0], false)
	slices.Sort(out)
	return out, err
}

// AllFiles returns every file path below dir, sorted.
func (a *Adapter) AllFiles(ctx context.Context, dir string) ([]string, error) {
	return a.Files(ctx, dir, true)
}

// Directories returns the directory paths in dir, with those below when
// recursive, in listing order.
func (a *Adapter) Directories(ctx context.Context, dir string, recursive ...bool) ([]string, error) {
	return a.collect(ctx, dir, len(recursive) > 0 && recursive[0], true)
}

// AllDirectories returns every directory path below dir.
func (a *Adapter) AllDirectories(ctx context.Context, dir string) ([]string, error) {
	return a.Directories(ctx, dir, true)
}

func (a *Adapter) collect(ctx context.Context, dir string, recursive, dirs bool) ([]string, error) {
	out := []string{}
	for fi, err := range a.List(ctx, dir, recursive) {
		if err != nil {
			return out, err
		}
		if fi.IsDir == dirs {
			out = append(out, fi.Path)
		}
	}
	return out, nil
}

// ----- URLs -----

// URL returns a file's public URL: the driver's (URLProvider), else the
// "url" key joined to the path, else for a local disk "/storage/<path>"
// (without the "public/" a default-disk path may carry).
func (a *Adapter) URL(path string) (string, error) {
	p := path
	if a.prefix != "" {
		p = concatPathToURL(a.prefix, path)
	}
	if u, ok := a.driver.(URLProvider); ok {
		return u.URL(p)
	}
	if base := strOf(a.cfg["url"]); base != "" {
		return concatPathToURL(base, p), nil
	}
	if _, ok := a.driver.(*Local); ok {
		p = "/storage/" + p
		if strings.Contains(p, "/storage/public/") {
			p = strings.Replace(p, "/public/", "/", 1)
		}
		return p, nil
	}
	return "", errUnsupported("retrieving URLs")
}

func concatPathToURL(url, path string) string {
	return strings.TrimRight(url, "/") + "/" + strings.TrimLeft(path, "/")
}

func (a *Adapter) isLocal() bool {
	_, ok := a.driver.(*Local)
	return ok
}

// ProvidesTemporaryURLs reports whether TemporaryURL can build URLs.
func (a *Adapter) ProvidesTemporaryURLs() bool {
	if a.tempURLFn != nil {
		return true
	}
	if a.isLocal() {
		return a.signer(context.Background()) != nil
	}
	return providesTemporaryURLs(a.driver)
}

// ProvidesTemporaryUploadURLs reports whether TemporaryUploadURL can
// build URLs.
func (a *Adapter) ProvidesTemporaryUploadURLs() bool {
	if a.tempUploadURLFn != nil {
		return true
	}
	if a.isLocal() {
		return a.signer(context.Background()) != nil
	}
	return providesTemporaryUploadURLs(a.driver)
}

func providesTemporaryURLs(d Disk) bool {
	switch x := d.(type) {
	case *Adapter:
		return x.ProvidesTemporaryURLs()
	case *ReadThrough:
		return x.providesTemporaryURLs()
	}
	_, ok := d.(TemporaryURLProvider)
	return ok
}

func providesTemporaryUploadURLs(d Disk) bool {
	switch x := d.(type) {
	case *Adapter:
		return x.ProvidesTemporaryUploadURLs()
	case *ReadThrough:
		return x.providesTemporaryUploadURLs()
	}
	_, ok := d.(TemporaryUploadURLProvider)
	return ok
}

// TemporaryURL returns a URL to a file that expires at expires. A local
// disk with "serve" gives a signed URL to its storage route; other disks
// use their driver (S3 presigned URLs) or the BuildTemporaryURLsUsing
// callback.
func (a *Adapter) TemporaryURL(ctx context.Context, path string, expires time.Time, opts ...URLOption) (string, error) {
	o := ApplyURLOptions(opts)
	if a.isLocal() {
		if a.tempURLFn != nil {
			return a.tempURLFn(ctx, path, expires, o)
		}
		u := a.signer(ctx)
		if u == nil {
			return "", errUnsupported("creating temporary URLs")
		}
		rel, err := u.TemporarySignedRoutePath("storage."+a.name, expires, map[string]any{"path": path})
		if err != nil {
			return "", err
		}
		return u.To(rel), nil
	}
	if _, ok := a.driver.(*ReadThrough); ok && a.tempURLFn != nil {
		// The source's ReadThroughFilesystem prefers the callback.
		return a.tempURLFn(ctx, path, expires, o)
	}
	if p, ok := a.driver.(TemporaryURLProvider); ok {
		return p.TemporaryURL(ctx, a.prefixed(path), expires, opts...)
	}
	if a.tempURLFn != nil {
		return a.tempURLFn(ctx, path, expires, o)
	}
	return "", errUnsupported("creating temporary URLs")
}

// TemporaryUploadURL returns a URL that accepts an upload of path until
// expires, with the headers the upload must send.
func (a *Adapter) TemporaryUploadURL(ctx context.Context, path string, expires time.Time, opts ...URLOption) (UploadURL, error) {
	o := ApplyURLOptions(opts)
	if a.isLocal() {
		if a.tempUploadURLFn != nil {
			return a.tempUploadURLFn(ctx, path, expires, o)
		}
		u := a.signer(ctx)
		if u == nil {
			return UploadURL{}, errUnsupported("creating temporary upload URLs")
		}
		rel, err := u.TemporarySignedRoutePath("storage."+a.name+".upload", expires, map[string]any{"path": path, "upload": "1"})
		if err != nil {
			return UploadURL{}, err
		}
		return UploadURL{URL: u.To(rel), Headers: map[string]string{}}, nil
	}
	if _, ok := a.driver.(*ReadThrough); ok && a.tempUploadURLFn != nil {
		return a.tempUploadURLFn(ctx, path, expires, o)
	}
	if p, ok := a.driver.(TemporaryUploadURLProvider); ok {
		return p.TemporaryUploadURL(ctx, a.prefixed(path), expires, opts...)
	}
	if a.tempUploadURLFn != nil {
		return a.tempUploadURLFn(ctx, path, expires, o)
	}
	return UploadURL{}, errUnsupported("creating temporary upload URLs")
}

// signer is the signed URL generator of a served local disk, or nil.
func (a *Adapter) signer(ctx context.Context) SignedURLs {
	if !a.serveSigned || a.urls == nil {
		return nil
	}
	return a.urls(ctx)
}

// prefixed is path under the configured prefix, for the undecorated
// driver.
func (a *Adapter) prefixed(path string) string {
	if a.prefix == "" {
		return path
	}
	return JoinPath(a.prefix, path)
}

// ----- helpers -----

func errUnsupported(what string) error {
	return fmt.Errorf("filesystem: this driver does not support %s: %w", what, errors.ErrUnsupported)
}

func bytesReader(b []byte) io.Reader { return bytes.NewReader(b) }

func strOf(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case nil:
		return ""
	}
	return fmt.Sprint(v)
}

func boolOf(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		return x == "1" || strings.EqualFold(x, "true") || strings.EqualFold(x, "on") || strings.EqualFold(x, "yes")
	case int:
		return x != 0
	case int64:
		return x != 0
	case float64:
		return x != 0
	}
	return false
}
