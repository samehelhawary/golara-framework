package filesystem

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"iter"
	"os"
	"time"
)

// ReadThroughOptions configure a read-through disk: the source
// framework's read-through driver keys.
type ReadThroughOptions struct {
	// ThrowOnPromotionFailure makes a read fail when the file read from
	// the fallback cannot be written to the primary disk
	// (throw_on_promotion_failure).
	ThrowOnPromotionFailure bool
	// NoCopy reads from the fallback without copying the file to the
	// primary disk (copy: false).
	NoCopy bool
}

// ReadThrough reads from a primary disk and falls back to a second one,
// copying ("promoting") files it reads from the fallback to the primary:
// the source framework's ReadThroughFilesystemAdapter. Writes go to the
// primary; deletes and moves remove the fallback copy too. Listings come
// from the primary only.
type ReadThrough struct {
	primary, fallback Disk
	opts              ReadThroughOptions
}

var _ Disk = (*ReadThrough)(nil)

// NewReadThrough returns a read-through disk over primary and fallback.
func NewReadThrough(primary, fallback Disk, opts ReadThroughOptions) *ReadThrough {
	return &ReadThrough{primary: primary, fallback: fallback, opts: opts}
}

// Primary returns the primary disk.
func (d *ReadThrough) Primary() Disk { return d.primary }

// Fallback returns the fallback disk.
func (d *ReadThrough) Fallback() Disk { return d.fallback }

func (d *ReadThrough) fileExists(ctx context.Context, disk Disk, p string) bool {
	fi, err := disk.Stat(ctx, p)
	return err == nil && !fi.IsDir
}

// readerFor is the primary when it has the file, else the fallback.
func (d *ReadThrough) readerFor(ctx context.Context, p string) Disk {
	if d.fileExists(ctx, d.primary, p) {
		return d.primary
	}
	return d.fallback
}

func (d *ReadThrough) promotionFailed(p string, err error) error {
	if d.opts.ThrowOnPromotionFailure {
		return fmt.Errorf("filesystem: unable to read file from location: %s. Unable to promote file to the primary filesystem.: %w", p, err)
	}
	return nil
}

// Exists reports whether either disk has the path.
func (d *ReadThrough) Exists(ctx context.Context, p string) (bool, error) {
	ok, err := d.primary.Exists(ctx, p)
	if ok || err != nil {
		return ok, err
	}
	return d.fallback.Exists(ctx, p)
}

// Get reads from the primary, else from the fallback, promoting the file.
func (d *ReadThrough) Get(ctx context.Context, p string) ([]byte, error) {
	if d.fileExists(ctx, d.primary, p) {
		return d.primary.Get(ctx, p)
	}
	b, err := d.fallback.Get(ctx, p)
	if err != nil || d.opts.NoCopy {
		return b, err
	}
	if d.fileExists(ctx, d.primary, p) {
		return d.primary.Get(ctx, p)
	}
	if err := d.primary.Put(ctx, p, bytesReader(b)); err != nil {
		if perr := d.promotionFailed(p, err); perr != nil {
			return nil, perr
		}
	}
	return b, nil
}

// ReadStream opens the file on the primary, else copies the fallback's
// stream to a temporary file, promotes it and returns it.
func (d *ReadThrough) ReadStream(ctx context.Context, p string) (io.ReadCloser, error) {
	if d.fileExists(ctx, d.primary, p) {
		return d.primary.ReadStream(ctx, p)
	}
	if d.opts.NoCopy {
		return d.fallback.ReadStream(ctx, p)
	}
	src, err := d.fallback.ReadStream(ctx, p)
	if err != nil {
		return nil, err
	}
	tmp, err := os.CreateTemp("", "golara-read-through-*")
	if err != nil {
		_ = src.Close()
		return nil, err
	}
	_, err = io.Copy(tmp, src)
	_ = src.Close()
	if err == nil {
		_, err = tmp.Seek(0, io.SeekStart)
	}
	if err != nil {
		removeTemp(tmp)
		return nil, err
	}
	if d.fileExists(ctx, d.primary, p) {
		removeTemp(tmp)
		return d.primary.ReadStream(ctx, p)
	}
	if err := d.primary.Put(ctx, p, tmp); err != nil {
		if perr := d.promotionFailed(p, err); perr != nil {
			removeTemp(tmp)
			return nil, perr
		}
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		removeTemp(tmp)
		return nil, err
	}
	return &tempFile{tmp}, nil
}

// tempFile removes itself when closed.
type tempFile struct{ *os.File }

func (t *tempFile) Close() error {
	err := t.File.Close()
	_ = os.Remove(t.Name())
	return err
}

func removeTemp(f *os.File) {
	_ = f.Close()
	_ = os.Remove(f.Name())
}

