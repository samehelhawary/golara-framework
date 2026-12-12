package filesystem

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"iter"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Permissions maps visibilities to file modes: Flysystem's
// PortableVisibilityConverter, configured by a local disk's
// "permissions" key.
type Permissions struct {
	FilePublic, FilePrivate fs.FileMode
	DirPublic, DirPrivate   fs.FileMode
}

// DefaultPermissions returns Flysystem's defaults: 0644/0600 for files
// and 0755/0700 for directories.
func DefaultPermissions() Permissions {
	return Permissions{FilePublic: 0o644, FilePrivate: 0o600, DirPublic: 0o755, DirPrivate: 0o700}
}

func (p Permissions) file(v Visibility) fs.FileMode {
	if v == Private {
		return p.FilePrivate
	}
	return p.FilePublic
}

func (p Permissions) dir(v Visibility) fs.FileMode {
	if v == Private {
		return p.DirPrivate
	}
	return p.DirPublic
}

// Mode is the mode of a file (or directory) of visibility v: Flysystem's
// PortableVisibilityConverter forFile/forDirectory, for drivers with
// Unix permissions (SFTP, FTP).
func (p Permissions) Mode(v Visibility, dir bool) fs.FileMode {
	if dir {
		return p.dir(v)
	}
	return p.file(v)
}

// Visibility is the visibility of a mode: private when it is the private
// mode, public otherwise (Flysystem's inverseForFile/inverseForDirectory).
func (p Permissions) Visibility(m fs.FileMode, dir bool) Visibility {
	priv := p.FilePrivate
	if dir {
		priv = p.DirPrivate
	}
	if m.Perm() == priv {
		return Private
	}
	return Public
}

// PermissionsFromConfig reads a disk's "permissions" key
// ({"file": {"public": 0644, "private": 0600}, "dir": {…}}) over
// DefaultPermissions.
func PermissionsFromConfig(v any) Permissions { return permissionsOf(v) }

// LocalOptions configure a local disk: the source framework's local disk
// keys.
type LocalOptions struct {
	// Root is the directory of the disk (root).
	Root string
	// Permissions are the modes per visibility (permissions);
	// DefaultPermissions when zero.
	Permissions Permissions
	// Visibility is the visibility of written files when a write names
	// none (visibility); empty leaves the mode to the umask, as Flysystem
	// does.
	Visibility Visibility
	// DirectoryVisibility is the visibility of created directories
	// (directory_visibility, else visibility, else private).
	DirectoryVisibility Visibility
	// SkipLinks makes listings skip symbolic links (links: "skip");
	// otherwise a listing that meets one fails with ErrSymbolicLink.
	SkipLinks bool
	// LazyRootCreation creates the root on the first write instead of
	// when the disk is built (lazy_root_creation).
	LazyRootCreation bool
}

// Local is a disk on a local directory. Every operation goes through an
// os.Root opened on the directory, so no path, link or ".." can reach
// outside it. Writes go to a temporary file renamed into place, so
// readers never see a partial file.
type Local struct {
	opts LocalOptions
}

var _ Disk = (*Local)(nil)

// NewLocal returns a local disk, creating its root unless
// LazyRootCreation is set.
func NewLocal(opts LocalOptions) (*Local, error) {
	if opts.Root == "" {
		return nil, errors.New("filesystem: a local disk needs a root")
	}
	if opts.Permissions == (Permissions{}) {
		opts.Permissions = DefaultPermissions()
	}
	if opts.DirectoryVisibility == "" {
		opts.DirectoryVisibility = Private
		if opts.Visibility != "" {
			opts.DirectoryVisibility = opts.Visibility
		}
	}
	l := &Local{opts: opts}
	if !opts.LazyRootCreation {
		if err := l.ensureRoot(); err != nil {
			return nil, err
		}
	}
	return l, nil
}

// Root returns the disk's directory.
func (l *Local) Root() string { return l.opts.Root }

// AbsolutePath returns the OS path of a disk path.
func (l *Local) AbsolutePath(p string) (string, error) {
	np, err := NormalizePath(p)
	if err != nil {
		return "", err
	}
	return filepath.Join(l.opts.Root, filepath.FromSlash(np)), nil
}

func (l *Local) ensureRoot() error {
	return os.MkdirAll(l.opts.Root, l.opts.Permissions.dir(l.opts.DirectoryVisibility))
}

// root opens the disk root. The handle is not kept: an open directory
// cannot be removed on Windows, and tests remove their disks.
func (l *Local) root() (*os.Root, error) {
	r, err := os.OpenRoot(l.opts.Root)
	if err != nil && errors.Is(err, fs.ErrNotExist) && l.opts.LazyRootCreation {
		if err := l.ensureRoot(); err != nil {
			return nil, err
		}
		return os.OpenRoot(l.opts.Root)
	}
	return r, err
}

// with normalizes p and runs fn with the open root and the OS-style
// relative path ("." for the root).
func (l *Local) with(p string, fn func(r *os.Root, rel string) error) error {
	np, err := NormalizePath(p)
	if err != nil {
		return err
	}
	r, err := l.root()
	if err != nil {
		return err
	}
	defer r.Close()
	rel := "."
	if np != "" {
		rel = filepath.FromSlash(np)
	}
	return fn(r, rel)
}

