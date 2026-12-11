package filesystem

import (
	"context"
	"io"
	"iter"
	"strings"
)

// Prefixed is a disk under a path prefix of another disk: Flysystem's
// PathPrefixedAdapter, which the source framework's scoped driver and the
// "prefix" disk key use. Paths given to it and returned by it are
// relative to the prefix.
type Prefixed struct {
	disk   Disk
	prefix string
}

var _ Disk = (*Prefixed)(nil)

// NewPrefixed returns d scoped to prefix.
func NewPrefixed(d Disk, prefix string) (*Prefixed, error) {
	np, err := NormalizePath(prefix)
	if err != nil {
		return nil, err
	}
	return &Prefixed{disk: d, prefix: np}, nil
}

// Prefix returns the prefix.
func (p *Prefixed) Prefix() string { return p.prefix }

// Unwrap returns the scoped disk.
func (p *Prefixed) Unwrap() Disk { return p.disk }

func (p *Prefixed) path(s string) (string, error) {
	ns, err := NormalizePath(s)
	if err != nil {
		return "", err
	}
	return JoinPath(p.prefix, ns), nil
}

func (p *Prefixed) strip(s string) string {
	if p.prefix == "" {
		return s
	}
	if s == p.prefix {
		return ""
	}
	return strings.TrimPrefix(s, p.prefix+"/")
}

// Get returns a file's content.
func (p *Prefixed) Get(ctx context.Context, s string) ([]byte, error) {
	full, err := p.path(s)
	if err != nil {
		return nil, err
	}
	return p.disk.Get(ctx, full)
}

// ReadStream opens a file.
func (p *Prefixed) ReadStream(ctx context.Context, s string) (io.ReadCloser, error) {
	full, err := p.path(s)
	if err != nil {
		return nil, err
	}
	return p.disk.ReadStream(ctx, full)
}

// Put writes a file.
func (p *Prefixed) Put(ctx context.Context, s string, r io.Reader, opts ...PutOption) error {
	full, err := p.path(s)
	if err != nil {
		return err
	}
	return p.disk.Put(ctx, full, r, opts...)
}

// Exists reports whether a file or directory exists.
func (p *Prefixed) Exists(ctx context.Context, s string) (bool, error) {
	full, err := p.path(s)
	if err != nil {
		return false, err
	}
	return p.disk.Exists(ctx, full)
}

// Delete removes files.
func (p *Prefixed) Delete(ctx context.Context, paths ...string) error {
	full := make([]string, len(paths))
	for i, s := range paths {
		f, err := p.path(s)
		if err != nil {
			return err
		}
		full[i] = f
	}
	return p.disk.Delete(ctx, full...)
}

// Copy copies a file.
func (p *Prefixed) Copy(ctx context.Context, from, to string) error {
	f, err := p.path(from)
	if err != nil {
		return err
	}
	t, err := p.path(to)
	if err != nil {
		return err
	}
	return p.disk.Copy(ctx, f, t)
}

// Move moves a file.
func (p *Prefixed) Move(ctx context.Context, from, to string) error {
	f, err := p.path(from)
	if err != nil {
		return err
	}
	t, err := p.path(to)
	if err != nil {
		return err
	}
	return p.disk.Move(ctx, f, t)
}

// Stat describes a file or directory.
func (p *Prefixed) Stat(ctx context.Context, s string) (FileInfo, error) {
	full, err := p.path(s)
	if err != nil {
		return FileInfo{}, err
	}
	fi, err := p.disk.Stat(ctx, full)
	fi.Path = p.strip(fi.Path)
	return fi, err
}

// List yields the content of dir with paths relative to the prefix.
func (p *Prefixed) List(ctx context.Context, dir string, recursive bool) iter.Seq2[FileInfo, error] {
	return func(yield func(FileInfo, error) bool) {
		full, err := p.path(dir)
		if err != nil {
			yield(FileInfo{}, err)
			return
		}
		for fi, err := range p.disk.List(ctx, full, recursive) {
			fi.Path = p.strip(fi.Path)
			if !yield(fi, err) {
				return
			}
		}
	}
}

// MakeDirectory creates a directory.
func (p *Prefixed) MakeDirectory(ctx context.Context, s string) error {
	full, err := p.path(s)
	if err != nil {
		return err
	}
	return p.disk.MakeDirectory(ctx, full)
}

// DeleteDirectory removes a directory.
func (p *Prefixed) DeleteDirectory(ctx context.Context, s string) error {
	full, err := p.path(s)
	if err != nil {
		return err
	}
	return p.disk.DeleteDirectory(ctx, full)
}

// SetVisibility changes a file's visibility.
func (p *Prefixed) SetVisibility(ctx context.Context, s string, v Visibility) error {
	full, err := p.path(s)
	if err != nil {
		return err
	}
	return p.disk.SetVisibility(ctx, full, v)
}

// ReadOnly is a disk whose writes fail with ErrReadOnly: Flysystem's
// ReadOnlyFilesystemAdapter, which the "read-only" disk key turns on.
type ReadOnly struct {
	Disk
}

var _ Disk = ReadOnly{}

// NewReadOnly returns d without its writes.
func NewReadOnly(d Disk) ReadOnly { return ReadOnly{Disk: d} }

// Unwrap returns the wrapped disk.
func (r ReadOnly) Unwrap() Disk { return r.Disk }

// Put fails with ErrReadOnly.
func (ReadOnly) Put(context.Context, string, io.Reader, ...PutOption) error { return ErrReadOnly }

// Delete fails with ErrReadOnly.
func (ReadOnly) Delete(context.Context, ...string) error { return ErrReadOnly }

// Copy fails with ErrReadOnly.
func (ReadOnly) Copy(context.Context, string, string) error { return ErrReadOnly }

// Move fails with ErrReadOnly.
func (ReadOnly) Move(context.Context, string, string) error { return ErrReadOnly }

// MakeDirectory fails with ErrReadOnly.
func (ReadOnly) MakeDirectory(context.Context, string) error { return ErrReadOnly }

// DeleteDirectory fails with ErrReadOnly.
func (ReadOnly) DeleteDirectory(context.Context, string) error { return ErrReadOnly }

// SetVisibility fails with ErrReadOnly.
func (ReadOnly) SetVisibility(context.Context, string, Visibility) error { return ErrReadOnly }
