package filesystem

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"iter"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/samehelhawary/golara-framework/support/chrono"
)

// Memory is a disk kept in memory: Flysystem's InMemoryFilesystemAdapter.
// It is safe for concurrent use. Directories exist when created with
// MakeDirectory or when a file lives under them.
type Memory struct {
	mu    sync.RWMutex
	files map[string]*memFile
	dirs  map[string]time.Time
	// Visibility is the default visibility of written files (Public when
	// empty).
	visibility Visibility
}

type memFile struct {
	data       []byte
	modified   time.Time
	visibility Visibility
	mime       string
}

var _ Disk = (*Memory)(nil)

// NewMemory returns an empty memory disk whose files are public unless a
// write says otherwise.
func NewMemory() *Memory {
	return &Memory{files: map[string]*memFile{}, dirs: map[string]time.Time{}, visibility: Public}
}

func notExist(op, p string) error {
	return &fs.PathError{Op: op, Path: p, Err: fs.ErrNotExist}
}

// Get returns a file's content.
func (m *Memory) Get(_ context.Context, p string) ([]byte, error) {
	np, err := NormalizePath(p)
	if err != nil {
		return nil, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	f, ok := m.files[np]
	if !ok {
		if m.isDir(np) {
			return nil, fmt.Errorf("filesystem: %s: %w", np, ErrIsDirectory)
		}
		return nil, notExist("read", np)
	}
	return bytes.Clone(f.data), nil
}

// ReadStream returns a reader over a copy of the file, which is an
// io.ReadSeeker.
func (m *Memory) ReadStream(ctx context.Context, p string) (io.ReadCloser, error) {
	b, err := m.Get(ctx, p)
	if err != nil {
		return nil, err
	}
	return readSeekNopCloser{bytes.NewReader(b)}, nil
}

type readSeekNopCloser struct{ *bytes.Reader }

func (readSeekNopCloser) Close() error { return nil }

// Put stores the content of r.
func (m *Memory) Put(ctx context.Context, p string, r io.Reader, opts ...PutOption) error {
	np, err := NormalizePath(p)
	if err != nil {
		return err
	}
	if np == "" {
		return fmt.Errorf("filesystem: cannot write to the root: %w", ErrIsDirectory)
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	o := ApplyPutOptions(opts)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.isDir(np) {
		return fmt.Errorf("filesystem: %s: %w", np, ErrIsDirectory)
	}
	vis := o.Visibility
	if vis == "" {
		vis = m.visibility
		if old, ok := m.files[np]; ok {
			vis = old.visibility
		}
	}
	m.files[np] = &memFile{data: data, modified: chrono.Now(ctx), visibility: vis, mime: o.MimeType}
	return nil
}

// isDir reports whether np is a directory; m.mu is held.
func (m *Memory) isDir(np string) bool {
	if np == "" {
		return true
	}
	if _, ok := m.dirs[np]; ok {
		return true
	}
	prefix := np + "/"
	for k := range m.files {
		if strings.HasPrefix(k, prefix) {
			return true
		}
	}
	for k := range m.dirs {
		if strings.HasPrefix(k, prefix) {
			return true
		}
	}
	return false
}

// Exists reports whether a file or directory exists.
func (m *Memory) Exists(_ context.Context, p string) (bool, error) {
	np, err := NormalizePath(p)
	if err != nil {
		return false, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	_, ok := m.files[np]
	return ok || np != "" && m.isDir(np), nil
}

// Delete removes files.
func (m *Memory) Delete(_ context.Context, paths ...string) error {
	for _, p := range paths {
		np, err := NormalizePath(p)
		if err != nil {
			return err
		}
		m.mu.Lock()
		delete(m.files, np)
		m.mu.Unlock()
	}
	return nil
}

// Copy copies a file.
func (m *Memory) Copy(ctx context.Context, from, to string) error {
	nf, err := NormalizePath(from)
	if err != nil {
		return err
	}
	nt, err := NormalizePath(to)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	f, ok := m.files[nf]
	if !ok {
		return notExist("copy", nf)
	}
	m.files[nt] = &memFile{data: bytes.Clone(f.data), modified: chrono.Now(ctx), visibility: f.visibility, mime: f.mime}
	return nil
}

// Move moves a file.
func (m *Memory) Move(ctx context.Context, from, to string) error {
	nf, err := NormalizePath(from)
	if err != nil {
		return err
	}
	nt, err := NormalizePath(to)
	if err != nil {
		return err
	}
	if nf == nt {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	f, ok := m.files[nf]
	if !ok {
		return notExist("move", nf)
	}
	m.files[nt] = f
	delete(m.files, nf)
	return nil
}

// Stat describes a file or directory.
func (m *Memory) Stat(_ context.Context, p string) (FileInfo, error) {
	np, err := NormalizePath(p)
	if err != nil {
		return FileInfo{}, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if f, ok := m.files[np]; ok {
		return FileInfo{Path: np, Size: int64(len(f.data)), LastModified: f.modified, MimeType: f.mime, Visibility: f.visibility}, nil
	}
	if m.isDir(np) {
		return FileInfo{Path: np, IsDir: true, LastModified: m.dirs[np], Visibility: Public}, nil
	}
	return FileInfo{}, notExist("stat", np)
}

// List yields the content of dir sorted by path.
func (m *Memory) List(_ context.Context, dir string, recursive bool) iter.Seq2[FileInfo, error] {
	return func(yield func(FileInfo, error) bool) {
		nd, err := NormalizePath(dir)
		if err != nil {
			yield(FileInfo{}, err)
			return
		}
		prefix := ""
		if nd != "" {
			prefix = nd + "/"
		}
		m.mu.RLock()
		entries := map[string]FileInfo{}
		addDirs := func(rest string) {
			// rest is a path below dir: every directory on the way is an
			// entry.
			segs := strings.Split(rest, "/")
			for i := 1; i < len(segs); i++ {
				if !recursive && i > 1 {
					break
				}
				d := prefix + strings.Join(segs[:i], "/")
				if _, ok := entries[d]; !ok {
					entries[d] = FileInfo{Path: d, IsDir: true, LastModified: m.dirs[d], Visibility: Public}
				}
			}
		}
		for k, f := range m.files {
			rest, ok := strings.CutPrefix(k, prefix)
			if !ok || rest == "" {
				continue
			}
			addDirs(rest)
			if !recursive && strings.Contains(rest, "/") {
				continue
			}
			entries[k] = FileInfo{Path: k, Size: int64(len(f.data)), LastModified: f.modified, MimeType: f.mime, Visibility: f.visibility}
		}
		for d, t := range m.dirs {
			rest, ok := strings.CutPrefix(d, prefix)
			if !ok || rest == "" {
				continue
			}
			addDirs(rest + "/x")
			if e, ok := entries[d]; ok {
				e.LastModified = t
				entries[d] = e
			}
		}
		m.mu.RUnlock()
		keys := make([]string, 0, len(entries))
		for k := range entries {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			if !yield(entries[k], nil) {
				return
			}
		}
	}
}

// MakeDirectory creates a directory.
func (m *Memory) MakeDirectory(ctx context.Context, p string) error {
	np, err := NormalizePath(p)
	if err != nil {
		return err
	}
	if np == "" {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.files[np]; ok {
		return fmt.Errorf("filesystem: unable to create directory %s: a file exists there", np)
	}
	if _, ok := m.dirs[np]; !ok {
		m.dirs[np] = chrono.Now(ctx)
	}
	return nil
}

// DeleteDirectory removes a directory and everything under it; the root
// is emptied.
func (m *Memory) DeleteDirectory(_ context.Context, p string) error {
	np, err := NormalizePath(p)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if np == "" {
		clear(m.files)
		clear(m.dirs)
		return nil
	}
	prefix := np + "/"
	for k := range m.files {
		if strings.HasPrefix(k, prefix) {
			delete(m.files, k)
		}
	}
	for k := range m.dirs {
		if k == np || strings.HasPrefix(k, prefix) {
			delete(m.dirs, k)
		}
	}
	return nil
}

// SetVisibility changes a file's visibility.
func (m *Memory) SetVisibility(_ context.Context, p string, v Visibility) error {
	if _, err := ParseVisibility(string(v)); err != nil {
		return err
	}
	np, err := NormalizePath(p)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	f, ok := m.files[np]
	if !ok {
		return notExist("chmod", np)
	}
	f.visibility = v
	return nil
}