// Get returns a file's content.
func (l *Local) Get(_ context.Context, p string) ([]byte, error) {
	var out []byte
	err := l.with(p, func(r *os.Root, rel string) error {
		b, err := r.ReadFile(rel)
		if err != nil {
			return isDirErr(r, rel, err)
		}
		out = b
		return nil
	})
	return out, err
}

func isDirErr(r *os.Root, rel string, err error) error {
	if fi, serr := r.Stat(rel); serr == nil && fi.IsDir() {
		return fmt.Errorf("filesystem: %s: %w", rel, ErrIsDirectory)
	}
	return err
}

// ReadStream opens a file. The returned *os.File is an io.ReadSeeker, so
// responses from a local disk support ranges.
func (l *Local) ReadStream(_ context.Context, p string) (io.ReadCloser, error) {
	var out *os.File
	err := l.with(p, func(r *os.Root, rel string) error {
		f, err := r.Open(rel)
		if err != nil {
			return err
		}
		if fi, err := f.Stat(); err == nil && fi.IsDir() {
			_ = f.Close()
			return fmt.Errorf("filesystem: %s: %w", rel, ErrIsDirectory)
		}
		out = f
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Put writes r to a temporary file next to p and renames it into place.
func (l *Local) Put(_ context.Context, p string, src io.Reader, opts ...PutOption) error {
	o := ApplyPutOptions(opts)
	vis := o.Visibility
	if vis == "" {
		vis = l.opts.Visibility
	}
	return l.with(p, func(r *os.Root, rel string) error {
		if rel == "." {
			return fmt.Errorf("filesystem: cannot write to the root: %w", ErrIsDirectory)
		}
		if err := l.mkdirAll(r, filepath.Dir(rel)); err != nil {
			return err
		}
		return l.writeAtomic(r, rel, src, vis)
	})
}

func (l *Local) mkdirAll(r *os.Root, rel string) error {
	if rel == "." || rel == "" {
		return nil
	}
	return r.MkdirAll(rel, l.opts.Permissions.dir(l.opts.DirectoryVisibility))
}

func (l *Local) writeAtomic(r *os.Root, rel string, src io.Reader, vis Visibility) error {
	var suffix [6]byte
	_, _ = rand.Read(suffix[:])
	tmp := filepath.Join(filepath.Dir(rel), "."+filepath.Base(rel)+".tmp-"+hex.EncodeToString(suffix[:]))
	mode := l.opts.Permissions.FilePublic
	if vis != "" {
		mode = l.opts.Permissions.file(vis)
	}
	f, err := r.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, src)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && vis != "" {
		// The umask applies at creation; an explicit visibility is exact.
		err = r.Chmod(tmp, mode)
	}
	if err == nil {
		err = r.Rename(tmp, rel)
	}
	if err != nil {
		_ = r.Remove(tmp)
		return err
	}
	return nil
}

// Exists reports whether a file or directory exists at p.
func (l *Local) Exists(_ context.Context, p string) (bool, error) {
	ok := false
	err := l.with(p, func(r *os.Root, rel string) error {
		_, err := r.Stat(rel)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		ok = err == nil
		return err
	})
	if errors.Is(err, fs.ErrNotExist) {
		// The root itself is missing (lazy creation).
		return false, nil
	}
	return ok, err
}

// Delete removes files; missing ones are skipped.
func (l *Local) Delete(_ context.Context, paths ...string) error {
	var errs []error
	for _, p := range paths {
		err := l.with(p, func(r *os.Root, rel string) error {
			fi, err := r.Lstat(rel)
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			if fi.IsDir() {
				return fmt.Errorf("filesystem: unable to delete file at %s: %w", p, ErrIsDirectory)
			}
			if err := r.Remove(rel); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
			return nil
		})
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Copy copies a file, keeping its mode (Flysystem's retain_visibility).
func (l *Local) Copy(_ context.Context, from, to string) error {
	nf, err := NormalizePath(from)
	if err != nil {
		return err
	}
	return l.with(to, func(r *os.Root, rel string) error {
		src, err := r.Open(filepath.FromSlash(nf))
		if err != nil {
			return err
		}
		defer src.Close()
		fi, err := src.Stat()
		if err != nil {
			return err
		}
		if fi.IsDir() {
			return fmt.Errorf("filesystem: unable to copy %s: %w", from, ErrIsDirectory)
		}
		if err := l.mkdirAll(r, filepath.Dir(rel)); err != nil {
			return err
		}
		if err := l.writeAtomic(r, rel, src, ""); err != nil {
			return err
		}
		return r.Chmod(rel, fi.Mode().Perm())
	})
}

// Move renames a file.
func (l *Local) Move(_ context.Context, from, to string) error {
	nf, err := NormalizePath(from)
	if err != nil {
		return err
	}
	return l.with(to, func(r *os.Root, rel string) error {
		if nf == filepath.ToSlash(rel) {
			return nil
		}
		fi, err := r.Stat(filepath.FromSlash(nf))
		if err != nil {
			return err
		}
		if fi.IsDir() {
			return fmt.Errorf("filesystem: unable to move %s: %w", from, ErrIsDirectory)
		}
		if err := l.mkdirAll(r, filepath.Dir(rel)); err != nil {
			return err
		}
		return r.Rename(filepath.FromSlash(nf), rel)
	})
}

func (l *Local) visibilityOf(m fs.FileMode) Visibility {
	perm := m.Perm()
	if m.IsDir() {
		if perm == l.opts.Permissions.DirPrivate {
			return Private
		}
		return Public
	}
	if perm == l.opts.Permissions.FilePrivate {
		return Private
	}
	return Public
}

func (l *Local) info(p string, fi fs.FileInfo) FileInfo {
	out := FileInfo{Path: p, IsDir: fi.IsDir(), LastModified: fi.ModTime(), Visibility: l.visibilityOf(fi.Mode())}
	if !fi.IsDir() {
		out.Size = fi.Size()
	}
	return out
}

// Stat describes a file or directory.
func (l *Local) Stat(_ context.Context, p string) (FileInfo, error) {
	var out FileInfo
	err := l.with(p, func(r *os.Root, rel string) error {
		fi, err := r.Stat(rel)
		if err != nil {
			return err
		}
		np := filepath.ToSlash(rel)
		if np == "." {
			np = ""
		}
		out = l.info(np, fi)
		return nil
	})
	return out, err
}

// List yields the content of dir in lexical order, directories before
// their content.
func (l *Local) List(_ context.Context, dir string, recursive bool) iter.Seq2[FileInfo, error] {
	return func(yield func(FileInfo, error) bool) {
		err := l.with(dir, func(r *os.Root, rel string) error {
			fsys := r.FS()
			start := filepath.ToSlash(rel)
			if fi, err := fs.Stat(fsys, start); err != nil || !fi.IsDir() {
				return nil // a missing directory lists nothing
			}
			stop := errors.New("stop")
			err := fs.WalkDir(fsys, start, func(p string, d fs.DirEntry, err error) error {
				if err != nil {
					if !yield(FileInfo{}, err) {
						return stop
					}
					return nil
				}
				if p == start {
					return nil
				}
				if d.Type()&fs.ModeSymlink != 0 {
					if l.opts.SkipLinks {
						return nil
					}
					if !yield(FileInfo{}, fmt.Errorf("filesystem: %s: %w", p, ErrSymbolicLink)) {
						return stop
					}
					return nil
				}
				if isTempName(d.Name()) {
					return nil
				}
				fi, err := d.Info()
				if errors.Is(err, fs.ErrNotExist) {
					return nil // removed while listing
				}
				if err != nil {
					if !yield(FileInfo{}, err) {
						return stop
					}
					return nil
				}
				if !yield(l.info(path.Clean(p), fi), nil) {
					return stop
				}
				if d.IsDir() && !recursive {
					return fs.SkipDir
				}
				return nil
			})
			if errors.Is(err, stop) {
				return nil
			}
			return err
		})
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			yield(FileInfo{}, err)
		}
	}
}

// isTempName reports whether name is one of Put's temporary files.
func isTempName(name string) bool {
	return strings.HasPrefix(name, ".") && strings.Contains(name, ".tmp-")
}

// MakeDirectory creates a directory with the disk's directory
// visibility.
func (l *Local) MakeDirectory(_ context.Context, p string) error {
	return l.with(p, func(r *os.Root, rel string) error {
		return l.mkdirAll(r, rel)
	})
}

// DeleteDirectory removes a directory and its content. The root ("")
// is emptied but kept.
func (l *Local) DeleteDirectory(_ context.Context, p string) error {
	err := l.with(p, func(r *os.Root, rel string) error {
		if rel != "." {
			return r.RemoveAll(rel)
		}
		entries, err := fs.ReadDir(r.FS(), ".")
		if err != nil {
			return err
		}
		for _, e := range entries {
			if err := r.RemoveAll(e.Name()); err != nil {
				return err
			}
		}
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// SetVisibility changes the mode of a file or directory.
func (l *Local) SetVisibility(_ context.Context, p string, v Visibility) error {
	if _, err := ParseVisibility(string(v)); err != nil {
		return err
	}
	return l.with(p, func(r *os.Root, rel string) error {
		fi, err := r.Stat(rel)
		if err != nil {
			return err
		}
		mode := l.opts.Permissions.file(v)
		if fi.IsDir() {
			mode = l.opts.Permissions.dir(v)
		}
		return r.Chmod(rel, mode)
	})
}

// Checksum hashes a file; see Adapter.Checksum.
func (l *Local) Checksum(ctx context.Context, p, algo string) (string, error) {
	rc, err := l.ReadStream(ctx, p)
	if err != nil {
		return "", err
	}
	defer rc.Close()
	return hashReader(rc, algo)
}

// readAllSmall reads a small stream, for detection.
func readAllSmall(r io.Reader, n int) []byte {
	var buf bytes.Buffer
	_, _ = io.CopyN(&buf, r, int64(n))
	return buf.Bytes()
}