// Put writes to the primary.
func (d *ReadThrough) Put(ctx context.Context, p string, r io.Reader, opts ...PutOption) error {
	return d.primary.Put(ctx, p, r, opts...)
}

// Delete removes the files from both disks.
func (d *ReadThrough) Delete(ctx context.Context, paths ...string) error {
	for _, p := range paths {
		if d.fileExists(ctx, d.fallback, p) {
			if err := d.fallback.Delete(ctx, p); err != nil {
				return err
			}
		}
		if err := d.primary.Delete(ctx, p); err != nil {
			return err
		}
	}
	return nil
}

// DeleteDirectory removes the directory from both disks.
func (d *ReadThrough) DeleteDirectory(ctx context.Context, p string) error {
	if fi, err := d.fallback.Stat(ctx, p); err == nil && fi.IsDir {
		if err := d.fallback.DeleteDirectory(ctx, p); err != nil {
			return err
		}
	}
	return d.primary.DeleteDirectory(ctx, p)
}

// MakeDirectory creates the directory on the primary.
func (d *ReadThrough) MakeDirectory(ctx context.Context, p string) error {
	return d.primary.MakeDirectory(ctx, p)
}

// SetVisibility changes the visibility where the file is read from.
func (d *ReadThrough) SetVisibility(ctx context.Context, p string, v Visibility) error {
	return d.readerFor(ctx, p).SetVisibility(ctx, p, v)
}

// Stat describes the file where it is read from.
func (d *ReadThrough) Stat(ctx context.Context, p string) (FileInfo, error) {
	fi, err := d.primary.Stat(ctx, p)
	if err == nil {
		return fi, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return fi, err
	}
	return d.fallback.Stat(ctx, p)
}

// List lists the primary.
func (d *ReadThrough) List(ctx context.Context, dir string, recursive bool) iter.Seq2[FileInfo, error] {
	return d.primary.List(ctx, dir, recursive)
}

// Copy copies on the primary, or from the fallback to the primary.
func (d *ReadThrough) Copy(ctx context.Context, from, to string) error {
	if d.fileExists(ctx, d.primary, from) {
		return d.primary.Copy(ctx, from, to)
	}
	if err := d.copyFromFallback(ctx, from, to); err != nil {
		return fmt.Errorf("filesystem: unable to copy file from %s to %s: %w", from, to, err)
	}
	return nil
}

// Move moves on the primary (copying from the fallback when needed) and
// removes the fallback's copy.
func (d *ReadThrough) Move(ctx context.Context, from, to string) error {
	if d.fileExists(ctx, d.primary, from) {
		if err := d.primary.Move(ctx, from, to); err != nil {
			return err
		}
	} else if err := d.copyFromFallback(ctx, from, to); err != nil {
		return fmt.Errorf("filesystem: unable to move file from %s to %s: %w", from, to, err)
	}
	if d.fileExists(ctx, d.fallback, from) {
		if err := d.fallback.Delete(ctx, from); err != nil {
			return fmt.Errorf("filesystem: unable to move file from %s to %s: %w", from, to, err)
		}
	}
	return nil
}

func (d *ReadThrough) copyFromFallback(ctx context.Context, from, to string) error {
	src, err := d.fallback.ReadStream(ctx, from)
	if err != nil {
		return err
	}
	defer src.Close()
	return d.primary.Put(ctx, to, src)
}

// URL is the URL of the disk the file is read from (the source's
// ReadThroughFilesystem::url).
func (d *ReadThrough) URL(p string) (string, error) {
	if u, ok := d.readerFor(context.Background(), p).(URLProvider); ok {
		return u.URL(p)
	}
	return "", errUnsupported("retrieving URLs")
}

// TemporaryURL is the temporary URL of the disk the file is read from.
func (d *ReadThrough) TemporaryURL(ctx context.Context, p string, expires time.Time, opts ...URLOption) (string, error) {
	if u, ok := d.readerFor(ctx, p).(TemporaryURLProvider); ok {
		return u.TemporaryURL(ctx, p, expires, opts...)
	}
	return "", errUnsupported("creating temporary URLs")
}

// TemporaryUploadURL is the primary's temporary upload URL.
func (d *ReadThrough) TemporaryUploadURL(ctx context.Context, p string, expires time.Time, opts ...URLOption) (UploadURL, error) {
	if u, ok := d.primary.(TemporaryUploadURLProvider); ok {
		return u.TemporaryUploadURL(ctx, p, expires, opts...)
	}
	return UploadURL{}, errUnsupported("creating temporary upload URLs")
}

// providesTemporaryURLs reports whether either disk builds temporary
// URLs.
func (d *ReadThrough) providesTemporaryURLs() bool {
	return providesTemporaryURLs(d.primary) || providesTemporaryURLs(d.fallback)
}

func (d *ReadThrough) providesTemporaryUploadURLs() bool {
	return providesTemporaryUploadURLs(d.primary)
}
